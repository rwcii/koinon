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
