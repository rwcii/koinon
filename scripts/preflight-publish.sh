#!/bin/sh
# Post verified preflight evidence for a pull request's head: one comment and the preflight
# commit status on that head (PDR 008, Decision 5; WDR 004, Decision 8).
#
# Usage: scripts/preflight-publish.sh PR
#
# It reads the results that scripts/preflight-run.sh wrote for the pull request's current head
# and refuses when there is none. The review identity is repository, code, base, diff, check
# rules, runner version, and model (WDR 004, Decision 8; #917). For each identity, it keeps the
# earliest verified complete receipt (approve or reject) so a later run on the same identity
# cannot replace it in either direction, and selects the newest identity with a verified
# complete receipt; incomplete or damaged receipts stay ineligible. When no complete receipt
# verifies, it publishes the newest verified incomplete receipt with a failure status (WDR 004,
# Decision 8) and omits unverified report and usage evidence for failed lenses. When a comment
# for that result is already on the pull request, it prints its link and posts nothing.
# A LENS.public.md copy is used whenever that file exists, with or without a review receipt,
# and is labelled as an author-redacted copy with its redacted blob digest and the result's
# review_content key (never the unredacted report's blob digest, because an unsalted SHA-1
# allows offline confirmation of redacted text). A value that the result does not have shows
# as "unknown".
# The comment ends with a koinon-review trailer for each lens (WDR 003, Decision 3).
# It reads the posted status back, up to 5 times, STATUS_READBACK_DELAY seconds
# apart (2 by default), until the newest preflight status is the one it posted, by its status
# ID, because GitHub can show a new status a few seconds late.
set -eu

die() {
	echo "preflight-publish: $*" >&2
	exit 1
}

[ $# -eq 1 ] || die "usage: scripts/preflight-publish.sh PR"
pr=$1
printf '%s\n' "$pr" | grep -Eq '^[1-9][0-9]*$' || die "PR must be a pull request number: $pr"
command -v jq >/dev/null || die "jq is required"

pull=$(gh pr view "$pr" --json headRefOid,baseRefName) || die "cannot read pull request #$pr"
head=$(printf '%s' "$pull" | jq -r .headRefOid)
printf '%s\n' "$head" | grep -Eq '^[0-9a-f]{40}$' || die "unexpected head of pull request #$pr: $head"
base_ref=$(printf '%s' "$pull" | jq -r .baseRefName)
reports=${PREFLIGHT_REPORTS:-}
if [ -z "$reports" ]; then
	common=$(git rev-parse --path-format=absolute --git-common-dir) || die "run this command in the checkout"
	reports=$(dirname "$common")/_preflight
fi
dir=
receipt_dir=
wrong_receipt_dir=
complete_dir=
seen_complete_keys=
incomplete_dir=
last_verify_err=
saw_receipt=false
expected=
for result in "$reports/$head"/*/result.json; do
	[ -e "$result" ] || continue
	if [ -z "$expected" ]; then
		# The lens policy comes from the merge base, so the result must be for the pull request's base.
		expected=$(git merge-base "origin/$base_ref" "$head") || die "cannot find the merge base of origin/$base_ref and $head; fetch first"
	fi
	candidate_dir=$(dirname "$result")
	if jq -e 'has("schema") or has("review_content")' "$result" >/dev/null; then
		if [ "$(jq -r .head "$result")" != "$head" ] || [ "$(jq -r .merge_base "$result")" != "$expected" ]; then
			wrong_receipt_dir=$candidate_dir
			continue
		fi
		saw_receipt=true
		if verify_err=$(PREFLIGHT_REPORTS=$reports sh "$(dirname "$0")/preflight-run.sh" \
			--base "origin/$base_ref" --verify-result "$result" 2>&1); then
			if jq -e '(.lenses | type == "array" and length > 0 and all(.[]; .verdict == "approve" or .verdict == "reject"))' "$result" >/dev/null; then
				cand_key=$(jq -r .review_content "$result")
				case " $seen_complete_keys " in
				*" $cand_key "*) ;;
				*)
					seen_complete_keys="$seen_complete_keys $cand_key"
					complete_dir=$candidate_dir
					;;
				esac
			else
				incomplete_dir=$candidate_dir
			fi
		else
			last_verify_err=$verify_err
			receipt_dir=$candidate_dir
		fi
	else
		dir=$candidate_dir
	fi
done
receipt_complete=false
if [ "$saw_receipt" = true ]; then
	if [ -n "$complete_dir" ]; then
		receipt_dir=$complete_dir
		receipt_complete=true
	elif [ -n "$incomplete_dir" ]; then
		receipt_dir=$incomplete_dir
	else
		dir=$receipt_dir
		result=$dir/result.json
		[ "$(jq -r .head "$result")" = "$head" ] || die "the result in $dir is not for head $head"
		[ "$(jq -r .merge_base "$result")" = "$expected" ] ||
			die "the result in $dir was run against $(jq -r .base "$result"), not the pull request's base $base_ref; run scripts/preflight-run.sh --base origin/$base_ref"
		[ -z "$last_verify_err" ] || printf '%s\n' "$last_verify_err" >&2
		die "could not verify the review receipt for $head"
	fi
	dir=$receipt_dir
elif [ -z "$dir" ] && [ -n "$wrong_receipt_dir" ]; then
	dir=$wrong_receipt_dir
fi
[ -n "$dir" ] || die "no preflight result for head $head of pull request #$pr; run scripts/preflight-run.sh at that head"
result=$dir/result.json
[ "$(jq -r .head "$result")" = "$head" ] || die "the result in $dir is not for head $head"
[ "$(jq -r .merge_base "$result")" = "$expected" ] ||
	die "the result in $dir was run against $(jq -r .base "$result"), not the pull request's base $base_ref; run scripts/preflight-run.sh --base origin/$base_ref"
run=$(jq -r .run "$result")
# The run name enters a jq filter and the comment marker: only the form that preflight-run.sh
# writes is accepted.
printf '%s\n' "$run" | grep -Eq '^[0-9]{8}T[0-9]{6}Z-[0-9]{10}$' || die "the result in $dir has an unexpected run name: $run"
marker="<!-- koinon-preflight head=$head run=$run -->"
if [ "$receipt_complete" = true ]; then
	key=$(jq -r .review_content "$result")
	marker="<!-- koinon-preflight head=$head content=$key -->"
fi

# Use the same report check as the installed catalog item (#815).
checker=$(dirname "$0")/preflight-report-check.sh
secrets=$(sh "$checker" --pattern secrets) || die "cannot load the report check"
report_path() {
	report=$dir/$1.md
	if [ -f "$dir/$1.public.md" ]; then
		report=$dir/$1.public.md
	fi
	printf '%s\n' "$report"
}
lens_is_failed() {
	[ -n "$receipt_dir" ] &&
		jq -e --arg l "$1" '.lenses[] | select(.lens == $l and .verdict == "failed")' "$result" >/dev/null
}
lenses=$(jq -er '.lenses[].lens | select(test("^[a-z][a-z0-9-]*$"))' "$result")
for lens in $lenses; do
	if lens_is_failed "$lens"; then
		continue
	fi
	report=$(report_path "$lens")
	[ ! -e "$report" ] || sh "$checker" "$report" || die "report check failed for $report; see the check output"
done

me=$(gh api user --jq .login) || die "cannot read the gh login"
existing=$(gh api --paginate "repos/{owner}/{repo}/issues/$pr/comments" \
	--jq ".[] | select(.user.login == \"$me\" and (.body | contains(\"$marker\"))) | .html_url") || die "cannot read the comments of pull request #$pr"
approved=$(jq -r .approved "$result")
if [ "$approved" = true ]; then
	state=success
	title=APPROVED
else
	state=failure
	title="NOT APPROVED"
fi
# Print a report as a fenced block, so that its Markdown and HTML cannot change the comment. The
# fence is longer than the longest backtick run in the report.
fenced() {
	fence=$(awk '{ while (match($0, /`+/)) { if (RLENGTH > n) n = RLENGTH; $0 = substr($0, RSTART + RLENGTH) } }
		END { n = (n < 3) ? 3 : n + 1; while (n-- > 0) printf "`" }' "$1")
	echo "${fence}text"
	if [ "$(wc -c <"$1")" -le 12000 ]; then
		cat "$1"
	elif [ "$(head -c 12000 "$1" | tail -c 1 | wc -l)" -eq 1 ]; then
		head -c 12000 "$1"
	else
		# Whole lines only, so that no character is cut; a first line longer than the limit is cut.
		cut=$(head -c 12000 "$1" | sed '$d')
		[ -n "$cut" ] || cut=$(head -c 12000 "$1")
		printf '%s\n' "$cut"
	fi
	echo "$fence"
	if [ "$(wc -c <"$1")" -gt 12000 ]; then
		printf '\n(The report is longer; the full text is in the run folder.)\n'
	fi
}
post_status() {
	status_id=$(gh api -X POST "repos/{owner}/{repo}/statuses/$head" -f state="$state" -f context=preflight \
		-f target_url="$1" -f description="Preflight $title, run $run" --jq .id) ||
		die "the comment is at $1, but the status post failed; run this command again"
	printf '%s\n' "$status_id" | grep -Eq '^[1-9][0-9]*$' ||
		die "the comment is at $1, but the status post returned no status ID; read the head's statuses"
	# GitHub can show a new status a few seconds after the post: read it back up to 5 times,
	# until the newest preflight status is the one just posted (an older one can have the
	# same state).
	tries=0
	while :; do
		tries=$((tries + 1))
		if read_back=$(gh api "repos/{owner}/{repo}/commits/$head/status" --jq '[.statuses[] | select(.context == "preflight")][0] | "\(.id) \(.state)"'); then
			[ "$read_back" != "$status_id $state" ] || break
			failure="preflight on $head reads back as '$read_back', not status $status_id with $state"
		else
			failure="posted; the read-back failed"
		fi
		[ "$tries" -lt 5 ] || die "$failure after $tries reads"
		sleep "${STATUS_READBACK_DELAY:-2}"
	done
	echo "preflight-publish: $state on $head: $1"
}
if [ -n "$existing" ]; then
	url=$(printf '%s\n' "$existing" | head -n 1)
	posted=$(gh api "repos/{owner}/{repo}/commits/$head/status" --jq '[.statuses[] | select(.context == "preflight")][0].target_url // ""') ||
		die "cannot read the statuses of $head"
	if [ "$posted" = "$url" ]; then
		echo "preflight-publish: already posted: $url"
		exit 0
	fi
	# The comment of an earlier attempt is there, but its status is not.
	post_status "$url"
	exit 0
fi
body=$(mktemp "${TMPDIR:-/tmp}/preflight-body.XXXXXX")
trap 'rm -f "$body"' EXIT
trap 'exit 130' INT TERM
{
	echo "$marker"
	echo "## Preflight"
	echo
	echo "**$title** on \`$head\`: base \`$(jq -r .merge_base "$result")\`, run \`$run\`, $(jq -r .family "$result") workers, lens policy from $(jq -r .policy "$result")."
	echo
	echo "| Lens | Verdict | Tokens in | Tokens out |"
	echo "| --- | --- | --- | --- |"
	for lens in $lenses; do
		verdict=$(jq -r --arg l "$lens" '.lenses[] | select(.lens == $l) | .verdict + (if .reason != "" then " (" + .reason + ")" else "" end)' "$result")
		tokens_in=unknown
		tokens_out=unknown
		if ! lens_is_failed "$lens" && [ -f "$dir/$lens.usage.json" ]; then
			tokens_in=$(jq -r '.usage | if type == "object" then (.input_tokens // "unknown") else "unknown" end' "$dir/$lens.usage.json" 2>/dev/null || echo unknown)
			tokens_out=$(jq -r '.usage | if type == "object" then (.output_tokens // "unknown") else "unknown" end' "$dir/$lens.usage.json" 2>/dev/null || echo unknown)
		fi
		echo "| $lens | $verdict | $tokens_in | $tokens_out |"
	done
	for lens in $lenses; do
		if lens_is_failed "$lens"; then
			continue
		fi
		echo
		report=$(report_path "$lens")
		if [ -f "$dir/$lens.public.md" ]; then
			echo "<details><summary>$lens report (author-redacted copy)</summary>"
			echo
			public_digest=$(git hash-object --no-filters -- "$dir/$lens.public.md")
			review_key=$(jq -r '.review_content // "unknown"' "$result")
			echo "Author-redacted copy of the verified \`$lens\` report (redacted blob \`$public_digest\`; receipt \`$review_key\`)."
			echo
		else
			echo "<details><summary>$lens report</summary>"
			echo
		fi
		if [ -f "$report" ]; then
			fenced "$report"
		else
			echo "No report."
		fi
		echo
		echo "</details>"
	done
	jq -r --arg head "$head" --arg secrets "$secrets" '
		def token: if type == "string" and test("^[A-Za-z0-9][A-Za-z0-9._:/+-]*$") and
		  (test($secrets) | not) then . else "unknown" end;
		(.family | token) as $family
		| .lenses[] | select(.lens | test("^[a-z][a-z0-9-]*$"))
		| "", "```koinon-review", "reviewer: preflight-\(.lens)", "family: \($family)",
		  "model: \(.model | token)", "kind: lens:\(.lens)", "head: \($head)",
		  "verdict: \(if .verdict == "approve" then "pass" elif .verdict == "reject" then "reject" else "unknown" end)",
		  (if (.findings | type) != "array" or (.verdict == "reject" and (.findings | length) == 0) then
		    "finding: unknown unknown unknown"
		  else .findings[] | if type == "string" and (test($secrets) | not) and
		    test("^(High|Medium|Low|unknown) [0-9a-f]{40} [A-Za-z0-9][A-Za-z0-9._-]*$") then "finding: \(.)"
		    else "finding: unknown unknown unknown" end
		  end), "```"
	' "$result"
} >"$body"

url=$(gh api -X POST "repos/{owner}/{repo}/issues/$pr/comments" -F "body=@$body" --jq .html_url) ||
	die "the comment post failed; read the pull request comments before a retry"
post_status "$url"
