package core

import (
	"context"
)

// The audit log of dashboard actions (sprint chunk 09). A record names the time, the
// action, its target, the result and a fixed reason code; it never holds a message body,
// a credential or a secret. An accepted action writes its record in the transaction that
// makes the change, so the record exists exactly when the change does.

const (
	auditRetention = 90 * 86400 * 1000 // milliseconds
	auditMax       = 10000
	auditPage      = 100
)

// AuditRecord is one audit log entry.
type AuditRecord struct {
	ID     int64  `json:"id"`
	At     int64  `json:"at"`
	Action string `json:"action"`
	Target string `json:"target"`
	Result string `json:"result"`
	Reason string `json:"reason,omitempty"`
}

type auditContextKey struct{}

// pendingAudit is the record of one action. The first write transaction that commits
// under its context writes it; written then stays true.
type pendingAudit struct {
	action, target string
	// origin names who made the change: "dashboard", "mcp:NAME" for a maintainer client
	// (PDR 009, Decision 4), "cli" or "agent PEER" (#391).
	origin string
	// host is the Host of the dashboard page that posted a verdict, so a verdict on an
	// unexpected card shows which dashboard sent it (#800).
	host    string
	written bool
}

// recordTarget is the target as the record stores it, with the change's origin.
func (p *pendingAudit) recordTarget() string {
	target := p.target
	if p.origin != "" {
		target += " by " + p.origin
	}
	if p.host != "" {
		target += " at " + p.host
	}
	return target
}

// setAuditTarget names what an accepted change did, once the store knows it.
func setAuditTarget(ctx context.Context, target string) {
	if p, _ := ctx.Value(auditContextKey{}).(*pendingAudit); p != nil {
		p.target = target
	}
}

// withAudit returns a context under which the next committed write records the action,
// with the origin of the request's context.
func withAudit(ctx context.Context, action, target string) (context.Context, *pendingAudit) {
	p := &pendingAudit{action: action, target: target, origin: originOf(ctx)}
	if a := signedOf(ctx); a != nil {
		p.origin = a.signerText()
	}
	return context.WithValue(ctx, auditContextKey{}, p), p
}

type originContextKey struct{}

// withOrigin marks a request's context with the maintainer client that made it: "dashboard"
// for a dashboard request, "mcp:NAME" for a maintainer token's. The audit record, a verdict
// and an acknowledgement record it as via.
func withOrigin(ctx context.Context, origin string) context.Context {
	return context.WithValue(ctx, originContextKey{}, origin)
}

// originOf is the origin that withOrigin set, or "".
func originOf(ctx context.Context) string {
	origin, _ := ctx.Value(originContextKey{}).(string)
	return origin
}

// noAudit is ctx without a pending record, for the writes that record the log itself.
func noAudit(ctx context.Context) context.Context {
	return context.WithValue(context.WithoutCancel(ctx), auditContextKey{}, (*pendingAudit)(nil))
}

// writeAudit inserts the pending accepted record of the transaction's context into the
// transaction that the operation marked as its own change. It runs inside Commit, before
// the page check, so a record that does not fit refuses the whole transaction.
func (t *writeTx) writeAudit() (*pendingAudit, error) {
	p, _ := t.ctx.Value(auditContextKey{}).(*pendingAudit)
	if p == nil || p.written || !t.audited {
		return nil, nil
	}
	_, err := t.Tx.ExecContext(t.ctx, `INSERT INTO audit(at,action,target,result) VALUES (?,?,?,'accepted')`,
		t.s.now().UnixMilli(), p.action, p.recordTarget())
	return p, err
}

// auditRefusal records an action that was refused after the request checks passed. It
// is written only when storage can hold it; a refusal without a record is still a refusal.
func (s *Store) auditRefusal(ctx context.Context, p *pendingAudit, reason string) {
	if p == nil || p.written {
		return
	}
	ctx = noAudit(ctx)
	tx, err := s.begin(ctx, ordinary)
	if err != nil {
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit(at,action,target,result,reason) VALUES (?,?,?,'refused',?)`,
		s.now().UnixMilli(), p.action, p.recordTarget(), reason); err != nil {
		tx.fail(err)
		return
	}
	if tx.Commit() == nil {
		p.written = true
	}
}

// auditPendingAccepted writes the pending record of ctx as accepted, with its origin, for an
// action whose change is outside the store, such as the link's files (#670).
func (s *Store) auditPendingAccepted(ctx context.Context) error {
	p, _ := ctx.Value(auditContextKey{}).(*pendingAudit)
	if p == nil || p.written {
		return nil
	}
	ctx = noAudit(ctx)
	tx, err := s.begin(ctx, ordinary)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit(at,action,target,result) VALUES (?,?,?,'accepted')`,
		s.now().UnixMilli(), p.action, p.recordTarget()); err != nil {
		return tx.fail(err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	p.written = true
	return nil
}

// auditAccepted records an accepted action that changes no stored data, such as a login
// with the maintainer secret. The action proceeds only when the record is written.
func (s *Store) auditAccepted(ctx context.Context, action, target string) error {
	ctx = noAudit(ctx)
	tx, err := s.begin(ctx, ordinary)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit(at,action,target,result) VALUES (?,?,?,'accepted')`,
		s.now().UnixMilli(), action, target); err != nil {
		return tx.fail(err)
	}
	return tx.Commit()
}

// auditLaunch writes the record of a launch before the launcher runs, as `started`, and
// returns its ID; finishLaunch sets the result after the launcher returns. Its fixed codes
// are short, so the update fits the reserve.
func (s *Store) auditLaunch(ctx context.Context, target string) (int64, error) {
	ctx = noAudit(ctx)
	tx, err := s.begin(ctx, ordinary)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT INTO audit(at,action,target,result) VALUES (?,'launch',?,'started')`,
		s.now().UnixMilli(), target)
	if err != nil {
		return 0, tx.fail(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func (s *Store) finishLaunch(ctx context.Context, id int64, result, reason string) error {
	ctx = noAudit(ctx)
	tx, err := s.begin(ctx, control)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE audit SET result=?,reason=? WHERE id=?`, result, reason, id); err != nil {
		return tx.fail(err)
	}
	return tx.Commit()
}

// closeStartedAuditRuns marks records that a previous daemon left `started`:
// their result is unknown. A failure leaves them as they are.
func (s *Store) closeStartedAuditRuns(ctx context.Context) error {
	ctx = noAudit(ctx)
	tx, err := s.begin(ctx, control)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE audit SET result='unknown',reason='daemon_restarted' WHERE action IN ('launch','verdict-exec') AND result='started'`); err != nil {
		return tx.fail(err)
	}
	return tx.Commit()
}

// trimAudit removes audit records and participant events past the retention and beyond the
// newest auditMax of each. Removal is reclamation; it may use the reserve.
func (s *Store) trimAudit(ctx context.Context) error {
	ctx = noAudit(ctx)
	tx, err := s.begin(ctx, control)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM audit WHERE at<? OR id<=(SELECT id FROM audit ORDER BY id DESC LIMIT 1 OFFSET ?)`,
		s.now().UnixMilli()-auditRetention, auditMax); err != nil {
		return tx.fail(err)
	}
	// Participant events follow the audit log's bounds.
	if _, err := tx.ExecContext(ctx, `DELETE FROM participant_events WHERE at<? OR id<=(SELECT id FROM participant_events ORDER BY id DESC LIMIT 1 OFFSET ?)`,
		s.now().UnixMilli()-auditRetention, auditMax); err != nil {
		return tx.fail(err)
	}
	return tx.Commit()
}
