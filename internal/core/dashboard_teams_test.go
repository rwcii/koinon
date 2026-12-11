package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func initTeamSprintRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(CleanGitEnvironment(),
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q", "-b", "develop")
	sprintDir := filepath.Join(dir, "docs", "sprints", "2026-12-11-demo")
	chunksDir := filepath.Join(sprintDir, "chunks")
	if err := os.MkdirAll(chunksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sprintMD := strings.Join([]string{
		"# Demo Sprint",
		"",
		"| Chunk | Complete outcome | Issues | Depends on |",
		"| --- | --- | --- | --- |",
		"| [01 First chunk](chunks/01-first.md) | Ship first piece | #1 | none |",
		"| [02 Second chunk](chunks/02-second.md) | Ship second piece | #2 | 01 |",
		"| [03 Third chunk](chunks/03-third.md) | Ship third piece | #3 | 02 |",
		"| [04 Aged done chunk](chunks/04-done.md) | Verified earlier | #4 | none |",
		"",
	}, "\n")
	if err := os.WriteFile(filepath.Join(sprintDir, "sprint.md"), []byte(sprintMD), 0o644); err != nil {
		t.Fatal(err)
	}
	verificationMD := strings.Join([]string{
		"# Verification",
		"- Chunk 02: not verified",
		"- Chunk 03: abandoned",
		"- Chunk 04: passed on CI",
		"- Chunk 05 passed; chunk 02 pending",
		"",
	}, "\n")
	if err := os.WriteFile(filepath.Join(sprintDir, "verification.md"), []byte(verificationMD), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chunksDir, "01-first.md"), []byte("# Chunk 01\n<script>alert(1)</script>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chunksDir, "02-second.md"), []byte("# Chunk 02\nDetails.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Commit a symlink inside docs/sprints/ and a secret outside: the symlink must never be served.
	secretOutside := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(secretOutside, []byte("TOP_SECRET_VALUE"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretOutside, filepath.Join(sprintDir, "leak.md")); err != nil {
		t.Fatal(err)
	}
	run("add", "docs/sprints", "secret.txt")
	run("commit", "-q", "-m", "Add sprint docs")

	// Also create a second branch with a different sprint and leave an untracked file in the worktree.
	run("checkout", "-q", "-b", "integration")
	altSprint := filepath.Join(dir, "docs", "sprints", "2026-12-12-integration")
	if err := os.MkdirAll(altSprint, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(altSprint, "sprint.md"), []byte("# Integration Sprint\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "docs/sprints/2026-12-12-integration")
	run("commit", "-q", "-m", "Add integration sprint")
	run("checkout", "-q", "develop")

	if err := os.WriteFile(filepath.Join(sprintDir, "untracked.md"), []byte("UNTRACKED_PRIVATE"), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, ".git")
}

func TestDashboardTeamsIndexDetailKanbanAndSecurity(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 11, 17, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	// Empty state renders cleanly.
	emptyData, err := s.dashboardTeams(ctx, url.Values{})
	if err != nil {
		t.Fatalf("empty dashboardTeams: %v", err)
	}
	if len(emptyData.Teams) != 0 || emptyData.Selected != nil {
		t.Fatalf("expected empty teams, got %+v", emptyData)
	}

	repo := initTeamSprintRepo(t)
	sess := registerLaunchCohort(t, s, "codex", "team-dev", 1, repo)[0]

	// Add a waiting decision card for the repository.
	ptr := func(v string) *string { return &v }
	emptyRecip := []string{}
	deadline := float64(now.Add(time.Hour).Unix())
	if _, err := s.DecisionCreate(ctx, Key{sess.Family, sess.ID}, "DEMO-WAIT-1", DecisionFields{
		Title:          ptr("Approve demo rollout"),
		Kind:           ptr("decision"),
		Context:        ptr("- Checked 2026-12-11."),
		Recommendation: ptr("## Recommendation: Approve.\n\n**What:** Demo.\n\n**Why:** Test.\n\n**Fast or complete:** Complete.\n\n**Fix loop:** no.\n\n**On track:** on track."),
		Changes:        ptr("none"),
		Recipients:     &emptyRecip,
	}, "demo-wait-1", deadline); err != nil {
		t.Fatalf("DecisionCreate: %v", err)
	}

	// Add work items covering exact sprint-qualified correlation, bare/unmatched standalone, and withdrawn.
	caller := MemoryCaller{Repository: repo, Family: sess.Family, Name: sess.Name, Consumer: sess.Family + ":" + sess.ID}
	w1 := create(t, s, caller, "2026-12-11-demo/01 Implement first chunk")
	mustStart(t, s, caller, w1, nil)
	// Bare "chunk 02" must NOT attach to sprint chunk 02; it must remain standalone.
	create(t, s, caller, "chunk 02 bare title")
	// Withdrawn work item for chunk 03 must NEVER map chunk 03 to Done.
	w3 := create(t, s, caller, "2026-12-11-demo/03 Withdrawn attempt")
	gen3 := mustStart(t, s, caller, w3, nil)
	rawMap := func(m map[string]any) map[string]json.RawMessage {
		out := make(map[string]json.RawMessage, len(m))
		for k, v := range m {
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			out[k] = b
		}
		return out
	}
	if _, err := s.Work(ctx, caller, "work-finish", rawMap(map[string]any{
		"work_id":          w3,
		"if_revision":      revision(t, s, caller, w3),
		"claim_generation": gen3,
		"outcome":          "withdrawn",
		"reason":           "superseded",
		"key":              "w3-f",
		"deadline":         deadline,
	})); err != nil {
		t.Fatalf("Work finish w3 withdrawn: %v", err)
	}

	// 1. Teams index lists the repository cohort.
	indexData, err := s.dashboardTeams(ctx, url.Values{})
	if err != nil {
		t.Fatalf("index dashboardTeams: %v", err)
	}
	if len(indexData.Teams) != 1 || indexData.Teams[0].ActiveSessions != 1 || indexData.Teams[0].WaitingDecisions != 1 || indexData.Teams[0].ActiveSprint != "2026-12-11-demo" {
		t.Fatalf("unexpected team summary: %+v", indexData.Teams)
	}

	// 2. Team detail on default ref (develop): verify Kanban mapping, tracked completion, and symlink/untracked exclusion.
	detailData, err := s.dashboardTeams(ctx, url.Values{"repo": {repo}, "doc": {"chunks/01-first.md"}})
	if err != nil {
		t.Fatalf("detail dashboardTeams: %v", err)
	}
	sel := detailData.Selected
	if sel == nil || sel.SelectedRef != "develop" || sel.SelectedSprint != "2026-12-11-demo" || sel.ResolvedCommit == "" {
		t.Fatalf("unexpected detail header: %+v", sel)
	}
	for _, d := range sel.Docs {
		if d.Value == "leak.md" || d.Value == "untracked.md" {
			t.Fatalf("symlink or untracked file exposed in sprint docs: %+v", sel.Docs)
		}
	}
	colByID := map[string]teamKanbanColumn{}
	for _, col := range sel.Columns {
		colByID[col.ID] = col
	}
	if len(colByID["you"].Cards) != 1 || colByID["you"].Cards[0].Tag != "DEMO-WAIT-1" || !strings.HasPrefix(colByID["you"].Cards[0].Href, "/dashboard/decisions?ref=") {
		t.Fatalf("expected waiting card with ?ref= link in Needs decision, got %+v", colByID["you"].Cards)
	}
	if len(colByID["doing"].Cards) != 1 || colByID["doing"].Cards[0].Tag != "Chunk 01" || colByID["doing"].Cards[0].Owner != caller.Consumer {
		t.Fatalf("expected matched Chunk 01 with live claim Owner in In progress, got %+v", colByID["doing"].Cards)
	}
	if len(colByID["next"].Cards) != 1 || !strings.Contains(colByID["next"].Cards[0].Title, "chunk 02 bare title") || !strings.Contains(colByID["next"].Cards[0].Href, "/dashboard/work?store=") || !strings.Contains(colByID["next"].Cards[0].Href, "&item=") {
		t.Fatalf("expected bare work item with ?store=&item= link as standalone in Next, got %+v", colByID["next"].Cards)
	}
	// Chunks 02 and 03 have negative/no tracked completion -> Later (unmapped).
	if len(colByID["later"].Cards) != 2 {
		t.Fatalf("expected 2 unmapped chunks in Later, got %+v", colByID["later"].Cards)
	}
	// Chunk 04 has explicit verification.md pass -> Done (tracked).
	if len(colByID["done"].Cards) != 1 || colByID["done"].Cards[0].Tag != "Chunk 04" {
		t.Fatalf("expected Chunk 04 in Done via verification.md, got %+v", colByID["done"].Cards)
	}

	// 3. Selectable local branch ref shows integration sprint and "no chunks listed" tile note.
	intData, err := s.dashboardTeams(ctx, url.Values{"repo": {repo}, "ref": {"integration"}})
	if err != nil {
		t.Fatalf("integration ref dashboardTeams: %v", err)
	}
	if intData.Selected.SelectedSprint != "2026-12-12-integration" {
		t.Fatalf("expected integration sprint, got %q", intData.Selected.SelectedSprint)
	}
	if len(intData.Selected.Summary) == 0 || intData.Selected.Summary[0].Note != "no chunks listed" {
		t.Fatalf("expected 'no chunks listed' tile note on sprint with no chunk table, got %+v", intData.Selected.Summary)
	}

	// 4. Security refusals: unregistered repo, invalid ref/flag injection, symlink doc, untracked doc, traversal.
	for _, bad := range []url.Values{
		{"repo": {"/tmp/not-a-registered-repo"}},
		{"repo": {repo}, "ref": {"--upload-pack=evil"}},
		{"repo": {repo}, "ref": {"nonexistent-branch"}},
		{"repo": {repo}, "sprint": {"../secret"}},
		{"repo": {repo}, "doc": {"leak.md"}},
		{"repo": {repo}, "doc": {"untracked.md"}},
		{"repo": {repo}, "doc": {"../../../secret.txt"}},
	} {
		if _, err := s.dashboardTeams(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("expected ErrInvalid for %v, got %v", bad, err)
		}
	}

	// 5. Template renders and escapes script tags in sprint markdown.
	pages, err := dashboardTemplates()
	if err != nil {
		t.Fatalf("dashboardTemplates: %v", err)
	}
	var out bytes.Buffer
	if err := pages["teams"].ExecuteTemplate(&out, "page", dashboardPage{
		View:  "teams",
		Title: "Teams",
		CSRF:  "test-csrf",
		Views: dashboardViews,
		Now:   now,
		Data:  detailData,
	}); err != nil {
		t.Fatalf("render teams template: %v", err)
	}
	html := out.String()
	if strings.Contains(html, "<script>alert(1)</script>") {
		t.Fatal("raw <script> tag was not HTML-escaped in rendered teams view")
	}
	if strings.Contains(html, "TOP_SECRET_VALUE") || strings.Contains(html, "UNTRACKED_PRIVATE") {
		t.Fatal("symlink or untracked content leaked into rendered HTML")
	}
}
