package contributor

import (
	"strings"
	"testing"
)

// #892: every Koinon monitor uses push wakes with no timed model wakes, and the coordinator
// only coordinates (Role section, push-monitor Section 1, post-answer message kept in Section 2
// item 6, blocking-fact checks in Section 3 item 3 as updated by #900, and #853 allow rules).
func TestCoordinatePushWakeAndRole(t *testing.T) {
	text := read(t, "agents/skills/coordinate/SKILL.md")
	for _, want := range []string{
		"## Role",
		"WDR 002, Decision 7",
		"merge-prompt checks in Section 2",
		"## 1. Subscribe to push monitors",
		"Do not build a timed polling loop or a timed model wake",
		"koinon monitor team start",
		"koinon monitor pr start",
		"koinon monitor list --as FAMILY:ID",
		"report the error that start returns",
		"pr_monitor_limit",
		"koinon hook claude-notification",
		"After answering a prompt, send the member one short Koinon message",
		"At a wait, check the blocking fact in that turn or ask the seat that owns it.",
		"PR subscriptions for later changes. The pair and the review bot own their reviews.",
		"#853",
		"the visible one-time approval option when step 2 confirms the action is approved",
		"When a tool or approval check refuses an approved action, use the blocker-card procedure",
		"actively reject the prompt in the",
		"immediate-select reject digit",
		"read the highlighted",
		"dialog is gone with no tool output",
		"#980",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("agents/skills/coordinate/SKILL.md lacks %q", want)
		}
	}
	if strings.Count(text, "koinon monitor list") != strings.Count(text, "koinon monitor list --as FAMILY:ID") {
		t.Error(`agents/skills/coordinate/SKILL.md gives "koinon monitor list" without --as FAMILY:ID`)
	}
	for _, forbidden := range []string{
		"does not check the pair's work again",
		"Do not send a message to the member after answering an approved prompt",
		"## 1. Start the prompt watch",
		"## 3. Check the team at an interval",
		"Start one watch over each member's pane except your own",
		"outside the member's approved work, do not answer it",
	} {
		if strings.Contains(text, forbidden) {
			t.Errorf("agents/skills/coordinate/SKILL.md still contains %q", forbidden)
		}
	}
}
