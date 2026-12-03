package platform

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestProcessCommandStripsDeletedSuffix(t *testing.T) {
	// Real file standing in for the live unlinked inode returned by stat("/proc/<pid>/exe").
	liveFile := filepath.Join(t.TempDir(), "live-binary")
	if err := os.WriteFile(liveFile, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	liveInfo, err := os.Stat(liveFile)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		target string
		want   string
		claude bool
		grok   bool
		agent  bool
	}{
		{"claude", "/synthetic/bin/claude (deleted)", "/synthetic/bin/claude", true, false, true},
		{"codex", "/synthetic/bin/codex (deleted)", "/synthetic/bin/codex", false, false, true},
		{"agy", "/synthetic/bin/agy (deleted)", "/synthetic/bin/agy", false, false, true},
		{"opencode", "/synthetic/bin/opencode (deleted)", "/synthetic/bin/opencode", false, false, true},
		{"grok", "/synthetic/bin/grok-linux-x86_64 (deleted)", "/synthetic/bin/grok-linux-x86_64", false, true, true},
		{"grok versioned", "/synthetic/bin/grok-1.0.100-linux-x86_64 (deleted)", "/synthetic/bin/grok-1.0.100-linux-x86_64", false, true, true},
		{"koinon", "/synthetic/bin/koinon (deleted)", "/synthetic/bin/koinon", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			exeLink := filepath.Join(dir, "exe")
			if err := os.Symlink(tc.target, exeLink); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "cmdline"), []byte("other\x00--flag\x00"), 0600); err != nil {
				t.Fatal(err)
			}
			stat := func(path string) (os.FileInfo, error) {
				if path == exeLink {
					return liveInfo, nil
				}
				return os.Stat(path)
			}
			exe, args, err := processCommandFrom(dir, stat)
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
			if got := GrokExecutable(exe); got != tc.grok {
				t.Fatalf("GrokExecutable(%q) = %v, want %v", exe, got, tc.grok)
			}
			if got := AgentCommand(exe, args); got != tc.agent {
				t.Fatalf("AgentCommand(%q, %q) = %v, want %v", exe, args, got, tc.agent)
			}
		})
	}
}

func TestProcessCommandPreservesLiteralDeletedFilename(t *testing.T) {
	dir := t.TempDir()
	literal := filepath.Join(dir, "claude (deleted)")
	if err := os.WriteFile(literal, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	procDir := filepath.Join(dir, "proc")
	if err := os.Mkdir(procDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(literal, filepath.Join(procDir, "exe")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procDir, "cmdline"), []byte("other\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	exe, args, err := processCommandFrom(procDir, os.Stat)
	if err != nil {
		t.Fatalf("processCommandFrom: %v", err)
	}
	if exe != literal {
		t.Fatalf("exe = %q, want literal %q", exe, literal)
	}
	if ClaudeCommand(exe, args) || AgentCommand(exe, args) {
		t.Fatalf("literal filename %q should not be recognized as claude/agent", exe)
	}
}

func TestProcessCommandUnlinkedMaskedByUnrelatedSuffixedFile(t *testing.T) {
	dir := t.TempDir()
	// Live unlinked binary has a distinct inode from the unrelated file sitting at the suffixed path.
	liveFile := filepath.Join(dir, "live-unlinked-koinon")
	if err := os.WriteFile(liveFile, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	liveInfo, err := os.Stat(liveFile)
	if err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(dir, "koinon (deleted)")
	if err := os.WriteFile(unrelated, []byte("unrelated\n"), 0600); err != nil {
		t.Fatal(err)
	}
	procDir := filepath.Join(dir, "proc")
	if err := os.Mkdir(procDir, 0700); err != nil {
		t.Fatal(err)
	}
	exeLink := filepath.Join(procDir, "exe")
	if err := os.Symlink(unrelated, exeLink); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procDir, "cmdline"), []byte("koinon\x00mcp\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	stat := func(path string) (os.FileInfo, error) {
		if path == exeLink {
			return liveInfo, nil
		}
		return os.Stat(path)
	}
	exe, _, err := processCommandFrom(procDir, stat)
	if err != nil {
		t.Fatalf("processCommandFrom: %v", err)
	}
	want := filepath.Join(dir, "koinon")
	if exe != want {
		t.Fatalf("exe = %q, want %q (unrelated suffixed file must not mask unlink)", exe, want)
	}
}

func TestProcessCommandLookupErrorStaysUnproven(t *testing.T) {
	dir := t.TempDir()
	liveFile := filepath.Join(dir, "live-claude")
	if err := os.WriteFile(liveFile, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	liveInfo, err := os.Stat(liveFile)
	if err != nil {
		t.Fatal(err)
	}
	procDir := filepath.Join(dir, "proc")
	if err := os.Mkdir(procDir, 0700); err != nil {
		t.Fatal(err)
	}
	exeLink := filepath.Join(procDir, "exe")
	target := filepath.Join(dir, "claude (deleted)")
	if err := os.Symlink(target, exeLink); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procDir, "cmdline"), []byte("other\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	stat := func(path string) (os.FileInfo, error) {
		if path == exeLink {
			return liveInfo, nil
		}
		return nil, os.ErrPermission
	}
	if exe, _, err := processCommandFrom(procDir, stat); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("processCommandFrom with permission error: exe=%q err=%v, want permission error", exe, err)
	}
}
