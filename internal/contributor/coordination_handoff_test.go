package contributor

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestCoordinationAndHandoffFourCycleRequirements checks that the canonical coordinate,
// handoff and pickup skills cover the four-cycle failure modes of #828 (WDR 002 Decision 3;
// WDR 005 Decision 5): source-checked claim judgement before relay, one lead/design,
// judgements in force separate from proposals without a runtime gate, role direction,
// review-first next steps, and primary-source doubt verification on pickup.
func TestCoordinationAndHandoffFourCycleRequirements(t *testing.T) {
	cases := []struct {
		skill   string
		phrases []string
	}{
		{
			skill: "coordinate",
			phrases: []string{
				"read the primary source and judge each member claim before relaying it",
				"one lead and one design for shared work",
				"check the premise against primary sources before writing a decision card",
				"one scope per card",
				"use existing approvals",
				"corrections made",
				"current team size",
				"inbox rate",
				"context cycles today",
				"refused attempt in one terminal line",
			},
		},
		{
			skill: "handoff",
			phrases: []string{
				"## judgements in force",
				"role direction",
				"review-first",
				"not blocked by any runtime gate",
			},
		},
		{
			skill: "pickup",
			phrases: []string{
				"restate this session's role",
				"read a primary source for the top unresolved doubt",
				"reassess current work",
				"what you question first",
				"today's handoff count",
			},
		},
	}
	for _, tc := range cases {
		rel := filepath.Join("agents", "skills", tc.skill, "SKILL.md")
		text := strings.Join(strings.Fields(strings.ToLower(read(t, rel))), " ")
		for _, phrase := range tc.phrases {
			if !strings.Contains(text, strings.ToLower(phrase)) {
				t.Errorf("%s SKILL.md missing #828 requirement %q", tc.skill, phrase)
			}
		}
	}
	handoffText := read(t, filepath.Join("agents", "skills", "handoff", "SKILL.md"))
	judgementsIdx := strings.Index(handoffText, "## Judgements in force")
	proposalsIdx := strings.Index(handoffText, "## My proposals not yet raised")
	if judgementsIdx < 0 || proposalsIdx < 0 || judgementsIdx >= proposalsIdx {
		t.Errorf("handoff SKILL.md must place Judgements in force before My proposals not yet raised")
	}
}
