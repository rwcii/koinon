package contributor

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPairQualityReport(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq is unavailable")
	}
	base := t.TempDir()
	bin := filepath.Join(base, "bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, data string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(base, name), []byte(data), mode); err != nil {
			t.Fatal(err)
		}
	}
	fixture := func(name string, value any) {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		write(name, string(data), 0o600)
	}
	write("bin/gh", `#!/bin/sh
set -eu
[ "$1" = api ]
shift
paged=false
if [ "$1" = --paginate ]; then
  paged=true
  shift
fi
case $1 in
  repos/example/project/milestones\?*) file=milestones ;;
  repos/example/project/issues\?milestone=18\&*) file=issues ;;
  repos/example/project/pulls/11) file=pr11 ;;
  repos/example/project/pulls/12) file=pr12 ;;
  repos/example/project/pulls/13) file=pr13 ;;
  repos/example/project/issues/11/comments\?*) file=comments11 ;;
  repos/example/project/issues/12/comments\?*) file=comments12 ;;
  repos/example/project/issues/31/comments\?*) file=comments31 ;;
  repos/example/project/pulls/11/commits\?*) file=commits11 ;;
  repos/example/project/pulls/12/commits\?*) file=commits12 ;;
  *) echo "unexpected endpoint: $1" >&2; exit 1 ;;
esac
printf '%s\n' "$file" >> "$PAIR_FIXTURES/calls"
if [ "$paged" = true ]; then
  jq -cj '.[]' "$PAIR_FIXTURES/$file"
else
  cat "$PAIR_FIXTURES/$file"
fi
`, 0o700)
	headA, headB, headC := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
	fixture("milestones", [][]any{{map[string]any{"title": "Earlier sprint", "number": 17}},
		{map[string]any{"title": "Sprint example", "number": 18}}})
	fixture("issues", [][]any{{map[string]any{"number": 11, "pull_request": map[string]any{}}, map[string]any{"number": 3}},
		{map[string]any{"number": 12, "pull_request": map[string]any{}}, map[string]any{"number": 13, "pull_request": map[string]any{}}}})
	fixture("pr11", map[string]any{"merged": true, "body": "Fixes #31, closes #31.\n\nWritten by: example-writer, codex, fallback-model", "head": map[string]any{"sha": headB}})
	fixture("pr12", map[string]any{"merged": true, "body": "Old PR with no writer line", "head": map[string]any{"sha": headA}})
	fixture("pr13", map[string]any{"merged": false, "head": map[string]any{"sha": headC}})
	fixture("commits11", [][]any{{map[string]any{"sha": headA}}, {map[string]any{"sha": headB}}})
	fixture("commits12", [][]any{{map[string]any{"sha": headC}}})
	write("provenance.tsv", headA+"\tnote-model\n"+headB+"\t\n", 0o600)

	trailer := func(reviewer, family, model, kind, head, verdict string, findings ...string) string {
		return "Verdict evidence.\n\n" + "```koinon-review\nreviewer: " + reviewer +
			"\nfamily: " + family + "\nmodel: " + model + "\nkind: " + kind +
			"\nhead: " + head + "\nverdict: " + verdict + "\n" +
			strings.Join(findings, "\n") + "\n```\n"
	}
	comment := func(id int, when, body string) map[string]any {
		return map[string]any{"id": id, "created_at": when, "updated_at": when, "body": body,
			"user": map[string]any{"login": "example-owner"}, "author_association": "OWNER",
			"html_url": "https://example.invalid/example/project/pull/11#issuecomment-20"}
	}
	observation := trailer("example-observer", "agy", "agy-model", "peer-review", headA, "pass")
	quoted := trailer("quoted-reviewer", "agy", "agy-model", "peer-review", headB, "pass")
	quoted = "> " + strings.ReplaceAll(strings.TrimSpace(quoted), "\n", "\n> ") + "\n"
	later := trailer("example-lens", "claude", "lens-model", "lens:code", headB, "reject",
		"finding: Medium "+headA+" same-head", "finding: Low "+headC+" different-head")
	duplicate := trailer("example-lens", "claude", "lens-model", "lens:code", headC, "reject",
		"finding: Medium "+headA+" same-head")
	fixture("comments31", [][]any{{comment(10, "2026-12-01T09:00:00Z",
		trailer("example-observer", "agy", "agy-model", "checkpoint", headA, "pass")),
		comment(15, "2026-12-01T09:05:00Z", "Ordinary issue discussion")}})
	fixture("comments11", [][]any{
		{comment(20, "2026-12-01T10:00:00Z", later)},
		{comment(21, "2026-12-01T10:00:00Z", duplicate),
			comment(30, "2026-12-01T11:00:00Z", "````text\n"+observation+"````\n\n"+quoted)},
	})
	edited := comment(11, "2026-12-01T09:00:00Z", observation)
	edited["updated_at"] = "2026-12-01T12:00:00Z"
	fixture("comments12", [][]any{
		{edited, comment(12, "2026-12-01T09:01:00Z", "Legacy review without a trailer")},
		{comment(25, "2026-12-01T10:00:00Z", later)},
	})

	write("pair-quality.sh", read(t, "scripts/pair-quality.sh"), 0o600)
	run := func(t *testing.T, selector ...string) ([][]string, string) {
		t.Helper()
		out := t.TempDir()
		args := []string{filepath.Join(base, "pair-quality.sh"), "--repo", "example/project", "--out", out,
			"--provenance", filepath.Join(base, "provenance.tsv")}
		cmd := exec.Command("sh", append(args, selector...)...)
		cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "PAIR_FIXTURES="+base)
		if result, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("pair-quality: %v\n%s", err, result)
		}
		read := func(name string) string {
			t.Helper()
			data, err := os.ReadFile(filepath.Join(out, name))
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
		parser := csv.NewReader(strings.NewReader(read("rows.tsv")))
		parser.Comma = '\t'
		rows, err := parser.ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return rows, read("report.md")
	}
	rows, report := run(t, "--milestone", "Sprint example")
	headings := rows[0]
	field := func(row []string, name string) string {
		t.Helper()
		index := slices.Index(headings, name)
		if index < 0 {
			t.Fatalf("missing column %s", name)
		}
		return row[index]
	}
	counts := map[string]int{}
	for _, row := range rows[1:] {
		kind, pr := field(row, "type"), field(row, "pr")
		if field(row, "reviewer") == "quoted-reviewer" {
			t.Fatalf("quoted trailer became a review row: %v", row)
		}
		counts[pr+"/"+kind]++
		switch {
		case kind == "pr" && pr == "11":
			if got := field(row, "writer_models"); got != "fallback-model,note-model" {
				t.Fatalf("writer models: %s", got)
			}
		case kind == "pr" && pr == "12":
			if got := field(row, "writer_models"); got != "unknown" {
				t.Fatalf("missing writer model: %s", got)
			}
		case kind == "finding":
			want := "unknown"
			if pr == "11" {
				want = "no"
				if field(row, "finding") == "same-head" {
					want = "yes"
					if field(row, "observer_family") != "agy" || field(row, "observer_model") != "agy-model" {
						t.Fatalf("missing observer evidence: %v", row)
					}
				}
			}
			if field(row, "observer_approved_first") != want || field(row, "comment") == "unknown" {
				t.Fatalf("want chronology %q, row: %v", want, row)
			}
		}
	}
	if calls, err := os.ReadFile(filepath.Join(base, "calls")); err != nil || strings.Count(string(calls), "comments31\n") != 1 {
		t.Fatalf("expected one read of linked issue comments, got %s", calls)
	}
	if counts["11/finding"] != 2 || counts["11/review"] != 4 || counts["12/finding"] != 2 ||
		counts["13/skipped"] != 1 || counts["13/review"] != 0 {
		t.Fatalf("row counts: %v", counts)
	}
	for _, snippet := range []string{"Merged PRs: 2", "Skipped PRs that have not merged: #13",
		"| codex | 1 |", "| note-model | 1 |", "| fallback-model | 1 |", "| unknown | 1 |",
		"| agy | 0 | 2 | 0 | 1 |", "| lens-model | 0 | 2 | 4 | 0 |"} {
		if !strings.Contains(report, snippet) {
			t.Fatalf("missing %q from report:\n%s", snippet, report)
		}
	}
	_, report = run(t, "--prs", "13,11,11")
	if !strings.Contains(report, "Merged PRs: 1") || !strings.Contains(report, "Skipped PRs that have not merged: #13") {
		t.Fatalf("explicit PR report:\n%s", report)
	}
	t.Run("shared issue", func(t *testing.T) {
		fixture("pr12", map[string]any{"merged": true, "body": "Fixes #31", "head": map[string]any{"sha": headC}})
		checkpoints := func(rows [][]string) []string {
			var prNumbers []string
			for _, row := range rows[1:] {
				if field(row, "type") == "review" && field(row, "kind") == "checkpoint" {
					prNumbers = append(prNumbers, field(row, "pr"))
				}
			}
			return prNumbers
		}
		rows, _ := run(t, "--prs", "11,12")
		if checkpointPRs := checkpoints(rows); !slices.Equal(checkpointPRs, []string{"11"}) {
			t.Fatalf("linked checkpoint attributed to PRs %v, want only its head's PR", checkpointPRs)
		}
		fixture("commits12", [][]any{{map[string]any{"sha": headA}, map[string]any{"sha": headC}}})
		rows, report := run(t, "--prs", "11,12")
		if len(checkpoints(rows)) != 0 || !strings.Contains(report, "Linked checkpoints without a unique reviewed PR: 1") {
			t.Fatalf("ambiguous checkpoint counted or not reported:\n%s", report)
		}
		fixture("pr12", map[string]any{"merged": true, "body": "Fixes #31", "head": map[string]any{"sha": headA}})
		rows, _ = run(t, "--prs", "11,12")
		if checkpointPRs := checkpoints(rows); !slices.Equal(checkpointPRs, []string{"12"}) {
			t.Fatalf("exact head attributed to PRs %v, want only its final head's PR", checkpointPRs)
		}
	})
	t.Run("unreadable linked issue", func(t *testing.T) {
		fixture("pr11", map[string]any{"merged": true, "body": "Fixes #31 and closes #32", "head": map[string]any{"sha": headB}})
		rows, report := run(t, "--prs", "11,13")
		if !strings.Contains(report, "Linked issue comments unavailable: PR #11, issue #32") || !strings.Contains(report, "Merged PRs: 1") {
			t.Fatalf("report omitted evidence gap or other results:\n%s", report)
		}
		for _, row := range rows[1:] {
			if field(row, "type") == "finding" && field(row, "finding") == "different-head" && field(row, "observer_approved_first") != "unknown" {
				t.Fatalf("missing linked evidence established a negative chronology: %v", row)
			}
		}
	})
	t.Run("author association", func(t *testing.T) {
		fixture("pr11", map[string]any{"merged": true, "body": "Written by: example-writer, codex, fallback-model", "head": map[string]any{"sha": headB}})
		memberPass := comment(40, "2026-12-01T08:00:00Z", trailer("member-observer", "agy", "member-model", "peer-review", headA, "pass"))
		memberPass["user"] = map[string]any{"login": "example-member"}
		memberPass["author_association"] = "MEMBER"
		collabReject := comment(41, "2026-12-01T09:00:00Z", trailer("collab-lens", "claude", "collab-model", "lens:code", headB, "reject", "finding: Medium "+headA+" verified-finding"))
		collabReject["user"] = map[string]any{"login": "example-collab"}
		collabReject["author_association"] = "COLLABORATOR"
		unassociated := comment(42, "2026-12-01T07:00:00Z", "UNASSOCIATED-BODY-SECRET\n\n"+trailer("outside-observer", "grok", "outside-model", "peer-review", headB, "pass"))
		unassociated["user"] = map[string]any{"login": "outside-user"}
		unassociated["author_association"] = "NONE"
		missingAuthor := map[string]any{"id": 43, "created_at": "2026-12-01T07:30:00Z", "updated_at": "2026-12-01T07:30:00Z",
			"body":     "MISSING-AUTHOR-BODY-SECRET\n\n" + trailer("ghost-observer", "deepseek", "ghost-model", "peer-review", headB, "pass"),
			"html_url": "https://example.invalid/example/project/pull/11#issuecomment-43"}
		fixture("comments11", [][]any{{memberPass, collabReject, unassociated, missingAuthor}})
		rows, report := run(t, "--prs", "11")
		if !strings.Contains(report, "Unverified review trailer comments excluded (missing or non-associated GitHub author): 2") {
			t.Fatalf("missing unverified author gap in report:\n%s", report)
		}
		for _, leaked := range []string{"UNASSOCIATED-BODY-SECRET", "MISSING-AUTHOR-BODY-SECRET", "outside-observer", "outside-model", "ghost-observer", "ghost-model"} {
			if strings.Contains(report, leaked) {
				t.Fatalf("unverified comment data %q leaked into report:\n%s", leaked, report)
			}
		}
		var sawMember, sawCollabFinding bool
		for _, row := range rows[1:] {
			rev := field(row, "reviewer")
			if rev == "outside-observer" || rev == "ghost-observer" {
				t.Fatalf("unverified author included in rows.tsv: %v", row)
			}
			if field(row, "type") == "review" && rev == "member-observer" {
				sawMember = true
			}
			if field(row, "type") == "finding" && field(row, "finding") == "verified-finding" {
				sawCollabFinding = true
				if field(row, "observer") != "member-observer" || field(row, "observer_approved_first") != "yes" {
					t.Fatalf("verified chronology broken: %v", row)
				}
			}
		}
		if !sawMember || !sawCollabFinding {
			t.Fatalf("missing associated author rows: member=%v finding=%v", sawMember, sawCollabFinding)
		}
	})
}

// WDR 003, Decision 3 defines the review trailer. PDR 008, Decision 5 covers the
// adopting project's closeout fact and report command.
func TestPairQualityTrailerAndCloseoutGuidance(t *testing.T) {
	for _, path := range []string{"agents/skills/peer-review/SKILL.md", "agents/skills/refusal-review/SKILL.md",
		"agents/skills/pair/SKILL.md", "agents/skills/preflight/SKILL.md", "scripts/preflight-publish.sh"} {
		if !strings.Contains(read(t, path), "koinon-review") {
			t.Errorf("%s omits the review trailer", path)
		}
	}
	if !strings.Contains(read(t, "agents/skills/preflight/SKILL.md"), "Review publish command must post") {
		t.Errorf("preflight SKILL.md omits explicit Review publish command trailer contract")
	}
	closeout := read(t, "agents/skills/sprint-closeout/SKILL.md")
	for _, text := range []string{"Pair quality report command", "Pair quality provenance command",
		"sprint used no agent pairs", "rows.tsv", "report.md"} {
		if !strings.Contains(closeout, text) {
			t.Errorf("sprint closeout omits %q", text)
		}
	}
}
