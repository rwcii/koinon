// Package contributor checks the repository contracts that survive runtime retirement.
package contributor

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/rwcii/koinon/internal/install"
	"github.com/rwcii/koinon/internal/library"
)

func root(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
}
func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root(t), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func discoverySymlinkLines(out string) []string {
	var links []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "120000 ") {
			links = append(links, line)
		}
	}
	return links
}

func TestDiscoveryLinkCheckAllowsDirectories(t *testing.T) {
	dir := "040000 tree abcdef\t.agents/skills\n"
	if len(discoverySymlinkLines(dir)) != 0 {
		t.Fatal("directory rejected")
	}
	got := discoverySymlinkLines(dir + "120000 blob abcdef\t.claude/skills\n")
	if len(got) != 1 || !strings.Contains(got[0], ".claude/skills") {
		t.Fatalf("%q", got)
	}
}

func TestSharedSkillsAndGuidance(t *testing.T) {
	cmd := exec.Command("git", "ls-tree", "HEAD", "--", ".claude/skills", ".agents/skills", ".codex/skills")
	cmd.Dir = root(t)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	// PDR 008, Decision 6: this repository does not commit the three discovery links (#915).
	if links := discoverySymlinkLines(string(out)); len(links) != 0 {
		t.Fatalf("discovery links are committed:\n%s", strings.Join(links, "\n"))
	}
	entries, err := os.ReadDir(filepath.Join(root(t), "agents/skills"))
	if err != nil {
		t.Fatal(err)
	}
	index := read(t, "agents/skills/README.md")
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		text := read(t, "agents/skills/"+name+"/SKILL.md")
		if !strings.HasPrefix(text, "---\nname: "+name+"\ndescription: ") || !strings.Contains(text, "agents/skills/AGENTS.md") {
			t.Errorf("%s: missing shared skill contract", name)
		}
		if !strings.Contains(index, "("+name+"/SKILL.md)") {
			t.Errorf("%s: missing index entry", name)
		}
	}
	// Reconnect/terminal skills obtain guidance from the runtime, not copied recipes.
	recipe := regexp.MustCompile(`\bkoinon (guide|setup|register|peers|send|inbox|ack|memory|work|claim)\b`)
	for _, name := range []string{"handoff", "pickup", "peer-tmux"} {
		text := read(t, "agents/skills/"+name+"/SKILL.md")
		if !strings.Contains(text, "koinon guide") {
			t.Errorf("%s: no runtime guide", name)
		}
		for _, command := range recipe.FindAllString(text, -1) {
			if command != "koinon guide" {
				t.Errorf("%s copies recipe %s", name, command)
			}
		}
	}
}

func TestPublicReviewCommentPrivacy(t *testing.T) {
	for _, name := range []string{"peer-review", "source-review", "pair"} {
		text := read(t, "agents/skills/"+name+"/SKILL.md")
		normalized := strings.Join(strings.Fields(text), " ")
		for _, phrase := range []string{
			"Keep skill lookup diagnostics private (WDR 003, Decision 3)",
			"Public pull request and issue comments must omit",
			"missing optional fact-file notices, default-fallback notes, “No attribution block” notices, and internal session IDs",
			"Use public peer names for agent names in enabled attribution",
			"When `Attribution blocks` is `none` (the default), silently omit",
		} {
			if !strings.Contains(normalized, phrase) {
				t.Errorf("%s lacks WDR 003 Decision 3 public review guidance %q", name, phrase)
			}
		}
	}
}

// TestPairAndCheckNameTheSameArtifactFact checks the shared optional fact and its
// evidence steps from #855 (WDR 003, Decision 2).
func TestPairAndCheckNameTheSameArtifactFact(t *testing.T) {
	const heading = "Built artifact checks"
	check := read(t, "agents/skills/check/SKILL.md")
	pair := read(t, "agents/skills/pair/SKILL.md")
	schema, err := library.ParseFacts([]byte(check), "check")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(schema.Fields, func(field library.FactField) bool {
		return field.Heading == heading && !field.Required && field.Default != nil && *field.Default == "none"
	}) {
		t.Fatalf("check schema lacks the optional %q fact with default none", heading)
	}
	if !strings.Contains(check, "`"+heading+"`") || !strings.Contains(pair, "`"+heading+"`") {
		t.Fatalf("check and pair must both name the %q fact", heading)
	}
	for _, skill := range []struct {
		name, text string
		evidence   []string
	}{
		{"check", check, []string{
			"run its check once on the built output", "Use the target runtime user and entry point",
			"make the health or version call", "Report the command, its exit code and the first lines of output",
		}},
		{"pair", pair, []string{
			"the driver includes the check evidence at the checkpoint hash",
			"the observer verifies it and runs the check again when possible",
		}},
	} {
		text := strings.Join(strings.Fields(skill.text), " ")
		for _, step := range skill.evidence {
			if !strings.Contains(text, step) {
				t.Errorf("%s omits artifact evidence step %q", skill.name, step)
			}
		}
	}
}

// raceTests is the race-enabled suite command. Under the race detector the core package runs
// close to go test's default 10-minute timeout, so every place that runs it names one limit
// (#296).
const raceTests = "go test -race -timeout 30m ./..."

func TestRaceCommandIsTheSameEverywhere(t *testing.T) {
	for _, file := range []string{".github/workflows/tests.yml", ".koinon/skills/check.md", ".koinon/skills/ship.md", "AGENTS.md", "CONTRIBUTING.md", "README.md"} {
		text := read(t, file)
		if !strings.Contains(text, raceTests) {
			t.Errorf("%s does not run %q", file, raceTests)
		}
		if strings.Count(text, "go test -race") != strings.Count(text, raceTests) {
			t.Errorf("%s runs another go test -race command", file)
		}
	}
	// The job limit must exceed the go test limit, or the job ends without the stack of a
	// hung test.
	if !strings.Contains(read(t, ".github/workflows/tests.yml"), "timeout-minutes: 40") {
		t.Error("the Go CI job needs a 40-minute limit above the 30-minute go test timeout")
	}
}

// Run the real repository command so missing, stale and retired wrappers fail CI.
func TestOpenCodeSkillCommandsCurrent(t *testing.T) {
	// Subprocess reads are invisible to Go's test cache. Read its inputs here too,
	// so a cached passing check cannot hide changed wrappers or generator code.
	for _, tree := range []string{"agents/skills", ".opencode/commands", "scripts/skill-commands"} {
		err := filepath.WalkDir(filepath.Join(root(t), tree), func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.Type().IsRegular() {
				_, err = os.ReadFile(path)
				return err
			}
			// Record path metadata without following custom symlinks or reading special files.
			_, err = os.Lstat(path)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "run", "./scripts/skill-commands", "--check")
	cmd.Dir = root(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("OpenCode commands are out of date: %v\n%s", err, out)
	}
}

func TestRuntimeRetirementAndCICoverage(t *testing.T) {
	for _, name := range []string{"koinon", "tests", "bridge.py", "notify.py", "session.py", "memory.py", "memory_service.py", "session_service.py", "codex_launch.py", "statusline.py", "usage_report.py", "scripts/install.py", "scripts/upgrade.py", "scripts/uninstall.py", "scripts/make-import-fixtures.py"} {
		if _, err := os.Lstat(filepath.Join(root(t), name)); !os.IsNotExist(err) {
			t.Errorf("retired path remains: %s (%v)", name, err)
		}
	}
	paths, err := filepath.Glob(filepath.Join(root(t), ".github/workflows/native-*.yml"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("native workflows: %v %v", paths, err)
	}
	nativeWorkflow := read(t, ".github/workflows/native-go-lifecycle.yml")
	if strings.Contains(nativeWorkflow, "paths-ignore:") {
		t.Fatal("required native jobs must always report")
	}
	for _, contract := range []string{"--no-renames", "steps.scope.outputs.exempt", "docs/sprints/|", "fetch-depth: 0"} {
		if !strings.Contains(nativeWorkflow, contract) {
			t.Errorf("missing native scope contract: %s", contract)
		}
	}
	workflow := read(t, ".github/workflows/tests.yml")
	for _, command := range []string{"go vet ./...", "gofmt -l .", raceTests, "CGO_ENABLED=0", "ubuntu-latest", "macos-latest"} {
		if !strings.Contains(workflow, command) {
			t.Errorf("missing Go CI coverage: %s", command)
		}
	}
	if strings.Contains(workflow, "paths-ignore:") || strings.Contains(workflow, "setup-python") || strings.Contains(workflow, "tests/run.py") {
		t.Error("Go contributor checks must run on every change without the retired suite")
	}
	native := read(t, "internal/nativetest/native_test.go")
	for _, contract := range []string{"git", "archive", "3d60c73c88f3110ca4bc91a9a0cc7e16f7daf827", "testdata", "TestUpgradeFromMain", "TestGoLifecycle"} {
		if !strings.Contains(native, contract) {
			t.Errorf("native independent baseline/fixture contract missing: %s", contract)
		}
	}
	for _, path := range []string{"agents/skills", "docs/sprints", ".claude", ".codex", ".agents"} {
		// Installation ships only the running binary, never repository agent-process files.
		if strings.Contains(read(t, "internal/install/install.go"), `"`+path+`"`) {
			t.Errorf("agent process path included in installation: %s", path)
		}
	}
}

func TestFreshInstallWithoutPython(t *testing.T) {
	goCLI, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "koinon")
	build := exec.Command(goCLI, "build", "-o", binary, "./cmd/koinon")
	build.Dir = root(t)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	// The built binary reports its embedded catalog from an unrelated empty directory.
	version := exec.Command(binary, "version")
	version.Dir = t.TempDir()
	versionOut, err := version.Output()
	if err != nil {
		t.Fatal(err)
	}
	var fingerprint map[string]string
	if err := json.Unmarshal(versionOut, &fingerprint); err != nil || len(fingerprint["catalog_digest"]) != 64 {
		t.Fatalf("embedded catalog version: %s %v", versionOut, err)
	}
	prefix := filepath.Join(dir, "prefix")
	state := filepath.Join(dir, "state")
	cmd := exec.Command(binary, "install", "--no-start", "--prefix", prefix, "--state-dir", state)
	// No interpreter or service manager is discoverable, and every configuration path
	// belongs to this fixture. This checks the actual installation command.
	env := []string{}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key != "HOME" && key != "PATH" && !strings.HasPrefix(key, "XDG_") && key != "CLAUDE_CONFIG_DIR" && key != "CODEX_HOME" && key != "GROK_HOME" {
			env = append(env, entry)
		}
	}
	cmd.Env = append(env, "HOME="+dir, "PATH="+filepath.Join(dir, "empty-path"), "XDG_DATA_HOME="+filepath.Join(dir, "data"), "XDG_CONFIG_HOME="+filepath.Join(dir, "config"), "XDG_STATE_HOME="+filepath.Join(dir, "states"), "GROK_HOME="+filepath.Join(dir, "grok"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install with no Python: %v\n%s", err, out)
	}
	var report map[string]any
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatal(err)
	}
	if report["ok"] != true {
		t.Fatalf("install report: %s", out)
	}
	installedVersion := exec.Command(filepath.Join(prefix, "bin/koinon"), "version")
	installedVersion.Dir = version.Dir
	installedOut, err := installedVersion.Output()
	if err != nil || string(installedOut) != string(versionOut) {
		t.Fatalf("installed catalog needs checkout/files: %v %s", err, installedOut)
	}
	if _, err := os.Stat(filepath.Join(prefix, "bin/koinon")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(state, "state.sqlite3")); !os.IsNotExist(err) {
		t.Fatalf("staged install unexpectedly ran a daemon: %v", err)
	}
}

// TestNativeScope runs the actual workflow classifier, including a rename that would
// otherwise hide a deleted runtime path. Required jobs still run for exempt changes.
func TestNativeScope(t *testing.T) {
	workflow := read(t, ".github/workflows/native-go-lifecycle.yml")
	match := regexp.MustCompile(`(?s)run: \|\n(.*?)\n      - if:`).FindStringSubmatch(workflow)
	if len(match) != 2 {
		t.Fatal("no native scope script")
	}
	script := strings.ReplaceAll(match[1], "          ", "")
	for _, scenario := range []string{"skill", "skill-and-readme", "rename-runtime", "plan"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			git := func(args ...string) string {
				command := exec.Command("git", append([]string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
				command.Dir = dir
				out, err := command.CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v %s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			git("init", "-q")
			os.WriteFile(filepath.Join(dir, "runtime.go"), []byte("package runtime\n"), 0600)
			os.WriteFile(filepath.Join(dir, "README.md"), []byte("base\n"), 0600)
			git("add", "-A")
			git("commit", "-qm", "base")
			base := git("rev-parse", "HEAD")
			os.MkdirAll(filepath.Join(dir, "agents/skills/x"), 0700)
			os.WriteFile(filepath.Join(dir, "agents/skills/x/SKILL.md"), []byte("skill\n"), 0600)
			if scenario == "plan" {
				os.Remove(filepath.Join(dir, "agents/skills/x/SKILL.md"))
				os.MkdirAll(filepath.Join(dir, "docs/sprints/x"), 0700)
				os.WriteFile(filepath.Join(dir, "docs/sprints/x/decision.md"), []byte("plan\n"), 0600)
			}
			if scenario == "skill-and-readme" {
				os.WriteFile(filepath.Join(dir, "README.md"), []byte("changed\n"), 0600)
			}
			if scenario == "rename-runtime" {
				git("mv", "runtime.go", "agents/runtime.go")
			}
			git("add", "-A")
			git("commit", "-qm", "change")
			output := filepath.Join(dir, "output")
			command := exec.Command("bash", "-c", script)
			command.Dir = dir
			command.Env = append(os.Environ(), "BASE="+base, "HEAD=HEAD", "GITHUB_OUTPUT="+output)
			if out, err := command.CombinedOutput(); err != nil {
				t.Fatalf("scope: %v %s", err, out)
			}
			out, _ := os.ReadFile(output)
			exempt := strings.Contains(string(out), "exempt=true")
			if exempt != (scenario == "plan") {
				t.Fatalf("%s exempt=%v", scenario, exempt)
			}
		})
	}
}

// TestRepositorySetup captures the actual settings payloads with a fake gh and no
// interpreter on PATH. It never contacts GitHub or changes the real checkout config.
func TestRepositorySetup(t *testing.T) {
	dir := t.TempDir()
	tools := filepath.Join(dir, "tools")
	os.Mkdir(tools, 0700)
	for _, name := range []string{"git", "cat"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(tools, name)); err != nil {
			t.Fatal(err)
		}
	}
	gh := `#!/bin/sh
case "$*" in
 *--input*)
  for arg do case "$arg" in repos/*/rulesets/*) endpoint=${arg##*/};; esac; done
  cat > "$RECORD_DIR/$endpoint.json" ;;
 *--jq*)
  case "$*" in *"develop branch policy"*) echo 1;; *) echo 2;; esac ;;
 *rulesets*) echo '[{"id":1,"name":"develop branch policy"},{"id":2,"name":"main branch policy"}]' ;;
esac
`
	os.WriteFile(filepath.Join(tools, "gh"), []byte(gh), 0700)
	init := exec.Command("git", "init", "-q", dir)
	if out, err := init.CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(bash, filepath.Join(root(t), "scripts/setup-repo.sh"), "fixture/project")
	command.Dir = dir
	env := []string{}
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "PATH=") {
			env = append(env, entry)
		}
	}
	command.Env = append(env, "PATH="+tools, "RECORD_DIR="+dir)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("setup: %v %s", err, out)
	}
	for id, branch := range map[string]string{"1": "develop", "2": "main"} {
		data, err := os.ReadFile(filepath.Join(dir, id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var policy struct {
			Name        string `json:"name"`
			Enforcement string `json:"enforcement"`
			Rules       []struct {
				Type       string `json:"type"`
				Parameters struct {
					Checks []struct {
						Context string `json:"context"`
					} `json:"required_status_checks"`
					Methods []string `json:"allowed_merge_methods"`
					Strict  bool     `json:"strict_required_status_checks_policy"`
				} `json:"parameters"`
			} `json:"rules"`
		}
		if err := json.Unmarshal(data, &policy); err != nil {
			t.Fatal(err)
		}
		if policy.Name != branch+" branch policy" || policy.Enforcement != "active" {
			t.Fatalf("invalid policy: %s", data)
		}
		checks := map[string]bool{}
		rules := map[string]bool{}
		for _, rule := range policy.Rules {
			rules[rule.Type] = true
			for _, check := range rule.Parameters.Checks {
				checks[check.Context] = true
			}
			// develop must be up to date; main takes merge commits of tested develop heads.
			if rule.Type == "required_status_checks" && rule.Parameters.Strict != (branch == "develop") {
				t.Errorf("%s: strict required checks = %v", branch, rule.Parameters.Strict)
			}
			if rule.Type == "pull_request" {
				method := "squash"
				if branch == "main" {
					method = "merge"
				}
				if len(rule.Parameters.Methods) != 1 || rule.Parameters.Methods[0] != method {
					t.Error("wrong merge policy")
				}
			}
		}
		required := []string{"go (ubuntu-latest)", "go (macos-latest)", "go-lifecycle (ubuntu-latest, systemd)", "go-lifecycle (macos-latest, launchd)"}
		// develop also requires the reviewer's sign-offs on the head, the pull request text
		// check (#536), the author's passing preflight and the maintainer's board approval
		// (WDR 004, Decision 8); main takes develop heads.
		if branch == "develop" {
			required = append(required, "peer-review", "refusal-review", "decision-citations", "preflight", "board-verdict")
		}
		for _, name := range required {
			if !checks[name] {
				t.Errorf("missing required check %s", name)
			}
		}
		if len(checks) != len(required) || !rules["non_fast_forward"] || !rules["deletion"] || !rules["pull_request"] {
			t.Fatalf("protection changed: %s", data)
		}
	}
}

// TestHomebrewFormula renders the tap formula from synthetic checksums, as the release
// workflow does on a tag, and checks the refusals that keep a broken formula out of the tap.
func TestHomebrewFormula(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root(t), "scripts/homebrew-formula.sh")
	dir := t.TempDir()
	targets := []string{"koinon-darwin-arm64", "koinon-darwin-amd64", "koinon-linux-arm64", "koinon-linux-amd64"}
	var sums strings.Builder
	for i, name := range targets {
		sums.WriteString(strings.Repeat(string(rune('a'+i)), 64) + "  " + name + "\n")
	}
	full := filepath.Join(dir, "SHA256SUMS")
	os.WriteFile(full, []byte(sums.String()), 0600)
	out, err := exec.Command(bash, script, "v1.2.3", full).CombinedOutput()
	if err != nil {
		t.Fatalf("render: %v %s", err, out)
	}
	formula := string(out)
	for i, name := range targets {
		for _, want := range []string{
			`url "https://github.com/rwcii/koinon/releases/download/v1.2.3/` + name + `"`,
			`sha256 "` + strings.Repeat(string(rune('a'+i)), 64) + `"`,
		} {
			if !strings.Contains(formula, want) {
				t.Errorf("formula lacks %s", want)
			}
		}
	}
	if strings.Contains(formula, "\n  version ") {
		t.Error("an explicit version is redundant with the URL and fails brew audit --strict")
	}
	for _, want := range []string{`license "MIT"`, `=> "koinon"`, `#{bin}/koinon version`} {
		if !strings.Contains(formula, want) {
			t.Errorf("formula lacks %s", want)
		}
	}
	// The caveats give each command on its own line, and the --system step only on macOS (#483).
	// They show koinon install --plan, run with the person's PATH, or the fixed steps when it
	// fails (#551). The plan's steps and the fixed steps alike come after the action line, and
	// a koinon install step says what it does (PDR 003, Decision 6; #618).
	caveats, _, _ := strings.Cut(formula[strings.Index(formula, "  def caveats\n"):], "\n  end\n")
	general, mac, _ := strings.Cut(caveats, "      if OS.mac?\n")
	for _, want := range []string{`ENV.fetch("HOMEBREW_PATH", ENV.fetch("PATH", ""))`, `"#{opt_bin}/koinon", "install", "--plan")`,
		"out if status.success? && !out.strip.empty?", "rescue StandardError",
		"\n    action = \"ACTION REQUIRED: to finish the Koinon installation, run these commands, in order:\\n\"\n",
		"\n    about = \"koinon install starts the daemon; at a terminal it offers to set up each agent it finds.\\n\"\n",
		"\n      steps = action + plan.lines.map { |line| \"  #{line}\" }.join\n" +
			"      steps += about if plan.lines.any? { |line| line.split[1] == \"install\" }\n",
		"\n      fixed = action + <<~EOS.gsub(/^/, \"  \")\n        #{opt_bin}/koinon install\n        #{opt_bin}/koinon maintainer secret set\n      EOS\n      fixed += about + <<~EOS\n",
		"\n          #{opt_bin}/koinon install --agent claude\n          #{opt_bin}/koinon install --agent codex\n" +
			"          #{opt_bin}/koinon install --agent agy\n          #{opt_bin}/koinon install --agent opencode\n" +
			"          #{opt_bin}/koinon install --agent grok\n"} {
		if !strings.Contains(general, want) {
			t.Errorf("caveats lack %q", want)
		}
	}
	// The recheck follows the plan's steps and the fixed steps alike; a current installation,
	// in the sentence that koinon install --plan prints, shows that sentence and that no action
	// is required (#561, #618).
	for _, want := range []string{"\n    unless done\n      text += <<~EOS\n        Then make sure that no step is left:\n          #{opt_bin}/koinon install --plan\n",
		"\n      To upgrade Koinon later:\n",
		"\n        brew update\n        brew upgrade koinon\n        koinon version\n",
		"restarts\n      on the newly linked binary", "ends the dashboard login", "\n        koinon dashboard\n"} {
		if !strings.Contains(mac, want) {
			t.Errorf("caveats lack %q after the fixed steps", want)
		}
	}
	for _, want := range []string{"\n    current = " + strconv.Quote(install.Current) + "\n    done = plan&.strip == current\n    text = if done\n      \"#{current} No action is required.\\n\"\n    elsif plan\n"} {
		if !strings.Contains(general, want) {
			t.Errorf("caveats lack %q", want)
		}
	}
	if strings.Contains(caveats, "v0.3.0") {
		t.Error("the plan finds a v0.3.0-era copy; the caveats do not list it")
	}
	if strings.Contains(general, "--system") || !strings.Contains(mac, "\n            #{opt_bin}/koinon install --system\n") {
		t.Errorf("the --system step must be only in the OS.mac? branch:\n%s", caveats)
	}
	for _, line := range strings.Split(caveats, "\n") {
		text := strings.TrimSpace(line)
		if strings.Contains(text, "#{opt_bin}") && !strings.HasPrefix(text, "#{opt_bin}/koinon ") && !strings.HasPrefix(text, `"#{opt_bin}/koinon", `) {
			t.Errorf("caveats line mixes prose and the opt_bin path: %q", line)
		}
	}
	if strings.Contains(formula, "bottle do") {
		t.Error("a list without bottles gave a bottle block")
	}
	if strings.Contains(formula, "service do") {
		t.Error("the formula must not define a brew service; koinon install manages the service")
	}
	partial := filepath.Join(dir, "partial")
	os.WriteFile(partial, []byte(strings.SplitAfter(sums.String(), "\n")[0]), 0600)
	for _, args := range [][]string{{"1.2.3", full}, {"v1.2", full}, {"v1.2.3", partial}} {
		if out, err := exec.Command(bash, script, args[0], args[1]).CombinedOutput(); err == nil {
			t.Errorf("%v accepted: %s", args, out)
		}
	}
	workflow := read(t, ".github/workflows/release.yml")
	publish, _, _ := strings.Cut(workflow[strings.Index(workflow, "\n  publish:"):], "\n  homebrew:")
	for _, want := range []string{"uses: actions/checkout@v4", `--force origin "+refs/tags/$GITHUB_REF_NAME:refs/tags/$GITHUB_REF_NAME"`, "--notes-from-tag"} {
		if !strings.Contains(publish, want) {
			t.Errorf("release publish job lacks %s", want)
		}
	}
	for _, want := range []string{"homebrew:", "needs: publish", "scripts/homebrew-formula.sh \"$GITHUB_REF_NAME\" dist/SHA256SUMS", "secrets.HOMEBREW_TAP_DEPLOY_KEY", "rwcii/homebrew-koinon",
		// The skills archive is in dist before its checksum line is written (#732).
		"go run ./scripts/skills-archive dist/koinon-skills.tar.gz\n          (cd dist && sha256sum koinon-* > SHA256SUMS)"} {
		if !strings.Contains(workflow, want) {
			t.Errorf("release workflow lacks %s", want)
		}
	}
}

// The release's Homebrew bottles hold the binary where Homebrew pours it, and the formula
// pours them, so Apple Silicon and Linux install without developer tools (#384).
func TestHomebrewBottles(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	tags := map[string]string{"darwin-arm64": "arm64_monterey", "darwin-amd64": "monterey", "linux-arm64": "arm64_linux", "linux-amd64": "x86_64_linux"}
	for platform := range tags {
		os.WriteFile(filepath.Join(dir, "koinon-"+platform), []byte("binary "+platform), 0600)
	}
	if out, err := exec.Command(bash, filepath.Join(root(t), "scripts/homebrew-bottles.sh"), "v1.2.3", dir).CombinedOutput(); err != nil {
		t.Fatalf("bottles: %v %s", err, out)
	}
	var sums strings.Builder
	digests := map[string]string{}
	for platform, tag := range tags {
		name := "koinon-1.2.3." + tag + ".bottle.tar.gz"
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		zr, err := gzip.NewReader(strings.NewReader(string(data)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		files := map[string]string{}
		tr := tar.NewReader(zr)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if h.Typeflag == tar.TypeReg {
				body, _ := io.ReadAll(tr)
				files[h.Name] = string(body)
				if h.Mode&0777 != 0755 {
					t.Errorf("%s: %s mode %o", name, h.Name, h.Mode)
				}
			}
		}
		if len(files) != 1 || files["koinon/1.2.3/bin/koinon"] != "binary "+platform {
			t.Errorf("%s holds %v", name, files)
		}
		sum := sha256.Sum256(data)
		digests[tag] = hex.EncodeToString(sum[:])
		sums.WriteString(digests[tag] + "  " + name + "\n")
		bsum := sha256.Sum256([]byte("binary " + platform))
		sums.WriteString(hex.EncodeToString(bsum[:]) + "  koinon-" + platform + "\n")
	}
	list := filepath.Join(dir, "SHA256SUMS")
	os.WriteFile(list, []byte(sums.String()), 0600)
	script := filepath.Join(root(t), "scripts/homebrew-formula.sh")
	for _, c := range []struct{ root, want string }{
		{"", "https://github.com/rwcii/koinon/releases/download/v1.2.3"},
		{"file:///tmp/dist", "file:///tmp/dist"},
	} {
		args := []string{script, "v1.2.3", list}
		if c.root != "" {
			args = append(args, c.root)
		}
		out, err := exec.Command(bash, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("formula: %v %s", err, out)
		}
		formula := string(out)
		if !strings.Contains(formula, "  bottle do\n    root_url \""+c.want+"\"\n") {
			t.Errorf("formula lacks the bottle root %s:\n%s", c.want, formula)
		}
		for tag, digest := range digests {
			if want := "sha256 cellar: :any_skip_relocation, " + tag + ": \"" + digest + "\""; !strings.Contains(formula, want) {
				t.Errorf("formula lacks %s", want)
			}
		}
	}
	// A list with only some of the bottles is refused.
	partial := filepath.Join(dir, "partial")
	os.WriteFile(partial, []byte(strings.Replace(sums.String(), "koinon-1.2.3.x86_64_linux", "other", 1)), 0600)
	if out, err := exec.Command(bash, script, "v1.2.3", partial).CombinedOutput(); err == nil {
		t.Errorf("partial bottles accepted: %s", out)
	}
	workflow := read(t, ".github/workflows/release.yml")
	// The bottles, then the skills archive (#732), are in dist before the checksums are written.
	for _, want := range []string{"scripts/homebrew-bottles.sh \"$bottles\" dist\n          # The skills of this release for a computer with no Koinon (scripts/install-skills.sh).\n          go run ./scripts/skills-archive dist/koinon-skills.tar.gz\n          (cd dist && sha256sum koinon-* > SHA256SUMS)",
		"homebrew-check:", "needs: [build, homebrew-check]", `"file://$PWD/dist"`, "poured_from_bottle == true"} {
		if !strings.Contains(workflow, want) {
			t.Errorf("release workflow lacks %s", want)
		}
	}
}

// The managed cycle picks up through Koinon's own koinon-pickup skill (#406): the documents
// and the installed guide name it, and none describes the retired per-session loader.
func TestPickupSkillDocumented(t *testing.T) {
	for _, name := range []string{"docs/USAGE.md", "docs/INSTALL.md", "PROTOCOL.md", "internal/setup/guide.go",
		"docs/product/pdr/006-context-monitoring-managed-handoffs.md", "docs/product/pdr/008-portable-skills-explicit-adoption.md"} {
		data, err := os.ReadFile(filepath.Join(root(t), name))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Join(strings.Fields(string(data)), " ")
		if !strings.Contains(text, "koinon-pickup") {
			t.Errorf("%s does not name koinon-pickup", name)
		}
		for _, stale := range []string{"pickup loader", "adds `--add-dir`", "a bare `/pickup`", "a bare $pickup", "cycle/claude-loader/"} {
			if strings.Contains(text, stale) {
				t.Errorf("%s still says %q", name, stale)
			}
		}
	}
}

// The holder choice has a command-line path (#398): the usage text and the documents name
// koinon participant holder, and none says that only the dashboard lifts a fence.
func TestParticipantHolderCommandDocumented(t *testing.T) {
	for _, name := range []string{"cmd/koinon/main.go", "docs/USAGE.md", "docs/INSTALL.md", "PROTOCOL.md", "internal/setup/guide.go"} {
		data, err := os.ReadFile(filepath.Join(root(t), name))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Join(strings.Fields(string(data)), " ")
		if !strings.Contains(text, "koinon participant holder") {
			t.Errorf("%s does not name koinon participant holder", name)
		}
		for _, stale := range []string{"only **Make holder** lifts", "only the maintainer's Make holder choice", "Only the dashboard lifts a fence"} {
			if strings.Contains(text, stale) {
				t.Errorf("%s still says %q", name, stale)
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(root(t), "cmd/koinon/main.go")); err != nil || !strings.Contains(string(data), "koinon participant list") {
		t.Errorf("usage lacks koinon participant list: %v", err)
	}
}

// The cleanup commands (#388) are in the usage text, USAGE.md and PROTOCOL.md, and none of
// them says that only the dashboard purges.
func TestCleanupCommandsDocumented(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root(t), name))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(strings.Fields(string(data)), " ")
	}
	commands := []string{"koinon sessions list", "koinon sessions purge", "koinon sessions unpurge", "koinon inbox clear",
		"koinon maintenance sweep", "koinon claims release", "koinon rooms prune", "koinon rooms delete"}
	for _, name := range []string{"cmd/koinon/main.go", "docs/USAGE.md"} {
		text := read(name)
		for _, command := range commands {
			if !strings.Contains(text, command) {
				t.Errorf("%s does not name %s", name, command)
			}
		}
	}
	protocol := read("PROTOCOL.md")
	for _, route := range []string{"/v1/cleanup/sessions", "/v1/cleanup/claims", "/v1/cleanup/rooms", "/v1/rooms/delete", "/v1/maintenance/sweep", "`bulk`", "`room-delete`"} {
		if !strings.Contains(protocol, route) {
			t.Errorf("PROTOCOL.md does not describe %s", route)
		}
	}
	for _, name := range []string{"docs/INSTALL.md", "docs/product/pdr/003-runtime-installation-and-recovery.md"} {
		if strings.Contains(read(name), "purge mark in the dashboard.") || strings.Contains(read(name), "the dashboard's purge deletes one marked session") {
			t.Errorf("%s still says that only the dashboard purges", name)
		}
	}
}
