package core

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"
)

type dashboardCycleRow struct {
	cycle   cycleRow
	pending bool
}

type dashboardKeptRead struct {
	revision int64
	epoch    string
}

type dashboardCyclesKey struct{}

func withDashboardCycles(ctx context.Context, page *dashboardCycles) context.Context {
	if page == nil {
		return ctx
	}
	return context.WithValue(ctx, dashboardCyclesKey{}, page)
}

func dashboardCyclesFromContext(ctx context.Context) *dashboardCycles {
	page, _ := ctx.Value(dashboardCyclesKey{}).(*dashboardCycles)
	return page
}

type dashboardCycles struct {
	rows            map[Key]dashboardCycleRow
	events          map[string][]CycleEvent
	refusals        map[string][]CycleRefusal
	blocked         map[Key]string
	conflict        bool
	kept            map[Key]dashboardKeptRead
	pins            map[Key]sessionHostPin
	sessions        map[Key]Session
	openCodeTargets map[string]LaunchTarget
	adapterPins     map[string]string
}

func (s *Store) dashboardCycles(ctx context.Context, sessions []Session, enables map[Key]ContextEnable, pins map[Key]sessionHostPin) (dashboardCycles, error) {
	bySession := make(map[Key]Session, len(sessions))
	for _, sess := range sessions {
		bySession[Key{sess.Family, sess.ID}] = sess
	}
	page := dashboardCycles{
		rows:     make(map[Key]dashboardCycleRow, len(sessions)),
		pins:     pins,
		sessions: bySession,
	}
	if len(sessions) == 0 {
		return page, nil
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer tx.Rollback()

	page.conflict, err = overwatchNameHeld(ctx, tx)
	if err != nil {
		return page, err
	}
	if err := page.loadKeptReads(ctx, tx); err != nil {
		return page, err
	}

	var args []any
	for _, session := range sessions {
		args = append(args, session.Family, session.ID)
	}
	values := strings.TrimSuffix(strings.Repeat("(?,?),", len(sessions)), ",")
	// Rank within each page key. A cycle may be newest for the requester, the successor, or both.
	cycles, err := cyclesWhere(ctx, tx, `rowid IN (
		WITH page(family,id) AS (VALUES `+values+`),
		ranked AS (
			SELECT c.rowid AS rid, ROW_NUMBER() OVER (
				PARTITION BY p.family,p.id ORDER BY c.created_at DESC,c.rowid
			) AS rank
			FROM context_cycles c JOIN page p ON p.family=c.family
				AND (p.id=c.session_id OR p.id=c.successor_id)
		)
		SELECT rid FROM ranked WHERE rank=1
	) ORDER BY created_at DESC,rowid`, args...)
	if err != nil {
		return page, err
	}
	for _, c := range cycles {
		for _, id := range []string{c.SessionID, c.SuccessorID} {
			if id == "" {
				continue
			}
			k := Key{c.Family, id}
			if _, found := page.rows[k]; !found {
				page.rows[k] = dashboardCycleRow{cycle: c}
			}
		}
	}
	if err := page.addPending(ctx, tx, sessions, enables, pins); err != nil {
		return page, err
	}

	ids := make([]any, 0, len(sessions))
	seen := make(map[string]bool, len(sessions))
	for _, session := range sessions {
		id := page.rows[Key{session.Family, session.ID}].cycle.ID
		if id != "" && !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	if err := page.loadOpenCodeTargets(ctx, tx, sessions); err != nil {
		return page, err
	}
	if len(ids) == 0 {
		return page, tx.Commit()
	}
	page.blocked, err = draftBlockedCycles(ctx, tx)
	if err != nil {
		return page, err
	}
	if err := page.loadAdapterPins(ctx, tx, ids); err != nil {
		return page, err
	}
	if err := page.loadHistory(ctx, tx, ids); err != nil {
		return page, err
	}
	return page, tx.Commit()
}

func (page *dashboardCycles) loadOpenCodeTargets(ctx context.Context, q querier, sessions []Session) error {
	var args []any
	seen := map[string]bool{}
	for _, sess := range sessions {
		if sess.Family != "opencode" || len(sess.WakeTarget) == 0 {
			continue
		}
		var wake struct {
			LaunchID string `json:"launch_id"`
		}
		if json.Unmarshal(sess.WakeTarget, &wake) == nil && wake.LaunchID != "" && !seen[wake.LaunchID] {
			seen[wake.LaunchID] = true
			args = append(args, wake.LaunchID)
		}
	}
	if len(args) == 0 {
		return nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")
	rows, err := q.QueryContext(ctx, `SELECT id, target FROM launches WHERE family='opencode' AND id IN (`+placeholders+`)`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	page.openCodeTargets = make(map[string]LaunchTarget, len(args))
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return err
		}
		var target LaunchTarget
		if json.Unmarshal([]byte(raw), &target) == nil && validAddress(target.Address) && len(target.Password) == 64 {
			if _, err := hex.DecodeString(target.Password); err == nil {
				page.openCodeTargets[id] = target
			}
		}
	}
	return rows.Err()
}

func (page *dashboardCycles) loadAdapterPins(ctx context.Context, q querier, ids []any) error {
	var dsIDs []any
	seen := map[string]bool{}
	for _, row := range page.rows {
		if row.cycle.Family == "deepseek" && row.cycle.ID != "" && !seen[row.cycle.ID] {
			seen[row.cycle.ID] = true
			dsIDs = append(dsIDs, row.cycle.ID)
		}
	}
	if len(dsIDs) == 0 {
		return nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(dsIDs)), ",")
	rows, err := q.QueryContext(ctx, `SELECT cycle_id, adapter_pin FROM context_cycles WHERE cycle_id IN (`+placeholders+`)`, dsIDs...)
	if err != nil {
		return err
	}
	defer rows.Close()
	page.adapterPins = make(map[string]string, len(dsIDs))
	for rows.Next() {
		var id, pin string
		if err := rows.Scan(&id, &pin); err != nil {
			return err
		}
		page.adapterPins[id] = pin
	}
	return rows.Err()
}

func (page *dashboardCycles) loadKeptReads(ctx context.Context, q querier) error {
	rows, err := q.QueryContext(ctx, `SELECT family,session_id,revision,kept_epoch FROM context_enables
		WHERE enabled=1 AND kept_revision=revision AND kept_read=0`)
	if err != nil {
		return err
	}
	defer rows.Close()
	page.kept = map[Key]dashboardKeptRead{}
	for rows.Next() {
		var k Key
		var retry dashboardKeptRead
		if err := rows.Scan(&k.Family, &k.ID, &retry.revision, &retry.epoch); err != nil {
			return err
		}
		page.kept[k] = retry
	}
	return rows.Err()
}

func (page *dashboardCycles) addPending(ctx context.Context, q querier, sessions []Session, enables map[Key]ContextEnable, pins map[Key]sessionHostPin) error {
	byAddress := make(map[Key]Session)
	byEpoch := make(map[Key]Session)
	var heldArgs, unheldArgs []any
	for _, session := range sessions {
		k := Key{session.Family, session.ID}
		if session.State != "active" || session.Subagent || enables[k].Enabled || page.rows[k].cycle.ID != "" {
			continue
		}
		if session.HoldsAddress && session.Address != "" {
			key := Key{session.Family, session.Address}
			byAddress[key] = session
			heldArgs = append(heldArgs, key.Family, key.ID)
		}
		byEpoch[k] = session
		unheldArgs = append(unheldArgs, k.Family, k.ID)
	}
	if len(heldArgs) == 0 && len(unheldArgs) == 0 {
		return nil
	}
	var matchClauses []string
	var args []any
	if len(heldArgs) > 0 {
		values := strings.TrimSuffix(strings.Repeat("(?,?),", len(heldArgs)/2), ",")
		matchClauses = append(matchClauses, `((family,address) IN (VALUES `+values+`))`)
		args = append(args, heldArgs...)
	}
	if len(unheldArgs) > 0 {
		values := strings.TrimSuffix(strings.Repeat("(?,?),", len(unheldArgs)/2), ",")
		matchClauses = append(matchClauses, `(held=0 AND (family,successor_epoch) IN (VALUES `+values+`))`)
		args = append(args, unheldArgs...)
	}
	candidates, err := cyclesWhere(ctx, q, `state IN ('reset_verified','pickup_intent','waiting_pickup','waiting_prompt','prompt_intent')
		AND (`+strings.Join(matchClauses, ` OR `)+`)
		AND EXISTS (SELECT 1 FROM context_enables e WHERE e.family=context_cycles.family
			AND e.session_id=context_cycles.session_id AND e.enabled=1 AND e.revision=context_cycles.enable_revision)
		ORDER BY rowid`, args...)
	if err != nil {
		return err
	}
	hostless := make(map[string]Session)
	for _, cycle := range candidates {
		var session Session
		var ok bool
		if cycle.Address != "" {
			session, ok = byAddress[Key{cycle.Family, cycle.Address}]
		}
		if (!ok || !cycle.matchesSuccessor(session, pins[Key{session.Family, session.ID}])) && !cycle.Held {
			session, ok = byEpoch[Key{cycle.Family, cycle.SuccessorEpoch}]
		}
		if !ok {
			continue
		}
		k := Key{session.Family, session.ID}
		if session.ID == cycle.SessionID || page.rows[k].cycle.ID != "" || !cycle.matchesSuccessor(session, pins[k]) {
			continue
		}
		if _, isHostless := cycleAdapterOf(cycle.Family).(HostlessAdapter); isHostless {
			if cycle.HostStart == 0 && session.ID == cycle.SuccessorEpoch {
				hostless[cycle.ID] = session
			}
			continue
		}
		page.rows[k] = dashboardCycleRow{cycle: cycle, pending: true}
	}
	if len(hostless) == 0 {
		return nil
	}
	// Hostless successors also prove that both registrations hold the pinned harness target.
	ids := make([]any, 0, len(hostless))
	for id := range hostless {
		ids = append(ids, id)
	}
	rows, err := q.QueryContext(ctx, `SELECT c.cycle_id,c.adapter_pin,r.wake_target FROM context_cycles c
		JOIN sessions r ON r.family=c.family AND r.id=c.session_id
		WHERE c.cycle_id IN (`+dashboardCycleArgs(len(ids))+`) ORDER BY c.rowid`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	pinsByCycle := make(map[string]string, len(hostless))
	for rows.Next() {
		var id, pin, raw string
		if err := rows.Scan(&id, &pin, &raw); err != nil {
			return err
		}
		var requester wakeTarget
		if json.Unmarshal([]byte(raw), &requester) == nil && deepSeekPinTarget(pin, requester) {
			pinsByCycle[id] = pin
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, cycle := range candidates {
		pin, ok := pinsByCycle[cycle.ID]
		if !ok {
			continue
		}
		session := hostless[cycle.ID]
		k := Key{session.Family, session.ID}
		if page.rows[k].cycle.ID != "" {
			continue
		}
		var target wakeTarget
		if json.Unmarshal(session.WakeTarget, &target) == nil && deepSeekPinTarget(pin, target) {
			page.rows[k] = dashboardCycleRow{cycle: cycle, pending: true}
		}
	}
	return nil
}

func dashboardCycleArgs(count int) string {
	return strings.TrimSuffix(strings.Repeat("?,", count), ",")
}

func (page *dashboardCycles) loadHistory(ctx context.Context, q querier, ids []any) error {
	in := dashboardCycleArgs(len(ids))
	rows, err := q.QueryContext(ctx, `SELECT cycle_id,ordinal,at,stage,result,reason
		FROM context_cycle_events WHERE cycle_id IN (`+in+`) ORDER BY cycle_id,ordinal`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	page.events = make(map[string][]CycleEvent)
	for rows.Next() {
		var id string
		var e CycleEvent
		if err := rows.Scan(&id, &e.Ordinal, &e.At, &e.Stage, &e.Result, &e.Reason); err != nil {
			return err
		}
		page.events[id] = append(page.events[id], e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	rows, err = q.QueryContext(ctx, `SELECT cycle_id,revision,at,code,message
		FROM context_cycle_refusals WHERE cycle_id IN (`+in+`) ORDER BY cycle_id,ordinal`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	page.refusals = make(map[string][]CycleRefusal)
	for rows.Next() {
		var id string
		var r CycleRefusal
		if err := rows.Scan(&id, &r.Revision, &r.At, &r.Code, &r.Message); err != nil {
			return err
		}
		page.refusals[id] = append(page.refusals[id], r)
	}
	return rows.Err()
}

func (page dashboardCycles) view(c cycleRow, role string) CycleView {
	v := c.viewBase(role)
	if events := page.events[c.ID]; events != nil {
		v.Events = events
	}
	if refusals := page.refusals[c.ID]; refusals != nil {
		v.Refusals = refusals
	}
	return v
}
