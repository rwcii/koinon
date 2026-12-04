package core

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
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
