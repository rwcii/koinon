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
	"github.com/rwcii/koinon/internal/setup"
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

func TestDoctorStatusLineFindings(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("GROK_HOME", filepath.Join(root, "grok"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "claude"))
	state := filepath.Join(root, "state")
	daemon, err := core.Start(core.Config{StateDir: state, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatal(err)
	}
	defer daemon.Close()
	oldReader := claudeVersionReader
	claudeVersionReader = func(context.Context) string { return "" }
	t.Cleanup(func() { claudeVersionReader = oldReader })
	args := []string{"--state-dir", state, "--address", daemon.Addresses()[0]}
	type statusLineCase struct {
		name, family, state, wrapper, live, code, step string
	}
	tests := []statusLineCase{
		{"Claude match", "claude", "enabled", `{"type":"command","command":"koinon hook claude-status"}`, `{"statusLine":{"type":"command","command":"koinon hook claude-status"}}`, "", ""},
		{"Claude missing hook", "claude", "enabled", `{"type":"command","command":"koinon hook claude-status"}`, `{}`, "statusline_unverified", "run koinon setup claude"},
		{"Claude replacement command", "claude", "enabled", `{"type":"command","command":"koinon hook claude-status"}`, `{"statusLine":{"type":"command","command":"custom"}}`, "statusline_unverified", "run koinon setup claude"},
		{"Claude edited wrapper", "claude", "enabled", `{"type":"command","command":"koinon hook claude-status"}`, `{"statusLine":{"type":"command","command":"koinon hook claude-status --command custom"}}`, "statusline_changed", "restore the status-line wrapper"},
		{"Agy true marker", "agy", "enabled", `{"type":"command","command":"koinon hook agy-status"}`, `{"statusLine":{"type":"command","command":"koinon hook agy-status","enabled":true}}`, "", ""},
		{"Agy disabled live", "agy", "enabled", `{"type":"command","command":"koinon hook agy-status"}`, `{"statusLine":{"type":"command","command":"koinon hook agy-status","enabled":false}}`, "statusline_changed", "restore the status-line wrapper"},
		{"Agy recorded disabled", "agy", "enabled", `{"type":"command","command":"koinon hook agy-status","enabled":false}`, `{"statusLine":{"type":"command","command":"koinon hook agy-status","enabled":false}}`, "statusline_changed", "set the restored statusLine.enabled to true"},
		{"Agy malformed settings", "agy", "enabled", `{"type":"command","command":"koinon hook agy-status"}`, `{"statusLine":`, "statusline_unverified", "correct the JSON"},
		{"Grok match", "grok", "enabled", `{"type":"command","command":"koinon hook grok-status","refresh_interval":30}`, "[ui.status_line]\ntype = 'command'\ncommand = 'koinon hook grok-status'\nrefresh_interval = 30\n", "", ""},
		{"Grok legacy match", "grok", "enabled", `{"type":"command","command":"koinon hook grok-status"}`, "[ui.status_line]\ntype = 'command'\ncommand = 'koinon hook grok-status'\nrefresh_interval = 9\n", "", ""},
		{"Grok edited interval", "grok", "enabled", `{"type":"command","command":"koinon hook grok-status","refresh_interval":30}`, "[ui.status_line]\ntype = 'command'\ncommand = 'koinon hook grok-status'\nrefresh_interval = 15\n", "statusline_changed", "restore the status-line wrapper"},
		{"Grok unusual shape", "grok", "enabled", `{"type":"command","command":"koinon hook grok-status","refresh_interval":30}`, "[ui]\nstatus_line = 'custom'\n", "statusline_unverified", "plain [ui.status_line] table"},
		{"Grok absent file", "grok", "enabled", `{"type":"command","command":"koinon hook grok-status","refresh_interval":30}`, "", "", ""},
		{"Grok declined", "grok", "declined", "null", "[ui.status_line]\ncommand = 'custom'\n", "", ""},
		{"Agy absent record", "agy", "", "", `{"statusLine":{"type":"command","command":"custom"}}`, "", ""},
		{"Agy pending", "agy", "pending", `{"type":"command","command":"koinon hook agy-status"}`, `{"statusLine":{"type":"command","command":"koinon hook agy-status"}}`, "statusline_unverified", "run koinon setup agy"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			paths := map[string]string{
				"claude": filepath.Join(root, "claude", "settings.json"),
				"agy":    filepath.Join(root, "agy-custom", "settings.json"),
				"grok":   filepath.Join(root, "grok", "config.toml"),
			}
			settings := paths[tc.family]
			record := filepath.Join(state, tc.family+"-statusline.json")
			var recordBytes []byte
			if tc.state != "" {
				encoded, err := json.Marshal(struct {
					State        string          `json:"state"`
					SettingsFile string          `json:"settings_file"`
					Wrapper      json.RawMessage `json:"wrapper"`
				}{tc.state, settings, json.RawMessage(tc.wrapper)})
				if err != nil {
					t.Fatal(err)
				}
				recordBytes = encoded
			}
			files := map[string][]byte{record: recordBytes, settings: []byte(tc.live)}
			for path, contents := range files {
				if len(contents) == 0 {
					continue
				}
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, contents, 0o600); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := os.Remove(path); err != nil {
						t.Error(err)
					}
				})
			}
			for _, format := range []string{"text", "json"} {
				commandArgs := append([]string(nil), args...)
				if format == "json" {
					commandArgs = append(commandArgs, "--json")
				}
				var out bytes.Buffer
				err := doctorCommand(context.Background(), commandArgs, &out)
				if tc.code == "" && err != nil || tc.code != "" && !errors.Is(err, errDoctorNotOK) {
					t.Fatalf("%s doctor exit = %v, output = %s", format, err, &out)
				}
				if format == "json" {
					var report doctorReport
					if err := json.Unmarshal(out.Bytes(), &report); err != nil {
						t.Fatal(err)
					}
					if tc.code == "" {
						if !report.OK || len(report.StatusLines) != 0 {
							t.Fatalf("healthy report = %+v", report)
						}
					} else if report.OK || len(report.StatusLines) != 1 || report.StatusLines[0].Code != tc.code ||
						report.StatusLines[0].Family != tc.family || report.StatusLines[0].Path != settings ||
						!strings.Contains(report.StatusLines[0].Step, tc.step) {
						t.Fatalf("mismatch report = %+v", report)
					}
				} else if tc.code != "" && (!strings.Contains(out.String(), tc.family+" "+tc.code) || !strings.Contains(out.String(), tc.step)) {
					t.Fatalf("text report = %s", &out)
				}
			}
			for path, before := range files {
				got, err := os.ReadFile(path)
				if len(before) == 0 {
					if !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("doctor created %s: %v", path, err)
					}
				} else if err != nil || !bytes.Equal(got, before) {
					t.Fatalf("doctor changed %s: %v", path, err)
				}
			}
		})
	}

	t.Run("managed settings symlink", func(t *testing.T) {
		settings := filepath.Join(root, ".gemini", "antigravity-cli", "settings.json")
		source := filepath.Join(root, "managed-settings.json")
		if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
			t.Fatal(err)
		}
		writeSource := func(data string) {
			t.Helper()
			if err := os.WriteFile(source, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		writeSource(`{}`)
		if _, err := setup.AgyStatusLine("/opt/koinon", state, source, false); err != nil {
			t.Fatal(err)
		}
		record := filepath.Join(state, "agy-statusline.json")
		recordBytes, err := os.ReadFile(record)
		if err != nil {
			t.Fatal(err)
		}
		recordBytes = bytes.ReplaceAll(recordBytes, []byte(source), []byte(settings))
		if err := os.WriteFile(record, recordBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(source, settings); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			for _, path := range []string{settings, source, record} {
				if err := os.Remove(path); err != nil {
					t.Error(err)
				}
			}
		})

		var out bytes.Buffer
		if err := doctorCommand(context.Background(), args, &out); err != nil {
			t.Fatalf("doctor with linked settings: %v, output = %s", err, &out)
		}
		writeSource(`{}`)
		out.Reset()
		if err := doctorCommand(context.Background(), args, &out); !errors.Is(err, errDoctorNotOK) ||
			!strings.Contains(out.String(), "in the source that provides") {
			t.Fatalf("doctor with changed linked settings: %v, output = %s", err, &out)
		}
		if target, err := os.Readlink(settings); err != nil || target != source {
			t.Fatalf("doctor changed the settings symlink: target %q, error %v", target, err)
		}
	})

	t.Run("Agy recovery", func(t *testing.T) {
		settings := filepath.Join(root, ".gemini", "antigravity-cli", "settings.json")
		if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
			t.Fatal(err)
		}
		writeOriginal := func(enabled bool) {
			t.Helper()
			data := fmt.Sprintf(`{"statusLine":{"type":"command","command":"custom-status","enabled":%t}}`, enabled)
			if err := os.WriteFile(settings, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		run := func(remove bool, want string) {
			t.Helper()
			result, err := setup.AgyStatusLine("/opt/koinon", state, settings, remove)
			if err != nil || result.Outcome != want {
				t.Fatalf("setup remove=%v: %+v %v, want %s", remove, result, err, want)
			}
		}

		writeOriginal(false)
		run(false, "set_up")
		var out bytes.Buffer
		if err := doctorCommand(context.Background(), args, &out); !errors.Is(err, errDoctorNotOK) ||
			!strings.Contains(out.String(), "koinon setup agy --remove-status-line") {
			t.Fatalf("doctor exit = %v, output = %s", err, &out)
		}
		run(true, "restored")
		writeOriginal(true)
		run(false, "set_up")
		out.Reset()
		if err := doctorCommand(context.Background(), args, &out); err != nil {
			t.Fatalf("doctor after recovery: %v, output = %s", err, &out)
		}
	})
}

func TestDoctorAntigravitySurveyRequiresSettingsDirectory(t *testing.T) {
	orig := claudeVersionReader
	t.Cleanup(func() { claudeVersionReader = orig })
	claudeVersionReader = func(context.Context) string { return "" }
	home := t.TempDir()
	t.Setenv("HOME", home)
	state := t.TempDir()
	settingsDir := filepath.Join(home, ".gemini", "antigravity-cli")
	for _, tc := range []struct {
		name  string
		setup func() error
		want  string
	}{
		{"absent", func() error { return nil }, "no_opt_out"},
		{"present", func() error { return os.MkdirAll(settingsDir, 0700) }, "opt_out_needed"},
		{"set", func() error {
			return os.WriteFile(filepath.Join(settingsDir, "settings.json"), []byte(`{"showFeedbackSurvey":false}`), 0600)
		}, "opt_out_set"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.setup(); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			err := doctorCommand(context.Background(), []string{"--state-dir", state, "--address", "127.0.0.1:1", "--claude-config", home, "--json"}, &out)
			if !errors.Is(err, errDoctorNotOK) {
				t.Fatalf("doctor --json exit: %v", err)
			}
			var rep doctorReport
			if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
				t.Fatal(err)
			}
			for _, finding := range rep.Surveys {
				if finding.Family == "agy" {
					if finding.State != tc.want {
						t.Errorf("survey state = %q, want %q", finding.State, tc.want)
					}
					return
				}
			}
			t.Fatal("doctor report is missing the Antigravity survey finding")
		})
	}
}
