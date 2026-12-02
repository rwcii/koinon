package core

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDashboardLocalUpdateNotice(t *testing.T) {
	t.Run("mismatch shows in header and health", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "state")
		d, err := Start(Config{
			StateDir:   root,
			Listen:     []string{"127.0.0.1:0"},
			Release:    "v0.13.2",
			SecretCost: 1000,
			LocalUpdate: func(context.Context) *LocalUpdateNotice {
				return &LocalUpdateNotice{
					RunningVersion: "v0.13.2",
					LocalVersion:   "v0.13.3",
					NextStep:       "/opt/homebrew/opt/koinon/bin/koinon install --system",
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
		if !strings.Contains(sessions.body, "Update available: local binary v0.13.3 (daemon v0.13.2)") {
			t.Fatalf("sessions header missing update notice:\n%s", sessions.body)
		}

		health := dashboardDo(t, d, "GET", "/dashboard/health", client.cookie, nil, nil)
		if health.status != 200 {
			t.Fatalf("health status: %d", health.status)
		}
		for _, want := range []string{
			"Update available",
			"local binary <code>v0.13.3</code> differs from running daemon <code>v0.13.2</code>",
			"<code>/opt/homebrew/opt/koinon/bin/koinon install --system</code>",
		} {
			if !strings.Contains(health.body, want) {
				t.Fatalf("health view missing %q:\n%s", want, health.body)
			}
		}
	})

	t.Run("matching versions show no notice", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "state")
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
			if strings.Contains(resp.body, "Update available") {
				t.Fatalf("%s unexpectedly showed update notice:\n%s", path, resp.body)
			}
		}
	})

	t.Run("dev daemon still checks local binaries", func(t *testing.T) {
		dir := t.TempDir()
		runningBin := filepath.Join(dir, "running")
		candidateBin := filepath.Join(dir, "candidate")
		if err := os.WriteFile(runningBin, []byte("running-binary-bytes"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(candidateBin, []byte("newer-binary-bytes"), 0600); err != nil {
			t.Fatal(err)
		}
		root := filepath.Join(t.TempDir(), "state")
		d, err := Start(Config{
			StateDir:   root,
			Listen:     []string{"127.0.0.1:0"},
			Release:    "dev",
			SecretCost: 1000,
			PlanUpdateStep: func(_ context.Context, candidate, candidateVersion string) string {
				if candidate != candidateBin || candidateVersion != "" {
					t.Errorf("planStep got (%q, %q), want (%q, %q)", candidate, candidateVersion, candidateBin, "")
				}
				return candidate + " install --state-dir " + root
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		d.update.mu.Lock()
		d.update.runningBinary = runningBin
		d.update.candidates = func() []string { return []string{candidateBin} }
		d.update.mu.Unlock()

		client := newActionClient(t, d, root)
		health := dashboardDo(t, d, "GET", "/dashboard/health", client.cookie, nil, nil)
		if health.status != 200 {
			t.Fatalf("health status: %d", health.status)
		}
		for _, want := range []string{
			"Update available",
			"local binary differs from running daemon <code>dev</code>",
			candidateBin + " install --state-dir " + root,
		} {
			if !strings.Contains(health.body, want) {
				t.Fatalf("dev daemon health missing %q:\n%s", want, health.body)
			}
		}
	})
}

func TestDetectLocalBinaryUpdateNeverExecutesCandidate(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "executed")
	running := filepath.Join(dir, "running")
	candidate := filepath.Join(dir, "koinon")
	if err := os.WriteFile(running, []byte("original-daemon-binary"), 0600); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ntouch '" + marker + "'\nprintf '{\"version\":\"v0.13.3\"}\\n'\n"
	if err := os.WriteFile(candidate, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}

	var plannedCandidate, plannedVersion string
	got := detectLocalBinaryUpdate(context.Background(), "v0.13.2", running, []string{candidate}, func(_ context.Context, c, v string) string {
		plannedCandidate, plannedVersion = c, v
		return c + " install"
	})
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("candidate binary was executed during dashboard probe")
	}
	if got == nil || got.RunningVersion != "v0.13.2" || got.LocalVersion != "differs" || got.NextStep != candidate+" install" {
		t.Fatalf("identity fallback notice = %+v", got)
	}
	if plannedCandidate != candidate || plannedVersion != "" {
		t.Fatalf("planStep args = (%q, %q), want (%q, %q)", plannedCandidate, plannedVersion, candidate, "")
	}

	// Matching file content produces no notice and still never executes the candidate.
	if err := os.WriteFile(running, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	if got := detectLocalBinaryUpdate(context.Background(), "v0.13.2", running, []string{candidate}, nil); got != nil {
		t.Fatalf("identical binary content returned notice: %+v", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("candidate binary was executed on matching content")
	}
}

func TestDetectLocalBinaryUpdateReadsBuildInfoWithoutExec(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	bin := filepath.Join(dir, "koinon")
	if err := os.WriteFile(src, []byte("package main\nvar version = \"dev\"\nfunc main() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-ldflags", "-X main.version=v0.13.3", "-o", bin, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build synthetic binary: %v\n%s", err, out)
	}
	// Remove execute permission so the OS guarantees this binary cannot be executed.
	if err := os.Chmod(bin, 0600); err != nil {
		t.Fatal(err)
	}

	if got := detectLocalBinaryUpdate(context.Background(), "v0.13.3", bin, []string{bin}, nil); got != nil {
		t.Fatalf("matching buildinfo version returned notice: %+v", got)
	}
	got := detectLocalBinaryUpdate(context.Background(), "v0.13.2", "", []string{bin}, func(_ context.Context, c, v string) string {
		return c + " install (" + v + ")"
	})
	if got == nil || got.RunningVersion != "v0.13.2" || got.LocalVersion != "v0.13.3" || got.NextStep != bin+" install (v0.13.3)" {
		t.Fatalf("buildinfo notice = %+v", got)
	}
}
