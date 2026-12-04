package contributor

import (
	"strings"
	"testing"
)

// #892: every Koinon monitor uses push wakes with no timed model wakes, and the coordinator
// only coordinates (Role section, push-monitor Section 1, no post-answer message in Section 2
// item 6, blocking-fact checks in Section 3 item 3 as updated by #900, and #853 allow rules).
func TestCoordinatePushWakeAndRole(t *testing.T) {
	text := read(t, "agents/skills/coordinate/SKILL.md")
	for _, want := range []string{
		"## Role",
		"does not repeat the pair's review",
		"WDR 002, Decision 7",
		"merge-prompt checks in Section 2",
		"## 1. Subscribe to push monitors",
		"Do not build a timed polling loop or a timed model wake",
		"koinon monitor team start",
		"koinon monitor pr start",
		"koinon hook claude-notification",
		"Do not send a message to the member after answering an approved prompt",
		"At a wait, check the blocking fact in that turn or ask the seat that owns it.",
		"PR subscriptions for later changes. The pair and the review bot own their reviews.",
		"#853",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("agents/skills/coordinate/SKILL.md lacks %q", want)
		}
	}
	for _, forbidden := range []string{
		"does not check the pair's work again",
		"## 1. Start the prompt watch",
		"## 3. Check the team at an interval",
		"Start one watch over each member's pane except your own",
	} {
		if strings.Contains(text, forbidden) {
			t.Errorf("agents/skills/coordinate/SKILL.md still contains %q", forbidden)
		}
	}
}
