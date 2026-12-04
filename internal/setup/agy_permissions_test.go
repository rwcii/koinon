package setup

import (
	"bytes"
	"context"
	"encoding/json"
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

func TestExactCheckFactsForClaudeAndCodexRejectUnapprovedShapes(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, ".koinon", "skills", "check.md")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	const header = "## Version\n1\n## Skill\ncheck\n## Sources\n- AGENTS.md\n## Base branch\norigin/develop\n## Required checks\n"
	if err := os.WriteFile(file, []byte(header+"go test -race ./...\ngo test -timeout 30m ./...\ngo test -timeout 30m -race ./...\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got := agyCheckFacts(root)
	if len(got.required) != 1 || len(got.claudeRules()) != 0 || len(got.codexRules()) != 0 {
		t.Fatalf("unapproved shapes: required=%v claude=%v codex=%v", got.required, got.claudeRules(), got.codexRules())
	}
	if err := os.WriteFile(file, []byte(header+"go test ./...\ngo test -race -timeout 30m ./...\ngo vet ./...\ngofmt -l .\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got = agyCheckFacts(root)
	wantClaude := []string{
		"Bash(go test ./...)",
		"Bash(go test -race -timeout 30m ./...)",
		"Bash(go vet ./...)",
		"Bash(gofmt -l .)",
	}
	wantCodex := []string{
		`prefix_rule(pattern=["gofmt", "-l", "."], decision="allow")`,
	}
	if !slices.Equal(got.claudeRules(), wantClaude) || !slices.Equal(got.codexRules(), wantCodex) {
		t.Fatalf("exact shapes: claude=%v codex=%v", got.claudeRules(), got.codexRules())
	}
}

// The user-wide rules accept only the approved checks (#846, PDR 003 Decision 4).
func TestAgyRulesMatchWholeSafeCommandShapes(t *testing.T) {
	rules := agyPermissions(AgyCheckFacts{required: agyProjectGrants})
	checkRules := map[string]bool{agyGitReviewGrant.rule(): true}
	for _, grant := range agyProjectGrants {
		checkRules[grant.rule()] = true
	}
	var patterns []*regexp.Regexp
	for _, rule := range rules {
		if !checkRules[rule] {
			continue
		}
		raw, ok := strings.CutPrefix(rule, "command(regex:")
		if !ok {
			continue
		}
		patterns = append(patterns, regexp.MustCompile(strings.TrimSuffix(raw, ")")))
	}
	if len(patterns) != 4 {
		t.Fatalf("got %d shared and project check rules, want 4", len(patterns))
	}
	head := strings.Repeat("a", 40)
	const id = "review.12345678"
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
			"go test -race ./... internal/setup", "go test ./../sibling/...", "go vet -vettool=helper ./...", "gofmt -l . -w",
			"koinon review-worktree add " + head, "koinon review-worktree remove " + id,
			"koinon review-worktree apply " + id + " review.patch",
			"koinon review-worktree checkout " + id + " " + head + " 'one file.txt'",
			"koinon review-worktree add " + head + " outside", "koinon review-worktree remove",
			"koinon review-worktree remove " + id + " --force", "koinon review-worktree remove ../" + id,
			"koinon review-worktree apply " + id + " $PATCH",
			"koinon review-worktree checkout " + id + " " + head + " file other"}},
	} {
		for _, command := range table.commands {
			if match := slices.ContainsFunc(patterns, func(p *regexp.Regexp) bool { return p.MatchString(command) }); match != table.allowed {
				t.Errorf("%q matched %v, want %v", command, match, table.allowed)
			}
		}
	}
}

func TestGrokExactCheckFactsRejectUnapprovedShapes(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, ".koinon", "skills", "check.md")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	const header = "## Version\n1\n## Skill\ncheck\n## Sources\n- AGENTS.md\n## Base branch\norigin/develop\n## Required checks\n"
	const checks = "go vet ./...\n`go test -race -timeout 30m ./...`\n- `gofmt -l .`\ngo test ./...\n" +
		"go test -race -timeout 1.5s ./...\ngo test -race ./...\ngo test -timeout 30m ./...\n" +
		"go test -exec helper ./...\ngo test ./... -count=1\ngofmt -l . -w\ngofmt -w .\n" +
		"go vet -vettool=helper ./...\ngo test ./internal/setup\n"
	if err := os.WriteFile(file, []byte(header+checks), 0600); err != nil {
		t.Fatal(err)
	}
	got := agyCheckFacts(root)
	wantCommands := []string{
		"go vet ./...",
		"go test -race -timeout 30m ./...",
		"gofmt -l .",
		"go test ./...",
		"go test -race -timeout 1.5s ./...",
	}
	if !slices.Equal(got.commands, wantCommands) {
		t.Fatalf("exact commands: %#v", got.commands)
	}
	wantRules := []string{
		"Bash(go vet ./..[.])",
		"Bash(go test -race -timeout 30m ./..[.])",
		"Bash(gofmt -l [.])",
		"Bash(go test ./..[.])",
		"Bash(go test -race -timeout 1.5s ./..[.])",
	}
	if !slices.Equal(got.grokRules(), wantRules) {
		t.Fatalf("grok rules: %#v", got.grokRules())
	}
	if len(got.required) != 3 {
		t.Fatalf("agy grants: %+v", got.required)
	}
}

func TestGrokPermissionNoteOffersExactRules(t *testing.T) {
	empty := GrokPermissionNote(AgyCheckFacts{})
	const plain = "Grok takes its rules at launch: koinon grok --allow 'MCPTool(koinon__*)'. Also allow Bash(koinon review-worktree *), Bash(git worktree prune) and Bash(git worktree list). No file was changed."
	if empty != plain {
		t.Fatalf("empty note: %q", empty)
	}
	note := GrokPermissionNote(AgyCheckFacts{commands: []string{"gofmt -l .", "go test ./..."}})
	for _, want := range []string{
		"Grok takes its rules at launch: koinon grok --allow 'MCPTool(koinon__*)'",
		"--allow 'Bash(gofmt -l [.])'",
		"--allow 'Bash(go test ./..[.])'",
		"No file was changed.",
	} {
		if !strings.Contains(note, want) {
			t.Fatalf("note %q lacks %q", note, want)
		}
	}
	if strings.Contains(note, "Bash(gofmt -l .)") || strings.Contains(note, "Bash(go *)") {
		t.Fatalf("note offers a prefix: %q", note)
	}
}

func TestGrokGuideDocumentsWholeCommandRules(t *testing.T) {
	var guide strings.Builder
	if err := Guide("grok", &guide); err != nil {
		t.Fatal(err)
	}
	text := guide.String()
	for _, want := range []string{"Bash(go test ./..[.])", "Bash(gofmt -l [.])", "1.0.100", "writes no permission file"} {
		if !strings.Contains(text, want) {
			t.Fatalf("guide lacks %q", want)
		}
	}
	if strings.Contains(text, "Bash(go *)") || strings.Contains(text, "Bash(gofmt -l .)") {
		t.Fatal("guide offers a prefix rule")
	}
}

func TestAgyGuideSessionOnlyReviewRules(t *testing.T) {
	var guide strings.Builder
	if err := Guide("agy", &guide); err != nil {
		t.Fatal(err)
	}
	_, body, found := strings.Cut(guide.String(), "### Session-only review permissions\n\n")
	var settings struct {
		Permissions struct {
			Allow []string
			Deny  []string
		}
	}
	if !found || json.Unmarshal([]byte(body), &settings) != nil {
		t.Fatal("guide does not end with valid session settings")
	}
	const id = "review.12345678"
	head := strings.Repeat("a", 40)
	allowed := []string{
		"koinon review-worktree add " + head,
		"koinon review-worktree clean " + id + " scratch/file.txt",
		"koinon review-worktree remove " + id,
		"koinon review-worktree apply " + id + " review.patch",
		"koinon review-worktree checkout " + id + " " + head + " 'one file.txt'",
	}
	refused := [][]string{
		{"koinon review-worktree add HEAD", allowed[0] + " outside"},
		{"koinon review-worktree clean " + id + " $SCRATCH", allowed[1] + " outside"},
		{"koinon review-worktree remove ../" + id, allowed[2] + " --force"},
		{"koinon review-worktree apply " + id + " $PATCH", allowed[3] + " outside"},
		{"koinon review-worktree checkout " + id + " " + head + " file other", allowed[4] + " outside"},
	}
	if len(settings.Permissions.Allow) != len(allowed) {
		t.Fatalf("allow rules: %v", settings.Permissions.Allow)
	}
	for i, rule := range settings.Permissions.Allow {
		pattern, ok := strings.CutPrefix(rule, "command(regex:")
		if !ok || !strings.HasSuffix(pattern, ")") {
			t.Fatalf("rule is not an Antigravity regex: %q", rule)
		}
		match := regexp.MustCompile(strings.TrimSuffix(pattern, ")")).MatchString
		if !match(allowed[i]) {
			t.Errorf("rule %q does not match %q", rule, allowed[i])
		}
		for _, command := range refused[i] {
			if match(command) {
				t.Errorf("rule %q unexpectedly matches %q", rule, command)
			}
		}
	}
	deny := []string{"command(git diff)", "command(git checkout)", "command(git apply)",
		"command(git worktree add)", "command(git worktree remove)", "command(git -C)"}
	if !slices.Equal(settings.Permissions.Deny, deny) {
		t.Fatalf("deny rules: %v", settings.Permissions.Deny)
	}
}

func TestAgyReviewPermissionsExcludeRawPathOperations(t *testing.T) {
	root := t.TempDir()
	repository := filepath.Join(root, "repository")
	init := exec.Command("git", "init", "-q", repository)
	init.Env = append(core.CleanGitEnvironment(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	if out, err := init.CombinedOutput(); err != nil {
		t.Fatalf("initialize Git fixture: %v %s", err, out)
	}
	settings := filepath.Join(root, "agy.json")
	offer, err := Permissions(Options{
		Family: "agy", AgySettings: settings,
		AgyChecks: AgyCheckFacts{required: agyProjectGrants},
	}, false)
	if err != nil || offer.Outcome != "missing" {
		t.Fatalf("permissions offer: %+v, %v", offer, err)
	}
	worktree := ShellWord(filepath.Join(root, "review-worktrees", "review.example"))
	inside := ShellWord(filepath.Join(repository, "tracked.txt"))
	outside := ShellWord(filepath.Join(root, "outside.txt"))
	commands := []string{
		"git diff " + inside + " " + outside,
		"git checkout HEAD -- .",
		"git checkout HEAD -- '.. '",
		"git checkout HEAD -- directory/",
		"git worktree add " + ShellWord(filepath.Join(root, "outside-checkout")),
		"git apply --unsafe-paths --directory=directory change.patch",
		"git diff --output=report.txt HEAD^..HEAD",
		"git worktree remove --force " + worktree,
		"git worktree remove --force -- " + worktree,
	}
	for _, rule := range offer.Missing {
		policy, ok := strings.CutPrefix(rule, "command(")
		if !ok {
			continue
		}
		policy = strings.TrimSuffix(policy, ")")
		pattern := `^` + regexp.QuoteMeta(policy) + `(?: |$)`
		if expression, ok := strings.CutPrefix(policy, "regex:"); ok {
			pattern = expression
		} else if policy == "*" {
			pattern = `.*`
		}
		matches := regexp.MustCompile(pattern)
		for _, command := range commands {
			if matches.MatchString(command) {
				t.Errorf("permission %q matches raw command %q", rule, command)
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

func TestAgyFocusedGoCheckRule(t *testing.T) {
	const root = "/tmp/synthetic-repo.1"
	grant, ok := agyFocusedGoCheckGrant(root)
	if !ok {
		t.Fatal("agyFocusedGoCheckGrant rejected clean absolute root")
	}
	raw, hasPrefix := strings.CutPrefix(grant.rule(), "command(regex:")
	if !hasPrefix || !strings.HasSuffix(raw, ")") {
		t.Fatalf("unexpected focused rule format: %s", grant.rule())
	}
	re := regexp.MustCompile(strings.TrimSuffix(raw, ")"))
	if strings.Contains(grant.rule(), " ") {
		t.Fatalf("focused rule contains unescaped spaces: %s", grant.rule())
	}
	allowed := []string{
		"go test ./...",
		"go test -race -count=1 ./internal/setup",
		"go test -race -v -count=1 -timeout 30m -run '^TestA|TestB$' ./internal/setup ./internal/contributor",
		"go test -timeout 45s ./internal/setup",
		"go test -timeout 1h ./internal/setup",
		"nice -n 19 go test -C " + root + " -race -count=1 -run 'TestFoo' ./internal/core",
		"nice -n 19 go test -C " + root + "/_handoff/agy/fix-877 -race ./internal/setup ./internal/library",
		"go vet ./...",
		"go vet ./internal/core ./internal/setup",
		"nice -n 19 go vet -C " + root + "/_handoff/agy/fix-877 ./internal/setup/...",
	}
	for _, cmd := range allowed {
		if !re.MatchString(cmd) {
			t.Errorf("allowed command did not match: %q", cmd)
		}
	}
	refused := []string{
		"python3 -c true",
		"sh -c true",
		"nice -n 19 sh -c true",
		"go test -exec helper ./...",
		"go test -toolexec helper ./...",
		"go vet -toolexec helper ./...",
		"go test -o /tmp/out ./...",
		"go test -c -o /tmp/out ./...",
		"CGO_ENABLED=0 go test ./...",
		"FOO=1 go vet ./...",
		"cd " + root + " && go test ./...",
		"go test ./...; id",
		"go test ./... && id",
		"go test ./... | cat",
		"go test -run Foo|Bar ./...",
		"go test -run 'Foo'|cat ./...",
		"go test -run '' ./...",
		"go test -timeout 0 ./...",
		"go test -timeout 0s ./...",
		"go test -timeout 500ms ./...",
		"go test -timeout 100us ./...",
		"go test -timeout 10ns ./...",
		"go test -timeout 1m30s ./...",
		"go test -timeout 1.5s ./...",
		"go test -C " + root + "/.. ./...",
		"go test -C " + root + "/../other ./...",
		"go test -C " + root + "/.hidden ./...",
		"go test ./../sibling/...",
		"go test -C /tmp/other ./...",
		"go test -C /tmp/cache/koinon/review-worktrees/review.1 ./...",
		"go test -C " + root + "-other ./...",
		"go test -C /tmp/synthetic-repoX1 ./...",
		"go vet -C /tmp/other ./...",
		"go test github.com/example/mod/...",
		"go vet github.com/example/mod",
		"go vet -race ./...",
		"go vet -v ./...",
		"go vet -count=1 ./...",
		"go vet -timeout 30s ./...",
		"go vet -run 'TestA' ./...",
		"go vet -vettool=helper ./...",
	}
	for _, cmd := range refused {
		if re.MatchString(cmd) {
			t.Errorf("refused command matched focused rule: %q", cmd)
		}
	}
	quotedRoots := []string{
		"/tmp/has space",
		"/tmp/repo(1)",
		"/tmp/~repo",
		"/tmp/repo;id",
	}
	for _, r := range quotedRoots {
		g, ok := agyFocusedGoCheckGrant(r)
		if !ok {
			t.Errorf("quoted root %q unexpectedly rejected", r)
			continue
		}
		qre := regexp.MustCompile(g.pattern())
		if !qre.MatchString("go test -C '"+r+"' ./pkg") || !qre.MatchString("go test -C '"+r+"/sub' ./pkg") {
			t.Errorf("quoted root %q failed to match quoted -C", r)
		}
		if qre.MatchString("go test -C " + r + " ./pkg") {
			t.Errorf("quoted root %q matched unquoted -C", r)
		}
	}
	badRoots := []string{
		"relative/path",
		"/tmp/a/../b",
		"/tmp/has'quote",
		"/tmp/has\nnewline",
		"/tmp/has\ttab",
	}
	for _, bad := range badRoots {
		if g, ok := agyFocusedGoCheckGrant(bad); ok {
			t.Errorf("unsafe root %q accepted as %q", bad, g.rule())
		}
	}
}

func TestAgyBranchDeleteRule(t *testing.T) {
	re := regexp.MustCompile(agyBranchDeleteGrant.pattern())
	allowed := []string{
		"git branch -d feature",
		"git branch -d fix/bundle-preflight-behavior",
		"git branch -d feature other_branch",
		"git branch -d v1.2.3",
	}
	for _, command := range allowed {
		if !re.MatchString(command) {
			t.Errorf("rejected %q", command)
		}
	}
	refused := []string{
		"git branch -d --force unmerged",
		"git branch -d -f unmerged",
		"git branch -d -D unmerged",
		"git branch -d -r origin/x",
		"git branch -d feature --force",
		"git branch -d feature && git branch -D other",
		"git branch -d feature; rm -rf /",
		"git branch -d feature | cat",
		"git branch -d feature\nrm",
		"git branch -d ..",
		"git branch -d .",
		"git branch -d @{-1}",
		"git branch -d -",
		"git branch -d feature -d",
	}
	for _, command := range refused {
		if re.MatchString(command) {
			t.Errorf("allowed %q", command)
		}
	}
	if strings.Contains(strings.Join(agyBasePermissions(), "\n"), "command(git branch -d)") {
		t.Fatal("base permissions still offer a git branch -d prefix")
	}
	quoted, err := json.Marshal(agyBranchDeleteGrant.rule())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "PERMISSIONS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(doc, quoted) {
		t.Fatalf("PERMISSIONS.md lacks %s", quoted)
	}
}

func TestReadAgyCheckFactsFocusedGrantMainCheckoutOnly(t *testing.T) {
	base := t.TempDir()
	mainRepo := filepath.Join(base, "main-repo")
	gitRun := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(core.CleanGitEnvironment(),
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.invalid",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.invalid")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(filepath.Join(mainRepo, ".koinon", "skills"), 0700); err != nil {
		t.Fatal(err)
	}
	const facts = "## Version\n1\n## Skill\ncheck\n## Sources\n- AGENTS.md\n## Base branch\norigin/develop\n## Required checks\ngo test ./...\ngo vet ./...\n"
	if err := os.WriteFile(filepath.Join(mainRepo, ".koinon", "skills", "check.md"), []byte(facts), 0600); err != nil {
		t.Fatal(err)
	}
	gitRun(mainRepo, "init", "-q")
	gitRun(mainRepo, "add", ".koinon/skills/check.md")
	gitRun(mainRepo, "commit", "-q", "-m", "initial")
	linked := filepath.Join(base, "linked-wt")
	gitRun(mainRepo, "worktree", "add", "-q", "--detach", linked, "HEAD")

	resolvedMain, err := filepath.EvalSymlinks(mainRepo)
	if err != nil {
		t.Fatal(err)
	}
	wantFocused, ok := agyFocusedGoCheckGrant(resolvedMain)
	if !ok {
		t.Fatalf("focused grant rejected resolved main repo %q", resolvedMain)
	}
	t.Chdir(mainRepo)
	got := ReadAgyCheckFacts(context.Background())
	wantMain := []agyCommandGrant{agyProjectGrants[0], agyProjectGrants[1], wantFocused}
	if got.Note != "" || !slices.Equal(got.required, wantMain) {
		t.Fatalf("main checkout facts: got %+v (note=%q), want %+v", got.required, got.Note, wantMain)
	}

	baseline := []agyCommandGrant{agyProjectGrants[0], agyProjectGrants[1]}
	t.Chdir(linked)
	if got := ReadAgyCheckFacts(context.Background()); got.Note != "" || !strings.Contains(got.FocusedNote, "main checkout") || !slices.Equal(got.required, baseline) {
		t.Fatalf("linked worktree facts: got %+v (note=%q focused=%q), want baseline with main-checkout focused note", got.required, got.Note, got.FocusedNote)
	}
	if got := agyCheckFactsWithRoot(mainRepo, ""); !slices.Equal(got.required, baseline) {
		t.Fatalf("empty mainRoot added focused grant: %+v", got.required)
	}
	if got := agyCheckFactsWithRoot(mainRepo, filepath.Join(base, "missing-target")); !slices.Equal(got.required, baseline) {
		t.Fatalf("unresolvable mainRoot added focused grant: %+v", got.required)
	}

	sepWork := filepath.Join(base, "sep-work")
	sepGit := filepath.Join(base, "custom-gitdir")
	if err := os.MkdirAll(filepath.Join(sepWork, ".koinon", "skills"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sepWork, ".koinon", "skills", "check.md"), []byte(facts), 0600); err != nil {
		t.Fatal(err)
	}
	gitRun(sepWork, "init", "-q", "--separate-git-dir="+sepGit)
	t.Chdir(sepWork)
	if got := ReadAgyCheckFacts(context.Background()); got.Note != "" || !strings.Contains(got.FocusedNote, "main checkout") || !slices.Equal(got.required, baseline) {
		t.Fatalf("non-.git common dir added focused grant: %+v (note=%q focused=%q)", got.required, got.Note, got.FocusedNote)
	}

	sepDotWork := filepath.Join(base, "sep-dot-work")
	sepDotMeta := filepath.Join(base, "metadata")
	sepDotGit := filepath.Join(sepDotMeta, ".git")
	if err := os.MkdirAll(filepath.Join(sepDotWork, ".koinon", "skills"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sepDotMeta, ".koinon", "skills"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sepDotWork, ".koinon", "skills", "check.md"), []byte(facts), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sepDotMeta, ".koinon", "skills", "check.md"), []byte(facts), 0600); err != nil {
		t.Fatal(err)
	}
	gitRun(sepDotWork, "init", "-q", "--separate-git-dir="+sepDotGit)
	t.Chdir(sepDotWork)
	if got := ReadAgyCheckFacts(context.Background()); got.Note != "" || !strings.Contains(got.FocusedNote, "main checkout") || !slices.Equal(got.required, baseline) {
		t.Fatalf("separate metadata/.git common dir added focused grant: %+v (note=%q focused=%q)", got.required, got.Note, got.FocusedNote)
	}

	gitRun(sepDotWork, "commit", "-q", "--allow-empty", "-m", "empty")
	sepDotLinked := filepath.Join(base, "sep-dot-linked")
	gitRun(sepDotWork, "worktree", "add", "-q", "--detach", sepDotLinked, "HEAD")
	if err := os.MkdirAll(filepath.Join(sepDotLinked, ".koinon", "skills"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sepDotLinked, ".koinon", "skills", "check.md"), []byte(facts), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sepDotLinked)
	if got := ReadAgyCheckFacts(context.Background()); got.Note != "" || !strings.Contains(got.FocusedNote, "main checkout") || !slices.Equal(got.required, baseline) {
		t.Fatalf("linked worktree of separate metadata/.git (with metadata check facts) added focused grant: %+v (note=%q focused=%q)", got.required, got.Note, got.FocusedNote)
	}
}
