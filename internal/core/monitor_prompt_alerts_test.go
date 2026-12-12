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
	if !strings.HasSuffix(alerts[0].Body, "\nCheck the member's live permission prompt.") {
		t.Fatalf("expected fixed-text permission_prompt body, got: %q", alerts[0].Body)
	}
	if strings.Contains(alerts[0].Body, "go test ./internal/core") || strings.Contains(alerts[0].Body, "Auto-review") {
		t.Fatalf("pane text must not leak into permission_prompt inbox alert: %q", alerts[0].Body)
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

	// Volatile timer ticks (including multi-unit 1h 02m 03s timers and arbitrary spinner verbs)
	// must NOT re-alert before the 5-minute cooldown.
	f.now = f.now.Add(5 * time.Second)
	f.setScreen("%2", makePrompt("Running… (17s)", "go test ./..."))
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("volatile timer row caused duplicate alert: got %d, want 1", got)
	}

	f.now = f.now.Add(5 * time.Second)
	f.setScreen("%2", makePrompt("◦ Working (1s • esc to interrupt)", "go test ./..."))
	f.s.paneWatchStep(ctx)
	f.now = f.now.Add(5 * time.Second)
	f.setScreen("%2", makePrompt("◦ Working (6s • esc to interrupt)", "go test ./..."))
	f.s.paneWatchStep(ctx)
	f.now = f.now.Add(5 * time.Second)
	f.setScreen("%2", makePrompt("◦ Working (11s • esc to interrupt)", "go test ./..."))
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("Codex hollow-bullet spinner row caused duplicate alert: got %d, want 1", got)
	}

	f.now = f.now.Add(5 * time.Second)
	f.setScreen("%2", makePrompt("• Working (1h 02m 03s • esc to interrupt)", "go test ./..."))
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("multi-unit elapsed timer caused duplicate alert: got %d, want 1", got)
	}

	f.now = f.now.Add(5 * time.Second)
	f.setScreen("%2", makePrompt("✻ Cogitating… (12s · esc to interrupt)", "go test ./..."))
	f.s.paneWatchStep(ctx)
	if got := len(f.coordAlerts(t)); got != 1 {
		t.Fatalf("custom spinner verb caused duplicate alert: got %d, want 1", got)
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

	// 4. Non-holder in same repo/role must NOT match the holder's rostered address.
	nonHolder := registerLaunchCohort(t, s, "claude", "mk-nonholder", 1, repo)[0]
	if nonHolder.HoldsAddress {
		t.Fatal("expected second session in same repo/family not to hold the address")
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{
		Caller:  coord,
		Action:  "start",
		Kind:    "team",
		Members: []string{holder.Address},
		MemberKinds: map[string][]string{
			nonHolder.Name: {paneAlertMemberIdle},
		},
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid when non-holder targets holder's address in member_kinds, got %v", err)
	}

	// 5. Dual-name roster [peer, address]: an override on one matching entry takes precedence
	// over the subscription-wide kinds fallback on the other matching entry.
	dualSub := teamSub{
		members: []string{holder.Name, holder.Address},
		keys:    []string{memberKey(holder.Family, holder.ID), ""},
		kinds:   []string{paneAlertPermission, paneAlertMemberIdle},
		memberKinds: map[string][]string{
			holder.Name: {paneAlertPermission},
		},
	}
	watched := watchedMember{
		key:       Key{Family: holder.Family, ID: holder.ID},
		peer:      holder.Name,
		address:   holder.Address,
		holdsAddr: true,
	}
	if !teamSubAllowsAlert(dualSub, watched, paneAlertPermission) {
		t.Fatal("expected permission_prompt allowed for dual-listed member")
	}
	if teamSubAllowsAlert(dualSub, watched, paneAlertMemberIdle) {
		t.Fatal("expected member_idle blocked when peer override restricts dual-listed member to permission_prompt")
	}
}
