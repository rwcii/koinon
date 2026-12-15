#!/bin/sh
# Run the repository's preflight review lenses. When the Review reuse fact in
# .koinon/skills/preflight.md (read at the policy commit) is "on" (default "off"), keep the
# first complete review of the committed content and write a receipt for the head; otherwise
# run every lens fresh. Each lens that runs uses a fresh worker without forge credentials
# (PDR 008, Decision 5; WDR 004, Decision 8).
#
# Usage: sh preflight-run.sh [--base REF] [--verify-result RESULT.json], from the repository; the catalog item installs it as
# scripts/koinon-preflight-run.sh. --verify-result checks a saved receipt's head, base, content
# digest, and cached lens manifests without running workers.
#
# The worker is `claude -p` for an author of any family. It has only the Read, Grep and Glob
# tools, loads no settings, auto-memory or instruction files and gets no forge or Koinon
# variable. It reads only its worktree: in the default permission mode, with no settings that
# allow more, Claude Code asks before a read outside the working directory, and a -p run has
# nobody to answer, so the read is denied; usage.json counts the denials; Claude Code still
# gives it the account's email address, so if a report contains an email address, a private path
# or a secret, leave LENS.md intact (editing it breaks receipt verification) and write a
# redacted sibling copy LENS.public.md; in Koinon, scripts/preflight-publish.sh also refuses a
# report that fails the privacy check. Codex's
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
# a .gitignore of "*" in its new run folder and content folder to keep reports out of Git.
# PREFLIGHT_MODEL selects the Claude model, with opus as the default.
# Before spawning workers (skipped for --verify-result), the runner checks `koinon fix-loop status`
# for the canonical git-common-dir and item key (PREFLIGHT_FIX_LOOP_ITEM, current branch name, or
# head-scoped detached:<head>); a confirmed paused item exits 2, while an absent CLI or unreachable
# daemon warns to stderr and proceeds. After the run, newly evaluated lenses are recorded via
# `koinon fix-loop record` (plus aggregate `preflight` pass on exit 0; WDR 003, Decision 6).
# Exit status 0: every lens approves. 1: a lens rejects. 2: a lens failed, the item is paused in a
# fix loop, or the run could not start.
set -eu
umask 077

die() {
	echo "preflight-run: $*" >&2
	exit 2
}

base=origin/develop
verify=
while [ $# -gt 0 ]; do
	case $1 in
	--base)
		[ $# -ge 2 ] || die "--base needs a ref"
		base=$2
		shift 2
		;;
	--verify-result)
		[ $# -ge 2 ] || die "--verify-result needs a result file"
		verify=$2
		shift 2
		;;
	*) die "usage: $(basename "$0") [--base REF] [--verify-result RESULT.json]" ;;
	esac
done
command -v jq >/dev/null || die "jq is required"
if [ -z "$verify" ]; then
	command -v claude >/dev/null || die "claude is not on PATH"
fi
worker_limit=${PREFLIGHT_WORKER_TIMEOUT_SECONDS:-1800}
case "$worker_limit" in
''|*[!0-9]*) die "PREFLIGHT_WORKER_TIMEOUT_SECONDS must be a positive integer" ;;
esac
[ "$worker_limit" -gt 0 ] 2>/dev/null || die "PREFLIGHT_WORKER_TIMEOUT_SECONDS must be a positive integer"
if command -v perl >/dev/null; then
	worker_timer=perl
elif command -v timeout >/dev/null; then
	worker_timer=timeout
elif command -v gtimeout >/dev/null; then
	worker_timer=gtimeout
else
	die "Perl or coreutils timeout is required for the worker deadline"
fi

if [ -z "$verify" ]; then
	[ -z "$(git status --porcelain --untracked-files=no)" ] || die "commit your change first: the run reviews commits, not the working tree"
	head=$(git rev-parse HEAD)
else
	head=$(jq -er '.head | select(test("^[0-9a-f]{40}$"))' "$verify") || die "invalid receipt head"
fi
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
facts_path=.koinon/skills/preflight.md
read_reuse_setting() {
	commit=$1
	git cat-file -e "$commit:$facts_path" 2>/dev/null || return 1
	git show "$commit:$facts_path" | awk '
		/^## Review reuse[[:space:]]*$/ { found = 1; on = 1; next }
		/^## / { on = 0; next }
		on { print }
		END { exit(found ? 0 : 1) }'
}
review_reuse=off
if reuse_raw=$(read_reuse_setting "$policy_commit"); then
	reuse_val=$(printf '%s' "$reuse_raw" | tr '[:upper:]' '[:lower:]' | tr -d '[:space:]')
	case "$reuse_val" in
	""|off) review_reuse=off ;;
	on) review_reuse=on ;;
	*) die "Review reuse in $facts_path must be on or off" ;;
	esac
elif [ "$policy_commit" != "$head" ] &&
	git cat-file -e "$policy_commit:scripts/preflight-publish.sh" 2>/dev/null &&
	git cat-file -e "$policy_commit:go.mod" 2>/dev/null &&
	git show "$policy_commit:go.mod" | grep -Eq '^module github\.com/rwcii/koinon[[:space:]]*$'; then
	# Koinon's legacy base predates the Review reuse heading; keep Koinon's approved
	# receipt path at bootstrap using base-side evidence only (#917).
	review_reuse=on
fi
sanitize_fl_token() {
	printf '%s' "$1" | LC_ALL=C tr -c 'A-Za-z0-9._/:,#@+-' '_' | cut -c 1-"$2"
}
fl_repo=
fl_item=
fl_daemon_ok=false
if [ -z "$verify" ]; then
	fl_repo=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null || true)
	if [ -n "${PREFLIGHT_FIX_LOOP_ITEM:-}" ]; then
		fl_item_raw=$PREFLIGHT_FIX_LOOP_ITEM
	elif fl_ref=$(git symbolic-ref -q HEAD 2>/dev/null) && [ -n "$fl_ref" ]; then
		fl_item_raw=${fl_ref#refs/heads/}
	else
		fl_item_raw="detached:$head"
	fi
	fl_item=$(printf '%s' "$fl_item_raw" | tr -d '\r\n' | cut -c 1-256)
	if [ -n "$fl_repo" ] && [ -n "$fl_item" ]; then
		if ! command -v koinon >/dev/null 2>&1; then
			printf 'preflight-run: warning: koinon CLI not found; proceeding without fix-loop pause check\n' >&2
		elif fl_json=$(koinon fix-loop status --repo "$fl_repo" --item "$fl_item" 2>/dev/null) &&
			fl_paused=$(printf '%s' "$fl_json" | jq -er 'if (.ok == true) then (if (.fix_loop.item.paused == true) then "true" else "false" end) else error("not ok") end' 2>/dev/null); then
			fl_daemon_ok=true
			if [ "$fl_paused" = "true" ]; then
				fl_streak=$(printf '%s' "$fl_json" | jq -r '.fix_loop.item.streak // 0')
				fl_src=$(printf '%s' "$fl_json" | jq -r '.fix_loop.item.last_source // "unknown"')
				fl_rep=$(printf '%s' "$fl_json" | jq -r '(.fix_loop.item.repeated_files // []) | length')
				fl_heads=$(printf '%s' "$fl_json" | jq -r '(.fix_loop.item.blocked_heads // []) | map(.[0:8]) | join(", ")')
				die "fix-loop pause active for $fl_item (round $fl_streak blocked; heads: $fl_heads; last: $fl_src; repeated_files: $fl_rep). Open a decision for maintainer release via /dashboard/attention or POST /v1/maintainer/fix-loop-release; read-only --verify-result stays unlocked."
			fi
		else
			printf 'preflight-run: warning: koinon fix-loop status unavailable; proceeding without fix-loop pause check\n' >&2
		fi
	fi
fi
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

# Resolve links component by component inside the frozen checkout, without opening target files.
# A link can change what a later parent-directory component means.
check_links() {
	find "$1" -type l -exec /bin/sh -c '
		root=$1
		shift
		unsafe() {
			name=$(printf "%s" "${link#"$root"/}" | LC_ALL=C tr -c "[:print:]" "?")
			printf "preflight-run: symbolic link %s resolves outside the frozen worktree or cannot be resolved\n" "$name" >&2
			exit 1
		}
		for link do
			current=$root
			remaining=${link#"$root"/}
			hops=0
			while [ -n "$remaining" ]; do
				part=${remaining%%/*}
				case "$remaining" in */*) remaining=${remaining#*/} ;; *) remaining= ;; esac
				case "$part" in
				""|.) continue ;;
				..) [ "$current" != "$root" ] || unsafe
					current=${current%/*}
					continue ;;
				esac
				candidate=$current/$part
				if [ ! -L "$candidate" ]; then
					current=$candidate
					continue
				fi
				hops=$((hops + 1))
				[ "$hops" -le 40 ] || unsafe
				target=$(readlink "$candidate" && printf .) || unsafe
				target=${target%.}
				target=${target%?} # remove the newline that readlink writes
				case "$target" in
				"$root"|"$root"/*) current=$root; target=${target#"$root"} ;;
				/*) unsafe ;;
				esac
				remaining=$target/$remaining
			done
		done
	' sh "$1" {} +
}

# A dedicated child group lets a deadline stop the worker and its descendants. The Perl path
# works without GNU timeout. Its marker distinguishes the deadline from any ordinary exit.
run_worker() {
	deadline_marker=$1
	shift
	if [ "$worker_timer" != perl ]; then
		"$worker_timer" -k 2 "$worker_limit" "$@"
		return $?
	fi
	perl -MPOSIX=WNOHANG,setpgid -MTime::HiRes=clock_gettime,CLOCK_MONOTONIC,sleep -e '
		my ($seconds, $marker, @command) = @ARGV;
		my $interrupted = 0;
		$SIG{INT} = sub { $interrupted = 2 };
		$SIG{TERM} = sub { $interrupted = 15 };
		my $pid = fork();
		defined $pid or die "cannot fork preflight worker: $!";
		if ($pid == 0) {
			defined setpgid(0, 0) or die "cannot isolate preflight worker: $!";
			exec @command;
			die "cannot start preflight worker: $!";
		}
		my $deadline = clock_gettime(CLOCK_MONOTONIC) + $seconds;
		while (!$interrupted) {
			my $result = waitpid($pid, WNOHANG);
			if ($result == $pid) {
				exit (($? & 127) ? 128 + ($? & 127) : $? >> 8);
			}
			next if $result == -1 && $!{EINTR};
			$result >= 0 or die "cannot check preflight worker: $!";
			my $left = $deadline - clock_gettime(CLOCK_MONOTONIC);
			last if $left <= 0;
			sleep($left < 0.05 ? $left : 0.05);
		}
		# The child is still ours to reap. Its PID cannot identify an unrelated process here.
		kill "KILL", -$pid, $pid;
		waitpid($pid, 0);
		exit 128 + $interrupted if $interrupted;
		open my $out, ">", $marker or die "cannot record preflight deadline: $!";
		close $out or die "cannot close preflight deadline: $!";
		exit 124;
	' "$worker_limit" "$deadline_marker" "$@"
}

reports=${PREFLIGHT_REPORTS:-}
common=$(git rev-parse --path-format=absolute --git-common-dir)
if [ -z "$reports" ]; then
	reports=$(dirname "$common")/_preflight
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/preflight.XXXXXX")
work=$(cd "$work" && pwd -P)
stage=
cleanup() {
	if [ -d "$work/head" ]; then
		git worktree remove --force "$work/head" >/dev/null 2>&1 || true
	fi
	rm -rf "$work"
	[ -z "$stage" ] || rm -rf "$stage"
}
trap cleanup EXIT
trap 'exit 130' INT TERM
git diff --no-ext-diff --no-color --no-textconv --src-prefix=a/ --dst-prefix=b/ \
	"$merge_base" "$head" -- >"$work/change.diff"
file_digest() {
	git hash-object --no-filters -- "$1"
}
normalize_repository() {
	raw=$1
	url=$raw
	while [ "${url%/}" != "$url" ]; do url=${url%/}; done
	case "$url" in
	*.git) url=${url%.git} ;;
	esac
	lower=$(printf '%s' "$url" | tr '[:upper:]' '[:lower:]')
	rest=
	case "$lower" in
	https://github.com/*/*) rest=${lower#https://github.com/} ;;
	ssh://git@github.com/*/*) rest=${lower#ssh://git@github.com/} ;;
	ssh://git@github.com:22/*/*) rest=${lower#ssh://git@github.com:22/} ;;
	git@github.com:*/*) rest=${lower#git@github.com:} ;;
	esac
	case "$rest" in
	*/*)
		case "$rest" in
		*/*/*) printf 'raw:%s' "$raw" ;;
		*) printf 'github:%s' "$rest" ;;
		esac
		;;
	*) printf 'raw:%s' "$raw" ;;
	esac
}
repository=$(normalize_repository "$(git config --get remote.origin.url || printf '%s' "$common")")
head_tree=$(git rev-parse "$head^{tree}")
base_tree=$(git rev-parse "$merge_base^{tree}")
diff_hash=$(file_digest "$work/change.diff")
content_digest=$(
	{
		printf '%s\0' "$repository" "$head_tree" "$base_tree" "$diff_hash" "$policy"
		for lens in $lenses; do
			printf '%s\0' "$lens" "$(brief_of "$lens")"
		done
	} | git hash-object --stdin
)
artifact_manifest() {
	location=$1
	report_digest=$(file_digest "$location/report.md") || return 1
	usage_digest=$(file_digest "$location/usage.json") || return 1
	lens_digest=$(file_digest "$location/lens.json") || return 1
	source_digest=$(file_digest "$location/source.json") || return 1
	jq -cn --arg report "$report_digest" --arg usage "$usage_digest" \
		--arg lens "$lens_digest" --arg source "$source_digest" \
		'{report: $report, usage: $usage, lens: $lens, source: $source}'
}

receipt_source() {
	jq -c --slurpfile manifest "$1/manifest.json" '. + {digests: $manifest[0]}' "$1/source.json"
}

if [ -n "$verify" ]; then
	dir=$(dirname "$verify")
	key=$(jq -er --arg head "$head" --arg base "$merge_base" --arg content "$content_digest" '
		select(.schema == 1 and .head == $head and .merge_base == $base and .content_digest == $content and
			(.review_content | type == "string") and (.review_content | test("^[0-9a-f]{40}$"))) |
		.review_content
	' "$verify" 2>/dev/null) || die "receipt does not match the current review content"
	cache=$reports/content-v1/$key
	verified=
	verified_sources=
	for lens in $lenses; do
		row=$(jq -ce --arg lens "$lens" '
			[.lenses[] | select(.lens == $lens)] | if length == 1 then .[0] else empty end
		' "$verify" 2>/dev/null) || die "receipt is missing $lens"
		verdict=$(printf '%s' "$row" | jq -r '.verdict // ""')
		if [ "$verdict" = failed ]; then
			verified="$verified$row
"
			continue
		fi
		saved=$cache/$lens
		[ -f "$saved/manifest.json" ] || die "no completed $lens evidence for this review content"
		[ "$(artifact_manifest "$saved")" = "$(cat "$saved/manifest.json")" ] ||
			die "saved $lens evidence has changed"
		jq -e --arg content "$content_digest" '.content_digest == $content' "$saved/source.json" >/dev/null ||
			die "saved $lens evidence does not match the current review content"
		[ "$(file_digest "$dir/$lens.md")" = "$(file_digest "$saved/report.md")" ] &&
			[ "$(file_digest "$dir/$lens.usage.json")" = "$(file_digest "$saved/usage.json")" ] ||
			die "receipt $lens evidence has changed"
		verified="$verified$(cat "$saved/lens.json")
"
		verified_sources="$verified_sources$(receipt_source "$saved")
"
	done
	printf '%s' "$verified" | jq -es --slurpfile receipt "$verify" '
		all(.[]; .verdict == "approve" or .verdict == "reject" or .verdict == "failed") and
		(. == $receipt[0].lenses) and
		(all(.[]; .verdict == "approve") == $receipt[0].approved)
	' >/dev/null || die "receipt verdicts do not match the completed review"
	printf '%s' "$verified_sources" | jq -es --slurpfile receipt "$verify" '
		. == $receipt[0].sources
	' >/dev/null || die "receipt sources do not match the completed review"
	exit 0
fi

model=${PREFLIGHT_MODEL:-opus}
runner_hash=$(file_digest "$0")
# Review identity covers only what WDR 004 Decision 8 (#917) names: repository, code, base,
# diff, check rules (content_digest), runner version (runner_hash), and model.
key=$(
	printf '%s\0' "$content_digest" "$runner_hash" "$model" |
		git hash-object --stdin
)
cache=
if [ "$review_reuse" = on ]; then
	cache=$reports/content-v1/$key
	mkdir -p "$cache"
	exec 9>"$cache/lock"
	if command -v flock >/dev/null; then
		flock 9 || die "cannot lock review evidence"
	elif command -v perl >/dev/null; then
		perl -e 'open my $lock, ">&=9" or die $!; flock $lock, 2 or die $!' ||
			die "cannot lock review evidence"
	else
		die "flock or Perl is required to lock review evidence"
	fi
	[ -e "$cache/.gitignore" ] || printf '*\n' >"$cache/.gitignore"
fi
run=$(date -u +%Y%m%dT%H%M%SZ)-$(printf '%010d' "$$")
mkdir -p "$reports/$head/$run"
out=$(cd "$reports/$head/$run" && pwd -P)
# The run folder is new, so this .gitignore replaces nothing and hides only this run's reports.
printf '*\n' >"$out/.gitignore"
git worktree add --quiet --detach "$work/head" "$head" || die "cannot make the frozen worktree"
check_links "$work/head" || die "a link in the frozen worktree could not be kept within it"
mkdir "$work/no-forge" "$work/head/.preflight"
# The worker reads the change from these files. The person's diff settings do not shape them.
cp "$work/change.diff" "$work/head/.preflight/change.diff"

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
sources=
common_error=
common_reason=
all_same_api=true
lens_count=0
for lens in $lenses; do
	lens_count=$((lens_count + 1))
	saved=
	if [ "$review_reuse" = on ]; then
		saved=$cache/$lens
		if [ -d "$saved" ]; then
			[ "$(artifact_manifest "$saved")" = "$(cat "$saved/manifest.json")" ] ||
				die "saved $lens evidence has changed"
			cp "$saved/report.md" "$out/$lens.md"
			cp "$saved/usage.json" "$out/$lens.usage.json"
			row=$(cat "$saved/lens.json")
			results="$results$row
"
			sources="$sources$(receipt_source "$saved")
"
			if [ "$(printf '%s' "$row" | jq -r .verdict)" = reject ] && [ "$status" -ne 2 ]; then
				status=1
			fi
			all_same_api=false
			echo "preflight-run: kept completed $lens review"
			continue
		fi
	fi
	brief=$(brief_of "$lens")
	prompt=$out/$lens.prompt.md
	cat >"$prompt" <<EOF
You are the $lens lens of a preflight review. This is an author check before a pull request.
Work in the current directory, a frozen checkout of the candidate tree.
Review .preflight/change.diff and the code and docs that it affects.

$brief

Write your report in Markdown: each finding with its file and line, its failure and its
evidence. Immediately before the verdict, put one line per finding with its severity, the
first head and a short slug, in this format:
PAIR-FINDING: SEVERITY FIRST-REVIEW-HEAD SHORT-ID
Use High, Medium, Low, or unknown for severity. Keep a known first-head SHA when evidence
identifies it. Use the literal FIRST-REVIEW-HEAD for a new finding.
If there are zero findings, write PAIR-FINDINGS: none instead.
End the report with exactly one last line, either
VERDICT: APPROVE
or
VERDICT: REJECT
EOF
	report=$out/$lens.md
	usage=$out/$lens.usage.json
	raw=$out/$lens.raw
	timeout_flag=$out/$lens.timeout
	worker_started=$(date +%s)
	set +e
	(
		cd "$work/head" &&
			run_worker "$timeout_flag" env -u GH_TOKEN -u GITHUB_TOKEN -u GH_ENTERPRISE_TOKEN -u GITHUB_ENTERPRISE_TOKEN \
				-u SSH_AUTH_SOCK -u KOINON_LAUNCH_ID -u KOINON_STATE_DIR -u KOINON_DAEMON_ADDRESS \
				-u CLAUDECODE -u CLAUDE_CODE_SESSION_ID -u CLAUDE_CODE_ENTRYPOINT \
				GH_CONFIG_DIR="$work/no-forge" GIT_TERMINAL_PROMPT=0 GIT_ASKPASS=/bin/false \
				CLAUDE_CODE_DISABLE_AUTO_MEMORY=1 CLAUDE_CODE_DISABLE_CLAUDE_MDS=1 \
				claude -p --output-format json --no-session-persistence --strict-mcp-config \
				--setting-sources "" --disable-slash-commands --tools "Read,Grep,Glob" \
				--model "$model" --permission-mode default <"$prompt" >"$raw"
	) 9>&-
	worker=$?
	set -e
	worker_elapsed=$(($(date +%s) - worker_started))
	reason=
	local_reason=
	recorded_error=null
	error=$(worker_error "$raw" 2>/dev/null) || error=
	if [ -f "$timeout_flag" ] || { [ "$worker_timer" != perl ] && { [ "$worker" -eq 124 ] || { [ "$worker" -eq 137 ] && [ "$worker_elapsed" -ge "$worker_limit" ]; }; }; }; then
		reason="the claude worker timed out (limit ${worker_limit}s)"
		all_same_api=false
	elif [ -n "$error" ]; then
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
	elif [ "$worker" -eq 137 ]; then
		all_same_api=false
		reason="the claude worker was killed by SIGKILL (status 137; cause unknown)"
	elif [ "$worker" -ne 0 ]; then
		all_same_api=false
		reason="the claude worker exited with status $worker"
	else
		all_same_api=false
		jq -r '.result // empty' "$raw" >"$report" 2>/dev/null || reason="the claude worker's answer is not JSON"
		if [ -z "$reason" ]; then
			sed "s/^\(PAIR-FINDING: [^ ]*\) FIRST-REVIEW-HEAD /\1 $head /" "$report" >"$report.stamped"
			mv "$report.stamped" "$report"
		fi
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
		printf 'preflight-run: %s failed: %s\n' "$lens" "${local_reason:-$reason}" >&2
		status=2
		;;
	esac
	models='[]'
	findings=
	if [ "$verdict" != failed ]; then
		models=$(jq -cs 'if length == 1 and (.[0].modelUsage | type) == "object"
			then .[0].modelUsage | keys else [] end' "$raw")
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
	row=$(jq -cn --arg lens "$lens" --arg verdict "$verdict" --arg reason "$reason" \
		--argjson models "$models" --arg findings "$findings" --argjson worker_error "$recorded_error" '
		{lens: $lens, verdict: $verdict, reason: $reason,
		 model: ($models | if length == 1 then .[0] else "unknown" end), observed_models: $models,
		 findings: (if $findings == "" then null elif $findings == "none" then []
		   else $findings | split("\n") end)}
		+ (if $worker_error == null then {} else {worker_error: $worker_error} end)
	')
	if [ "$review_reuse" = on ] && [ "$verdict" != failed ]; then
		stage=$(mktemp -d "$cache/.lens.XXXXXX")
		cp "$report" "$stage/report.md"
		cp "$usage" "$stage/usage.json"
		printf '%s\n' "$row" >"$stage/lens.json"
		source=$(jq -cn --arg lens "$lens" --arg head "$head" --arg run "$run" --arg content "$content_digest" \
			'{lens: $lens, head: $head, run: $run, content_digest: $content}')
		printf '%s\n' "$source" >"$stage/source.json"
		artifact_manifest "$stage" >"$stage/manifest.json"
		mv "$stage" "$saved"
		stage=
		sources="$sources$(receipt_source "$saved")
"
	fi
	results="$results$row
"
done

if [ "$all_same_api" = true ] && [ -n "$common_error" ]; then
	printf 'preflight-run: None of the %s lenses reviewed the head. %s\n' "$lens_count" "$common_reason" >&2
fi

if [ "$review_reuse" = on ]; then
	printf '%s' "$results" | jq -s --arg head "$head" --arg base "$base" --arg merge_base "$merge_base" --arg run "$run" \
		--arg policy "$policy_source" --argjson status "$status" --arg key "$key" --arg content "$content_digest" \
		--arg sources "$sources" \
		'{schema: 1, review_content: $key, content_digest: $content, head: $head, base: $base, merge_base: $merge_base,
		  run: $run, family: "claude", policy: $policy, approved: ($status == 0), lenses: .,
		  sources: ($sources | split("\n") | map(select(length > 0) | fromjson))}' >"$out/result.tmp"
else
	printf '%s' "$results" | jq -s --arg head "$head" --arg base "$base" --arg merge_base "$merge_base" --arg run "$run" \
		--arg policy "$policy_source" --argjson status "$status" \
		'{head: $head, base: $base, merge_base: $merge_base,
		  run: $run, family: "claude", policy: $policy, approved: ($status == 0), lenses: .}' >"$out/result.tmp"
fi
mv "$out/result.tmp" "$out/result.json"
echo "preflight-run: result $out/result.json"
if [ -z "$verify" ] && [ "$fl_daemon_ok" = true ] && [ -n "$fl_repo" ] && [ -n "$fl_item" ]; then
	fl_files=$(git diff -z --name-only "$merge_base" "$head" 2>/dev/null | jq -Rr -s 'split("\u0000") | map(select(length > 0 and length <= 256 and (contains(",") | not) and (test("[\r\n]") | not))) | .[0:128] | join(",")' || true)
	fl_rec_warned=false
	record_fl() {
		if ! koinon fix-loop record --repo "$fl_repo" --item "$fl_item" --head "$head" "$@" >/dev/null 2>&1; then
			if [ "$fl_rec_warned" = false ]; then
				fl_rec_warned=true
				printf 'preflight-run: warning: koinon fix-loop record failed; continuing\n' >&2
			fi
		fi
	}
	fl_rows=$(jq -r --arg head "$head" '
		((.sources // []) | map({key: .lens, value: .head}) | from_entries) as $src_heads
		| (.lenses // [])
		| map(select(($src_heads[.lens] // $head) == $head))
		| sort_by(if .verdict == "reject" then 0 elif .verdict == "approve" then 1 else 2 end)
		| .[]
		| [
			.lens,
			.verdict,
			(if .verdict == "reject" then
				([(.findings // [])[] | select(type == "string") | ascii_downcase]
				 | if any(startswith("high ")) then "high"
				   elif any(startswith("medium ")) then "medium"
				   elif length > 0 and all(startswith("low ")) then "low"
				   else "unknown" end)
			 else "" end),
			((.reason // "") | gsub("[\u001f\r\n]"; " "))
		  ] | join("\u001f")' "$out/result.json" 2>/dev/null || true)
	if [ -n "$fl_rows" ]; then
		fl_sep=$(printf '\037')
		printf '%s\n' "$fl_rows" | while IFS=$fl_sep read -r fl_lens fl_verdict fl_sev fl_reason; do
			[ -n "$fl_lens" ] || continue
			fl_src=$(sanitize_fl_token "preflight:$fl_lens" 128)
			case "$fl_verdict" in
			approve)
				record_fl --source "$fl_src" --verdict pass --files "$fl_files"
				;;
			reject)
				fl_sum=$(printf 'preflight:%s rejected (%s)' "$fl_lens" "$fl_sev" | cut -c 1-512)
				record_fl --source "$fl_src" --verdict reject --severity "$fl_sev" --summary "$fl_sum" --files "$fl_files"
				;;
			*)
				fl_sum=$(printf 'preflight:%s %s' "$fl_lens" "${fl_reason:-worker error}" | cut -c 1-512)
				record_fl --source "$fl_src" --verdict infra_error --summary "$fl_sum" --files "$fl_files"
				;;
			esac
		done
	fi
	if [ "$status" -eq 0 ]; then
		record_fl --source preflight --verdict pass --files "$fl_files"
	fi
fi
exit "$status"
