package install

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/setup"
)

// planDetail is PlanSteps for a test. It checks that Plan gives the same commands, in the same
// order, so the text and the JSON form cannot disagree (#745).
func planDetail(t *testing.T, e *env) PlanResult {
	t.Helper()
	result, err := PlanSteps(context.Background(), e.o)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if result.Steps == nil || result.Current != (len(result.Steps) == 0) {
		t.Fatalf("result %+v", result)
	}
	commands := []string{}
	for _, step := range result.Steps {
		if len(step.Reasons) == 0 {
			t.Fatalf("step without a reason: %+v", step)
		}
		commands = append(commands, step.Command)
	}
	if text := plan(t, e); !reflect.DeepEqual(append([]string{}, text...), commands) {
		t.Fatalf("text plan %q, JSON commands %q", text, commands)
	}
	return result
}

// codes is each step's command with its reason codes and families.
func codes(result PlanResult) []string {
	var got []string
	for _, step := range result.Steps {
		for _, r := range step.Reasons {
			got = append(got, step.Command+" | "+r.Code+" "+r.Family)
		}
	}
	return got
}

// Each step of the plan names its reason (#745), and the commands are those of the text form.
func TestPlanReasons(t *testing.T) {
	for _, backend := range []string{"systemd", "launchd"} {
		e := planEnv(t, backend)
		b, installed := e.o.Source, Binary(e.o.Prefix)
		result := planDetail(t, e)
		data, err := json.Marshal(result)
		if err != nil || string(data) != `{"current":true,"steps":[]}` {
			t.Fatalf("%s: current plan %s %v", backend, data, err)
		}
		e.o.Status = func(context.Context, string, string) (json.RawMessage, error) {
			return json.RawMessage(`{"maintainer_secret_set":false}`), nil
		}
		e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
			in := setup.Inspection{Family: o.Family}
			switch o.Family {
			case "codex":
				in.CLI = "/usr/bin/codex"
			case "agy":
				in.CLI, in.Configured, in.StatusLine = "/usr/bin/agy", true, setup.StatusLineNeeded
			}
			return in
		}
		want := []string{
			b + " maintainer secret set | maintainer_secret_unset ",
			b + " setup codex --binary " + installed + " | agent_not_set_up codex",
			b + " setup agy --binary " + installed + " | status_line_needed agy",
		}
		if got := codes(planDetail(t, e)); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: setup reasons %q, want %q", backend, got, want)
		}
		e.r.fail = func(argv []string) bool { return argv[0] == "systemctl" || argv[0] == "launchctl" }
		e.o.Status = func(context.Context, string, string) (json.RawMessage, error) {
			return nil, errors.New("connection refused")
		}
		if got := codes(planDetail(t, e)); !reflect.DeepEqual(got, []string{b + " install | no_current_daemon "}) {
			t.Fatalf("%s: no manager, no daemon: %q", backend, got)
		}
		e.r.fail = nil
		os.WriteFile(installed, []byte("older binary"), 0755)
		if got := codes(planDetail(t, e)); !reflect.DeepEqual(got, []string{b + " install | binary_differs "}) {
			t.Fatalf("%s: outdated copy: %q", backend, got)
		}
		os.Remove(e.o.Services.DaemonArtifact())
		if got := codes(planDetail(t, e)); !reflect.DeepEqual(got, []string{b + " install | not_installed "}) {
			t.Fatalf("%s: not installed: %q", backend, got)
		}
		os.MkdirAll(e.o.PythonPrefix, 0700)
		os.WriteFile(filepath.Join(e.o.PythonPrefix, "install.json"), []byte(`{"version":1}`), 0600)
		if got := codes(planDetail(t, e)); !reflect.DeepEqual(got, []string{b + " upgrade --from-python | python_install "}) {
			t.Fatalf("%s: Python-era: %q", backend, got)
		}
		// The given prefix and state directory are quoted in the command, as in the text form.
		e.o.PlanPrefix, e.o.PlanState = true, true
		result = planDetail(t, e)
		if want := b + " upgrade --from-python --prefix " + setup.ShellWord(e.o.Prefix) + " --state-dir " + setup.ShellWord(e.o.StateDir); result.Steps[0].Command != want {
			t.Fatalf("%s: quoted command %q, want %q", backend, result.Steps[0].Command, want)
		}
	}
}

func TestPlanSurveyOptOutNeeded(t *testing.T) {
	e := planEnv(t, "systemd")
	b, installed := e.o.Source, Binary(e.o.Prefix)
	e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
		in := setup.Inspection{Family: o.Family}
		if o.Family == "claude" {
			in.CLI, in.Configured, in.StatusLine, in.Survey = "/usr/bin/claude", true, setup.StatusLineCurrent, setup.SurveyOptOutNeeded
		}
		return in
	}
	want := []string{b + " setup claude --binary " + installed + " | survey_opt_out_needed claude"}
	if got := codes(planDetail(t, e)); !reflect.DeepEqual(got, want) {
		t.Fatalf("survey: %q", got)
	}
	e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
		in := setup.Inspection{Family: o.Family}
		if o.Family == "claude" {
			in.CLI, in.Configured, in.StatusLine, in.Survey = "/usr/bin/claude", true, setup.StatusLineDeclined, setup.SurveyOptOutNeeded
		}
		return in
	}
	want = []string{b + " install | survey_opt_out_needed claude"}
	if got := codes(planDetail(t, e)); !reflect.DeepEqual(got, want) {
		t.Fatalf("declined status line uses install: %q", got)
	}
	e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
		in := setup.Inspection{Family: o.Family}
		if o.Family == "agy" {
			in.CLI, in.Configured, in.StatusLine, in.Survey = "/usr/bin/agy", true, setup.StatusLineNeeded, setup.SurveyOptOutNeeded
		}
		return in
	}
	want = []string{b + " setup agy --binary " + installed + " | status_line_needed agy"}
	if got := codes(planDetail(t, e)); !reflect.DeepEqual(got, want) {
		t.Fatalf("status line covers the survey: %q", got)
	}
	e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
		in := setup.Inspection{Family: o.Family}
		if o.Family == "agy" {
			in.CLI, in.Configured, in.StatusLine, in.Survey = "/usr/bin/agy", true, setup.StatusLineSkipped, setup.SurveyOptOutNeeded
		}
		return in
	}
	if got := codes(planDetail(t, e)); len(got) != 0 {
		t.Fatalf("skipped agy dir should not emit setup step: %q", got)
	}
	e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
		in := setup.Inspection{Family: o.Family}
		if o.Family == "claude" {
			in.CLI, in.Configured, in.SurveyError = "/usr/bin/claude", true, "settings.json env is not a JSON object"
		}
		return in
	}
	res, err := PlanSteps(context.Background(), e.o)
	if err != nil {
		t.Fatalf("unreadable survey should not fail plan: %v", err)
	}
	wantNotes := []PermissionNote{{Family: "claude", Note: "settings.json env is not a JSON object"}}
	if !reflect.DeepEqual(res.SurveyNotes, wantNotes) {
		t.Fatalf("survey_notes = %+v, want %+v", res.SurveyNotes, wantNotes)
	}
}

func TestPlanQuestionHookWithDeclinedStatusLine(t *testing.T) {
	for _, family := range []string{"claude", "agy", "grok"} {
		t.Run(family, func(t *testing.T) {
			e := planEnv(t, "systemd")
			e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
				in := setup.Inspection{Family: o.Family}
				if o.Family == family {
					in.CLI, in.Configured = "/usr/bin/"+family, true
					in.StatusLine = setup.StatusLineDeclined
					in.QuestionHookNeeded = true
					if family != "grok" {
						in.Survey = setup.SurveyOptOutNeeded
					}
				}
				return in
			}
			want := []PlanReason{{Code: "question_hook_needed", Family: family}}
			if family != "grok" {
				want = append(want, PlanReason{Code: "survey_opt_out_needed", Family: family})
			}
			got := planDetail(t, e)
			if len(got.Steps) != 1 || got.Steps[0].Command != e.o.Source+" install" ||
				!reflect.DeepEqual(got.Steps[0].Reasons, want) {
				t.Fatalf("steps = %+v, want install with reasons %+v", got.Steps, want)
			}
			e.o.Tell = io.Discard
			e.o.Ask = func(question string) (bool, error) {
				t.Fatalf("offered setup for declined status line: %s", question)
				return false, nil
			}
			if agents, err := reviewFamilies(context.Background(), &e.o, &Report{Binary: Binary(e.o.Prefix)}); err != nil || len(agents) != 0 {
				t.Fatalf("interactive install selected %q: %v", agents, err)
			}
		})
	}
}

// A Homebrew copy that is not the link to the formula's opt path, and an older macOS system
// copy, name their reasons.
func TestPlanReasonsBinaries(t *testing.T) {
	e := planEnv(t, "systemd")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	brew := filepath.Join(dir, "brew with space")
	e.o.Source = homebrewKeg(t, brew, "0.7.0", "synthetic binary")
	opt := filepath.Join(brew, "opt", "koinon", "bin", "koinon")
	if got := codes(planDetail(t, e)); !reflect.DeepEqual(got, []string{"'" + opt + "' install | homebrew_link_differs "}) {
		t.Fatalf("Homebrew copy: %q", got)
	}

	s, _ := systemEnv(t)
	s.o.System = true
	if _, err := Install(context.Background(), s.o); err != nil {
		t.Fatal(err)
	}
	s.o.System = false
	s.o.Status = func(context.Context, string, string) (json.RawMessage, error) {
		return json.RawMessage(`{"maintainer_secret_set":true}`), nil
	}
	s.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection { return setup.Inspection{Family: o.Family} }
	os.WriteFile(s.o.Source, []byte("newer binary"), 0700)
	if got := codes(planDetail(t, s)); !reflect.DeepEqual(got, []string{s.o.Source + " install --system | binary_differs "}) {
		t.Fatalf("older system copy: %q", got)
	}
}

// Every entry that the install would create or replace is a reason of the one install step,
// across families and kinds; a kept file is none (#745).
func TestPlanReasonsEntries(t *testing.T) {
	e := entriesEnv(t)
	pickup := core.ClaudeSkillPath(e.o.ClaudeConfig, core.PickupSkillName)
	record := core.CodexSkillPath(e.o.Services.Home, "koinon-record")
	command := core.OpenCodeCommandPath(e.o.Opencode, "koinon-check")
	deepseek := core.DeepSeekPickupSkillPath(e.o.DSHHome)
	kept := core.OpenCodeCommandPath(e.o.Opencode, "koinon-resume")
	os.Remove(pickup)
	os.Remove(command)
	for _, path := range []string{record, deepseek} {
		if err := os.WriteFile(path, []byte("an earlier entry\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(kept, []byte("my own command\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result := planDetail(t, e)
	if len(result.Steps) != 1 || result.Steps[0].Command != e.o.Source+" install" {
		t.Fatalf("steps %+v", result.Steps)
	}
	var got []PlanReason
	got = append(got, result.Steps[0].Reasons...)
	sort.Slice(got, func(i, j int) bool { return got[i].Path < got[j].Path })
	want := []PlanReason{
		{Code: "entry_needs_install", Kind: "pickup_skill", Family: "claude", Path: pickup, Result: "created"},
		{Code: "entry_needs_install", Kind: "skill", Family: "codex", Path: record, Result: "replaced"},
		{Code: "entry_needs_install", Kind: "pickup_skill", Family: "deepseek", Path: deepseek, Result: "replaced"},
		{Code: "entry_needs_install", Kind: "opencode_command", Family: "opencode", Path: command, Result: "created"},
	}
	sort.Slice(want, func(i, j int) bool { return want[i].Path < want[j].Path })
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reasons\n%+v\nwant\n%+v", got, want)
	}
}

// A later entry that cannot be read is an unfinished check: no plan in either form.
func TestPlanReasonsUnreadableEntry(t *testing.T) {
	e := entriesEnv(t)
	os.Remove(core.ClaudeSkillPath(e.o.ClaudeConfig, core.PickupSkillName))
	path := core.CodexSkillPath(e.o.Services.Home, "koinon-standards-review")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := PlanSteps(context.Background(), e.o)
	if err == nil || !strings.HasPrefix(err.Error(), "skill_entry_unreadable: ") || !reflect.DeepEqual(result, PlanResult{}) {
		t.Fatalf("%+v %v", result, err)
	}
}

// A configured family without its recommended permission rules is named in the plan, which
// stays current: the person may have declined the rules (#937).
func TestPlanNamesMissingPermissionRules(t *testing.T) {
	e := planEnv(t, "systemd")
	e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
		in := setup.Inspection{Family: o.Family}
		switch o.Family {
		case "codex":
			in.CLI, in.Configured = "/usr/bin/codex", true
			in.Permissions = &setup.PermissionsResult{Outcome: "missing"}
		case "claude":
			in.CLI, in.Configured = "/usr/bin/claude", true
			in.Permissions = &setup.PermissionsResult{Outcome: "present"}
		case "agy":
			// Not set up: its missing rules are not reported.
			in.Permissions = &setup.PermissionsResult{Outcome: "missing"}
		}
		return in
	}
	result := planDetail(t, e)
	if !result.Current || !reflect.DeepEqual(result.PermissionsMissing, []string{"codex"}) {
		t.Fatalf("plan: %+v", result)
	}
	data, err := json.Marshal(result)
	if err != nil || !strings.Contains(string(data), `"permissions_missing":["codex"]`) {
		t.Fatalf("json: %s %v", data, err)
	}
}

func TestPlanReportsUnreadablePermissionRulesSeparately(t *testing.T) {
	e := planEnv(t, "systemd")
	const note = "/home/user/.codex/rules/koinon.rules: permission denied"
	e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
		in := setup.Inspection{Family: o.Family}
		switch o.Family {
		case "codex":
			in.CLI, in.Configured = "/usr/bin/codex", true
			in.Permissions = &setup.PermissionsResult{Outcome: "present", CommandRuleNote: note}
		case "grok":
			in.CLI, in.Configured = "/usr/bin/grok", true
			in.Permissions = &setup.PermissionsResult{Outcome: "unreadable", Reason: "settings_invalid", SettingsFile: "/home/user/.grok/config.toml"}
		}
		return in
	}
	result := planDetail(t, e)
	if !result.Current || len(result.PermissionsMissing) != 0 {
		t.Fatalf("unreadable rules should not be reported as missing: %+v", result)
	}
	want := []PermissionNote{
		{Family: "codex", Note: note},
		{Family: "grok", Note: "/home/user/.grok/config.toml: settings_invalid"},
	}
	if !reflect.DeepEqual(result.PermissionNotes, want) {
		t.Fatalf("permission_notes = %+v, want %+v", result.PermissionNotes, want)
	}
	data, err := json.Marshal(result)
	if err != nil || strings.Contains(string(data), `"permissions_missing"`) || !strings.Contains(string(data), `"permission_notes"`) {
		t.Fatalf("json: %s %v", data, err)
	}
}

func TestPlanUpdatesQuestionHooksFromOlderSetup(t *testing.T) {
	for _, family := range []string{"claude", "codex", "grok", "agy"} {
		t.Run(family, func(t *testing.T) {
			e := planEnv(t, "systemd")
			binary := Binary(e.o.Prefix)
			config := t.TempDir()
			e.o.ClaudeConfig = filepath.Join(config, "claude")
			e.o.AgyRoot = filepath.Join(config, "agy", "config")
			e.o.GrokHome = filepath.Join(config, "grok")
			t.Setenv("CODEX_HOME", filepath.Join(config, "codex"))
			for _, dir := range []string{e.o.AgyRoot, e.o.GrokHome} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := installPickupSkills(e.o, &Report{}); err != nil {
				t.Fatal(err)
			}

			var path, old, listing, matcher string
			switch family {
			case "claude":
				matcher = "AskUserQuestion"
				path = filepath.Join(e.o.ClaudeConfig, "settings.json")
				old = `{"env":{"CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY":"1"},"hooks":{"Notification":[]}}`
				listing = "koinon:\nCommand: " + binary + "\nArgs: mcp"
			case "codex":
				matcher = "^(request_user_input|request_user_input_async)$"
				path = filepath.Join(config, "codex", "hooks.json")
				old = `{"hooks":{"SessionStart":[]}}`
				listing = `{"name":"koinon","enabled":true,"transport":{"type":"stdio","command":` + strconv.Quote(binary) + `,"args":["mcp"]}}`
			case "grok":
				matcher = "ask_user_question"
				path = filepath.Join(e.o.GrokHome, "hooks", "koinon.json")
				old = "{}"
				listing = `[{"name":"koinon","enabled":true,"scope":"user","command":` + strconv.Quote(binary) + `,"args":["mcp"]}]`
			case "agy":
				matcher = "ask_question"
				path = filepath.Join(e.o.AgyRoot, "hooks.json")
				old = `{"koinon":{"Stop":[{"type":"command","command":"previous stop hook","timeout":10}]}}`
				listing = "koinon stdio enabled " + binary + " mcp"
			}
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(old), 0600); err != nil {
				t.Fatal(err)
			}
			cli := filepath.Join(config, family+"-fixture")
			if err := os.WriteFile(cli, []byte("#!/bin/sh\nprintf '%s\\n' "+setup.ShellWord(listing)+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			e.o.Inspect = func(ctx context.Context, o setup.Options) setup.Inspection {
				if o.Family != family {
					return setup.Inspection{Family: o.Family}
				}
				o.CLI = cli
				in := setup.Inspect(ctx, o)
				if !in.Configured || in.Error != "" {
					t.Fatalf("native MCP fixture was not recognized: %+v", in)
				}
				in.StatusLine, in.StatusLineError, in.Survey, in.SurveyError = setup.StatusLineCurrent, "", "", ""
				return in
			}
			want := []string{e.o.Source + " setup " + family + " --binary " + binary + " | question_hook_needed " + family}
			checkPlan := func(want []string, content string) {
				t.Helper()
				if got := codes(planDetail(t, e)); !reflect.DeepEqual(got, want) {
					t.Fatalf("plan = %q, want %q", got, want)
				}
				if got, err := os.ReadFile(path); err != nil || string(got) != content {
					t.Fatalf("inspection changed hook settings: %q, %v", got, err)
				}
			}
			checkPlan(want, old)

			e.o.Tell = io.Discard
			e.o.ReadAgyCheckFacts = func(context.Context) setup.AgyCheckFacts { return setup.AgyCheckFacts{} }
			e.o.Ask = func(question string) (bool, error) {
				if want := "Run Koinon setup for " + family + " to add or update the question hook?"; question != want {
					t.Errorf("offer = %q, want %q", question, want)
				}
				return true, nil
			}
			if agents, err := reviewFamilies(context.Background(), &e.o, &Report{Binary: binary}); err != nil || !reflect.DeepEqual(agents, []string{family}) {
				t.Fatalf("interactive install selected %q: %v", agents, err)
			}

			for _, target := range []string{filepath.Join(config, "earlier", "koinon"), binary} {
				word := setup.ShellWord(target)
				if word == target {
					word = "'" + target + "'"
				}
				command := strconv.Quote(word + " hook " + family + "-ask")
				group := `{"matcher":` + strconv.Quote(matcher) + `,"hooks":[{"type":"command","command":` + command + `,"timeout":10}]}`
				container := "hooks"
				if family == "agy" {
					container = "koinon"
				}
				settings := `{"` + container + `":{"PreToolUse":[` + group + `]}}`
				if err := os.WriteFile(path, []byte(settings), 0600); err != nil {
					t.Fatal(err)
				}
				if target == binary {
					checkPlan(nil, settings)
				} else {
					checkPlan(want, settings)
				}
			}
			if family == "agy" {
				target := path + ".source"
				before, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(path, target); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
				inspect := e.o.Inspect
				e.o.Inspect = func(ctx context.Context, o setup.Options) setup.Inspection {
					if o.Family == "claude" {
						return setup.Inspection{Family: "claude", CLI: "/usr/bin/claude", Configured: true, StatusLine: setup.StatusLineNeeded}
					}
					return inspect(ctx, o)
				}
				res := planDetail(t, e)
				want := []string{e.o.Source + " setup claude --binary " + binary + " | status_line_needed claude"}
				if got := codes(res); !reflect.DeepEqual(got, want) || len(res.QuestionHookNotes) != 1 ||
					res.QuestionHookNotes[0].Family != "agy" || !strings.Contains(res.QuestionHookNotes[0].Note, "settings_symlink") {
					t.Fatalf("symlink plan = %q, notes %+v", got, res.QuestionHookNotes)
				}
				if after, err := os.ReadFile(target); err != nil || string(after) != string(before) {
					t.Fatalf("inspection changed the symlink target: %s, %v", after, err)
				}
			}
		})
	}
}
