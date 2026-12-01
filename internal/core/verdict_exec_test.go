package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const testVerdictSHA = "0123456789abcdef0123456789abcdef01234567"

func TestExecuteVerdictBindsPullRequestAndRecordsRun(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name, live, reply, code, runResult string
		otherRepo                          bool
	}{
		{name: "success", live: "open " + testVerdictSHA, reply: `{"merged":true}`, runResult: "completed"},
		{name: "stale SHA", live: "open " + strings.Repeat("a", 40), code: "verdict_target_stale"},
		{name: "closed", live: "closed " + testVerdictSHA, code: "verdict_target_stale"},
		{name: "different repo", otherRepo: true, code: "verdict_target_mismatch"},
		{name: "unconfirmed", live: "open " + testVerdictSHA, reply: `{"merged":false}`, code: "verdict_run_unconfirmed", runResult: "unknown"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newVerdictFixture(t)
			root := t.TempDir()
			where := "owner/repo#12@" + testVerdictSHA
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
			runner := func(_ context.Context, dir string, _ []string, got ...string) ([]byte, error) {
				if dir != root || tt.otherRepo {
					t.Fatalf("unexpected invocation in %q: %q", dir, got)
				}
				if slices.Equal(got, []string{"gh", "api", "--hostname", "github.com", "repos/owner/repo/pulls/12", "--jq", `.state+" "+.head.sha`}) {
					return []byte(tt.live), nil
				}
				if !slices.Equal(got, argv) || tt.runResult == "" || executed {
					t.Fatalf("unexpected mutation: %q", got)
				}
				executed = true
				return []byte(tt.reply), nil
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
			item, err := f.s.DecisionGet(ctx, f.peerKey, ref)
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

func TestVerdictPushUsesApprovedLeaseAndIsolatesRepository(t *testing.T) {
	const ref = "refs/heads/release"
	for _, expected := range []string{testVerdictSHA, missingRefSHA} {
		t.Run(expected, func(t *testing.T) {
			ctx := context.Background()
			f := newVerdictFixture(t)
			state, checkout := t.TempDir(), t.TempDir()
			env := CleanGitEnvironment()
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
				return runVerdictCommand(ctx, dir, env, args...)
			}
			_, err := f.s.executeVerdict(ctx, state, verdictExecution{Reference: "EXEC-PUSH", Directory: checkout, Command: argv}, runner)
			if err != nil || !pushed {
				t.Fatalf("pushed=%v, error=%v", pushed, err)
			}
		})
	}
}

func TestParseVerdictTarget(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	for where, want := range map[string]verdictTarget{
		"owner/repo#12@" + sha:                    {repo: "owner/repo", pr: 12, sha: sha},
		"owner/repo:refs/heads/fix/change@" + sha: {repo: "owner/repo", ref: "refs/heads/fix/change", sha: sha},
	} {
		if got, err := parseVerdictTarget(where); err != nil || got != want {
			t.Errorf("%q parsed as %#v, %v", where, got, err)
		}
	}
	for _, where := range []string{"", "#12@" + sha, "owner/repo#12@0123456", "owner/repo#0@" + sha,
		"owner/repo#9223372036854775808@" + sha, "owner/repo:fix/change@" + sha, "owner/repo#12@" + sha + " more",
		"owner/..#12@" + sha, "owner/repo:refs/heads/../change@" + sha, "owner/repo:refs/heads//change@" + sha,
		"owner/repo:refs/heads/change.lock@" + sha} {
		if _, err := parseVerdictTarget(where); err == nil {
			t.Errorf("parsed invalid target %q", where)
		}
	}
}

func TestReadVerdictCommandUsesStoredOrigin(t *testing.T) {
	f := newVerdictFixture(t)
	ctx := context.Background()
	where := "owner/repo#12@0123456789abcdef0123456789abcdef01234567"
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
	f := newVerdictFixture(t)
	ctx := context.Background()
	argv := []string{"gh", "pr", "view", "12", "--repo", "owner/repo"}
	mustCreate(t, f.s, f.peerKey, "EXEC-RUN", DecisionFields{Title: ptr("Read the pull request"), Kind: ptr("decision"),
		Commands: &[]string{"gh pr view 11 --repo owner/repo", "gh pr view 12 --repo owner/repo"}})
	verdict, err := f.s.DecisionVerdict(withOrigin(ctx, "dashboard"), "EXEC-RUN", 1, "approved", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.beginVerdictRun(ctx, "EXEC-RUN", verdict.ID+1, argv); err == nil {
		t.Fatal("accepted a verdict that was not checked")
	}
	id, err := f.s.beginVerdictRun(ctx, "EXEC-RUN", verdict.ID, argv)
	if err != nil {
		t.Fatal(err)
	}
	var target, result string
	err = f.s.db.QueryRow(`SELECT target,result FROM audit WHERE id=? AND action='verdict-exec'`, id).Scan(&target, &result)
	if err != nil || target != fmt.Sprintf("EXEC-RUN verdict %d command 2", verdict.ID) || result != "started" {
		t.Fatalf("audit = %q %q, error = %v", target, result, err)
	}
}

func TestApprovedVerdictCommand(t *testing.T) {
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
	argv := []string{"gh", "--title", "Robert's fix", "", "$literal;"}
	if got, want := verdictCommandText(argv), `gh --title 'Robert'"'"'s fix' '' '$literal;'`; got != want {
		t.Fatalf("command text = %q, want %q", got, want)
	}
}
