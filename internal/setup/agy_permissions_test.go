package setup

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestAgyCheckFactsSelectOnlyKnownChecks(t *testing.T) {
	root := t.TempDir()
	if got := agyCheckFacts(root); len(got.required) != 0 || got.Note != "" {
		t.Fatalf("rules without facts: %+v", got)
	}
	file := filepath.Join(root, ".koinon", "skills", "check.md")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	const header = "## Version\n1\n## Skill\ncheck\n## Sources\n- AGENTS.md\n## Base branch\norigin/develop\n## Required checks\n"
	const checks = "make\ngo vet ./...\nConfirm visible changes have a changelog entry\nbash -c true\npython3 -c true\n./check.sh\n\ngo test -exec helper ./...\ngo test -race -timeout 30m ./...\n- gofmt -l .\ngo test ./...\n"
	const trailing = "## Conditional checks\ngo generate ./...\n"
	for name, body := range map[string]string{"plain": checks, "fenced": "```sh\n" + checks + "```\n"} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(file, []byte(header+body+trailing), 0600); err != nil {
				t.Fatal(err)
			}
			got := agyCheckFacts(root)
			want := []agyCommandGrant{agyProjectGrants[1], agyProjectGrants[0], agyProjectGrants[2]}
			if got.Source != file || got.Note != "" || !slices.Equal(got.required, want) {
				t.Fatalf("project checks: got %+v, want %v", got, want)
			}
		})
	}
	if err := os.WriteFile(file, []byte(header+"go test -exec helper ./...\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := agyCheckFacts(root); len(got.required) != 0 || got.Note == "" {
		t.Fatalf("unsupported flags selected a grant: %+v", got)
	}
	if err := os.WriteFile(file, []byte("bad facts"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := agyCheckFacts(root); len(got.required) != 0 || !strings.Contains(got.Note, "invalid") {
		t.Fatalf("invalid fact report: %+v", got)
	}
}

func TestAgyRulesMatchWholeSafeCommandShapes(t *testing.T) {
	rules := agyPermissions(AgyCheckFacts{required: agyProjectGrants})
	var patterns []*regexp.Regexp
	for _, rule := range rules {
		raw, ok := strings.CutPrefix(rule, "command(regex:")
		if !ok {
			continue
		}
		patterns = append(patterns, regexp.MustCompile(strings.TrimSuffix(raw, ")")))
	}
	for _, table := range []struct {
		allowed  bool
		commands []string
	}{
		{true, []string{"git worktree add --detach /tmp/review HEAD", "git worktree remove /tmp/review", "git worktree prune",
			"git diff", "git diff --check base...HEAD", "git diff HEAD^ HEAD -- a.txt", "git apply", "git apply change.patch",
			"git checkout HEAD -- a.txt", "go test -race -timeout 30m ./...", "go test -count=1 ./...", "go vet ./...", "gofmt -l ."}},
		{false, []string{"git worktree add --force --detach /tmp/review HEAD", "git worktree remove /tmp/review --force",
			"git worktree prune --expire now", "git diff --output=fixture", "git diff --check --no-index",
			"git apply --unsafe-paths", "git apply --directory=fixture change.patch", "git apply change.patch --stat",
			"git checkout other", "git checkout HEAD -- a.txt --force", "go test -exec helper ./...", "go vet -vettool=helper ./...",
			"gofmt -l . -w", "go run ./...", "python3 -c true"}},
	} {
		for _, command := range table.commands {
			if match := slices.ContainsFunc(patterns, func(p *regexp.Regexp) bool { return p.MatchString(command) }); match != table.allowed {
				t.Errorf("%q matched %v, want %v", command, match, table.allowed)
			}
		}
	}
}

func TestReadAgyCheckFactsReportsGitFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	if got := ReadAgyCheckFacts(context.Background()); len(got.required) != 0 || !strings.Contains(got.Note, "Git could not identify") {
		t.Fatalf("outside worktree: %+v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := ReadAgyCheckFacts(ctx); len(got.required) != 0 || !strings.Contains(got.Note, "did not finish") {
		t.Fatalf("canceled lookup: %+v", got)
	}
}
