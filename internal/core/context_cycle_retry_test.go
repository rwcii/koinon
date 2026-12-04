package core

import (
	"context"
	"testing"
	"time"
)

// A ready timeout before any input keeps the Enable once in each epoch and Enable revision.
// The next cycle waits for the session's own inbox read after the timeout, also across a
// restart; a second timeout ends the Enable; a new Enable gives one more retry, and a repeated
// Enable changes nothing (READY-TIMEOUT-ENABLE-487 in PDR 006, Decision 2, #584).
func TestReadyTimeoutKeepsTheEnableOncePerEpoch(t *testing.T) {
	ctx := context.Background()
	f := newCycleFixture(t)
	other := join(t, f.s, "claude", "synthetic-b", f.repo)
	f.observe(t, f.k, 900, "synthetic-epoch-1")
	first := f.status(t, f.k)
	// A read before the timeout does not count.
	if _, err := f.s.ReadInbox(ctx, f.k, 0, 0); err != nil {
		t.Fatal(err)
	}
	f.clock = f.clock.Add(cycleReadyWait)
	f.step(t)
	if v := f.status(t, f.k); v.State != cycleFailed || v.Reason != "waiting_ready_timeout.read" {
		t.Fatalf("first timeout: %+v", v)
	}
	enabled := func() ContextEnable {
		t.Helper()
		e, err := f.s.contextEnables(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return e[f.k]
	}
	kept := enabled()
	if !kept.Enabled {
		t.Fatal("a first ready timeout ended the Enable")
	}
	// No cycle before the session's own read, also after a restart and after another
	// session's read.
	f.observe(t, f.k, 900, "synthetic-epoch-1")
	if _, err := fixtureExec(f.s, `UPDATE sessions SET expires_at=? WHERE family='claude' AND id=?`, f.clock.Add(time.Hour).UnixMilli(), other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.ReadInbox(ctx, Key{"claude", other.ID}, 0, 0); err != nil {
		t.Fatal(err)
	}
	f.observe(t, f.k, 900, "synthetic-epoch-1")
	if v := f.status(t, f.k); v.ID != first.ID {
		t.Fatalf("a cycle started before the inbox read: %+v", v)
	}
	f.s.db.Close()
	reopened, err := openStore(f.root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reopened.db.Close() })
	reopened.now = f.s.now
	reopened.processStart = f.s.processStart
	f.s = reopened
	f.observe(t, f.k, 900, "synthetic-epoch-1")
	if v := f.status(t, f.k); v.ID != first.ID {
		t.Fatalf("a cycle started after a restart before the inbox read: %+v", v)
	}
	if row := f.s.contextRowOf(f.reload(t, f.k), kept, f.clock.UnixMilli()); row.Reason != "awaiting_inbox_read" {
		t.Fatalf("reason: %+v", row)
	}
	// An empty read after the timeout lets the next fresh reading start one cycle.
	if _, err := f.s.ReadInbox(ctx, f.k, 1<<40, 0); err != nil {
		t.Fatal(err)
	}
	f.observe(t, f.k, 900, "synthetic-epoch-1")
	second := f.status(t, f.k)
	if second.ID == first.ID || second.State != cycleWaitingReady {
		t.Fatalf("no cycle after the inbox read: %+v", second)
	}
	f.observe(t, f.k, 900, "synthetic-epoch-1")
	if v := f.status(t, f.k); v.ID != second.ID || count(t, f.s, `SELECT COUNT(*) FROM context_cycles WHERE family='claude' AND session_id='synthetic-a'`) != 2 {
		t.Fatalf("a second cycle started: %+v", v)
	}
	// The second timeout in the epoch ends the Enable.
	f.clock = f.clock.Add(cycleReadyWait)
	f.step(t)
	if v := f.status(t, f.k); v.State != cycleFailed || v.Reason != "waiting_ready_timeout.unread" {
		t.Fatalf("second timeout: %+v", v)
	}
	if enabled().Enabled {
		t.Fatal("a second ready timeout in the epoch kept the Enable")
	}
	// A new Enable starts a cycle in the same epoch at the next fresh reading and gives one
	// more retry.
	on, err := f.s.SetContextEnableNow(roomCtx("context-enable"), f.session.Name, true)
	if err != nil {
		t.Fatal(err)
	}
	f.observe(t, f.k, 900, "synthetic-epoch-1")
	third := f.status(t, f.k)
	if third.ID == second.ID || third.State != cycleWaitingReady {
		t.Fatalf("no cycle after a new Enable: %+v", third)
	}
	if again, err := f.s.SetContextEnableNow(roomCtx("context-enable"), f.session.Name, true); err != nil || again.Revision != on.Revision {
		t.Fatalf("a repeated Enable changed it: %+v %v", again, err)
	}
	f.clock = f.clock.Add(cycleReadyWait)
	f.step(t)
	if !enabled().Enabled {
		t.Fatal("a new Enable gave no retry")
	}
}

// A cycle that times out after an input still ends the Enable.
func TestATimeoutAfterInputEndsTheEnable(t *testing.T) {
	f := newCycleFixture(t)
	v, _ := f.readyCycle(t)
	if _, err := f.s.advanceCycle(context.Background(), v.ID, v.Revision, cycleReady, cycleClearIntent, "", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.endCycle(context.Background(), v.ID, 0, cycleFailed, "clear_intent_timeout"); err != nil {
		t.Fatal(err)
	}
	if e, _ := f.s.contextEnables(context.Background()); e[f.k].Enabled {
		t.Fatal("a timeout after an input kept the Enable")
	}
}

// The session's own read after the timeout counts also after a restart, before the daemon has
// a new context report (#585 review).
func TestAReadAfterARestartCountsBeforeTheFirstReport(t *testing.T) {
	ctx := context.Background()
	f := newCycleFixture(t)
	f.observe(t, f.k, 900, "synthetic-epoch-1")
	first := f.status(t, f.k)
	f.clock = f.clock.Add(cycleReadyWait)
	f.step(t)
	f.s.db.Close()
	reopened, err := openStore(f.root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reopened.db.Close() })
	reopened.now = f.s.now
	reopened.processStart = f.s.processStart
	f.s = reopened
	if _, err := f.s.ReadInbox(ctx, f.k, 1<<40, 0); err != nil {
		t.Fatal(err)
	}
	f.observe(t, f.k, 900, "synthetic-epoch-1")
	if v := f.status(t, f.k); v.ID == first.ID || v.State != cycleWaitingReady {
		t.Fatalf("the read before the first report was lost: %+v", v)
	}
}

// The lifetime deadline keeps its rule: it ends the Enable.
func TestALifetimeTimeoutEndsTheEnable(t *testing.T) {
	f := newCycleFixture(t)
	f.observe(t, f.k, 900, "synthetic-epoch-1")
	f.clock = f.clock.Add(cycleLifetime)
	f.step(t)
	if v := f.status(t, f.k); v.State != cycleFailed || v.Reason != "cycle_timeout" {
		t.Fatalf("lifetime: %+v", v)
	}
	if e, _ := f.s.contextEnables(context.Background()); e[f.k].Enabled {
		t.Fatal("cycle_timeout kept the Enable")
	}
}

// The retry and the read gate are in the Enable record, so retention may trim the kept
// cycle's history: the gate holds, and the next timeout in the epoch still ends the Enable
// (#585 review).
func TestRetentionLeavesTheRetryAndTheReadGate(t *testing.T) {
	ctx := context.Background()
	f := newCycleFixture(t)
	f.observe(t, f.k, 900, "synthetic-epoch-1")
	first := f.status(t, f.k)
	f.clock = f.clock.Add(cycleReadyWait)
	f.step(t)
	old := f.clock.Add(-terminalCycleRetention).UnixMilli() - 1
	if _, err := fixtureExec(f.s, `UPDATE context_cycles SET finished_at=? WHERE cycle_id=?`, old, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.trimCycles(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, f.s, `SELECT COUNT(*) FROM context_cycles`); n != 0 {
		t.Fatalf("retention kept %d cycles", n)
	}
	e, _ := f.s.contextEnables(ctx)
	if !e[f.k].Enabled {
		t.Fatal("retention ended the Enable")
	}
	if awaiting, err := awaitingRead(ctx, f.s.db, f.k, e[f.k].Revision, "synthetic-epoch-1"); err != nil || !awaiting {
		t.Fatalf("retention lost the read gate: %v %v", awaiting, err)
	}
	f.observe(t, f.k, 900, "synthetic-epoch-1")
	if n := count(t, f.s, `SELECT COUNT(*) FROM context_cycles`); n != 0 {
		t.Fatal("a cycle started before the inbox read")
	}
	if _, err := f.s.ReadInbox(ctx, f.k, 1<<40, 0); err != nil {
		t.Fatal(err)
	}
	f.observe(t, f.k, 900, "synthetic-epoch-1")
	f.clock = f.clock.Add(cycleReadyWait)
	f.step(t)
	if e, _ := f.s.contextEnables(ctx); e[f.k].Enabled {
		t.Fatal("retention gave the epoch a second retry")
	}
}

func TestAgyReadyTimeoutHistoryUnreadKeepsEnable(t *testing.T) {
	ctx := context.Background()
	newFamilyFixture := func(family string) *cycleFixture {
		t.Helper()
		f := newCycleFixture(t)
		if _, err := f.s.SetContextEnable(roomCtx("context-enable"), f.session.Name, f.session.Revision, 1, false); err != nil {
			t.Fatal(err)
		}
		cycleAdapters = map[string]CycleAdapter{family: f.adapter}
		k := Key{family, "synthetic-" + family}
		sess := join(t, f.s, family, k.ID, f.repo)
		if _, err := fixtureExec(f.s, `UPDATE sessions SET host_pid=4242,host_start=77,tmux_socket='/tmp/synthetic-socket',tmux_pane='%3' WHERE family=? AND id=?`, family, k.ID); err != nil {
			t.Fatal(err)
		}
		f.k = k
		f.session = f.reload(t, k)
		if err := f.s.SetContextPolicy(roomCtx("context-policy"), family, ContextHandoffCycle, 75); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.SetContextEnable(roomCtx("context-enable"), f.session.Name, f.session.Revision, 0, true); err != nil {
			t.Fatal(err)
		}
		_ = sess
		return f
	}

	observeAs := func(f *cycleFixture, source string, used int64, epoch string) {
		t.Helper()
		f.clock = f.clock.Add(time.Millisecond)
		if err := f.s.Observe(ctx, Observation{Caller: f.k, Context: &ObservedValue{
			Source: source, At: f.s.now().UnixMilli(), LimitTokens: int64p(1000), UsedTokens: int64p(used), Epoch: epoch,
		}}); err != nil {
			t.Fatal(err)
		}
	}

	f := newFamilyFixture("agy")
	f.adapter.pane = PaneState{Idle: false, Seen: historyUnread}

	observeAs(f, "agy_statusline", 900, "synthetic-epoch-1")
	c := f.status(t, f.k)
	if c == nil || c.State != cycleWaitingReady {
		t.Fatalf("did not admit cycle: %+v", c)
	}
	name := f.handoff(t, "agy", "2026-12-03-070001.md", "# Handoff\n")
	if _, err := f.s.ContextCycleReady(ctx, f.k, "synthetic-epoch-1", c.ID, c.Revision, name); err != nil {
		t.Fatal(err)
	}
	f.step(t)
	if v := f.status(t, f.k); v.State != cycleReady {
		t.Fatalf("while waiting on history_unread: %+v", v)
	}
	f.clock = f.clock.Add(cycleReadyWait)
	f.step(t)
	if v := f.status(t, f.k); v.State != cycleFailed || v.Reason != "ready_timeout.history_unread" {
		t.Fatalf("history_unread timeout: %+v", v)
	}
	e, err := f.s.contextEnables(ctx)
	if err != nil || !e[f.k].Enabled {
		t.Fatalf("history_unread ready timeout ended Enable: %+v %v", e[f.k], err)
	}
	if n := count(t, f.s, `SELECT COUNT(*) FROM context_cycle_events WHERE cycle_id=? AND stage=? AND reason=?`,
		c.ID, cycleEnableKept, "ready_timeout.history_unread"); n != 1 {
		t.Fatalf("enable_kept event count=%d, want 1", n)
	}

	observeAs(f, "agy_statusline", 900, "synthetic-epoch-1")
	if v := f.status(t, f.k); v.ID != c.ID {
		t.Fatalf("same epoch re-armed after history_unread: %+v", v)
	}

	observeAs(f, "agy_statusline", 900, "synthetic-epoch-2")
	next := f.status(t, f.k)
	if next == nil || next.ID == c.ID || next.State != cycleWaitingReady {
		t.Fatalf("new epoch did not admit cycle with retained Enable: %+v", next)
	}
	f.clock = f.clock.Add(cycleReadyWait)
	f.step(t)
	if v := f.status(t, f.k); v.State != cycleFailed || v.Reason != "waiting_ready_timeout.unread" {
		t.Fatalf("waiting_ready_timeout after history_unread: %+v", v)
	}
	if e, _ := f.s.contextEnables(ctx); !e[f.k].Enabled {
		t.Fatal("history_unread consumed waiting_ready_timeout retry")
	}

	fOC := newFamilyFixture("opencode")
	fOC.adapter.pane = PaneState{Idle: false, Seen: historyUnread}
	observeAs(fOC, "opencode_server", 900, "synthetic-epoch-1")
	cOC := fOC.status(t, fOC.k)
	if cOC == nil {
		t.Fatal("opencode did not admit cycle")
	}
	nameOC := fOC.handoff(t, "opencode", "2026-12-03-070100.md", "# Handoff\n")
	if _, err := fOC.s.ContextCycleReady(ctx, fOC.k, "synthetic-epoch-1", cOC.ID, cOC.Revision, nameOC); err != nil {
		t.Fatal(err)
	}
	fOC.clock = fOC.clock.Add(cycleReadyWait)
	fOC.step(t)
	if v := fOC.status(t, fOC.k); v.State != cycleFailed || v.Reason != "ready_timeout.history_unread" {
		t.Fatalf("opencode history_unread timeout: %+v", v)
	}
	if eOC, _ := fOC.s.contextEnables(ctx); eOC[fOC.k].Enabled {
		t.Fatal("opencode ready_timeout.history_unread kept Enable")
	}

	f2 := newFamilyFixture("agy")
	f2.adapter.pane = PaneState{Idle: false, Seen: "pane_unreadable"}
	observeAs(f2, "agy_statusline", 900, "synthetic-epoch-1")
	c2 := f2.status(t, f2.k)
	if c2 == nil {
		t.Fatal("agy f2 did not admit cycle")
	}
	name2 := f2.handoff(t, "agy", "2026-12-03-070200.md", "# Handoff\n")
	if _, err := f2.s.ContextCycleReady(ctx, f2.k, "synthetic-epoch-1", c2.ID, c2.Revision, name2); err != nil {
		t.Fatal(err)
	}
	f2.clock = f2.clock.Add(cycleReadyWait)
	f2.step(t)
	if v := f2.status(t, f2.k); v.State != cycleFailed || v.Reason != "ready_timeout.pane_unreadable" {
		t.Fatalf("pane_unreadable timeout: %+v", v)
	}
	if e2, _ := f2.s.contextEnables(ctx); e2[f2.k].Enabled {
		t.Fatal("agy ready_timeout.pane_unreadable kept Enable")
	}
}
