package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/core"
)

func TestDoctorDetectsShrinkAndClaudeUpdate(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), "state")
	claudeDir := t.TempDir()

	d, err := core.Start(core.Config{StateDir: stateDir, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	addr := d.Addresses()[0]
	secret, err := core.ReadSecret(stateDir)
	if err != nil {
		t.Fatal(err)
	}

	// Register a Claude session and post a shrink observation through the HTTP API.
	workDir := t.TempDir()
	launch, err := core.CreateLaunch(context.Background(), addr, secret, core.LaunchTarget{
		Family: "claude", Directory: workDir, CLI: "/synthetic/claude", HostPID: os.Getpid(),
	})
	if err != nil {
		t.Fatal(err)
	}
	k := core.Key{Family: "claude", ID: "synthetic-doctor-claude"}
	if _, err := core.Call(context.Background(), addr, secret, "/v1/sessions/register", core.Registration{
		Family: k.Family, ID: k.ID, Directory: workDir, LaunchID: launch, Ancestors: []int{os.Getpid()},
		WakeTarget: json.RawMessage(fmt.Sprintf(`{"claude_pid":%d}`, os.Getpid())), ToolCall: true,
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	limit, occ, pct := int64(1_000_000), int64(348_135), 85.0
	if _, err := core.Call(context.Background(), addr, secret, "/v1/sessions/observe", core.Observation{
		Caller: k,
		Model:  &core.ObservedValue{Source: "claude_statusline", At: now, ID: "claude-fable-5-2"},
		Context: &core.ObservedValue{
			Source: "claude_statusline", At: now,
			LimitTokens: &limit, UsedTokens: &occ, OccupiedTokens: &occ, UsedPercent: &pct,
			Epoch: "doctor-epoch-1",
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Verify `koinon context model` sets and shows the per-model threshold (#912).
	var modelOut bytes.Buffer
	if err := contextCommand(context.Background(), []string{"model", "--state-dir", stateDir, "--address", addr, "claude-fable-5-2", "60"}, &modelOut); err != nil {
		t.Fatalf("context model: %v", err)
	}
	var showOut bytes.Buffer
	if err := contextCommand(context.Background(), []string{"show", "--state-dir", stateDir, "--address", addr}, &showOut); err != nil {
		t.Fatalf("context show: %v", err)
	}
	if !strings.Contains(showOut.String(), "claude-fable-5-2") || !strings.Contains(showOut.String(), "60% (model)") || !strings.Contains(showOut.String(), "Effective context window shrink") {
		t.Fatalf("unexpected context show output:\n%s", showOut.String())
	}

	// Seed previous Claude CLI version so doctor detects an update.
	if err := os.WriteFile(filepath.Join(stateDir, "claude-version.json"), []byte(`{"version":"2.1.335"}`), 0600); err != nil {
		t.Fatal(err)
	}
	origReader := claudeVersionReader
	claudeVersionReader = func(context.Context) string { return "2.1.336" }
	defer func() { claudeVersionReader = origReader }()

	var jsonOut bytes.Buffer
	if err := doctorCommand(context.Background(), []string{"--state-dir", stateDir, "--address", addr, "--claude-config", claudeDir, "--json"}, &jsonOut); err != nil {
		t.Fatalf("doctor --json: %v", err)
	}
	var rep doctorReport
	if err := json.Unmarshal(jsonOut.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, jsonOut.String())
	}
	if !rep.DaemonRunning || !rep.ClaudeUpdated || rep.PreviousCLIVersion != "2.1.335" || rep.ClaudeCLIVersion != "2.1.336" {
		t.Fatalf("unexpected version state: %+v", rep)
	}
	if rep.ClaudeCompactWindow.State != "absent" || len(rep.WindowShrinks) != 1 || !rep.WindowShrinks[0].ChangedAfterUpdate {
		t.Fatalf("unexpected shrink report: %+v", rep)
	}

	var humanOut bytes.Buffer
	if err := doctorCommand(context.Background(), []string{"--state-dir", stateDir, "--address", addr, "--claude-config", claudeDir}, &humanOut); err != nil {
		t.Fatalf("doctor human: %v", err)
	}
	if !strings.Contains(humanOut.String(), "Effective context window shrink") || !strings.Contains(humanOut.String(), "autoCompactWindow") {
		t.Fatalf("unexpected human output:\n%s", humanOut.String())
	}
}
