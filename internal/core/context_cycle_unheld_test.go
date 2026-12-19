package core

import (
	"context"
	"encoding/json"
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

	// First bare agy session holds the repository's participant address in pane %1.
	holderKey := Key{"agy", "conv-holder-1093"}
	holder := registerWithHost(holderKey.ID, false, 4242, 77, "%1")
	if !holder.HoldsAddress {
		t.Fatalf("holder expected HoldsAddress=true, got %+v", holder)
	}

	// Second bare agy session in another pane (%2) does not hold the participant address.
	unheldKey := Key{"agy", "conv-unheld-1093"}
	unheld := registerWithHost(unheldKey.ID, false, 4242, 77, "%2")
	if unheld.HoldsAddress {
		t.Fatalf("unheld expected HoldsAddress=false, got %+v", unheld)
	}

	// Claim a work item as the unheld requester to verify claim continuity across pickup.
	reqCaller, err := f.s.ResolveWorkCaller(ctx, unheldKey, nil)
	if err != nil {
		t.Fatalf("ResolveWorkCaller(unheld): %v", err)
	}
	workID := create(t, f.s, reqCaller, "unheld cycle work item")
	gen := mustStart(t, f.s, reqCaller, workID, map[string]any{"lease_seconds": 60})

	// Enable context management with a custom threshold on the unheld session.
	if _, err := f.s.SetContextEnable(roomCtx("context-enable"), unheld.Name, unheld.Revision, 0, true); err != nil {
		t.Fatalf("SetContextEnable on unheld session: %v", err)
	}
	if _, err := f.s.SetContextThreshold(roomCtx("context-threshold"), unheld.Name, 60); err != nil {
		t.Fatalf("SetContextThreshold on unheld session: %v", err)
	}

	// Cross threshold and admit a managed cycle (Held == false).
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

	// Write handoff and mark ready.
	artifact := f.handoff(t, "agy", "2026-12-19-221500.md", "synthetic unheld handoff")
	ready, err := f.s.ContextCycleReady(ctx, unheldKey, unheldKey.ID, v.ID, v.Revision, artifact)
	if err != nil {
		t.Fatalf("ContextCycleReady on unheld session: %v", err)
	}

	// Advance cycle through reset_verified -> waiting_pickup with proven successor epoch.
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

	// Negative guards tested directly on matchesSuccessor with exact proven epoch.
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

	// Register the proven successor in the same host and pane (still unheld).
	succ := registerWithHost(succKey.ID, false, 4242, 77, "%2")
	if succ.HoldsAddress {
		t.Fatalf("successor expected HoldsAddress=false while holder is active, got %+v", succ)
	}

	// Successor sees the cycle via ContextCycleStatus, ContextCycleOrient, and dashboardCycles.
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
	// Also verify dashboardCycles finds the held=0 cycle if the successor later holds the address.
	succHeld := succ
	succHeld.HoldsAddress = true
	pageHeld, err := f.s.dashboardCycles(ctx, []Session{unheld, succHeld}, enables, pins)
	if err != nil {
		t.Fatal(err)
	}
	if row := pageHeld.rows[succKey]; row.cycle.ID != v.ID || !row.pending {
		t.Fatalf("dashboardCycles pending row when unheld cycle successor holds address = %+v, want cycle %s pending=true", row, v.ID)
	}

	// Complete pickup and verify Enable + custom threshold + work claim carried over to successor.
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
	if !enables[succKey].Enabled || enables[succKey].Threshold != 60 {
		t.Fatalf("unheld successor enable = %+v, want enabled=true threshold=60", enables[succKey])
	}
	if enables[holderKey].Enabled {
		t.Fatalf("unrelated holder unexpectedly enabled: %+v", enables[holderKey])
	}

	// Successor can renew the carried work claim under its own native session identity.
	succCaller, err := f.s.ResolveWorkCaller(ctx, succKey, nil)
	if err != nil {
		t.Fatalf("ResolveWorkCaller(succ): %v", err)
	}
	mustWork(t, f.s, succCaller, "claim-renew", map[string]any{
		"work_id": workID, "claim_generation": gen, "if_claim_revision": 1,
		"lease_seconds": 120, "key": key(), "deadline": float64(f.s.now().UnixMilli())/1000 + 600,
	})
}

func TestDeepSeekCycleFenceAllowsUnheldSession(t *testing.T) {
	f := newCycleFixture(t)
	ctx := context.Background()

	// Register a synthetic HostlessAdapter for deepseek.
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

	// Insert an active unheld DeepSeek cycle pinned to targetJSON and verify cycleFence passes.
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
