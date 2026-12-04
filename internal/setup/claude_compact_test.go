package setup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeCompactWindowInspectAndSet(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	// Absent file -> state absent.
	if got := InspectClaudeCompactWindow(dir); got.State != "absent" || got.Path != path {
		t.Fatalf("missing file: %+v", got)
	}

	// Preserves existing keys when adding autoCompactWindow: 1000000.
	initial := "{\n  \"statusLine\": {\"type\": \"command\", \"command\": \"/usr/local/bin/status\"},\n  \"permissions\": {\"allow\": [\"Bash(go test)\"]}\n}\n"
	if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	res, err := SetClaudeCompactWindow(dir, ClaudeAutoCompactWindow)
	if err != nil || res.State != "added" || res.Current == nil || *res.Current != ClaudeAutoCompactWindow {
		t.Fatalf("set: %+v %v", res, err)
	}
	data, _ := os.ReadFile(path)
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, data)
	}
	if parsed["autoCompactWindow"] != float64(ClaudeAutoCompactWindow) || parsed["statusLine"] == nil || parsed["permissions"] == nil {
		t.Fatalf("settings lost keys: %s", data)
	}

	// Second call is a no-op ("present").
	if res2, err := SetClaudeCompactWindow(dir, ClaudeAutoCompactWindow); err != nil || res2.State != "present" {
		t.Fatalf("repeat: %+v %v", res2, err)
	}

	// Different existing value is left untouched (#449 rule).
	custom := "{\n  \"autoCompactWindow\": 600000\n}\n"
	if err := os.WriteFile(path, []byte(custom), 0600); err != nil {
		t.Fatal(err)
	}
	if got := InspectClaudeCompactWindow(dir); got.State != "different" || got.Current == nil || *got.Current != 600000 {
		t.Fatalf("inspect different: %+v", got)
	}
	if res3, err := SetClaudeCompactWindow(dir, ClaudeAutoCompactWindow); err != nil || res3.State != "different" {
		t.Fatalf("set different: %+v %v", res3, err)
	}
	if after, _ := os.ReadFile(path); string(after) != custom {
		t.Fatalf("different value modified: %s", after)
	}

	// Invalid JSON is refused without modifying the file.
	broken := "{not-json"
	if err := os.WriteFile(path, []byte(broken), 0600); err != nil {
		t.Fatal(err)
	}
	if res4, err := SetClaudeCompactWindow(dir, ClaudeAutoCompactWindow); err == nil || res4.State != "error" {
		t.Fatalf("broken json accepted: %+v %v", res4, err)
	}
	if after, _ := os.ReadFile(path); string(after) != broken || !strings.Contains(InspectClaudeCompactWindow(dir).State, "error") {
		t.Fatalf("broken file changed: %s", after)
	}
}

func TestSetClaudeCompactWindowLeavesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "real-settings.json")
	body := "{\n  \"permissions\": {\"deny\": [\"Bash(rm)\"]}\n}\n"
	if err := os.WriteFile(target, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "settings.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	res, err := SetClaudeCompactWindow(dir, ClaudeAutoCompactWindow)
	if err == nil || res.State != "error" {
		t.Fatalf("symlink accepted: %+v %v", res, err)
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("settings.json symlink was replaced by a regular file")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != body {
		t.Fatalf("symlink target changed: %s", got)
	}
}

func TestClaudeStatusExtractsCLIVersion(t *testing.T) {
	payload := `{"session_id":"claude-ver-1","version":"2.1.336","model":{"id":"claude-fable-5-2","display_name":"Fable"},"context_window":{"context_window_size":1000000,"total_input_tokens":348135,"used_percentage":85,"current_usage":{"input_tokens":100000,"cache_creation_input_tokens":100000,"cache_read_input_tokens":148135}}}`
	o, display, ok := claudeStatus([]byte(payload), 1_700_000_000_000)
	if !ok || display != "Fable" || o.Context == nil || o.Context.CLIVersion != "2.1.336" {
		t.Fatalf("unexpected claudeStatus: ok=%v display=%q obs=%+v", ok, display, o)
	}
}
