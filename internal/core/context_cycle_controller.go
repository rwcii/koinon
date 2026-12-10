package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

// paneSeen is what each unfinished cycle's last pane inspection saw, in memory. A stage
// timeout names it, so ready_timeout says why the input never came (#417).
type paneSeen struct {
	mu sync.Mutex
	m  map[string]string
}

func (p *paneSeen) set(id, seen string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.m == nil {
		p.m = map[string]string{}
	}
	p.m[id] = seen
}

// get returns what the cycle's last inspection saw, and whether one ran since the daemon
// started.
func (p *paneSeen) get(id string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	seen, ok := p.m[id]
	return seen, ok
}

// forget drops what the cycle's last inspection saw.
func (p *paneSeen) forget(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.m, id)
}

// keep forgets every cycle that is not in active.
func (p *paneSeen) keep(active []cycleRow) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ids := map[string]bool{}
	for _, c := range active {
		ids[c.ID] = true
	}
	for id := range p.m {
		if !ids[id] {
			delete(p.m, id)
		}
	}
}

// compactChoices holds, in memory, the caught-up mark that each waiting compaction chose its
// input on when only that mark admits its reading (#564). The input needs a later
// confirmation of the same mark; a restart forgets the choice, so the input waits for a new
// one.
type compactChoices struct {
	mu sync.Mutex
	m  map[string]compactChoice
}

type compactChoice struct {
	end    RolloutEnd
	source int64 // the reading's source time
	at     int64
}

// confirmed reports whether e, a reading with its caught-up mark, confirms the cycle's choice:
// the same reading and mark, confirmed after the choice. Otherwise a different or missing
// choice becomes e at now.
func (p *compactChoices) confirmed(id string, e ContextEvidence, now int64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	choice, ok := p.m[id]
	if ok && choice.end == *e.End && choice.source == e.SourceAt {
		return e.ConfirmedAt > choice.at
	}
	if p.m == nil {
		p.m = map[string]compactChoice{}
	}
	p.m[id] = compactChoice{*e.End, e.SourceAt, now}
	return false
}

// keep forgets every cycle that is not in active.
func (p *compactChoices) keep(active []cycleRow) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ids := map[string]bool{}
	for _, c := range active {
		ids[c.ID] = true
	}
	for id := range p.m {
		if !ids[id] {
			delete(p.m, id)
		}
	}
}

// errPaneInMode refuses the key that returns a pane from copy mode, in an inspection that
// only reads.
var errPaneInMode = errors.New("pane_in_mode")

// inspectSeen is the fixed code of an inspection that failed: a tmux that could not run
// (#418), an unproven pane, a pane in copy mode during a read-only inspection, else a pane or
// registry that could not be read.
func inspectSeen(err error) string {
	switch {
	case errors.Is(err, errTmuxUnavailable):
		return errTmuxUnavailable.Error()
	case errors.Is(err, errClaudeUnproven) || errors.Is(err, errCodexUnproven):
		return "pane_unproven"
	case errors.Is(err, errPaneInMode):
		return "pane_in_mode"
	case errors.Is(err, errDeepSeekHarness):
		return "harness_unreadable"
	}
	return "pane_unreadable"
}

// proofError is an adapter's error for a pane proof that failed with err: err itself when
// tmux could not run, else the adapter's unproven error.
func proofError(err, unproven error) error {
	if errors.Is(err, errTmuxUnavailable) {
		return err
	}
	return unproven
}

// timeoutSeen is what a stage that waited for the pane saw last. After a restart no
// inspection has run, so it reads the pane once, sending no key.
func (s *Store) timeoutSeen(ctx context.Context, c cycleRow) string {
	if seen, ok := s.paneSeen.get(c.ID); ok {
		return seen
	}
	adapter := cycleAdapterOf(c.Family)
	if adapter == nil {
		return ""
	}
	if _, hostless := adapter.(HostlessAdapter); hostless {
		return "" // its workers record what they read; the tick reads no harness (#514)
	}
	t := s.cycleTarget(ctx, c)
	s.wake.mu.Lock()
	defer s.wake.mu.Unlock()
	pane, err := adapter.Inspect(ctx, t, func(context.Context) error { return errPaneInMode })
	switch {
	case err != nil:
		return inspectSeen(err)
	case pane.Prompt != "" && cycleCode.MatchString(pane.Prompt):
		return pane.Prompt
	case pane.Idle:
		// A restart drops the in-memory note. An idle pane keeps the stored reason (#999).
		if c.State == cycleReady && c.Reason == errGrokNewUnsent.Error() {
			return c.Reason
		}
		return ""
	case pane.Seen != "" && cycleCode.MatchString(pane.Seen):
		return pane.Seen
	}
	return "pane_not_ready"
}

// contextObserved runs after a context observation was stored, outside the observation
// lock. A new native epoch of a requester whose cycle has not entered its managed clear yet is
// an unrelated clear: it cancels the cycle. Otherwise the observation may admit a cycle.
func (s *Store) contextObserved(ctx context.Context, k Key) {
	evidence := s.contextEvidence(k)
	cycles, err := cyclesWhere(ctx, s.db, activeCycle+` AND family=? AND session_id=?`, k.Family, k.ID)
	if err != nil {
		return
	}
	for _, c := range cycles {
		// Before the managed clear, a new native epoch is an unrelated clear; a bootstrap whose
		// input is not yet proven ends uncertain by the shared rule.
		if evidence.Epoch != "" && evidence.Epoch != c.Epoch && (c.State == cycleWaitingReady || c.State == cycleReady ||
			c.State == cycleBootstrapIntent || c.State == cycleBootstrapVerified) {
			s.endCycle(ctx, c.ID, c.Revision, cycleCancelled, "epoch_changed")
		}
		if c.Mode == ContextNativeCompaction {
			s.compactionObserved(ctx, c, evidence)
		}
	}
	s.admitContextCycle(ctx, k)
}

// compactionObserved applies a context reading to a compaction (#509). Another epoch ends it
// as epoch_changed, and the new epoch can cross again. Before its deadlines, a fresh reading
// (the trigger's source and confirmation ages, neither in the future) of the same epoch that
// its source recorded after the submission's receipt, below the threshold that the compaction
// recorded, confirms it.
func (s *Store) compactionObserved(ctx context.Context, c cycleRow, e ContextEvidence) {
	if e.Epoch != "" && e.Epoch != c.Epoch {
		s.endCycle(ctx, c.ID, c.Revision, cycleCancelled, "epoch_changed")
		return
	}
	now := s.now().UnixMilli()
	if c.State != cycleCompactSent || now >= c.StageDeadline || now >= c.CycleDeadline || !freshEvidence(e, now) {
		return
	}
	sent, err := compactSentAt(ctx, s.db, c)
	if err != nil || e.SourceAt <= sent || !e.belowThreshold(c.Threshold) {
		return
	}
	s.endCycle(ctx, c.ID, c.Revision, cycleComplete, "compacted")
}

// freshEvidence reports a context reading with an epoch and valid usage whose source and
// confirmation are within the trigger's ages and not later than now.
func freshEvidence(e ContextEvidence, now int64) bool {
	return e.Found && e.Epoch != "" && e.hasUsage() &&
		e.SourceAt <= now && e.ConfirmedAt <= now && now-e.SourceAt <= contextSourceMaxAge.Milliseconds() &&
		now-e.ConfirmedAt <= contextConfirmationMaxAge.Milliseconds()
}

// compactSentAt is when c recorded its submission's receipt, after the Enter.
func compactSentAt(ctx context.Context, q querier, c cycleRow) (int64, error) {
	var at sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT MAX(at) FROM context_cycle_events WHERE cycle_id=? AND stage=?`, c.ID, cycleCompactSent).Scan(&at)
	if err == nil && !at.Valid {
		err = sql.ErrNoRows
	}
	return at.Int64, err
}

// rearm forgets the crossing that admitted a compaction that ended keeping its Enable (before
// its input or under another epoch), so the session's next fresh reading at its threshold
// admits another. endCycleTx calls it once its transaction commits.
func (s *Store) rearm(k Key) {
	s.observed.mu.Lock()
	defer s.observed.mu.Unlock()
	delete(s.latches.epochs, k)
}

// cycleStep advances every unfinished cycle by at most one external effect: deadlines end
// it, a ready cycle clears its pane, a cleared one waits for its new epoch, a reset one
// enters pickup and a prompt is answered. Each input is preceded by its recorded intent
// and holds wake.mu, so no pane wake interleaves with it. A Grok cycle step releases that
// lock between pane reads (#999). A dashboard dialog answer does not.
func (s *Store) cycleStep(ctx context.Context) error {
	s.activeCycles.Store(false)
	cycles, err := cyclesWhere(ctx, s.db, activeCycle+` ORDER BY created_at`)
	if err != nil {
		return err
	}
	if len(cycles) > 0 {
		s.activeCycles.Store(true)
	}
	s.paneSeen.keep(cycles)
	s.compactChoices.keep(cycles)
	s.cycleWork.keep(cycles)
	for _, c := range cycles {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.stepCycle(ctx, c); err != nil && !errors.Is(err, ErrCycleChanged) && !errors.Is(err, ErrCapacity) {
			return err
		}
	}
	return nil
}

func (s *Store) stepCycle(ctx context.Context, c cycleRow) error {
	now := s.now().UnixMilli()
	switch {
	case now >= c.CycleDeadline:
		// endCycleTx makes an unproven input uncertain.
		reason := "cycle_timeout"
		if c.State == cycleWaitingReady {
			code, err := readyRefusalCode(ctx, s.db, c)
			if err != nil {
				return err
			}
			if code != "" {
				reason += ".refused." + code
			}
		}
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleFailed, reason)
		return err
	case now >= c.StageDeadline && c.State == cycleCompactWaiting:
		// A compaction whose pane was never ready got no input: it ends with what the pane
		// showed, and the next fresh reading at the threshold admits another (#509).
		reason := cycleCompactWaiting + "_timeout"
		if seen, ok := s.paneSeen.get(c.ID); ok && seen != "" {
			reason += "." + seen
		}
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleCancelled, reason)
		return err
	case now >= c.StageDeadline && c.State == cycleCompactSent:
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleFailed, "compact_unconfirmed")
		return err
	case now >= c.StageDeadline && !cycleInputUnproven(c.State):
		// A stage that waited for the pane names what the pane last showed. A requester that
		// reported ready but did not become idle is asked again (#431).
		reason := c.State + "_timeout"
		if cycleWaitsForPane(c.State) {
			seen := s.timeoutSeen(ctx, c)
			if c.State == cycleReady && cycleRepeatable(seen) {
				// A repeat refused because the cycle changed, its Enable or pin ended, or the
				// store is full ends the cycle as the timeout did; a changed revision makes
				// that end a no-op.
				switch err := s.repeatCycleRequest(ctx, c.ID, c.Revision, seen); {
				case err == nil:
					return nil
				case errors.Is(err, errCycleEventLimit):
					_, err = s.endCycle(ctx, c.ID, c.Revision, cycleFailed, "event_limit")
					return err
				case !errors.Is(err, ErrCycleChanged) && !errors.Is(err, ErrCapacity):
					return err
				}
			}
			if seen != "" {
				reason += "." + seen
			}
		}
		if c.State == cycleWaitingReady {
			// The reason says whether the session read the request that went unanswered
			// (#445), or names the refusal of its newest ready report at this revision (#485).
			switch code, err := readyRefusalCode(ctx, s.db, c); {
			case err != nil:
				return err
			case code != "":
				reason += ".refused." + code
			default:
				read, err := s.cycleRequestRead(ctx, c)
				if err != nil {
					return err
				}
				if read {
					reason += ".read"
				} else {
					reason += ".unread"
				}
			}
		}
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleFailed, reason)
		return err
	}
	adapter := cycleAdapterOf(c.Family)
	if adapter == nil {
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleCancelled, "adapter_unavailable")
		return err
	}
	if ok, err := cycleEnabled(ctx, s.db, c); err != nil || !ok {
		if err == nil {
			_, err = s.endCycle(ctx, c.ID, c.Revision, cycleCancelled, "enable_changed")
		}
		return err
	}
	t := s.cycleTarget(ctx, c)
	// An asynchronous pickup's receipt is read by API only, without the wake lock, so a
	// pending request delays no other cycle or wake (#513).
	if async, ok := adapter.(AsyncPickupAdapter); ok && c.State == cyclePickupIntent {
		return s.pickupReceipt(ctx, c, t, async)
	}
	// A host-less cycle's harness reads and effects run in workers, without the wake lock: the
	// session has no pane, and its requester's wakes are held from ready on (#514).
	if _, hostless := adapter.(HostlessAdapter); hostless {
		switch c.State {
		case cycleReady, cycleResetVerified, cycleClearIntent, cycleClearReceived, cycleWaitingPickup:
			return s.stepHostless(ctx, c, t, adapter)
		}
	}
	s.wake.mu.Lock()
	defer s.wake.mu.Unlock()
	// A Grok read-back waits 10 seconds. It releases this lock between reads so an API write
	// can finish inside the server's write timeout (#999).
	ctx = s.withGrokWakeHold(ctx)
	switch c.State {
	case cycleCompactWaiting:
		return s.stepCompaction(ctx, c, t, adapter)
	case cycleCompactIntent:
		// An intent without its receipt is never entered again (#509).
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, "compact_unreceipted")
		return err
	case cycleCompactSent:
		return nil // a context reading confirms it (compactionObserved), or its deadline ends it
	case cycleReady, cycleBootstrapVerified, cycleResetVerified:
		pane, err := adapter.Inspect(ctx, t, s.cycleFence(c))
		if err != nil {
			s.paneSeen.set(c.ID, inspectSeen(err))
			return nil // no fresh proof yet; the stage deadline ends a pane that never proves
		}
		if pane.Prompt != "" && !cycleCode.MatchString(pane.Prompt) {
			_, err := s.endCycle(ctx, c.ID, c.Revision, cycleFailed, "prompt_unrecognized")
			return err
		}
		if pane.Prompt != "" {
			_, err := s.advanceCycle(ctx, c.ID, c.Revision, c.State, cycleWaitingPrompt, pane.Prompt, nil, func(n *cycleRow) { n.PromptFrom = c.State })
			return err
		}
		if !pane.Idle {
			if pane.Seen == "" || !cycleCode.MatchString(pane.Seen) {
				pane.Seen = "pane_not_ready"
			}
			s.paneSeen.set(c.ID, pane.Seen)
			// Work after the ready report is not in its handoff: ask for a new one now (#456),
			// also after a conversation turn (#592).
			if (pane.Seen == subagentAfterReady || pane.Seen == turnAfterReady) && c.State == cycleReady {
				return s.repeatAfterTurn(ctx, c, pane.Seen)
			}
			return nil
		}
		s.paneSeen.set(c.ID, "")
		// A Grok /new erased before Enter leaves an idle composer. Another /new in this
		// stage would repeat the miss, so the cycle waits for the stage deadline (#999).
		if c.State == cycleReady && c.Reason == errGrokNewUnsent.Error() {
			s.paneSeen.set(c.ID, c.Reason)
			return nil
		}
		// The saved handoff must still be the reported file before any input. A changed
		// file before the clear needs a new ready report; after it, the cycle fails.
		if _, err := s.verifyArtifact(ctx, c, c.Artifact); err != nil {
			if c.State != cycleResetVerified {
				_, err = s.advanceCycle(ctx, c.ID, c.Revision, c.State, cycleWaitingReady, "artifact_changed", nil, func(n *cycleRow) {
					n.Artifact, n.ArtifactDev, n.ArtifactIno, n.ArtifactSize, n.ArtifactMtime = "", 0, 0, 0, 0
				})
			} else {
				_, err = s.endCycle(ctx, c.ID, c.Revision, cycleFailed, "artifact_changed")
			}
			return err
		}
		// The installed pickup skill is checked before each input.
		probe := adapter.Probe(ctx, t)
		if probe.Reason != "" {
			_, err := s.endCycle(ctx, c.ID, c.Revision, cycleFailed, probe.Reason)
			return err
		}
		switch {
		case c.State == cycleReady || c.State == cycleBootstrapVerified:
			if create, ok := adapter.(SessionAdapter); ok {
				return s.createSuccessor(ctx, c, t, create)
			}
			return s.enterInput(ctx, c, cycleClearIntent, cycleClearReceived, pinnedRequester(ctx),
				func(fence CycleFence) (bool, error) { return adapter.Clear(ctx, t, fence) })
		}
		// The pane must still show the epoch that the reset proved: another clear or a new
		// session since then never gets the pending pickup.
		if epoch, err := adapter.NewEpoch(ctx, t); err != nil {
			return nil
		} else if epoch != c.SuccessorEpoch {
			_, err := s.endCycle(ctx, c.ID, c.Revision, cycleFailed, "epoch_changed")
			return err
		}
		if async, ok := adapter.(AsyncPickupAdapter); ok {
			return s.startPickup(ctx, c, t, async)
		}
		return s.enterInput(ctx, c, cyclePickupIntent, cycleWaitingPickup, nil,
			func(fence CycleFence) (bool, error) { return adapter.Pickup(ctx, t, fence) })
	case cycleWaitingPickup:
		// The pane's proof that it shows the successor is recorded once, before the report.
		if display, ok := adapter.(DisplayAdapter); ok {
			if recorded, err := s.recordDisplay(ctx, c, t, display); recorded || err != nil {
				return err
			}
		}
		// A dialog that the successor's first calls raise, such as a tool approval, waits for
		// the native session or the maintainer like any other; the report may come during it.
		// The read sends nothing: the maintainer may be reading the pane in copy mode.
		if dialog, err := adapter.Dialog(ctx, t); err != nil || dialog.Digest == "" {
			return nil
		}
		_, err := s.advanceCycle(ctx, c.ID, c.Revision, c.State, cycleWaitingPrompt, "native_dialog", nil, func(n *cycleRow) { n.PromptFrom = c.State })
		return err
	case cycleClearIntent, cycleClearReceived:
		// A created session is shown in the pane once before its proof (#513).
		if create, ok := adapter.(SessionAdapter); ok && c.State == cycleClearReceived {
			if sent, err := s.selectSuccessor(ctx, c, t, create); !sent || err != nil {
				return err
			}
		}
		// An intent without its receipt is reconciled only by proof, never by sending again.
		epoch, err := adapter.NewEpoch(ctx, t)
		if err == nil && epoch != "" && epoch != c.Epoch && nativeEpoch.MatchString(epoch) {
			_, err := s.advanceCycle(ctx, c.ID, c.Revision, c.State, cycleResetVerified, "", nil, func(n *cycleRow) { n.SuccessorEpoch = epoch })
			return err
		}
		if c.State == cycleClearIntent || now >= c.StageDeadline {
			_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, "reset_unproven")
			return err
		}
	case cycleBootstrapIntent:
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, "bootstrap_unreceipted")
		return err
	case cyclePickupIntent:
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, "pickup_unreceipted")
		return err
	case cyclePromptIntent:
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, "prompt_unreceipted")
		return err
	case cycleWaitingPrompt:
		if !adapter.Answerable(cyclePrompt(c)) {
			// The native session's own settings, or the maintainer, answer this dialog; the
			// cycle returns to its stage once the dialog is gone, or the prompt wait ends it.
			// A wait that began in waiting_pickup stays: the report is accepted in it, and
			// each later dialog of the pickup is one more in the same wait (#520).
			if c.PromptFrom == cycleWaitingPickup {
				return nil
			}
			pane, err := adapter.Inspect(ctx, t, s.cycleFence(c))
			if err != nil || pane.Prompt != "" {
				return nil
			}
			_, err = s.advanceCycle(ctx, c.ID, c.Revision, cycleWaitingPrompt, c.PromptFrom, "prompt_resolved", nil, func(n *cycleRow) { n.PromptFrom = "" })
			return err
		}
		// The response is an input like any other: its intent is recorded first, and it is
		// never entered again without proof.
		prompt := cyclePrompt(c)
		c, err := s.advanceCycle(ctx, c.ID, c.Revision, cycleWaitingPrompt, cyclePromptIntent, prompt, nil, nil)
		if err != nil {
			return err
		}
		answered, err := adapter.Answer(ctx, t, prompt, s.cycleFence(c))
		if err != nil || !answered {
			_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, "prompt_unanswered")
			return err
		}
		to, change := promptReturn(c)
		_, err = s.advanceCycle(ctx, c.ID, c.Revision, cyclePromptIntent, to, "prompt_answered", nil, change)
		return err
	}
	return nil
}

// cyclePrompt is the code of the dialog that a prompt wait waits on. A wait that began in
// waiting_pickup waits on the native dialogs of the pickup; its reason can name its last
// answer instead (#520).
func cyclePrompt(c cycleRow) string {
	if c.PromptFrom == cycleWaitingPickup {
		return "native_dialog"
	}
	return c.Reason
}

// promptReturn is the stage that an answered dialog returns its cycle to, with the change
// that ends the wait. A wait that began in waiting_pickup goes on, for the pickup's next
// dialog or its report (#520).
func promptReturn(c cycleRow) (string, func(*cycleRow)) {
	if c.PromptFrom == cycleWaitingPickup {
		return cycleWaitingPrompt, nil
	}
	return c.PromptFrom, func(n *cycleRow) { n.PromptFrom = "" }
}

// stepCompaction enters the native compaction of a waiting compaction once its pane is idle,
// its compaction checks pass and its context is still at the threshold that admitted it. A
// pane that is not ready leaves it waiting. The input intent is recorded first: a submission
// that may have happened is never entered again, and one that surely did not happen, such as
// typed text that was erased, returns the compaction to waiting.
func (s *Store) stepCompaction(ctx context.Context, c cycleRow, t CycleTarget, adapter CycleAdapter) error {
	compact, ok := adapter.(CompactAdapter)
	if !ok {
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleCancelled, "adapter_unavailable")
		return err
	}
	k := Key{c.Family, c.SessionID}
	if _, busy := s.wake.inFlight[k]; busy {
		// Defer to the next tick while a wake is typing into this session's pane (#844).
		return nil
	}
	// A pane that its own screen shows busy waits without the full foreground proof, which reads
	// the whole process table, each second (#758). Only Inspect can admit the input.
	if busy, ok := adapter.(CompactBusyAdapter); ok {
		if seen := busy.CompactBusy(ctx, t); seen != "" {
			s.paneSeen.set(c.ID, seen)
			return nil
		}
	}
	pane, err := adapter.Inspect(ctx, t, s.cycleFence(c))
	switch {
	case err != nil:
		s.paneSeen.set(c.ID, inspectSeen(err))
		return nil
	case pane.Prompt != "":
		s.paneSeen.set(c.ID, "native_dialog")
		return nil
	case !pane.Idle:
		if pane.Seen == "" || !cycleCode.MatchString(pane.Seen) {
			pane.Seen = "pane_not_ready"
		}
		s.paneSeen.set(c.ID, pane.Seen)
		return nil
	}
	s.paneSeen.set(c.ID, "")
	enables, err := s.contextEnables(ctx)
	if err != nil {
		return err
	}
	// The input needs a fresh reading at the threshold that admitted the compaction: without a
	// reading or a recent confirmation, such as after a restart, it waits; a changed mode or
	// threshold, or a reading that no longer selects it, ends it before any input. The fence
	// holds the mode and threshold through the input, so the confirmation compares with the
	// threshold in force at the send.
	now := s.now().UnixMilli()
	status, policy, err := s.compactionThresholdStatus(ctx, s.db, c, enables[k], now)
	if err != nil {
		return err
	}
	e := s.contextEvidence(k)
	switch reason := compactionStale(c, policy, e, now, status); reason {
	case "":
	case "context_unknown", "confirmation_stale":
		s.paneSeen.set(c.ID, reason)
		return nil
	default:
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleCancelled, reason)
		return err
	}
	// A reading older than the source age counts only through its caught-up mark: the input
	// then needs a confirmation of the same mark received after this choice, and the adapter
	// reads the rollout at its first key and needs it unchanged since the mark, whatever the
	// reports said (IDLE-COMPACT-564 in PDR 006, Decision 1).
	if now-e.SourceAt > contextSourceMaxAge.Milliseconds() {
		if e.End == nil || !s.compactChoices.confirmed(c.ID, e, now) {
			s.paneSeen.set(c.ID, "confirmation_pending")
			return nil
		}
		end := *e.End
		t.RolloutEnd = &end
	}
	if probe := compact.CompactProbe(ctx, t); probe.Reason != "" {
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleFailed, probe.Reason)
		return err
	}
	c, err = s.advanceCycle(ctx, c.ID, c.Revision, cycleCompactWaiting, cycleCompactIntent, "", pinnedRequester(ctx), nil)
	if err != nil {
		return err
	}
	submitted, received, err := compact.Compact(ctx, t, s.cycleFence(c))
	switch {
	case !submitted:
		_, err = s.advanceCycle(ctx, c.ID, c.Revision, cycleCompactIntent, cycleCompactWaiting, inputReason(cycleCompactIntent, err), nil, nil)
	case !received:
		_, err = s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, inputReason(cycleCompactIntent, err))
	default:
		_, err = s.advanceCycle(ctx, c.ID, c.Revision, cycleCompactIntent, cycleCompactSent, "", nil, nil)
	}
	return err
}

const cycleThresholdPrefix = "cycle.threshold:"

// cycleThresholdProvenance records which threshold source admitted a native compaction cycle
// ("session", "model", or "family") and, when source is "model", the model ID (#912).
type cycleThresholdProvenance struct {
	Source string `json:"source"`
	Model  string `json:"model,omitempty"`
}

func saveCycleThresholdProvenance(ctx context.Context, tx *writeTx, cycleID string, prov cycleThresholdProvenance, now int64) error {
	raw, err := json.Marshal(prov)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES (?,?,?)
		ON CONFLICT(name) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`,
		cycleThresholdPrefix+cycleID, string(raw), now)
	return err
}

func loadCycleThresholdProvenance(ctx context.Context, q querier, cycleID string) (cycleThresholdProvenance, bool, error) {
	var raw string
	err := q.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, cycleThresholdPrefix+cycleID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return cycleThresholdProvenance{}, false, nil
	}
	if err != nil {
		return cycleThresholdProvenance{}, false, err
	}
	var prov cycleThresholdProvenance
	if err := json.Unmarshal([]byte(raw), &prov); err != nil {
		return cycleThresholdProvenance{}, false, err
	}
	return prov, true, nil
}

// compactionThresholdStatus checks whether c's session is still in native_compaction at the
// threshold that admitted c, using the persisted admission provenance for model-derived cycles
// (#912). Returns "" when the policy holds, "mode_changed" or "threshold_changed" on a real
// policy change (including edit or removal of the admitted model override), or
// "context_unknown" when the admitted model override still equals c.Threshold while the
// session's current model observation is missing or stale.
func (s *Store) compactionThresholdStatus(ctx context.Context, q querier, c cycleRow, enable ContextEnable, now int64) (string, ContextFamilyPolicy, error) {
	policy, source, model := s.sessionContextPolicyWithSource(Key{c.Family, c.SessionID}, enable, now)
	if policy.Mode != ContextNativeCompaction {
		return "mode_changed", policy, nil
	}
	prov, hasProv, err := loadCycleThresholdProvenance(ctx, q, c.ID)
	if err != nil {
		return "", policy, err
	}
	if hasProv && prov.Source == "model" {
		if source == "session" {
			if policy.Threshold != c.Threshold {
				return "threshold_changed", policy, nil
			}
			return "", policy, nil
		}
		if model != "" {
			if policy.Threshold != c.Threshold {
				return "threshold_changed", policy, nil
			}
			return "", policy, nil
		}
		// Current model observation is missing or stale: check the admitted model's configured
		// override directly so a real edit or removal still cancels, while an unchanged override
		// keeps waiting as context_unknown until fresh model evidence arrives (#912).
		if s.modelContextThreshold(prov.Model) != c.Threshold {
			return "threshold_changed", policy, nil
		}
		return "context_unknown", policy, nil
	}
	if policy.Threshold != c.Threshold {
		return "threshold_changed", policy, nil
	}
	return "", policy, nil
}

// compactionStale is the fixed reason that a waiting compaction may not enter its input now:
// the session's mode or threshold changed, its model observation is missing/stale while the
// admitted model override still holds (#912), its reading is of another epoch, or the trigger
// does not select its newest reading (context_unknown, source_stale, below_threshold and the
// others; the crossing's own latch does not count). "" when the input may go.
func compactionStale(c cycleRow, policy ContextFamilyPolicy, e ContextEvidence, now int64, thresholdStatus string) string {
	switch {
	case thresholdStatus != "" && thresholdStatus != "context_unknown":
		return thresholdStatus
	case e.Found && e.Epoch != "" && e.Epoch != c.Epoch:
		return "epoch_changed"
	case thresholdStatus == "context_unknown":
		return "context_unknown"
	}
	_, reason := SelectContextTrigger(ContextTriggerInput{Active: true, Enabled: true, Policy: policy, CycleAvailable: true, Evidence: e, Now: now})
	return reason
}

// compactionPolicyHolds reports whether c's session is still in native_compaction at the
// threshold that c recorded: the family mode, and the session's own threshold read in q.
// Returns false on a real policy change or while a model-derived cycle's current model
// observation is unresolved (#912), so the fence holds off input rather than submitting.
func (s *Store) compactionPolicyHolds(ctx context.Context, q querier, c cycleRow) (bool, error) {
	var threshold int64
	err := q.QueryRowContext(ctx, `SELECT threshold FROM context_enables WHERE family=? AND session_id=?`, c.Family, c.SessionID).Scan(&threshold)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	status, _, err := s.compactionThresholdStatus(ctx, q, c, ContextEnable{Threshold: threshold}, s.now().UnixMilli())
	if err != nil {
		return false, err
	}
	return status == "", nil
}

// cycleWaitsForPane reports a stage that waits for the pane to take input.
// cycleRequestRead reports whether the requester read or acknowledged its inbox through the
// cycle's newest request.
func (s *Store) cycleRequestRead(ctx context.Context, c cycleRow) (bool, error) {
	var through int64
	err := s.db.QueryRowContext(ctx, `SELECT max(acked_through,read_through) FROM sessions WHERE family=? AND id=?`,
		c.Family, c.SessionID).Scan(&through)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && through >= c.MessageSeq, err
}

func cycleWaitsForPane(state string) bool {
	return state == cycleReady || state == cycleBootstrapVerified || state == cycleResetVerified
}

// historyUnread is the Seen code of a session whose native record could not be read back to
// its ready report, or did not show where the report is in it (#593): a turn after the report
// cannot be ruled out, so the cycle waits and asks for no new handoff.
const historyUnread = "history_unread"

// errHistoryUnread refuses an effect before it is made, for historyUnread (#593).
var errHistoryUnread = errors.New(historyUnread)

// inputQueued is the Seen code of input that the session accepted and has not started, such as
// Grok's queued prompt, which no file holds until its turn starts (#593); errInputQueued
// refuses an effect before it is made for it.
const inputQueued = "input_queued"

var errInputQueued = errors.New(inputQueued)

// unsentRefusal is the code of an effect that an adapter refused before making it: the
// session's conversation since its ready report (#592, #593), or a Grok /new erased
// before Enter (#999).
func unsentRefusal(err error) (string, bool) {
	for _, refusal := range []error{errTurnAfterReady, errHistoryUnread, errInputQueued, errGrokNewUnsent} {
		if errors.Is(err, refusal) {
			return refusal.Error(), true
		}
	}
	return "", false
}

// repeatAfterTurn asks a ready session for a new handoff, because seen, work after its ready
// report, is not in it (#456, #592). A cycle that changed meanwhile is left as it is.
func (s *Store) repeatAfterTurn(ctx context.Context, c cycleRow, seen string) error {
	switch err := s.repeatCycleRequest(ctx, c.ID, c.Revision, seen); {
	case errors.Is(err, errCycleEventLimit):
		_, err = s.endCycle(ctx, c.ID, c.Revision, cycleFailed, "event_limit")
		return err
	case err != nil && !errors.Is(err, ErrCycleChanged) && !errors.Is(err, ErrCapacity):
		return err
	}
	return nil
}

// enterInput records the intent, makes the input and records its receipt. guard adds the
// caller's checks to the intent's transaction; the input's fence holds the cycle to that
// intent. A failed or unreceived input is uncertain: its effect is unknown, and it is never
// sent again.
func (s *Store) enterInput(ctx context.Context, c cycleRow, intent, received string, guard func(*writeTx, cycleRow, int64) error,
	input func(CycleFence) (bool, error)) error {
	c, err := s.advanceCycle(ctx, c.ID, c.Revision, c.State, intent, "", guard, nil)
	if err != nil {
		return err
	}
	ok, err := input(s.cycleFence(c))
	if code, unsent := unsentRefusal(err); intent == cycleClearIntent && unsent {
		// Nothing was entered: the session had a turn after its ready report, holds input that
		// has not started, its record could not rule a turn out, or a Grok /new was erased
		// before Enter. The cycle returns to ready, whose next step asks for a new handoff
		// after a turn, or waits (#592, #593, #999).
		_, err := s.advanceCycle(ctx, c.ID, c.Revision, intent, cycleReady, code, nil, nil)
		return err
	}
	if err != nil || !ok {
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, inputReason(intent, err))
		return err
	}
	_, err = s.advanceCycle(ctx, c.ID, c.Revision, intent, received, "", nil, nil)
	return err
}

// createSuccessor records the clear intent and creates the successor session (#513). The
// created ID is recorded with the receipt, in the same write that enters clear_received, so a
// restart proves that exact session or nothing; a create without its recorded ID is never sent
// again.
func (s *Store) createSuccessor(ctx context.Context, c cycleRow, t CycleTarget, create SessionAdapter) error {
	c, err := s.advanceCycle(ctx, c.ID, c.Revision, c.State, cycleClearIntent, "", pinnedRequester(ctx), nil)
	if err != nil {
		return err
	}
	id, err := create.Create(ctx, t, s.cycleFence(c))
	if code, unsent := unsentRefusal(err); unsent {
		// Nothing was created: the cycle returns to ready, as for a refused clear (#593).
		_, err := s.advanceCycle(ctx, c.ID, c.Revision, cycleClearIntent, cycleReady, code, nil, nil)
		return err
	}
	if err != nil || id == "" || id == c.Epoch || !nativeEpoch.MatchString(id) {
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, inputReason(cycleClearIntent, err))
		return err
	}
	_, err = s.advanceCycle(ctx, c.ID, c.Revision, cycleClearIntent, cycleClearReceived, "", nil, func(n *cycleRow) { n.SuccessorEpoch = id })
	return err
}

// hostlessResult is one worker's harness read or effect for a host-less cycle (#514), for the
// revision and stage that started it.
type hostlessResult struct {
	revision int64
	state    string
	pane     PaneState
	probe    CycleProbe
	epoch    string // NewEpoch's proof, or the created ID in clear_intent
	err      error
}

// stepHostless advances a host-less cycle without a request on the controller's tick: a
// worker reads the harness, or makes the stage's one effect, and publishes its result; a
// later step applies a result of the cycle's current revision and stage through the same
// revision-checked writes. Without a free worker the cycle waits in its stage.
func (s *Store) stepHostless(ctx context.Context, c cycleRow, t CycleTarget, adapter CycleAdapter) error {
	create := adapter.(SessionAdapter)
	if c.State == cycleWaitingPickup {
		return nil // no pane and no dialog: the report completes the cycle
	}
	if c.State == cycleClearReceived {
		// The select records its intent and sends nothing (Select is a no-op for the harness).
		if sent, err := s.selectSuccessor(ctx, c, t, create); !sent || err != nil {
			return err
		}
	}
	value, done := s.cycleWork.take(c.ID)
	r, ok := value.(hostlessResult)
	if !done || !ok || r.revision != c.Revision || r.state != c.State {
		if !s.cycleWork.running(c.ID) {
			s.cycleWork.start(c.ID, func(ctx context.Context, publish func(any)) {
				publish(hostlessWork(ctx, c, t, adapter, s.cycleFence(c)))
			})
		}
		return nil
	}
	now := s.now().UnixMilli()
	switch c.State {
	case cycleClearIntent:
		// The create reads the chosen ID first and sends the same create only after a verified
		// null and a quiet requester; an unreadable harness or a busy requester waits within the
		// stage deadline. An intent's end is uncertain (endCycle); a busy requester's names its code.
		var busy deepSeekNotQuiet
		code, unsent := unsentRefusal(r.err)
		switch {
		case unsent:
			// Nothing was created: the cycle returns to ready, as for a refused clear (#593).
			s.paneSeen.set(c.ID, code)
			_, err := s.advanceCycle(ctx, c.ID, c.Revision, cycleClearIntent, cycleReady, code, nil, nil)
			return err
		case errors.Is(r.err, errDeepSeekConflict):
			_, err := s.endCycle(ctx, c.ID, c.Revision, cycleFailed, "session_conflict")
			return err
		case errors.As(r.err, &busy):
			if now >= c.StageDeadline {
				reason := string(busy)
				if !cycleCode.MatchString(reason) {
					reason = "pane_not_ready"
				}
				_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, reason)
				return err
			}
			s.paneSeen.set(c.ID, string(busy))
			return nil
		case r.err != nil || r.epoch == "":
			if now >= c.StageDeadline {
				_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, "reset_unproven")
				return err
			}
			return nil
		case r.epoch == c.Epoch || !nativeEpoch.MatchString(r.epoch):
			_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, "reset_unproven")
			return err
		}
		s.paneSeen.set(c.ID, "")
		_, err := s.advanceCycle(ctx, c.ID, c.Revision, cycleClearIntent, cycleClearReceived, "", nil, func(n *cycleRow) { n.SuccessorEpoch = r.epoch })
		return err
	case cycleClearReceived:
		if r.err == nil && r.epoch != "" && r.epoch == c.SuccessorEpoch && nativeEpoch.MatchString(r.epoch) {
			_, err := s.advanceCycle(ctx, c.ID, c.Revision, c.State, cycleResetVerified, "", nil, nil)
			return err
		}
		if now >= c.StageDeadline {
			_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, "reset_unproven")
			return err
		}
		return nil
	}
	// ready or reset_verified: the quiet point, the probe and, after the reset, the epoch.
	if r.err != nil {
		s.paneSeen.set(c.ID, inspectSeen(r.err))
		return nil
	}
	if !r.pane.Idle {
		if r.pane.Seen == "" || !cycleCode.MatchString(r.pane.Seen) {
			r.pane.Seen = "pane_not_ready"
		}
		s.paneSeen.set(c.ID, r.pane.Seen)
		if r.pane.Seen == turnAfterReady && c.State == cycleReady {
			// A turn after the ready report is not in its handoff: ask for a new one (#593).
			return s.repeatAfterTurn(ctx, c, r.pane.Seen)
		}
		return nil
	}
	s.paneSeen.set(c.ID, "")
	if _, err := s.verifyArtifact(ctx, c, c.Artifact); err != nil {
		if c.State == cycleReady {
			_, err = s.advanceCycle(ctx, c.ID, c.Revision, c.State, cycleWaitingReady, "artifact_changed", nil, func(n *cycleRow) {
				n.Artifact, n.ArtifactDev, n.ArtifactIno, n.ArtifactSize, n.ArtifactMtime = "", 0, 0, 0, 0
			})
		} else {
			_, err = s.endCycle(ctx, c.ID, c.Revision, cycleFailed, "artifact_changed")
		}
		return err
	}
	if r.probe.Reason != "" {
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleFailed, r.probe.Reason)
		return err
	}
	if c.State == cycleReady {
		// The intent is recorded here; the next step's worker makes the create.
		_, err := s.advanceCycle(ctx, c.ID, c.Revision, c.State, cycleClearIntent, "", pinnedRequester(ctx), nil)
		return err
	}
	if r.epoch != c.SuccessorEpoch {
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleFailed, "epoch_changed")
		return err
	}
	return s.startPickup(ctx, c, t, adapter.(AsyncPickupAdapter))
}

// hostlessWork is a host-less cycle's worker for its stage: the quiet point and the probe in
// ready and reset_verified (with the epoch there), the create in clear_intent, the epoch in
// clear_received.
func hostlessWork(ctx context.Context, c cycleRow, t CycleTarget, adapter CycleAdapter, fence CycleFence) hostlessResult {
	r := hostlessResult{revision: c.Revision, state: c.State}
	switch c.State {
	case cycleClearIntent:
		r.epoch, r.err = adapter.(SessionAdapter).Create(ctx, t, fence)
	case cycleClearReceived:
		r.epoch, r.err = adapter.NewEpoch(ctx, t)
	default:
		if r.pane, r.err = adapter.Inspect(ctx, t, fence); r.err != nil || !r.pane.Idle {
			return r
		}
		r.probe = adapter.Probe(ctx, t)
		if r.probe.Reason == "" && c.State == cycleResetVerified {
			r.epoch, r.err = adapter.NewEpoch(ctx, t)
		}
	}
	return r
}

// selectReason is the reason of the same-state clear_received event that records the
// select's intent (#513).
const selectReason = "select_sent"

// selectSuccessor shows the created session in the pane once: its intent is recorded first,
// so a restart never selects again. It reports whether the select was sent before this step,
// so that the reset's proof can be read. A select that the adapter refused before sending it
// returns the cycle to ready, which keeps the created session (#593): that return, a ready
// event after the intent, is the durable proof that the intent was not sent, so the next
// create's select is sent once again. Any other intent may have been sent and is never sent
// again.
func (s *Store) selectSuccessor(ctx context.Context, c cycleRow, t CycleTarget, create SessionAdapter) (bool, error) {
	if c.SuccessorEpoch == "" {
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, "reset_unproven")
		return false, err
	}
	var sent int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM context_cycle_events WHERE cycle_id=? AND stage=? AND reason=? AND ordinal>
		COALESCE((SELECT MAX(ordinal) FROM context_cycle_events WHERE cycle_id=? AND stage=?),0) LIMIT 1`,
		c.ID, cycleClearReceived, selectReason, c.ID, cycleReady).Scan(&sent)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	c, err = s.advanceCycle(ctx, c.ID, c.Revision, cycleClearReceived, cycleClearReceived, selectReason, pinnedRequester(ctx), nil)
	if err != nil {
		return false, err
	}
	ok, err := create.Select(ctx, t, s.cycleFence(c))
	if code, unsent := unsentRefusal(err); unsent {
		_, err := s.advanceCycle(ctx, c.ID, c.Revision, cycleClearReceived, cycleReady, code, nil, nil)
		return false, err
	}
	if err != nil || !ok {
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, inputReason("select", err))
		return false, err
	}
	return false, nil
}

// startPickup records the pickup intent and sends the pickup from a worker, which then reads
// its receipt back (#513). Without a free worker the cycle waits in its stage, with nothing
// recorded.
func (s *Store) startPickup(ctx context.Context, c cycleRow, t CycleTarget, async AsyncPickupAdapter) error {
	if !s.cycleWork.free() {
		return nil
	}
	c, err := s.advanceCycle(ctx, c.ID, c.Revision, c.State, cyclePickupIntent, "", nil, nil)
	if err != nil {
		return err
	}
	t.State, t.pickupAt = c.State, c.UpdatedAt
	fence := s.cycleFence(c)
	// A worker that cannot start sends nothing: a later step reads that no receipt exists.
	s.cycleWork.start(c.ID, func(ctx context.Context, publish func(any)) {
		sent := make(chan struct{})
		go func() {
			defer close(sent)
			async.SendPickup(ctx, t, fence)
		}()
		publish(awaitReceipt(ctx, async, t, sent))
		<-sent
	})
	return nil
}

var (
	// cycleReceiptPoll is the pause between a worker's receipt reads; cycleReceiptBound bounds
	// the reads after the request started (#513).
	cycleReceiptPoll  = 250 * time.Millisecond
	cycleReceiptBound = 30 * time.Second
)

// awaitReceipt reads an asynchronous pickup's receipt until it is there, or until a read made
// after the request ended (sent closed; nil after a restart, which sent nothing) shows that it
// is not. A failed read is tried again within cycleReceiptBound.
func awaitReceipt(ctx context.Context, async AsyncPickupAdapter, t CycleTarget, sent <-chan struct{}) bool {
	deadline := time.Now().Add(cycleReceiptBound)
	for {
		ended := sent == nil
		if !ended {
			select {
			case <-sent:
				ended = true
			default:
			}
		}
		received, err := async.PickupReceipt(ctx, t)
		if err == nil && (received || ended) {
			return received
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(cycleReceiptPoll):
		}
	}
}

// pickupReceipt applies an asynchronous pickup's receipt, which its worker read: with it the
// cycle waits for the report; without it the pickup is uncertain and is never sent again. A
// restarted daemon has no worker and no result: a worker reads the receipt back, sending
// nothing. The step itself makes no request, so a slow server delays no other cycle.
func (s *Store) pickupReceipt(ctx context.Context, c cycleRow, t CycleTarget, async AsyncPickupAdapter) error {
	received, published := s.cycleWork.result(c.ID)
	switch {
	case published && received:
		_, err := s.advanceCycle(ctx, c.ID, c.Revision, cyclePickupIntent, cycleWaitingPickup, "", nil, nil)
		return err
	case published:
		_, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, "pickup_unreceipted")
		return err
	case !s.cycleWork.running(c.ID):
		s.cycleWork.start(c.ID, func(ctx context.Context, publish func(any)) { publish(awaitReceipt(ctx, async, t, nil)) })
	}
	return nil
}

// recordDisplay records, once, a current view of the pane that shows the successor and no
// other session (#513), and reports whether it did.
func (s *Store) recordDisplay(ctx context.Context, c cycleRow, t CycleTarget, display DisplayAdapter) (bool, error) {
	if shown, err := pickupDisplayed(ctx, s.db, c.ID); err != nil || shown {
		return false, err
	}
	if shown, foreign, err := display.PickupDisplay(ctx, t); err != nil || !shown || foreign {
		return false, nil
	}
	_, err := s.advanceCycle(ctx, c.ID, c.Revision, cycleWaitingPickup, cycleWaitingPickup, pickupDisplayedReason, nil, nil)
	return err == nil, err
}

// displayWait bounds the pickup report's reads of the pane: the report call's own tool-call
// row renders while the call runs (#513).
var displayWait = 2 * time.Second

// displayProof is the pane's and the server's proof for a DisplayAdapter's pickup report
// (#513): a current view that shows the successor and no other session, read again for at
// most displayWait, and the successor's replies from the model that the pickup asked for. A
// recorded earlier view proves nothing about the current one. A known other model ends the
// cycle uncertain.
func (s *Store) displayProof(ctx context.Context, c cycleRow, display DisplayAdapter) error {
	t := s.cycleTarget(ctx, c)
	// The reads end at the stage's and the cycle's deadlines too, which they never extend.
	limit := min(c.StageDeadline, c.CycleDeadline)
	read, cancel := context.WithTimeout(ctx, time.Duration(limit-s.now().UnixMilli())*time.Millisecond)
	defer cancel()
	// The pane's reads also end at displayWait, and a view read after it is too late to count.
	view, stop := context.WithTimeout(read, displayWait)
	defer stop()
	for {
		shown, foreign, err := display.PickupDisplay(view, t)
		if view.Err() != nil || s.now().UnixMilli() >= limit || err == nil && foreign {
			return ErrCycleDisplay
		}
		if err == nil && shown {
			break
		}
		select {
		case <-view.Done():
			return ErrCycleDisplay
		case <-time.After(100 * time.Millisecond):
		}
	}
	matched, err := display.PickupModel(read, t)
	if err != nil {
		return err
	}
	if !matched {
		if _, err := s.endCycle(ctx, c.ID, c.Revision, cycleUncertain, "model_changed"); err != nil {
			return err
		}
		return ErrCycleModel
	}
	return nil
}

// maxCycleWorkers bounds the asynchronous pickups that run at once (#513).
const maxCycleWorkers = 4

// cycleWorkers runs the asynchronous pickups (#513): one per cycle and at most
// maxCycleWorkers at a time, each under a context that the daemon's Close cancels before it
// waits for them. A worker publishes its receipt result, which stays until its cycle ends.
type cycleWorkers struct {
	mu      sync.Mutex
	wg      sync.WaitGroup
	ctx     context.Context
	cancel  context.CancelFunc
	active  map[string]bool
	results map[string]any
	stopped bool
}

// free reports whether a worker can start.
func (w *cycleWorkers) free() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return !w.stopped && len(w.active) < maxCycleWorkers
}

// running reports whether the cycle's worker runs.
func (w *cycleWorkers) running(id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.active[id]
}

// result returns the receipt result that the cycle's worker published.
func (w *cycleWorkers) result(id string) (received, published bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	value, published := w.results[id]
	received, receipt := value.(bool)
	return received, published && receipt
}

// take returns and forgets the result that the cycle's worker published, once it returned.
func (w *cycleWorkers) take(id string) (any, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	value, published := w.results[id]
	if !published || w.active[id] {
		return nil, false
	}
	delete(w.results, id)
	return value, true
}

// keep forgets the results of every cycle that is not in active.
func (w *cycleWorkers) keep(active []cycleRow) {
	w.mu.Lock()
	defer w.mu.Unlock()
	ids := map[string]bool{}
	for _, c := range active {
		ids[c.ID] = true
	}
	for id := range w.results {
		if !ids[id] && !w.active[id] {
			delete(w.results, id)
		}
	}
}

// start runs one worker for the cycle, unless one runs or none is free or the workers stopped.
// The worker publishes its result once; a later publish changes nothing.
func (w *cycleWorkers) start(id string, run func(context.Context, func(any))) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped || w.active[id] || len(w.active) >= maxCycleWorkers {
		return false
	}
	if w.ctx == nil {
		w.ctx, w.cancel = context.WithCancel(context.Background())
		w.active, w.results = map[string]bool{}, map[string]any{}
	}
	w.active[id] = true
	w.wg.Add(1)
	publish := func(value any) {
		w.mu.Lock()
		defer w.mu.Unlock()
		if _, done := w.results[id]; !done {
			w.results[id] = value
		}
	}
	go func() {
		defer w.wg.Done()
		defer func() {
			w.mu.Lock()
			delete(w.active, id)
			w.mu.Unlock()
		}()
		run(w.ctx, publish)
	}()
	return true
}

// stop cancels the workers and waits until each one returned.
func (w *cycleWorkers) stop() {
	w.mu.Lock()
	w.stopped = true
	if w.cancel != nil {
		w.cancel()
	}
	w.mu.Unlock()
	w.wg.Wait()
}

// cycleFence holds an input to the cycle as c records it: in one read transaction, the cycle
// is still at c's revision and stage, before its deadlines, under the admitting Enable.
func (s *Store) cycleFence(c cycleRow) CycleFence {
	return func(ctx context.Context) error {
		tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return err
		}
		defer tx.Rollback()
		current, err := scanCycle(tx.QueryRowContext(ctx, `SELECT `+cycleColumns+` FROM context_cycles WHERE cycle_id=?`, c.ID))
		if err != nil {
			return err
		}
		now := s.now().UnixMilli()
		if current.Revision != c.Revision || current.State != c.State || now >= current.StageDeadline || now >= current.CycleDeadline {
			return ErrCycleChanged
		}
		if ok, err := cycleEnabled(ctx, tx, current); err != nil || !ok {
			if err == nil {
				err = ErrCycleChanged
			}
			return err
		}
		// A host-less cycle's input also stops when its requester no longer holds the address or
		// registered another harness target (#514).
		if _, hostless := cycleAdapterOf(current.Family).(HostlessAdapter); hostless {
			var holder string
			if err := tx.QueryRowContext(ctx, `SELECT holder_id FROM names WHERE kind='alias' AND name=? AND family=?`,
				current.Address, current.Family).Scan(&holder); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			ok, err := hostlessTargets(ctx, tx, current.ID, Key{current.Family, current.SessionID})
			if err != nil {
				return err
			}
			if !ok || holder != current.SessionID {
				return ErrCycleChanged
			}
		}
		// A compaction's input also stops when the session's mode or threshold changed (#509).
		if current.Mode == ContextNativeCompaction {
			if ok, err := s.compactionPolicyHolds(ctx, tx, current); err != nil || !ok {
				if err == nil {
					err = ErrCycleChanged
				}
				return err
			}
		}
		return nil
	}
}

// cycleTarget is c's target with the koinon-pickup skill and the store's host tools. The
// tools run the session's recorded tmux, read now: it is a tool path, not part of the pinned
// identity (#418).
func (s *Store) cycleTarget(ctx context.Context, c cycleRow) CycleTarget {
	t := c.target()
	var executable string
	// A session row that cannot be read leaves "": tmux from PATH.
	_ = s.db.QueryRowContext(ctx, `SELECT tmux_path,directory FROM sessions WHERE family=? AND id=?`, c.Family, c.SessionID).Scan(&executable, &t.Directory)
	t.tools = s.hostTools(executable)
	if c.Family == "agy" || c.Family == "grok" {
		t.witnesses = s.agyWitness.of(c.ID)
		t.observedEpoch = s.contextEvidence(Key{c.Family, c.SessionID}).Epoch
		t.stateRoot = s.root
	}
	if c.Family == "deepseek" {
		// The requester's harness, which also hosts the created successor, and the pin (#514).
		var raw []byte
		var target wakeTarget
		if s.db.QueryRowContext(ctx, `SELECT wake_target FROM sessions WHERE family=? AND id=?`, c.Family, c.SessionID).Scan(&raw) == nil &&
			json.Unmarshal(raw, &target) == nil && target.DSHURL != "" && target.DSHCredentials != "" {
			t.deepSeek = &target
		}
		if c.ID != "" {
			_ = s.db.QueryRowContext(ctx, `SELECT adapter_pin FROM context_cycles WHERE cycle_id=?`, c.ID).Scan(&t.pin)
		}
	}
	if c.Family == "opencode" || c.Family == "deepseek" {
		// The pickup's intent time, from which the message or request ID derives (#513, #514).
		var at sql.NullInt64
		if s.db.QueryRowContext(ctx, `SELECT MAX(at) FROM context_cycle_events WHERE cycle_id=? AND stage=?`, c.ID, cyclePickupIntent).Scan(&at) == nil && at.Valid {
			t.pickupAt = at.Int64
		}
	}
	if c.Family == "opencode" {
		// The requester's launched server, which also hosts the created successor (#513).
		var raw []byte
		var wake struct {
			LaunchID string `json:"launch_id"`
		}
		if s.db.QueryRowContext(ctx, `SELECT wake_target FROM sessions WHERE family=? AND id=?`, c.Family, c.SessionID).Scan(&raw) == nil &&
			json.Unmarshal(raw, &wake) == nil {
			if target, err := s.openCodeTarget(ctx, wake.LaunchID); err == nil {
				t.openCode = &target
			}
		}
	}
	t.Pickup = pickupSkillEntry()
	if c.Family == "deepseek" {
		t.Pickup = deepSeekPickupEntry()
	}
	var held int
	t.Holds = s.db.QueryRowContext(ctx, `SELECT 1 FROM names WHERE kind='alias' AND family=? AND holder_id=? LIMIT 1`, c.Family, c.SessionID).Scan(&held) == nil
	switch c.State {
	case cycleReady, cycleClearIntent, cycleClearReceived:
		// The ready report's own event has no reason; a resolved dialog's is prompt_resolved
		// (#456), and a return from a refused input names its code (#592, #593). An unreadable
		// event compares with the cycle's start, which never misses work. The clear's stages
		// keep the report, so that their last reads before an effect compare with it (#593).
		// Each stage event takes the next ordinal and the next revision, so the report answered
		// the revision before its event's ordinal.
		var at, ordinal sql.NullInt64
		err := s.db.QueryRowContext(ctx, `SELECT at,ordinal FROM context_cycle_events WHERE cycle_id=? AND stage=? AND reason=''
			ORDER BY ordinal DESC LIMIT 1`, c.ID, cycleReady).Scan(&at, &ordinal)
		t.ReadyAt = c.CreatedAt
		if err == nil && at.Valid && ordinal.Valid {
			t.ReadyAt, t.ReadyRevision = at.Int64, ordinal.Int64-1
		}
	}
	if _, creates := cycleAdapterOf(c.Family).(SessionAdapter); creates && (c.State == cycleReady || c.State == cycleWaitingReady || c.State == cycleClearIntent) {
		// A created session that no select showed is kept for the next create, not shown as the
		// successor before the reset (#593).
		t.keptSuccessor, t.SuccessorEpoch = c.SuccessorEpoch, ""
	}
	return t
}

// paneHeldByCycle reports whether an unfinished cycle owns the target session's pane, so
// its ordinary wake waits without being marked delivered. A host-less cycle (#514) holds only
// its own requester's wake: a prompt queued in it would end its quiet point.
func (s *Store) paneHeldByCycle(ctx context.Context, target Key) (bool, error) {
	var held int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM context_cycles c JOIN sessions s ON s.family=? AND s.id=?
		WHERE c.state IN ('ready','bootstrap_intent','bootstrap_verified','clear_intent','clear_received','reset_verified','pickup_intent',
			'waiting_pickup','waiting_prompt','prompt_intent','compact_intent','compact_sent')
		AND (c.host_start>0 AND c.host_pid=s.host_pid AND c.host_start=s.host_start AND c.tmux_socket=s.tmux_socket AND c.tmux_pane=s.tmux_pane
			OR c.host_start=0 AND c.family=s.family AND c.session_id=s.id)`,
		target.Family, target.ID).Scan(&held)
	return held > 0, err
}

// trimCycles removes finished cycles past the retention and beyond the newest
// maxTerminalCycles, with their events and refused ready reports. Unfinished cycles and their credits stay.
func (s *Store) trimCycles(ctx context.Context) error {
	ctx = noAudit(ctx)
	tx, err := s.begin(ctx, control)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cutoff := s.now().Add(-terminalCycleRetention).UnixMilli()
	selected := `SELECT cycle_id FROM context_cycles WHERE finished_at>0 AND (finished_at<? OR cycle_id IN
		(SELECT cycle_id FROM context_cycles WHERE finished_at>0 ORDER BY finished_at DESC, cycle_id LIMIT -1 OFFSET ?))`
	if _, err := tx.ExecContext(ctx, `DELETE FROM context_cycle_events WHERE cycle_id IN (`+selected+`)`, cutoff, maxTerminalCycles); err != nil {
		return tx.fail(err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM context_cycle_refusals WHERE cycle_id IN (`+selected+`)`, cutoff, maxTerminalCycles); err != nil {
		return tx.fail(err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM context_cycles WHERE cycle_id IN (`+selected+`)`, cutoff, maxTerminalCycles); err != nil {
		return tx.fail(err)
	}
	return tx.Commit()
}

const (
	cycleActiveDefault = time.Second
	cycleIdleDefault   = 60 * time.Second
	cycleTrimInterval  = 5 * time.Minute
)

func (s *Store) signalCycle() {
	if s == nil || s.cycleSignal == nil {
		return
	}
	select {
	case s.cycleSignal <- struct{}{}:
	default:
	}
}

func (s *Store) cycleIntervals() (active, idle time.Duration) {
	active, idle = s.cycleActiveInterval, s.cycleIdleInterval
	if active <= 0 {
		active = cycleActiveDefault
	}
	if idle <= 0 {
		idle = cycleIdleDefault
	}
	return active, idle
}

func (d *Daemon) maintainCycles() {
	defer d.wg.Done()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-d.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	activeInterval, idleInterval := d.store.cycleIntervals()
	timer := time.NewTimer(idleInterval)
	defer timer.Stop()
	lastTrim := time.Time{}
	for {
		err := d.store.cycleStep(ctx)
		now := d.store.now()
		if lastTrim.IsZero() || now.Sub(lastTrim) >= cycleTrimInterval {
			_ = d.store.trimCycles(ctx)
			lastTrim = now
		}
		wait := idleInterval
		if err != nil || d.store.activeCycles.Load() {
			wait = activeInterval
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(wait)
		select {
		case <-ctx.Done():
			return
		case <-d.store.cycleSignal:
		case <-timer.C:
		}
	}
}

// cycleActionKey marks a dashboard action whose audit record joins its cycle transition.
type cycleActionKey struct{}

func (s *Store) cycleTargetFromPage(ctx context.Context, c cycleRow, page *dashboardCycles) CycleTarget {
	k := Key{c.Family, c.SessionID}
	sess, hasSess := page.sessions[k]
	if !hasSess {
		return s.cycleTarget(ctx, c)
	}
	t := c.target()
	pin := page.pins[k]
	t.Directory = sess.Directory
	t.tools = s.hostTools(pin.tmuxPath)
	if c.Family == "agy" || c.Family == "grok" {
		t.witnesses = s.agyWitness.of(c.ID)
		t.observedEpoch = s.contextEvidence(k).Epoch
		t.stateRoot = s.root
	}
	if c.Family == "deepseek" {
		if len(sess.WakeTarget) > 0 {
			var target wakeTarget
			if json.Unmarshal(sess.WakeTarget, &target) == nil && target.DSHURL != "" && target.DSHCredentials != "" {
				t.deepSeek = &target
			}
		}
		if c.ID != "" {
			t.pin = page.adapterPins[c.ID]
		}
	}
	if (c.Family == "opencode" || c.Family == "deepseek") && c.ID != "" {
		for _, ev := range page.events[c.ID] {
			if ev.Stage == cyclePickupIntent && ev.At > t.pickupAt {
				t.pickupAt = ev.At
			}
		}
	}
	if c.Family == "opencode" && len(sess.WakeTarget) > 0 {
		var wake struct {
			LaunchID string `json:"launch_id"`
		}
		if json.Unmarshal(sess.WakeTarget, &wake) == nil && wake.LaunchID != "" {
			if target, ok := page.openCodeTargets[wake.LaunchID]; ok {
				cp := target
				t.openCode = &cp
			}
		}
	}
	t.Pickup = pickupSkillEntry()
	if c.Family == "deepseek" {
		t.Pickup = deepSeekPickupEntry()
	}
	t.Holds = pin.holdsAlias
	switch c.State {
	case cycleReady, cycleClearIntent, cycleClearReceived:
		t.ReadyAt = c.CreatedAt
		var maxOrdinal int64
		for _, ev := range page.events[c.ID] {
			if ev.Stage == cycleReady && ev.Reason == "" && ev.Ordinal >= maxOrdinal {
				maxOrdinal = ev.Ordinal
				t.ReadyAt, t.ReadyRevision = ev.At, ev.Ordinal-1
			}
		}
	}
	if _, creates := cycleAdapterOf(c.Family).(SessionAdapter); creates && (c.State == cycleReady || c.State == cycleWaitingReady || c.State == cycleClearIntent) {
		t.keptSuccessor, t.SuccessorEpoch = c.SuccessorEpoch, ""
	}
	return t
}

// CycleDialogOf reads the dialog that a waiting cycle's pane shows, for the dashboard. It
// sends nothing.
func (s *Store) CycleDialogOf(ctx context.Context, id string) (CycleDialog, error) {
	c, err := scanCycle(s.db.QueryRowContext(ctx, `SELECT `+cycleColumns+` FROM context_cycles WHERE cycle_id=?`, id))
	if err != nil || c.State != cycleWaitingPrompt {
		return CycleDialog{}, ErrCycleChanged
	}
	adapter := cycleAdapterOf(c.Family)
	if adapter == nil || adapter.Answerable(cyclePrompt(c)) {
		return CycleDialog{}, ErrCycleChanged
	}
	return adapter.Dialog(ctx, s.cycleTarget(ctx, c))
}

func (s *Store) cycleDialogFromPage(ctx context.Context, c cycleRow, page *dashboardCycles) (CycleDialog, error) {
	if c.State != cycleWaitingPrompt {
		return CycleDialog{}, ErrCycleChanged
	}
	adapter := cycleAdapterOf(c.Family)
	if adapter == nil || adapter.Answerable(cyclePrompt(c)) {
		return CycleDialog{}, ErrCycleChanged
	}
	return adapter.Dialog(ctx, s.cycleTargetFromPage(ctx, c, page))
}

// AnswerCycleDialog applies the maintainer's option to a dialog that the adapter does not
// answer itself, only while the cycle is at revision and its pane shows the same dialog
// (digest). Its intent is recorded first, with the action's audit record; an unproven answer
// is uncertain and is never entered again.
func (s *Store) AnswerCycleDialog(ctx context.Context, id string, revision int64, digest, option string) error {
	c, err := scanCycle(s.db.QueryRowContext(ctx, `SELECT `+cycleColumns+` FROM context_cycles WHERE cycle_id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrCycleNotFound
	}
	if err != nil {
		return err
	}
	adapter := cycleAdapterOf(c.Family)
	if c.State != cycleWaitingPrompt || c.Revision != revision || adapter == nil || adapter.Answerable(cyclePrompt(c)) {
		return ErrCycleChanged
	}
	t := s.cycleTarget(ctx, c)
	s.wake.mu.Lock()
	defer s.wake.mu.Unlock()
	// Keep this lock. The controller ends a prompt_intent it observes, so a released
	// read-back would record the answer as unreceipted. The wait below stays inside
	// the API write timeout (#999).
	if dialog, err := adapter.Dialog(ctx, t); err != nil || dialog.Digest != digest {
		return ErrCycleDialogChanged
	}
	c, err = s.advanceCycle(context.WithValue(ctx, cycleActionKey{}, true), id, revision, cycleWaitingPrompt, cyclePromptIntent, "maintainer_option", nil, nil)
	if err != nil {
		return err
	}
	chooseCtx := ctx
	if c.Family == "grok" {
		// Grok's own read-back is 10 seconds. Bound only that answer so it stays
		// inside the API write timeout. Other families keep their own waits (#999).
		var cancel context.CancelFunc
		chooseCtx, cancel = context.WithTimeout(ctx, grokChoiceWait)
		defer cancel()
	}
	answered, err := adapter.Choose(chooseCtx, t, digest, option, s.cycleFence(c))
	if errors.Is(err, ErrCycleDialogChanged) {
		// Choose found another dialog before any key: nothing was entered, so the cycle
		// waits again for a response to the dialog that shows now.
		if _, err := s.advanceCycle(ctx, id, c.Revision, cyclePromptIntent, cycleWaitingPrompt, "native_dialog", nil, nil); err != nil {
			return err
		}
		return ErrCycleDialogChanged
	}
	if err != nil || !answered {
		_, endErr := s.endCycle(ctx, id, c.Revision, cycleUncertain, "prompt_unanswered")
		if err == nil {
			err = endErr
		}
		return err
	}
	to, change := promptReturn(c)
	_, err = s.advanceCycle(ctx, id, c.Revision, cyclePromptIntent, to, "prompt_answered", nil, change)
	if errors.Is(err, ErrCycleChanged) {
		// The approved call can be the pickup report itself, which completes the cycle
		// before the return to its stage is recorded: the answer was received.
		if now, rerr := scanCycle(s.db.QueryRowContext(ctx, `SELECT `+cycleColumns+` FROM context_cycles WHERE cycle_id=?`, id)); rerr == nil && now.State == cycleComplete {
			return nil
		}
	}
	return err
}

// inputReason is the fixed reason of an input that did not complete: the adapter's step code
// when it names one, else the intent left unreceived.
func inputReason(intent string, err error) string {
	var refusal Refusal
	switch {
	case errors.As(err, &refusal):
		return refusal.Code
	case err != nil && cycleCode.MatchString(err.Error()):
		return err.Error()
	}
	return intent + "_unreceived"
}
