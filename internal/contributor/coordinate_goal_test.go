package contributor

import (
	"strings"
	"testing"
)

// #895: before a timeline, a card, or a report that a goal is not possible, the
// coordinator works out the shortest path from the goal and the known facts. It reads
// the code each claim depends on, keeps the checks that prove correctness, and puts
// peer findings together before a card. A not-possible report names an alternative
// that was examined. PDR 002 Decision 5 holds that rule.
func TestCoordinateWorksBackFromTheGoal(t *testing.T) {
	skill := read(t, "agents/skills/coordinate/SKILL.md")
	for _, phrase := range []string{
		"shortest path from the goal and the known facts",
		"not possible",
		"at least one alternative",
		"checks that prove correctness",
		"Read the code that each claim",
		"peer findings together",
		"keep it; do not start a second one.",
		"send the key only when it still shows the same command or diff",
		"PDR 002, Decision 5",
	} {
		if !strings.Contains(skill, phrase) {
			t.Errorf("coordinate skill lacks %q", phrase)
		}
	}
	record := read(t, "docs/product/pdr/002-native-wake-terminal-interaction.md")
	for _, phrase := range []string{
		"#895",
		"shortest path from the goal and the known facts",
		"at least one alternative",
		"checks that prove correctness",
		"Read the code that each claim",
		"peer findings together",
	} {
		if !strings.Contains(record, phrase) {
			t.Errorf("PDR 002 lacks %q", phrase)
		}
	}
	if !strings.Contains(read(t, "CHANGELOG.md"), "#895") {
		t.Error("CHANGELOG has no #895 entry")
	}
}
