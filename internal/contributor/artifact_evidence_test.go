package contributor

import (
	"strings"
	"testing"
)

// TestBuiltArtifactCheckFactsAndRedaction verifies Koinon's own Built artifact checks
// entry for ./cmd/koinon and the check skill's output redaction rule (#864; WDR 003, Decision 2).
func TestBuiltArtifactCheckFactsAndRedaction(t *testing.T) {
	facts := strings.Join(strings.Fields(read(t, ".koinon/skills/check.md")), " ")
	for _, want := range []string{
		"## Built artifact checks",
		"./cmd/koinon",
		"private temporary path",
		"KOINON_BUILT_BINARY",
		`"$KOINON_BUILT_BINARY" version`,
		"tested commit",
	} {
		if !strings.Contains(facts, want) {
			t.Errorf(".koinon/skills/check.md missing %q", want)
		}
	}
	skill := strings.Join(strings.Fields(strings.ToLower(read(t, "agents/skills/check/SKILL.md"))), " ")
	for _, want := range []string{
		"before sharing artifact output in review text",
		"private paths, credentials and private identifiers",
		"local exit status and the safe output",
	} {
		if !strings.Contains(skill, want) {
			t.Errorf("agents/skills/check/SKILL.md missing %q", want)
		}
	}
}
