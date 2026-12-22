package platform

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ClaudeCommand reports whether a process with this executable and these arguments is
// Claude Code. The native installer runs `claude` from .../claude/versions/<version>; an
// npm installation runs node with the @anthropic-ai/claude-code entry point.
func ClaudeCommand(executable string, args []string) bool {
	if filepath.Base(executable) == "claude" || strings.Contains(executable, "/claude/versions/") {
		return true
	}
	if len(args) > 0 && filepath.Base(args[0]) == "claude" {
		return true
	}
	for _, arg := range args {
		if strings.Contains(arg, "@anthropic-ai/claude-code/") {
			return true
		}
	}
	return false
}

// GrokExecutable reports whether the executable basename is a Grok Build name.
func GrokExecutable(executable string) bool {
	base := filepath.Base(executable)
	switch base {
	case "grok", "grok-native", "grok-linux-x86_64", "grok-linux-aarch64":
		return true
	default:
		return grokVersionedName(base)
	}
}

func grokVersionedName(base string) bool {
	rest, ok := strings.CutPrefix(base, "grok-")
	if !ok {
		return false
	}
	var version string
	switch {
	case strings.HasSuffix(rest, "-linux-x86_64"):
		version = strings.TrimSuffix(rest, "-linux-x86_64")
	case strings.HasSuffix(rest, "-linux-aarch64"):
		version = strings.TrimSuffix(rest, "-linux-aarch64")
	case strings.HasSuffix(rest, "-macos-x86_64"):
		version = strings.TrimSuffix(rest, "-macos-x86_64")
	case strings.HasSuffix(rest, "-macos-aarch64"):
		version = strings.TrimSuffix(rest, "-macos-aarch64")
	default:
		return false
	}
	return grokVersion(version)
}

func grokVersion(version string) bool {
	if version == "" {
		return false
	}
	main, suffix, hasSuffix := strings.Cut(version, "-")
	parts := strings.Split(main, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for _, c := range part {
			if c < '0' || c > '9' {
				return false
			}
		}
	}
	if !hasSuffix {
		return true
	}
	if suffix == "" {
		return false
	}
	for _, c := range suffix {
		switch {
		case c >= '0' && c <= '9', c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c == '.', c == '_':
		default:
			return false
		}
	}
	return true
}

// AgentCommand reports whether a process with this executable and these arguments runs an
// agent CLI: Claude Code, Codex, agy, OpenCode or Grok.
func AgentCommand(executable string, args []string) bool {
	if ClaudeCommand(executable, args) {
		return true
	}
	names := []string{executable}
	if len(args) > 0 {
		names = append(names, args[0])
	}
	for _, candidate := range names {
		if GrokExecutable(candidate) {
			return true
		}
		switch filepath.Base(candidate) {
		case "codex", "agy", "opencode":
			return true
		}
	}
	return false
}

// GrokLeader reports the explicit leader subcommand.
func GrokLeader(args []string) bool {
	return len(args) >= 3 && args[1] == "agent" && args[2] == "leader"
}

// GrokRouting reports whether a process serves Grok's unified MCP transport.
func GrokRouting(args []string, env func(int, string) (string, error), pid int) bool {
	for i := 1; i < len(args); i++ {
		name, _, _ := strings.Cut(args[i], "=")
		if name == "--grok-host-server" || name == "--hosted-mcp-routing" {
			return true
		}
	}
	if env == nil {
		return false
	}
	app, err := env(pid, "GROK_AGENT_HOST_HOST_APP_NAME")
	return err == nil && app == "grok-build-tui"
}

const grokActiveSessionsMaxBytes = 1 << 20

// GrokSessionArg returns the native session ID passed to the Grok terminal.
func GrokSessionArg(args []string) string {
	for i := 1; i < len(args); i++ {
		if args[i] == "--session-id" && i+1 < len(args) {
			return strings.TrimSpace(args[i+1])
		}
		if v, ok := strings.CutPrefix(args[i], "--session-id="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// GrokActiveSession reads the owned registry and matches the pinned host. The
// second result distinguishes an absent file from evidence that failed to verify.
func GrokActiveSession(grokDir string, hostPID int, hostStart int64) (string, bool) {
	if !filepath.IsAbs(grokDir) || hostPID <= 1 || hostStart <= 0 {
		return "", false
	}
	path := filepath.Join(grokDir, "active_sessions.json")
	f, err := OpenOwned(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false
		}
		return "", true
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, grokActiveSessionsMaxBytes+1))
	if err != nil || len(data) > grokActiveSessionsMaxBytes {
		return "", true
	}
	type activeSession struct {
		SessionID string          `json:"session_id"`
		PID       int             `json:"pid"`
		PIDStart  json.RawMessage `json:"pid_start"`
	}
	var list []activeSession
	if json.Unmarshal(data, &list) != nil {
		return "", true
	}
	var match string
	for _, entry := range list {
		if entry.PID != hostPID || entry.SessionID == "" {
			continue
		}
		rawStart := strings.TrimSpace(string(entry.PIDStart))
		if rawStart != "" && rawStart != "null" {
			var parsed int64
			if json.Unmarshal(entry.PIDStart, &parsed) != nil || parsed != hostStart {
				continue
			}
		}
		if match != "" && match != entry.SessionID {
			return "", true
		}
		match = entry.SessionID
	}
	return match, true
}

// AgentProcess also recognizes a pinned Grok registry entry or a native session marker
// introduced by the process. Inherited markers alone do not identify a second agent.
func AgentProcess(executable string, args []string, pid, parent int, env func(int, string) (string, error), start func(int) (int64, error)) bool {
	if AgentCommand(executable, args) {
		return true
	}
	if env == nil {
		return false
	}
	if GrokSessionArg(args) != "" && start != nil {
		dir, err := env(pid, "GROK_HOME")
		if err == nil && dir == "" {
			if home, err := env(pid, "HOME"); err == nil && filepath.IsAbs(home) {
				dir = filepath.Join(home, ".grok")
			}
		}
		if filepath.IsAbs(dir) {
			if stamp, err := start(pid); err == nil {
				if id, _ := GrokActiveSession(dir, pid, stamp); id != "" {
					return true
				}
			}
		}
	}
	if parent <= 1 {
		return false
	}
	for _, name := range []string{"GROK_SESSION_ID", "CLAUDE_CODE_SESSION_ID", "CLAUDECODE"} {
		value, err := env(pid, name)
		if err != nil || value == "" {
			continue
		}
		inherited, err := env(parent, name)
		if err == nil && value != inherited {
			return true
		}
	}
	return false
}
