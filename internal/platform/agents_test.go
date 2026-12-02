package platform

import "testing"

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
		{"deleted x86_64 executable", "/synthetic/grok-linux-x86_64 (deleted)", "other", true, true},
		{"x86_64 argv only", "/synthetic/other", "/synthetic/grok-linux-x86_64", false, true},
		{"aarch64 argv only", "/synthetic/other", "/synthetic/grok-linux-aarch64", false, true},
		{"unlisted architecture", "/synthetic/grok-linux-riscv64", "grok-linux-riscv64", false, false},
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

func TestDeletedExecutableAgentChecks(t *testing.T) {
	for _, tc := range []struct {
		name       string
		executable string
		claude     bool
		agent      bool
	}{
		{"claude deleted", "/synthetic/bin/claude (deleted)", true, true},
		{"codex deleted", "/synthetic/bin/codex (deleted)", false, true},
		{"agy deleted", "/synthetic/bin/agy (deleted)", false, true},
		{"opencode deleted", "/synthetic/bin/opencode (deleted)", false, true},
		{"grok deleted", "/synthetic/bin/grok (deleted)", false, true},
		{"other deleted", "/synthetic/bin/other (deleted)", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"other"}
			if got := ClaudeCommand(tc.executable, args); got != tc.claude {
				t.Errorf("ClaudeCommand(%q, %q) = %v, want %v", tc.executable, args, got, tc.claude)
			}
			if got := AgentCommand(tc.executable, args); got != tc.agent {
				t.Errorf("AgentCommand(%q, %q) = %v, want %v", tc.executable, args, got, tc.agent)
			}
		})
	}
}
