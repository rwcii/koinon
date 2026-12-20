package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newUnheldCodexCycle(t *testing.T) *compactFixture {
	t.Helper()
	f := newCompactFixture(t)
	if err := os.WriteFile(filepath.Join(f.repo, ".gitignore"), []byte("_handoff/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	holder := join(t, f.s, "codex", "different-host", f.repo)
	if _, err := fixtureExec(f.s, `UPDATE names SET holder_id=? WHERE name=? AND kind='alias'`, holder.ID, f.session.Address); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "codex", ContextHandoffCycle, 75); err != nil {
		t.Fatal(err)
	}
	f.adapter.probe = CycleProbe{Entry: PickupSkillName}
	f.adapter.clear = true
	f.adapter.epoch = "synthetic-next-thread"
	return f
}

func readyUnheldCodex(t *testing.T, f *compactFixture) (CycleView, string) {
	t.Helper()
	f.now(t, 900)
	v := f.status(t, f.k)
	if v == nil || v.State != cycleWaitingReady {
		t.Fatalf("unheld requester did not reach waiting_ready: %+v", v)
	}
	artifact := f.handoff(t, "codex", "2026-10-13-120000.md", "synthetic")
	ready, err := f.s.ContextCycleReady(context.Background(), f.k, f.k.ID, v.ID, v.Revision, artifact)
	if err != nil {
		t.Fatal(err)
	}
	return ready, artifact
}

func TestUnheldCodexPickup(t *testing.T) {
	for _, scenario := range []string{"retire", "rebound", "holds alias"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			f := newUnheldCodexCycle(t)
			_, artifact := readyUnheldCodex(t, f)
			f.step(t)
			f.step(t)
			reset := f.status(t, f.k)
			if reset == nil || reset.State != cycleResetVerified {
				t.Fatalf("reset: %+v", reset)
			}
			successor := Key{"codex", f.adapter.epoch}
			other := Key{"codex", "other-thread"}
			for _, key := range []Key{successor, other} {
				join(t, f.s, key.Family, key.ID, f.repo)
				if _, err := fixtureExec(f.s, `UPDATE sessions SET host_pid=4343,host_start=88,tmux_socket='/tmp/synthetic-socket',tmux_pane='%4' WHERE family=? AND id=?`, key.Family, key.ID); err != nil {
					t.Fatal(err)
				}
			}
			if got := f.status(t, other); got != nil {
				t.Fatalf("wrong epoch saw cycle: %+v", got)
			}
			const direct = "synthetic message for the old peer"
			if _, err := f.s.Send(ctx, other, f.reload(t, f.k).Name, direct); err != nil {
				t.Fatal(err)
			}
			if got := f.status(t, successor); got == nil || got.Role != "successor" {
				t.Fatalf("successor cannot see cycle: %+v", got)
			}
			enables, err := f.s.contextEnables(ctx)
			if err != nil {
				t.Fatal(err)
			}
			pin := sessionHostPin{pid: 4343, start: 88, socket: "/tmp/synthetic-socket", pane: "%4"}
			page, err := f.s.dashboardCycles(ctx, []Session{f.reload(t, successor), f.reload(t, other)}, enables, map[Key]sessionHostPin{successor: pin, other: pin})
			if err != nil || !page.rows[successor].pending || page.rows[other].cycle.ID != "" {
				t.Fatalf("dashboard links got %v, %v, %v", page.rows[successor].pending, page.rows[other].cycle.ID, err)
			}
			switch scenario {
			case "rebound":
				if _, err := fixtureExec(f.s, `UPDATE sessions SET tmux_pane='%8' WHERE family=? AND id=?`, f.k.Family, f.k.ID); err != nil {
					t.Fatal(err)
				}
			case "holds alias":
				if _, err := fixtureExec(f.s, `UPDATE names SET holder_id=? WHERE name=? AND kind='alias'`, f.k.ID, f.session.Address); err != nil {
					t.Fatal(err)
				}
			}
			done, err := f.s.ContextCyclePickup(ctx, successor, successor.ID, reset.ID, reset.Revision, artifact, "paused", "synthetic")
			if err != nil || done.State != cycleComplete {
				t.Fatalf("pickup: %+v %v", done, err)
			}
			if retired := f.reload(t, f.k).RetiredAt != 0; retired != (scenario == "retire") {
				t.Fatalf("requester retired: %v", retired)
			}
			if n := count(t, f.s, `SELECT COUNT(*) FROM messages WHERE recipient_family='codex' AND recipient_id=? AND body=?`, f.k.ID, direct); n != 1 {
				t.Fatalf("old peer inbox has %d copies of the direct message", n)
			}
			if n := count(t, f.s, `SELECT COUNT(*) FROM messages WHERE recipient_family='codex' AND recipient_id=? AND body=?`, successor.ID, direct); n != 0 {
				t.Fatalf("successor received %d copies of the old peer's direct message", n)
			}
			enables, err = f.s.contextEnables(ctx)
			if err != nil || !enables[successor].Enabled || enables[f.k].Enabled != (scenario == "rebound") {
				t.Fatalf("Enable after pickup: %+v %v", enables, err)
			}
		})
	}
}

func TestCodexWakeUsesClearEventTime(t *testing.T) {
	ctx := context.Background()
	f := newUnheldCodexCycle(t)
	ready, _ := readyUnheldCodex(t, f)
	requester := f.reload(t, f.k)
	advance := func(from cycleRow, to string) cycleRow {
		t.Helper()
		f.clock = f.clock.Add(5 * time.Second)
		next, err := f.s.advanceCycle(ctx, from.ID, from.Revision, from.State, to, "", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	row := cycleRow{ID: ready.ID, Revision: ready.Revision, State: ready.State}
	intent := advance(row, cycleClearIntent)
	if !f.s.codexThreadUnproven(ctx, requester) {
		t.Fatal("clear intent did not fence the wake")
	}
	row = advance(intent, cycleReady)
	if f.s.codexThreadUnproven(ctx, requester) {
		t.Fatal("definitely unsent clear still fenced the wake")
	}
	f.s.ToolCall(f.k)
	intent = advance(row, cycleClearIntent)
	if !f.s.codexThreadUnproven(ctx, requester) {
		t.Fatal("a prior call lifted the fence from a newer clear intent")
	}
	f.clock = f.clock.Add(5 * time.Second)
	f.s.ToolCall(f.k)
	if f.s.codexThreadUnproven(ctx, requester) {
		t.Fatal("a newer call did not lift the fence")
	}
	f.clock = f.clock.Add(5 * time.Second)
	if _, err := f.s.endCycle(ctx, intent.ID, intent.Revision, cycleUncertain, "reset_unproven"); err != nil {
		t.Fatal(err)
	}
	if f.s.codexThreadUnproven(ctx, requester) {
		t.Fatal("a later terminal update hid the newer proof")
	}
	f.s.calls.mu.Lock()
	delete(f.s.calls.at, f.k)
	f.s.calls.mu.Unlock()
	if !f.s.codexThreadUnproven(ctx, requester) {
		t.Fatal("unresolved clear lost its fence after timeout")
	}
	if _, err := fixtureExec(f.s, `UPDATE sessions SET tmux_pane='%8' WHERE family=? AND id=?`, f.k.Family, f.k.ID); err != nil {
		t.Fatal(err)
	}
	if f.s.codexThreadUnproven(ctx, requester) {
		t.Fatal("old pane evidence fenced the new binding")
	}
}

func TestManagedContextRefusesSubagents(t *testing.T) {
	for _, mode := range []string{ContextHandoffCycle, ContextNativeCompaction} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			f := newCompactFixture(t)
			if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "codex", mode, 75); err != nil {
				t.Fatal(err)
			}
			f.adapter.probe = CycleProbe{Entry: PickupSkillName}
			f.now(t, 900)
			v := f.status(t, f.k)
			if v == nil {
				t.Fatal("fixture did not admit a cycle")
			}
			row := f.cycle(t, v.ID)
			if _, err := fixtureExec(f.s, `UPDATE sessions SET subagent=1 WHERE family=? AND id=?`, f.k.Family, f.k.ID); err != nil {
				t.Fatal(err)
			}
			session := f.reload(t, f.k)
			page := &dashboardCycles{sessions: map[Key]Session{f.k: session}, pins: map[Key]sessionHostPin{f.k: {pid: 4343, start: 88, socket: "/tmp/synthetic-socket", pane: "%4"}}}
			for _, probeCtx := range []context.Context{ctx, withDashboardCycles(ctx, page)} {
				if got := f.s.sessionProbe(probeCtx, f.k); got.Reason != "subagent" {
					t.Fatalf("probe: %+v", got)
				}
			}
			if err := f.s.cycleFence(row)(ctx); !errors.Is(err, ErrCycleChanged) {
				t.Fatalf("active effect fence: %v", err)
			}
			if pinned, err := requesterPinned(ctx, f.s.db, row, f.clock.UnixMilli()); err != nil || pinned {
				t.Fatalf("requester pin: %v %v", pinned, err)
			}
			if _, err := f.s.SetContextEnable(roomCtx("context-enable"), session.Name, session.Revision, row.EnableRevision, true); !errors.Is(err, ErrContextCycleUnavailable) {
				t.Fatalf("Enable: %v", err)
			}
		})
	}
}

func TestHolderChangeFencesOnlyAffectedUnheldCycles(t *testing.T) {
	ctx := context.Background()
	f := newUnheldCodexCycle(t)
	requester, _ := readyUnheldCodex(t, f)
	address := f.reload(t, f.k).Address
	unrelated := join(t, f.s, "codex", "unrelated-thread", f.repo)
	former := f.reload(t, Key{"codex", "different-host"})
	if _, err := fixtureExec(f.s, `UPDATE sessions SET host_pid=4370,host_start=88,tmux_socket='/tmp/synthetic-socket',tmux_pane='%7' WHERE family=? AND id=?`, unrelated.Family, unrelated.ID); err != nil {
		t.Fatal(err)
	}
	pinSyntheticHost(f.s, 4370, 88)
	unrelatedKey := Key{unrelated.Family, unrelated.ID}
	unrelated = f.reload(t, unrelatedKey)
	if _, err := f.s.SetContextEnable(roomCtx("context-enable"), unrelated.Name, unrelated.Revision, 0, true); err != nil {
		t.Fatal(err)
	}
	f.clock = f.clock.Add(time.Millisecond)
	if err := f.s.Observe(ctx, Observation{Caller: unrelatedKey, Context: &ObservedValue{Source: "codex_rollout",
		At: f.clock.UnixMilli(), LimitTokens: int64p(1000), UsedTokens: int64p(900), Epoch: unrelated.ID}}); err != nil {
		t.Fatal(err)
	}
	other := f.status(t, unrelatedKey)
	if other == nil || other.State != cycleWaitingReady {
		t.Fatalf("unrelated unheld cycle: %+v", other)
	}
	// A stored unheld cycle can belong to the current holder if ownership changed
	// since admission. The maintainer's choice must still fence that old holder.
	if _, err := fixtureExec(f.s, `UPDATE names SET holder_id=? WHERE name=? AND kind='alias'`, f.k.ID, address); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ChooseHolder(roomCtx("participant-holder"), address, Key{former.Family, former.ID}, former.Revision); err != nil {
		t.Fatal(err)
	}
	if got := f.cycle(t, requester.ID); got.State != cycleCancelled || got.Reason != "holder_changed" {
		t.Fatalf("former holder's cycle: %+v", got)
	}
	if got := f.cycle(t, other.ID); got.State != cycleWaitingReady {
		t.Fatalf("unrelated cycle was fenced: %+v", got)
	}
}
