package platform

import (
	"path/filepath"
	"strings"
)

// CleanExecutablePath removes the " (deleted)" suffix that Linux appends to
// /proc/<pid>/exe when an executable file is replaced while the process runs (#845).
func CleanExecutablePath(executable string) string {
	return strings.TrimSuffix(executable, " (deleted)")
}

// ClaudeCommand reports whether a process with this executable and these arguments is
// Claude Code. The native installer runs `claude` from .../claude/versions/<version>; an
// npm installation runs node with the @anthropic-ai/claude-code entry point.
func ClaudeCommand(executable string, args []string) bool {
	executable = CleanExecutablePath(executable)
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
// Linux appends " (deleted)" to the /proc/PID/exe target after the file is replaced.
func GrokExecutable(executable string) bool {
	switch filepath.Base(CleanExecutablePath(executable)) {
	case "grok", "grok-native", "grok-linux-x86_64", "grok-linux-aarch64":
		return true
	default:
		return false
	}
}

// AgentCommand reports whether a process with this executable and these arguments runs an
// agent CLI: Claude Code, Codex, agy, OpenCode or Grok.
func AgentCommand(executable string, args []string) bool {
	if ClaudeCommand(executable, args) {
		return true
	}
	names := []string{CleanExecutablePath(executable)}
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
