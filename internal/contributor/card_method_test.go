package contributor

import (
	"path/filepath"
	"strings"
	"testing"
)

// The card method keeps filing at once, and a lead reviews a claim before relay
// (PDR 005, Decision 5; #955, #956).
func TestCardMethodKeepsAtOnceAndReviewBeforeRelay(t *testing.T) {
	guide := strings.Join(strings.Fields(strings.ToLower(read(t, filepath.Join("internal", "setup", "guide.go")))), " ")
	card := strings.Join(strings.Fields(strings.ToLower(read(t, filepath.Join("agents", "skills", "card", "SKILL.md")))), " ")
	manage := strings.Join(strings.Fields(strings.ToLower(read(t, filepath.Join("agents", "skills", "manage", "SKILL.md")))), " ")
	if !strings.Contains(guide, "decision_create at once") {
		t.Fatal("guide dropped filing at once")
	}
	if !strings.Contains(guide, "card skill") {
		t.Fatal("guide Decisions section does not link the card skill")
	}
	if !strings.Contains(card, "at once") {
		t.Fatal("card skill dropped filing at once")
	}
	if !strings.Contains(manage, "review before you relay") {
		t.Fatal("manage has no review before you relay")
	}
}
