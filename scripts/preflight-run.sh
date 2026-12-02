#!/bin/sh
# Run each preflight lens once on the committed head, each in a fresh agent worker with no forge
# credential, and keep the reports (PDR 008, Decision 5; WDR 004, Decision 8).
#
# Usage: sh preflight-run.sh [--base REF], from the repository; the catalog item installs it as
# scripts/koinon-preflight-run.sh.
#
# The worker is `claude -p` for an author of any family. It has only the Read, Grep and Glob
# tools, loads no settings, auto-memory or instruction files and gets no forge or Koinon
# variable. It reads only its worktree: in the default permission mode, with no settings that
# allow more, Claude Code asks before a read outside the working directory, and a -p run has
# nobody to answer, so the read is denied; usage.json counts the denials; Claude Code still
# gives it the account's email address, so the author reads each report and removes an email
# address, a private path or a secret before the publish step posts it; in Koinon,
# scripts/preflight-publish.sh also refuses such a report. Codex's
# read-only sandbox can read outside the worktree, so a codex worker is not used.
#
# The lens policy is .koinon/preflight/lenses.md at the merge base with REF: each "## NAME"
# section is one enabled lens and its brief; a section with no text takes the brief of the
# standard lens of that name in agents/skills/preflight/SKILL.md at the same commit (Standard
# lenses), or, when the repository's copy has no such lens or no copy, from
# `koinon preflight brief NAME` of the installed release. The catalog ships this script to adopting projects as the setup item
# preflight-runner (#814). The change that adopts the preflight brings the
# first policy, so a base without one gives the head's. The base default is origin/develop; give
# the pull request's base branch with --base. Each worker runs in a detached worktree of the
# head, outside this checkout, with the change in .preflight/change.diff. The reports go to
# _preflight/HEAD/RUN/ in the main checkout, or to $PREFLIGHT_REPORTS/HEAD/RUN/; the run writes
# a .gitignore of "*" in its new RUN folder, so Git ignores its reports and nothing else.
# Exit status 0: every lens approves. 1: a lens rejects. 2: a lens failed or the run could not
# start.
set -eu
umask 077

die() {
	echo "preflight-run: $*" >&2
	exit 2
}

base=origin/develop
while [ $# -gt 0 ]; do
	case $1 in
	--base)
		[ $# -ge 2 ] || die "--base needs a ref"
		base=$2
		shift 2
		;;
	*) die "usage: $(basename "$0") [--base REF]" ;;
	esac
done
command -v jq >/dev/null || die "jq is required"
command -v claude >/dev/null || die "claude is not on PATH"

[ -z "$(git status --porcelain --untracked-files=no)" ] || die "commit your change first: the run reviews commits, not the working tree"
head=$(git rev-parse HEAD)
base_sha=$(git rev-parse --verify "$base^{commit}") || die "unknown base $base"
merge_base=$(git merge-base "$base_sha" "$head") || die "the head has no merge base with $base"
[ "$merge_base" != "$head" ] || die "the head is already in $base; give the pull request's base branch"
policy_path=.koinon/preflight/lenses.md
if git cat-file -e "$merge_base:$policy_path" 2>/dev/null; then
	policy_source="the base ($merge_base)"
	policy_commit=$merge_base
elif git cat-file -e "$head:$policy_path" 2>/dev/null; then
	policy_source="the head; the base has no lens policy (first adoption)"
	policy_commit=$head
else
	die "no lens policy at $policy_path"
fi
policy=$(git show "$policy_commit:$policy_path")
lenses=$(printf '%s\n' "$policy" | sed -n 's/^## \([a-z][a-z0-9-]*\)[[:space:]]*$/\1/p')
[ -n "$lenses" ] || die "the lens policy has no '## NAME' section"
skill_path=agents/skills/preflight/SKILL.md
# brief_of LENS prints the lens's brief: its section's text, or, when the section has no text,
# the standard lens of that name in the repository's preflight skill at the policy's commit,
# or, when that copy has none, from the installed release (WDR 004, Decision 8, the wording
# lens, the agents' design; #814). A lens with none of these stops the run.
brief_of() {
	text=$(printf '%s\n' "$policy" | awk -v lens="$1" '
		/^## / { on = ($2 == lens); next }
		on { print }')
	if [ -z "$(printf '%s' "$text" | tr -d '[:space:]')" ]; then
		if git cat-file -e "$policy_commit:$skill_path" 2>/dev/null; then
			text=$(git show "$policy_commit:$skill_path" | awk -v lens="$1" '
				/^## / { std = ($0 ~ /^## Standard lenses[[:space:]]*$/); on = 0; next }
				std && /^### / { on = ($2 == lens); next }
				on { print }')
		fi
		if [ -z "$(printf '%s' "$text" | tr -d '[:space:]')" ] && command -v koinon >/dev/null; then
			text=$(koinon preflight brief "$1" 2>/dev/null) || text=
		fi
	fi
	printf '%s\n' "$text"
}
for lens in $lenses; do
	[ -n "$(brief_of "$lens" | tr -d '[:space:]')" ] ||
		die "the lens $lens has no text in $policy_path, and no standard lens $lens in $skill_path at $policy_commit or from koinon preflight brief"
done

reports=${PREFLIGHT_REPORTS:-}
if [ -z "$reports" ]; then
	common=$(git rev-parse --path-format=absolute --git-common-dir)
	reports=$(dirname "$common")/_preflight
fi
run=$(date -u +%Y%m%dT%H%M%SZ)-$(printf '%010d' "$$")
mkdir -p "$reports/$head/$run"
out=$(cd "$reports/$head/$run" && pwd -P)
# The run folder is new, so this .gitignore replaces nothing and hides only this run's reports.
printf '*\n' >"$out/.gitignore"
work=$(mktemp -d "${TMPDIR:-/tmp}/preflight.XXXXXX")
work=$(cd "$work" && pwd -P)
cleanup() {
	git worktree remove --force "$work/head" >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 130' INT TERM
git worktree add --quiet --detach "$work/head" "$head" || die "cannot make the frozen worktree"
mkdir "$work/no-forge" "$work/head/.preflight"
# The worker reads the change from these files. The person's diff settings do not shape them.
git diff --no-ext-diff --no-color --no-textconv --src-prefix=a/ --dst-prefix=b/ "$merge_base...$head" >"$work/head/.preflight/change.diff"
git log --no-color --format='%H %s' "$merge_base..$head" >"$work/head/.preflight/commits.txt"

echo "preflight-run: head $head, base $base ($merge_base), lens policy from $policy_source"
echo "preflight-run: reports in $out"
# A JSON error may accompany either exit status. Keep its bounded display text separate
# from the normalized error used to tell whether all lenses encountered the same error.
worker_error() {
	jq -cs '
		select(length == 1) | .[0] | select(type == "object" and .is_error == true)
		| (.api_error_status | try tonumber catch null
			| if type == "number" and . >= 100 and . <= 599 and . == floor then . else null end) as $http
		| {api: (.terminal_reason == "api_error" or $http != null), http: $http,
		   message: (.result | if type == "string"
			then gsub("[[:cntrl:][:space:]]+"; " ") | sub("^ "; "") | sub(" $"; "")
			else "" end)}
	' "$1"
}

worker_error_reason() {
	jq -r '
		(if .api then "Claude API error" +
			(if .http == null then "" else " (HTTP \(.http))" end)
		 else "Claude worker error" end)
	'
}

status=0
results=
failures=
common_error=
common_reason=
all_same_api=true
lens_count=0
for lens in $lenses; do
	lens_count=$((lens_count + 1))
	brief=$(brief_of "$lens")
	prompt=$out/$lens.prompt.md
	cat >"$prompt" <<EOF
You are the $lens lens of a preflight review. This is an author check before a pull request.
Work in the current directory, a detached worktree of head $head.
The change, \`git diff $merge_base...$head\`, is in .preflight/change.diff, and its commits are in
.preflight/commits.txt. Review it and the code and docs that it affects.

$brief

Write your report in Markdown: each finding with its file and line, its failure and its
evidence. Immediately before the verdict, put one line per finding with its severity, the
full first head SHA and a short slug, in this format:
PAIR-FINDING: SEVERITY FIRST-HEAD-SHA SHORT-ID
Use High, Medium, Low, or unknown for severity. Use $head for a finding first seen
in this review. If there are zero findings, write PAIR-FINDINGS: none instead.
End the report with exactly one last line, either
VERDICT: APPROVE
or
VERDICT: REJECT
EOF
	report=$out/$lens.md
	usage=$out/$lens.usage.json
	raw=$out/$lens.raw
	set +e
	(
		cd "$work/head" &&
			env -u GH_TOKEN -u GITHUB_TOKEN -u GH_ENTERPRISE_TOKEN -u GITHUB_ENTERPRISE_TOKEN \
				-u SSH_AUTH_SOCK -u KOINON_LAUNCH_ID -u KOINON_STATE_DIR -u KOINON_DAEMON_ADDRESS \
				-u CLAUDECODE -u CLAUDE_CODE_SESSION_ID -u CLAUDE_CODE_ENTRYPOINT \
				GH_CONFIG_DIR="$work/no-forge" GIT_TERMINAL_PROMPT=0 GIT_ASKPASS=/bin/false \
				CLAUDE_CODE_DISABLE_AUTO_MEMORY=1 CLAUDE_CODE_DISABLE_CLAUDE_MDS=1 \
				claude -p --output-format json --no-session-persistence --strict-mcp-config \
				--setting-sources "" --disable-slash-commands --tools "Read,Grep,Glob" \
				--permission-mode default <"$prompt" >"$raw"
	)
	worker=$?
	set -e
	reason=
	local_reason=
	recorded_error=null
	error=$(worker_error "$raw" 2>/dev/null) || error=
	if [ -n "$error" ]; then
		# Old publishers also read .reason, so only the classification goes there.
		recorded_error=$(printf '%s' "$error" | jq -c '.message |= (if length > 240 then .[:240] + "…" else . end)')
		reason=$(printf '%s' "$error" | worker_error_reason)
		message=$(printf '%s' "$recorded_error" | jq -r .message)
		local_reason="$reason${message:+. $message}"
		if [ "$(printf '%s' "$error" | jq -r .api)" = true ]; then
			if [ -z "$common_error" ]; then
				common_error=$error
				common_reason=$local_reason
			elif [ "$common_error" != "$error" ]; then
				all_same_api=false
			fi
		else
			all_same_api=false
		fi
	elif [ "$worker" -ne 0 ]; then
		all_same_api=false
		reason="the claude worker exited with status $worker"
	else
		all_same_api=false
		jq -r '.result // empty' "$raw" >"$report" 2>/dev/null || reason="the claude worker's answer is not JSON"
		jq '{event_key: (.session_id // "unknown"), usage: (.usage // "unknown"), cost_usd: (.total_cost_usd // "unknown"),
			denied_reads: ((.permission_denials // []) | length)}' \
			"$raw" >"$usage" 2>/dev/null || echo '{"usage": "unknown"}' >"$usage"
	fi
	verdict=failed
	if [ -z "$reason" ]; then
		last=$(grep -v '^[[:space:]]*$' "$report" | tail -n 1 | tr -d '\r' | sed 's/[[:space:]]*$//')
		case $last in
		"VERDICT: APPROVE") verdict=approve ;;
		"VERDICT: REJECT") verdict=reject ;;
		*) reason="the report has no last VERDICT line" ;;
		esac
	fi
	case $verdict in
	approve) echo "preflight-run: $lens approves" ;;
	reject)
		echo "preflight-run: $lens rejects; read $report"
		[ "$status" -eq 2 ] || status=1
		;;
	failed)
		failures="${failures}preflight-run: $lens failed: ${local_reason:-$reason}
"
		status=2
		;;
	esac
	model=unknown
	findings=
	if [ "$verdict" != failed ]; then
		model=$(jq -r '.modelUsage | if type == "object" and length == 1 then keys[0] else "unknown" end' "$raw")
		# Use the contiguous metadata next to the verdict. The earlier report can quote any text.
		findings=$(awk '
			{ sub(/\r$/, "") }
			/^PAIR-FINDING: / { rows = rows substr($0, 15) "\n"; next }
			/^PAIR-FINDINGS: none$/ { rows = rows "none\n"; next }
			/^[[:space:]]*$/ { next }
			/^VERDICT: / { result = rows }
			{ rows = "" }
			END { printf "%s", result }
		' "$report")
	fi
	results="$results$(jq -cn --arg lens "$lens" --arg verdict "$verdict" --arg reason "$reason" \
		--arg model "$model" --arg findings "$findings" --argjson worker_error "$recorded_error" '
		{lens: $lens, verdict: $verdict, reason: $reason, model: $model,
		 findings: (if $findings == "" then null elif $findings == "none" then []
		   else $findings | split("\n") end)}
		+ (if $worker_error == null then {} else {worker_error: $worker_error} end)
	')
"
done

if [ "$all_same_api" = true ] && [ -n "$common_error" ]; then
	printf 'preflight-run: None of the %s lenses reviewed the head. %s\n' "$lens_count" "$common_reason" >&2
else
	printf '%s' "$failures" >&2
fi

printf '%s' "$results" | jq -s --arg head "$head" --arg base "$base" --arg merge_base "$merge_base" --arg run "$run" \
	--arg policy "$policy_source" --argjson status "$status" \
	'{head: $head, base: $base, merge_base: $merge_base, run: $run, family: "claude", policy: $policy,
	  approved: ($status == 0), lenses: .}' >"$out/result.json"
echo "preflight-run: result $out/result.json"
exit "$status"
