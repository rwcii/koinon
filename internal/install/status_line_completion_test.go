package install

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/rwcii/koinon/internal/setup"
)

// Install completes the status line of each configured claude, agy and grok family that it
// does not set up; a failed completion is reported and the install goes on (#631).
func TestInstallCompletesStatusLines(t *testing.T) {
	e := newEnv(t, "systemd")
	e.o.Agents = []string{"claude"}
	var asked []string
	e.o.CompleteStatusLine = func(_ context.Context, o setup.Options) (setup.Report, bool, error) {
		if o.Binary != Binary(e.o.Prefix) || o.StateDir != e.o.StateDir || o.AgyRoot != e.o.AgyRoot || o.GrokHome != e.o.GrokHome || o.ClaudeConfig != e.o.ClaudeConfig {
			t.Fatalf("completion options %+v", o)
		}
		asked = append(asked, o.Family)
		switch o.Family {
		case "agy":
			return setup.Report{OK: true, Family: "agy", Changed: []string{"agy status line in /synthetic/settings.json"},
				StatusLine: &setup.StatusLineResult{Action: "set_up", Outcome: "set_up", SettingsFile: "/synthetic/settings.json"}}, true, nil
		case "grok":
			return setup.Report{OK: true, Family: "grok"}, true, errors.New("status line not completed: settings_invalid")
		}
		return setup.Report{OK: true, Family: o.Family}, false, nil
	}
	r, err := Install(context.Background(), e.o)
	if err != nil || !r.OK {
		t.Fatalf("install %+v %v", r, err)
	}
	if want := []string{"agy", "grok"}; !reflect.DeepEqual(asked, want) {
		t.Fatalf("completion asked for %q, want %q (claude is set up by this install)", asked, want)
	}
	var agy, grok *setup.Report
	for i := range r.Agents {
		switch r.Agents[i].Family {
		case "agy":
			agy = &r.Agents[i]
		case "grok":
			grok = &r.Agents[i]
		}
	}
	if agy == nil || agy.StatusLine == nil || agy.StatusLine.Outcome != "set_up" || !slices.Contains(agy.Changed, "agy status line in /synthetic/settings.json") {
		t.Fatalf("agy report %+v", agy)
	}
	if grok == nil || grok.OK || !strings.Contains(grok.Note, "settings_invalid") {
		t.Fatalf("grok report %+v", grok)
	}
}

func TestInstallSkipsGrokSetupOfferWithSymlinkedConfig(t *testing.T) {
	e := newEnv(t, "systemd")
	e.o.CompleteStatusLine = nil
	e.o.CompleteQuestionHook = nil
	cliDir := t.TempDir()
	t.Setenv("PATH", cliDir)
	listing := `[{"name":"koinon","command":` + strconv.Quote(Binary(e.o.Prefix)) +
		`,"args":["mcp"],"enabled":true,"scope":"user"}]`
	cli := "#!/bin/sh\nprintf '%s\\n' " + setup.ShellWord(listing) + "\n"
	if err := os.WriteFile(filepath.Join(cliDir, "grok"), []byte(cli), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(e.o.GrokHome, 0700); err != nil {
		t.Fatal(err)
	}
	const contents = "[status_line]\n"
	target := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(target, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(e.o.GrokHome, "config.toml")
	if err := os.Symlink(target, config); err != nil {
		t.Fatal(err)
	}
	e.o.Ask = func(question string) (bool, error) {
		if strings.Contains(question, "question hook") {
			t.Errorf("unexpected full setup offer: %s", question)
			return true, nil
		}
		return false, nil
	}

	report, err := Install(context.Background(), e.o)
	if err != nil || !report.OK || len(e.setups) != 0 {
		t.Fatalf("install %+v, setup calls %q: %v", report, e.setups, err)
	}
	if !slices.ContainsFunc(report.Review, func(in setup.Inspection) bool {
		return in.Family == "grok" && in.Configured && in.QuestionHookNeeded && strings.Contains(in.StatusLineError, "settings_symlink")
	}) {
		t.Fatalf("expected configured Grok with a missing question hook and unreadable status line: %+v", report.Review)
	}
	if !slices.ContainsFunc(report.Agents, func(agent setup.Report) bool {
		return agent.Family == "grok" && !agent.OK && strings.Contains(agent.Note, "settings_symlink")
	}) {
		t.Fatalf("missing Grok status-line diagnostic: %+v", report.Agents)
	}
	if link, err := os.Readlink(config); err != nil || link != target {
		t.Fatalf("config link = %q, %v", link, err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != contents {
		t.Fatalf("config contents = %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(e.o.GrokHome, "hooks", "koinon.json")); !os.IsNotExist(err) {
		t.Fatalf("missing hook should remain absent: %v", err)
	}
}

func TestInstallRepairsQuestionHookWithDeclinedStatusLine(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "systemd")
	e.o.CompleteStatusLine = nil
	e.o.CompleteQuestionHook = nil
	binary := Binary(e.o.Prefix)
	cliDir := t.TempDir()
	t.Setenv("PATH", cliDir)
	listing := "koinon:\nCommand: " + binary + "\nArgs: mcp"
	cli := "#!/bin/sh\nprintf '%s\\n' " + setup.ShellWord(listing) + "\n"
	if err := os.WriteFile(filepath.Join(cliDir, "claude"), []byte(cli), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(e.o.ClaudeConfig, 0700); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(e.o.ClaudeConfig, "settings.json")
	if err := os.WriteFile(settings, []byte(`{"theme":"dark","hooks":{"Notification":[]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.ClaudeStatusLine(binary, e.o.StateDir, e.o.ClaudeConfig, false); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.ClaudeStatusLine(binary, e.o.StateDir, e.o.ClaudeConfig, true); err != nil {
		t.Fatal(err)
	}

	report, err := Install(ctx, e.o)
	if err != nil || !report.OK || len(e.setups) != 0 {
		t.Fatalf("install %+v, setup calls %q: %v", report, e.setups, err)
	}
	inspection := setup.Inspect(ctx, setup.Options{
		Family: "claude", Binary: binary, StateDir: e.o.StateDir, ClaudeConfig: e.o.ClaudeConfig,
	})
	if !inspection.Configured || inspection.QuestionHookNeeded || inspection.QuestionHookError != "" ||
		inspection.StatusLine != setup.StatusLineDeclined || inspection.StatusLineError != "" {
		t.Fatalf("inspection after install: %+v", inspection)
	}
	data, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Theme      string                     `json:"theme"`
		StatusLine json.RawMessage            `json:"statusLine"`
		Hooks      map[string]json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(data, &config); err != nil || config.Theme != "dark" ||
		config.StatusLine != nil || string(config.Hooks["Notification"]) != "[]" {
		t.Fatalf("install changed unrelated settings: %s, %v", data, err)
	}
}

func TestUninstallRemovesCompletedAgyQuestionHook(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "systemd")
	e.o.CompleteStatusLine = nil
	e.o.CompleteQuestionHook = nil
	binary := Binary(e.o.Prefix)
	cliDir := t.TempDir()
	t.Setenv("PATH", cliDir)
	listing := "koinon stdio enabled " + binary + " mcp"
	cli := "#!/bin/sh\nprintf '%s\\n' " + setup.ShellWord(listing) + "\n"
	if err := os.WriteFile(filepath.Join(cliDir, "agy"), []byte(cli), 0700); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(filepath.Dir(e.o.AgyRoot), "antigravity-cli", "settings.json")
	hooks := filepath.Join(e.o.AgyRoot, "hooks.json")
	for _, dir := range []string{filepath.Dir(settings), e.o.AgyRoot} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(settings, []byte(`{"theme":"dark"}`), 0600); err != nil {
		t.Fatal(err)
	}
	const unrelated = `{"Stop":[]}`
	if err := os.WriteFile(hooks, []byte(`{"another":`+unrelated+`}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.AgyStatusLine(binary, e.o.StateDir, settings, false); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.AgyStatusLine(binary, e.o.StateDir, settings, true); err != nil {
		t.Fatal(err)
	}
	if report, err := Install(ctx, e.o); err != nil || !report.OK || len(e.setups) != 0 {
		t.Fatalf("install %+v, setup calls %q: %v", report, e.setups, err)
	}
	o := setup.Options{Family: "agy", Binary: binary, StateDir: e.o.StateDir, AgyRoot: e.o.AgyRoot}
	if in := setup.Inspect(ctx, o); !in.Configured || in.QuestionHookNeeded ||
		in.QuestionHookError != "" || in.StatusLine != setup.StatusLineDeclined {
		t.Fatalf("inspection after install: %+v", in)
	}
	e.o.Agents = []string{"agy"}
	e.o.Remove = func(ctx context.Context, options setup.Options) (setup.Report, error) {
		options.AgyRoot = e.o.AgyRoot
		return setup.Remove(ctx, options)
	}
	uninstalled, err := Uninstall(ctx, e.o)
	if err != nil || !uninstalled.OK || len(uninstalled.Agents) != 1 ||
		!slices.Contains(uninstalled.Agents[0].Changed, "agy question hook in "+hooks) {
		t.Fatalf("uninstall %+v: %v", uninstalled, err)
	}
	data, err := os.ReadFile(hooks)
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]map[string][]json.RawMessage
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	other := config["another"]
	if len(config) != 1 || len(other) != 1 || other["Stop"] == nil || len(other["Stop"]) != 0 {
		t.Fatalf("question hook remained or other settings changed: %s", data)
	}
}

func TestUninstallContinuesWithSymlinkedAgyHooks(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "systemd")
	t.Setenv("PATH", t.TempDir())
	if r, err := Install(ctx, e.o); err != nil || !r.OK {
		t.Fatalf("install %+v: %v", r, err)
	}
	target := filepath.Join(t.TempDir(), "hooks.json")
	const contents = `{"custom":{"Stop":[]}}`
	if err := os.WriteFile(target, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(e.o.AgyRoot, 0700); err != nil {
		t.Fatal(err)
	}
	hooks := filepath.Join(e.o.AgyRoot, "hooks.json")
	if err := os.Symlink(target, hooks); err != nil {
		t.Fatal(err)
	}
	e.o.Agents = []string{"agy"}
	e.o.Remove = func(ctx context.Context, o setup.Options) (setup.Report, error) {
		o.AgyRoot = e.o.AgyRoot
		return setup.Remove(ctx, o)
	}
	report, err := Uninstall(ctx, e.o)
	if err != nil || !report.OK || report.Service != "removed" || report.BinaryResult != "removed" {
		t.Fatalf("uninstall %+v: %v", report, err)
	}
	if len(report.Agents) != 1 || !slices.ContainsFunc(report.Agents[0].Unchanged, func(line string) bool {
		return strings.HasPrefix(line, "agy hooks in "+hooks+" (settings_symlink:")
	}) {
		t.Fatalf("missing skipped hooks report: %+v", report.Agents)
	}
	if _, err := os.Stat(report.Artifact); !os.IsNotExist(err) {
		t.Fatalf("daemon service artifact remains: %v", err)
	}
	if link, err := os.Readlink(hooks); err != nil || link != target {
		t.Fatalf("hook link = %q, %v", link, err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != contents {
		t.Fatalf("hook target = %q, %v", data, err)
	}
}

func TestInstallCompletesSurveyOptOuts(t *testing.T) {
	e := newEnv(t, "systemd")
	e.o.Agents = []string{"claude"}
	var asked []string
	e.o.CompleteSurveyOptOut = func(_ context.Context, o setup.Options) (setup.Report, bool, error) {
		if o.Binary != Binary(e.o.Prefix) || o.StateDir != e.o.StateDir || o.AgyRoot != e.o.AgyRoot || o.ClaudeConfig != e.o.ClaudeConfig {
			t.Fatalf("survey completion options %+v", o)
		}
		asked = append(asked, o.Family)
		if o.Family == "agy" {
			return setup.Report{OK: true, Family: "agy", Changed: []string{"agy feedback survey opt-out in /synthetic/settings.json"}}, true, nil
		}
		return setup.Report{OK: true, Family: o.Family}, false, nil
	}
	r, err := Install(context.Background(), e.o)
	if err != nil || !r.OK {
		t.Fatalf("install %+v %v", r, err)
	}
	if want := []string{"agy"}; !reflect.DeepEqual(asked, want) {
		t.Fatalf("survey completion asked for %q, want %q", asked, want)
	}
	var agy *setup.Report
	for i := range r.Agents {
		if r.Agents[i].Family == "agy" {
			agy = &r.Agents[i]
		}
	}
	if agy == nil || !slices.Contains(agy.Changed, "agy feedback survey opt-out in /synthetic/settings.json") {
		t.Fatalf("agy survey report %+v", agy)
	}
}

// The plan names setup for a configured family whose status line is needed, and nothing for
// one that is current, declined, changed or skipped (#631).
func TestPlanNamesStatusLineCompletion(t *testing.T) {
	e := planEnv(t, "systemd")
	b := e.o.Source
	states := map[string]string{"claude": setup.StatusLineCurrent, "agy": setup.StatusLineNeeded, "grok": setup.StatusLineDeclined}
	e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
		if o.AgyRoot != e.o.AgyRoot || o.GrokHome != e.o.GrokHome {
			t.Fatalf("inspection options %+v", o)
		}
		in := setup.Inspection{Family: o.Family}
		if state, ok := states[o.Family]; ok {
			in.CLI, in.Configured, in.StatusLine = "/usr/bin/"+o.Family, true, state
		}
		return in
	}
	if steps, want := plan(t, e), []string{b + " setup agy --binary " + Binary(e.o.Prefix)}; !reflect.DeepEqual(steps, want) {
		t.Fatalf("plan %q, want %q", steps, want)
	}
	for _, state := range []string{setup.StatusLineCurrent, setup.StatusLineDeclined, setup.StatusLineChanged, setup.StatusLineSkipped, ""} {
		states["agy"] = state
		if steps := plan(t, e); len(steps) != 0 {
			t.Fatalf("state %q: plan %q", state, steps)
		}
	}
	// A status line that cannot be read is an unfinished check: an error, never current.
	inspect := e.o.Inspect
	e.o.Inspect = func(ctx context.Context, o setup.Options) setup.Inspection {
		in := inspect(ctx, o)
		if o.Family == "agy" {
			in.StatusLine, in.StatusLineError = "", "settings_invalid: the Antigravity settings are not valid JSON; not changed (/synthetic/settings.json)"
		}
		return in
	}
	steps, err := Plan(context.Background(), e.o)
	if err == nil || !strings.Contains(err.Error(), "agent_unreadable: agy status line: settings_invalid") || len(steps) != 0 {
		t.Fatalf("unreadable status line: %q %v", steps, err)
	}
}
