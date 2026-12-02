package core

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// LocalUpdateNotice reports a local koinon binary whose version differs from the running
// daemon's version (#782). It is derived strictly from local binaries with no network call.
type LocalUpdateNotice struct {
	RunningVersion string `json:"running_version"`
	LocalVersion   string `json:"local_version"`
	NextStep       string `json:"next_step"`
}

type localUpdateCache struct {
	mu      sync.Mutex
	checked time.Time
	notice  *LocalUpdateNotice
	probe   func(context.Context) *LocalUpdateNotice
}

const localUpdateCacheTTL = time.Minute

func (d *Daemon) localUpdateNotice(ctx context.Context) *LocalUpdateNotice {
	d.update.mu.Lock()
	defer d.update.mu.Unlock()
	if d.update.probe != nil {
		return d.update.probe(ctx)
	}
	if d.release == "" || d.release == "dev" {
		return nil
	}
	now := d.store.now()
	if !d.update.checked.IsZero() && now.Sub(d.update.checked) < localUpdateCacheTTL {
		return d.update.notice
	}
	d.update.notice = detectLocalBinaryUpdate(ctx, d.release, localBinaryCandidates())
	d.update.checked = now
	return d.update.notice
}

func localBinaryCandidates() []string {
	var raw []string
	if exe, err := os.Executable(); err == nil && exe != "" {
		raw = append(raw, exe)
	}
	if runtime.GOOS == "darwin" {
		raw = append(raw, "/opt/homebrew/bin/koinon", "/usr/local/bin/koinon")
	}
	if onPath, err := exec.LookPath("koinon"); err == nil && onPath != "" {
		raw = append(raw, onPath)
	}
	seen := map[string]bool{}
	var out []string
	for _, p := range raw {
		resolved := p
		if real, err := filepath.EvalSymlinks(p); err == nil {
			resolved = real
		}
		if resolved == "" || seen[resolved] {
			continue
		}
		seen[resolved] = true
		out = append(out, resolved)
	}
	return out
}

func detectLocalBinaryUpdate(ctx context.Context, runningVersion string, candidates []string) *LocalUpdateNotice {
	if runningVersion == "" {
		return nil
	}
	nextStep := "koinon install"
	if runtime.GOOS == "darwin" {
		if exe, err := os.Executable(); err == nil && strings.Contains(exe, "/Library/") {
			nextStep = "koinon install --system"
		}
	}
	for _, candidate := range candidates {
		v := readBinaryVersion(ctx, candidate)
		if v != "" && v != runningVersion {
			return &LocalUpdateNotice{
				RunningVersion: runningVersion,
				LocalVersion:   v,
				NextStep:       nextStep,
			}
		}
	}
	return nil
}

func readBinaryVersion(ctx context.Context, binary string) string {
	info, err := os.Stat(binary)
	if err != nil || info.IsDir() {
		return ""
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, binary, "version")
	cmd.Env = CleanGitEnvironment()
	cmd.WaitDelay = 100 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	var parsed struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return ""
	}
	return strings.TrimSpace(parsed.Version)
}
