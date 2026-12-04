package platform

import (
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
