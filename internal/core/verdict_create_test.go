package core

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestExecuteVerdictCreatesAndVerifiesExactPullRequest(t *testing.T) {
	t.Setenv("CLICOLOR_FORCE", "1")
	const reference = "EXEC-CREATE"
	const where = "rwcii/koinon:refs/heads/release/v1->main@" + testVerdictSHA
	const created = `{"number":42,"url":"https://api.github.com/repos/rwcii/koinon/pulls/42","state":"open",` +
		`"head":{"ref":"release/v1","sha":"` + testVerdictSHA + `","repo":{"full_name":"rwcii/koinon"}},` +
		`"base":{"ref":"main","repo":{"full_name":"rwcii/koinon"}}}`
	const closed = `{"number":42,"url":"https://api.github.com/repos/rwcii/koinon/pulls/42","state":"closed"}`
	otherHead := strings.Repeat("a", 40)
	raced := strings.Replace(created, testVerdictSHA, otherHead, 1)
	create := []string{"gh", "api", "--hostname", "github.com", "--method", "POST",
		"repos/rwcii/koinon/pulls", "-f", "head=release/v1", "-f", "base=main",
		"-f", "title=Promote v1", "-f", "body=Reviewed release"}
	read := []string{"gh", "api", "--hostname", "github.com",
		"repos/rwcii/koinon/git/ref/heads/release/v1", "--jq", ".object.sha"}
	closePR := []string{"gh", "api", "--hostname", "github.com", "--method", "PATCH",
		"repos/rwcii/koinon/pulls/42", "-f", "state=closed"}

	for _, tt := range []struct {
		name, live, reply, close, code, result, reason string
		change                                         func([]string) []string
		createErr, closeErr                            error
		cancelAfterCreate, repeat                      bool
		wantCalls                                      [][]string
	}{
		{name: "main promotion creation", live: testVerdictSHA, reply: created,
			result: "completed", reason: "github_pr_42_created", repeat: true, wantCalls: [][]string{read, create, read}},
		{name: "stale before creation", live: otherHead, code: "verdict_target_stale", wantCalls: [][]string{read}},
		{name: "head moved during creation", live: testVerdictSHA, reply: raced, close: closed,
			code: "verdict_pr_mismatch_closed", result: "refused", reason: "github_pr_42_mismatch_closed",
			cancelAfterCreate: true, wantCalls: [][]string{read, create, closePR}},
		{name: "missing head on identified PR", live: testVerdictSHA, reply: strings.Replace(created, testVerdictSHA, "", 1), close: closed,
			code: "verdict_pr_mismatch_closed", result: "refused", reason: "github_pr_42_mismatch_closed",
			wantCalls: [][]string{read, create, closePR}},
		{name: "wrong base on identified PR", live: testVerdictSHA, reply: strings.Replace(created, `"ref":"main"`, `"ref":"other"`, 1), close: closed,
			code: "verdict_pr_mismatch_closed", result: "refused", reason: "github_pr_42_mismatch_closed",
			wantCalls: [][]string{read, create, closePR}},
		{name: "close not confirmed", live: testVerdictSHA, reply: raced, closeErr: context.DeadlineExceeded,
			code: "verdict_run_unconfirmed", result: "unknown", reason: "github_pr_42_mismatch_close_unconfirmed",
			wantCalls: [][]string{read, create, closePR}},
		{name: "close response identifies another PR", live: testVerdictSHA, reply: raced,
			close: strings.ReplaceAll(closed, "42", "43"), code: "verdict_run_unconfirmed",
			result: "unknown", reason: "github_pr_42_mismatch_close_unconfirmed", wantCalls: [][]string{read, create, closePR}},
		{name: "unidentified PR", live: testVerdictSHA, reply: strings.Replace(created, "/pulls/42", "/pulls/43", 1),
			code: "verdict_run_unconfirmed", result: "unknown", reason: "github_pr_creation_unconfirmed", wantCalls: [][]string{read, create}},
		{name: "malformed creation response", live: testVerdictSHA, reply: "{",
			code: "verdict_run_unconfirmed", result: "unknown", reason: "github_pr_creation_unconfirmed", wantCalls: [][]string{read, create}},
		{name: "creation request outcome unknown", live: testVerdictSHA, createErr: context.DeadlineExceeded,
			code: "verdict_run_unconfirmed", result: "unknown", reason: "github_pr_creation_unconfirmed", wantCalls: [][]string{read, create}},
		{name: "GitHub refuses creation", live: testVerdictSHA, createErr: &exec.ExitError{Stderr: []byte("gh: Validation Failed (HTTP 422)")},
			code: "verdict_remote_refused", result: "refused", reason: "github_http_422", wantCalls: [][]string{read, create}},
		{name: "extra argument", change: func(argv []string) []string { return append(argv, "--input", "other") },
			code: "verdict_command_mismatch"},
		{name: "title differs from the approval", change: func(argv []string) []string {
			argv[12] = "title=Other"
			return argv
		}, code: "verdict_command_mismatch"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newVerdictFixture(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			root := t.TempDir()
			w := where
			mustCreate(t, f.s, f.peerKey, reference, DecisionFields{Title: ptr("Create the reviewed release PR"), Kind: ptr("decision"),
				Where: &w, Commands: &[]string{verdictCommandText(create)}})
			if _, err := f.s.DecisionVerdict(withOrigin(ctx, "dashboard"), reference, 1, "approved", ""); err != nil {
				t.Fatal(err)
			}
			var calls int
			runner := func(runCtx context.Context, dir string, env []string, argv ...string) ([]byte, error) {
				if dir != root || calls >= len(tt.wantCalls) || !slices.Equal(argv, tt.wantCalls[calls]) {
					t.Fatalf("unexpected command %d in %q: %q", calls+1, dir, argv)
				}
				if err := runCtx.Err(); err != nil {
					t.Fatalf("command %d canceled: %v", calls+1, err)
				}
				if slices.Contains(env, "CLICOLOR_FORCE=1") || !slices.Contains(env, "NO_COLOR=1") {
					t.Fatal("GitHub CLI output is not forced to plain text")
				}
				calls++
				switch {
				case slices.Equal(argv, create):
					if tt.cancelAfterCreate {
						cancel()
					}
					return []byte(tt.reply), tt.createErr
				case slices.Equal(argv, closePR):
					return []byte(tt.close), tt.closeErr
				default:
					return []byte(tt.live), nil
				}
			}
			argv := slices.Clone(create)
			if tt.change != nil {
				argv = tt.change(argv)
			}
			req := verdictExecution{Reference: reference, Command: argv}
			id, pr, err := f.s.executeVerdict(ctx, root, req, runner)
			if tt.code != "" {
				var refusal WorkRefusal
				if pr != 0 || !errors.As(err, &refusal) || refusal.Code != tt.code {
					t.Fatalf("PR #%d, error %v, want %s", pr, err, tt.code)
				}
			} else if err != nil || pr != 42 {
				t.Fatalf("created PR #%d: %v", pr, err)
			}
			if tt.repeat {
				_, _, err = f.s.executeVerdict(ctx, root, req, runner)
				var refusal WorkRefusal
				if !errors.As(err, &refusal) || refusal.Code != "verdict_run_completed" {
					t.Fatalf("repeat error = %v, want completed", err)
				}
			}
			if calls != len(tt.wantCalls) {
				t.Fatalf("ran %d commands, want %d", calls, len(tt.wantCalls))
			}
			item, err := f.s.DecisionGet(t.Context(), f.peerKey, reference)
			if err != nil {
				t.Fatal(err)
			}
			if tt.result == "" {
				if id != 0 || len(item.Runs) != 0 {
					t.Fatalf("unexpected run: %d, %+v", id, item.Runs)
				}
			} else if len(item.Runs) != 1 || item.Runs[0].ID != id || item.Runs[0].Result != tt.result || item.Runs[0].Reason != tt.reason {
				t.Fatalf("run #%d = %+v, want %s, %s", id, item.Runs, tt.result, tt.reason)
			}
		})
	}
}

func TestVerdictCreationTargetRejectsOtherOperations(t *testing.T) {
	target, err := parseVerdictTarget("owner/repo:refs/heads/fix/change->develop@" + testVerdictSHA)
	if err != nil {
		t.Fatal(err)
	}
	for _, argv := range [][]string{
		{"gh", "pr", "create", "--repo", "owner/repo", "--head", "fix/change", "--base", "develop"},
		{"gh", "api", "--hostname", "github.com", "--method", "POST", "repos/owner/other/pulls",
			"-f", "head=fix/change", "-f", "base=develop", "-f", "title=Title", "-f", "body=Body"},
		{"gh", "api", "--hostname", "github.com", "--method", "POST", "repos/owner/repo/pulls",
			"-f", "head=fork:fix/change", "-f", "base=develop", "-f", "title=Title", "-f", "body=Body"},
		{"gh", "api", "--hostname", "github.com", "--method", "POST", "repos/owner/repo/pulls",
			"-f", "head=fix/change", "-f", "base=main", "-f", "title=Title", "-f", "body=Body"},
		{"gh", "api", "--hostname", "github.com", "--method", "PUT", "repos/owner/repo/pulls/12/merge",
			"-f", "sha=" + testVerdictSHA, "-f", "merge_method=squash"},
		{"git", "push", "https://github.com/owner/repo.git", "refs/heads/fix/change:refs/heads/fix/change"},
	} {
		if _, err := target.validateCommand(argv); err == nil {
			t.Errorf("creation target accepted %q", argv)
		}
	}
}
