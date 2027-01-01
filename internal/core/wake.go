package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Wake attempts and acknowledgements share the submission boundary: an ack committed
// before submission can never be included in a notice. Provider calls are bounded.
type wakeState struct {
	mu           sync.Mutex
	send         func(context.Context, Session, string) wakeResult
	fault        string
	currentFault *wakeFault
	lastFault    *wakeFault
	registry     string
	allowed      []string
	reply        string
	cleanup      func()
	replyDone    chan struct{}
	// turns is the time of each Codex session's failed turn that checkTurns applied.
	turns map[Key]int64
	// inFlight holds a done channel for each target and inbox currently in an adapter send
	// outside wake.mu, so same-target Ack and ContextCycleReady wait without blocking other
	// sessions, and same-target Stop offers never duplicate an active send (#844).
	inFlight map[Key]chan struct{}
	// lastAgyNotice remembers the last notice typed into each Antigravity target pane while
	// it may still sit unsubmitted in the composer, so a later pass can recognize and erase
	// it even if a new unread message expanded the sequence range (#844).
	lastAgyNotice map[Key]string
}
type wakeResult struct{ State, Reason string }
type wakeBatch struct {
	Session     Session
	First, Last int64
	Attempts    int64
	// Notices is the highest count of notices that may have reached the agent (#250).
	Notices int64
	// Target is the session that the notice reaches: Session itself, or the current holder
	// of a participant's inbox (chunk 03).
	Target Session
}

const (
	wakeBackoffMax = 5 * time.Minute
	wakeBusyPoll   = 3 * time.Second
	// A notice that may have reached the agent waits for a read: 2 minutes after the first
	// notice, doubling to 16 minutes. A message that is not handled after wakeNoticeLimit
	// notices fails (#250).
	wakeReadWait    = 2 * time.Minute
	wakeReadWaitMax = 16 * time.Minute
	wakeNoticeLimit = 4
)

// unhandled selects the messages that the recipient has neither acknowledged nor read.
const unhandled = `m.seq>max(s.acked_through,s.read_through)`

// readWait is the time that the agent has to read its inbox after its n-th notice.
func readWait(notices int64) time.Duration {
	wait := wakeReadWait
	for i := int64(1); i < notices && wait < wakeReadWaitMax; i++ {
		wait *= 2
	}
	return min(wait, wakeReadWaitMax)
}

// reachedAgent reports whether a wake result may have put the notice in front of the agent:
// a provider accepted it, or the transport cannot confirm that it did not.
func reachedAgent(result wakeResult) bool {
	return result.State == "notified" ||
		result.State == "uncertain" && result.Reason != "attempt_in_progress" &&
			result.Reason != "invalid_adapter_result" && result.Reason != "pane_enter_not_sent"
}

func wakeBackoff(attempts int64) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	if attempts > 9 {
		return wakeBackoffMax
	}
	delay := time.Second * time.Duration(1<<uint(attempts-1))
	if delay > wakeBackoffMax {
		return wakeBackoffMax
	}
	return delay
}
func wakeNotice(batch wakeBatch) string {
	// Native IDs are opaque. JSON quoting prevents newlines or quoting in an ID from
	// adding instructions; the only information here is the inbox and sequence range.
	family, _ := json.Marshal(batch.Session.Family)
	id, _ := json.Marshal(batch.Session.ID)
	if batch.Target.Family == "grok" || batch.Session.Family == "grok" {
		return fmt.Sprintf("Koinon inbox %s:%s has waiting sequence range %d-%d. Read your Koinon inbox and do the work that its messages ask for.", family, id, batch.First, batch.Last)
	}
	return fmt.Sprintf("Koinon inbox %s:%s has waiting sequence range %d-%d. Read your Koinon inbox.", family, id, batch.First, batch.Last)
}

// wakeRecipient returns an active inbox's session and the session that its notice reaches:
// the session itself, or the active holder of a participant. ok is false while there is none.
func (s *Store) wakeRecipient(ctx context.Context, key Key) (session, target Session, ok bool, err error) {
	session, err = scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, key.Family, key.ID), s.now().UnixMilli())
	if errors.Is(err, ErrMissing) {
		// A participant's inbox row exists once a message was sent to its address.
		return session, target, false, nil
	}
	if err != nil || session.State != "active" {
		return session, target, false, err
	}
	target = session
	if isParticipantID(key.ID) {
		// A participant's messages wait while no active session holds it.
		var holder, repository, role string
		if err := s.db.QueryRowContext(ctx, `SELECT holder_id,repository,role FROM names WHERE kind='alias' AND name=?`,
			key.ID[len(participantPrefix):]).Scan(&holder, &repository, &role); err != nil {
			return session, target, false, err
		}
		if holder == "" {
			return session, target, false, nil
		}
		if target, err = scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, key.Family, holder), s.now().UnixMilli()); err != nil {
			return session, target, false, err
		}
		if target.State != "active" || target.Address != key.ID[len(participantPrefix):] || !target.HoldsAddress {
			return session, target, false, nil
		}
	}
	return session, target, true, nil
}

// dueWake is the condition of the messages whose next wake is due. A time beyond the
// longest wait comes from a clock that moved back, and is due as well.
const dueWake = `m.delivery_state IN ('waiting','uncertain','notified') AND (m.wake_next_at<=? OR m.wake_next_at>?)`

// At Stop, the pane adapter's retry delay does not prevent an offer if it sent no notice.
// A notice that may have reached the agent still gets its full read wait.
const dueWakeOrStop = `((` + dueWake + `) OR (? AND (m.delivery_state='waiting'
 OR (m.delivery_state='uncertain' AND m.wake_reason='pane_enter_not_sent'))))`

// The wake queries read an inbox's messages after its handled sequence only, through the
// (recipient_family, recipient_id, seq) index: a message keeps its delivery state after it
// is read, so a query that selects by delivery state reads every handled message (#756).
const (
	// wakeBatchQuery reads the first run of due unhandled messages of one inbox.
	wakeBatchQuery = `WITH pending AS (SELECT m.seq,m.wake_attempts,m.wake_notices,` + dueWakeOrStop + ` AS due
 FROM messages m JOIN sessions s ON s.family=m.recipient_family AND s.id=m.recipient_id
 WHERE m.recipient_family=? AND m.recipient_id=? AND ` + unhandled + `),
 start AS (SELECT MIN(seq) AS first FROM pending WHERE due),
 gap AS (SELECT MIN(p.seq) AS seq FROM pending p,start WHERE NOT p.due AND p.seq>start.first)
 SELECT MIN(p.seq),MAX(p.seq),COALESCE(MAX(p.wake_attempts),0),COALESCE(MAX(p.wake_notices),0)
 FROM pending p,start,gap WHERE p.due AND (gap.seq IS NULL OR p.seq<gap.seq)`
	// failUnhandledQuery fails the due unhandled messages of one inbox at the notice limit.
	failUnhandledQuery = `UPDATE messages AS m SET delivery_state='failed',delivery_updated_at=?,wake_next_at=0,
 delivery_reason=CASE WHEN m.delivery_reason='' THEN 'not_read' ELSE m.delivery_reason END
 FROM sessions s WHERE s.family=m.recipient_family AND s.id=m.recipient_id AND m.recipient_family=? AND m.recipient_id=?
 AND ` + unhandled + ` AND ` + dueWake + ` AND m.wake_notices>=? RETURNING id,delivery_reason`
	// turnFailureQuery applies one failed turn to an inbox's noticed messages.
	turnFailureQuery = `UPDATE messages AS m SET delivery_reason=?,delivery_updated_at=?,
 wake_next_at=CASE WHEN m.wake_notices>=? THEN ? ELSE m.wake_next_at END
 FROM sessions s WHERE s.family=m.recipient_family AND s.id=m.recipient_id AND m.recipient_family=? AND m.recipient_id=?
 AND ` + unhandled + ` AND m.delivery_state IN ('notified','uncertain') AND m.wake_notices>0 AND m.delivery_reason=''
 AND m.wake_reason<>'attempt_in_progress' AND m.delivery_updated_at<?`
	// wakeHealthStatesQuery counts the unhandled messages of the sessions that are not retired.
	wakeHealthStatesQuery = `SELECT COALESCE(SUM(m.delivery_state='waiting'),0),COALESCE(SUM(m.delivery_state='uncertain'),0),
 COALESCE(SUM(m.delivery_state='notified'),0),COALESCE(SUM(m.delivery_state='failed'),0)
 FROM messages m JOIN sessions s ON s.family=m.recipient_family AND s.id=m.recipient_id WHERE ` + unhandled + `
 AND s.retired_at=0 AND s.family!='maintainer'`
	// wakeHealthReasonsQuery counts those messages by wake reason.
	wakeHealthReasonsQuery = `SELECT wake_reason,COUNT(*) FROM messages m JOIN sessions s ON s.family=m.recipient_family AND s.id=m.recipient_id WHERE ` + unhandled + ` AND s.retired_at=0 AND wake_reason<>'' GROUP BY wake_reason ORDER BY wake_reason`
)

// wakeKeysQuery lists up to 16 active inboxes with an unhandled message matching condition.
// A worker submission needs a live participant holder and, for Antigravity, a recorded pane
// on a supported platform. Stop-only targets take no worker slot or retry backoff. The
// limit pass also lists inboxes without an active holder or pane. GLOB matches the
// participant prefix with case.
func wakeTargetFilter() string {
	target := `CASE WHEN s.id GLOB '` + participantPrefix + `*' THEN EXISTS (
 SELECT 1 FROM names n JOIN sessions h ON h.family=n.family AND h.id=n.holder_id
 WHERE n.name=substr(s.id,` + strconv.Itoa(len(participantPrefix)+1) + `) AND n.kind='alias' AND n.family=s.family
 AND h.retired_at=0 AND h.expires_at>?
 AND (h.family!='agy' OR (h.host_pid>1 AND h.host_start>0 AND h.tmux_socket!='' AND h.tmux_pane!='')))
 ELSE (s.family!='agy' OR (s.host_pid>1 AND s.host_start>0 AND s.tmux_socket!='' AND s.tmux_pane!='')) END`
	if !agyPaneWakeSupported() {
		target = `s.family!='agy' AND ` + target
	}
	return target
}

func wakeKeysQuery(condition string, submitting bool) string {
	target := ""
	if submitting {
		target = "\n AND (" + wakeTargetFilter() + ")"
	}
	return `SELECT s.family,s.id FROM sessions s
 WHERE s.retired_at=0 AND s.expires_at>? AND s.family!='maintainer'` + target + `
 AND EXISTS (SELECT 1 FROM messages m WHERE m.recipient_family=s.family AND m.recipient_id=s.id
 AND ` + unhandled + ` AND ` + condition + `)
 ORDER BY s.family,s.id LIMIT 16`
}

func (s *Store) dueArgs() (int64, int64) {
	now := s.now().UnixMilli()
	return now, now + max(wakeBackoffMax, wakeReadWaitMax).Milliseconds()
}

func (s *Store) pendingWake(ctx context.Context, key Key, offer bool) (*wakeBatch, error) {
	session, target, ok, err := s.wakeRecipient(ctx, key)
	if err != nil || !ok {
		return nil, err
	}
	var first, last sql.NullInt64
	var attempts, notices int64
	now, later := s.dueArgs()
	// The batch is the first run of due messages: it stops before an unhandled message whose
	// wait has not ended, so a notice's range names only due messages. A later run is the
	// next batch.
	err = s.db.QueryRowContext(ctx, wakeBatchQuery, now, later, offer, key.Family, key.ID).
		Scan(&first, &last, &attempts, &notices)
	if err != nil {
		return nil, err
	}
	if !first.Valid {
		return nil, nil
	}
	return &wakeBatch{session, first.Int64, last.Int64, attempts, notices, target}, nil
}

// recordWake records an attempt's start (attempt_in_progress) on the batch's due messages,
// or its result on the messages that its start marked. A message in the range whose wait
// has not ended keeps its count and wait (#250).
func (s *Store) recordWake(ctx context.Context, b wakeBatch, result wakeResult, attempts int64, offer bool) error {
	tx, err := s.begin(ctx, control)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.now().UnixMilli()
	delay := wakeBackoff(attempts)
	if result.State == "waiting" && result.Reason == "receiver_busy" {
		// An observed busy receiver has not failed a submission. Keep its prior
		// attempt count and poll promptly so the next idle turn is not delayed.
		attempts = b.Attempts
		delay = wakeBusyPoll
	}
	reached := 0
	if reachedAgent(result) {
		// Each message has until its own read wait ends to be read; the next notice waits.
		reached = 1
	}
	// delivery_reason says why the last notice was not handled. A new attempt for a message
	// that already had a notice, with no other reason recorded, finds it not read; a notice
	// that may have reached the agent starts with no reason.
	marked := `delivery_state='uncertain' AND wake_reason='attempt_in_progress'`
	args := []any{}
	if result.Reason == "attempt_in_progress" {
		marked = dueWakeOrStop
		due, later := s.dueArgs()
		args = append(args, due, later, offer)
	}
	res, err := tx.ExecContext(ctx, `UPDATE messages AS m SET delivery_state=?,delivery_updated_at=?,
 delivery_reason=CASE WHEN ?='failed' THEN ? WHEN ?=1 THEN '' WHEN wake_notices>0 AND delivery_reason='' THEN 'not_read' ELSE delivery_reason END,
 wake_reason=?,wake_attempts=?,wake_notices=wake_notices+?,
 wake_next_at=CASE WHEN ?='failed' THEN 0 WHEN ?=0 THEN ? WHEN wake_notices=0 THEN ? WHEN wake_notices=1 THEN ? WHEN wake_notices=2 THEN ? ELSE ? END
 WHERE recipient_family=? AND recipient_id=? AND seq BETWEEN ? AND ?
 AND seq>(SELECT max(acked_through,read_through) FROM sessions WHERE family=? AND id=?) AND `+marked,
		append([]any{result.State, now, result.State, result.Reason, reached, result.Reason, attempts, reached,
			result.State, reached, now + delay.Milliseconds(), now + readWait(1).Milliseconds(), now + readWait(2).Milliseconds(),
			now + readWait(3).Milliseconds(), now + readWait(4).Milliseconds(),
			b.Session.Family, b.Session.ID, b.First, b.Last, b.Session.Family, b.Session.ID}, args...)...)
	if err != nil {
		return tx.fail(err)
	}
	if result.State == "failed" {
		if updated, _ := res.RowsAffected(); updated > 0 {
			recipient := b.Session.Name
			if isParticipantID(b.Session.ID) {
				recipient = b.Session.ID[len(participantPrefix):]
			}
			body := fmt.Sprintf("Koinon: Wake notice for %s (seq %d-%d) failed (%s). Delivery state: failed.",
				recipient, b.First, b.Last, result.Reason)
			if err = s.noticeMaintainer(ctx, tx, now, body); err != nil {
				return tx.fail(err)
			}
		}
	}
	return tx.Commit()
}

// claimWake selects and marks the due batch under wake.mu, returning the claimed batch and
// notice for the caller to send without holding wake.mu (#844). For an Antigravity Stop
// offer (offer=true), it records stop_offered immediately and returns no batch to send.
func (s *Store) claimWake(ctx context.Context, key Key, offer bool) (batch *wakeBatch, notice string, attempts int64, send func(context.Context, Session, string) wakeResult, err error) {
	// Caller holds wake.mu, also held by Ack, Retire and Register. No external
	// provider response or error text is stored; reasons are fixed adapter codes.
	b, err := s.pendingWake(ctx, key, offer)
	if err != nil || b == nil {
		return nil, "", 0, nil, err
	}
	if s.wake.inFlight[key] != nil || s.wake.inFlight[Key{b.Target.Family, b.Target.ID}] != nil {
		return nil, "", 0, nil, nil
	}
	if offer && b.Target.Family != "agy" {
		return nil, "", 0, nil, nil
	}
	// A managed context cycle owns the target's pane from ready through pickup (#196): the
	// wake waits, still due and not delivered, so no notice text interleaves with its input.
	if held, err := s.paneHeldByCycle(ctx, Key{b.Target.Family, b.Target.ID}); err != nil || held {
		return nil, "", 0, nil, err
	}
	if b.Notices >= wakeNoticeLimit {
		if err = s.failUnhandled(ctx, key); err != nil {
			return nil, "", 0, nil, err
		}
		if b, err = s.pendingWake(ctx, key, offer); err != nil || b == nil {
			return nil, "", 0, nil, err
		}
	}
	attempts = b.Attempts + 1
	if attempts > 64 {
		attempts = 64
	}
	// Durable before the external side effect. A killed daemon leaves uncertainty
	// that the restarted worker retries, even if the provider already accepted it.
	if err = s.recordWake(ctx, *b, wakeResult{"uncertain", "attempt_in_progress"}, attempts, offer); err != nil {
		return nil, "", 0, nil, err
	}
	notice = wakeNotice(*b)
	// A range that holds decision verdict messages names their verdict IDs (#206, chunk 02).
	suffix, err := s.verdictNoticeSuffix(ctx, *b)
	if err != nil {
		return nil, "", 0, nil, err
	}
	notice += suffix
	// A range that holds an unfinished managed cycle's request names the cycle (#445).
	if suffix, err = s.cycleNoticeSuffix(ctx, *b); err != nil {
		return nil, "", 0, nil, err
	}
	notice += suffix
	if offer {
		// The Stop hook returns the notice to the agent's turn: it counts as a notice (#250).
		if err = s.recordWake(ctx, *b, uncertain("stop_offered"), attempts, offer); err != nil {
			return nil, "", 0, nil, err
		}
		return nil, notice, attempts, nil, nil
	}
	return b, notice, attempts, s.wake.send, nil
}

// waitWakeInFlightOnce waits for at most one in-flight wake submission targeting any of keys
// to finish, releasing wake.mu while waiting so unrelated sessions stay unblocked (#844).
// It reports whether it had to release wake.mu to wait. Caller holds wake.mu; wake.mu is held on return.
func (s *Store) waitWakeInFlightOnce(ctx context.Context, keys ...Key) (bool, error) {
	var wait chan struct{}
	for _, k := range keys {
		if ch := s.wake.inFlight[k]; ch != nil {
			wait = ch
			break
		}
	}
	if wait == nil {
		return false, nil
	}
	s.wake.mu.Unlock()
	select {
	case <-wait:
		s.wake.mu.Lock()
		return true, nil
	case <-ctx.Done():
		s.wake.mu.Lock()
		return false, ctx.Err()
	}
}

// waitWakeInFlight waits for any in-flight wake submission targeting any of keys to finish,
// releasing wake.mu while waiting so unrelated sessions stay unblocked (#844).
// Caller holds wake.mu; wake.mu is held on return.
func (s *Store) waitWakeInFlight(ctx context.Context, keys ...Key) error {
	for {
		waited, err := s.waitWakeInFlightOnce(ctx, keys...)
		if err != nil || !waited {
			return err
		}
	}
}

// deliverWake claims a due batch under wake.mu, runs the wake adapter without holding
// wake.mu so Stop hooks and unrelated sessions stay unblocked during pane I/O, and
// records the result under wake.mu. Same-target Ack, ContextCycleReady, Register, Mutate,
// chooseHolder, markPurge and stepCompaction synchronize on inFlight (#844).
func (s *Store) deliverWake(ctx context.Context, key Key) error {
	s.wake.mu.Lock()
	if err := s.waitWakeInFlight(ctx, key); err != nil {
		s.wake.mu.Unlock()
		return err
	}
	b, notice, attempts, send, err := s.claimWake(ctx, key, false)
	if err != nil || b == nil {
		s.wake.mu.Unlock()
		return err
	}
	targetKey := Key{b.Target.Family, b.Target.ID}
	sessionKey := Key{b.Session.Family, b.Session.ID}
	if s.wake.inFlight == nil {
		s.wake.inFlight = map[Key]chan struct{}{}
	}
	done := make(chan struct{})
	s.wake.inFlight[targetKey] = done
	s.wake.inFlight[sessionKey] = done
	s.wake.mu.Unlock()

	result := wakeResult{"waiting", "adapter_unavailable"}
	if send != nil {
		result = send(ctx, b.Target, notice)
	}
	if result.State != "waiting" && result.State != "notified" && result.State != "uncertain" && result.State != "failed" {
		result = wakeResult{"uncertain", "invalid_adapter_result"}
	}

	s.wake.mu.Lock()
	err = s.recordWake(ctx, *b, result, attempts, false)
	if s.wake.inFlight[targetKey] == done {
		delete(s.wake.inFlight, targetKey)
	}
	if s.wake.inFlight[sessionKey] == done {
		delete(s.wake.inFlight, sessionKey)
	}
	close(done)
	s.wake.mu.Unlock()
	return err
}

func (s *Store) submitWake(ctx context.Context, key Key, offer bool) (string, error) {
	b, notice, attempts, send, err := s.claimWake(ctx, key, offer)
	if err != nil || b == nil {
		return notice, err
	}
	result := wakeResult{"waiting", "adapter_unavailable"}
	if send != nil {
		result = send(ctx, b.Target, notice)
	}
	if result.State != "waiting" && result.State != "notified" && result.State != "uncertain" && result.State != "failed" {
		result = wakeResult{"uncertain", "invalid_adapter_result"}
	}
	if err = s.recordWake(ctx, *b, result, attempts, offer); err != nil {
		return "", err
	}
	return notice, nil
}

// failUnhandled fails an inbox's due messages that had wakeNoticeLimit notices without a
// read, with the reason of the last notice, and puts one content-free notice in the
// maintainer's inbox in the same transaction. Their wakes stop; the recipient still finds
// them unread. Caller holds wake.mu.
func (s *Store) failUnhandled(ctx context.Context, key Key) error {
	session, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, key.Family, key.ID), s.now().UnixMilli())
	if err != nil {
		return err
	}
	tx, err := s.begin(ctx, control)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now, later := s.dueArgs()
	rows, err := tx.QueryContext(ctx, failUnhandledQuery,
		now, key.Family, key.ID, now, later, wakeNoticeLimit)
	if err != nil {
		return tx.fail(err)
	}
	var ids []int64
	reasons := map[string]bool{}
	for rows.Next() {
		var id int64
		var reason string
		if err = rows.Scan(&id, &reason); err != nil {
			rows.Close()
			return err
		}
		ids, reasons[reason] = append(ids, id), true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return tx.fail(err)
	}
	if len(ids) == 0 {
		return nil
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var listed []string
	for _, id := range ids[:min(len(ids), 10)] {
		listed = append(listed, strconv.FormatInt(id, 10))
	}
	if len(ids) > 10 {
		listed = append(listed, fmt.Sprintf("and %d more", len(ids)-10))
	}
	var why []string
	for reason := range reasons {
		why = append(why, reason)
	}
	sort.Strings(why)
	recipient := session.Name
	if isParticipantID(key.ID) {
		recipient = key.ID[len(participantPrefix):]
	}
	body := fmt.Sprintf("Koinon: %s %s to %s %s not handled after %d notices (%s). Delivery state: failed.",
		plural(len(ids), "Message", "Messages"), strings.Join(listed, ", "), recipient, plural(len(ids), "was", "were"), wakeNoticeLimit, strings.Join(why, ", "))
	if err = s.noticeMaintainer(ctx, tx, now, body); err != nil {
		return tx.fail(err)
	}
	return tx.Commit()
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// noticeMaintainer puts a daemon notice in the maintainer's inbox. Its body is built from
// fixed text, message IDs, names and reason codes; it never holds peer text.
func (s *Store) noticeMaintainer(ctx context.Context, tx *writeTx, now int64, body string) error {
	var seq int64
	if err := tx.QueryRowContext(ctx, `UPDATE sessions SET last_seq=last_seq+1 WHERE family=? AND id=? RETURNING last_seq`,
		maintainerKey.Family, maintainerKey.ID).Scan(&seq); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO messages(recipient_family,recipient_id,seq,sender_family,
		sender_id,sender_name,body,created_at,delivery_updated_at) VALUES (?,?,?,'koinon','koinon','koinon',?,?,?)`,
		maintainerKey.Family, maintainerKey.ID, seq, body, now, now)
	if err != nil {
		return err
	}
	return bumpChange(ctx, tx, changeInbox)
}

// checkTurns records a failed turn that a Codex session reported after a message's last
// notice (#250), in the session's own inbox and in the participant inbox that it holds: the
// reason turn_failed:CODE replaces not_read, and a message at the notice limit fails at
// once. Each reported failure is applied once. Other families report no turn result.
func (s *Store) checkTurns(ctx context.Context) error {
	type failure struct {
		key  Key
		code string
		at   int64
	}
	var failures []failure
	s.observed.mu.Lock()
	for key, groups := range s.observed.byKey {
		if v, ok := groups["activity"]; ok && key.Family == "codex" && v.TurnError != "" {
			failures = append(failures, failure{key, v.TurnError, v.At})
		}
	}
	s.observed.mu.Unlock()
	s.wake.mu.Lock()
	defer s.wake.mu.Unlock()
	seen := map[Key]int64{}
	for _, f := range failures {
		if s.wake.turns[f.key] == f.at {
			seen[f.key] = f.at
			continue
		}
		session, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, f.key.Family, f.key.ID), s.now().UnixMilli())
		if errors.Is(err, ErrMissing) {
			continue
		}
		if err != nil {
			return err
		}
		if session.State == "active" {
			inboxes := []Key{f.key}
			if session.Alias != "" {
				inboxes = append(inboxes, Key{f.key.Family, participantKey(session.Alias)})
			}
			for _, inbox := range inboxes {
				if err := s.recordTurnFailure(ctx, inbox, f.code, f.at, s.now().UnixMilli()); err != nil {
					return err
				}
			}
		}
		seen[f.key] = f.at
	}
	s.wake.turns = seen
	return nil
}

// recordTurnFailure applies one failed turn to an inbox's messages noticed before it.
// Caller holds wake.mu.
func (s *Store) recordTurnFailure(ctx context.Context, k Key, code string, at, now int64) error {
	tx, err := s.begin(ctx, control)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, turnFailureQuery,
		"turn_failed:"+code, now, wakeNoticeLimit, now, k.Family, k.ID, at); err != nil {
		return tx.fail(err)
	}
	return tx.Commit()
}

// wakeKeys reads only messages after each inbox's handled sequence, through the recipient and
// sequence index. A read message keeps its delivery state, so a pass with no work reads no
// handled messages (#756).
func (s *Store) wakeKeys(ctx context.Context, submitting bool, condition string, args ...any) ([]Key, error) {
	now := []any{s.now().UnixMilli()}
	if submitting {
		now = append(now, now[0])
	}
	rows, err := s.db.QueryContext(ctx, wakeKeysQuery(condition, submitting), append(now, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []Key
	for rows.Next() {
		var k Key
		if err = rows.Scan(&k.Family, &k.ID); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

const (
	wakeActiveDefault = time.Second
	wakeIdleDefault   = 60 * time.Second
)

func (s *Store) signalWake() {
	if s == nil || s.wakeSignal == nil {
		return
	}
	select {
	case s.wakeSignal <- struct{}{}:
	default:
	}
}

func (s *Store) wakeIntervals() (active, idle time.Duration) {
	active, idle = s.wakeActiveInterval, s.wakeIdleInterval
	if active <= 0 {
		active = wakeActiveDefault
	}
	if idle <= 0 {
		idle = wakeIdleDefault
	}
	return active, idle
}

// hasPendingWakesQuery uses the same recipient and sequence index as wakeKeysQuery.
func hasPendingWakesQuery() string {
	return `SELECT EXISTS(SELECT 1 FROM sessions s
		WHERE s.retired_at=0 AND s.expires_at>? AND s.family!='maintainer'
		AND EXISTS (SELECT 1 FROM messages m WHERE m.recipient_family=s.family AND m.recipient_id=s.id
		AND ` + unhandled + ` AND m.delivery_state IN ('waiting','uncertain','notified')
		AND (m.wake_notices>=? OR (` + wakeTargetFilter() + `))))`
}

func (s *Store) hasPendingWakes(ctx context.Context) bool {
	now := s.now().UnixMilli()
	var pending int
	err := s.db.QueryRowContext(ctx, hasPendingWakesQuery(), now, wakeNoticeLimit, now).Scan(&pending)
	return err != nil || pending != 0
}

func (s *Store) wakeStep(ctx context.Context) error {
	if err := s.checkTurns(ctx); err != nil {
		return wakePassError{"check_turns", err}
	}
	// Messages at the notice limit fail when their wait ends, in every family's inbox,
	// Antigravity's too, and whether or not a participant has an active holder. They leave
	// this set, so they never hold the 16 places.
	now, later := s.dueArgs()
	exhausted, err := s.wakeKeys(ctx, false, dueWake+` AND m.wake_notices>=?`, now, later, wakeNoticeLimit)
	if err != nil {
		return wakePassError{"list_exhausted", err}
	}
	for _, k := range exhausted {
		s.wake.mu.Lock()
		err = s.failUnhandled(ctx, k)
		s.wake.mu.Unlock()
		if err != nil {
			return wakePassError{"fail_unhandled", err}
		}
	}
	keys, err := s.wakeKeys(ctx, true, dueWake, now, later)
	if err != nil {
		return wakePassError{"list_due", err}
	}
	for _, k := range keys {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = s.deliverWake(ctx, k); err != nil {
			return wakePassError{"submit_wake", err}
		}
	}
	s.pendingWakes.Store(len(exhausted) > 0 || len(keys) > 0 || s.hasPendingWakes(ctx))
	return nil
}
func (d *Daemon) maintainWake() {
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
	activeInterval, idleInterval := d.store.wakeIntervals()
	timer := time.NewTimer(idleInterval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		err := d.wakePass(ctx)
		d.recordWakePass(ctx, err)
		wait := idleInterval
		if err != nil || d.store.pendingWakes.Load() {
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
		case <-d.store.wakeSignal:
		case <-timer.C:
		}
	}
}

// WakeHealth is a content-free projection. Reasons are adapter codes, never provider output.
// It counts the messages to sessions that are not retired, which the wake loop retries (#486).
func (s *Store) WakeHealth(ctx context.Context) (map[string]any, error) {
	var waiting, uncertain, notified, failed int64
	err := s.db.QueryRowContext(ctx, wakeHealthStatesQuery).Scan(&waiting, &uncertain, &notified, &failed)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, wakeHealthReasonsQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reasons := map[string]int64{}
	for rows.Next() {
		var reason string
		var n int64
		if err = rows.Scan(&reason, &n); err != nil {
			return nil, err
		}
		reasons[reason] = n
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// The database reads are finished before taking the submission boundary.
	s.wake.mu.Lock()
	fault := s.wake.fault
	var lastFault *wakeFault
	if s.wake.lastFault != nil {
		copy := *s.wake.lastFault
		copy.ErrorTypes = append([]string(nil), copy.ErrorTypes...)
		if copy.SQLiteCode != nil {
			code := *copy.SQLiteCode
			copy.SQLiteCode = &code
		}
		lastFault = &copy
	}
	s.wake.mu.Unlock()
	return map[string]any{"waiting": waiting, "uncertain": uncertain, "notified": notified, "failed": failed, "reasons": reasons, "fault": fault, "last_fault": lastFault}, nil
}

func (s *Store) closeWake() {
	s.wake.mu.Lock()
	cleanup, done := s.wake.cleanup, s.wake.replyDone
	s.wake.mu.Unlock()
	if cleanup != nil {
		cleanup()
		<-done
	}
}

// offerWake is the notice that an Antigravity session's Stop boundary offers: its own
// inbox's waiting range or, when that has none, the waiting range of the participant inbox
// that it holds. Caller holds wake.mu.
func (s *Store) offerWake(ctx context.Context, caller Key) (string, error) {
	notice, err := s.submitWake(ctx, caller, true)
	if err != nil || notice != "" {
		return notice, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", err
	}
	address, err := heldAddress(ctx, tx, s.now().UnixMilli(), caller)
	tx.Rollback()
	if err != nil || address == "" {
		return "", err
	}
	return s.submitWake(ctx, Key{caller.Family, participantKey(address)}, true)
}
