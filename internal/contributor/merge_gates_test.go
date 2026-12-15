package contributor

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/library"
)

// The merge gates of WDR 004, Decision 8 (#795): scripts/board-verdict.sh,
// scripts/preflight-run.sh and scripts/preflight-publish.sh run against fake gh, koinon and
// agent workers.

// fakeForge answers the scripts' gh calls. "gh pr view" prints $FAKE/head. A status POST is
// appended to $FAKE/statuses.jsonl with the next ID and printed, and the combined status lists
// them newest first. The issue
// comments are in $FAKE/comments.json; a comment POST appends to it. Every call is logged in
// $FAKE/calls. A file $FAKE/fail-status makes a status POST fail. A number N in
// $FAKE/status-lag makes the next N status reads miss the newest status, as GitHub can, and
// in $FAKE/status-read-fail makes the next N status reads fail. A file $FAKE/status-no-id makes
// a status POST print no status.
const fakeForge = `#!/bin/sh
set -eu
echo "$*" >> "$FAKE/calls"
if [ "$1" = repo ]; then
	echo rwcii/koinon
	exit 0
fi
if [ "$1" = pr ]; then
	case "$*" in
	*--jq*) cat "$FAKE/head" ;;
	*) jq -cn --arg h "$(cat "$FAKE/head")" --arg b "$(cat "$FAKE/base" 2>/dev/null || echo develop)" '{headRefOid: $h, baseRefName: $b}' ;;
	esac
	exit 0
fi
shift
method=GET
filter=.
endpoint=
fields=
while [ $# -gt 0 ]; do
	case $1 in
	--paginate) ;;
	--hostname) shift ;;
	--jq) filter=$2; shift ;;
	-X | --method) method=$2; shift ;;
	-f | -F) fields="$fields
$2"; shift ;;
	*) endpoint=$1 ;;
	esac
	shift
done
field() { printf '%s\n' "$fields" | sed -n "s/^$1=//p"; }
case "$method $endpoint" in
"POST "*/statuses/*)
	[ ! -e "$FAKE/fail-status" ] || { echo "HTTP 502: synthetic failure" >&2; exit 1; }
	[ ! -e "$FAKE/status-no-id" ] || exit 0
	id=$(($(wc -l < "$FAKE/statuses.jsonl") + 1))
	jq -cn --arg s "$(field state)" --arg c "$(field context)" --arg u "$(field target_url)" --arg sha "${endpoint##*/}" --argjson id "$id" \
		'{state: $s, context: $c, target_url: $u, sha: $sha, id: $id}' | tee -a "$FAKE/statuses.jsonl" | jq -r "$filter"
	;;
"GET user")
	echo '{"login": "synthetic-author"}' | jq -r "$filter"
	;;
"GET "*/pulls)
	cat "$FAKE/item-prs.json"
	;;
"GET "*/pulls/42)
	jq -r "$filter" "$FAKE/item-pr.json"
	;;
"GET "*/git/ref/heads/*)
	jq -r "$filter" "$FAKE/item-ref.json"
	;;
"GET "*/status?per_page=100)
	cat "$FAKE/item-status.json"
	;;
"GET "*/commits/*/status)
	fails=$(cat "$FAKE/status-read-fail" 2>/dev/null || echo 0)
	if [ "$fails" -gt 0 ]; then
		echo $((fails - 1)) > "$FAKE/status-read-fail"
		echo "HTTP 502: synthetic read failure" >&2
		exit 1
	fi
	lag=$(cat "$FAKE/status-lag" 2>/dev/null || echo 0)
	if [ "$lag" -gt 0 ]; then
		echo $((lag - 1)) > "$FAKE/status-lag"
		jq -s '{statuses: (reverse | .[1:])}' "$FAKE/statuses.jsonl" | jq -r "$filter"
		exit 0
	fi
	jq -s '{statuses: reverse}' "$FAKE/statuses.jsonl" | jq -r "$filter"
	;;
"GET "*/issues/*/comments)
	jq -r "$filter" "$FAKE/comments.json"
	;;
"POST "*/issues/*/comments)
	body=$(field body)
	body=${body#@}
	url="https://example.invalid/comment/$(jq length "$FAKE/comments.json")"
	jq --rawfile b "$body" --arg u "$url" '. + [{body: $b, html_url: $u, user: {login: "synthetic-author"}}]' "$FAKE/comments.json" > "$FAKE/comments.new"
	mv "$FAKE/comments.new" "$FAKE/comments.json"
	printf '{"html_url": "%s"}' "$url" | jq -r "$filter"
	;;
*)
	echo "unexpected gh call: $method $endpoint" >&2
	exit 2
	;;
esac
`

// fakeKoinon prints $FAKE/card.json as the answer of koinon decision get.
const fakeKoinon = `#!/bin/sh
echo "$*" >> "$FAKE/koinon-calls"
if [ "$1" = preflight ]; then
	[ -f "$FAKE/brief-$3" ] || { echo '{"code":"not_found","ok":false}'; exit 1; }
	cat "$FAKE/brief-$3"
	exit 0
fi
if [ "$1" = fix-loop ]; then
	if [ "$2" = status ]; then
		[ ! -f "$FAKE/fix-loop-fail" ] || { echo "daemon unavailable" >&2; exit 1; }
		if [ -f "$FAKE/fix-loop-status.json" ]; then
			cat "$FAKE/fix-loop-status.json"
		else
			echo '{"ok":true,"fix_loop":{"item":null}}'
		fi
		exit 0
	fi
	if [ "$2" = record ]; then
		[ ! -f "$FAKE/fix-loop-fail" ] || { echo "daemon unavailable" >&2; exit 1; }
		echo '{"ok":true,"fix_loop":{"state":"ok","streak":0}}'
		exit 0
	fi
fi
cat "$FAKE/card.json"
`

// fakeWorker is a claude worker. It logs its directory and whether a forge or Koinon
// variable reached it, and answers with the verdict in $FAKE/verdict-LENS: APPROVE, REJECT,
// NONE (no verdict line) or EXIT (a failed worker). A fixture can supply its raw JSON
// answer and exit status independently.
const fakeWorker = `#!/bin/sh
prompt=$(cat)
lens=$(printf '%s\n' "$prompt" | sed -n 's/^You are the \([a-z-]*\) lens.*/\1/p')
{
	echo "lens=$lens pwd=$(pwd) family=$(basename "$0") diff=$(test -s .preflight/change.diff && echo yes || echo no)"
	echo "GH_TOKEN=${GH_TOKEN:-unset} GITHUB_TOKEN=${GITHUB_TOKEN:-unset} KOINON_LAUNCH_ID=${KOINON_LAUNCH_ID:-unset} GH_CONFIG_DIR=${GH_CONFIG_DIR:-unset}"
	echo "memory-off=${CLAUDE_CODE_DISABLE_AUTO_MEMORY:-unset} instructions-off=${CLAUDE_CODE_DISABLE_CLAUDE_MDS:-unset} args=$*"
} >> "$FAKE/workers"
if [ -f "$FAKE/block-$lens" ]; then
	while [ -f "$FAKE/block-$lens" ]; do sleep 0.05; done
fi
if [ -f "$FAKE/answer-$lens.json" ]; then
	cat "$FAKE/answer-$lens.json"
	exit "$(cat "$FAKE/exit-$lens" 2>/dev/null || echo 1)"
fi
verdict=$(cat "$FAKE/verdict-$lens" 2>/dev/null || echo APPROVE)
[ "$verdict" != EXIT ] || exit 3
[ "$verdict" != HANG ] || exec sleep 3
[ "$verdict" != HANG_IGNORE_TERM ] || { trap '' TERM; exec sleep 10; }
[ "$verdict" != KILL ] || kill -KILL $$
report="Synthetic $lens report."
case $lens in
  code) report="$report
PAIR-FINDING: Medium $(git rev-parse HEAD) synthetic-finding" ;;
  *) report="$report
PAIR-FINDINGS: none" ;;
esac
[ "$verdict" = NONE ] || report="$report

VERDICT: $verdict"
models=$(cat "$FAKE/models-$lens" 2>/dev/null || printf '%s' '{"example-review-model": {}}')
jq -n --arg r "$report" --argjson models "$models" '{result: $r, session_id: "synthetic", usage: {input_tokens: 10, output_tokens: 2},
  modelUsage: $models, total_cost_usd: 0.01}'
`

type gateEnv struct {
	fake, bin string
}

func setMalformedHostGitConfig(t *testing.T) {
	t.Helper()
	config := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(config, []byte("[invalid\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "0")
	t.Setenv("GIT_CONFIG_SYSTEM", config)
	t.Setenv("GIT_CONFIG_GLOBAL", config)
}

func newGateEnv(t *testing.T) gateEnv {
	t.Helper()
	for _, tool := range []string{"jq", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	dir := t.TempDir()
	e := gateEnv{fake: filepath.Join(dir, "fake"), bin: filepath.Join(dir, "bin")}
	for _, d := range []string{e.fake, e.bin} {
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{"gh": fakeForge, "koinon": fakeKoinon, "claude": fakeWorker} {
		if err := os.WriteFile(filepath.Join(e.bin, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	e.write(t, "statuses.jsonl", "")
	e.write(t, "comments.json", "[]")
	return e
}

func (e gateEnv) write(t *testing.T, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.fake, name), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func (e gateEnv) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(e.fake, name))
	return string(b)
}

// run runs a repository script in dir with the fakes first on PATH, the person's Git
// configuration ignored and a forge token that no worker may see.
func (e gateEnv) run(t *testing.T, dir, script string, env []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(filepath.Join(root(t), "scripts", script), args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+e.bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FAKE="+e.fake,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GH_TOKEN=synthetic-forge-token",
		"GITHUB_TOKEN=synthetic-forge-token", "KOINON_LAUNCH_ID=synthetic-launch", "TMPDIR="+t.TempDir(),
		"STATUS_READBACK_DELAY=0")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

const gateHead = "0123456789abcdef0123456789abcdef01234567"

func card(verdict string, revision, approved int, text string) string {
	result := map[string]any{"reference": "MERGE-42", "revision": revision}
	if verdict != "" {
		result["verdict"] = map[string]any{"verdict": verdict, "revision": approved,
			"snapshot": map[string]any{"title": "Merge PR", "where": text, "context": "", "recommendation": ""}}
	}
	b, _ := json.Marshal(map[string]any{"ok": true, "result": result})
	return string(b)
}

func TestBoardVerdictScript(t *testing.T) {
	names := "rwcii/koinon#42->develop@" + gateHead
	for _, c := range []struct {
		name, card, prHead, want string
		args                     []string
		posted                   bool
	}{
		{"approval of the exact head", card("approved", 3, 3, names), gateHead, "board-verdict: success on " + gateHead, nil, true},
		{"the pull request moved", card("approved", 3, 3, names), strings.Repeat("f", 40), "a new head needs a new card", nil, false},
		{"the pull request base moved", card("approved", 3, 3, names), gateHead, "is not the target rwcii/koinon#42->main@" + gateHead, nil, false},
		{"maintainer promotion", card("approved", 3, 3, "rwcii/koinon#42->main@"+gateHead), gateHead, "the maintainer merges Koinon promotion pull requests", nil, false},
		{"old merge form", card("approved", 3, 3, "rwcii/koinon#42@"+gateHead), gateHead, "is not the target " + names, nil, false},
		{"declined", card("declined", 3, 3, names), gateHead, "has no approval (verdict: declined)", nil, false},
		{"no verdict", card("", 3, 0, names), gateHead, "has no approval (verdict: none)", nil, false},
		{"approval of an earlier revision", card("approved", 4, 3, names), gateHead, "approval is for revision 3", nil, false},
		{"the target only in other card text", strings.Replace(card("approved", 3, 3, "koinon"), `"where":"koinon"`, `"where":"koinon","commands":["scripts/board-verdict.sh --as FAMILY:ID 42 `+gateHead+` MERGE-42"],"context":"PR #42 at `+gateHead+`"`, 1), gateHead, "is not the target rwcii/koinon#42->develop@" + gateHead, nil, false},
		{"a target without the head", card("approved", 3, 3, "rwcii/koinon#42->develop@"+strings.Repeat("e", 40)), gateHead, "is not the target", nil, false},
		{"a target of another pull request", card("approved", 3, 3, "rwcii/koinon#421->develop@"+gateHead), gateHead, "is not the target", nil, false},
		{"the target with more text", card("approved", 3, 3, "rwcii/koinon#42->develop@"+gateHead+" and rwcii/koinon#43->develop@"+gateHead), gateHead, "is not the target", nil, false},
		{"a target in another repository", card("approved", 3, 3, "other/koinon#42->develop@"+gateHead), gateHead, "is not the target", nil, false},
		{"short head", card("approved", 3, 3, names), gateHead, "full 40-character commit hash", []string{"--as", "claude:synthetic", "42", "0123456", "MERGE-42"}, false},
		{"no caller", card("approved", 3, 3, names), gateHead, "--as FAMILY:ID is required", []string{"42", gateHead, "MERGE-42"}, false},
		{"--as without a value", card("approved", 3, 3, names), gateHead, "--as needs FAMILY:ID", []string{"--as"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newGateEnv(t)
			e.write(t, "card.json", c.card)
			e.write(t, "head", c.prHead+"\n")
			if c.name == "the pull request base moved" || c.name == "maintainer promotion" {
				e.write(t, "base", "main\n")
			}
			args := c.args
			if args == nil {
				args = []string{"--as", "claude:synthetic", "42", gateHead, "MERGE-42"}
			}
			out, err := e.run(t, t.TempDir(), "board-verdict.sh", nil, args...)
			if !strings.Contains(out, c.want) || (err == nil) != c.posted {
				t.Fatalf("err %v, output:\n%s", err, out)
			}
			statuses := e.read("statuses.jsonl")
			if c.posted != strings.Contains(statuses, `"context":"board-verdict"`) {
				t.Fatalf("statuses: %q", statuses)
			}
			if c.posted && !strings.Contains(statuses, `"sha":"`+gateHead+`"`) {
				t.Fatalf("status not on the head: %q", statuses)
			}
		})
	}
	// A status that GitHub shows late is read again, also when an older board-verdict success
	// is visible: 4 late reads pass, 5 fail (#801).
	for _, lag := range []int{4, 5} {
		e := newGateEnv(t)
		e.write(t, "card.json", card("approved", 3, 3, names))
		e.write(t, "head", gateHead+"\n")
		e.write(t, "statuses.jsonl", `{"state":"success","context":"board-verdict","target_url":"","sha":"`+gateHead+`","id":1}`+"\n")
		e.write(t, "status-lag", strconv.Itoa(lag))
		out, err := e.run(t, t.TempDir(), "board-verdict.sh", nil, "--as", "claude:synthetic", "42", gateHead, "MERGE-42")
		reads := strings.Count(e.read("calls"), "/status --jq")
		if lag == 4 && (err != nil || reads != 5 || !strings.Contains(out, "board-verdict: success")) ||
			lag == 5 && (err == nil || reads != 5 || !strings.Contains(out, "'1 success', not status 2 with success after 5 reads")) {
			t.Fatalf("lag %d: %v, %d reads, output:\n%s", lag, err, reads, out)
		}
	}
	// Two failed reads, then the status: success after 3 reads. A post with no status ID fails.
	for _, mode := range []string{"status-read-fail", "status-no-id"} {
		e := newGateEnv(t)
		e.write(t, "card.json", card("approved", 3, 3, names))
		e.write(t, "head", gateHead+"\n")
		e.write(t, mode, "2")
		out, err := e.run(t, t.TempDir(), "board-verdict.sh", nil, "--as", "claude:synthetic", "42", gateHead, "MERGE-42")
		reads := strings.Count(e.read("calls"), "/status --jq")
		if mode == "status-read-fail" && (err != nil || reads != 3 || !strings.Contains(out, "board-verdict: success")) ||
			mode == "status-no-id" && (err == nil || reads != 0 || !strings.Contains(out, "returned no status ID")) {
			t.Fatalf("%s: %v, %d reads, output:\n%s", mode, err, reads, out)
		}
	}
	// A failed status post is reported, not taken as success.
	e := newGateEnv(t)
	e.write(t, "card.json", card("approved", 3, 3, names))
	e.write(t, "head", gateHead+"\n")
	e.write(t, "fail-status", "")
	if out, err := e.run(t, t.TempDir(), "board-verdict.sh", nil, "--as", "claude:synthetic", "42", gateHead, "MERGE-42"); err == nil ||
		!strings.Contains(out, "the status post failed") {
		t.Fatalf("failed post: %v %s", err, out)
	}
}

func TestBoardVerdictItemScript(t *testing.T) {
	const where = "rwcii/koinon:refs/heads/fix/example#42->develop"
	for _, tc := range []struct {
		name, source, repo, remote, state, current, matches, want string
		revision, verdict                                         int
		future                                                    bool
	}{
		{name: "reviewed item"},
		{name: "future item reviewed", future: true, matches: "42"},
		{name: "future item fork excluded", future: true, matches: "42 fork"},
		{name: "future item fork only", future: true, matches: "fork", want: "must be the only open pull request"},
		{name: "future item ambiguous", future: true, matches: "42 43", want: "must be the only open pull request"},
		{name: "future item wrong PR number", future: true, matches: "43", want: "must be the only open pull request"},
		{name: "moved PR", current: strings.Repeat("f", 40), want: "is at"},
		{name: "moved source branch", remote: strings.Repeat("f", 40), want: "work branch is no longer at"},
		{name: "fork", repo: "somebody/koinon", want: "not open at the approved source"},
		{name: "wrong branch", source: "fix/other", want: "not open at the approved source"},
		{name: "failed review", state: "failure", want: "must pass"},
		{name: "missing review", state: "absent", want: "must pass"},
		{name: "edited revision", revision: 4, verdict: 3, want: "approval is for revision 3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newGateEnv(t)
			defaultTo := func(value, fallback string) string {
				if value == "" {
					return fallback
				}
				return value
			}
			revision, verdict := tc.revision, tc.verdict
			if revision == 0 {
				revision, verdict = 3, 3
			}
			where := where
			if tc.future {
				where = strings.Replace(where, "#42", "", 1)
				var pages []string
				for _, match := range strings.Fields(tc.matches) {
					number, repo := match, "rwcii/koinon"
					if match == "fork" {
						number, repo = "44", "fork/koinon"
					}
					pages = append(pages, fmt.Sprintf(`[{"number":%s,"state":"open","head":{"ref":"fix/example","repo":{"full_name":"%s"}},"base":{"ref":"develop"}}]`, number, repo))
				}
				e.write(t, "item-prs.json", strings.Join(pages, "\n"))
			}
			e.write(t, "card.json", strings.Replace(card("approved", revision, verdict, where), `"reference":`, `"state":"in_progress","reference":`, 1))
			current := defaultTo(tc.current, gateHead)
			e.write(t, "head", current)
			e.write(t, "item-pr.json", fmt.Sprintf(`{"state":"open","head":{"sha":"%s","ref":"%s","repo":{"full_name":"%s"}},"base":{"ref":"develop"}}`,
				current, defaultTo(tc.source, "fix/example"), defaultTo(tc.repo, "rwcii/koinon")))
			e.write(t, "item-ref.json", fmt.Sprintf(`{"object":{"sha":"%s"}}`, defaultTo(tc.remote, gateHead)))
			states := `{"context":"preflight","state":"success"},{"context":"refusal-review","state":"success"}`
			if tc.state != "absent" {
				states += fmt.Sprintf(`,{"context":"peer-review","state":"%s"}`, defaultTo(tc.state, "success"))
			}
			e.write(t, "item-status.json", `{"statuses":[`+states+`]}`)
			out, err := e.run(t, t.TempDir(), "board-verdict.sh", nil, "--as", "codex:synthetic", "42", gateHead, "MERGE-42")
			posted := strings.Contains(e.read("statuses.jsonl"), `"context":"board-verdict"`)
			if tc.want == "" {
				if err != nil || !posted {
					t.Fatalf("err %v, posted %v, output %s", err, posted, out)
				}
			} else if err == nil || posted || !strings.Contains(out, tc.want) {
				t.Fatalf("err %v, posted %v, output %s, want %q", err, posted, out, tc.want)
			}
		})
	}
}

// writeResult writes a run folder as scripts/preflight-run.sh does.
func writeResult(t *testing.T, reports, head, mergeBase, run string, approved bool, usage bool) string {
	t.Helper()
	dir := filepath.Join(reports, head, run)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	verdict := "approve"
	if !approved {
		verdict = "reject"
	}
	result := map[string]any{"head": head, "base": "origin/develop", "merge_base": mergeBase, "run": run,
		"family": "claude", "policy": "the base", "approved": approved,
		"lenses": []map[string]any{
			{"lens": "security", "verdict": "approve", "reason": "", "model": "example-review-model", "findings": []string{}},
			{"lens": "code", "verdict": verdict, "reason": "", "findings": []string{"Medium " + head + " synthetic-finding"}},
		}}
	b, _ := json.Marshal(result)
	files := map[string]string{"result.json": string(b), "security.md": "No findings.\nVERDICT: APPROVE\n", "code.md": "A finding.\nVERDICT: " + strings.ToUpper(verdict) + "\n"}
	if usage {
		files["security.usage.json"] = `{"usage": {"input_tokens": 10, "output_tokens": 2}}`
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// publishRepository is a repository whose origin/develop is the base of its head, as the
// pull request's base branch; it returns the repository, the head and their merge base.
func publishRepository(t *testing.T, e gateEnv) (string, string, string) {
	t.Helper()
	return publishRepositoryWithReuse(t, e, "")
}

func publishReuseRepository(t *testing.T, e gateEnv) (string, string, string) {
	t.Helper()
	return publishRepositoryWithReuse(t, e, "on")
}

func publishRepositoryWithReuse(t *testing.T, e gateEnv, reviewReuse string) (string, string, string) {
	t.Helper()
	repo := gateRepositoryWithReuse(t, e, true, reviewReuse)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	git("update-ref", "refs/remotes/origin/develop", "base")
	head := git("rev-parse", "HEAD")
	e.write(t, "head", head+"\n")
	return repo, head, git("rev-parse", "base")
}

func TestPreflightPublishScript(t *testing.T) {
	catalog, err := library.Embedded("v9.9.9")
	if err != nil {
		t.Fatal(err)
	}
	const itemID = "setup.preflight-report-check"
	targets, err := catalog.Targets("codex", "project", itemID)
	if err != nil || len(targets) != 1 {
		t.Fatalf("catalog targets for %s: %v, %v", itemID, targets, err)
	}
	target := targets[0]
	if target.Path != "scripts/koinon-preflight-report-check.sh" {
		t.Fatalf("unexpected catalog target for %s: %q", itemID, target.Path)
	}
	checker := filepath.Join(t.TempDir(), filepath.Base(target.Path))
	if err := os.WriteFile(checker, target.Expected, 0600); err != nil {
		t.Fatal(err)
	}
	credentialPatterns := func(path string) string {
		t.Helper()
		out, err := exec.Command("sh", path, "--pattern", "secrets").CombinedOutput()
		if err != nil || len(out) == 0 {
			t.Fatalf("read checker patterns: %v %s", err, out)
		}
		return string(out)
	}
	if credentialPatterns(checker) != credentialPatterns(filepath.Join(root(t), "scripts", "preflight-report-check.sh")) {
		t.Fatal("installed report checker and publisher use different credential patterns")
	}
	checkReport := func(t *testing.T, report, home string) (string, error) {
		t.Helper()
		cmd := exec.Command("sh", checker, report)
		cmd.Env = append(os.Environ(), "HOME="+home)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	statusOf := func(e gateEnv) string {
		var last string
		for _, line := range strings.Split(strings.TrimSpace(e.read("statuses.jsonl")), "\n") {
			if strings.Contains(line, `"context":"preflight"`) {
				last = line
			}
		}
		return last
	}
	publish := func(t *testing.T, e gateEnv, repo, reports string) (string, error) {
		return e.run(t, repo, "preflight-publish.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "42")
	}
	t.Run("posts once for the exact head", func(t *testing.T) {
		setMalformedHostGitConfig(t)
		e := newGateEnv(t)
		repo, head, base := publishRepository(t, e)
		reports := t.TempDir()
		writeResult(t, reports, head, base, "20261123T000000Z-0000000001", true, true)
		out, err := publish(t, e, repo, reports)
		if err != nil || !strings.Contains(out, "success on "+head) {
			t.Fatalf("%v %s", err, out)
		}
		comments := e.read("comments.json")
		for _, want := range []string{"koinon-preflight head=" + head, "**APPROVED**", "| security | approve | 10 | 2 |", "| code | approve | unknown | unknown |", "security report"} {
			if !strings.Contains(comments, want) {
				t.Errorf("comment lacks %q:\n%s", want, comments)
			}
		}
		if s := statusOf(e); !strings.Contains(s, `"state":"success"`) || !strings.Contains(s, "example.invalid/comment/0") || !strings.Contains(s, head) {
			t.Fatalf("status %q", s)
		}
		var posted []map[string]any
		if err := json.Unmarshal([]byte(comments), &posted); err != nil {
			t.Fatal(err)
		}
		body, _ := posted[len(posted)-1]["body"].(string)
		for _, want := range []string{"```koinon-review\nreviewer: preflight-security\nfamily: claude\nmodel: example-review-model",
			"kind: lens:code\nhead: " + head + "\nverdict: pass\nfinding: Medium " + head + " synthetic-finding\n```"} {
			if !strings.Contains(body, want) {
				t.Errorf("comment trailer lacks %q:\n%s", want, body)
			}
		}
		out, err = publish(t, e, repo, reports)
		if err != nil || !strings.Contains(out, "already posted") || strings.Count(e.read("calls"), "POST") != 2 {
			t.Fatalf("second run posted again: %v %s\n%s", err, out, e.read("calls"))
		}
	})
	t.Run("a rejected result posts failure", func(t *testing.T) {
		e := newGateEnv(t)
		repo, head, base := publishRepository(t, e)
		reports := t.TempDir()
		writeResult(t, reports, head, base, "20261123T000000Z-0000000001", false, false)
		if out, err := publish(t, e, repo, reports); err != nil || !strings.Contains(statusOf(e), `"state":"failure"`) ||
			!strings.Contains(e.read("comments.json"), "NOT APPROVED") {
			t.Fatalf("%v %s", err, out)
		}
	})
	t.Run("no result for the pull request's head", func(t *testing.T) {
		e := newGateEnv(t)
		repo, head, base := publishRepository(t, e)
		reports := t.TempDir()
		writeResult(t, reports, strings.Repeat("e", 40), base, "20261123T000000Z-0000000001", true, true)
		out, err := publish(t, e, repo, reports)
		if err == nil || !strings.Contains(out, "no preflight result for head "+head) || strings.Contains(e.read("calls"), "POST") {
			t.Fatalf("%v %s", err, out)
		}
	})
	t.Run("a result run against another base", func(t *testing.T) {
		e := newGateEnv(t)
		repo, head, _ := publishRepository(t, e)
		reports := t.TempDir()
		// As scripts/preflight-run.sh --base HEAD~0 would give, with the head's own policy.
		writeResult(t, reports, head, head, "20261123T000000Z-0000000001", true, true)
		out, err := publish(t, e, repo, reports)
		if err == nil || !strings.Contains(out, "not the pull request's base develop") || strings.Contains(e.read("calls"), "POST") {
			t.Fatalf("%v %s", err, out)
		}
	})
	t.Run("a report with a secret or a private path", func(t *testing.T) {
		const home = "/synthetic/custom-home"
		for _, text := range []string{"token ghp_" + strings.Repeat("A", 36), "see /home/someone/.ssh/id_ed25519", "-----BEGIN OPENSSH PRIVATE KEY-----",
			"key sk-proj-" + strings.Repeat("a", 30), "token eyJhbGciOiJIUzI1.eyJzdWIiOiIxMjM0", "the account is someone@example.com",
			"see /var/home/someone/notes", "see " + home + "/notes"} {
			e := newGateEnv(t)
			repo, head, base := publishRepository(t, e)
			reports := t.TempDir()
			dir := writeResult(t, reports, head, base, "20261123T000000Z-0000000001", true, true)
			report := filepath.Join(dir, "code.md")
			if err := os.WriteFile(report, []byte(text+"\nVERDICT: APPROVE\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if out, err := checkReport(t, report, home); err == nil || !strings.Contains(out, "has a secret, a private path or an email address") || strings.Contains(out, text) {
				t.Fatalf("catalog checker result: %v %s", err, out)
			}
			out, err := e.run(t, repo, "preflight-publish.sh", []string{"PREFLIGHT_REPORTS=" + reports, "HOME=" + home}, "42")
			if err == nil || !strings.Contains(out, "has a secret, a private path or an email address") || strings.Contains(e.read("calls"), "POST") {
				t.Fatalf("%q: %v %s", text, err, out)
			}
		}
	})
	t.Run("blocks every shared credential format and the current home", func(t *testing.T) {
		const syntheticHome = "/synthetic-private-root"
		for name, text := range map[string]string{
			"private key block":               "-----BEGIN OPENSSH PRIVATE KEY-----",
			"GitHub token":                    "ghp_" + strings.Repeat("A", 36),
			"GitHub fine-grained token":       "github_pat_" + strings.Repeat("a", 24),
			"AWS access key":                  "AKIA" + strings.Repeat("Q", 16),
			"session AWS key":                 "ASIA" + strings.Repeat("Q", 16),
			"Slack legacy":                    "xoxo-" + strings.Repeat("x", 18),
			"Slack app":                       "xapp-" + strings.Repeat("x", 18),
			"Anthropic-style API key":         "sk-ant-" + strings.Repeat("a", 24),
			"OpenAI-style API key":            "sk-proj-" + strings.Repeat("a", 24),
			"JWT-shaped credential":           "eyJ" + strings.Repeat("a", 14) + "." + strings.Repeat("b", 14),
			"xAI API key":                     "xai-" + strings.Repeat("a", 24),
			"Google API key":                  "AIza" + strings.Repeat("a", 35),
			"home outside conventional roots": "see " + syntheticHome + "/private.txt",
		} {
			t.Run(name, func(t *testing.T) {
				e := newGateEnv(t)
				repo, head, base := publishRepository(t, e)
				reports := t.TempDir()
				dir := writeResult(t, reports, head, base, "20261123T000000Z-0000000001", true, true)
				if err := os.WriteFile(filepath.Join(dir, "code.md"), []byte(text+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
				out, err := e.run(t, repo, "preflight-publish.sh",
					[]string{"PREFLIGHT_REPORTS=" + reports, "HOME=" + syntheticHome}, "42")
				if err == nil || !strings.Contains(out, "has a secret, a private path or an email address") ||
					strings.Contains(e.read("calls"), "POST") {
					t.Fatalf("private report was not refused: %v %s", err, out)
				}
				out, err = checkReport(t, filepath.Join(dir, "code.md"), syntheticHome)
				if err == nil || !strings.Contains(out, "has a secret, a private path or an email address") ||
					strings.Contains(out, text) {
					t.Fatalf("catalog checker result: %v %s", err, out)
				}
			})
		}
	})
	t.Run("shared credential patterns redact public metadata", func(t *testing.T) {
		e := newGateEnv(t)
		repo, head, base := publishRepository(t, e)
		reports := t.TempDir()
		dir := writeResult(t, reports, head, base, "20261123T000000Z-0000000001", true, true)
		model := "xapp-" + strings.Repeat("m", 24)
		finding := "ASIA" + strings.Repeat("Q", 16)
		resultPath := filepath.Join(dir, "result.json")
		data, err := os.ReadFile(resultPath)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Replace(string(data), "example-review-model", model, 1)
		text = strings.Replace(text, "synthetic-finding", finding, 1)
		if err := os.WriteFile(resultPath, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		if out, err := publish(t, e, repo, reports); err != nil {
			t.Fatalf("publish: %v %s", err, out)
		}
		comments := e.read("comments.json")
		if strings.Contains(comments, model) || strings.Contains(comments, finding) ||
			!strings.Contains(comments, "model: unknown") ||
			!strings.Contains(comments, "finding: unknown unknown unknown") {
			t.Fatal("public metadata failed to redact the synthetic credentials")
		}
	})

	t.Run("report cut retains an exact-boundary newline", func(t *testing.T) {
		e := newGateEnv(t)
		repo, head, base := publishRepository(t, e)
		reports := t.TempDir()
		dir := writeResult(t, reports, head, base, "20261123T000000Z-0000000001", true, true)
		const first = "opening report line\n"
		const last = "last full line "
		const tail = "outside the limit"
		report := first + last + strings.Repeat("z", 12000-len(first)-len(last)-1) + "\n" + tail
		if err := os.WriteFile(filepath.Join(dir, "code.md"), []byte(report), 0600); err != nil {
			t.Fatal(err)
		}
		if out, err := publish(t, e, repo, reports); err != nil {
			t.Fatalf("publish: %v %s", err, out)
		}
		comments := e.read("comments.json")
		if !strings.Contains(comments, last) || strings.Contains(comments, tail) {
			t.Fatalf("last in-bounds line present=%t, out-of-bounds line present=%t",
				strings.Contains(comments, last), strings.Contains(comments, tail))
		}
	})

	t.Run("a report that quotes a documented path", func(t *testing.T) {
		e := newGateEnv(t)
		repo, head, base := publishRepository(t, e)
		reports := t.TempDir()
		dir := writeResult(t, reports, head, base, "20261123T000000Z-0000000001", true, true)
		report := filepath.Join(dir, "code.md")
		if err := os.WriteFile(report, []byte("docs/INSTALL.md names ~/.claude/skills and /root/.config.\nVERDICT: APPROVE\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if out, err := checkReport(t, report, "/synthetic/custom-home"); err != nil || out != "" {
			t.Fatalf("catalog checker clean report: %v %s", err, out)
		}
		if out, err := checkReport(t, report+".missing", "/synthetic/custom-home"); err == nil || !strings.Contains(out, "expected a readable report file") {
			t.Fatalf("catalog checker missing report: %v %s", err, out)
		}
		if out, err := publish(t, e, repo, reports); err != nil || !strings.Contains(e.read("comments.json"), "~/.claude/skills") {
			t.Fatalf("%v %s", err, out)
		}
	})
	t.Run("a result with another run name", func(t *testing.T) {
		e := newGateEnv(t)
		repo, head, base := publishRepository(t, e)
		reports := t.TempDir()
		writeResult(t, reports, head, base, `x" or true or "`, true, true)
		out, err := publish(t, e, repo, reports)
		if err == nil || !strings.Contains(out, "unexpected run name") || strings.Contains(e.read("calls"), "POST") {
			t.Fatalf("%v %s", err, out)
		}
	})
	t.Run("a report is a fenced block", func(t *testing.T) {
		e := newGateEnv(t)
		repo, head, base := publishRepository(t, e)
		reports := t.TempDir()
		dir := writeResult(t, reports, head, base, "20261123T000000Z-0000000001", true, true)
		os.WriteFile(filepath.Join(dir, "code.md"), []byte("</details> ```` <!-- x -->\nVERDICT: APPROVE\n"), 0600)
		if out, err := publish(t, e, repo, reports); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		var comments []map[string]any
		json.Unmarshal([]byte(e.read("comments.json")), &comments)
		body, _ := comments[len(comments)-1]["body"].(string)
		if !strings.Contains(body, "`````text\n</details> ```` <!-- x -->\nVERDICT: APPROVE\n`````\n") {
			t.Fatalf("body:\n%s", body)
		}
	})
	t.Run("the newest run of the head", func(t *testing.T) {
		e := newGateEnv(t)
		repo, head, base := publishRepository(t, e)
		reports := t.TempDir()
		writeResult(t, reports, head, base, "20261123T000000Z-0000000001", false, false)
		writeResult(t, reports, head, base, "20261123T010000Z-0000000001", true, false)
		if out, err := publish(t, e, repo, reports); err != nil || !strings.Contains(e.read("comments.json"), "run=20261123T010000Z-0000000001") {
			t.Fatalf("%v %s", err, out)
		}
	})
	t.Run("a marker comment by another user is not the result", func(t *testing.T) {
		e := newGateEnv(t)
		repo, head, base := publishRepository(t, e)
		reports := t.TempDir()
		writeResult(t, reports, head, base, "20261123T000000Z-0000000001", true, false)
		forged := `[{"body": "<!-- koinon-preflight head=` + head + ` run=20261123T000000Z-0000000001 --> APPROVED", "html_url": "https://example.invalid/forged", "user": {"login": "someone-else"}}]`
		e.write(t, "comments.json", forged)
		out, err := publish(t, e, repo, reports)
		if err != nil || strings.Contains(statusOf(e), "forged") || strings.Count(e.read("comments.json"), "koinon-preflight") != 2 {
			t.Fatalf("%v %s\n%s", err, out, e.read("statuses.jsonl"))
		}
	})
	t.Run("a status that GitHub shows late is read again", func(t *testing.T) {
		// An older preflight success of an earlier report is visible until the new one shows.
		for _, lag := range []int{4, 5} {
			e := newGateEnv(t)
			repo, head, base := publishRepository(t, e)
			reports := t.TempDir()
			writeResult(t, reports, head, base, "20261123T000000Z-0000000001", true, false)
			e.write(t, "statuses.jsonl", `{"state":"success","context":"preflight","target_url":"https://example.invalid/old","sha":"`+head+`","id":1}`+"\n")
			e.write(t, "status-lag", strconv.Itoa(lag))
			out, err := publish(t, e, repo, reports)
			reads := strings.Count(e.read("calls"), "/status --jq")
			if lag == 4 && (err != nil || reads != 5 || !strings.Contains(out, "success on "+head)) ||
				lag == 5 && (err == nil || reads != 5 || !strings.Contains(out, "not status 2 with success after 5 reads")) {
				t.Fatalf("lag %d: %v, %d reads, output:\n%s", lag, err, reads, out)
			}
		}
	})
	t.Run("a failed read is read again, and a post with no status ID fails", func(t *testing.T) {
		for _, mode := range []string{"status-read-fail", "status-no-id"} {
			e := newGateEnv(t)
			repo, head, base := publishRepository(t, e)
			reports := t.TempDir()
			writeResult(t, reports, head, base, "20261123T000000Z-0000000001", true, false)
			e.write(t, mode, "2")
			out, err := publish(t, e, repo, reports)
			reads := strings.Count(e.read("calls"), "/status --jq")
			if mode == "status-read-fail" && (err != nil || reads != 3 || !strings.Contains(out, "success on "+head)) ||
				mode == "status-no-id" && (err == nil || reads != 0 || !strings.Contains(out, "returned no status ID")) {
				t.Fatalf("%s: %v, %d reads, output:\n%s", mode, err, reads, out)
			}
		}
	})
	t.Run("a comment without its status gets the status", func(t *testing.T) {
		e := newGateEnv(t)
		repo, head, base := publishRepository(t, e)
		reports := t.TempDir()
		writeResult(t, reports, head, base, "20261123T000000Z-0000000001", true, false)
		e.write(t, "fail-status", "")
		if out, err := publish(t, e, repo, reports); err == nil || !strings.Contains(out, "the status post failed") {
			t.Fatalf("%v %s", err, out)
		}
		os.Remove(filepath.Join(e.fake, "fail-status"))
		out, err := publish(t, e, repo, reports)
		if err != nil || !strings.Contains(statusOf(e), `"state":"success"`) || strings.Count(e.read("comments.json"), "koinon-preflight") != 1 {
			t.Fatalf("%v %s\n%s", err, out, e.read("comments.json"))
		}
	})
}

// gateRepository makes a repository whose base commit has a two-lens policy and whose head
// changes a file and weakens the policy to one lens.
func gateRepository(t *testing.T, e gateEnv, policyAtBase bool) string {
	t.Helper()
	return gateRepositoryWithReuse(t, e, policyAtBase, "")
}

func gateRepositoryWithReuse(t *testing.T, e gateEnv, policyAtBase bool, reviewReuse string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=synthetic", "-c", "user.email=synthetic@example.invalid",
			"-c", "commit.gpgsign=false", "-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	policy := filepath.Join(repo, ".koinon", "preflight", "lenses.md")
	if err := os.MkdirAll(filepath.Dir(policy), 0700); err != nil {
		t.Fatal(err)
	}
	git("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(repo, "file"), []byte("base\n"), 0600)
	if policyAtBase {
		os.WriteFile(policy, []byte("# Lenses\n\n## security\n\nCheck security.\n\n## code\n\nCheck code.\n"), 0600)
	}
	if reviewReuse != "" {
		facts := filepath.Join(repo, ".koinon", "skills", "preflight.md")
		if err := os.MkdirAll(filepath.Dir(facts), 0700); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(facts, []byte("# Repository facts — preflight\n\n## Review reuse\n"+reviewReuse+"\n"), 0600)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("branch", "base")
	os.WriteFile(filepath.Join(repo, "file"), []byte("head\n"), 0600)
	os.WriteFile(policy, []byte("# Lenses\n\n## standards\n\nCheck standards.\n"), 0600)
	git("add", "-A")
	git("commit", "-q", "-m", "head")
	return repo
}

// The base preflight skill of standardLensRepository: with the wording lens, or an older copy
// without the Standard lenses section.
const (
	skillWithLens = "# Preflight\n\n## Standard lenses\n\nIntro.\n\n### other\n\nOther brief.\n\n" +
		"### wording\n\nSynthetic standard wording brief.\n\n## Repository facts\n\nNot a brief.\n"
	skillWithoutLens = "# Preflight\n\n## Repository facts\n\n### wording\n\nNot a brief.\n"
)

// standardLensRepository makes a repository whose base policy turns on the wording lens with a
// section that has no text, and whose base preflight skill holds that standard lens when
// withSkill is true. Its head weakens the skill's brief, which the run must not use.
func standardLensRepository(t *testing.T, withSkill bool) string {
	t.Helper()
	if withSkill {
		return standardLensRepositoryWith(t, skillWithLens)
	}
	return standardLensRepositoryWith(t, "")
}

// standardLensRepositoryWith is standardLensRepository with the base skill text, or no skill
// file when skill is empty.
func standardLensRepositoryWith(t *testing.T, skill string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=synthetic", "-c", "user.email=synthetic@example.invalid",
			"-c", "commit.gpgsign=false", "-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	files := map[string]string{
		"file":                        "base\n",
		".koinon/preflight/lenses.md": "# Lenses\n\n## security\n\nCheck security.\n\n## wording\n",
	}
	if skill != "" {
		files["agents/skills/preflight/SKILL.md"] = skill
	}
	for name, body := range files {
		path := filepath.Join(repo, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("branch", "base")
	head := map[string]string{"file": "head\n"}
	if skill != "" {
		head["agents/skills/preflight/SKILL.md"] = "# Preflight\n\n## Standard lenses\n\n### wording\n\nHead brief.\n"
	}
	for name, body := range head {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "-A")
	git("commit", "-q", "-m", "head")
	return repo
}

func TestPreflightPublishKeepsWorkerDiagnosticsLocal(t *testing.T) {
	e := newGateEnv(t)
	repo, head, base := publishRepository(t, e)
	reports := t.TempDir()
	const run = "20261123T000000Z-0000000001"
	writeResult(t, reports, head, base, run, false, true)
	result := readResult(t, reports)
	lenses := result["lenses"].([]any)
	failed := lenses[0].(map[string]any)
	failed["verdict"] = "failed"
	failed["worker_error"] = map[string]any{
		"api": true, "http": 429, "message": "Limit details for fixture@example.invalid",
	}
	failed["reason"] = "Claude API error (HTTP 429)"
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(reports, head, run, "result.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	out, err := e.run(t, repo, "preflight-publish.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "42")
	if err != nil {
		t.Fatalf("publish: %v %s", err, out)
	}
	comments := e.read("comments.json")
	if !strings.Contains(comments, "| security | failed (Claude API error (HTTP 429)) |") ||
		strings.Contains(comments, "fixture@example.invalid") {
		t.Fatalf("public comment: %s", comments)
	}
}

func readResult(t *testing.T, reports string) map[string]any {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(reports, "*", "*", "result.json"))
	if len(found) != 1 {
		t.Fatalf("results: %v", found)
	}
	var result map[string]any
	b, _ := os.ReadFile(found[0])
	if err := json.Unmarshal(b, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestPreflightRunnerChecksSymlinksBeforeStartingWorkers(t *testing.T) {
	for _, name := range []string{"inside", "outside absolute", "outside relative"} {
		t.Run(name, func(t *testing.T) {
			e := newGateEnv(t)
			repo := gateRepository(t, e, true)
			target := "../uncreated-fixture"
			link := filepath.Join(repo, "test link")
			switch name {
			case "inside":
				if err := os.WriteFile(filepath.Join(repo, "fixture.txt"), []byte("local fixture"), 0600); err != nil {
					t.Fatal(err)
				}
				dir := filepath.Join(repo, "links")
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				link = filepath.Join(dir, "test link")
				target = "../fixture.txt"
			case "outside absolute":
				target = filepath.Join(t.TempDir(), "uncreated-fixture")
			}
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"add", "."}, {"commit", "-qm", "test link"}} {
				cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=Synthetic",
					"-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
				cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
				if output, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v %s", args, err, output)
				}
			}
			out, err := e.run(t, repo, "preflight-run.sh",
				[]string{"PREFLIGHT_REPORTS=" + t.TempDir()}, "--base", "base")
			if name == "inside" {
				if err != nil || e.read("workers") == "" {
					t.Fatalf("inside link: %v %s", err, out)
				}
			} else if err == nil || !strings.Contains(out, "symbolic link test link resolves outside the frozen worktree or cannot be resolved") || e.read("workers") != "" {
				t.Fatalf("outside link was not stopped before worker start: %v %s", err, out)
			}
		})
	}
}

func TestPreflightWorkerDeadline(t *testing.T) {
	e := newGateEnv(t)
	repo := gateRepository(t, e, true)
	reports := t.TempDir()
	e.write(t, "verdict-security", "HANG")
	out, err := e.run(t, repo, "preflight-run.sh",
		[]string{"PREFLIGHT_REPORTS=" + reports, "PREFLIGHT_WORKER_TIMEOUT_SECONDS=1"}, "--base", "base")
	exit, _ := err.(*exec.ExitError)
	result := readResult(t, reports)
	if exit == nil || exit.ExitCode() != 2 || result["approved"] != false ||
		!strings.Contains(out, "security failed: the claude worker timed out (limit 1s)") {
		t.Fatalf("deadline: %v %s", err, out)
	}
	lenses := result["lenses"].([]any)
	first, next := lenses[0].(map[string]any), lenses[1].(map[string]any)
	if first["verdict"] != "failed" || !strings.Contains(first["reason"].(string), "timed out") ||
		next["verdict"] != "approve" {
		t.Fatalf("lens results: %v", lenses)
	}
}

// #899: on the GNU timeout/gtimeout fallback path (without Perl), distinguish a confirmed
// deadline (exit 124, or exit 137 after -k once elapsed >= limit) from an early worker SIGKILL.
func TestPreflightWorkerDeadlineGNUFallback(t *testing.T) {
	timeoutBin, err := exec.LookPath("timeout")
	if err != nil {
		timeoutBin, err = exec.LookPath("gtimeout")
		if err != nil {
			t.Skip("neither timeout nor gtimeout installed")
		}
	}
	// Build a PATH directory shadowing out perl so preflight-run.sh uses timeout/gtimeout.
	noPerlBin := t.TempDir()
	seen := map[string]bool{"perl": true}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if seen[name] {
				continue
			}
			seen[name] = true
			_ = os.Symlink(filepath.Join(dir, name), filepath.Join(noPerlBin, name))
		}
	}
	_ = os.Symlink(timeoutBin, filepath.Join(noPerlBin, filepath.Base(timeoutBin)))
	// macOS has no flock(1) by default; provide a shim in noPerlBin so the GNU-timeout test
	// reaches the worker deadline path when perl is shadowed out.
	if !seen["flock"] {
		shim := filepath.Join(noPerlBin, "flock")
		if err := os.WriteFile(shim, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name       string
		verdict    string
		limit      string
		wantSubstr string
		forbidSub  string
	}{
		{"expired deadline", "HANG", "1", "the claude worker timed out (limit 1s)", ""},
		{"expired deadline ignoring SIGTERM", "HANG_IGNORE_TERM", "1", "the claude worker timed out (limit 1s)", ""},
		{"early SIGKILL", "KILL", "10", "killed by SIGKILL (status 137; cause unknown)", "timed out"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newGateEnv(t)
			repo := gateRepository(t, e, true)
			reports := t.TempDir()
			e.write(t, "verdict-security", tc.verdict)
			out, err := e.run(t, repo, "preflight-run.sh", []string{
				"PATH=" + e.bin + string(os.PathListSeparator) + noPerlBin,
				"PREFLIGHT_REPORTS=" + reports,
				"PREFLIGHT_WORKER_TIMEOUT_SECONDS=" + tc.limit,
			}, "--base", "base")
			exit, _ := err.(*exec.ExitError)
			result := readResult(t, reports)
			if exit == nil || exit.ExitCode() != 2 || result["approved"] != false {
				t.Fatalf("%s: exit=%v out=%s result=%v", tc.name, err, out, result)
			}
			lenses := result["lenses"].([]any)
			first, next := lenses[0].(map[string]any), lenses[1].(map[string]any)
			reason, _ := first["reason"].(string)
			if first["verdict"] != "failed" || !strings.Contains(reason, tc.wantSubstr) ||
				(tc.forbidSub != "" && strings.Contains(reason, tc.forbidSub)) ||
				next["verdict"] != "approve" {
				t.Fatalf("%s: lenses=%v out=%s", tc.name, lenses, out)
			}
		})
	}
}

// #917: when flock(1) is absent (as on macOS), preflight-run.sh locks fd 9 through Perl.
func TestPreflightRunPerlLockFallback(t *testing.T) {
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("perl not installed")
	}
	noFlockBin := t.TempDir()
	seen := map[string]bool{"flock": true}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if seen[name] {
				continue
			}
			seen[name] = true
			_ = os.Symlink(filepath.Join(dir, name), filepath.Join(noFlockBin, name))
		}
	}
	e := newGateEnv(t)
	repo := gateRepositoryWithReuse(t, e, true, "on")
	reports := t.TempDir()
	out, err := e.run(t, repo, "preflight-run.sh", []string{
		"PATH=" + e.bin + string(os.PathListSeparator) + noFlockBin,
		"PREFLIGHT_REPORTS=" + reports,
	}, "--base", "base")
	if err != nil {
		t.Fatalf("perl lock fallback failed: %v %s", err, out)
	}
	result := readResult(t, reports)
	if result["approved"] != true {
		t.Fatalf("perl lock fallback result = %v, out=%s", result, out)
	}
	locks, err := filepath.Glob(filepath.Join(reports, "content-v1", "*", "lock"))
	if err != nil || len(locks) != 1 {
		t.Fatalf("lock files = %v, err = %v", locks, err)
	}
	// Verify Perl's write-mode fd 9 lock actually acquires an exclusive lock on the lock file.
	lockCheck := exec.Command("sh", "-c", `exec 9>"$1"; perl -e 'open my $lock, ">&=9" or die $!; flock $lock, 6 or die $!'`, "sh", locks[0])
	if checkOut, err := lockCheck.CombinedOutput(); err != nil {
		t.Fatalf("perl fd 9 exclusive lock check failed: %v %s", err, checkOut)
	}
}

func TestPreflightRunWorkerErrors(t *testing.T) {
	for _, kind := range []string{"same API error", "different API errors", "JSON error with zero exit"} {
		t.Run(kind, func(t *testing.T) {
			e := newGateEnv(t)
			repo := gateRepository(t, e, true)
			reports := t.TempDir()
			writeError := func(lens, message string) {
				t.Helper()
				data, err := json.Marshal(map[string]any{
					"is_error": true, "terminal_reason": "api_error",
					"api_error_status": 429, "result": message,
				})
				if err != nil {
					t.Fatal(err)
				}
				e.write(t, "answer-"+lens+".json", string(data))
			}

			message := "Usage limit.\nResets at 15:00 UTC. " + strings.Repeat("x", 300) + "hidden tail"
			writeError("code", message)
			switch kind {
			case "same API error":
				writeError("security", message)
			case "different API errors":
				writeError("security", "Different provider error.")
			case "JSON error with zero exit":
				writeError("code", "Worker failed.\nVERDICT: APPROVE")
				e.write(t, "exit-code", "0")
			}
			out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--base", "base")
			exit, _ := err.(*exec.ExitError)
			result := readResult(t, reports)
			if exit == nil || exit.ExitCode() != 2 || result["approved"] != false {
				t.Fatalf("run: %v %s result=%v", err, out, result)
			}
			const label = "Claude API error (HTTP 429)"
			for _, raw := range result["lenses"].([]any) {
				lens := raw.(map[string]any)
				if lens["lens"] == "security" && kind == "JSON error with zero exit" {
					if lens["verdict"] != "approve" {
						t.Fatalf("successful lens changed: %v", lens)
					}
					continue
				}
				detail, ok := lens["worker_error"].(map[string]any)
				if !ok {
					t.Errorf("missing worker error: %v", lens)
					continue
				}
				text, _ := detail["message"].(string)
				if lens["verdict"] != "failed" || lens["reason"] != label ||
					detail["api"] != true || detail["http"] != float64(429) || text == "" ||
					strings.ContainsAny(text, "\r\n") || len([]rune(text)) > 241 ||
					strings.Contains(text, "hidden tail") {
					t.Errorf("failure record: %v", lens)
				}
			}
			all := "None of the 2 lenses reviewed the head."
			switch kind {
			case "same API error":
				if !strings.Contains(out, all) || !strings.Contains(out, "security failed: "+label) ||
					!strings.Contains(out, "code failed: "+label) || strings.Count(out, label) != 3 ||
					!strings.Contains(out, "Resets at 15:00 UTC.") {
					t.Errorf("common error output: %s", out)
				}
			case "different API errors":
				if strings.Contains(out, all) || strings.Count(out, label) != 2 {
					t.Errorf("different error output: %s", out)
				}
			case "JSON error with zero exit":
				if strings.Contains(out, all) || !strings.Contains(out, "code failed: "+label) {
					t.Errorf("single error output: %s", out)
				}
				// The publisher includes any lens report file, even for a failed lens.
				report := filepath.Join(reports, result["head"].(string), result["run"].(string), "code.md")
				if _, err := os.Stat(report); !os.IsNotExist(err) {
					t.Errorf("failed worker produced a publishable report or it could not be checked: %v", err)
				}
			}
		})
	}
	t.Run("prints failure line when lens ends before interrupt", func(t *testing.T) {
		e := newGateEnv(t)
		repo := gateRepository(t, e, true)
		reports := t.TempDir()
		data, err := json.Marshal(map[string]any{
			"is_error": true, "terminal_reason": "api_error",
			"api_error_status": 429, "result": "Usage limit.\nResets at 15:00 UTC.",
		})
		if err != nil {
			t.Fatal(err)
		}
		e.write(t, "answer-security.json", string(data))
		e.write(t, "block-code", "1")
		blockPath := filepath.Join(e.fake, "block-code")
		t.Cleanup(func() { _ = os.Remove(blockPath) })

		cmd := exec.Command(filepath.Join(root(t), "scripts", "preflight-run.sh"), "--base", "base")
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "PATH="+e.bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FAKE="+e.fake,
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GH_TOKEN=synthetic-forge-token",
			"GITHUB_TOKEN=synthetic-forge-token", "KOINON_LAUNCH_ID=synthetic-launch", "TMPDIR="+t.TempDir(),
			"STATUS_READBACK_DELAY=0", "PREFLIGHT_REPORTS="+reports)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		stderr, err := cmd.StderrPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		lines := make(chan string, 16)
		go func() {
			sc := bufio.NewScanner(stderr)
			for sc.Scan() {
				lines <- sc.Text()
			}
			close(lines)
		}()

		const want = "preflight-run: security failed: Claude API error (HTTP 429). Usage limit. Resets at 15:00 UTC."
		var seen []string
		deadline := time.After(15 * time.Second)
		matched := false
		for !matched {
			select {
			case line, ok := <-lines:
				if !ok {
					t.Fatalf("stderr closed before failure line; saw %q", strings.Join(seen, "\n"))
				}
				seen = append(seen, line)
				if line == want {
					matched = true
				}
			case <-deadline:
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				_ = cmd.Wait()
				t.Fatalf("timed out waiting for immediate failure line; saw %q", strings.Join(seen, "\n"))
			}
		}
		// code is still blocked, proving security's failure printed before the run ended.
		if _, err := os.Stat(blockPath); err != nil {
			t.Fatalf("block-code missing before interrupt: %v", err)
		}
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGINT); err != nil {
			t.Fatalf("interrupt preflight-run: %v", err)
		}
		err = cmd.Wait()
		if err == nil {
			t.Fatalf("expected non-zero exit after interrupt")
		}
		if found, _ := filepath.Glob(filepath.Join(reports, "*", "*", "result.json")); len(found) != 0 {
			t.Fatalf("interrupted run wrote result.json: %v", found)
		}
	})
}

func TestPreflightRunScript(t *testing.T) {
	t.Run("approves with the base policy and no forge credential", func(t *testing.T) {
		setMalformedHostGitConfig(t)
		e := newGateEnv(t)
		e.write(t, "models-code", `{"example-fallback-model": {}, "example-review-model": {}}`)
		repo := gateRepository(t, e, true)
		reports := t.TempDir()
		out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--base", "base")
		if err != nil {
			t.Fatalf("%v %s", err, out)
		}
		result := readResult(t, reports)
		lenses, _ := json.Marshal(result["lenses"])
		head, _ := result["head"].(string)
		want := `[{"findings":[],"lens":"security","model":"example-review-model","observed_models":["example-review-model"],"reason":"","verdict":"approve"},` +
			`{"findings":["Medium ` + head + ` synthetic-finding"],"lens":"code","model":"unknown","observed_models":["example-fallback-model","example-review-model"],"reason":"","verdict":"approve"}]`
		if result["approved"] != true || head == "" || string(lenses) != want {
			t.Fatalf("result %v", result)
		}
		workers := e.read("workers")
		if !strings.Contains(workers, `--tools Read,Grep,Glob`) || !strings.Contains(workers, "--setting-sources  --disable-slash-commands") ||
			!strings.Contains(workers, "--permission-mode default") || strings.Contains(workers, "--add-dir") || strings.Contains(workers, "--allowedTools") {
			t.Fatalf("claude worker tools or settings:\n%s", workers)
		}
		if strings.Count(workers, "lens=") != 2 || strings.Contains(workers, "diff=no") || strings.Contains(workers, "memory-off=unset") || strings.Contains(workers, "instructions-off=unset") || strings.Contains(workers, "synthetic-forge-token") || strings.Contains(workers, "synthetic-launch") ||
			strings.Contains(workers, "GH_CONFIG_DIR=unset") || strings.Contains(workers, "pwd="+repo+" ") || !strings.Contains(workers, "family=claude") {
			t.Fatalf("workers:\n%s", workers)
		}
		usage, _ := filepath.Glob(filepath.Join(reports, "*", "*", "security.usage.json"))
		if b, _ := os.ReadFile(usage[0]); !strings.Contains(string(b), "input_tokens") {
			t.Fatalf("usage %s", b)
		}
		// The frozen worktree is gone after the run.
		cmd := exec.Command("git", "-C", repo, "worktree", "list")
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		list, err := cmd.Output()
		if err != nil {
			t.Fatalf("git worktree list: %v", err)
		}
		if strings.Count(string(list), "\n") != 1 {
			t.Fatalf("worktrees left:\n%s", list)
		}
	})
	for _, c := range []struct {
		name, verdict, want string
		code                int
	}{
		{"a lens rejects", "REJECT", "code rejects", 1},
		{"a report without a verdict line", "NONE", "code failed: the report has no last VERDICT line", 2},
		{"a worker fails", "EXIT", "code failed: the claude worker exited with status 3", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newGateEnv(t)
			repo := gateRepository(t, e, true)
			e.write(t, "verdict-code", c.verdict)
			reports := t.TempDir()
			out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--base", "base")
			exit, _ := err.(*exec.ExitError)
			if exit == nil || exit.ExitCode() != c.code || !strings.Contains(out, c.want) || readResult(t, reports)["approved"] != false {
				t.Fatalf("%v %s", err, out)
			}
		})
	}
	t.Run("first adoption uses the head's policy", func(t *testing.T) {
		e := newGateEnv(t)
		repo := gateRepository(t, e, false)
		reports := t.TempDir()
		out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--base", "base")
		result := readResult(t, reports)
		if err != nil || !strings.Contains(result["policy"].(string), "first adoption") || !strings.Contains(e.read("workers"), "lens=standards") {
			t.Fatalf("%v %s %v", err, out, result)
		}
	})
	t.Run("a section with no text takes the standard lens", func(t *testing.T) {
		e := newGateEnv(t)
		repo := standardLensRepository(t, true)
		reports := t.TempDir()
		out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--base", "base")
		if err != nil || !strings.Contains(e.read("workers"), "lens=wording") {
			t.Fatalf("%v %s", err, out)
		}
		prompts, _ := filepath.Glob(filepath.Join(reports, "*", "*", "wording.prompt.md"))
		if len(prompts) != 1 {
			t.Fatalf("prompts %v", prompts)
		}
		b, _ := os.ReadFile(prompts[0])
		if prompt := string(b); !strings.Contains(prompt, "Synthetic standard wording brief.") || strings.Contains(prompt, "Head brief.") ||
			strings.Contains(prompt, "Other brief.") || strings.Contains(prompt, "Not a brief.") {
			t.Fatalf("wording prompt:\n%s", prompt)
		}
		security, _ := filepath.Glob(filepath.Join(reports, "*", "*", "security.prompt.md"))
		if len(security) != 1 {
			t.Fatalf("security prompts %v", security)
		}
		if b, _ := os.ReadFile(security[0]); !strings.Contains(string(b), "Check security.") || strings.Contains(string(b), "Synthetic standard") {
			t.Fatalf("security prompt:\n%s", b)
		}
	})
	t.Run("a repository without the skill takes the installed release's brief", func(t *testing.T) {
		e := newGateEnv(t)
		repo := standardLensRepository(t, false)
		e.write(t, "brief-wording", "Synthetic installed wording brief.\n")
		reports := t.TempDir()
		out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--base", "base")
		if err != nil || !strings.Contains(e.read("koinon-calls"), "preflight brief wording") {
			t.Fatalf("%v %s", err, out)
		}
		prompts, _ := filepath.Glob(filepath.Join(reports, "*", "*", "wording.prompt.md"))
		if len(prompts) != 1 {
			t.Fatalf("prompts %v", prompts)
		}
		if b, _ := os.ReadFile(prompts[0]); !strings.Contains(string(b), "Synthetic installed wording brief.") {
			t.Fatalf("wording prompt:\n%s", b)
		}
	})
	t.Run("a skill copy without the lens takes the installed release's brief", func(t *testing.T) {
		e := newGateEnv(t)
		repo := standardLensRepositoryWith(t, skillWithoutLens)
		e.write(t, "brief-wording", "Synthetic installed wording brief.\n")
		reports := t.TempDir()
		out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--base", "base")
		prompts, _ := filepath.Glob(filepath.Join(reports, "*", "*", "wording.prompt.md"))
		if err != nil || len(prompts) != 1 || !strings.Contains(e.read("koinon-calls"), "preflight brief wording") {
			t.Fatalf("%v %s", err, out)
		}
		if b, _ := os.ReadFile(prompts[0]); !strings.Contains(string(b), "Synthetic installed wording brief.") || strings.Contains(string(b), "Not a brief.") {
			t.Fatalf("wording prompt:\n%s", b)
		}
	})
	// Each run hides its own reports and nothing else: an existing .gitignore in the report
	// folder does not stop it, and a report folder at the checkout root hides no other file.
	for _, c := range []struct{ name, reports string }{{"the default report folder", ""}, {"a report folder at the checkout root", "."}} {
		t.Run(c.name+" keeps only the run's reports out of Git", func(t *testing.T) {
			e := newGateEnv(t)
			repo := standardLensRepository(t, true)
			if err := os.MkdirAll(filepath.Join(repo, "_preflight"), 0700); err != nil {
				t.Fatal(err)
			}
			os.WriteFile(filepath.Join(repo, "_preflight", ".gitignore"), []byte("*.tmp\n"), 0600)
			os.WriteFile(filepath.Join(repo, "unrelated.txt"), []byte("synthetic\n"), 0600)
			var env []string
			if c.reports != "" {
				env = []string{"PREFLIGHT_REPORTS=" + filepath.Join(repo, c.reports)}
			}
			out, err := e.run(t, repo, "preflight-run.sh", env, "--base", "base")
			if err != nil {
				t.Fatalf("%v %s", err, out)
			}
			found, _ := filepath.Glob(filepath.Join(repo, "*", "*", "*", "result.json"))
			if c.reports != "" {
				found, _ = filepath.Glob(filepath.Join(repo, "*", "*", "result.json"))
			}
			if len(found) != 1 {
				t.Fatalf("results %v", found)
			}
			if b, _ := os.ReadFile(filepath.Join(filepath.Dir(found[0]), ".gitignore")); string(b) != "*\n" {
				t.Fatalf("run folder .gitignore %q", b)
			}
			cmd := exec.Command("git", "-C", repo, "status", "--porcelain", "--untracked-files=all")
			cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
			status, err := cmd.Output()
			want := "?? _preflight/.gitignore\n?? unrelated.txt\n"
			if err != nil || string(status) != want {
				t.Fatalf("git status %v:\n%s\nwant:\n%s", err, status, want)
			}
		})
	}
	t.Run("a repository with the skill does not ask the installed release", func(t *testing.T) {
		e := newGateEnv(t)
		repo := standardLensRepository(t, true)
		e.write(t, "brief-wording", "Synthetic installed wording brief.\n")
		reports := t.TempDir()
		out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--base", "base")
		prompts, _ := filepath.Glob(filepath.Join(reports, "*", "*", "wording.prompt.md"))
		if err != nil || len(prompts) != 1 || strings.Contains(e.read("koinon-calls"), "preflight brief") {
			t.Fatalf("%v %s %s", err, out, e.read("koinon-calls"))
		}
		if b, _ := os.ReadFile(prompts[0]); strings.Contains(string(b), "Synthetic installed") || !strings.Contains(string(b), "Synthetic standard wording brief.") {
			t.Fatalf("wording prompt:\n%s", b)
		}
	})
	t.Run("a section with no text and no standard lens", func(t *testing.T) {
		e := newGateEnv(t)
		repo := standardLensRepository(t, false)
		out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + t.TempDir()}, "--base", "base")
		exit, _ := err.(*exec.ExitError)
		if exit == nil || exit.ExitCode() != 2 || !strings.Contains(out, "the lens wording has no text") || e.read("workers") != "" {
			t.Fatalf("%v %s", err, out)
		}
	})
	t.Run("a base that holds the head", func(t *testing.T) {
		e := newGateEnv(t)
		repo := gateRepository(t, e, true)
		out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + t.TempDir()}, "--base", "HEAD")
		if err == nil || !strings.Contains(out, "the head is already in HEAD") || e.read("workers") != "" {
			t.Fatalf("%v %s", err, out)
		}
	})
	t.Run("the family option is gone", func(t *testing.T) {
		e := newGateEnv(t)
		repo := gateRepository(t, e, true)
		out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + t.TempDir()}, "--family", "codex")
		if err == nil || !strings.Contains(out, "usage: preflight-run.sh [--base REF]") || e.read("workers") != "" {
			t.Fatalf("%v %s", err, out)
		}
	})
	t.Run("the run name", func(t *testing.T) {
		e := newGateEnv(t)
		repo := gateRepository(t, e, true)
		reports := t.TempDir()
		if out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--base", "base"); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		if run, _ := readResult(t, reports)["run"].(string); !regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[0-9]{10}$`).MatchString(run) {
			t.Fatalf("run %q", run)
		}
	})
	t.Run("uncommitted changes", func(t *testing.T) {
		e := newGateEnv(t)
		repo := gateRepository(t, e, true)
		os.WriteFile(filepath.Join(repo, "file"), []byte("dirty\n"), 0600)
		out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + t.TempDir()}, "--base", "base")
		if err == nil || !strings.Contains(out, "commit your change first") || e.read("workers") != "" {
			t.Fatalf("%v %s", err, out)
		}
	})
	t.Run("fix-loop pause stops before workers, keeps verify-result unlocked, warns offline, and records per-lens outcomes", func(t *testing.T) {
		e := newGateEnv(t)
		repo := gateRepositoryWithReuse(t, e, true, "on")
		reports := t.TempDir()
		headOut, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").CombinedOutput()
		if err != nil {
			t.Fatalf("rev-parse HEAD: %v %s", err, headOut)
		}
		head := strings.TrimSpace(string(headOut))

		// 1. Confirmed paused: true stops before spawning any worker.
		e.write(t, "fix-loop-status.json", `{"ok":true,"fix_loop":{"item":{"state":"paused","paused":true,"streak":3,"last_source":"preflight:security","blocked_heads":["1111111111111111111111111111111111111111"],"repeated_files":["file"]}}}`)
		out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--base", "base")
		if err == nil || !strings.Contains(out, "fix-loop pause active") || e.read("workers") != "" {
			t.Fatalf("expected pause stop with zero workers, got err=%v workers=%q out=%s", err, e.read("workers"), out)
		}

		// 2. Unpaused run with mixed verdicts: security rejects (High), code approves -> records reject before pass, no aggregate pass.
		os.Remove(filepath.Join(e.fake, "fix-loop-status.json"))
		os.Remove(filepath.Join(e.fake, "koinon-calls"))
		e.write(t, "answer-security.json", `{"result":"Finding.\nPAIR-FINDING: High `+head+` sec-bug\n\nVERDICT: REJECT","session_id":"synthetic","usage":{"input_tokens":10,"output_tokens":2},"modelUsage":{"example-review-model":{}},"total_cost_usd":0.01}`)
		e.write(t, "exit-security", "0")
		e.write(t, "verdict-code", "APPROVE")
		out, err = e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--base", "base")
		if err == nil {
			t.Fatalf("expected reject exit, got nil: %s", out)
		}
		calls := e.read("koinon-calls")
		rejIdx := strings.Index(calls, "--source preflight:security --verdict reject --severity high")
		passIdx := strings.Index(calls, "--source preflight:code --verdict pass")
		if rejIdx < 0 || passIdx < 0 || rejIdx > passIdx {
			t.Fatalf("expected reject recorded before sibling pass, got:\n%s", calls)
		}
		if strings.Contains(calls, "--source preflight --verdict pass") {
			t.Fatalf("unexpected aggregate pass on rejected run:\n%s", calls)
		}

		// 3. Low-only reject records severity=low (non-counting) and worker error records infra_error.
		os.Remove(filepath.Join(e.fake, "koinon-calls"))
		e.write(t, "answer-security.json", `{"result":"Finding.\nPAIR-FINDING: Low `+head+` minor-nit\n\nVERDICT: REJECT","session_id":"synthetic","usage":{"input_tokens":10,"output_tokens":2},"modelUsage":{"example-review-model":{}},"total_cost_usd":0.01}`)
		e.write(t, "verdict-code", "EXIT")
		out, err = e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + t.TempDir()}, "--base", "base")
		if err == nil {
			t.Fatalf("expected non-zero exit on low reject + failed lens: %s", out)
		}
		calls = e.read("koinon-calls")
		if !strings.Contains(calls, "--source preflight:security --verdict reject --severity low") ||
			!strings.Contains(calls, "--source preflight:code --verdict infra_error --summary preflight:code the claude worker exited with status 3") {
			t.Fatalf("expected low reject + infra_error with worker exit reason, got:\n%s", calls)
		}

		// 4. All lenses approve -> records per-lens pass AND aggregate preflight pass.
		os.Remove(filepath.Join(e.fake, "answer-security.json"))
		os.Remove(filepath.Join(e.fake, "exit-security"))
		os.Remove(filepath.Join(e.fake, "koinon-calls"))
		e.write(t, "verdict-security", "APPROVE")
		e.write(t, "verdict-code", "APPROVE")
		reports = t.TempDir()
		out, err = e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--base", "base")
		if err != nil {
			t.Fatalf("expected approve exit 0, got err=%v out=%s", err, out)
		}
		calls = e.read("koinon-calls")
		for _, want := range []string{
			"--head " + head + " --source preflight:security --verdict pass",
			"--head " + head + " --source preflight:code --verdict pass",
			"--head " + head + " --source preflight --verdict pass",
		} {
			if !strings.Contains(calls, want) {
				t.Fatalf("missing expected record %q in:\n%s", want, calls)
			}
		}

		// 5. Read-only --verify-result stays unlocked even when paused: true.
		resultPath := ""
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "preflight-run: result ") {
				resultPath = strings.TrimSpace(strings.TrimPrefix(line, "preflight-run: result "))
			}
		}
		if resultPath == "" {
			t.Fatalf("could not parse result path from %s", out)
		}
		e.write(t, "fix-loop-status.json", `{"ok":true,"fix_loop":{"item":{"state":"paused","paused":true,"streak":3}}}`)
		os.Remove(filepath.Join(e.fake, "koinon-calls"))
		if out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--verify-result", resultPath, "--base", "base"); err != nil {
			t.Fatalf("expected --verify-result unlocked while paused, got err=%v out=%s", err, out)
		}
		if strings.Contains(e.read("koinon-calls"), "fix-loop") {
			t.Fatalf("expected --verify-result to skip fix-loop calls, got:\n%s", e.read("koinon-calls"))
		}

		// 6. Daemon unreachable warns to stderr and proceeds without blocking.
		os.Remove(filepath.Join(e.fake, "fix-loop-status.json"))
		e.write(t, "fix-loop-fail", "1")
		out, err = e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--base", "base")
		if err != nil || !strings.Contains(out, "warning: koinon fix-loop status unavailable") {
			t.Fatalf("expected offline warn-and-proceed, got err=%v out=%s", err, out)
		}

		// 7. Detached HEAD uses detached:<head> by default and honors PREFLIGHT_FIX_LOOP_ITEM override.
		os.Remove(filepath.Join(e.fake, "fix-loop-fail"))
		if detOut, err := exec.Command("git", "-C", repo, "checkout", "-q", "--detach", head).CombinedOutput(); err != nil {
			t.Fatalf("git checkout --detach: %v %s", err, detOut)
		}
		os.Remove(filepath.Join(e.fake, "koinon-calls"))
		if out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports}, "--base", "base"); err != nil {
			t.Fatalf("detached run failed: %v %s", err, out)
		}
		if !strings.Contains(e.read("koinon-calls"), "--item detached:"+head) {
			t.Fatalf("expected detached:<head> fallback, got:\n%s", e.read("koinon-calls"))
		}
		os.Remove(filepath.Join(e.fake, "koinon-calls"))
		if out, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reports, "PREFLIGHT_FIX_LOOP_ITEM=feat/custom-key"}, "--base", "base"); err != nil {
			t.Fatalf("override detached run failed: %v %s", err, out)
		}
		if !strings.Contains(e.read("koinon-calls"), "--item feat/custom-key") {
			t.Fatalf("expected PREFLIGHT_FIX_LOOP_ITEM override, got:\n%s", e.read("koinon-calls"))
		}

		// 8. Reused cached reject on an amended commit (identical tree, new head) is not recorded as a new round.
		reuseReports := t.TempDir()
		e.write(t, "answer-security.json", `{"result":"Finding.\nPAIR-FINDING: High `+head+` sec-bug\n\nVERDICT: REJECT","session_id":"synthetic","usage":{"input_tokens":10,"output_tokens":2},"modelUsage":{"example-review-model":{}},"total_cost_usd":0.01}`)
		e.write(t, "exit-security", "0")
		e.write(t, "verdict-code", "APPROVE")
		if _, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reuseReports}, "--base", "base"); err == nil {
			t.Fatal("expected initial reject")
		}
		if amendOut, err := exec.Command("git", "-c", "user.name=synthetic", "-c", "user.email=synthetic@example.invalid", "-c", "commit.gpgsign=false", "-C", repo, "commit", "--amend", "-q", "-m", "reworded same tree").CombinedOutput(); err != nil {
			t.Fatalf("git commit --amend: %v %s", err, amendOut)
		}
		newHeadOut, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").CombinedOutput()
		if err != nil {
			t.Fatalf("rev-parse new HEAD: %v %s", err, newHeadOut)
		}
		newHead := strings.TrimSpace(string(newHeadOut))
		if newHead == head {
			t.Fatal("expected amended commit to have a new head SHA")
		}
		os.Remove(filepath.Join(e.fake, "koinon-calls"))
		if _, err := e.run(t, repo, "preflight-run.sh", []string{"PREFLIGHT_REPORTS=" + reuseReports}, "--base", "base"); err == nil {
			t.Fatal("expected cached reject to still exit non-zero")
		}
		if strings.Contains(e.read("koinon-calls"), "fix-loop record") {
			t.Fatalf("cached reject reused from %s must not record on amended head %s:\n%s", head, newHead, e.read("koinon-calls"))
		}
	})
}

// No skill names main as a merge target: project branches are facts, not skill text
// (agents/skills/AGENTS.md, "Keep procedures portable"), and with Koinon's facts the release
// stops for the maintainer's merge (WDR 004, Decision 8; the chunk 04 definition of done). The
// gates are optional facts whose defaults keep a project's steps.
func TestMergeGatesAreOptInFacts(t *testing.T) {
	mainMerge := regexp.MustCompile(`(?i)\bmerge[^.]{0,80}\b(into|to) ` + "`?" + `main\b`)
	skills, _ := filepath.Glob(filepath.Join(root(t), "agents", "skills", "*", "SKILL.md"))
	for _, path := range skills {
		b, _ := os.ReadFile(path)
		if m := mainMerge.FindString(strings.Join(strings.Fields(string(b)), " ")); m != "" {
			t.Errorf("%s tells an agent to merge into main: %q", path, m)
		}
	}
	if mainMerge.FindString("Merge the promotion PR into main.") == "" {
		t.Fatal("the main-merge pattern missed its control")
	}
	catalog, err := library.Embedded("dev")
	if err != nil {
		t.Fatal(err)
	}
	defaults := map[string]map[string]string{"ship": {"Merge approval": "none"}, "release": {"Promotion merge": "the promotion policy"}}
	for _, item := range catalog.Items {
		for heading, want := range defaults[item.Name] {
			var found bool
			for _, field := range item.Facts.Fields {
				if field.Heading == heading {
					found = true
					if field.Required || field.Default == nil || *field.Default != want {
						t.Errorf("%s %q: required %v, default %v", item.Name, heading, field.Required, field.Default)
					}
				}
			}
			if !found {
				t.Errorf("%s has no %q fact", item.Name, heading)
			}
		}
	}
	for name, step := range map[string]string{"ship": "When the Merge approval fact names a board approval", "release": "When the Promotion merge fact names the maintainer"} {
		if !strings.Contains(strings.Join(strings.Fields(read(t, "agents/skills/"+name+"/SKILL.md")), " "), step) {
			t.Errorf("%s lacks the conditional step %q", name, step)
		}
	}
	for name, want := range map[string]string{".koinon/skills/ship.md": "## Merge approval\nA board approval", ".koinon/skills/release.md": "## Promotion merge\nThe maintainer merges",
		"scripts/setup-repo.sh": `{"context": "decision-citations"}, {"context": "preflight"}, {"context": "board-verdict"}'`} {
		if !strings.Contains(read(t, name), want) {
			t.Errorf("%s lacks %q", name, want)
		}
	}
}
