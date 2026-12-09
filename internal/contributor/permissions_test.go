package contributor

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/setup"
)

// Use the daemon's admitted-family source, including command-only families, rather
// than a second hard-coded list that could silently omit a future family.
func TestAdmittedFamiliesHavePermissionGuidance(t *testing.T) {
	for _, family := range core.SupportedFamilies() {
		t.Run(family, func(t *testing.T) {
			var familyGuide, core bytes.Buffer
			if err := setup.GuideSection(family, "family", &familyGuide); err != nil {
				t.Fatalf("admitted family has no guide: %v", err)
			}
			if err := setup.Guide(family, &core); err != nil {
				t.Fatal(err)
			}
			for _, required := range []string{"### Recommended permissions", "docs/PERMISSIONS.md"} {
				if !strings.Contains(familyGuide.String(), required) {
					t.Errorf("admitted family %s guide omits %s", family, required)
				}
			}
			if !strings.Contains(core.String(), "This guide comes from the installed binary") {
				t.Errorf("admitted family %s core omits the installed-binary sentence", family)
			}
			if strings.Count(familyGuide.String(), "### Recommended permissions") != 1 {
				t.Fatal("guide should contain only its own family's recommendations")
			}
		})
	}
}
