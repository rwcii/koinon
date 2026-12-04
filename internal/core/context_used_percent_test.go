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
