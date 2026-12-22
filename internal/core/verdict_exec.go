package core

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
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

const (
	verdictExecTimeout       = 2 * time.Minute
	verdictWaitDelay         = time.Second
	verdictAuditTimeout      = 5 * time.Second
	verdictResponseTimeout   = verdictExecTimeout + verdictWaitDelay + verdictAuditTimeout + 4*time.Second
	VerdictExecClientTimeout = verdictResponseTimeout + 5*time.Second
)

const verdictPushDirPrefix = "verdict-git-"

const missingRefSHA = "0000000000000000000000000000000000000000"

type verdictTarget struct {
	repo string
	pr   int64
	base string
	ref  string
	sha  string
}

var verdictWhere = regexp.MustCompile(`^([A-Za-z0-9-]+/[A-Za-z0-9_.-]+)(?::(refs/heads/[A-Za-z0-9_./-]+))?(?:(?:#([1-9][0-9]*))?->([A-Za-z0-9_./-]+))?(?:@([0-9a-f]{40}))?$`)

var verdictSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// parseVerdictTarget accepts item, merge-only, and push-only cards.
func parseVerdictTarget(where string) (verdictTarget, error) {
	if parts := verdictWhere.FindStringSubmatch(where); parts != nil {
		target := verdictTarget{repo: parts[1], ref: parts[2], base: parts[4], sha: parts[5]}
		_, repo, _ := strings.Cut(target.repo, "/")
		workBranch := validVerdictRef(target.ref) && target.ref != "refs/heads/main" && target.ref != "refs/heads/develop"
		if repo != "." && repo != ".." {
			if target.base == "" && (workBranch || validVerdictRef(target.ref) && target.sha != "") {
				return target, nil
			}
			if parts[3] != "" {
				pr, err := strconv.ParseInt(parts[3], 10, 64)
				if err != nil {
					return verdictTarget{}, workError("verdict_target_invalid", "the approved pull request number is out of range")
				}
				target.pr = pr
			}
			if validVerdictRef("refs/heads/"+target.base) &&
				(target.pr != 0 && target.ref == "" && target.sha != "" ||
					workBranch && target.sha == "" && target.ref != "refs/heads/"+target.base) {
				return target, nil
			}
		}
	}
	return verdictTarget{}, workError("verdict_target_invalid", "the approved Where field must name OWNER/REPO#PR->BASE@SHA, OWNER/REPO:refs/heads/BRANCH@SHA, OWNER/REPO:refs/heads/WORK-BRANCH, or OWNER/REPO:refs/heads/WORK-BRANCH[#PR]->BASE")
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

func (target verdictTarget) item() bool { return target.base != "" && target.ref != "" }

func (target verdictTarget) futurePR() bool { return target.item() && target.pr == 0 }

const (
	verdictMergeEndpointArg = 6
	verdictMergeHeadArg     = 8
)

func (target verdictTarget) mergeEndpoint(pr string) string {
	return "repos/" + target.repo + "/pulls/" + pr + "/merge"
}

// mergeCommand returns the exact PR number and head supplied by a supported command.
// A future-PR card leaves the number to be verified against the live repository.
func (target verdictTarget) mergeCommand(argv []string) (int64, string) {
	if target.base == "" || len(argv) != 11 {
		return 0, ""
	}
	number, ok := strings.CutPrefix(argv[verdictMergeEndpointArg], "repos/"+target.repo+"/pulls/")
	if !ok {
		return 0, ""
	}
	number, ok = strings.CutSuffix(number, "/merge")
	pr, err := strconv.ParseInt(number, 10, 64)
	if !ok || err != nil || pr <= 0 || number != strconv.FormatInt(pr, 10) || target.pr != 0 && target.pr != pr {
		return 0, ""
	}
	head, ok := strings.CutPrefix(argv[verdictMergeHeadArg], "sha=")
	if !ok || !verdictSHA.MatchString(head) || head == missingRefSHA || target.sha != "" && target.sha != head {
		return 0, ""
	}
	for _, method := range []string{"merge", "squash", "rebase"} {
		if slices.Equal(argv, []string{"gh", "api", "--hostname", "github.com", "--method", "PUT",
			target.mergeEndpoint(number), "-f", "sha=" + head, "-f", "merge_method=" + method}) {
			return pr, head
		}
	}
	return 0, ""
}

// validateCommand binds the approved command's own arguments to Where. The merge
// endpoint checks sha at mutation time. Push uses either the exact destination
// lease or a plain push of the same named work branch.
func (target verdictTarget) validateCommand(argv []string) (source string, err error) {
	// WDR 004, Decision 8 reserves Koinon's promotion merges for the maintainer.
	if target.base != "" && strings.EqualFold(target.repo, "rwcii/koinon") && target.base == "main" {
		return "", workError("verdict_target_invalid", "the maintainer merges Koinon promotion pull requests to main")
	}
	if pr, _ := target.mergeCommand(argv); pr != 0 {
		return "", nil
	}
	if target.ref != "" && target.sha == "" {
		if slices.Equal(argv, []string{"git", "push", target.gitURL(), target.ref + ":" + target.ref}) {
			return target.ref, nil
		}
	} else if target.ref != "" {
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
	return "", workError("verdict_target_mismatch", "the command must match the approved repository and PR head, destination lease, or non-force work branch")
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
func (s *Store) beginVerdictRun(ctx context.Context, reference string, checkedVerdictID int64, argv []string, branchHead, actor string) (int64, error) {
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
	commandTarget := fmt.Sprintf("%s verdict %d command %d", reference, verdict.ID, index+1)
	target := commandTarget
	startedPattern := commandTarget + " source *"
	completedExact, completedPattern := commandTarget, commandTarget+" by *"
	if branchHead != "" {
		target += " source " + branchHead
		completedExact, completedPattern = target, target+" by *"
	} else if approved, err := parseVerdictTarget(verdict.Snapshot.Where); err == nil && approved.item() {
		_, head := approved.mergeCommand(argv)
		target += " head " + head
		startedPattern = commandTarget + " head *"
		completedExact, completedPattern = "", startedPattern
	}
	var previous string
	err = tx.QueryRowContext(ctx, `SELECT result FROM audit
		WHERE action='verdict-exec' AND (((target=? OR target GLOB ?) AND result='completed')
			OR ((target=? OR target GLOB ? OR target GLOB ?) AND result='started'))
		ORDER BY result='started' DESC,id DESC LIMIT 1`,
		completedExact, completedPattern, target, target+" by *", startedPattern).Scan(&previous)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return 0, tx.fail(err)
	case previous == "completed":
		return 0, workError("verdict_run_completed", "the approved command already completed")
	default:
		return 0, workError("verdict_run_in_progress", "the approved command is already running")
	}
	if actor == "" {
		actor = "cli"
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO audit(at,action,target,result) VALUES (?,'verdict-exec',?,'started')`, now, target+" by "+actor)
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

// verdictCaller attributes a verdict-exec audit record to the nearest verified live
// session hosting reporter, or "cli" when reporter is absent, unverified, or ambiguous.
// This is audit attribution only and does not affect verdict authorization.
func (s *Store) verdictCaller(ctx context.Context, reporter *ObservationReporter) string {
	if reporter == nil || reporter.PID <= 1 || reporter.Start <= 0 ||
		s.processStart == nil || s.processParent == nil || s.processCommand == nil {
		return "cli"
	}
	if start, err := s.processStart(reporter.PID); err != nil || start != reporter.Start {
		return "cli"
	}
	pid, err := parentOf(s.processParent, reporter.PID)
	if err != nil {
		return "cli"
	}
	now := s.now().UnixMilli()
	seen := map[int]bool{}
	var peer string
	var hostPID int
	var hostStart int64
	for steps := 0; pid > 1 && steps < maxAncestors && peer == ""; steps++ {
		if seen[pid] {
			return "cli"
		}
		seen[pid] = true
		rows, err := s.db.QueryContext(ctx, `SELECT n.name,s.host_start FROM sessions s
			JOIN names n ON n.family=s.family AND n.session_id=s.id AND n.kind='peer'
			WHERE s.host_pid=? AND s.retired_at=0 AND s.expires_at>? AND s.subagent=0 LIMIT 2`, pid, now)
		if err != nil {
			return "cli"
		}
		type hostMatch struct {
			name  string
			start int64
		}
		var matches []hostMatch
		for rows.Next() {
			var m hostMatch
			if err := rows.Scan(&m.name, &m.start); err != nil {
				rows.Close()
				return "cli"
			}
			matches = append(matches, m)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return "cli"
		}
		switch {
		case len(matches) > 1:
			return "cli"
		case len(matches) == 1:
			peer, hostPID, hostStart = matches[0].name, pid, matches[0].start
		default:
			executable, args, err := s.processCommand(pid)
			parent, parentErr := parentOf(s.processParent, pid)
			if err != nil || parentErr != nil || platform.AgentProcess(executable, args, pid, parent, s.processEnvironment, s.processStart) {
				return "cli"
			}
			pid = parent
		}
	}
	if peer == "" {
		return "cli"
	}
	if start, err := s.processStart(hostPID); err != nil || start != hostStart {
		return "cli"
	}
	if start, err := s.processStart(reporter.PID); err != nil || start != reporter.Start {
		return "cli"
	}
	return "agent " + peer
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

const verdictCredentialHelper = "GIT_CONFIG_VALUE_0=!gh auth git-credential"

func runVerdictCommand(ctx context.Context, directory string, env []string, argv ...string) ([]byte, error) {
	name := argv[0]
	switch name {
	case "gh":
		var err error
		if name, err = platform.GitHubExecutable(); err != nil {
			return nil, err
		}
	case "git":
		name = platform.GitExecutable()
		if argv[1] == "ls-remote" || argv[1] == "push" {
			if i := slices.Index(env, verdictCredentialHelper); i >= 0 {
				gh, err := platform.GitHubExecutable()
				if err != nil {
					return nil, err
				}
				env = slices.Clone(env)
				env[i] = "GIT_CONFIG_VALUE_0=!" + verdictCommandText([]string{gh}) + " auth git-credential"
			}
		}
	}
	cmd := exec.CommandContext(ctx, name, argv[1:]...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = directory, env, verdictWaitDelay
	return cmd.Output()
}

type verdictExecution struct {
	Reference string               `json:"reference"`
	Directory string               `json:"directory"`
	Command   []string             `json:"command"`
	Reporter  *ObservationReporter `json:"reporter,omitempty"`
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
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "GH_DEBUG", "GH_FORCE_TTY", "CLICOLOR_FORCE", "NO_COLOR":
			return true
		default:
			return false
		}
	})
	env = append(env, "GH_PROMPT_DISABLED=1", "NO_COLOR=1")
	directory := state
	var branchHead string
	if source == "" {
		pr, head := target.mergeCommand(req.Command)
		if target.futurePR() {
			if err := target.verifyFuturePR(ctx, run, directory, env, pr); err != nil {
				return 0, err
			}
			target.pr = pr
		}
		if err := target.verifyMerge(ctx, run, directory, env, head); err != nil {
			return 0, err
		}
	} else {
		// Git uses a fresh bare repository for network calls. The checkout contributes
		// objects only, so its hooks, remote configuration and URL rewrites cannot act.
		directory, err = os.MkdirTemp(state, verdictPushDirPrefix)
		if err != nil {
			return 0, err
		}
		defer os.RemoveAll(directory)
		var preparedHead string
		env, preparedHead, err = prepareVerdictPush(ctx, run, env, req.Directory, directory, source)
		if err != nil {
			return 0, err
		}
		if target.sha == "" {
			branchHead = preparedHead
		} else {
			live, err := run(ctx, directory, env, "git", "ls-remote", "--refs", target.gitURL(), target.ref)
			if err != nil {
				return 0, workError("verdict_target_unavailable", "could not read the approved GitHub ref")
			}
			if !target.matchesRemoteRef(live) {
				return 0, workError("verdict_target_stale", "the approved GitHub ref changed")
			}
		}
	}
	id, err := s.beginVerdictRun(ctx, req.Reference, verdict.ID, req.Command, branchHead, s.verdictCaller(ctx, req.Reporter))
	if err != nil {
		return 0, err
	}
	data, runErr := run(ctx, directory, env, req.Command...)
	result, reason := "completed", ""
	if source == "" {
		result, reason = verdictMergeResult(data, runErr)
	} else if runErr != nil {
		result, reason = "unknown", "command_unconfirmed"
	}
	// Finalize an already admitted run even if the command timed out or the client disconnected.
	auditCtx, cancel := context.WithTimeout(context.Background(), verdictAuditTimeout)
	defer cancel()
	if err := s.finishVerdictRun(auditCtx, id, result, reason); err != nil {
		return id, workError("verdict_result_unrecorded", "the command was attempted but its result could not be recorded; check the live target before retrying")
	}
	if result == "refused" {
		return id, workError("verdict_remote_refused", "GitHub refused the approved merge ("+reason+")")
	}
	if result == "unknown" {
		return id, workError("verdict_run_unconfirmed", "the approved command did not confirm success; check the live target before retrying")
	}
	return id, nil
}

// removeStaleVerdictPushDirs runs during startup with the daemon lock held.
func removeStaleVerdictPushDirs(root string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	var cleanupErrors []error
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), verdictPushDirPrefix) {
			if err := os.RemoveAll(filepath.Join(root, entry.Name())); err != nil {
				cleanupErrors = append(cleanupErrors, err)
			}
		}
	}
	return errors.Join(cleanupErrors...)
}

func (target verdictTarget) verifyFuturePR(ctx context.Context, run verdictCommandRunner, directory string, env []string, pr int64) error {
	owner, _, _ := strings.Cut(target.repo, "/")
	branch := strings.TrimPrefix(target.ref, "refs/heads/")
	// The API's head filter is owner-qualified. Check the repository as well,
	// since the same owner can have more than one repository with this branch.
	query := fmt.Sprintf(`.[] | select(.state == "open" and .head.ref == %q and .base.ref == %q)
		| select((.head.repo.full_name // "" | ascii_downcase) == %q) | .number`,
		branch, target.base, strings.ToLower(target.repo))
	live, err := run(ctx, directory, env, "gh", "api", "--hostname", "github.com", "--method", "GET", "--paginate",
		"repos/"+target.repo+"/pulls", "-f", "state=open", "-f", "head="+owner+":"+branch,
		"-f", "base="+target.base, "--jq", query)
	if err != nil {
		return workError("verdict_target_unavailable", "could not find the pull request for the approved work branch")
	}
	if strings.TrimSpace(string(live)) != strconv.FormatInt(pr, 10) {
		return workError("verdict_target_mismatch", "the command must name the only open pull request from the approved work branch to the approved base")
	}
	return nil
}

func (target verdictTarget) verifyMerge(ctx context.Context, run verdictCommandRunner, directory string, env []string, head string) error {
	query := `.state+" "+.head.sha+" "+.base.ref`
	if target.item() {
		query += `+" "+(.head.repo.full_name // "-")+" "+.head.ref`
	}
	live, err := run(ctx, directory, env, "gh", "api", "--hostname", "github.com", target.prAPI(), "--jq", query)
	if err != nil {
		return workError("verdict_target_unavailable", "could not read the approved pull request")
	}
	fields := strings.Fields(string(live))
	fieldCount := 3
	if target.item() {
		fieldCount = 5
	}
	if len(fields) != fieldCount || fields[0] != "open" || fields[1] != head {
		return workError("verdict_target_stale", "the approved pull request is closed or its head changed")
	}
	if fields[2] != target.base {
		return workError("verdict_target_mismatch", "the approved pull request base branch changed")
	}
	if !target.item() {
		return nil
	}
	if !strings.EqualFold(fields[3], target.repo) || target.ref != "refs/heads/"+fields[4] {
		return workError("verdict_target_mismatch", "the pull request source is not the approved repository and work branch")
	}
	liveRef, err := run(ctx, directory, env, "gh", "api", "--hostname", "github.com",
		"repos/"+target.repo+"/git/ref/"+strings.TrimPrefix(target.ref, "refs/"), "--jq", ".object.sha")
	if err != nil {
		return workError("verdict_target_unavailable", "could not read the approved GitHub work branch")
	}
	if strings.TrimSpace(string(liveRef)) != head {
		return workError("verdict_target_stale", "the approved GitHub work branch head changed")
	}
	return target.verifyReviewChecks(ctx, run, directory, env, head)
}

const verdictReviewQuery = `query($owner:String!, $repo:String!, $head:GitObjectID!, $pr:Int!, $endCursor:String) {
  repository(owner:$owner, name:$repo) {
    object(oid:$head) {
      ... on Commit {
        oid
        statusCheckRollup {
          contexts(first:100, after:$endCursor) {
            pageInfo { hasNextPage endCursor }
            nodes {
              ... on CheckRun { name status conclusion isRequired(pullRequestNumber:$pr) }
              ... on StatusContext { context state isRequired(pullRequestNumber:$pr) }
            }
          }
        }
      }
    }
  }
}`

// verifyReviewChecks uses the base's live rules and GitHub's exact-commit rollup
// so projects can choose required checks without changing the daemon.
func (target verdictTarget) verifyReviewChecks(ctx context.Context, run verdictCommandRunner, directory string, env []string, head string) error {
	github := func(args ...string) ([]byte, error) {
		return run(ctx, directory, env, append([]string{"gh", "api", "--hostname", "github.com"}, args...)...)
	}
	base := url.PathEscape(target.base)
	repo := "repos/" + target.repo
	required := make(map[string]bool)
	rules, err := github("--paginate", repo+"/rules/branches/"+base+"?per_page=100", "--jq",
		`[.[] | select(.type == "required_status_checks") | .parameters.required_status_checks[].context]`)
	if err != nil || !addVerdictReviewChecks(required, rules) {
		return workError("verdict_target_unavailable", "could not read the approved base branch's rulesets")
	}
	// The ordinary branch read exposes classic status checks without requiring
	// repository administration permissions.
	classic, err := github(repo+"/branches/"+base, "--jq",
		`[.protection.required_status_checks | select(.enforcement_level != "off") | (.contexts[]?, .checks[]?.context)]`)
	if err != nil || !addVerdictReviewChecks(required, classic) {
		return workError("verdict_target_unavailable", "could not read the approved base branch's classic protection checks")
	}
	if len(required) == 0 {
		return workError("verdict_review_required", "the base branch requires no review checks, so the item card cannot show that this head passed review; use a merge card bound to the head")
	}
	owner, name, _ := strings.Cut(target.repo, "/")
	checks, err := github("--paginate", "graphql", "-f", "owner="+owner, "-f", "repo="+name,
		"-f", "head="+head, "-F", "pr="+strconv.FormatInt(target.pr, 10), "-f", "query="+verdictReviewQuery,
		"--jq", `.data.repository.object | {head: .oid, checks: (.statusCheckRollup.contexts.nodes // [])}`)
	if err != nil {
		return workError("verdict_target_unavailable", "could not read review statuses for the pull request head")
	}
	pages := json.NewDecoder(bytes.NewReader(checks))
	for {
		var page struct {
			Head   string
			Checks []struct {
				Name, Status, Conclusion string
				Context, State           string
				IsRequired               bool
			}
		}
		if err := pages.Decode(&page); errors.Is(err, io.EOF) {
			break
		} else if err != nil || page.Head != head {
			return workError("verdict_target_unavailable", "the review status response did not identify the exact pull request head")
		}
		for _, check := range page.Checks {
			if !check.IsRequired {
				continue
			}
			name, passed := check.Context, check.State == "SUCCESS"
			if name == "" {
				name = check.Name
				passed = check.Status == "COMPLETED" &&
					(check.Conclusion == "SUCCESS" || check.Conclusion == "SKIPPED" || check.Conclusion == "NEUTRAL")
			}
			if _, needed := required[name]; needed {
				if !passed {
					return workError("verdict_review_required", "the pull request head has a required review check that has not passed")
				}
				required[name] = true
			}
		}
	}
	for _, passed := range required {
		if !passed {
			return workError("verdict_review_required", "the pull request head is missing required review results")
		}
	}
	return nil
}

// gh api --paginate outputs each page as a separate JSON value.
func addVerdictReviewChecks(required map[string]bool, data []byte) bool {
	if len(bytes.TrimSpace(data)) == 0 {
		return false
	}
	pages := json.NewDecoder(bytes.NewReader(data))
	for {
		var names []string
		if err := pages.Decode(&names); errors.Is(err, io.EOF) {
			return true
		} else if err != nil || names == nil {
			return false
		}
		for _, name := range names {
			if name == "" {
				return false
			}
			if name != "board-verdict" {
				required[name] = false
			}
		}
	}
}

func (target verdictTarget) matchesRemoteRef(data []byte) bool {
	for line := range strings.SplitSeq(string(data), "\n") {
		sha, ref, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "\t")
		if ok && ref == target.ref {
			return sha == target.sha && target.sha != missingRefSHA
		}
	}
	return target.sha == missingRefSHA
}

// Keep a fixed reason or status code. GitHub stderr may contain private data.
var githubRefusal = regexp.MustCompile(`(?m)^gh: [^\r\n]* \(HTTP (401|403|404|405|409|422)\)\r?$`)

func verdictMergeResult(data []byte, err error) (result, reason string) {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if match := githubRefusal.FindSubmatch(exit.Stderr); match != nil {
			return "refused", "github_http_" + string(match[1])
		}
	}
	if err == nil {
		var response struct{ Merged *bool }
		if json.Unmarshal(data, &response) == nil && response.Merged != nil {
			if *response.Merged {
				return "completed", ""
			}
			return "refused", "github_merge_refused"
		}
	}
	return "unknown", "command_unconfirmed"
}

func prepareVerdictPush(ctx context.Context, run verdictCommandRunner, env []string, checkout, directory, source string) ([]string, string, error) {
	if !filepath.IsAbs(checkout) {
		return nil, "", workError("verdict_checkout_required", "run the push from the checkout containing the approved source")
	}
	// Git 2.32 added GIT_CONFIG_GLOBAL, which isolates the push from user configuration.
	data, err := run(ctx, directory, env, "git", "--version")
	if err != nil || !supportsVerdictPushGit(string(data)) {
		return nil, "", workError("verdict_checkout_required", "Git 2.32 or later is required for verdict exec pushes")
	}
	data, err = run(ctx, checkout, env, "git", "rev-parse", "--path-format=absolute", "--git-path", "objects")
	objects := strings.TrimSuffix(string(data), "\n")
	if err != nil || !filepath.IsAbs(objects) || strings.ContainsAny(objects, "\r\n") {
		return nil, "", workError("verdict_checkout_required", "could not open the checkout's Git objects")
	}
	env = append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=credential.helper", verdictCredentialHelper,
		"GIT_CONFIG_KEY_1=http.followRedirects", "GIT_CONFIG_VALUE_1=false")
	var branch string
	if strings.HasPrefix(source, "refs/heads/") {
		branch = source
		data, err := run(ctx, checkout, env, "git", "rev-parse", "--verify", branch)
		source = strings.TrimSpace(string(data))
		if err != nil || !verdictSHA.MatchString(source) || source == missingRefSHA {
			return nil, "", workError("verdict_source_unavailable", "the approved source branch is unavailable in this checkout")
		}
	}
	if _, err := run(ctx, directory, env, "git", "init", "--bare", "--template="); err != nil {
		return nil, "", workError("verdict_checkout_required", "could not prepare an isolated Git directory")
	}
	if err := os.WriteFile(filepath.Join(directory, "objects", "info", "alternates"), []byte(objects+"\n"), 0600); err != nil {
		return nil, "", err
	}
	data, err = run(ctx, directory, env, "git", "cat-file", "-t", source)
	if err != nil || strings.TrimSpace(string(data)) != "commit" {
		return nil, "", workError("verdict_source_unavailable", "the approved source is not a commit in this checkout")
	}
	// The isolated ref pins the resolved commit while the exact approved command runs.
	if branch != "" {
		if _, err := run(ctx, directory, env, "git", "update-ref", branch, source); err != nil {
			return nil, "", workError("verdict_source_unavailable", "could not pin the source branch in the isolated repository")
		}
	}
	return env, source, nil
}

func supportsVerdictPushGit(output string) bool {
	version, ok := strings.CutPrefix(output, "git version ")
	fields := strings.Fields(version)
	if !ok || len(fields) == 0 {
		return false
	}
	parts := strings.SplitN(fields[0], ".", 3)
	if len(parts) < 2 {
		return false
	}
	major, majorErr := strconv.ParseUint(parts[0], 10, 32)
	minor, minorErr := strconv.ParseUint(parts[1], 10, 32)
	return majorErr == nil && minorErr == nil && (major > 2 || major == 2 && minor >= 32)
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
	if target, err := parseVerdictTarget(verdict.Snapshot.Where); err == nil && target.item() {
		if pr, _ := target.mergeCommand(argv); pr != 0 {
			template := slices.Clone(argv)
			template[verdictMergeHeadArg] = "sha=REVIEWED_HEAD"
			if target.futurePR() {
				template[verdictMergeEndpointArg] = target.mergeEndpoint("ITEM_PR")
			}
			command = verdictCommandText(template)
		}
	}
	if printableCommand(command) {
		for index, approved := range verdict.Snapshot.Commands {
			if command == approved {
				return index, nil
			}
		}
	}
	return 0, workError("verdict_command_mismatch", "the command does not match the approved card")
}
