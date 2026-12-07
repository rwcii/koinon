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
		"WebSearch",
		"WebFetch",
		"Bash(koinon guide *)",
		"Bash(koinon whoami)",
		"Bash(koinon --help)",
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
	for _, rule := range res.Missing {
		if strings.HasPrefix(rule, "deny:") {
			t.Fatalf("defaults must not write deny rules: %q", rule)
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

func TestGrokPermissionsMergesPreservingUserRulesCommentsAndOtherTables(t *testing.T) {
	grokHome := t.TempDir()
	cfgPath := filepath.Join(grokHome, "config.toml")
	initial := `[cli]
use_leader = false

[ui.status_line]
type = "command"
command = "my-status"

[permission]
allow = [
  # user rationale for custom-tool
  "Bash(custom-tool *)",
  "Bash(jq *)" # keep inline comment
] # closing allow comment
deny = ["Bash(my-local-deny *)"] # closing deny comment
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
	if slices.Contains(res.Added, "Bash(jq *)") {
		t.Fatalf("already-present Bash(jq *) reported as added")
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, comment := range []string{
		"# user rationale for custom-tool",
		"# keep inline comment",
		"# closing allow comment",
		"# closing deny comment",
	} {
		if !strings.Contains(text, comment) {
			t.Fatalf("comment %q lost after merge:\n%s", comment, text)
		}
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
	for _, want := range []string{"WebSearch", "WebFetch"} {
		if !slices.Contains(allow, want) {
			t.Fatalf("web read-only rule %q missing after merge: %v", want, allow)
		}
	}
	denyRaw := perm["deny"].([]any)
	var deny []string
	for _, v := range denyRaw {
		deny = append(deny, v.(string))
	}
	if len(deny) != 1 || deny[0] != "Bash(my-local-deny *)" {
		t.Fatalf("user deny rules altered: %v", deny)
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
			if !strings.Contains(err.Error(), "not changed") {
				t.Fatalf("unexpected error: %v", err)
			}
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
	for _, forbidden := range []string{
		"Bash(git worktree prune)",
		"Bash(rg *)",
		"Bash(grep *)",
		"Bash(find *)",
	} {
		if slices.Contains(GrokDefaultPermissions, forbidden) {
			t.Fatalf("default Grok permissions must not include %q", forbidden)
		}
	}
}

// The Grok defaults cover the read-only git -C forms and sha256sum, and allow no command that
// writes files or runs code (#961, #930).
func TestGrokDefaultsReadOnlyAdditions(t *testing.T) {
	for _, want := range []string{"Bash(git -C * show*)", "Bash(git -C * rev-parse*)", "Bash(git -C * ls-tree*)",
		"Bash(git -C * merge-base*)", "Bash(git -C * check-ignore*)", "Bash(git -C * ls-files*)", "Bash(sha256sum *)"} {
		if !slices.Contains(GrokDefaultPermissions, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, rule := range GrokDefaultPermissions {
		for _, banned := range []string{"Bash(cp", "Bash(sed", "Bash(python", "Bash(curl", "Bash(rm", "Bash(tee"} {
			if strings.HasPrefix(rule, banned) {
				t.Errorf("default allows %s", rule)
			}
		}
	}
}

func TestGrokMergeEmptyMultilineAndInlineCloseBracket(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
	}{
		{
			name: "empty_multiline_with_comment",
			raw:  "[permission]\nallow = [\n  # \"Bash(old *)\",\n]\n",
		},
		{
			name: "close_bracket_on_last_element_line",
			raw:  "[permission]\nallow = [\n  \"Bash(custom *)\"]\n",
		},
		{
			name: "close_bracket_in_string_on_last_element_line",
			raw:  "[permission]\nallow = [\n  \"Bash(gofmt -l [.])\"]\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			cfg := filepath.Join(home, "config.toml")
			if err := os.WriteFile(cfg, []byte(tc.raw), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := Permissions(Options{Family: "grok", GrokHome: home}, true)
			if err != nil || got.Outcome != "added" {
				t.Fatalf("merge failed: %+v %v", got, err)
			}
			again, err := Permissions(Options{Family: "grok", GrokHome: home}, false)
			if err != nil || again.Outcome != "present" {
				t.Fatalf("re-read failed: %+v %v", again, err)
			}
		})
	}
}
