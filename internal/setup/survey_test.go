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
	if len(second.Changed) != 0 || len(second.Unchanged) != 1 {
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

func TestClaudeSurveyNonStringAndNonFatalErrors(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "settings.json")
	// Numeric value should read as opt_out_needed and be replaced with "1".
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
	// Non-object env records a note rather than aborting setup.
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
	o := Options{Family: "claude", ClaudeConfig: dir}
	if changed, err := writeSurvey(o, true); err != nil || !changed {
		t.Fatalf("create: %v %v", changed, err)
	}
	if state, _, err := readSurvey(o); err != nil || state != SurveyOptOutSet {
		t.Fatalf("created state: %s %v", state, err)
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
	if _, err := writeSurvey(o, true); err == nil {
		t.Fatal("symlink was changed")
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

func TestAgySurveyOptOutAndMissingDirSkip(t *testing.T) {
	// Missing Antigravity config directory: applySurvey skips without creating the directory.
	missingDir := filepath.Join(t.TempDir(), "absent-antigravity-cli")
	missingPath := filepath.Join(missingDir, "settings.json")
	var skipReport Report
	applySurvey(Options{Family: "agy", AgySettings: missingPath, StateDir: t.TempDir()}, &skipReport)
	if _, err := os.Stat(missingDir); !os.IsNotExist(err) {
		t.Fatalf("applySurvey created absent agy directory: %v", err)
	}
	if len(skipReport.Changed) != 0 || len(skipReport.Unchanged) != 1 {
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
	if _, ok := parsed["showFeedbackSurvey"]; ok || parsed["showTips"] != true {
		t.Fatalf("after remove: %#v", parsed)
	}
}

func TestUninstallPreservesUserSetOptOutAndIgnoresUnusedSymlink(t *testing.T) {
	// User already set the opt-out before setup; uninstall must leave it intact.
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{\"showFeedbackSurvey\":false}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "agy", AgySettings: path, StateDir: state}
	var setupReport Report
	applySurvey(o, &setupReport)
	if len(setupReport.Changed) != 0 {
		t.Fatalf("already-off should not change: %+v", setupReport)
	}
	var removeReport Report
	removeSurvey(o, &removeReport)
	if len(removeReport.Changed) != 0 || removeReport.Note != "" {
		t.Fatalf("uninstall should not remove user-set opt-out: %+v", removeReport)
	}
	if st, _, err := readSurvey(o); err != nil || st != SurveyOptOutSet {
		t.Fatalf("user opt-out was removed: %s %v", st, err)
	}

	// Unused family with a symlinked config must not fail or abort uninstall.
	grokDir := t.TempDir()
	realTOML := filepath.Join(grokDir, "real.toml")
	if err := os.WriteFile(realTOML, []byte("[cli]\nauto_update = false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realTOML, filepath.Join(grokDir, "config.toml")); err != nil {
		t.Fatal(err)
	}
	var grokRemove Report
	removeSurvey(Options{Family: "grok", GrokHome: grokDir, StateDir: state}, &grokRemove)
	if len(grokRemove.Changed) != 0 || grokRemove.Note != "" {
		t.Fatalf("unused symlinked grok config should be skipped cleanly: %+v", grokRemove)
	}
}

func TestGrokSurveyOptOutAndTOMLEdgeCases(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "config.toml")
	original := "[cli]\nauto_update = false\n\n[features] # my flags\nshow_tips = true\n\n[permission] # my rules\ndeny = [\"rm -rf /\"]\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "grok", GrokHome: dir, StateDir: state}
	if st, _, err := readSurvey(o); err != nil || st != SurveyOptOutNeeded {
		t.Fatalf("before: %s %v", st, err)
	}
	var report Report
	applySurvey(o, &report)
	if len(report.Changed) != 1 || report.Note != "" {
		t.Fatalf("apply: %+v", report)
	}
	raw := mustRead(t, path)
	parsed, err := decodeTOML(raw)
	if err != nil {
		t.Fatalf("edited TOML invalid: %v\n%s", err, raw)
	}
	features := parsed["features"].(map[string]any)
	if features["feedback"] != false || features["show_tips"] != true {
		t.Fatalf("features: %#v", features)
	}
	perm := parsed["permission"].(map[string]any)
	if _, leaked := perm["feedback"]; leaked {
		t.Fatalf("feedback leaked into permission table: %#v", perm)
	}

	// Uninstall preserves unrelated comments before the next table.
	commentDir := t.TempDir()
	commentState := filepath.Join(t.TempDir(), "state")
	commentPath := filepath.Join(commentDir, "config.toml")
	if err := os.WriteFile(commentPath, []byte("[features]\nfeedback = true # keep note\n\n# my model choices\n[models]\ndefault = \"grok\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	co := Options{Family: "grok", GrokHome: commentDir, StateDir: commentState}
	var cApply Report
	applySurvey(co, &cApply)
	if len(cApply.Changed) != 1 || cApply.Note != "" {
		t.Fatalf("comment apply: %+v", cApply)
	}
	if !strings.Contains(string(mustRead(t, commentPath)), "feedback = false # keep note") {
		t.Fatalf("inline comment lost:\n%s", mustRead(t, commentPath))
	}
	var cRemove Report
	removeSurvey(co, &cRemove)
	afterRemove := string(mustRead(t, commentPath))
	if !strings.Contains(afterRemove, "# my model choices") || strings.Contains(afterRemove, "feedback =") {
		t.Fatalf("comment dropped or feedback left:\n%s", afterRemove)
	}

	// Quoted header ["features"] is recognized by tomlLines and edited cleanly.
	quotedDir := t.TempDir()
	quotedPath := filepath.Join(quotedDir, "config.toml")
	if err := os.WriteFile(quotedPath, []byte("[\"features\"]\nshow_tips = true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if changed, err := writeGrokSurvey(quotedPath, true); err != nil || !changed {
		t.Fatalf("quoted header: %v %v", changed, err)
	}
	if parsed, err := decodeTOML(mustRead(t, quotedPath)); err != nil {
		t.Fatalf("quoted header TOML invalid: %v", err)
	} else if f := parsed["features"].(map[string]any); f["feedback"] != false || f["show_tips"] != true {
		t.Fatalf("quoted header features: %#v", f)
	}

	// Unusual shapes (inline table, dotted root key, subtable-only) are refused unchanged on
	// both read and write so install --plan reports survey_notes instead of a non-converging step.
	for name, body := range map[string]string{
		"inline":   `features = { show_tips = true }` + "\n",
		"dotted":   "features.show_tips = true\n",
		"subtable": "[features.sub]\nflag = true\n",
	} {
		t.Run(name, func(t *testing.T) {
			d := t.TempDir()
			p := filepath.Join(d, "config.toml")
			if err := os.WriteFile(p, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := readGrokSurvey(p); err == nil {
				t.Fatalf("%s: expected settings_unusual on read, got nil", name)
			}
			_, err := writeGrokSurvey(p, true)
			if err == nil {
				t.Fatalf("%s: expected settings_unusual refusal, got nil; file:\n%s", name, mustRead(t, p))
			}
			if string(mustRead(t, p)) != body {
				t.Fatalf("%s: file modified on refusal", name)
			}
		})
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

func TestUninstallRemovesRecordedNonDefaultPath(t *testing.T) {
	customDir := t.TempDir()
	otherDir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	customPath := filepath.Join(customDir, "settings.json")
	if err := os.WriteFile(customPath, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var applyRep Report
	applySurvey(Options{Family: "claude", ClaudeConfig: customDir, StateDir: state}, &applyRep)
	if len(applyRep.Changed) != 1 {
		t.Fatalf("apply: %+v", applyRep)
	}
	// Uninstall passes a different (e.g. default) config dir, but removes from the recorded path.
	var removeRep Report
	removeSurvey(Options{Family: "claude", ClaudeConfig: otherDir, StateDir: state}, &removeRep)
	if len(removeRep.Changed) != 1 || !strings.Contains(removeRep.Changed[0], customPath) {
		t.Fatalf("remove: %+v", removeRep)
	}
	if st, _, err := readClaudeSurvey(customPath); err != nil || st != SurveyOptOutNeeded {
		t.Fatalf("after remove: %s %v", st, err)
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
	// Ownership record was saved and opt-out is now set.
	if st, _, err := readSurvey(o); err != nil || st != SurveyOptOutSet {
		t.Fatalf("after complete: %s %v", st, err)
	}
	rec, err := loadSurveyRecord(state, "claude")
	if err != nil || !rec.Owned {
		t.Fatalf("record: %+v %v", rec, err)
	}
	// Running again is a no-op.
	if _, ran, err := CompleteSurveyOptOut(context.Background(), o); err != nil || ran {
		t.Fatalf("second complete: ran=%v err=%v", ran, err)
	}
	// Unconfigured CLI does nothing.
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
	for _, family := range []string{"codex", "opencode", "deepseek"} {
		if got[family] != SurveyNoOptOut {
			t.Fatalf("%s: %q", family, got[family])
		}
	}
	for _, family := range []string{"claude", "agy", "grok"} {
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
