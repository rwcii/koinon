package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func initTeamSprintRepo(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(CleanGitEnvironment(),
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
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
		"```",
		"| Chunk | Status |",
		"| --- | --- |",
		"| 99 Fenced example | Done |",
		"```",
		"",
		"| Chunk | Complete outcome | Issues | Depends on | Status |",
		"| --- | --- | --- | --- | --- |",
		"| [01 First chunk](chunks/01-first.md) | Ship first piece | #1 | none | In progress |",
		"| [02 Second chunk](chunks/02-second.md) | Ship second piece | #2 | 01 | Partially complete |",
		"| [03 Third chunk](chunks/03-third.md) | Ship third piece | #3 | 02 | Done except macOS |",
		"| [04 Aged done chunk](chunks/04-done.md) | Verified earlier | #4 | none | Done |",
		"| [05 Verified chunk](chunks/05-verified.md) | Explicit pass status | #5 | none | Verified |",
		"| [06 Blocked chunk](chunks/06-blocked.md) | Blocked status | #6 | 04 | Blocked |",
		"",
	}, "\n")
	if err := os.WriteFile(filepath.Join(sprintDir, "sprint.md"), []byte(sprintMD), 0o644); err != nil {
		t.Fatal(err)
	}
	verificationMD := "# Verification\n- Chunk 04 verified on Linux and macOS.\n"
	if err := os.WriteFile(filepath.Join(sprintDir, "verification.md"), []byte(verificationMD), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chunksDir, "01-first.md"), []byte("# Chunk 01\n<script>alert(1)</script>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chunksDir, "02-second.md"), []byte("# Chunk 02\nDetails.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sprintDir, "v1..v2.md"), []byte("# Diff notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sprintDir, "big.md"), bytes.Repeat([]byte("a"), 70*1024), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sprintDir, "bad.md"), []byte{0xff, 0xfe, 0xfd}, 0o644); err != nil {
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
	// Add an undated directory (archive/) to verify YYYY-MM-DD- sprints sort ahead of undated dirs.
	archiveDir := filepath.Join(dir, "docs", "sprints", "archive")
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(archiveDir, "sprint.md"), []byte("# Archived\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "docs/sprints", "secret.txt")
	run("commit", "-q", "-m", "Add sprint docs")
	developSHA := run("rev-parse", "--short", "HEAD")

	// Also create a second branch with a different sprint and a non-UTF-8 unselected verification.md.
	run("checkout", "-q", "-b", "integration")
	altSprint := filepath.Join(dir, "docs", "sprints", "2026-12-12-integration")
	if err := os.MkdirAll(altSprint, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(altSprint, "sprint.md"), []byte("# Integration Sprint\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(altSprint, "verification.md"), []byte{0xff, 0xfe, 0xfd}, 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "docs/sprints/2026-12-12-integration")
	run("commit", "-q", "-m", "Add integration sprint")
	run("checkout", "-q", "develop")

	if err := os.WriteFile(filepath.Join(sprintDir, "untracked.md"), []byte("UNTRACKED_PRIVATE"), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, ".git"), developSHA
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

	repo, developSHA := initTeamSprintRepo(t)
	sess := registerLaunchCohort(t, s, "codex", "team-dev", 1, repo)[0]
	// Observe token-only context usage (non-Claude format: UsedTokens + LimitTokens, no UsedPercent).
	usedTok, limitTok := int64(150000), int64(200000)
	if err := s.Observe(ctx, Observation{
		Caller: Key{sess.Family, sess.ID},
		Context: &ObservedValue{
			Source:      "codex_rollout",
			At:          now.UnixMilli(),
			UsedTokens:  &usedTok,
			LimitTokens: &limitTok,
			Epoch:       "synthetic-epoch",
		},
	}); err != nil {
		t.Fatalf("Observe context: %v", err)
	}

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

	// Add work items covering exact sprint-qualified correlation (including 2 items on chunk 01),
	// bare/unmatched standalone, and withdrawn.
	caller := MemoryCaller{Repository: repo, Family: sess.Family, Name: sess.Name, Consumer: sess.Family + ":" + sess.ID}
	w1 := create(t, s, caller, "2026-12-11-demo/01 Implement first chunk")
	mustStart(t, s, caller, w1, nil)
	// Second live work item on chunk 01 (blocked): must NOT be dropped.
	w1b := create(t, s, caller, "2026-12-11-demo/01 Blocked sub-item")
	gen1b := mustStart(t, s, caller, w1b, nil)
	// Bare "chunk 02" must NOT attach to sprint chunk 02; it must remain standalone.
	create(t, s, caller, "chunk 02 bare title")
	// Cross-sprint ambiguous title must NOT attach to either sprint; it must remain standalone.
	create(t, s, caller, "Compare 2026-12-11-demo/02 with 2026-12-12-integration/01")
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
	if _, err := s.Work(ctx, caller, "work-update", rawMap(map[string]any{
		"work_id":           w1b,
		"if_revision":       revision(t, s, caller, w1b),
		"claim_generation":  gen1b,
		"lifecycle":         "blocked",
		"blocker":           "waiting on schema",
		"progress":          "investigated",
		"checkpoint":        "blocked on schema",
		"next_artifact":     "schema migration",
		"progress_deadline": deadline,
		"key":               "w1b-blk",
		"deadline":          deadline,
	})); err != nil {
		t.Fatalf("Work update w1b blocked: %v", err)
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
	if len(sel.Members) != 1 || sel.Members[0].ContextPct != "75%" {
		t.Fatalf("expected non-Claude token-derived context 75%%, got %+v", sel.Members)
	}
	sawDotDotFile := false
	for _, d := range sel.Docs {
		if d.Value == "leak.md" || d.Value == "untracked.md" {
			t.Fatalf("symlink or untracked file exposed in sprint docs: %+v", sel.Docs)
		}
		if d.Value == "v1..v2.md" {
			sawDotDotFile = true
		}
	}
	if !sawDotDotFile {
		t.Fatalf("expected committed v1..v2.md to be listed in sprint docs, got %+v", sel.Docs)
	}
	colByID := map[string]teamKanbanColumn{}
	for _, col := range sel.Columns {
		colByID[col.ID] = col
	}
	// Needs decision: DEMO-WAIT-1 + blocked Chunk 01 item.
	if len(colByID["you"].Cards) != 2 || colByID["you"].Cards[0].Tag != "DEMO-WAIT-1" || !strings.HasPrefix(colByID["you"].Cards[0].Href, "/dashboard/decisions?ref=") {
		t.Fatalf("expected waiting card + blocked chunk item in Needs decision, got %+v", colByID["you"].Cards)
	}
	// In progress: second live work item on Chunk 01 (active) is NOT dropped.
	if len(colByID["doing"].Cards) != 1 || colByID["doing"].Cards[0].Tag != "Chunk 01" || colByID["doing"].Cards[0].Owner != caller.Consumer {
		t.Fatalf("expected second Chunk 01 active work item in In progress, got %+v", colByID["doing"].Cards)
	}
	// Both bare "chunk 02" and cross-sprint ambiguous work items stay standalone in Next.
	if len(colByID["next"].Cards) != 2 || !strings.Contains(colByID["next"].Cards[0].Title, "chunk 02 bare title") || !strings.Contains(colByID["next"].Cards[1].Title, "Compare 2026-12-11-demo/02") {
		t.Fatalf("expected 2 standalone work items (bare + cross-sprint ambiguous) in Next, got %+v", colByID["next"].Cards)
	}
	// Chunks 02 (Partially complete), 03 (Done except macOS), and 06 (Blocked) -> Later (unmapped).
	if len(colByID["later"].Cards) != 3 {
		t.Fatalf("expected 3 unmapped chunks in Later, got %+v", colByID["later"].Cards)
	}
	// Chunks 04 (Done) and 05 (Verified) -> Done (tracked).
	if len(colByID["done"].Cards) != 2 {
		t.Fatalf("expected 2 tracked done chunks (04, 05) in Done, got %+v", colByID["done"].Cards)
	}
	// Verify HEAD is selectable in the branch switcher.
	sawHeadRef := false
	for _, r := range sel.Refs {
		if r.Value == "HEAD" {
			sawHeadRef = true
		}
	}
	if !sawHeadRef {
		t.Fatalf("expected HEAD in branch switcher refs, got %+v", sel.Refs)
	}

	// 2b. 64 KiB truncation and non-UTF-8 selected doc error.
	bigData, err := s.dashboardTeams(ctx, url.Values{"repo": {repo}, "doc": {"big.md"}})
	if err != nil || bigData.Selected == nil || !bigData.Selected.DocTruncated || len(bigData.Selected.DocContent) != sprintDocMaxBytes {
		t.Fatalf("expected truncated 64 KiB big.md, got err=%v trunc=%v len=%d", err, bigData.Selected != nil && bigData.Selected.DocTruncated, len(bigData.Selected.DocContent))
	}
	if _, err := s.dashboardTeams(ctx, url.Values{"repo": {repo}, "doc": {"bad.md"}}); err == nil || errors.Is(err, ErrInvalid) {
		t.Fatalf("expected non-ErrInvalid 500 fault for non-UTF-8 selected doc, got %v", err)
	}

	// 3. Selectable local branch ref shows integration sprint even though unselected verification.md is non-UTF-8.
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

	// 4. Security refusals: unregistered repo, invalid ref/revision syntax, symlink doc, untracked doc, traversal.
	for _, bad := range []url.Values{
		{"repo": {"/tmp/not-a-registered-repo"}},
		{"repo": {repo}, "ref": {"--upload-pack=evil"}},
		{"repo": {repo}, "ref": {"nonexistent-branch"}},
		{"repo": {repo}, "ref": {"develop@{1}"}},
		{"repo": {repo}, "ref": {"develop@{upstream}"}},
		{"repo": {repo}, "ref": {"x-0-g" + developSHA}},
		{"repo": {repo}, "sprint": {"../secret"}},
		{"repo": {repo}, "doc": {"leak.md"}},
		{"repo": {repo}, "doc": {"untracked.md"}},
		{"repo": {repo}, "doc": {"../../../secret.txt"}},
	} {
		if _, err := s.dashboardTeams(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("expected ErrInvalid for %v, got %v", bad, err)
		}
	}

	// 4b. Idle repository (retired session, 0 active sessions) remains listed and accessible.
	idleRepo, _ := initTeamSprintRepo(t)
	idleSess := registerLaunchCohort(t, s, "agy", "idle-dev", 1, idleRepo)[0]
	if _, err := s.Mutate(ctx, Mutation{Family: idleSess.Family, ID: idleSess.ID, IfRevision: idleSess.Revision}, true); err != nil {
		t.Fatalf("retire idle session: %v", err)
	}
	idleDetail, err := s.dashboardTeams(ctx, url.Values{"repo": {idleRepo}})
	if err != nil {
		t.Fatalf("idle repo dashboardTeams refused: %v", err)
	}
	if idleDetail.Selected == nil || len(idleDetail.Selected.Members) != 0 || idleDetail.Selected.SelectedSprint != "2026-12-11-demo" {
		t.Fatalf("unexpected idle repo detail: %+v", idleDetail.Selected)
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
	// Verify sprintMarkdown renders headings, pipe tables (including escaped \|), while escaping HTML,
	// and does not amplify a 64 KiB adversarial wide/tall table into gigabytes.
	renderedSprint := string(renderSprintMarkdown("# Demo Sprint\n\n| Chunk | Cmd | Status |\n| --- | --- | --- |\n| 01 | `a \\| b` | <b>ok</b> |\n"))
	if !strings.Contains(renderedSprint, "<h3>Demo Sprint</h3>") || !strings.Contains(renderedSprint, "<table><thead><tr><th>Chunk</th><th>Cmd</th><th>Status</th></tr></thead>") || !strings.Contains(renderedSprint, "<code>a | b</code>") || strings.Contains(renderedSprint, "<b>ok</b>") {
		t.Fatalf("unexpected renderSprintMarkdown output: %s", renderedSprint)
	}
	advTable := strings.Repeat("|", 10000) + "\n" + strings.Repeat("|-", 9999) + "|\n" + strings.Repeat("|\n", 12000)
	advOut := renderSprintMarkdown(advTable)
	if len(advOut) > 1<<20 {
		t.Fatalf("adversarial table amplified to %d bytes (want <= 1 MiB)", len(advOut))
	}
	// Verify truncated sprint.md blocks tracked Done (fail closed).
	var truncDetail teamDetail
	buildKanbanAndSummary(ctx, &truncDetail, []string{"2026-12-11-demo"},
		[]sprintChunkSpec{{ID: "01", Title: "Cut plan", StatusCol: "Blocked"}, {ID: "02", Title: "Cut done", StatusCol: "Done"}},
		"", true, nil, nil)
	for _, col := range truncDetail.Columns {
		if col.ID == "done" && len(col.Cards) != 0 {
			t.Fatalf("truncated sprint.md must block tracked Done, got %+v", col.Cards)
		}
	}
}

func TestDashboardTeamsHTTPRoute(t *testing.T) {
	parallelTest(t)
	d, root := startTestDaemon(t)
	secret, err := ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	repo, developSHA := initTeamSprintRepo(t)
	join(t, d.store, "codex", "teams-http-1", repo)
	cookie := dashboardLogin(t, d, secret)

	if r := dashboardDo(t, d, "GET", "/dashboard/teams", cookie, nil, nil); r.status != http.StatusOK || !strings.Contains(r.body, "2026-12-11-demo") {
		t.Fatalf("GET /dashboard/teams: status=%d", r.status)
	}
	q := url.Values{"repo": {repo}, "doc": {"v1..v2.md"}}
	if r := dashboardDo(t, d, "GET", "/dashboard/teams?"+q.Encode(), cookie, nil, nil); r.status != http.StatusOK || !strings.Contains(r.body, "Diff notes") {
		t.Fatalf("GET /dashboard/teams detail: status=%d", r.status)
	}
	badRef := url.Values{"repo": {repo}, "ref": {"x-0-g" + developSHA}}
	if r := dashboardDo(t, d, "GET", "/dashboard/teams?"+badRef.Encode(), cookie, nil, nil); r.status != http.StatusBadRequest {
		t.Fatalf("GET /dashboard/teams bad ref: status=%d want 400", r.status)
	}
	badDoc := url.Values{"repo": {repo}, "doc": {"bad.md"}}
	if r := dashboardDo(t, d, "GET", "/dashboard/teams?"+badDoc.Encode(), cookie, nil, nil); r.status != http.StatusInternalServerError {
		t.Fatalf("GET /dashboard/teams non-utf8 doc: status=%d want 500", r.status)
	}
}

func TestDashboardTeamsTrackedCompletionStrictStatus(t *testing.T) {
	parallelTest(t)
	for _, pass := range []string{"Done", "done.", "Passed!", "**Verified**", "`merged`", "Complete", "Completed", "shipped"} {
		if !chunkHasTrackedCompletion(sprintChunkSpec{ID: "01", StatusCol: pass}) {
			t.Fatalf("status %q should count as tracked Done", pass)
		}
	}
	for _, nonPass := range []string{"", "-", "—", "In progress", "Partially complete", "Done except macOS", "Blocked", "Failed", "Pending", "Skipped"} {
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: "01", StatusCol: nonPass}) {
			t.Fatalf("status %q must not count as tracked Done", nonPass)
		}
	}
}

func TestDashboardTeamsTruncatedGitMetadataFailsClosed(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	repo, developSHA := initTeamSprintRepo(t)
	if _, err := gitLocalBranchesBounded(ctx, repo, 8); err == nil {
		t.Fatal("gitLocalBranchesBounded: expected error on truncated output")
	}
	if _, err := gitListSprintDirsBounded(ctx, repo, developSHA, 8); err == nil {
		t.Fatal("gitListSprintDirsBounded: expected error on truncated output")
	}
	if _, err := gitListSprintMarkdownBlobsBounded(ctx, repo, developSHA, "2026-12-11-demo", 8); err == nil {
		t.Fatal("gitListSprintMarkdownBlobsBounded: expected error on truncated output")
	}
	// A registered repository whose .git dir is absent renders live state without Git data
	// and refuses ref, sprint, and doc parameters with ErrInvalid.
	s, _ := testStore(t)
	missingRepo, _ := initTeamSprintRepo(t)
	join(t, s, "codex", "teams-no-git", missingRepo)
	if err := os.RemoveAll(missingRepo); err != nil {
		t.Fatal(err)
	}
	data, err := s.dashboardTeams(ctx, url.Values{"repo": {missingRepo}})
	if err != nil {
		t.Fatalf("missing git dir should render live state, got %v", err)
	}
	if data.Selected == nil || len(data.Selected.Members) != 1 || len(data.Selected.Sprints) != 0 {
		t.Fatalf("unexpected detail for missing git dir: %+v", data.Selected)
	}
	for _, key := range []string{"ref", "sprint", "doc"} {
		if _, err := s.dashboardTeams(ctx, url.Values{"repo": {missingRepo}, key: {"develop"}}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("missing git dir with %s=: got %v want ErrInvalid", key, err)
		}
	}
}

func TestDashboardTeamsDefaultDocSkipsNonUTF8(t *testing.T) {
	parallelTest(t)
	s, _ := testStore(t)
	ctx := context.Background()
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(CleanGitEnvironment(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "develop")
	sprintDir := filepath.Join(dir, "docs", "sprints", "2026-12-20-latin1")
	if err := os.MkdirAll(sprintDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sprintDir, "sprint.md"), []byte{0xe9, 0xff}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sprintDir, "notes.md"), []byte("# Readable Notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "docs/sprints")
	run("commit", "-q", "-m", "Add sprint with non-utf8 sprint.md")

	repo := filepath.Join(dir, ".git")
	join(t, s, "codex", "teams-utf8-fallback", repo)
	data, err := s.dashboardTeams(ctx, url.Values{"repo": {repo}})
	if err != nil {
		t.Fatalf("default doc must skip non-UTF-8 sprint.md instead of 500: %v", err)
	}
	if data.Selected == nil || data.Selected.SelectedDoc != "notes.md" {
		t.Fatalf("expected fallback to notes.md, got %+v", data.Selected)
	}
	if _, err := s.dashboardTeams(ctx, url.Values{"repo": {repo}, "doc": {"sprint.md"}}); err == nil || errors.Is(err, ErrInvalid) {
		t.Fatalf("explicit doc=sprint.md must still fail with 500, got %v", err)
	}
}

func TestDashboardTeamsIndexFilterAndSearch(t *testing.T) {
	parallelTest(t)
	s, _ := testStore(t)
	ctx := context.Background()

	initNamedRepo := func(name string) string {
		t.Helper()
		dir := filepath.Join(t.TempDir(), name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			dir = resolved
		}
		cmd := exec.Command("git", "init", "-q", "-b", "develop")
		cmd.Dir = dir
		cmd.Env = append(CleanGitEnvironment(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git init %s: %v\n%s", name, err, out)
		}
		return filepath.Join(dir, ".git")
	}

	activeRepo := initNamedRepo("alpha-team")
	inactiveRepo := initNamedRepo("beta-team")

	join(t, s, "codex", "alpha-active", activeRepo)
	join(t, s, "codex", "beta-retired", inactiveRepo)
	if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET retired_at=? WHERE family=? AND id=?`, s.now().UnixMilli(), "codex", "beta-retired"); err != nil {
		t.Fatal(err)
	}

	def, err := s.dashboardTeams(ctx, url.Values{})
	if err != nil {
		t.Fatalf("default index: %v", err)
	}
	if def.Status != "active" || def.Counts["active"] != 1 || def.Counts["inactive"] != 1 || def.Counts["all"] != 2 {
		t.Fatalf("counts/status = %s %+v, want active 1/1/2", def.Status, def.Counts)
	}
	if len(def.Teams) != 1 || def.Teams[0].Repository != activeRepo || def.Teams[0].ActiveSessions != 1 {
		t.Fatalf("expected active team alpha-team with 1 session, got %+v", def.Teams)
	}

	inactive, err := s.dashboardTeams(ctx, url.Values{"status": {"inactive"}})
	if err != nil {
		t.Fatalf("inactive index: %v", err)
	}
	if len(inactive.Teams) != 1 || inactive.Teams[0].Repository != inactiveRepo || inactive.Teams[0].ActiveSessions != 0 {
		t.Fatalf("expected inactive team beta-team, got %+v", inactive.Teams)
	}

	all, err := s.dashboardTeams(ctx, url.Values{"status": {"all"}})
	if err != nil {
		t.Fatalf("all index: %v", err)
	}
	if len(all.Teams) != 2 {
		t.Fatalf("expected 2 teams in all, got %+v", all.Teams)
	}

	searched, err := s.dashboardTeams(ctx, url.Values{"status": {"all"}, "q": {"beta-team"}})
	if err != nil {
		t.Fatalf("search index: %v", err)
	}
	if len(searched.Teams) != 1 || searched.Teams[0].Repository != inactiveRepo {
		t.Fatalf("expected search match %s, got %+v", inactiveRepo, searched.Teams)
	}

	if _, err := s.dashboardTeams(ctx, url.Values{"status": {"bogus"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad status: got %v want ErrInvalid", err)
	}
	if _, err := s.dashboardTeams(ctx, url.Values{"q": {strings.Repeat("a", 257)}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("oversized q: got %v want ErrInvalid", err)
	}
}

func TestDashboardTeamsDropdownHTML(t *testing.T) {
	parallelTest(t)
	d, root := startTestDaemon(t)
	secret, err := ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	repo, _ := initTeamSprintRepo(t)
	join(t, d.store, "codex", "teams-dropdown-1", repo)
	cookie := dashboardLogin(t, d, secret)

	q := url.Values{"repo": {repo}}
	r := dashboardDo(t, d, "GET", "/dashboard/teams?"+q.Encode(), cookie, nil, nil)
	if r.status != http.StatusOK {
		t.Fatalf("GET detail: status=%d", r.status)
	}
	for _, want := range []string{
		`id="team-ref-select"`,
		`data-filter-select="team-ref-select"`,
		`id="team-sprint-select"`,
		`data-filter-select="team-sprint-select"`,
		`data-auto-submit="true"`,
	} {
		if !strings.Contains(r.body, want) {
			t.Errorf("detail HTML missing %q", want)
		}
	}
}

func TestTeamsKanbanOrderLabelsAndLinks(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()

	for _, tc := range []struct {
		in, want string
	}{
		{"https://github.com/rwcii/koinon.git", "rwcii/koinon"},
		{"https://github.com/rwcii/koinon/", "rwcii/koinon"},
		{"git@github.com:rwcii/koinon.git", "rwcii/koinon"},
		{"ssh://git@github.com/rwcii/koinon.git", "rwcii/koinon"},
		{"https://gitlab.com/rwcii/koinon.git", ""},
		{"https://github.com.evil.com/rwcii/koinon.git", ""},
		{"https://github.com/rwcii/koinon/extra", ""},
		{"https://github.com/rwcii/koinon?foo=bar", ""},
		{"https://github.com/../koinon", ""},
	} {
		if got := parseGitHubOwnerRepo(tc.in); got != tc.want {
			t.Errorf("parseGitHubOwnerRepo(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	ghLinks := extractGitHubLinks("rwcii/koinon",
		"Work on #1065 and PR #1065 plus https://github.com/other/repo/pull/42 and #990",
		"repeat #990",
	)
	if len(ghLinks) != 3 {
		t.Fatalf("expected 3 GitHub links, got %+v", ghLinks)
	}
	if ghLinks[0].Label != "other/repo PR #42" || ghLinks[0].Href != "https://github.com/other/repo/pull/42" {
		t.Errorf("link[0] = %+v", ghLinks[0])
	}
	if ghLinks[1].Label != "PR #1065" || ghLinks[1].Href != "https://github.com/rwcii/koinon/pull/1065" {
		t.Errorf("link[1] = %+v", ghLinks[1])
	}
	if ghLinks[2].Label != "#990" || ghLinks[2].Href != "https://github.com/rwcii/koinon/issues/990" {
		t.Errorf("link[2] = %+v", ghLinks[2])
	}

	waiting := []DecisionSummary{{Reference: "WAIT-1065", Title: "Approve #1065"}}
	if got := extractDecisionLinks(waiting, "not WAIT-10650 or XWAIT-1065"); len(got) != 0 {
		t.Fatalf("expected no false-positive decision links, got %+v", got)
	}
	decLinks := extractDecisionLinks(waiting, "Blocked on WAIT-1065 (see WAIT-1065)")
	if len(decLinks) != 1 || decLinks[0].Label != "WAIT-1065" || decLinks[0].Href != "/dashboard/decisions?ref=WAIT-1065" {
		t.Fatalf("unexpected decision links: %+v", decLinks)
	}

	detail := teamDetail{
		Repository:     "/tmp/demo/.git",
		SelectedSprint: "2026-12-10-demo",
		GitHubRepo:     "rwcii/koinon",
	}
	chunks := []sprintChunkSpec{
		{ID: "01", Title: "Planned chunk", Issues: "#101"},
		{ID: "02", Title: "Review chunk", Issues: "PR #102"},
	}
	work := []teamWorkRow{
		{WorkID: "w-rev", Title: "2026-12-10-demo/02 in review", Lifecycle: "reported", Owner: "codex"},
		{WorkID: "w-act", Title: "Active standalone #105", Lifecycle: "active", Owner: "agy"},
		{WorkID: "w-open", Title: "Ready standalone #103", Lifecycle: "open"},
		{WorkID: "w-blk", Title: "Blocked standalone", Lifecycle: "blocked", Blocker: "Waiting on WAIT-1065 for #104"},
		{WorkID: "w-done", Title: "Done standalone", Lifecycle: "finished", Outcome: "completed"},
	}
	buildKanbanAndSummary(ctx, &detail, []string{"2026-12-10-demo"}, chunks, "", false, waiting, work)

	wantCols := []struct{ id, title string }{
		{"later", "Planned"},
		{"next", "Ready"},
		{"doing", "In Progress"},
		{"you", "Blocked / Needs Decision"},
		{"done", "Done"},
	}
	if len(detail.Columns) != len(wantCols) {
		t.Fatalf("columns len=%d, want %d", len(detail.Columns), len(wantCols))
	}
	for i, wc := range wantCols {
		if detail.Columns[i].ID != wc.id || detail.Columns[i].Title != wc.title {
			t.Errorf("col[%d] = {%q, %q}, want {%q, %q}", i, detail.Columns[i].ID, detail.Columns[i].Title, wc.id, wc.title)
		}
	}
	if len(detail.Columns[0].Cards) != 1 || detail.Columns[0].Cards[0].Pill != "planned" {
		t.Errorf("Planned col = %+v", detail.Columns[0].Cards)
	}
	if len(detail.Columns[1].Cards) != 2 || detail.Columns[1].Cards[0].Pill != "in review" || detail.Columns[1].Cards[1].Pill != "ready" {
		t.Errorf("Ready col = %+v", detail.Columns[1].Cards)
	}
	if len(detail.Columns[2].Cards) != 1 || detail.Columns[2].Cards[0].Pill != "in progress" {
		t.Errorf("In Progress col = %+v", detail.Columns[2].Cards)
	}
	if len(detail.Columns[3].Cards) != 2 {
		t.Fatalf("Blocked / Needs Decision col = %+v", detail.Columns[3].Cards)
	}
	blockedCard := detail.Columns[3].Cards[1]
	if len(blockedCard.DecisionLinks) != 1 || blockedCard.DecisionLinks[0].Label != "WAIT-1065" {
		t.Errorf("blocked card missing decision link: %+v", blockedCard.DecisionLinks)
	}
	if len(blockedCard.GitHubLinks) != 1 || blockedCard.GitHubLinks[0].Href != "https://github.com/rwcii/koinon/issues/104" {
		t.Errorf("blocked card missing GitHub link: %+v", blockedCard.GitHubLinks)
	}
	if len(detail.Steps) != 2 || detail.Steps[0].Status != "Planned" || detail.Steps[1].Status != "In Review" {
		t.Errorf("unexpected steps: %+v", detail.Steps)
	}
}

func TestDashboardTeamsKanbanLinksHTML(t *testing.T) {
	parallelTest(t)
	d, root := startTestDaemon(t)
	secret, err := ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	repo, _ := initTeamSprintRepo(t)
	cmd := exec.Command("git", "--git-dir", repo, "remote", "add", "origin", "https://github.com/rwcii/koinon.git")
	cmd.Env = append(CleanGitEnvironment(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git remote add: %v: %s", err, out)
	}
	sess := join(t, d.store, "codex", "teams-links-1", repo)
	ptr := func(v string) *string { return &v }
	emptyRecip := []string{}
	deadline := float64(d.store.clock() + 3600)
	if _, err := d.store.DecisionCreate(context.Background(), Key{sess.Family, sess.ID}, "BLK-CARD-1", DecisionFields{
		Title:          ptr("Approve PR #1066"),
		Kind:           ptr("decision"),
		Context:        ptr("- Checked 2026-12-14."),
		Recommendation: ptr("## Recommendation: Approve.\n\n**What:** Test.\n\n**Why:** Test.\n\n**Fast or complete:** Complete.\n\n**Fix loop:** no.\n\n**On track:** on track."),
		Changes:        ptr("none"),
		Recipients:     &emptyRecip,
	}, "blk-card-1", deadline); err != nil {
		t.Fatalf("DecisionCreate: %v", err)
	}
	caller := MemoryCaller{Repository: repo, Family: sess.Family, Name: sess.Name, Consumer: sess.Family + ":" + sess.ID}
	wid := create(t, d.store, caller, "Blocked item #1065")
	gen := mustStart(t, d.store, caller, wid, nil)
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
	if _, err := d.store.Work(context.Background(), caller, "work-update", rawMap(map[string]any{
		"work_id":           wid,
		"if_revision":       revision(t, d.store, caller, wid),
		"claim_generation":  gen,
		"lifecycle":         "blocked",
		"blocker":           "Waiting on BLK-CARD-1",
		"progress":          "investigated",
		"checkpoint":        "blocked on decision",
		"next_artifact":     "PR 2",
		"progress_deadline": deadline,
		"key":               "blk-link-1",
		"deadline":          deadline,
	})); err != nil {
		t.Fatalf("Work update blocked: %v", err)
	}
	wRep := create(t, d.store, caller, "Reported item without inline PR")
	genRep := mustStart(t, d.store, caller, wRep, nil)
	if _, err := d.store.Work(context.Background(), caller, "work-report", rawMap(map[string]any{
		"work_id":          wRep,
		"if_revision":      revision(t, d.store, caller, wRep),
		"claim_generation": genRep,
		"summary":          "Ready for review",
		"references":       []string{"https://github.com/rwcii/koinon/pull/1067"},
		"key":              "rep-link-1",
		"deadline":         deadline,
	})); err != nil {
		t.Fatalf("Work report: %v", err)
	}
	cookie := dashboardLogin(t, d, secret)

	r := dashboardDo(t, d, "GET", "/dashboard/teams?"+url.Values{"repo": {repo}}.Encode(), cookie, nil, nil)
	if r.status != http.StatusOK {
		t.Fatalf("GET detail: status=%d", r.status)
	}
	plannedIdx := strings.Index(r.body, "<h4>Planned ")
	readyIdx := strings.Index(r.body, "<h4>Ready ")
	inProgIdx := strings.Index(r.body, "<h4>In Progress ")
	blockedIdx := strings.Index(r.body, "<h4>Blocked / Needs Decision ")
	doneIdx := strings.Index(r.body, "<h4>Done ")
	if !(plannedIdx > 0 && plannedIdx < readyIdx && readyIdx < inProgIdx && inProgIdx < blockedIdx && blockedIdx < doneIdx) {
		t.Fatalf("expected left-to-right Kanban columns, indices: planned=%d ready=%d inProg=%d blocked=%d done=%d",
			plannedIdx, readyIdx, inProgIdx, blockedIdx, doneIdx)
	}
	for _, want := range []string{
		`href="https://github.com/rwcii/koinon/pull/1066" target="_blank" rel="noopener noreferrer">PR #1066</a>`,
		`href="https://github.com/rwcii/koinon/pull/1067" target="_blank" rel="noopener noreferrer">PR #1067</a>`,
		`href="https://github.com/rwcii/koinon/issues/1" target="_blank" rel="noopener noreferrer">#1</a>`,
		`<dt>Decision</dt><dd><a href="/dashboard/decisions?ref=BLK-CARD-1">BLK-CARD-1</a></dd>`,
	} {
		if !strings.Contains(r.body, want) {
			t.Errorf("detail HTML missing %q", want)
		}
	}
}

func TestGitOriginGitHubRepoIgnoresGlobalConfig(t *testing.T) {
	repo, _ := initTeamSprintRepo(t)
	fakeHome := t.TempDir()
	if err := os.WriteFile(filepath.Join(fakeHome, ".gitconfig"), []byte("[remote \"origin\"]\n\turl = https://github.com/wrong/global.git\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", fakeHome)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(fakeHome, ".config"))
	out, _, err := runTeamGitBounded(context.Background(), repo, 1024, "config", "--get", "remote.origin.url")
	if err != nil || strings.TrimSpace(string(out)) != "https://github.com/wrong/global.git" {
		t.Fatalf("expected unscoped git config to see global origin, got %q err=%v", strings.TrimSpace(string(out)), err)
	}
	if got := gitOriginGitHubRepo(context.Background(), repo); got != "" {
		t.Fatalf("gitOriginGitHubRepo with only global origin = %q, want empty", got)
	}
}
