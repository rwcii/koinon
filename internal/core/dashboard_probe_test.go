package core

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDashboardCodexRolloutCache(t *testing.T) {
	term := newCodexTerminal(t)
	cache := new(dashboardRolloutCache)
	clock := time.Now()
	now := func() time.Time { return clock }
	lookup := func(thread string) (string, error) { return cache.path(term.codex, thread, now) }
	original, err := lookup("thread-a")
	if err != nil || original == "" {
		t.Fatalf("first lookup: %q, %v", original, err)
	}
	duplicate := filepath.Join(term.codex, "sessions", "2026", "10", "15", filepath.Base(original))
	writeEntry(t, duplicate, []byte("duplicate"))
	if got, err := lookup("thread-a"); got != original || err != nil {
		t.Fatalf("warm lookup rescanned: %q, %v", got, err)
	}
	clock = clock.Add(dashboardRolloutHitTTL)
	if _, err := lookup("thread-a"); err == nil {
		t.Fatal("expired hit accepted two rollouts")
	}
	// An ambiguous result is not cached. A subsequently unique path is found immediately.
	if err := os.Remove(original); err != nil {
		t.Fatal(err)
	}
	if got, err := lookup("thread-a"); got != duplicate || err != nil {
		t.Fatalf("unique replacement: %q, %v", got, err)
	}
	if err := os.Rename(duplicate, original); err != nil {
		t.Fatal(err)
	}
	if got, err := lookup("thread-a"); got != original || err != nil {
		t.Fatalf("vanished hit was reused: %q, %v", got, err)
	}

	if got, err := lookup("thread-b"); got != "" || err != nil {
		t.Fatalf("first miss: %q, %v", got, err)
	}
	term.rollout("thread-b", "0.162.0")
	if got, err := lookup("thread-b"); got != "" || err != nil {
		t.Fatalf("warm miss rescanned: %q, %v", got, err)
	}
	clock = clock.Add(dashboardRolloutMissTTL)
	if got, err := lookup("thread-b"); got == "" || err != nil {
		t.Fatalf("expired miss failed to find new path: %q, %v", got, err)
	}
}

func TestDashboardCodexCacheDoesNotReachEnableOrAdmission(t *testing.T) {
	ctx := context.Background()
	s, _ := testStore(t)
	term := newCodexTerminal(t)
	target := term.target(t)
	writeEntry(t, CodexPickupSkillPath(term.home), PickupSkill())
	s.processStart, s.processParent = target.tools.processStart, target.tools.processParent
	s.processCommand, s.processEnvironment = target.tools.processCommand, target.tools.processEnvironment
	s.processGroups = target.tools.processGroups
	s.tmux = func(ctx context.Context, _, socket string, args ...string) (string, error) {
		return term.tmux(ctx, socket, args...)
	}
	session := join(t, s, "codex", target.SessionID, "")
	key := Key{session.Family, session.ID}
	if _, err := fixtureExec(s, "UPDATE sessions SET host_pid=?,host_start=?,tmux_socket=?,tmux_pane=? WHERE family=? AND id=?",
		target.HostPID, target.HostStart, target.Socket, target.Pane, key.Family, key.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetContextPolicy(roomCtx("context-family-settings"), key.Family, ContextHandoffCycle, 75); err != nil {
		t.Fatal(err)
	}
	page := &dashboardCycles{
		rollouts: &s.dashboardRollouts, sessions: map[Key]Session{key: session},
		pins: map[Key]sessionHostPin{key: {pid: target.HostPID, start: target.HostStart, socket: target.Socket, pane: target.Pane}},
	}
	display := withDashboardCycles(ctx, page)
	if p := s.sessionProbe(display, key); p.Reason != "" {
		t.Fatalf("initial dashboard probe: %+v", p)
	}
	path, err := codexRolloutPath(term.codex, target.SessionID)
	if err != nil || path == "" {
		t.Fatalf("resolve fixture: %q, %v", path, err)
	}
	duplicate := filepath.Join(term.codex, "sessions", "2026", "10", "15", filepath.Base(path))
	writeEntry(t, duplicate, []byte("another rollout"))
	if p := s.sessionProbe(display, key); p.Reason != "" {
		t.Fatalf("warm dashboard probe: %+v", p)
	}
	if _, err := s.SetContextEnable(roomCtx("context-enable"), session.Name, session.Revision, 0, true); !errors.Is(err, ErrContextCycleUnavailable) {
		t.Fatalf("Enable did not refuse ambiguity: %v", err)
	}
	if err := os.Remove(duplicate); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetContextEnable(roomCtx("context-enable"), session.Name, session.Revision, 0, true); err != nil {
		t.Fatal(err)
	}
	writeEntry(t, duplicate, []byte("another rollout"))
	if err := s.Observe(ctx, Observation{Caller: key, Context: &ObservedValue{Source: "codex_rollout",
		At: s.now().UnixMilli(), LimitTokens: int64p(1000), UsedTokens: int64p(900), Epoch: key.ID}}); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.admitContextCycle(ctx, key); ok || err != nil {
		t.Fatalf("admission accepted ambiguity: %v, %v", ok, err)
	}
	if err := os.Remove(duplicate); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.admitContextCycle(ctx, key); !ok || err != nil {
		t.Fatalf("admission after restoring the unique rollout: %v, %v", ok, err)
	}
}

func TestDashboardRowReadsBoundStalledWorkers(t *testing.T) {
	slots := make(chan struct{}, 16)
	started := make(chan struct{}, 32)
	stopped := make(chan struct{}, 32)
	release := make(chan struct{})
	defer close(release)
	rows := make([]int, 24)
	for i := range rows {
		rows[i] = i
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	read := func(context.Context, int) (int, bool) {
		started <- struct{}{}
		<-release
		stopped <- struct{}{}
		return 1, true
	}
	first, second := make(chan map[int]int, 1), make(chan map[int]int, 1)
	go func() { first <- dashboardReads(ctx, slots, rows, read) }()
	for range 8 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("the first request did not start eight workers")
		}
	}
	if len(slots) != 8 {
		t.Fatalf("first request held %d slots", len(slots))
	}
	go func() { second <- dashboardReads(ctx, slots, rows, read) }()
	for range 8 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("the second request did not start eight workers")
		}
	}
	if got := dashboardReads(context.Background(), slots, rows, read); len(got) != 0 {
		t.Fatalf("a third request bypassed full slots: %v", got)
	}
	cancel()
	for _, request := range []chan map[int]int{first, second} {
		select {
		case got := <-request:
			if len(got) != 0 {
				t.Fatalf("stalled work verified rows: %v", got)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("cancelled request waited for a stalled read")
		}
	}
	if len(slots) != 16 || len(stopped) != 0 {
		t.Fatal("cancel released a slot before its read finished")
	}
}

type dashboardDialogFixture struct {
	*fakeAdapter
	dialogRead func(context.Context) (CycleDialog, error)
}

func (f dashboardDialogFixture) Dialog(ctx context.Context, _ CycleTarget) (CycleDialog, error) {
	return f.dialogRead(ctx)
}

func TestDashboardWaitingDialogAfterProbeTimeout(t *testing.T) {
	for _, tt := range []struct {
		name                                                       string
		probeFull, dialogFull, dialogDeadline, dialogDeadlineError bool
		wantTimeout, wantButton                                    bool
	}{
		{name: "fallback dialog", probeFull: true, wantButton: true},
		{name: "fallback slots full", probeFull: true, dialogFull: true, wantTimeout: true},
		{name: "finished probe while fallback slots full", dialogFull: true, wantButton: true},
		{name: "fallback deadline", probeFull: true, dialogDeadline: true, wantTimeout: true},
		{name: "adapter deadline error", probeFull: true, dialogDeadlineError: true, wantTimeout: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := testStore(t)
			decision := CycleDialog{Digest: "test-digest", Options: []string{"1"}, Lines: []string{"test choice"}}
			adapter := dashboardDialogFixture{fakeAdapter: &fakeAdapter{probe: CycleProbe{Entry: PickupSkillName}}}
			adapter.dialogRead = func(ctx context.Context) (CycleDialog, error) {
				if tt.dialogDeadline {
					<-ctx.Done()
					return CycleDialog{}, ctx.Err()
				}
				if tt.dialogDeadlineError {
					return CycleDialog{}, context.DeadlineExceeded
				}
				return decision, nil
			}
			previous := cycleAdapters["claude"]
			cycleAdapters["claude"] = adapter
			t.Cleanup(func() { cycleAdapters["claude"] = previous })
			for tt.probeFull && len(s.dashboardProbeSlots) < cap(s.dashboardProbeSlots) {
				s.dashboardProbeSlots <- struct{}{}
			}
			for tt.dialogFull && len(s.dashboardDialogSlots) < cap(s.dashboardDialogSlots) {
				s.dashboardDialogSlots <- struct{}{}
			}
			waiting := Session{Family: "claude", ID: "dialog-peer", Name: "dialog-peer", State: "active"}
			other := Session{Family: "claude", ID: "ready-peer", Name: "ready-peer", State: "active"}
			key, otherKey := Key{waiting.Family, waiting.ID}, Key{other.Family, other.ID}
			page := &dashboardCycles{
				sessions: map[Key]Session{key: waiting, otherKey: other},
				pins:     map[Key]sessionHostPin{key: {pid: 1, pane: "%1"}},
				rows: map[Key]dashboardCycleRow{
					key:      {cycle: cycleRow{ID: "dialog-cycle", Family: key.Family, SessionID: key.ID, State: cycleWaitingPrompt, Reason: "native_dialog", Revision: 3}},
					otherKey: {cycle: cycleRow{ID: "ready-cycle", Family: otherKey.Family, SessionID: otherKey.ID, State: cycleWaitingReady}},
				},
			}
			rows := s.dashboardContextRows(context.Background(), []Session{waiting, other}, nil, s.now().UnixMilli(), page)
			row := rows[0]
			if row.ProbeTimedOut != tt.probeFull || row.DialogTimedOut != tt.wantTimeout || (row.Dialog != nil) != tt.wantButton ||
				row.Managed == nil || row.Managed.ID != "dialog-cycle" || row.Managed.Revision != 3 || rows[1].Managed == nil || rows[1].Managed.ID != "ready-cycle" {
				t.Fatalf("unexpected rows: %+v", rows)
			}
			if tt.probeFull && (row.Available || row.Unavailable != "probe_timeout" || rows[1].Subagents != "unknown") {
				t.Fatalf("timed-out rows were marked verified: %+v", rows)
			}
			pages, err := dashboardTemplates()
			if err != nil {
				t.Fatal(err)
			}
			order, err := parseSort(&sessionSort, "/dashboard/sessions", nil, viewFilters["sessions"]...)
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			if err := pages["sessions"].ExecuteTemplate(&output, "page", dashboardPage{
				View: "sessions", Views: dashboardViews, CSRF: "test-csrf", Now: s.now(),
				Data: sessionsData{Sort: order, Rows: []sessionRow{{Session: waiting, Cycle: row}}},
			}); err != nil {
				t.Fatal(err)
			}
			html := output.String()
			if strings.Contains(html, "Choose 1") != tt.wantButton ||
				strings.Contains(html, "native dialog: not read (reload to retry)") != tt.wantTimeout ||
				strings.Contains(html, "probe timed out (not verified)") != tt.probeFull {
				t.Fatalf("unexpected dialog or timeout display: %s", html)
			}
			if tt.probeFull && !strings.Contains(html, "<button type=\"submit\">Enable handoff</button>") {
				t.Fatal("timed-out row disabled Enable")
			}
		})
	}
}
