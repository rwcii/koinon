package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rwcii/koinon/internal/core"
)

// koinon context reads and changes the settings through the daemon (#391).
func TestContextCommand(t *testing.T) {
	root := filepath.Join(t.TempDir(), "state")
	d, err := core.Start(core.Config{StateDir: root, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	secret, err := core.ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.Call(context.Background(), d.Addresses()[0], secret, "/v1/sessions/register", core.Registration{Family: "deepseek", ID: "synthetic-context", Directory: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		args = append([]string{args[0], "--state-dir", root, "--address", d.Addresses()[0]}, args[1:]...)
		err := contextCommand(context.Background(), args, &out)
		return out.String(), err
	}
	show := func() core.ContextSessionView {
		t.Helper()
		out, err := run("show", "--json")
		if err != nil {
			t.Fatal(err)
		}
		var reply struct {
			Sessions []core.ContextSessionView `json:"sessions"`
		}
		if err := json.Unmarshal([]byte(out), &reply); err != nil || len(reply.Sessions) != 1 {
			t.Fatalf("show: %v %s", err, out)
		}
		return reply.Sessions[0]
	}
	peer := show().Peer
	if out, err := run("set", "deepseek", "--mode", "handoff_cycle", "--threshold", "70"); err != nil || !strings.Contains(out, `"threshold":70`) {
		t.Fatalf("set: %v %s", err, out)
	}
	if _, err := run("threshold", peer, "55"); err != nil {
		t.Fatal(err)
	}
	if v := show(); v.Threshold != 55 || v.ThresholdSource != "session" || v.Mode != core.ContextHandoffCycle {
		t.Fatalf("session threshold: %+v", v)
	}
	if _, err := run("threshold", peer, "family"); err != nil {
		t.Fatal(err)
	}
	if v := show(); v.Threshold != 70 || v.ThresholdSource != "family" {
		t.Fatalf("family threshold: %+v", v)
	}
	if out, err := run("show"); err != nil || !strings.Contains(out, peer) || !strings.Contains(out, "70% (family)") {
		t.Fatalf("table: %v %s", err, out)
	}
	// DeepSeek has no cycle adapter, so Enable is refused; disable is accepted.
	if _, err := run("enable", peer); err == nil || !strings.Contains(err.Error(), "context_cycle_unavailable") {
		t.Fatalf("enable: %v", err)
	}
	if _, err := run("disable", peer); err != nil {
		t.Fatalf("disable: %v", err)
	}
	for _, args := range [][]string{{"threshold", peer, "0"}, {"threshold", peer}, {"set", "deepseek", "--mode", "observe"}, {"answer", peer, "1"}, {"nope"}} {
		if _, err := run(args...); err == nil {
			t.Fatalf("%v accepted", args)
		}
	}
}

// The table shows a cycle's reason after its state (#417 review).
func TestPrintContextShowsTheCycleReason(t *testing.T) {
	var out bytes.Buffer
	reply := contextShow{Sessions: []core.ContextSessionView{{Peer: "synthetic-peer", Family: "claude", Threshold: 55,
		ThresholdSource: "family", Available: true, CycleState: "failed", CycleReason: "ready_timeout.status_busy"}}}
	if err := printContext(&out, reply); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "cycle failed (ready_timeout.status_busy)") {
		t.Fatalf("table: %s", out.String())
	}
	out.Reset()
	reply.Sessions[0].Available = false
	reply.Sessions[0].Unavailable = "probe_timeout"
	if err := printContext(&out, reply); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "cycle failed (ready_timeout.status_busy) (probe_timeout)") {
		t.Fatalf("timed-out cycle row: %s", out.String())
	}
}

func TestPickupHeadroom(t *testing.T) {
	window := int64(1_000_000)
	session := core.ContextSessionView{Peer: "synthetic", Threshold: 40, LimitTokens: &window}
	for _, tc := range []struct {
		name, peer      string
		base, window    int64
		thresholdTokens int64
		want, source    string
	}{
		{"fits", "synthetic", 65_000, 400_000, 160_000, "fits", "measured"},
		{"equal", "synthetic", 140_000, 400_000, 160_000, "at_or_above_threshold", "measured"},
		{"over", "synthetic", 140_001, 400_000, 160_000, "at_or_above_threshold", "measured"},
		{"reported", "synthetic", 380_000, 0, 400_000, "at_or_above_threshold", "reported"},
		{"absent", "other", 65_000, 0, 0, "peer_not_found", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := checkPickupHeadroom([]core.ContextSessionView{session}, tc.peer, tc.base, tc.window)
			if got.State != tc.want || got.WindowSource != tc.source || got.ThresholdTokens != tc.thresholdTokens {
				t.Fatalf("headroom: %+v", got)
			}
		})
	}
	session.LimitTokens = nil
	if got := checkPickupHeadroom([]core.ContextSessionView{session}, "synthetic", 65_000, 0); got.State != "window_unknown" {
		t.Fatalf("missing limit: %+v", got)
	}
	window, used, occupied, percentage := int64(1_000_000), int64(2_000_000), int64(80_000), 20.0
	session.LimitTokens, session.UsedTokens, session.UsedPercent = &window, &used, &percentage
	if got := checkPickupHeadroom([]core.ContextSessionView{session}, "synthetic", 150_000, 0); got.State != "window_unknown" {
		t.Fatalf("percentage without current occupancy: %+v", got)
	}
	session.OccupiedTokens = &occupied
	if got := checkPickupHeadroom([]core.ContextSessionView{session}, "synthetic", 150_000, 0); got.State != "at_or_above_threshold" ||
		got.WindowSource != "estimated_from_usage" || got.ThresholdTokens != 160_000 {
		t.Fatalf("current occupancy with a different native window and total input: %+v", got)
	}
	percentage = 0
	if got := checkPickupHeadroom([]core.ContextSessionView{session}, "synthetic", 150_000, 0); got.State != "window_unknown" {
		t.Fatalf("zero percentage: %+v", got)
	}
	if got := checkPickupHeadroom([]core.ContextSessionView{session}, "synthetic", 150_000, 400_000); got.State != "at_or_above_threshold" ||
		got.WindowSource != "measured" || got.ThresholdTokens != 160_000 || got.Stale {
		t.Fatalf("measured window overrides native usage: %+v", got)
	}
	// #920: stale observation marks estimated/reported headroom stale, but not a measured window.
	percentage = 20.0
	session.ObservationStale = true
	gotStale := checkPickupHeadroom([]core.ContextSessionView{session}, "synthetic", 150_000, 0)
	if !gotStale.Stale || gotStale.WindowSource != "estimated_from_usage" {
		t.Fatalf("stale estimated headroom: %+v", gotStale)
	}
	var out bytes.Buffer
	if err := printContext(&out, contextShow{PickupHeadroom: &gotStale}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "stale observation") {
		t.Fatalf("text output missing stale observation marker: %s", out.String())
	}
	if gotMeasured := checkPickupHeadroom([]core.ContextSessionView{session}, "synthetic", 150_000, 400_000); gotMeasured.Stale {
		t.Fatalf("measured window must not be marked stale: %+v", gotMeasured)
	}
}

// #920: integration test for koinon context show --pickup-peer/--pickup-base-tokens/--pickup-window-tokens.
func TestContextShowPickupFlagsIntegration(t *testing.T) {
	root := filepath.Join(t.TempDir(), "state")
	d, err := core.Start(core.Config{StateDir: root, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	secret, err := core.ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.Call(context.Background(), d.Addresses()[0], secret, "/v1/sessions/register",
		core.Registration{Family: "deepseek", ID: "synthetic-pickup-cli", Directory: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		full := append([]string{"show", "--state-dir", root, "--address", d.Addresses()[0]}, args...)
		err := contextCommand(context.Background(), full, &out)
		return out.String(), err
	}
	raw, err := run("--json")
	if err != nil {
		t.Fatal(err)
	}
	var initShow contextShow
	if err := json.Unmarshal([]byte(raw), &initShow); err != nil || len(initShow.Sessions) != 1 {
		t.Fatalf("initial show: %v %s", err, raw)
	}
	peer := initShow.Sessions[0].Peer

	// Invalid flag combinations are refused.
	if _, err := run("--pickup-peer", peer); err == nil {
		t.Fatal("expected refusal without --pickup-base-tokens")
	}
	if _, err := run("--pickup-base-tokens", "50000"); err == nil {
		t.Fatal("expected refusal without --pickup-peer")
	}

	// Valid --pickup-peer + --pickup-base-tokens + --pickup-window-tokens returns headroom in JSON and text.
	jsonOut, err := run("--json", "--pickup-peer", peer, "--pickup-base-tokens", "100000", "--pickup-window-tokens", "400000")
	if err != nil {
		t.Fatalf("pickup flags json: %v", err)
	}
	var got contextShow
	if err := json.Unmarshal([]byte(jsonOut), &got); err != nil || got.PickupHeadroom == nil {
		t.Fatalf("decode pickup headroom: %v %s", err, jsonOut)
	}
	if got.PickupHeadroom.Peer != peer || got.PickupHeadroom.WindowSource != "measured" ||
		got.PickupHeadroom.RequiredTokens != 100_000+core.PickupBudgetTokens || got.PickupHeadroom.State != "fits" {
		t.Fatalf("unexpected pickup headroom: %+v", got.PickupHeadroom)
	}
	textOut, err := run("--pickup-peer", peer, "--pickup-base-tokens", "100000", "--pickup-window-tokens", "400000")
	if err != nil || !strings.Contains(textOut, "Pickup "+peer+":") || !strings.Contains(textOut, "measured window") {
		t.Fatalf("pickup flags text: %v\n%s", err, textOut)
	}
}
