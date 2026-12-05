package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContextCycleOrientCanonicalDirAndBounds(t *testing.T) {
	f := newCycleFixture(t)
	// Use a grok session with and without a role to prove canonical family / family-role
	// directory resolution (never peer name or participant address).
	g := join(t, f.s, "grok", "synthetic-grok-1", f.repo)
	gk := Key{"grok", "synthetic-grok-1"}

	// Write progress.md and two timestamped handoffs (one older day, two today UTC).
	today := f.s.now().UTC().Format("2006-01-02")
	f.handoff(t, "grok", "2026-12-01-080000.md", "older handoff")
	f.handoff(t, "grok", today+"-090000.md", "earlier today")
	newestName := f.handoff(t, "grok", today+"-100000.md", "# Handoff — grok\n## Goal\nShip #923")
	progressPath := filepath.Join(f.repo, "_handoff", "grok", "progress.md")
	if err := os.WriteFile(progressPath, []byte("# Progress — grok\n- Goal: Ship #923\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := f.s.ContextCycleOrient(context.Background(), gk, "", "", "## Managed cycle reporting\n")
	if err != nil {
		t.Fatalf("orient: %v", err)
	}
	if got.AgentDirName != "grok" || got.HandoffDir != filepath.Join(f.repo, "_handoff", "grok") {
		t.Fatalf("dir mismatch: agent=%q dir=%q (peer=%q)", got.AgentDirName, got.HandoffDir, g.Name)
	}
	if got.TodayHandoffCount != 2 {
		t.Fatalf("today_handoff_count=%d, want 2", got.TodayHandoffCount)
	}
	if got.ProgressNote.Status != "ok" || !strings.Contains(got.ProgressNote.Content, "Ship #923") {
		t.Fatalf("progress_note: %+v", got.ProgressNote)
	}
	if got.Handoff.Status != "ok" || got.Handoff.File != newestName || !strings.Contains(got.Handoff.Content, "Ship #923") || got.Handoff.Truncated {
		t.Fatalf("handoff: %+v", got.Handoff)
	}
	if got.ManagedCycleGuide != "## Managed cycle reporting\n" {
		t.Fatalf("guide: %q", got.ManagedCycleGuide)
	}

	// Oversized progress.md (> 4096 bytes) is reported as oversized with empty content.
	if err := os.WriteFile(progressPath, []byte(strings.Repeat("x", orientProgressMaxBytes+10)), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = f.s.ContextCycleOrient(context.Background(), gk, "", "", "")
	if err != nil || got.ProgressNote.Status != "oversized" || got.ProgressNote.Content != "" {
		t.Fatalf("oversized progress: %+v %v", got.ProgressNote, err)
	}

	// Oversized handoff (> 6144 bytes) returns a bounded 6144-byte UTF-8 prefix with Truncated=true.
	bigName := f.handoff(t, "grok", today+"-110000.md", strings.Repeat("a", orientHandoffMaxBytes+200))
	got, err = f.s.ContextCycleOrient(context.Background(), gk, "", "", "")
	if err != nil || got.Handoff.File != bigName || !got.Handoff.Truncated || len(got.Handoff.Content) != orientHandoffMaxBytes {
		t.Fatalf("truncated handoff: file=%q trunc=%v len=%d err=%v", got.Handoff.File, got.Handoff.Truncated, len(got.Handoff.Content), err)
	}

	// Path-traversal / invalid agent or file overrides are refused with ErrInvalid.
	for _, badAgent := range []string{"../etc", "a/b", ".."} {
		if _, err := f.s.ContextCycleOrient(context.Background(), gk, badAgent, "", ""); !errors.Is(err, ErrInvalid) {
			t.Fatalf("bad agent %q: got %v, want ErrInvalid", badAgent, err)
		}
	}
	for _, badFile := range []string{"../progress.md", "not-a-handoff.md"} {
		if _, err := f.s.ContextCycleOrient(context.Background(), gk, "", badFile, ""); !errors.Is(err, ErrInvalid) {
			t.Fatalf("bad file %q: got %v, want ErrInvalid", badFile, err)
		}
	}
}

func TestContextCycleOrientPrefersActiveCycleArtifact(t *testing.T) {
	f := newCycleFixture(t)
	f.observe(t, f.k, 800, "synthetic-epoch-1")
	v := f.status(t, f.k)
	cycleFile := f.handoff(t, "claude", "2026-12-04-090000.md", "# Cycle artifact")
	if _, err := f.s.ContextCycleReady(context.Background(), f.k, "synthetic-epoch-1", v.ID, v.Revision, cycleFile); err != nil {
		t.Fatal(err)
	}
	f.step(t) // clear
	f.step(t) // reset_verified
	f.step(t) // waiting_pickup

	// Write a newer timestamped file after the cycle artifact; orient MUST still return
	// the cycle's named artifact while in waiting_pickup.
	f.handoff(t, "claude", "2026-12-04-120000.md", "# Newer non-cycle file")
	successor := resetSuccessor(t, f)

	got, err := f.s.ContextCycleOrient(context.Background(), successor, "", "", "guide")
	if err != nil {
		t.Fatalf("orient successor: %v", err)
	}
	if got.Cycle == nil || got.Cycle.ID != v.ID || got.Cycle.State != cycleWaitingPickup {
		t.Fatalf("cycle summary: %+v", got.Cycle)
	}
	if got.Handoff.File != cycleFile || got.Handoff.Content != "# Cycle artifact" {
		t.Fatalf("orient did not prefer active cycle artifact: %+v", got.Handoff)
	}
}

func TestContextCycleOrientHTTPRoute(t *testing.T) {
	d, root := startTestDaemon(t)
	d.managedCycleGuide = func(family string) string { return "guide:" + family }
	addr := d.Addresses()[0]
	secret, err := ClientSecret(root, addr)
	if err != nil {
		t.Fatal(err)
	}
	repo := namedRepo(t, "orient-http")
	_ = join(t, d.store, "grok", "synthetic-grok-http", repo)
	raw, err := Call(context.Background(), addr, secret, "/v1/cycles/orient", map[string]any{
		"caller": Key{Family: "grok", ID: "synthetic-grok-http"},
	})
	if err != nil {
		t.Fatalf("orient route: %v", err)
	}
	var reply struct {
		OK     bool              `json:"ok"`
		Orient CycleOrientResult `json:"orient"`
	}
	if err := json.Unmarshal(raw, &reply); err != nil || !reply.OK || reply.Orient.AgentDirName != "grok" || reply.Orient.ManagedCycleGuide != "guide:grok" {
		t.Fatalf("unexpected orient reply: %s (%v)", raw, err)
	}
}
