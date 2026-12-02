package setup

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/rwcii/koinon/internal/core"
)

// The approved project selectors are exact checks (#846, PDR 003 Decision 4).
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
	const checks = "make\n* go vet ./...\nConfirm visible changes have a changelog entry\nbash -c true\npython3 -c true\n./check.sh\n\ngo test -exec helper ./...\n`go test -race -timeout 30m ./...`\n- `gofmt -l .`\ngo test ./...\n"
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
	if got := agyCheckFacts(root); len(got.required) != 0 || got.Note != "" {
		t.Fatalf("unsupported flags selected a grant: %+v", got)
	}
	if err := os.WriteFile(file, []byte("bad facts"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := agyCheckFacts(root); len(got.required) != 0 || !strings.Contains(got.Note, "invalid") {
		t.Fatalf("invalid fact report: %+v", got)
	}
}

// The user-wide rules accept only the approved checks (#846, PDR 003 Decision 4).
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
	if len(patterns) != 4 {
		t.Fatalf("got %d check rules, want 4", len(patterns))
	}
	for _, table := range []struct {
		allowed  bool
		commands []string
	}{
		{true, []string{"git diff --check", "git diff --check origin/develop..HEAD", "git diff --check origin/develop...HEAD",
			"git diff --check release-0.14.0..HEAD^", "go test ./...", "go test -race ./...", "go test -timeout 30m ./...",
			"go test -race -timeout 30m ./...", "go test -timeout 1m30s -race ./...", "go vet ./...", "gofmt -l ."}},
		{false, []string{"git diff --check base HEAD", "git diff --check base....HEAD", "git diff --check ...HEAD",
			"git diff --check base..HEAD -- a.txt", "git diff --check -- a.txt b.txt", "git diff --check /tmp/a /tmp/b",
			"git diff --check base..HEAD --output=fixture", "git diff --check --no-index base..HEAD",
			"git worktree add --detach /tmp/review HEAD", "git worktree remove /tmp/review", "git worktree prune",
			"git apply change.patch", "git checkout HEAD -- .", "git checkout HEAD -- a.txt",
			"go test -race -race ./...", "go test -timeout 30 ./...", "go test -timeout 30m", "go test -count 1 ./...",
			"go test -race ./... internal/setup", "go test ./../sibling/...", "go vet -vettool=helper ./...", "gofmt -l . -w"}},
	} {
		for _, command := range table.commands {
			if match := slices.ContainsFunc(patterns, func(p *regexp.Regexp) bool { return p.MatchString(command) }); match != table.allowed {
				t.Errorf("%q matched %v, want %v", command, match, table.allowed)
			}
		}
	}
}

func TestReadAgyCheckFactsWithoutGitIsQuiet(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if got := ReadAgyCheckFacts(context.Background()); got.Source != "" || got.Note != "" || len(got.required) != 0 {
		t.Fatalf("missing Git: %+v", got)
	}
}

func TestReadAgyCheckFactsMissingDeveloperToolsIsQuiet(t *testing.T) {
	for _, fixture := range []struct {
		name, stderr string
		quiet        bool
	}{
		{"missing tools", "xcode-select: note: No developer tools were found, requesting install.", true},
		{"other error", "fatal: could not read repository configuration", false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			bin := t.TempDir()
			git := "#!/bin/sh\nprintf '%s\\n' '" + fixture.stderr + "' >&2\nexit 1\n"
			if err := os.WriteFile(filepath.Join(bin, "git"), []byte(git), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin)
			got := ReadAgyCheckFacts(context.Background())
			if got.Source != "" || (got.Note == "") != fixture.quiet {
				t.Fatalf("diagnostic %q: %+v", fixture.stderr, got)
			}
		})
	}
}

func TestReadAgyCheckFactsOutsideWorktreeIsQuiet(t *testing.T) {
	root := t.TempDir()
	cmd := exec.Command("git", "init", "--bare", "-q", root)
	cmd.Env = core.CleanGitEnvironment()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("initialize bare Git fixture: %v %s", err, out)
	}
	t.Chdir(root)
	if got := ReadAgyCheckFacts(context.Background()); got.Source != "" || got.Note != "" || len(got.required) != 0 {
		t.Fatalf("bare repository: %+v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := ReadAgyCheckFacts(ctx); len(got.required) != 0 || !strings.Contains(got.Note, "did not finish") {
		t.Fatalf("canceled lookup: %+v", got)
	}
}

func TestReadAgyCheckFactsIgnoresGitWorkTree(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "init", "-q", root)
	cmd.Env = core.CleanGitEnvironment()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("initialize Git fixture: %v %s", err, out)
	}
	file := filepath.Join(root, ".koinon", "skills", "check.md")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	const facts = "## Version\n1\n## Skill\ncheck\n## Sources\n- AGENTS.md\n## Base branch\norigin/develop\n## Required checks\ngo test ./...\n"
	if err := os.WriteFile(file, []byte(facts), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	t.Setenv("GIT_WORK_TREE", t.TempDir())
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("GIT_CEILING_DIRECTORIES", root)
	if got := ReadAgyCheckFacts(context.Background()); got.Source != file || got.Note != "" || len(got.required) != 1 {
		t.Fatalf("inherited Git overrides retargeted check facts: %+v", got)
	}
}
