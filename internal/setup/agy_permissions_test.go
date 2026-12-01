package setup

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAgyCheckCommandsUseProjectFacts(t *testing.T) {
	root := t.TempDir()
	if got := agyCheckCommands(root); len(got) != 0 {
		t.Fatalf("rules without facts: %v", got)
	}
	file := filepath.Join(root, ".koinon", "skills", "check.md")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	facts := `# Repository facts — check

## Version
1
## Skill
check
## Sources
- AGENTS.md
## Base branch
origin/develop
## Required checks
go vet ./...
gofmt -l .
go test -race -timeout 30m ./...
go test ./...
git diff --check origin/develop...HEAD
make lint

Run the remaining checks as needed
## Conditional checks
go generate ./...
`
	if err := os.WriteFile(file, []byte(facts), 0600); err != nil {
		t.Fatal(err)
	}
	want := []string{"go vet", "gofmt -l", "go test", "git diff --check origin/develop...HEAD", "make lint"}
	if got := agyCheckCommands(root); !slices.Equal(got, want) {
		t.Fatalf("check commands: got %q, want %q", got, want)
	}
	rules := agyPermissions(want)
	for _, rule := range []string{"command(git worktree add)", "command(git worktree remove)", "command(git worktree prune)",
		"command(git diff)", "command(git apply)", agyPathCheckout, "command(go test)", "command(make lint)"} {
		if !slices.Contains(rules, rule) {
			t.Errorf("missing %q from %q", rule, rules)
		}
	}
	for _, rule := range []string{"command(go)", "command(gofmt)", "command(git)", "command(git checkout)", "command(git diff --check origin/develop...HEAD)"} {
		if slices.Contains(rules, rule) {
			t.Errorf("unexpected %q in %q", rule, rules)
		}
	}
}
