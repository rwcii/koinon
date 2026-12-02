package contributor

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestSprintCompletionEvidenceRequirements checks that the four canonical skills
// enforce tracked sprint plan publication, handoff/pickup chunk-state continuity,
// and coordinator completion evidence (WDR 002, Decision 7; #873).
func TestSprintCompletionEvidenceRequirements(t *testing.T) {
	cases := []struct {
		skill   string
		phrases []string
	}{
		{
			skill: "sprint",
			phrases: []string{
				"review that exact hash with peer-review",
				"governing integration branch or configured integration target",
				"normal publication process at sprint start",
				"pull request to the project's configured integration target",
				"every planned chunk and its state",
			},
		},
		{
			skill: "handoff",
			phrases: []string{
				"plan path",
				"governing branch",
				"full chunk list",
				"user-visible acceptance check",
			},
		},
		{
			skill: "pickup",
			phrases: []string{
				"plan path",
				"governing branch",
				"full chunk list",
				"user-visible acceptance check",
				"missing tracked plan as a defect",
				"continue the work that can proceed",
			},
		},
		{
			skill: "coordinate",
			phrases: []string{
				"each planned chunk has merged",
				"user-facing code path",
				"user-visible acceptance result",
				"absent from the governing branch",
			},
		},
	}
	for _, tc := range cases {
		rel := filepath.Join("agents", "skills", tc.skill, "SKILL.md")
		text := strings.Join(strings.Fields(strings.ToLower(read(t, rel))), " ")
		for _, phrase := range tc.phrases {
			if !strings.Contains(text, strings.ToLower(phrase)) {
				t.Errorf("%s SKILL.md missing requirement %q", tc.skill, phrase)
			}
		}
	}
}
