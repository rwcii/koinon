package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const testVerdictSHA = "0123456789abcdef0123456789abcdef01234567"

func TestVerdictExecHTTPOutlastsRequestReadTimeout(t *testing.T) {
	f := newVerdictFixture(t)
	const ref = "EXEC-HTTP"
	where := "owner/repo#12->develop@" + testVerdictSHA
	argv := []string{"gh", "api", "--hostname", "github.com", "--method", "PUT", "repos/owner/repo/pulls/12/merge",
		"-f", "sha=" + testVerdictSHA, "-f", "merge_method=squash"}
	mustCreate(t, f.s, f.peerKey, ref, DecisionFields{Title: ptr("Merge the reviewed head"), Kind: ptr("decision"),
		Where: &where, Commands: &[]string{verdictCommandText(argv)}})
	if _, err := f.s.DecisionVerdict(withOrigin(t.Context(), "dashboard"), ref, 1, "approved", ""); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	stub := "#!/bin/sh\nif [ \"$4\" = --method ]; then\n  /bin/sleep 0.5\n  printf '%s\\n' '{\"merged\":true}'\n" +
		"else\n  printf '%s\\n' 'open " + testVerdictSHA + " develop'\nfi\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	d := &Daemon{store: f.s, root: t.TempDir(), secret: "fixture-verdict-token"}
	server := httptest.NewUnstartedServer(d.handler())
	server.Config.ReadTimeout = 200 * time.Millisecond
	server.Config.WriteTimeout = 200 * time.Millisecond
	server.Start()
	t.Cleanup(server.Close)
	client := server.Client()
	client.Timeout = 5 * time.Second
	body, err := json.Marshal(verdictExecution{Reference: ref, Command: argv})
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/v1/decisions/exec", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+d.secret)
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, err := io.ReadAll(response.Body)
		t.Fatalf("verdict exec status %d: %s (read error %v)", response.StatusCode, body, err)
	}
}

func TestExecuteVerdictBindsPullRequestAndRecordsRun(t *testing.T) {
	t.Setenv("GH_DEBUG", "api")
	t.Setenv("GH_FORCE_TTY", "1")
	t.Setenv("CLICOLOR_FORCE", "1")
	t.Setenv("NO_COLOR", "")
	ctx := context.Background()
	for _, tt := range []struct {
		name, live, reply, code, runResult     string
		otherRepo, oldForm, canceled, timesOut bool
	}{
		{name: "success", live: "open " + testVerdictSHA + " develop", reply: `{"merged":true}`, runResult: "completed"},
		{name: "stale SHA", live: "open " + strings.Repeat("a", 40) + " develop", code: "verdict_target_stale"},
		{name: "closed", live: "closed " + testVerdictSHA + " develop", code: "verdict_target_stale"},
		{name: "base changed", live: "open " + testVerdictSHA + " main", code: "verdict_target_mismatch"},
		{name: "old merge form", oldForm: true, code: "verdict_target_invalid"},
		{name: "different repo", otherRepo: true, code: "verdict_target_mismatch"},
		{name: "unconfirmed", live: "open " + testVerdictSHA + " develop", reply: `{}`, code: "verdict_run_unconfirmed", runResult: "unknown"},
		{name: "canceled during command", live: "open " + testVerdictSHA + " develop", canceled: true, code: "verdict_run_unconfirmed", runResult: "unknown"},
		{name: "deadline during command", live: "open " + testVerdictSHA + " develop", timesOut: true, code: "verdict_run_unconfirmed", runResult: "unknown"},
		{name: "definite refusal", live: "open " + testVerdictSHA + " develop", reply: `{"merged":false}`, code: "verdict_remote_refused", runResult: "refused"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			f := newVerdictFixture(t)
			root := t.TempDir()
			where := "owner/repo#12->develop@" + testVerdictSHA
			if tt.oldForm {
				where = "owner/repo#12@" + testVerdictSHA
			}
			argv := []string{"gh", "api", "--hostname", "github.com", "--method", "PUT", "repos/owner/repo/pulls/12/merge", "-f", "sha=" + testVerdictSHA, "-f", "merge_method=squash"}
			if tt.otherRepo {
				argv[6] = "repos/owner/other/pulls/12/merge"
			}
			const ref = "EXEC-MERGE"
			mustCreate(t, f.s, f.peerKey, ref, DecisionFields{Title: ptr("Merge the reviewed head"), Kind: ptr("decision"),
				Where: &where, Commands: &[]string{verdictCommandText(argv)}})
			if _, err := f.s.DecisionVerdict(withOrigin(ctx, "dashboard"), ref, 1, "approved", ""); err != nil {
				t.Fatal(err)
			}
			var executed bool
			runner := func(runCtx context.Context, dir string, env []string, got ...string) ([]byte, error) {
				if slices.Contains(env, "GH_DEBUG=api") || slices.Contains(env, "GH_FORCE_TTY=1") || slices.Contains(env, "CLICOLOR_FORCE=1") ||
					slices.Contains(env, "NO_COLOR=") || !slices.Contains(env, "NO_COLOR=1") {
					t.Fatal("the GitHub CLI could emit colored output")
				}
				if dir != root || tt.otherRepo || tt.oldForm {
					t.Fatalf("unexpected invocation in %q: %q", dir, got)
				}
				if slices.Equal(got, []string{"gh", "api", "--hostname", "github.com", "repos/owner/repo/pulls/12", "--jq", `.state+" "+.head.sha+" "+.base.ref`}) {
					return []byte(tt.live), nil
				}
				if !slices.Equal(got, argv) || tt.runResult == "" || executed {
					t.Fatalf("unexpected mutation: %q", got)
				}
				executed = true
				if tt.canceled {
					cancel()
					return nil, context.Canceled
				}
				if tt.timesOut {
					<-runCtx.Done()
					return nil, runCtx.Err()
				}
				return []byte(tt.reply), nil
			}
			if tt.timesOut {
				timed, stop := context.WithTimeout(ctx, 500*time.Millisecond)
				defer stop()
				ctx = timed
			}
			id, err := f.s.executeVerdict(ctx, root, verdictExecution{Reference: ref, Directory: t.TempDir(), Command: argv}, runner)
			if tt.code == "" && err != nil {
				t.Fatal(err)
			}
			if tt.code != "" {
				var refusal WorkRefusal
				if !errors.As(err, &refusal) || refusal.Code != tt.code {
					t.Fatalf("error = %v, want %s", err, tt.code)
				}
			}
			item, err := f.s.DecisionGet(context.Background(), f.peerKey, ref)
			wantRuns := 0
			if tt.runResult != "" {
				wantRuns = 1
			}
			if err != nil || executed != (wantRuns == 1) || len(item.Runs) != wantRuns {
				t.Fatalf("executed=%v, runs=%+v, error=%v", executed, item.Runs, err)
			}
			if executed && (item.Runs[0].ID != id || item.Runs[0].Result != tt.runResult) {
				t.Fatalf("audit ID %d, runs=%+v", id, item.Runs)
			}
		})
	}
}

func TestDaemonRestartRemovesStaleVerdictPushDirs(t *testing.T) {
	root := filepath.Join(t.TempDir(), "state")
	cfg := Config{StateDir: root, Listen: []string{"127.0.0.1:0"}}
	daemon, err := Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { daemon.Close() })
	stale, err := os.MkdirTemp(root, verdictPushDirPrefix)
	if err != nil {
		t.Fatal(err)
	}
	checkout := t.TempDir()
	objects := filepath.Join(checkout, "objects")
	if err := os.Mkdir(objects, 0700); err != nil {
		t.Fatal(err)
	}
	info := filepath.Join(stale, "objects", "info")
	if err := os.MkdirAll(info, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(info, "alternates"), []byte(objects+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(root, "unrelated")
	if err := os.Mkdir(unrelated, 0700); err != nil {
		t.Fatal(err)
	}
	ordinaryFile := filepath.Join(root, verdictPushDirPrefix+"file")
	if err := os.WriteFile(ordinaryFile, nil, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, verdictPushDirPrefix+"link")
	if err := os.Symlink(checkout, link); err != nil {
		t.Fatal(err)
	}
	if second, err := Start(cfg); err == nil {
		second.Close()
		t.Fatal("a second daemon acquired the lock")
	}
	if _, err := os.Stat(stale); err != nil {
		t.Fatalf("a start that failed to acquire the lock removed the push directory: %v", err)
	}
	if err := daemon.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { restarted.Close() })
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale push directory after restart: %v", err)
	}
	for _, path := range []string{objects, unrelated, ordinaryFile, link} {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("restart changed %s: %v", path, err)
		}
	}
}

func TestVerdictPushUsesApprovedLeaseAndIsolatesRepository(t *testing.T) {
	parallelTest(t)
	const ref = "refs/heads/release"
	for _, expected := range []string{testVerdictSHA, missingRefSHA} {
		t.Run(expected, func(t *testing.T) {
			ctx := context.Background()
			f := newVerdictFixture(t)
			state, checkout := t.TempDir(), t.TempDir()
			env := append(CleanGitEnvironment(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
			git := func(args ...string) string {
				t.Helper()
				out, err := runVerdictCommand(ctx, checkout, env, append([]string{"git"}, args...)...)
				if err != nil {
					t.Fatal(err)
				}
				return strings.TrimSpace(string(out))
			}
			git("init", "--quiet", "--template=")
			git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "--quiet", "--allow-empty", "-m", "fixture")
			source := git("rev-parse", "HEAD")
			git("config", "url.https://example.invalid/.insteadOf", "https://github.com/")
			lease, live := expected, expected+"\t"+ref
			if expected == missingRefSHA {
				lease, live = "", ""
			}
			argv := []string{"git", "push", "--force-with-lease=" + ref + ":" + lease, "https://github.com/owner/repo.git", source + ":" + ref}
			where := "owner/repo:" + ref + "@" + expected
			mustCreate(t, f.s, f.peerKey, "EXEC-PUSH", DecisionFields{Title: ptr("Publish the reviewed commit"), Kind: ptr("decision"),
				Where: &where, Commands: &[]string{verdictCommandText(argv)}})
			if _, err := f.s.DecisionVerdict(withOrigin(ctx, "mcp:fixture"), "EXEC-PUSH", 1, "approved", ""); err != nil {
				t.Fatal(err)
			}
			var pushed bool
			runner := func(ctx context.Context, dir string, env []string, args ...string) ([]byte, error) {
				if args[1] == "ls-remote" || args[1] == "push" {
					if !strings.HasPrefix(dir, state+string(filepath.Separator)) {
						t.Fatalf("network command ran in %q", dir)
					}
					config, err := os.ReadFile(filepath.Join(dir, "config"))
					if err != nil || strings.Contains(string(config), "insteadOf") {
						t.Fatalf("unexpected push config: %s, %v", config, err)
					}
					if args[1] == "ls-remote" {
						if !slices.Equal(args, []string{"git", "ls-remote", "--refs", argv[3], ref}) {
							t.Fatalf("wrong live lookup: %q", args)
						}
						return []byte(live), nil
					}
					if !slices.Equal(args, argv) {
						t.Fatalf("wrong push: %q", args)
					}
					pushed = true
					return nil, nil
				}
				return runVerdictCommand(ctx, dir, append(env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"), args...)
			}
			_, err := f.s.executeVerdict(ctx, state, verdictExecution{Reference: "EXEC-PUSH", Directory: checkout, Command: argv}, runner)
			if err != nil || !pushed {
				t.Fatalf("pushed=%v, error=%v", pushed, err)
			}
		})
	}
}

func TestVerdictWorkBranchPushPinsEachReviewedHead(t *testing.T) {
	parallelTest(t)
	const ref = "refs/heads/fix/change"
	const reference = "EXEC-BRANCH"
	ctx := context.Background()
	f := newVerdictFixture(t)
	state, checkout := t.TempDir(), t.TempDir()
	env := append(CleanGitEnvironment(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := runVerdictCommand(ctx, dir, env, append([]string{"git"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	git(checkout, "init", "--quiet", "--template=")
	commit := func() string {
		t.Helper()
		git(checkout, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
			"-c", "commit.gpgsign=false", "commit", "--quiet", "--allow-empty", "-m", "fixture")
		head := git(checkout, "rev-parse", "HEAD")
		git(checkout, "update-ref", ref, head)
		return head
	}
	argv := []string{"git", "push", "https://github.com/owner/repo.git", ref + ":" + ref}
	where := "owner/repo:" + ref + "->develop"
	mustCreate(t, f.s, f.peerKey, reference, DecisionFields{Title: ptr("Publish the reviewed work branch"), Kind: ptr("decision"),
		Where: &where, Commands: &[]string{verdictCommandText(argv)}})
	verdict, err := f.s.DecisionVerdict(withOrigin(ctx, "dashboard"), reference, 1, "approved", "")
	if err != nil {
		t.Fatal(err)
	}
	heads := []string{commit(), commit()}
	id, err := f.s.beginVerdictRun(ctx, reference, verdict.ID, argv, heads[0], "")
	if err != nil {
		t.Fatal(err)
	}
	var inProgress WorkRefusal
	if _, err := f.s.beginVerdictRun(ctx, reference, verdict.ID, argv, heads[1], ""); !errors.As(err, &inProgress) || inProgress.Code != "verdict_run_in_progress" {
		t.Fatalf("concurrent push at another source: %v", err)
	}
	if err := f.s.finishVerdictRun(ctx, id, "unknown", "command_unconfirmed"); err != nil {
		t.Fatal(err)
	}
	var got []string
	runner := func(ctx context.Context, dir string, env []string, args ...string) ([]byte, error) {
		switch args[1] {
		case "ls-remote":
			t.Fatal("branch-only push should use Git's non-force update, without a destination lease")
		case "push":
			if !slices.Equal(args, argv) || !strings.HasPrefix(dir, state+string(filepath.Separator)) {
				t.Fatalf("unexpected push: %q from %q", args, dir)
			}
			got = append(got, git(dir, "rev-parse", "--verify", ref))
			return nil, nil
		}
		return runVerdictCommand(ctx, dir, append(env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"), args...)
	}
	request := verdictExecution{Reference: reference, Directory: checkout, Command: argv}
	for _, head := range heads {
		git(checkout, "update-ref", ref, head)
		if _, err := f.s.executeVerdict(ctx, state, request, runner); err != nil {
			t.Fatal(err)
		}
		var refusal WorkRefusal
		if _, err := f.s.executeVerdict(ctx, state, request, runner); !errors.As(err, &refusal) || refusal.Code != "verdict_run_completed" {
			t.Fatalf("duplicate push at %s: %v", head, err)
		}
		if got[len(got)-1] != head {
			t.Fatalf("pushed %q, want %q", got, head)
		}
	}
	if len(got) != 2 || got[0] == got[1] {
		t.Fatalf("pushed heads: %q", got)
	}
}

func TestVerdictWorkBranchPushRequiresSameNonForceRef(t *testing.T) {
	parallelTest(t)
	target, err := parseVerdictTarget("owner/repo:refs/heads/fix/change")
	if err != nil {
		t.Fatal(err)
	}
	refspec := target.ref + ":" + target.ref
	for _, args := range [][]string{
		{"git", "push", "--force", target.gitURL(), refspec},
		{"git", "push", target.gitURL(), "+" + refspec},
		{"git", "push", target.gitURL(), ":" + target.ref},
		{"git", "push", target.gitURL(), "refs/heads/other:" + target.ref},
		{"git", "push", target.gitURL(), target.ref + ":refs/heads/other"},
		{"git", "push", "https://github.com/owner/other.git", refspec},
	} {
		if _, err := target.validateCommand(args); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}

func TestVerdictItemBindsMergeToReviewedBranchHead(t *testing.T) {
	parallelTest(t)
	const where = "owner/repo:refs/heads/fix/change#12->release/v1"
	const ref = "EXEC-ITEM"
	const reviewCheck = `{"context":"external/review","state":"SUCCESS","isRequired":true}`
	const buildCheck = `{"name":"pipeline/build","status":"COMPLETED","conclusion":"SKIPPED","isRequired":true}`
	const policyCheck = `{"name":"policy/report","status":"COMPLETED","conclusion":"NEUTRAL","isRequired":true}`
	const passing = `{"head":"` + testVerdictSHA + `","checks":[` + reviewCheck + `,` + buildCheck + `]}
{"head":"` + testVerdictSHA + `","checks":[` + policyCheck + `,
{"context":"board-verdict","state":"PENDING","isRequired":true},
{"name":"optional","status":"COMPLETED","conclusion":"FAILURE","isRequired":false}]}`
	const live = "open " + testVerdictSHA + " release/v1 owner/repo fix/change"
	for _, tc := range []struct {
		name, live, remote, checks, rules, classic, refusal, reason, prs string
		change                                                           func([]string)
		edit, future                                                     bool
	}{
		{name: "reviewed item with rulesets and classic protection", live: live, remote: testVerdictSHA},
		{name: "future PR resolves to the caller's number", future: true, prs: "12\n", live: live, remote: testVerdictSHA},
		{name: "future PR has no eligible pull request", future: true, refusal: "verdict_target_mismatch"},
		{name: "future PR is ambiguous across pages", future: true, prs: "12\n13\n", refusal: "verdict_target_mismatch"},
		{name: "future PR has a different number", future: true, prs: "13\n", refusal: "verdict_target_mismatch"},
		{name: "future PR changed after lookup", future: true, prs: "12\n", live: strings.Replace(live, "owner/repo", "fork/repo", 1), refusal: "verdict_target_mismatch"},
		{name: "future PR merge method changed", future: true, change: func(args []string) { args[10] = "merge_method=merge" }, refusal: "verdict_command_mismatch"},
		{name: "future PR outside the approved repo", future: true, change: func(args []string) { args[6] = "repos/owner/other/pulls/12/merge" }, refusal: "verdict_command_mismatch"},
		{name: "moved PR", live: strings.Replace(live, testVerdictSHA, missingRefSHA, 1), refusal: "verdict_target_stale"},
		{name: "changed base", live: strings.Replace(live, "release/v1", "develop", 1), refusal: "verdict_target_mismatch"},
		{name: "wrong source branch", live: strings.Replace(live, "fix/change", "fix/other", 1), refusal: "verdict_target_mismatch"},
		{name: "fork", live: strings.Replace(live, "owner/repo", "fork/repo", 1), refusal: "verdict_target_mismatch"},
		{name: "moved ref", live: live, remote: missingRefSHA, refusal: "verdict_target_stale"},
		{name: "missing status", live: live, remote: testVerdictSHA, checks: strings.Replace(passing, reviewCheck+",", "", 1), refusal: "verdict_review_required"},
		{name: "status is not a required result", live: live, remote: testVerdictSHA, checks: strings.Replace(passing, reviewCheck, strings.Replace(reviewCheck, "true", "false", 1), 1), refusal: "verdict_review_required"},
		{name: "latest status failed", live: live, remote: testVerdictSHA, checks: strings.Replace(passing, "SUCCESS", "FAILURE", 1), refusal: "verdict_review_required"},
		{name: "pending required check", live: live, remote: testVerdictSHA, checks: strings.Replace(passing, "COMPLETED", "IN_PROGRESS", 1), refusal: "verdict_review_required"},
		{name: "evidence from a different head", live: live, remote: testVerdictSHA, checks: strings.Replace(passing, testVerdictSHA, missingRefSHA, 1), refusal: "verdict_target_unavailable"},
		{name: "missing branch rules response", live: live, remote: testVerdictSHA, rules: "null", refusal: "verdict_target_unavailable"},
		{name: "zero non-board review checks", live: live, remote: testVerdictSHA, rules: `["board-verdict"]`, classic: "[]",
			refusal: "verdict_review_required", reason: "the base branch requires no review checks"},
		{name: "unapproved method", change: func(args []string) { args[10] = "merge_method=merge" }, refusal: "verdict_command_mismatch"},
		{name: "unapproved PR", change: func(args []string) { args[6] = "repos/owner/repo/pulls/13/merge" }, refusal: "verdict_command_mismatch"},
		{name: "placeholder submitted", change: func(args []string) { args[8] = "sha=REVIEWED_HEAD" }, refusal: "verdict_target_mismatch"},
		{name: "changed Where revision", edit: true, refusal: "verdict_not_approved"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newVerdictFixture(t)
			ctx := t.Context()
			root := t.TempDir()
			push := []string{"git", "push", "https://github.com/owner/repo.git", "refs/heads/fix/change:refs/heads/fix/change"}
			merge := []string{"gh", "api", "--hostname", "github.com", "--method", "PUT", "repos/owner/repo/pulls/12/merge",
				"-f", "sha=" + testVerdictSHA, "-f", "merge_method=squash"}
			template := slices.Clone(merge)
			template[8] = "sha=REVIEWED_HEAD"
			where := where
			if tc.future {
				where = strings.Replace(where, "#12", "", 1)
				template[6] = "repos/owner/repo/pulls/ITEM_PR/merge"
			}
			mustCreate(t, f.s, f.peerKey, ref, DecisionFields{Title: ptr("Deliver the reviewed item"), Kind: ptr("decision"),
				Where: ptr(where), Commands: &[]string{verdictCommandText(push), verdictCommandText(template)}})
			if _, err := f.s.DecisionVerdict(withOrigin(ctx, "dashboard"), ref, 1, "approved", ""); err != nil {
				t.Fatal(err)
			}
			if tc.edit {
				if _, err := f.s.DecisionEdit(ctx, f.peerKey, ref, 1, DecisionFields{Where: ptr(strings.Replace(where, "release/v1", "develop", 1))}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.change != nil {
				tc.change(merge)
			}
			target, err := parseVerdictTarget(where)
			if err != nil {
				t.Fatal(err)
			}
			if source, err := target.validateCommand(push); err != nil || source != target.ref {
				t.Fatalf("item push = %q, %v", source, err)
			}
			if _, err := target.validateCommand([]string{"git", "push", "--force", target.gitURL(), target.ref + ":" + target.ref}); err == nil {
				t.Fatal("item allowed a force push")
			}
			var mutation bool
			rules, classic, checks := tc.rules, tc.classic, tc.checks
			if rules == "" {
				rules = `["external/review"]` + "\n" + `["pipeline/build","board-verdict"]`
			}
			if classic == "" {
				classic = `["policy/report","external/review"]`
			}
			if checks == "" {
				checks = passing
			}
			run := func(_ context.Context, _ string, _ []string, argv ...string) ([]byte, error) {
				switch {
				case tc.future && len(argv) >= 8 && slices.Equal(argv[:8], []string{"gh", "api", "--hostname", "github.com", "--method", "GET", "--paginate", "repos/owner/repo/pulls"}):
					if !slices.Equal(argv[8:15], []string{"-f", "state=open", "-f", "head=owner:fix/change", "-f", "base=release/v1", "--jq"}) {
						t.Fatalf("unexpected future PR query: %q", argv)
					}
					return []byte(tc.prs), nil
				case slices.Equal(argv[:5], []string{"gh", "api", "--hostname", "github.com", "repos/owner/repo/pulls/12"}):
					return []byte(tc.live), nil
				case slices.Equal(argv[:5], []string{"gh", "api", "--hostname", "github.com", "repos/owner/repo/git/ref/heads/fix/change"}):
					return []byte(tc.remote), nil
				case slices.Equal(argv[:6], []string{"gh", "api", "--hostname", "github.com", "--paginate", "repos/owner/repo/rules/branches/release%2Fv1?per_page=100"}):
					return []byte(rules), nil
				case slices.Equal(argv[:5], []string{"gh", "api", "--hostname", "github.com", "repos/owner/repo/branches/release%2Fv1"}):
					return []byte(classic), nil
				case slices.Equal(argv[:6], []string{"gh", "api", "--hostname", "github.com", "--paginate", "graphql"}):
					if tc.reason != "" || !slices.Equal(argv[6:16], []string{"-f", "owner=owner", "-f", "repo=repo", "-f", "head=" + testVerdictSHA, "-F", "pr=12", "-f", "query=" + verdictReviewQuery}) {
						t.Fatalf("unexpected review query: %q", argv)
					}
					return []byte(checks), nil
				case slices.Equal(argv, merge) && tc.refusal == "" && !mutation:
					mutation = true
					return []byte(`{"merged":true}`), nil
				default:
					t.Fatalf("unexpected command: %q", argv)
					return nil, nil
				}
			}
			id, err := f.s.executeVerdict(ctx, root, verdictExecution{Reference: ref, Command: merge}, run)
			if tc.refusal != "" {
				var refusal WorkRefusal
				if id != 0 || mutation || !errors.As(err, &refusal) || refusal.Code != tc.refusal || !strings.Contains(refusal.Error(), tc.reason) {
					t.Fatalf("id=%d mutation=%v error=%v, want %s", id, mutation, err, tc.refusal)
				}
				return
			}
			if err != nil || !mutation {
				t.Fatalf("id=%d mutation=%v error=%v", id, mutation, err)
			}
			runs, err := decisionRuns(ctx, f.s.db, ref)
			if err != nil || len(runs) != 1 || !strings.HasSuffix(runs[0].Target, "command 2 head "+testVerdictSHA+" by cli") {
				t.Fatalf("merge audit = %+v, %v", runs, err)
			}
		})
	}
}

func TestVerdictPushRefusals(t *testing.T) {
	parallelTest(t)
	const ref = "refs/heads/release"
	const reference = "EXEC-PUSH"
	for _, tt := range []struct {
		name, code, lease, destination, objectKind, live, version string
		missingDirectory                                          bool
	}{
		{name: "stale", code: "verdict_target_stale", live: strings.Repeat("b", 40) + "\t" + ref},
		{name: "tag object", code: "verdict_source_unavailable", objectKind: "tag"},
		{name: "missing directory", code: "verdict_checkout_required", missingDirectory: true},
		{name: "old Git", code: "verdict_checkout_required", version: "git version 2.31.9"},
		{name: "unknown Git", code: "verdict_checkout_required", version: "unknown"},
		{name: "lease differs", code: "verdict_target_mismatch", lease: strings.Repeat("b", 40)},
		{name: "ref differs", code: "verdict_target_mismatch", destination: "refs/heads/other"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newVerdictFixture(t)
			ctx := context.Background()
			checkout, state := t.TempDir(), t.TempDir()
			lease, destination := tt.lease, tt.destination
			if lease == "" {
				lease = testVerdictSHA
			}
			if destination == "" {
				destination = ref
			}
			if tt.missingDirectory {
				checkout = filepath.Join(checkout, "missing")
			}
			argv := []string{"git", "push", "--force-with-lease=" + ref + ":" + lease, "https://github.com/owner/repo.git", strings.Repeat("a", 40) + ":" + destination}
			where := "owner/repo:" + ref + "@" + testVerdictSHA
			mustCreate(t, f.s, f.peerKey, reference, DecisionFields{Title: ptr("Publish reviewed commit"), Kind: ptr("decision"),
				Where: &where, Commands: &[]string{verdictCommandText(argv)}})
			if _, err := f.s.DecisionVerdict(withOrigin(ctx, "dashboard"), reference, 1, "approved", ""); err != nil {
				t.Fatal(err)
			}
			runner := func(_ context.Context, dir string, _ []string, args ...string) ([]byte, error) {
				if tt.code == "verdict_target_mismatch" {
					t.Fatal("started a command for a different lease or destination")
				}
				switch args[1] {
				case "--version":
					if tt.version != "" {
						return []byte(tt.version), nil
					}
					return []byte("git version 2.32.0 (Apple Git-123)\n"), nil
				case "rev-parse":
					if tt.version != "" {
						t.Fatal("opened checkout with an unsupported Git version")
					}
					if tt.missingDirectory {
						return nil, os.ErrNotExist
					}
					return []byte(filepath.Join(checkout, ".git", "objects") + "\n"), nil
				case "init":
					return nil, os.MkdirAll(filepath.Join(dir, "objects", "info"), 0700)
				case "cat-file":
					if tt.objectKind != "" {
						return []byte(tt.objectKind), nil
					}
					return []byte("commit"), nil
				case "ls-remote":
					return []byte(tt.live), nil
				default:
					t.Fatalf("unexpected mutation: %q", args)
					return nil, nil
				}
			}
			id, err := f.s.executeVerdict(ctx, state, verdictExecution{Reference: reference, Directory: checkout, Command: argv}, runner)
			var refusal WorkRefusal
			if id != 0 || !errors.As(err, &refusal) || refusal.Code != tt.code {
				t.Fatalf("audit=%d error=%v, want %s", id, err, tt.code)
			}
		})
	}
}

func TestVerdictExplainsKoinonPromotionRestriction(t *testing.T) {
	parallelTest(t)
	const ref = "EXEC-PROMOTION"
	for _, tc := range []struct{ name, where, approvedPR, approvedHead string }{
		{"item", "rwcii/koinon:refs/heads/release/v1#12->main", "12", "REVIEWED_HEAD"},
		{"future PR item", "rwcii/koinon:refs/heads/release/v1->main", "ITEM_PR", "REVIEWED_HEAD"},
		{"merge only", "rwcii/koinon#12->main@" + testVerdictSHA, "12", testVerdictSHA},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newVerdictFixture(t)
			ctx := t.Context()
			merge := []string{"gh", "api", "--hostname", "github.com", "--method", "PUT", "repos/rwcii/koinon/pulls/" + tc.approvedPR + "/merge",
				"-f", "sha=" + tc.approvedHead, "-f", "merge_method=squash"}
			mustCreate(t, f.s, f.peerKey, ref, DecisionFields{Title: ptr("Merge promotion"), Kind: ptr("decision"),
				Where: ptr(tc.where), Commands: &[]string{verdictCommandText(merge)}})
			if _, err := f.s.DecisionVerdict(withOrigin(ctx, "dashboard"), ref, 1, "approved", ""); err != nil {
				t.Fatal(err)
			}
			merge[verdictMergeEndpointArg] = "repos/rwcii/koinon/pulls/12/merge"
			merge[verdictMergeHeadArg] = "sha=" + testVerdictSHA
			run := func(_ context.Context, _ string, _ []string, argv ...string) ([]byte, error) {
				t.Fatalf("unexpected forge command: %q", argv)
				return nil, nil
			}
			id, err := f.s.executeVerdict(ctx, t.TempDir(), verdictExecution{Reference: ref, Command: merge}, run)
			var refusal WorkRefusal
			if id != 0 || !errors.As(err, &refusal) || refusal.Code != "verdict_target_invalid" ||
				!strings.Contains(refusal.Error(), "the maintainer merges Koinon promotion pull requests to main") {
				t.Fatalf("id=%d error=%v, want Koinon promotion refusal", id, err)
			}
		})
	}
}

func TestVerdictMatchesExactRemoteRef(t *testing.T) {
	parallelTest(t)
	target := verdictTarget{ref: "refs/heads/release", sha: testVerdictSHA}
	other := testVerdictSHA + "\trefs/heads/other/refs/heads/release\n"
	exact := testVerdictSHA + "\t" + target.ref + "\n"
	if target.matchesRemoteRef([]byte(other)) || !target.matchesRemoteRef([]byte(other+exact)) {
		t.Fatal("ref lookup must use the exact advertised ref")
	}
	target.sha = missingRefSHA
	if !target.matchesRemoteRef([]byte(other)) || target.matchesRemoteRef([]byte(other+exact)) {
		t.Fatal("a different advertised ref must not hide the missing target or match it")
	}
}

func TestParseVerdictTarget(t *testing.T) {
	parallelTest(t)
	const sha = "0123456789abcdef0123456789abcdef01234567"
	for where, want := range map[string]verdictTarget{
		"owner/repo#12->release/v1@" + sha:             {repo: "owner/repo", pr: 12, base: "release/v1", sha: sha},
		"owner/repo:refs/heads/fix/change@" + sha:      {repo: "owner/repo", ref: "refs/heads/fix/change", sha: sha},
		"owner/repo:refs/heads/fix/change":             {repo: "owner/repo", ref: "refs/heads/fix/change"},
		"owner/repo:refs/heads/fix/change#12->develop": {repo: "owner/repo", pr: 12, base: "develop", ref: "refs/heads/fix/change"},
	} {
		if got, err := parseVerdictTarget(where); err != nil || got != want {
			t.Errorf("%q parsed as %#v, %v", where, got, err)
		}
	}
	for _, where := range []string{"", "#12->develop@" + sha, "owner/repo#12->develop@0123456", "owner/repo#0->develop@" + sha,
		"owner/repo#9223372036854775808->develop@" + sha, "owner/repo:fix/change@" + sha, "owner/repo#12->develop@" + sha + " more",
		"owner/repo#12@" + sha, "owner/repo#12->@" + sha, "owner/repo#12->develop/../main@" + sha,
		"owner/..#12->develop@" + sha, "owner/repo:refs/heads/../change@" + sha, "owner/repo:refs/heads//change@" + sha,
		"owner/repo:refs/heads/change.lock@" + sha, "owner/repo#12->develop",
		"owner/repo:refs/heads/main", "owner/repo:refs/heads/develop", "owner/repo:refs/heads/main#12->develop",
		"owner/repo:refs/heads/fix/change#12->fix/change",
		"owner/repo:refs/heads/fix/change#12->develop@" + sha} {
		if _, err := parseVerdictTarget(where); err == nil {
			t.Errorf("parsed invalid target %q", where)
		}
	}
}

func TestReadVerdictCommandUsesStoredOrigin(t *testing.T) {
	parallelTest(t)
	f := newVerdictFixture(t)
	ctx := context.Background()
	where := "owner/repo#12->develop@" + testVerdictSHA
	argv := []string{"gh", "pr", "view", "12", "--repo", "owner/repo"}
	for _, ref := range []string{"EXEC-LEGACY", "EXEC-DASHBOARD"} {
		mustCreate(t, f.s, f.peerKey, ref, DecisionFields{Title: ptr("Read the pull request"), Kind: ptr("decision"),
			Where: &where, Commands: &[]string{"gh pr view 12 --repo owner/repo"}})
	}
	mustVerdict(t, f.s, "EXEC-LEGACY", 1, "approved")
	if _, err := f.s.DecisionVerdict(withOrigin(ctx, "dashboard"), "EXEC-DASHBOARD", 1, "approved", ""); err != nil {
		t.Fatal(err)
	}
	tx, err := f.s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, _, err := readVerdictCommand(ctx, tx, "EXEC-LEGACY", argv); err == nil {
		t.Fatal("accepted an approval with no stored origin")
	}
	verdict, index, err := readVerdictCommand(ctx, tx, "EXEC-DASHBOARD", argv)
	if err != nil || verdict.Snapshot.Where != where || index != 0 {
		t.Fatalf("verdict = %#v, index = %d, error = %v", verdict, index, err)
	}
}

func TestBeginVerdictRunRecordsCheckedApproval(t *testing.T) {
	parallelTest(t)
	f := newVerdictFixture(t)
	ctx := context.Background()
	argv := []string{"gh", "pr", "view", "12", "--repo", "owner/repo"}
	mustCreate(t, f.s, f.peerKey, "EXEC-RUN", DecisionFields{Title: ptr("Read the pull request"), Kind: ptr("decision"),
		Commands: &[]string{"gh pr view 11 --repo owner/repo", "gh pr view 12 --repo owner/repo"}})
	verdict, err := f.s.DecisionVerdict(withOrigin(ctx, "dashboard"), "EXEC-RUN", 1, "approved", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.beginVerdictRun(ctx, "EXEC-RUN", verdict.ID+1, argv, "", ""); err == nil {
		t.Fatal("accepted a verdict that was not checked")
	}
	id, err := f.s.beginVerdictRun(ctx, "EXEC-RUN", verdict.ID, argv, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var target, result string
	err = f.s.db.QueryRow(`SELECT target,result FROM audit WHERE id=? AND action='verdict-exec'`, id).Scan(&target, &result)
	if err != nil || target != fmt.Sprintf("EXEC-RUN verdict %d command 2 by cli", verdict.ID) || result != "started" {
		t.Fatalf("audit = %q %q, error = %v", target, result, err)
	}
	var refusal WorkRefusal
	if _, err := f.s.beginVerdictRun(ctx, "EXEC-RUN", verdict.ID, argv, "", ""); !errors.As(err, &refusal) || refusal.Code != "verdict_run_in_progress" {
		t.Fatalf("running command: %v", err)
	}
	if err := f.s.closeStartedAuditRuns(ctx); err != nil {
		t.Fatal(err)
	}
	var reason string
	err = f.s.db.QueryRow(`SELECT result,reason FROM audit WHERE id=?`, id).Scan(&result, &reason)
	if err != nil || result != "unknown" || reason != "daemon_restarted" {
		t.Fatalf("restart audit = %q %q, error = %v", result, reason, err)
	}
	id, err = f.s.beginVerdictRun(ctx, "EXEC-RUN", verdict.ID, argv, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.finishVerdictRun(ctx, id, "completed", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.beginVerdictRun(ctx, "EXEC-RUN", verdict.ID, argv, "", ""); !errors.As(err, &refusal) || refusal.Code != "verdict_run_completed" {
		t.Fatalf("completed command: %v", err)
	}
}

func TestVerdictMergeResultKeepsOnlyKnownReason(t *testing.T) {
	parallelTest(t)
	for _, tt := range []struct{ stderr, result, reason string }{
		{"gh: private data from the remote (HTTP 403)\n", "refused", "github_http_403"},
		{"gh: private data from the remote (HTTP 500)\n", "unknown", "command_unconfirmed"},
		{"connection closed with private data\n", "unknown", "command_unconfirmed"},
	} {
		err := &exec.ExitError{Stderr: []byte(tt.stderr)}
		if got, why := verdictMergeResult(nil, err); got != tt.result || why != tt.reason {
			t.Errorf("result = %q %q, want %q %q", got, why, tt.result, tt.reason)
		}
	}
}

func TestVerdictRunnerResolvesGitHubCLIForGitAndHTTP(t *testing.T) {
	home := filepath.Join(t.TempDir(), "fixture's home")
	bin := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	local := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(local, 0700); err != nil {
		t.Fatal(err)
	}
	gh := filepath.Join(local, "gh")
	for path, script := range map[string]string{
		gh:                        "#!/bin/sh\nprintf '%s\\n' \"$1\"\n",
		filepath.Join(bin, "git"): "#!/bin/sh\nprintf '%s\\n' \"$GIT_CONFIG_VALUE_0\"\n",
	} {
		if err := os.WriteFile(path, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	if out, err := runVerdictCommand(ctx, home, os.Environ(), "gh", "api"); err != nil || string(out) != "api\n" {
		t.Fatalf("gh lookup: %q, %v", out, err)
	}
	env := append(os.Environ(), verdictCredentialHelper)
	out, err := runVerdictCommand(ctx, home, env, "git", "ls-remote")
	if want := "!" + verdictCommandText([]string{gh}) + " auth git-credential\n"; err != nil || string(out) != want {
		t.Fatalf("credential helper = %q, want %q, error %v", out, want, err)
	}
}

func TestApprovedVerdictCommand(t *testing.T) {
	parallelTest(t)
	argv := []string{"gh", "pr", "view", "12", "--repo", "owner/repo"}
	for _, tt := range []struct {
		name   string
		change func(*DecisionItem)
		origin string
		signed bool
		code   string
	}{
		{name: "dashboard", origin: "dashboard"},
		{name: "maintainer client", origin: "mcp:client"},
		{name: "signed client", origin: "key:client", signed: true},
		{name: "no verdict", origin: "dashboard", change: func(i *DecisionItem) { i.Verdict = nil }, code: "verdict_not_approved"},
		{name: "declined", origin: "dashboard", change: func(i *DecisionItem) { i.Verdict.Verdict = "declined" }, code: "verdict_not_approved"},
		{name: "previous revision", origin: "dashboard", change: func(i *DecisionItem) { i.Revision++ }, code: "verdict_not_approved"},
		{name: "closed", origin: "dashboard", change: func(i *DecisionItem) { i.State = "archived" }, code: "verdict_not_approved"},
		{name: "unverified", code: "verdict_origin_unverified"},
		{name: "unsigned key client", origin: "key:client", code: "verdict_origin_unverified"},
		{name: "no commands", origin: "dashboard", change: func(i *DecisionItem) { i.Verdict.Snapshot.Commands = nil }, code: "verdict_no_commands"},
		{name: "different argv", origin: "dashboard", change: func(i *DecisionItem) { i.Verdict.Snapshot.Commands = []string{"gh pr view '12 --repo' owner/repo"} }, code: "verdict_command_mismatch"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			card := DecisionItem{Revision: 3, State: "in_progress", Verdict: &DecisionVerdict{
				Revision: 3, Verdict: "approved", Snapshot: DecisionSnapshot{
					Commands: []string{"gh pr view 11 --repo owner/repo", "gh pr view 12 --repo owner/repo"},
				},
			}}
			if tt.change != nil {
				tt.change(&card)
			}
			index, err := approvedVerdictCommand(card, tt.origin, tt.signed, argv)
			if tt.code == "" {
				if err != nil || index != 1 {
					t.Fatalf("command index = %d, error = %v", index, err)
				}
				return
			}
			var refusal WorkRefusal
			if !errors.As(err, &refusal) || refusal.Code != tt.code {
				t.Fatalf("error = %v, want %s", err, tt.code)
			}
		})
	}
}

func TestVerdictCommandText(t *testing.T) {
	parallelTest(t)
	argv := []string{"gh", "--title", "Fixture's fix", "", "$literal;"}
	if got, want := verdictCommandText(argv), `gh --title 'Fixture'"'"'s fix' '' '$literal;'`; got != want {
		t.Fatalf("command text = %q, want %q", got, want)
	}
}

func TestVerdictExecRecordsCallerSession(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	f := newVerdictFixture(t)
	if _, err := fixtureExec(f.s, `UPDATE sessions SET host_pid=4000,host_start=44 WHERE family=? AND id=?`, f.peerKey.Family, f.peerKey.ID); err != nil {
		t.Fatal(err)
	}
	var peerName string
	if err := f.s.db.QueryRow(`SELECT name FROM names WHERE family=? AND session_id=? AND kind='peer'`, f.peerKey.Family, f.peerKey.ID).Scan(&peerName); err != nil {
		t.Fatal(err)
	}
	parents := map[int]int{4200: 4100, 4100: 4000, 4000: 1}
	starts := map[int]int64{4200: 420, 4000: 44}
	commands := map[int]string{4100: "/bin/sh"}
	f.s.processParent = func(pid int) (int, error) { return parents[pid], nil }
	f.s.processStart = func(pid int) (int64, error) {
		if v, ok := starts[pid]; ok {
			return v, nil
		}
		return 0, errors.New("gone")
	}
	f.s.processCommand = func(pid int) (string, []string, error) { return commands[pid], nil, nil }

	f.s.processEnvironment = func(pid int, name string) (string, error) {
		if pid == 4100 && name == "CLAUDECODE" {
			return "1", nil
		}
		return "", nil
	}

	if got := f.s.verdictCaller(ctx, &ObservationReporter{PID: 4200, Start: 420}); got != "agent "+peerName {
		t.Fatalf("verified caller = %q, want %q", got, "agent "+peerName)
	}
	if got := f.s.verdictCaller(ctx, nil); got != "cli" {
		t.Fatalf("nil reporter = %q, want cli", got)
	}
	if got := f.s.verdictCaller(ctx, &ObservationReporter{PID: 4200, Start: 999}); got != "cli" {
		t.Fatalf("mismatched reporter start = %q, want cli", got)
	}
	starts[4000] = 55
	if got := f.s.verdictCaller(ctx, &ObservationReporter{PID: 4200, Start: 420}); got != "cli" {
		t.Fatalf("mismatched host start = %q, want cli", got)
	}
	starts[4000] = 44
	commands[4100] = "/usr/local/bin/codex"
	if got := f.s.verdictCaller(ctx, &ObservationReporter{PID: 4200, Start: 420}); got != "cli" {
		t.Fatalf("intervening unregistered agent = %q, want cli", got)
	}
	commands[4100] = "/bin/sh"
	// Two live sessions sharing host_pid is ambiguous and falls back to cli.
	if _, err := fixtureExec(f.s, `UPDATE sessions SET host_pid=4000,host_start=44 WHERE family=? AND id=?`, f.holderKey.Family, f.holderKey.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.s.verdictCaller(ctx, &ObservationReporter{PID: 4200, Start: 420}); got != "cli" {
		t.Fatalf("ambiguous host_pid = %q, want cli", got)
	}
	if _, err := fixtureExec(f.s, `UPDATE sessions SET host_pid=0,host_start=0 WHERE family=? AND id=?`, f.holderKey.Family, f.holderKey.ID); err != nil {
		t.Fatal(err)
	}

	// End-to-end executeVerdict records "by agent PEER" on the audit row.
	where := "owner/repo#9->develop@" + testVerdictSHA
	argv := []string{"gh", "api", "--hostname", "github.com", "--method", "PUT", "repos/owner/repo/pulls/9/merge",
		"-f", "sha=" + testVerdictSHA, "-f", "merge_method=squash"}
	mustCreate(t, f.s, f.peerKey, "EXEC-CALLER", DecisionFields{
		Title: ptr("Merge pull request 9"), Kind: ptr("decision"), Where: &where, Commands: &[]string{verdictCommandText(argv)},
	})
	verdict, err := f.s.DecisionVerdict(withOrigin(ctx, "dashboard"), "EXEC-CALLER", 1, "approved", "")
	if err != nil {
		t.Fatal(err)
	}
	runner := func(_ context.Context, _ string, _ []string, got ...string) ([]byte, error) {
		if slices.Contains(got, "PUT") {
			return []byte(`{"merged":true}`), nil
		}
		return []byte("open " + testVerdictSHA + " develop\n"), nil
	}
	id, err := f.s.executeVerdict(ctx, t.TempDir(), verdictExecution{
		Reference: "EXEC-CALLER", Directory: t.TempDir(), Command: argv,
		Reporter: &ObservationReporter{PID: 4200, Start: 420},
	}, runner)
	if err != nil {
		t.Fatal(err)
	}
	var gotTarget string
	if err := f.s.db.QueryRow(`SELECT target FROM audit WHERE id=?`, id).Scan(&gotTarget); err != nil {
		t.Fatal(err)
	}
	wantTarget := fmt.Sprintf("EXEC-CALLER verdict %d command 1 by agent %s", verdict.ID, peerName)
	if gotTarget != wantTarget {
		t.Fatalf("audit target = %q, want %q", gotTarget, wantTarget)
	}
}

func TestBeginVerdictRunMatchesLegacyAndAttributedRows(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	f := newVerdictFixture(t)
	now := f.s.now().UnixMilli()

	// 1. Plain merge: legacy row (no " by *") blocks both in_progress and completed.
	mergeWhere := "owner/repo#14->develop@" + testVerdictSHA
	mergeArgv := []string{"gh", "api", "--hostname", "github.com", "--method", "PUT", "repos/owner/repo/pulls/14/merge",
		"-f", "sha=" + testVerdictSHA, "-f", "merge_method=squash"}
	mustCreate(t, f.s, f.peerKey, "LEGACY-MERGE", DecisionFields{
		Title: ptr("Merge 14"), Kind: ptr("decision"), Where: &mergeWhere, Commands: &[]string{verdictCommandText(mergeArgv)},
	})
	mv, err := f.s.DecisionVerdict(withOrigin(ctx, "dashboard"), "LEGACY-MERGE", 1, "approved", "")
	if err != nil {
		t.Fatal(err)
	}
	legacyMergeTarget := fmt.Sprintf("LEGACY-MERGE verdict %d command 1", mv.ID)
	if _, err := fixtureExec(f.s, `INSERT INTO audit(at,action,target,result) VALUES (?,'verdict-exec',?,'started')`, now, legacyMergeTarget); err != nil {
		t.Fatal(err)
	}
	var refusal WorkRefusal
	if _, err := f.s.beginVerdictRun(ctx, "LEGACY-MERGE", mv.ID, mergeArgv, "", "agent codex-1"); !errors.As(err, &refusal) || refusal.Code != "verdict_run_in_progress" {
		t.Fatalf("legacy started merge: %v", err)
	}
	if _, err := fixtureExec(f.s, `UPDATE audit SET result='completed' WHERE target=?`, legacyMergeTarget); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.beginVerdictRun(ctx, "LEGACY-MERGE", mv.ID, mergeArgv, "", "agent codex-1"); !errors.As(err, &refusal) || refusal.Code != "verdict_run_completed" {
		t.Fatalf("legacy completed merge: %v", err)
	}

	// 2. Work-branch push: attributed completed row blocks same SHA and allows a new SHA.
	pushWhere := "owner/repo:refs/heads/fix/topic"
	pushArgv := []string{"git", "push", "https://github.com/owner/repo.git", "refs/heads/fix/topic:refs/heads/fix/topic"}
	mustCreate(t, f.s, f.peerKey, "ATTR-PUSH", DecisionFields{
		Title: ptr("Push fix/topic"), Kind: ptr("decision"), Where: &pushWhere, Commands: &[]string{verdictCommandText(pushArgv)},
	})
	pv, err := f.s.DecisionVerdict(withOrigin(ctx, "dashboard"), "ATTR-PUSH", 1, "approved", "")
	if err != nil {
		t.Fatal(err)
	}
	shaA := "1111111111111111111111111111111111111111"
	shaB := "2222222222222222222222222222222222222222"
	id, err := f.s.beginVerdictRun(ctx, "ATTR-PUSH", pv.ID, pushArgv, shaA, "agent agy-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.beginVerdictRun(ctx, "ATTR-PUSH", pv.ID, pushArgv, shaB, "agent codex-1"); !errors.As(err, &refusal) || refusal.Code != "verdict_run_in_progress" {
		t.Fatalf("attributed started push: %v", err)
	}
	if err := f.s.finishVerdictRun(ctx, id, "completed", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.beginVerdictRun(ctx, "ATTR-PUSH", pv.ID, pushArgv, shaA, "agent codex-1"); !errors.As(err, &refusal) || refusal.Code != "verdict_run_completed" {
		t.Fatalf("attributed completed push same sha: %v", err)
	}
	if idB, err := f.s.beginVerdictRun(ctx, "ATTR-PUSH", pv.ID, pushArgv, shaB, "agent codex-1"); err != nil {
		t.Fatalf("attributed push new sha: %v", err)
	} else if err := f.s.finishVerdictRun(ctx, idB, "completed", ""); err != nil {
		t.Fatal(err)
	}

	// 3. Item merge: legacy completed head row blocks a second merge at any head.
	itemWhere := "owner/repo:refs/heads/fix/item#20->develop"
	itemTemplate := "gh api --hostname github.com --method PUT repos/owner/repo/pulls/20/merge -f sha=REVIEWED_HEAD -f merge_method=squash"
	itemArgv := []string{"gh", "api", "--hostname", "github.com", "--method", "PUT", "repos/owner/repo/pulls/20/merge",
		"-f", "sha=" + shaB, "-f", "merge_method=squash"}
	mustCreate(t, f.s, f.peerKey, "LEGACY-ITEM", DecisionFields{
		Title: ptr("Item 20"), Kind: ptr("decision"), Where: &itemWhere, Commands: &[]string{itemTemplate},
	})
	iv, err := f.s.DecisionVerdict(withOrigin(ctx, "dashboard"), "LEGACY-ITEM", 1, "approved", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixtureExec(f.s, `INSERT INTO audit(at,action,target,result) VALUES (?,'verdict-exec',?,'completed')`,
		now, fmt.Sprintf("LEGACY-ITEM verdict %d command 1 head %s", iv.ID, shaA)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.beginVerdictRun(ctx, "LEGACY-ITEM", iv.ID, itemArgv, "", "agent agy-1"); !errors.As(err, &refusal) || refusal.Code != "verdict_run_completed" {
		t.Fatalf("legacy completed item merge: %v", err)
	}
}
