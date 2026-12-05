package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/install"
	"github.com/rwcii/koinon/internal/platform"
	"github.com/rwcii/koinon/internal/setup"
)

func TestEnrichStatusVersionMismatch(t *testing.T) {
	ctx := context.Background()
	raw := []byte(`{"ok":true,"daemon":"running","version":"v0.13.2"}`)

	t.Run("matching versions emit cli_version with no mismatch", func(t *testing.T) {
		out := enrichStatus(ctx, raw, "v0.13.2", func(context.Context) string {
			t.Fatal("nextStep should not run when versions match")
			return ""
		})
		var got map[string]any
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatal(err)
		}
		if got["cli_version"] != "v0.13.2" {
			t.Fatalf("cli_version = %v, want v0.13.2", got["cli_version"])
		}
		if _, exists := got["version_mismatch"]; exists {
			t.Fatalf("unexpected version_mismatch: %+v", got)
		}
		if _, exists := got["next_step"]; exists {
			t.Fatalf("unexpected next_step: %+v", got)
		}
	})

	for _, tc := range []struct {
		name     string
		nextStep string
	}{
		{"system daemon mismatch", "/opt/homebrew/opt/koinon/bin/koinon install --system"},
		{"user daemon mismatch", "/usr/local/bin/koinon install --state-dir /tmp/state"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := enrichStatus(ctx, raw, "v0.13.3", func(context.Context) string { return tc.nextStep })
			var got map[string]any
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			if got["cli_version"] != "v0.13.3" || got["version_mismatch"] != true || got["next_step"] != tc.nextStep {
				t.Fatalf("mismatch status: %+v", got)
			}
		})
	}
}

func TestPlanMismatchStepUsesRealPlannerInputs(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	d, err := core.Start(core.Config{
		StateDir:   root,
		Listen:     []string{"127.0.0.1:0"},
		Release:    "v0.13.2",
		SecretCost: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })

	prefix := filepath.Join(t.TempDir(), "prefix")
	installedBin := install.Binary(prefix)
	if err := os.MkdirAll(filepath.Dir(installedBin), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installedBin, []byte("installed-v0.13.3-binary"), 0700); err != nil {
		t.Fatal(err)
	}
	services := platform.Services{
		Backend: "systemd",
		Home:    t.TempDir(),
		Run: func(context.Context, ...string) ([]byte, error) {
			return nil, errors.New("no service manager")
		},
	}
	if _, err := services.WriteDaemon(installedBin, root); err != nil {
		t.Fatal(err)
	}
	// Already-installed binary matches Source on disk, no service manager, and no maintainer
	// secret is set: only passing Version makes install.PlanSteps see the older daemon and
	// pick `install` (with the explicit `--state-dir`) instead of `maintainer secret set`.
	step := planMismatchStep(ctx, install.Options{
		Source:       installedBin,
		Prefix:       prefix,
		StateDir:     root,
		PlanState:    true,
		Address:      d.Addresses()[0],
		Version:      "v0.13.3",
		Services:     services,
		PythonPrefix: filepath.Join(t.TempDir(), "python"),
		ClaudeConfig: filepath.Join(t.TempDir(), "claude"),
		AgyRoot:      filepath.Join(t.TempDir(), "agy"),
		GrokHome:     filepath.Join(t.TempDir(), "grok"),
		Inspect:      func(_ context.Context, o setup.Options) setup.Inspection { return setup.Inspection{Family: o.Family} },
	})
	want := setup.ShellWord(installedBin) + " install --state-dir " + setup.ShellWord(root)
	if step != want {
		t.Fatalf("planMismatchStep = %q, want %q", step, want)
	}

	// Homebrew keg source selects the stable opt path via the real planner.
	// Resolve symlinks in t.TempDir() (e.g. /var -> /private/var on macOS) because
	// platform.HomebrewOpt resolves the source symlink before deriving opt/koinon/bin/koinon.
	brewRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	kegDir := filepath.Join(brewRoot, "Cellar", "koinon", "0.13.3")
	kegBin := filepath.Join(kegDir, "bin", "koinon")
	if err := os.MkdirAll(filepath.Dir(kegBin), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kegBin, []byte("homebrew-v0.13.3-binary"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kegDir, "INSTALL_RECEIPT.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(brewRoot, "opt"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(kegDir, filepath.Join(brewRoot, "opt", "koinon")); err != nil {
		t.Fatal(err)
	}
	optBin := filepath.Join(brewRoot, "opt", "koinon", "bin", "koinon")
	brewStep := planMismatchStep(ctx, install.Options{
		Source:       kegBin,
		Prefix:       prefix,
		StateDir:     root,
		PlanState:    true,
		Address:      d.Addresses()[0],
		Version:      "v0.13.3",
		Services:     services,
		PythonPrefix: filepath.Join(t.TempDir(), "python"),
		ClaudeConfig: filepath.Join(t.TempDir(), "claude"),
		AgyRoot:      filepath.Join(t.TempDir(), "agy"),
		GrokHome:     filepath.Join(t.TempDir(), "grok"),
		Inspect:      func(_ context.Context, o setup.Options) setup.Inspection { return setup.Inspection{Family: o.Family} },
	})
	wantBrew := setup.ShellWord(optBin) + " install --state-dir " + setup.ShellWord(root)
	if brewStep != wantBrew {
		t.Fatalf("Homebrew planMismatchStep = %q, want %q", brewStep, wantBrew)
	}
	if strings.Contains(brewStep, "maintainer secret set") {
		t.Fatalf("unexpected non-mismatch step: %q", brewStep)
	}

	// macOS system LaunchDaemon selects `install --system` via the real planner.
	sysDir := t.TempDir()
	sysServices := platform.Services{
		Backend:   "launchd",
		Home:      t.TempDir(),
		SystemDir: sysDir,
		User:      "tester",
		Group:     "staff",
		Run: func(_ context.Context, argv ...string) ([]byte, error) {
			if len(argv) > 0 && argv[0] == "plutil" {
				return []byte(`{"Label":"io.koinon.daemon","ProgramArguments":["` + installedBin + `","serve"],"UserName":"tester"}`), nil
			}
			return nil, nil
		},
	}
	if err := os.WriteFile(sysServices.SystemArtifact(), sysServices.RenderSystemDaemon(installedBin, root), 0600); err != nil {
		t.Fatal(err)
	}
	sysStep := planMismatchStep(ctx, install.Options{
		Source:       kegBin,
		Prefix:       prefix,
		StateDir:     root,
		PlanState:    true,
		Address:      d.Addresses()[0],
		Version:      "v0.13.3",
		Services:     sysServices,
		PythonPrefix: filepath.Join(t.TempDir(), "python"),
		ClaudeConfig: filepath.Join(t.TempDir(), "claude"),
		AgyRoot:      filepath.Join(t.TempDir(), "agy"),
		GrokHome:     filepath.Join(t.TempDir(), "grok"),
		Inspect:      func(_ context.Context, o setup.Options) setup.Inspection { return setup.Inspection{Family: o.Family} },
	})
	wantSys := setup.ShellWord(optBin) + " install --system --state-dir " + setup.ShellWord(root)
	if sysStep != wantSys {
		t.Fatalf("system LaunchDaemon planMismatchStep = %q, want %q", sysStep, wantSys)
	}
}

func TestVersionCommandCheckSemverPrecedence(t *testing.T) {
	oldVersion, oldURL := version, releaseCheckURL
	t.Cleanup(func() { version, releaseCheckURL = oldVersion, oldURL })

	called := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v0.14.0"}`))
	}))
	defer server.Close()
	releaseCheckURL = server.URL

	// Plain `koinon version` makes no network request.
	version = "v0.13.3"
	var plain bytes.Buffer
	if err := versionCommand(context.Background(), nil, &plain); err != nil {
		t.Fatal(err)
	}
	if called != 0 {
		t.Fatalf("plain version called release endpoint %d times", called)
	}

	cases := []struct {
		local string
		want  bool
	}{
		{"v0.13.3", true},
		{"v0.14.0-rc.1", true},
		{"v0.14.0", false},
		{"v0.14.1", false},
		{"v1.0.0", false},
		{"dev", false},
	}
	for _, tc := range cases {
		t.Run(tc.local, func(t *testing.T) {
			version = tc.local
			var checked bytes.Buffer
			if err := versionCommand(context.Background(), []string{"--check"}, &checked); err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(checked.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got["latest_release"] != "v0.14.0" || got["update_available"] != tc.want {
				t.Fatalf("local=%s: got latest_release=%v update_available=%v, want v0.14.0 / %v",
					tc.local, got["latest_release"], got["update_available"], tc.want)
			}
		})
	}
}

func TestReleaseUpdateAvailableSemVerEdges(t *testing.T) {
	cases := []struct {
		name, local, latest string
		want                bool
	}{
		{"leading zero numeric prerelease", "v0.14.0-01", "v0.14.0", false},
		{"invalid prerelease character", "v0.14.0-rc_1", "v0.14.0", false},
		{"invalid latest tag", "v0.14.0", "v0.14.1+", false},
		{"invalid metadata component", "v0.14.0+local..build", "v0.14.1", false},
		{"incomplete version core", "v0.14.0", "v0.15", false},
		{"metadata ignored", "v0.14.0+local.001", "v0.14.0+release.002", false},
		{"numeric prerelease order", "v0.14.0-rc.2", "v0.14.0-rc.10", true},
		{"long numeric prerelease order", "v0.14.0-99999999999999999999", "v0.14.0-100000000000000000000", true},
		{"long numeric before nonnumeric", "v0.14.0-99999999999999999999", "v0.14.0-10a", true},
		{"long core number", "v99999999999999999999.0.0", "v100000000000000000000.0.0", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := releaseUpdateAvailable(tc.local, tc.latest); got != tc.want {
				t.Errorf("releaseUpdateAvailable(%q, %q) = %t, want %t", tc.local, tc.latest, got, tc.want)
			}
		})
	}
}
