package core

import (
	"context"
	"os"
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
					NextStep:       "koinon install --system",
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
			"<code>koinon install --system</code>",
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
}

func TestDetectLocalBinaryUpdate(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "koinon")
	script := "#!/bin/sh\nprintf '{\"version\":\"v0.13.3\"}\\n'\n"
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if got := detectLocalBinaryUpdate(ctx, "v0.13.3", []string{bin}); got != nil {
		t.Fatalf("matching binary returned notice: %+v", got)
	}
	got := detectLocalBinaryUpdate(ctx, "v0.13.2", []string{bin})
	if got == nil || got.RunningVersion != "v0.13.2" || got.LocalVersion != "v0.13.3" || got.NextStep == "" {
		t.Fatalf("mismatching binary notice: %+v", got)
	}
}
