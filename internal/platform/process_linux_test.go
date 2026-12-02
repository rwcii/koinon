package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProcessCommandStripsDeletedSuffix(t *testing.T) {
	for _, tc := range []struct {
		name   string
		target string
		want   string
		claude bool
	}{
		{"claude", "/synthetic/bin/claude (deleted)", "/synthetic/bin/claude", true},
		{"codex", "/synthetic/bin/codex (deleted)", "/synthetic/bin/codex", false},
		{"agy", "/synthetic/bin/agy (deleted)", "/synthetic/bin/agy", false},
		{"opencode", "/synthetic/bin/opencode (deleted)", "/synthetic/bin/opencode", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Symlink(tc.target, filepath.Join(dir, "exe")); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "cmdline"), []byte("other\x00--flag\x00"), 0600); err != nil {
				t.Fatal(err)
			}
			exe, args, err := processCommandFrom(dir)
			if err != nil {
				t.Fatalf("processCommandFrom: %v", err)
			}
			if exe != tc.want {
				t.Fatalf("exe = %q, want %q", exe, tc.want)
			}
			if len(args) != 2 || args[0] != "other" || args[1] != "--flag" {
				t.Fatalf("args = %q, want [other --flag]", args)
			}
			if got := ClaudeCommand(exe, args); got != tc.claude {
				t.Fatalf("ClaudeCommand(%q, %q) = %v, want %v", exe, args, got, tc.claude)
			}
			if !AgentCommand(exe, args) {
				t.Fatalf("AgentCommand(%q, %q) = false, want true", exe, args)
			}
		})
	}
}
