package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A session's own threshold replaces its family's while it is set, keeps the Enable and its
// revision, and 0 returns the session to its family threshold (#391).
func TestContextSessionThreshold(t *testing.T) {
	s, _ := testStore(t)
	// Each clock reading is 1 ms after the one before, so the test holds when the clock moves
	// between two readings (#502).
	var tick atomic.Int64
	start := time.Now()
	s.now = func() time.Time { return start.Add(time.Duration(tick.Add(1)) * time.Millisecond) }
	withCycleAvailable(t)
	a := join(t, s, "claude", "synthetic-a", "")
	k := Key{"claude", "synthetic-a"}
	enableOf := func() ContextEnable {
		t.Helper()
		enables, err := s.contextEnables(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return enables[k]
	}
	if _, err := s.SetContextThreshold(roomCtx("context-threshold"), a.Name, 101); !errors.Is(err, ErrInvalid) {
		t.Fatalf("threshold 101: %v", err)
	}
	if _, err := s.SetContextThreshold(roomCtx("context-threshold"), "no-such-peer", 40); !errors.Is(err, ErrPeerNotFound) {
		t.Fatalf("unknown peer: %v", err)
	}
	// Without an Enable row, the threshold adds one that is off.
	e, err := s.SetContextThreshold(roomCtx("context-threshold"), a.Name, 40)
	if err != nil || e.Enabled || e.Revision != 1 || e.Threshold != 40 || enableOf() != e {
		t.Fatalf("first threshold: %+v %v %+v", e, err, enableOf())
	}
	if p := s.sessionContextPolicy(k, enableOf(), s.now().UnixMilli()); p.Threshold != 40 || p.Mode != ContextHandoffCycle {
		t.Fatalf("policy: %+v", p)
	}
	on, err := s.SetContextEnableNow(roomCtx("context-enable"), a.Name, true)
	if err != nil || !on.Enabled || on.Revision != 2 || on.Threshold != 40 {
		t.Fatalf("enable keeps the threshold: %+v %v", on, err)
	}
	// A threshold change keeps the Enable revision, so an admitted cycle continues.
	if e, err := s.SetContextThreshold(roomCtx("context-threshold"), a.Name, 60); err != nil || e.Revision != 2 || !e.Enabled || enableOf().Threshold != 60 {
		t.Fatalf("change: %+v %v", e, err)
	}
	at := s.now().UnixMilli()
	if err := s.Observe(context.Background(), Observation{Caller: k, Context: &ObservedValue{Source: "claude_statusline", At: at,
		LimitTokens: int64p(1000), UsedTokens: int64p(500), Epoch: "synthetic-epoch"}}); err != nil {
		t.Fatal(err)
	}
	// Observe confirms the value at its own clock reading, so the rows are read after it (#502).
	now := s.now().UnixMilli()
	session := scanTestSession(t, s, k)
	if row := s.contextRowOf(session, enableOf(), now); row.Eligible || row.Reason != "below_threshold" || row.Threshold != 60 {
		t.Fatalf("at 60%%: %+v", row)
	}
	if _, err := s.SetContextThreshold(roomCtx("context-threshold"), a.Name, 40); err != nil {
		t.Fatal(err)
	}
	if row := s.contextRowOf(session, enableOf(), now); !row.Eligible || row.Threshold != 40 {
		t.Fatalf("at 40%%: %+v", row)
	}
	if e, err := s.SetContextThreshold(roomCtx("context-threshold"), a.Name, 0); err != nil || e.Threshold != 0 || s.sessionContextPolicy(k, enableOf(), now).Threshold != contextDefaultThreshold {
		t.Fatalf("back to the family: %+v %v", e, err)
	}
	if row := s.contextRowOf(session, enableOf(), now); row.Reason != "below_threshold" || row.Threshold != contextDefaultThreshold {
		t.Fatalf("family threshold: %+v", row)
	}
}

func TestContextShowReturnsWithinProbeBudget(t *testing.T) {
	d, root := startTestDaemon(t)
	secret, err := ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	sessions := make([]Session, 22)
	for i := range sessions {
		sessions[i] = join(t, d.store, "claude", fmt.Sprintf("synthetic-show-%d", i), "")
	}
	slices.SortFunc(sessions, func(a, b Session) int { return strings.Compare(a.Name, b.Name) })
	ready, unavailable := sessions[0], sessions[1]
	want := make([]string, 0, len(sessions))
	for _, session := range sessions {
		want = append(want, session.Name)
	}
	slow := sessions[2]
	if err := d.store.Observe(context.Background(), Observation{
		Caller: Key{slow.Family, slow.ID},
		Context: &ObservedValue{Source: "claude_statusline", At: d.store.now().UnixMilli(),
			LimitTokens: int64p(1000), UsedTokens: int64p(500), Epoch: "synthetic-epoch"},
	}); err != nil {
		t.Fatal(err)
	}

	var active, peak atomic.Int32
	prior := contextCycleProbe
	t.Cleanup(func() { contextCycleProbe = prior })
	release, cancel := context.WithCancel(context.Background())
	defer cancel()
	timer := time.AfterFunc(5*time.Second, cancel)
	defer timer.Stop()
	contextCycleProbe = func(_ *Store, ctx context.Context, k Key) CycleProbe {
		switch k.ID {
		case ready.ID:
			return CycleProbe{Entry: "koinon-pickup"}
		case unavailable.ID:
			return CycleProbe{Reason: "pickup_skill_missing", Step: "install the pickup skill"}
		}
		count := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); count > old && !peak.CompareAndSwap(old, count); old = peak.Load() {
		}
		select {
		case <-ctx.Done():
		case <-release.Done():
		}
		return CycleProbe{}
	}

	start := time.Now()
	status, reply := post(t, d.Addresses()[0], secret, "/v1/context/show", map[string]any{})
	if elapsed := time.Since(start); elapsed >= 4*time.Second {
		t.Fatalf("context show took %s", elapsed)
	}
	if n := peak.Load(); n < 2 || n > dashboardReadWorkers {
		t.Fatalf("peak probe concurrency = %d", n)
	}
	if status != 200 || reply["ok"] != true {
		t.Fatalf("show: %d %v", status, reply)
	}
	rows := reply["sessions"].([]any)
	got := make([]string, 0, len(rows))
	for _, value := range rows {
		row := value.(map[string]any)
		peer := row["peer"].(string)
		got = append(got, peer)
		switch peer {
		case ready.Name:
			if row["available"] != true || row["unavailable"] != nil {
				t.Fatalf("ready probe: %v", row)
			}
		case unavailable.Name:
			if row["available"] != false || row["unavailable"] != "pickup_skill_missing" || row["unavailable_step"] != "install the pickup skill" {
				t.Fatalf("completed refusal: %v", row)
			}
		default:
			if row["available"] != false || row["unavailable"] != "probe_timeout" {
				t.Fatalf("timed-out probe: %v", row)
			}
		}
		if peer == slow.Name && (row["used_tokens"] != float64(500) || row["observation_stale"] != nil) {
			t.Fatalf("stored observation on a timed-out probe: %v", row)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("sessions = %v, want %v", got, want)
	}
}

func TestContextShowReadsWaitingDialogWhenProbeSlotsAreFull(t *testing.T) {
	f := newCycleFixture(t)
	adapter := &fakeAdapter{pane: PaneState{Idle: true}, probe: CycleProbe{Entry: PickupSkillName},
		dialog: CycleDialog{Options: []string{"1"}, Digest: "synthetic-dialog"}}
	key, ready := grokReadySession(t, f, adapter)
	ctx := context.Background()
	waiting, err := f.s.advanceCycle(ctx, ready.ID, ready.Revision, cycleReady, cycleWaitingPrompt,
		"native_dialog", nil, func(n *cycleRow) { n.PromptFrom = cycleReady })
	if err != nil {
		t.Fatal(err)
	}
	peer := scanTestSession(t, f.s, key).Name
	for range cap(f.s.dashboardProbeSlots) {
		f.s.dashboardProbeSlots <- struct{}{}
	}

	check := func(t *testing.T, wantDialog bool) {
		t.Helper()
		_, views, _, err := f.s.ContextShow(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, view := range views {
			if view.Peer != peer {
				continue
			}
			if view.Available || view.Unavailable != "probe_timeout" || view.CycleState != cycleWaitingPrompt ||
				view.CycleID != waiting.ID || view.CycleRevision != waiting.Revision {
				t.Fatalf("timed-out view: %+v", view)
			}
			if (view.Dialog != nil) != wantDialog || (view.Dialog != nil && view.Dialog.Digest != adapter.dialog.Digest) {
				t.Fatalf("waiting dialog: %+v, want dialog %v", view.Dialog, wantDialog)
			}
			return
		}
		t.Fatalf("waiting peer %s missing: %+v", peer, views)
	}
	t.Run("independent dialog slots", func(t *testing.T) { check(t, true) })
	for range cap(f.s.dashboardDialogSlots) {
		f.s.dashboardDialogSlots <- struct{}{}
	}
	t.Run("dialog slots full", func(t *testing.T) { check(t, false) })
}

func scanTestSession(t *testing.T, s *Store, k Key) Session {
	t.Helper()
	session, err := scanSession(s.db.QueryRowContext(context.Background(), sessionQuery+` WHERE s.family=? AND s.id=?`, k.Family, k.ID), s.now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	return session
}

// The /v1 context routes change what the dashboard changes, and the audit record names the
// origin: the command line, or the calling session (#391).
func TestContextRoutes(t *testing.T) {
	d, root := startTestDaemon(t)
	withCycleAvailable(t)
	s := d.store
	a := join(t, s, "claude", "synthetic-a", "")
	b := join(t, s, "codex", "synthetic-b", "")
	secret, err := ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	address := d.Addresses()[0]
	call := func(path string, body map[string]any) (int, map[string]any) {
		t.Helper()
		return post(t, address, secret, path, body)
	}
	lastAudit := func() AuditRecord {
		t.Helper()
		records := auditAll(t, s)
		if len(records) == 0 {
			t.Fatal("no audit record")
		}
		return records[0]
	}
	if status, reply := call("/v1/context/set", map[string]any{"family": "claude", "mode": "handoff_cycle", "threshold": 80}); status != 200 ||
		policyOf(t, s, "claude").Threshold != 80 || lastAudit().Target != "context claude mode handoff_cycle threshold 80 by cli" {
		t.Fatalf("set: %d %v %+v", status, reply, lastAudit())
	}
	if status, _ := call("/v1/context/set", map[string]any{"family": "claude", "mode": "native_compaction", "threshold": 80}); status != 400 ||
		lastAudit().Result != "refused" || lastAudit().Target != "context claude by cli" {
		t.Fatalf("compaction for claude: %d %+v", status, lastAudit())
	}
	// An agent enables another session by name, and its own session without a peer.
	caller := map[string]any{"family": "codex", "id": "synthetic-b"}
	if status, reply := call("/v1/context/enable", map[string]any{"caller": caller, "peer": a.Name, "enabled": true}); status != 200 ||
		lastAudit().Target != "context enable "+a.Name+" on revision 1 by agent "+b.Name {
		t.Fatalf("agent enable: %d %v %+v", status, reply, lastAudit())
	}
	if status, _ := call("/v1/context/threshold", map[string]any{"caller": caller, "threshold": 30}); status != 200 ||
		lastAudit().Target != "context threshold "+b.Name+" 30 by agent "+b.Name {
		t.Fatalf("own threshold: %d %+v", status, lastAudit())
	}
	if status, _ := call("/v1/context/threshold", map[string]any{"peer": a.Name, "threshold": 50}); status != 200 ||
		lastAudit().Target != "context threshold "+a.Name+" 50 by cli" {
		t.Fatalf("cli threshold: %d %+v", status, lastAudit())
	}
	if status, _ := call("/v1/context/enable", map[string]any{"peer": a.Name}); status != 400 {
		t.Fatalf("enable without enabled: %d", status)
	}
	if status, reply := call("/v1/context/enable", map[string]any{"caller": map[string]any{"family": "codex", "id": "no-such"}, "enabled": true}); status != 403 {
		t.Fatalf("unknown caller: %d %v", status, reply)
	}
	status, reply := call("/v1/context/show", map[string]any{"after": ""})
	if status != 200 {
		t.Fatalf("show: %d %v", status, reply)
	}
	sessions := map[string]map[string]any{}
	for _, v := range reply["sessions"].([]any) {
		row := v.(map[string]any)
		sessions[row["peer"].(string)] = row
	}
	if row := sessions[a.Name]; row["enabled"] != true || row["threshold"] != float64(50) || row["threshold_source"] != "session" || row["enable_revision"] != float64(1) {
		t.Fatalf("show %s: %v", a.Name, row)
	}
	if row := sessions[b.Name]; row["enabled"] != false || row["threshold"] != float64(30) || row["mode"] != ContextNativeCompaction {
		t.Fatalf("show %s: %v", b.Name, row)
	}
	if status, _ := call("/v1/context/enable", map[string]any{"peer": a.Name, "enabled": false}); status != 200 ||
		lastAudit().Target != "context enable "+a.Name+" off revision 2 by cli" {
		t.Fatalf("cli disable: %d %+v", status, lastAudit())
	}
}

// context show selects active sessions before its page bound, so retained ended sessions
// never hide one, and pages by peer name (#391 review R1).
func TestContextShowSelectsActiveSessions(t *testing.T) {
	s, _ := testStore(t)
	a := join(t, s, "claude", "zz-active", "")
	now := s.now().UnixMilli()
	insert := func(prefix string, count int, expires int64) {
		t.Helper()
		if _, err := fixtureExec(s, `WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x<?)
			INSERT INTO sessions(family,id,repository,directory,wake_target,registered_at,renewed_at,expires_at,revision)
			SELECT 'claude',printf('%s-%04d',?,x),s.repository,s.directory,'{}',?,?,?,1
			FROM n CROSS JOIN sessions s WHERE s.family='claude' AND s.id='zz-active'`, count, prefix, now-2000, now-2000, expires); err != nil {
			t.Fatal(err)
		}
		if _, err := fixtureExec(s, `INSERT INTO names(name,kind,family,session_id)
			SELECT 'claude-synthetic-'||id,'peer',family,id FROM sessions WHERE id LIKE ?`, prefix+"-%"); err != nil {
			t.Fatal(err)
		}
	}
	insert("old", 1000, now-1)
	if _, truncated, err := s.List(context.Background()); err != nil || !truncated {
		t.Fatalf("fixture: %v %v", truncated, err)
	}
	_, views, next, err := s.ContextShow(context.Background(), "")
	if err != nil || len(views) != 1 || views[0].Peer != a.Name || next != "" {
		t.Fatalf("one active session behind 1,000 ended ones: %v %q %+v", err, next, views)
	}
	// 100 more active sessions fill a page; the continuation returns the rest.
	insert("live", contextShowPage, now+600_000)
	seen := map[string]bool{}
	after := ""
	for pages := 0; ; pages++ {
		_, views, next, err := s.ContextShow(context.Background(), after)
		if err != nil || pages > 2 {
			t.Fatalf("page %d: %v", pages, err)
		}
		for _, v := range views {
			if seen[v.Peer] {
				t.Fatalf("%s twice", v.Peer)
			}
			seen[v.Peer] = true
		}
		if next == "" {
			break
		}
		after = next
	}
	if len(seen) != contextShowPage+1 || !seen[a.Name] {
		t.Fatalf("pages returned %d sessions", len(seen))
	}
}

// A threshold change while the adapter probes is the threshold that admits the cycle and
// the one it records (#391 review R2).
func TestContextAdmissionRecordsTheThresholdInForce(t *testing.T) {
	f := newCycleFixture(t)
	if _, err := f.s.SetContextThreshold(roomCtx("context-threshold"), f.session.Name, 45); err != nil {
		t.Fatal(err)
	}
	previous := contextCycleProbe
	t.Cleanup(func() { contextCycleProbe = previous })
	changed := false
	contextCycleProbe = func(s *Store, ctx context.Context, k Key) CycleProbe {
		if !changed {
			changed = true
			if _, err := s.SetContextThreshold(roomCtx("context-threshold"), f.session.Name, 80); err != nil {
				t.Fatal(err)
			}
		}
		return previous(s, ctx, k)
	}
	f.observe(t, f.k, 900, "synthetic-epoch-1")
	if v := f.status(t, f.k); !changed || v == nil || v.Threshold != 80 {
		t.Fatalf("cycle: changed %v %+v", changed, v)
	}
}

// #910: a status-line refresh arriving after a listing starts must not report
// observation_future, while a genuinely future-dated observation still reports it.
func TestContextRowOfUsesPostEvidenceClock(t *testing.T) {
	s, _ := testStore(t)
	clock := s.now()
	s.now = func() time.Time { return clock }
	previous := contextCycleProbe
	t.Cleanup(func() { contextCycleProbe = previous })
	contextCycleProbe = func(*Store, context.Context, Key) CycleProbe { return CycleProbe{} }
	sess := join(t, s, "claude", "synthetic-910", "")
	k := Key{sess.Family, sess.ID}
	listingNow := clock.UnixMilli()

	// Status line refreshes 25 ms after listing started.
	clock = clock.Add(25 * time.Millisecond)
	limit, used := int64(1000), int64(300)
	if err := s.Observe(context.Background(), Observation{
		Caller:  k,
		Context: &ObservedValue{Source: "claude_statusline", At: clock.UnixMilli(), LimitTokens: &limit, UsedTokens: &used, Epoch: "epoch-910-1"},
	}); err != nil {
		t.Fatal(err)
	}
	row := s.contextRowOf(sess, ContextEnable{Enabled: true}, listingNow)
	if row.Reason == "observation_future" {
		t.Fatalf("refreshed observation misclassified as observation_future: %+v", row)
	}
	if row.Reason != "below_threshold" {
		t.Fatalf("refreshed observation: got reason %q, want below_threshold", row.Reason)
	}

	// A genuinely future-dated observation (ahead of s.now()) must still report observation_future.
	futureAt := clock.Add(5 * time.Second).UnixMilli()
	if err := s.Observe(context.Background(), Observation{
		Caller:  k,
		Context: &ObservedValue{Source: "claude_statusline", At: futureAt, LimitTokens: &limit, UsedTokens: &used, Epoch: "epoch-910-2"},
	}); err != nil {
		t.Fatal(err)
	}
	futureRow := s.contextRowOf(sess, ContextEnable{Enabled: true}, listingNow)
	if futureRow.Reason != "observation_future" {
		t.Fatalf("real future observation: got reason %q, want observation_future", futureRow.Reason)
	}
}
