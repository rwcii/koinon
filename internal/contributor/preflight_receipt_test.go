package contributor

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func receiptGit(t *testing.T, repo string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=Synthetic",
		"-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func TestPreflightReceiptReusesContentAndBindsPublicationToHead(t *testing.T) {
	e := newGateEnv(t)
	repo, first, base := publishReuseRepository(t, e)
	reports := t.TempDir()
	env := []string{"PREFLIGHT_REPORTS=" + reports}
	run := func() (string, error) {
		return e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop")
	}
	publish := func() (string, error) {
		return e.run(t, repo, "preflight-publish.sh", env, "42")
	}
	writeResult(t, reports, first, base, "20261123T000000Z-0000000001", false, false)
	if out, err := run(); err != nil || strings.Count(e.read("workers"), "lens=") != 2 {
		t.Fatalf("legacy result was reused or fresh review failed: %v %s", err, out)
	}
	e.write(t, "verdict-security", "REJECT")
	receiptGit(t, repo, "commit", "--allow-empty", "-qm", "new head, same content")
	head := receiptGit(t, repo, "rev-parse", "HEAD")
	e.write(t, "head", head)
	if out, err := publish(); err == nil || !strings.Contains(out, "no preflight result for head "+head) {
		t.Fatalf("published before recording the new head: %v %s", err, out)
	}
	if out, err := run(); err != nil || strings.Count(out, "kept completed") != 2 ||
		strings.Count(e.read("workers"), "lens=") != 2 {
		t.Fatalf("same-content review was repeated: %v %s", err, out)
	}
	if out, err := publish(); err != nil || !strings.Contains(out, "success on "+head) {
		t.Fatalf("exact-head publication: %v %s", err, out)
	}
	if comments := e.read("comments.json"); !strings.Contains(comments, "Medium "+first+" synthetic-finding") ||
		!strings.Contains(comments, "head: "+head) {
		t.Fatalf("first-seen head and published head were not kept distinct: %s", comments)
	}
	if out, err := run(); err != nil {
		t.Fatalf("repeat receipt: %v %s", err, out)
	}
	if out, err := publish(); err != nil || !strings.Contains(out, "already posted") {
		t.Fatalf("published repetitive comment or status: %v %s", err, out)
	}
	runs, _ := filepath.Glob(filepath.Join(reports, head, "*", "security.md"))
	if len(runs) != 2 {
		t.Fatalf("runs: %v", runs)
	}
	if err := os.WriteFile(runs[1], []byte("altered report"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := publish(); err != nil || !strings.Contains(out, "already posted") {
		t.Fatalf("later damaged receipt blocked verified approval: %v %s", err, out)
	}
	if err := os.WriteFile(runs[0], []byte("altered report"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := publish(); err == nil || !strings.Contains(out, "receipt security evidence has changed") {
		t.Fatalf("published damaged evidence: %v %s", err, out)
	}
	if out, err := e.run(t, repo, "preflight-run.sh", append(env, "PREFLIGHT_MODEL=another-model"), "--base", "origin/develop"); err == nil ||
		!strings.Contains(out, "security rejects") || strings.Count(e.read("workers"), "lens=") != 4 {
		t.Fatalf("model change did not start a fresh review: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(repo, "new-content.txt"), []byte("changed content"), 0600); err != nil {
		t.Fatal(err)
	}
	receiptGit(t, repo, "add", "new-content.txt")
	receiptGit(t, repo, "commit", "-qm", "changed tree")
	if out, err := run(); err == nil || !strings.Contains(out, "security rejects") ||
		strings.Count(e.read("workers"), "lens=") != 6 {
		t.Fatalf("changed tree did not start a fresh review: %v %s", err, out)
	}
}

func TestPreflightReceiptConcurrentResumeKeepsCompletedLenses(t *testing.T) {
	e := newGateEnv(t)
	repo, head, _ := publishReuseRepository(t, e)
	reports := t.TempDir()
	env := []string{"PREFLIGHT_REPORTS=" + reports}
	e.write(t, "verdict-code", "EXIT")
	run := func() (string, error) {
		return e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop")
	}
	if out, err := run(); err == nil || !strings.Contains(out, "code failed") {
		t.Fatalf("first review should be incomplete: %v %s", err, out)
	}
	out, err := e.run(t, repo, "preflight-publish.sh", env, "42")
	if err != nil || !strings.Contains(out, "failure on "+head) ||
		!strings.Contains(e.read("comments.json"), "NOT APPROVED") ||
		!strings.Contains(e.read("comments.json"), "| code | failed") {
		t.Fatalf("incomplete receipt did not publish failure: %v %s", err, out)
	}
	e.write(t, "verdict-code", "APPROVE")
	e.write(t, "verdict-security", "REJECT")
	type result struct {
		out string
		err error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			out, err := run()
			results <- result{out, err}
		}()
	}
	for range 2 {
		got := <-results
		if got.err != nil || !strings.Contains(got.out, "kept completed security review") {
			t.Errorf("resume: %v %s", got.err, got.out)
		}
	}
	if workers := e.read("workers"); strings.Count(workers, "lens=security") != 1 ||
		strings.Count(workers, "lens=code") != 2 {
		t.Fatalf("both resumes started workers or lost completed evidence:\n%s", workers)
	}
	if out, err := e.run(t, repo, "preflight-publish.sh", env, "42"); err != nil ||
		!strings.Contains(out, "success on "+head) {
		t.Fatalf("completed receipt did not publish: %v %s", err, out)
	}
}

func TestPreflightPublishVerifiesReceiptAcrossModelAndWorkerChanges(t *testing.T) {
	e := newGateEnv(t)
	repo, head, _ := publishReuseRepository(t, e)
	reports := t.TempDir()
	env := []string{"PREFLIGHT_REPORTS=" + reports}
	if out, err := e.run(t, repo, "preflight-run.sh", append(env, "PREFLIGHT_MODEL=sonnet"), "--base", "origin/develop"); err != nil {
		t.Fatalf("preflight-run with sonnet: %v %s", err, out)
	}
	// Change both PREFLIGHT_MODEL and the installed claude worker digest before publishing.
	workerPath := filepath.Join(e.bin, "claude")
	workerBytes, err := os.ReadFile(workerPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(workerPath, append(workerBytes, []byte("\n# updated worker\n")...), 0700); err != nil {
		t.Fatal(err)
	}
	if out, err := e.run(t, repo, "preflight-publish.sh", append(env, "PREFLIGHT_MODEL=opus"), "42"); err != nil ||
		!strings.Contains(out, "success on "+head) {
		t.Fatalf("publish after model and worker change failed: %v %s", err, out)
	}
}

func TestPreflightPublishRefusesEvidenceFromDifferentCandidate(t *testing.T) {
	e := newGateEnv(t)
	repo, firstHead, _ := publishReuseRepository(t, e)
	reports := t.TempDir()
	env := []string{"PREFLIGHT_REPORTS=" + reports}
	if out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop"); err != nil {
		t.Fatalf("preflight-run on first candidate: %v %s", err, out)
	}
	// Commit a different candidate tree.
	if err := os.WriteFile(filepath.Join(repo, "changed.txt"), []byte("different candidate\n"), 0600); err != nil {
		t.Fatal(err)
	}
	receiptGit(t, repo, "add", "changed.txt")
	receiptGit(t, repo, "commit", "-qm", "different candidate tree")
	secondHead := receiptGit(t, repo, "rev-parse", "HEAD")
	e.write(t, "head", secondHead)

	// Transplant the first candidate's run directory under secondHead and rewrite only .head.
	firstRuns, _ := filepath.Glob(filepath.Join(reports, firstHead, "*", "result.json"))
	if len(firstRuns) != 1 {
		t.Fatalf("first runs: %v", firstRuns)
	}
	firstDir := filepath.Dir(firstRuns[0])
	fakeDir := filepath.Join(reports, secondHead, filepath.Base(firstDir))
	if err := os.MkdirAll(fakeDir, 0700); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(firstDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(firstDir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if entry.Name() == "result.json" {
			data = []byte(strings.ReplaceAll(string(data), firstHead, secondHead))
		}
		if err := os.WriteFile(filepath.Join(fakeDir, entry.Name()), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := e.run(t, repo, "preflight-publish.sh", env, "42"); err == nil ||
		!strings.Contains(out, "receipt does not match the current review content") ||
		strings.Contains(e.read("calls"), "POST") {
		t.Fatalf("published evidence bound to a different candidate: %v %s", err, out)
	}
}

func TestPreflightPublishRefusesEvidenceFromDifferentPolicy(t *testing.T) {
	e := newGateEnv(t)
	repo := standardLensRepository(t, false)
	receiptGit(t, repo, "checkout", "-q", "base")
	factsPath := filepath.Join(repo, ".koinon", "skills", "preflight.md")
	if err := os.MkdirAll(filepath.Dir(factsPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(factsPath, []byte("# Repository facts — preflight\n\n## Review reuse\non\n"), 0600); err != nil {
		t.Fatal(err)
	}
	receiptGit(t, repo, "add", ".koinon/skills/preflight.md")
	receiptGit(t, repo, "commit", "-qm", "enable review reuse")
	receiptGit(t, repo, "update-ref", "refs/remotes/origin/develop", "HEAD")
	receiptGit(t, repo, "checkout", "-q", "main")
	receiptGit(t, repo, "merge", "-q", "--no-edit", "base")
	head := receiptGit(t, repo, "rev-parse", "HEAD")
	e.write(t, "head", head+"\n")
	e.write(t, "brief-wording", "Original standard wording brief.\n")
	reports := t.TempDir()
	env := []string{"PREFLIGHT_REPORTS=" + reports}
	if out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop"); err != nil {
		t.Fatalf("preflight-run on original brief: %v %s", err, out)
	}
	// Change the resolved lens brief at the same head and merge base before publishing.
	e.write(t, "brief-wording", "Changed standard wording brief.\n")
	if out, err := e.run(t, repo, "preflight-publish.sh", env, "42"); err == nil ||
		!strings.Contains(out, "receipt does not match the current review content") ||
		strings.Contains(e.read("calls"), "POST") {
		t.Fatalf("published evidence bound to a different policy/brief: %v %s", err, out)
	}
}

func TestPreflightPublishKeepsVerifiedCompleteReceiptOverLaterRun(t *testing.T) {
	e := newGateEnv(t)
	repo, head, _ := publishReuseRepository(t, e)
	reports := t.TempDir()
	env := []string{"PREFLIGHT_REPORTS=" + reports}
	if out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop"); err != nil {
		t.Fatalf("initial complete review failed: %v %s", err, out)
	}
	// A later incomplete run under a different model key must not hide the verified complete receipt.
	e.write(t, "verdict-code", "EXIT")
	if out, err := e.run(t, repo, "preflight-run.sh", append(env, "PREFLIGHT_MODEL=model-b"), "--base", "origin/develop"); err == nil ||
		!strings.Contains(out, "code failed") {
		t.Fatalf("later incomplete run did not fail as expected: %v %s", err, out)
	}
	if out, err := e.run(t, repo, "preflight-publish.sh", env, "42"); err != nil ||
		!strings.Contains(out, "success on "+head) {
		t.Fatalf("later incomplete run blocked verified complete receipt: %v %s", err, out)
	}
	// A later run on the same identity (even with another effort level and REJECT verdict)
	// reuses the first complete approval and cannot stop the PR.
	e.write(t, "verdict-code", "APPROVE")
	e.write(t, "verdict-security", "REJECT")
	if out, err := e.run(t, repo, "preflight-run.sh", append(env, "CLAUDE_CODE_EFFORT_LEVEL=high"), "--base", "origin/develop"); err != nil {
		t.Fatalf("same-identity rerun did not keep earlier approval: %v %s", err, out)
	}
	if out, err := e.run(t, repo, "preflight-publish.sh", env, "42"); err != nil ||
		!strings.Contains(out, "already posted") {
		t.Fatalf("later same-identity run overrode verified complete approval: %v %s", err, out)
	}
}

func TestPreflightPublishKeepsEarlierRejectAcrossEffortAndAllowsNewModelIdentity(t *testing.T) {
	e := newGateEnv(t)
	repo, head, _ := publishReuseRepository(t, e)
	reports := t.TempDir()
	env := []string{"PREFLIGHT_REPORTS=" + reports}

	// 1. Initial complete run rejects under the default model.
	e.write(t, "verdict-security", "REJECT")
	if out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop"); err == nil ||
		!strings.Contains(out, "security rejects") {
		t.Fatalf("initial reject run did not reject: %v %s", err, out)
	}
	// 2. Rerunning with CLAUDE_CODE_EFFORT_LEVEL=x (outside the review identity) must NOT
	// start a fresh review or clear the earlier rejection.
	e.write(t, "verdict-security", "APPROVE")
	out, err := e.run(t, repo, "preflight-run.sh", append(env, "CLAUDE_CODE_EFFORT_LEVEL=x", "ANTHROPIC_BASE_URL=https://example.invalid"), "--base", "origin/develop")
	exit, _ := err.(*exec.ExitError)
	if exit == nil || exit.ExitCode() != 1 ||
		!strings.Contains(out, "kept completed security review") || strings.Count(e.read("workers"), "lens=") != 2 {
		t.Fatalf("effort/base-url change cleared earlier rejection: %v %s", err, out)
	}
	results, _ := filepath.Glob(filepath.Join(reports, head, "*", "result.json"))
	if len(results) != 2 {
		t.Fatalf("expected two run result.json files, got %v", results)
	}
	sort.Strings(results)
	rawResult, err := os.ReadFile(results[1])
	if err != nil {
		t.Fatal(err)
	}
	var keptResult map[string]any
	if err := json.Unmarshal(rawResult, &keptResult); err != nil {
		t.Fatal(err)
	}
	lenses, _ := keptResult["lenses"].([]any)
	if keptResult["approved"] != false || len(lenses) == 0 {
		t.Fatalf("cached rerun did not keep security reject: %s", rawResult)
	}
	first, _ := lenses[0].(map[string]any)
	if first["lens"] != "security" || first["verdict"] != "reject" {
		t.Fatalf("cached rerun did not keep security reject: %s", rawResult)
	}
	if out, err := e.run(t, repo, "preflight-publish.sh", env, "42"); err != nil ||
		!strings.Contains(out, "failure on "+head) {
		t.Fatalf("earlier rejection did not publish failure: %v %s", err, out)
	}
	// 3. Changing PREFLIGHT_MODEL gives a new review identity and runs fresh workers.
	if out, err := e.run(t, repo, "preflight-run.sh", append(env, "PREFLIGHT_MODEL=model-b"), "--base", "origin/develop"); err != nil ||
		strings.Count(e.read("workers"), "lens=") != 4 {
		t.Fatalf("new model identity did not run fresh approval: %v %s", err, out)
	}
	if out, err := e.run(t, repo, "preflight-publish.sh", env, "42"); err != nil ||
		!strings.Contains(out, "success on "+head) {
		t.Fatalf("new model identity did not publish success: %v %s", err, out)
	}
}

func TestPreflightPublishLabelsAuthorRedactedPublicReport(t *testing.T) {
	e := newGateEnv(t)
	repo, head, _ := publishReuseRepository(t, e)
	reports := t.TempDir()
	env := []string{"PREFLIGHT_REPORTS=" + reports}
	if out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop"); err != nil {
		t.Fatalf("preflight-run failed: %v %s", err, out)
	}
	origFiles, _ := filepath.Glob(filepath.Join(reports, head, "*", "code.md"))
	if len(origFiles) != 1 {
		t.Fatalf("code.md files: %v", origFiles)
	}
	publicPath := filepath.Join(filepath.Dir(origFiles[0]), "code.public.md")
	if err := os.WriteFile(publicPath, []byte("Redacted code report body.\nVERDICT: APPROVE\n"), 0600); err != nil {
		t.Fatal(err)
	}
	publicDigest := receiptGit(t, repo, "hash-object", "--no-filters", "--", publicPath)
	origDigest := receiptGit(t, repo, "hash-object", "--no-filters", "--", origFiles[0])
	resultBytes, err := os.ReadFile(filepath.Join(filepath.Dir(origFiles[0]), "result.json"))
	if err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		ReviewContent string `json:"review_content"`
	}
	if err := json.Unmarshal(resultBytes, &receipt); err != nil || receipt.ReviewContent == "" {
		t.Fatalf("result.json review_content: %v %s", err, resultBytes)
	}
	if out, err := e.run(t, repo, "preflight-publish.sh", env, "42"); err != nil ||
		!strings.Contains(out, "success on "+head) {
		t.Fatalf("publish with public copy failed: %v %s", err, out)
	}
	comments := e.read("comments.json")
	for _, want := range []string{
		"code report (author-redacted copy)",
		"Redacted code report body.",
		"redacted blob `" + publicDigest + "`",
		"receipt `" + receipt.ReviewContent + "`",
	} {
		if !strings.Contains(comments, want) {
			t.Fatalf("comment missing %q:\n%s", want, comments)
		}
	}
	if strings.Contains(comments, origDigest) {
		t.Fatalf("comment leaked unredacted original blob digest %q:\n%s", origDigest, comments)
	}
}

func TestPreflightPublishUsesPublicReportWithoutReceipt(t *testing.T) {
	e := newGateEnv(t)
	repo, head, base := publishRepository(t, e)
	reports := t.TempDir()
	const run = "20261123T000000Z-0000000001"
	dir := writeResult(t, reports, head, base, run, true, true)
	if err := os.WriteFile(filepath.Join(dir, "code.md"), []byte("PRIVATE-HOST internal-only note\nVERDICT: APPROVE\n"), 0600); err != nil {
		t.Fatal(err)
	}
	publicPath := filepath.Join(dir, "code.public.md")
	if err := os.WriteFile(publicPath, []byte("Redacted code report body.\nVERDICT: APPROVE\n"), 0600); err != nil {
		t.Fatal(err)
	}
	publicDigest := receiptGit(t, repo, "hash-object", "--no-filters", "--", publicPath)
	out, err := e.run(t, repo, "preflight-publish.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "42")
	if err != nil || !strings.Contains(out, "success on "+head) {
		t.Fatalf("publish without a receipt failed: %v %s", err, out)
	}
	comments := e.read("comments.json")
	for _, want := range []string{
		"code report (author-redacted copy)",
		"Redacted code report body.",
		"redacted blob `" + publicDigest + "`",
		"receipt `unknown`",
	} {
		if !strings.Contains(comments, want) {
			t.Fatalf("comment missing %q:\n%s", want, comments)
		}
	}
	if strings.Contains(comments, "PRIVATE-HOST") {
		t.Fatalf("comment posted the unredacted report:\n%s", comments)
	}
}

func TestPreflightPublishIgnoresLaterUnreadableReceipt(t *testing.T) {
	e := newGateEnv(t)
	repo, head, _ := publishReuseRepository(t, e)
	reports := t.TempDir()
	env := []string{"PREFLIGHT_REPORTS=" + reports}
	if out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop"); err != nil {
		t.Fatalf("initial complete review failed: %v %s", err, out)
	}
	if out, err := e.run(t, repo, "preflight-run.sh", append(env, "PREFLIGHT_MODEL=model-b"), "--base", "origin/develop"); err != nil {
		t.Fatalf("second complete review failed: %v %s", err, out)
	}
	codeFiles, _ := filepath.Glob(filepath.Join(reports, head, "*", "code.md"))
	if len(codeFiles) != 2 {
		t.Fatalf("code.md files: %v", codeFiles)
	}
	// Make the newer receipt's artifact unreadable (replace file with a directory so it fails under any UID).
	if err := os.Remove(codeFiles[1]); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(codeFiles[1], 0700); err != nil {
		t.Fatal(err)
	}
	if out, err := e.run(t, repo, "preflight-publish.sh", env, "42"); err != nil ||
		!strings.Contains(out, "success on "+head) {
		t.Fatalf("later unreadable receipt stopped verified approval: %v %s", err, out)
	}
}

func TestPreflightPublishOmitsUnverifiedEvidenceForFailedLens(t *testing.T) {
	e := newGateEnv(t)
	repo, head, _ := publishReuseRepository(t, e)
	reports := t.TempDir()
	env := []string{"PREFLIGHT_REPORTS=" + reports}
	e.write(t, "verdict-code", "NONE")
	if out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop"); err == nil ||
		!strings.Contains(out, "code failed") {
		t.Fatalf("review with missing VERDICT did not fail: %v %s", err, out)
	}
	codeFiles, _ := filepath.Glob(filepath.Join(reports, head, "*", "code.md"))
	if len(codeFiles) != 1 {
		t.Fatalf("expected unverified code.md on disk for NONE verdict, got: %v", codeFiles)
	}
	publicPath := filepath.Join(filepath.Dir(codeFiles[0]), "code.public.md")
	if err := os.WriteFile(publicPath, []byte("Unverified public copy text.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := e.run(t, repo, "preflight-publish.sh", env, "42"); err != nil ||
		!strings.Contains(out, "failure on "+head) {
		t.Fatalf("failed-lens receipt did not publish failure: %v %s", err, out)
	}
	comments := e.read("comments.json")
	for _, want := range []string{
		"NOT APPROVED",
		"| code | failed (the report has no last VERDICT line) | unknown | unknown |",
		"| security | approve | 10 | 2 |",
		"Synthetic security report.",
	} {
		if !strings.Contains(comments, want) {
			t.Fatalf("comment missing %q:\n%s", want, comments)
		}
	}
	for _, forbidden := range []string{
		"Synthetic code report.",
		"Unverified public copy text.",
		"code report",
		"author-redacted copy",
	} {
		if strings.Contains(comments, forbidden) {
			t.Fatalf("comment leaked unverified failed-lens evidence %q:\n%s", forbidden, comments)
		}
	}
}

func TestPreflightRunReuseOffByDefaultAndOptIn(t *testing.T) {
	filteredPath := func(t *testing.T, exclude ...string) string {
		t.Helper()
		dir := t.TempDir()
		seen := map[string]bool{}
		for _, name := range exclude {
			seen[name] = true
		}
		for _, pathDir := range filepath.SplitList(os.Getenv("PATH")) {
			entries, err := os.ReadDir(pathDir)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				name := entry.Name()
				if seen[name] {
					continue
				}
				seen[name] = true
				_ = os.Symlink(filepath.Join(pathDir, name), filepath.Join(dir, name))
			}
		}
		return dir
	}

	t.Run("default off runs full review on rerun without lock tool", func(t *testing.T) {
		e := newGateEnv(t)
		repo, _, _ := publishRepository(t, e)
		reports := t.TempDir()
		env := []string{"PREFLIGHT_REPORTS=" + reports}
		if _, err := exec.LookPath("timeout"); err == nil {
			env = append(env, "PATH="+e.bin+string(os.PathListSeparator)+filteredPath(t, "flock", "perl"))
		} else if _, err := exec.LookPath("gtimeout"); err == nil {
			env = append(env, "PATH="+e.bin+string(os.PathListSeparator)+filteredPath(t, "flock", "perl"))
		}
		for i := 1; i <= 2; i++ {
			out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop")
			if err != nil || strings.Contains(out, "kept completed") {
				t.Fatalf("run %d with default reuse off: err=%v out=%s", i, err, out)
			}
		}
		if got := strings.Count(e.read("workers"), "lens="); got != 4 {
			t.Fatalf("expected 4 fresh lens workers across 2 runs, got %d:\n%s", got, e.read("workers"))
		}
		if _, err := os.Stat(filepath.Join(reports, "content-v1")); !os.IsNotExist(err) {
			t.Fatalf("default reuse off created content-v1 cache: %v", err)
		}
	})

	t.Run("explicit off runs full review on rerun", func(t *testing.T) {
		e := newGateEnv(t)
		repo, _, _ := publishRepositoryWithReuse(t, e, "off")
		reports := t.TempDir()
		env := []string{"PREFLIGHT_REPORTS=" + reports}
		for i := 1; i <= 2; i++ {
			out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop")
			if err != nil || strings.Contains(out, "kept completed") {
				t.Fatalf("run %d with explicit reuse off: err=%v out=%s", i, err, out)
			}
		}
		if got := strings.Count(e.read("workers"), "lens="); got != 4 {
			t.Fatalf("expected 4 fresh lens workers across 2 runs, got %d", got)
		}
		if _, err := os.Stat(filepath.Join(reports, "content-v1")); !os.IsNotExist(err) {
			t.Fatalf("explicit reuse off created content-v1 cache: %v", err)
		}
	})

	t.Run("opt-in on reuses completed lenses and requires lock tool", func(t *testing.T) {
		e := newGateEnv(t)
		repo, _, _ := publishReuseRepository(t, e)
		reports := t.TempDir()
		env := []string{"PREFLIGHT_REPORTS=" + reports}
		if out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop"); err != nil {
			t.Fatalf("first run with reuse on: %v %s", err, out)
		}
		if out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop"); err != nil ||
			strings.Count(out, "kept completed") != 2 || strings.Count(e.read("workers"), "lens=") != 2 {
			t.Fatalf("second run with reuse on did not reuse lenses: %v %s", err, out)
		}
		if _, err := exec.LookPath("timeout"); err == nil {
			noLockEnv := []string{
				"PREFLIGHT_REPORTS=" + reports,
				"PATH=" + e.bin + string(os.PathListSeparator) + filteredPath(t, "flock", "perl"),
			}
			if out, err := e.run(t, repo, "preflight-run.sh", noLockEnv, "--base", "origin/develop"); err == nil ||
				!strings.Contains(out, "flock or Perl is required to lock review evidence") {
				t.Fatalf("reuse on without flock/perl did not fail as expected: %v %s", err, out)
			}
		}
	})

	t.Run("adopter base missing heading stays off, Koinon legacy base bootstraps on, explicit base off wins", func(t *testing.T) {
		// Case 1: adopting repo has base lens policy and preflight facts without Review reuse heading;
		// candidate head adds Review reuse: on -> must stay OFF.
		e := newGateEnv(t)
		repo, _, _ := publishRepository(t, e)
		factsPath := filepath.Join(repo, ".koinon", "skills", "preflight.md")
		if err := os.MkdirAll(filepath.Dir(factsPath), 0700); err != nil {
			t.Fatal(err)
		}
		receiptGit(t, repo, "checkout", "-q", "base")
		if err := os.WriteFile(factsPath, []byte("# Repository facts — preflight\n\n## Base ref\norigin/develop\n"), 0600); err != nil {
			t.Fatal(err)
		}
		receiptGit(t, repo, "add", ".koinon/skills/preflight.md")
		receiptGit(t, repo, "commit", "-qm", "adopter base facts without Review reuse heading")
		receiptGit(t, repo, "update-ref", "refs/remotes/origin/develop", "HEAD")
		receiptGit(t, repo, "checkout", "-q", "main")
		receiptGit(t, repo, "merge", "-q", "--no-edit", "base")
		if err := os.WriteFile(factsPath, []byte("# Repository facts — preflight\n\n## Base ref\norigin/develop\n## Review reuse\non\n"), 0600); err != nil {
			t.Fatal(err)
		}
		receiptGit(t, repo, "add", ".koinon/skills/preflight.md")
		receiptGit(t, repo, "commit", "-qm", "candidate tries to enable Review reuse on adopter")
		reports := t.TempDir()
		env := []string{"PREFLIGHT_REPORTS=" + reports}
		for i := 1; i <= 2; i++ {
			if out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop"); err != nil ||
				strings.Contains(out, "kept completed") {
				t.Fatalf("adopter run %d enabled reuse from head: %v %s", i, err, out)
			}
		}
		if got := strings.Count(e.read("workers"), "lens="); got != 4 {
			t.Fatalf("adopter base missing heading did not stay off: workers=%d", got)
		}
		if _, err := os.Stat(filepath.Join(reports, "content-v1")); !os.IsNotExist(err) {
			t.Fatalf("adopter base missing heading created content-v1 cache: %v", err)
		}

		// Case 2: Koinon legacy base (go.mod module github.com/rwcii/koinon + scripts/preflight-publish.sh,
		// no Review reuse heading at base) bootstraps reuse ON from base-side evidence.
		ek := newGateEnv(t)
		repok, _, _ := publishRepository(t, ek)
		receiptGit(t, repok, "checkout", "-q", "base")
		if err := os.WriteFile(filepath.Join(repok, "go.mod"), []byte("module github.com/rwcii/koinon\n\ngo 1.26.6\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(repok, "scripts"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repok, "scripts", "preflight-publish.sh"), []byte("#!/bin/sh\n"), 0700); err != nil {
			t.Fatal(err)
		}
		receiptGit(t, repok, "add", "go.mod", "scripts/preflight-publish.sh")
		receiptGit(t, repok, "commit", "-qm", "legacy Koinon base without Review reuse heading")
		receiptGit(t, repok, "update-ref", "refs/remotes/origin/develop", "HEAD")
		receiptGit(t, repok, "checkout", "-q", "main")
		receiptGit(t, repok, "merge", "-q", "--no-edit", "base")
		reportsk := t.TempDir()
		envk := []string{"PREFLIGHT_REPORTS=" + reportsk}
		if out, err := ek.run(t, repok, "preflight-run.sh", envk, "--base", "origin/develop"); err != nil {
			t.Fatalf("Koinon legacy bootstrap first run failed: %v %s", err, out)
		}
		if out, err := ek.run(t, repok, "preflight-run.sh", envk, "--base", "origin/develop"); err != nil ||
			strings.Count(out, "kept completed") != 2 || strings.Count(ek.read("workers"), "lens=") != 2 {
			t.Fatalf("Koinon legacy base did not keep reuse on: %v %s", err, out)
		}

		// Case 3: explicit base Review reuse: off wins over both Koinon bootstrap and candidate head on.
		e2 := newGateEnv(t)
		repo2, _, _ := publishRepositoryWithReuse(t, e2, "off")
		receiptGit(t, repo2, "checkout", "-q", "base")
		if err := os.WriteFile(filepath.Join(repo2, "go.mod"), []byte("module github.com/rwcii/koinon\n\ngo 1.26.6\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(repo2, "scripts"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo2, "scripts", "preflight-publish.sh"), []byte("#!/bin/sh\n"), 0700); err != nil {
			t.Fatal(err)
		}
		receiptGit(t, repo2, "add", "go.mod", "scripts/preflight-publish.sh")
		receiptGit(t, repo2, "commit", "-qm", "explicit base off in Koinon repo")
		receiptGit(t, repo2, "update-ref", "refs/remotes/origin/develop", "HEAD")
		receiptGit(t, repo2, "checkout", "-q", "main")
		receiptGit(t, repo2, "merge", "-q", "--no-edit", "base")
		factsPath2 := filepath.Join(repo2, ".koinon", "skills", "preflight.md")
		if err := os.WriteFile(factsPath2, []byte("# Repository facts — preflight\n\n## Review reuse\non\n"), 0600); err != nil {
			t.Fatal(err)
		}
		receiptGit(t, repo2, "add", ".koinon/skills/preflight.md")
		receiptGit(t, repo2, "commit", "-qm", "head tries to turn reuse on")
		reports2 := t.TempDir()
		env2 := []string{"PREFLIGHT_REPORTS=" + reports2}
		for i := 1; i <= 2; i++ {
			if out, err := e2.run(t, repo2, "preflight-run.sh", env2, "--base", "origin/develop"); err != nil ||
				strings.Contains(out, "kept completed") {
				t.Fatalf("run %d with explicit base off: %v %s", i, err, out)
			}
		}
		if got := strings.Count(e2.read("workers"), "lens="); got != 4 {
			t.Fatalf("explicit base off was overridden: workers=%d", got)
		}
	})
}

func TestPreflightPublishIgnoresWrongBaseReceiptWhenPlainResultExists(t *testing.T) {
	e := newGateEnv(t)
	repo, head, base := publishRepository(t, e)
	reports := t.TempDir()
	env := []string{"PREFLIGHT_REPORTS=" + reports}

	// Write a receipt bound to a different merge_base for the same head.
	wrongBase := strings.Repeat("b", 40)
	wrongDir := filepath.Join(reports, head, "20261205T000001Z-0000000001")
	if err := os.MkdirAll(wrongDir, 0700); err != nil {
		t.Fatal(err)
	}
	wrongReceipt, _ := json.Marshal(map[string]any{
		"schema":         1,
		"review_content": strings.Repeat("c", 40),
		"content_digest": strings.Repeat("d", 40),
		"head":           head,
		"base":           "origin/other",
		"merge_base":     wrongBase,
		"run":            "20261205T000001Z-0000000001",
		"family":         "claude",
		"policy":         "the base",
		"approved":       true,
		"lenses":         []map[string]any{{"lens": "security", "verdict": "approve", "reason": ""}},
	})
	if err := os.WriteFile(filepath.Join(wrongDir, "result.json"), wrongReceipt, 0600); err != nil {
		t.Fatal(err)
	}

	// Write a valid plain (non-receipt) result for the PR's actual merge_base.
	writeResult(t, reports, head, base, "20261205T000002Z-0000000002", true, true)

	if out, err := e.run(t, repo, "preflight-publish.sh", env, "42"); err != nil ||
		!strings.Contains(out, "success on "+head) {
		t.Fatalf("wrong-base receipt masked valid plain result: %v %s", err, out)
	}
}

func TestPreflightReceiptNormalizesRemoteURLAcrossHTTPSAndSSH(t *testing.T) {
	e := newGateEnv(t)
	repo, head, _ := publishReuseRepository(t, e)
	receiptGit(t, repo, "remote", "add", "origin", "https://github.com/rwcii/koinon.git")
	reports := t.TempDir()
	env := []string{"PREFLIGHT_REPORTS=" + reports}

	if out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop"); err != nil {
		t.Fatalf("first run with HTTPS origin failed: %v %s", err, out)
	}
	// Switch remote.origin.url to SSH spelling for the same owner/repo.
	receiptGit(t, repo, "remote", "set-url", "origin", "git@github.com:RWCII/koinon.git")

	// --verify-result (via preflight-publish.sh) must still verify the receipt.
	if out, err := e.run(t, repo, "preflight-publish.sh", env, "42"); err != nil ||
		!strings.Contains(out, "success on "+head) {
		t.Fatalf("publish failed after switching origin from HTTPS to SSH: %v %s", err, out)
	}
	// Rerun must reuse completed lenses under the same normalized repository identity.
	if out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop"); err != nil ||
		strings.Count(out, "kept completed") != 2 || strings.Count(e.read("workers"), "lens=") != 2 {
		t.Fatalf("rerun did not reuse lenses after HTTPS->SSH URL change: %v %s", err, out)
	}
}

func TestPreflightReceiptDoesNotCollideAcrossDistinctHosts(t *testing.T) {
	e := newGateEnv(t)
	repo, _, _ := publishReuseRepository(t, e)
	receiptGit(t, repo, "remote", "add", "origin", "https://forge-a.example/Owner/Repo.git")
	reports := t.TempDir()
	env := []string{"PREFLIGHT_REPORTS=" + reports}

	if out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop"); err != nil {
		t.Fatalf("first run on forge-a failed: %v %s", err, out)
	}
	for _, otherURL := range []string{
		"https://forge-b.example/owner/repo.git",
		"git@github.com:OWNER/Repo.git",
	} {
		receiptGit(t, repo, "remote", "set-url", "origin", otherURL)
		if out, err := e.run(t, repo, "preflight-publish.sh", env, "42"); err == nil ||
			!strings.Contains(out, "receipt does not match the current review content") {
			t.Fatalf("origin %s reused forge-a receipt at publish: %v %s", otherURL, err, out)
		}
	}
	// Switching to forge-b must run fresh workers rather than reusing forge-a evidence.
	receiptGit(t, repo, "remote", "set-url", "origin", "https://forge-b.example/owner/repo.git")
	if out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "origin/develop"); err != nil ||
		strings.Contains(out, "kept completed") || strings.Count(e.read("workers"), "lens=") != 4 {
		t.Fatalf("forge-b reused forge-a lens evidence: %v %s", err, out)
	}

	// A raw relative filesystem origin "github.com/owner/repo" must not collide with HTTPS GitHub.
	e2 := newGateEnv(t)
	repo2, _, _ := publishReuseRepository(t, e2)
	receiptGit(t, repo2, "remote", "add", "origin", "https://github.com/owner/repo.git")
	reports2 := t.TempDir()
	env2 := []string{"PREFLIGHT_REPORTS=" + reports2}
	if out, err := e2.run(t, repo2, "preflight-run.sh", env2, "--base", "origin/develop"); err != nil {
		t.Fatalf("first run on GitHub origin failed: %v %s", err, out)
	}
	receiptGit(t, repo2, "remote", "set-url", "origin", "github.com/owner/repo")
	if out, err := e2.run(t, repo2, "preflight-publish.sh", env2, "42"); err == nil ||
		!strings.Contains(out, "receipt does not match the current review content") {
		t.Fatalf("relative origin github.com/owner/repo collided with GitHub receipt: %v %s", err, out)
	}
}
