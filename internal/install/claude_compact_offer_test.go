package install

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rwcii/koinon/internal/setup"
)

func TestOfferClaudeCompactWindowAcceptDeclineAndNonInteractive(t *testing.T) {
	// Accept writes autoCompactWindow: 1000000 and prompt states consequence.
	dir := t.TempDir()
	claudeDir := filepath.Join(dir, "claude")
	if err := os.MkdirAll(claudeDir, 0700); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(claudeDir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{"statusLine":{"type":"command","command":"x"}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var asked string
	var tell bytes.Buffer
	o := Options{
		ClaudeConfig: claudeDir,
		Ask: func(q string) (bool, error) {
			asked = q
			return true, nil
		},
		Tell: &tell,
	}
	r := Report{Review: []setup.Inspection{{Family: "claude", CLI: "/usr/local/bin/claude", Configured: true}}}
	if err := offerClaudeCompactWindow(context.Background(), o, []string{"claude"}, &r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asked, "autoCompactWindow") || !strings.Contains(asked, "cost") || !strings.Contains(asked, "latency") {
		t.Fatalf("prompt missing setting or consequence: %q", asked)
	}
	if r.ClaudeCompactWindow == nil || r.ClaudeCompactWindow.State != "added" {
		t.Fatalf("unexpected report: %+v", r.ClaudeCompactWindow)
	}
	data, _ := os.ReadFile(settingsPath)
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil || parsed["autoCompactWindow"] != float64(setup.ClaudeAutoCompactWindow) {
		t.Fatalf("settings not updated: %s", data)
	}

	// Decline leaves file untouched.
	dir2 := t.TempDir()
	o2 := Options{
		ClaudeConfig: dir2,
		Ask:          func(string) (bool, error) { return false, nil },
		Tell:         &bytes.Buffer{},
	}
	r2 := Report{Review: []setup.Inspection{{Family: "claude", CLI: "/usr/local/bin/claude", Configured: true}}}
	if err := offerClaudeCompactWindow(context.Background(), o2, []string{"claude"}, &r2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir2, "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("declined offer created settings.json")
	}

	// Non-interactive (Ask == nil) leaves file untouched.
	dir3 := t.TempDir()
	o3 := Options{ClaudeConfig: dir3}
	r3 := Report{Review: []setup.Inspection{{Family: "claude", CLI: "/usr/local/bin/claude", Configured: true}}}
	if err := offerClaudeCompactWindow(context.Background(), o3, []string{"claude"}, &r3); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir3, "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("non-interactive run created settings.json")
	}
}
