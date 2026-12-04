package core

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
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

	// Store tracking via production observation path (claude_statusline cli_version).
	s, _ := testStore(t)
	k := Key{"claude", "synthetic-shrink-1"}
	join(t, s, k.Family, k.ID, "")
	now := s.now().UnixMilli()

	// 1. Healthy baseline on CLI 2.1.335 (~1M effective).
	if err := s.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: now, ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now, CLIVersion: "2.1.335",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(92_200), OccupiedTokens: int64p(92_200), UsedPercent: float64p(9.2),
			Epoch: "epoch-1",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if got := s.WindowShrinks(); len(got) != 0 {
		t.Fatalf("healthy baseline should not report shrink: %+v", got)
	}

	// 2. Size drop on the SAME CLI version (2.1.335 -> 2.1.335): shrink is detected,
	//    but ChangedAfterUpdate MUST stay false (no version change occurred).
	if err := s.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: now + 1000, ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now + 1000, CLIVersion: "2.1.335",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(348_135), OccupiedTokens: int64p(348_135), UsedPercent: float64p(85.0),
			Epoch: "epoch-2",
		},
	}); err != nil {
		t.Fatal(err)
	}
	shrinks := s.WindowShrinks()
	if len(shrinks) != 1 || shrinks[0].Model != "claude-fable-5-2" || shrinks[0].EffectiveTokens != 409_571 || shrinks[0].ChangedAfterUpdate {
		t.Fatalf("same-version drop must not claim ChangedAfterUpdate: %+v", shrinks)
	}

	// 3. Recovery back to ~1M on 2.1.335 clears the shrink and refreshes the healthy baseline.
	if err := s.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: now + 2000, ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now + 2000, CLIVersion: "2.1.335",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(92_200), OccupiedTokens: int64p(92_200), UsedPercent: float64p(9.2),
			Epoch: "epoch-3",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if got := s.WindowShrinks(); len(got) != 0 {
		t.Fatalf("shrink not cleared on recovery: %+v", got)
	}

	// 4. Fresh observation after a real CLI update (2.1.335 -> 2.1.336) that drops to ~410k
	//    sets ChangedAfterUpdate with before/after evidence.
	if err := s.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: now + 3000, ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now + 3000, CLIVersion: "2.1.336",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(348_135), OccupiedTokens: int64p(348_135), UsedPercent: float64p(85.0),
			Epoch: "epoch-4",
		},
	}); err != nil {
		t.Fatal(err)
	}
	shrinks = s.WindowShrinks()
	if len(shrinks) != 1 || !shrinks[0].ChangedAfterUpdate || shrinks[0].PreviousCLIVersion != "2.1.335" || shrinks[0].CLIVersion != "2.1.336" || shrinks[0].PreviousEffectiveTokens < 1_000_000 {
		t.Fatalf("post-update drop missing before/after evidence: %+v", shrinks)
	}

	// Non-Claude family does not trigger Claude shrink tracker.
	codex := Key{"codex", "synthetic-codex-1"}
	join(t, s, codex.Family, codex.ID, "")
	if err := s.Observe(context.Background(), Observation{
		Caller: codex,
		Context: &ObservedValue{
			Source: "codex_rollout", At: now + 4000,
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(348_135), UsedPercent: float64p(85.0),
			Epoch: "codex-epoch-1",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if got := s.WindowShrinks(); len(got) != 1 {
		t.Fatalf("non-claude should not add shrink: %+v", got)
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
	sess := join(t, d.store, k.Family, k.ID, "")
	now := d.store.now().UnixMilli()
	if err := d.store.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: now, ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now, CLIVersion: "2.1.336",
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

	// Retiring the session via Store.Mutate immediately drops its warning from GET /v1/status.
	if _, err := d.store.Mutate(context.Background(), Mutation{Family: k.Family, ID: k.ID, IfRevision: sess.Revision}, true); err != nil {
		t.Fatalf("retire session: %v", err)
	}
	statusAfterRetire, err := GetStatus(context.Background(), addr, secret)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(statusAfterRetire), `"window_shrinks"`) {
		t.Fatalf("retired session warning still shown in GET /v1/status: %s", statusAfterRetire)
	}
}

func TestWindowShrinkPerSessionProvenanceAndExpiry(t *testing.T) {
	s, _ := testStore(t)
	now := s.now()
	s.now = func() time.Time { return now }

	sessA := Key{"claude", "synthetic-sess-a"}
	sessB := Key{"claude", "synthetic-sess-b"}
	join(t, s, sessA.Family, sessA.ID, "")
	join(t, s, sessB.Family, sessB.ID, "")

	// 1. Session A reports 1M effective on 2.1.335.
	if err := s.Observe(context.Background(), Observation{
		Caller: sessA,
		Model:  &ObservedValue{Source: "claude_statusline", At: now.UnixMilli(), ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now.UnixMilli(), CLIVersion: "2.1.335",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(92_200), OccupiedTokens: int64p(92_200), UsedPercent: float64p(9.2),
			Epoch: "epoch-a-1",
		},
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Session B (same model, no prior baseline of its own) reports ~410k on 2.1.336.
	//    Must NOT be marked ChangedAfterUpdate using Session A's baseline.
	now = now.Add(time.Second)
	if err := s.Observe(context.Background(), Observation{
		Caller: sessB,
		Model:  &ObservedValue{Source: "claude_statusline", At: now.UnixMilli(), ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now.UnixMilli(), CLIVersion: "2.1.336",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(348_135), OccupiedTokens: int64p(348_135), UsedPercent: float64p(85.0),
			Epoch: "epoch-b-1",
		},
	}); err != nil {
		t.Fatal(err)
	}
	shrinks := s.WindowShrinks()
	if len(shrinks) != 1 || shrinks[0].ChangedAfterUpdate {
		t.Fatalf("session B without own baseline must not claim ChangedAfterUpdate: %+v", shrinks)
	}

	// 3. Session A reports another 1M reading on 2.1.335.
	//    Must NOT clear Session B's live shrink warning.
	now = now.Add(time.Second)
	if err := s.Observe(context.Background(), Observation{
		Caller: sessA,
		Model:  &ObservedValue{Source: "claude_statusline", At: now.UnixMilli(), ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now.UnixMilli(), CLIVersion: "2.1.335",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(95_000), OccupiedTokens: int64p(95_000), UsedPercent: float64p(9.5),
			Epoch: "epoch-a-2",
		},
	}); err != nil {
		t.Fatal(err)
	}
	shrinks = s.WindowShrinks()
	if len(shrinks) != 1 || shrinks[0].Model != "claude-fable-5-2" {
		t.Fatalf("session A healthy reading must not clear session B warning: %+v", shrinks)
	}

	// 4. Retiring/forgetting Session B drops its warning immediately.
	s.forget(map[Key]bool{sessA: true})
	if got := s.WindowShrinks(); len(got) != 0 {
		t.Fatalf("retired session B warning not pruned: %+v", got)
	}

	// 5. Stale warning expires after observationFreshness["context"].
	now = now.Add(time.Second)
	if err := s.Observe(context.Background(), Observation{
		Caller: sessA,
		Model:  &ObservedValue{Source: "claude_statusline", At: now.UnixMilli(), ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now.UnixMilli(), CLIVersion: "2.1.336",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(348_135), OccupiedTokens: int64p(348_135), UsedPercent: float64p(85.0),
			Epoch: "epoch-a-3",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if got := s.WindowShrinks(); len(got) != 1 || !got[0].ChangedAfterUpdate {
		t.Fatalf("session A own post-update drop not recorded: %+v", got)
	}
	now = now.Add(observationFreshness["context"] + time.Second)
	if got := s.WindowShrinks(); len(got) != 0 {
		t.Fatalf("stale warning did not expire: %+v", got)
	}
}

func TestWindowShrinkConcurrentJoinNotDroppedByStaleSnapshot(t *testing.T) {
	s, _ := testStore(t)
	now := s.now()
	s.now = func() time.Time { return now }

	sessA := Key{"claude", "synthetic-race-a"}
	join(t, s, sessA.Family, sessA.ID, "")
	if err := s.Observe(context.Background(), Observation{
		Caller: sessA,
		Model:  &ObservedValue{Source: "claude_statusline", At: now.UnixMilli(), ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now.UnixMilli(), CLIVersion: "2.1.336",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(348_135), OccupiedTokens: int64p(348_135), UsedPercent: float64p(85.0),
			Epoch: "epoch-race-a",
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Read 1 captures activeKeys before Session B joins and reports.
	staleActive, err := s.activeKeys(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	// Session B joins and reports a shrink on a second model before Read 1 finishes.
	now = now.Add(time.Second)
	sessB := Key{"claude", "synthetic-race-b"}
	join(t, s, sessB.Family, sessB.ID, "")
	if err := s.Observe(context.Background(), Observation{
		Caller: sessB,
		Model:  &ObservedValue{Source: "claude_statusline", At: now.UnixMilli(), ID: "claude-lyric-5-1"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now.UnixMilli(), CLIVersion: "2.1.336",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(348_135), OccupiedTokens: int64p(348_135), UsedPercent: float64p(85.0),
			Epoch: "epoch-race-b",
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Read 1 finishes with its stale snapshot: filters its own output without deleting Session B.
	first := s.windowShrinksForActive(staleActive)
	if len(first) != 1 || first[0].Model != "claude-fable-5-2" {
		t.Fatalf("stale-snapshot read: got %+v", first)
	}

	// Subsequent WindowShrinks read must still see Session B's warning.
	next := s.WindowShrinks()
	if len(next) != 2 || next[0].Model != "claude-fable-5-2" || next[1].Model != "claude-lyric-5-1" {
		t.Fatalf("subsequent read lost concurrently joined session warning: %+v", next)
	}
}

func TestWindowShrinkDropsPreviousModel(t *testing.T) {
	s, _ := testStore(t)
	now := s.now()
	s.now = func() time.Time { return now }
	k := Key{"claude", "synthetic-model-switch"}
	join(t, s, k.Family, k.ID, "")
	observeShrink := func(at int64, model, epoch string) {
		t.Helper()
		if err := s.Observe(context.Background(), Observation{
			Caller: k,
			Model:  &ObservedValue{Source: "claude_statusline", At: at, ID: model},
			Context: &ObservedValue{
				Source: "claude_statusline", At: at, CLIVersion: "2.1.336",
				LimitTokens: int64p(1_000_000), UsedTokens: int64p(348_135), OccupiedTokens: int64p(348_135), UsedPercent: float64p(85.0),
				Epoch: epoch,
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	observeShrink(now.UnixMilli(), "claude-fable-5-2", "epoch-model-a")
	now = now.Add(time.Second)
	observeShrink(now.UnixMilli(), "claude-lyric-5-1", "epoch-model-b")
	got := s.WindowShrinks()
	if len(got) != 1 || got[0].Model != "claude-lyric-5-1" {
		t.Fatalf("old model warning still shown: %+v", got)
	}
}

func TestRejectedContextDoesNotRefreshShrink(t *testing.T) {
	s, _ := testStore(t)
	now := s.now()
	s.now = func() time.Time { return now }
	k := Key{"claude", "synthetic-reject-context"}
	join(t, s, k.Family, k.ID, "")
	at := now.UnixMilli()
	if err := s.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: at, ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: at, CLIVersion: "2.1.336",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(348_135), OccupiedTokens: int64p(348_135), UsedPercent: float64p(85.0),
			Epoch: "epoch-kept",
		},
	}); err != nil {
		t.Fatal(err)
	}
	first := s.WindowShrinks()
	if len(first) != 1 {
		t.Fatalf("missing shrink: %+v", first)
	}
	seen := first[0].ObservedAt
	now = now.Add(5 * time.Second)
	// An older, different context report is not stored. It must not refresh the warning.
	if err := s.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: at, ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: at - 1000, CLIVersion: "2.1.336",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(92_200), OccupiedTokens: int64p(92_200), UsedPercent: float64p(9.2),
			Epoch: "epoch-old",
		},
	}); err != nil {
		t.Fatal(err)
	}
	got := s.WindowShrinks()
	if len(got) != 1 || got[0].ObservedAt != seen || got[0].EffectiveTokens != first[0].EffectiveTokens {
		t.Fatalf("rejected context refreshed the shrink: first=%+v got=%+v", first[0], got)
	}
}

func TestWindowShrinkDropsModelOnlySwitch(t *testing.T) {
	s, _ := testStore(t)
	now := s.now()
	s.now = func() time.Time { return now }
	k := Key{"claude", "synthetic-model-only"}
	join(t, s, k.Family, k.ID, "")
	at := now.UnixMilli()
	if err := s.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: at, ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: at, CLIVersion: "2.1.336",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(348_135), OccupiedTokens: int64p(348_135), UsedPercent: float64p(85.0),
			Epoch: "epoch-fable",
		},
	}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Second)
	if err := s.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: now.UnixMilli(), ID: "claude-lyric-5-1"},
	}); err != nil {
		t.Fatal(err)
	}
	if got := s.WindowShrinks(); len(got) != 0 {
		t.Fatalf("model-only switch left or copied a shrink warning: %+v", got)
	}
}

func TestRejectedContextSameTickDoesNotClearShrink(t *testing.T) {
	s, _ := testStore(t)
	now := s.now()
	s.now = func() time.Time { return now }
	k := Key{"claude", "synthetic-same-tick"}
	join(t, s, k.Family, k.ID, "")
	at := now.UnixMilli()
	if err := s.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: at, ID: "claude-fable-5-2"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: at, CLIVersion: "2.1.336",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(348_135), OccupiedTokens: int64p(348_135), UsedPercent: float64p(85.0),
			Epoch: "epoch-kept",
		},
	}); err != nil {
		t.Fatal(err)
	}
	first := s.WindowShrinks()
	if len(first) != 1 {
		t.Fatalf("missing shrink: %+v", first)
	}
	// The clock does not move. A newer model is accepted, and the older
	// context is not, so the previous warning is gone and is not recorded
	// under the new model.
	if err := s.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: at + 1, ID: "claude-lyric-5-1"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: at - 1000, CLIVersion: "2.1.336",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(92_200), OccupiedTokens: int64p(92_200), UsedPercent: float64p(9.2),
			Epoch: "epoch-old",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if got := s.WindowShrinks(); len(got) != 0 {
		t.Fatalf("rejected context was registered under the new model: %+v", got)
	}
}

func TestObserveDropsInvalidCLIVersionKeepsObservation(t *testing.T) {
	s, _ := testStore(t)
	now := s.now().UnixMilli()
	k := Key{Family: "claude", ID: "claude-invalid-ver"}
	join(t, s, k.Family, k.ID, "")
	if err := s.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: now, ID: "claude-opus-4-6"},
		Context: &ObservedValue{
			Source: "claude_statusline", At: now, CLIVersion: "2.1.0~rc1",
			LimitTokens: int64p(1_000_000), UsedTokens: int64p(50_000), OccupiedTokens: int64p(50_000), UsedPercent: float64p(5.0),
		},
	}); err != nil {
		t.Fatalf("unexpected error for invalid cli_version: %v", err)
	}
	obs := s.sessionObservations(context.Background(), Session{Family: k.Family, ID: k.ID, State: "active"})
	if obs["model"].Value == nil || obs["model"].Value.ID != "claude-opus-4-6" {
		t.Fatalf("model observation dropped: %+v", obs["model"])
	}
	if obs["context"].Value == nil || obs["context"].Value.UsedTokens == nil || *obs["context"].Value.UsedTokens != 50_000 {
		t.Fatalf("context observation dropped: %+v", obs["context"])
	}
	if obs["context"].Value.CLIVersion != "" {
		t.Fatalf("invalid cli_version was not cleared: %q", obs["context"].Value.CLIVersion)
	}
}
