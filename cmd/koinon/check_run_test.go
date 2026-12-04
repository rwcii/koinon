package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rwcii/koinon/internal/setup"
)

func TestExactProjectCheckArgs(t *testing.T) {
	allowed := [][]string{
		{"go", "test", "./..."},
		{"go", "test", "-race", "-timeout", "30m", "./..."},
		{"go", "test", "-race", "-timeout", "1h30m", "./..."},
		{"go", "vet", "./..."},
		{"gofmt", "-l", "."},
	}
	for _, args := range allowed {
		got, ok := setup.ExactProjectCheckArgs(args)
		if !ok || got != strings.Join(args, " ") {
			t.Errorf("ExactProjectCheckArgs(%q) = (%q, %v), want ok", args, got, ok)
		}
	}
	refused := [][]string{
		nil,
		{"go", "test", "./...", "-exec", "/bin/true"},
		{"go", "test", "-exec", "/bin/true", "./..."},
		{"go", "test", "./...", "-toolexec", "/bin/true"},
		{"go", "test", "-race", "-timeout", "30m", "./...", "-c", "-o", "/tmp/x"},
		{"go", "test", "-race", "-timeout", "0s", "./..."},
		{"go", "test", "-race", "-timeout", "-5s", "./..."},
		{"go", "test", "-race", "-timeout", "notaduration", "./..."},
		{"go", "test", "-race", "-timeout", "30m", "./cmd/..."},
		{"go", "vet", "./...", "-vettool=/bin/true"},
		{"go", "vet", "-vettool=/bin/true", "./..."},
		{"gofmt", "-l", ".", "-w"},
		{"gofmt", "-l", ".", "extra.go"},
		{"gofmt", "-w", "."},
		{"go", "test", "./... -exec /bin/true"},
	}
	for _, args := range refused {
		if got, ok := setup.ExactProjectCheckArgs(args); ok {
			t.Errorf("ExactProjectCheckArgs(%q) unexpectedly accepted %q", args, got)
		}
	}
}

func TestCheckRunCommand(t *testing.T) {
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main", repo}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	factsDir := filepath.Join(repo, ".koinon", "skills")
	if err := os.MkdirAll(factsDir, 0700); err != nil {
		t.Fatal(err)
	}
	const facts = "# Repository facts — check\n\n## Version\n1\n## Skill\ncheck\n## Sources\n- AGENTS.md\n## Base branch\norigin/develop\n## Required checks\n- `go vet ./...`\n- `gofmt -l .`\n"
	if err := os.WriteFile(filepath.Join(factsDir, "check.md"), []byte(facts), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# Test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module example.com/checkrun\n\ngo 1.24\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}

	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	// Configured exact checks succeed.
	var out bytes.Buffer
	if err := checkRunCommand(context.Background(), []string{"gofmt", "-l", "."}, &out); err != nil {
		t.Fatalf("gofmt -l .: %v", err)
	}
	if err := checkRunCommand(context.Background(), []string{"go", "vet", "./..."}, &out); err != nil {
		t.Fatalf("go vet ./...: %v", err)
	}

	// Trailing flags are refused before executing go/gofmt.
	for _, bad := range [][]string{
		{"go", "vet", "./...", "-vettool=/bin/true"},
		{"go", "test", "./...", "-exec", "/bin/true"},
		{"gofmt", "-l", ".", "-w"},
		{"gofmt", "-l", ".", "extra.go"},
	} {
		err := checkRunCommand(context.Background(), bad, &out)
		if err == nil || !strings.Contains(err.Error(), "invalid_request") && !strings.Contains(err.Error(), "exact project check") {
			t.Fatalf("expected invalid_request for %v, got %v", bad, err)
		}
	}

	// Valid exact form not listed in .koinon/skills/check.md is refused as check_not_configured.
	err = checkRunCommand(context.Background(), []string{"go", "test", "./..."}, &out)
	if err == nil || !strings.Contains(err.Error(), "not listed") {
		t.Fatalf("expected check_not_configured for unlisted go test, got %v", err)
	}
}
