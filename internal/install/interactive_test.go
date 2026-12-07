package install

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/setup"
)

func TestInstallOffersAgyProjectRules(t *testing.T) {
	e := newEnv(t, "systemd")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	git := exec.Command("git", "init", "-q")
	git.Env = append(core.CleanGitEnvironment(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	if output, err := git.CombinedOutput(); err != nil {
		t.Fatalf("initialize worktree: %v %s", err, output)
	}
	facts := filepath.Join(root, ".koinon", "skills", "check.md")
	if err := os.MkdirAll(filepath.Dir(facts), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(facts, []byte("## Version\n1\n## Skill\ncheck\n## Sources\n- AGENTS.md\n## Base branch\norigin/develop\n## Required checks\ngo test -race -timeout 30m ./...\n"), 0600); err != nil {
		t.Fatal(err)
	}
	e.o.AgyRoot = filepath.Join(t.TempDir(), "config")
	settings := filepath.Join(filepath.Dir(e.o.AgyRoot), "antigravity-cli", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"permissions":{"allow":["mcp(koinon/*)","command(koinon guide --agent agy)","command(git diff --check)"]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	lookups := 0
	e.o.ReadAgyCheckFacts = func(ctx context.Context) setup.AgyCheckFacts {
		lookups++
		return setup.ReadAgyCheckFacts(ctx)
	}
	e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
		in := setup.Inspection{Family: o.Family}
		if o.Family == "agy" {
			p, err := setup.Permissions(o, false)
			if err != nil {
				t.Fatal(err)
			}
			in.CLI, in.Configured, in.Permissions = "/bin/agy", true, &p
		}
		return in
	}
	e.o.Permissions = setup.Permissions
	var told bytes.Buffer
	e.o.Tell = &told
	e.o.Ask = func(q string) (bool, error) {
		return strings.HasPrefix(q, "Add them to "), nil
	}
	r, err := Install(context.Background(), e.o)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Permissions) != 1 || r.Permissions[0].Outcome != "added" ||
		!slices.ContainsFunc(r.Permissions[0].Added, func(rule string) bool { return strings.HasPrefix(rule, `command(regex:^go\x20test`) }) {
		t.Fatalf("permission report: %+v", r.Permissions)
	}
	if s := told.String(); lookups != 1 || !strings.Contains(s, "set up (/bin/agy); permission rules missing") ||
		!strings.Contains(s, facts) || !strings.Contains(s, "apply in all workspaces") {
		t.Fatalf("permission offer with %d lookups: %s", lookups, s)
	}
}

func TestNonTerminalInstallNamesGrokCheckRules(t *testing.T) {
	e := newEnv(t, "systemd")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	git := exec.Command("git", "init", "-q")
	git.Env = append(core.CleanGitEnvironment(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	if output, err := git.CombinedOutput(); err != nil {
		t.Fatalf("initialize worktree: %v %s", err, output)
	}
	facts := filepath.Join(root, ".koinon", "skills", "check.md")
	if err := os.MkdirAll(filepath.Dir(facts), 0700); err != nil {
		t.Fatal(err)
	}
	body := "## Version\n1\n## Skill\ncheck\n## Sources\n- AGENTS.md\n## Base branch\norigin/develop\n## Required checks\n" +
		"go test ./...\ngo test -race -timeout 30m ./...\ngo vet ./...\ngofmt -l .\ngo test -exec helper ./...\n"
	if err := os.WriteFile(facts, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	grokHome := filepath.Join(t.TempDir(), "grok")
	e.o.Agents = []string{"grok"}
	e.o.ReadAgyCheckFacts = func(ctx context.Context) setup.AgyCheckFacts { return setup.ReadAgyCheckFacts(ctx) }
	e.o.Setup = func(_ context.Context, o setup.Options) (setup.Report, error) {
		o.GrokHome = grokHome
		p, err := setup.Permissions(o, false)
		return setup.Report{OK: true, Family: o.Family, Permissions: &p}, err
	}
	r, err := Install(context.Background(), e.o)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Agents) != 1 || r.Agents[0].Permissions == nil {
		t.Fatalf("report: %+v", r.Agents)
	}
	missing := r.Agents[0].Permissions.Missing
	for _, want := range []string{
		"MCPTool(koinon__*)",
		"Bash(go test ./..[.])",
		"Bash(go test -race -timeout 30m ./..[.])",
		"Bash(go vet ./..[.])",
		"Bash(gofmt -l [.])",
	} {
		if !slices.Contains(missing, want) {
			t.Fatalf("missing rules lack %q: %v", want, missing)
		}
	}
	for _, rule := range missing {
		if !strings.HasPrefix(rule, "deny: ") && strings.Contains(rule, "-exec") {
			t.Fatalf("unexpected -exec allow rule in missing: %q", rule)
		}
	}
	if r.Agents[0].Permissions.Outcome != "missing" {
		t.Fatalf("permission report: %+v", r.Agents[0].Permissions)
	}
	if r.Agents[0].Permissions.ProjectCheckSource != facts {
		t.Fatalf("source: %q", r.Agents[0].Permissions.ProjectCheckSource)
	}
}

func TestNonTerminalInstallReportsAgyProjectRules(t *testing.T) {
	e := newEnv(t, "systemd")
	e.o.Agents = []string{"agy"}
	e.o.ReadAgyCheckFacts = func(context.Context) setup.AgyCheckFacts {
		return setup.AgyCheckFacts{Source: "fixture/check.md", Note: "fixture note"}
	}
	e.o.Setup = func(_ context.Context, o setup.Options) (setup.Report, error) {
		p, err := setup.Permissions(o, false)
		return setup.Report{OK: true, Family: o.Family, Permissions: &p}, err
	}
	r, err := Install(context.Background(), e.o)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Permissions) != 0 || len(r.Agents) != 1 || r.Agents[0].Permissions == nil ||
		r.Agents[0].Permissions.ProjectCheckSource != "fixture/check.md" || r.Agents[0].Permissions.ProjectCheckNote != "fixture note" {
		t.Fatalf("non-terminal report: %+v", r.Agents)
	}
}

func TestTerminalInstallScopesAgyProjectLookup(t *testing.T) {
	for _, fixture := range []struct{ installed, configured bool }{{false, false}, {true, false}, {true, true}} {
		e := newEnv(t, "systemd")
		e.o.AgyRoot = filepath.Join(t.TempDir(), "config")
		e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
			in := setup.Inspection{Family: o.Family}
			if fixture.installed && o.Family == "agy" {
				in.CLI, in.Configured = "/bin/agy", fixture.configured
			}
			return in
		}
		calls := 0
		e.o.ReadAgyCheckFacts = func(context.Context) setup.AgyCheckFacts {
			calls++
			return setup.AgyCheckFacts{Note: "fixture project check note"}
		}
		e.o.Permissions = setup.Permissions
		e.o.Ask = func(string) (bool, error) { return false, nil }
		var out bytes.Buffer
		e.o.Tell = &out
		if _, err := Install(context.Background(), e.o); err != nil {
			t.Fatal(err)
		}
		if (calls == 1) != fixture.installed || calls > 1 || strings.Contains(out.String(), "agy: fixture project check note") != fixture.installed {
			t.Fatalf("agy installed=%v configured=%v: lookups=%d, output=%s", fixture.installed, fixture.configured, calls, &out)
		}
	}
}

// At a terminal, install reviews the families, asks to set up each installed family that is
// not set up, and offers each set-up family's missing permission rules (#449).
func TestInstallAsksAtTerminal(t *testing.T) {
	e := newEnv(t, "systemd")
	e.o.Agents = []string{"opencode"}
	installed := map[string]bool{"claude": true, "codex": true, "agy": true, "opencode": true}
	e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
		in := setup.Inspection{Family: o.Family}
		if installed[o.Family] {
			in.CLI, in.Configured = "/bin/"+o.Family, o.Family == "claude"
		}
		if o.Family == "agy" {
			in.Permissions = &setup.PermissionsResult{Family: "agy", Outcome: "unreadable", Reason: "settings_invalid"}
		}
		return in
	}
	var adds []string
	e.o.Permissions = func(o setup.Options, add bool) (setup.PermissionsResult, error) {
		result := setup.PermissionsResult{Family: o.Family, SettingsFile: "/cfg/" + o.Family, Outcome: "missing", Missing: []string{o.Family + "-rule"}}
		if o.Family == "opencode" {
			result.Outcome, result.Missing = "present", nil
		}
		if add {
			adds = append(adds, o.Family)
			result.Outcome, result.Added, result.Missing = "added", result.Missing, nil
		}
		return result, nil
	}
	var questions []string
	var told bytes.Buffer
	answers := map[string]bool{"Set up Koinon for codex?": true, "Set up Koinon for agy?": false,
		"Add them to /cfg/claude?": true, "Add them to /cfg/codex?": false}
	e.o.Ask = func(q string) (bool, error) {
		if !strings.Contains(told.String(), "permission rules unreadable") {
			t.Fatal("asked before the review showed the permission state")
		}
		questions = append(questions, q)
		return answers[q], nil
	}
	e.o.Tell = &told
	r, err := Install(context.Background(), e.o)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Set up Koinon for codex?",
		"Set up Koinon for agy?",
		"Add them to /cfg/claude?",
		"Add them to /cfg/codex?",
		"Add \"autoCompactWindow\": 1000000 to " + filepath.Join(e.o.ClaudeConfig, "settings.json") + "? (Consequence: larger requests, more cost, and higher latency per turn.)",
	}
	if !slices.Equal(questions, want) {
		t.Fatalf("questions %q", questions)
	}
	if len(e.setups) != 2 || !strings.HasPrefix(e.setups[0], "opencode ") || !strings.HasPrefix(e.setups[1], "codex ") {
		t.Fatalf("setups %q", e.setups)
	}
	for _, adopt := range e.adopts {
		if strings.HasPrefix(adopt, "codex ") || strings.HasPrefix(adopt, "opencode ") {
			t.Fatalf("adopted a family that was set up: %q", e.adopts)
		}
	}
	if !slices.Equal(adds, []string{"claude"}) {
		t.Fatalf("added rules for %q", adds)
	}
	outcomes := map[string]string{}
	for _, p := range r.Permissions {
		outcomes[p.Family] = p.Outcome
	}
	if len(r.Review) != 5 || len(outcomes) != 3 || outcomes["claude"] != "added" || outcomes["codex"] != "missing" || outcomes["opencode"] != "present" {
		t.Fatalf("review %d, permissions %v", len(r.Review), outcomes)
	}
	for _, line := range []string{"claude    set up (/bin/claude)", "agy       not set up (/bin/agy); permission rules unreadable (settings_invalid)", "codex     not set up (/bin/codex)", "grok      not installed", "  claude-rule"} {
		if !strings.Contains(told.String(), line) {
			t.Fatalf("review omits %q:\n%s", line, told.String())
		}
	}
}

// After the permission question, each family's review and own entries report the rules as they
// are then, not as review and setup read them before the question (#462).
func TestInstallReportsRulesAfterQuestion(t *testing.T) {
	e := newEnv(t, "systemd")
	e.o.Agents = []string{"claude", "codex"}
	missing := func(family string) setup.PermissionsResult {
		return setup.PermissionsResult{Family: family, SettingsFile: "/cfg/" + family, Outcome: "missing", Missing: []string{family + "-rule"},
			Note: "Run koinon install in a terminal to add them, or merge them by hand (docs/PERMISSIONS.md)."}
	}
	e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
		in := setup.Inspection{Family: o.Family}
		if o.Family == "claude" || o.Family == "codex" {
			rules := missing(o.Family)
			in.CLI, in.Permissions = "/bin/"+o.Family, &rules
		}
		return in
	}
	e.o.Setup = func(_ context.Context, o setup.Options) (setup.Report, error) {
		rules := missing(o.Family)
		return setup.Report{OK: true, Family: o.Family, Permissions: &rules}, nil
	}
	e.o.Permissions = func(o setup.Options, add bool) (setup.PermissionsResult, error) {
		result := missing(o.Family)
		if add {
			result = setup.PermissionsResult{Family: o.Family, SettingsFile: "/cfg/" + o.Family, Outcome: "added", Added: []string{o.Family + "-rule"}}
		}
		return result, nil
	}
	e.o.Ask = func(q string) (bool, error) { return q == "Add them to /cfg/claude?", nil }
	e.o.Tell = &bytes.Buffer{}
	r, err := Install(context.Background(), e.o)
	if err != nil {
		t.Fatal(err)
	}
	agents := map[string]setup.Report{}
	for _, a := range r.Agents {
		agents[a.Family] = a
	}
	for _, in := range r.Review {
		if in.Family == "claude" && (in.Permissions == nil || in.Permissions.Outcome != "added" || in.Permissions.Note != "") {
			t.Fatalf("claude review after yes: %+v", in.Permissions)
		}
	}
	claude, codex := agents["claude"], agents["codex"]
	if claude.Permissions == nil || claude.Permissions.Outcome != "added" || claude.Permissions.Missing != nil || claude.Permissions.Note != "" {
		t.Fatalf("claude permissions after yes: %+v", claude.Permissions)
	}
	if !slices.Contains(claude.Changed, "claude permission rules in /cfg/claude") {
		t.Fatalf("claude changed %q", claude.Changed)
	}
	if codex.Permissions == nil || codex.Permissions.Outcome != "missing" || slices.ContainsFunc(codex.Changed, func(c string) bool { return strings.Contains(c, "permission") }) {
		t.Fatalf("codex after no: %+v %q", codex.Permissions, codex.Changed)
	}
}

func TestInstallReportsBothChangedCodexPermissionFiles(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(root, "config.toml")
	rules := filepath.Join(root, "rules", "koinon.rules")
	if err := os.WriteFile(config, []byte("[mcp_servers.koinon]\ncommand = 'k'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{
		Permissions: func(o setup.Options, add bool) (setup.PermissionsResult, error) {
			o.CodexHome = root
			return setup.Permissions(o, add)
		},
		Ask:  func(string) (bool, error) { return true, nil },
		Tell: &bytes.Buffer{},
	}
	r := Report{Agents: []setup.Report{{Family: "codex"}}}
	if err := offerPermissions(o, []string{"codex"}, &r); err != nil {
		t.Fatal(err)
	}
	want := []string{"codex permission rules in " + config, "codex permission rules in " + rules}
	if got := r.Agents[0].Changed; !slices.Equal(got, want) {
		t.Fatalf("changed = %q, want %q", got, want)
	}
}

// Without a terminal, install asks nothing, reviews nothing and changes no permission rule.
func TestInstallWithoutTerminalAsksNothing(t *testing.T) {
	e := newEnv(t, "systemd")
	e.o.Agents = []string{"claude"}
	e.o.Inspect = func(context.Context, setup.Options) setup.Inspection {
		t.Fatal("reviewed without a terminal")
		return setup.Inspection{}
	}
	e.o.Permissions = func(setup.Options, bool) (setup.PermissionsResult, error) {
		t.Fatal("permission rules read without a terminal")
		return setup.PermissionsResult{}, nil
	}
	r, err := Install(context.Background(), e.o)
	if err != nil || r.Review != nil || r.Permissions != nil || len(e.setups) != 1 {
		t.Fatalf("%+v %v %q", r, err, e.setups)
	}
}

func TestTerminalInstallOffersProjectChecksForClaudeAndCodex(t *testing.T) {
	e := newEnv(t, "systemd")
	worktree := t.TempDir()
	cmd := exec.Command("git", "init", "-q", worktree)
	cmd.Env = append(core.CleanGitEnvironment(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	facts := filepath.Join(worktree, ".koinon", "skills", "check.md")
	if err := os.MkdirAll(filepath.Dir(facts), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(facts, []byte("## Version\n1\n## Skill\ncheck\n## Sources\n- AGENTS.md\n## Base branch\norigin/develop\n## Required checks\ngo vet ./...\ngofmt -l .\ngo test -race -timeout 30m ./...\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(worktree)
	e.o.ClaudeConfig = t.TempDir()
	if err := os.WriteFile(filepath.Join(e.o.ClaudeConfig, "settings.json"), []byte(`{"permissions":{"allow":["mcp__koinon","Bash(koinon *)"]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	codexHome := t.TempDir()
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte("[mcp_servers.koinon]\ncommand = 'k'\ndefault_tools_approval_mode = \"approve\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	basePermissions, err := setup.Permissions(setup.Options{Family: "codex", CodexHome: codexHome}, true)
	if err != nil || basePermissions.Outcome != "added" {
		t.Fatalf("codex base permissions: %+v %v", basePermissions, err)
	}
	lookups := 0
	e.o.ReadAgyCheckFacts = func(ctx context.Context) setup.AgyCheckFacts {
		lookups++
		return setup.ReadAgyCheckFacts(ctx)
	}
	e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
		in := setup.Inspection{Family: o.Family}
		if o.Family == "claude" || o.Family == "codex" {
			o.Binary = "koinon"
			o.CodexHome = codexHome
			p, err := setup.Permissions(o, false)
			if err != nil {
				t.Fatal(err)
			}
			in.CLI, in.Configured, in.Permissions = "/bin/"+o.Family, true, &p
		}
		return in
	}
	e.o.Permissions = func(o setup.Options, add bool) (setup.PermissionsResult, error) {
		o.Binary = "koinon"
		o.CodexHome = codexHome
		return setup.Permissions(o, add)
	}
	var told bytes.Buffer
	e.o.Tell = &told
	e.o.Ask = func(q string) (bool, error) {
		return strings.HasPrefix(q, "Add them to "), nil
	}
	r, err := Install(context.Background(), e.o)
	if err != nil {
		t.Fatal(err)
	}
	if lookups != 1 || len(r.Permissions) != 2 {
		t.Fatalf("lookups=%d permissions=%+v", lookups, r.Permissions)
	}
	if r.Permissions[0].Outcome != "added" || !slices.Contains(r.Permissions[0].Added, "Bash(go test -race -timeout 30m ./...)") {
		t.Fatalf("claude permissions: %+v", r.Permissions[0])
	}
	wantCodex := []string{
		`prefix_rule(pattern=["koinon", "check-run", "go", "vet", "./..."], decision="allow")`,
		`prefix_rule(pattern=["gofmt", "-l", "."], decision="allow")`,
		`prefix_rule(pattern=["koinon", "check-run", "go", "test", "-race", "-timeout", "30m", "./..."], decision="allow")`,
	}
	if r.Permissions[1].Outcome != "added" || !slices.Equal(r.Permissions[1].Added, wantCodex) {
		t.Fatalf("codex permissions: %+v", r.Permissions[1])
	}
}

func TestTerminalInstallOffersCIRunRulesForClaudeAndCodex(t *testing.T) {
	e := newEnv(t, "systemd")
	t.Chdir(t.TempDir())
	e.o.ClaudeConfig = t.TempDir()
	if err := os.WriteFile(filepath.Join(e.o.ClaudeConfig, "settings.json"), []byte(`{"permissions":{"allow":["mcp__koinon","Bash(koinon *)"]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	codexHome := t.TempDir()
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte("[mcp_servers.koinon]\ncommand = 'k'\ndefault_tools_approval_mode = \"approve\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(codexHome, "rules"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexHome, "rules", "koinon.rules"), []byte("prefix_rule(pattern=[\"koinon\", \"verdict\", \"exec\"], decision=\"allow\")\n"), 0600); err != nil {
		t.Fatal(err)
	}
	e.o.Inspect = func(_ context.Context, o setup.Options) setup.Inspection {
		in := setup.Inspection{Family: o.Family}
		if o.Family == "claude" || o.Family == "codex" {
			o.Binary = "koinon"
			o.CodexHome = codexHome
			p, err := setup.Permissions(o, false)
			if err != nil {
				t.Fatal(err)
			}
			in.CLI, in.Configured, in.Permissions = "/bin/"+o.Family, true, &p
		}
		return in
	}
	e.o.Permissions = func(o setup.Options, add bool) (setup.PermissionsResult, error) {
		o.Binary = "koinon"
		o.CodexHome = codexHome
		return setup.Permissions(o, add)
	}
	var told bytes.Buffer
	e.o.Tell = &told
	e.o.Ask = func(q string) (bool, error) {
		return strings.HasPrefix(q, "Add them to "), nil
	}
	r, err := Install(context.Background(), e.o)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Permissions) != 2 {
		t.Fatalf("permissions=%+v", r.Permissions)
	}
	wantClaude := []string{"Bash(git worktree prune)", "Bash(git worktree list)", "Bash(git status --ignored --short)", "Bash(git diff --check)", "Bash(git diff --check *)", "Bash(gh run rerun:*)", "Bash(gh run view:*)"}
	if r.Permissions[0].Outcome != "added" || !slices.Equal(r.Permissions[0].Added, wantClaude) {
		t.Fatalf("claude permissions: %+v", r.Permissions[0])
	}
	wantCodex := []string{
		`prefix_rule(pattern=["gh", "run", "rerun"], decision="allow")`,
		`prefix_rule(pattern=["gh", "run", "view"], decision="allow")`,
		`prefix_rule(pattern=["koinon", "guide", "--agent", "codex"], decision="allow")`,
		`prefix_rule(pattern=["koinon", "review-worktree", "add"], decision="allow")`,
		`prefix_rule(pattern=["koinon", "review-worktree", "clean"], decision="allow")`,
		`prefix_rule(pattern=["koinon", "review-worktree", "remove"], decision="allow")`,
		`prefix_rule(pattern=["koinon", "review-worktree", "delete-branch"], decision="allow")`,
		`prefix_rule(pattern=["git", "worktree", "prune"], decision="allow")`,
		`prefix_rule(pattern=["git", "worktree", "list"], decision="allow")`,
		`prefix_rule(pattern=["git", "status", "--ignored", "--short"], decision="allow")`,
	}
	if r.Permissions[1].Outcome != "added" || !slices.Equal(r.Permissions[1].Added, wantCodex) {
		t.Fatalf("codex permissions: %+v", r.Permissions[1])
	}
}
