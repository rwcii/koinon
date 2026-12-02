#!/bin/sh
# Report the recorded review evidence of a sprint's merged PRs (WDR 003, Decision 3).
set -eu

die() {
	printf 'pair-quality: %s\n' "$*" >&2
	exit 1
}

usage='usage: scripts/pair-quality.sh --repo OWNER/REPO (--milestone NAME | --prs N,N,...) --out DIR [--provenance FILE]'
repo= milestone= prs= out= provenance=
while [ "$#" -gt 0 ]; do
	[ "$#" -ge 2 ] && [ -n "$2" ] || die "$usage"
	case $1 in
		--repo) repo=$2 ;;
		--milestone) milestone=$2 ;;
		--prs) prs=$2 ;;
		--out) out=$2 ;;
		--provenance) provenance=$2 ;;
		*) die "$usage" ;;
	esac
	shift 2
done
[ -n "$out" ] || die "$usage"
printf '%s\n' "$repo" | grep -Eq '^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$' || die "$usage"
if [ -n "$milestone" ] && [ -n "$prs" ] || [ -z "$milestone$prs" ]; then
	die "$usage"
fi
for command in gh jq; do
	command -v "$command" >/dev/null || die "$command is required"
done

work=$(mktemp -d "${TMPDIR:-/tmp}/koinon-pair-quality.XXXXXX")
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT TERM
api="repos/$repo"

# Older gh versions return consecutive JSON values and have no --slurp option.
pages() {
	gh api --paginate "$1" > "$work/page-stream" || return
	jq -s . "$work/page-stream"
}

if [ -n "$milestone" ]; then
	pages "$api/milestones?state=all&per_page=100" > "$work/milestones.json" ||
		die "cannot read the milestones of $repo"
	number=$(jq -er --arg milestone "$milestone" '
		[.[][] | select(.title == $milestone) | .number]
		| select(length == 1) | .[0] | select(type == "number" and . > 0)
	' "$work/milestones.json") || die "expected one milestone named $milestone"
	pages "$api/issues?milestone=$number&state=all&per_page=100" > "$work/issues.json" ||
		die "cannot read milestone $number"
	jq -r '[.[][] | select(.pull_request != null) | .number] | unique[]' "$work/issues.json" > "$work/numbers"
else
	printf '%s\n' "$prs" | grep -Eq '^[1-9][0-9]*(,[1-9][0-9]*)*$' || die "$usage"
	printf '%s\n' "$prs" | tr ',' '\n' | sort -nu > "$work/numbers"
fi

if [ -n "$provenance" ]; then
	[ -f "$provenance" ] && [ -r "$provenance" ] || die "cannot read provenance file $provenance"
	cat "$provenance" > "$work/provenance"
else
	: > "$work/provenance"
fi
read_commits=false
if [ -s "$work/provenance" ]; then
	read_commits=true
fi
: > "$work/pulls.jsonl"
while IFS= read -r number; do
	printf '%s\n' "$number" | grep -Eq '^[1-9][0-9]*$' || die "unexpected pull request number"
	gh api "$api/pulls/$number" > "$work/pull.json" || die "cannot read PR #$number"
	merged=$(jq -er '.merged | if type == "boolean" then tostring else error("missing merge state") end' "$work/pull.json") ||
		die "cannot verify whether PR #$number merged"
	printf '[]\n' > "$work/comments.json"
	printf '[]\n' > "$work/commits.json"
	if [ "$merged" = true ]; then
		pages "$api/issues/$number/comments?per_page=100" > "$work/comments.json" ||
			die "cannot read comments of PR #$number"
		if [ "$read_commits" = true ]; then
			pages "$api/pulls/$number/commits?per_page=100" > "$work/commits.json" ||
				die "cannot read commits of PR #$number"
		fi
	fi
	jq -nc --argjson number "$number" --argjson read_commits "$read_commits" --slurpfile pr "$work/pull.json" \
		--slurpfile comments "$work/comments.json" --slurpfile commits "$work/commits.json" '
		[$commits[][][] | .sha] as $hashes
		| {number: $number, merged: $pr[0].merged, body: $pr[0].body, head: $pr[0].head.sha,
		   comments: [$comments[][][]], commits: $hashes,
		   missing_commits: ($read_commits and ($pr[0].commits // 0) > ($hashes | length))}
	' >> "$work/pulls.jsonl"
done < "$work/numbers"

script_dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
jq -s --rawfile provenance "$work/provenance" -f "$script_dir/pair-quality.jq" "$work/pulls.jsonl" > "$work/report.json" ||
	die "cannot generate the report"
jq -r '.rows[] | @tsv' "$work/report.json" > "$work/rows.tsv"
jq -r '.report[]' "$work/report.json" > "$work/report.md"
mkdir -p -- "$out"
mv -- "$work/rows.tsv" "$work/report.md" "$out/"
