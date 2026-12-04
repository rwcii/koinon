package core

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestContextModelThresholdPrecedenceAndPersistence(t *testing.T) {
	s, dir := testStore(t)
	k := Key{"claude", "synthetic-model-1"}
	a := join(t, s, k.Family, k.ID, "")
	if err := s.SetContextPolicy(roomCtx("context-family-settings"), "claude", ContextHandoffCycle, 40); err != nil {
		t.Fatal(err)
	}

	// Validation boundaries.
	for _, bad := range []struct {
		model     string
		threshold int64
	}{
		{"", 50},
		{"   ", 50},
		{"bad\nmodel", 50},
		{"claude-fable-5-2", -1},
		{"claude-fable-5-2", 101},
	} {
		if _, err := s.SetContextModelThreshold(roomCtx("context-model-threshold"), bad.model, bad.threshold); !errors.Is(err, ErrInvalid) {
			t.Fatalf("bad input %+v: got %v, want ErrInvalid", bad, err)
		}
	}

	// Set per-model threshold for claude-fable-5-2 -> 60%.
	if got, err := s.SetContextModelThreshold(roomCtx("context-model-threshold"), "claude-fable-5-2", 60); err != nil || got.Model != "claude-fable-5-2" || got.Threshold != 60 {
		t.Fatalf("set model threshold: %+v %v", got, err)
	}

	// Without an observed model, session falls back to family (40%).
	now := s.now().UnixMilli()
	p, src, model := s.sessionContextPolicyWithSource(k, ContextEnable{}, now)
	if p.Threshold != 40 || src != "family" || model != "" {
		t.Fatalf("no model: policy=%+v src=%q model=%q", p, src, model)
	}

	// Observe model claude-fable-5-2 -> uses model threshold (60%), source == "model".
	if err := s.Observe(context.Background(), Observation{
		Caller: k,
		Model:  &ObservedValue{Source: "claude_statusline", At: now, ID: "claude-fable-5-2"},
	}); err != nil {
		t.Fatal(err)
	}
	p, src, model = s.sessionContextPolicyWithSource(k, ContextEnable{}, now)
	if p.Threshold != 60 || src != "model" || model != "claude-fable-5-2" {
		t.Fatalf("model threshold: policy=%+v src=%q model=%q", p, src, model)
	}

	// Session override (55%) beats model (60%) -> source == "session".
	e, err := s.SetContextThreshold(roomCtx("context-threshold"), a.Name, 55)
	if err != nil {
		t.Fatal(err)
	}
	p, src, _ = s.sessionContextPolicyWithSource(k, e, now)
	if p.Threshold != 55 || src != "session" {
		t.Fatalf("session override: policy=%+v src=%q", p, src)
	}

	// Clearing session override falls back to model (60%).
	e, err = s.SetContextThreshold(roomCtx("context-threshold"), a.Name, 0)
	if err != nil {
		t.Fatal(err)
	}
	p, src, _ = s.sessionContextPolicyWithSource(k, e, now)
	if p.Threshold != 60 || src != "model" {
		t.Fatalf("fallback to model: policy=%+v src=%q", p, src)
	}

	// ContextShow reports threshold_source == "model" and model ID.
	_, views, _, err := s.ContextShow(context.Background(), "")
	if err != nil || len(views) != 1 || views[0].Threshold != 60 || views[0].ThresholdSource != "model" || views[0].Model != "claude-fable-5-2" {
		t.Fatalf("ContextShow: %+v %v", views, err)
	}

	// Stale model observation falls back to family (40%).
	staleNow := now + observationFreshness["model"].Milliseconds() + 1000
	p, src, _ = s.sessionContextPolicyWithSource(k, e, staleNow)
	if p.Threshold != 40 || src != "family" {
		t.Fatalf("stale model fallback: policy=%+v src=%q", p, src)
	}

	// Persistence across Store reopen.
	s.db.Close()
	s2, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.db.Close()
	models := s2.ContextModelPolicies()
	if len(models) != 1 || models[0].Model != "claude-fable-5-2" || models[0].Threshold != 60 {
		t.Fatalf("after reopen: %+v", models)
	}

	// Clearing model threshold (0) removes it and falls back to family.
	if _, err := s2.SetContextModelThreshold(roomCtx("context-model-threshold"), "claude-fable-5-2", 0); err != nil {
		t.Fatal(err)
	}
	if len(s2.ContextModelPolicies()) != 0 {
		t.Fatalf("after clear: %+v", s2.ContextModelPolicies())
	}
}

func TestContextModelThresholdHTTPRoute(t *testing.T) {
	d, root := startTestDaemon(t)
	addr := d.Addresses()[0]
	secret, err := ClientSecret(root, addr)
	if err != nil {
		t.Fatal(err)
	}

	data, err := Call(context.Background(), addr, secret, "/v1/context/model-threshold", map[string]any{
		"model":     "claude-fable-5-2",
		"threshold": 65,
	})
	if err != nil {
		t.Fatalf("set route: %v", err)
	}
	var setReply struct {
		OK     bool               `json:"ok"`
		Result ContextModelPolicy `json:"result"`
	}
	if json.Unmarshal(data, &setReply) != nil || !setReply.OK || setReply.Result.Model != "claude-fable-5-2" || setReply.Result.Threshold != 65 {
		t.Fatalf("unexpected set reply: %s", data)
	}

	showData, err := Call(context.Background(), addr, secret, "/v1/context/show", map[string]any{})
	if err != nil {
		t.Fatalf("show route: %v", err)
	}
	var showReply struct {
		Models []ContextModelPolicy `json:"models"`
	}
	if json.Unmarshal(showData, &showReply) != nil || len(showReply.Models) != 1 || showReply.Models[0].Threshold != 65 {
		t.Fatalf("unexpected show reply: %s", showData)
	}
}

func TestCompactionModelThresholdStaleOrMissingKeepsWaiting(t *testing.T) {
	ctx := context.Background()
	f := newCompactFixture(t)
	// Family threshold 40%, model threshold 60%.
	if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "codex", ContextNativeCompaction, 40); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SetContextModelThreshold(roomCtx("context-model-threshold"), "codex-fable-1", 60); err != nil {
		t.Fatal(err)
	}
	observeModel := func(at int64) {
		t.Helper()
		if err := f.s.Observe(ctx, Observation{
			Caller: f.k,
			Model:  &ObservedValue{Source: "codex_rollout", At: at, ID: "codex-fable-1"},
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Keep the session active across the 20m + 11m clock advances without changing its pin.
	if _, err := fixtureExec(f.s, `UPDATE sessions SET expires_at=? WHERE family=? AND id=?`, f.clock.Add(2*time.Hour).UnixMilli(), f.k.Family, f.k.ID); err != nil {
		t.Fatal(err)
	}

	// Admit a compaction cycle while the model observation is 20m old (still fresh, < 30m),
	// so 11m later the model expires (> 30m) while the cycle is still within its 15m stage deadline.
	observeModel(f.clock.UnixMilli())
	f.clock = f.clock.Add(20 * time.Minute)
	f.now(t, 650)
	v := f.status(t, f.k)
	if v == nil || v.State != cycleCompactWaiting || v.Threshold != 60 {
		t.Fatalf("admitted cycle: %+v", v)
	}

	// 1. Stale model observation (31m old > 30m freshness, cycle only 11m old < 15m stage deadline):
	// stepCompaction keeps waiting (context_unknown) and does not cancel; compactionPolicyHolds returns false.
	f.clock = f.clock.Add(11 * time.Minute)
	f.now(t, 650)
	f.step(t)
	if v = f.status(t, f.k); v == nil || v.State != cycleCompactWaiting || f.seen(t, v.ID) != "context_unknown" || f.compactor.count("enter") != 0 {
		t.Fatalf("stale model should keep waiting: %+v seen=%q enters=%d", v, f.seen(t, v.ID), f.compactor.count("enter"))
	}
	rows, err := cyclesWhere(ctx, f.s.db, `cycle_id=?`, v.ID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("load cycle row: %+v %v", rows, err)
	}
	row := rows[0]
	if holds, err := f.s.compactionPolicyHolds(ctx, f.s.db, row); err != nil || holds {
		t.Fatalf("compactionPolicyHolds with stale model: holds=%v err=%v, want false nil", holds, err)
	}

	// 2. Missing model observation (simulated daemon restart clears in-memory observations):
	// stepCompaction keeps waiting (context_unknown) and does not cancel; compactionPolicyHolds returns false.
	f.s.db.Close()
	restarted, err := openStore(f.root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { restarted.db.Close() })
	restarted.now = func() time.Time { return f.clock }
	restarted.processStart = f.s.processStart
	f.s = restarted

	f.now(t, 650)
	f.step(t)
	if v = f.status(t, f.k); v == nil || v.State != cycleCompactWaiting || f.seen(t, v.ID) != "context_unknown" || f.compactor.count("enter") != 0 {
		t.Fatalf("missing model after restart should keep waiting: %+v seen=%q enters=%d", v, f.seen(t, v.ID), f.compactor.count("enter"))
	}
	if holds, err := f.s.compactionPolicyHolds(ctx, f.s.db, row); err != nil || holds {
		t.Fatalf("compactionPolicyHolds with missing model: holds=%v err=%v, want false nil", holds, err)
	}

	// 3. Fresh model observation restores compactionPolicyHolds to true.
	observeModel(f.clock.UnixMilli())
	if holds, err := f.s.compactionPolicyHolds(ctx, f.s.db, row); err != nil || !holds {
		t.Fatalf("compactionPolicyHolds with fresh model: holds=%v err=%v, want true nil", holds, err)
	}

	// 4. A real threshold change (60 -> 70) still cancels the waiting compaction.
	if _, err := f.s.SetContextModelThreshold(roomCtx("context-model-threshold"), "codex-fable-1", 70); err != nil {
		t.Fatal(err)
	}
	if holds, err := f.s.compactionPolicyHolds(ctx, f.s.db, row); err != nil || holds {
		t.Fatalf("compactionPolicyHolds after threshold change: holds=%v err=%v, want false nil", holds, err)
	}
	f.step(t)
	if v = f.status(t, f.k); v == nil || v.State != cycleCancelled || v.Reason != "threshold_changed" {
		t.Fatalf("real threshold change should cancel: %+v", v)
	}
}

func TestCompactionModelThresholdProvenanceCounterexamples(t *testing.T) {
	ctx := context.Background()

	// Helper to reopen a fixture's store (simulating daemon restart / lost in-memory model observation).
	reopenFixture := func(t *testing.T, f *compactFixture) {
		t.Helper()
		f.s.db.Close()
		restarted, err := openStore(f.root)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { restarted.db.Close() })
		restarted.now = func() time.Time { return f.clock }
		restarted.processStart = f.s.processStart
		f.s = restarted
	}

	t.Run("other model with same threshold does not mask edit to admitted model", func(t *testing.T) {
		f := newCompactFixture(t)
		if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "codex", ContextNativeCompaction, 40); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.SetContextModelThreshold(roomCtx("context-model-threshold"), "codex-model-a", 60); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.SetContextModelThreshold(roomCtx("context-model-threshold"), "codex-model-b", 60); err != nil {
			t.Fatal(err)
		}
		if err := f.s.Observe(ctx, Observation{
			Caller: f.k,
			Model:  &ObservedValue{Source: "codex_rollout", At: f.clock.UnixMilli(), ID: "codex-model-a"},
		}); err != nil {
			t.Fatal(err)
		}
		f.now(t, 650)
		v := f.status(t, f.k)
		if v == nil || v.State != cycleCompactWaiting || v.Threshold != 60 {
			t.Fatalf("admitted: %+v", v)
		}
		reopenFixture(t, f)
		// Edit admitted model A from 60 -> 70 while B remains 60 and model observation is missing.
		if _, err := f.s.SetContextModelThreshold(roomCtx("context-model-threshold"), "codex-model-a", 70); err != nil {
			t.Fatal(err)
		}
		f.now(t, 650)
		rows, err := cyclesWhere(ctx, f.s.db, `cycle_id=?`, v.ID)
		if err != nil || len(rows) != 1 {
			t.Fatalf("load cycle: %+v %v", rows, err)
		}
		if holds, err := f.s.compactionPolicyHolds(ctx, f.s.db, rows[0]); err != nil || holds {
			t.Fatalf("compactionPolicyHolds after A changed to 70: holds=%v err=%v, want false nil", holds, err)
		}
		f.step(t)
		if v = f.status(t, f.k); v == nil || v.State != cycleCancelled || v.Reason != "threshold_changed" || f.compactor.count("enter") != 0 {
			t.Fatalf("A changed to 70 with B=60 must cancel as threshold_changed: %+v enters=%d", v, f.compactor.count("enter"))
		}
	})

	t.Run("equal family fallback does not allow input when admitted model threshold changed", func(t *testing.T) {
		f := newCompactFixture(t)
		if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "codex", ContextNativeCompaction, 60); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.SetContextModelThreshold(roomCtx("context-model-threshold"), "codex-model-a", 60); err != nil {
			t.Fatal(err)
		}
		if err := f.s.Observe(ctx, Observation{
			Caller: f.k,
			Model:  &ObservedValue{Source: "codex_rollout", At: f.clock.UnixMilli(), ID: "codex-model-a"},
		}); err != nil {
			t.Fatal(err)
		}
		f.now(t, 650)
		v := f.status(t, f.k)
		if v == nil || v.State != cycleCompactWaiting || v.Threshold != 60 {
			t.Fatalf("admitted: %+v", v)
		}
		reopenFixture(t, f)
		// Edit admitted model A from 60 -> 70 while family remains 60 and model observation is missing.
		if _, err := f.s.SetContextModelThreshold(roomCtx("context-model-threshold"), "codex-model-a", 70); err != nil {
			t.Fatal(err)
		}
		f.now(t, 650)
		rows, err := cyclesWhere(ctx, f.s.db, `cycle_id=?`, v.ID)
		if err != nil || len(rows) != 1 {
			t.Fatalf("load cycle: %+v %v", rows, err)
		}
		if holds, err := f.s.compactionPolicyHolds(ctx, f.s.db, rows[0]); err != nil || holds {
			t.Fatalf("compactionPolicyHolds with family=60 and A=70: holds=%v err=%v, want false nil", holds, err)
		}
		f.step(t)
		if v = f.status(t, f.k); v == nil || v.State != cycleCancelled || v.Reason != "threshold_changed" || f.compactor.count("enter") != 0 {
			t.Fatalf("family=60 fallback must not allow input when A=70: %+v enters=%d", v, f.compactor.count("enter"))
		}
	})

	t.Run("fresh model observation resumes waiting compaction", func(t *testing.T) {
		f := newCompactFixture(t)
		if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "codex", ContextNativeCompaction, 40); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.SetContextModelThreshold(roomCtx("context-model-threshold"), "codex-model-a", 60); err != nil {
			t.Fatal(err)
		}
		if err := f.s.Observe(ctx, Observation{
			Caller: f.k,
			Model:  &ObservedValue{Source: "codex_rollout", At: f.clock.UnixMilli(), ID: "codex-model-a"},
		}); err != nil {
			t.Fatal(err)
		}
		f.now(t, 650)
		v := f.status(t, f.k)
		if v == nil || v.State != cycleCompactWaiting || v.Threshold != 60 {
			t.Fatalf("admitted: %+v", v)
		}
		reopenFixture(t, f)
		f.now(t, 650)
		f.step(t)
		if v = f.status(t, f.k); v == nil || v.State != cycleCompactWaiting || f.seen(t, v.ID) != "context_unknown" || f.compactor.count("enter") != 0 {
			t.Fatalf("waiting without model: %+v seen=%q enters=%d", v, f.seen(t, v.ID), f.compactor.count("enter"))
		}
		// Fresh model observation arrives -> compaction proceeds.
		if err := f.s.Observe(ctx, Observation{
			Caller: f.k,
			Model:  &ObservedValue{Source: "codex_rollout", At: f.clock.UnixMilli(), ID: "codex-model-a"},
		}); err != nil {
			t.Fatal(err)
		}
		f.now(t, 650)
		f.step(t)
		if v = f.status(t, f.k); v == nil || v.State != cycleCompactSent || f.compactor.count("enter") != 1 {
			t.Fatalf("fresh model should resume compaction: %+v enters=%d", v, f.compactor.count("enter"))
		}
	})

	t.Run("removed model override cancels even with missing model observation", func(t *testing.T) {
		f := newCompactFixture(t)
		if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "codex", ContextNativeCompaction, 40); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.SetContextModelThreshold(roomCtx("context-model-threshold"), "codex-model-a", 60); err != nil {
			t.Fatal(err)
		}
		if err := f.s.Observe(ctx, Observation{
			Caller: f.k,
			Model:  &ObservedValue{Source: "codex_rollout", At: f.clock.UnixMilli(), ID: "codex-model-a"},
		}); err != nil {
			t.Fatal(err)
		}
		f.now(t, 650)
		v := f.status(t, f.k)
		if v == nil || v.State != cycleCompactWaiting || v.Threshold != 60 {
			t.Fatalf("admitted: %+v", v)
		}
		reopenFixture(t, f)
		// Clear the admitted model override (0 = back to family) while model observation is missing.
		if _, err := f.s.SetContextModelThreshold(roomCtx("context-model-threshold"), "codex-model-a", 0); err != nil {
			t.Fatal(err)
		}
		f.now(t, 650)
		rows, err := cyclesWhere(ctx, f.s.db, `cycle_id=?`, v.ID)
		if err != nil || len(rows) != 1 {
			t.Fatalf("load cycle: %+v %v", rows, err)
		}
		if holds, err := f.s.compactionPolicyHolds(ctx, f.s.db, rows[0]); err != nil || holds {
			t.Fatalf("compactionPolicyHolds after A removed: holds=%v err=%v, want false nil", holds, err)
		}
		f.step(t)
		if v = f.status(t, f.k); v == nil || v.State != cycleCancelled || v.Reason != "threshold_changed" || f.compactor.count("enter") != 0 {
			t.Fatalf("removed model override must cancel as threshold_changed: %+v enters=%d", v, f.compactor.count("enter"))
		}
	})

	t.Run("known epoch mismatch cancels even when model observation is missing", func(t *testing.T) {
		f := newCompactFixture(t)
		if err := f.s.SetContextPolicy(roomCtx("context-family-settings"), "codex", ContextNativeCompaction, 60); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.SetContextModelThreshold(roomCtx("context-model-threshold"), "codex-model-a", 60); err != nil {
			t.Fatal(err)
		}
		if err := f.s.Observe(ctx, Observation{
			Caller: f.k,
			Model:  &ObservedValue{Source: "codex_rollout", At: f.clock.UnixMilli(), ID: "codex-model-a"},
		}); err != nil {
			t.Fatal(err)
		}
		f.now(t, 650)
		v := f.status(t, f.k)
		if v == nil || v.State != cycleCompactWaiting || v.Threshold != 60 {
			t.Fatalf("admitted: %+v", v)
		}
		reopenFixture(t, f)
		// Fresh context arrives in a different epoch (below threshold so no second cycle admits) while model observation is missing.
		f.read(t, 300, "synthetic-other-epoch", f.clock.Add(time.Millisecond))
		f.step(t)
		if v = f.status(t, f.k); v == nil || v.State != cycleCancelled || v.Reason != "epoch_changed" || f.compactor.count("enter") != 0 {
			t.Fatalf("known epoch mismatch with missing model must cancel as epoch_changed: %+v enters=%d", v, f.compactor.count("enter"))
		}
	})
}
