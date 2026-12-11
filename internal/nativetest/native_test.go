//go:build native

// Package nativetest runs the Go daemon's installation, upgrade and removal under the
// host's real user service manager: systemd on Ubuntu, launchd on macOS (sprint chunk
// 11, workflow native-go-lifecycle.yml). It changes the account's services, so it runs
// only on a disposable CI runner, with KOINON_NATIVE_JOB=1 and `go test -tags native`.
// The upgrades start from the pinned Python main release and the current Go main release
// (v0.13.11), taken by `git archive` from history (never from this checkout's Python code),
// and from the committed fixture trees.
package nativetest

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/legacy"
	"github.com/rwcii/koinon/internal/library"
	"github.com/rwcii/koinon/internal/platform"
)

// baseline is the Python main release that the upgrade from Python starts from.
const baseline = "3d60c73c88f3110ca4bc91a9a0cc7e16f7daf827"

// goRelease is the commit of the current main release, goReleaseVersion, that a Go upgrade
// starts from, and goReleaseSchema its state schema.
const (
	goRelease        = "14f642ec6c617b26c45ed8e7d963347b3718bc0c"
	goReleaseVersion = "v0.13.11"
	goReleaseSchema  = 43
)

var binary string

func TestMain(m *testing.M) {
	if os.Getenv("KOINON_NATIVE_JOB") != "1" {
		fmt.Println("skipped: the native tests change this account's services; set KOINON_NATIVE_JOB=1 on a disposable runner")
		os.Exit(0)
	}
	dir, err := os.MkdirTemp("", "koinon-native-bin-")
	if err != nil {
		panic(err)
	}
	binary = filepath.Join(dir, "koinon")
	build := exec.Command("go", "build", "-o", binary, "../../cmd/koinon")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func koinon(t *testing.T, args ...string) (map[string]any, error) {
	t.Helper()
	return koinonAt(t, binary, args...)
}

// koinonAt runs one command of the koinon executable at path.
func koinonAt(t *testing.T, path string, args ...string) (map[string]any, error) {
	t.Helper()
	cmd := exec.Command(path, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var result map[string]any
	json.Unmarshal(stdout.Bytes(), &result)
	if err != nil {
		return result, fmt.Errorf("koinon %s: %v\n%s%s", strings.Join(args, " "), err, stdout.String(), stderr.String())
	}
	return result, nil
}

func must(t *testing.T, args ...string) map[string]any {
	t.Helper()
	result, err := koinon(t, args...)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func services(t *testing.T) platform.Services {
	t.Helper()
	s, err := platform.NewServices()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// daemonPID is the running daemon's process ID under the manager, or 0.
func daemonPID(t *testing.T) int {
	t.Helper()
	s := services(t)
	if s.Backend == "launchd" {
		out, _ := exec.Command("launchctl", "print", "gui/"+strconv.Itoa(s.UID)+"/"+platform.DaemonLabel).CombinedOutput()
		if m := regexp.MustCompile(`(?m)^\s*pid = (\d+)`).FindSubmatch(out); m != nil {
			pid, _ := strconv.Atoi(string(m[1]))
			return pid
		}
		return 0
	}
	out, _ := exec.Command("systemctl", "--user", "show", "-p", "MainPID", "--value", platform.DaemonUnit).Output()
	pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return pid
}

// tempDir is a resolved temporary directory: macOS's /var is a symlink to /private/var,
// and the main release refuses a state path that passes through a symlink.
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func waitFor(t *testing.T, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func status(state string) bool {
	secret, err := core.ReadSecret(state)
	if err != nil {
		return false
	}
	_, err = core.GetStatus(context.Background(), "127.0.0.1:47671", secret)
	return err == nil
}

func call(t *testing.T, state, path string, body any) map[string]any {
	t.Helper()
	secret, err := core.ReadSecret(state)
	if err != nil {
		t.Fatal(err)
	}
	data, err := core.Call(context.Background(), "127.0.0.1:47671", secret, path, body)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	var result map[string]any
	json.Unmarshal(data, &result)
	return result
}

func gitRepo(t *testing.T, dir string) string {
	t.Helper()
	for _, args := range [][]string{{"init", "-q", dir}, {"-C", dir, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "--allow-empty", "-qm", "fixture"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	common, err := filepath.EvalSymlinks(filepath.Join(dir, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	return common
}

// installWithoutPython runs the real fresh install with only the service manager on
// PATH. The installed daemon is addressed by its absolute path; no Python interpreter
// or shell fallback can be discovered by this command.
func installWithoutPython(t *testing.T, prefix, state string) map[string]any {
	t.Helper()
	manager := "systemctl"
	if runtime.GOOS == "darwin" {
		manager = "launchctl"
	}
	path, err := exec.LookPath(manager)
	if err != nil {
		t.Fatal(err)
	}
	tools := t.TempDir()
	if err := os.Symlink(path, filepath.Join(tools, manager)); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "install", "--prefix", prefix, "--state-dir", state)
	env := []string{}
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "PATH=") {
			env = append(env, entry)
		}
	}
	cmd.Env = append(env, "PATH="+tools)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install without Python: %v\n%s", err, out)
	}
	var report map[string]any
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatal(err)
	}
	return report
}

// installedCatalog verifies that install/upgrade ships the complete embedded catalog in
// one executable and applies no recommendation beside it. Runs only in guarded CI.
func installedCatalog(t *testing.T, prefix string) {
	t.Helper()
	expected, err := library.Embedded("dev")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(prefix, "bin", "koinon"), "version")
	cmd.Dir = t.TempDir()
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var version map[string]string
	if err := json.Unmarshal(out, &version); err != nil || version["catalog_digest"] != expected.Digest {
		t.Fatalf("installed catalog without checkout: %v %s", err, out)
	}
	for _, relative := range []string{"agents/skills", ".koinon/skills", ".claude/skills", ".codex/skills", ".agents/skills", ".opencode/commands"} {
		if _, err := os.Lstat(filepath.Join(prefix, relative)); !os.IsNotExist(err) {
			t.Fatalf("install/upgrade applied catalog item %s: %v", relative, err)
		}
	}
}

// installedPickupSkills checks the managed cycle's koinon-pickup skill that install writes for
// the person who runs it (#406), under the Claude Code configuration root and in
// ~/.agents/skills for Codex, or that uninstall removed. Runs only in guarded CI.
func installedPickupSkills(t *testing.T, present bool) {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	claude := os.Getenv("CLAUDE_CONFIG_DIR")
	if claude == "" {
		claude = filepath.Join(home, ".claude")
	}
	for _, path := range []string{core.ClaudePickupSkillPath(claude), core.CodexPickupSkillPath(home)} {
		data, err := os.ReadFile(path)
		if present && (err != nil || !bytes.Equal(data, core.PickupSkill())) || !present && !os.IsNotExist(err) {
			t.Fatalf("pickup skill %s (want present %v): %v %q", path, present, err, data)
		}
	}
}

// TestGoLifecycle installs, starts, kills, uninstalls and reinstalls the daemon; the
// state survives the uninstall.
func TestGoLifecycle(t *testing.T) {
	dir := tempDir(t)
	prefix, state := filepath.Join(dir, "prefix space"), filepath.Join(dir, "state")
	report := installWithoutPython(t, prefix, state)
	installedCatalog(t, prefix)
	installedPickupSkills(t, true)
	if report["service"] != "running" {
		t.Fatalf("install %v", report)
	}
	defer koinon(t, "uninstall", "--prefix", prefix, "--state-dir", state)
	repo := filepath.Join(dir, "repo")
	gitRepo(t, repo)
	if _, err := koinon(t, "register", "--as", "deepseek:native-lifecycle", "--repository", repo, "--directory", repo, "--dsh-url", "http://127.0.0.1:9",
		"--dsh-credentials", filepath.Join(dir, "none"), "--state-dir", state); err != nil {
		// Runner evidence is distinct from the daemon's own PATH and timeout category.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		started := time.Now()
		cmd := exec.CommandContext(ctx, "git", "-C", repo, "rev-parse", "--git-common-dir")
		cmd.Env = core.CleanGitEnvironment()
		_, gitErr := cmd.Output()
		elapsed := time.Since(started)
		cancel()
		_, lookupErr := exec.LookPath("git")
		_, statusErr := koinon(t, "status", "--state-dir", state)
		t.Logf("runner Git available=%t discovery_success=%t elapsed=%s daemon_status_success=%t",
			lookupErr == nil, gitErr == nil, elapsed, statusErr == nil)
		t.Fatal(err)
	}
	before := daemonPID(t)
	if before == 0 {
		t.Fatal("no daemon process under the manager")
	}
	if err := exec.Command("kill", "-KILL", strconv.Itoa(before)).Run(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the manager to restart the daemon", func() bool {
		pid := daemonPID(t)
		return pid != 0 && pid != before && status(state)
	})
	lifecycleLogAndLockWait(t, state)
	must(t, "uninstall", "--prefix", prefix, "--state-dir", state)
	if _, err := os.Stat(services(t).DaemonArtifact()); !os.IsNotExist(err) {
		t.Fatalf("artifact left after uninstall: %v", err)
	}
	if status(state) {
		t.Fatal("the daemon still answers after uninstall")
	}
	if _, err := os.Stat(filepath.Join(state, "state.sqlite3")); err != nil {
		t.Fatalf("uninstall removed the state: %v", err)
	}
	installedPickupSkills(t, false)
	must(t, "install", "--prefix", prefix, "--state-dir", state)
	installedPickupSkills(t, true)
	secret, err := core.ReadSecret(state)
	if err != nil {
		t.Fatal(err)
	}
	data, err := core.GetStatus(context.Background(), "127.0.0.1:47671", secret)
	var health struct {
		Sessions map[string]float64 `json:"sessions"`
	}
	if err != nil || json.Unmarshal(data, &health) != nil || health.Sessions["total"] != 1 {
		t.Fatalf("state lost across reinstall: %s %v", data, err)
	}
}

// lifecycleLogAndLockWait checks the service arguments of #283 on the real manager: the
// artifact passes --lock-wait, a second daemon waits and then exits with status 0, and the
// launchd agent's log file holds a start line.
func lifecycleLogAndLockWait(t *testing.T, state string) {
	t.Helper()
	s := services(t)
	artifact, err := os.ReadFile(s.DaemonArtifact())
	if err != nil || !bytes.Contains(artifact, []byte("--lock-wait")) {
		t.Fatalf("service artifact without --lock-wait: %v\n%s", err, artifact)
	}
	cmd := exec.Command(binary, "serve", "--state-dir", state, "--lock-wait", "3s")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil || !strings.Contains(stderr.String(), `"reason":"lock_held"`) {
		t.Fatalf("second daemon: %v\n%s", err, stderr.String())
	}
	if !status(state) {
		t.Fatal("the running daemon stopped answering")
	}
	if s.Backend == "launchd" {
		waitFor(t, "the daemon log's start line", func() bool {
			data, err := os.ReadFile(s.DaemonLog())
			return err == nil && bytes.Contains(data, []byte(`"event":"start"`))
		})
	}
}

// extract writes the pinned Python main release from Git history into dir.
func extract(t *testing.T, dir string) {
	t.Helper()
	extractCommit(t, baseline, dir)
}

// extractCommit writes commit from Git history into dir.
func extractCommit(t *testing.T, commit, dir string) {
	t.Helper()
	out, err := exec.Command("git", "-C", "../..", "archive", commit).Output()
	if err != nil {
		t.Fatalf("git archive %s (the workflow needs fetch-depth 0): %v", commit, err)
	}
	r := tar.NewReader(bytes.NewReader(out))
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(dir, h.Name)
		switch h.Typeflag {
		case tar.TypeDir:
			os.MkdirAll(target, 0700)
		case tar.TypeReg:
			os.MkdirAll(filepath.Dir(target), 0700)
			data, _ := io.ReadAll(r)
			os.WriteFile(target, data, os.FileMode(h.Mode)&0700)
		}
	}
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0700)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), data, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
}

type pythonRelease struct {
	t                   *testing.T
	source, prefix      string
	state, repo, claude string
	env                 []string
}

func (p pythonRelease) run(args ...string) (string, error) {
	cmd := exec.Command("python3", args...)
	cmd.Env = p.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (p pythonRelease) must(args ...string) string {
	p.t.Helper()
	out, err := p.run(args...)
	if err != nil {
		p.t.Fatalf("python3 %v: %v\n%s", args, err, out)
	}
	return out
}

// managerReady waits until the systemd user manager answers on its D-Bus interface, which
// the main release reads through busctl; systemctl can answer earlier, over the manager's
// private socket. launchd needs no wait.
func managerReady(t *testing.T) {
	t.Helper()
	if services(t).Backend != "systemd" {
		return
	}
	waitFor(t, "the systemd user manager's D-Bus interface", func() bool {
		return exec.Command("busctl", "--user", "--auto-start=no", "get-property", "org.freedesktop.systemd1",
			"/org/freedesktop/systemd1", "org.freedesktop.systemd1.Manager", "Version").Run() == nil
	})
}

// managerState describes the user manager for a failure report.
func managerState() string {
	var b strings.Builder
	for _, argv := range [][]string{{"busctl", "--user", "--auto-start=no", "get-property", "org.freedesktop.systemd1",
		"/org/freedesktop/systemd1", "org.freedesktop.systemd1.Manager", "Version"}, {"systemctl", "--user", "--no-pager", "list-units", "koinon*"}} {
		out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
		fmt.Fprintf(&b, "$ %s\n%s(%v)\n", strings.Join(argv, " "), out, err)
	}
	return b.String()
}

// TestUpgradeFromMain installs the main release with a running memory service, adds the
// committed fixture inboxes and stores, and upgrades: a racing Python start is refused
// by the marker, a failure before the swap restores Python, a failure after it resumes,
// and the imported state reads back through the Go daemon.
func TestUpgradeFromMain(t *testing.T) {
	dir := tempDir(t)
	p := pythonRelease{t: t, source: filepath.Join(dir, "main-release"), prefix: filepath.Join(dir, "python prefix"),
		state: filepath.Join(dir, "python-state"), repo: filepath.Join(dir, "repo"), claude: filepath.Join(dir, "claude")}
	extract(t, p.source)
	gitRepo(t, p.repo)
	os.MkdirAll(p.claude, 0700)
	p.env = append(os.Environ(), "CLAUDE_CONFIG_DIR="+p.claude, "PYTHONDONTWRITEBYTECODE=1")
	backend := services(t).Backend
	managerReady(t)
	if out, err := p.run(filepath.Join(p.source, "scripts", "install.py"), "--configure-memory", "--repo", p.repo, "--prefix", p.prefix,
		"--state-dir", p.state, "--unit-dir", filepath.Join(dir, "legacy-units"), "--service-backend", backend); err != nil {
		t.Fatalf("main-release install: %v\n%s\n%s", err, out, managerState())
	}
	defer p.run(filepath.Join(p.prefix, "scripts", "uninstall.py"), "--prefix", p.prefix)
	p.must(filepath.Join(p.prefix, "memory.py"), "--state-dir", p.state, "--repo-path", p.repo, "--consumer", "native-fixture",
		"note", "A known entry written by the main release.")
	// The committed fixture inboxes and stores join the installation's state.
	fixture := filepath.Join(dir, "fixture")
	copyTree(t, "../importer/testdata/python-state", fixture)
	for _, part := range []string{"sessions", "memory"} {
		entries, _ := os.ReadDir(filepath.Join(fixture, "state", part))
		for _, e := range entries {
			copyTree(t, filepath.Join(fixture, "state", part, e.Name()), filepath.Join(p.state, part, e.Name()))
		}
	}
	var m struct {
		Repositories map[string]struct{ Path, Key string } `json:"repositories"`
		Threads      map[string]string                     `json:"threads"`
		Stores       map[string]map[string]any             `json:"stores"`
	}
	data, _ := os.ReadFile(filepath.Join(fixture, "fixture.json"))
	json.Unmarshal(data, &m)
	second := gitRepo(t, filepath.Join(dir, "second"))
	goPrefix, goState := filepath.Join(dir, "go prefix"), filepath.Join(dir, "go-state")
	args := []string{"upgrade", "--from-python", "--python-prefix", p.prefix, "--prefix", goPrefix, "--state-dir", goState}
	good := append(append([]string{}, args...), "--repository", m.Repositories["a"].Key+"="+second,
		"--repository", m.Repositories["b"].Key+"="+m.Repositories["b"].Path)
	defer koinon(t, "uninstall", "--prefix", goPrefix, "--state-dir", goState)

	original, _ := os.ReadFile(filepath.Join(p.prefix, "install.json"))
	// The marker makes the main release's own commands refuse.
	operation := filepath.Join(dir, "probe-operation")
	installed, err := legacy.ReadInstall(p.prefix)
	if err != nil || installed == nil {
		t.Fatalf("main-release install.json: %v", err)
	}
	expected, err := installed.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if err := legacy.PublishMarker(p.prefix, operation, strings.Repeat("ab", 32), expected); err != nil {
		t.Fatal(err)
	}
	if out, err := p.run(filepath.Join(p.prefix, "memory_service.py"), "ensure", "--prefix", p.prefix, "--repo", p.repo); err == nil {
		t.Fatalf("memory-service ensure ran under the marker:\n%s", out)
	}
	if out, err := p.run(filepath.Join(p.source, "scripts", "install.py"), "--configure-memory", "--repo", second, "--prefix", p.prefix,
		"--state-dir", p.state, "--service-backend", backend); err == nil {
		t.Fatalf("install ran under the marker:\n%s", out)
	}
	if err := legacy.RestoreRaw(p.prefix, operation, original); err != nil {
		t.Fatal(err)
	}

	// A failure before the swap: store b resolves to store a's repository.
	conflict := append(append([]string{}, args...), "--repository", m.Repositories["a"].Key+"="+second,
		"--repository", m.Repositories["b"].Key+"="+second)
	if _, err := koinon(t, conflict...); err == nil || !strings.Contains(err.Error(), "source_conflict") {
		t.Fatalf("conflicting upgrade: %v", err)
	}
	if after, _ := os.ReadFile(filepath.Join(p.prefix, "install.json")); !bytes.Equal(after, original) {
		t.Fatal("install.json was not restored after the failed attempt")
	}
	// The restored service needs a moment to start; its status answers once it runs.
	memory := ""
	waitFor(t, "the restored memory service", func() bool {
		memory, _ = p.run(filepath.Join(p.prefix, "memory_service.py"), "status", "--prefix", p.prefix, "--repo", p.repo)
		return strings.Contains(memory, `"running": true`)
	})
	p.must(filepath.Join(p.prefix, "memory.py"), "--state-dir", p.state, "--repo-path", p.repo, "--consumer", "native-fixture",
		"note", "Written after the restore.")

	// A failure after the swap: uninstall.py cannot run; the rerun resumes.
	if _, err := koinon(t, append(append([]string{}, good...), "--python", "/usr/bin/false")...); err == nil || !strings.Contains(err.Error(), "resume") {
		t.Fatalf("interrupted upgrade: %v", err)
	}
	// Crashed sessions left their control sockets, where the main release's own path
	// rule puts them; nothing listens on them, and uninstall.py takes each one for a
	// running session.
	var roots []string
	entries, _ := os.ReadDir(filepath.Join(fixture, "state", "sessions"))
	for _, e := range entries {
		home := filepath.Join(p.state, "sessions", e.Name())
		roots = append(roots, home, filepath.Join(home, "notifier"))
	}
	paths := p.must(append([]string{"-c", "import sys\nsys.path.insert(0, sys.argv[1])\nfrom koinon import platform_support\n" +
		"for root in sys.argv[2:]: print(platform_support.control_socket_path(root))", p.prefix}, roots...)...)
	sockets := strings.Split(strings.TrimSpace(paths), "\n")
	if len(sockets) != 4 {
		t.Fatalf("control socket paths %q", paths)
	}
	for _, path := range sockets {
		os.MkdirAll(filepath.Dir(path), 0700)
		l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		l.SetUnlinkOnClose(false)
		l.Close()
	}
	result := must(t, good...)
	if result["phase"] != "complete" {
		t.Fatalf("resumed upgrade %v", result)
	}
	if cleared, _ := result["cleared_endpoints"].([]any); len(cleared) != len(sockets) {
		t.Fatalf("cleared %v, planted %v", cleared, sockets)
	}
	for _, path := range sockets {
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("dead socket %s remains: %v", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(p.prefix, "install.json")); !os.IsNotExist(err) {
		t.Fatalf("the Python installation remains: %v", err)
	}
	waitFor(t, "the Go daemon", func() bool { return status(goState) })
	installedCatalog(t, goPrefix)

	// The imported state reads back through the daemon.
	// The session registers with its own launch, as koinon codex starts it.
	launch := call(t, goState, "/v1/launches", core.LaunchTarget{Family: "codex", Directory: filepath.Dir(second), CLI: "/synthetic/cli", HostPID: 4242})
	launchID, _ := launch["launch_id"].(string)
	reg := call(t, goState, "/v1/sessions/register", core.Registration{Family: "codex", ID: m.Threads["codex"], Repository: second, Directory: filepath.Dir(second),
		LaunchID: launchID, Ancestors: []int{4242}})
	if reg["ok"] != true {
		t.Fatalf("register %v", reg)
	}
	me := core.Key{Family: "codex", ID: m.Threads["codex"]}
	inbox := call(t, goState, "/v1/inbox/read", map[string]any{"caller": me, "after": 0, "limit": 10})
	if !strings.Contains(fmt.Sprint(inbox), "Fourth message, waiting.") {
		t.Fatalf("known message missing: %v", inbox)
	}
	work := call(t, goState, "/v1/work/work-get", map[string]any{"caller": me, "work_id": m.Stores["a"]["live_work"]})
	if !strings.Contains(fmt.Sprint(work), "#1: live claim") {
		t.Fatalf("known claim missing: %v", work)
	}
	must(t, "register", "--as", "deepseek:native-upgrade", "--repository", p.repo, "--directory", p.repo, "--dsh-url", "http://127.0.0.1:9",
		"--dsh-credentials", filepath.Join(dir, "none"), "--state-dir", goState)
	recall := must(t, "memory", "recall", "--as", "deepseek:native-upgrade", "--state-dir", goState, "known entry")
	if !strings.Contains(fmt.Sprint(recall), "A known entry written by the main release.") {
		t.Fatalf("known memory entry missing: %v", recall)
	}
	recall = must(t, "memory", "recall", "--as", "deepseek:native-upgrade", "--state-dir", goState, "after the restore")
	if !strings.Contains(fmt.Sprint(recall), "Written after the restore.") {
		t.Fatalf("an entry written after the restore was lost: %v", recall)
	}
	if runtime.GOOS == "darwin" && backend != "launchd" || runtime.GOOS == "linux" && backend != "systemd" {
		t.Fatalf("unexpected backend %s", backend)
	}
}
