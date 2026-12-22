package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGrokCommands(t *testing.T) {
	for _, tc := range []struct {
		name       string
		executable string
		arg0       string
		grok       bool
		agent      bool
	}{
		{"x86_64 executable", "/synthetic/grok-linux-x86_64", "other", true, true},
		{"aarch64 executable", "/synthetic/grok-linux-aarch64", "other", true, true},
		{"versioned x86_64 executable", "/synthetic/grok-1.0.100-linux-x86_64", "other", true, true},
		{"versioned aarch64 executable", "/synthetic/grok-1.0.100-linux-aarch64", "other", true, true},
		{"versioned macOS arm executable", "/synthetic/grok-1.0.100-macos-aarch64", "other", true, true},
		{"versioned macOS intel executable", "/synthetic/grok-1.0.100-macos-x86_64", "other", true, true},
		{"versioned suffix executable", "/synthetic/grok-1.2.3-rc.1-linux-x86_64", "other", true, true},
		{"literal deleted-suffix x86_64 executable", "/synthetic/grok-linux-x86_64 (deleted)", "other", false, false},
		{"literal deleted-suffix versioned executable", "/synthetic/grok-1.0.100-linux-x86_64 (deleted)", "other", false, false},
		{"x86_64 argv only", "/synthetic/other", "/synthetic/grok-linux-x86_64", false, true},
		{"aarch64 argv only", "/synthetic/other", "/synthetic/grok-linux-aarch64", false, true},
		{"versioned argv only", "/synthetic/other", "/synthetic/grok-1.0.100-linux-x86_64", false, true},
		{"unlisted architecture", "/synthetic/grok-linux-riscv64", "grok-linux-riscv64", false, false},
		{"versioned unlisted architecture", "/synthetic/grok-1.0.100-linux-riscv64", "other", false, false},
		{"versioned darwin name", "/synthetic/grok-1.0.100-darwin-arm64", "other", false, false},
		{"short version", "/synthetic/grok-1.0-linux-x86_64", "other", false, false},
		{"four-part version", "/synthetic/grok-1.0.100.1-linux-x86_64", "other", false, false},
		{"hyphenated suffix", "/synthetic/grok-1.0.100-rc-1-linux-x86_64", "other", false, false},
		{"empty version", "/synthetic/grok--linux-x86_64", "other", false, false},
		{"extra suffix", "/synthetic/grok-1.0.100-linux-x86_64-extra", "other", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := GrokExecutable(tc.executable); got != tc.grok {
				t.Errorf("GrokExecutable(%q) = %v, want %v", tc.executable, got, tc.grok)
			}
			args := []string{tc.arg0}
			if got := AgentCommand(tc.executable, args); got != tc.agent {
				t.Errorf("AgentCommand(%q, %q) = %v, want %v", tc.executable, args, got, tc.agent)
			}
		})
	}
}

func TestLiteralDeletedSuffixNotRecognizedByClassifiers(t *testing.T) {
	for _, tc := range []struct {
		name       string
		executable string
	}{
		{"claude literal suffix", "/synthetic/bin/claude (deleted)"},
		{"codex literal suffix", "/synthetic/bin/codex (deleted)"},
		{"agy literal suffix", "/synthetic/bin/agy (deleted)"},
		{"opencode literal suffix", "/synthetic/bin/opencode (deleted)"},
		{"grok literal suffix", "/synthetic/bin/grok (deleted)"},
		{"other literal suffix", "/synthetic/bin/other (deleted)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"other"}
			if ClaudeCommand(tc.executable, args) {
				t.Errorf("ClaudeCommand(%q, %q) = true, want false", tc.executable, args)
			}
			if AgentCommand(tc.executable, args) {
				t.Errorf("AgentCommand(%q, %q) = true, want false", tc.executable, args)
			}
		})
	}
}

func TestAgentProcessUsesOwnedGrokRegistry(t *testing.T) {
	const exe = "/synthetic/renamed-terminal"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "active_sessions.json"), []byte(`[{"pid":300,"pid_start":7,"session_id":"synthetic"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	env := func(_ int, name string) (string, error) {
		switch name {
		case "GROK_HOME":
			return dir, nil
		case "GROK_SESSION_ID":
			return "synthetic", nil
		default:
			return "", nil
		}
	}
	start := func(int) (int64, error) { return 7, nil }
	if !AgentProcess(exe, nil, 300, env, start) {
		t.Fatal("renamed host with an owned registry entry was missed")
	}
	if AgentProcess(exe, nil, 301, env, start) {
		t.Fatal("a tool shell with inherited session metadata was treated as a separate agent")
	}
}

func TestGrokRoutingAcceptsDirectAppMarker(t *testing.T) {
	const marker = "GROK_AGENT_HOST_HOST_APP_NAME"
	env := func(pid int, name string) (string, error) {
		if pid == 300 && name == marker {
			return "grok-build-tui", nil
		}
		return "", nil
	}
	if !GrokRouting([]string{"renamed-helper"}, env, 300, 200) {
		t.Fatal("direct app marker should identify the routing helper")
	}
}
