package contributor

import (
	"strings"
	"testing"
)

func TestPickupReadBudget(t *testing.T) {
	// WDR 005, Decision 2 allocates up to 8 KiB per skill within the pickup budget.
	for _, name := range []string{"handoff", "pickup"} {
		text := read(t, "agents/skills/"+name+"/SKILL.md")
		if len(text) > 8*1024 {
			t.Errorf("%s grew past 8 KiB: %d bytes", name, len(text))
		}
		if !strings.Contains(text, "6144 bytes") || !strings.Contains(text, "4096 bytes") {
			t.Errorf("%s is missing the snapshot or progress-note byte limit", name)
		}
	}
	handoff := read(t, "agents/skills/handoff/SKILL.md")
	for _, marker := range []string{"beside each maintainer-waiting step", "file it at once", "unfiled and unverified"} {
		if !strings.Contains(handoff, marker) {
			t.Errorf("handoff skill lacks %q", marker)
		}
	}
	pickup := read(t, "agents/skills/pickup/SKILL.md")
	for _, marker := range []string{"managed and manual pickup orientation", "20,000 added tokens", "one inbox page", "one summary page", "one `decision_pending` page", "--repository", "--section managed-cycle", "only for handoff-named cards", "reuse any match (save ref)", "save `pending: REF` in `progress.md` before filing", "still-unanswered maintainer wait once", "file an absent `pending: REF`", "including filing an unreferenced wait", "never refile", "resumed_next_turn", "Continue in the same turn after reporting and read any remaining pages as needed."} {
		if !strings.Contains(pickup, marker) {
			t.Errorf("pickup budget lacks %q", marker)
		}
	}
}
