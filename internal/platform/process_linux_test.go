package platform

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestProcessCommandStripsDeletedSuffix(t *testing.T) {
	// Real file standing in for the live unlinked inode returned by stat("/proc/<pid>/exe").
	liveFile := filepath.Join(t.TempDir(), "live-binary")
	if err := os.WriteFile(liveFile, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	liveInfo, err := os.Stat(liveFile)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		target string
		want   string
		claude bool
		grok   bool
		agent  bool
	}{
		{"claude", "/synthetic/bin/claude (deleted)", "/synthetic/bin/claude", true, false, true},
		{"codex", "/synthetic/bin/codex (deleted)", "/synthetic/bin/codex", false, false, true},
		{"agy", "/synthetic/bin/agy (deleted)", "/synthetic/bin/agy", false, false, true},
		{"opencode", "/synthetic/bin/opencode (deleted)", "/synthetic/bin/opencode", false, false, true},
		{"grok", "/synthetic/bin/grok-linux-x86_64 (deleted)", "/synthetic/bin/grok-linux-x86_64", false, true, true},
		{"grok versioned", "/synthetic/bin/grok-1.0.100-linux-x86_64 (deleted)", "/synthetic/bin/grok-1.0.100-linux-x86_64", false, true, true},
		{"koinon", "/synthetic/bin/koinon (deleted)", "/synthetic/bin/koinon", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			exeLink := filepath.Join(dir, "exe")
			if err := os.Symlink(tc.target, exeLink); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "cmdline"), []byte("other\x00--flag\x00"), 0600); err != nil {
				t.Fatal(err)
			}
			stat := func(path string) (os.FileInfo, error) {
				if path == exeLink {
					return liveInfo, nil
				}
				return os.Stat(path)
			}
			exe, args, err := processCommandFrom(dir, stat)
			if err != nil {
				t.Fatalf("processCommandFrom: %v", err)
			}
			if exe != tc.want {
				t.Fatalf("exe = %q, want %q", exe, tc.want)
			}
			if len(args) != 2 || args[0] != "other" || args[1] != "--flag" {
				t.Fatalf("args = %q, want [other --flag]", args)
			}
			if got := ClaudeCommand(exe, args); got != tc.claude {
				t.Fatalf("ClaudeCommand(%q, %q) = %v, want %v", exe, args, got, tc.claude)
			}
			if got := GrokExecutable(exe); got != tc.grok {
				t.Fatalf("GrokExecutable(%q) = %v, want %v", exe, got, tc.grok)
			}
			if got := AgentCommand(exe, args); got != tc.agent {
				t.Fatalf("AgentCommand(%q, %q) = %v, want %v", exe, args, got, tc.agent)
			}
		})
	}
}

func TestProcessCommandPreservesLiteralDeletedFilename(t *testing.T) {
	dir := t.TempDir()
	literal := filepath.Join(dir, "claude (deleted)")
	if err := os.WriteFile(literal, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	procDir := filepath.Join(dir, "proc")
	if err := os.Mkdir(procDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(literal, filepath.Join(procDir, "exe")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procDir, "cmdline"), []byte("other\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	exe, args, err := processCommandFrom(procDir, os.Stat)
	if err != nil {
		t.Fatalf("processCommandFrom: %v", err)
	}
	if exe != literal {
		t.Fatalf("exe = %q, want literal %q", exe, literal)
	}
	if ClaudeCommand(exe, args) || AgentCommand(exe, args) {
		t.Fatalf("literal filename %q should not be recognized as claude/agent", exe)
	}
}

func TestProcessCommandUnlinkedMaskedByUnrelatedSuffixedFile(t *testing.T) {
	dir := t.TempDir()
	// Live unlinked binary has a distinct inode from the unrelated file sitting at the suffixed path.
	liveFile := filepath.Join(dir, "live-unlinked-koinon")
	if err := os.WriteFile(liveFile, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	liveInfo, err := os.Stat(liveFile)
	if err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(dir, "koinon (deleted)")
	if err := os.WriteFile(unrelated, []byte("unrelated\n"), 0600); err != nil {
		t.Fatal(err)
	}
	procDir := filepath.Join(dir, "proc")
	if err := os.Mkdir(procDir, 0700); err != nil {
		t.Fatal(err)
	}
	exeLink := filepath.Join(procDir, "exe")
	if err := os.Symlink(unrelated, exeLink); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procDir, "cmdline"), []byte("koinon\x00mcp\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	stat := func(path string) (os.FileInfo, error) {
		if path == exeLink {
			return liveInfo, nil
		}
		return os.Stat(path)
	}
	exe, _, err := processCommandFrom(procDir, stat)
	if err != nil {
		t.Fatalf("processCommandFrom: %v", err)
	}
	want := filepath.Join(dir, "koinon")
	if exe != want {
		t.Fatalf("exe = %q, want %q (unrelated suffixed file must not mask unlink)", exe, want)
	}
}

func TestProcessCommandLookupErrorStaysUnproven(t *testing.T) {
	dir := t.TempDir()
	liveFile := filepath.Join(dir, "live-claude")
	if err := os.WriteFile(liveFile, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	liveInfo, err := os.Stat(liveFile)
	if err != nil {
		t.Fatal(err)
	}
	procDir := filepath.Join(dir, "proc")
	if err := os.Mkdir(procDir, 0700); err != nil {
		t.Fatal(err)
	}
	exeLink := filepath.Join(procDir, "exe")
	target := filepath.Join(dir, "claude (deleted)")
	if err := os.Symlink(target, exeLink); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procDir, "cmdline"), []byte("other\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	stat := func(path string) (os.FileInfo, error) {
		if path == exeLink {
			return liveInfo, nil
		}
		return nil, os.ErrPermission
	}
	if exe, _, err := processCommandFrom(procDir, stat); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("processCommandFrom with permission error: exe=%q err=%v, want permission error", exe, err)
	}
}

func TestDirectoryInUseSeesExecutableInsideDir(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	src := "/bin/sleep"
	if _, err := os.Stat(src); err != nil {
		src = "/usr/bin/sleep"
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "sleep")
	if err := os.WriteFile(bin, data, 0755); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "180")
	cmd.Dir = outside
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		_ = cmd.Wait()
	}()
	pid := strconv.Itoa(cmd.Process.Pid)
	deadline := time.Now().Add(2 * time.Second)
	var exe string
	for {
		exe, err = os.Readlink("/proc/" + pid + "/exe")
		if err == nil && pathWithinDir(exe, root) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("process exe = %q err=%v, want a path inside %s", exe, err, root)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cwd, err := os.Readlink("/proc/" + pid + "/cwd")
	if err != nil || pathWithinDir(cwd, root) {
		t.Fatalf("cwd = %q err=%v, want outside %s", cwd, err, root)
	}
	fds, err := os.ReadDir("/proc/" + pid + "/fd")
	if err != nil {
		t.Fatal(err)
	}
	for _, fd := range fds {
		link, err := os.Readlink("/proc/" + pid + "/fd/" + fd.Name())
		if err == nil && pathWithinDir(link, root) {
			t.Fatalf("fd %s points inside %s: %s", fd.Name(), root, link)
		}
	}
	inUse, err := DirectoryInUse(ctx, dir)
	if err != nil || !inUse {
		t.Fatalf("executable inside dir: inUse=%v err=%v", inUse, err)
	}
	other := t.TempDir()
	inUse, err = DirectoryInUse(ctx, other)
	if err != nil || inUse {
		t.Fatalf("program outside dir: inUse=%v err=%v", inUse, err)
	}
}

// mapPrivate maps path into this process and closes the descriptor. The
// mapping stays visible in /proc/self/maps, so DirectoryInUse can see it
// without an open file inside the checkout.
func mapPrivate(t *testing.T, path string) []byte {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	data, err := syscall.Mmap(int(f.Fd()), 0, int(info.Size()), syscall.PROT_READ, syscall.MAP_PRIVATE)
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		_ = syscall.Munmap(data)
		t.Fatal(err)
	}
	return data
}

func assertProcessReachesMaps(t *testing.T, root, mapped string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Readlink("/proc/self/exe")
	if err != nil || pathWithinDir(exe, root) {
		t.Fatalf("exe = %q err=%v, want outside %s", exe, err, root)
	}
	cwd, err := os.Readlink("/proc/self/cwd")
	if err != nil || pathWithinDir(cwd, root) {
		t.Fatalf("cwd = %q err=%v, want outside %s", cwd, err, root)
	}
	fds, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	for _, fd := range fds {
		link, err := os.Readlink("/proc/self/fd/" + fd.Name())
		if err == nil && pathWithinDir(link, root) {
			t.Fatalf("fd %s points inside %s: %s", fd.Name(), root, link)
		}
	}
	maps, err := os.ReadFile("/proc/self/maps")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(maps), mapped) {
		t.Fatalf("maps missing %q", mapped)
	}
}

func TestDirectoryInUseSeesMappedFileWhenExecutableIsOutside(t *testing.T) {
	checkout := t.TempDir()
	mapped := filepath.Join(checkout, "mapped")
	if err := os.WriteFile(mapped, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	mapped, err := filepath.EvalSymlinks(mapped)
	if err != nil {
		t.Fatal(err)
	}
	data := mapPrivate(t, mapped)
	defer func() { _ = syscall.Munmap(data) }()
	assertProcessReachesMaps(t, checkout, mapped)
	inUse, err := DirectoryInUse(context.Background(), checkout)
	if err != nil || !inUse {
		t.Fatalf("mapped file inside checkout: inUse=%v err=%v", inUse, err)
	}
}

func TestDirectoryInUseMissesTrailingByteSibling(t *testing.T) {
	for _, suffix := range []string{" ", "\r"} {
		t.Run(strconv.Quote(suffix), func(t *testing.T) {
			parent := t.TempDir()
			checkout := filepath.Join(parent, "checkout")
			if err := os.Mkdir(checkout, 0700); err != nil {
				t.Fatal(err)
			}
			sibling := filepath.Join(parent, "checkout"+suffix)
			if err := os.WriteFile(sibling, []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
			sibling, err := filepath.EvalSymlinks(sibling)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(sibling, "checkout"+suffix) {
				t.Fatalf("sibling = %q, want suffix %q", sibling, suffix)
			}
			data := mapPrivate(t, sibling)
			defer func() { _ = syscall.Munmap(data) }()
			assertProcessReachesMaps(t, checkout, sibling)
			inUse, err := DirectoryInUse(context.Background(), checkout)
			if err != nil || inUse {
				t.Fatalf("suffix %q: inUse=%v err=%v", suffix, inUse, err)
			}
		})
	}
}

func TestProcessMapsHitKeepsPathBytes(t *testing.T) {
	checkout := filepath.Join(t.TempDir(), "checkout")
	mapsFile := func(path string) string {
		t.Helper()
		name := filepath.Join(t.TempDir(), "maps")
		line := "7f0000000000-7f0000001000 r--p 00000000 08:01 1 " + path + "\n"
		if err := os.WriteFile(name, []byte(line), 0600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	if !processMapsHit(mapsFile(checkout+"/mapped"), checkout) {
		t.Fatal("mapped file inside checkout was a miss")
	}
	if !processMapsHit(mapsFile(checkout+"/mapped (deleted)"), checkout) {
		t.Fatal("deleted mapped file inside checkout was a miss")
	}
	for _, suffix := range []string{" ", "\r", "\t", `\012`} {
		if processMapsHit(mapsFile(checkout+suffix), checkout) {
			t.Fatalf("suffix %q was a hit", suffix)
		}
	}
}
