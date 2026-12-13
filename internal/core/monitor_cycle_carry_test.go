package core

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMonitorCarryOverAcrossContextCyclePickup(t *testing.T) {
	ctx := context.Background()
	f := newCycleFixture(t)

	peerKey := Key{Family: "codex", ID: "synthetic-watched-peer"}
	peer := join(t, f.s, peerKey.Family, peerKey.ID, f.repo)
	watchedLabel := peer.Name
	if peer.Address != "" {
		watchedLabel = peer.Address
	}

	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller:  f.k,
		Action:  "start",
		Kind:    "team",
		Members: []string{watchedLabel},
		Kinds:   []string{paneAlertMemberIdle, paneAlertPermission},
	}); err != nil {
		t.Fatalf("team start: %v", err)
	}
	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller: f.k,
		Action: "start",
		Kind:   "pr",
		Repo:   "rwcii/koinon",
		PR:     1015,
		Kinds:  []string{paneAlertPRState, paneAlertPRChecks},
	}); err != nil {
		t.Fatalf("pr start: %v", err)
	}

	checksDigest := "digest-before-reset"
	checksSummary := "in_progress=1"
	f.s.monitor.fetchPR = func(_ context.Context, _ string, _ int) (prSnapshot, error) {
		return prSnapshot{
			State:         "open",
			Merged:        false,
			HeadSHA:       "0123456789abcdef0123456789abcdef01234567",
			ChecksSummary: checksSummary,
			ChecksDigest:  checksDigest,
		}, nil
	}
	f.s.githubMonitorStep(ctx)

	f.s.deliverMemberIdleAlert(ctx, f.clock, f.k, watchedMember{
		key:        peerKey,
		peer:       peer.Name,
		address:    peer.Address,
		repository: f.repo,
	}, "busy", ObservedValue{State: "idle"})

	v, name, successor := setupWaitingPickupSuccessor(t, f, "synthetic-monitor-carry-successor")

	checksDigest = "digest-after-reset"
	checksSummary = "success=1"

	if _, err := f.s.ContextCyclePickup(ctx, successor, "synthetic-epoch-2", v.ID, v.Revision, name, PickupResumeNextTurn, "restored"); err != nil {
		t.Fatalf("ContextCyclePickup: %v", err)
	}

	got, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: successor, Action: "list"})
	if err != nil {
		t.Fatalf("successor monitor list: %v", err)
	}
	if !slices.Equal(got.TeamRepositories, []string{f.session.Repository}) {
		t.Fatalf("TeamRepositories = %v, want [%s]", got.TeamRepositories, f.session.Repository)
	}
	if !slices.Equal(got.TeamMembers, []string{watchedLabel}) {
		t.Fatalf("TeamMembers = %v, want [%s]", got.TeamMembers, watchedLabel)
	}
	if !slices.Equal(got.TeamKinds, []string{paneAlertMemberIdle, paneAlertPermission}) {
		t.Fatalf("TeamKinds = %v, want [member_idle permission_prompt]", got.TeamKinds)
	}
	if len(got.PRs) != 1 || got.PRs[0].Repo != "rwcii/koinon" || got.PRs[0].PR != 1015 || !slices.Equal(got.PRs[0].Kinds, []string{paneAlertPRChecks, paneAlertPRState}) {
		t.Fatalf("PRs = %+v, want rwcii/koinon#1015 [pr_checks pr_state]", got.PRs)
	}
	prevList, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: f.k, Action: "list"})
	if err != nil {
		t.Fatalf("predecessor monitor list: %v", err)
	}
	if len(prevList.TeamRepositories) != 0 || len(prevList.PRs) != 0 {
		t.Fatalf("predecessor kept subscriptions: %+v", prevList)
	}

	f.s.githubMonitorStep(ctx)
	inbox, err := f.s.ReadInbox(ctx, successor, 0, 20)
	if err != nil {
		t.Fatalf("successor inbox: %v", err)
	}
	foundPRChecks := false
	for _, msg := range inbox.Messages {
		if msg.SystemKind == paneAlertKind && strings.Contains(msg.Body, "PR update [pr_checks] for rwcii/koinon#1015") {
			foundPRChecks = true
			break
		}
	}
	if !foundPRChecks {
		t.Fatalf("expected carried PR subscription to deliver pr_checks alert to successor; messages=%+v", inbox.Messages)
	}

	f.clock = f.clock.Add(10 * time.Second)
	f.s.deliverMemberIdleAlert(ctx, f.clock, successor, watchedMember{
		key:        peerKey,
		peer:       peer.Name,
		address:    peer.Address,
		repository: f.repo,
	}, "busy", ObservedValue{State: "idle"})
	inboxAfter, err := f.s.ReadInbox(ctx, successor, 0, 20)
	if err != nil {
		t.Fatalf("successor inbox after idle: %v", err)
	}
	for _, msg := range inboxAfter.Messages {
		if msg.SystemKind == paneAlertKind && strings.Contains(msg.Body, "Team alert [member_idle]") {
			t.Fatalf("expected carried member_idle bound to suppress alert within 5m; got %+v", msg)
		}
	}

	// Simulate a daemon restart by clearing in-memory monitor maps before restoring.
	f.s.monitor.mu.Lock()
	f.s.monitor.subscriptionsLoaded = false
	f.s.monitor.teamSubs = nil
	f.s.monitor.prSubs = nil
	f.s.monitor.idleAlertAt = nil
	f.s.monitor.mu.Unlock()
	if err := f.s.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatalf("restoreMonitorSubscriptions: %v", err)
	}
	restored, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: successor, Action: "list"})
	if err != nil {
		t.Fatalf("restored monitor list: %v", err)
	}
	if !slices.Equal(restored.TeamRepositories, []string{f.session.Repository}) || len(restored.PRs) != 1 || restored.PRs[0].PR != 1015 {
		t.Fatalf("restored subscriptions = %+v, want team + PR #1015", restored)
	}
}

func TestMonitorCarryOverDoesNotClobberSuccessorSubscriptions(t *testing.T) {
	ctx := context.Background()
	f := newCycleFixture(t)

	peer := join(t, f.s, "codex", "synthetic-peer-noclobb", f.repo)
	watchedLabel := peer.Name
	if peer.Address != "" {
		watchedLabel = peer.Address
	}

	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller:  f.k,
		Action:  "start",
		Kind:    "team",
		Members: []string{watchedLabel},
		Kinds:   []string{paneAlertPermission},
	}); err != nil {
		t.Fatalf("predecessor team start: %v", err)
	}
	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller: f.k,
		Action: "start",
		Kind:   "pr",
		Repo:   "rwcii/koinon",
		PR:     1015,
		Kinds:  []string{paneAlertPRState},
	}); err != nil {
		t.Fatalf("predecessor pr 1015 start: %v", err)
	}
	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller: f.k,
		Action: "start",
		Kind:   "pr",
		Repo:   "rwcii/koinon",
		PR:     1014,
	}); err != nil {
		t.Fatalf("predecessor pr 1014 start: %v", err)
	}

	v, name, successor := setupWaitingPickupSuccessor(t, f, "synthetic-noclobb-successor")

	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller:  successor,
		Action:  "start",
		Kind:    "team",
		Members: []string{watchedLabel},
		Kinds:   []string{paneAlertMemberIdle},
	}); err != nil {
		t.Fatalf("successor team start: %v", err)
	}
	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller: successor,
		Action: "start",
		Kind:   "pr",
		Repo:   "rwcii/koinon",
		PR:     1015,
		Kinds:  []string{paneAlertPRChecks},
	}); err != nil {
		t.Fatalf("successor pr 1015 start: %v", err)
	}

	if _, err := f.s.ContextCyclePickup(ctx, successor, "synthetic-epoch-2", v.ID, v.Revision, name, PickupResumeNextTurn, "restored"); err != nil {
		t.Fatalf("ContextCyclePickup: %v", err)
	}

	got, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: successor, Action: "list"})
	if err != nil {
		t.Fatalf("successor list: %v", err)
	}
	if !slices.Equal(got.TeamKinds, []string{paneAlertMemberIdle}) {
		t.Fatalf("successor TeamKinds = %v, want [member_idle] (must not be clobbered)", got.TeamKinds)
	}
	if len(got.PRs) != 2 {
		t.Fatalf("successor PRs = %+v, want 2 (1014 carried + 1015 preserved)", got.PRs)
	}
	byPR := map[int]PRMonitorEntry{}
	for _, entry := range got.PRs {
		byPR[entry.PR] = entry
	}
	if !slices.Equal(byPR[1015].Kinds, []string{paneAlertPRChecks}) {
		t.Fatalf("PR #1015 kinds = %v, want [pr_checks] (must not be clobbered)", byPR[1015].Kinds)
	}
	if _, ok := byPR[1014]; !ok {
		t.Fatalf("PR #1014 was not carried over: %+v", got.PRs)
	}
}

func TestMonitorCarryOverLeavesUnreadableRowUnchanged(t *testing.T) {
	ctx := context.Background()
	f := newCycleFixture(t)

	v, name, successor := setupWaitingPickupSuccessor(t, f, "synthetic-unreadable-successor")

	if _, err := f.s.db.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES(?,?,?)
		ON CONFLICT(name) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		monitorSubscriptionsSetting, `{`, f.clock.UnixMilli()); err != nil {
		t.Fatalf("corrupt settings row: %v", err)
	}

	done, err := f.s.ContextCyclePickup(ctx, successor, "synthetic-epoch-2", v.ID, v.Revision, name, PickupResumeNextTurn, "restored")
	if err != nil || done.State != cycleComplete {
		t.Fatalf("ContextCyclePickup with unreadable monitor row: done=%+v err=%v", done, err)
	}

	var raw string
	if err := f.s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw); err != nil {
		t.Fatalf("read monitor row: %v", err)
	}
	if raw != `{` {
		t.Fatalf("unreadable monitor row changed to %q, want '{'", raw)
	}
}

func registerRealCycleSuccessor(t *testing.T, f *cycleFixture, successorID string) Key {
	t.Helper()
	ctx := context.Background()
	launch, err := f.s.CreateLaunch(ctx, LaunchTarget{
		Family:    "claude",
		Directory: f.repo,
		CLI:       "/synthetic/cli",
		HostPID:   4242,
	})
	if err != nil {
		t.Fatalf("create launch: %v", err)
	}
	reg, err := f.s.Register(ctx, Registration{
		Family:     "claude",
		ID:         successorID,
		Repository: f.repo,
		Directory:  f.repo,
		WakeTarget: json.RawMessage(`{"claude_pid":4242}`),
		TTLSeconds: 300,
		LaunchID:   launch,
		Ancestors:  []int{4242},
		Tmux:       &TmuxPane{Socket: "/tmp/synthetic-socket", Pane: "%3"},
		ToolCall:   true,
	})
	if err != nil {
		t.Fatalf("register real successor: %v", err)
	}
	if !reg.HoldsAddress || reg.Address != f.session.Address {
		t.Fatalf("real successor did not take address %q: holds=%v addr=%q succession=%+v",
			f.session.Address, reg.HoldsAddress, reg.Address, reg.Succession)
	}
	prev := f.reload(t, f.k)
	if prev.State != "retired" {
		t.Fatalf("expected predecessor to be retired after real succession, got state=%q", prev.State)
	}
	return Key{Family: "claude", ID: successorID}
}

func TestMonitorCarryOverAcrossRealSuccessionAndPrune(t *testing.T) {
	ctx := context.Background()
	f := newCycleFixture(t)

	peer := join(t, f.s, "codex", "synthetic-peer-real-succ", f.repo)
	watchedLabel := peer.Name
	if peer.Address != "" {
		watchedLabel = peer.Address
	}

	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller:  f.k,
		Action:  "start",
		Kind:    "team",
		Members: []string{watchedLabel},
		Kinds:   []string{paneAlertPermission},
	}); err != nil {
		t.Fatalf("team start: %v", err)
	}
	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller: f.k,
		Action: "start",
		Kind:   "pr",
		Repo:   "rwcii/koinon",
		PR:     1015,
	}); err != nil {
		t.Fatalf("pr start: %v", err)
	}

	checksDigest := "before-real-succ"
	checksSummary := "in_progress=1"
	f.s.monitor.fetchPR = func(_ context.Context, _ string, _ int) (prSnapshot, error) {
		return prSnapshot{
			State:         "open",
			HeadSHA:       "0123456789abcdef0123456789abcdef01234567",
			ChecksSummary: checksSummary,
			ChecksDigest:  checksDigest,
		}, nil
	}
	f.s.githubMonitorStep(ctx)

	f.observe(t, f.k, 800, "synthetic-epoch-1")
	v := f.status(t, f.k)
	if v == nil || v.State != cycleWaitingReady {
		t.Fatalf("admit: %+v", v)
	}
	name := f.handoff(t, "claude", "2026-12-11-065500.md", "synthetic handoff")
	if _, err := f.s.ContextCycleReady(ctx, f.k, "synthetic-epoch-1", v.ID, v.Revision, name); err != nil {
		t.Fatalf("ready: %v", err)
	}
	f.step(t)
	f.step(t)
	f.step(t)
	v = f.status(t, f.k)
	if v == nil || v.State != cycleWaitingPickup {
		t.Fatalf("waiting_pickup: %+v", v)
	}

	successor := registerRealCycleSuccessor(t, f, "synthetic-epoch-2")

	checksDigest = "changed-during-pickup"
	checksSummary = "success=1"
	if recips := f.s.teamMonitorRecipients(ctx, f.session.Repository); len(recips) != 0 {
		t.Fatalf("retired requester must not receive team alerts before pickup: %+v", recips)
	}
	f.s.githubMonitorStep(ctx)

	// Simulate a daemon restart while waiting_pickup to verify pending requester retention.
	f.s.monitor.mu.Lock()
	f.s.monitor.subscriptionsLoaded = false
	f.s.monitor.teamSubs = nil
	f.s.monitor.prSubs = nil
	f.s.monitor.idleAlertAt = nil
	f.s.monitor.mu.Unlock()
	if err := f.s.restoreMonitorSubscriptions(ctx); err != nil {
		t.Fatalf("restore during waiting_pickup: %v", err)
	}

	if _, err := f.s.ContextCyclePickup(ctx, successor, "synthetic-epoch-2", v.ID, v.Revision, name, PickupResumeNextTurn, "restored"); err != nil {
		t.Fatalf("ContextCyclePickup: %v", err)
	}
	got, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: successor, Action: "list"})
	if err != nil {
		t.Fatalf("successor list: %v", err)
	}
	if !slices.Equal(got.TeamRepositories, []string{f.session.Repository}) || !slices.Equal(got.TeamKinds, []string{paneAlertPermission}) {
		t.Fatalf("team not carried across real succession + prune: %+v", got)
	}
	if len(got.PRs) != 1 || got.PRs[0].Repo != "rwcii/koinon" || got.PRs[0].PR != 1015 {
		t.Fatalf("PR not carried across real succession + prune: %+v", got)
	}
}

func TestMonitorPrunesRetiredRequesterAfterCycleEndsWithoutPickup(t *testing.T) {
	ctx := context.Background()
	f := newCycleFixture(t)

	peer := join(t, f.s, "codex", "synthetic-peer-abort", f.repo)
	watchedLabel := peer.Name
	if peer.Address != "" {
		watchedLabel = peer.Address
	}

	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller:  f.k,
		Action:  "start",
		Kind:    "team",
		Members: []string{watchedLabel},
	}); err != nil {
		t.Fatalf("team start: %v", err)
	}
	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller: f.k,
		Action: "start",
		Kind:   "pr",
		Repo:   "rwcii/koinon",
		PR:     1015,
	}); err != nil {
		t.Fatalf("pr start: %v", err)
	}

	f.observe(t, f.k, 800, "synthetic-epoch-1")
	v := f.status(t, f.k)
	if v == nil || v.State != cycleWaitingReady {
		t.Fatalf("admit: %+v", v)
	}
	name := f.handoff(t, "claude", "2026-12-11-065600.md", "synthetic handoff")
	if _, err := f.s.ContextCycleReady(ctx, f.k, "synthetic-epoch-1", v.ID, v.Revision, name); err != nil {
		t.Fatalf("ready: %v", err)
	}
	f.step(t)
	f.step(t)
	f.step(t)

	_ = registerRealCycleSuccessor(t, f, "synthetic-epoch-2")

	if _, err := f.s.SetContextEnableNow(roomCtx("disable"), f.session.Name, false); err != nil {
		t.Fatalf("disable cycle: %v", err)
	}
	f.s.teamMonitorRecipients(ctx, f.session.Repository)
	f.s.githubMonitorStep(ctx)

	f.s.monitor.mu.Lock()
	teamCount := len(f.s.monitor.teamSubs)
	prCount := len(f.s.monitor.prSubs)
	f.s.monitor.mu.Unlock()
	if teamCount != 0 || prCount != 0 {
		t.Fatalf("expected retired requester subscriptions to be pruned after cycle ended without pickup; team=%d pr=%d", teamCount, prCount)
	}
}

func TestContextCyclePickupSamplesDeadlineAfterMonitorLock(t *testing.T) {
	ctx := context.Background()
	f := newCycleFixture(t)
	v, name, successor := setupWaitingPickupSuccessor(t, f, "synthetic-deadline-successor")
	fixtureExec(f.s, `UPDATE sessions SET expires_at=? WHERE family=? AND id=?`, v.StageDeadline+60_000, successor.Family, successor.ID)

	var clockMu sync.Mutex
	cur := time.UnixMilli(v.StageDeadline - 1).UTC()
	f.s.now = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return cur
	}

	// Hold monitor.mu while pickup reaches the write boundary just before StageDeadline,
	// then advance past the deadline before releasing so the post-lock clock check rejects it.
	entered := make(chan struct{})
	f.s.pickupWrite = func() { close(entered) }

	f.s.monitor.mu.Lock()
	errCh := make(chan error, 1)
	go func() {
		_, err := f.s.ContextCyclePickup(ctx, successor, "synthetic-epoch-2", v.ID, v.Revision, name, PickupResumeNextTurn, "restored")
		errCh <- err
	}()
	select {
	case <-entered:
	case err := <-errCh:
		f.s.monitor.mu.Unlock()
		t.Fatalf("ContextCyclePickup returned before pickupWrite: %v", err)
	}
	clockMu.Lock()
	cur = time.UnixMilli(v.StageDeadline + 1).UTC()
	clockMu.Unlock()
	f.s.monitor.mu.Unlock()

	if err := <-errCh; !errors.Is(err, ErrCycleChanged) {
		t.Fatalf("ContextCyclePickup past deadline after waiting on monitor.mu: got %v, want ErrCycleChanged", err)
	}
}

func TestMonitorPRFetchInFlightDuringSuccessionDoesNotPrune(t *testing.T) {
	ctx := context.Background()
	f := newCycleFixture(t)

	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller: f.k,
		Action: "start",
		Kind:   "pr",
		Repo:   "rwcii/koinon",
		PR:     1015,
		Kinds:  []string{paneAlertPRChecks},
	}); err != nil {
		t.Fatalf("pr start: %v", err)
	}

	f.observe(t, f.k, 800, "synthetic-epoch-1")
	v := f.status(t, f.k)
	if v == nil || v.State != cycleWaitingReady {
		t.Fatalf("admit: %+v", v)
	}
	name := f.handoff(t, "claude", "2026-12-11-070500.md", "synthetic handoff")
	if _, err := f.s.ContextCycleReady(ctx, f.k, "synthetic-epoch-1", v.ID, v.Revision, name); err != nil {
		t.Fatalf("ready: %v", err)
	}
	f.step(t)
	f.step(t)
	f.step(t)
	v = f.status(t, f.k)
	if v == nil || v.State != cycleWaitingPickup {
		t.Fatalf("waiting_pickup: %+v", v)
	}

	var successor Key
	f.s.monitor.fetchPR = func(_ context.Context, _ string, _ int) (prSnapshot, error) {
		successor = registerRealCycleSuccessor(t, f, "synthetic-epoch-2")
		return prSnapshot{
			State:         "closed",
			Merged:        false,
			HeadSHA:       "0123456789abcdef0123456789abcdef01234567",
			ChecksSummary: "success=1",
			ChecksDigest:  "closed-digest",
		}, nil
	}
	f.s.githubMonitorStep(ctx)

	if _, err := f.s.ContextCyclePickup(ctx, successor, "synthetic-epoch-2", v.ID, v.Revision, name, PickupResumeNextTurn, "restored"); err != nil {
		t.Fatalf("ContextCyclePickup: %v", err)
	}
	got, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: successor, Action: "list"})
	if err != nil {
		t.Fatalf("successor list: %v", err)
	}
	if len(got.PRs) != 1 || got.PRs[0].Repo != "rwcii/koinon" || got.PRs[0].PR != 1015 {
		t.Fatalf("expected PR subscription to survive in-flight terminal fetch during succession; got %+v", got.PRs)
	}
}

func TestMonitorTeamPruneFencesPendingCycleAdmittedMidScan(t *testing.T) {
	ctx := context.Background()
	f := newCycleFixture(t)

	peer := join(t, f.s, "codex", "synthetic-peer-midscan", f.repo)
	watchedLabel := peer.Name
	if peer.Address != "" {
		watchedLabel = peer.Address
	}

	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller:  f.k,
		Action:  "start",
		Kind:    "team",
		Members: []string{watchedLabel},
		Kinds:   []string{paneAlertPermission},
	}); err != nil {
		t.Fatalf("team start: %v", err)
	}

	var v *CycleView
	var name string
	var successor Key
	hooked := false
	f.s.monitor.teamScanAfterPending = func() {
		if hooked {
			return
		}
		hooked = true
		f.observe(t, f.k, 800, "synthetic-epoch-1")
		v = f.status(t, f.k)
		if v == nil || v.State != cycleWaitingReady {
			t.Fatalf("admit: %+v", v)
		}
		name = f.handoff(t, "claude", "2026-12-11-074000.md", "synthetic handoff")
		if _, err := f.s.ContextCycleReady(ctx, f.k, "synthetic-epoch-1", v.ID, v.Revision, name); err != nil {
			t.Fatalf("ready: %v", err)
		}
		f.step(t)
		f.step(t)
		f.step(t)
		v = f.status(t, f.k)
		if v == nil || v.State != cycleWaitingPickup {
			t.Fatalf("waiting_pickup: %+v", v)
		}
		successor = registerRealCycleSuccessor(t, f, "synthetic-epoch-2")
	}

	if recips := f.s.teamMonitorRecipients(ctx, f.session.Repository); len(recips) != 0 {
		t.Fatalf("retired requester must not receive alerts: %+v", recips)
	}

	if _, err := f.s.ContextCyclePickup(ctx, successor, "synthetic-epoch-2", v.ID, v.Revision, name, PickupResumeNextTurn, "restored"); err != nil {
		t.Fatalf("ContextCyclePickup: %v", err)
	}
	got, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: successor, Action: "list"})
	if err != nil {
		t.Fatalf("successor list: %v", err)
	}
	if !slices.Equal(got.TeamRepositories, []string{f.session.Repository}) || !slices.Equal(got.TeamKinds, []string{paneAlertPermission}) {
		t.Fatalf("expected team subscription to survive mid-scan cycle admission and succession; got %+v", got)
	}
}

func TestMonitorPRChecksSettledCarryOver(t *testing.T) {
	ctx := context.Background()
	f := newCycleFixture(t)

	if _, err := f.s.MonitorManage(ctx, MonitorRequest{
		Caller: f.k,
		Action: "start",
		Kind:   "pr",
		Repo:   "rwcii/koinon",
		PR:     1038,
		Kinds:  []string{paneAlertPRChecksSettled},
	}); err != nil {
		t.Fatalf("pr start: %v", err)
	}

	head := strings.Repeat("c", 40)
	snap := prSnapshot{
		State:         "open",
		HeadSHA:       head,
		ChecksDigest:  "d0",
		ChecksSummary: "in_progress=2",
	}
	f.s.monitor.fetchPR = func(_ context.Context, _ string, _ int) (prSnapshot, error) {
		return snap, nil
	}
	// Baseline + first failure notified before context cycle.
	f.s.githubMonitorStep(ctx)
	snap = prSnapshot{
		State:            "open",
		HeadSHA:          head,
		ChecksDigest:     "d1",
		ChecksSummary:    "failure=1, in_progress=1",
		ChecksHasFailure: true,
	}
	f.s.githubMonitorStep(ctx)

	v, name, successor := setupWaitingPickupSuccessor(t, f, "synthetic-pr-settled-carry-successor")
	if _, err := f.s.ContextCyclePickup(ctx, successor, "synthetic-epoch-2", v.ID, v.Revision, name, PickupResumeNextTurn, "restored"); err != nil {
		t.Fatalf("ContextCyclePickup: %v", err)
	}

	got, err := f.s.MonitorManage(ctx, MonitorRequest{Caller: successor, Action: "list"})
	if err != nil {
		t.Fatalf("successor list: %v", err)
	}
	if len(got.PRs) != 1 || got.PRs[0].PR != 1038 || !slices.Equal(got.PRs[0].Kinds, []string{paneAlertPRChecksSettled}) {
		t.Fatalf("PRs = %+v, want #1038 [pr_checks_settled]", got.PRs)
	}

	// Another failure on the same head while still running must stay deduplicated on the successor.
	snap = prSnapshot{
		State:            "open",
		HeadSHA:          head,
		ChecksDigest:     "d2",
		ChecksSummary:    "failure=2, in_progress=1",
		ChecksHasFailure: true,
	}
	f.s.githubMonitorStep(ctx)
	inbox, err := f.s.ReadInbox(ctx, successor, 0, 20)
	if err != nil {
		t.Fatalf("successor inbox after second failure: %v", err)
	}
	for _, msg := range inbox.Messages {
		if msg.SystemKind == paneAlertKind {
			t.Fatalf("expected carried failure dedup flag to suppress second failure wake, got: %+v", inbox.Messages)
		}
	}

	// All checks settle -> successor receives the single settled wake.
	snap = prSnapshot{
		State:            "open",
		HeadSHA:          head,
		ChecksDigest:     "d3",
		ChecksSummary:    "failure=2, success=1",
		ChecksHasFailure: true,
		ChecksSettled:    true,
	}
	f.s.githubMonitorStep(ctx)
	inbox, err = f.s.ReadInbox(ctx, successor, 0, 20)
	if err != nil {
		t.Fatalf("successor inbox after settled: %v", err)
	}
	foundSettled := false
	for _, msg := range inbox.Messages {
		if msg.SystemKind == paneAlertKind && strings.Contains(msg.Body, "PR update [pr_checks_settled] for rwcii/koinon#1038: checks settled for "+head) {
			foundSettled = true
			break
		}
	}
	if !foundSettled {
		t.Fatalf("expected carried pr_checks_settled subscription to deliver settled wake; messages=%+v", inbox.Messages)
	}
}
