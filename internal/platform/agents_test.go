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
		{"literal deleted-suffix x86_64 executable", "/synthetic/grok-linux-x86_64 (deleted)", "other", false, false},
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
