package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"
)

func TestIdleDaemonWork(t *testing.T) {
	const (
		baseSQL60s = 210
		sqlLimit   = baseSQL60s / 10 // 10% budget = 21
	)
	ctx := context.Background()
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	var tmuxCalls atomic.Int64
	s.tmux = func(_ context.Context, _, _ string, args ...string) (string, error) {
		tmuxCalls.Add(1)
		if len(args) > 0 && args[0] == "display-message" {
			return "%1 100", nil
		}
		return "Ready\n", nil
	}
	s.processStart = func(int) (int64, error) { return 50, nil }
	s.processParent = parentIn(nil)

	families := []string{"claude", "codex", "grok", "agy"}
	for i := range 20 {
		fam := families[i%len(families)]
		var wt json.RawMessage
		if fam == "claude" {
			wt = json.RawMessage(fmt.Sprintf(`{"claude_pid":%d}`, 100+i))
		}
		sess, err := s.Register(ctx, Registration{
			Family:     fam,
			ID:         fmt.Sprintf("synth-idle-%02d", i),
			Repository: repo,
			Directory:  repo,
			TTLSeconds: 3600,
			WakeTarget: wt,
			Tmux:       &TmuxPane{Socket: "/tmp/tmux-synth/default", Pane: fmt.Sprintf("%%%d", i+1)},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET host_pid=?,host_start=50,tmux_socket='/tmp/tmux-synth/default',tmux_pane=? WHERE family=? AND id=?`,
			100+i, fmt.Sprintf("%%%d", i+1), sess.Family, sess.ID); err != nil {
			t.Fatal(err)
		}
	}

	// Scale intervals 100x (1s -> 10ms, 5s -> 50ms, 60s -> 600ms) so 60 simulated seconds run in 600ms.
	s.wakeActiveInterval = 10 * time.Millisecond
	s.wakeIdleInterval = 600 * time.Millisecond
	s.cycleActiveInterval = 10 * time.Millisecond
	s.cycleIdleInterval = 600 * time.Millisecond
	s.paneWatchInterval = 50 * time.Millisecond

	sqlCount := countAllStoreQueries(t, s)
	d := &Daemon{
		store:    s,
		stop:     make(chan struct{}),
		wakePass: s.wakeStep,
	}
	sqlCount.Store(0)
	tmuxCalls.Store(0)

	d.wg.Add(3)
	go d.maintainWake()
	go d.maintainCycles()
	go d.maintainPaneWatch()

	time.Sleep(600 * time.Millisecond)
	close(d.stop)
	d.wg.Wait()

	gotSQL := sqlCount.Load()
	gotTmux := tmuxCalls.Load()
	t.Logf("HEAD idle daemon (20 idle sessions, 60s simulated): sql=%d (base=%d, limit=%d), tmux=%d",
		gotSQL, baseSQL60s, sqlLimit, gotTmux)
	if gotSQL > sqlLimit {
		t.Fatalf("idle daemon SQL queries = %d, want <= %d (10%% of base %d)", gotSQL, sqlLimit, baseSQL60s)
	}
	if gotTmux != 0 {
		t.Fatalf("idle daemon tmux calls = %d, want 0", gotTmux)
	}
}

// TestIdleDaemonWorkReal60s runs the unscaled maintainWake, maintainCycles, and
// maintainPaneWatch goroutines for 60 real seconds with 20 idle sessions so the
// exact same test command can be run at base (3a814413) and head (#959).
func TestIdleDaemonWorkReal60s(t *testing.T) {
	if os.Getenv("KOINON_IDLE_REAL_60S") != "1" {
		t.Skip("set KOINON_IDLE_REAL_60S=1 to run 60s real-time idle measurement")
	}
	ctx := context.Background()
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	var tmuxCalls atomic.Int64
	s.tmux = func(_ context.Context, _, _ string, args ...string) (string, error) {
		tmuxCalls.Add(1)
		if len(args) > 0 && args[0] == "display-message" {
			return "%1 100", nil
		}
		return "Ready\n", nil
	}
	s.processStart = func(int) (int64, error) { return 50, nil }
	s.processParent = parentIn(nil)

	families := []string{"claude", "codex", "grok", "agy"}
	for i := range 20 {
		fam := families[i%len(families)]
		var wt json.RawMessage
		if fam == "claude" {
			wt = json.RawMessage(fmt.Sprintf(`{"claude_pid":%d}`, 100+i))
		}
		sess, err := s.Register(ctx, Registration{
			Family:     fam,
			ID:         fmt.Sprintf("synth-idle-%02d", i),
			Repository: repo,
			Directory:  repo,
			TTLSeconds: 3600,
			WakeTarget: wt,
			Tmux:       &TmuxPane{Socket: "/tmp/tmux-synth/default", Pane: fmt.Sprintf("%%%d", i+1)},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET host_pid=?,host_start=50,tmux_socket='/tmp/tmux-synth/default',tmux_pane=? WHERE family=? AND id=?`,
			100+i, fmt.Sprintf("%%%d", i+1), sess.Family, sess.ID); err != nil {
			t.Fatal(err)
		}
	}

	sqlCount := countAllStoreQueries(t, s)
	d := &Daemon{
		store:    s,
		stop:     make(chan struct{}),
		wakePass: s.wakeStep,
	}
	sqlCount.Store(0)
	tmuxCalls.Store(0)

	d.wg.Add(3)
	go d.maintainWake()
	go d.maintainCycles()
	go d.maintainPaneWatch()

	time.Sleep(60 * time.Second)
	close(d.stop)
	d.wg.Wait()

	t.Logf("REAL-60S idle daemon (20 idle sessions, 60s): sql=%d, tmux=%d", sqlCount.Load(), tmuxCalls.Load())
}

func TestHasPendingWakesIgnoresMaintainerAndExpiredSessions(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	sender := join(t, s, "codex", "synth-maint-sender", "")
	expired := join(t, s, "codex", "synth-expired-receiver", "")
	if _, err := s.Send(ctx, Key{sender.Family, sender.ID}, "maintainer", "maintainer notice"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(ctx, Key{sender.Family, sender.ID}, expired.Name, "to expired"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET expires_at=1 WHERE family=? AND id=?`, expired.Family, expired.ID); err != nil {
		t.Fatal(err)
	}
	if s.hasPendingWakes(ctx) {
		t.Fatal("hasPendingWakes returned true for unread maintainer and expired-session messages")
	}
}

func TestWakeSignalWakesIdleLoopImmediately(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	sender := join(t, s, "codex", "synth-signal-sender", "")
	receiver := join(t, s, "codex", "synth-signal-receiver", "")

	woke := make(chan Key, 4)
	s.wake.send = func(_ context.Context, target Session, _ string) wakeResult {
		woke <- Key{target.Family, target.ID}
		return wakeResult{State: "notified"}
	}
	s.wakeActiveInterval = 50 * time.Millisecond
	s.wakeIdleInterval = 30 * time.Second

	d := &Daemon{
		store:    s,
		stop:     make(chan struct{}),
		wakePass: s.wakeStep,
	}
	d.wg.Add(1)
	go d.maintainWake()
	defer func() {
		close(d.stop)
		d.wg.Wait()
	}()

	// Wait briefly so the initial startup pass finishes and maintainWake enters its 30s idle wait.
	time.Sleep(50 * time.Millisecond)

	if _, err := s.Send(ctx, Key{sender.Family, sender.ID}, receiver.Name, "signal wake test"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-woke:
		if got != (Key{receiver.Family, receiver.ID}) {
			t.Fatalf("woke unexpected target %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("maintainWake did not wake promptly on message write (stuck waiting for 30s fallback)")
	}
}

func TestWakeSignalWakesOnExpiredReRegister(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	sender := join(t, s, "codex", "synth-rereg-sender", "")
	receiver := join(t, s, "codex", "synth-rereg-receiver", "")
	if _, err := s.Send(ctx, Key{sender.Family, sender.ID}, receiver.Name, "waiting for re-register"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET expires_at=1 WHERE family=? AND id=?`, receiver.Family, receiver.ID); err != nil {
		t.Fatal(err)
	}

	woke := make(chan Key, 4)
	s.wake.send = func(_ context.Context, target Session, _ string) wakeResult {
		woke <- Key{target.Family, target.ID}
		return wakeResult{State: "notified"}
	}
	s.wakeActiveInterval = 50 * time.Millisecond
	s.wakeIdleInterval = 30 * time.Second

	d := &Daemon{
		store:    s,
		stop:     make(chan struct{}),
		wakePass: s.wakeStep,
	}
	d.wg.Add(1)
	go d.maintainWake()
	defer func() {
		close(d.stop)
		d.wg.Wait()
	}()

	time.Sleep(50 * time.Millisecond)

	if _, err := s.Register(ctx, Registration{
		Family:     receiver.Family,
		ID:         receiver.ID,
		Directory:  receiver.Directory,
		TTLSeconds: 3600,
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-woke:
		if got != (Key{receiver.Family, receiver.ID}) {
			t.Fatalf("woke unexpected target %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("maintainWake did not wake promptly on expired session re-register")
	}
}

func TestCycleSignalWakesIdleLoopImmediately(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	s.cycleActiveInterval = 50 * time.Millisecond
	s.cycleIdleInterval = 30 * time.Second

	d := &Daemon{
		store: s,
		stop:  make(chan struct{}),
	}
	d.wg.Add(1)
	go d.maintainCycles()
	defer func() {
		close(d.stop)
		d.wg.Wait()
	}()

	// Let the initial startup pass settle so maintainCycles enters its 30s idle wait.
	time.Sleep(50 * time.Millisecond)

	// Insert an already-expired cycle; maintainCycles should wake immediately on commit and fail it.
	tx, err := s.begin(ctx, ordinary)
	if err != nil {
		t.Fatal(err)
	}
	past := s.now().Add(-time.Minute).UnixMilli()
	if err := insertCycle(ctx, tx, cycleRow{
		ID: "signal-test-cycle", State: cycleWaitingReady, Revision: 1,
		Family: "codex", SessionID: "synth-cycle-signal", Peer: "codex-signal-01",
		Mode: ContextHandoffCycle, CreatedAt: past - 1000, StageDeadline: past, CycleDeadline: past,
	}); err != nil {
		t.Fatal(tx.fail(err))
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var state string
		if err := s.db.QueryRowContext(ctx, `SELECT state FROM context_cycles WHERE cycle_id='signal-test-cycle'`).Scan(&state); err == nil && state == cycleFailed {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("maintainCycles did not wake promptly on cycle write (stuck waiting for 30s fallback)")
}

func TestHasPendingWakesIgnoresHolderlessParticipantAndPanefreeAgy(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)

	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	sender := joinAs(t, s, "grok", "sender-holderless-test", repo, "")
	holder := joinAs(t, s, "codex", "holder-expiring-test", repo, "")
	if holder.Address == "" {
		t.Fatal("expected participant address for holder")
	}
	if _, err := s.Send(ctx, Key{sender.Family, sender.ID}, holder.Address, "hello holderless"); err != nil {
		t.Fatal(err)
	}
	if !s.hasPendingWakes(ctx) {
		t.Fatal("expected hasPendingWakes true while participant holder is active")
	}

	if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET expires_at=1 WHERE family=? AND id=?`, holder.Family, holder.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.wakeStep(ctx); err != nil {
		t.Fatal(err)
	}
	if s.hasPendingWakes(ctx) {
		t.Fatal("expected hasPendingWakes false after participant holder expired")
	}
	if s.pendingWakes.Load() {
		t.Fatal("expected pendingWakes false after wakeStep with expired participant holder")
	}

	agyNoPane, err := s.Register(ctx, Registration{
		Family:     "agy",
		ID:         "agy-no-pane-test",
		Directory:  repo,
		Repository: repo,
		TTLSeconds: 3600,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(ctx, Key{sender.Family, sender.ID}, agyNoPane.Name, "hello agy without pane"); err != nil {
		t.Fatal(err)
	}
	if s.hasPendingWakes(ctx) {
		t.Fatal("expected hasPendingWakes false for agy session without a host pane")
	}
}
