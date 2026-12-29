package core

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/platform"
	"modernc.org/sqlite"
)

func TestMonitorTeamSubscriptionLifecycle(t *testing.T) {
	parallelTest(t)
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
	memberName := sessionPeer(t, f.s, f.member)
	res, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "start", Kind: "team", Members: []string{memberName}})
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

func TestClaudePermissionHookAndPaneFallbackCoalesce(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "claude")
	ctx := context.Background()
	hook := func() {
		t.Helper()
		if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertPermission, "Allow Bash", ""); err != nil {
			t.Fatal(err)
		}
	}
	prompt := "Do you want to proceed?\n$ git status for PRIVATE-CAPACITY rate limit\n❯ 1. Yes\n  2. No\n"
	hook()
	hook()
	f.setScreen("%2", prompt)
	f.s.paneWatchStep(ctx)
	hook()
	if alerts := f.coordAlerts(t); len(alerts) != 1 || !strings.Contains(alerts[0].Body, "[permission_prompt]") || strings.Contains(alerts[0].Body, "PRIVATE-CAPACITY") {
		t.Fatalf("hook and pane did not coalesce privately: %+v", alerts)
	}

	f.setScreen("%2", "")
	f.now = f.now.Add(claudePaneFallbackInterval)
	f.s.paneWatchStep(ctx)
	f.setScreen("%2", prompt)
	f.now = f.now.Add(claudePaneFallbackInterval)
	f.s.paneWatchStep(ctx)
	if alerts := f.coordAlerts(t); len(alerts) != 2 {
		t.Fatalf("repeated prompt without hook did not alert: %+v", alerts)
	}
	hook()
	f.setScreen("%2", "")
	f.now = f.now.Add(claudePaneFallbackInterval)
	f.s.paneWatchStep(ctx)
	hook()
	if alerts := f.coordAlerts(t); len(alerts) != 3 {
		t.Fatalf("repeated identical hook after prompt clears did not alert: %+v", alerts)
	}
}

func TestClaudeHookOnlyAlertForcesNextTickCapture(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "claude")
	ctx := context.Background()
	// T=0: initial fallback capture succeeds on an idle pane.
	f.setScreen("%2", "────────\n❯ \x1b[2mTry something\x1b[0m\n────────\n")
	f.s.paneWatchStep(ctx)

	// T=20: permission hook fires before the dialog has rendered on screen (hookOnly=true).
	f.now = f.now.Add(20 * time.Second)
	if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertPermission, "Allow Bash", ""); err != nil {
		t.Fatal(err)
	}
	if alerts := f.coordAlerts(t); len(alerts) != 1 {
		t.Fatalf("expected 1 hook alert, got %d", len(alerts))
	}

	// T=25: dialog is now visible; next 5s tick must capture (not wait until T=60) and tie it to the hook alert.
	f.now = f.now.Add(paneWatchInterval)
	f.setScreen("%2", "Do you want to proceed?\n$ git status\n❯ 1. Yes\n  2. No\n")
	f.s.paneWatchStep(ctx)

	// T=60: fallback tick sees the same dialog and must NOT send a duplicate alert.
	f.now = f.now.Add(35 * time.Second)
	f.s.paneWatchStep(ctx)
	if alerts := f.coordAlerts(t); len(alerts) != 1 {
		t.Fatalf("hook-only alert duplicated on fallback tick: got %d alerts", len(alerts))
	}
}

func TestClaudePermissionEventsDistinguishIdenticalPanePrompts(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "claude")
	ctx := context.Background()
	f.setScreen("%2", "Do you want to proceed?\n$ git status\n❯ 1. Yes\n  2. No\n")
	f.s.paneWatchStep(ctx)
	for _, event := range []string{"first-event", "first-event", "second-event", "second-event"} {
		if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertPermission, paneAlertPermission, event); err != nil {
			t.Fatal(err)
		}
		f.s.paneWatchStep(ctx)
	}
	if alerts := f.coordAlerts(t); len(alerts) != 2 {
		t.Fatalf("expected two notifications for identical consecutive prompts: %+v", alerts)
	}
}

func TestPermissionAlertKeepsPromptContentOutOfInbox(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "claude")
	ctx := context.Background()
	for _, prompt := range []string{
		"curl -u fixture:placeholder https://example.invalid/",
		"PGPASSWORD=placeholder psql",
		"mysql -pplaceholder",
	} {
		if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertPermission, prompt, ""); err != nil {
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
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	f.s.paneWatch.recipientFn = nil
	ctx := context.Background()

	memberName := sessionPeer(t, f.s, f.member)
	if _, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "start", Kind: "team", Members: []string{memberName}}); err != nil {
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

func TestClaudePermissionHookWithoutTmuxPane(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "claude")
	ctx := context.Background()
	// Clear the member's tmux socket and pane to simulate an IDE or plain-terminal Claude session.
	if _, err := f.s.db.ExecContext(ctx, `UPDATE sessions SET tmux_socket='', tmux_pane='' WHERE family=? AND id=?`, f.member.Family, f.member.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertPermission, "Allow Bash", "evt-nopane"); err != nil {
		t.Fatalf("ReportHookPaneAlert without tmux pane: %v", err)
	}
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "Team alert") || !strings.Contains(alerts[0].Body, "["+paneAlertPermission+"]") {
		t.Fatalf("expected Team alert permission_prompt for pane-less Claude member, got: %+v", alerts)
	}
}

func TestMonitorIgnoresRejectedOutOfOrderObservations(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	f.s.paneWatch.recipientFn = nil
	ctx := context.Background()

	if _, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "start", Kind: "team", Members: []string{sessionPeer(t, f.s, f.member)}}); err != nil {
		t.Fatal(err)
	}
	nowMS := f.now.UnixMilli()
	// Accepted busy at T, followed by rejected older idle at T-1000: must not emit member_idle.
	if err := f.s.Observe(ctx, Observation{
		Caller:   f.member,
		Activity: &ObservedValue{Source: "codex_rollout", At: nowMS, State: "busy"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Observe(ctx, Observation{
		Caller:   f.member,
		Activity: &ObservedValue{Source: "codex_rollout", At: nowMS - 1000, State: "idle"},
	}); err != nil {
		t.Fatal(err)
	}
	// Accepted low context at T, followed by rejected older high context at T-1000: must not emit context_limit.
	lowUsed, highUsed, limit := int64(200_000), int64(900_000), int64(1_000_000)
	if err := f.s.Observe(ctx, Observation{
		Caller:  f.member,
		Context: &ObservedValue{Source: "codex_rollout", At: nowMS, UsedTokens: &lowUsed, LimitTokens: &limit, Epoch: "ep-1"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Observe(ctx, Observation{
		Caller:  f.member,
		Context: &ObservedValue{Source: "codex_rollout", At: nowMS - 1000, UsedTokens: &highUsed, LimitTokens: &limit, Epoch: "ep-1"},
	}); err != nil {
		t.Fatal(err)
	}
	if alerts := f.coordAlerts(t); len(alerts) != 0 {
		t.Fatalf("out-of-order rejected observations emitted false alerts: %+v", alerts)
	}
}

func TestMonitorGitHubPRAndChecksPush(t *testing.T) {
	parallelTest(t)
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
	snap = prSnapshot{State: "open", HeadSHA: "aaa", ChecksSummary: "in_progress=1", ChecksDigest: "d1"}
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
	snap.ChecksSummary, snap.ChecksDigest = "success=1", "d2"
	f.now = f.now.Add(githubMonitorInterval)
	f.s.githubMonitorStep(ctx)
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "["+paneAlertPRChecks+"]") || !strings.Contains(alerts[0].Body, "success=1") || !strings.HasPrefix(alerts[0].Body, "PR update [pr_checks] for rwcii/koinon#892:") {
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
	parallelTest(t)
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

func TestMonitorPRLimitsAndPathValidation(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	ctx := context.Background()
	request := MonitorRequest{Caller: f.coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 1}
	for _, repo := range []string{"../koinon", "rwcii/..", "rwcii/.", "rwcii/koinon/other"} {
		bad := request
		bad.Repo = repo
		if _, err := f.s.MonitorManage(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid repo %q: %v", repo, err)
		}
	}
	for pr := 1; pr <= maxPRSubscriptions; pr++ {
		request.PR = pr
		if _, err := f.s.MonitorManage(ctx, request); err != nil {
			t.Fatal(err)
		}
	}
	request.Repo = "RWCII/KOINON"
	if result, err := f.s.MonitorManage(ctx, request); err != nil || len(result.PRs) != maxPRSubscriptions {
		t.Fatalf("idempotent start at limit: %+v %v", result, err)
	}
	// A second subscriber watching an already-watched (repo, PR) shares its slot.
	request.Caller = f.other
	if result, err := f.s.MonitorManage(ctx, request); err != nil || len(result.PRs) != 1 {
		t.Fatalf("shared (repo, PR) start at limit: %+v %v", result, err)
	}
	// An 11th distinct (repo, PR) is still refused.
	request.PR++
	var refusal Refusal
	if _, err := f.s.MonitorManage(ctx, request); !errors.As(err, &refusal) || refusal.Code != "pr_monitor_limit" {
		t.Fatalf("second session bypassed distinct PR cap: %v", err)
	}
}

func TestMonitorPRSharedTargetFetchesOncePerTickAndFansOut(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	ctx := context.Background()
	for _, caller := range []Key{f.coord, f.other} {
		if _, err := f.s.MonitorManage(ctx, MonitorRequest{
			Caller: caller, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 42,
		}); err != nil {
			t.Fatalf("start PR monitor for %v: %v", caller, err)
		}
	}
	fetches := 0
	snap := prSnapshot{State: "open", HeadSHA: strings.Repeat("a", 40), ChecksDigest: "d1", ChecksSummary: "in_progress=1"}
	var fetchErr error
	f.s.monitor.fetchPR = func(_ context.Context, repo string, pr int) (prSnapshot, error) {
		fetches++
		if fetchErr != nil {
			return prSnapshot{}, fetchErr
		}
		return snap, nil
	}

	// Tick 1 (baseline): 2 subscribers share 1 fetch.
	f.s.githubMonitorStep(ctx)
	if fetches != 1 {
		t.Fatalf("baseline tick fetches = %d, want 1", fetches)
	}

	// Tick 2 (error): memoized per target so 2 subscribers still trigger only 1 fetch.
	fetchErr = errors.New("synthetic gh failure")
	f.s.githubMonitorStep(ctx)
	if fetches != 2 {
		t.Fatalf("error tick fetches = %d, want 2", fetches)
	}

	// Tick 3 (change): 1 fetch fans out to both subscribers.
	fetchErr = nil
	snap.ChecksDigest = "d2"
	snap.ChecksSummary = "success=1"
	f.s.githubMonitorStep(ctx)
	if fetches != 3 {
		t.Fatalf("change tick fetches = %d, want 3", fetches)
	}
	for _, recipient := range []Key{f.coord, f.other} {
		box, err := f.s.ReadInbox(ctx, recipient, 0, 10)
		if err != nil {
			t.Fatalf("inbox %v: %v", recipient, err)
		}
		found := false
		for _, msg := range box.Messages {
			if msg.SystemKind == "pane_alert" && strings.Contains(msg.Body, "pr_checks") && strings.Contains(msg.Body, "success=1") {
				found = true
			}
		}
		if !found {
			t.Fatalf("subscriber %v did not receive shared PR fan-out alert: %+v", recipient, box.Messages)
		}
	}
}

func TestMonitorReadGitHubCheckPagesUsesFixedText(t *testing.T) {
	parallelTest(t)
	sha := strings.Repeat("a", 40)
	head := sha
	mergeable := "unknown"
	conclusion := "success"
	calls := 0
	gh := func(args ...string) ([]byte, error) {
		calls++
		if slices.Equal(args, []string{"api", "repos/rwcii/koinon/pulls/1"}) {
			return []byte(fmt.Sprintf(`{"state":"open","head":{"sha":%q},"mergeable_state":%q}`, head, mergeable)), nil
		}
		if !slices.Equal(args, []string{"api", "--paginate", "repos/rwcii/koinon/commits/" + sha + "/check-runs?per_page=100"}) {
			t.Fatalf("unexpected GitHub arguments: %v", args)
		}
		return []byte(fmt.Sprintf(`{"check_runs":[{"id":1,"name":%q,"status":"in_progress"}]}
{"check_runs":[{"id":2,"conclusion":%q}]}`, "PRIVATE-NAME\nmisleading text", conclusion)), nil
	}
	first, err := readGitHubPR("rwcii/koinon", 1, gh)
	if err != nil || first.ChecksSummary != "in_progress=1, success=1" {
		t.Fatalf("bad check summary: %+v %v", first, err)
	}
	mergeable = "clean"
	second, err := readGitHubPR("rwcii/koinon", 1, gh)
	if err != nil || first != second {
		t.Fatalf("lazy mergeability changed monitor state: %+v %v", second, err)
	}
	conclusion = "failure"
	third, err := readGitHubPR("rwcii/koinon", 1, gh)
	if err != nil || third.ChecksDigest == second.ChecksDigest || third.ChecksSummary != "failure=1, in_progress=1" {
		t.Fatalf("missed a check change on another page: %+v %v", third, err)
	}
	head = "../invalid"
	calls = 0
	if _, err := readGitHubPR("rwcii/koinon", 1, gh); !errors.Is(err, ErrInvalid) || calls != 1 {
		t.Fatalf("invalid head reached check requests: calls=%d err=%v", calls, err)
	}
}

func TestMonitorRetriesFailedAlerts(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "claude")
	ctx := context.Background()
	var snap prSnapshot
	f.s.monitor.fetchPR = func(context.Context, string, int) (prSnapshot, error) {
		return snap, nil
	}
	if _, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 1}); err != nil {
		t.Fatal(err)
	}
	observeActivity := func(state string) {
		t.Helper()
		f.now = f.now.Add(time.Second)
		if err := f.s.Observe(ctx, Observation{Caller: f.member, Activity: &ObservedValue{
			Source: "claude_registry", At: f.now.UnixMilli(), State: state,
		}}); err != nil {
			t.Fatal(err)
		}
	}
	observeActivity("busy")
	snap = prSnapshot{State: "open"}
	f.s.githubMonitorStep(ctx)
	if _, err := f.s.db.Exec(`CREATE TRIGGER fail_alert BEFORE INSERT ON messages
		WHEN NEW.system_kind = 'pane_alert' BEGIN SELECT RAISE(ABORT, 'synthetic insert error'); END`); err != nil {
		t.Fatal(err)
	}
	observeActivity("idle")
	snap = prSnapshot{State: "closed", Merged: true}
	f.s.githubMonitorStep(ctx)
	if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertPermission, "Ask before running", ""); err == nil {
		t.Fatal("expected synthetic insert failure")
	}
	if _, err := f.s.db.Exec(`DROP TRIGGER fail_alert`); err != nil {
		t.Fatal(err)
	}
	f.s.githubMonitorStep(ctx)
	if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertPermission, "Ask before running", ""); err != nil {
		t.Fatal(err)
	}
	observeActivity("idle")
	alerts := f.coordAlerts(t)
	if len(alerts) != 3 || !strings.Contains(alerts[0].Body, "[pr_state]") || !strings.Contains(alerts[1].Body, "[permission_prompt]") || !strings.Contains(alerts[2].Body, "[member_idle]") {
		t.Fatalf("failed to retry all alerts: %+v", alerts)
	}
}

func TestMonitorContextLimitUsesModelThreshold(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "claude")
	ctx := context.Background()
	const model = "claude-fixture"
	if _, err := f.s.SetContextModelThreshold(ctx, model, 40); err != nil {
		t.Fatal(err)
	}
	at := f.now.UnixMilli()
	used, limit := int64(45), int64(100)
	if err := f.s.Observe(ctx, Observation{
		Caller:  f.member,
		Model:   &ObservedValue{Source: "claude_statusline", At: at, ID: model},
		Context: &ObservedValue{Source: "claude_statusline", At: at, UsedTokens: &used, LimitTokens: &limit, Epoch: "fixture"},
	}); err != nil {
		t.Fatal(err)
	}
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "threshold 40%") {
		t.Fatalf("model threshold did not trigger alert: %+v", alerts)
	}
}

func TestMonitorTeamMultipleCoordinators(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "claude")
	f.s.paneWatch.recipientFn = nil
	ctx := context.Background()
	memberName := sessionPeer(t, f.s, f.member)
	l1, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "start", Kind: "team", Members: []string{memberName}})
	if err != nil || len(l1.TeamRepositories) != 1 {
		t.Fatalf("coord1 start team = %+v, err = %v", l1, err)
	}
	repo := l1.TeamRepositories[0]
	coord2 := Key{Family: "codex", ID: "coord-two"}
	if _, err := f.s.Register(ctx, Registration{
		Family:     coord2.Family,
		ID:         coord2.ID,
		Repository: repo,
		Directory:  repo,
		TTLSeconds: 3600,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: coord2, Action: "start", Kind: "team", Members: []string{memberName}}); err != nil {
		t.Fatal(err)
	}
	// Both coordinators stay subscribed without overwriting each other.
	l1, err = f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "list"})
	if err != nil || len(l1.TeamRepositories) != 1 || l1.TeamRepositories[0] != repo {
		t.Fatalf("coord1 team subs = %+v, err = %v", l1, err)
	}
	l2, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: coord2, Action: "list"})
	if err != nil || len(l2.TeamRepositories) != 1 || l2.TeamRepositories[0] != repo {
		t.Fatalf("coord2 team subs = %+v, err = %v", l2, err)
	}
	// A hook alert reaches both coordinators.
	if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertPermission, "Allow command?", "ev-multi-1"); err != nil {
		t.Fatal(err)
	}
	a1 := f.coordAlerts(t)
	ib2, err := f.s.ReadInbox(ctx, coord2, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(a1) != 1 || len(ib2.Messages) != 1 ||
		!strings.Contains(a1[0].Body, "[permission_prompt]") ||
		!strings.Contains(ib2.Messages[0].Body, "[permission_prompt]") {
		t.Fatalf("expected both coordinators to get permission_prompt: coord1=%+v coord2=%+v", a1, ib2.Messages)
	}
	// Stopping coord1 leaves coord2 subscribed and receiving alerts.
	if _, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "stop", Kind: "team"}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReportHookPaneAlert(ctx, f.member, paneAlertPermission, "Allow second?", "ev-multi-2"); err != nil {
		t.Fatal(err)
	}
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("stopped coord1 still got alert: %d", got)
	}
	ib2, err = f.s.ReadInbox(ctx, coord2, 0, 50)
	if err != nil || len(ib2.Messages) != 2 {
		t.Fatalf("coord2 missed alert after coord1 stopped: %+v %v", ib2.Messages, err)
	}
}

func TestMonitorContextLimitUsesPercentExclusively(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "claude")
	ctx := context.Background()
	if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "claude", ContextObserve, 40); err != nil {
		t.Fatal(err)
	}
	pctBelow := 39.6
	used, limit := int64(410000), int64(1000000)
	avail := true
	if err := f.s.Observe(ctx, Observation{
		Caller: f.member,
		Context: &ObservedValue{
			Source:         "claude_statusline",
			At:             f.now.UnixMilli(),
			UsedPercent:    &pctBelow,
			UsedTokens:     &used,
			LimitTokens:    &limit,
			UsageAvailable: &avail,
			Epoch:          "epoch-1",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if alerts := f.coordAlerts(t); len(alerts) != 0 {
		t.Fatalf("used_percent 39.6 < 40 must not fire context_limit despite 41%% tokens: %+v", alerts)
	}

	pctAt := 40.0
	if err := f.s.Observe(ctx, Observation{
		Caller: f.member,
		Context: &ObservedValue{
			Source:         "claude_statusline",
			At:             f.now.Add(time.Second).UnixMilli(),
			UsedPercent:    &pctAt,
			UsedTokens:     &used,
			LimitTokens:    &limit,
			UsageAvailable: &avail,
			Epoch:          "epoch-1",
		},
	}); err != nil {
		t.Fatal(err)
	}
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "["+paneAlertContextLimit+"]") || !strings.Contains(alerts[0].Body, "40.0%") {
		t.Fatalf("expected 1 context_limit alert at 40.0%%, got: %+v", alerts)
	}
}

func TestMonitorSubscriptionsSurviveDaemonRestart(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init %s: %v: %s", repo, err, out)
	}

	stopDaemon := func(d *Daemon) {
		t.Helper()
		if err := d.Close(); err != nil {
			t.Fatalf("close daemon: %v", err)
		}
		// A canceled transaction can still be rolling back after DB.Close returns.
		waitFor(t, "closing SQLite connections before reopening the store", func() bool {
			return d.store.db.Stats().OpenConnections == 0
		})
	}

	// Part 1: Verify Daemon Start restores persisted active team subscriptions across restart
	// and prunes retired sessions.
	seedState(t, root)
	d1, err := Start(Config{StateDir: root, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatalf("start d1: %v", err)
	}
	activeCoord := Key{Family: "claude", ID: "coord-active"}
	retiredCoord := Key{Family: "codex", ID: "coord-retired"}
	member := Key{Family: "claude", ID: "member-1"}
	var activeRepo string
	for i, k := range []Key{activeCoord, retiredCoord, member} {
		reg := Registration{
			Family: k.Family, ID: k.ID, Repository: repo, Directory: repo, TTLSeconds: 3600,
		}
		if k.Family == "claude" {
			reg.WakeTarget = json.RawMessage(fmt.Sprintf(`{"claude_pid":%d}`, 100+i))
		}
		sess, err := d1.store.Register(ctx, reg)
		if err != nil {
			d1.Close()
			t.Fatalf("register %v: %v", k, err)
		}
		if k == activeCoord {
			activeRepo = sess.Repository
		}
	}
	memberName := sessionPeer(t, d1.store, member)
	for _, k := range []Key{activeCoord, retiredCoord} {
		if _, err := d1.store.MonitorManage(ctx, MonitorRequest{Caller: k, Action: "start", Kind: "team", Members: []string{memberName}}); err != nil {
			d1.Close()
			t.Fatalf("start team monitor %v: %v", k, err)
		}
	}
	if _, err := d1.store.db.ExecContext(ctx, `UPDATE sessions SET retired_at=? WHERE family=? AND id=?`,
		d1.store.now().UnixMilli(), retiredCoord.Family, retiredCoord.ID); err != nil {
		d1.Close()
		t.Fatalf("retire coord: %v", err)
	}
	stopDaemon(d1)

	d2, err := Start(Config{StateDir: root, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatalf("start d2: %v", err)
	}
	defer d2.Close()

	gotActive, err := d2.store.MonitorManage(ctx, MonitorRequest{Caller: activeCoord, Action: "list"})
	if err != nil || len(gotActive.TeamRepositories) != 1 || gotActive.TeamRepositories[0] != activeRepo {
		t.Fatalf("active team monitor not restored on Start: %+v %v", gotActive, err)
	}
	gotRetired := d2.store.monitorListFor(retiredCoord)
	if len(gotRetired.TeamRepositories) != 0 {
		t.Fatalf("retired team monitor should have been pruned on Start: %+v", gotRetired)
	}
	if err := d2.store.ReportHookPaneAlert(ctx, member, paneAlertPermission, "Allow command?", "ev-post-restart"); err != nil {
		t.Fatalf("post-restart hook alert: %v", err)
	}
	box, err := d2.store.ReadInbox(ctx, activeCoord, 0, 10)
	if err != nil || len(box.Messages) != 1 || !strings.Contains(box.Messages[0].Body, "["+paneAlertPermission+"]") {
		t.Fatalf("restored team monitor did not deliver alert: %+v %v", box.Messages, err)
	}

	// Stopping a subscription persists the removal so a subsequent restore does not resurrect it.
	if _, err := d2.store.MonitorManage(ctx, MonitorRequest{Caller: activeCoord, Action: "stop", Kind: "team"}); err != nil {
		t.Fatalf("stop team monitor: %v", err)
	}
	stopDaemon(d2)

	// Part 2: Verify PR subscriptions persist and restore cleanly without invoking live gh.
	s1, err := openStore(root)
	if err != nil {
		t.Fatalf("open s1: %v", err)
	}
	if err := s1.restoreMonitorSubscriptions(ctx); err != nil {
		s1.Close()
		t.Fatalf("restore s1: %v", err)
	}
	if listed := s1.monitorListFor(activeCoord); len(listed.TeamRepositories) != 0 {
		s1.Close()
		t.Fatalf("stopped team monitor resurrected on restore: %+v", listed)
	}
	if _, err := s1.MonitorManage(ctx, MonitorRequest{Caller: activeCoord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 941}); err != nil {
		s1.Close()
		t.Fatalf("start pr monitor: %v", err)
	}
	s1.Close()

	s2, err := openStore(root)
	if err != nil {
		t.Fatalf("open s2: %v", err)
	}
	defer s2.Close()
	if err := s2.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatalf("restore s2: %v", err)
	}
	listed, err := s2.MonitorManage(ctx, MonitorRequest{Caller: activeCoord, Action: "list"})
	if err != nil || len(listed.PRs) != 1 || listed.PRs[0].Repo != "rwcii/koinon" || listed.PRs[0].PR != 941 {
		t.Fatalf("PR monitor not restored: %+v %v", listed, err)
	}
	s2.monitor.fetchPR = func(context.Context, string, int) (prSnapshot, error) {
		return prSnapshot{State: "closed", Merged: true, HeadSHA: strings.Repeat("b", 40)}, nil
	}
	s2.githubMonitorStep(ctx)
	box, err = s2.ReadInbox(ctx, activeCoord, 0, 20)
	if err != nil {
		t.Fatalf("read inbox after restored PR step: %v", err)
	}
	foundPR := false
	for _, m := range box.Messages {
		if m.SystemKind == "pane_alert" && strings.Contains(m.Body, "["+paneAlertPRState+"]") && strings.Contains(m.Body, "rwcii/koinon#941") {
			foundPR = true
		}
	}
	if !foundPR {
		t.Fatalf("restored PR monitor did not deliver terminal pr_state alert: %+v", box.Messages)
	}
	// Terminal PR auto-stop is persisted too.
	s2.Close()
	s3, err := openStore(root)
	if err != nil {
		t.Fatalf("open s3: %v", err)
	}
	defer s3.Close()
	if err := s3.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatalf("restore s3: %v", err)
	}
	if afterStop := s3.monitorListFor(activeCoord); len(afterStop.PRs) != 0 {
		t.Fatalf("auto-stopped PR monitor resurrected on restore: %+v", afterStop)
	}
}

func TestMonitorPRFetchErrorDeduplicatedAndResetsOnSuccess(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	ctx := context.Background()

	var fetchErr error
	snap := prSnapshot{State: "open", HeadSHA: strings.Repeat("a", 40), ChecksDigest: "d1", ChecksSummary: "in_progress=1"}
	f.s.monitor.fetchPR = func(context.Context, string, int) (prSnapshot, error) {
		if fetchErr != nil {
			return prSnapshot{}, fetchErr
		}
		return snap, nil
	}
	if _, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 941}); err != nil {
		t.Fatalf("start pr monitor: %v", err)
	}

	// First failure sends 1 deduplicated pr_error notice without leaking raw error text.
	fetchErr = errors.New("gh auth token missing: PRIVATE-DETAIL")
	f.s.githubMonitorStep(ctx)
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "["+paneAlertPRError+"]") ||
		!strings.Contains(alerts[0].Body, "rwcii/koinon#941") || strings.Contains(alerts[0].Body, "PRIVATE-DETAIL") {
		t.Fatalf("expected 1 private pr_error alert, got: %+v", alerts)
	}

	// Consecutive failure is deduplicated (no second alert).
	f.now = f.now.Add(githubMonitorInterval)
	f.s.githubMonitorStep(ctx)
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("consecutive PR fetch error was not deduplicated: got %d alerts", got)
	}

	// A successful fetch re-arms error notification without emitting a spurious alert.
	fetchErr = nil
	f.now = f.now.Add(githubMonitorInterval)
	f.s.githubMonitorStep(ctx)
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("baseline recovery poll emitted unexpected alert: got %d", got)
	}

	// Failure after recovery sends 1 new pr_error notice, and subsequent failure stays deduplicated.
	fetchErr = errors.New("gh unavailable again")
	f.now = f.now.Add(githubMonitorInterval)
	f.s.githubMonitorStep(ctx)
	alerts = f.coordAlerts(t)
	if len(alerts) != 2 || !strings.Contains(alerts[1].Body, "["+paneAlertPRError+"]") {
		t.Fatalf("expected second pr_error alert after recovery, got: %+v", alerts)
	}
	f.now = f.now.Add(githubMonitorInterval)
	f.s.githubMonitorStep(ctx)
	if got := len(f.coordAlerts(t)); got != 2 {
		t.Fatalf("second failure streak was not deduplicated: got %d alerts", got)
	}
}

func TestMonitorConcurrentWriteFailureDoesNotAcknowledgeStopOrStart(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	ctx := context.Background()

	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller: f.coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 101,
	}); err != nil {
		t.Fatalf("seed PR monitor: %v", err)
	}

	// Block all writes to monitor.subscriptions.v1.
	for _, stmt := range []string{
		`CREATE TRIGGER fail_mon_ins BEFORE INSERT ON settings WHEN NEW.name = 'monitor.subscriptions.v1' BEGIN SELECT RAISE(ABORT, 'synthetic write fail'); END`,
		`CREATE TRIGGER fail_mon_upd BEFORE UPDATE ON settings WHEN NEW.name = 'monitor.subscriptions.v1' BEGIN SELECT RAISE(ABORT, 'synthetic write fail'); END`,
	} {
		if _, err := f.s.db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("create trigger: %v", err)
		}
	}

	// Two concurrent stops must both fail; neither may observe a tentative deletion and report success.
	stopErrs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range stopErrs {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, stopErrs[idx] = f.s.MonitorManage(ctx, MonitorRequest{
				Caller: f.coord, Action: "stop", Kind: "pr", Repo: "rwcii/koinon", PR: 101,
			})
		}(i)
	}
	wg.Wait()
	for i, err := range stopErrs {
		if err == nil {
			t.Fatalf("concurrent stop %d succeeded despite failed DB write", i)
		}
	}
	// Subscription must still be present in memory after failed stops.
	listed, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "list"})
	if err != nil || len(listed.PRs) != 1 || listed.PRs[0].PR != 101 {
		t.Fatalf("failed stop altered in-memory PR list: %+v %v", listed, err)
	}

	// Two concurrent starts of a new PR must both fail; neither may see a tentative addition.
	startErrs := make([]error, 2)
	for i := range startErrs {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, startErrs[idx] = f.s.MonitorManage(ctx, MonitorRequest{
				Caller: f.coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 102,
			})
		}(i)
	}
	wg.Wait()
	for i, err := range startErrs {
		if err == nil {
			t.Fatalf("concurrent start %d succeeded despite failed DB write", i)
		}
	}
	listed, err = f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "list"})
	if err != nil || len(listed.PRs) != 1 || listed.PRs[0].PR != 101 {
		t.Fatalf("failed start altered in-memory PR list: %+v %v", listed, err)
	}

	// Removing triggers lets stop succeed durably.
	for _, stmt := range []string{`DROP TRIGGER fail_mon_ins`, `DROP TRIGGER fail_mon_upd`} {
		if _, err := f.s.db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("drop trigger: %v", err)
		}
	}
	listed, err = f.s.MonitorManage(ctx, MonitorRequest{
		Caller: f.coord, Action: "stop", Kind: "pr", Repo: "rwcii/koinon", PR: 101,
	})
	if err != nil || len(listed.PRs) != 0 {
		t.Fatalf("stop after trigger removal failed: %+v %v", listed, err)
	}
}

func TestStartContinuesWhenMonitorRestoreWriteFails(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	seedState(t, root)
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	d1, err := Start(Config{StateDir: root, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatalf("start d1: %v", err)
	}
	coord := Key{Family: "codex", ID: "coord-restore"}
	if _, err := d1.store.Register(ctx, Registration{
		Family: coord.Family, ID: coord.ID, Repository: repo, Directory: repo, TTLSeconds: 3600,
	}); err != nil {
		d1.Close()
		t.Fatalf("register: %v", err)
	}
	if _, err := d1.store.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team"}); err != nil {
		d1.Close()
		t.Fatalf("start team: %v", err)
	}
	if _, err := d1.store.db.ExecContext(ctx, `UPDATE sessions SET retired_at=? WHERE family=? AND id=?`,
		d1.store.now().UnixMilli(), coord.Family, coord.ID); err != nil {
		d1.Close()
		t.Fatalf("retire: %v", err)
	}
	if err := d1.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := openStore(root)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	var saved string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&saved); err != nil {
		s.db.Close()
		t.Fatalf("read subscriptions: %v", err)
	}
	if !strings.Contains(saved, coord.ID) {
		s.db.Close()
		t.Fatalf("saved subscriptions lack the retired session: %s", saved)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}

	var logged []string
	d2, err := Start(Config{
		StateDir: root,
		Listen:   []string{"127.0.0.1:0"},
		LogEvent: func(event string, fields map[string]any) {
			if event == "monitor_restore_failed" {
				logged = append(logged, fmt.Sprint(fields["error"]))
			}
		},
		monitorRestorePrepare: func(s *Store) error {
			// Temporary triggers are invisible to the schema catalog and die with this
			// connection. A stored trigger would make the next open refuse the database.
			for _, stmt := range []string{
				`CREATE TEMP TRIGGER fail_mon_ins BEFORE INSERT ON settings WHEN NEW.name = 'monitor.subscriptions.v1' BEGIN SELECT RAISE(ABORT, 'synthetic write fail'); END`,
				`CREATE TEMP TRIGGER fail_mon_upd BEFORE UPDATE ON settings WHEN NEW.name = 'monitor.subscriptions.v1' BEGIN SELECT RAISE(ABORT, 'synthetic write fail'); END`,
			} {
				if _, err := s.db.ExecContext(ctx, stmt); err != nil {
					return err
				}
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("restore write failure refused startup: %v", err)
	}
	defer d2.Close()
	if len(logged) != 1 || !strings.Contains(logged[0], "synthetic write fail") {
		t.Fatalf("restore log: %+v", logged)
	}
	if got := d2.store.monitorListFor(coord); len(got.TeamRepositories) != 0 || len(got.PRs) != 0 {
		t.Fatalf("failed prune installed subscriptions: %+v", got)
	}
	d2.store.monitor.mu.Lock()
	teamN, prN := len(d2.store.monitor.teamSubs), len(d2.store.monitor.prSubs)
	d2.store.monitor.mu.Unlock()
	if teamN != 0 || prN != 0 {
		t.Fatal("failed restore left an in-memory subscription set")
	}
	var after string
	if err := d2.store.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&after); err != nil {
		t.Fatalf("reread subscriptions: %v", err)
	}
	if after != saved {
		t.Fatalf("failed prune changed the settings row:\n got %s\nwant %s", after, saved)
	}
	if err := checkCatalog(d2.store.db, schemaVersion); err != nil {
		t.Fatalf("temporary trigger changed the catalog: %v", err)
	}
	if err := d2.Close(); err != nil {
		t.Fatal(err)
	}
	d3, err := Start(Config{StateDir: root, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatalf("next open after a temporary trigger: %v", err)
	}
	if err := d3.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFailedMonitorRestorePreservesActiveSubscriptions(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	seedState(t, root)
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	d1, err := Start(Config{StateDir: root, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatalf("start d1: %v", err)
	}
	active := Key{Family: "claude", ID: "coord-active-keep"}
	retired := Key{Family: "codex", ID: "coord-retired-drop"}
	var activeRepo string
	for i, k := range []Key{active, retired} {
		reg := Registration{
			Family: k.Family, ID: k.ID, Repository: repo, Directory: repo, TTLSeconds: 3600,
		}
		if k.Family == "claude" {
			reg.WakeTarget = json.RawMessage(fmt.Sprintf(`{"claude_pid":%d}`, 4100+i))
		}
		sess, err := d1.store.Register(ctx, reg)
		if err != nil {
			d1.Close()
			t.Fatalf("register %v: %v", k, err)
		}
		if k == active {
			activeRepo = sess.Repository
		}
		if _, err := d1.store.MonitorManage(ctx, MonitorRequest{Caller: k, Action: "start", Kind: "team"}); err != nil {
			d1.Close()
			t.Fatalf("start team %v: %v", k, err)
		}
	}
	if _, err := d1.store.db.ExecContext(ctx, `UPDATE sessions SET retired_at=? WHERE family=? AND id=?`,
		d1.store.now().UnixMilli(), retired.Family, retired.ID); err != nil {
		d1.Close()
		t.Fatalf("retire: %v", err)
	}
	if err := d1.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := openStore(root)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	var saved string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&saved); err != nil {
		s.db.Close()
		t.Fatalf("read subscriptions: %v", err)
	}
	if !strings.Contains(saved, active.ID) || !strings.Contains(saved, retired.ID) {
		s.db.Close()
		t.Fatalf("saved subscriptions: %s", saved)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}

	d2, err := Start(Config{
		StateDir: root,
		Listen:   []string{"127.0.0.1:0"},
		monitorRestorePrepare: func(st *Store) error {
			for _, stmt := range []string{
				`CREATE TEMP TRIGGER fail_mon_ins BEFORE INSERT ON settings WHEN NEW.name = 'monitor.subscriptions.v1' BEGIN SELECT RAISE(ABORT, 'synthetic write fail'); END`,
				`CREATE TEMP TRIGGER fail_mon_upd BEFORE UPDATE ON settings WHEN NEW.name = 'monitor.subscriptions.v1' BEGIN SELECT RAISE(ABORT, 'synthetic write fail'); END`,
			} {
				if _, err := st.db.ExecContext(ctx, stmt); err != nil {
					return err
				}
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("restore write failure refused startup: %v", err)
	}
	// Ordinary tests stay off the person's GitHub credentials (WDR 006, Decision 2).
	d2.store.monitor.mu.Lock()
	d2.store.monitor.fetchPR = func(context.Context, string, int) (prSnapshot, error) {
		return prSnapshot{}, errors.New("stub")
	}
	d2.store.monitor.mu.Unlock()
	var after string
	if err := d2.store.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&after); err != nil {
		d2.Close()
		t.Fatalf("reread subscriptions: %v", err)
	}
	if after != saved {
		d2.Close()
		t.Fatalf("failed prune changed the settings row:\n got %s\nwant %s", after, saved)
	}
	gotActive, err := d2.store.MonitorManage(ctx, MonitorRequest{Caller: active, Action: "list"})
	if err != nil || len(gotActive.TeamRepositories) != 1 || gotActive.TeamRepositories[0] != activeRepo {
		d2.Close()
		t.Fatalf("active team monitor missing after failed prune: %+v %v", gotActive, err)
	}
	if gotRetired := d2.store.monitorListFor(retired); len(gotRetired.TeamRepositories) != 0 || len(gotRetired.PRs) != 0 {
		d2.Close()
		t.Fatalf("retired monitor installed after failed prune: %+v", gotRetired)
	}

	for _, stmt := range []string{`DROP TRIGGER fail_mon_ins`, `DROP TRIGGER fail_mon_upd`} {
		if _, err := d2.store.db.ExecContext(ctx, stmt); err != nil {
			d2.Close()
			t.Fatalf("drop trigger: %v", err)
		}
	}
	if _, err := d2.store.MonitorManage(ctx, MonitorRequest{Caller: active, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 941}); err != nil {
		d2.Close()
		t.Fatalf("start pr: %v", err)
	}
	if err := d2.store.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&after); err != nil {
		d2.Close()
		t.Fatalf("reread after pr start: %v", err)
	}
	if !strings.Contains(after, active.ID) || !strings.Contains(after, `"pr":941`) || strings.Contains(after, retired.ID) {
		d2.Close()
		t.Fatalf("pr start snapshot = %s", after)
	}
	listed, err := d2.store.MonitorManage(ctx, MonitorRequest{Caller: active, Action: "list"})
	if err != nil || len(listed.TeamRepositories) != 1 || len(listed.PRs) != 1 || listed.PRs[0].PR != 941 {
		d2.Close()
		t.Fatalf("list after pr start: %+v %v", listed, err)
	}
	if err := d2.Close(); err != nil {
		t.Fatal(err)
	}

	broken, err := openStore(root)
	if err != nil {
		t.Fatalf("open broken: %v", err)
	}
	if _, err := broken.db.ExecContext(ctx, `UPDATE settings SET value=? WHERE name=?`, `{`, monitorSubscriptionsSetting); err != nil {
		broken.db.Close()
		t.Fatalf("corrupt row: %v", err)
	}
	if err := broken.db.Close(); err != nil {
		t.Fatal(err)
	}
	d3, err := Start(Config{StateDir: root, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatalf("start after unreadable row: %v", err)
	}
	defer d3.Close()
	d3.store.monitor.mu.Lock()
	d3.store.monitor.fetchPR = func(context.Context, string, int) (prSnapshot, error) {
		return prSnapshot{}, errors.New("stub")
	}
	d3.store.monitor.mu.Unlock()
	if _, err := d3.store.MonitorManage(ctx, MonitorRequest{Caller: active, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 942}); err == nil {
		t.Fatal("start replaced an unreadable subscription row")
	}
	var still string
	if err := d3.store.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&still); err != nil {
		t.Fatalf("reread unreadable row: %v", err)
	}
	if still != `{` {
		t.Fatalf("unreadable row replaced: %s", still)
	}
}

func TestCorruptMonitorRowDoesNotBlockRegisterOrDelete(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	root := t.TempDir()
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	clock := time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC)
	s, err := openStore(root)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer s.Close()
	s.now = func() time.Time { return clock }
	old := Key{Family: "codex", ID: "coord-old"}
	if _, err := s.Register(ctx, Registration{
		Family: old.Family, ID: old.ID, Repository: repo, Directory: repo, TTLSeconds: 60,
	}); err != nil {
		t.Fatalf("register old: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES(?,?,?)`,
		monitorSubscriptionsSetting, `{`, clock.UnixMilli()); err != nil {
		t.Fatalf("corrupt row: %v", err)
	}
	fresh := Key{Family: "agy", ID: "coord-new"}
	if _, err := s.Register(ctx, Registration{
		Family: fresh.Family, ID: fresh.ID, Repository: repo, Directory: repo, TTLSeconds: 3600,
	}); err != nil {
		t.Fatalf("register over corrupt row: %v", err)
	}
	clock = clock.Add(4000 * time.Second)
	deleted, err := s.deleteSession(ctx, old, `s.expires_at<=?1`, clock.UnixMilli())
	if err != nil || !deleted {
		t.Fatalf("delete over corrupt row: deleted=%v err=%v", deleted, err)
	}
	var still string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&still); err != nil {
		t.Fatalf("reread: %v", err)
	}
	if still != `{` {
		t.Fatalf("unreadable row changed: %s", still)
	}
	if !sessionExists(t, s, fresh) || sessionExists(t, s, old) {
		t.Fatalf("sessions after corrupt-row delete: fresh=%v old=%v", sessionExists(t, s, fresh), sessionExists(t, s, old))
	}
}

func TestStartRefusesUnsupportedCatalog(t *testing.T) {
	parallelTest(t)
	root := filepath.Join(t.TempDir(), "state")
	seedState(t, root)
	d, err := Start(Config{StateDir: root, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := openStore(root)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := fixtureExec(s, `CREATE TRIGGER unexpected_settings_trigger BEFORE INSERT ON settings BEGIN SELECT RAISE(ABORT,'x'); END`); err != nil {
		s.db.Close()
		t.Fatal(err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Start(Config{StateDir: root, Listen: []string{"127.0.0.1:0"}}); err == nil || !strings.Contains(err.Error(), "unsupported_runtime") {
		t.Fatalf("start with a stored trigger: %v", err)
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := platform.Lock(filepath.Join(canonical, "daemon.lock"))
	if err != nil {
		t.Fatalf("daemon lock still held: %v", err)
	}
	if err := platform.Unlock(lock); err != nil {
		t.Fatal(err)
	}
	raw := rawStore(t, root)
	defer raw.Close()
	var version, triggers int
	if err := raw.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != schemaVersion {
		t.Fatalf("version after refusing an extra trigger: %d %v", version, err)
	}
	if err := raw.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name='unexpected_settings_trigger'`).Scan(&triggers); err != nil || triggers != 1 {
		t.Fatalf("stored trigger after refusal: %d %v", triggers, err)
	}
}

func TestStartFailureReleasesLockAndStore(t *testing.T) {
	root := filepath.Join(t.TempDir(), "state")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if _, err := Start(Config{StateDir: root, Listen: []string{ln.Addr().String()}}); !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("start: %v", err)
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := platform.Lock(filepath.Join(canonical, "daemon.lock"))
	if err != nil {
		t.Fatalf("daemon lock still held: %v", err)
	}
	if err := platform.Unlock(lock); err != nil {
		t.Fatal(err)
	}
	d, err := Start(Config{StateDir: root, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatalf("restart after failed start: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMonitorExpiredAndRetiredReregisterDoesNotReviveSubscriptions(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	repo1, repo2 := t.TempDir(), t.TempDir()
	for _, dir := range []string{repo1, repo2} {
		if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
			t.Fatalf("git init %s: %v: %s", dir, err, out)
		}
	}

	clock := time.Date(2026, 12, 5, 4, 0, 0, 0, time.UTC)
	seedState(t, root)
	s, err := openStore(root)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	s.now = func() time.Time { return clock }
	coord := Key{Family: "codex", ID: "coord-life"}

	registerIn := func(st *Store, dir string, ttl int64) Session {
		t.Helper()
		sess, err := st.Register(ctx, Registration{
			Family: coord.Family, ID: coord.ID, Repository: dir, Directory: dir, TTLSeconds: ttl,
		})
		if err != nil {
			t.Fatalf("register in %s: %v", dir, err)
		}
		return sess
	}

	// 1. Expire and re-register before any poll or restore.
	sess1 := registerIn(s, repo1, 60)
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team"}); err != nil {
		t.Fatalf("start team: %v", err)
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 941}); err != nil {
		t.Fatalf("start pr: %v", err)
	}

	// Expire without running any poll or restore, then re-register same family/id.
	clock = clock.Add(120 * time.Second)
	sess2 := registerIn(s, repo1, 3600)
	listed, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "list"})
	if err != nil || len(listed.TeamRepositories) != 0 || len(listed.PRs) != 0 {
		t.Fatalf("expired subscriptions survived re-register: %+v %v", listed, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// Restore after restart must not revive expired-lifetime subscriptions, even if a stale
	// prior-lifetime entry is injected into settings.
	s2, err := openStore(root)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	s2.now = func() time.Time { return clock }
	stalePayload := fmt.Sprintf(`{"team":[{"subscriber":{"family":"codex","id":"coord-life"},"repo":%q,"lifetime_token":"stale-prior-token"}],"pr":[{"subscriber":{"family":"codex","id":"coord-life"},"repo":"rwcii/koinon","pr":941,"lifetime_token":"stale-prior-token"}]}`, sess1.Repository)
	if _, err := s2.db.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES(?,?,?) ON CONFLICT(name) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		monitorSubscriptionsSetting, stalePayload, clock.UnixMilli()); err != nil {
		t.Fatalf("inject stale payload: %v", err)
	}
	if err := s2.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatalf("restore after expire+reregister: %v", err)
	}
	listed, err = s2.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "list"})
	if err != nil || len(listed.TeamRepositories) != 0 || len(listed.PRs) != 0 {
		t.Fatalf("stale prior-lifetime subscriptions revived on restore: %+v %v", listed, err)
	}

	// 2. Retire and re-register before any poll or restore.
	if _, err := s2.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team"}); err != nil {
		t.Fatalf("start team gen2: %v", err)
	}
	if _, err := s2.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 942}); err != nil {
		t.Fatalf("start pr gen2: %v", err)
	}
	if _, err := s2.Mutate(ctx, Mutation{Family: coord.Family, ID: coord.ID, IfRevision: sess2.Revision}, true); err != nil {
		t.Fatalf("retire coord: %v", err)
	}
	clock = clock.Add(5 * time.Second)
	_ = registerIn(s2, repo1, 3600)
	listed, err = s2.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "list"})
	if err != nil || len(listed.TeamRepositories) != 0 || len(listed.PRs) != 0 {
		t.Fatalf("retired subscriptions survived re-register: %+v %v", listed, err)
	}
	fetches := 0
	s2.monitor.fetchPR = func(context.Context, string, int) (prSnapshot, error) {
		fetches++
		return prSnapshot{State: "open"}, nil
	}
	s2.githubMonitorStep(ctx)
	if fetches != 0 {
		t.Fatalf("retired PR monitor still polled after re-register: fetches=%d", fetches)
	}

	// 3. Active re-register in a different repository drops old repo team monitor while keeping PR monitor.
	if _, err := s2.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team"}); err != nil {
		t.Fatalf("start team gen3: %v", err)
	}
	if _, err := s2.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 943}); err != nil {
		t.Fatalf("start pr gen3: %v", err)
	}
	clock = clock.Add(5 * time.Second)
	_ = registerIn(s2, repo2, 3600)
	if recs := s2.teamMonitorRecipients(ctx, sess1.Repository); len(recs) != 0 {
		t.Fatalf("old repo team monitor retained after active repo change: %+v", recs)
	}
	listed, err = s2.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "list"})
	if err != nil || len(listed.TeamRepositories) != 0 || len(listed.PRs) != 1 || listed.PRs[0].PR != 943 {
		t.Fatalf("unexpected monitors after active repo change: %+v %v", listed, err)
	}
	if err := s2.Close(); err != nil {
		t.Fatal(err)
	}

	s3, err := openStore(root)
	if err != nil {
		t.Fatalf("reopen s3: %v", err)
	}
	defer s3.Close()
	s3.now = func() time.Time { return clock }
	if err := s3.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatalf("restore s3: %v", err)
	}
	listed, err = s3.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "list"})
	if err != nil || len(listed.TeamRepositories) != 0 || len(listed.PRs) != 1 || listed.PRs[0].PR != 943 {
		t.Fatalf("unexpected monitors after restart following active repo change: %+v %v", listed, err)
	}

	// 4. Delete session row via Store.deleteSession, then re-register same family/id without polling.
	if _, err := s3.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team"}); err != nil {
		t.Fatalf("start team before delete: %v", err)
	}
	oldToken, err := s3.sessionLifetimeToken(ctx, coord)
	if err != nil || oldToken == "" {
		t.Fatalf("expected non-empty lifetime_token before delete: %q %v", oldToken, err)
	}
	clock = clock.Add(4000 * time.Second)
	deleted, err := s3.deleteSession(ctx, coord, `s.expires_at<=?1`, clock.UnixMilli())
	if err != nil || !deleted {
		t.Fatalf("deleteSession failed: deleted=%v err=%v", deleted, err)
	}
	// Memory was cleared on delete.
	if mem := s3.monitorListFor(coord); len(mem.TeamRepositories) != 0 || len(mem.PRs) != 0 {
		t.Fatalf("in-memory monitors not cleared by deleteSession: %+v", mem)
	}
	// Re-register same family/id with no poll; new row gets a fresh random token.
	_ = registerIn(s3, repo2, 3600)
	newToken, err := s3.sessionLifetimeToken(ctx, coord)
	if err != nil || newToken == "" || newToken == oldToken {
		t.Fatalf("expected fresh lifetime_token after delete+reregister: old=%q new=%q err=%v", oldToken, newToken, err)
	}
	if err := s3.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen and restore: neither saved nor stale-injected old-token subscriptions may revive.
	s4, err := openStore(root)
	if err != nil {
		t.Fatalf("reopen s4: %v", err)
	}
	defer s4.Close()
	s4.now = func() time.Time { return clock }
	if err := s4.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatalf("restore s4: %v", err)
	}
	listed, err = s4.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "list"})
	if err != nil || len(listed.TeamRepositories) != 0 || len(listed.PRs) != 0 {
		t.Fatalf("deleted session subscriptions revived on restore: %+v %v", listed, err)
	}
	staleDeletedPayload := fmt.Sprintf(`{"pr":[{"subscriber":{"family":"codex","id":"coord-life"},"repo":"rwcii/koinon","pr":943,"lifetime_token":%q}]}`, oldToken)
	if _, err := s4.db.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES(?,?,?) ON CONFLICT(name) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		monitorSubscriptionsSetting, staleDeletedPayload, clock.UnixMilli()); err != nil {
		t.Fatalf("inject deleted-token payload: %v", err)
	}
	if err := s4.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatalf("restore s4 after stale injection: %v", err)
	}
	listed, err = s4.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "list"})
	if err != nil || len(listed.PRs) != 0 {
		t.Fatalf("stale deleted-token PR revived on restore: %+v %v", listed, err)
	}
}

func TestBlockedStorageRefusesMonitorWriteAndList(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	seedState(t, root)
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	s, err := openStore(root)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer s.Close()
	coord := Key{Family: "codex", ID: "coord-block"}
	if _, err := s.Register(ctx, Registration{
		Family: coord.Family, ID: coord.ID, Repository: repo, Directory: repo, TTLSeconds: 60,
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	var saved sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&saved); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("read subscriptions: %v", err)
	}
	s.storage.mu.Lock()
	s.storage.blocked = "synthetic write admission block"
	s.storage.mu.Unlock()
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team"}); code(err) != "storage_blocked" {
		t.Fatalf("start: %v", err)
	}
	var still sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&still); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("reread subscriptions: %v", err)
	}
	if still.Valid != saved.Valid || still.String != saved.String {
		t.Fatalf("blocked start wrote subscriptions: %q", still.String)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET lifetime_token='' WHERE family=? AND id=?`, coord.Family, coord.ID); err != nil {
		t.Fatalf("clear token: %v", err)
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "list"}); code(err) != "storage_blocked" {
		t.Fatalf("list: %v", err)
	}
	var token string
	if err := s.db.QueryRowContext(ctx, `SELECT lifetime_token FROM sessions WHERE family=? AND id=?`, coord.Family, coord.ID).Scan(&token); err != nil {
		t.Fatalf("reread token: %v", err)
	}
	if token != "" {
		t.Fatalf("blocked list wrote a token: %q", token)
	}
}

func TestTerminalPRWriteFailureDoesNotRenotify(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	ctx := context.Background()
	f.s.monitor.fetchPR = func(context.Context, string, int) (prSnapshot, error) {
		return prSnapshot{State: "closed", Merged: true, HeadSHA: strings.Repeat("c", 40)}, nil
	}
	if _, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 941}); err != nil {
		t.Fatalf("start pr: %v", err)
	}
	var before string
	if err := f.s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&before); err != nil {
		t.Fatalf("read subscriptions: %v", err)
	}
	for _, stmt := range []string{
		`CREATE TEMP TRIGGER fail_mon_ins BEFORE INSERT ON settings WHEN NEW.name = 'monitor.subscriptions.v1' BEGIN SELECT RAISE(ABORT, 'synthetic write fail'); END`,
		`CREATE TEMP TRIGGER fail_mon_upd BEFORE UPDATE ON settings WHEN NEW.name = 'monitor.subscriptions.v1' BEGIN SELECT RAISE(ABORT, 'synthetic write fail'); END`,
	} {
		if _, err := f.s.db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("trigger: %v", err)
		}
	}
	f.s.githubMonitorStep(ctx)
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "["+paneAlertPRState+"]") {
		t.Fatalf("terminal notice: %+v", alerts)
	}
	var after string
	if err := f.s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&after); err != nil {
		t.Fatalf("reread subscriptions: %v", err)
	}
	if after != before {
		t.Fatalf("failed prune changed the row:\n got %s\nwant %s", after, before)
	}
	listed, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "list"})
	if err != nil || len(listed.PRs) != 1 {
		t.Fatalf("failed prune dropped the subscription: %+v %v", listed, err)
	}
	f.now = f.now.Add(githubMonitorInterval)
	f.s.githubMonitorStep(ctx)
	if got := f.coordAlerts(t); len(got) != 1 {
		t.Fatalf("failed prune resent pr_state: %+v", got)
	}
}

func sessionPeer(t *testing.T, s *Store, key Key) string {
	t.Helper()
	var name string
	err := s.db.QueryRowContext(context.Background(),
		`SELECT name FROM names WHERE kind='peer' AND family=? AND session_id=?`, key.Family, key.ID).Scan(&name)
	if err != nil || name == "" {
		t.Fatalf("peer name for %s:%s: %q %v", key.Family, key.ID, name, err)
	}
	return name
}

func registerLaunchCohort(t *testing.T, s *Store, family, prefix string, n int, repo string) []Session {
	t.Helper()
	launch, err := s.CreateLaunch(context.Background(), LaunchTarget{
		Family: family, Directory: repo, CLI: "/synthetic/cli", HostPID: syntheticHost,
	})
	if err != nil {
		t.Fatalf("launch %s: %v", family, err)
	}
	out := make([]Session, 0, n)
	for i := range n {
		r := Registration{
			Family: family, ID: fmt.Sprintf("%s-%d", prefix, i),
			Repository: repo, Directory: repo, TTLSeconds: 3600,
			LaunchID: launch, Ancestors: []int{syntheticHost},
		}
		if family == "claude" {
			r.WakeTarget = json.RawMessage(fmt.Sprintf(`{"claude_pid":%d}`, syntheticHost))
		}
		sess, err := s.Register(context.Background(), r)
		if err != nil {
			t.Fatalf("register %s: %v", r.ID, err)
		}
		out = append(out, sess)
	}
	return out
}

func memberIdleAlerts(t *testing.T, s *Store, caller Key) []Message {
	t.Helper()
	page, err := s.ReadInbox(context.Background(), caller, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	var alerts []Message
	for _, m := range page.Messages {
		if m.SystemKind == paneAlertKind && strings.Contains(m.Body, "["+paneAlertMemberIdle+"]") {
			alerts = append(alerts, m)
		}
	}
	return alerts
}

func TestTeamMonitorMembersAndIdleRate(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)

	teamA := registerLaunchCohort(t, s, "codex", "team-a", 3, repo)
	teamB := registerLaunchCohort(t, s, "codex", "team-b", 3, repo)
	claude := registerLaunchCohort(t, s, "claude", "team-c", 1, repo)[0]
	if !claude.HoldsAddress || claude.Address == "" {
		t.Fatalf("claude address: held %v %q", claude.HoldsAddress, claude.Address)
	}
	namesA := make([]string, len(teamA))
	for i, sess := range teamA {
		namesA[i] = sess.Name
		if sess.HoldsAddress {
			namesA[i] = sess.Address
		}
	}
	slices.Sort(namesA)
	namesB := make([]string, len(teamB))
	for i, sess := range teamB {
		namesB[i] = sess.Name
	}
	wantB := append(append([]string{}, namesB...), claude.Address)
	slices.Sort(wantB)

	coordA := Key{Family: teamA[0].Family, ID: teamA[0].ID}
	coordB := Key{Family: teamB[0].Family, ID: teamB[0].ID}
	listed, err := s.MonitorManage(ctx, MonitorRequest{Caller: coordA, Action: "start", Kind: "team"})
	if err != nil || !slices.Equal(listed.TeamMembers, namesA) {
		t.Fatalf("launch cohort: %+v %v, want %v", listed.TeamMembers, err, namesA)
	}
	listed, err = s.MonitorManage(ctx, MonitorRequest{Caller: coordB, Action: "start", Kind: "team", Members: wantB})
	if err != nil || !slices.Equal(listed.TeamMembers, wantB) {
		t.Fatalf("named members: %+v %v, want %v", listed.TeamMembers, err, wantB)
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coordA, Action: "start", Kind: "team", Members: []string{"missing-member"}}); code(err) != "unknown_member" {
		t.Fatalf("unknown member: %v", err)
	}
	listed, err = s.MonitorManage(ctx, MonitorRequest{Caller: coordA, Action: "list"})
	if err != nil || !slices.Equal(listed.TeamMembers, namesA) {
		t.Fatalf("unknown member changed the subscription: %+v %v", listed.TeamMembers, err)
	}

	observe := func(sess Session, source, state string) {
		t.Helper()
		now = now.Add(time.Millisecond)
		err := s.Observe(ctx, Observation{Caller: Key{Family: sess.Family, ID: sess.ID}, Activity: &ObservedValue{
			Source: source, At: now.UnixMilli(), State: state,
		}})
		if err != nil {
			t.Fatalf("%s %s: %v", sess.Name, state, err)
		}
	}
	burstStart := now
	var firstIdle time.Time
	for i := range 10 {
		if i > 0 {
			now = now.Add(5 * time.Second)
		}
		observe(teamA[1], "codex_rollout", "busy")
		observe(teamA[1], "codex_rollout", "idle")
		if i == 0 {
			firstIdle = now
		}
	}
	if now.Sub(burstStart) > 60*time.Second {
		t.Fatalf("burst lasted %s", now.Sub(burstStart))
	}
	if gotA, gotB := memberIdleAlerts(t, s, coordA), memberIdleAlerts(t, s, coordB); len(gotA) != 1 || len(gotB) != 0 {
		t.Fatalf("burst alerts: team A %d, team B %d", len(gotA), len(gotB))
	}

	now = firstIdle.Add(memberIdleAlertWindow)
	observe(teamA[1], "codex_rollout", "busy")
	observe(teamA[1], "codex_rollout", "idle")
	if gotA, gotB := memberIdleAlerts(t, s, coordA), memberIdleAlerts(t, s, coordB); len(gotA) != 2 || len(gotB) != 0 {
		t.Fatalf("after window: team A %d, team B %d", len(gotA), len(gotB))
	}

	observe(claude, "claude_registry", "busy")
	observe(claude, "claude_registry", "idle")
	gotA, gotB := memberIdleAlerts(t, s, coordA), memberIdleAlerts(t, s, coordB)
	if len(gotA) != 2 || len(gotB) != 1 || !strings.Contains(gotB[0].Body, "("+claude.Address+")") {
		t.Fatalf("address alert: team A %d, team B %+v", len(gotA), gotB)
	}
}

func TestMonitorResetInvalidSubscriptionRow(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	seedState(t, root)
	s, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	var events int
	var setting string
	s.logEvent = func(event string, fields map[string]any) {
		if event == "monitor_subscriptions_reset" {
			events++
			setting, _ = fields["setting"].(string)
		}
	}
	repo := testRepo(t)
	coord, err := s.Register(ctx, Registration{
		Family: "codex", ID: "coord-reset", Repository: repo, Directory: repo, TTLSeconds: 3600,
	})
	if err != nil {
		t.Fatal(err)
	}
	caller := Key{Family: coord.Family, ID: coord.ID}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: caller, Action: "reset"}); code(err) != "monitor_row_not_unreadable" {
		t.Fatalf("missing row: %v", err)
	}
	started, err := s.MonitorManage(ctx, MonitorRequest{Caller: caller, Action: "start", Kind: "team", Members: []string{coord.Name}})
	if err != nil || !slices.Equal(started.TeamMembers, []string{coord.Name}) {
		t.Fatalf("start: %+v %v", started, err)
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: caller, Action: "reset"}); code(err) != "monitor_row_not_unreadable" {
		t.Fatalf("readable row: %v", err)
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, coord.Name) {
		t.Fatalf("readable reset changed the row: %s", raw)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	var team []map[string]any
	if err := json.Unmarshal(payload["team"], &team); err != nil || len(team) != 1 {
		t.Fatalf("saved team: %s", raw)
	}
	delete(team[0], "members")
	stripped, err := json.Marshal(map[string]any{"team": team})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE settings SET value=? WHERE name=?`, string(stripped), monitorSubscriptionsSetting); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.now = func() time.Time { return now }
	s.logEvent = func(event string, fields map[string]any) {
		if event == "monitor_subscriptions_reset" {
			events++
			setting, _ = fields["setting"].(string)
		}
	}
	if err := s.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatal(err)
	}
	legacy := s.monitorListFor(caller)
	if len(legacy.TeamRepositories) != 1 || len(legacy.TeamMembers) != 0 {
		t.Fatalf("missing members field: %+v", legacy)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE settings SET value=? WHERE name=?`, `{`, monitorSubscriptionsSetting); err != nil {
		t.Fatal(err)
	}
	reset, err := s.MonitorManage(ctx, MonitorRequest{Caller: caller, Action: "reset"})
	if err != nil || len(reset.TeamRepositories) != 0 || len(reset.TeamMembers) != 0 {
		t.Fatalf("reset: %+v %v", reset, err)
	}
	if events != 1 || setting != monitorSubscriptionsSetting {
		t.Fatalf("event: %d setting %q", events, setting)
	}
	var after string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&after); err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(persistedMonitorSubscriptions{})
	if err != nil || after != string(want) {
		t.Fatalf("reset row %q, want %s (%v)", after, want, err)
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: caller, Action: "start", Kind: "team", Members: []string{coord.Name}}); err != nil {
		t.Fatalf("start after reset: %v", err)
	}
	stopped, err := s.MonitorManage(ctx, MonitorRequest{Caller: caller, Action: "stop", Kind: "team"})
	if err != nil || len(stopped.TeamRepositories) != 0 {
		t.Fatalf("stop after reset: %+v %v", stopped, err)
	}
}

func TestMemberIdleOverlapSendsOnce(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	team := registerLaunchCohort(t, s, "codex", "overlap", 2, repo)
	coord := Key{Family: team[0].Family, ID: team[0].ID}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team", Members: []string{team[1].Name}}); err != nil {
		t.Fatal(err)
	}
	member := watchedMember{key: Key{Family: team[1].Family, ID: team[1].ID}, peer: team[1].Name, repository: repo}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	s.deliverMemberIdleAlert(cancelled, now, coord, member, "busy", ObservedValue{State: "idle", At: now.Add(-time.Second).UnixMilli()})
	if got := memberIdleAlerts(t, s, coord); len(got) != 0 {
		t.Fatalf("failed send recorded a delivery: %d", len(got))
	}
	var entered atomic.Int32
	release := make(chan struct{})
	first := make(chan struct{})
	s.paneWatch.alertGate = func() {
		if entered.Add(1) == 1 {
			close(first)
			<-release
		}
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.deliverMemberIdleAlert(ctx, now, coord, member, "busy", ObservedValue{State: "idle", At: now.UnixMilli()})
	}()
	<-first
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.deliverMemberIdleAlert(ctx, now.Add(time.Second), coord, member, "busy", ObservedValue{State: "idle", At: now.Add(time.Second).UnixMilli()})
	}()
	time.Sleep(200 * time.Millisecond)
	if got := entered.Load(); got != 1 {
		t.Fatalf("overlapping idle deliveries entered the send: %d", got)
	}
	close(release)
	wg.Wait()
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("overlap alerts: %d", len(got))
	}
}

func TestMemberIdleBoundSurvivesRestart(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	seedState(t, root)
	s, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	team := registerLaunchCohort(t, s, "codex", "restart", 2, repo)
	coord := Key{Family: team[0].Family, ID: team[0].ID}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team", Members: []string{team[1].Name}}); err != nil {
		t.Fatal(err)
	}
	observe := func(store *Store, state string) {
		t.Helper()
		now = now.Add(time.Millisecond)
		err := store.Observe(ctx, Observation{Caller: Key{Family: team[1].Family, ID: team[1].ID}, Activity: &ObservedValue{
			Source: "codex_rollout", At: now.UnixMilli(), State: state,
		}})
		if err != nil {
			t.Fatalf("%s: %v", state, err)
		}
	}
	observe(s, "busy")
	observe(s, "idle")
	firstIdle := now
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("first idle: %d", len(got))
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.now = func() time.Time { return now }
	if err := s.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatal(err)
	}
	now = firstIdle.Add(time.Minute)
	observe(s, "busy")
	observe(s, "idle")
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("idle inside the restored window: %d", len(got))
	}
	now = firstIdle.Add(memberIdleAlertWindow)
	observe(s, "busy")
	observe(s, "idle")
	if got := memberIdleAlerts(t, s, coord); len(got) != 2 {
		t.Fatalf("idle after the restored window: %d", len(got))
	}
}

func TestMemberIdleBoundSurvivesSubscriptionPrune(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	seedState(t, root)
	s, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	team := registerLaunchCohort(t, s, "codex", "prune-idle", 2, repo)
	coord := Key{Family: team[0].Family, ID: team[0].ID}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team", Members: []string{team[1].Name}}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Millisecond)
	if err := s.Observe(ctx, Observation{Caller: Key{Family: team[1].Family, ID: team[1].ID}, Activity: &ObservedValue{
		Source: "codex_rollout", At: now.UnixMilli(), State: "busy",
	}}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Millisecond)
	if err := s.Observe(ctx, Observation{Caller: Key{Family: team[1].Family, ID: team[1].ID}, Activity: &ObservedValue{
		Source: "codex_rollout", At: now.UnixMilli(), State: "idle",
	}}); err != nil {
		t.Fatal(err)
	}
	firstIdle := now
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("first idle: %d", len(got))
	}
	other := registerLaunchCohort(t, s, "agy", "prune-other", 1, repo)[0]
	otherKey := Key{Family: other.Family, ID: other.ID}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: otherKey, Action: "start", Kind: "team", Members: []string{other.Name}}); err != nil {
		t.Fatal(err)
	}
	tx, err := s.begin(ctx, ordinary)
	if err != nil {
		t.Fatal(err)
	}
	if err := pruneMonitorSubscriptionsTx(ctx, tx.Tx, otherKey, "", true, now.UnixMilli()); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.now = func() time.Time { return now }
	if err := s.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatal(err)
	}
	now = firstIdle.Add(time.Minute)
	if err := s.Observe(ctx, Observation{Caller: Key{Family: team[1].Family, ID: team[1].ID}, Activity: &ObservedValue{
		Source: "codex_rollout", At: now.UnixMilli(), State: "busy",
	}}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Millisecond)
	if err := s.Observe(ctx, Observation{Caller: Key{Family: team[1].Family, ID: team[1].ID}, Activity: &ObservedValue{
		Source: "codex_rollout", At: now.UnixMilli(), State: "idle",
	}}); err != nil {
		t.Fatal(err)
	}
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("idle inside the window after a subscription prune: %d", len(got))
	}
}

func TestMemberIdleBoundWriteRollsBackAndReopenRetries(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	seedState(t, root)
	s, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	team := registerLaunchCohort(t, s, "codex", "rollback", 2, repo)
	coord := Key{Family: team[0].Family, ID: team[0].ID}
	member := Key{Family: team[1].Family, ID: team[1].ID}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team", Members: []string{team[1].Name}}); err != nil {
		t.Fatal(err)
	}
	s.monitor.failIdleBound = true
	observe := func(store *Store, state string) {
		t.Helper()
		now = now.Add(time.Millisecond)
		err := store.Observe(ctx, Observation{Caller: member, Activity: &ObservedValue{
			Source: "codex_rollout", At: now.UnixMilli(), State: state,
		}})
		if err != nil {
			t.Fatalf("%s: %v", state, err)
		}
	}
	observe(s, "busy")
	observe(s, "idle")
	if got := memberIdleAlerts(t, s, coord); len(got) != 0 {
		t.Fatalf("failed bound write left an alert: %d", len(got))
	}
	if !s.memberIdleOpen(coord, member, now) {
		t.Fatal("failed bound write stored the bound")
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var saved persistedMonitorSubscriptions
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Idle) != 0 || !strings.Contains(raw, team[1].Name) {
		t.Fatalf("failed bound write changed the row: %s", raw)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.now = func() time.Time { return now }
	if err := s.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatal(err)
	}
	observe(s, "busy")
	observe(s, "idle")
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("reopen retry: %d", len(got))
	}
	sent := now
	observe(s, "busy")
	observe(s, "idle")
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("idle inside the restored window: %d", len(got))
	}
	now = sent.Add(memberIdleAlertWindow)
	observe(s, "busy")
	observe(s, "idle")
	if got := memberIdleAlerts(t, s, coord); len(got) != 2 {
		t.Fatalf("idle after the restored window: %d", len(got))
	}
}

func TestReusedPeerNameDoesNotMatchStoredSession(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	team := registerLaunchCohort(t, s, "codex", "reuse", 3, repo)
	coord := Key{Family: team[0].Family, ID: team[0].ID}
	member := Key{Family: team[1].Family, ID: team[1].ID}
	later := Key{Family: team[2].Family, ID: team[2].ID}
	storedName := team[1].Name
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team", Members: []string{storedName}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE names SET session_id=? WHERE kind='peer' AND family=? AND session_id=?`, "swap-tmp", member.Family, member.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE names SET session_id=? WHERE kind='peer' AND family=? AND session_id=?`, member.ID, later.Family, later.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE names SET session_id=? WHERE kind='peer' AND family=? AND session_id=?`, later.ID, member.Family, "swap-tmp"); err != nil {
		t.Fatal(err)
	}
	if got := sessionPeer(t, s, later); got != storedName {
		t.Fatalf("later session name: got %q, want %q", got, storedName)
	}
	observe := func(caller Key, state string) {
		t.Helper()
		now = now.Add(time.Millisecond)
		if err := s.Observe(ctx, Observation{Caller: caller, Activity: &ObservedValue{
			Source: "codex_rollout", At: now.UnixMilli(), State: state,
		}}); err != nil {
			t.Fatalf("%s %s: %v", caller.ID, state, err)
		}
	}
	observe(later, "busy")
	observe(later, "idle")
	if got := memberIdleAlerts(t, s, coord); len(got) != 0 {
		t.Fatalf("reused name alerted: %d", len(got))
	}
	observe(member, "busy")
	observe(member, "idle")
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("original session alerts: %d", len(got))
	}
}

func TestLegacyMonitorRowFillsLaunchCohort(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	team := registerLaunchCohort(t, s, "codex", "legacy", 2, repo)
	coord := Key{Family: team[0].Family, ID: team[0].ID}
	var token, storedRepo string
	if err := s.db.QueryRowContext(ctx, `SELECT lifetime_token, repository FROM sessions WHERE family=? AND id=?`, coord.Family, coord.ID).Scan(&token, &storedRepo); err != nil || token == "" || storedRepo == "" {
		t.Fatalf("lifetime token: %q repo %q %v", token, storedRepo, err)
	}
	payload, err := json.Marshal(map[string]any{
		"team": []map[string]any{{
			"subscriber":     map[string]string{"family": coord.Family, "id": coord.ID},
			"repo":           storedRepo,
			"lifetime_token": token,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES(?,?,?)`, monitorSubscriptionsSetting, string(payload), now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := s.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatal(err)
	}
	want := []string{team[0].Name, team[1].Name}
	for i, sess := range team {
		if sess.HoldsAddress {
			want[i] = sess.Address
		}
	}
	slices.Sort(want)
	listed, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "list"})
	if err != nil || !slices.Equal(listed.TeamMembers, want) {
		t.Fatalf("restored cohort: %+v %v, want %v", listed.TeamMembers, err, want)
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"member_keys"`) || !strings.Contains(raw, memberKey(team[1].Family, team[1].ID)) {
		t.Fatalf("restore did not store session keys: %s", raw)
	}
	member := Key{Family: team[1].Family, ID: team[1].ID}
	for _, state := range []string{"busy", "idle"} {
		now = now.Add(time.Millisecond)
		if err := s.Observe(ctx, Observation{Caller: member, Activity: &ObservedValue{
			Source: "codex_rollout", At: now.UnixMilli(), State: state,
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("legacy row alerts: %d", len(got))
	}
}

func TestEmptyMemberListWatchesNobody(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	team := registerLaunchCohort(t, s, "codex", "empty", 2, repo)
	coord := Key{Family: team[0].Family, ID: team[0].ID}
	var token, storedRepo string
	if err := s.db.QueryRowContext(ctx, `SELECT lifetime_token, repository FROM sessions WHERE family=? AND id=?`, coord.Family, coord.ID).Scan(&token, &storedRepo); err != nil || token == "" || storedRepo == "" {
		t.Fatalf("lifetime token: %q repo %q %v", token, storedRepo, err)
	}
	payload, err := json.Marshal(map[string]any{
		"team": []map[string]any{{
			"subscriber":     map[string]string{"family": coord.Family, "id": coord.ID},
			"repo":           storedRepo,
			"lifetime_token": token,
			"members":        []string{},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES(?,?,?)`, monitorSubscriptionsSetting, string(payload), now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := s.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatal(err)
	}
	listed, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "list"})
	if err != nil || len(listed.TeamMembers) != 0 {
		t.Fatalf("empty roster: %+v %v", listed.TeamMembers, err)
	}
	member := Key{Family: team[1].Family, ID: team[1].ID}
	for _, state := range []string{"busy", "idle"} {
		now = now.Add(time.Millisecond)
		if err := s.Observe(ctx, Observation{Caller: member, Activity: &ObservedValue{
			Source: "codex_rollout", At: now.UnixMilli(), State: state,
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if got := memberIdleAlerts(t, s, coord); len(got) != 0 {
		t.Fatalf("empty roster alerts: %d", len(got))
	}
}

func TestTeamMonitorNamesSubagent(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	team := registerLaunchCohort(t, s, "codex", "parent", 1, repo)
	var launch string
	if err := s.db.QueryRowContext(ctx, `SELECT json_extract(wake_target,'$.launch_id') FROM sessions WHERE family=? AND id=?`, team[0].Family, team[0].ID).Scan(&launch); err != nil || launch == "" {
		t.Fatalf("launch id: %q %v", launch, err)
	}
	sub, err := s.Register(ctx, Registration{
		Family: "codex", ID: "child", Repository: repo, Directory: repo, TTLSeconds: 3600,
		LaunchID: launch, Ancestors: []int{syntheticHost}, Subagent: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if sub.Name == "" || !sub.Subagent {
		t.Fatalf("sub-agent: %+v", sub)
	}
	coord := Key{Family: team[0].Family, ID: team[0].ID}
	listed, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team", Members: []string{sub.Name}})
	if err != nil || !slices.Equal(listed.TeamMembers, []string{sub.Name}) {
		t.Fatalf("named sub-agent: %+v %v", listed.TeamMembers, err)
	}
	for _, state := range []string{"busy", "idle"} {
		now = now.Add(time.Millisecond)
		if err := s.Observe(ctx, Observation{Caller: Key{Family: sub.Family, ID: sub.ID}, Activity: &ObservedValue{
			Source: "codex_rollout", At: now.UnixMilli(), State: state,
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("sub-agent alerts: %d", len(got))
	}
}

func TestLegacyFillErrorKeepsOtherSubscriptions(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	seedState(t, root)
	s, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	good := registerLaunchCohort(t, s, "codex", "keep", 2, repo)
	bad := registerLaunchCohort(t, s, "agy", "drop", 1, repo)
	goodKey := Key{Family: good[0].Family, ID: good[0].ID}
	badKey := Key{Family: bad[0].Family, ID: bad[0].ID}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: goodKey, Action: "start", Kind: "team", Members: []string{good[1].Name}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET succession=? WHERE family=? AND id=?`, `{`, badKey.Family, badKey.ID); err != nil {
		t.Fatal(err)
	}
	var badToken, badRepo string
	if err := s.db.QueryRowContext(ctx, `SELECT lifetime_token, repository FROM sessions WHERE family=? AND id=?`, badKey.Family, badKey.ID).Scan(&badToken, &badRepo); err != nil || badToken == "" {
		t.Fatalf("bad session: %q %v", badToken, err)
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var saved persistedMonitorSubscriptions
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		t.Fatal(err)
	}
	saved.Team = append(saved.Team, persistedTeamMonitor{
		Subscriber: badKey, Repo: badRepo, LifetimeToken: badToken,
	})
	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE settings SET value=? WHERE name=?`, string(data), monitorSubscriptionsSetting); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.now = func() time.Time { return now }
	if err := s.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatal(err)
	}
	listed, err := s.MonitorManage(ctx, MonitorRequest{Caller: goodKey, Action: "list"})
	if err != nil || !slices.Equal(listed.TeamMembers, []string{good[1].Name}) {
		t.Fatalf("kept subscription: %+v %v", listed.TeamMembers, err)
	}
	s.monitor.mu.Lock()
	for k := range s.monitor.teamSubs {
		if k.subscriber == badKey {
			s.monitor.mu.Unlock()
			t.Fatalf("dropped subscription kept: %+v", k)
		}
	}
	s.monitor.mu.Unlock()
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, badKey.ID) {
		t.Fatalf("dropped entry still stored: %s", raw)
	}
}

// legacyFillCancel is set only while TestLegacyFillCancelLeavesTheRow reads an
// older roster. The succession column of that test's sessions view calls it.
var legacyFillCancel atomic.Pointer[context.CancelFunc]
var legacyFillCalls atomic.Int32
var legacyFillGateOnce sync.Once
var legacyFillGateErr error

func registerLegacyFillGate() error {
	legacyFillGateOnce.Do(func() {
		legacyFillGateErr = sqlite.RegisterFunction("koinon_legacy_fill_gate", &sqlite.FunctionImpl{
			NArgs: 1,
			Scalar: func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
				legacyFillCalls.Add(1)
				if cancel := legacyFillCancel.Load(); cancel != nil {
					(*cancel)()
				}
				if len(args) == 0 || args[0] == nil {
					return nil, nil
				}
				return args[0], nil
			},
		})
	})
	return legacyFillGateErr
}

func installLegacyFillView(t *testing.T, s *Store) {
	t.Helper()
	rows, err := s.db.Query(`PRAGMA table_info(sessions)`)
	if err != nil {
		t.Fatal(err)
	}
	var cols []string
	seen := false
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		if name == "succession" {
			seen = true
			cols = append(cols, "koinon_legacy_fill_gate(succession) AS succession")
			continue
		}
		cols = append(cols, `"`+name+`"`)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if !seen || len(cols) == 0 {
		t.Fatal("sessions has no succession column")
	}
	if _, err := s.db.Exec(`ALTER TABLE sessions RENAME TO sessions_base`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE VIEW sessions AS SELECT ` + strings.Join(cols, ",") + ` FROM sessions_base`); err != nil {
		t.Fatal(err)
	}
}

func removeLegacyFillView(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.db.Exec(`DROP VIEW sessions`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`ALTER TABLE sessions_base RENAME TO sessions`); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyFillCancelLeavesTheRow(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	seedState(t, root)
	s, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	good := registerLaunchCohort(t, s, "codex", "keep", 2, repo)
	legacy := registerLaunchCohort(t, s, "agy", "fill", 2, repo)
	goodKey := Key{Family: good[0].Family, ID: good[0].ID}
	legacyKey := Key{Family: legacy[0].Family, ID: legacy[0].ID}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: goodKey, Action: "start", Kind: "team", Members: []string{good[1].Name}}); err != nil {
		t.Fatal(err)
	}
	var legacyToken, legacyRepo string
	if err := s.db.QueryRowContext(ctx, `SELECT lifetime_token, repository FROM sessions WHERE family=? AND id=?`, legacyKey.Family, legacyKey.ID).Scan(&legacyToken, &legacyRepo); err != nil || legacyToken == "" {
		t.Fatalf("legacy session: %q %v", legacyToken, err)
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var saved persistedMonitorSubscriptions
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		t.Fatal(err)
	}
	saved.Team = append(saved.Team, persistedTeamMonitor{
		Subscriber: legacyKey, Repo: legacyRepo, LifetimeToken: legacyToken,
	})
	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE settings SET value=? WHERE name=?`, string(data), monitorSubscriptionsSetting); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	if err := registerLegacyFillGate(); err != nil {
		t.Fatal(err)
	}
	s, err = openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.now = func() time.Time { return now }
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	s.monitor.mu.Lock()
	_, _, _, err = s.rosterFromSavedLocked(canceled, persistedTeamMonitor{
		Subscriber: legacyKey, Repo: legacyRepo, LifetimeToken: legacyToken,
	})
	s.monitor.mu.Unlock()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("fill read: %v", err)
	}
	var unchanged string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&unchanged); err != nil {
		t.Fatal(err)
	}
	if unchanged != raw {
		t.Fatalf("fill read wrote the row:\n%s", unchanged)
	}

	installLegacyFillView(t, s)
	legacyFillCalls.Store(0)
	live, stop := context.WithCancel(ctx)
	legacyFillCancel.Store(&stop)
	defer legacyFillCancel.Store(nil)
	err = s.restoreMonitorSubscriptions(live)
	legacyFillCancel.Store(nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("restore: %v (gate calls %d)", err, legacyFillCalls.Load())
	}
	if calls := legacyFillCalls.Load(); calls != 1 {
		t.Fatalf("gate calls: %d", calls)
	}
	s.monitor.mu.Lock()
	loaded := s.monitor.subscriptionsLoaded
	subs := len(s.monitor.teamSubs)
	s.monitor.mu.Unlock()
	if loaded || subs != 0 {
		t.Fatalf("cancel installed memory: loaded %v subscriptions %d", loaded, subs)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&unchanged); err != nil {
		t.Fatal(err)
	}
	if unchanged != raw {
		t.Fatalf("cancel rewritten the row:\n%s", unchanged)
	}

	removeLegacyFillView(t, s)
	if err := s.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatal(err)
	}
	listed, err := s.MonitorManage(ctx, MonitorRequest{Caller: goodKey, Action: "list"})
	if err != nil || !slices.Equal(listed.TeamMembers, []string{good[1].Name}) {
		t.Fatalf("kept subscription: %+v %v", listed.TeamMembers, err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&unchanged); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unchanged, legacyKey.ID) || !strings.Contains(unchanged, `"members"`) {
		t.Fatalf("legacy row was not filled: %s", unchanged)
	}
}

func TestStoredAddressFollowsItsHolder(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	coordSess := registerLaunchCohort(t, s, "codex", "addr-coord", 1, repo)[0]
	holder := registerLaunchCohort(t, s, "claude", "addr-holder", 1, repo)[0]
	if !holder.HoldsAddress || holder.Address == "" {
		t.Fatalf("holder address: held %v %q", holder.HoldsAddress, holder.Address)
	}
	coord := Key{Family: coordSess.Family, ID: coordSess.ID}
	listed, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team", Members: []string{holder.Address}})
	if err != nil || !slices.Equal(listed.TeamMembers, []string{holder.Address}) {
		t.Fatalf("address start: %+v %v", listed.TeamMembers, err)
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"member_keys":[""]`) {
		t.Fatalf("address stored a session key: %s", raw)
	}
	var launch string
	if err := s.db.QueryRowContext(ctx, `SELECT json_extract(wake_target,'$.launch_id') FROM sessions WHERE family=? AND id=?`, holder.Family, holder.ID).Scan(&launch); err != nil || launch == "" {
		t.Fatalf("launch: %q %v", launch, err)
	}
	next, err := s.Register(ctx, Registration{
		Family: "claude", ID: "addr-next", Repository: repo, Directory: repo, TTLSeconds: 3600,
		LaunchID: launch, Ancestors: []int{syntheticHost},
		WakeTarget: json.RawMessage(fmt.Sprintf(`{"claude_pid":%d}`, syntheticHost)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE names SET holder_id=? WHERE kind='alias' AND name=?`, next.ID, holder.Address); err != nil {
		t.Fatal(err)
	}
	observe := func(caller Key, state string) {
		t.Helper()
		now = now.Add(time.Millisecond)
		if err := s.Observe(ctx, Observation{Caller: caller, Activity: &ObservedValue{
			Source: "claude_registry", At: now.UnixMilli(), State: state,
		}}); err != nil {
			t.Fatalf("%s %s: %v", caller.ID, state, err)
		}
	}
	observe(Key{Family: next.Family, ID: next.ID}, "busy")
	observe(Key{Family: next.Family, ID: next.ID}, "idle")
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("successor alerts: %d", len(got))
	}
	observe(Key{Family: holder.Family, ID: holder.ID}, "busy")
	observe(Key{Family: holder.Family, ID: holder.ID}, "idle")
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("old session alerts: %d", len(got))
	}
}

func TestCohortAddressFollowsItsHolder(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	team := registerLaunchCohort(t, s, "claude", "cohort-addr", 2, repo)
	var coordSess, holder Session
	for _, sess := range team {
		if sess.HoldsAddress {
			holder = sess
			continue
		}
		coordSess = sess
	}
	if !holder.HoldsAddress || coordSess.ID == "" {
		t.Fatalf("cohort: holder %v coord %q", holder.HoldsAddress, coordSess.ID)
	}
	coord := Key{Family: coordSess.Family, ID: coordSess.ID}
	want := []string{holder.Address, coordSess.Name}
	slices.Sort(want)
	listed, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team"})
	if err != nil || !slices.Equal(listed.TeamMembers, want) {
		t.Fatalf("cohort addresses: %+v %v, want %v", listed.TeamMembers, err, want)
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var saved persistedMonitorSubscriptions
	if err := json.Unmarshal([]byte(raw), &saved); err != nil || len(saved.Team) != 1 {
		t.Fatalf("saved row: %s %v", raw, err)
	}
	keyForAddress := "missing"
	for i, name := range *saved.Team[0].Members {
		if name == holder.Address {
			keyForAddress = saved.Team[0].MemberKeys[i]
		}
	}
	if keyForAddress != "" {
		t.Fatalf("address key: %q in %s", keyForAddress, raw)
	}
	var launch string
	if err := s.db.QueryRowContext(ctx, `SELECT json_extract(wake_target,'$.launch_id') FROM sessions WHERE family=? AND id=?`, holder.Family, holder.ID).Scan(&launch); err != nil || launch == "" {
		t.Fatalf("launch: %q %v", launch, err)
	}
	next, err := s.Register(ctx, Registration{
		Family: "claude", ID: "cohort-next", Repository: repo, Directory: repo, TTLSeconds: 3600,
		LaunchID: launch, Ancestors: []int{syntheticHost},
		WakeTarget: json.RawMessage(fmt.Sprintf(`{"claude_pid":%d}`, syntheticHost)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE names SET holder_id=? WHERE kind='alias' AND name=?`, next.ID, holder.Address); err != nil {
		t.Fatal(err)
	}
	observe := func(caller Key, state string) {
		t.Helper()
		now = now.Add(time.Millisecond)
		if err := s.Observe(ctx, Observation{Caller: caller, Activity: &ObservedValue{
			Source: "claude_registry", At: now.UnixMilli(), State: state,
		}}); err != nil {
			t.Fatalf("%s %s: %v", caller.ID, state, err)
		}
	}
	observe(Key{Family: next.Family, ID: next.ID}, "busy")
	observe(Key{Family: next.Family, ID: next.ID}, "idle")
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("successor alerts: %d", len(got))
	}
	observe(Key{Family: holder.Family, ID: holder.ID}, "busy")
	observe(Key{Family: holder.Family, ID: holder.ID}, "idle")
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("old session alerts: %d", len(got))
	}
}

func TestMovedRepositoryAddressStaysOffTheRoster(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	left := testRepo(t)
	here := testRepo(t)
	launchLeft, err := s.CreateLaunch(ctx, LaunchTarget{
		Family: "claude", Directory: left, CLI: "/synthetic/cli", HostPID: syntheticHost,
	})
	if err != nil {
		t.Fatal(err)
	}
	wake := json.RawMessage(fmt.Sprintf(`{"claude_pid":%d}`, syntheticHost))
	first, err := s.Register(ctx, Registration{
		Family: "claude", ID: "moved-holder", Repository: left, Directory: left, TTLSeconds: 3600,
		LaunchID: launchLeft, Ancestors: []int{syntheticHost}, WakeTarget: wake,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !first.HoldsAddress || first.Address == "" {
		t.Fatalf("first address: held %v %q", first.HoldsAddress, first.Address)
	}
	oldAddress := first.Address
	launchHere, err := s.CreateLaunch(ctx, LaunchTarget{
		Family: "claude", Directory: here, CLI: "/synthetic/cli", HostPID: syntheticHost,
	})
	if err != nil {
		t.Fatal(err)
	}
	moved, err := s.Register(ctx, Registration{
		Family: "claude", ID: "moved-holder", Repository: here, Directory: here, TTLSeconds: 3600,
		LaunchID: launchHere, Ancestors: []int{syntheticHost}, WakeTarget: wake,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !moved.HoldsAddress || moved.Address == "" || moved.Address == oldAddress {
		t.Fatalf("moved address: held %v %q old %q", moved.HoldsAddress, moved.Address, oldAddress)
	}
	// The second session subscribes. The address from the repository the session
	// left still names it.
	if _, err := s.Register(ctx, Registration{
		Family: "claude", ID: "moved-coord", Repository: here, Directory: here, TTLSeconds: 3600,
		LaunchID: launchHere, Ancestors: []int{syntheticHost}, WakeTarget: wake,
	}); err != nil {
		t.Fatal(err)
	}
	var oldHolder string
	if err := s.db.QueryRowContext(ctx, `SELECT holder_id FROM names WHERE kind='alias' AND name=?`, oldAddress).Scan(&oldHolder); err != nil {
		t.Fatal(err)
	}
	if oldHolder != moved.ID {
		t.Fatalf("old address holder: %q", oldHolder)
	}
	// A second session does not take a holder that is still valid. Clear it so
	// this session still has the repository's address and does not hold it.
	if _, err := s.db.ExecContext(ctx, `UPDATE names SET holder_id='' WHERE kind='alias' AND name=?`, moved.Address); err != nil {
		t.Fatal(err)
	}
	current, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, moved.Family, moved.ID), s.now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if current.HoldsAddress || current.Address == "" {
		t.Fatalf("unheld address: held %v %q", current.HoldsAddress, current.Address)
	}
	coord, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, "claude", "moved-coord"), s.now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	caller := Key{Family: coord.Family, ID: coord.ID}
	listed, err := s.MonitorManage(ctx, MonitorRequest{Caller: caller, Action: "start", Kind: "team"})
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(listed.TeamMembers, oldAddress) {
		t.Fatalf("roster stored the old repository address: %+v", listed.TeamMembers)
	}
	wantName := current.Name
	if current.HoldsAddress {
		wantName = current.Address
	}
	if !slices.Contains(listed.TeamMembers, wantName) {
		t.Fatalf("roster missed the moved session: %+v want %s", listed.TeamMembers, wantName)
	}
	hookMember, ok, err := s.activeHookMember(ctx, s.now().UnixMilli(), Key{Family: moved.Family, ID: moved.ID})
	if err != nil || !ok || hookMember.address == oldAddress || hookMember.holdsAddr != current.HoldsAddress {
		t.Fatalf("hook member: %+v ok %v err %v", hookMember, ok, err)
	}
	observe := func(id, state string) {
		t.Helper()
		now = now.Add(time.Millisecond)
		if err := s.Observe(ctx, Observation{Caller: Key{Family: "claude", ID: id}, Activity: &ObservedValue{
			Source: "claude_registry", At: now.UnixMilli(), State: state,
		}}); err != nil {
			t.Fatalf("%s %s: %v", id, state, err)
		}
	}
	observe(moved.ID, "busy")
	observe(moved.ID, "idle")
	got := memberIdleAlerts(t, s, caller)
	if len(got) != 1 {
		t.Fatalf("idle alerts: %d, roster %+v", len(got), listed.TeamMembers)
	}
	for _, address := range []string{oldAddress, current.Address} {
		if address != "" && strings.Contains(got[0].Body, " ("+address+") ") {
			t.Fatalf("alert names %s: %s", address, got[0].Body)
		}
	}
	_, err = s.MonitorManage(ctx, MonitorRequest{Caller: caller, Action: "start", Kind: "team", Members: []string{oldAddress}})
	var refused Refusal
	if !errors.As(err, &refused) || refused.Code != "unknown_member" {
		t.Fatalf("old address: %v", err)
	}
}

func TestFutureIdleBoundDoesNotSuppress(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	seedState(t, root)
	s, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	team := registerLaunchCohort(t, s, "codex", "future", 2, repo)
	coord := Key{Family: team[0].Family, ID: team[0].ID}
	member := Key{Family: team[1].Family, ID: team[1].ID}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team", Members: []string{team[1].Name}}); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"busy", "idle"} {
		now = now.Add(time.Millisecond)
		if err := s.Observe(ctx, Observation{Caller: member, Activity: &ObservedValue{
			Source: "codex_rollout", At: now.UnixMilli(), State: state,
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("first idle: %d", len(got))
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var saved persistedMonitorSubscriptions
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Idle) != 1 {
		t.Fatalf("idle bounds: %+v", saved.Idle)
	}
	saved.Idle[0].At = now.Add(time.Hour).UnixMilli()
	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE settings SET value=? WHERE name=?`, string(data), monitorSubscriptionsSetting); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.now = func() time.Time { return now }
	if err := s.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"busy", "idle"} {
		now = now.Add(time.Millisecond)
		if err := s.Observe(ctx, Observation{Caller: member, Activity: &ObservedValue{
			Source: "codex_rollout", At: now.UnixMilli(), State: state,
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if got := memberIdleAlerts(t, s, coord); len(got) != 2 {
		t.Fatalf("idle after a future bound: %d", len(got))
	}
}

func TestEarlierIdleNowKeepsNewerBound(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	later := time.Date(2026, 12, 6, 12, 0, 1, 0, time.UTC)
	earlier := later.Add(-time.Second)
	now := later
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	team := registerLaunchCohort(t, s, "codex", "order", 2, repo)
	coord := Key{Family: team[0].Family, ID: team[0].ID}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "team", Members: []string{team[1].Name}}); err != nil {
		t.Fatal(err)
	}
	member := watchedMember{key: Key{Family: team[1].Family, ID: team[1].ID}, peer: team[1].Name, repository: repo}
	s.deliverMemberIdleAlert(ctx, later, coord, member, "busy", ObservedValue{State: "idle", At: later.UnixMilli()})
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("first idle: %d", len(got))
	}
	now = earlier
	s.deliverMemberIdleAlert(ctx, earlier, coord, member, "busy", ObservedValue{State: "idle", At: earlier.UnixMilli()})
	if got := memberIdleAlerts(t, s, coord); len(got) != 1 {
		t.Fatalf("earlier now erased the newer bound: %d", len(got))
	}
}

func TestMonitorSelectableAlertKindsAndCrossRepoMembers(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 8, 21, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	repoA := testRepo(t)
	repoB := testRepo(t)
	teamA := registerLaunchCohort(t, s, "claude", "coord-a", 2, repoA)
	coordA := teamA[0]
	unsubA := teamA[1]
	teamB := registerLaunchCohort(t, s, "codex", "team-b", 2, repoB)
	leadB := teamB[0]
	unwatchedB := teamB[1]
	if !leadB.HoldsAddress || leadB.Address == "" {
		t.Fatalf("expected leadB to hold participant address: %+v", leadB)
	}
	coordKey := Key{Family: coordA.Family, ID: coordA.ID}
	unsubKey := Key{Family: unsubA.Family, ID: unsubA.ID}

	// Invalid or duplicate alert kinds are refused.
	if _, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coordKey, Action: "start", Kind: "team",
		Members: []string{leadB.Address}, Kinds: []string{"bogus_kind"},
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid kind: got %v, want ErrInvalid", err)
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coordKey, Action: "start", Kind: "team",
		Members: []string{leadB.Address}, Kinds: []string{paneAlertPermission, paneAlertPermission},
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate kind: got %v, want ErrInvalid", err)
	}

	// Subscribe from repoA to leadB (in repoB) for permission_prompt only.
	res, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coordKey, Action: "start", Kind: "team",
		Members: []string{leadB.Address}, Kinds: []string{paneAlertPermission},
	})
	if err != nil {
		t.Fatalf("cross-repo team start failed: %v", err)
	}
	if !slices.Equal(res.TeamMembers, []string{leadB.Address}) || !slices.Equal(res.TeamKinds, []string{paneAlertPermission}) {
		t.Fatalf("unexpected monitor list: %+v", res)
	}

	// member_idle on leadB must NOT alert because only permission_prompt was selected.
	now = now.Add(time.Second)
	if err := s.Observe(ctx, Observation{
		Caller:   Key{Family: leadB.Family, ID: leadB.ID},
		Activity: &ObservedValue{Source: "codex_rollout", At: now.UnixMilli(), State: "busy"},
	}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Second)
	if err := s.Observe(ctx, Observation{
		Caller:   Key{Family: leadB.Family, ID: leadB.ID},
		Activity: &ObservedValue{Source: "codex_rollout", At: now.UnixMilli(), State: "idle"},
	}); err != nil {
		t.Fatal(err)
	}
	if got := memberIdleAlerts(t, s, coordKey); len(got) != 0 {
		t.Fatalf("expected 0 member_idle alerts when only permission_prompt selected, got %d", len(got))
	}

	// permission_prompt on leadB (in repoB) MUST alert coordA (in repoA).
	if err := s.ReportHookPaneAlert(ctx, Key{Family: leadB.Family, ID: leadB.ID}, paneAlertPermission, "Approve command?", "ev-1"); err != nil {
		t.Fatal(err)
	}
	// permission_prompt on unwatchedB (in repoB) must NOT alert coordA.
	if err := s.ReportHookPaneAlert(ctx, Key{Family: unwatchedB.Family, ID: unwatchedB.ID}, paneAlertPermission, "Approve other?", "ev-2"); err != nil {
		t.Fatal(err)
	}
	// limit_or_model_dialog on leadB must NOT alert because only permission_prompt was selected.
	if err := s.ReportHookPaneAlert(ctx, Key{Family: leadB.Family, ID: leadB.ID}, paneAlertLimitDialog, "Usage limit", "ev-3"); err != nil {
		t.Fatal(err)
	}
	inbox, err := s.ReadInbox(ctx, coordKey, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox.Messages) != 1 || !strings.Contains(inbox.Messages[0].Body, "["+paneAlertPermission+"]") || !strings.Contains(inbox.Messages[0].Body, leadB.Address) || !strings.Contains(inbox.Messages[0].Body, "repo "+memberRepoLabel(repoB)) {
		t.Fatalf("expected 1 cross-repo permission_prompt alert naming %s and repo, got: %+v", leadB.Address, inbox.Messages)
	}
	// Unsubscribed session in repoA must receive 0 alerts.
	unsubInbox, err := s.ReadInbox(ctx, unsubKey, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(unsubInbox.Messages) != 0 {
		t.Fatalf("expected 0 alerts for unsubscribed session, got: %+v", unsubInbox.Messages)
	}

	// Known participant address with expired holder is accepted on team start (restart gap).
	if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET expires_at=1 WHERE family=? AND id=?`, leadB.Family, leadB.ID); err != nil {
		t.Fatal(err)
	}
	gapRes, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coordKey, Action: "start", Kind: "team",
		Members: []string{leadB.Address}, Kinds: []string{paneAlertPermission},
	})
	if err != nil || !slices.Equal(gapRes.TeamMembers, []string{leadB.Address}) {
		t.Fatalf("known holderless address should be accepted during restart gap: %+v %v", gapRes, err)
	}

	// Downgrade-safe restore: unknown saved kind is dropped while keeping known kinds.
	var rawSaved string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&rawSaved); err != nil {
		t.Fatal(err)
	}
	patched := strings.Replace(rawSaved, `"permission_prompt"`, `"permission_prompt","future_kind"`, 1)
	if patched == rawSaved {
		t.Fatalf("expected saved row to contain permission_prompt: %s", rawSaved)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE settings SET value=? WHERE name=?`, patched, monitorSubscriptionsSetting); err != nil {
		t.Fatal(err)
	}
	s.monitor.mu.Lock()
	s.monitor.subscriptionsLoaded = false
	s.monitor.teamSubs = nil
	s.monitor.prSubs = nil
	if err := s.ensureMonitorSubscriptionsLocked(ctx); err != nil {
		s.monitor.mu.Unlock()
		t.Fatalf("restore with unknown kind failed: %v", err)
	}
	s.monitor.mu.Unlock()
	restored, err := s.MonitorManage(ctx, MonitorRequest{Caller: coordKey, Action: "list"})
	if err != nil || !slices.Equal(restored.TeamKinds, []string{paneAlertPermission}) {
		t.Fatalf("expected unknown kind dropped and permission_prompt kept, got: %+v %v", restored, err)
	}

	// PR monitor selectable kinds: subscribe to pr_state only, verify pr_checks is suppressed.
	prRes, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coordKey, Action: "start", Kind: "pr", Repo: "owner/repo", PR: 42,
		Kinds: []string{paneAlertPRState},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(prRes.PRs) != 1 || !slices.Equal(prRes.PRs[0].Kinds, []string{paneAlertPRState}) {
		t.Fatalf("unexpected PR monitor list: %+v", prRes.PRs)
	}
	k := prMonitorKey{subscriber: coordKey, repo: "owner/repo", pr: 42}
	sub := s.monitor.prSubs[k]
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{State: "open", HeadSHA: strings.Repeat("a", 40), ChecksDigest: "d1", ChecksSummary: "in_progress=1"})
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{State: "open", HeadSHA: strings.Repeat("a", 40), ChecksDigest: "d2", ChecksSummary: "success=1"})
	inbox, err = s.ReadInbox(ctx, coordKey, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox.Messages) != 1 {
		t.Fatalf("expected pr_checks suppressed when only pr_state selected, got %d messages: %+v", len(inbox.Messages), inbox.Messages)
	}
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{State: "closed", Merged: true, HeadSHA: strings.Repeat("a", 40)})
	inbox, err = s.ReadInbox(ctx, coordKey, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox.Messages) != 2 || !strings.Contains(inbox.Messages[1].Body, "["+paneAlertPRState+"]") {
		t.Fatalf("expected pr_state alert on merge, got: %+v", inbox.Messages)
	}
}

func TestReadGitHubPRChecksSettledFlags(t *testing.T) {
	head := strings.Repeat("a", 40)
	pullJSON := `{"state":"open","merged":false,"head":{"sha":"` + head + `"}}`

	cases := []struct {
		name        string
		runsJSON    string
		wantFailure bool
		wantSettled bool
	}{
		{
			name:        "no checks not settled",
			runsJSON:    `{"check_runs":[]}`,
			wantFailure: false,
			wantSettled: false,
		},
		{
			name:        "passing and in progress",
			runsJSON:    `{"check_runs":[{"id":1,"status":"completed","conclusion":"success"},{"id":2,"status":"in_progress","conclusion":""}]}`,
			wantFailure: false,
			wantSettled: false,
		},
		{
			name:        "failure while queued",
			runsJSON:    `{"check_runs":[{"id":1,"status":"completed","conclusion":"failure"},{"id":2,"status":"queued","conclusion":""}]}`,
			wantFailure: true,
			wantSettled: false,
		},
		{
			name:        "all settled passing",
			runsJSON:    `{"check_runs":[{"id":1,"status":"completed","conclusion":"success"},{"id":2,"status":"completed","conclusion":"skipped"},{"id":3,"status":"completed","conclusion":"neutral"}]}`,
			wantFailure: false,
			wantSettled: true,
		},
		{
			name:        "all settled with timed_out",
			runsJSON:    `{"check_runs":[{"id":1,"status":"completed","conclusion":"timed_out"},{"id":2,"status":"completed","conclusion":"success"}]}`,
			wantFailure: true,
			wantSettled: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap, err := readGitHubPR("owner/repo", 1038, func(args ...string) ([]byte, error) {
				if len(args) >= 2 && args[1] == "repos/owner/repo/pulls/1038" {
					return []byte(pullJSON), nil
				}
				return []byte(tc.runsJSON), nil
			})
			if err != nil {
				t.Fatalf("readGitHubPR: %v", err)
			}
			if snap.ChecksHasFailure != tc.wantFailure || snap.ChecksSettled != tc.wantSettled {
				t.Fatalf("flags = (failure=%t settled=%t), want (failure=%t settled=%t)",
					snap.ChecksHasFailure, snap.ChecksSettled, tc.wantFailure, tc.wantSettled)
			}
		})
	}
}

func TestMonitorPRChecksSettled(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	s, _ := testStore(t)
	s.now = func() time.Time { return now }

	repo := testRepo(t)
	team := registerLaunchCohort(t, s, "agy", "coord-1038", 1, repo)
	coordKey := Key{Family: team[0].Family, ID: team[0].ID}

	// 1. Default omitted kinds must preserve pr_checks only (no duplicate pr_checks_settled wake).
	if _, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coordKey, Action: "start", Kind: "pr", Repo: "owner/repo", PR: 100,
	}); err != nil {
		t.Fatal(err)
	}
	kDef := prMonitorKey{subscriber: coordKey, repo: "owner/repo", pr: 100}
	subDef := s.monitor.prSubs[kDef]
	h1 := strings.Repeat("1", 40)
	s.deliverPRUpdates(ctx, now, kDef, subDef, prSnapshot{
		State: "open", HeadSHA: h1, ChecksDigest: "d0", ChecksSummary: "in_progress=1",
	})
	s.deliverPRUpdates(ctx, now, kDef, subDef, prSnapshot{
		State: "open", HeadSHA: h1, ChecksDigest: "d1", ChecksSummary: "success=1", ChecksSettled: true,
	})
	inbox, err := s.ReadInbox(ctx, coordKey, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox.Messages) != 1 || !strings.Contains(inbox.Messages[0].Body, "["+paneAlertPRChecks+"]") {
		t.Fatalf("default kinds should emit only 1 pr_checks alert, got: %+v", inbox.Messages)
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coordKey, Action: "stop", Kind: "pr", Repo: "owner/repo", PR: 100,
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Explicit pr_checks_settled suppresses intermediate passing ticks and wakes once on first failure and once on settled.
	prRes, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coordKey, Action: "start", Kind: "pr", Repo: "owner/repo", PR: 1038,
		Kinds: []string{paneAlertPRChecksSettled, paneAlertPRState},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(prRes.PRs) != 1 || !slices.Equal(prRes.PRs[0].Kinds, []string{paneAlertPRChecksSettled, paneAlertPRState}) {
		t.Fatalf("unexpected PR monitor list: %+v", prRes.PRs)
	}
	k := prMonitorKey{subscriber: coordKey, repo: "owner/repo", pr: 1038}
	sub := s.monitor.prSubs[k]

	// Baseline: in_progress=2, queued=1 -> 0 wakes.
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h1, ChecksDigest: "h1-0", ChecksSummary: "in_progress=2, queued=1",
	})
	// Intermediate passing ticks -> 0 wakes.
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h1, ChecksDigest: "h1-1", ChecksSummary: "in_progress=2, success=1",
	})
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h1, ChecksDigest: "h1-2", ChecksSummary: "in_progress=1, success=2",
	})
	inbox, err = s.ReadInbox(ctx, coordKey, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox.Messages) != 1 {
		t.Fatalf("intermediate ticks must emit 0 wakes, got %d messages: %+v", len(inbox.Messages), inbox.Messages)
	}

	// All settled passing -> 1 wake.
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h1, ChecksDigest: "h1-3", ChecksSummary: "success=3", ChecksSettled: true,
	})
	// Repeat poll on same settled head -> 0 extra wakes.
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h1, ChecksDigest: "h1-3", ChecksSummary: "success=3", ChecksSettled: true,
	})
	inbox, err = s.ReadInbox(ctx, coordKey, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox.Messages) != 2 || !strings.Contains(inbox.Messages[1].Body, "["+paneAlertPRChecksSettled+"]") || !strings.Contains(inbox.Messages[1].Body, "checks settled for "+h1) {
		t.Fatalf("expected 1 settled wake for h1, got: %+v", inbox.Messages)
	}

	// New head h2 resets dedup flags: pr_state fires once; checks start in_progress -> 0 check wakes.
	h2 := strings.Repeat("2", 40)
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h2, ChecksDigest: "h2-0", ChecksSummary: "in_progress=3",
	})
	// First failure while others still run -> 1 wake (check failure).
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h2, ChecksDigest: "h2-1", ChecksSummary: "failure=1, in_progress=2", ChecksHasFailure: true,
	})
	// Second failure while still running -> 0 extra wakes.
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h2, ChecksDigest: "h2-2", ChecksSummary: "failure=2, in_progress=1", ChecksHasFailure: true,
	})
	inbox, err = s.ReadInbox(ctx, coordKey, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox.Messages) != 4 || !strings.Contains(inbox.Messages[2].Body, "["+paneAlertPRState+"]") || !strings.Contains(inbox.Messages[3].Body, "check failure for "+h2) {
		t.Fatalf("expected pr_state + single first-failure wake for h2, got: %+v", inbox.Messages)
	}

	// All settled on h2 -> 1 settled wake.
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h2, ChecksDigest: "h2-3", ChecksSummary: "failure=2, success=1", ChecksHasFailure: true, ChecksSettled: true,
	})
	inbox, err = s.ReadInbox(ctx, coordKey, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox.Messages) != 5 || !strings.Contains(inbox.Messages[4].Body, "checks settled for "+h2) {
		t.Fatalf("expected 1 settled wake for h2, got: %+v", inbox.Messages)
	}

	// New head h3: failure and settlement happen in the same poll -> 1 pr_checks_settled wake, not 2.
	h3 := strings.Repeat("3", 40)
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h3, ChecksDigest: "h3-0", ChecksSummary: "in_progress=1",
	})
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h3, ChecksDigest: "h3-1", ChecksSummary: "failure=1", ChecksHasFailure: true, ChecksSettled: true,
	})
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h3, ChecksDigest: "h3-1", ChecksSummary: "failure=1", ChecksHasFailure: true, ChecksSettled: true,
	})
	inbox, err = s.ReadInbox(ctx, coordKey, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox.Messages) != 7 || !strings.Contains(inbox.Messages[5].Body, "["+paneAlertPRState+"]") || !strings.Contains(inbox.Messages[6].Body, "checks settled for "+h3) {
		t.Fatalf("expected pr_state + single combined wake for h3, got: %+v", inbox.Messages)
	}

	// Late-appearing check run (e.g. a needs: job created after an earlier job settled) re-arms settled wake on same head.
	h4 := strings.Repeat("4", 40)
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h4, ChecksDigest: "h4-0", ChecksSummary: "in_progress=1",
	})
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h4, ChecksDigest: "h4-1", ChecksSummary: "success=1", ChecksSettled: true,
	})
	// Dependent job appears and runs, then completes -> must emit a new settled wake for the final result.
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h4, ChecksDigest: "h4-2", ChecksSummary: "in_progress=1, success=1",
	})
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h4, ChecksDigest: "h4-3", ChecksSummary: "failure=1, success=1", ChecksHasFailure: true, ChecksSettled: true,
	})
	// Fast re-run completes between polls (same check count, new digest, no pending poll in between) -> must emit settled wake.
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h4, ChecksDigest: "h4-4", ChecksSummary: "success=2", ChecksSettled: true,
	})
	// Repeat poll with unchanged settled digest -> 0 extra wakes.
	s.deliverPRUpdates(ctx, now, k, sub, prSnapshot{
		State: "open", HeadSHA: h4, ChecksDigest: "h4-4", ChecksSummary: "success=2", ChecksSettled: true,
	})
	inbox, err = s.ReadInbox(ctx, coordKey, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox.Messages) != 11 ||
		!strings.Contains(inbox.Messages[7].Body, "["+paneAlertPRState+"]") ||
		!strings.Contains(inbox.Messages[8].Body, "checks settled for "+h4+": success=1") ||
		!strings.Contains(inbox.Messages[9].Body, "checks settled for "+h4+": failure=1, success=1") ||
		!strings.Contains(inbox.Messages[10].Body, "checks settled for "+h4+": success=2") {
		t.Fatalf("expected late-appearing and fast-rerun check runs to re-arm settled wakes for h4, got: %+v", inbox.Messages)
	}
}

func TestMonitorPRChecksSettledFirstPollActionable(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 12, 16, 50, 0, 0, time.UTC)

	cases := []struct {
		name       string
		runsJSON   string
		wantSubstr string
	}{
		{
			name:       "already failing with queued job",
			runsJSON:   `{"check_runs":[{"id":1,"status":"completed","conclusion":"failure"},{"id":2,"status":"queued","conclusion":""}]}`,
			wantSubstr: "check failure for ",
		},
		{
			name:       "already settled passing",
			runsJSON:   `{"check_runs":[{"id":1,"status":"completed","conclusion":"success"}]}`,
			wantSubstr: "checks settled for ",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := testStore(t)
			s.now = func() time.Time { return now }
			repo := testRepo(t)
			team := registerLaunchCohort(t, s, "agy", "coord-first", 1, repo)
			coordKey := Key{Family: team[0].Family, ID: team[0].ID}

			head := strings.Repeat("d", 40)
			pullJSON := `{"state":"open","merged":false,"head":{"sha":"` + head + `"}}`
			s.monitor.fetchPR = func(_ context.Context, r string, pr int) (prSnapshot, error) {
				return readGitHubPR(r, pr, func(args ...string) ([]byte, error) {
					if len(args) >= 2 && strings.HasPrefix(args[1], "repos/owner/repo/pulls/") {
						return []byte(pullJSON), nil
					}
					return []byte(tc.runsJSON), nil
				})
			}
			if _, err := s.MonitorManage(ctx, MonitorRequest{
				Caller: coordKey, Action: "start", Kind: "pr", Repo: "owner/repo", PR: 1046,
				Kinds: []string{paneAlertPRChecksSettled},
			}); err != nil {
				t.Fatal(err)
			}

			// First poll delivers 1 wake; identical second poll deduplicates.
			s.githubMonitorStep(ctx)
			s.githubMonitorStep(ctx)

			inbox, err := s.ReadInbox(ctx, coordKey, 0, 20)
			if err != nil {
				t.Fatal(err)
			}
			if len(inbox.Messages) != 1 || !strings.Contains(inbox.Messages[0].Body, "["+paneAlertPRChecksSettled+"]") || !strings.Contains(inbox.Messages[0].Body, tc.wantSubstr+head) {
				t.Fatalf("expected 1 first-poll %q wake, got: %+v", tc.wantSubstr, inbox.Messages)
			}
		})

		t.Run("switch-from-default-"+tc.name, func(t *testing.T) {
			s, _ := testStore(t)
			s.now = func() time.Time { return now }
			repo := testRepo(t)
			team := registerLaunchCohort(t, s, "agy", "coord-switch", 1, repo)
			coordKey := Key{Family: team[0].Family, ID: team[0].ID}

			head := strings.Repeat("e", 40)
			pullJSON := `{"state":"open","merged":false,"head":{"sha":"` + head + `"}}`
			s.monitor.fetchPR = func(_ context.Context, r string, pr int) (prSnapshot, error) {
				return readGitHubPR(r, pr, func(args ...string) ([]byte, error) {
					if len(args) >= 2 && strings.HasPrefix(args[1], "repos/owner/repo/pulls/") {
						return []byte(pullJSON), nil
					}
					return []byte(tc.runsJSON), nil
				})
			}
			// Default start + baseline poll must not consume pr_checks_settled state.
			if _, err := s.MonitorManage(ctx, MonitorRequest{
				Caller: coordKey, Action: "start", Kind: "pr", Repo: "owner/repo", PR: 1046,
			}); err != nil {
				t.Fatal(err)
			}
			s.githubMonitorStep(ctx)

			// Switch to pr_checks_settled; next poll must emit 1 wake and subsequent identical poll deduplicates.
			if _, err := s.MonitorManage(ctx, MonitorRequest{
				Caller: coordKey, Action: "start", Kind: "pr", Repo: "owner/repo", PR: 1046,
				Kinds: []string{paneAlertPRChecksSettled},
			}); err != nil {
				t.Fatal(err)
			}
			s.githubMonitorStep(ctx)
			s.githubMonitorStep(ctx)

			inbox, err := s.ReadInbox(ctx, coordKey, 0, 20)
			if err != nil {
				t.Fatal(err)
			}
			if len(inbox.Messages) != 1 || !strings.Contains(inbox.Messages[0].Body, "["+paneAlertPRChecksSettled+"]") || !strings.Contains(inbox.Messages[0].Body, tc.wantSubstr+head) {
				t.Fatalf("expected 1 wake after switching from default to pr_checks_settled (%q), got: %+v", tc.wantSubstr, inbox.Messages)
			}
		})
	}
}
