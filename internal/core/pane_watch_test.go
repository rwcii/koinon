package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

type paneWatchFixture struct {
	s        *Store
	now      time.Time
	coord    Key
	member   Key
	other    Key
	mu       sync.Mutex
	screens  map[string]string
	panePID  map[string]int
	captures int
}

func newPaneWatchFixture(t *testing.T, memberFamily string) *paneWatchFixture {
	t.Helper()
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 4, 8, 30, 0, 0, time.UTC)
	f := &paneWatchFixture{
		s:       s,
		now:     now,
		screens: map[string]string{},
		panePID: map[string]int{"%1": 100, "%2": 200, "%3": 300},
	}
	s.now = func() time.Time { return f.now }
	s.tmux = func(_ context.Context, _, _ string, args ...string) (string, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		pane := ""
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-t" {
				pane = args[i+1]
			}
		}
		if args[0] == "display-message" {
			return fmt.Sprintf("%s %d", pane, f.panePID[pane]), nil
		}
		f.captures++
		return f.screens[pane], nil
	}

	s.processStart = func(int) (int64, error) { return 50, nil }
	s.processParent = parentIn(nil)

	repoMain, repoOther := t.TempDir(), t.TempDir()
	for _, dir := range []string{repoMain, repoOther} {
		cmd := exec.Command("git", "init", "-q", dir)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git init %s: %v: %s", dir, err, out)
		}
	}

	claudeTarget := func(family string, pid int) json.RawMessage {
		if family == "claude" {
			return json.RawMessage(`{"claude_pid":` + string(rune('0'+pid)) + `00}`)
		}
		return nil
	}
	coordSession, err := s.Register(ctx, Registration{
		Family:     "claude",
		ID:         "coord-1",
		Repository: repoMain,
		Directory:  repoMain,
		TTLSeconds: 3600,
		WakeTarget: json.RawMessage(`{"claude_pid":100}`),
		Tmux:       &TmuxPane{Socket: "/tmp/tmux-1000/default", Pane: "%1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	memberSession, err := s.Register(ctx, Registration{
		Family:     memberFamily,
		ID:         "member-1",
		Repository: repoMain,
		Directory:  repoMain,
		TTLSeconds: 3600,
		WakeTarget: claudeTarget(memberFamily, 2),
		Tmux:       &TmuxPane{Socket: "/tmp/tmux-1000/default", Pane: "%2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	otherSession, err := s.Register(ctx, Registration{
		Family:     memberFamily,
		ID:         "other-repo-1",
		Repository: repoOther,
		Directory:  repoOther,
		TTLSeconds: 3600,
		WakeTarget: claudeTarget(memberFamily, 3),
		Tmux:       &TmuxPane{Socket: "/tmp/tmux-1000/default", Pane: "%3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.coord = Key{Family: coordSession.Family, ID: coordSession.ID}
	f.member = Key{Family: memberSession.Family, ID: memberSession.ID}
	f.other = Key{Family: otherSession.Family, ID: otherSession.ID}
	for _, p := range []struct {
		key  Key
		pane string
	}{
		{f.coord, "%1"},
		{f.member, "%2"},
		{f.other, "%3"},
	} {
		if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET tmux_socket='/tmp/tmux-1000/default', tmux_pane=?, host_pid=?, host_start=50 WHERE family=? AND id=?`,
			p.pane, f.panePID[p.pane], p.key.Family, p.key.ID); err != nil {
			t.Fatal(err)
		}
	}
	s.paneWatch.recipientFn = func(_ context.Context, repo string) (Key, bool) {
		if repo == coordSession.Repository {
			return f.coord, true
		}
		return Key{}, false
	}
	return f
}

func (f *paneWatchFixture) setScreen(pane, text string) {
	f.mu.Lock()
	f.screens[pane] = text
	f.mu.Unlock()
}

func (f *paneWatchFixture) coordAlerts(t *testing.T) []Message {
	t.Helper()
	page, err := f.s.ReadInbox(context.Background(), f.coord, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	var alerts []Message
	for _, m := range page.Messages {
		if m.SystemKind == paneAlertKind {
			alerts = append(alerts, m)
		}
	}
	return alerts
}

func TestPaneWatchPermissionPromptAndDedup(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	ctx := context.Background()

	prompt1 := "Would you like to run the following command?\n$ PGPASSWORD=placeholder psql\n› 1. Yes, proceed (y)\n  2. No, cancel (n)\n\nPress enter to confirm or esc to cancel\n"
	prompt2 := "Would you like to run the following command?\n$ go test ./...\n› 1. Yes, proceed (y)\n  2. No, cancel (n)\n\nPress enter to confirm or esc to cancel\n"
	idle := "Done.\n› \x1b[2mAsk Codex anything\x1b[0m\n  gpt-5.4 · 100% left · ~/repo\n"

	// Put a prompt on coordinator's own pane and on another repo's pane too: neither may wake coord.
	f.setScreen("%1", "Do you want to proceed?\n❯ 1. Yes\n  2. No\n")
	f.setScreen("%3", prompt1)
	f.setScreen("%2", prompt1)

	f.s.paneWatchStep(ctx)
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 {
		t.Fatalf("got %d alerts, want 1: %+v", len(alerts), alerts)
	}
	if !strings.Contains(alerts[0].Body, "["+paneAlertPermission+"]") || !strings.Contains(alerts[0].Body, "%2") || strings.Contains(alerts[0].Body, "placeholder") || !strings.Contains(alerts[0].Body, "Check the member's live permission prompt.") || strings.Contains(alerts[0].Body, "Press enter to confirm") {
		t.Fatalf("unexpected alert body: %q", alerts[0].Body)
	}
	if alerts[0].DeliveryState != "waiting" {
		t.Fatalf("delivery_state = %q, want waiting (triggers existing maintainWake)", alerts[0].DeliveryState)
	}

	// Same prompt on next tick -> no duplicate alert.
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("same prompt emitted duplicate alert: got %d", got)
	}

	// New prompt in same pane -> emits 2nd alert.
	f.setScreen("%2", prompt2)
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 2 {
		t.Fatalf("new prompt did not emit 2nd alert: got %d", got)
	}

	// Clear then re-show prompt1 -> emits 3rd alert.
	f.setScreen("%2", idle)
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)
	f.setScreen("%2", prompt1)
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 3 {
		t.Fatalf("re-appeared prompt after clear did not alert: got %d", got)
	}
}

func TestPaneWatchLimitOrModelDialog(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "claude")
	ctx := context.Background()

	// Scrollback mentioning "rate limit" above an idle prompt must NOT false-positive.
	scrollback := "Fixing rate limit handling in docs\nYou've hit your limit in test fixture\n" +
		strings.Repeat("normal output line\n", 10) +
		"────────\n❯ \x1b[2mTry something\x1b[0m\n────────\n"
	f.setScreen("%2", scrollback)
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 0 {
		t.Fatalf("scrollback false-positived: %+v", f.coordAlerts(t))
	}

	// Real usage-limit dialog at bottom of screen -> 1 deduplicated limit_or_model_dialog alert.
	limitScreen := "Working...\nYou've hit your limit · resets 2pm PRIVATE-PANE-TEXT\n❯ 1. Switch model\n  2. Wait\n"
	f.setScreen("%2", limitScreen)
	f.now = f.now.Add(claudePaneFallbackInterval)
	f.s.paneWatchStep(ctx)
	f.now = f.now.Add(claudePaneFallbackInterval)
	f.s.paneWatchStep(ctx)

	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "["+paneAlertLimitDialog+"]") {
		t.Fatalf("expected 1 limit_or_model_dialog alert, got: %+v", alerts)
	}
	if strings.Contains(alerts[0].Body, "PRIVATE-PANE-TEXT") || strings.Contains(alerts[0].Body, "digest") {
		t.Fatalf("pane text in alert: %q", alerts[0].Body)
	}
}

func TestPaneWatchThrottlesHookFamilyCapture(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "claude")
	ctx := context.Background()
	f.setScreen("%2", "────────\n❯ \x1b[2mTry something\x1b[0m\n────────\n")
	// 12 ticks of 5 s = 60 s: only the initial tick captures; the remaining 11 ticks skip capture.
	for range 12 {
		f.s.paneWatchStep(ctx)
		f.now = f.now.Add(paneWatchInterval)
	}
	if f.captures != 1 {
		t.Fatalf("claude pane was captured %d times over 60s, want 1 (hook-reported fallback cadence)", f.captures)
	}
	// After claudePaneFallbackInterval elapses, the next tick captures again as fallback.
	f.s.paneWatchStep(ctx)
	if f.captures != 2 {
		t.Fatalf("claude pane fallback did not capture after interval: got %d, want 2", f.captures)
	}
}

func TestPaneWatchCachesPaneProof(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	ctx := context.Background()
	var proofs int
	orig := f.s.tmux
	f.s.tmux = func(ctx context.Context, exe, socket string, args ...string) (string, error) {
		if len(args) > 0 && args[0] == "display-message" {
			proofs++
		}
		return orig(ctx, exe, socket, args...)
	}
	f.setScreen("%2", "Ready\n› \x1b[2mAsk Codex anything\x1b[0m\n")
	for range 5 {
		f.s.paneWatchStep(ctx)
		f.now = f.now.Add(paneWatchInterval)
	}
	if proofs != 1 {
		t.Fatalf("provePane ran %d times within cache TTL, want 1", proofs)
	}
	f.now = f.now.Add(paneProofCacheTTL)
	f.s.paneWatchStep(ctx)
	if proofs != 2 {
		t.Fatalf("provePane ran %d times after cache TTL expired, want 2", proofs)
	}
}

func TestPaneWatchUnsentInputDebounce(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	ctx := context.Background()

	// Dim placeholder text must never trigger unsent_input.
	f.setScreen("%2", "Ready\n› \x1b[2mAsk Codex to edit...\x1b[0m\n  gpt-5.4 · 100% left · ~/repo\n")
	f.s.paneWatchStep(ctx)
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 0 {
		t.Fatalf("dim placeholder triggered alert: %+v", f.coordAlerts(t))
	}

	// Typed text on 1st tick -> debounced (0 alerts).
	f.setScreen("%2", "Ready\n› PRIVATE-COMPOSER-TEXT\n  gpt-5.4 · 100% left · ~/repo\n")
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 0 {
		t.Fatalf("single tick unsent input should not alert yet: %+v", f.coordAlerts(t))
	}

	// Same text on 2nd consecutive tick -> emits 1 unsent_input alert; 3rd tick dedups.
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)

	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "["+paneAlertUnsentInput+"]") {
		t.Fatalf("expected 1 unsent_input alert, got: %+v", alerts)
	}
	if strings.Contains(alerts[0].Body, "PRIVATE-COMPOSER-TEXT") || strings.Contains(alerts[0].Body, "digest") {
		t.Fatalf("composer text in alert: %q", alerts[0].Body)
	}
}

func TestPaneWatchStallAndQuietTeam(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	ctx := context.Background()

	// Quiet idle pane over 20 ticks / 15 minutes -> 0 alerts (no timed model wake).
	f.setScreen("%2", "Idle.\n› \x1b[2mplaceholder\x1b[0m\n  gpt-5.4 · 100% left · ~/repo\n")
	for range 20 {
		f.s.paneWatchStep(ctx)
		f.now = f.now.Add(time.Minute)
	}
	if got := len(f.coordAlerts(t)); got != 0 {
		t.Fatalf("quiet idle team emitted timed alerts: %+v", f.coordAlerts(t))
	}

	// Busy pane with unchanged output: no alert at 4m, 1 stall alert at 5m, deduped at 6m.
	busy1 := "• Working (10s • esc to interrupt)\n› \n"
	busy2 := "• Working (20s • esc to interrupt)\n› \n"
	f.setScreen("%2", busy1)
	f.s.paneWatchStep(ctx)
	f.now = f.now.Add(4 * time.Minute)
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 0 {
		t.Fatalf("busy pane alerted before 5m stall threshold: %+v", f.coordAlerts(t))
	}

	// Output changes at 4m -> resets stall timer!
	f.setScreen("%2", busy2)
	f.s.paneWatchStep(ctx)
	f.now = f.now.Add(4 * time.Minute)
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 0 {
		t.Fatalf("stall timer did not reset on output change: %+v", f.coordAlerts(t))
	}

	// Reaches 5m with unchanged busy2 -> emits 1 stall alert; 6m dedups.
	f.now = f.now.Add(1 * time.Minute)
	f.s.paneWatchStep(ctx)
	f.now = f.now.Add(1 * time.Minute)
	f.s.paneWatchStep(ctx)
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "["+paneAlertUnchangedOutput+"]") {
		t.Fatalf("expected 1 stall alert, got: %+v", alerts)
	}
}

func TestPaneWatchAlertsPermissionPromptDuringActiveManagedCycle(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	ctx := context.Background()

	nowMS := f.now.UnixMilli()
	if _, err := f.s.db.ExecContext(ctx, `INSERT INTO context_cycles(
		cycle_id,credit,held,revision,state,family,session_id,peer,address,host_pid,host_start,tmux_socket,tmux_pane,
		enable_revision,epoch,mode,threshold,used_tokens,limit_tokens,source_at,confirmed_at,message_seq,created_at,updated_at,stage_deadline,cycle_deadline,events)
		VALUES ('cycle-active-1',0,0,1,'waiting_ready',?,?,?,?,'100',1,'/tmp/tmux-1000/default','%2',
		1,'epoch-1','handoff_cycle',40,1000,2000,?,?,0,?,?,?,?,0)`,
		f.member.Family, f.member.ID, "codex-member", "codex-main", nowMS, nowMS, nowMS, nowMS, nowMS+60_000, nowMS+300_000); err != nil {
		t.Fatal(err)
	}

	// Unsent input during an active cycle stays suppressed.
	f.setScreen("%2", "› /clear\n")
	f.s.paneWatchStep(ctx)
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 0 {
		t.Fatalf("expected unsent_input suppressed during active cycle, got: %+v", f.coordAlerts(t))
	}

	// Permission prompts during an active cycle must still alert (#987).
	f.setScreen("%2", "Would you like to run the following command?\n$ git status\n› 1. Yes, proceed (y)\n  2. No, cancel (n)\n\nPress enter to confirm or esc to cancel\n")
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "["+paneAlertPermission+"]") {
		t.Fatalf("expected 1 permission_prompt alert during active cycle, got: %+v", alerts)
	}

	// Overwatch bumping the cycle revision while the same prompt stays open must not duplicate the alert.
	if _, err := f.s.db.ExecContext(ctx, `UPDATE context_cycles SET revision=2 WHERE cycle_id='cycle-active-1'`); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("expected 1 deduplicated alert across cycle revision bump, got %d", got)
	}
}

func TestPaneWatchHookLimitKeepsExcerptPrivate(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "claude")
	for range 2 {
		err := f.s.ReportHookPaneAlert(context.Background(), f.member, paneAlertLimitDialog, "usage limit PRIVATE-HOOK-TEXT", "")
		if err != nil {
			t.Fatal(err)
		}
	}
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || strings.Contains(alerts[0].Body, "PRIVATE-HOOK-TEXT") || strings.Contains(alerts[0].Body, "digest") {
		t.Fatalf("unexpected alerts: %+v", alerts)
	}
}

func TestPaneRosterKeepsForeignMemberOffAlerts(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	f.s.paneWatch.recipientFn = nil
	ctx := context.Background()
	var repo string
	if err := f.s.db.QueryRowContext(ctx, `SELECT repository FROM sessions WHERE family=? AND id=?`, f.coord.Family, f.coord.ID).Scan(&repo); err != nil {
		t.Fatal(err)
	}
	memberName := sessionPeer(t, f.s, f.member)
	foreign, err := f.s.Register(ctx, Registration{
		Family: "agy", ID: "foreign-coord", Repository: repo, Directory: repo, TTLSeconds: 3600,
	})
	if err != nil {
		t.Fatal(err)
	}
	foreignKey := Key{Family: foreign.Family, ID: foreign.ID}
	if _, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "start", Kind: "team", Members: []string{memberName}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: foreignKey, Action: "start", Kind: "team", Members: []string{foreign.Name}}); err != nil {
		t.Fatal(err)
	}
	alerts := func(caller Key) []Message {
		t.Helper()
		page, err := f.s.ReadInbox(ctx, caller, 0, 50)
		if err != nil {
			t.Fatal(err)
		}
		var out []Message
		for _, m := range page.Messages {
			if m.SystemKind == paneAlertKind {
				out = append(out, m)
			}
		}
		return out
	}
	prompt := "Would you like to run the following command?\n$ git status\n› 1. Yes, proceed (y)\n  2. No, cancel (n)\n\nPress enter to confirm or esc to cancel\n"
	f.setScreen("%2", prompt)
	f.s.paneWatchStep(ctx)
	if len(alerts(f.coord)) != 1 || len(alerts(foreignKey)) != 0 {
		t.Fatalf("permission alerts: owner %d foreign %d", len(alerts(f.coord)), len(alerts(foreignKey)))
	}
	f.setScreen("%2", "Working...\nYou've hit your limit · resets 2pm\n❯ 1. Switch model\n  2. Wait\n")
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)
	if len(alerts(f.coord)) != 2 || len(alerts(foreignKey)) != 0 {
		t.Fatalf("limit alerts: owner %d foreign %d", len(alerts(f.coord)), len(alerts(foreignKey)))
	}
	f.setScreen("%2", "Idle.\n› \n")
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)
	if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertLimitDialog, "usage limit stays off the foreign team", "hook-limit-1"); err != nil {
		t.Fatal(err)
	}
	if len(alerts(f.coord)) != 3 || len(alerts(foreignKey)) != 0 {
		t.Fatalf("hook limit alerts: owner %d foreign %d", len(alerts(f.coord)), len(alerts(foreignKey)))
	}
	if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertPermission, "permission stays on the subscribed team", "hook-permission-1"); err != nil {
		t.Fatal(err)
	}
	if len(alerts(f.coord)) != 4 || len(alerts(foreignKey)) != 0 {
		t.Fatalf("hook permission alerts: owner %d foreign %d", len(alerts(f.coord)), len(alerts(foreignKey)))
	}
}

func TestPaneWatchProvesHostBeforeCapture(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "grok")
	f.setScreen("%2", "API error: 429 PRIVATE-PANE-TEXT")
	f.panePID["%2"] = 999
	f.s.paneWatchStep(context.Background())
	if len(f.coordAlerts(t)) != 0 || f.captures != 0 {
		t.Fatalf("captured an unproven pane: captures=%d alerts=%+v", f.captures, f.coordAlerts(t))
	}
	f.panePID["%2"] = 200
	f.s.paneWatchStep(context.Background())
	if len(f.coordAlerts(t)) != 1 || f.captures != 1 {
		t.Fatalf("valid pane proof did not permit capture: captures=%d alerts=%+v", f.captures, f.coordAlerts(t))
	}
}

func TestPaneWatchUsesFreshActivityWhenScreenIsQuiet(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	ctx := context.Background()
	f.s.paneWatch.stallThreshold = paneWatchInterval
	f.setScreen("%2", "Ready\n› private unsent text\n  gpt-5.4 · 100% left · ~/repo\n")
	if err := f.s.Observe(ctx, Observation{Caller: f.member, Activity: &ObservedValue{
		Source: "codex_rollout", At: f.now.UnixMilli(), State: "busy",
	}}); err != nil {
		t.Fatal(err)
	}
	f.s.paneWatchStep(ctx)
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "["+paneAlertUnchangedOutput+"]") {
		t.Fatalf("expected only a busy stall alert: %+v", alerts)
	}
}

func TestClassifyGrokPaneDetectsAutoReviewDialogs(t *testing.T) {
	parallelTest(t)
	blocked3 := strings.Join([]string{
		"  ┃",
		"  ┃  ›  Run synthetic publish check",
		"  ┃  │ gh pr comment 123 --body-file /tmp/synthetic.md",
		"  ┃",
		"  ┃  Auto-review blocked this action: Publishing a PR comment is not covered by the user's request.",
		"  ┃",
		"  ┃  2 (●) Yes, proceed",
		"  ┃  3 (○) No, reject (type to add feedback)",
		"  ┃    (○) Yes, and don't ask again for anything (always-approve mode)",
		"  ┃",
		"",
		"  2/3:select  │  Tab:next option  │  Ctrl+f:expand  │  Ctrl+c:cancel  │  Esc:scrollback",
	}, "\n")

	cantApprove4 := strings.Join([]string{
		"  ┃",
		"  ┃  ›  Push synthetic branch",
		"  ┃  │ git push -u origin feat/synthetic",
		"  ┃",
		"  ┃  Auto-review can't approve this action on its own.",
		"  ┃",
		"  ┃  2 (●) Yes, proceed",
		"  ┃  3 (○) No, reject (type to add feedback)",
		"  ┃  4 (○) Never allow: git push -u origin feat/synthetic",
		"  ┃    (○) Yes, and don't ask again for anything (always-approve mode)",
		"  ┃",
		"",
		"  2/4:select  │  Tab:next option  │  Ctrl+f:expand  │  Ctrl+c:cancel  │  Esc:scrollback",
	}, "\n")

	wrapped80x24Menu5 := strings.Join([]string{
		"  ┃",
		"  ┃  ›  Run synthetic 80-column command",
		"  ┃  │ gh pr comment 456 --body-file /tmp/synthetic.md",
		"  ┃  … Ctrl+F to expand",
		"  ┃  Auto-review blocked this action.",
		"  ┃",
		"  ┃  1 (●) Yes, proceed",
		"  ┃  2 (○) Yes, allow for this session",
		"  ┃  3 (○) No, reject (type to add feedback)",
		"  ┃  4 (○) Never allow: gh pr comment",
		"  ┃  5 (○) Cancel",
		"  ┃",
		"",
		"  1-5:select  │  Tab:next option  │  ←/→:scope  │  Ctrl+f:expand  │",
		"  Ctrl+c:cancel  │  Esc:scrollback",
	}, "\n")

	wrappedRulePrompt := strings.Join([]string{
		"  ┃",
		"  ┃  ›  Write timestamped handoff and progress note",
		"  ┃  │ set -euo pipefail",
		"  ┃  … Ctrl+F to expand",
		"  ┃  A permission rule asks before this action.",
		"  ┃",
		"  ┃  2 (●) Yes, proceed",
		"  ┃  3 (○) No, reject (type to add feedback)",
		"  ┃    (○) Yes, and don't ask again for anything (always-approve mode)",
		"  ┃",
		"",
		"  2/3:select  │  Tab:next option  │  Ctrl+f:expand  │",
		"  Ctrl+c:cancel  │  Esc:scrollback",
	}, "\n")

	sparseAutoReview5 := strings.Join([]string{
		"  ┃  ›  Remove the temporary pickup report",
		"  ┃  │ rm -f /tmp/pickup-report.txt",
		"  ┃  e edit pattern",
		"  ┃",
		"  ┃  Auto-review blocked this action: Deleting the temp report was not requested by the user.  Ctrl+F to expand",
		"  ┃",
		"  ┃  1 (○) Always allow: rm -f /tmp/pickup-report.txt",
		"  ┃  3 (●) Yes, proceed",
		"  ┃  4 (○) No, reject (type to add feedback)",
		"  ┃  5 (○) Never allow: rm -f",
		"  ┃    (○) Yes, and don't ask again for anything (always-approve mode)",
		"  ┃",
		"",
		"  1/5:select  │  Tab:next option  │  e:edit pattern  │  Ctrl+f:expand  │  Ctrl+c:cancel  │  Esc:scrollback",
	}, "\n")

	for name, tc := range map[string]struct {
		raw      string
		wantOpts []string
		wantCmd  string
	}{
		"blocked-3-options":          {blocked3, []string{"2", "3"}, "gh pr comment 123"},
		"cant-approve-4-options":     {cantApprove4, []string{"2", "3", "4"}, "git push -u origin feat/synthetic"},
		"wrapped-80x24-5-options":    {wrapped80x24Menu5, []string{"1", "2", "3", "4", "5"}, "gh pr comment 456"},
		"wrapped-permission-rule-3":  {wrappedRulePrompt, []string{"2", "3"}, "Write timestamped handoff"},
		"sparse-auto-review-1-3-4-5": {sparseAutoReview5, []string{"1", "3", "4", "5"}, "rm -f /tmp/pickup-report.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			c := readCodexScreen(tc.raw)
			dlg := grokDialog(c)
			if dlg.dialog.Digest == "" {
				t.Fatalf("grokDialog missed %s", name)
			}
			if strings.Join(dlg.dialog.Options, ",") != strings.Join(tc.wantOpts, ",") {
				t.Fatalf("options = %v, want %v", dlg.dialog.Options, tc.wantOpts)
			}
			if got := grokNotReady(CycleTarget{}, c); got != "native_dialog" {
				t.Fatalf("grokNotReady = %q, want native_dialog", got)
			}
			obs := classifyGrokPane(tc.raw)
			if obs.permissionPrompt == "" || !strings.Contains(obs.permissionPrompt, tc.wantCmd) {
				t.Fatalf("classifyGrokPane permissionPrompt = %q, want command %q", obs.permissionPrompt, tc.wantCmd)
			}
			if obs.limitDialog != "" || obs.unsentInput != "" {
				t.Fatalf("unexpected secondary observation: %+v", obs)
			}
		})
	}

	// Non-increasing or duplicate numbered options must still be rejected.
	for name, raw := range map[string]string{
		"non-increasing": strings.Join([]string{
			"  ┃  ›  Run command",
			"  ┃  1 (○) First",
			"  ┃  4 (●) Fourth",
			"  ┃  3 (○) Third",
			"  ┃  5 (○) Fifth",
			"",
			"  1/5:select  │  Ctrl+c:cancel",
		}, "\n"),
		"duplicate-number": strings.Join([]string{
			"  ┃  ›  Run command",
			"  ┃  1 (○) First",
			"  ┃  3 (●) Third",
			"  ┃  3 (○) Duplicate",
			"  ┃  5 (○) Fifth",
			"",
			"  1/5:select  │  Ctrl+c:cancel",
		}, "\n"),
		"out-of-bounds": strings.Join([]string{
			"  ┃  ›  Run command",
			"  ┃  1 (○) First",
			"  ┃  3 (●) Third",
			"  ┃  6 (○) OutOfBounds",
			"",
			"  1/5:select  │  Ctrl+c:cancel",
		}, "\n"),
	} {
		t.Run("reject-"+name, func(t *testing.T) {
			if dlg := grokDialog(readCodexScreen(raw)); dlg.dialog.Digest != "" {
				t.Fatalf("expected %s dialog to be rejected, got: %+v", name, dlg.dialog)
			}
		})
	}
}

func TestClaudeSkippedTickDoesNotClearVisibleDialogAlert(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "claude")
	ctx := context.Background()

	prompt := "Do you want to proceed?\n❯ 1. Yes\n  2. No\nEsc to cancel\n"
	f.setScreen("%2", prompt)
	// Simulate stale activity=busy reported just before the permission dialog opened.
	if err := f.s.Observe(ctx, Observation{
		Caller:   f.member,
		Activity: &ObservedValue{Source: "claude_registry", At: f.now.UnixMilli(), State: "busy"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertPermission, "permission prompt", "ev-1"); err != nil {
		t.Fatal(err)
	}
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("expected 1 initial hook alert, got %d", got)
	}

	// Skipped tick (5s later, well inside 60s fallback window) with stale busy must NOT clear the alert.
	f.now = f.now.Add(paneWatchInterval)
	f.s.paneWatchStep(ctx)

	// Next fallback capture (60s later) seeing the same unanswered prompt must NOT send a duplicate alert.
	f.now = f.now.Add(60 * time.Second)
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("expected 1 deduplicated alert across skipped tick and fallback capture, got %d", got)
	}
}

func TestClassifyGrokPaneUnsentAndBusy(t *testing.T) {
	parallelTest(t)
	box := "  ╭──────────────────────────────────────╮\n  │ ❯ %s │\n  ╰──────────────────────────────────────╯\n"

	unsent := classifyGrokPane(strings.Replace(box, "%s", "Koinon inbox waiting", 1) + "  Enter:send  │  Shift+Tab:mode\n")
	if unsent.busy || unsent.unsentInput != "Koinon inbox waiting" {
		t.Fatalf("boxed unsent input = %+v, want busy=false unsentInput=%q", unsent, "Koinon inbox waiting")
	}

	cancelInDraft := classifyGrokPane(strings.Replace(box, "%s", "Explain the Ctrl+c:cancel shortcut", 1) + "  Enter:send  │  Shift+Tab:mode\n")
	if cancelInDraft.busy || cancelInDraft.unsentInput != "Explain the Ctrl+c:cancel shortcut" {
		t.Fatalf("draft mentioning Ctrl+c:cancel = %+v, want busy=false unsentInput=%q", cancelInDraft, "Explain the Ctrl+c:cancel shortcut")
	}

	dimGhost := classifyGrokPane(strings.Replace(box, "%s", "\x1b[2mKoinon inbox waiting\x1b[0m", 1) + "  Tab/→:accept suggestion  │  Shift+Tab:mode\n")
	if dimGhost.busy || dimGhost.unsentInput != "" {
		t.Fatalf("dimmed ghost suggestion = %+v, want busy=false unsentInput empty", dimGhost)
	}

	spinnerBusy := classifyGrokPane("  ⠋ Working... [stop]\n" + strings.Replace(box, "%s", "    ", 1) + "  Shift+Tab:mode\n")
	if !spinnerBusy.busy || spinnerBusy.unsentInput != "" {
		t.Fatalf("spinner busy = %+v, want busy=true unsentInput empty", spinnerBusy)
	}

	footerBusy := classifyGrokPane(strings.Replace(box, "%s", "    ", 1) + "  Ctrl+c:cancel  │  Shift+Tab:mode\n")
	if !footerBusy.busy || footerBusy.unsentInput != "" {
		t.Fatalf("ctrl+c:cancel busy = %+v, want busy=true unsentInput empty", footerBusy)
	}
}
