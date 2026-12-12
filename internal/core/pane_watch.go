package core

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// paneAlertKind is the system_kind of a daemon-emitted pane alert message (#892).
const paneAlertKind = "pane_alert"

const (
	paneAlertPermission      = "permission_prompt"
	paneAlertLimitDialog     = "limit_or_model_dialog"
	paneAlertUnsentInput     = "unsent_input"
	paneAlertUnchangedOutput = "unchanged_output"
)

const (
	paneWatchInterval              = 5 * time.Second
	claudePaneFallbackInterval     = 60 * time.Second
	paneProofCacheTTL              = 60 * time.Second
	paneUnsentConfirmTicks         = 2
	paneStallThreshold             = 5 * time.Minute
	permissionPromptReminderWindow = 5 * time.Minute
	permissionPromptMaxLines       = 8
	permissionPromptMaxRunes       = 400
)

type paneAlertKey struct {
	recipient Key
	member    Key
	kind      string
}

type paneRecipientMemberKey struct {
	recipient Key
	member    Key
}

type paneUnsentSeen struct {
	digest string
	count  int
}

type paneStallSeen struct {
	checksum string
	since    time.Time
}

type paneProofSeen struct {
	hostPID   int64
	hostStart int64
	socket    string
	pane      string
	at        time.Time
}

// paneWatchState holds in-memory deduplication, unsent-input debounce, and unchanged-output timers
// for the daemon's host-side team pane watcher (#892).
type paneWatchState struct {
	mu             sync.Mutex
	active         map[paneAlertKey]paneAlertSeen
	idlePending    map[paneRecipientMemberKey]string
	unsent         map[Key]paneUnsentSeen
	stall          map[Key]paneStallSeen
	proofs         map[Key]paneProofSeen
	lastCapture    map[Key]time.Time
	recipientFn    func(ctx context.Context, repo string) (Key, bool)
	alertGate      func()
	stallThreshold time.Duration
}

type paneObservation struct {
	permissionPrompt    string
	permissionClipped   bool
	permissionCollapsed bool
	limitDialog         string
	unsentInput         string
	busy                bool
	checksum            string
}

type watchedMember struct {
	key        Key
	peer       string
	address    string
	holdsAddr  bool
	repository string
	socket     string
	pane       string
	executable string
	hostPID    int64
	hostStart  int64
	wakeTarget string
}

// paneAlertRecipients returns the active inbox recipients that receive pane_alert notices
// for repo (#892). Kept isolated behind one function so recipient routing stays centralized.
func (s *Store) paneAlertRecipients(ctx context.Context, repo string) []Key {
	s.paneWatch.mu.Lock()
	fn := s.paneWatch.recipientFn
	s.paneWatch.mu.Unlock()
	if fn != nil {
		if k, ok := fn(ctx, repo); ok {
			return []Key{k}
		}
		return nil
	}
	return s.teamMonitorRecipients(ctx, repo)
}

// paneRosterRecipients returns the subscribers in recipients that stored member.
// A test recipient override is returned unchanged.
func (s *Store) paneRosterRecipients(recipients []Key, member watchedMember) []Key {
	s.paneWatch.mu.Lock()
	override := s.paneWatch.recipientFn != nil
	s.paneWatch.mu.Unlock()
	if override {
		return recipients
	}
	var watched []Key
	for _, recipient := range recipients {
		if s.subscriberWatchesMember(recipient, member) {
			watched = append(watched, recipient)
		}
	}
	return watched
}

func (s *Store) paneStallLimit() time.Duration {
	s.paneWatch.mu.Lock()
	d := s.paneWatch.stallThreshold
	s.paneWatch.mu.Unlock()
	if d > 0 {
		return d
	}
	return paneStallThreshold
}

func paneWatchReportsByHook(family string) bool {
	return family == "claude"
}

func (s *Store) hasPaneAlertRecipients() bool {
	s.paneWatch.mu.Lock()
	hasFn := s.paneWatch.recipientFn != nil
	s.paneWatch.mu.Unlock()
	if hasFn {
		return true
	}
	s.monitor.mu.Lock()
	hasSubs := len(s.monitor.teamSubs) > 0
	s.monitor.mu.Unlock()
	return hasSubs
}

// maintainPaneWatch runs the host-side pane watcher on paneWatchInterval until the daemon
// stops. It never wakes a model on a timer: a wake happens only when a new pane alert is
// inserted into the coordinator's inbox (#892).
func (d *Daemon) maintainPaneWatch() {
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
	interval := d.store.paneWatchInterval
	if interval <= 0 {
		interval = paneWatchInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		d.store.paneWatchStep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// paneWatchStep inspects every active tmux-backed member pane in repositories that have a
// pane-alert recipient and emits deduplicated pane_alert messages on new conditions.
func (s *Store) paneWatchStep(ctx context.Context) {
	if !s.hasPaneAlertRecipients() {
		return
	}
	now := s.now()
	members, err := s.activeWatchedMembers(ctx, now.UnixMilli())
	if err != nil {
		return
	}
	activeSet := make(map[Key]bool, len(members))
	byRepo := map[string][]watchedMember{}
	for _, m := range members {
		activeSet[m.key] = true
		byRepo[m.repository] = append(byRepo[m.repository], m)
	}
	s.prunePaneWatch(activeSet)

	inCycle := s.activeCycleMembers(ctx)
	s.paneWatch.mu.Lock()
	hasOverride := s.paneWatch.recipientFn != nil
	s.paneWatch.mu.Unlock()
	var sharedRecipients []Key
	if !hasOverride {
		sharedRecipients = s.teamMonitorRecipients(ctx, "")
		if len(sharedRecipients) == 0 {
			return
		}
	}
	for repo, team := range byRepo {
		recipients := sharedRecipients
		if hasOverride {
			recipients = s.paneAlertRecipients(ctx, repo)
			if len(recipients) == 0 {
				continue
			}
		}
		for _, member := range team {
			var targets []Key
			for _, r := range recipients {
				if !isPaneAlertRecipient(member, r) {
					targets = append(targets, r)
				}
			}
			if len(targets) == 0 {
				s.clearMemberPaneWatch(member.key)
				continue
			}
			roster := s.paneRosterRecipients(targets, member)
			if len(roster) == 0 {
				s.clearMemberPaneWatch(member.key)
				continue
			}
			hookFamily := paneWatchReportsByHook(member.key.Family)
			if hookFamily && !s.shouldCaptureHookFallback(member.key, now) {
				continue
			}
			raw, err := s.captureWatchedPane(ctx, member)
			if err != nil {
				continue
			}
			if hookFamily {
				s.recordHookFallbackCapture(member.key, now)
			}
			obs := classifyPaneScreen(member.key.Family, raw)
			if inCycle[member.key] {
				s.updatePaneDialog(ctx, now, roster, member, paneAlertPermission, obs.permissionPrompt, obs.permissionClipped, obs.permissionCollapsed)
				s.updatePaneDialog(ctx, now, roster, member, paneAlertLimitDialog, obs.limitDialog, false, false)
				s.clearUnsent(member.key)
				s.clearPaneAlert(member.key, paneAlertUnsentInput)
				s.clearStall(member.key)
				s.clearPaneAlert(member.key, paneAlertUnchangedOutput)
				continue
			}
			if !obs.busy && obs.permissionPrompt == "" && obs.limitDialog == "" {
				session := Session{Family: member.key.Family, ID: member.key.ID, State: "active", WakeTarget: json.RawMessage(member.wakeTarget)}
				view := s.sessionObservations(ctx, session)["activity"]
				obs.busy = view.Value != nil && view.Value.State == "busy"
			}
			s.evaluatePaneAlerts(ctx, now, roster, roster, member, obs)
		}
	}
}

// ReportHookPaneAlert feeds a hook-reported permission or dialog wait into the same
// deduplicated alert pipeline used by the daemon pane watcher (#892).
func (s *Store) ReportHookPaneAlert(ctx context.Context, memberKey Key, kind, excerpt, eventID string) error {
	if kind != paneAlertPermission && kind != paneAlertLimitDialog {
		return ErrInvalid
	}
	excerpt = strings.TrimSpace(excerpt)
	if excerpt == "" || len(eventID) > 64 {
		return ErrInvalid
	}
	now := s.now()
	member, found, err := s.activeHookMember(ctx, now.UnixMilli(), memberKey)
	if err != nil {
		return err
	}
	if !found {
		return ErrMissing
	}
	recipients := s.paneAlertRecipients(ctx, member.repository)
	var targets []Key
	for _, r := range recipients {
		if !isPaneAlertRecipient(member, r) {
			targets = append(targets, r)
		}
	}
	if len(targets) == 0 {
		return nil
	}
	targets = s.paneRosterRecipients(targets, member)
	if len(targets) == 0 {
		return nil
	}
	// When the member has a pane and the dialog is already visible, use the same identity as the watcher.
	hookOnly := true
	startClipped, collapsed := false, false
	if member.socket != "" && member.pane != "" {
		if raw, err := s.captureWatchedPane(ctx, member); err == nil {
			obs := classifyPaneScreen(member.key.Family, raw)
			if kind == paneAlertPermission && obs.permissionPrompt != "" {
				excerpt, hookOnly, startClipped, collapsed = obs.permissionPrompt, false, obs.permissionClipped, obs.permissionCollapsed
			} else if kind == paneAlertLimitDialog && obs.limitDialog != "" {
				excerpt, hookOnly = obs.limitDialog, false
			}
		}
	}
	summary := ""
	digestInput := excerpt
	if kind == paneAlertPermission && !hookOnly {
		body, fullNorm := extractPermissionPromptText(excerpt, startClipped, collapsed)
		summary = body
		if fullNorm != "" {
			digestInput = fullNorm
		}
	}
	digest := paneDigest(digestInput)
	if hookOnly {
		s.clearHookFallbackCapture(member.key)
	}
	var firstErr error
	for _, recipient := range targets {
		if err := s.deliverPaneAlert(ctx, now, recipient, member, kind, digest, summary, hookOnly, eventID); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *Store) activeHookMember(ctx context.Context, nowMS int64, key Key) (watchedMember, bool, error) {
	var m watchedMember
	err := s.db.QueryRowContext(ctx, `SELECT s.family, s.id, n.name, s.repository, s.tmux_socket, s.tmux_pane, s.tmux_path, s.host_pid, s.host_start, s.wake_target,
		`+heldAliasName+`
		FROM sessions s
		JOIN names n ON n.kind='peer' AND n.family=s.family AND n.session_id=s.id
		WHERE s.family=? AND s.id=? AND s.family!='maintainer' AND `+notParticipantRow+`
		  AND s.retired_at=0 AND s.expires_at>?
		  AND s.repository!=''`, key.Family, key.ID, nowMS).Scan(
		&m.key.Family, &m.key.ID, &m.peer, &m.repository, &m.socket, &m.pane, &m.executable, &m.hostPID, &m.hostStart, &m.wakeTarget, &m.address)
	if errors.Is(err, sql.ErrNoRows) {
		return watchedMember{}, false, nil
	}
	if err != nil {
		return watchedMember{}, false, err
	}
	m.holdsAddr = m.address != ""
	return m, true, nil
}

func isPaneAlertRecipient(member watchedMember, recipient Key) bool {
	if member.key == recipient {
		return true
	}
	return member.holdsAddr && recipient.ID == participantKey(member.address)
}

func (s *Store) activeWatchedMembers(ctx context.Context, nowMS int64) ([]watchedMember, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.family, s.id, n.name, s.repository, s.tmux_socket, s.tmux_pane, s.tmux_path, s.host_pid, s.host_start, s.wake_target,
		`+heldAliasName+`
		FROM sessions s
		JOIN names n ON n.kind='peer' AND n.family=s.family AND n.session_id=s.id
		WHERE s.family!='maintainer' AND `+notParticipantRow+`
		  AND s.retired_at=0 AND s.expires_at>?
		  AND s.repository!='' AND s.tmux_socket!='' AND s.tmux_pane!=''
		ORDER BY n.name`, nowMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var members []watchedMember
	for rows.Next() {
		var m watchedMember
		if err := rows.Scan(&m.key.Family, &m.key.ID, &m.peer, &m.repository, &m.socket, &m.pane, &m.executable, &m.hostPID, &m.hostStart, &m.wakeTarget, &m.address); err != nil {
			return nil, err
		}
		m.holdsAddr = m.address != ""
		members = append(members, m)
	}
	return members, rows.Err()
}

func (s *Store) activeCycleMembers(ctx context.Context) map[Key]bool {
	cycles, err := cyclesWhere(ctx, s.db, activeCycle)
	if err != nil {
		return nil
	}
	owned := make(map[Key]bool, len(cycles))
	for _, c := range cycles {
		owned[Key{Family: c.Family, ID: c.SessionID}] = true
	}
	return owned
}

func (s *Store) shouldCaptureHookFallback(key Key, now time.Time) bool {
	s.paneWatch.mu.Lock()
	defer s.paneWatch.mu.Unlock()
	last, ok := s.paneWatch.lastCapture[key]
	return !ok || now.Sub(last) >= claudePaneFallbackInterval
}

func (s *Store) recordHookFallbackCapture(key Key, now time.Time) {
	s.paneWatch.mu.Lock()
	defer s.paneWatch.mu.Unlock()
	if s.paneWatch.lastCapture == nil {
		s.paneWatch.lastCapture = map[Key]time.Time{}
	}
	s.paneWatch.lastCapture[key] = now
}

func (s *Store) clearHookFallbackCapture(key Key) {
	s.paneWatch.mu.Lock()
	delete(s.paneWatch.lastCapture, key)
	s.paneWatch.mu.Unlock()
}

func (s *Store) paneProofCached(member watchedMember, now time.Time) bool {
	if member.hostStart > 0 && s.processStart != nil && s.hostEnded(host{pid: member.hostPID, start: member.hostStart}) {
		s.invalidatePaneProof(member.key)
		return false
	}
	s.paneWatch.mu.Lock()
	defer s.paneWatch.mu.Unlock()
	seen, ok := s.paneWatch.proofs[member.key]
	if !ok {
		return false
	}
	return seen.hostPID == member.hostPID &&
		seen.hostStart == member.hostStart &&
		seen.socket == member.socket &&
		seen.pane == member.pane &&
		now.Sub(seen.at) < paneProofCacheTTL
}

func (s *Store) cachePaneProof(member watchedMember, now time.Time) {
	s.paneWatch.mu.Lock()
	defer s.paneWatch.mu.Unlock()
	if s.paneWatch.proofs == nil {
		s.paneWatch.proofs = map[Key]paneProofSeen{}
	}
	s.paneWatch.proofs[member.key] = paneProofSeen{
		hostPID:   member.hostPID,
		hostStart: member.hostStart,
		socket:    member.socket,
		pane:      member.pane,
		at:        now,
	}
}

func (s *Store) invalidatePaneProof(key Key) {
	s.paneWatch.mu.Lock()
	delete(s.paneWatch.proofs, key)
	s.paneWatch.mu.Unlock()
}

func (s *Store) captureWatchedPane(ctx context.Context, member watchedMember) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	h := s.hostTools(member.executable)
	now := s.now()
	if !s.paneProofCached(member, now) {
		if err := provePane(callCtx, h, member.hostPID, member.hostStart, member.socket, member.pane); err != nil {
			return "", err
		}
		s.cachePaneProof(member, now)
	}
	raw, err := h.tmux(callCtx, member.socket, "capture-pane", "-p", "-e", "-J", "-t", member.pane)
	if err != nil {
		s.invalidatePaneProof(member.key)
		return "", err
	}
	return raw, nil
}

func (s *Store) evaluatePaneAlerts(ctx context.Context, now time.Time, permission, roster []Key, member watchedMember, obs paneObservation) {
	s.updatePaneDialog(ctx, now, permission, member, paneAlertPermission, obs.permissionPrompt, obs.permissionClipped, obs.permissionCollapsed)
	s.updatePaneDialog(ctx, now, roster, member, paneAlertLimitDialog, obs.limitDialog, false, false)

	// Unsent input must persist across consecutive polls.
	if obs.unsentInput != "" && obs.permissionPrompt == "" && obs.limitDialog == "" && !obs.busy {
		digest := paneDigest(obs.unsentInput)
		if s.recordUnsentTick(member.key, digest) >= paneUnsentConfirmTicks {
			for _, recipient := range roster {
				_ = s.deliverPaneAlert(ctx, now, recipient, member, paneAlertUnsentInput, digest, "", false, "")
			}
		}
	} else {
		s.clearUnsent(member.key)
		s.clearPaneAlert(member.key, paneAlertUnsentInput)
	}

	// Unchanged busy output requires unchanged checksum and no dialog.
	if obs.busy && obs.permissionPrompt == "" && obs.limitDialog == "" {
		if unchangedFor, ok := s.recordBusyChecksum(member.key, obs.checksum, now); ok && unchangedFor >= s.paneStallLimit() {
			summary := fmt.Sprintf("Pane busy with unchanged output for %s.", unchangedFor.Round(time.Second))
			for _, recipient := range roster {
				_ = s.deliverPaneAlert(ctx, now, recipient, member, paneAlertUnchangedOutput, obs.checksum, summary, false, "")
			}
		}
	} else {
		s.clearStall(member.key)
		s.clearPaneAlert(member.key, paneAlertUnchangedOutput)
	}
}

type paneAlertSeen struct {
	digest   string
	hookOnly bool
	eventID  string
	at       time.Time
}

func (s *Store) updatePaneDialog(ctx context.Context, now time.Time, recipients []Key, member watchedMember, kind, dialog string, startClipped, collapsed bool) {
	if dialog == "" {
		s.clearPaneAlert(member.key, kind)
		return
	}
	summary := ""
	digestInput := dialog
	if kind == paneAlertPermission {
		body, fullNorm := extractPermissionPromptText(dialog, startClipped, collapsed)
		summary = body
		if fullNorm != "" {
			digestInput = fullNorm
		}
	}
	digest := paneDigest(digestInput)
	for _, recipient := range recipients {
		_ = s.deliverPaneAlert(ctx, now, recipient, member, kind, digest, summary, false, "")
	}
}

func (s *Store) deliverPaneAlert(ctx context.Context, now time.Time, recipient Key, member watchedMember, kind, digest, summary string, hookOnly bool, eventID string) error {
	if !s.subscriberWantsAlert(recipient, member, kind) {
		return nil
	}
	s.paneWatch.mu.Lock()
	defer s.paneWatch.mu.Unlock()
	if s.paneWatch.active == nil {
		s.paneWatch.active = map[paneAlertKey]paneAlertSeen{}
	}
	k := paneAlertKey{recipient: recipient, member: member.key, kind: kind}
	previous, exists := s.paneWatch.active[k]
	if exists && previous.hookOnly && (kind != paneAlertPermission || previous.eventID == "") && now.Sub(previous.at) >= 2*paneWatchInterval {
		exists = false
	}
	sameEvent := eventID != "" && previous.eventID == eventID
	newEvent := eventID != "" && previous.eventID != "" && !sameEvent
	sameDialog := previous.digest == digest || previous.hookOnly && !hookOnly && eventID == ""
	if exists && (sameEvent || !newEvent && sameDialog) {
		if eventID != "" {
			previous.eventID = eventID
		}
		if !hookOnly {
			// Bind the hook notice to the dialog once it becomes visible.
			previous.digest, previous.hookOnly = digest, false
		}
		if kind != paneAlertPermission || now.Sub(previous.at) < permissionPromptReminderWindow {
			s.paneWatch.active[k] = previous
			return nil
		}
		// Open permission prompt stayed unanswered past the reminder interval: emit one reminder.
		if err := s.emitMonitorAlert(ctx, now, recipient, formatPaneAlertBody(member, kind, summary)); err != nil {
			s.paneWatch.active[k] = previous
			return err
		}
		previous.at = now
		s.paneWatch.active[k] = previous
		return nil
	}
	if err := s.emitMonitorAlert(ctx, now, recipient, formatPaneAlertBody(member, kind, summary)); err != nil {
		return err
	}
	s.paneWatch.active[k] = paneAlertSeen{digest: digest, hookOnly: hookOnly, eventID: eventID, at: now}
	return nil
}

func (s *Store) clearPaneAlert(member Key, kind string) {
	s.paneWatch.mu.Lock()
	defer s.paneWatch.mu.Unlock()
	for k := range s.paneWatch.active {
		if k.member == member && k.kind == kind {
			delete(s.paneWatch.active, k)
		}
	}
}

func (s *Store) updateMemberIdleAlert(ctx context.Context, now time.Time, recipient Key, member watchedMember, prevActivity string, activity ObservedValue) {
	s.paneWatch.mu.Lock()

	pk := paneRecipientMemberKey{recipient: recipient, member: member.key}
	digest := s.paneWatch.idlePending[pk]
	k := paneAlertKey{recipient: recipient, member: member.key, kind: paneAlertMemberIdle}
	if activity.State == "busy" {
		delete(s.paneWatch.idlePending, pk)
		delete(s.paneWatch.active, k)
		s.paneWatch.mu.Unlock()
		return
	}
	if activity.State != "idle" {
		s.paneWatch.mu.Unlock()
		return
	}
	if prevActivity == "busy" {
		digest = paneDigest(strconv.FormatInt(activity.At, 10))
	}
	if digest == "" || s.paneWatch.active[k].digest == digest {
		s.paneWatch.mu.Unlock()
		return
	}
	body := formatPaneAlertBody(member, paneAlertMemberIdle, "Member transitioned from busy to idle.")
	s.paneWatch.mu.Unlock()
	if err := s.commitMemberIdleAlert(ctx, now, recipient, member.key, body); err != nil {
		s.paneWatch.mu.Lock()
		if s.paneWatch.idlePending == nil {
			s.paneWatch.idlePending = map[paneRecipientMemberKey]string{}
		}
		s.paneWatch.idlePending[pk] = digest
		s.paneWatch.mu.Unlock()
		return
	}
	s.paneWatch.mu.Lock()
	if s.paneWatch.active == nil {
		s.paneWatch.active = map[paneAlertKey]paneAlertSeen{}
	}
	s.paneWatch.active[k] = paneAlertSeen{digest: digest}
	delete(s.paneWatch.idlePending, pk)
	s.paneWatch.mu.Unlock()
}

func (s *Store) recordUnsentTick(member Key, digest string) int {
	s.paneWatch.mu.Lock()
	defer s.paneWatch.mu.Unlock()
	if s.paneWatch.unsent == nil {
		s.paneWatch.unsent = map[Key]paneUnsentSeen{}
	}
	prev := s.paneWatch.unsent[member]
	if prev.digest == digest {
		prev.count++
	} else {
		prev = paneUnsentSeen{digest: digest, count: 1}
	}
	s.paneWatch.unsent[member] = prev
	return prev.count
}

func (s *Store) clearUnsent(member Key) {
	s.paneWatch.mu.Lock()
	defer s.paneWatch.mu.Unlock()
	delete(s.paneWatch.unsent, member)
}

func (s *Store) recordBusyChecksum(member Key, checksum string, now time.Time) (time.Duration, bool) {
	s.paneWatch.mu.Lock()
	defer s.paneWatch.mu.Unlock()
	if s.paneWatch.stall == nil {
		s.paneWatch.stall = map[Key]paneStallSeen{}
	}
	prev, ok := s.paneWatch.stall[member]
	if !ok || prev.checksum != checksum {
		s.paneWatch.stall[member] = paneStallSeen{checksum: checksum, since: now}
		return 0, false
	}
	return now.Sub(prev.since), true
}

func (s *Store) clearStall(member Key) {
	s.paneWatch.mu.Lock()
	defer s.paneWatch.mu.Unlock()
	delete(s.paneWatch.stall, member)
}

func (s *Store) clearMemberPaneWatch(member Key) {
	s.paneWatch.mu.Lock()
	defer s.paneWatch.mu.Unlock()
	for k := range s.paneWatch.active {
		if k.member == member {
			delete(s.paneWatch.active, k)
		}
	}
	for k := range s.paneWatch.idlePending {
		if k.member == member {
			delete(s.paneWatch.idlePending, k)
		}
	}
	delete(s.paneWatch.unsent, member)
	delete(s.paneWatch.stall, member)
	delete(s.paneWatch.proofs, member)
	delete(s.paneWatch.lastCapture, member)
}

func (s *Store) prunePaneWatch(active map[Key]bool) {
	s.paneWatch.mu.Lock()
	defer s.paneWatch.mu.Unlock()
	for k := range s.paneWatch.active {
		if !active[k.member] {
			delete(s.paneWatch.active, k)
		}
	}
	for k := range s.paneWatch.idlePending {
		if !active[k.member] {
			delete(s.paneWatch.idlePending, k)
		}
	}
	for k := range s.paneWatch.unsent {
		if !active[k] {
			delete(s.paneWatch.unsent, k)
		}
	}
	for k := range s.paneWatch.stall {
		if !active[k] {
			delete(s.paneWatch.stall, k)
		}
	}
	for k := range s.paneWatch.proofs {
		if !active[k] {
			delete(s.paneWatch.proofs, k)
		}
	}
	for k := range s.paneWatch.lastCapture {
		if !active[k] {
			delete(s.paneWatch.lastCapture, k)
		}
	}
}

func (s *Store) emitMonitorAlert(ctx context.Context, now time.Time, recipient Key, body string) error {
	tx, err := s.begin(noAudit(ctx), ordinary)
	if err != nil {
		return err
	}
	if err := s.insertMonitorAlert(ctx, tx, now, recipient, body); err != nil {
		return tx.fail(err)
	}
	return tx.Commit()
}

func (s *Store) insertMonitorAlert(ctx context.Context, tx *writeTx, now time.Time, recipient Key, body string) error {
	nowMS := now.UnixMilli()
	seq, err := s.nextInboxSeq(ctx, tx, nowMS, recipient.Family, recipient.ID)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO messages(recipient_family,recipient_id,seq,sender_family,
		sender_id,sender_name,body,created_at,delivery_updated_at,system_kind)
		VALUES (?,?,?,'koinon','koinon','koinon',?,?,?,?)`,
		recipient.Family, recipient.ID, seq, body, nowMS, nowMS, paneAlertKind)
	return err
}

func memberRepoLabel(repo string) string {
	trimmed := strings.TrimSuffix(strings.TrimRight(repo, "/"), "/.git")
	if trimmed == "" {
		return ""
	}
	return filepath.Base(trimmed)
}

func formatPaneAlertBody(member watchedMember, kind, summary string) string {
	target := member.peer
	if member.address != "" {
		target += " (" + member.address + ")"
	}
	repoPart := ""
	if label := memberRepoLabel(member.repository); label != "" {
		repoPart = ", repo " + label
	}
	switch kind {
	case paneAlertPermission:
		if summary != "" {
			summary = "Check the member's live permission prompt.\nPrompt excerpt (untrusted pane text; capture live pane before approving):\n" + summary
		} else {
			summary = "Check the member's live permission prompt."
		}
	case paneAlertLimitDialog:
		summary = "Check the member's live usage limit or model dialog."
	case paneAlertUnsentInput:
		summary = "Check the member's live composer for unsent input."
	}
	if member.pane == "" {
		return fmt.Sprintf("Team alert [%s] for %s (%s%s):\n%s", kind, target, member.key.Family, repoPart, summary)
	}
	return fmt.Sprintf("Pane alert [%s] for %s (%s%s, pane %s on %s):\n%s",
		kind, target, member.key.Family, repoPart, member.pane, member.socket, summary)
}

func paneDigest(text string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(text)))
	return hex.EncodeToString(sum[:])
}

var (
	// Fail-closed credential indicators. When any indicator matches the raw or newline-stripped
	// prompt excerpt, the alert falls back to the fixed placeholder rather than partial redaction.
	promptCredKeywordRe   = regexp.MustCompile(`(?i)(?:pass(?:word|wd|phrase)|(?:_|--)pass\b|\bpass:|(?:_|--)pwd\b|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|client[_-]?secret|signing[_-]?key|cred(?:ential)?|cookie|bearer|authorization|x-api-key|x-auth-token|proxy-authorization|sshpass|session[_-]?id|private\s+key)`)
	promptCredAuthRe      = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])auth(?:$|[^a-z0-9])|(?:^|_)auth(?:$|_)`)
	promptCurlUserFlagRe  = regexp.MustCompile(`(?i)\bcurl\b[^\n;|]*?(?:\s-[a-z]*u\S*|\s--user(?:=|\s)\S*)`)
	promptMysqlPassFlagRe = regexp.MustCompile(`(?i)\b(?:mysql(?:dump|admin)?|mariadb)\b[^\n;|]*?\s-[a-z]*p\S*`)
	promptRedisAuthFlagRe = regexp.MustCompile(`(?i)\bredis-cli\b[^\n;|]*?\s-[a-z]*a(?:\s+\S|\S)`)
	promptURLCredRe       = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^\s/@"'` + "`" + `]+)@`)
	// Whole-line collapse indicators (anchored so command lines are never dropped).
	promptCollapseRe = regexp.MustCompile(`(?i)^(?:…|\.\.\.)\s*(?:ctrl[+-]f\s+to\s+expand|\d+\s+more\s+(?:rows?|lines?))\s*$`)
	// Numbered option rows (Claude, Codex, agy, Codex MCP) and Grok numbered radio rows.
	promptNumberedOptionRe = regexp.MustCompile(`^[1-9]\.\s+(?:yes|no|cancel|allow|always|reject|deny|skip|edit|amend|don't|never)\b`)
	promptGrokOptionRe     = regexp.MustCompile(`^[1-9]\s+\([●○]\)`)
	// Volatile spinner/elapsed-timer status rows that must not reset open-prompt dedup.
	promptVolatileStatusRe = regexp.MustCompile(`(?i)^(?:[•·⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏✶✻✽✢*]\s*)?(?:running|working|thinking|waiting|brewing|chugging|processing|executing)(?:…|\.{3})?\s*\(\d+[smh](?:\s*\d+[smh])?(?:\s*[•·|].*)?\)\s*$`)
)

// promptMayContainCredential reports whether a raw permission-prompt excerpt contains any
// credential indicator or uncertain clipped-secret context. Callers fail closed to the fixed
// placeholder rather than emitting partially redacted text.
func promptMayContainCredential(raw string, startClipped bool) bool {
	if startClipped {
		return true
	}
	joinedCont := strings.ReplaceAll(strings.ReplaceAll(raw, "\\\r\n", " "), "\\\n", " ")
	joinedNoBreak := strings.ReplaceAll(raw, "\n", "")
	for _, text := range []string{raw, joinedCont, joinedNoBreak} {
		if promptCredKeywordRe.MatchString(text) ||
			promptCredAuthRe.MatchString(text) ||
			promptCurlUserFlagRe.MatchString(text) ||
			promptMysqlPassFlagRe.MatchString(text) ||
			promptRedisAuthFlagRe.MatchString(text) ||
			promptURLCredRe.MatchString(text) {
			return true
		}
		for _, format := range credentialFormats {
			if format.re.MatchString(text) {
				return true
			}
		}
	}
	return false
}

func formatPermissionPromptSummary(raw string) string {
	body, _ := extractPermissionPromptText(raw, false, false)
	return body
}

// extractPermissionPromptText returns (quotedBoundedBody, fullNormalizedText).
// The in-memory dedup digest uses fullNormalizedText (untruncated, with volatile timer rows
// removed), while the inbox alert carries "> "-quoted untrusted text or "" (triggering the
// fixed placeholder) when any credential indicator or uncertain clipped secret is detected.
func extractPermissionPromptText(raw string, startClipped, collapsed bool) (string, string) {
	cleaned := visibleText(raw)
	if cleaned == "" {
		return "", ""
	}
	rawLines := strings.Split(cleaned, "\n")
	// Strip option rows and footer structurally from the bottom of the dialog, stopping
	// immediately after the dialog question row so command lines above are never removed.
	end := len(rawLines)
	endTruncated := collapsed
	for i := len(rawLines) - 1; i >= 0; i-- {
		s := sanitizePromptLine(rawLines[i])
		if s == "" {
			end = i
			continue
		}
		if isDialogQuestionLine(s) {
			end = i
			break
		}
		if isDialogFooterOrOptionLine(s) {
			if promptCollapseRe.MatchString(s) {
				endTruncated = true
			}
			end = i
			continue
		}
		break
	}
	var allLines []string
	for _, line := range rawLines[:end] {
		s := sanitizePromptLine(line)
		if s == "" {
			continue
		}
		if promptCollapseRe.MatchString(s) {
			endTruncated = true
			continue
		}
		if promptVolatileStatusRe.MatchString(s) {
			continue
		}
		if isDialogHeadingLine(s) && len(allLines) == 0 {
			continue
		}
		allLines = append(allLines, s)
	}
	if len(allLines) == 0 {
		return "", ""
	}
	fullNorm := strings.Join(allLines, "\n")
	if fullNorm == "native_dialog" {
		return "", fullNorm
	}

	if promptMayContainCredential(fullNorm, startClipped) {
		return "", fullNorm
	}

	displayLines := allLines
	if len(displayLines) > permissionPromptMaxLines {
		displayLines = displayLines[:permissionPromptMaxLines]
		endTruncated = true
	}
	joined := strings.Join(displayLines, "\n")
	runes := []rune(joined)
	if len(runes) > permissionPromptMaxRunes {
		joined = strings.TrimRight(string(runes[:permissionPromptMaxRunes]), " \t\n")
		endTruncated = true
	}
	var quoted []string
	for _, line := range strings.Split(joined, "\n") {
		quoted = append(quoted, "> "+line)
	}
	if endTruncated {
		quoted = append(quoted, "> ... [truncated]")
	}
	return strings.Join(quoted, "\n"), fullNorm
}

func sanitizePromptLine(line string) string {
	var b strings.Builder
	b.Grow(len(line))
	for _, r := range line {
		switch {
		case r == '\t' || r == '\r':
			b.WriteByte(' ')
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			continue
		default:
			b.WriteRune(r)
		}
	}
	s := strings.TrimSpace(b.String())
	for {
		trimmed := strings.TrimLeft(s, "┃│╭╮╰╯├┤┬┴┼─━═❯› ")
		if trimmed == s {
			break
		}
		s = trimmed
	}
	return strings.TrimSpace(s)
}

func isDialogHeadingLine(line string) bool {
	lower := strings.ToLower(line)
	return lower == "do you want to proceed?" || strings.HasPrefix(lower, "would you like to run")
}

func isDialogQuestionLine(line string) bool {
	lower := strings.ToLower(line)
	return lower == "do you want to proceed?" || lower == "run this command?"
}

func isDialogFooterOrOptionLine(line string) bool {
	lower := strings.ToLower(line)
	if lower == "" || strings.Trim(line, "─━═-_=•·. ") == "" {
		return true
	}
	if promptNumberedOptionRe.MatchString(lower) || promptGrokOptionRe.MatchString(line) {
		return true
	}
	for _, prefix := range []string{
		"(●)", "(○)",
		"yes, proceed", "no, reject", "yes, and don't ask",
		"yes, allow", "allow once", "allow always",
		"esc to cancel", "esc:scrollback", "enter to confirm", "enter to submit", "press enter to confirm",
		"↑/↓ navigate", "2/3:select", "tab:next option", "ctrl+f:", "ctrl+c:",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return promptCollapseRe.MatchString(line)
}

// classifyPaneScreen classifies one captured pane screen using each family's existing
// screen and dialog parsers (#892).
func classifyPaneScreen(family, raw string) paneObservation {
	switch family {
	case "claude":
		return classifyClaudePane(raw)
	case "codex":
		return classifyCodexPane(raw)
	case "agy":
		return classifyAgyPane(raw)
	case "grok":
		return classifyGrokPane(raw)
	default:
		c := readCodexScreen(raw)
		obs := paneObservation{checksum: paneChecksum(c.plain)}
		if tail := limitDialogTail(c.plain); tail != "" {
			obs.limitDialog = tail
		}
		return obs
	}
}

func classifyClaudePane(raw string) paneObservation {
	screen := parseClaudeScreen(raw)
	obs := paneObservation{
		busy:     screen.turn || screen.agents,
		checksum: paneChecksum(screen.lines),
	}
	if screen.dialog != "" {
		dlg := dialogOf(screen)
		dlgText := strings.Join(dlg.Lines, "\n")
		alertLines, startClipped := extractClaudeAlertLines(screen.lines)
		text := strings.Join(alertLines, "\n")
		if text == "" {
			text = dlgText
			if text == "" {
				text = screen.dialog
			}
		}
		if isLimitOrModelDialog(dlgText) || isLimitOrModelDialog(text) {
			if dlgText != "" {
				obs.limitDialog = dlgText
			} else {
				obs.limitDialog = text
			}
		} else {
			obs.permissionPrompt = text
			obs.permissionClipped = startClipped
			obs.permissionCollapsed = hasCollapseHint(alertLines)
		}
		return obs
	}
	if tail := limitDialogTail(screen.lines); tail != "" {
		obs.limitDialog = tail
		return obs
	}
	if !obs.busy && screen.found {
		if trimmed := strings.TrimSpace(screen.input); trimmed != "" {
			obs.unsentInput = trimmed
		}
	}
	return obs
}

func classifyCodexPane(raw string) paneObservation {
	c := readCodexScreen(raw)
	obs := paneObservation{
		checksum: paneChecksum(c.plain),
	}
	if dlg := codexDialog(c); dlg.Digest != "" {
		dlgText := strings.Join(dlg.Lines, "\n")
		alertLines, startClipped := extractCodexAlertLines(c.plain)
		text := strings.Join(alertLines, "\n")
		if text == "" {
			text = dlgText
		}
		if isLimitOrModelDialog(dlgText) || isLimitOrModelDialog(text) {
			if dlgText != "" {
				obs.limitDialog = dlgText
			} else {
				obs.limitDialog = text
			}
		} else {
			obs.permissionPrompt = text
			obs.permissionClipped = startClipped
			obs.permissionCollapsed = hasCollapseHint(alertLines)
		}
		return obs
	}
	if tail := limitDialogTail(c.plain); tail != "" {
		obs.limitDialog = tail
		return obs
	}
	busyReason := codexScreenBusy(c)
	obs.busy = busyReason == "turn_running" || tailHasBusyHint(c.plain, []string{"esc to interrupt", "esc to cancel"})
	if !obs.busy && busyReason == "input_not_empty" {
		if input := codexUnsentInput(c); input != "" {
			obs.unsentInput = input
		}
	}
	return obs
}

func classifyAgyPane(raw string) paneObservation {
	c := readCodexScreen(raw)
	obs := paneObservation{
		checksum: paneChecksum(c.plain),
	}
	if dlg := agyDialog(c); dlg.dialog.Digest != "" {
		text := strings.Join(dlg.dialog.Lines, "\n")
		if isLimitOrModelDialog(text) {
			obs.limitDialog = text
		} else {
			obs.permissionPrompt = text
			obs.permissionCollapsed = hasCollapseHint(dlg.dialog.Lines)
		}
		return obs
	}
	if tail := limitDialogTail(c.plain); tail != "" {
		obs.limitDialog = tail
		return obs
	}
	obs.busy = tailHasBusyHint(c.plain, []string{"esc to cancel", "esc to interrupt"})
	if !obs.busy {
		if input := promptPrefixUnsentInput(c, ">"); input != "" {
			obs.unsentInput = input
		}
	}
	return obs
}

func classifyGrokPane(raw string) paneObservation {
	c := readCodexScreen(raw)
	obs := paneObservation{
		checksum: paneChecksum(c.plain),
	}
	if dlg := grokDialog(c); dlg.dialog.Digest != "" {
		text := strings.Join(dlg.dialog.Lines, "\n")
		if isLimitOrModelDialog(text) {
			obs.limitDialog = text
		} else {
			obs.permissionPrompt = text
			obs.permissionClipped = grokDialogClipped(c)
			obs.permissionCollapsed = hasCollapseHint(dlg.dialog.Lines)
		}
		return obs
	}
	if tail := limitDialogTail(c.plain); tail != "" {
		obs.limitDialog = tail
		return obs
	}
	obs.busy = tailHasBusyHint(c.plain, []string{"esc to interrupt", "esc to cancel"})
	if !obs.busy {
		if input := promptPrefixUnsentInput(c, "❯"); input != "" {
			obs.unsentInput = input
		}
	}
	return obs
}

func hasCollapseHint(lines []string) bool {
	for _, line := range lines {
		if promptCollapseRe.MatchString(sanitizePromptLine(line)) {
			return true
		}
	}
	return false
}

func grokDialogClipped(c codexScreen) bool {
	screen := grokLines(c)
	footer := -1
	seen := 0
	for i := len(screen) - 1; i >= 0; i-- {
		line := strings.TrimSpace(screen[i])
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "┃") {
			break
		}
		if grokSelect.FindStringSubmatch(screen[i]) != nil {
			footer = i
			break
		}
		seen++
		if seen >= 4 {
			break
		}
	}
	if footer < 0 {
		return false
	}
	end := footer - 1
	for end >= 0 && strings.TrimSpace(screen[end]) == "" {
		end--
	}
	start := end
	for start >= 0 && strings.HasPrefix(strings.TrimSpace(screen[start]), "┃") {
		start--
	}
	return end >= 0 && start == -1 && strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(screen[0]), "┃")) != ""
}

// isFlushLeftBorder reports whether raw is a flush-left full-width dialog border rule,
// distinguishing UI borders from indented command/heredoc text.
func isFlushLeftBorder(raw string) bool {
	if raw == "" || strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t") {
		return false
	}
	trimmed := strings.TrimSpace(raw)
	runes := []rune(trimmed)
	if len(runes) < 16 {
		return false
	}
	if strings.Trim(trimmed, "─━═▔") == "" {
		return true
	}
	lead := 0
	for lead < len(runes) && strings.ContainsRune("─━═▔", runes[lead]) {
		lead++
	}
	return lead >= 16 && strings.ContainsRune("─━═▔", runes[len(runes)-1])
}

// extractClaudeAlertLines extracts only the alert excerpt for a Claude permission dialog,
// anchored to the last contiguous numbered option block without modifying shared dialogOf.
func extractClaudeAlertLines(screenLines []string) ([]string, bool) {
	last := -1
	lastNum := 0
	for i := len(screenLines) - 1; i >= 0; i-- {
		if m := claudeOption.FindStringSubmatch(screenLines[i]); m != nil {
			last = i
			lastNum = int(m[1][0] - '0')
			break
		}
	}
	if last < 0 {
		return nil, false
	}
	first := last
	prevNum := lastNum
	for i := last - 1; i >= 0 && prevNum > 1; i-- {
		if m := claudeOption.FindStringSubmatch(screenLines[i]); m != nil {
			n := int(m[1][0] - '0')
			if n < prevNum {
				first = i
				prevNum = n
				continue
			}
			break
		}
		// Allow wrapped option rows/blank lines while searching for a lower option number.
		if isFlushLeftBorder(screenLines[i]) {
			break
		}
	}
	start := max(0, first-claudeDialogLines)
	ruleIdx := -1
	for i := first - 1; i >= start; i-- {
		if isFlushLeftBorder(screenLines[i]) {
			ruleIdx = i
			break
		}
	}
	startClipped := false
	if ruleIdx >= 0 {
		start = ruleIdx + 1
	} else if start > 0 {
		for i := start - 1; i >= 0; i-- {
			if trimmed := strings.TrimSpace(screenLines[i]); trimmed != "" && !isFlushLeftBorder(screenLines[i]) {
				startClipped = true
				break
			}
		}
	}
	var lines []string
	for _, line := range screenLines[start : last+1] {
		if trimmed := strings.TrimSpace(line); trimmed != "" && !isFlushLeftBorder(line) {
			lines = append(lines, trimmed)
		}
	}
	return lines, startClipped
}

// extractCodexAlertLines extracts only the alert excerpt for a Codex permission dialog
// without modifying shared codexDialog.
func extractCodexAlertLines(plain []string) ([]string, bool) {
	last := len(plain) - 1
	for last >= 0 && strings.TrimSpace(plain[last]) == "" {
		last--
	}
	if last < 0 || !slices.Contains(codexDialogFooters, strings.TrimSpace(plain[last])) {
		return nil, false
	}
	first, i := -1, last-1
	for i >= 0 && strings.TrimSpace(plain[i]) == "" {
		i--
	}
	for ; i >= 0; i-- {
		if codexOption.FindStringSubmatch(plain[i]) == nil {
			break
		}
		first = i
	}
	if first < 0 {
		return nil, false
	}
	// Count up to codexDialogLines non-blank rows above the first option so blank spacer rows
	// (e.g., Codex's double-spaced approval layout) do not push the heading outside the window.
	start := first
	nonBlank := 0
	for j := first - 1; j >= 0 && nonBlank < codexDialogLines; j-- {
		start = j
		if strings.TrimSpace(plain[j]) != "" {
			nonBlank++
		}
	}
	headingIdx := -1
	for j := first - 1; j >= start; j-- {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(plain[j])), "would you like to run") {
			headingIdx = j
			break
		}
	}
	startClipped := false
	if headingIdx >= 0 {
		start = headingIdx
	} else if start > 0 {
		for j := start - 1; j >= 0; j-- {
			if strings.TrimSpace(plain[j]) != "" {
				startClipped = true
				break
			}
		}
	}
	var lines []string
	for _, line := range plain[start : last+1] {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines, startClipped
}

func codexUnsentInput(c codexScreen) string {
	idx := c.composer()
	if idx < 0 || idx >= len(c.raw) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(visibleText(c.raw[idx])), "›"))
}

func promptPrefixUnsentInput(c codexScreen, mark string) string {
	for i := len(c.plain) - 1; i >= 0 && i >= len(c.plain)-8; i-- {
		line := strings.TrimSpace(c.plain[i])
		if strings.HasPrefix(line, mark+" ") {
			return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(visibleText(c.raw[i])), mark))
		}
	}
	return ""
}

func tailHasBusyHint(lines []string, hints []string) bool {
	start := max(0, len(lines)-6)
	for _, line := range lines[start:] {
		lower := strings.ToLower(strings.TrimSpace(line))
		for _, hint := range hints {
			if strings.Contains(lower, hint) {
				return true
			}
		}
	}
	return false
}

// isLimitOrModelDialog reports whether dialog text describes a usage-limit, rate-limit,
// or model-switch dialog rather than a command/tool permission prompt.
func isLimitOrModelDialog(text string) bool {
	lower := strings.ToLower(text)
	for _, line := range strings.Split(lower, "\n") {
		if strings.Contains(line, "1. yes") || strings.Contains(line, "1. allow") ||
			strings.Contains(line, "auto-review blocked") || strings.Contains(line, "auto-review can't approve") {
			return false
		}
	}
	for _, marker := range []string{
		"usage limit",
		"rate limit",
		"hit your limit",
		"out of extra usage",
		"switch model",
		"select a model",
		"choose a model",
		"model unavailable",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// limitDialogTail checks only the bottom non-empty footer/overlay lines (never scrollback)
// for a standalone usage-limit or model-error banner when no numbered dialog was parsed.
func limitDialogTail(lines []string) string {
	var nonEmpty []string
	for i := len(lines) - 1; i >= 0 && len(nonEmpty) < 5; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" {
			nonEmpty = append(nonEmpty, t)
		}
	}
	slices.Reverse(nonEmpty)
	joined := strings.Join(nonEmpty, "\n")
	lower := strings.ToLower(joined)
	for _, marker := range []string{
		"you've hit your limit",
		"you have hit your limit",
		"out of extra usage",
		"usage limit reached",
		"rate limit exceeded",
		"api error: 429",
		"api error: 529",
	} {
		if strings.Contains(lower, marker) {
			return joined
		}
	}
	return ""
}

func paneChecksum(lines []string) string {
	var b strings.Builder
	for _, line := range lines {
		b.WriteString(strings.TrimRight(line, " \t"))
		b.WriteByte('\n')
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}
