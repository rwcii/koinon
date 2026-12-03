package contributor

import (
	"strings"
	"testing"
)

func TestPickupReadBudget(t *testing.T) {
	for _, name := range []string{"handoff", "pickup"} {
		text := read(t, "agents/skills/"+name+"/SKILL.md")
		if len(text) > 8*1024 {
			t.Errorf("%s grew past 8 KiB: %d bytes", name, len(text))
		}
		if !strings.Contains(text, "6144 bytes") || !strings.Contains(text, "4096 bytes") {
			t.Errorf("%s is missing the snapshot or progress-note byte limit", name)
		}
	}
	pickup := read(t, "agents/skills/pickup/SKILL.md")
	for _, marker := range []string{"20,000 added tokens", "one inbox page (limit 5)", "one summary page", "limit: 5", "--repository", "--section managed-cycle", "only for handoff-named cards", "end this turn"} {
		if !strings.Contains(pickup, marker) {
			t.Errorf("pickup budget lacks %q", marker)
		}
	}
	for _, expanded := range []string{"gh pr list", "gh issue list", "page by page", "to the last page"} {
		if strings.Contains(pickup, expanded) {
			t.Errorf("pickup expands the read scope with %q", expanded)
		}
	}
}
