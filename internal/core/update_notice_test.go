package core

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func buildReleaseStyleKoinon(t *testing.T, outPath, ver, sha string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-trimpath",
		"-ldflags", "-s -w -X main.version="+ver+" -X main.commit="+sha,
		"-o", outPath, "../../cmd/koinon")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build release-style koinon %s: %v\n%s", ver, err, out)
	}
}

// buildTaggedReleaseKoinon builds a clean, git-tagged, -trimpath binary matching the
// release.yml artifact shape where Go embeds the exact SemVer tag in bi.Main.Version
// and omits -ldflags from bi.Settings (#936).
func buildTaggedReleaseKoinon(t *testing.T, outPath, tag, salt string) {
	t.Helper()
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module github.com/rwcii/koinon\n\ngo 1.24\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmdDir := filepath.Join(repo, "cmd", "koinon")
	if err := os.MkdirAll(cmdDir, 0700); err != nil {
		t.Fatal(err)
	}
	src := "package main\nvar version, commit string\nfunc main() { _ = " + `"` + salt + `"` + " }\n"
	if err := os.WriteFile(filepath.Join(cmdDir, "main.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.invalid",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.invalid",
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-q")
	runGit("add", ".")
	runGit("commit", "-q", "--no-gpg-sign", "-m", "fixture")
	if tag != "" {
		runGit("tag", tag)
	}
	args := []string{"build", "-trimpath", "-ldflags", "-s -w -X main.version=" + tag + " -X main.commit=" + salt, "-o", outPath, "./cmd/koinon"}
	cmd := exec.Command("go", args...)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build tagged release koinon %s: %v\n%s", tag, err, out)
	}
}

func TestDashboardLocalUpdateNotice(t *testing.T) {
	parallelTest(t)
	t.Run("mismatch shows in header and health", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "state")
		seedState(t, root)
		d, err := Start(Config{
			StateDir:   root,
			Listen:     []string{"127.0.0.1:0"},
			Release:    "v0.13.2",
			SecretCost: 1000,
			LocalUpdate: func(context.Context) *LocalUpdateNotice {
				return &LocalUpdateNotice{
					Path:           "/opt/homebrew/opt/koinon/bin/koinon",
					RunningVersion: "v0.13.2",
					LocalVersion:   "v0.13.3",
					NextStep:       "koinon install --plan",
				}
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		client := newActionClient(t, d, root)

		sessions := dashboardDo(t, d, "GET", "/dashboard/sessions", client.cookie, nil, nil)
		if sessions.status != 200 {
			t.Fatalf("sessions status: %d", sessions.status)
		}
		for _, want := range []string{
			"Local binary differs from the running daemon: v0.13.3 at <code>/opt/homebrew/opt/koinon/bin/koinon</code> (daemon v0.13.2)",
			"<code>koinon install --plan</code>",
		} {
			if !strings.Contains(sessions.body, want) {
				t.Fatalf("sessions header missing %q:\n%s", want, sessions.body)
			}
		}

		health := dashboardDo(t, d, "GET", "/dashboard/health", client.cookie, nil, nil)
		if health.status != 200 {
			t.Fatalf("health status: %d", health.status)
		}
		for _, want := range []string{
			"<dt>Local binary</dt>",
			"local binary <code>v0.13.3</code> at <code>/opt/homebrew/opt/koinon/bin/koinon</code> differs from running daemon <code>v0.13.2</code>",
			"<code>koinon install --plan</code>",
		} {
			if !strings.Contains(health.body, want) {
				t.Fatalf("health view missing %q:\n%s", want, health.body)
			}
		}
	})

	t.Run("matching versions show no notice", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "state")
		seedState(t, root)
		d, err := Start(Config{
			StateDir:    root,
			Listen:      []string{"127.0.0.1:0"},
			Release:     "v0.13.3",
			SecretCost:  1000,
			LocalUpdate: func(context.Context) *LocalUpdateNotice { return nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		client := newActionClient(t, d, root)

		for _, path := range []string{"/dashboard/sessions", "/dashboard/health"} {
			resp := dashboardDo(t, d, "GET", path, client.cookie, nil, nil)
			if resp.status != 200 {
				t.Fatalf("%s status: %d", path, resp.status)
			}
			if strings.Contains(resp.body, "Local binary differs from the running daemon") || strings.Contains(resp.body, "<dt>Local binary</dt>") {
				t.Fatalf("%s unexpectedly showed update notice:\n%s", path, resp.body)
			}
		}
	})

	t.Run("dev daemon still checks own install path", func(t *testing.T) {
		dir := t.TempDir()
		liveBin := filepath.Join(dir, "koinon")
		newBin := filepath.Join(dir, "koinon-new")
		buildReleaseStyleKoinon(t, liveBin, "v0.13.2", "1111111111111111111111111111111111111111")
		buildReleaseStyleKoinon(t, newBin, "v0.13.3", "2222222222222222222222222222222222222222")
		if err := os.Chmod(newBin, 0600); err != nil {
			t.Fatal(err)
		}
		oldSum, err := boundedSHA256(liveBin)
		if err != nil {
			t.Fatal(err)
		}
		newBytes, err := os.ReadFile(newBin)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(liveBin, newBytes, 0600); err != nil {
			t.Fatal(err)
		}

		root := filepath.Join(t.TempDir(), "state")
		seedState(t, root)
		d, err := Start(Config{
			StateDir:   root,
			Listen:     []string{"127.0.0.1:0"},
			Release:    "dev",
			SecretCost: 1000,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		d.update.mu.Lock()
		d.update.self = selfBinaryIdentity{Path: liveBin, SHA256: oldSum, Version: "dev"}
		d.update.candidates = func() []string { return []string{liveBin} }
		d.update.mu.Unlock()

		client := newActionClient(t, d, root)
		health := dashboardDo(t, d, "GET", "/dashboard/health", client.cookie, nil, nil)
		if health.status != 200 {
			t.Fatalf("health status: %d", health.status)
		}
		for _, want := range []string{
			"<dt>Local binary</dt>",
			"at <code>" + liveBin + "</code> differs from running daemon <code>dev</code>",
			"<code>koinon install --plan</code>",
		} {
			if !strings.Contains(health.body, want) {
				t.Fatalf("dev daemon health missing %q:\n%s", want, health.body)
			}
		}
	})
}

func TestDetectLocalBinaryUpdateReleaseFlags(t *testing.T) {
	parallelTest(t)
	dir := t.TempDir()
	binOld := filepath.Join(dir, "koinon-v0132")
	binNew := filepath.Join(dir, "koinon-v0133")
	buildTaggedReleaseKoinon(t, binOld, "v0.13.2", "1111111111111111111111111111111111111111")
	buildTaggedReleaseKoinon(t, binNew, "v0.13.3", "2222222222222222222222222222222222222222")
	oldBytes, err := os.ReadFile(binOld)
	if err != nil {
		t.Fatal(err)
	}
	newBytes, err := os.ReadFile(binNew)
	if err != nil {
		t.Fatal(err)
	}
	oldSum, err := boundedSHA256(binOld)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("match returns nil", func(t *testing.T) {
		self := selfBinaryIdentity{Path: binOld, SHA256: oldSum, Version: "v0.13.2"}
		if got := detectLocalBinaryUpdate(self, []string{binOld}); got != nil {
			t.Fatalf("matching release binary returned notice: %+v", got)
		}
	})

	t.Run("in-place replacement detected from recorded self sha256", func(t *testing.T) {
		livePath := filepath.Join(t.TempDir(), "koinon")
		if err := os.WriteFile(livePath, oldBytes, 0600); err != nil {
			t.Fatal(err)
		}
		sum, err := boundedSHA256(livePath)
		if err != nil {
			t.Fatal(err)
		}
		self := selfBinaryIdentity{Path: livePath, SHA256: sum, Version: "v0.13.2"}

		// Replace livePath in place with the newer release-style binary.
		if err := os.WriteFile(livePath, newBytes, 0600); err != nil {
			t.Fatal(err)
		}
		got := detectLocalBinaryUpdate(self, []string{livePath})
		if got == nil || got.Path != livePath || got.RunningVersion != "v0.13.2" || got.NextStep != "koinon install --plan" {
			t.Fatalf("in-place replacement notice = %+v", got)
		}
	})

	t.Run("removed old path still detects newer known candidate", func(t *testing.T) {
		removedPath := filepath.Join(t.TempDir(), "koinon-old")
		otherKnown := filepath.Join(t.TempDir(), "koinon-opt")
		if err := os.WriteFile(removedPath, oldBytes, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(otherKnown, newBytes, 0600); err != nil {
			t.Fatal(err)
		}
		sum, err := boundedSHA256(removedPath)
		if err != nil {
			t.Fatal(err)
		}
		self := selfBinaryIdentity{Path: removedPath, SHA256: sum, Version: "v0.13.2"}

		if err := os.Remove(removedPath); err != nil {
			t.Fatal(err)
		}
		got := detectLocalBinaryUpdate(self, []string{removedPath, otherKnown})
		if got == nil || got.Path != otherKnown || got.RunningVersion != "v0.13.2" || got.NextStep != "koinon install --plan" {
			t.Fatalf("removed old path notice = %+v", got)
		}
	})

	t.Run("wrapper script is ignored and never executed", func(t *testing.T) {
		wdir := t.TempDir()
		marker := filepath.Join(wdir, "executed")
		wrapper := filepath.Join(wdir, "koinon")
		script := "#!/bin/sh\ntouch '" + marker + "'\nprintf '{\"version\":\"v0.13.3\"}\\n'\n"
		if err := os.WriteFile(wrapper, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		self := selfBinaryIdentity{Path: binOld, SHA256: oldSum, Version: "v0.13.2"}
		if got := detectLocalBinaryUpdate(self, []string{wrapper}); got != nil {
			t.Fatalf("wrapper script produced notice: %+v", got)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Fatal("wrapper script was executed during dashboard probe")
		}
	})

	t.Run("non-koinon Go binary is ignored", func(t *testing.T) {
		odir := t.TempDir()
		src := filepath.Join(odir, "main.go")
		otherBin := filepath.Join(odir, "other")
		if err := os.WriteFile(src, []byte("package main\nfunc main() {}\n"), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("go", "build", "-trimpath", "-o", otherBin, src)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build non-koinon binary: %v\n%s", err, out)
		}
		self := selfBinaryIdentity{Path: binOld, SHA256: oldSum, Version: "v0.13.2"}
		if got := detectLocalBinaryUpdate(self, []string{otherBin}); got != nil {
			t.Fatalf("non-koinon Go binary produced notice: %+v", got)
		}
	})

	t.Run("FIFO at candidate path is skipped without blocking", func(t *testing.T) {
		fifoDir := t.TempDir()
		fifoPath := filepath.Join(fifoDir, "koinon")
		if err := syscall.Mkfifo(fifoPath, 0600); err != nil {
			t.Fatalf("mkfifo: %v", err)
		}
		self := selfBinaryIdentity{Path: binOld, SHA256: oldSum, Version: "v0.13.2"}
		done := make(chan *LocalUpdateNotice, 1)
		go func() {
			done <- detectLocalBinaryUpdate(self, []string{fifoPath, binNew})
		}()
		select {
		case got := <-done:
			if got == nil || got.Path != binNew || got.NextStep != "koinon install --plan" {
				t.Fatalf("after skipping FIFO, got %+v, want notice for %s", got, binNew)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("detectLocalBinaryUpdate blocked on FIFO candidate")
		}
	})
}

func TestCleanBuildInfoVersionTreatsPseudoVersionsAsEmpty(t *testing.T) {
	parallelTest(t)
	for _, tc := range []struct {
		in, want string
	}{
		{"", ""},
		{"(devel)", ""},
		{"v0.0.0-20261202145700-abcdef123456", ""},
		{"v0.13.7-0.20261202145700-abcdef123456", ""},
		{"v0.13.7+dirty", ""},
		{"v0.13.7", "v0.13.7"},
	} {
		if got := cleanBuildInfoVersion(tc.in); got != tc.want {
			t.Fatalf("cleanBuildInfoVersion(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDetectLocalBinaryUpdateSiblingVersionFilter(t *testing.T) {
	parallelTest(t)
	dir := t.TempDir()
	binOlder := filepath.Join(dir, "koinon-v0132")
	binEqualA := filepath.Join(dir, "koinon-v0133-a")
	binEqualB := filepath.Join(dir, "koinon-v0133-b")
	binNewer := filepath.Join(dir, "koinon-v0134")
	binUnversioned := filepath.Join(dir, "koinon-dev")

	buildTaggedReleaseKoinon(t, binOlder, "v0.13.2", "1111111111111111111111111111111111111111")
	buildTaggedReleaseKoinon(t, binEqualA, "v0.13.3", "2222222222222222222222222222222222222222")
	buildTaggedReleaseKoinon(t, binEqualB, "v0.13.3", "3333333333333333333333333333333333333333")
	buildTaggedReleaseKoinon(t, binNewer, "v0.13.4", "4444444444444444444444444444444444444444")
	buildTaggedReleaseKoinon(t, binUnversioned, "", "5555555555555555555555555555555555555555")

	sumEqualA, err := boundedSHA256(binEqualA)
	if err != nil {
		t.Fatal(err)
	}
	self := selfBinaryIdentity{Path: binEqualA, SHA256: sumEqualA, Version: "v0.13.3"}

	t.Run("older sibling on another path is hidden", func(t *testing.T) {
		if got := detectLocalBinaryUpdate(self, []string{binEqualA, binOlder}); got != nil {
			t.Fatalf("older sibling produced notice: %+v", got)
		}
	})

	t.Run("equal-version sibling with different digest on another path is hidden", func(t *testing.T) {
		if got := detectLocalBinaryUpdate(self, []string{binEqualA, binEqualB}); got != nil {
			t.Fatalf("equal-version sibling produced notice: %+v", got)
		}
	})

	t.Run("unversioned sibling on another path is hidden", func(t *testing.T) {
		if got := detectLocalBinaryUpdate(self, []string{binEqualA, binUnversioned}); got != nil {
			t.Fatalf("unversioned sibling produced notice: %+v", got)
		}
	})

	t.Run("dev daemon hides sibling on another path", func(t *testing.T) {
		devSelf := selfBinaryIdentity{Path: binEqualA, SHA256: sumEqualA, Version: "dev"}
		if got := detectLocalBinaryUpdate(devSelf, []string{binEqualA, binNewer}); got != nil {
			t.Fatalf("dev daemon showed sibling notice: %+v", got)
		}
	})

	t.Run("strictly higher sibling after older sibling is shown", func(t *testing.T) {
		got := detectLocalBinaryUpdate(self, []string{binEqualA, binOlder, binEqualB, binUnversioned, binNewer})
		if got == nil || got.Path != binNewer || got.LocalVersion != "v0.13.4" || got.RunningVersion != "v0.13.3" {
			t.Fatalf("strictly higher sibling notice = %+v", got)
		}
	})

	t.Run("own path replacement with older or unversioned binary still shows via digest check", func(t *testing.T) {
		ownPath := filepath.Join(t.TempDir(), "koinon")
		equalBytes, err := os.ReadFile(binEqualA)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ownPath, equalBytes, 0600); err != nil {
			t.Fatal(err)
		}
		ownSum, err := boundedSHA256(ownPath)
		if err != nil {
			t.Fatal(err)
		}
		ownSelf := selfBinaryIdentity{Path: ownPath, SHA256: ownSum, Version: "v0.13.3"}

		olderBytes, err := os.ReadFile(binOlder)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ownPath, olderBytes, 0600); err != nil {
			t.Fatal(err)
		}
		got := detectLocalBinaryUpdate(ownSelf, []string{ownPath})
		if got == nil || got.Path != ownPath || got.LocalVersion != "v0.13.2" {
			t.Fatalf("own path replacement with older binary notice = %+v", got)
		}
	})
}

func TestIsStrictlyHigherVersion(t *testing.T) {
	parallelTest(t)
	for _, tc := range []struct {
		cand, run string
		want      bool
	}{
		{"v0.13.4", "v0.13.3", true},
		{"v0.14.0", "v0.13.9", true},
		{"v1.0.0", "v0.99.99", true},
		{"v0.13.4", "v0.13.4-rc.1", true},
		{"v0.13.4-rc.2", "v0.13.4-rc.1", true},
		{"v0.13.4-rc.10", "v0.13.4-rc.2", true},
		{"v99999999999999999999999999999.0.0", "v99999999999999999999999999998.0.0", true},
		{"v99999999999999999999999999998.0.0", "v99999999999999999999999999999.0.0", false},
		{"v0.13.3", "v0.13.3", false},
		{"v0.13.2", "v0.13.3", false},
		{"v0.13.4-rc.1", "v0.13.4", false},
		{"v0.13.4-rc.01", "v0.13.3", false},
		{"v0.13.4+", "v0.13.3", false},
		{"v0.13.4+bad!", "v0.13.3", false},
		{"v01.13.4", "v0.13.3", false},
		{"", "v0.13.3", false},
		{"v0.13.4", "", false},
		{"dev", "v0.13.3", false},
		{"v0.13.4", "dev", false},
		{"v0.13.4+dirty", "v0.13.3", false},
		{"v0.13.4-0.20261202145700-abcdef123456", "v0.13.3", false},
	} {
		if got := isStrictlyHigherVersion(tc.cand, tc.run); got != tc.want {
			t.Fatalf("isStrictlyHigherVersion(%q, %q) = %v, want %v", tc.cand, tc.run, got, tc.want)
		}
	}
}
