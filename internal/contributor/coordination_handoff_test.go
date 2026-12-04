package contributor

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestCoordinationAndHandoffFourCycleRequirements checks that the canonical coordinate,
// handoff and pickup skills cover the four-cycle failure modes of #828 (WDR 002 Decision 3;
// WDR 005 Decision 5): review-before-relay as step 1 of team checks with decision/fix-loop
// questions and split recommendation, porting of shared work, narrow approved-action refusal
// reporting without blanket rules, full Judgements in force fields with no runtime gate,
// role direction with corrections, review-first next steps, and primary-source doubt
// verification with clear fallback paths on pickup.
func TestCoordinationAndHandoffFourCycleRequirements(t *testing.T) {
	cases := []struct {
		skill   string
		phrases []string
	}{
		{
			skill: "coordinate",
			phrases: []string{
				"## review before you relay",
				"is it true; should the thing exist; does a record, a standing decision or a catalog skill cover it; is it the smallest fix for the class; is it a fix loop",
				"1. review before you relay:",
				"have the other members port the shared implementation",
				"read the premise source first",
				"one card for one file or scope",
				"use existing approvals",
				"tool or an approval check refuses an action that is already approved, report the refused attempt in one terminal line, reuse the existing approval with no duplicate card for the same approval, and open one immediate blocker card with the exact command and the refusal text",
				"corrections made",
				"team size",
				"inbox rate",
				"context cycles today",
				"recommend splitting the workload",
			},
		},
		{
			skill: "handoff",
			phrases: []string{
				"## judgements in force",
				"deliverable or member",
				"what it builds and why",
				"the decider",
				"accepted",
				"unverified",
				"rulings given",
				"what to check next",
				"changed understanding",
				"role direction",
				"each correction of the role",
				"review-first",
				"not blocked by any runtime gate",
			},
		},
		{
			skill: "pickup",
			phrases: []string{
				"restate this session's role",
				"no role direction or role correction",
				"read one primary source for the top unresolved doubt",
				"whether the work in flight still serves the goal",
				"no open doubt",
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
	coordText := read(t, filepath.Join("agents", "skills", "coordinate", "SKILL.md"))
	reviewIdx := strings.Index(coordText, "## Review before you relay")
	watchIdx := strings.Index(coordText, "## 1. Subscribe to push monitors")
	if reviewIdx < 0 || watchIdx < 0 || reviewIdx >= watchIdx {
		t.Errorf("coordinate SKILL.md must place Review before you relay before section 1")
	}
	handoffText := read(t, filepath.Join("agents", "skills", "handoff", "SKILL.md"))
	judgementsIdx := strings.Index(handoffText, "## Judgements in force")
	proposalsIdx := strings.Index(handoffText, "## My proposals not yet raised")
	if judgementsIdx < 0 || proposalsIdx < 0 || judgementsIdx >= proposalsIdx {
		t.Errorf("handoff SKILL.md must place Judgements in force before My proposals not yet raised")
	}
}
