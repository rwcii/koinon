package core

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestContextCycleUnheldSessionLifecycle(t *testing.T) {
	f := newCycleFixture(t)
	ctx := context.Background()

	prevAgy := cycleAdapters["agy"]
	cycleAdapters["agy"] = f.adapter
	t.Cleanup(func() { cycleAdapters["agy"] = prevAgy })

	if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "agy", ContextHandoffCycle, 75); err != nil {
		t.Fatal(err)
	}

	registerWithHost := func(id string, subagent bool, pid, start int64, pane string) Session {
		t.Helper()
		reg := Registration{
			Family: "agy", ID: id, Directory: f.repo, Repository: f.repo, Subagent: subagent, ToolCall: true,
			Tmux: &TmuxPane{Socket: "/tmp/synthetic-socket", Pane: pane},
		}
		if !subagent {
			reg = withLaunch(t, f.s, reg)
		}
		sess, err := f.s.Register(ctx, reg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fixtureExec(f.s, `UPDATE sessions SET host_pid=?,host_start=?,tmux_socket='/tmp/synthetic-socket',tmux_pane=? WHERE family='agy' AND id=?`,
			pid, start, pane, id); err != nil {
			t.Fatal(err)
		}
		return f.reload(t, Key{"agy", sess.ID})
	}

	holderKey := Key{"agy", "conv-holder-1093"}
	holder := registerWithHost(holderKey.ID, false, 4242, 77, "%1")
	if !holder.HoldsAddress {
		t.Fatalf("holder expected HoldsAddress=true, got %+v", holder)
	}

	unheldKey := Key{"agy", "conv-unheld-1093"}
	unheld := registerWithHost(unheldKey.ID, false, 4242, 77, "%2")
	if unheld.HoldsAddress {
		t.Fatalf("unheld expected HoldsAddress=false, got %+v", unheld)
	}

	if _, err := f.s.SetContextEnable(roomCtx("context-enable"), unheld.Name, unheld.Revision, 0, true); err != nil {
		t.Fatalf("SetContextEnable on unheld session: %v", err)
	}
	if _, err := f.s.SetContextThreshold(roomCtx("context-threshold"), unheld.Name, 60); err != nil {
		t.Fatalf("SetContextThreshold on unheld session: %v", err)
	}

	f.clock = f.clock.Add(time.Millisecond)
	if err := f.s.Observe(ctx, Observation{
		Caller: unheldKey,
		Context: &ObservedValue{
			Source: "agy_statusline", At: f.s.now().UnixMilli(),
			LimitTokens: int64p(1000), UsedTokens: int64p(700), Epoch: unheldKey.ID,
		},
	}); err != nil {
		t.Fatal(err)
	}
	v := f.status(t, unheldKey)
	if v == nil || v.State != cycleWaitingReady {
		t.Fatalf("admitted unheld cycle = %+v, want waiting_ready", v)
	}

	artifact := f.handoff(t, "agy", "2026-12-19-221500.md", "synthetic unheld handoff")
	ready, err := f.s.ContextCycleReady(ctx, unheldKey, unheldKey.ID, v.ID, v.Revision, artifact)
	if err != nil {
		t.Fatalf("ContextCycleReady on unheld session: %v", err)
	}

	succKey := Key{"agy", "conv-succ-1093"}
	rev := ready.Revision
	if next, err := f.s.advanceCycle(ctx, v.ID, rev, cycleReady, cycleResetVerified, "", nil, func(n *cycleRow) {
		n.SuccessorEpoch = succKey.ID
	}); err != nil {
		t.Fatalf("advance to reset_verified: %v", err)
	} else {
		rev = next.Revision
	}
	if next, err := f.s.advanceCycle(ctx, v.ID, rev, cycleResetVerified, cycleWaitingPickup, "", nil, nil); err != nil {
		t.Fatalf("advance to waiting_pickup: %v", err)
	} else {
		rev = next.Revision
	}

	cycleRowNow, err := scanCycle(f.s.db.QueryRow(`SELECT `+cycleColumns+` FROM context_cycles WHERE cycle_id=?`, v.ID))
	if err != nil {
		t.Fatal(err)
	}
	exactPin := sessionHostPin{pid: 4242, start: 77, socket: "/tmp/synthetic-socket", pane: "%2"}
	if cycleRowNow.matchesSuccessor(Session{ID: succKey.ID, State: "active", Subagent: true}, exactPin) {
		t.Fatal("matchesSuccessor accepted subagent with exact successor epoch")
	}
	wrongPanePin := sessionHostPin{pid: 4242, start: 77, socket: "/tmp/synthetic-socket", pane: "%9"}
	if cycleRowNow.matchesSuccessor(Session{ID: succKey.ID, State: "active"}, wrongPanePin) {
		t.Fatal("matchesSuccessor accepted wrong pane with exact successor epoch")
	}
	if cycleRowNow.matchesSuccessor(Session{ID: "conv-wrong-1093", State: "active"}, exactPin) {
		t.Fatal("matchesSuccessor accepted wrong session ID in pinned pane")
	}

	succ := registerWithHost(succKey.ID, false, 4242, 77, "%2")
	if succ.HoldsAddress {
		t.Fatalf("successor expected HoldsAddress=false while holder is active, got %+v", succ)
	}

	gotStatus := f.status(t, succKey)
	if gotStatus == nil || gotStatus.ID != v.ID || gotStatus.Role != "successor" {
		t.Fatalf("successor ContextCycleStatus = %+v, want cycle %s role successor", gotStatus, v.ID)
	}
	orient, err := f.s.ContextCycleOrient(ctx, succKey, "", "", "")
	if err != nil {
		t.Fatalf("successor ContextCycleOrient: %v", err)
	}
	if orient.Cycle == nil || orient.Cycle.ID != v.ID || orient.Handoff.File != artifact {
		t.Fatalf("successor ContextCycleOrient cycle/handoff = (%+v, %+v), want %s/%s", orient.Cycle, orient.Handoff, v.ID, artifact)
	}
	enables, err := f.s.contextEnables(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pins, err := f.s.sessionHostPins(ctx)
	if err != nil {
		t.Fatal(err)
	}
	page, err := f.s.dashboardCycles(ctx, []Session{holder, unheld, succ}, enables, pins)
	if err != nil {
		t.Fatal(err)
	}
	if row := page.rows[succKey]; row.cycle.ID != v.ID || !row.pending {
		t.Fatalf("dashboardCycles pending row for unheld successor = %+v, want cycle %s pending=true", row, v.ID)
	}
	succHeld := succ
	succHeld.HoldsAddress = true
	pageHeld, err := f.s.dashboardCycles(ctx, []Session{unheld, succHeld}, enables, pins)
	if err != nil {
		t.Fatal(err)
	}
	if row := pageHeld.rows[succKey]; row.cycle.ID != v.ID || !row.pending {
		t.Fatalf("dashboardCycles pending row when unheld cycle successor holds address = %+v, want cycle %s pending=true", row, v.ID)
	}

	done, err := f.s.ContextCyclePickup(ctx, succKey, succKey.ID, v.ID, rev, artifact, PickupResumeNextTurn, "resumed unheld session")
	if err != nil {
		t.Fatalf("ContextCyclePickup on unheld successor: %v", err)
	}
	if done.State != cycleComplete {
		t.Fatalf("pickup state = %q, want complete", done.State)
	}
	enables, err = f.s.contextEnables(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if enables[unheldKey].Enabled {
		t.Fatalf("old unheld requester still enabled after pickup: %+v", enables[unheldKey])
	}
	if old := f.reload(t, unheldKey); old.State != "retired" {
		t.Fatalf("old unheld requester state = %q, want retired", old.State)
	}
	if !enables[succKey].Enabled || enables[succKey].Threshold != 60 {
		t.Fatalf("unheld successor enable = %+v, want enabled=true threshold=60", enables[succKey])
	}
	if enables[holderKey].Enabled {
		t.Fatalf("unrelated holder unexpectedly enabled: %+v", enables[holderKey])
	}
}

func TestDeepSeekCycleFenceAllowsUnheldSession(t *testing.T) {
	f := newCycleFixture(t)
	ctx := context.Background()

	prev := cycleAdapters["deepseek"]
	cycleAdapters["deepseek"] = &deepSeekCycle{}
	t.Cleanup(func() { cycleAdapters["deepseek"] = prev })

	if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "deepseek", ContextHandoffCycle, 75); err != nil {
		t.Fatal(err)
	}

	targetJSON := []byte(`{"kind":"deepseek_harness","dsh_url":"http://127.0.0.1:19999","dsh_credentials":"/tmp/synthetic-creds.yaml"}`)
	regDS := func(id string) Session {
		t.Helper()
		sess, err := f.s.Register(ctx, withLaunch(t, f.s, Registration{
			Family: "deepseek", ID: id, Directory: f.repo, Repository: f.repo,
			WakeTarget: targetJSON, ToolCall: true,
		}))
		if err != nil {
			t.Fatal(err)
		}
		return sess
	}

	holder := regDS("dsh-holder-1093")
	if !holder.HoldsAddress {
		t.Fatalf("deepseek holder expected HoldsAddress=true")
	}
	unheld := regDS("dsh-unheld-1093")
	if unheld.HoldsAddress {
		t.Fatalf("deepseek unheld expected HoldsAddress=false")
	}

	now := f.s.now().UnixMilli()
	var target wakeTarget
	if err := json.Unmarshal(targetJSON, &target); err != nil {
		t.Fatal(err)
	}
	pinBytes, err := json.Marshal(deepSeekPin{
		Target: deepSeekTargetPrint(target),
		Cwd:    deepSeekPrint("cwd", f.repo),
		Model:  deepSeekModel{Provider: "deepseek", Model: "deepseek-chat", Effort: "medium"},
	})
	if err != nil {
		t.Fatal(err)
	}
	pin := string(pinBytes)
	if _, err := fixtureExec(f.s, `INSERT INTO context_enables(family,session_id,enabled,revision,session_revision,address,host_pid,host_start,tmux_socket,tmux_pane,updated_at,threshold)
		VALUES('deepseek',?,1,1,?,?,0,0,'','',?,0)`, unheld.ID, unheld.Revision, unheld.Address, now); err != nil {
		t.Fatal(err)
	}
	c := cycleRow{
		ID: "cycle-dsh-unheld-1093", Credit: cycleCreditPages, Held: false, Revision: 1,
		State: cycleClearIntent, Family: "deepseek", SessionID: unheld.ID, Peer: unheld.Name,
		Address: unheld.Address, EnableRevision: 1, Epoch: unheld.ID, Mode: ContextHandoffCycle,
		Threshold: 75, Used: 900, Limit: 1000, SourceAt: now, ConfirmedAt: now,
		CreatedAt: now, UpdatedAt: now, StageDeadline: now + 60000, CycleDeadline: now + 120000,
		Adapter: deepSeekCycleVersion, CatalogDigest: f.s.library.catalog.Digest,
	}
	tx, err := f.s.begin(noAudit(ctx), control)
	if err != nil {
		t.Fatal(err)
	}
	if err := insertCycle(ctx, tx, c); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE context_cycles SET adapter_pin=? WHERE cycle_id=?`, pin, c.ID); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	fence := f.s.cycleFence(c)
	if err := fence(ctx); err != nil {
		t.Fatalf("cycleFence on unheld DeepSeek cycle failed: %v", err)
	}
}

func TestMaintainerHolderChoiceUnheldCycles(t *testing.T) {
	f := newCycleFixture(t)
	ctx := context.Background()

	prevAgy := cycleAdapters["agy"]
	cycleAdapters["agy"] = f.adapter
	t.Cleanup(func() { cycleAdapters["agy"] = prevAgy })

	if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "agy", ContextHandoffCycle, 75); err != nil {
		t.Fatal(err)
	}

	reg := func(id, pane string) Session {
		t.Helper()
		sess, err := f.s.Register(ctx, withLaunch(t, f.s, Registration{
			Family: "agy", ID: id, Directory: f.repo, Repository: f.repo, ToolCall: true,
			Tmux: &TmuxPane{Socket: "/tmp/synthetic-socket", Pane: pane},
		}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fixtureExec(f.s, `UPDATE sessions SET host_pid=4242,host_start=77,tmux_socket='/tmp/synthetic-socket',tmux_pane=? WHERE family='agy' AND id=?`,
			pane, id); err != nil {
			t.Fatal(err)
		}
		return f.reload(t, Key{"agy", sess.ID})
	}

	holder := reg("conv-h-1093", "%1")
	unheldB := reg("conv-b-1093", "%2")
	unheldC := reg("conv-c-1093", "%3")
	if !holder.HoldsAddress || unheldB.HoldsAddress || unheldC.HoldsAddress {
		t.Fatalf("unexpected initial holder state: holder=%v B=%v C=%v", holder.HoldsAddress, unheldB.HoldsAddress, unheldC.HoldsAddress)
	}

	if _, err := f.s.SetContextEnable(roomCtx("context-enable"), unheldB.Name, unheldB.Revision, 0, true); err != nil {
		t.Fatal(err)
	}
	f.clock = f.clock.Add(time.Millisecond)
	if err := f.s.Observe(ctx, Observation{
		Caller: Key{"agy", unheldB.ID},
		Context: &ObservedValue{
			Source: "agy_statusline", At: f.s.now().UnixMilli(),
			LimitTokens: int64p(1000), UsedTokens: int64p(900), Epoch: unheldB.ID,
		},
	}); err != nil {
		t.Fatal(err)
	}
	vB := f.status(t, Key{"agy", unheldB.ID})
	if vB == nil || vB.State != cycleWaitingReady {
		t.Fatalf("unheld B cycle = %+v, want waiting_ready", vB)
	}

	if err := f.s.ChooseHolder(roomCtx("participant-holder"), holder.Address, Key{"agy", unheldC.ID}, unheldC.Revision); err != nil {
		t.Fatalf("ChooseHolder(C): %v", err)
	}
	if afterC := f.status(t, Key{"agy", unheldB.ID}); afterC == nil || afterC.State != cycleWaitingReady {
		t.Fatalf("choosing unrelated C fenced B's unheld cycle: %+v", afterC)
	}

	unheldB = f.reload(t, Key{"agy", unheldB.ID})
	if err := f.s.ChooseHolder(roomCtx("participant-holder"), holder.Address, Key{"agy", unheldB.ID}, unheldB.Revision); err != nil {
		t.Fatalf("ChooseHolder(B): %v", err)
	}
	if afterB := f.status(t, Key{"agy", unheldB.ID}); afterB == nil || afterB.State != cycleCancelled || afterB.Reason != "holder_changed" {
		t.Fatalf("choosing B did not fence B's own unheld cycle: %+v", afterB)
	}
	if reloadedB := f.reload(t, Key{"agy", unheldB.ID}); !reloadedB.HoldsAddress || reloadedB.State != "active" {
		t.Fatalf("chosen holder B state = (%v, %q), want (true, active)", reloadedB.HoldsAddress, reloadedB.State)
	}

	// A former holder whose open cycle was admitted with held=0 is also fenced when replaced.
	unheldD := reg("conv-d-1093", "%4")
	if _, err := f.s.SetContextEnable(roomCtx("context-enable"), unheldD.Name, unheldD.Revision, 0, true); err != nil {
		t.Fatal(err)
	}
	f.clock = f.clock.Add(time.Millisecond)
	if err := f.s.Observe(ctx, Observation{
		Caller: Key{"agy", unheldD.ID},
		Context: &ObservedValue{
			Source: "agy_statusline", At: f.s.now().UnixMilli(),
			LimitTokens: int64p(1000), UsedTokens: int64p(900), Epoch: unheldD.ID,
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixtureExec(f.s, `UPDATE names SET holder_id=? WHERE kind='alias' AND name=? AND family='agy'`, unheldD.ID, holder.Address); err != nil {
		t.Fatal(err)
	}
	unheldE := reg("conv-e-1093", "%5")
	if err := f.s.ChooseHolder(roomCtx("participant-holder"), holder.Address, Key{"agy", unheldE.ID}, unheldE.Revision); err != nil {
		t.Fatalf("ChooseHolder(E): %v", err)
	}
	rowD, err := scanCycle(f.s.db.QueryRowContext(ctx, `SELECT `+cycleColumns+` FROM context_cycles WHERE family='agy' AND session_id=?`, unheldD.ID))
	if err != nil {
		t.Fatal(err)
	}
	if rowD.State != cycleCancelled || rowD.Reason != "holder_changed" {
		t.Fatalf("replacing former holder D did not fence D's held=0 cycle: state=%q reason=%q", rowD.State, rowD.Reason)
	}
}

func TestSubagentContextCycleRefused(t *testing.T) {
	f := newCycleFixture(t)
	ctx := context.Background()

	prevCodex := cycleAdapters["codex"]
	cycleAdapters["codex"] = f.adapter
	t.Cleanup(func() { cycleAdapters["codex"] = prevCodex })

	if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "codex", ContextHandoffCycle, 75); err != nil {
		t.Fatal(err)
	}

	parent, err := f.s.Register(ctx, withLaunch(t, f.s, Registration{
		Family: "codex", ID: "thread-parent-1093", Directory: f.repo, Repository: f.repo, ToolCall: true,
		Tmux: &TmuxPane{Socket: "/tmp/synthetic-socket", Pane: "%5"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	sub, err := f.s.Register(ctx, withLaunch(t, f.s, Registration{
		Family: "codex", ID: "thread-subagent-1093", Directory: f.repo, Repository: f.repo, ToolCall: true,
		Subagent: true,
		Tmux:     &TmuxPane{Socket: "/tmp/synthetic-socket", Pane: "%5"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{parent.ID, sub.ID} {
		if _, err := fixtureExec(f.s, `UPDATE sessions SET host_pid=4242,host_start=77,tmux_socket='/tmp/synthetic-socket',tmux_pane='%5' WHERE family='codex' AND id=?`, id); err != nil {
			t.Fatal(err)
		}
	}
	sub = f.reload(t, Key{"codex", sub.ID})
	if !sub.Subagent {
		t.Fatalf("expected subagent session, got %+v", sub)
	}

	if probe := f.s.sessionProbe(ctx, Key{"codex", sub.ID}); probe.Reason != "subagent" {
		t.Fatalf("direct sessionProbe(subagent) = %+v, want Reason=subagent", probe)
	}

	page, err := f.s.dashboardCycles(ctx, []Session{parent, sub}, nil, map[Key]sessionHostPin{
		{"codex", parent.ID}: {pid: 4242, start: 77, socket: "/tmp/synthetic-socket", pane: "%5"},
		{"codex", sub.ID}:    {pid: 4242, start: 77, socket: "/tmp/synthetic-socket", pane: "%5"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if probe := f.s.sessionProbe(withDashboardCycles(ctx, &page), Key{"codex", sub.ID}); probe.Reason != "subagent" {
		t.Fatalf("page sessionProbe(subagent) = %+v, want Reason=subagent", probe)
	}

	prevProbe := contextCycleProbe
	contextCycleProbe = func(_ *Store, _ context.Context, _ Key) CycleProbe {
		return CycleProbe{Entry: PickupSkillName}
	}
	t.Cleanup(func() { contextCycleProbe = prevProbe })

	if _, err := f.s.SetContextEnable(roomCtx("context-enable"), sub.Name, sub.Revision, 0, true); !errors.Is(err, ErrContextCycleUnavailable) {
		t.Fatalf("SetContextEnable(subagent) err = %v, want ErrContextCycleUnavailable", err)
	}

	now := f.s.now().UnixMilli()
	if _, err := fixtureExec(f.s, `INSERT INTO context_enables(family,session_id,enabled,revision,session_revision,address,host_pid,host_start,tmux_socket,tmux_pane,updated_at)
		VALUES('codex',?,1,1,?,'',4242,77,'/tmp/synthetic-socket','%5',?)`, sub.ID, sub.Revision, now); err != nil {
		t.Fatal(err)
	}
	f.clock = f.clock.Add(time.Millisecond)
	if err := f.s.Observe(ctx, Observation{
		Caller: Key{"codex", sub.ID},
		Context: &ObservedValue{
			Source: "codex_rollout", At: f.s.now().UnixMilli(),
			LimitTokens: int64p(1000), UsedTokens: int64p(900), Epoch: sub.ID,
		},
	}); err != nil {
		t.Fatal(err)
	}
	if v := f.status(t, Key{"codex", sub.ID}); v != nil {
		t.Fatalf("subagent admitted a cycle: %+v", v)
	}

	// Reclassifying an already-admitted requester as a sub-agent fences its open cycle.
	parent = f.reload(t, Key{"codex", parent.ID})
	if _, err := f.s.SetContextEnable(roomCtx("context-enable"), parent.Name, parent.Revision, 0, true); err != nil {
		t.Fatal(err)
	}
	f.clock = f.clock.Add(time.Millisecond)
	if err := f.s.Observe(ctx, Observation{
		Caller: Key{"codex", parent.ID},
		Context: &ObservedValue{
			Source: "codex_rollout", At: f.s.now().UnixMilli(),
			LimitTokens: int64p(1000), UsedTokens: int64p(900), Epoch: parent.ID,
		},
	}); err != nil {
		t.Fatal(err)
	}
	vParent := f.status(t, Key{"codex", parent.ID})
	if vParent == nil || vParent.State != cycleWaitingReady {
		t.Fatalf("parent cycle = %+v, want waiting_ready", vParent)
	}
	row, err := scanCycle(f.s.db.QueryRowContext(ctx, `SELECT `+cycleColumns+` FROM context_cycles WHERE cycle_id=?`, vParent.ID))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.cycleFence(row)(ctx); err != nil {
		t.Fatalf("cycleFence before reclassification = %v, want nil", err)
	}
	if _, err := fixtureExec(f.s, `UPDATE sessions SET subagent=1 WHERE family='codex' AND id=?`, parent.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.cycleFence(row)(ctx); !errors.Is(err, ErrCycleChanged) {
		t.Fatalf("cycleFence after reclassification = %v, want ErrCycleChanged", err)
	}
	pinned, err := requesterPinned(ctx, f.s.db, row, f.s.now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if pinned {
		t.Fatalf("requesterPinned after reclassification = true, want false")
	}
}

func TestUnheldPickupSkipsRetireWhenRequesterHoldsAlias(t *testing.T) {
	f := newCycleFixture(t)
	ctx := context.Background()

	prevAgy := cycleAdapters["agy"]
	cycleAdapters["agy"] = f.adapter
	t.Cleanup(func() { cycleAdapters["agy"] = prevAgy })

	if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "agy", ContextHandoffCycle, 75); err != nil {
		t.Fatal(err)
	}

	reg := func(id, pane string) Session {
		t.Helper()
		sess, err := f.s.Register(ctx, withLaunch(t, f.s, Registration{
			Family: "agy", ID: id, Directory: f.repo, Repository: f.repo, ToolCall: true,
			Tmux: &TmuxPane{Socket: "/tmp/synthetic-socket", Pane: pane},
		}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fixtureExec(f.s, `UPDATE sessions SET host_pid=4242,host_start=77,tmux_socket='/tmp/synthetic-socket',tmux_pane=? WHERE family='agy' AND id=?`,
			pane, id); err != nil {
			t.Fatal(err)
		}
		return f.reload(t, Key{"agy", sess.ID})
	}

	_ = reg("conv-holder-alias-1093", "%1")
	req := reg("conv-req-alias-1093", "%2")
	succ := reg("conv-succ-alias-1093", "%2")
	if req.HoldsAddress {
		t.Fatalf("expected req to start unheld")
	}
	if _, err := f.s.SetContextEnable(roomCtx("context-enable"), req.Name, req.Revision, 0, true); err != nil {
		t.Fatal(err)
	}
	f.clock = f.clock.Add(time.Millisecond)
	if err := f.s.Observe(ctx, Observation{
		Caller: Key{"agy", req.ID},
		Context: &ObservedValue{
			Source: "agy_statusline", At: f.s.now().UnixMilli(),
			LimitTokens: int64p(1000), UsedTokens: int64p(900), Epoch: req.ID,
		},
	}); err != nil {
		t.Fatal(err)
	}
	v := f.status(t, Key{"agy", req.ID})
	if v == nil || v.State != cycleWaitingReady {
		t.Fatalf("req cycle = %+v, want waiting_ready", v)
	}
	artifact := f.handoff(t, "agy", "2026-12-20-001000.md", "synthetic alias handoff")
	ready, err := f.s.ContextCycleReady(ctx, Key{"agy", req.ID}, req.ID, v.ID, v.Revision, artifact)
	if err != nil {
		t.Fatal(err)
	}
	rev := ready.Revision
	if next, err := f.s.advanceCycle(ctx, v.ID, rev, cycleReady, cycleResetVerified, "", nil, func(n *cycleRow) {
		n.SuccessorEpoch = succ.ID
	}); err != nil {
		t.Fatal(err)
	} else {
		rev = next.Revision
	}
	if next, err := f.s.advanceCycle(ctx, v.ID, rev, cycleResetVerified, cycleWaitingPickup, "", nil, nil); err != nil {
		t.Fatal(err)
	} else {
		rev = next.Revision
	}
	if _, err := fixtureExec(f.s, `INSERT INTO names(kind,name,family,session_id,holder_id,repository,role) VALUES('alias','custom-alias-1093','agy','',?,'/elsewhere','x')`,
		req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.ContextCyclePickup(ctx, Key{"agy", succ.ID}, succ.ID, v.ID, rev, artifact, PickupResumeNextTurn, "resumed"); err != nil {
		t.Fatalf("ContextCyclePickup: %v", err)
	}
	if reloaded := f.reload(t, Key{"agy", req.ID}); reloaded.State != "active" {
		t.Fatalf("alias-holding requester state = %q, want active", reloaded.State)
	}
}

func TestCodexUnheldClearedThreadMarkedUnproven(t *testing.T) {
	f := newCycleFixture(t)
	ctx := context.Background()

	prevCodex := cycleAdapters["codex"]
	cycleAdapters["codex"] = f.adapter
	t.Cleanup(func() { cycleAdapters["codex"] = prevCodex })

	if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "codex", ContextHandoffCycle, 75); err != nil {
		t.Fatal(err)
	}

	reg := func(id, pane string) Session {
		t.Helper()
		sess, err := f.s.Register(ctx, withLaunch(t, f.s, Registration{
			Family: "codex", ID: id, Directory: f.repo, Repository: f.repo, ToolCall: true,
			Tmux: &TmuxPane{Socket: "/tmp/synthetic-socket", Pane: pane},
		}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fixtureExec(f.s, `UPDATE sessions SET host_pid=4242,host_start=77,tmux_socket='/tmp/synthetic-socket',tmux_pane=? WHERE family='codex' AND id=?`,
			pane, id); err != nil {
			t.Fatal(err)
		}
		return f.reload(t, Key{"codex", sess.ID})
	}

	_ = reg("codex-holder-1093", "%1")
	unheld := reg("codex-unheld-1093", "%2")
	if unheld.HoldsAddress {
		t.Fatalf("expected unheld codex session")
	}
	if f.s.codexThreadUnproven(ctx, unheld) {
		t.Fatal("unheld codex session marked unproven before any cycle")
	}

	if _, err := f.s.SetContextEnable(roomCtx("context-enable"), unheld.Name, unheld.Revision, 0, true); err != nil {
		t.Fatal(err)
	}
	f.clock = f.clock.Add(time.Millisecond)
	if err := f.s.Observe(ctx, Observation{
		Caller: Key{"codex", unheld.ID},
		Context: &ObservedValue{
			Source: "codex_rollout", At: f.s.now().UnixMilli(),
			LimitTokens: int64p(1000), UsedTokens: int64p(900), Epoch: unheld.ID,
		},
	}); err != nil {
		t.Fatal(err)
	}
	v := f.status(t, Key{"codex", unheld.ID})
	if v == nil || v.State != cycleWaitingReady {
		t.Fatalf("unheld codex cycle = %+v, want waiting_ready", v)
	}
	if f.s.codexThreadUnproven(ctx, unheld) {
		t.Fatal("unheld codex session marked unproven before clear_intent")
	}

	artifact := f.handoff(t, "codex", "2026-12-20-012000.md", "synthetic codex handoff")
	ready, err := f.s.ContextCycleReady(ctx, Key{"codex", unheld.ID}, unheld.ID, v.ID, v.Revision, artifact)
	if err != nil {
		t.Fatal(err)
	}
	next, err := f.s.advanceCycle(ctx, v.ID, ready.Revision, cycleReady, cycleClearIntent, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !f.s.codexThreadUnproven(ctx, unheld) {
		t.Fatal("unheld codex session not marked unproven during unresolved clear_intent")
	}
	returned, err := f.s.advanceCycle(ctx, v.ID, next.Revision, cycleClearIntent, cycleReady, "pane_busy", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if f.s.codexThreadUnproven(ctx, unheld) {
		t.Fatal("definitely-unsent return to ready did not resolve clear_intent")
	}
	secondIntent, err := f.s.advanceCycle(ctx, v.ID, returned.Revision, cycleReady, cycleClearIntent, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !f.s.codexThreadUnproven(ctx, unheld) {
		t.Fatal("second unresolved clear_intent did not mark unheld codex session unproven")
	}
	if _, err := f.s.advanceCycle(ctx, v.ID, secondIntent.Revision, cycleClearIntent, cycleUncertain, "pickup_unreceipted", nil, nil); err != nil {
		t.Fatal(err)
	}
	if !f.s.codexThreadUnproven(ctx, unheld) {
		t.Fatal("unheld codex session not kept unproven after post-clear uncertain failure")
	}
}
