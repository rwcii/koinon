package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

	// Register a Claude session via real HTTP entry points.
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
	limit := int64(1_000_000)

	// 1. Pre-update healthy observation on 2.1.335 (~1M effective).
	occHealthy, pctHealthy := int64(92_200), 9.2
	if _, err := core.Call(context.Background(), addr, secret, "/v1/sessions/observe", core.Observation{
		Caller: k,
		Model:  &core.ObservedValue{Source: "claude_statusline", At: now, ID: "claude-fable-5-2"},
		Context: &core.ObservedValue{
			Source: "claude_statusline", At: now, CLIVersion: "2.1.335",
			LimitTokens: &limit, UsedTokens: &occHealthy, OccupiedTokens: &occHealthy, UsedPercent: &pctHealthy,
			Epoch: "doctor-epoch-1",
		},
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Shrink on the SAME version (2.1.335) while CLI on disk is already 2.1.336:
	//    doctor must NOT relabel the old 2.1.335 shrink as ChangedAfterUpdate.
	occShrunk, pctShrunk := int64(348_135), 85.0
	if _, err := core.Call(context.Background(), addr, secret, "/v1/sessions/observe", core.Observation{
		Caller: k,
		Model:  &core.ObservedValue{Source: "claude_statusline", At: now + 1000, ID: "claude-fable-5-2"},
		Context: &core.ObservedValue{
			Source: "claude_statusline", At: now + 1000, CLIVersion: "2.1.335",
			LimitTokens: &limit, UsedTokens: &occShrunk, OccupiedTokens: &occShrunk, UsedPercent: &pctShrunk,
			Epoch: "doctor-epoch-2",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "claude-version.json"), []byte(`{"version":"2.1.335"}`), 0600); err != nil {
		t.Fatal(err)
	}
	origReader := claudeVersionReader
	claudeVersionReader = func(context.Context) string { return "2.1.336" }
	defer func() { claudeVersionReader = origReader }()

	var preOut bytes.Buffer
	if err := doctorCommand(context.Background(), []string{"--state-dir", stateDir, "--address", addr, "--claude-config", claudeDir, "--json"}, &preOut); err == nil {
		t.Fatal("doctor --json must exit non-zero when a shrink is present")
	}
	var preRep doctorReport
	if err := json.Unmarshal(preOut.Bytes(), &preRep); err != nil {
		t.Fatalf("unmarshal preRep: %v\n%s", err, preOut.String())
	}
	if preRep.OK || !preRep.ClaudeUpdated || len(preRep.WindowShrinks) != 1 || preRep.WindowShrinks[0].ChangedAfterUpdate {
		t.Fatalf("doctor must not relabel pre-update shrink as ChangedAfterUpdate: %+v", preRep)
	}

	// 3. Recover on 2.1.335, then observe a fresh post-update shrink on 2.1.336.
	if _, err := core.Call(context.Background(), addr, secret, "/v1/sessions/observe", core.Observation{
		Caller: k,
		Model:  &core.ObservedValue{Source: "claude_statusline", At: now + 2000, ID: "claude-fable-5-2"},
		Context: &core.ObservedValue{
			Source: "claude_statusline", At: now + 2000, CLIVersion: "2.1.335",
			LimitTokens: &limit, UsedTokens: &occHealthy, OccupiedTokens: &occHealthy, UsedPercent: &pctHealthy,
			Epoch: "doctor-epoch-3",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := core.Call(context.Background(), addr, secret, "/v1/sessions/observe", core.Observation{
		Caller: k,
		Model:  &core.ObservedValue{Source: "claude_statusline", At: now + 3000, ID: "claude-fable-5-2"},
		Context: &core.ObservedValue{
			Source: "claude_statusline", At: now + 3000, CLIVersion: "2.1.336",
			LimitTokens: &limit, UsedTokens: &occShrunk, OccupiedTokens: &occShrunk, UsedPercent: &pctShrunk,
			Epoch: "doctor-epoch-4",
		},
	}); err != nil {
		t.Fatal(err)
	}

	var jsonOut bytes.Buffer
	if err := doctorCommand(context.Background(), []string{"--state-dir", stateDir, "--address", addr, "--claude-config", claudeDir, "--json"}, &jsonOut); err == nil {
		t.Fatal("doctor --json must exit non-zero when a shrink is present")
	}
	var rep doctorReport
	if err := json.Unmarshal(jsonOut.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, jsonOut.String())
	}
	if rep.OK || !rep.DaemonRunning || rep.ClaudeCompactWindow.State != "absent" || len(rep.WindowShrinks) != 1 ||
		!rep.WindowShrinks[0].ChangedAfterUpdate || rep.WindowShrinks[0].PreviousCLIVersion != "2.1.335" || rep.WindowShrinks[0].CLIVersion != "2.1.336" {
		t.Fatalf("unexpected post-update shrink report: %+v", rep)
	}
	surveyStates := map[string]string{}
	for _, s := range rep.Surveys {
		surveyStates[s.Family] = s.State
	}
	if surveyStates["claude"] != "opt_out_needed" || surveyStates["grok"] != "no_opt_out" || surveyStates["codex"] != "no_opt_out" {
		t.Fatalf("unexpected doctor survey states: %+v", rep.Surveys)
	}

	var humanOut bytes.Buffer
	if err := doctorCommand(context.Background(), []string{"--state-dir", stateDir, "--address", addr, "--claude-config", claudeDir}, &humanOut); err == nil {
		t.Fatal("doctor must exit non-zero when a shrink is present")
	}
	if !strings.Contains(humanOut.String(), "Effective context window shrink") || !strings.Contains(humanOut.String(), "2.1.335 -> 2.1.336") || !strings.Contains(humanOut.String(), "autoCompactWindow") ||
		!strings.Contains(humanOut.String(), "Feedback survey opt-out: claude not set") || !strings.Contains(humanOut.String(), "Feedback survey opt-out: grok not available") {
		t.Fatalf("unexpected human output:\n%s", humanOut.String())
	}

	// 4. Verify #912 CLI vs API clear contract:
	//    - CLI sets 60, refuses 0, and clears with `family`.
	//    - HTTP API clears with `0`.
	var modelOut bytes.Buffer
	if err := contextCommand(context.Background(), []string{"model", "--state-dir", stateDir, "--address", addr, "claude-fable-5-2", "60"}, &modelOut); err != nil {
		t.Fatalf("context model set: %v", err)
	}
	var showOut bytes.Buffer
	if err := contextCommand(context.Background(), []string{"show", "--state-dir", stateDir, "--address", addr}, &showOut); err != nil {
		t.Fatalf("context show: %v", err)
	}
	if !strings.Contains(showOut.String(), "claude-fable-5-2") || !strings.Contains(showOut.String(), "60% (model)") {
		t.Fatalf("unexpected context show output:\n%s", showOut.String())
	}
	if err := contextCommand(context.Background(), []string{"model", "--state-dir", stateDir, "--address", addr, "claude-fable-5-2", "0"}, &bytes.Buffer{}); err == nil {
		t.Fatalf("CLI context model 0 should be refused; CLI clears with family")
	}
	if err := contextCommand(context.Background(), []string{"model", "--state-dir", stateDir, "--address", addr, "claude-fable-5-2", "family"}, &bytes.Buffer{}); err != nil {
		t.Fatalf("CLI context model family clear: %v", err)
	}
	// Set again via CLI, then clear via HTTP API with threshold: 0.
	if err := contextCommand(context.Background(), []string{"model", "--state-dir", stateDir, "--address", addr, "claude-fable-5-2", "62"}, &bytes.Buffer{}); err != nil {
		t.Fatalf("context model re-set: %v", err)
	}
	if _, err := core.Call(context.Background(), addr, secret, "/v1/context/model-threshold", map[string]any{"model": "claude-fable-5-2", "threshold": 0}); err != nil {
		t.Fatalf("API clear with 0: %v", err)
	}
	var afterClear bytes.Buffer
	if err := contextCommand(context.Background(), []string{"show", "--state-dir", stateDir, "--address", addr}, &afterClear); err != nil {
		t.Fatalf("context show after API clear: %v", err)
	}
	if strings.Contains(afterClear.String(), "62% (model)") {
		t.Fatalf("model threshold still active after API clear:\n%s", afterClear.String())
	}
}

func TestDoctorJSONOKIsFalseWhenChecksFail(t *testing.T) {
	orig := claudeVersionReader
	t.Cleanup(func() { claudeVersionReader = orig })
	claudeVersionReader = func(context.Context) string { return "2.1.336" }
	stateDir := t.TempDir()
	claudeDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(claudeDir, "settings.json"), 0700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := doctorCommand(context.Background(), []string{"--state-dir", stateDir, "--address", "127.0.0.1:1", "--claude-config", claudeDir, "--json"}, &out)
	if !errors.Is(err, errDoctorNotOK) {
		t.Fatalf("doctor --json exit: %v", err)
	}
	var rep doctorReport
	if jsonErr := json.Unmarshal(out.Bytes(), &rep); jsonErr != nil {
		t.Fatalf("unmarshal: %v\n%s", jsonErr, out.String())
	}
	if rep.OK || rep.DaemonRunning || rep.ClaudeCompactWindow.State != "error" {
		t.Fatalf("ok must be false when the daemon is down and settings are unreadable: %+v", rep)
	}
}

func TestDoctorVersionFileDoesNotFollowSymlink(t *testing.T) {
	stateDir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.json")
	if err := os.WriteFile(outside, []byte(`{"version":"kept"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(stateDir, "claude-version.json")); err != nil {
		t.Fatal(err)
	}
	orig := claudeVersionReader
	claudeVersionReader = func(context.Context) string { return "2.1.336" }
	defer func() { claudeVersionReader = orig }()

	var out bytes.Buffer
	_ = doctorCommand(context.Background(), []string{"--state-dir", stateDir, "--address", "127.0.0.1:1", "--claude-config", t.TempDir(), "--json"}, &out)
	got, err := os.ReadFile(outside)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"version":"kept"}` {
		t.Fatalf("symlink target was overwritten: %s", got)
	}
	info, err := os.Lstat(filepath.Join(stateDir, "claude-version.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("version file symlink was replaced")
	}
}
