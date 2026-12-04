package setup

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestGrokPermissionsAbsentCreatesAndMerges(t *testing.T) {
	grokHome := filepath.Join(t.TempDir(), "grok")
	checks := AgyCheckFacts{Source: ".koinon/skills/check.md", commands: []string{"gofmt -l .", "go test ./..."}}
	opts := Options{Family: "grok", GrokHome: grokHome, AgyChecks: checks}

	// Report missing without writing.
	res, err := Permissions(opts, false)
	if err != nil {
		t.Fatalf("Permissions(false): %v", err)
	}
	if res.Outcome != "missing" {
		t.Fatalf("outcome = %q, want missing", res.Outcome)
	}
	if res.SettingsFile != filepath.Join(grokHome, "config.toml") {
		t.Fatalf("settings_file = %q", res.SettingsFile)
	}
	for _, want := range []string{
		"MCPTool(koinon__*)",
		"Bash(find *)",
		"Bash(head *)",
		"Bash(echo *)",
		"Bash(git -C * status*)",
		"Bash(git -C * worktree list*)",
		"Bash(git -C * log*)",
		"Bash(git -C * diff*)",
		"Bash(gofmt -l [.])",
		"Bash(go test ./..[.])",
	} {
		if !slices.Contains(res.Missing, want) {
			t.Fatalf("missing lacks %q", want)
		}
	}
	if _, err := os.Stat(res.SettingsFile); !os.IsNotExist(err) {
		t.Fatalf("Permissions(false) wrote file")
	}

	// Add rules.
	added, err := Permissions(opts, true)
	if err != nil {
		t.Fatalf("Permissions(true): %v", err)
	}
	if added.Outcome != "added" || len(added.Added) != len(res.Missing) {
		t.Fatalf("added = %+v", added)
	}

	// Second check is present.
	present, err := Permissions(opts, false)
	if err != nil {
		t.Fatalf("Permissions(false) after add: %v", err)
	}
	if present.Outcome != "present" || len(present.Missing) != 0 {
		t.Fatalf("after add: %+v", present)
	}
}

func TestGrokPermissionsMergesPreservingUserRulesAndOtherTables(t *testing.T) {
	grokHome := t.TempDir()
	cfgPath := filepath.Join(grokHome, "config.toml")
	initial := `[cli]
use_leader = false

[ui.status_line]
type = "command"
command = "my-status"

[permission]
allow = [
  "Bash(custom-tool *)",
  "Bash(rg *)",
]
deny = ["Bash(my-local-deny *)"]
`
	if err := os.WriteFile(cfgPath, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}

	opts := Options{Family: "grok", GrokHome: grokHome}
	res, err := Permissions(opts, true)
	if err != nil {
		t.Fatalf("Permissions(true): %v", err)
	}
	if res.Outcome != "added" {
		t.Fatalf("outcome = %q, want added", res.Outcome)
	}
	if slices.Contains(res.Added, "Bash(rg *)") {
		t.Fatalf("already-present Bash(rg *) reported as added")
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeTOML(raw)
	if err != nil {
		t.Fatalf("result invalid TOML: %v\n%s", err, raw)
	}
	perm := got["permission"].(map[string]any)
	allowRaw := perm["allow"].([]any)
	var allow []string
	for _, v := range allowRaw {
		allow = append(allow, v.(string))
	}
	if !slices.Contains(allow, "Bash(custom-tool *)") {
		t.Fatalf("user allow rule lost: %v", allow)
	}
	if !slices.Contains(allow, "Bash(git -C * status*)") {
		t.Fatalf("koinon rule missing: %v", allow)
	}
	denyRaw := perm["deny"].([]any)
	if len(denyRaw) != 1 || denyRaw[0] != "Bash(my-local-deny *)" {
		t.Fatalf("user deny rule altered: %v", denyRaw)
	}
	if got["cli"].(map[string]any)["use_leader"] != false {
		t.Fatalf("[cli] altered: %v", got["cli"])
	}
	if got["ui"].(map[string]any)["status_line"].(map[string]any)["command"] != "my-status" {
		t.Fatalf("[ui.status_line] altered: %v", got["ui"])
	}
}

func TestGrokPermissionsRefusesInvalidAndUnusualTOML(t *testing.T) {
	cases := []struct {
		name string
		body string
		code string
	}{
		{"invalid_toml", "[permission\nallow = [", "settings_invalid"},
		{"non_array_allow", "[permission]\nallow = \"Bash(rg *)\"\n", "settings_invalid"},
		{"inline_permission", "permission = { allow = [\"Bash(rg *)\"] }\n", "settings_unusual"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			grokHome := t.TempDir()
			cfgPath := filepath.Join(grokHome, "config.toml")
			if err := os.WriteFile(cfgPath, []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := Permissions(Options{Family: "grok", GrokHome: grokHome}, true)
			if err == nil {
				t.Fatalf("expected error %s, got nil", tc.code)
			}
			var se SettingsError
			if !strings.Contains(err.Error(), "not changed") {
				t.Fatalf("unexpected error: %v", err)
			}
			_ = se
			after, _ := os.ReadFile(cfgPath)
			if string(after) != tc.body {
				t.Fatalf("file was modified on refused edit")
			}
		})
	}
}

func TestGrokDefaultPermissionsHaveNoLanguageProhibitions(t *testing.T) {
	for _, rule := range GrokDefaultPermissions {
		lower := strings.ToLower(rule)
		if strings.Contains(lower, "python") {
			t.Fatalf("default Grok permissions must not contain language rules: %q", rule)
		}
	}
}
