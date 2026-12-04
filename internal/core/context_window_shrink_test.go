package core

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func float64p(v float64) *float64 { return &v }

func TestEstimateEffectiveWindowAndShrinkTracking(t *testing.T) {
	// #908/#911 observed case: 348,135 tokens at 85% on a 1,000,000 reported window -> ~409,571 (shrunk).
	eff, shrunk := EstimateEffectiveWindow(1_000_000, 348_135, 85.0)
	if !shrunk || eff < 409_000 || eff > 410_000 {
		t.Fatalf("348135 @ 85%%: eff=%d shrunk=%v", eff, shrunk)
	}

	// #911 recovered case with autoCompactWindow=1000000: 92,200 tokens at 9.2% -> ~1,002,174 (not shrunk).
	eff, shrunk = EstimateEffectiveWindow(1_000_000, 92_200, 9.2)
	if shrunk || eff < 1_000_000 || eff > 1_005_000 {
		t.Fatalf("92200 @ 9.2%%: eff=%d shrunk=%v", eff, shrunk)
	}

	// Low used_percent floor (< 5%) avoids integer rounding false positives.
	for _, pct := range []float64{0, 1.0, 2.0, 4.9} {
		if eff, shrunk := EstimateEffectiveWindow(1_000_000, 5_000, pct); eff != 0 || shrunk {
			t.Fatalf("low pct %v: eff=%d shrunk=%v", pct, eff, shrunk)
		}
	}

	// Store tracking: detect shrink, flag post-update version change, then clear on recovery.
	s, _ := testStore(t)
	s.SetClaudeCLIVersion("2.1.335")

	k := Key{"claude", "synthetic-shrink-1"}
	join(t, s, k.Family, k.ID, "")
	now := s.now().UnixMilli()
	if err := s.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: now, ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now,
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(348_135), OccupiedTokens: int64p(348_135), UsedPercent: float64p(85.0),
			Epoch: "epoch-1",
		},
	}); err != nil {
		t.Fatal(err)
	}
	shrinks := s.WindowShrinks()
	if len(shrinks) != 1 || shrinks[0].Model != "claude-fable-5-2" || shrinks[0].ReportedTokens != 1_000_000 || shrinks[0].EffectiveTokens != 409_571 {
		t.Fatalf("shrinks after drop: %+v", shrinks)
	}

	// Updating Claude CLI version marks active Claude shrink as ChangedAfterUpdate.
	s.SetClaudeCLIVersion("2.1.336")
	shrinks = s.WindowShrinks()
	if len(shrinks) != 1 || !shrinks[0].ChangedAfterUpdate || shrinks[0].CLIVersion != "2.1.336" {
		t.Fatalf("shrinks after CLI update: %+v", shrinks)
	}

	// Non-Claude family does not trigger Claude shrink tracker.
	codex := Key{"codex", "synthetic-codex-1"}
	join(t, s, codex.Family, codex.ID, "")
	if err := s.Observe(context.Background(), Observation{
		Caller: codex,
		Context: &ObservedValue{
			Source: "codex_rollout", At: now + 1000,
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(348_135), UsedPercent: float64p(85.0),
			Epoch: "codex-epoch-1",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if got := s.WindowShrinks(); len(got) != 1 {
		t.Fatalf("non-claude should not add shrink: %+v", got)
	}

	// Recovery observation clears the shrink automatically.
	if err := s.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: now + 2000, ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now + 2000,
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(92_200), OccupiedTokens: int64p(92_200), UsedPercent: float64p(9.2),
			Epoch: "epoch-2",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if got := s.WindowShrinks(); len(got) != 0 {
		t.Fatalf("shrink not cleared on recovery: %+v", got)
	}
}

func TestWindowShrinkExposedInStatusAndContextShow(t *testing.T) {
	d, root := startTestDaemon(t)
	addr := d.Addresses()[0]
	secret, err := ClientSecret(root, addr)
	if err != nil {
		t.Fatal(err)
	}

	k := Key{"claude", "synthetic-shrink-http"}
	join(t, d.store, k.Family, k.ID, "")
	now := d.store.now().UnixMilli()
	if err := d.store.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: now, ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now,
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(348_135), OccupiedTokens: int64p(348_135), UsedPercent: float64p(85.0),
			Epoch: "epoch-http",
		},
	}); err != nil {
		t.Fatal(err)
	}

	statusRaw, err := GetStatus(context.Background(), addr, secret)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(statusRaw), `"window_shrinks"`) || !strings.Contains(string(statusRaw), "claude-fable-5-2") {
		t.Fatalf("status missing window_shrinks: %s", statusRaw)
	}

	showRaw, err := Call(context.Background(), addr, secret, "/v1/context/show", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	var show struct {
		WindowShrinks []WindowShrink       `json:"window_shrinks"`
		Sessions      []ContextSessionView `json:"sessions"`
	}
	if err := json.Unmarshal(showRaw, &show); err != nil {
		t.Fatal(err)
	}
	if len(show.WindowShrinks) != 1 || len(show.Sessions) != 1 || !show.Sessions[0].WindowShrunk || show.Sessions[0].EffectiveWindowTokens == nil {
		t.Fatalf("unexpected context show: %+v", show)
	}
}
