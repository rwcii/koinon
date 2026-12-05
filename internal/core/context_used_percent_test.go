package core

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"
)

func TestObserveAndPeerStatusCarryUsedPercent(t *testing.T) {
	ctx := context.Background()
	s, _ := testStore(t)
	clock := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { return clock }

	id := "11111111-2222-3333-4444-555555555555"
	k := Key{Family: "claude", ID: id}
	sess := join(t, s, "claude", id, "")

	limit, used, occupied, pct, avail := int64(1000000), int64(348135), int64(340000), 85.0, true
	if err := s.Observe(ctx, Observation{
		Caller: k,
		Context: &ObservedValue{
			Source:         "claude_statusline",
			At:             clock.UnixMilli(),
			LimitTokens:    &limit,
			UsedTokens:     &used,
			UsedPercent:    &pct,
			OccupiedTokens: &occupied,
			UsageAvailable: &avail,
			Epoch:          id,
		},
	}); err != nil {
		t.Fatal(err)
	}

	ps, err := s.PeerStatus(ctx, k, sess.Name)
	if err != nil {
		t.Fatal(err)
	}
	if !ps.Context.Known || ps.Context.LimitTokens == nil || *ps.Context.LimitTokens != 1000000 ||
		ps.Context.UsedTokens == nil || *ps.Context.UsedTokens != 348135 ||
		ps.Context.UsedPercent == nil || *ps.Context.UsedPercent != 85 {
		t.Fatalf("peer status context = %+v", ps.Context)
	}
	_, views, _, err := s.ContextShow(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].OccupiedTokens == nil || *views[0].OccupiedTokens != occupied {
		t.Fatalf("context views did not carry current occupancy: %+v", views)
	}

	// Out-of-range, NaN, and non-context UsedPercent are rejected.
	for _, bad := range []float64{-0.1, 100.1, math.NaN(), math.Inf(1)} {
		b := bad
		if err := s.Observe(ctx, Observation{
			Caller: k,
			Context: &ObservedValue{
				Source:      "claude_statusline",
				At:          clock.UnixMilli() + 1000,
				UsedPercent: &b,
				Epoch:       id,
			},
		}); err != ErrInvalid {
			t.Fatalf("bad UsedPercent %v: err=%v, want ErrInvalid", bad, err)
		}
	}
	if err := s.Observe(ctx, Observation{
		Caller: k,
		Model: &ObservedValue{
			Source:      "claude_statusline",
			At:          clock.UnixMilli() + 1000,
			ID:          "claude-fable-5-2",
			UsedPercent: &pct,
		},
	}); err != ErrInvalid {
		t.Fatalf("UsedPercent on model group: err=%v, want ErrInvalid", err)
	}
}

func TestContextTriggerAndLatchPreferUsedPercent(t *testing.T) {
	now := int64(1_800_000_000_000)
	limit, used := int64(1000000), int64(348135)
	pctHigh, pctLow := 85.0, 39.999

	evHigh := ContextEvidence{
		Found: true, UsedTokens: &used, LimitTokens: &limit, UsedPercent: &pctHigh,
		Epoch: "e1", SourceAt: now, ConfirmedAt: now,
	}
	evLow := ContextEvidence{
		Found: true, UsedTokens: &used, LimitTokens: &limit, UsedPercent: &pctLow,
		Epoch: "e1", SourceAt: now, ConfirmedAt: now,
	}

	if ok, reason := SelectContextTrigger(ContextTriggerInput{
		Active: true, Enabled: true, Policy: ContextFamilyPolicy{Mode: ContextHandoffCycle, Threshold: 40},
		CycleAvailable: true, Evidence: evHigh, Now: now,
	}); !ok || reason != "" {
		t.Fatalf("high percent trigger: ok=%v reason=%q", ok, reason)
	}
	if ok, reason := SelectContextTrigger(ContextTriggerInput{
		Active: true, Enabled: true, Policy: ContextFamilyPolicy{Mode: ContextHandoffCycle, Threshold: 40},
		CycleAvailable: true, Evidence: evLow, Now: now,
	}); ok || reason != "below_threshold" {
		t.Fatalf("39.999 at 40: ok=%v reason=%q, want below_threshold", ok, reason)
	}

	// Latch stays set while UsedPercent >= threshold, and clears when UsedPercent drops below threshold.
	var latches contextLatches
	k := Key{Family: "claude", ID: "11111111-2222-3333-4444-555555555555"}
	latches.mark(k, "e1")
	if got := latches.latched(k, evHigh, 40); got != "e1" {
		t.Fatalf("latched high = %q, want e1", got)
	}
	if got := latches.latched(k, evLow, 40); got != "" {
		t.Fatalf("latched low = %q, want empty (cleared)", got)
	}
}

func TestDecisionBoardContextMeterUsesUsedPercentWithCountsFallback(t *testing.T) {
	ctx := context.Background()
	d, root := startTestDaemon(t)
	s := d.store
	now := s.now().UnixMilli()

	// Session 1: Claude 2.1.336 1M reported window with UsedPercent=85 (#908).
	idPct := "11111111-2222-3333-4444-555555555555"
	kPct := Key{Family: "claude", ID: idPct}
	join(t, s, "claude", idPct, "")
	limit1, used1, pct1, avail := int64(1000000), int64(348135), 85.0, true
	if err := s.Observe(ctx, Observation{
		Caller: kPct,
		Context: &ObservedValue{
			Source: "claude_statusline", At: now, LimitTokens: &limit1, UsedTokens: &used1,
			UsedPercent: &pct1, UsageAvailable: &avail, Epoch: idPct,
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Session 2: counts-only fallback without UsedPercent.
	idCnt := "22222222-3333-4444-5555-666666666666"
	kCnt := Key{Family: "claude", ID: idCnt}
	join(t, s, "claude", idCnt, "")
	limit2, used2 := int64(200000), int64(100000)
	if err := s.Observe(ctx, Observation{
		Caller: kCnt,
		Context: &ObservedValue{
			Source: "claude_statusline", At: now, LimitTokens: &limit2, UsedTokens: &used2,
			UsageAvailable: &avail, Epoch: idCnt,
		},
	}); err != nil {
		t.Fatal(err)
	}

	client := newActionClient(t, d, root)
	got := dashboardDo(t, d, "GET", "/dashboard/decisions", client.cookie, nil, nil)
	if got.status != 200 {
		t.Fatalf("GET /dashboard/decisions status=%d", got.status)
	}
	if !strings.Contains(got.body, `<meter min="0" max="100" value="85"></meter>`) {
		t.Fatalf("expected UsedPercent meter in decision board HTML, got:\n%s", got.body)
	}
	if !strings.Contains(got.body, `85% used (input tokens: 348135, reported window: 1000000 tokens)`) {
		t.Fatalf("expected 85%% label in decision board HTML, got:\n%s", got.body)
	}
	if !strings.Contains(got.body, `<meter min="0" max="200000" value="100000"></meter>`) {
		t.Fatalf("expected counts-only fallback meter in decision board HTML, got:\n%s", got.body)
	}
}

// #920: dashboard percentage formatting does not round 39.6% up to 40% against a 40% threshold.
func TestDashboardUsedPercentDoesNotRoundUpToThreshold(t *testing.T) {
	d, root := startTestDaemon(t)
	ctx := context.Background()
	k := Key{Family: "claude", ID: "44444444-2222-3333-4444-555555555555"}
	join(t, d.store, k.Family, k.ID, "")
	now := d.store.now().UnixMilli()
	limit, used, pct := int64(1_000_000), int64(158_400), 39.6
	avail := true
	if err := d.store.Observe(ctx, Observation{
		Caller: k,
		Context: &ObservedValue{
			Source: "claude_statusline", At: now, LimitTokens: &limit, UsedTokens: &used,
			UsedPercent: &pct, UsageAvailable: &avail, Epoch: k.ID,
		},
	}); err != nil {
		t.Fatal(err)
	}
	client := newActionClient(t, d, root)
	got := dashboardDo(t, d, "GET", "/dashboard/decisions", client.cookie, nil, nil)
	if got.status != 200 {
		t.Fatalf("GET /dashboard/decisions status=%d", got.status)
	}
	if !strings.Contains(got.body, `39.6% used`) || strings.Contains(got.body, `40% used`) {
		t.Fatalf("expected 39.6%% used without rounding up to 40%%, got:\n%s", got.body)
	}
}

// #920: ContextShow marks aged stored context observations stale while preserving fresh reads
// and peer_status freshness.
func TestContextShowReportsObservationStaleOnAgedReading(t *testing.T) {
	ctx := context.Background()
	s, _ := testStore(t)
	clock := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { return clock }

	k := Key{Family: "claude", ID: "55555555-2222-3333-4444-555555555555"}
	sess := join(t, s, k.Family, k.ID, "")
	limit, used, occupied, pct := int64(1_000_000), int64(100_000), int64(100_000), 25.0
	avail := true
	if err := s.Observe(ctx, Observation{
		Caller: k,
		Context: &ObservedValue{
			Source: "claude_statusline", At: clock.UnixMilli(), LimitTokens: &limit, UsedTokens: &used,
			OccupiedTokens: &occupied, UsedPercent: &pct, UsageAvailable: &avail, Epoch: k.ID,
		},
	}); err != nil {
		t.Fatal(err)
	}

	_, views, _, err := s.ContextShow(ctx, "")
	if err != nil || len(views) != 1 || views[0].ObservationStale {
		t.Fatalf("fresh observation should not be stale: %+v %v", views, err)
	}

	// Age past observationFreshness["context"] while keeping the session active.
	clock = clock.Add(observationFreshness["context"] + time.Second)
	if _, err := fixtureExec(s, `UPDATE sessions SET expires_at=? WHERE family=? AND id=?`,
		clock.Add(time.Hour).UnixMilli(), k.Family, k.ID); err != nil {
		t.Fatal(err)
	}
	_, views, _, err = s.ContextShow(ctx, "")
	if err != nil || len(views) != 1 || !views[0].ObservationStale {
		t.Fatalf("aged observation should be marked stale: %+v %v", views, err)
	}
	status, err := s.PeerStatus(ctx, k, sess.Name)
	if err != nil || status.Context.Known || status.Context.Reason != "observation_stale" {
		t.Fatalf("peer_status freshness changed: %+v %v", status.Context, err)
	}
}
