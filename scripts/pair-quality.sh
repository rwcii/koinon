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
	: > "$work/linked-issues.jsonl"
	printf '[]\n' > "$work/commits.json"
	read_membership=false
	membership_failed=false
	if [ "$merged" = true ]; then
		pages "$api/issues/$number/comments?per_page=100" > "$work/comments.json" ||
			die "cannot read comments of PR #$number"
		# GitHub closing keywords with a local issue number work on older gh, too.
		jq -r --argjson pr "$number" '
			[.body // "" | capture("\\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)[ \\t]+#(?<number>[1-9][0-9]*)\\b"; "gi")
			 | .number | tonumber | select(. != $pr)] | unique[]
		' "$work/pull.json" > "$work/linked-issues"
		while IFS= read -r issue; do
			issue_file="$work/issue-$issue.json"
			if [ ! -f "$issue_file" ]; then
				pages "$api/issues/$issue/comments?per_page=100" > "$issue_file" || printf 'null\n' > "$issue_file"
			fi
			jq -c --argjson issue "$issue" '{number: $issue, pages: .}' "$issue_file" >> "$work/linked-issues.jsonl"
		done < "$work/linked-issues"
		if [ "$read_commits" = true ] || [ -s "$work/linked-issues" ]; then
			read_membership=true
			if ! pages "$api/pulls/$number/commits?per_page=100" > "$work/commits.json"; then
				[ "$read_commits" = false ] || die "cannot read commits of PR #$number"
				printf '[]\n' > "$work/commits.json"
				membership_failed=true
			fi
		fi
	fi
	jq -nc --argjson number "$number" --argjson read_commits "$read_commits" --slurpfile pr "$work/pull.json" \
		--argjson read_membership "$read_membership" --argjson membership_failed "$membership_failed" \
		--slurpfile comments "$work/comments.json" --slurpfile issues "$work/linked-issues.jsonl" \
		--slurpfile commits "$work/commits.json" '
		[$commits[][][] | .sha] as $hashes
		| {number: $number, merged: $pr[0].merged, body: $pr[0].body, head: $pr[0].head.sha,
		   comments: [$comments[][][]], issues: $issues, commits: $hashes,
		   provenance: $read_commits,
		   missing_commits: ($membership_failed or ($read_membership and ($pr[0].commits // 0) > ($hashes | length)))}
	' >> "$work/pulls.jsonl"
done < "$work/numbers"

# Keep the jq program here so a project can adopt this script as one file.
cat > "$work/report.jq" <<'PAIR_QUALITY_JQ'
def trim: gsub("^\\s+|\\s+$"; "");
def unknown: "unknown";
def token: if type == "string" and test("^[A-Za-z0-9][A-Za-z0-9._:/+-]*$") then . else unknown end;
def sha: if type == "string" and test("^[0-9a-f]{40}$") then . else unknown end;
def severity: if IN("High", "Medium", "Low") then . else unknown end;
def safe_link: if type == "string" and test("^https://[A-Za-z0-9.-]+/[A-Za-z0-9/_.#-]+$") then . else unknown end;

def writer:
  [. // "" | split("\n")[] | sub("\r$"; "") | select(startswith("Written by:"))] as $lines
  | if ($lines | length) == 1 then
      ($lines[0] | sub("^Written by:"; "") | split(",") | map(trim)) as $fields
      | if ($fields | length) == 3 then $fields | map(token) else [unknown, unknown, unknown] end
    else [unknown, unknown, unknown] end;

def model_notes:
  split("\n") | map(split("\t") | select(length == 2)
    | select(.[1] | trim | length > 0)
    | {key: (.[0] | sha), value: (.[1] | trim | token)} | select(.key != unknown))
  | group_by(.key) | map({key: .[0].key, value: (map(.value) | unique | if length == 1 then .[0] else unknown end)})
  | from_entries;

# A trailer is a complete top-level fence at the end of the comment. Track other
# Markdown fences so a quoted example or an embedded report cannot become a verdict.
def trailers:
  reduce ((. // "") | split("\n")[] | sub("\r$"; "")) as $line
    ({fence: "", review: false, lines: [], trailers: []};
      ([$line | capture("^ {0,3}(?<fence>`{3,}|~{3,})(?<info>.*)$")] | first // null) as $mark
      | if .fence != "" then
          if $mark != null and ($mark.info | trim) == ""
             and $mark.fence[:1] == .fence[:1] and ($mark.fence | length) >= (.fence | length) then
            if .review then .trailers += [.lines] else . end
            | .fence = "" | .review = false | .lines = []
          elif .review then .lines += [$line]
          else . end
        elif $mark != null then
          .fence = $mark.fence | .review = (($mark.info | trim) == "koinon-review")
          | if .review then . else .trailers = [] end
        elif ($line | trim) == "" then .
        else .trailers = [] end)
  | if .fence == "" then .trailers else [] end;

def read_trailer:
  map(sub("\r$"; "") | capture("^(?<key>[a-z]+):[ \t]*(?<value>.*)$") | .value |= trim)
  | group_by(.key) | map({key: .[0].key, value: map(.value)}) | from_entries
  | def field($name): .[$name] | if length == 1 then .[0] else unknown end;
  { reviewer: (field("reviewer") | token),
    family: (field("family") | token),
    model: (field("model") | token),
    kind: (field("kind") | if test("^(peer-review|refusal-review|checkpoint|lens:[a-z][a-z0-9-]*)$") then . else unknown end),
    head: (field("head") | sha),
    verdict: (field("verdict") | if IN("pass", "reject") then . else unknown end),
    findings: [(.finding // [])[] | split(" ") | map(select(length > 0))
      | if length == 3 then {severity: (.[0] | severity), first: (.[1] | sha), finding: (.[2] | token)}
        else {severity: unknown, first: unknown, finding: unknown} end] };

def authorized_author:
  (.user | type == "object" and (.login | type == "string" and length > 0)) and
  (.author_association | type == "string" and IN("OWNER", "MEMBER", "COLLABORATOR"));

def observations:
  map(. as $comment | (.body | trailers) as $blocks
    | {time: (.created_at // ""), id: (if (.id | type) == "number" then .id else 0 end),
       dated: (.created_at != null and .created_at == .updated_at), link: (.html_url | safe_link)} as $source
    | if ($blocks | length) == 0 then $source + ([] | read_trailer)
      elif authorized_author then $blocks[] | read_trailer + $source
      else empty end);

def unverified_trailers($kind; $num):
  [.[] | select((.body | trailers | length) > 0 and (authorized_author | not))
   | [$kind, $num, (if (.id | type) == "number" then .id else 0 end), (.created_at // "")]];

def column($record; $key): $record[$key] // unknown;
def row:
  [.pr, .type, .writer, .writer_family, (.models | join(",")), .head, .reviewer, .family,
   .model, .kind, .verdict, column(.; "severity"), column(.; "first"), column(.; "finding"),
   column(.; "observer"), column(.; "observer_family"), column(.; "observer_model"),
   column(.; "prior"), .link];

def before($first; $second):
  $first.dated and $second.dated and
  ($first.time < $second.time or ($first.time == $second.time and
     $first.id > 0 and $second.id > 0 and $first.id < $second.id));
def observes: .kind == "peer-review" or .kind == "checkpoint";

# Bind prior approval to the finding's first head. Missing or edited evidence can
# make the order unknown. A different head never proves prior approval.
def finding_observer($reviews; $event; $missing):
  [$reviews[] | select(observes and .head == $event.first)] as $on_head
  | [$on_head[] | select(.verdict == "pass" and before(.; $event))] as $earlier
  | ($earlier[-1] // $on_head[-1] // {}) as $observer
  | { observer: column($observer; "reviewer"), observer_family: column($observer; "family"),
      observer_model: column($observer; "model"),
      prior: (if $event.first == unknown or $event.finding == unknown or ($event.dated | not) then unknown
        elif ($earlier | length) > 0 then "yes"
        elif $missing then unknown
        elif any($reviews[]; (.kind == unknown or (observes and
                 (.head == unknown or (.head == $event.first and (.verdict == unknown or (.dated | not))))))
                 and (.time == "" or .time <= $event.time)) then unknown
        else "no" end) };

# A shared issue's checkpoint belongs to the one linked PR with that head. If
# no final head matches, a commit in only one PR's history can bind it.
def checkpoint_owner($pulls; $issue; $head):
  [$pulls[] | select(.merged and any(.issues[]; .number == $issue))] as $linked
  | [$linked[] | select(.head == $head)] as $exact
  | if ($exact | length) == 1 then $exact[0].number
    elif ($exact | length) > 0 or any($linked[]; .missing_commits) then null
    else [$linked[] | select(.commits | index($head))] | if length == 1 then .[0].number else null end
    end;

def linked_checkpoints($pulls):
  [.issues[] | select(.pages != null) | .number as $issue
   | ([.pages[][]] | observations)[] | select(.kind == "checkpoint" and .head != unknown)
   | .head as $head | . + {issue: $issue, pr_owner: checkpoint_owner($pulls; $issue; $head)}];

def events($notes):
  . as $pr
  | (.body | writer) as [$writer, $family, $model]
  | (if .provenance and (.commits | length) > 0 then [.commits[] | $notes[(. | sha)] // $model]
     else [$notes[(.head | sha)] // $model] end
     | if $pr.provenance and $pr.missing_commits then . + [unknown] else . end | unique) as $models
  | {pr: .number, writer: $writer, writer_family: $family, models: $models} as $attribution
  | if .merged then
      (any(.issues[]; .pages == null) or ((.issues | length) > 0 and .missing_commits)) as $missing
      | ((.comments | observations) + [.checkpoints[] | select(.pr_owner == $pr.number)]
       | sort_by(.time, .id, .kind)) as $reviews
      | ($attribution + ([] | read_trailer) + {type: "pr", head: (.head | sha), link: unknown}),
        ((if ($reviews | length) > 0 then $reviews[] else [] | read_trailer + {link: unknown} end)
         | $attribution + . + {type: "review"}),
        ([ $reviews[] | . as $review | .findings[] | $attribution + $review + . + {type: "finding"}
           | . as $event
           | . + finding_observer($reviews; $event; ($missing or
               any($pr.checkpoints[]; .head == $event.first and .pr_owner == null))) ]
         | group_by([.reviewer, .kind, .first, .finding, (if .finding == unknown then .id else 0 end)])
         | map(min_by([.time, .id])) | sort_by(.time, .id, .finding) | .[])
    else
      $attribution + ([] | read_trailer) + {type: "skipped", head: ($pr.head | sha), link: unknown}
    end;

def results($events; $dimension):
  [$events[] | select(.type != "skipped") | . as $event
   | if .type == "pr" then
       (if $dimension == "family" then [.writer_family] else .models end)[] | {key: ., event: $event}
     else {key: .[$dimension], event: .},
       (select(.type == "finding" and .prior == "yes")
        | {key: .["observer_" + $dimension], event: {type: "prior-approval"}})
     end]
  | group_by(.key) | map(.[0].key as $key | map(.event) |
      [ $key,
        ([.[] | select(.type == "pr") | .pr] | unique | length),
        ([.[] | select(.type == "review" and .kind != unknown) | .pr] | unique | length),
        ([.[] | select(.type == "finding" and .finding != unknown)] | length),
        ([.[] | select(.type == "prior-approval")] | length),
        ([.[] | select((.type == "pr" and (.writer == unknown or $key == unknown)) or
          (.type == "review" and (.kind == unknown or .head == unknown or .verdict == unknown or $key == unknown)) or
          (.type == "finding" and (.prior == unknown or .severity == unknown)))] | length) ]
      | "| \(join(" | ")) |")[];

($provenance | model_notes) as $notes
| . as $selection | map(. + {checkpoints: linked_checkpoints($selection)}) as $pulls
| ([$pulls[] | select(.merged) | .number as $pr |
    (.comments | unverified_trailers("pr"; $pr))[],
    (.issues[] | select(.pages != null) | .number as $issue | ([.pages[][]] | unverified_trailers("issue"; $issue))[])]
   | unique) as $unverified
| [$pulls[] | events($notes)] as $events
| {rows: ([["pr", "type", "writer", "writer_family", "writer_models", "head", "reviewer", "family",
           "model", "kind", "verdict", "severity", "first_head", "finding", "observer", "observer_family",
           "observer_model", "observer_approved_first", "comment"]] + [$events[] | row]),
   report: ["# Pair quality", "",
     "Counts reflect recorded evidence. Rows marked unknown identify missing evidence. The same PR can appear under several writer models when provenance records them.", "",
     "Merged PRs: \([$events[] | select(.type == "pr")] | length)", "",
     "Skipped PRs that have not merged: \([$events[] | select(.type == "skipped") | "#\(.pr)"] | if length == 0 then "none" else join(", ") end)", "",
     ([$pulls[] | .number as $pr | .issues[] | select(.pages == null) | "PR #\($pr), issue #\(.number)"]
       | if length > 0 then "Linked issue comments unavailable: " + join(", "), "" else empty end),
     ([$pulls[] | select(.missing_commits and (.issues | length) > 0) | "#\(.number)"]
       | if length > 0 then "Incomplete linked checkpoint commit history: " + join(", "), "" else empty end),
     ([$pulls[].checkpoints[] | select(.pr_owner == null) | [.issue, .id, .head]] | unique
       | if length > 0 then "Linked checkpoints without a unique reviewed PR: \(length)", "" else empty end),
     ($unverified
       | if length > 0 then "Unverified review trailer comments excluded (missing or non-associated GitHub author): \(length)", "" else empty end),
     (("family", "model") as $dimension | "## By \($dimension)", "",
     "| \($dimension) | PRs written | PRs reviewed | Findings reported | Later findings on a head they approved | Evidence gaps |",
     "| --- | ---: | ---: | ---: | ---: | ---: |", results($events; $dimension), "")]}
PAIR_QUALITY_JQ
jq -s --rawfile provenance "$work/provenance" -f "$work/report.jq" "$work/pulls.jsonl" > "$work/report.json" ||
	die "cannot generate the report"
jq -r '.rows[] | @tsv' "$work/report.json" > "$work/rows.tsv"
jq -r '.report[]' "$work/report.json" > "$work/report.md"
mkdir -p -- "$out"
mv -- "$work/rows.tsv" "$work/report.md" "$out/"
