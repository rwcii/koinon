package platform

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A slow Git shim on PATH, as /usr/bin/git on macOS before the xcrun cache exists, is not
// run after ResolveGit found the Git behind it; another Git first on PATH is run (#811).
func TestGitExecutableSkipsResolvedShim(t *testing.T) {
	shimDir, developerDir, otherDir := t.TempDir(), t.TempDir(), t.TempDir()
	shim := filepath.Join(shimDir, "git")
	developer := filepath.Join(developerDir, "git")
	for path, script := range map[string]string{
		shim:                           "#!/bin/sh\nexec /bin/sleep 30\n",
		developer:                      "#!/bin/sh\necho developer\n",
		filepath.Join(otherDir, "git"): "#!/bin/sh\necho other\n",
	} {
		if err := os.WriteFile(path, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	notExecutable := filepath.Join(developerDir, "plain")
	if err := os.WriteFile(notExecutable, nil, 0600); err != nil {
		t.Fatal(err)
	}
	// Only another user's execute bit: the owner cannot run it (#841 review).
	othersOnly := filepath.Join(developerDir, "others-only")
	if err := os.WriteFile(othersOnly, []byte("#!/bin/sh\necho others\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(othersOnly, 0001); err != nil {
		t.Fatal(err)
	}
	previousShim, previousFind := gitShim, developerGit
	t.Cleanup(func() {
		gitShim, developerGit = previousShim, previousFind
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		ResolveGit(ctx)
	})
	gitShim = shim
	resolve := func(path string) {
		developerGit = func(context.Context) (string, error) { return path, nil }
		ResolveGit(context.Background())
	}
	t.Setenv("PATH", shimDir)

	resolve(developer)
	if got := GitExecutable(); got != developer {
		t.Fatalf("PATH gives the shim: runs %q, want %q", got, developer)
	}
	if inherited := ResolvedGit(); inherited != developer || GitExecutableFor(inherited) != developer {
		t.Fatalf("launcher Git candidate = %q, selection = %q", inherited, GitExecutableFor(inherited))
	}
	if got := GitExecutableFor(""); got != "git" {
		t.Fatalf("launcher without a candidate selected %q", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, GitExecutable(), "--version").Output(); err != nil || string(out) != "developer\n" {
		t.Fatalf("resolved Git: %q %v", out, err)
	}

	// A developer Git removed after the start, as a renamed Xcode, gives the shim again.
	if err := os.Rename(developer, developer+".moved"); err != nil {
		t.Fatal(err)
	}
	if got := GitExecutable(); got != "git" {
		t.Fatalf("developer Git removed after the start: runs %q, want git from PATH", got)
	}
	if err := os.Rename(developer+".moved", developer); err != nil {
		t.Fatal(err)
	}
	if got := GitExecutable(); got != developer {
		t.Fatalf("developer Git back: runs %q, want %q", got, developer)
	}

	t.Setenv("PATH", otherDir+string(os.PathListSeparator)+shimDir)
	if got := GitExecutable(); got != "git" {
		t.Fatalf("another Git first on PATH: runs %q, want git from PATH", got)
	}
	if got := GitExecutableFor(developer); got != "git" {
		t.Fatalf("launcher ignored its own PATH: %q", got)
	}
	t.Setenv("PATH", shimDir)
	refused := map[string]string{"the shim itself": shim, "a relative path": "git",
		"a file that is not executable": notExecutable, "a missing file": filepath.Join(developerDir, "missing"), "a directory": developerDir}
	// Root may run any file with an execute bit, so the case holds only for another user.
	if os.Geteuid() != 0 {
		refused["a file that only another user can run"] = othersOnly
	}
	for name, path := range refused {
		resolve(path)
		if got := GitExecutable(); got != "git" {
			t.Fatalf("xcrun answers %s: runs %q, want git from PATH", name, got)
		}
	}
}

// A lookup whose command leaves a child that holds its output open ends at the deadline, so
// the daemon's start is bounded as PROTOCOL.md says (#811).
func TestFindOutputEndsAtTheDeadline(t *testing.T) {
	dir := t.TempDir()
	script, pidFile := filepath.Join(dir, "find"), filepath.Join(dir, "child.pid")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n/bin/sleep 30 &\necho $! > \""+pidFile+"\"\nexec /bin/sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	// The child that holds the output open is this test's own; it ends with the test.
	t.Cleanup(func() {
		if data, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
				if p, err := os.FindProcess(pid); err == nil {
					p.Kill()
				}
			}
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := findOutput(ctx, script); err == nil {
		t.Fatal("lookup succeeded")
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("lookup took %v", elapsed)
	}
}
