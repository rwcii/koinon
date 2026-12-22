package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/rwcii/koinon/internal/core"
)

func TestGrokUnifiedAgentHostIdentityAndEnvRecovery(t *testing.T) {
	h := newHarness(t, "")
	h.s.named = map[core.Key]string{}
	h.s.naming = map[core.Key]bool{}
	const (
		grokPID       = 1000
		supervisorPID = 1001
		agentHostPID  = 1002
		sessionUUID   = "00000000-0000-4000-8000-000000001002"
	)

	secret, err := core.ReadSecret(h.root)
	if err != nil {
		t.Fatal(err)
	}
	launchID, err := core.CreateLaunch(context.Background(), h.d.Addresses()[0], secret, core.LaunchTarget{
		Family:    "grok",
		Directory: h.s.c.Directory,
		CLI:       "/opt/xai/grok/bin/grok",
		HostPID:   grokPID,
	})
	if err != nil {
		t.Fatal(err)
	}

	h.s.c.ParentPID = agentHostPID
	var hostStart atomic.Int64
	hostStart.Store(5000)
	h.s.c.ProcessStart = func(pid int) (int64, error) {
		switch pid {
		case grokPID:
			return hostStart.Load(), nil
		case agentHostPID:
			return 5002, nil
		case supervisorPID:
			return 5001, nil
		default:
			return 0, errors.New("unknown pid")
		}
	}
	h.s.c.Parents = func() (map[int]int, error) {
		return map[int]int{
			agentHostPID:  supervisorPID,
			supervisorPID: grokPID,
			grokPID:       900,
		}, nil
	}
	h.s.c.Command = func(pid int) (string, []string, error) {
		switch pid {
		case agentHostPID:
			return "/opt/xai/agent-host-2.0.25-linux-x86_64", []string{"agent-host-2.0.25-linux-x86_64", "--grok-host-server", "/proc/1000/exe", "--hosted-mcp-routing"}, nil
		case supervisorPID:
			return "/opt/xai/renamed-relay", []string{"renamed-relay"}, nil
		case grokPID:
			return "/opt/xai/renamed-terminal", []string{"renamed-terminal", "--session-id", sessionUUID}, nil
		case 900:
			return "/bin/bash", []string{"-bash"}, nil
		default:
			return "", nil, errors.New("unknown pid")
		}
	}
	h.s.c.ProcessEnvironment = func(pid int, name string) (string, error) {
		if pid == agentHostPID {
			switch name {
			case "KOINON_LAUNCH_ID":
				return launchID, nil
			case "KOINON_STATE_DIR":
				return h.root, nil
			case "KOINON_DAEMON_ADDRESS":
				return h.d.Addresses()[0], nil
			case "TMUX":
				return "/tmp/synthetic-tmux.sock,123,0", nil
			case "TMUX_PANE":
				return "%99", nil
			case "GROK_AGENT_HOST_HOST_APP_NAME":
				return "grok-build-tui", nil
			}
		}
		if pid == grokPID && name == "GROK_SESSION_ID" {
			return "00000000-0000-4000-8000-outer-stale", nil
		}
		return "", nil
	}
	h.s.c.Tmux = func(_ context.Context, socket string, args ...string) (string, error) {
		if socket != "/tmp/synthetic-tmux.sock" {
			return "", errors.New("wrong socket")
		}
		return "%99 900 $1", nil
	}
	h.s.c.TmuxExecutable = func() (string, error) { return "/usr/bin/tmux", nil }

	h.request("initialize", map[string]any{
		"protocolVersion": "2025-06-18",
		"clientInfo":      map[string]any{"name": "Cursor", "version": "1.0.0"},
		"capabilities":    map[string]any{},
	})

	reply, isError := h.tool("peers", map[string]any{}, nil)
	if isError {
		t.Fatalf("peers failed under Grok unified agent-host: %+v", reply)
	}
	for _, field := range callerFields {
		if reply, isError := h.tool("peers", map[string]any{field: "other"}, nil); !isError || reply["code"] != "identity_unavailable" {
			t.Fatalf("caller field %q was accepted: %+v", field, reply)
		}
	}
	sessions := h.sessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(sessions))
	}
	got := sessions[0]
	if got.Family != "grok" || got.ID != sessionUUID {
		t.Fatalf("session identity = %s:%s, want grok:%s", got.Family, got.ID, sessionUUID)
	}
	if h.s.hostEnv("KOINON_LAUNCH_ID") != launchID {
		t.Fatalf("hostEnv(KOINON_LAUNCH_ID) = %q, want %q", h.s.hostEnv("KOINON_LAUNCH_ID"), launchID)
	}
	pane := h.s.registrationPane(context.Background())
	if pane == nil || pane.Pane != "%99" || pane.Socket != "/tmp/synthetic-tmux.sock" {
		t.Fatalf("registrationPane = %+v, want proven %%99 on /tmp/synthetic-tmux.sock", pane)
	}

	recoveredState, recoveredAddr := GrokUnifiedDaemonEnv(agentHostPID, h.s.c.Parents, h.s.c.Command, h.s.c.ProcessEnvironment, h.s.c.ProcessStart, h.s.c.Getenv)
	if recoveredState != h.root || recoveredAddr != h.d.Addresses()[0] {
		t.Fatalf("GrokUnifiedDaemonEnv = (%q, %q), want (%q, %q)", recoveredState, recoveredAddr, h.root, h.d.Addresses()[0])
	}

	// Wait for the naming goroutine started by registration before mutating hostStart.
	waitNaming(t, h.s, core.Key{Family: "grok", ID: sessionUUID})

	// If the Grok host PID is later reused (start time changes), identity and hostEnv refuse
	// both ancestor-recovered and inherited environment values.
	hostStart.Store(9999)
	h.env["TMUX_PANE"] = "%99"
	if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "identity_unavailable" {
		t.Fatalf("reused Grok host PID reply = %+v (isError=%v), want identity_unavailable", reply, isError)
	}
	if got := h.s.hostEnv("KOINON_LAUNCH_ID"); got != "" {
		t.Fatalf("hostEnv after PID reuse = %q, want empty", got)
	}
	if got := h.s.hostEnv("TMUX_PANE"); got != "" {
		t.Fatalf("inherited hostEnv after PID reuse = %q, want empty", got)
	}
}

func TestGrokUnifiedActiveSessionsFallback(t *testing.T) {
	home := t.TempDir()
	grokDir := filepath.Join(home, ".grok")
	if err := os.MkdirAll(grokDir, 0700); err != nil {
		t.Fatal(err)
	}
	entries, _ := json.Marshal([]map[string]any{
		{"session_id": "00000000-0000-4000-8000-000000002001", "pid": 2000, "pid_start": int64(777)},
		{"session_id": "00000000-0000-4000-8000-000000002002", "pid": 2000, "pid_start": int64(888)},
	})
	if err := os.WriteFile(filepath.Join(grokDir, "active_sessions.json"), entries, 0600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, "")
	h.env["HOME"] = home
	h.s.c.ParentPID = 2002
	h.s.c.Parents = func() (map[int]int, error) {
		return map[int]int{2002: 2000}, nil
	}
	h.s.c.Command = func(pid int) (string, []string, error) {
		switch pid {
		case 2002:
			return "/opt/xai/renamed-host", []string{"renamed-host", "--hosted-mcp-routing"}, nil
		case 2000:
			return "/opt/xai/renamed-terminal", []string{"renamed-terminal"}, nil
		default:
			return "", nil, errors.New("unknown pid")
		}
	}
	h.s.c.ProcessStart = func(pid int) (int64, error) {
		if pid == 2000 {
			return 888, nil
		}
		if pid == 2002 {
			return 889, nil
		}
		return 0, errors.New("unknown")
	}
	h.s.c.ProcessEnvironment = func(int, string) (string, error) { return "", nil }

	h.request("initialize", map[string]any{
		"protocolVersion": "2025-06-18",
		"clientInfo":      map[string]any{"name": "Cursor", "version": "1.0.0"},
		"capabilities":    map[string]any{},
	})
	reply, isError := h.tool("peers", map[string]any{}, nil)
	if isError {
		t.Fatalf("peers failed with active_sessions fallback: %+v", reply)
	}
	t.Run("GROK_HOME active_sessions overrides stale --session-id", func(t *testing.T) {
		customHome := t.TempDir()
		data, _ := json.Marshal([]map[string]any{
			{"session_id": "00000000-0000-4000-8000-000000003009", "pid": 2000, "pid_start": int64(888)},
		})
		if err := os.WriteFile(filepath.Join(customHome, "active_sessions.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
		h := newHarness(t, "")
		h.env["GROK_SESSION_ID"] = "00000000-0000-4000-8000-outer-env"
		h.s.c.ParentPID = 2002
		h.s.c.Parents = func() (map[int]int, error) { return map[int]int{2002: 2000}, nil }
		h.s.c.Command = func(pid int) (string, []string, error) {
			if pid == 2002 {
				return "/usr/bin/node", []string{"node", "/opt/xai/grok/xai-grok-agent-host.cjs", "--hosted-mcp-routing"}, nil
			}
			return "/opt/xai/grok/bin/grok", []string{"grok", "--session-id", "00000000-0000-4000-8000-000000003001"}, nil
		}
		h.s.c.ProcessStart = func(int) (int64, error) { return 888, nil }
		h.s.c.ProcessEnvironment = func(pid int, name string) (string, error) {
			if pid == 2002 && name == "GROK_HOME" {
				return customHome, nil
			}
			return "", nil
		}
		h.request("initialize", map[string]any{
			"protocolVersion": "2025-06-18",
			"clientInfo":      map[string]any{"name": "Cursor", "version": "1.0.0"},
			"capabilities":    map[string]any{},
		})
		if reply, isError := h.tool("peers", map[string]any{}, nil); isError {
			t.Fatalf("peers failed: %+v", reply)
		}
		sessions := h.sessions()
		if len(sessions) != 1 || sessions[0].ID != "00000000-0000-4000-8000-000000003009" {
			t.Fatalf("sessions = %+v, want active_sessions ID 00000000-0000-4000-8000-000000003009", sessions)
		}
	})

	t.Run("relative GROK_HOME falls back to absolute HOME active_sessions", func(t *testing.T) {
		absHome := t.TempDir()
		if err := os.MkdirAll(filepath.Join(absHome, ".grok"), 0700); err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal([]map[string]any{
			{"session_id": "00000000-0000-4000-8000-000000003011", "pid": 2000, "pid_start": int64(888)},
		})
		if err := os.WriteFile(filepath.Join(absHome, ".grok", "active_sessions.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
		h := newHarness(t, "")
		h.env["HOME"] = absHome
		h.s.c.ParentPID = 2002
		h.s.c.Parents = func() (map[int]int, error) { return map[int]int{2002: 2000}, nil }
		h.s.c.Command = func(pid int) (string, []string, error) {
			if pid == 2002 {
				return "/usr/bin/node", []string{"node", "/opt/xai/grok/xai-grok-agent-host.cjs", "--hosted-mcp-routing"}, nil
			}
			return "/opt/xai/grok/bin/grok", []string{"grok", "--session-id", "00000000-0000-4000-8000-000000003001"}, nil
		}
		h.s.c.ProcessStart = func(pid int) (int64, error) {
			if pid == 2000 {
				return 888, nil
			}
			return 889, nil
		}
		h.s.c.ProcessEnvironment = func(pid int, name string) (string, error) {
			if pid == 2002 && name == "GROK_HOME" {
				return "relative/grok", nil
			}
			return "", nil
		}
		h.request("initialize", map[string]any{
			"protocolVersion": "2025-06-18",
			"clientInfo":      map[string]any{"name": "Cursor", "version": "1.0.0"},
			"capabilities":    map[string]any{},
		})
		if reply, isError := h.tool("peers", map[string]any{}, nil); isError {
			t.Fatalf("peers failed: %+v", reply)
		}
		sessions := h.sessions()
		if len(sessions) != 1 || sessions[0].ID != "00000000-0000-4000-8000-000000003011" {
			t.Fatalf("sessions = %+v, want HOME active_sessions ID 00000000-0000-4000-8000-000000003011", sessions)
		}
	})

	t.Run("mismatched or unparseable pid_start refuses identity instead of falling back", func(t *testing.T) {
		for name, raw := range map[string]string{
			"mismatched int": `[{"session_id":"00000000-0000-4000-8000-000000003099","pid":2000,"pid_start":999}]`,
			"non-int float":  `[{"session_id":"00000000-0000-4000-8000-000000003099","pid":2000,"pid_start":1733800000.5}]`,
			"ambiguous":      `[{"session_id":"00000000-0000-4000-8000-000000004001","pid":2000},{"session_id":"00000000-0000-4000-8000-000000004002","pid":2000}]`,
		} {
			t.Run(name, func(t *testing.T) {
				customHome := t.TempDir()
				if err := os.WriteFile(filepath.Join(customHome, "active_sessions.json"), []byte(raw), 0600); err != nil {
					t.Fatal(err)
				}
				h := newHarness(t, "")
				h.s.c.ParentPID = 2002
				h.s.c.Parents = func() (map[int]int, error) { return map[int]int{2002: 2000}, nil }
				h.s.c.Command = func(pid int) (string, []string, error) {
					if pid == 2002 {
						return "/usr/bin/node", []string{"node", "/opt/xai/grok/xai-grok-agent-host.cjs", "--hosted-mcp-routing"}, nil
					}
					return "/opt/xai/grok/bin/grok", []string{"grok", "--session-id", "00000000-0000-4000-8000-000000003001"}, nil
				}
				h.s.c.ProcessStart = func(int) (int64, error) { return 888, nil }
				h.s.c.ProcessEnvironment = func(pid int, name string) (string, error) {
					if pid == 2002 && name == "GROK_HOME" {
						return customHome, nil
					}
					return "", nil
				}
				h.request("initialize", map[string]any{
					"protocolVersion": "2025-06-18",
					"clientInfo":      map[string]any{"name": "Cursor", "version": "1.0.0"},
					"capabilities":    map[string]any{},
				})
				if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "identity_unavailable" {
					t.Fatalf("%s reply = %+v (isError=%v), want identity_unavailable", name, reply, isError)
				}
			})
		}
	})
}

func TestGrokUnifiedReadsLateRegistryInHostsGrokHome(t *testing.T) {
	for _, routed := range []bool{true, false} {
		t.Run(map[bool]string{true: "explicit host", false: "registry-only host evidence"}[routed], func(t *testing.T) {
			h := newHarness(t, "")
			h.env["HOME"] = t.TempDir()
			dir := t.TempDir()
			path := filepath.Join(dir, "active_sessions.json")
			if err := os.WriteFile(path, []byte(`[{"session_id":"synthetic-outer","pid":7099,"pid_start":7099}]`), 0600); err != nil {
				t.Fatal(err)
			}
			h.s.c.ParentPID = 7102
			if !routed {
				h.s.c.StateDir = t.TempDir()
				h.s.c.Address = "127.0.0.1:1"
				h.s.c.RecoverLateGrokDaemon = true
			}
			var launchID string
			if !routed {
				secret, err := core.ReadSecret(h.root)
				if err != nil {
					t.Fatal(err)
				}
				launchID, err = core.CreateLaunch(context.Background(), h.d.Addresses()[0], secret, core.LaunchTarget{
					Family: "grok", Directory: h.s.c.Directory, CLI: "/synthetic/terminal", HostPID: 7100,
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			h.s.c.Parents = func() (map[int]int, error) { return map[int]int{7102: 7100, 7100: 7099}, nil }
			h.s.c.ProcessStart = func(pid int) (int64, error) { return int64(pid), nil }
			h.s.c.Command = func(pid int) (string, []string, error) {
				if pid == 7102 {
					if routed {
						return "/synthetic/helper", []string{"helper", "--grok-host-server", "/proc/7100/exe"}, nil
					}
					return "/synthetic/helper", []string{"helper", "--hosted-mcp-routing"}, nil
				}
				if routed {
					return "/synthetic/terminal", []string{"terminal", "--session-id", "synthetic-old"}, nil
				}
				return "/synthetic/terminal", []string{"terminal"}, nil
			}
			h.s.c.ProcessEnvironment = func(pid int, name string) (string, error) {
				if pid == 7100 && name == "KOINON_LAUNCH_ID" {
					return launchID, nil
				}
				if (pid == 7100 || pid == 7099) && name == "GROK_HOME" {
					return dir, nil
				}
				if (routed && pid == 7102 || !routed && pid == 7100) && name == "KOINON_STATE_DIR" {
					return h.root, nil
				}
				if (routed && pid == 7102 || !routed && pid == 7100) && name == "KOINON_DAEMON_ADDRESS" {
					return h.d.Addresses()[0], nil
				}
				return "", nil
			}
			state, address := GrokUnifiedDaemonEnv(7102, h.s.c.Parents, h.s.c.Command, h.s.c.ProcessEnvironment, h.s.c.ProcessStart, h.s.c.Getenv)
			if routed && (state != h.root || address != h.d.Addresses()[0]) {
				t.Fatal("routed parent did not provide the daemon pair")
			}
			if !routed && (state != "" || address != "") {
				t.Fatal("unverified host provided a daemon pair")
			}
			h.request("initialize", map[string]any{
				"protocolVersion": "2025-06-18",
				"clientInfo":      map[string]any{"name": "Cursor"},
			})
			if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "identity_unavailable" {
				t.Fatalf("empty registry reply: %+v", reply)
			}
			resume, err := json.Marshal(h.s.state())
			if err != nil {
				t.Fatal(err)
			}
			row := []byte(`[{"session_id":"synthetic-live","pid":7100,"pid_start":7100}]`)
			if err := os.WriteFile(path, row, 0600); err != nil {
				t.Fatal(err)
			}
			if reply, isError := h.tool("peers", map[string]any{}, nil); isError {
				t.Fatalf("late discovery reply: %+v", reply)
			}
			if err := h.s.resume(resume); err != nil {
				t.Fatal(err)
			}
			if reply, isError := h.tool("peers", map[string]any{}, nil); isError {
				t.Fatalf("late registry reply: %+v", reply)
			}
			if sessions := h.sessions(); len(sessions) != 1 || sessions[0].ID != "synthetic-live" {
				t.Fatalf("session from late registry: %+v", sessions)
			}
			if !routed {
				saved, err := json.Marshal(h.s.state())
				if err != nil {
					t.Fatal(err)
				}
				c := h.s.c
				c.RecoverLateGrokDaemon = false
				if err := os.WriteFile(path, []byte("[]"), 0600); err != nil {
					t.Fatal(err)
				}
				h.s = &server{c: c, out: json.NewEncoder(h.out), sessions: map[core.Key]registered{}}
				if err := h.s.resume(saved); err != nil {
					t.Fatal(err)
				}
				if h.s.grokDaemonState != h.root || h.s.grokDaemonAddress != h.d.Addresses()[0] {
					t.Fatal("the late daemon pair was not carried across replacement")
				}
				if pid, launch := h.s.hostPID(), h.s.hostEnv("KOINON_LAUNCH_ID"); pid != 7100 || launch != launchID {
					t.Fatalf("resumed before registry returns: host PID %d, launch %q", pid, launch)
				}
				key := core.Key{Family: "grok", ID: "synthetic-live"}
				revision := h.s.sessions[key].revision
				h.s.renew(context.Background())
				if after := h.s.sessions[key].revision; after != revision+1 {
					t.Fatalf("immediate renewal revision = %d, want %d", after, revision+1)
				}
				if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "identity_unavailable" {
					t.Fatalf("resumed call while registry row is missing: %+v", reply)
				}
				if err := os.WriteFile(path, row, 0600); err != nil {
					t.Fatal(err)
				}
				if reply, isError := h.tool("peers", map[string]any{}, nil); isError {
					t.Fatalf("resumed daemon reply: %+v", reply)
				}
			}
		})
	}
}

func TestGrokUnifiedMarkerUsesItsOwnRegistryRow(t *testing.T) {
	h := newHarness(t, "")
	const binary = "/synthetic/agent-host-2.0.25-linux-x86_64"
	dir := t.TempDir()
	path := filepath.Join(dir, "active_sessions.json")
	h.env["GROK_HOME"] = dir
	h.s.c.ParentPID = 7201
	h.s.c.Parents = func() (map[int]int, error) { return map[int]int{7201: 7200}, nil }
	h.s.c.Command = func(int) (string, []string, error) { return binary, []string{binary}, nil }
	h.s.c.ProcessStart = func(pid int) (int64, error) { return int64(pid), nil }
	h.s.c.ProcessEnvironment = func(pid int, name string) (string, error) {
		if pid == 7201 && name == "GROK_AGENT_HOST_HOST_APP_NAME" {
			return "grok-build-tui", nil
		}
		if pid == 7201 && name == "KOINON_STATE_DIR" {
			return h.root, nil
		}
		return "", nil
	}
	if err := os.WriteFile(path, []byte(`[{"session_id":"synthetic-outer","pid":7200,"pid_start":7200}]`), 0600); err != nil {
		t.Fatal(err)
	}
	h.request("initialize", map[string]any{
		"protocolVersion": "2025-06-18",
		"clientInfo":      map[string]any{"name": "Cursor"},
	})
	if got, _ := GrokUnifiedDaemonEnv(7201, h.s.c.Parents, h.s.c.Command, h.s.c.ProcessEnvironment, h.s.c.ProcessStart, h.s.c.Getenv); got != "" {
		t.Fatal("marker without its own row unexpectedly selected a daemon")
	}
	if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "identity_unavailable" {
		t.Fatalf("marker incorrectly accepted an outer session: %+v", reply)
	}
	if err := os.WriteFile(path, []byte(`[{"session_id":"synthetic-outer","pid":7200,"pid_start":7200},{"session_id":"synthetic-inner","pid":7201,"pid_start":7201}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if reply, isError := h.tool("peers", map[string]any{}, nil); isError {
		t.Fatalf("marker with its own row was refused: %+v", reply)
	}
	if sessions := h.sessions(); len(sessions) != 1 || sessions[0].ID != "synthetic-inner" {
		t.Fatalf("session from the marker's own row: %+v", sessions)
	}
}

func TestGrokUnifiedPinsAmbiguousRegistryHost(t *testing.T) {
	for _, route := range []string{"direct parent", "routing relay", "app marker"} {
		t.Run(route, func(t *testing.T) {
			h := newHarness(t, "")
			dir := t.TempDir()
			h.env["GROK_HOME"] = dir
			registry := filepath.Join(dir, "active_sessions.json")
			writeRegistry := func(rows string) {
				t.Helper()
				if err := os.WriteFile(registry, []byte(rows), 0600); err != nil {
					t.Fatal(err)
				}
			}
			const outer = `{"session_id":"synthetic-outer","pid":7200,"pid_start":7200}`
			const inner = `{"session_id":"synthetic-inner","pid":7201,"pid_start":7201}`
			const next = `{"session_id":"synthetic-next","pid":7201,"pid_start":7201}`
			writeRegistry("[" + outer + "," + inner + "," + next + "]")
			h.s.c.ParentPID = 7201
			if route == "routing relay" {
				h.s.c.ParentPID = 7202
			}
			h.s.c.Parents = func() (map[int]int, error) { return map[int]int{7202: 7201, 7201: 7200}, nil }
			h.s.c.ProcessStart = func(pid int) (int64, error) { return int64(pid), nil }
			h.s.c.Command = func(int) (string, []string, error) {
				const binary = "/synthetic/renamed-terminal"
				args := []string{binary}
				if route != "app marker" {
					args = append(args, "--hosted-mcp-routing")
				}
				return binary, args, nil
			}
			h.s.c.ProcessEnvironment = func(pid int, key string) (string, error) {
				if route == "app marker" && pid == 7201 && key == "GROK_AGENT_HOST_HOST_APP_NAME" {
					return "grok-build-tui", nil
				}
				return "", nil
			}
			h.request("initialize", map[string]any{
				"protocolVersion": "2025-06-18",
				"clientInfo":      map[string]any{"name": "Cursor"},
			})
			if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "identity_unavailable" {
				t.Fatalf("ambiguous host reply: %+v", reply)
			}
			if h.s.grokHostPID != 7201 {
				t.Fatalf("pinned host PID = %d, want 7201", h.s.grokHostPID)
			}
			// A pinned host still cannot use the outer session if its rows disappear.
			writeRegistry("[" + outer + "]")
			if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "identity_unavailable" {
				t.Fatalf("missing inner rows reply: %+v", reply)
			}
			writeRegistry("[" + outer + "," + next + "]")
			if reply, isError := h.tool("peers", map[string]any{}, nil); isError {
				t.Fatalf("unique inner row reply: %+v", reply)
			}
			if sessions := h.sessions(); len(sessions) != 1 || sessions[0].ID != "synthetic-next" {
				t.Fatalf("registered sessions: %+v", sessions)
			}
		})
	}
}

func TestGrokUnifiedKeepsNearestSessionBoundary(t *testing.T) {
	const outerID = "00000000-0000-4000-8000-000000007001"
	const innerID = "00000000-0000-4000-8000-000000007002"
	for _, scenario := range []string{"plain Cursor", "inherited routing marker", "nearest routed host", "explicit routed PID"} {
		t.Run(scenario, func(t *testing.T) {
			h := newHarness(t, "")
			dir := t.TempDir()
			h.env["GROK_HOME"] = dir
			data, err := json.Marshal([]map[string]any{{"session_id": outerID, "pid": 7000, "pid_start": int64(7000)}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "active_sessions.json"), data, 0600); err != nil {
				t.Fatal(err)
			}
			h.s.c.ParentPID = 7002
			h.s.c.Parents = func() (map[int]int, error) { return map[int]int{7002: 7001, 7001: 7000}, nil }
			h.s.c.ProcessStart = func(pid int) (int64, error) { return int64(pid), nil }
			h.s.c.Command = func(pid int) (string, []string, error) {
				switch pid {
				case 7000:
					return "/synthetic/outer", []string{"outer", "--session-id", outerID}, nil
				case 7001:
					if scenario == "nearest routed host" {
						return "/synthetic/inner", []string{"inner", "--session-id", innerID}, nil
					}
					return "/bin/sh", []string{"sh"}, nil
				default:
					if scenario == "nearest routed host" {
						return "/synthetic/host", []string{"host", "--hosted-mcp-routing"}, nil
					}
					if scenario == "explicit routed PID" {
						return "/synthetic/host", []string{"host", "--grok-host-server", "/proc/7001/exe"}, nil
					}
					return "/synthetic/cursor", []string{"cursor"}, nil
				}
			}
			h.s.c.ProcessEnvironment = func(pid int, name string) (string, error) {
				if scenario == "inherited routing marker" && pid >= 7001 && name == "GROK_AGENT_HOST_HOST_APP_NAME" {
					return "grok-build-tui", nil
				}
				return "", nil
			}
			h.request("initialize", map[string]any{
				"protocolVersion": "2025-06-18",
				"clientInfo":      map[string]any{"name": "Cursor"},
			})
			if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "identity_unavailable" {
				t.Fatalf("wrong session accepted: %+v", reply)
			}
			if sessions := h.sessions(); len(sessions) != 0 {
				t.Fatalf("unexpected session: %+v", sessions)
			}
		})
	}
}

func TestGrokUnifiedRefusesPlainCursorAndLeaderMode(t *testing.T) {
	t.Run("plain cursor without agent-host", func(t *testing.T) {
		h := newHarness(t, "")
		h.s.c.ParentPID = 3002
		h.s.c.Parents = func() (map[int]int, error) { return map[int]int{3002: 3000}, nil }
		h.s.c.Command = func(pid int) (string, []string, error) {
			return "/opt/cursor/cursor", []string{"cursor", "--session-id", "synthetic-cursor"}, nil
		}
		h.s.c.ProcessEnvironment = func(int, string) (string, error) { return "", nil }
		h.request("initialize", map[string]any{
			"protocolVersion": "2025-06-18",
			"clientInfo":      map[string]any{"name": "Cursor", "version": "1.0.0"},
			"capabilities":    map[string]any{},
		})
		if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "identity_unavailable" {
			t.Fatalf("plain Cursor reply = %+v (isError=%v), want identity_unavailable", reply, isError)
		}
	})

	t.Run("agent-host under grok leader", func(t *testing.T) {
		h := newHarness(t, "")
		h.s.c.ParentPID = 4002
		h.s.c.ProcessStart = func(pid int) (int64, error) { return int64(pid), nil }
		h.s.c.Parents = func() (map[int]int, error) { return map[int]int{4002: 4001, 4001: 4000}, nil }
		h.s.c.Command = func(pid int) (string, []string, error) {
			switch pid {
			case 4002:
				return "/usr/bin/node", []string{"node", "/opt/xai/grok/xai-grok-agent-host.cjs", "--hosted-mcp-routing"}, nil
			case 4001:
				return "/synthetic/renamed-relay", []string{"renamed-relay", "--hosted-mcp-routing"}, nil
			case 4000:
				return "/opt/xai/renamed-terminal", []string{"renamed-terminal", "agent", "leader"}, nil
			default:
				return "", nil, errors.New("unknown")
			}
		}
		h.s.c.ProcessEnvironment = func(int, string) (string, error) { return "", nil }
		h.request("initialize", map[string]any{
			"protocolVersion": "2025-06-18",
			"clientInfo":      map[string]any{"name": "Cursor", "version": "1.0.0"},
			"capabilities":    map[string]any{},
		})
		if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "grok_leader_mode" {
			t.Fatalf("unified leader reply = %+v (isError=%v), want grok_leader_mode", reply, isError)
		}
	})

	t.Run("leader discovered after a failed process read", func(t *testing.T) {
		h := newHarness(t, "")
		h.s.c.ParentPID = 4102
		h.s.c.Parents = func() (map[int]int, error) { return map[int]int{4102: 4100}, nil }
		h.s.c.ProcessStart = func(pid int) (int64, error) { return int64(pid), nil }
		leaderVisible := false
		h.s.c.Command = func(pid int) (string, []string, error) {
			if pid == 4102 {
				return "/synthetic/helper", []string{"helper", "--hosted-mcp-routing"}, nil
			}
			if !leaderVisible {
				return "", nil, errors.New("leader command temporarily unavailable")
			}
			return "/synthetic/terminal", []string{"terminal", "agent", "leader"}, nil
		}
		h.request("initialize", map[string]any{
			"protocolVersion": "2025-06-18",
			"clientInfo":      map[string]any{"name": "Cursor"},
		})
		if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "identity_unavailable" {
			t.Fatalf("unreadable leader reply: %+v", reply)
		}
		leaderVisible = true
		if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "grok_leader_mode" {
			t.Fatalf("late leader reply: %+v", reply)
		}
	})

	t.Run("ProcessStart failure at initialize refuses unified mode", func(t *testing.T) {
		h := newHarness(t, "")
		h.s.c.ParentPID = 5002
		h.s.c.Parents = func() (map[int]int, error) { return map[int]int{5002: 5000}, nil }
		h.s.c.Command = func(pid int) (string, []string, error) {
			if pid == 5002 {
				return "/usr/bin/node", []string{"node", "/opt/xai/grok/xai-grok-agent-host.cjs", "--hosted-mcp-routing"}, nil
			}
			return "/opt/xai/grok/bin/grok", []string{"grok", "--session-id", "00000000-0000-4000-8000-000000005001"}, nil
		}
		h.s.c.ProcessStart = func(int) (int64, error) { return 0, errors.New("process start unreadable") }
		h.s.c.ProcessEnvironment = func(int, string) (string, error) { return "", nil }
		h.request("initialize", map[string]any{
			"protocolVersion": "2025-06-18",
			"clientInfo":      map[string]any{"name": "Cursor", "version": "1.0.0"},
			"capabilities":    map[string]any{},
		})
		if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "identity_unavailable" {
			t.Fatalf("unpinned ProcessStart reply = %+v (isError=%v), want identity_unavailable", reply, isError)
		}
	})

	t.Run("resume preserves pinned Grok start times", func(t *testing.T) {
		h := newHarness(t, "")
		h.s.c.ParentPID = 6002
		h.s.c.Parents = func() (map[int]int, error) { return map[int]int{6002: 6000}, nil }
		h.s.c.Command = func(pid int) (string, []string, error) {
			if pid == 6002 {
				return "/usr/bin/node", []string{"node", "/opt/xai/grok/xai-grok-agent-host.cjs", "--hosted-mcp-routing"}, nil
			}
			return "/opt/xai/grok/bin/grok", []string{"grok", "--session-id", "00000000-0000-4000-8000-000000006001"}, nil
		}
		h.s.c.ProcessStart = func(pid int) (int64, error) {
			if pid == 6000 {
				return 6100, nil
			}
			return 6102, nil
		}
		h.s.c.ProcessEnvironment = func(int, string) (string, error) { return "", nil }
		h.request("initialize", map[string]any{
			"protocolVersion": "2025-06-18",
			"clientInfo":      map[string]any{"name": "Cursor", "version": "1.0.0"},
			"capabilities":    map[string]any{},
		})
		raw, err := json.Marshal(h.s.state())
		if err != nil {
			t.Fatal(err)
		}
		// Simulate PID reuse after binary replacement: resume restores the original pins and refuses.
		h2 := newHarness(t, "")
		h2.s.c.ParentPID = 6002
		h2.s.c.Parents = h.s.c.Parents
		h2.s.c.Command = h.s.c.Command
		h2.s.c.ProcessEnvironment = h.s.c.ProcessEnvironment
		h2.s.c.ProcessStart = func(pid int) (int64, error) {
			if pid == 6000 {
				return 9999, nil
			}
			return 6102, nil
		}
		if err := h2.s.resume(raw); err != nil {
			t.Fatal(err)
		}
		if reply, isError := h2.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "identity_unavailable" {
			t.Fatalf("resumed reused PID reply = %+v (isError=%v), want identity_unavailable", reply, isError)
		}
	})
}
