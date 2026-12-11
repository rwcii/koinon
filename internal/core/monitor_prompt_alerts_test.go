package core

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPermissionPromptDedupAndFiveMinuteReminder(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "grok")
	ctx := context.Background()

	prompt := "  ┃\n  ┃  ›  Run tests\n  ┃  │ go test ./internal/core\n  ┃  Auto-review can't approve this action on its own.\n  ┃\n  ┃  2 (●) Yes, proceed\n  ┃  3 (○) No, reject (type to add feedback)\n  ┃\n  2/3:select  │  Tab:next option  │  Ctrl+f:expand\n"
	idle := "Done.\n  ╭──────╮\n  │ ❯    │\n  ╰──────╯\n"

	f.setScreen("%2", prompt)
	f.s.paneWatchStep(ctx)
	alerts := f.coordAlerts(t)
	if len(alerts) != 1 {
		t.Fatalf("got %d alerts, want 1: %+v", len(alerts), alerts)
	}
	if !strings.Contains(alerts[0].Body, "go test ./internal/core") || !strings.Contains(alerts[0].Body, "Auto-review can't approve this action on its own.") {
		t.Fatalf("expected bounded command and reason in alert body, got: %q", alerts[0].Body)
	}
	if strings.Contains(alerts[0].Body, "Yes, proceed") || strings.Contains(alerts[0].Body, "2/3:select") {
		t.Fatalf("expected menu chrome stripped from alert body, got: %q", alerts[0].Body)
	}

	// Polling repeatedly below 5 minutes suppresses duplicates.
	for _, step := range []time.Duration{5 * time.Second, 30 * time.Second, 4 * time.Minute} {
		f.now = f.now.Add(step)
		f.s.paneWatchStep(ctx)
	}
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("open prompt emitted duplicate alert before 5m: got %d", got)
	}

	// At 5 minutes still open, emit one reminder.
	f.now = f.now.Add(25 * time.Second)
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 2 {
		t.Fatalf("expected 5m reminder alert: got %d, want 2", got)
	}

	// Next poll 5s after reminder is suppressed again.
	f.now = f.now.Add(5 * time.Second)
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 2 {
		t.Fatalf("unexpected duplicate right after reminder: got %d", got)
	}

	// Clearing and re-opening immediately alerts again.
	f.setScreen("%2", idle)
	f.now = f.now.Add(5 * time.Second)
	f.s.paneWatchStep(ctx)
	f.setScreen("%2", prompt)
	f.now = f.now.Add(5 * time.Second)
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 3 {
		t.Fatalf("re-opened prompt did not alert: got %d, want 3", got)
	}
}

func TestPermissionPromptSummaryTruncation(t *testing.T) {
	parallelTest(t)

	longLines := make([]string, 0, 12)
	for i := 0; i < 12; i++ {
		longLines = append(longLines, "\x1b[32m┃ │ cmd-line-"+string(rune('a'+i))+"\x1b[0m\x07\u202e")
	}
	got := formatPermissionPromptSummary(strings.Join(longLines, "\n"))
	if !strings.HasSuffix(got, "\n> ... [truncated]") {
		t.Fatalf("expected truncation marker for >8 lines, got: %q", got)
	}
	if strings.Contains(got, "\x1b") || strings.Contains(got, "\x07") || strings.Contains(got, "\u202e") {
		t.Fatalf("expected ANSI, C0, and bidi Cf chars stripped, got: %q", got)
	}

	longSingle := strings.Repeat("x", permissionPromptMaxRunes+50)
	gotRunes := formatPermissionPromptSummary(longSingle)
	if !strings.HasSuffix(gotRunes, "\n> ... [truncated]") {
		t.Fatalf("expected truncation marker for >400 runes, got: %q", gotRunes)
	}
	trimmed := strings.TrimPrefix(strings.TrimSuffix(gotRunes, "\n> ... [truncated]"), "> ")
	if len([]rune(trimmed)) > permissionPromptMaxRunes {
		t.Fatalf("extracted text exceeded rune bound: %d", len([]rune(trimmed)))
	}

	// Credentials are redacted and command lines starting with "deny" or containing "ctrl+f:expand" are preserved.
	credPrompt := "curl -H 'Authorization: Bearer secret-tok-123' https://user:pw@example.com\ndeny all; # ctrl+f:expand\n1. Yes\n2. No\n"
	gotCred, fullCred := extractPermissionPromptText(credPrompt, false)
	if strings.Contains(gotCred, "secret-tok-123") || strings.Contains(gotCred, "user:pw") {
		t.Fatalf("credentials leaked in prompt summary: %q", gotCred)
	}
	if !strings.Contains(gotCred, "deny all;") {
		t.Fatalf("command line starting with 'deny' was dropped: %q", gotCred)
	}
	if !strings.Contains(fullCred, "deny all;") {
		t.Fatalf("full normalized text dropped command line: %q", fullCred)
	}

	// Collapse hint triggers truncation marker even under 8 lines.
	collapsed := "┃ │ set -euo pipefail\n┃ … Ctrl+F to expand\n┃ 2 (●) Yes, proceed\n"
	gotCollapsed, _ := extractPermissionPromptText(collapsed, false)
	if !strings.HasSuffix(gotCollapsed, "\n> ... [truncated]") {
		t.Fatalf("expected truncation marker for collapsed prompt, got: %q", gotCollapsed)
	}

	// Two long prompts differing only after 400 runes have distinct dedup digests.
	prefix := strings.Repeat("a", permissionPromptMaxRunes+10)
	_, fullA := extractPermissionPromptText(prefix+"-one", false)
	_, fullB := extractPermissionPromptText(prefix+"-two", false)
	if paneDigest(fullA) == paneDigest(fullB) {
		t.Fatal("distinct long prompts differing past 400 runes collided on dedup digest")
	}

	pureChrome := "Do you want to proceed?\n1. Yes\n2. No\nPress enter to confirm or esc to cancel\n"
	if gotChrome := formatPermissionPromptSummary(pureChrome); gotChrome != "" {
		t.Fatalf("expected pure chrome to yield empty summary, got: %q", gotChrome)
	}
}

func TestMonitorPerMemberAlertKinds(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	f := newPaneWatchFixture(t, "codex")
	f.s.paneWatch.mu.Lock()
	f.s.paneWatch.recipientFn = nil
	f.s.paneWatch.mu.Unlock()

	member1Name := sessionPeer(t, f.s, f.member)
	member2Name := sessionPeer(t, f.s, f.other)
	var repo1, repo2 string
	if err := f.s.db.QueryRowContext(ctx, `SELECT repository FROM sessions WHERE family=? AND id=?`, f.member.Family, f.member.ID).Scan(&repo1); err != nil {
		t.Fatalf("read repo1: %v", err)
	}
	if err := f.s.db.QueryRowContext(ctx, `SELECT repository FROM sessions WHERE family=? AND id=?`, f.other.Family, f.other.ID).Scan(&repo2); err != nil {
		t.Fatalf("read repo2: %v", err)
	}

	res, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller:  f.coord,
		Action:  "start",
		Kind:    "team",
		Members: []string{member1Name, member2Name},
		Kinds:   []string{paneAlertMemberIdle},
		MemberKinds: map[string][]string{
			member2Name: {paneAlertPermission},
		},
	})
	if err != nil {
		t.Fatalf("team start with member_kinds: %v", err)
	}
	if !slices.Equal(res.TeamKinds, []string{paneAlertMemberIdle}) {
		t.Fatalf("TeamKinds = %v, want [member_idle]", res.TeamKinds)
	}
	if !slices.Equal(res.TeamMemberKinds[member2Name], []string{paneAlertPermission}) {
		t.Fatalf("TeamMemberKinds = %+v, want %s:[permission_prompt]", res.TeamMemberKinds, member2Name)
	}

	m1 := watchedMember{key: f.member, peer: member1Name, repository: repo1}
	m2 := watchedMember{key: f.other, peer: member2Name, repository: repo2}
	if !f.s.subscriberWantsAlert(f.coord, m1, paneAlertMemberIdle) {
		t.Fatal("member1 should allow member_idle")
	}
	if f.s.subscriberWantsAlert(f.coord, m1, paneAlertPermission) {
		t.Fatal("member1 should block permission_prompt")
	}
	if !f.s.subscriberWantsAlert(f.coord, m2, paneAlertPermission) {
		t.Fatal("member2 should allow permission_prompt")
	}
	if f.s.subscriberWantsAlert(f.coord, m2, paneAlertMemberIdle) {
		t.Fatal("member2 should block member_idle")
	}

	// Invalid member_kinds requests are refused.
	for _, bad := range []MonitorRequest{
		{Caller: f.coord, Action: "start", Kind: "team", Members: []string{member1Name}, MemberKinds: map[string][]string{member1Name: {}}},
		{Caller: f.coord, Action: "start", Kind: "team", Members: []string{member1Name}, MemberKinds: map[string][]string{member1Name: {"bogus"}}},
		{Caller: f.coord, Action: "start", Kind: "team", Members: []string{member1Name}, MemberKinds: map[string][]string{member2Name: {paneAlertPermission}}},
		{Caller: f.coord, Action: "stop", Kind: "team", MemberKinds: map[string][]string{member1Name: {paneAlertPermission}}},
		{Caller: f.coord, Action: "list", MemberKinds: map[string][]string{member1Name: {paneAlertPermission}}},
		{Caller: f.coord, Action: "reset", MemberKinds: map[string][]string{member1Name: {paneAlertPermission}}},
		{Caller: f.coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 1014, MemberKinds: map[string][]string{member1Name: {paneAlertPermission}}},
	} {
		if _, err := f.s.MonitorManage(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("expected ErrInvalid for %+v, got %v", bad, err)
		}
	}

	// Simulate downgrade-safe restore with an unknown kind in persisted member_kinds.
	var raw string
	if err := f.s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw); err != nil {
		t.Fatalf("read settings: %v", err)
	}
	var saved persistedMonitorSubscriptions
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		t.Fatalf("unmarshal settings: %v", err)
	}
	saved.Team[0].MemberKinds[member2Name] = []string{paneAlertPermission, "future_alert_kind"}
	patched, err := json.Marshal(saved)
	if err != nil {
		t.Fatalf("marshal patched: %v", err)
	}
	if _, err := f.s.db.ExecContext(ctx, `UPDATE settings SET value=? WHERE name=?`, string(patched), monitorSubscriptionsSetting); err != nil {
		t.Fatalf("update settings: %v", err)
	}
	f.s.monitor.mu.Lock()
	f.s.monitor.subscriptionsLoaded = false
	f.s.monitor.teamSubs = nil
	f.s.monitor.prSubs = nil
	f.s.monitor.mu.Unlock()
	if err := f.s.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatalf("restoreMonitorSubscriptions: %v", err)
	}
	listed, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "list"})
	if err != nil {
		t.Fatalf("list after restore: %v", err)
	}
	if !slices.Equal(listed.TeamMemberKinds[member2Name], []string{paneAlertPermission}) {
		t.Fatalf("restored TeamMemberKinds = %+v, want %s:[permission_prompt]", listed.TeamMemberKinds, member2Name)
	}

	// If all saved kinds in a member's override are unknown on downgrade, drop that member rather than re-enabling excluded alerts.
	saved.Team[0].MemberKinds[member2Name] = []string{"future_only_kind"}
	patched2, err := json.Marshal(saved)
	if err != nil {
		t.Fatalf("marshal patched2: %v", err)
	}
	if _, err := f.s.db.ExecContext(ctx, `UPDATE settings SET value=? WHERE name=?`, string(patched2), monitorSubscriptionsSetting); err != nil {
		t.Fatalf("update settings 2: %v", err)
	}
	f.s.monitor.mu.Lock()
	f.s.monitor.subscriptionsLoaded = false
	f.s.monitor.teamSubs = nil
	f.s.monitor.prSubs = nil
	f.s.monitor.mu.Unlock()
	if err := f.s.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatalf("restoreMonitorSubscriptions 2: %v", err)
	}
	listed2, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.coord, Action: "list"})
	if err != nil {
		t.Fatalf("list after all-unknown restore: %v", err)
	}
	if slices.Contains(listed2.TeamMembers, member2Name) {
		t.Fatalf("expected member with all-unknown member_kinds to be dropped on restore, got TeamMembers=%v", listed2.TeamMembers)
	}
}

func TestPermissionPromptRedactionAndSafeFallback(t *testing.T) {
	parallelTest(t)

	cases := []struct {
		name   string
		input  string
		secret string
	}{
		{"double-quoted env", `PGPASSWORD="hunter2" psql`, "hunter2"},
		{"single-quoted env", `export API_TOKEN='abc123' ./deploy`, "abc123"},
		{"curl -u", `curl -u alice:s3cr3t https://example.com/`, "s3cr3t"},
		{"mysql -p", `mysql -pmysqlpw appdb`, "mysqlpw"},
		{"--password flag", `tool --password flagpw run`, "flagpw"},
		{"X-Api-Key header", `X-Api-Key: hdrsecret99`, "hdrsecret99"},
		{"Authorization token", `Authorization: token tokval88`, "tokval88"},
		{"wrapped Bearer", "Authorization: Bearer\nwrappedsecret77", "wrappedsecret77"},
		{"JSON password", `{"user":"a","password":"jsonpw66"}`, "jsonpw66"},
		{"colonless URL userinfo", `git clone https://ghp_urltok55@github.com/org/repo`, "ghp_urltok55"},
		{"empty-user URL userinfo", `redis://:redispw44@localhost:6379`, "redispw44"},
		{"PEM private key body", "cat <<EOF\n-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEAsecretbody33\n-----END RSA PRIVATE KEY-----\nEOF", "secretbody33"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := extractPermissionPromptText(tc.input, false)
			if strings.Contains(got, tc.secret) {
				t.Fatalf("secret %q leaked in %q", tc.secret, got)
			}
		})
	}

	// Clipped PEM END without BEGIN falls back to empty summary (fixed placeholder).
	if got, _ := extractPermissionPromptText("MIIEowIBAAKCAQEAbody\n-----END PRIVATE KEY-----", true); got != "" {
		t.Fatalf("expected clipped PEM body to fall back to fixed placeholder, got %q", got)
	}

	// --author= is NOT treated as a credential and distinct authors produce distinct digests.
	gotA, fullA := extractPermissionPromptText("git log --author=alice", false)
	gotB, fullB := extractPermissionPromptText("git log --author=bob", false)
	if !strings.Contains(gotA, "--author=alice") || !strings.Contains(gotB, "--author=bob") {
		t.Fatalf("expected --author= preserved, got %q and %q", gotA, gotB)
	}
	if paneDigest(fullA) == paneDigest(fullB) {
		t.Fatal("distinct --author prompts collided on dedup digest")
	}

	// Command lines mentioning collapse phrases inline are preserved (collapse regex is anchored).
	inlineCollapse := "rm -rf build # ... 3 more rows\n1. Yes\n2. No\n"
	gotInline, fullInline := extractPermissionPromptText(inlineCollapse, false)
	if !strings.Contains(gotInline, "rm -rf build # ... 3 more rows") || !strings.Contains(fullInline, "rm -rf build # ... 3 more rows") {
		t.Fatalf("command line with inline collapse words was dropped: got=%q full=%q", gotInline, fullInline)
	}
}

func TestPermissionPromptAnchoringTruncationAndOptions(t *testing.T) {
	parallelTest(t)

	// Claude: earlier numbered list in transcript must not enter the permission prompt alert.
	claudeRaw := strings.Join([]string{
		"1. Fix the parser",
		"2. Add tests",
		"Earlier explanation text.",
		"────────────────────────────────",
		"Bash command",
		"  git status --short",
		"Do you want to proceed?",
		"❯ 1. Yes",
		"  2. Yes, and don't ask again",
		"  3. No",
		"Esc to cancel",
	}, "\n")
	claudeObs := classifyClaudePane(claudeRaw)
	if claudeObs.permissionPrompt == "" {
		t.Fatal("expected Claude permission prompt")
	}
	if claudeObs.permissionTruncated {
		t.Fatal("short Claude dialog below border should not be marked truncated")
	}
	claudeBody, _ := extractPermissionPromptText(claudeObs.permissionPrompt, claudeObs.permissionTruncated)
	if strings.Contains(claudeBody, "Fix the parser") || strings.Contains(claudeBody, "Earlier explanation") {
		t.Fatalf("Claude transcript leaked into prompt alert: %q", claudeBody)
	}
	if !strings.Contains(claudeBody, "git status --short") {
		t.Fatalf("expected Claude command in alert, got: %q", claudeBody)
	}

	// Codex: blank row right above the 8-line clip window must still mark truncation.
	codexClipped := strings.Join([]string{
		"Would you like to run the following command?",
		"$ rm -rf /important",
		"",
		"echo line2",
		"echo line3",
		"echo line4",
		"echo line5",
		"echo line6",
		"echo line7",
		"echo line8",
		"",
		"› 1. Yes, proceed",
		"  2. No, reject",
		"Press enter to confirm or esc to cancel",
	}, "\n")
	codexObs := classifyCodexPane(codexClipped)
	if !codexObs.permissionTruncated {
		t.Fatal("expected clipped Codex window with blank row at clip edge to set permissionTruncated")
	}
	codexBody, _ := extractPermissionPromptText(codexObs.permissionPrompt, codexObs.permissionTruncated)
	if !strings.HasSuffix(codexBody, "\n> ... [truncated]") {
		t.Fatalf("expected truncation marker for clipped Codex prompt, got: %q", codexBody)
	}

	// agy: static ctrl+g edit/expand hint must NOT mark truncated, and 4. No, cancel must be stripped.
	agyRaw := strings.Join([]string{
		"Requesting permission for:",
		"uname -s",
		"Run this command?",
		"> 1. Yes, allow once",
		"  2. Yes, allow uname for this session",
		"  3. Yes, always allow uname",
		"  4. No, cancel",
		"",
		"  " + agyDialogHint,
		"esc to cancel",
	}, "\n")
	agyObs := classifyAgyPane(agyRaw)
	if agyObs.permissionPrompt == "" {
		t.Fatal("expected agy permission prompt")
	}
	if agyObs.permissionTruncated {
		t.Fatal("agy static ctrl+g edit/expand hint falsely marked prompt truncated")
	}
	agyBody, _ := extractPermissionPromptText(agyObs.permissionPrompt, agyObs.permissionTruncated)
	if !strings.Contains(agyBody, "uname -s") {
		t.Fatalf("expected agy command in alert, got: %q", agyBody)
	}
	if strings.Contains(agyBody, "No, cancel") || strings.Contains(agyBody, "[truncated]") {
		t.Fatalf("expected agy options stripped and no false truncation, got: %q", agyBody)
	}

	// Codex MCP & Grok 4 (○) options are stripped.
	mcpBody, _ := extractPermissionPromptText("Call tool deploy\n1. Allow\n2. Cancel\nenter to submit | esc to cancel\n", false)
	if strings.Contains(mcpBody, "2. Cancel") || strings.Contains(mcpBody, "enter to submit") {
		t.Fatalf("Codex MCP menu not stripped: %q", mcpBody)
	}
	grokBody, _ := extractPermissionPromptText("┃ │ ls -la\n┃ 1 (●) Allow once\n┃ 4 (○) Never allow: ls\n", false)
	if strings.Contains(grokBody, "Never allow") {
		t.Fatalf("Grok option 4 not stripped: %q", grokBody)
	}
}

func TestPermissionPromptVolatileTimerDedupAndReplacement(t *testing.T) {
	parallelTest(t)
	f := newPaneWatchFixture(t, "codex")
	ctx := context.Background()

	makePrompt := func(timer, cmd string) string {
		return strings.Join([]string{
			"Would you like to run the following command?",
			timer,
			"$ " + cmd,
			"› 1. Yes, proceed",
			"  2. No, reject",
			"Press enter to confirm or esc to cancel",
		}, "\n")
	}

	f.setScreen("%2", makePrompt("Running… (12s)", "go test ./..."))
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("got %d alerts, want 1", got)
	}

	// Volatile timer ticks must NOT re-alert before the 5-minute cooldown.
	f.now = f.now.Add(5 * time.Second)
	f.setScreen("%2", makePrompt("Running… (17s)", "go test ./..."))
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("volatile timer row caused duplicate alert: got %d, want 1", got)
	}

	// A genuinely different prompt replacing the open prompt without a sampled close alerts immediately.
	f.now = f.now.Add(5 * time.Second)
	f.setScreen("%2", makePrompt("Running… (22s)", "git push origin develop"))
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 2 {
		t.Fatalf("replacement prompt did not alert immediately: got %d, want 2", got)
	}
}

func TestMonitorMemberKindsSymmetricAddressAlias(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := testRepo(t)
	coordSess := registerLaunchCohort(t, s, "codex", "mk-coord", 1, repo)[0]
	holder := registerLaunchCohort(t, s, "claude", "mk-holder", 1, repo)[0]
	if !holder.HoldsAddress || holder.Address == "" {
		t.Fatalf("holder address: held %v %q", holder.HoldsAddress, holder.Address)
	}
	coord := Key{Family: coordSess.Family, ID: coordSess.ID}

	// 1. Passing peer name in Members and participant address in MemberKinds succeeds.
	res, err := s.MonitorManage(ctx, MonitorRequest{
		Caller:  coord,
		Action:  "start",
		Kind:    "team",
		Members: []string{holder.Name},
		MemberKinds: map[string][]string{
			holder.Address: {paneAlertPermission},
		},
	})
	if err != nil {
		t.Fatalf("team start with address in member_kinds failed: %v", err)
	}
	if len(res.TeamMemberKinds) != 1 {
		t.Fatalf("expected 1 member_kinds entry, got %+v", res.TeamMemberKinds)
	}

	// 2. Passing participant address in Members and peer name in MemberKinds succeeds.
	res2, err := s.MonitorManage(ctx, MonitorRequest{
		Caller:  coord,
		Action:  "start",
		Kind:    "team",
		Members: []string{holder.Address},
		MemberKinds: map[string][]string{
			holder.Name: {paneAlertPermission},
		},
	})
	if err != nil {
		t.Fatalf("team start with peer name in member_kinds failed: %v", err)
	}
	if len(res2.TeamMemberKinds) != 1 {
		t.Fatalf("expected 1 member_kinds entry, got %+v", res2.TeamMemberKinds)
	}

	// 3. Direct symmetric fallback: roster stored peer name + session key, member_kinds passes participant address.
	resolved, err := s.resolveTeamMemberKindsLocked(
		ctx,
		coordSess,
		map[string][]string{holder.Address: {paneAlertPermission}},
		[]string{holder.Name},
		[]string{memberKey(holder.Family, holder.ID)},
	)
	if err != nil {
		t.Fatalf("symmetric address-for-peer fallback failed: %v", err)
	}
	if !slices.Equal(resolved[holder.Name], []string{paneAlertPermission}) {
		t.Fatalf("resolved = %+v, want %s:[permission_prompt]", resolved, holder.Name)
	}
}
