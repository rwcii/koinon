package setup

import (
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
	state, _, err := readSurvey(o)
	if err != nil || state != "needed" {
		t.Fatalf("before: %s %v", state, err)
	}
	changed, err := writeSurvey(o, true)
	if err != nil || !changed {
		t.Fatalf("write: %v %v", changed, err)
	}
	parsed := map[string]any{}
	if err := json.Unmarshal(mustRead(t, path), &parsed); err != nil {
		t.Fatal(err)
	}
	env := parsed["env"].(map[string]any)
	if env[claudeSurveyEnv] != "1" || env["OTHER"] != "keep" || parsed["permissions"] == nil {
		t.Fatalf("settings: %#v", parsed)
	}
	if changed, err = writeSurvey(o, true); err != nil || changed {
		t.Fatalf("second write: %v %v", changed, err)
	}
	if changed, err = writeSurvey(o, false); err != nil || !changed {
		t.Fatalf("remove: %v %v", changed, err)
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

func TestClaudeSurveyCreatesAndRefuses(t *testing.T) {
	dir := t.TempDir()
	o := Options{Family: "claude", ClaudeConfig: dir}
	if changed, err := writeSurvey(o, true); err != nil || !changed {
		t.Fatalf("create: %v %v", changed, err)
	}
	if state, _, err := readSurvey(o); err != nil || state != "disabled" {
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

func TestAgySurveyOptOut(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{\n  \"showTips\": true,\n  \"showFeedbackSurvey\": true\n}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "agy", AgySettings: path}
	if state, _, err := readSurvey(o); err != nil || state != "needed" {
		t.Fatalf("before: %s %v", state, err)
	}
	if changed, err := writeSurvey(o, true); err != nil || !changed {
		t.Fatalf("write: %v %v", changed, err)
	}
	parsed := map[string]any{}
	if err := json.Unmarshal(mustRead(t, path), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["showFeedbackSurvey"] != false || parsed["showTips"] != true {
		t.Fatalf("settings: %#v", parsed)
	}
	if state, _, err := readSurvey(o); err != nil || state != "disabled" {
		t.Fatalf("after: %s %v", state, err)
	}
	if changed, err := writeSurvey(o, false); err != nil || !changed {
		t.Fatalf("remove: %v %v", changed, err)
	}
	parsed = map[string]any{}
	if err := json.Unmarshal(mustRead(t, path), &parsed); err != nil {
		t.Fatal(err)
	}
	if _, ok := parsed["showFeedbackSurvey"]; ok || parsed["showTips"] != true {
		t.Fatalf("after remove: %#v", parsed)
	}
}

func TestGrokSurveyOptOut(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	original := "[cli]\nauto_update = false\n\n[features]\nshow_tips = true\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "grok", GrokHome: dir}
	if state, _, err := readSurvey(o); err != nil || state != "needed" {
		t.Fatalf("before: %s %v", state, err)
	}
	if changed, err := writeSurvey(o, true); err != nil || !changed {
		t.Fatalf("write: %v %v", changed, err)
	}
	text := string(mustRead(t, path))
	if !strings.Contains(text, "auto_update = false") || !strings.Contains(text, "show_tips = true") || !strings.Contains(text, "feedback = false") {
		t.Fatalf("config:\n%s", text)
	}
	if changed, err := writeSurvey(o, true); err != nil || changed {
		t.Fatalf("second: %v %v", changed, err)
	}
	if changed, err := writeSurvey(o, false); err != nil || !changed {
		t.Fatalf("remove: %v %v", changed, err)
	}
	text = string(mustRead(t, path))
	if strings.Contains(text, "feedback") || !strings.Contains(text, "show_tips = true") || !strings.Contains(text, "[cli]") {
		t.Fatalf("after remove:\n%s", text)
	}
}

func TestSurveyFindingsNameUnsupportedFamilies(t *testing.T) {
	findings := SurveyFindings(Options{})
	got := map[string]string{}
	for _, finding := range findings {
		got[finding.Family] = finding.State
	}
	for _, family := range []string{"codex", "opencode", "deepseek"} {
		if got[family] != "unsupported" {
			t.Fatalf("%s: %q", family, got[family])
		}
	}
	for _, family := range []string{"claude", "agy", "grok"} {
		if got[family] != "needed" && got[family] != "disabled" && got[family] != "error" {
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
