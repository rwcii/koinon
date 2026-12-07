package contributor

import (
	"strings"
	"testing"
)

func TestBundleReviewedBranchesProcedure(t *testing.T) {
	cases := []struct {
		path    string
		phrases []string
	}{
		{
			path: "agents/skills/ship/SKILL.md",
			phrases: []string{
				"## Bundling reviewed branches",
				"WDR 004, Decision 2",
				"single pull request allowed by the project's PR limit",
				"required reviews",
				"merge conflict that cannot be resolved cleanly",
				"bounded review of the bundle's merge resolutions",
				"disposition under the project's review and preflight procedure",
				"fix findings that block review or preflight on the bundle branch",
				"remove the item that has the blocking finding from the bundle",
				"lists every issue the bundle closes",
			},
		},
		{
			path: "agents/skills/sprint/SKILL.md",
			phrases: []string{
				"bundle pull request through the bundle path of `ship` (WDR 004, Decision 2)",
				"exact-head reviews intact",
			},
		},
		{
			path: "agents/skills/release/SKILL.md",
			phrases: []string{
				"merged bundles",
				"dated release notes list the issues delivered by each bundle (WDR 004, Decision 2)",
			},
		},
		{
			path: "docs/engineering/wdr/004-publication-and-verification.md",
			phrases: []string{
				"**Bundling reviewed branches (#894):**",
				"Robert Capps",
				"bundle your PRs",
				"Bundle procedure (agents' design)",
				"one bounded review of its merge resolutions",
				"fix findings that block review or preflight on the bundle branch",
				"record the disposition of any non-blocking finding",
				"One issue per pull request only (#894)",
			},
		},
	}
	for _, tc := range cases {
		normalized := strings.Join(strings.Fields(read(t, tc.path)), " ")
		for _, phrase := range tc.phrases {
			if !strings.Contains(normalized, phrase) {
				t.Errorf("%s missing %q", tc.path, phrase)
			}
		}
	}
}
