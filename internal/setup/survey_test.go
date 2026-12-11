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
	state := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "settings.json")
	original := "{\n  \"permissions\": {\"allow\": [\"mcp__koinon\"]},\n  \"env\": {\"OTHER\": \"keep\"}\n}\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "claude", ClaudeConfig: dir, StateDir: state}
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
	var removed Report
	removeSurvey(o, &removed)
	if len(removed.Changed) != 1 || removed.Note != "" {
		t.Fatalf("remove: %+v", removed)
	}
	parsed = map[string]any{}
	if err := json.Unmarshal(mustRead(t, path), &parsed); err != nil {
		t.Fatal(err)
	}
	env = parsed["env"].(map[string]any)
	if _, ok := env[claudeSurveyEnv]; ok || env["OTHER"] != "keep" {
		t.Fatalf("after remove: %#v", parsed)
	}
}

func TestClaudeSurveyPreservesPreexistingEmptyEnvAndRestoresOriginal(t *testing.T) {
	// Pre-existing empty env object stays present after uninstall.
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{\"env\":{}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "claude", ClaudeConfig: dir, StateDir: state}
	var applyRep, removeRep Report
	applySurvey(o, &applyRep)
	if len(applyRep.Changed) != 1 || applyRep.Note != "" {
		t.Fatalf("apply: %+v", applyRep)
	}
	removeSurvey(o, &removeRep)
	if len(removeRep.Changed) != 1 || removeRep.Note != "" {
		t.Fatalf("remove: %+v", removeRep)
	}
	parsed := map[string]any{}
	if err := json.Unmarshal(mustRead(t, path), &parsed); err != nil {
		t.Fatal(err)
	}
	if _, ok := parsed["env"]; !ok {
		t.Fatalf("pre-existing empty env was dropped: %#v", parsed)
	}

	// Pre-existing explicit value ("0") is restored on uninstall.
	dir2 := t.TempDir()
	state2 := filepath.Join(t.TempDir(), "state")
	path2 := filepath.Join(dir2, "settings.json")
	if err := os.WriteFile(path2, []byte("{\"env\":{\"CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY\":\"0\"}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o2 := Options{Family: "claude", ClaudeConfig: dir2, StateDir: state2}
	var a2, r2 Report
	applySurvey(o2, &a2)
	removeSurvey(o2, &r2)
	parsed2 := map[string]any{}
	if err := json.Unmarshal(mustRead(t, path2), &parsed2); err != nil {
		t.Fatal(err)
	}
	if env := parsed2["env"].(map[string]any); env[claudeSurveyEnv] != "0" {
		t.Fatalf("original value not restored: %#v", parsed2)
	}
}

func TestClaudeSurveyNonStringAndNonFatalErrors(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{\"env\":{\"CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY\":1}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "claude", ClaudeConfig: dir, StateDir: state}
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
	if !strings.Contains(badReport.Note, "was not changed") {
		t.Fatalf("expected non-fatal note, got %+v", badReport)
	}
}

func TestClaudeSurveyCreatesAndRefuses(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	o := Options{Family: "claude", ClaudeConfig: dir, StateDir: state}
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
	if _, err := planClaudeSurveyWrite(path); err == nil {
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

func TestAgySurveyOptOutRestoresOriginalAndSkipsMissingDir(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "absent-antigravity-cli")
	missingPath := filepath.Join(missingDir, "settings.json")
	var skipReport Report
	applySurvey(Options{Family: "agy", AgySettings: missingPath, StateDir: filepath.Join(t.TempDir(), "state")}, &skipReport)
	if _, err := os.Stat(missingDir); !os.IsNotExist(err) {
		t.Fatalf("applySurvey created absent agy directory: %v", err)
	}
	if len(skipReport.Changed) != 0 || len(skipReport.Unchanged) != 0 {
		t.Fatalf("skip report: %+v", skipReport)
	}

	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{\n  \"showTips\": true,\n  \"showFeedbackSurvey\": true\n}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "agy", AgySettings: path, StateDir: state}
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
	var removed Report
	removeSurvey(o, &removed)
	if len(removed.Changed) != 1 || removed.Note != "" {
		t.Fatalf("remove: %+v", removed)
	}
	parsed = map[string]any{}
	if err := json.Unmarshal(mustRead(t, path), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["showFeedbackSurvey"] != true || parsed["showTips"] != true {
		t.Fatalf("original value not restored on remove: %#v", parsed)
	}
}

func TestAgySurveyNullAndNonBooleanOverwritten(t *testing.T) {
	for _, body := range []string{
		"{\"showFeedbackSurvey\": null}\n",
		"{\"showFeedbackSurvey\": \"true\"}\n",
	} {
		dir := t.TempDir()
		state := filepath.Join(t.TempDir(), "state")
		path := filepath.Join(dir, "settings.json")
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		o := Options{Family: "agy", AgySettings: path, StateDir: state}
		if st, _, err := readSurvey(o); err != nil || st != SurveyOptOutNeeded {
			t.Fatalf("%s: read = %s %v, want opt_out_needed", body, st, err)
		}
		var rep Report
		applySurvey(o, &rep)
		if len(rep.Changed) != 1 || rep.Note != "" {
			t.Fatalf("%s: apply = %+v", body, rep)
		}
		if st, _, err := readSurvey(o); err != nil || st != SurveyOptOutSet {
			t.Fatalf("%s: after = %s %v, want opt_out_set", body, st, err)
		}
	}
}

func TestOwnershipSaveFailureRetryAndMultiRootUninstall(t *testing.T) {
	// A state-dir error prevents editing settings so a later retry still records ownership.
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	badState := filepath.Join(t.TempDir(), "bad-state")
	if err := os.MkdirAll(badState, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(badState, 0755); err != nil {
		t.Fatal(err)
	}
	var failRep Report
	applySurvey(Options{Family: "agy", AgySettings: path, StateDir: badState}, &failRep)
	if len(failRep.Changed) != 0 || !strings.Contains(failRep.Note, "ownership record") {
		t.Fatalf("expected ownership failure note without write: %+v", failRep)
	}
	if st, _, err := readAgySurvey(path); err != nil || st != SurveyOptOutNeeded {
		t.Fatalf("settings should remain unchanged after ownership failure: %s %v", st, err)
	}
	// Fix state dir permissions, retry setup, and verify uninstall removes it.
	if err := os.Chmod(badState, 0700); err != nil {
		t.Fatal(err)
	}
	var retryRep Report
	applySurvey(Options{Family: "agy", AgySettings: path, StateDir: badState}, &retryRep)
	if len(retryRep.Changed) != 1 || retryRep.Note != "" {
		t.Fatalf("retry: %+v", retryRep)
	}

	// Second settings path under the same state dir keeps both paths owned.
	dir2 := t.TempDir()
	path2 := filepath.Join(dir2, "settings.json")
	if err := os.WriteFile(path2, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var secondRep Report
	applySurvey(Options{Family: "agy", AgySettings: path2, StateDir: badState}, &secondRep)
	if len(secondRep.Changed) != 1 || secondRep.Note != "" {
		t.Fatalf("second root: %+v", secondRep)
	}
	// Uninstall with a third/default path removes both recorded paths.
	var removeRep Report
	removeSurvey(Options{Family: "agy", AgySettings: filepath.Join(t.TempDir(), "settings.json"), StateDir: badState}, &removeRep)
	if len(removeRep.Changed) != 2 || removeRep.Note != "" {
		t.Fatalf("multi-root remove: %+v", removeRep)
	}
	for _, p := range []string{path, path2} {
		if st, _, err := readAgySurvey(p); err != nil || st != SurveyOptOutNeeded {
			t.Fatalf("%s still opted out after uninstall: %s %v", p, st, err)
		}
	}
}

func TestUninstallPreservesUserSetOptOutAndValidatesRecord(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{\"showFeedbackSurvey\":false}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "agy", AgySettings: path, StateDir: state}
	var setupReport, removeReport Report
	applySurvey(o, &setupReport)
	if len(setupReport.Changed) != 0 {
		t.Fatalf("already-set should not change: %+v", setupReport)
	}
	removeSurvey(o, &removeReport)
	if len(removeReport.Changed) != 0 || removeReport.Note != "" {
		t.Fatalf("uninstall should not remove user-set opt-out: %+v", removeReport)
	}
	if st, _, err := readSurvey(o); err != nil || st != SurveyOptOutSet {
		t.Fatalf("user opt-out was removed: %s %v", st, err)
	}

	// Mismatched family or relative path in ownership record is rejected.
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	recPath := surveyRecordPath(state, "claude")
	if err := os.WriteFile(recPath, []byte(`{"family":"agy","entries":[{"settings_file":"/tmp/x"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSurveyRecord(state, "claude"); err == nil {
		t.Fatal("mismatched family record accepted")
	}
	if err := os.WriteFile(recPath, []byte(`{"family":"claude","entries":[{"settings_file":"relative/settings.json"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSurveyRecord(state, "claude"); err == nil {
		t.Fatal("relative path record accepted")
	}
}

func TestCompleteSurveyOptOut(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	claudeDir := filepath.Join(dir, "claude")
	if err := os.MkdirAll(claudeDir, 0700); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "koinon")
	cli, entries, _ := syntheticCLI(t, "claude")
	if err := os.WriteFile(entries, []byte("koinon "+binary+" mcp\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "claude", Binary: binary, CLI: cli, StateDir: state, ClaudeConfig: claudeDir}
	rep, ran, err := CompleteSurveyOptOut(context.Background(), o)
	if err != nil || !ran || len(rep.Changed) != 1 {
		t.Fatalf("complete: ran=%v err=%v rep=%+v", ran, err, rep)
	}
	if st, _, err := readSurvey(o); err != nil || st != SurveyOptOutSet {
		t.Fatalf("after complete: %s %v", st, err)
	}
	rec, err := loadSurveyRecord(state, "claude")
	if err != nil || len(rec.Entries) != 1 {
		t.Fatalf("record: %+v %v", rec, err)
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

func TestSurveyFindingsNameUnsupportedFamilies(t *testing.T) {
	findings := SurveyFindings(Options{})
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
		if got[family] != SurveyOptOutNeeded && got[family] != SurveyOptOutSet && got[family] != SurveyError {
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
