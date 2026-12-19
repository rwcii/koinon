package core

import (
	"context"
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

	// Wrong-ID session in the same pane must NOT match the unheld cycle.
	wrongID := Key{"agy", "conv-wrong-1093"}
	registerWithHost(wrongID.ID, false, 4242, 77, "%2")
	if got := f.status(t, wrongID); got != nil {
		t.Fatalf("wrong-ID session unexpectedly matched unheld cycle: %+v", got)
	}

	// Subagent in the same pane must NOT match.
	subKey := Key{"agy", "conv-sub-1093"}
	registerWithHost(subKey.ID, true, 4242, 77, "%2")
	if got := f.status(t, subKey); got != nil {
		t.Fatalf("subagent unexpectedly matched unheld cycle: %+v", got)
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

	// Complete pickup and verify Enable + custom threshold carried over to successor.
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
}
