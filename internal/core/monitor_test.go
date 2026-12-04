package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMonitorTeamSubscriptionLifecycle(t *testing.T) {
	f := newPaneWatchFixture(t, "codex")
	// Clear test override so real MonitorManage team subscriptions drive delivery.
	f.s.paneWatch.recipientFn = nil
	ctx := context.Background()

	prompt := "Would you like to run the following command?\n$ git status\n› 1. Yes, proceed (y)\n  2. No, cancel (n)\n\nPress enter to confirm or esc to cancel\n"
	f.setScreen("%2", prompt)

	// Without subscription, daemon emits nothing.
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 0 {
		t.Fatalf("unsubscribed daemon emitted alerts: %+v", f.coordAlerts(t))
	}

	// Subscribe via MonitorManage -> list shows repo, pane fallback delivers 1 alert.
	res, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "start", Kind: "team"})
	if err != nil || len(res.TeamRepositories) != 1 {
		t.Fatalf("monitor start team: %+v %v", res, err)
	}
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("subscribed coordinator got %d alerts, want 1", got)
	}

	// Unsubscribe -> list empty, new prompt emits no alert.
	res, err = f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "stop", Kind: "team"})
	if err != nil || len(res.TeamRepositories) != 0 {
		t.Fatalf("monitor stop team: %+v %v", res, err)
	}
	f.setScreen("%2", "Would you like to run the following command?\n$ go vet ./...\n› 1. Yes, proceed (y)\n  2. No, cancel (n)\n\nPress enter to confirm or esc to cancel\n")
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("unsubscribed coordinator still received alerts: got %d", got)
	}
}

func TestClaudePermissionUsesHookNotPaneFallback(t *testing.T) {
	f := newPaneWatchFixture(t, "claude")
	f.s.paneWatch.recipientFn = nil
	ctx := context.Background()

	if _, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "start", Kind: "team"}); err != nil {
		t.Fatal(err)
	}

	// Claude pane shows a permission prompt: pane watcher must NOT emit permission_prompt
	// because Claude uses the hooks-first Notification path (#892).
	f.setScreen("%2", "Do you want to proceed?\n$ go test ./...\n❯ 1. Yes\n  2. No\n")
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 0 {
		t.Fatalf("pane watcher emitted permission_prompt for hook-capable Claude: %+v", f.coordAlerts(t))
	}

	// Hook reports the permission wait -> emits 1 alert, deduped on repeat.
	if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertPermission, "Allow Bash(go test ./...)"); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertPermission, "Allow Bash(go test ./...)"); err != nil {
		t.Fatal(err)
	}
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "["+paneAlertPermission+"]") || strings.Contains(alerts[0].Body, "Allow Bash") || !strings.Contains(alerts[0].Body, "live permission prompt") {
		t.Fatalf("hook permission alert mismatch: %+v", alerts)
	}
}

func TestPermissionAlertKeepsPromptContentOutOfInbox(t *testing.T) {
	f := newPaneWatchFixture(t, "claude")
	ctx := context.Background()
	for _, prompt := range []string{
		"curl -u fixture:placeholder https://example.invalid/",
		"PGPASSWORD=placeholder psql",
		"mysql -pplaceholder",
	} {
		if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertPermission, prompt); err != nil {
			t.Fatal(err)
		}
	}
	alerts := f.coordAlerts(t)
	if len(alerts) != 3 {
		t.Fatalf("got %d distinct alerts, want 3", len(alerts))
	}
	for _, alert := range alerts {
		if strings.Contains(alert.Body, "placeholder") || strings.Contains(alert.Body, "digest") || !strings.Contains(alert.Body, "live permission prompt") {
			t.Fatalf("unexpected alert body: %q", alert.Body)
		}
	}
}

func TestMonitorMemberIdleAndContextLimitPush(t *testing.T) {
	f := newPaneWatchFixture(t, "codex")
	f.s.paneWatch.recipientFn = nil
	ctx := context.Background()

	if _, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "start", Kind: "team"}); err != nil {
		t.Fatal(err)
	}

	// busy -> idle emits 1 member_idle push; repeated idle emits no duplicate.
	nowMS := f.now.UnixMilli()
	if err := f.s.Observe(ctx, Observation{
		Caller:   f.member,
		Activity: &ObservedValue{Source: "codex_rollout", At: nowMS, State: "busy"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Observe(ctx, Observation{
		Caller:   f.member,
		Activity: &ObservedValue{Source: "codex_rollout", At: nowMS + 1000, State: "idle"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Observe(ctx, Observation{
		Caller:   f.member,
		Activity: &ObservedValue{Source: "codex_rollout", At: nowMS + 2000, State: "idle"},
	}); err != nil {
		t.Fatal(err)
	}
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "["+paneAlertMemberIdle+"]") {
		t.Fatalf("expected 1 member_idle alert, got: %+v", alerts)
	}

	// Context threshold crossing (default 75%) emits 1 context_limit push per epoch.
	used, limit := int64(800_000), int64(1_000_000)
	if err := f.s.Observe(ctx, Observation{
		Caller:  f.member,
		Context: &ObservedValue{Source: "codex_rollout", At: nowMS + 3000, UsedTokens: &used, LimitTokens: &limit, Epoch: "ep-1"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Observe(ctx, Observation{
		Caller:  f.member,
		Context: &ObservedValue{Source: "codex_rollout", At: nowMS + 4000, UsedTokens: &used, LimitTokens: &limit, Epoch: "ep-1"},
	}); err != nil {
		t.Fatal(err)
	}
	alerts = f.coordAlerts(t)
	if len(alerts) != 2 || !strings.Contains(alerts[1].Body, "["+paneAlertContextLimit+"]") {
		t.Fatalf("expected 1 deduplicated context_limit alert, got: %+v", alerts)
	}
}

func TestMonitorGitHubPRAndChecksPush(t *testing.T) {
	f := newPaneWatchFixture(t, "codex")
	ctx := context.Background()

	var snap prSnapshot
	f.s.monitor.fetchPR = func(_ context.Context, _ string, _ int) (prSnapshot, error) {
		return snap, nil
	}

	res, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 892})
	if err != nil || len(res.PRs) != 1 || res.PRs[0].PR != 892 {
		t.Fatalf("start pr monitor: %+v %v", res, err)
	}

	// Baseline poll records initial state without waking.
	snap = prSnapshot{State: "open", HeadSHA: "aaa", Mergeable: "clean", ChecksSummary: "test=in_progress", ChecksDigest: "d1"}
	f.s.githubMonitorStep(ctx)
	if got := len(f.coordAlerts(t)); got != 0 {
		t.Fatalf("baseline PR poll woke unexpectedly: %+v", f.coordAlerts(t))
	}

	// Unchanged poll emits 0 wakes.
	f.now = f.now.Add(githubMonitorInterval)
	f.s.githubMonitorStep(ctx)
	if got := len(f.coordAlerts(t)); got != 0 {
		t.Fatalf("unchanged PR poll woke unexpectedly: %+v", f.coordAlerts(t))
	}

	// Checks pass -> emits 1 pr_checks alert.
	snap.ChecksSummary, snap.ChecksDigest = "test=success", "d2"
	f.now = f.now.Add(githubMonitorInterval)
	f.s.githubMonitorStep(ctx)
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "["+paneAlertPRChecks+"]") || !strings.Contains(alerts[0].Body, "test=success") {
		t.Fatalf("expected 1 pr_checks alert, got: %+v", alerts)
	}

	// PR merges -> emits 1 pr_state alert and auto-stops subscription.
	snap.State, snap.Merged = "closed", true
	f.now = f.now.Add(githubMonitorInterval)
	f.s.githubMonitorStep(ctx)
	alerts = f.coordAlerts(t)
	if len(alerts) != 2 || !strings.Contains(alerts[1].Body, "["+paneAlertPRState+"]") || !strings.Contains(alerts[1].Body, "merged=true") {
		t.Fatalf("expected 1 pr_state alert, got: %+v", alerts)
	}
	listed, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "list"})
	if err != nil || len(listed.PRs) != 0 {
		t.Fatalf("terminal PR subscription was not auto-stopped: %+v %v", listed, err)
	}
}

func TestMonitorHookAfterClaudeClearUsesVerifiedHost(t *testing.T) {
	f := newPaneWatchFixture(t, "claude")
	if _, err := f.s.db.Exec(`UPDATE sessions SET host_pid=4000,host_start=66 WHERE family=? AND id=?`, f.member.Family, f.member.ID); err != nil {
		t.Fatal(err)
	}
	f.s.processParent = parentIn(map[int]int{999: 4000})
	f.s.processStart = func(pid int) (int64, error) {
		if pid == 4000 {
			return 66, nil
		}
		return 50, nil
	}
	mux := http.NewServeMux()
	(&Daemon{store: f.s}).messageRoutes(mux)
	post := func(reporter string) int {
		t.Helper()
		body := `{"family":"claude","session_id":"new-after-clear","kind":"permission_prompt","excerpt":"synthetic prompt"` + reporter + "}"
		req := httptest.NewRequest(http.MethodPost, "/v1/monitor/event", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, req)
		return response.Code
	}
	if status := post(""); status != http.StatusNotFound {
		t.Fatalf("no native host proof: got %d, want 404", status)
	}
	if status := post(`,"claude_reporter":{"pid":999,"start":49}`); status == http.StatusOK {
		t.Fatal("stale native host proof accepted")
	}
	if status := post(`,"claude_reporter":{"pid":999,"start":50}`); status != http.StatusOK {
		t.Fatalf("valid native host proof: got %d, want 200", status)
	}
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "%2") || strings.Contains(alerts[0].Body, "synthetic prompt") {
		t.Fatalf("unexpected alerts: %+v", alerts)
	}
	var sessions int
	if err := f.s.db.QueryRow(`SELECT count(*) FROM sessions WHERE family='claude' AND id='new-after-clear'`).Scan(&sessions); err != nil || sessions != 0 {
		t.Fatalf("notification changed registration: sessions=%d, %v", sessions, err)
	}
}
