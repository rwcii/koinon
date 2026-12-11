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
	if !strings.Contains(badReport.Note, "could not be confirmed") {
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
	// Mode 0644 and symlinked records are refused by OpenPrivate.
	if err := os.WriteFile(recPath, []byte(`{"family":"claude","entries":[{"settings_file":"/tmp/x"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(recPath, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSurveyRecord(state, "claude"); err == nil {
		t.Fatal("0644 record accepted")
	}
	if err := os.Remove(recPath); err != nil {
		t.Fatal(err)
	}
	realRec := filepath.Join(state, "real-rec.json")
	if err := os.WriteFile(realRec, []byte(`{"family":"claude","entries":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realRec, recPath); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSurveyRecord(state, "claude"); err == nil {
		t.Fatal("symlinked record accepted")
	}
}

func TestSurveyPostRenameSyncFailureKeepsOwnershipAndRestores(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("mode 0300 directory permissions are bypassed by root")
	}
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{\"showFeedbackSurvey\":true}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0300); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	o := Options{Family: "agy", AgySettings: path, StateDir: state}
	var failRep Report
	applySurvey(o, &failRep)
	if !strings.Contains(failRep.Note, "could not be confirmed") {
		t.Fatalf("expected sync failure note, got %+v", failRep)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var rem Report
	removeSurvey(o, &rem)
	if len(rem.Changed) != 1 || rem.Note != "" {
		t.Fatalf("uninstall after post-rename sync failure: %+v", rem)
	}
	parsed := map[string]any{}
	if err := json.Unmarshal(mustRead(t, path), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["showFeedbackSurvey"] != true {
		t.Fatalf("original not restored after post-rename sync failure: %#v", parsed)
	}
}

func TestSurveyRecordSizeLimitAndDuplicateKeyLastValue(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{\"showFeedbackSurvey\":false,\"showFeedbackSurvey\":true}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "agy", AgySettings: path, StateDir: state}
	if st, _, err := readSurvey(o); err != nil || st != SurveyOptOutNeeded {
		t.Fatalf("duplicate key read = %s %v, want opt_out_needed", st, err)
	}
	var rep Report
	applySurvey(o, &rep)
	if len(rep.Changed) != 1 || rep.Note != "" {
		t.Fatalf("duplicate key apply: %+v", rep)
	}
	parsed := map[string]any{}
	if err := json.Unmarshal(mustRead(t, path), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["showFeedbackSurvey"] != false {
		t.Fatalf("duplicate key decoded value = %#v, want false", parsed["showFeedbackSurvey"])
	}

	bigState := filepath.Join(t.TempDir(), "state")
	bigVal := json.RawMessage(`"` + strings.Repeat("a", settingsMax-100) + `"`)
	rec := surveyRecord{Family: "agy"}
	for i := 0; i < 5; i++ {
		rec.Entries = append(rec.Entries, surveyEntry{
			SettingsFile: filepath.Join(dir, "s"+string(rune('0'+i))+".json"),
			HadKey:       true,
			Original:     bigVal,
		})
	}
	if err := saveSurveyRecord(bigState, "agy", rec); err == nil {
		t.Fatal("oversized ownership record was saved")
	}
}

func TestSurveyPreRenameConflictRollsBackOwnership(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{\"showFeedbackSurvey\":true}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	plan, err := planAgySurveyWrite(path)
	if err != nil || !plan.changed {
		t.Fatalf("plan: changed=%v err=%v", plan.changed, err)
	}
	if err := os.WriteFile(path, []byte("{\"showFeedbackSurvey\":false}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if changed, err := commitSurveyPlan(state, "agy", plan); err == nil || changed {
		t.Fatalf("expected pre-rename conflict, got changed=%v err=%v", changed, err)
	}
	var rem Report
	removeSurvey(Options{Family: "agy", AgySettings: path, StateDir: state}, &rem)
	if len(rem.Changed) != 0 || rem.Note != "" {
		t.Fatalf("uninstall should not touch user-set opt-out after pre-rename conflict: %+v", rem)
	}
	parsed := map[string]any{}
	if err := json.Unmarshal(mustRead(t, path), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["showFeedbackSurvey"] != false {
		t.Fatalf("user opt-out was reverted: %#v", parsed)
	}
}

func TestSurveyReapplyUpdatesOriginalAndNormalizesRelativePath(t *testing.T) {
	// Re-applying after user sets showFeedbackSurvey: true restores true on uninstall.
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "agy", AgySettings: path, StateDir: state}
	var rep Report
	applySurvey(o, &rep)
	if err := os.WriteFile(path, []byte("{\"showFeedbackSurvey\":true}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	applySurvey(o, &rep)
	var rem Report
	removeSurvey(o, &rem)
	parsed := map[string]any{}
	if err := json.Unmarshal(mustRead(t, path), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["showFeedbackSurvey"] != true {
		t.Fatalf("updated original not restored: %#v", parsed)
	}

	// Relative path passed to applySurveyPath is normalized to absolute before saving.
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	relParent := t.TempDir()
	if err := os.Chdir(relParent); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	if err := os.MkdirAll("rel-cfg", 0700); err != nil {
		t.Fatal(err)
	}
	relState := filepath.Join(t.TempDir(), "state")
	changed, err := applySurveyPath(relState, "claude", filepath.Join("rel-cfg", "settings.json"))
	if err != nil || !changed {
		t.Fatalf("relative apply: changed=%v err=%v", changed, err)
	}
	rec, err := loadSurveyRecord(relState, "claude")
	if err != nil || len(rec.Entries) != 1 || !filepath.IsAbs(rec.Entries[0].SettingsFile) {
		t.Fatalf("relative record not normalized: %+v %v", rec, err)
	}
}

func TestInspectSurveyAndGrokStatusLine(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	binary := filepath.Join(dir, "koinon")

	// Configured Grok still inspects its status line and leaves Survey empty.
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

	// Configured Claude inspects Survey and reports SurveyError on non-object env.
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

	// Configured agy with absent antigravity-cli directory skips Survey.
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
