package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rwcii/koinon/internal/platform"
)

const VerdictExecTimeout = 2 * time.Minute

const missingRefSHA = "0000000000000000000000000000000000000000"

type verdictTarget struct {
	repo string
	pr   int64
	ref  string
	sha  string
}

var verdictWhere = regexp.MustCompile(`^([A-Za-z0-9-]+/[A-Za-z0-9_.-]+)(?:#([1-9][0-9]*)|:(refs/heads/[A-Za-z0-9_./-]+))@([0-9a-f]{40})$`)

var verdictSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// parseVerdictTarget accepts the board's existing PR form and the corresponding
// repository-qualified branch form. It does not accept an implicit repository.
func parseVerdictTarget(where string) (verdictTarget, error) {
	if parts := verdictWhere.FindStringSubmatch(where); parts != nil {
		target := verdictTarget{repo: parts[1], ref: parts[3], sha: parts[4]}
		_, repo, _ := strings.Cut(target.repo, "/")
		if repo != "." && repo != ".." {
			if parts[2] == "" && validVerdictRef(target.ref) {
				return target, nil
			}
			if pr, err := strconv.ParseInt(parts[2], 10, 64); err == nil {
				target.pr = pr
				return target, nil
			}
		}
	}
	return verdictTarget{}, workError("verdict_target_invalid", "the approved Where field must name OWNER/REPO#PR@SHA or OWNER/REPO:refs/heads/BRANCH@SHA")
}

func validVerdictRef(ref string) bool {
	if strings.Contains(ref, "..") || strings.HasSuffix(ref, ".") {
		return false
	}
	for component := range strings.SplitSeq(ref, "/") {
		if component == "" || strings.HasPrefix(component, ".") || strings.HasSuffix(component, ".lock") {
			return false
		}
	}
	return true
}

func (target verdictTarget) prAPI() string {
	return fmt.Sprintf("repos/%s/pulls/%d", target.repo, target.pr)
}

func (target verdictTarget) gitURL() string { return "https://github.com/" + target.repo + ".git" }

// validateCommand binds the approved command's own arguments to Where. The merge
// endpoint checks sha at mutation time. Push uses an explicit destination lease,
// including an empty expected ref when the card approves creating a branch.
func (target verdictTarget) validateCommand(argv []string) (source string, err error) {
	if target.pr != 0 {
		for _, method := range []string{"merge", "squash", "rebase"} {
			if slices.Equal(argv, []string{"gh", "api", "--hostname", "github.com", "--method", "PUT",
				target.prAPI() + "/merge", "-f", "sha=" + target.sha, "-f", "merge_method=" + method}) {
				return "", nil
			}
		}
	} else {
		expected := target.sha
		if expected == missingRefSHA {
			expected = ""
		}
		prefix := []string{"git", "push", "--force-with-lease=" + target.ref + ":" + expected, target.gitURL()}
		if len(argv) == 5 && slices.Equal(argv[:4], prefix) {
			if sha, ref, ok := strings.Cut(argv[4], ":"); ok && ref == target.ref && verdictSHA.MatchString(sha) && sha != missingRefSHA {
				return sha, nil
			}
		}
	}
	return "", workError("verdict_target_mismatch", "the command must use the approved repository, PR or ref, and head precondition in a supported form")
}

// readVerdictCommand reads the approved target and verifies the command in the
// caller's transaction. The maintainer client's identity stays in the store.
func readVerdictCommand(ctx context.Context, q querier, reference string, argv []string) (DecisionVerdict, int, error) {
	if err := checkReference(reference); err != nil {
		return DecisionVerdict{}, 0, err
	}
	id, item, err := decisionRow(ctx, q, reference)
	if err != nil {
		return DecisionVerdict{}, 0, err
	}
	item.Verdict, err = currentVerdict(ctx, q, id, false)
	if err != nil {
		return DecisionVerdict{}, 0, err
	}
	var origin, signer string
	if item.Verdict != nil {
		if err := q.QueryRowContext(ctx, `SELECT via,signer_user FROM decision_verdicts WHERE id=?`, item.Verdict.ID).
			Scan(&origin, &signer); err != nil {
			return DecisionVerdict{}, 0, err
		}
	}
	index, err := approvedVerdictCommand(item, origin, signer != "", argv)
	if err != nil {
		return DecisionVerdict{}, 0, err
	}
	return *item.Verdict, index, nil
}

// beginVerdictRun checks the authorization again after the live target check. The
// transaction records a start only for the same verdict that the target check used.
func (s *Store) beginVerdictRun(ctx context.Context, reference string, checkedVerdictID int64, argv []string) (int64, error) {
	tx, err := s.begin(noAudit(ctx), ordinary)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := s.now().UnixMilli()
	verdict, index, err := readVerdictCommand(ctx, tx.Tx, reference, argv)
	if err != nil {
		return 0, err
	}
	if verdict.ID != checkedVerdictID {
		return 0, workError("verdict_changed", "the approval changed during the live target check")
	}
	target := fmt.Sprintf("%s verdict %d command %d", reference, verdict.ID, index+1)
	result, err := tx.ExecContext(ctx, `INSERT INTO audit(at,action,target,result) VALUES (?,'verdict-exec',?,'started')`, now, target)
	if err != nil {
		return 0, tx.fail(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

func (s *Store) finishVerdictRun(ctx context.Context, id int64, result, reason string) error {
	tx, err := s.begin(noAudit(ctx), control)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE audit SET result=?,reason=? WHERE id=? AND action='verdict-exec' AND result='started'`,
		result, reason, id); err != nil {
		return tx.fail(err)
	}
	return tx.Commit()
}

func decisionRuns(ctx context.Context, q querier, reference string) ([]AuditRecord, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,at,target,result,reason FROM audit
		WHERE action='verdict-exec' AND target GLOB ? ORDER BY id DESC LIMIT 16`, reference+" verdict *")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []AuditRecord
	for rows.Next() {
		run := AuditRecord{Action: "verdict-exec"}
		if err := rows.Scan(&run.ID, &run.At, &run.Target, &run.Result, &run.Reason); err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

type verdictCommandRunner func(context.Context, string, []string, ...string) ([]byte, error)

func runVerdictCommand(ctx context.Context, directory string, env []string, argv ...string) ([]byte, error) {
	name := argv[0]
	if name == "git" {
		name = platform.GitExecutable()
	}
	cmd := exec.CommandContext(ctx, name, argv[1:]...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = directory, env, time.Second
	return cmd.Output()
}

type verdictExecution struct {
	Reference string   `json:"reference"`
	Directory string   `json:"directory"`
	Command   []string `json:"command"`
}

func (s *Store) executeVerdict(ctx context.Context, state string, req verdictExecution, run verdictCommandRunner) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	verdict, _, err := readVerdictCommand(ctx, tx, req.Reference, req.Command)
	tx.Rollback()
	if err != nil {
		return 0, err
	}
	target, err := parseVerdictTarget(verdict.Snapshot.Where)
	if err != nil {
		return 0, err
	}
	source, err := target.validateCommand(req.Command)
	if err != nil {
		return 0, err
	}
	env := slices.DeleteFunc(CleanGitEnvironment(), func(entry string) bool {
		return strings.HasPrefix(entry, "GH_DEBUG=") || strings.HasPrefix(entry, "GH_FORCE_TTY=")
	})
	env = append(env, "GH_PROMPT_DISABLED=1")
	directory := state
	if target.pr != 0 {
		live, err := run(ctx, directory, env, "gh", "api", "--hostname", "github.com", target.prAPI(), "--jq", `.state+" "+.head.sha`)
		if err != nil {
			return 0, workError("verdict_target_unavailable", "could not read the approved pull request")
		}
		if strings.TrimSpace(string(live)) != "open "+target.sha {
			return 0, workError("verdict_target_stale", "the approved pull request is closed or its head changed")
		}
	} else {
		// Git uses a fresh bare repository for network calls. The checkout contributes
		// objects only, so its hooks, remote configuration and URL rewrites cannot act.
		directory, err = os.MkdirTemp(state, "verdict-git-")
		if err != nil {
			return 0, err
		}
		defer os.RemoveAll(directory)
		env, err = prepareVerdictPush(ctx, run, env, req.Directory, directory, source)
		if err != nil {
			return 0, err
		}
		live, err := run(ctx, directory, env, "git", "ls-remote", "--refs", target.gitURL(), target.ref)
		if err != nil {
			return 0, workError("verdict_target_unavailable", "could not read the approved GitHub ref")
		}
		want := target.sha + "\t" + target.ref
		if target.sha == missingRefSHA {
			want = ""
		}
		if strings.TrimSpace(string(live)) != want {
			return 0, workError("verdict_target_stale", "the approved GitHub ref changed")
		}
	}
	id, err := s.beginVerdictRun(ctx, req.Reference, verdict.ID, req.Command)
	if err != nil {
		return 0, err
	}
	data, runErr := run(ctx, directory, env, req.Command...)
	if runErr == nil && target.pr != 0 {
		var response struct{ Merged bool }
		if json.Unmarshal(data, &response) != nil || !response.Merged {
			runErr = ErrUnavailable
		}
	}
	result, reason := "completed", ""
	if runErr != nil {
		result, reason = "unknown", "command_unconfirmed"
	}
	if err := s.finishVerdictRun(ctx, id, result, reason); err != nil {
		return id, workError("verdict_result_unrecorded", "the command was attempted but its result could not be recorded; check the live target before retrying")
	}
	if runErr != nil {
		return id, workError("verdict_run_unconfirmed", "the approved command did not confirm success; check the live target before retrying")
	}
	return id, nil
}

func prepareVerdictPush(ctx context.Context, run verdictCommandRunner, env []string, checkout, directory, source string) ([]string, error) {
	if !filepath.IsAbs(checkout) {
		return nil, workError("verdict_checkout_required", "run the push from the checkout containing the approved source commit")
	}
	data, err := run(ctx, checkout, env, "git", "rev-parse", "--path-format=absolute", "--git-path", "objects")
	objects := strings.TrimSuffix(string(data), "\n")
	if err != nil || !filepath.IsAbs(objects) || strings.ContainsAny(objects, "\r\n") {
		return nil, workError("verdict_checkout_required", "could not open the checkout's Git objects")
	}
	env = append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=credential.helper", "GIT_CONFIG_VALUE_0=!gh auth git-credential",
		"GIT_CONFIG_KEY_1=http.followRedirects", "GIT_CONFIG_VALUE_1=false")
	if _, err := run(ctx, directory, env, "git", "init", "--bare", "--template="); err != nil {
		return nil, workError("verdict_checkout_required", "could not prepare an isolated Git directory")
	}
	if err := os.WriteFile(filepath.Join(directory, "objects", "info", "alternates"), []byte(objects+"\n"), 0600); err != nil {
		return nil, err
	}
	data, err = run(ctx, directory, env, "git", "cat-file", "-t", source)
	if err != nil || strings.TrimSpace(string(data)) != "commit" {
		return nil, workError("verdict_source_unavailable", "the approved source SHA is not a commit in this checkout")
	}
	return env, nil
}

// verdictCommandText renders argv as one unambiguous terminal-copy command. Comparing
// its rendered form to the snapshot keeps argument boundaries significant.
func verdictCommandText(argv []string) string {
	words := make([]string, len(argv))
	for i, word := range argv {
		if word == "" || strings.ContainsFunc(word, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_@%+=:,./-", r))
		}) {
			word = "'" + strings.ReplaceAll(word, "'", "'\"'\"'") + "'"
		}
		words[i] = word
	}
	return strings.Join(words, " ")
}

// approvedVerdictCommand uses the stored snapshot and the origin recorded by the
// daemon. It returns the zero-based command number for the run record.
func approvedVerdictCommand(item DecisionItem, origin string, signed bool, argv []string) (int, error) {
	verdict := item.Verdict
	if verdict == nil || verdict.Verdict != "approved" || verdict.SupersededAt != 0 ||
		verdict.Revision != item.Revision || item.State != "in_progress" {
		return 0, workError("verdict_not_approved", "the card needs a current approval")
	}
	client, name, _ := strings.Cut(origin, ":")
	maintainer := origin == "dashboard" || client == "mcp" && name != "" || client == "key" && name != "" && signed
	if !maintainer {
		return 0, workError("verdict_origin_unverified", "the card needs a verified maintainer approval")
	}
	if len(verdict.Snapshot.Commands) == 0 {
		return 0, workError("verdict_no_commands", "the approved card lists no commands")
	}
	command := verdictCommandText(argv)
	if printableCommand(command) {
		for index, approved := range verdict.Snapshot.Commands {
			if command == approved {
				return index, nil
			}
		}
	}
	return 0, workError("verdict_command_mismatch", "the command does not match the approved card")
}
