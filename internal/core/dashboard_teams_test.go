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
		"| [04 Aged done chunk](chunks/04-done.md) | Verified earlier | #4 | none | |",
		"| [05 Table done chunk](chunks/05-table.md) | Table verified | #5 | none | |",
		"| [06 Heading done chunk](chunks/06-head.md) | Section verified | #6 | none | |",
		"| [07 Mixed fail chunk](chunks/07-mixed.md) | Status Done vs Failed | #7 | none | Done |",
		"| [08 Prose ref chunk](chunks/08-prose.md) | Status Blocked vs Pass | #8 | 04 | Blocked |",
		"| [09 Heading prose chunk](chunks/09-hprose.md) | Heading prose | #9 | 04 | |",
		"| [10 Skipped row chunk](chunks/10-skip.md) | Passed + Skipped | #10 | 04 | |",
		"| [11 Qualified pass chunk](chunks/11-qual.md) | Qualified status | #11 | 04 | |",
		"| [12 Bold fail chunk](chunks/12-bold.md) | Bold Result Failed | #12 | 04 | Done |",
		"| [13 Two status cols](chunks/13-twocol.md) | Result Failed + Status Done | #13 | 04 | |",
		"| [14 Heading table fail](chunks/14-htbl.md) | Table under heading failed | #14 | 04 | Done |",
		"",
	}, "\n")
	if err := os.WriteFile(filepath.Join(sprintDir, "sprint.md"), []byte(sprintMD), 0o644); err != nil {
		t.Fatal(err)
	}
	verificationMD := strings.Join([]string{
		"# Verification",
		"- Chunk 02: will be verified on macOS",
		"- Chunk 03: done except the macOS check",
		"- Chunk 04: passed",
		"- Chunk 08: passed",
		"- Chunk 09 starts after chunk 04 is merged",
		"- Chunk 11: Passed on Linux; macOS skipped",
		"",
		"| Chunk | Check | Result | Status | Evidence |",
		"| --- | --- | --- | --- | --- |",
		"| 2026-12-11-demo/05 (#12) | `koinon guide \\| wc -c` | Passed | - | the headings that v0.13.3 does not declare |",
		"| 2026-12-12-integration/11 | wrong sprint | Passed | - | other sprint |",
		"| 07 | Linux tests | Passed | - | ok |",
		"| 07 | macOS live check | **Failed** | - | timed out |",
		"| 10, 13 | macOS tests | Failed | Done | no mac |",
		"",
		"### Chunk 06 — Heading format",
		"#### Live check",
		"- **Status:** Passed",
		"No regressions found.",
		"",
		"### Chunk 09 — run after 04 is done",
		"- Complete the macOS run.",
		"```",
		"Status: Passed",
		"```",
		"",
		"### Chunk 12 — bold fail after #issue line",
		"- **Status:** Passed",
		"#1012 regressed after re-run",
		"- **Result:** Failed",
		"",
		"### Chunk 14 — heading table",
		"| Check | Result |",
		"| --- | --- |",
		"| macOS | Failed |",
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
	// Chunks 02, 03, 07, 08, 09, 10, 11, 12 (bold fail), 13 (two status cols), and 14 (heading table fail) -> Later (unmapped).
	if len(colByID["later"].Cards) != 10 {
		t.Fatalf("expected 10 unmapped chunks in Later, got %+v", colByID["later"].Cards)
	}
	// Chunks 04 (inline), 05 (table Passed with escaped pipe and "not" in Evidence cell), and 06 (nested sub-heading + bold Status) -> Done (tracked).
	if len(colByID["done"].Cards) != 3 {
		t.Fatalf("expected 3 tracked done chunks (04, 05, 06) in Done, got %+v", colByID["done"].Cards)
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
	// Verify truncated sprint.md blocks tracked Done even when verification.md has Passed (fail closed).
	var truncDetail teamDetail
	buildKanbanAndSummary(ctx, &truncDetail, []string{"2026-12-11-demo"},
		[]sprintChunkSpec{{ID: "01", Title: "Cut plan", StatusCol: "Blocked"}, {ID: "02", Title: "Cut done", StatusCol: "Done"}},
		"", true, "- Chunk 01: passed\n- Chunk 02: passed\n", false, nil, nil)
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

func TestDashboardTeamsMultiChunkVerificationFailClosed(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	sprint := "2026-12-11-demo"
	chunks := []sprintChunkSpec{
		{ID: "01", Title: "One", StatusCol: "Done"},
		{ID: "02", Title: "Two", StatusCol: "Done"},
		{ID: "03", Title: "Three", StatusCol: "Done"},
		{ID: "04", Title: "Four", StatusCol: "Done"},
		{ID: "05", Title: "Five", StatusCol: "Done"},
		{ID: "06", Title: "Six", StatusCol: "Done"},
		{ID: "07", Title: "Seven", StatusCol: "Done"},
		{ID: "08", Title: "Eight", StatusCol: "Done"},
		{ID: "09", Title: "Nine", StatusCol: "Done"},
		{ID: "10", Title: "Ten", StatusCol: "Done"},
		{ID: "11", Title: "Eleven", StatusCol: "Done"},
	}
	verification := strings.Join([]string{
		"| Chunk | Check | Result |",
		"| --- | --- | --- |",
		"| Chunks 01 & 02 | macOS | Failed |",
		"| 03-04 | Linux | Failed |",
		"| 05/06 | CI | Failed |",
		"| 2026-12-01-other/11 | macOS | Failed |",
		"",
		"- Chunks 07, 08: failed",
		"",
		"### Chunk 09 and 10: Cross-platform",
		"Status: failed",
	}, "\n")
	pass, block := parseVerifiedChunks(ctx, verification, sprint)
	for _, c := range chunks {
		gotDone := chunkHasTrackedCompletion(c, pass, block)
		wantDone := c.ID == "11"
		if gotDone != wantDone {
			t.Errorf("chunk %s: tracked Done=%v, want %v (pass=%v block=%v)", c.ID, gotDone, wantDone, pass[c.ID], block[c.ID])
		}
	}

	// An unparseable chunk cell with a non-passing status fails closed for every chunk.
	unparsedFail := "| Chunk | Check | Result |\n| --- | --- | --- |\n| All chunks | macOS | Failed |\n"
	pAll, bAll := parseVerifiedChunks(ctx, unparsedFail, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "11", StatusCol: "Done"}, pAll, bAll) {
		t.Fatal("unparsed chunk cell with Failed status must block tracked Done for all chunks")
	}
	// An unparseable chunk cell with Passed does not grant Done on its own.
	unparsedPass := "| Chunk | Check | Result |\n| --- | --- | --- |\n| All chunks | macOS | Passed |\n"
	pPass, bPass := parseVerifiedChunks(ctx, unparsedPass, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "11"}, pPass, bPass) {
		t.Fatal("unparsed chunk cell with Passed status must not mark chunks Done")
	}
	// A sprint-wide status table without a Chunk column outside a Chunk heading fails closed on Failed.
	chunklessTable := "# Verification\n- Chunk 04: passed\n\n## macOS\n| Check | Result |\n| --- | --- |\n| full suite | Failed |\n"
	pCL, bCL := parseVerifiedChunks(ctx, chunklessTable, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "04"}, pCL, bCL) {
		t.Fatal("chunkless failing table outside a Chunk heading must block tracked Done for all chunks")
	}
	// A top-level Status: Failed line outside a Chunk heading also fails closed.
	topStatusFail := "# Verification\n- Chunk 04: passed\nStatus: Failed\n"
	pTop, bTop := parseVerifiedChunks(ctx, topStatusFail, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "04"}, pTop, bTop) {
		t.Fatal("top-level non-passing Status line outside a Chunk heading must block tracked Done for all chunks")
	}
	// Emphasized, numbered, and checkbox inline status forms must all block tracked Done.
	markdownForms := strings.Join([]string{
		"- **Chunk 01:** Failed",
		"**Chunk 02**: failed",
		"1. Chunk 03: failed",
		"- [ ] Chunk 04: failed",
	}, "\n")
	pMD, bMD := parseVerifiedChunks(ctx, markdownForms, sprint)
	for _, id := range []string{"01", "02", "03", "04"} {
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: id, StatusCol: "Done"}, pMD, bMD) {
			t.Fatalf("chunk %s: Markdown failure form must block tracked Done", id)
		}
	}
	// Issue numbers and free-text numbers like (macOS 14) must not mark other chunks Done.
	issueRefMD := "| Chunk | Check | Result |\n| --- | --- | --- |\n| 2026-12-11-demo/05 (#12) | Linux | Passed |\n| 07 (macOS 14) | live | Passed |\n- Chunk 06 (#13): passed\n- Chunk 08 (macOS 15): passed\n"
	pIss, bIss := parseVerifiedChunks(ctx, issueRefMD, sprint)
	for _, id := range []string{"05", "06", "07", "08"} {
		if !chunkHasTrackedCompletion(sprintChunkSpec{ID: id}, pIss, bIss) {
			t.Fatalf("expected chunk %s to pass", id)
		}
	}
	for _, id := range []string{"12", "13", "14", "15"} {
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: id}, pIss, bIss) {
			t.Fatalf("free-text number %s must not mark chunk %s Done", id, id)
		}
	}
	// A number after an em dash or spaced hyphen in a Chunk heading title must not expand as a range.
	headingNumMD := "### Chunk 06 — 64 KiB cap\n- **Status:** Passed\n\n### Chunk 01 - 12 platform checks\n- **Status:** Passed\n"
	pHead, bHead := parseVerifiedChunks(ctx, headingNumMD, sprint)
	if !chunkHasTrackedCompletion(sprintChunkSpec{ID: "06"}, pHead, bHead) || !chunkHasTrackedCompletion(sprintChunkSpec{ID: "01"}, pHead, bHead) {
		t.Fatal("expected chunks 01 and 06 to pass from heading status")
	}
	for _, id := range []string{"02", "07", "12", "64"} {
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: id}, pHead, bHead) {
			t.Fatalf("heading title number must not expand range to chunk %s", id)
		}
	}
	// A failing table row with a blank or dash Chunk cell must fail closed for all chunks.
	blankChunkFail := "- Chunk 04: passed\n\n| Chunk | Check | Result |\n| --- | --- | --- |\n| — | full macOS suite | Failed |\n"
	pBlank, bBlank := parseVerifiedChunks(ctx, blankChunkFail, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "04"}, pBlank, bBlank) {
		t.Fatal("failing table row with blank/dash Chunk cell must block tracked Done for all chunks")
	}
	// Descriptive heading titles (such as "Error handling" or "Done-state rendering") scope
	// following status lines without blocking a passing Status line beneath them.
	headingTitleMD := "### Chunk 04 — Error handling\n- **Status:** Passed\n\n### Chunk 05 — Done-state rendering\n- **Status:** Passed\n"
	pTitle, bTitle := parseVerifiedChunks(ctx, headingTitleMD, sprint)
	for _, id := range []string{"04", "05"} {
		if !chunkHasTrackedCompletion(sprintChunkSpec{ID: id}, pTitle, bTitle) {
			t.Fatalf("chunk %s: descriptive heading title must not block passing Status line", id)
		}
	}
	// A GFM verification table without outer pipes must still block Done on Failed.
	pipelessTable := "- Chunk 05: passed\n\nChunk | Result\n--- | ---\n05 | Failed\n"
	pPipe, bPipe := parseVerifiedChunks(ctx, pipelessTable, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "05"}, pPipe, bPipe) {
		t.Fatal("pipeless failing verification table must block tracked Done")
	}
	// Emphasized and plural table headers must still block Done.
	headerAndParen := strings.Join([]string{
		"- Chunk 05: passed",
		"",
		"| **Chunks** | **Results** |",
		"| --- | --- |",
		"| 05 | Failed |",
	}, "\n")
	pHP, bHP := parseVerifiedChunks(ctx, headerAndParen, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "05"}, pHP, bHP) {
		t.Fatal("chunk 05: emphasized/plural header must block tracked Done")
	}
	// Slashes inside free-text notes (issue pairs, platform pairs) must not skip failing rows.
	slashFreeText := strings.Join([]string{
		"- Chunk 05: passed",
		"- Chunk 06: passed",
		"- Chunk 07: passed",
		"",
		"| Chunk | Check | Result |",
		"| --- | --- | --- |",
		"| 05 (#12/#13) | macOS | Failed |",
		"| Chunk 06 (Linux/macOS) | CI | Failed |",
		"- Chunk 07 (Linux/macOS): failed",
	}, "\n")
	pSlash, bSlash := parseVerifiedChunks(ctx, slashFreeText, sprint)
	for _, id := range []string{"05", "06", "07"} {
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: id, StatusCol: "Done"}, pSlash, bSlash) {
			t.Fatalf("chunk %s: slash in free text must still block tracked Done", id)
		}
	}
	// A failing Status/Result line that contains '|' outside a Markdown table must still block Done.
	pipedStatusLine := strings.Join([]string{
		"### Chunk 04 — Guide size",
		"- **Status:** Passed",
		"- **Status:** Failed on macOS (`koinon guide | wc -c` too large)",
	}, "\n")
	pPiped, bPiped := parseVerifiedChunks(ctx, pipedStatusLine, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "04"}, pPiped, bPiped) {
		t.Fatal("piped failing Status line under a chunk heading must block tracked Done")
	}
	topPipedFail := "- Chunk 04: passed\nResult: Failed (Linux | macOS)\n"
	pTopPiped, bTopPiped := parseVerifiedChunks(ctx, topPipedFail, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "04"}, pTopPiped, bTopPiped) {
		t.Fatal("top-level piped failing Result line must block tracked Done for all chunks")
	}
	// A one-column piped | Result | table under a Chunk heading must still block Done on Failed.
	oneColTable := "### Chunk 01 — Single-column table\n| Result |\n| --- |\n| Failed |\n"
	pOne, bOne := parseVerifiedChunks(ctx, oneColTable, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "01", StatusCol: "Done"}, pOne, bOne) {
		t.Fatal("one-column | Result | failing table under Chunk 01 must block tracked Done")
	}
	// En-dash separators must be recognized for inline chunk lines and Status lines.
	enDashMD := "- Chunk 05: passed\n- Chunk 05 – failed on macOS\n\n### Chunk 06 — Guide\n- **Status:** Passed\n- **Status** – Failed\n"
	pEn, bEn := parseVerifiedChunks(ctx, enDashMD, sprint)
	for _, id := range []string{"05", "06"} {
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: id}, pEn, bEn) {
			t.Fatalf("chunk %s: en-dash failure line must block tracked Done", id)
		}
	}
	// Status lines inside HTML comments must not count as passing evidence.
	commentMD := "### Chunk 03 — Setup\n<!--\n- **Status:** Passed\n-->\n<!-- - Chunk 04: passed -->\n"
	pCom, bCom := parseVerifiedChunks(ctx, commentMD, sprint)
	for _, id := range []string{"03", "04"} {
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: id}, pCom, bCom) {
			t.Fatalf("chunk %s: commented-out status must not mark chunk Done", id)
		}
	}
	// Qualified status labels ("macOS status:", "Status (macOS):") and prose failure lines ("Chunk 04 failed ...") must block Done.
	qualStatusMD := strings.Join([]string{
		"- Chunk 04: passed",
		"- Chunk 04 failed on macOS after re-run",
		"",
		"### Chunk 05 — Guide",
		"- **Status:** Passed",
		"- **macOS status:** Failed",
		"",
		"### Chunk 06 — Links",
		"- **Status:** Passed",
		"- Status (macOS): Failed",
	}, "\n")
	pQualS, bQualS := parseVerifiedChunks(ctx, qualStatusMD, sprint)
	for _, id := range []string{"04", "05", "06"} {
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: id}, pQualS, bQualS) {
			t.Fatalf("chunk %s: qualified status label or prose failure line must block tracked Done", id)
		}
	}
	// Backtick-quoted <!-- must not start an HTML comment, and a real unclosed <!-- must fail closed.
	backtickCommentMD := "- Chunk 05: passed\n- Chunk 04: failed — renderer emits `<!--` unescaped\n- Chunk 05: failed on macOS\n"
	pBT, bBT := parseVerifiedChunks(ctx, backtickCommentMD, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "05"}, pBT, bBT) {
		t.Fatal("backtick-quoted <!-- must not swallow subsequent Chunk 05 failure")
	}
	unclosedCommentMD := "- Chunk 05: passed\n<!-- unclosed comment\n- Chunk 05: failed\n"
	pUC, bUC := parseVerifiedChunks(ctx, unclosedCommentMD, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "05"}, pUC, bUC) {
		t.Fatal("unclosed HTML comment in verification.md must fail closed for all chunks")
	}
	// Commented-out chunk table in sprint.md must be ignored so the real table is parsed.
	commentedSprintMD := "<!--\n| Chunk | Status |\n| --- | --- |\n| 01 Old plan | Done |\n-->\n| Chunk | Status |\n| --- | --- |\n| 01 New plan | In progress |\n"
	parsedChunks := parseSprintChunkTable(ctx, commentedSprintMD, nil)
	if len(parsedChunks) != 1 || parsedChunks[0].Title != "New plan" || parsedChunks[0].StatusCol != "In progress" {
		t.Fatalf("commented-out sprint.md table should be skipped, got %+v", parsedChunks)
	}
	// Blockquoted failure lines (such as > [!WARNING] callouts) must still block tracked Done.
	blockquoteMD := "- Chunk 05: passed\n> [!WARNING]\n> Chunk 05: failed on macOS\n"
	pBQ, bBQ := parseVerifiedChunks(ctx, blockquoteMD, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "05", StatusCol: "Done"}, pBQ, bBQ) {
		t.Fatal("blockquoted Chunk 05 failure must block tracked Done")
	}
	// Failure wording in a chunk heading or a sprint-wide status heading must block tracked Done.
	headingFailMD := "- Chunk 04: passed\n### Chunk 04: Failed\n### Chunk 05 — Blocked on macOS\n- **Status:** Passed\n"
	pHF, bHF := parseVerifiedChunks(ctx, headingFailMD, sprint)
	for _, id := range []string{"04", "05"} {
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: id}, pHF, bHF) {
			t.Fatalf("chunk %s: failure wording in chunk heading must block tracked Done", id)
		}
	}
	sprintHeadingFail := "- Chunk 04: passed\n## Result: Failed\n"
	pSHF, bSHF := parseVerifiedChunks(ctx, sprintHeadingFail, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "04"}, pSHF, bSHF) {
		t.Fatal("sprint-wide failing status heading must block tracked Done for all chunks")
	}
	// Word ranges ("05 to 07"), space/plus lists, and mid-line chunk failure prose must all block Done.
	rangeAndMidline := strings.Join([]string{
		"- Chunk 05: passed",
		"- Chunk 06: passed",
		"- Chunk 07: passed",
		"- Chunk 08: passed",
		"- Chunk 09: passed",
		"- Chunk 10: passed",
		"",
		"| Chunk | Result |",
		"| --- | --- |",
		"| 05 to 07 | Failed |",
		"| 08+09 | Failed |",
		"- Re-run of Chunk 10 failed on macOS",
	}, "\n")
	pRM, bRM := parseVerifiedChunks(ctx, rangeAndMidline, sprint)
	for _, id := range []string{"05", "06", "07", "08", "09", "10"} {
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: id}, pRM, bRM) {
			t.Fatalf("chunk %s: word range, plus list, or mid-line prose failure must block tracked Done", id)
		}
	}
	// Heading word ranges ("to"/"through") and statusless chunk matrices must also fail closed.
	headingRangeMD := strings.Join([]string{
		"- Chunk 04: passed",
		"- Chunk 05: passed",
		"- Chunk 06: passed",
		"- Chunk 07: passed",
		"- Chunk 08: passed",
		"- Chunk 09: passed",
		"- Chunk 10: passed",
		"- Chunk 11: passed",
		"### Chunks 04 to 06",
		"Status: Failed",
		"### Chunks 07 through 09",
		"Status: Failed",
		"- Re-run of Chunks 10 to 11 failed on macOS",
	}, "\n")
	pHR, bHR := parseVerifiedChunks(ctx, headingRangeMD, sprint)
	for _, id := range []string{"04", "05", "06", "07", "08", "09", "10", "11"} {
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: id}, pHR, bHR) {
			t.Fatalf("chunk %s: heading/prose word range failure must block tracked Done", id)
		}
	}
	matrixMD := strings.Join([]string{
		"| Chunk | Linux | macOS |",
		"| --- | --- | --- |",
		"| 05 | Passed | Failed |",
		"| 06 | Passed | Passed |",
	}, "\n")
	pMat, bMat := parseVerifiedChunks(ctx, matrixMD, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "05", StatusCol: "Done"}, pMat, bMat) {
		t.Fatal("chunk 05: statusless chunk matrix failure must block tracked Done")
	}
	if !chunkHasTrackedCompletion(sprintChunkSpec{ID: "06", StatusCol: "Done"}, pMat, bMat) {
		t.Fatal("chunk 06: passing row in statusless chunk matrix must preserve tracked Done")
	}
	unparsedMatrixMD := "| Chunk | Linux | macOS |\n| --- | --- | --- |\n| all | Passed | Failed |\n"
	pUM, bUM := parseVerifiedChunks(ctx, unparsedMatrixMD, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "06", StatusCol: "Done"}, pUM, bUM) {
		t.Fatal("chunk 06: unparsed failing row in statusless chunk matrix must fail closed for all chunks")
	}
	// Non-word fail marks (❌, Partial, no) in a statusless chunk matrix must fail closed.
	nonWordMatrixMD := strings.Join([]string{
		"- Chunk 05: passed",
		"- Chunk 06: passed",
		"- Chunk 07: passed",
		"",
		"| Chunk | Linux | macOS |",
		"| --- | --- | --- |",
		"| 05 | ✅ | ❌ |",
		"| 06 | Passed | Partial |",
		"| 07 | yes | no |",
	}, "\n")
	pNW, bNW := parseVerifiedChunks(ctx, nonWordMatrixMD, sprint)
	for _, id := range []string{"05", "06", "07"} {
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: id}, pNW, bNW) {
			t.Fatalf("chunk %s: non-passing cell in statusless chunk matrix must block tracked Done", id)
		}
	}
	// Statusless table and failure prose under a Chunk heading must block that heading's chunk.
	headingStatuslessMD := strings.Join([]string{
		"### Chunk 05 — Guide",
		"- **Status:** Passed",
		"",
		"| Platform | Outcome |",
		"| --- | --- |",
		"| macOS | Failed |",
		"",
		"### Chunk 06 — Re-run",
		"- **Status:** Passed",
		"macOS run failed after re-run.",
	}, "\n")
	pHS, bHS := parseVerifiedChunks(ctx, headingStatuslessMD, sprint)
	for _, id := range []string{"05", "06"} {
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: id}, pHS, bHS) {
			t.Fatalf("chunk %s: failure in heading-scoped statusless table or prose must block tracked Done", id)
		}
	}
	// Chunkless failure lines outside headings (nested list items or top-level statusless tables) fail closed for all chunks.
	nestedFailMD := "- Chunk 04: passed\n  - macOS: failed\n"
	pNF, bNF := parseVerifiedChunks(ctx, nestedFailMD, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "04"}, pNF, bNF) {
		t.Fatal("chunk 04: nested chunkless failure line must fail closed for all chunks")
	}
	topTableFailMD := "- Chunk 04: passed\n\n| Check | Outcome |\n| --- | --- |\n| macOS | Failed |\n"
	pTF, bTF := parseVerifiedChunks(ctx, topTableFailMD, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "04"}, pTF, bTF) {
		t.Fatal("chunk 04: top-level statusless table failure must fail closed for all chunks")
	}
	// Multi-chunk inline lines, failure wording in table Notes columns, zero-padded IDs, and reversed ranges.
	multiInlineMD := "Chunk 05: passed\nChunk 04: passed; Chunk 05: failed\n### Chunk 06\nStatus: passed — chunk 07 failed\n"
	pMI, bMI := parseVerifiedChunks(ctx, multiInlineMD, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "05"}, pMI, bMI) {
		t.Fatal("chunk 05: second chunk failure on inline line must block tracked Done")
	}
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "07", StatusCol: "Done"}, pMI, bMI) {
		t.Fatal("chunk 07: failure named in another chunk's status line must block tracked Done")
	}
	notesFailMD := "| Chunk | Status | Notes |\n| --- | --- | --- |\n| 05 | passed | regressed on macOS, reverted |\n"
	pNotes, bNotes := parseVerifiedChunks(ctx, notesFailMD, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "05"}, pNotes, bNotes) {
		t.Fatal("chunk 05: failure wording in table Notes column must block tracked Done")
	}
	widthAndRevMD := "Chunk 001: failed\n- Chunk 04: passed\nChunks 05-03: failed\n"
	pWR, bWR := parseVerifiedChunks(ctx, widthAndRevMD, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "01", StatusCol: "Done"}, pWR, bWR) {
		t.Fatal("chunk 01: zero-padded Chunk 001 failure must block chunk 01")
	}
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "04"}, pWR, bWR) {
		t.Fatal("chunk 04: reversed range Chunks 05-03 failure must block chunk 04")
	}
	// Statusless table non-word failure cells under a heading and at top level, plus fenced failure logs.
	headingNonWordTableMD := strings.Join([]string{
		"### Chunk 05 — Guide",
		"- **Status:** Passed",
		"",
		"| Platform | Linux | macOS |",
		"| --- | --- | --- |",
		"| tests | yes | no |",
	}, "\n")
	pHNWT, bHNWT := parseVerifiedChunks(ctx, headingNonWordTableMD, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "05"}, pHNWT, bHNWT) {
		t.Fatal("chunk 05: non-word non-passing cell in heading-scoped statusless table must block tracked Done")
	}
	fencedFailMD := "### Chunk 05\nStatus: Passed\n```text\n--- FAIL: TestGuide (0.01s)\nFAIL\n```\n"
	pFF, bFF := parseVerifiedChunks(ctx, fencedFailMD, sprint)
	if chunkHasTrackedCompletion(sprintChunkSpec{ID: "05"}, pFF, bFF) {
		t.Fatal("chunk 05: failure log inside fenced code block must block tracked Done")
	}
	// Multi-byte UTF-8 case folding (Ⱥ grows 2->3 bytes; Kelvin sign K shrinks 3->1) must not panic or mis-slice.
	utf8FoldMD := "- Chunk 05: passed\n- Chunk 06: passed\nȺȺȺȺȺȺȺȺȺȺ failed " + sprint + "/05\n\u212a\u212a\u212a failed " + sprint + "/06\n"
	pUF, bUF := parseVerifiedChunks(ctx, utf8FoldMD, sprint)
	for _, id := range []string{"05", "06"} {
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: id}, pUF, bUF) {
			t.Fatalf("chunk %s: UTF-8 case-folded failure line must block without panic", id)
		}
	}
	// Failure wording outside the captured status value (before colon, in status prefix/qualifier, or in table Chunk cell) must block.
	for _, tc := range []struct {
		name string
		md   string
	}{
		{"inline-before-colon", "- Chunk 06 (macOS) failed; Linux: passed\n"},
		{"inline-blocked-before-colon", "- Chunk 06 blocked on chunk 05: merged\n"},
		{"status-prefix", "### Chunk 06\n- macOS failed, Linux status: passed\n"},
		{"status-qualifier", "### Chunk 06\n- **Status (macOS failed):** Passed\n"},
		{"table-chunk-cell", "| Chunk | Result |\n| --- | --- |\n| 06 failed on macOS | Passed |\n"},
		{"nonchunk-subheading", "### Chunk 06 — Guide\n- **Status:** Passed\n#### macOS run failed\n"},
		{"top-level-nonchunk-heading", "- Chunk 06: passed\n## macOS checks failed\n"},
		{"failures-plural", "### Chunk 06 — Guide\n- **Status:** Passed\n- 3 failures on macOS (TestGuide)\n"},
		{"crashed-word", "### Chunk 06 — Guide\n- **Status:** Passed\n- macOS build crashed on launch\n"},
	} {
		pOut, bOut := parseVerifiedChunks(ctx, tc.md, sprint)
		if chunkHasTrackedCompletion(sprintChunkSpec{ID: "06"}, pOut, bOut) {
			t.Fatalf("%s: failure wording outside captured status must block tracked Done", tc.name)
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
