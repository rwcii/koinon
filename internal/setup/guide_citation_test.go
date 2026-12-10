package setup

import (
	"bytes"
	"strings"
	"testing"
)

// The guide names a decision by its reference and leaves the citation rule to the project
// (#580). It gives the record form and names no record file or record tool (#623).
func TestGuideLeavesDecisionCitationToTheProject(t *testing.T) {
	for family := range guideFamily {
		var out bytes.Buffer
		if err := GuideSection(family, "decisions", &out); err != nil {
			t.Fatal(err)
		}
		text := out.String()
		for _, bad := range []string{"DECISIONS.md", "Cite ", "cite the decision", "decision_record", "decision record --", "Decision record fact", "by its card reference"} {
			if strings.Contains(text, bad) {
				t.Fatalf("%s guide holds %q", family, bad)
			}
		}
		flat := strings.Join(strings.Fields(text), " ")
		for _, want := range []string{"The repository record holds the decision itself and is its source",
			"cite neither the card reference nor the verdict ID as the source, because both exist only in this machine's store",
			"How a project cites its decisions is that project's own rule.", "in the ADR, PDR, WDR or sprint document that holds the rule",
			"Koinon writes no record file.", "Decided by (the person's name, not a role), Date, Context (the question and the options), Decision, Reason and scope, and Review when",
			"Put a declined decision into the record's Alternatives Considered.",
			"An approved verdict applies only to the card revision the maintainer approved; editing card text or commands creates a new revision that requires its own verdict (PDR 005, Decision 3).",
			"koinon decision export --as FAMILY:ID PATH"} {
			if !strings.Contains(flat, want) {
				t.Fatalf("%s guide lacks %q", family, want)
			}
		}
	}
}

func TestFamilySectionStopsBeforeReviewCheckouts(t *testing.T) {
	for family := range guideFamily {
		var familyText, review bytes.Buffer
		if err := GuideSection(family, "family", &familyText); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(familyText.String(), "### Review checkouts") {
			t.Fatalf("%s family section includes review checkouts", family)
		}
		if err := GuideSection(family, "review-checkouts", &review); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(review.String(), "### Review checkouts") {
			t.Fatalf("%s review section lacks its heading", family)
		}
	}
}

func TestAgyGuideDocumentsCompoundCommandLimit(t *testing.T) {
	var out bytes.Buffer
	if err := GuideSection("agy", "family", &out); err != nil {
		t.Fatal(err)
	}
	flat := strings.Join(strings.Fields(out.String()), " ")
	for _, want := range []string{
		"compound commands",
		"multi-line scripts",
		"PreToolUse hook allow",
		"permissionOverrides",
		"standalone terminal call",
	} {
		if !strings.Contains(flat, want) {
			t.Fatalf("agy guide lacks %q", want)
		}
	}
}
