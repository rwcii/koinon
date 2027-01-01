package setup

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeSurveyOptOut(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	original := "{\n  \"permissions\": {\"allow\": [\"mcp__koinon\"]},\n  \"env\": {\"OTHER\": \"keep\"}\n}\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "claude", ClaudeConfig: dir}
	stateStr, _, err := readSurvey(o)
	if err != nil || stateStr != SurveyOptOutNeeded {
		t.Fatalf("before: %s %v", stateStr, err)
	}
	var report Report
	applySurvey(o, &report)
	if len(report.Changed) != 1 || report.Note != "" {
		t.Fatalf("apply: %+v", report)
	}
	parsed := map[string]any{}
	if err := json.Unmarshal(mustRead(t, path), &parsed); err != nil {
		t.Fatal(err)
	}
	env := parsed["env"].(map[string]any)
	if env[claudeSurveyEnv] != "1" || env["OTHER"] != "keep" || parsed["permissions"] == nil {
		t.Fatalf("settings: %#v", parsed)
	}
	var second Report
	applySurvey(o, &second)
	if len(second.Changed) != 0 || len(second.Unchanged) != 1 || !strings.Contains(second.Unchanged[0], "(already set)") {
		t.Fatalf("second apply: %+v", second)
	}
}

func TestClaudeSurveyNonStringAndNonFatalErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{\"env\":{\"CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY\":1}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "claude", ClaudeConfig: dir}
	if st, _, err := readSurvey(o); err != nil || st != SurveyOptOutNeeded {
		t.Fatalf("numeric env: %s %v", st, err)
	}
	var report Report
	applySurvey(o, &report)
	if len(report.Changed) != 1 || report.Note != "" {
		t.Fatalf("replace numeric: %+v", report)
	}
	if st, _, err := readSurvey(o); err != nil || st != SurveyOptOutSet {
		t.Fatalf("after replace: %s %v", st, err)
	}
	if err := os.WriteFile(path, []byte("{\"env\":\"bad\"}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var badReport Report
	applySurvey(o, &badReport)
	if !strings.Contains(badReport.Note, "could not be confirmed") {
		t.Fatalf("expected non-fatal note, got %+v", badReport)
	}
}

func TestClaudeSurveyCreatesAndRefuses(t *testing.T) {
	dir := t.TempDir()
	o := Options{Family: "claude", ClaudeConfig: dir}
	var rep Report
	applySurvey(o, &rep)
	if len(rep.Changed) != 1 || rep.Note != "" {
		t.Fatalf("create: %+v", rep)
	}
	if stateStr, _, err := readSurvey(o); err != nil || stateStr != SurveyOptOutSet {
		t.Fatalf("created state: %s %v", stateStr, err)
	}
	path := claudeSettingsPath(dir)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "real.json"), []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "real.json"), path); err != nil {
		t.Fatal(err)
	}
	if _, err := writeClaudeSurvey(path); err == nil {
		t.Fatal("symlink was accepted")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readSurvey(o); err == nil {
		t.Fatal("an array was accepted")
	}
}

func TestAgySurveyOptOutAndSkipsMissingDir(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "absent-antigravity-cli")
	missingPath := filepath.Join(missingDir, "settings.json")
	var skipReport Report
	applySurvey(Options{Family: "agy", AgySettings: missingPath}, &skipReport)
	if _, err := os.Stat(missingDir); !os.IsNotExist(err) {
		t.Fatalf("applySurvey created absent agy directory: %v", err)
	}
	if len(skipReport.Changed) != 0 || len(skipReport.Unchanged) != 0 {
		t.Fatalf("skip report: %+v", skipReport)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{\n  \"showTips\": true,\n  \"showFeedbackSurvey\": true\n}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "agy", AgySettings: path}
	if st, _, err := readSurvey(o); err != nil || st != SurveyOptOutNeeded {
		t.Fatalf("before: %s %v", st, err)
	}
	var report Report
	applySurvey(o, &report)
	if len(report.Changed) != 1 || report.Note != "" {
		t.Fatalf("apply: %+v", report)
	}
	parsed := map[string]any{}
	if err := json.Unmarshal(mustRead(t, path), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["showFeedbackSurvey"] != false || parsed["showTips"] != true {
		t.Fatalf("settings: %#v", parsed)
	}
	if st, _, err := readSurvey(o); err != nil || st != SurveyOptOutSet {
		t.Fatalf("after: %s %v", st, err)
	}
}

func TestAgySurveyNullNonBooleanAndDuplicateKey(t *testing.T) {
	for _, body := range []string{
		"{\"showFeedbackSurvey\": null}\n",
		"{\"showFeedbackSurvey\": \"true\"}\n",
		"{\"showFeedbackSurvey\": false, \"showFeedbackSurvey\": true}\n",
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "settings.json")
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		o := Options{Family: "agy", AgySettings: path}
		if st, _, err := readSurvey(o); err != nil || st != SurveyOptOutNeeded {
			t.Fatalf("%s: read = %s %v, want opt_out_needed", body, st, err)
		}
		var rep Report
		applySurvey(o, &rep)
		if len(rep.Changed) != 1 || rep.Note != "" {
			t.Fatalf("%s: apply = %+v", body, rep)
		}
		parsed := map[string]any{}
		if err := json.Unmarshal(mustRead(t, path), &parsed); err != nil {
			t.Fatal(err)
		}
		if parsed["showFeedbackSurvey"] != false {
			t.Fatalf("%s: decoded = %#v, want false", body, parsed["showFeedbackSurvey"])
		}
	}
}

func TestCompleteSurveyOptOut(t *testing.T) {
	dir := t.TempDir()
	claudeDir := filepath.Join(dir, "claude")
	if err := os.MkdirAll(claudeDir, 0700); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "koinon")
	cli, entries, _ := syntheticCLI(t, "claude")
	if err := os.WriteFile(entries, []byte("koinon "+binary+" mcp\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "claude", Binary: binary, CLI: cli, ClaudeConfig: claudeDir}
	rep, ran, err := CompleteSurveyOptOut(context.Background(), o)
	if err != nil || !ran || len(rep.Changed) != 1 {
		t.Fatalf("complete: ran=%v err=%v rep=%+v", ran, err, rep)
	}
	if st, _, err := readSurvey(o); err != nil || st != SurveyOptOutSet {
		t.Fatalf("after complete: %s %v", st, err)
	}
	if _, ran, err := CompleteSurveyOptOut(context.Background(), o); err != nil || ran {
		t.Fatalf("second complete: ran=%v err=%v", ran, err)
	}
	unconfCLI, _, _ := syntheticCLI(t, "claude")
	o2 := o
	o2.CLI = unconfCLI
	o2.ClaudeConfig = filepath.Join(dir, "claude2")
	if _, ran, err := CompleteSurveyOptOut(context.Background(), o2); err != nil || ran {
		t.Fatalf("unconfigured complete: ran=%v err=%v", ran, err)
	}
}

func TestInspectSurveyAndGrokStatusLine(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	binary := filepath.Join(dir, "koinon")

	grokCLI, grokEntries, _ := syntheticCLI(t, "grok")
	if err := os.WriteFile(grokEntries, []byte("koinon "+binary+" mcp\n"), 0600); err != nil {
		t.Fatal(err)
	}
	grokHome := filepath.Join(dir, "grok")
	if err := os.MkdirAll(grokHome, 0700); err != nil {
		t.Fatal(err)
	}
	grokIn := Inspect(context.Background(), Options{Family: "grok", Binary: binary, CLI: grokCLI, StateDir: state, GrokHome: grokHome})
	if !grokIn.Configured || grokIn.StatusLine != StatusLineNeeded || grokIn.Survey != "" || grokIn.SurveyError != "" {
		t.Fatalf("grok inspect: %+v", grokIn)
	}

	claudeCLI, claudeEntries, _ := syntheticCLI(t, "claude")
	if err := os.WriteFile(claudeEntries, []byte("koinon "+binary+" mcp\n"), 0600); err != nil {
		t.Fatal(err)
	}
	claudeDir := filepath.Join(dir, "claude")
	if err := os.MkdirAll(claudeDir, 0700); err != nil {
		t.Fatal(err)
	}
	claudeIn := Inspect(context.Background(), Options{Family: "claude", Binary: binary, CLI: claudeCLI, StateDir: state, ClaudeConfig: claudeDir})
	if !claudeIn.Configured || claudeIn.Survey != SurveyOptOutNeeded || claudeIn.SurveyError != "" {
		t.Fatalf("claude inspect: %+v", claudeIn)
	}
	if err := os.WriteFile(filepath.Join(claudeDir, "settings.json"), []byte(`{"env":"bad"}`), 0600); err != nil {
		t.Fatal(err)
	}
	claudeErrIn := Inspect(context.Background(), Options{Family: "claude", Binary: binary, CLI: claudeCLI, StateDir: state, ClaudeConfig: claudeDir})
	if claudeErrIn.SurveyError == "" || claudeErrIn.Survey != "" {
		t.Fatalf("claude inspect error: %+v", claudeErrIn)
	}

	agyCLI, agyEntries, _ := syntheticCLI(t, "agy")
	if err := os.WriteFile(agyEntries, []byte("koinon "+binary+" mcp\n"), 0600); err != nil {
		t.Fatal(err)
	}
	agyIn := Inspect(context.Background(), Options{Family: "agy", Binary: binary, CLI: agyCLI, StateDir: state,
		AgySettings: filepath.Join(dir, "missing-agy-cli", "settings.json")})
	if !agyIn.Configured || agyIn.Survey != "" || agyIn.SurveyError != "" {
		t.Fatalf("agy absent-dir inspect: %+v", agyIn)
	}
}

func TestSurveyFindingsNameUnsupportedFamilies(t *testing.T) {
	dir := t.TempDir()
	findings := SurveyFindings(Options{
		ClaudeConfig: dir,
		AgySettings:  filepath.Join(dir, "agy-settings.json"),
	})
	got := map[string]string{}
	for _, finding := range findings {
		got[finding.Family] = finding.State
	}
	for _, family := range []string{"codex", "opencode", "grok", "deepseek"} {
		if got[family] != SurveyNoOptOut {
			t.Fatalf("%s: %q", family, got[family])
		}
	}
	for _, family := range []string{"claude", "agy"} {
		if got[family] != SurveyOptOutNeeded {
			t.Fatalf("%s: %q", family, got[family])
		}
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
