package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Criteria for #818, recorded before the facts state carries a reason.
//
// A project facts file is plain UTF-8 of at most 64 KiB. Before the first "## " heading,
// only blank lines and "# " titles are allowed. The file needs Version 1, Skill equal to
// the catalog item name, and Sources with at least one "- " path that is repository-relative
// and clean, with no backslash, colon, hash or backtick. Every other "## " heading appears
// once and is a heading the skill declares. A present heading needs text. A required heading
// must be present.
//
// library_state reports repository_facts.state invalid with a fixed repository_facts.reason
// for each refusal: unexpected_preamble, duplicate_heading, invalid_version, skill_mismatch,
// missing_sources, invalid_source_path, undeclared_heading, empty_facts, invalid_utf8 and
// control_characters. A missing or empty required heading stays incomplete with missing_fact.
// The reproduction is .koinon/skills/pair.md: a bare AGENTS.md source line is
// invalid/invalid_source_path, and "- AGENTS.md" is present-valid with no reason.
// A file larger than 64 KiB stops at the bounded read as inspection-error/item_too_large.
// ParseFactValues reports invalid_facts_schema for a nil schema and facts_too_large for
// oversized bytes.
func TestInspectFactsReportsParseReasonCodes(t *testing.T) {
	c, err := Embedded("test")
	if err != nil {
		t.Fatal(err)
	}
	validPair := "# Repository facts — pair\n\n## Version\n1\n## Skill\npair\n## Sources\n- AGENTS.md\n"
	validCheck := "# Repository facts — check\n\n## Version\n1\n## Skill\ncheck\n## Sources\n- AGENTS.md\n## Base branch\norigin/develop\n## Required checks\ngo test ./...\n"

	for _, tc := range []struct {
		name       string
		itemID     string
		filename   string
		content    []byte
		wantState  string
		wantReason string
	}{
		{
			name:       "valid pair facts",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte(validPair),
			wantState:  "present-valid",
			wantReason: "",
		},
		{
			name:       "source missing bullet prefix",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte(strings.Replace(validPair, "- AGENTS.md", "AGENTS.md", 1)),
			wantState:  "invalid",
			wantReason: "invalid_source_path",
		},
		{
			name:       "source absolute path",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte(strings.Replace(validPair, "- AGENTS.md", "- /etc/passwd", 1)),
			wantState:  "invalid",
			wantReason: "invalid_source_path",
		},
		{
			name:       "source not clean",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte(strings.Replace(validPair, "- AGENTS.md", "- docs/../AGENTS.md", 1)),
			wantState:  "invalid",
			wantReason: "invalid_source_path",
		},
		{
			name:       "source parent path",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte(strings.Replace(validPair, "- AGENTS.md", "- ../AGENTS.md", 1)),
			wantState:  "invalid",
			wantReason: "invalid_source_path",
		},
		{
			name:       "source disallowed character",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte(strings.Replace(validPair, "- AGENTS.md", "- AGENTS.md#top", 1)),
			wantState:  "invalid",
			wantReason: "invalid_source_path",
		},
		{
			name:       "empty file",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte(""),
			wantState:  "invalid",
			wantReason: "empty_facts",
		},
		{
			name:       "invalid UTF-8",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte{0xff, 0xfe},
			wantState:  "invalid",
			wantReason: "invalid_utf8",
		},
		{
			name:       "control characters",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte(validPair + "\x07"),
			wantState:  "invalid",
			wantReason: "control_characters",
		},
		{
			name:       "unexpected preamble",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte("plain line before headings\n" + validPair),
			wantState:  "invalid",
			wantReason: "unexpected_preamble",
		},
		{
			name:       "duplicate heading",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte(validPair + "## Sources\n- README.md\n"),
			wantState:  "invalid",
			wantReason: "duplicate_heading",
		},
		{
			name:       "invalid version",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte(strings.Replace(validPair, "## Version\n1", "## Version\n2", 1)),
			wantState:  "invalid",
			wantReason: "invalid_version",
		},
		{
			name:       "skill mismatch",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte(strings.Replace(validPair, "## Skill\npair", "## Skill\ncheck", 1)),
			wantState:  "invalid",
			wantReason: "skill_mismatch",
		},
		{
			name:       "missing sources",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte("# Facts\n## Version\n1\n## Skill\npair\n## Sources\n\n"),
			wantState:  "invalid",
			wantReason: "missing_sources",
		},
		{
			name:       "undeclared heading",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte(validPair + "## Sources [source: AGENTS.md]\n- AGENTS.md\n"),
			wantState:  "invalid",
			wantReason: "undeclared_heading",
		},
		{
			name:       "missing required fact",
			itemID:     "skill.check",
			filename:   ".koinon/skills/check.md",
			content:    []byte("# Facts\n## Version\n1\n## Skill\ncheck\n## Sources\n- AGENTS.md\n"),
			wantState:  "incomplete",
			wantReason: "missing_fact",
		},
		{
			name:       "empty present fact",
			itemID:     "skill.check",
			filename:   ".koinon/skills/check.md",
			content:    []byte(validCheck + "## Conditional checks\n\n"),
			wantState:  "incomplete",
			wantReason: "missing_fact",
		},
		{
			name:       "oversized file on disk",
			itemID:     "skill.pair",
			filename:   ".koinon/skills/pair.md",
			content:    []byte(validPair + strings.Repeat(" ", MaxItemBytes)),
			wantState:  "inspection-error",
			wantReason: "item_too_large",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dest := filepath.Join(root, filepath.FromSlash(tc.filename))
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dest, tc.content, 0o644); err != nil {
				t.Fatal(err)
			}
			ctx := InspectionContext{Family: "codex", Scope: "project", ProjectRoot: root, Repository: "/synthetic/common"}
			got := (Inspector{}).InspectItem(c, ctx, tc.itemID, nil).Facts
			if got == nil || got.State != tc.wantState || got.Reason != tc.wantReason {
				t.Fatalf("facts state = %+v, want state=%q reason=%q", got, tc.wantState, tc.wantReason)
			}
		})
	}

	var parseErr FactParseError
	if _, err := ParseFactValues([]byte(validPair), "pair", nil); !errors.As(err, &parseErr) || parseErr.Code != "invalid_facts_schema" {
		t.Fatalf("nil schema err = %v", err)
	}
	if _, err := ParseFactValues(make([]byte, MaxItemBytes+1), "pair", &Facts{Version: 1}); !errors.As(err, &parseErr) || parseErr.Code != "facts_too_large" {
		t.Fatalf("oversized err = %v", err)
	}
}

func TestCoordinateRetiredFactHeadingsIgnored(t *testing.T) {
	c, err := Embedded("test")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dest := filepath.Join(root, ".koinon", "skills", "coordinate.md")
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	content := `# Repository facts — coordinate

## Version
1
## Skill
coordinate
## Sources
- AGENTS.md

## Watch interval
20s
## Watch lines
80
## Check interval
5m
`
	if err := os.WriteFile(dest, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := InspectionContext{Family: "codex", Scope: "project", ProjectRoot: root, Repository: "/synthetic/common"}
	got := (Inspector{}).InspectItem(c, ctx, "skill.coordinate", nil).Facts
	if got == nil || got.State != "present-valid" || got.Reason != "" {
		t.Fatalf("retired coordinate facts = %+v, want present-valid with empty reason", got)
	}
}
