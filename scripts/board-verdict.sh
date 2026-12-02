#!/bin/sh
# Post the board-verdict commit status on the exact reviewed pull request head after the
# maintainer approves an item or merge-only card (WDR 004, Decision 8).
#
# Usage: scripts/board-verdict.sh --as FAMILY:ID PR HEAD REFERENCE
#
# --as names the calling Koinon session, as for other koinon commands. Claude uses the
# MCP startup ID through /clear (docs/USAGE.md, #859). The script reads the card with
# koinon decision get, and posts the status only when:
#   - the card's current verdict is "approved", for the card's current revision;
#   - the approved Where is OWNER/REPO#PR->BASE@HEAD or
#     OWNER/REPO:refs/heads/WORK-BRANCH[#PR]->BASE (PR number optional);
#   - the pull request's live head is HEAD.
# An item card also requires the live source branch in this repository and the exact
# head's passing preflight, peer-review and refusal-review statuses.
# A merge-only card names the head in Where. A new head needs a new approved card or revision.
# It then reads the status back, up to 5 times, STATUS_READBACK_DELAY seconds apart (2 by
# default), until the newest board-verdict status is the one it posted, by its status ID,
# because GitHub can show a new status a few seconds late.
set -eu

die() {
	echo "board-verdict: $*" >&2
	exit 1
}

github() {
	gh api --hostname github.com "$@"
}

as=
if [ "${1:-}" = --as ]; then
	[ $# -ge 2 ] || die "--as needs FAMILY:ID"
	as=$2
	shift 2
fi
[ $# -eq 3 ] || die "usage: scripts/board-verdict.sh --as FAMILY:ID PR HEAD REFERENCE"
[ -n "$as" ] || die "--as FAMILY:ID is required"
pr=$1
head=$2
reference=$3
printf '%s\n' "$pr" | grep -Eq '^[1-9][0-9]*$' || die "PR must be a pull request number: $pr"
printf '%s\n' "$head" | grep -Eq '^[0-9a-f]{40}$' || die "HEAD must be a full 40-character commit hash: $head"
printf '%s\n' "$reference" | grep -Eq '^[A-Za-z0-9-]{1,32}$' || die "REFERENCE must be a card reference: $reference"
command -v jq >/dev/null || die "jq is required"

card=$(koinon decision get --as "$as" --reference "$reference" 2>&1) || die "cannot read card $reference: $card"
printf '%s' "$card" | jq -e '.ok == true' >/dev/null 2>&1 || die "cannot read card $reference: $card"
verdict=$(printf '%s' "$card" | jq -r '.result.verdict.verdict // "none"')
[ "$verdict" = approved ] || die "card $reference has no approval (verdict: $verdict)"
revision=$(printf '%s' "$card" | jq -r '.result.revision')
approved=$(printf '%s' "$card" | jq -r '.result.verdict.revision')
[ "$revision" = "$approved" ] || die "card $reference is at revision $revision, but the approval is for revision $approved"
repo=$(gh repo view --json nameWithOwner --jq .nameWithOwner) || die "cannot read the repository name"
live=$(gh pr view "$pr" --repo "github.com/$repo" --json headRefOid,baseRefName) || die "cannot read pull request #$pr"
base=$(printf '%s' "$live" | jq -er '.baseRefName | strings | select(length > 0)') || die "cannot read pull request #$pr base"
current=$(printf '%s' "$live" | jq -er '.headRefOid | strings | select(length > 0)') || die "cannot read pull request #$pr head"
target="$repo#$pr->$base@$head"
where=$(printf '%s' "$card" | jq -r '.result.verdict.snapshot.where // ""')

check_item_target() {
	source_ref=${where#"$repo:refs/heads/"}
	source_ref=${source_ref%"->$base"}
	if [ "$item_target" = numbered ]; then
		source_ref=${source_ref%"#$pr"}
	fi
	printf '%s\n' "$source_ref" | grep -Eq '^[A-Za-z0-9_./-]+$' || die "invalid item work branch"
	git check-ref-format "refs/heads/$source_ref" || die "invalid item work branch"
	case "$source_ref" in
	main|develop|"$base") die "invalid item work branch" ;;
	esac
	[ "$(printf '%s' "$card" | jq -r '.result.state')" = in_progress ] || die "the approved item card must be in progress"
	[ "$current" = "$head" ] || die "pull request #$pr is at $current, not $head"
	if [ "$item_target" = future ]; then
		matches=$(github --method GET --paginate "repos/$repo/pulls" -f state=open \
			-f "head=${repo%%/*}:$source_ref" -f "base=$base") || die "cannot find the pull request for the approved work branch"
		printf '%s' "$matches" | jq -es --arg repo "$repo" --arg source "$source_ref" --arg base "$base" --argjson pr "$pr" '
			[.[][] | select(.state == "open" and .head.ref == $source and .base.ref == $base
				and ((.head.repo.full_name // "") | ascii_downcase) == ($repo | ascii_downcase)) | .number] == [$pr]
		' >/dev/null || die "pull request #$pr must be the only open pull request from the approved work branch to the approved base"
	fi
	item_pr=$(github "repos/$repo/pulls/$pr") || die "cannot read pull request #$pr source"
	printf '%s' "$item_pr" | jq -e --arg repo "$repo" --arg source "$source_ref" --arg head "$head" --arg base "$base" '
		.state == "open" and (.head.repo.full_name | ascii_downcase) == ($repo | ascii_downcase)
		and .head.ref == $source and .head.sha == $head and .base.ref == $base
	' >/dev/null || die "pull request #$pr is not open at the approved source, base and head"
	branch_head=$(github "repos/$repo/git/ref/heads/$source_ref" --jq .object.sha) || die "cannot read the approved work branch"
	[ "$branch_head" = "$head" ] || die "the approved work branch is no longer at $head"
	statuses=$(github --paginate "repos/$repo/commits/$head/status?per_page=100") || die "cannot read review statuses on $head"
	reviews=$(printf '%s' "$statuses" | jq -ces '
		[.[].statuses[] | select(.context == "preflight" or .context == "peer-review" or .context == "refusal-review")]
		| sort_by(.context)
		| select(map(.context) == ["peer-review", "preflight", "refusal-review"] and all(.[]; .state == "success"))
	') || die "preflight, peer-review and refusal-review must pass on $head"
	writer_family=$(printf '%s' "$item_pr" | jq -r '
		(.body // "") | split("\n")[] | sub("\r$"; "") | capture("^Written by: [^,]+, (?<family>[a-z][a-z0-9-]*), [^,]+$").family
	')
	case "$writer_family" in
	""|unknown) ;;
	*)
		for kind in peer-review refusal-review; do
			link=$(printf '%s' "$reviews" | jq -r --arg kind "$kind" '.[] | select(.context == $kind) | .target_url // ""')
			prefix="https://github.com/$repo/pull/$pr#issuecomment-"
			case "$link" in
			"$prefix"*) comment_id=${link#"$prefix"} ;;
			*) continue ;;
			esac
			case "$comment_id" in
			""|*[!0-9]*) continue ;;
			esac
			comment=$(github "repos/$repo/issues/comments/$comment_id" --jq '.body // ""') || die "cannot read the linked $kind comment"
			if printf '%s\n' "$comment" | awk -v kind="$kind" -v head="$head" -v writer="$writer_family" '
				{ sub(/\r$/, "") }
				$0 == "```koinon-review" { in_trailer = 1; same = match_kind = match_head = 0; next }
				in_trailer && $0 == "```" { if (same && match_kind && match_head) found = 1; in_trailer = 0 }
				in_trailer && $0 == "family: " writer { same = 1 }
				in_trailer && $0 == "kind: " kind { match_kind = 1 }
				in_trailer && $0 == "head: " head { match_head = 1 }
				END { exit !found }
			'; then
				die "$kind on $head comes from the writer's family"
			fi
		done
		;;
	esac
}

item_target=
case "$where" in
"$target")
	[ "$current" = "$head" ] || die "pull request #$pr is at $current, not $head; a new head needs a new card"
	;;
"$repo:refs/heads/"*"#${pr}->$base") item_target=numbered ;;
"$repo:refs/heads/"*"->$base") item_target=future ;;
*) die "the approved Where field of card $reference is not the target $target" ;;
esac
repo_lower=$(printf '%s' "$repo" | tr '[:upper:]' '[:lower:]')
# WDR 004, Decision 8 leaves Koinon's promotion merges to the maintainer.
[ "$repo_lower:$base" != rwcii/koinon:main ] || die "the maintainer merges Koinon promotion pull requests"
if [ -n "$item_target" ]; then
	check_item_target
fi

status_id=$(github -X POST "repos/$repo/statuses/$head" -f state=success -f context=board-verdict \
	-f description="Card $reference approved at revision $approved" --jq .id) || die "the status post failed; read the head's statuses before a retry"
printf '%s\n' "$status_id" | grep -Eq '^[1-9][0-9]*$' ||
	die "the status post returned no status ID; read the head's statuses before a retry"
# GitHub can show a new status a few seconds after the post: read it back up to 5 times,
# until the newest board-verdict status is the one just posted (an older one can also be a
# success).
tries=0
while :; do
	tries=$((tries + 1))
	if state=$(github "repos/$repo/commits/$head/status" --jq '[.statuses[] | select(.context == "board-verdict")][0] | "\(.id) \(.state)"'); then
		[ "$state" != "$status_id success" ] || break
		failure="board-verdict on $head reads back as '$state', not status $status_id with success"
	else
		failure="the status was posted, but the read-back failed"
	fi
	[ "$tries" -lt 5 ] || die "$failure after $tries reads"
	sleep "${STATUS_READBACK_DELAY:-2}"
done
echo "board-verdict: success on $head (pull request #$pr, card $reference, revision $approved)"
