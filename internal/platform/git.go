package platform

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// git is the developer tools' Git behind the macOS /usr/bin/git shim, once ResolveGit finds
// it. The shim asks xcrun for that Git on each call. Without the xcrun cache its first call
// took 0.5 to 1 second on a macOS runner, against 6 to 8 milliseconds for that Git itself,
// and a daemon's first call took 6.2 seconds in a failed CI run (#811).
var git struct {
	sync.Mutex
	developer string
}

// LauncherGitEnv carries the daemon's Git lookup into the launcher and its tmux re-exec.
const LauncherGitEnv = "KOINON_LAUNCHER_GIT"

// ResolveGit asks for the Git behind the platform's Git shim, on each start where the
// platform has one (macOS); GitExecutable runs it only while PATH gives the shim. The daemon
// calls it once before it serves, so no request waits for the shim's first lookup.
func ResolveGit(ctx context.Context) {
	found := ""
	if gitShim != "" {
		if path, err := developerGit(ctx); err == nil {
			found = executableGit(path)
		}
	}
	git.Lock()
	git.developer = found
	git.Unlock()
}

// GitExecutable is the Git that the daemon runs: the developer tools' Git while PATH still
// gives the shim and that Git is still an executable file, and otherwise Git from PATH. A
// developer directory removed or replaced after the start, such as a renamed Xcode, gives the
// shim, which follows the current developer tools.
func GitExecutable() string {
	return GitExecutableFor(ResolvedGit())
}

// ResolvedGit returns the developer Git from the last lookup, or an empty string.
func ResolvedGit() string {
	git.Lock()
	defer git.Unlock()
	return git.developer
}

// GitExecutableFor checks a developer Git candidate against the current PATH. A launcher
// may have a different PATH than the daemon that resolved its candidate.
func GitExecutableFor(developer string) string {
	if gitShim != "" && developer != "" && executableGit(developer) != "" {
		if path, err := exec.LookPath("git"); err == nil && path == gitShim {
			return developer
		}
	}
	return "git"
}

// executableGit is path when it names a regular file other than the shim that this user can
// run, or "". exec.LookPath of an absolute path checks the user's own execute access, so a
// file whose execute bit is only another user's is not taken.
func executableGit(path string) string {
	if !filepath.IsAbs(path) || filepath.Clean(path) == gitShim {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	if _, err := exec.LookPath(path); err != nil {
		return ""
	}
	return filepath.Clean(path)
}

// findOutput runs one lookup command and returns its trimmed output. A child that keeps the
// output open cannot hold the daemon's start past the lookup's deadline.
func findOutput(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 100 * time.Millisecond
	data, err := cmd.Output()
	return strings.TrimSpace(string(data)), err
}
