package setup

import (
	"testing"

	"github.com/rwcii/koinon/internal/core"
)

func TestClaudeStatusUsesCurrentInputToReportOccupancy(t *testing.T) {
	raw := []byte(`{
		"session_id": "11111111-2222-3333-4444-555555555555",
		"context_window": {
			"context_window_size": 1000000,
			"total_input_tokens": 2000000,
			"used_percentage": 20,
			"current_usage": {
				"input_tokens": 5000,
				"cache_creation_input_tokens": 15000,
				"cache_read_input_tokens": 60000,
				"output_tokens": 4000
			}
		}
	}`)
	obs, _, ok := claudeStatus(raw, 1_800_000_000_000)
	if !ok || obs.Context == nil || obs.Context.OccupiedTokens == nil || *obs.Context.OccupiedTokens != 80_000 {
		t.Fatalf("expected the latest context's input components: %+v", obs.Context)
	}
	if obs.Context.UsedTokens == nil || *obs.Context.UsedTokens != 2_000_000 {
		t.Fatalf("total input not preserved: %+v", obs.Context)
	}
}

func TestClaudeStatusUsedPercentageDisagreesWithWindowSize(t *testing.T) {
	now := int64(1_800_000_000_000)
	// Claude Code 2.1.336: 1,000,000 window size with 348,135 tokens at 85% real usage (#908).
	raw := []byte(`{
		"session_id": "11111111-2222-3333-4444-555555555555",
		"model": {"id": "claude-fable-5-2", "display_name": "Fable 5.2"},
		"context_window": {
			"context_window_size": 1000000,
			"total_input_tokens": 348135,
			"used_percentage": 85,
			"current_usage": {"input_tokens": 348135}
		}
	}`)
	obs, display, ok := claudeStatus(raw, now)
	if !ok || display != "Fable 5.2" {
		t.Fatalf("claudeStatus ok=%v display=%q", ok, display)
	}
	if obs.Context == nil || obs.Context.Source != "claude_statusline" || obs.Context.Epoch != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("unexpected context metadata: %+v", obs.Context)
	}
	if obs.Context.LimitTokens == nil || *obs.Context.LimitTokens != 1000000 ||
		obs.Context.UsedTokens == nil || *obs.Context.UsedTokens != 348135 {
		t.Fatalf("native token counts not preserved: limit=%v used=%v", obs.Context.LimitTokens, obs.Context.UsedTokens)
	}
	if obs.Context.UsedPercent == nil || *obs.Context.UsedPercent != 85 {
		t.Fatalf("UsedPercent = %v, want 85", obs.Context.UsedPercent)
	}
	if obs.Context.UsageAvailable == nil || !*obs.Context.UsageAvailable {
		t.Fatalf("UsageAvailable = %v, want true", obs.Context.UsageAvailable)
	}

	ev := core.ContextEvidence{
		Found:       true,
		UsedTokens:  obs.Context.UsedTokens,
		LimitTokens: obs.Context.LimitTokens,
		UsedPercent: obs.Context.UsedPercent,
		Epoch:       obs.Context.Epoch,
		SourceAt:    now,
		ConfirmedAt: now,
	}
	for _, tc := range []struct {
		threshold int64
		want      bool
		reason    string
	}{
		{40, true, ""},
		{85, true, ""},
		{86, false, "below_threshold"},
	} {
		got, reason := core.SelectContextTrigger(core.ContextTriggerInput{
			Active:         true,
			Enabled:        true,
			Policy:         core.ContextFamilyPolicy{Mode: core.ContextHandoffCycle, Threshold: tc.threshold},
			CycleAvailable: true,
			Evidence:       ev,
			Now:            now,
		})
		if got != tc.want || reason != tc.reason {
			t.Errorf("threshold %d: got (%v, %q), want (%v, %q)", tc.threshold, got, reason, tc.want, tc.reason)
		}
	}
}

func TestClaudeStatusUsedPercentageBoundariesAndFallbacks(t *testing.T) {
	now := int64(1_800_000_000_000)

	// Prove no early integer threshold crossing: 39.9 and 39.999 stay below 40; 40 and 40.001 trigger 40.
	for _, tc := range []struct {
		name      string
		pct       string
		threshold int64
		want      bool
	}{
		{"zero", "0", 1, false},
		{"below_39_9", "39.9", 40, false},
		{"below_39_999", "39.999", 40, false},
		{"equal_40", "40", 40, true},
		{"above_40_001", "40.001", 40, true},
		{"full_100", "100", 100, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(`{"session_id":"11111111-2222-3333-4444-555555555555","context_window":{"context_window_size":1000000,"total_input_tokens":100,"used_percentage":` + tc.pct + `,"current_usage":{}}}`)
			obs, _, ok := claudeStatus(raw, now)
			if !ok || obs.Context == nil || obs.Context.UsedPercent == nil {
				t.Fatalf("claudeStatus failed: ok=%v obs=%+v", ok, obs)
			}
			got, reason := core.SelectContextTrigger(core.ContextTriggerInput{
				Active:         true,
				Enabled:        true,
				Policy:         core.ContextFamilyPolicy{Mode: core.ContextHandoffCycle, Threshold: tc.threshold},
				CycleAvailable: true,
				Evidence: core.ContextEvidence{
					Found:       true,
					UsedTokens:  obs.Context.UsedTokens,
					LimitTokens: obs.Context.LimitTokens,
					UsedPercent: obs.Context.UsedPercent,
					Epoch:       obs.Context.Epoch,
					SourceAt:    now,
					ConfirmedAt: now,
				},
				Now: now,
			})
			if got != tc.want {
				t.Fatalf("pct=%s threshold=%d: got (%v, %q), want %v", tc.pct, tc.threshold, got, reason, tc.want)
			}
		})
	}

	// Malformed or out-of-range used_percentage falls back cleanly to raw counts.
	for _, bad := range []string{`null`, `"85%"`, `-1`, `100.1`, `{}`} {
		t.Run("fallback_"+bad, func(t *testing.T) {
			raw := []byte(`{"session_id":"11111111-2222-3333-4444-555555555555","context_window":{"context_window_size":200000,"total_input_tokens":100000,"used_percentage":` + bad + `,"current_usage":{}}}`)
			obs, _, ok := claudeStatus(raw, now)
			if !ok || obs.Context == nil {
				t.Fatalf("expected fallback observation for %s", bad)
			}
			if obs.Context.UsedPercent != nil {
				t.Fatalf("expected nil UsedPercent for %s, got %v", bad, *obs.Context.UsedPercent)
			}
			if obs.Context.LimitTokens == nil || *obs.Context.LimitTokens != 200000 || obs.Context.UsedTokens == nil || *obs.Context.UsedTokens != 100000 {
				t.Fatalf("counts lost on fallback %s: %+v", bad, obs.Context)
			}
		})
	}

	// Malformed counts still report valid used_percentage; current_usage null with valid used_percentage sets UsageAvailable=true.
	t.Run("malformed_counts_with_valid_percent_and_null_current_usage", func(t *testing.T) {
		raw := []byte(`{"session_id":"11111111-2222-3333-4444-555555555555","context_window":{"context_window_size":"bad","total_input_tokens":null,"used_percentage":72.5,"current_usage":null}}`)
		obs, _, ok := claudeStatus(raw, now)
		if !ok || obs.Context == nil {
			t.Fatal("expected observation")
		}
		if obs.Context.UsedPercent == nil || *obs.Context.UsedPercent != 72.5 {
			t.Fatalf("UsedPercent = %v, want 72.5", obs.Context.UsedPercent)
		}
		if obs.Context.LimitTokens != nil || obs.Context.UsedTokens != nil {
			t.Fatalf("expected nil counts, got %+v", obs.Context)
		}
		if obs.Context.UsageAvailable == nil || !*obs.Context.UsageAvailable {
			t.Fatalf("UsageAvailable = %v, want true", obs.Context.UsageAvailable)
		}
	})

	// Both current_usage and used_percentage null keeps UsageAvailable=false.
	t.Run("both_null_unavailable", func(t *testing.T) {
		raw := []byte(`{"session_id":"11111111-2222-3333-4444-555555555555","context_window":{"context_window_size":200000,"total_input_tokens":0,"used_percentage":null,"current_usage":null}}`)
		obs, _, ok := claudeStatus(raw, now)
		if !ok || obs.Context == nil || obs.Context.UsageAvailable == nil || *obs.Context.UsageAvailable {
			t.Fatalf("expected UsageAvailable=false, got %+v", obs.Context)
		}
	})
}
