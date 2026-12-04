package contributor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// skillBlock returns the first sh block after heading in a skill, with <agent-id> replaced.
func skillBlock(t *testing.T, skill, heading string) string {
	t.Helper()
	text := read(t, filepath.Join("agents", "skills", skill, "SKILL.md"))
	_, section, ok := strings.Cut(text, heading)
	if !ok {
		t.Fatalf("%s has no %q", skill, heading)
	}
	_, block, ok := strings.Cut(section, "```sh\n")
	if !ok {
		t.Fatalf("%s %q has no sh block", skill, heading)
	}
	block, _, _ = strings.Cut(block, "```")
	return strings.ReplaceAll(block, "<agent-id>", "claude")
}

// runBlock runs a block with bash -e in dir, with Git kept from looking above dir.
func runBlock(t *testing.T, block, dir string) string {
	t.Helper()
	cmd := exec.Command("bash", "-e", "-c", block)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir), "HOME="+t.TempDir(),
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("block exited: %v\n%s", err, out)
	}
	return string(out)
}

// The handoff and pickup skills' location blocks run under bash -e in a directory that is
// not a Git checkout, and in a repository (#485).
func TestHandoffLocationBlocksRun(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	write := skillBlock(t, "handoff", "## 2. Create and check the directory")
	find := skillBlock(t, "pickup", "## 2. Read the progress note, then find the newest handoff")
	plain, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(plain, "_handoff", "claude")
	if out := runBlock(t, write, plain); !strings.Contains(out, "ready: "+dir) || strings.Contains(out, "not ready") {
		t.Fatalf("outside Git: %s", out)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("directory: %v %v", info, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2026-10-26-010000.md"), []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := runBlock(t, find, plain); !strings.Contains(out, "newest handoff: "+filepath.Join(dir, "2026-10-26-010000.md")) {
		t.Fatalf("pickup outside Git: %s", out)
	}
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if out := runBlock(t, write, repo); !strings.Contains(out, "ready: "+filepath.Join(repo, "_handoff", "claude")) || strings.Contains(out, "not ready") {
		t.Fatalf("in a repository: %s", out)
	}
	if exclude, err := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude")); err != nil || !strings.Contains(string(exclude), "/_handoff/") {
		t.Fatalf("exclude: %q %v", exclude, err)
	}
}

// The handoff and pickup location blocks resolve core.worktree from the common directory so
// a submodule and a linked worktree of a submodule both write under the submodule checkout
// instead of the parent's .git/modules, while a plain linked worktree resolves to its main
// checkout (#831).
func TestHandoffLocationSubmoduleAndWorktrees(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	write := skillBlock(t, "handoff", "## 2. Create and check the directory")
	find := skillBlock(t, "pickup", "## 2. Read the progress note, then find the newest handoff")

	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"HOME="+base,
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_NOSYSTEM=1",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git -C %s %v: %v\n%s", dir, args, err, out)
		}
	}
	initCommit := func(dir string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		git(dir, "init", "-q")
		git(dir, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
			"-c", "commit.gpgsign=false", "commit", "--allow-empty", "-q", "-m", "init")
	}

	// Build a plain repo + linked worktree, and a parent repo + submodule + linked worktree of the submodule.
	plainRepo := filepath.Join(base, "plain")
	initCommit(plainRepo)
	plainWT := filepath.Join(base, "plain-wt")
	git(plainRepo, "worktree", "add", "-q", "--detach", plainWT)

	subOrigin := filepath.Join(base, "sub-origin")
	initCommit(subOrigin)
	parent := filepath.Join(base, "parent")
	initCommit(parent)
	git(parent, "-c", "protocol.file.allow=always", "submodule", "-q", "add", subOrigin, "sub")
	git(parent, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-q", "-m", "add submodule")

	sub := filepath.Join(parent, "sub")
	subWT := filepath.Join(base, "sub-wt")
	git(sub, "worktree", "add", "-q", "--detach", subWT)

	for _, tc := range []struct {
		name     string
		runDir   string
		wantRoot string
	}{
		{"submodule", sub, sub},
		{"submodule linked worktree", subWT, sub},
		{"plain linked worktree", plainWT, plainRepo},
		{"parent repository", parent, parent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantDir := filepath.Join(tc.wantRoot, "_handoff", "claude")
			out := runBlock(t, write, tc.runDir)
			if !strings.Contains(out, "ready: "+wantDir) || strings.Contains(out, "not ready") {
				t.Fatalf("handoff in %s: %s", tc.name, out)
			}
			snapshot := filepath.Join(wantDir, "2026-12-02-120000.md")
			if err := os.WriteFile(snapshot, []byte("synthetic"), 0o600); err != nil {
				t.Fatal(err)
			}
			out = runBlock(t, find, tc.runDir)
			if !strings.Contains(out, "newest handoff: "+snapshot) {
				t.Fatalf("pickup in %s: %s", tc.name, out)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(parent, ".git", "modules", "_handoff")); !os.IsNotExist(err) {
		t.Fatalf("submodule handoff leaked into parent .git/modules: err=%v", err)
	}

	t.Run("relative core.worktree with CDPATH", func(t *testing.T) {
		common := filepath.Join(base, "separate-git-dir")
		main := filepath.Join(common, "worktree")
		shadow := filepath.Join(base, "cdpath")
		for _, dir := range []string{main, filepath.Join(shadow, "worktree")} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		git(main, "init", "-q", "--separate-git-dir", common)
		git(common, "config", "--file", "config", "core.worktree", "worktree")
		git(main, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
			"-c", "commit.gpgsign=false", "commit", "--allow-empty", "-q", "-m", "init")
		linked := filepath.Join(base, "separate-linked")
		git(main, "worktree", "add", "-q", "--detach", linked)
		t.Setenv("CDPATH", shadow)
		wantDir := filepath.Join(main, "_handoff", "claude")
		if out := runBlock(t, write, linked); !strings.Contains(out, "ready: "+wantDir) || strings.Contains(out, "not ready") {
			t.Fatalf("handoff ignored Git's relative worktree: %s", out)
		}
		snapshot := filepath.Join(wantDir, "2026-12-02-120000.md")
		if err := os.WriteFile(snapshot, []byte("synthetic"), 0o600); err != nil {
			t.Fatal(err)
		}
		if out := runBlock(t, find, linked); !strings.Contains(out, "newest handoff: "+snapshot) {
			t.Fatalf("pickup ignored Git's relative worktree: %s", out)
		}
	})

	// Finding 831-N1: when core.worktree points at a missing directory from a linked worktree,
	// git rev-parse --git-common-dir still succeeds; ordinary sh without -e must report the
	// failure and neither construct /_handoff/... nor touch info/exclude.
	brokenParent := filepath.Join(base, "broken-parent")
	initCommit(brokenParent)
	git(brokenParent, "-c", "protocol.file.allow=always", "submodule", "-q", "add", subOrigin, "sub")
	brokenSub := filepath.Join(brokenParent, "sub")
	brokenWT := filepath.Join(base, "broken-sub-wt")
	git(brokenSub, "worktree", "add", "-q", "--detach", brokenWT)
	if err := os.RemoveAll(brokenSub); err != nil {
		t.Fatal(err)
	}
	runSh := func(block string) string {
		t.Helper()
		cmd := exec.Command("sh", "-c", block)
		cmd.Dir = brokenWT
		cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+base, "HOME="+base,
			"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("sh block exited %v:\n%s", err, out)
		}
		return string(out)
	}
	if out := runSh(write); !strings.Contains(out, "not ready: core.worktree could not be resolved") || strings.Contains(out, "ready: /_handoff") {
		t.Fatalf("broken core.worktree handoff: %s", out)
	}
	if exclude, err := os.ReadFile(filepath.Join(brokenParent, ".git", "modules", "sub", "info", "exclude")); err == nil && strings.Contains(string(exclude), "/_handoff/") {
		t.Fatalf("broken core.worktree touched info/exclude: %q", exclude)
	}
	if out := runSh(find); !strings.Contains(out, "no handoff root: core.worktree could not be resolved") || strings.Contains(out, "newest handoff:") {
		t.Fatalf("broken core.worktree pickup: %s", out)
	}
}

// The handoff skill seeds from the progress note only when the note is newer than the last
// snapshot (HANDOFF-WORDS): a newer note, an older or equally old note, no note, an oversized
// note and a note with no snapshot, in a directory whose path has spaces.
func TestHandoffSeedBlock(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	seed := skillBlock(t, "handoff", "## 4. Seed from the progress note and the last handoff of this agent")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "a dir with spaces", "_handoff", "claude")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(dir, "progress.md")
	older := filepath.Join(dir, "2026-11-02-010000.md")
	last := filepath.Join(dir, "2026-11-03-010000-label.md")
	run := func() string {
		return strings.TrimSpace(runBlock(t, "dir='"+dir+"'\n"+seed, root))
	}
	at := func(path string, when time.Time) {
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	if out := run(); out != "seed: none" {
		t.Fatalf("empty directory: %s", out)
	}
	write(note, "# Progress — claude\n")
	if out := run(); out != "seed: note" {
		t.Fatalf("note with no snapshot: %s", out)
	}
	write(older, "synthetic")
	write(last, "synthetic")
	at(older, base)
	at(last, base.Add(time.Minute))
	at(note, base.Add(2*time.Minute))
	if out := run(); out != "seed: note, then "+last {
		t.Fatalf("newer note: %s", out)
	}
	for name, when := range map[string]time.Time{"older": base, "equal": base.Add(time.Minute)} {
		at(note, when)
		if out := run(); out != "seed: "+last+"; note older, absent or unusable" {
			t.Fatalf("%s note: %s", name, out)
		}
	}
	write(note, strings.Repeat("x", 4097))
	at(note, base.Add(2*time.Minute))
	if out := run(); out != "seed: "+last+"; note older, absent or unusable" {
		t.Fatalf("oversized note: %s", out)
	}
	if err := os.Remove(note); err != nil {
		t.Fatal(err)
	}
	if out := run(); out != "seed: "+last+"; note older, absent or unusable" {
		t.Fatalf("no note: %s", out)
	}
}

// The handoff template quotes the maintainer's directions apart from the agent's proposals,
// pickup reads and reports them that way, and the cycle request and the guide say that the
// pause is for that cycle only (HANDOFF-WORDS).
func TestHandoffCarriesMaintainerWords(t *testing.T) {
	handoff := read(t, filepath.Join("agents", "skills", "handoff", "SKILL.md"))
	pickup := read(t, filepath.Join("agents", "skills", "pickup", "SKILL.md"))
	guide := read(t, filepath.Join("internal", "setup", "guide.go"))
	request := read(t, filepath.Join("internal", "core", "context_cycle.go"))
	for _, c := range []struct {
		name, text, want string
	}{
		{"handoff", handoff, "## Maintainer direction\n- Exact active words with date, source and the question they answered."},
		{"handoff", handoff, "## My proposals not yet raised\n- Drafts and ideas owned by this agent."},
		{"handoff", handoff, "direct maintainer instructions keep their own authority"},
		{"pickup", pickup, "The agent's proposals stay distinct from maintainer waits."},
		{"pickup", pickup, "The maintainer's latest direction applies."},
		{"guide", guide, "The\n  pause is for this cycle only; your handoff does not record it as a rule for the next\n  session."},
		{"request", request, "This pause is for this cycle only; the handoff does not record it as a rule for the next session."},
	} {
		if !strings.Contains(c.text, c.want) {
			t.Errorf("%s lacks %q", c.name, c.want)
		}
	}
}

// A decision waits for the maintainer only when a board item holds it: the handoff names the
// item with its state, and pickup reads the board after the reconnect, before its report, and
// reports a claim without a live item as a difference (#600). The checks are of the skill text;
// the behavior is checked by a fresh-context pickup run in the pull request's evidence.
func TestHandoffWaitsNameBoardItems(t *testing.T) {
	handoff := read(t, filepath.Join("agents", "skills", "handoff", "SKILL.md"))
	pickup := read(t, filepath.Join("agents", "skills", "pickup", "SKILL.md"))
	for _, c := range []struct {
		name, text, want string
	}{
		{"handoff", handoff, "A decision waits only if the board holds it."},
		{"handoff", handoff, "what waits on it. An unavailable board leaves the claim unverified."},
		{"pickup", pickup, "Use `decision_get` only for handoff-named cards"},
		{"pickup", pickup, "active decision/task revisions as waiting"},
		{"pickup", pickup, "withdrawn, missing or fyi item as a difference"},
		{"pickup", pickup, "report with `decision_close` and evidence"},
		{"pickup", pickup, "leaves the claim unverified"},
	} {
		if !strings.Contains(c.text, c.want) {
			t.Errorf("%s lacks %q", c.name, c.want)
		}
	}
	for _, c := range []struct{ name, text, old string }{
		{"handoff", handoff, "Blockers and open decisions"},
		{"pickup", pickup, "- Blockers and decisions that need the maintainer."},
	} {
		if strings.Contains(c.text, c.old) {
			t.Errorf("%s still has %q", c.name, c.old)
		}
	}
	// The board is read once the daemon knows the session: in step 4, after the reconnect.
	board := strings.Index(pickup, "Read one summary page")
	if board < strings.Index(pickup, "## 4. Reconnect") || board > strings.Index(pickup, "## 5. Report") {
		t.Errorf("pickup reads the board outside step 4")
	}
}

// pickup reads the session inbox and the held participant's inbox after their acknowledged
// cursors, in step 4 before the board; it orders the messages by created_at against the
// handoff and the note, reports a refused read with its error, and lists the messages in its report (#611).
// The checks are of the skill text.
func TestPickupReadsInboxes(t *testing.T) {
	pickup := read(t, filepath.Join("agents", "skills", "pickup", "SKILL.md"))
	for _, want := range []string{
		"session's and held participant's acknowledged cursors",
		"Compare message `created_at` with the snapshot and note",
		"Flag newer direction and older",
		"Report a refused or unread inbox with its error",
		"Acknowledge only handled",
		"Carry unread cursors and pending work into the report",
	} {
		if !strings.Contains(pickup, want) {
			t.Errorf("pickup lacks %q", want)
		}
	}
	reconnect := strings.Index(pickup, "## 4. Reconnect")
	inbox, board := strings.Index(pickup, "Read one inbox page"), strings.Index(pickup, "Read one summary page")
	report := strings.Index(pickup, "## 5. Report")
	if reconnect < 0 || inbox <= reconnect || board <= inbox || report <= board {
		t.Error("pickup needs to reconnect, check inboxes, check the board and report in that order")
	}

}

// A handoff records the goal, its blockers and their tasks, and the next steps, and pickup
// reads them also with a usable note, checks them against the live state and reports them
// first (#602). The checks are of the skill text; the behavior is checked by a fresh-context
// write and pickup run in the pull request's evidence.
func TestHandoffKeepsGoalHierarchy(t *testing.T) {
	handoff := read(t, filepath.Join("agents", "skills", "handoff", "SKILL.md"))
	pickup := read(t, filepath.Join("agents", "skills", "pickup", "SKILL.md"))
	for _, c := range []struct {
		name, text, want string
	}{
		{"handoff", handoff, "## Goal\n- Outcome, source and checkable success criteria."},
		{"handoff", handoff, "## Blockers and tasks\n- Verified blocker, evidence, tasks, owners, progress and dependencies."},
		{"handoff", handoff, "## Next steps\n- First actionable step, then remaining steps in order."},
		{"handoff", handoff, "## Resume here\n- First action"},
		{"handoff", handoff, "If no source states the goal, record it as unknown"},
		{"handoff", handoff, "Keep steps owned by the maintainer or another agent"},
		{"pickup", pickup, "Read Goal, Blockers and\ntasks, Next steps"},
		{"pickup", pickup, "yet raised even when the note is usable"},
		{"pickup", pickup, "criteria and Resume here for the goal and action"},
		{"pickup", pickup, "Give the recorded goal when asked"},
		{"pickup", pickup, "Keep the maintainer's and peers' steps with their owners"},
		{"pickup", pickup, "Observe running jobs without restarting them."},
		{"pickup", pickup, "Reuse successful jobs for the current head without rerunning them."},
		{"pickup", pickup, "Continue open work while another person handles a blocker"},
		{"pickup", pickup, "## 5. Report\n\nBriefly name the goal, blockers and tasks"},
	} {
		if !strings.Contains(c.text, c.want) {
			t.Errorf("%s lacks %q", c.name, c.want)
		}
	}
	for _, c := range []struct{ name, text, old string }{
		{"handoff", handoff, "## Goal and success criteria"},
		{"handoff", handoff, "- Next action: <the single first step>"},
		{"handoff", handoff, "- Task: <the current task and its issue>"},
		{"pickup", pickup, "- The goal and success criteria, if they are still valid."},
	} {
		if strings.Contains(c.text, c.old) {
			t.Errorf("%s still has %q", c.name, c.old)
		}
	}

}
