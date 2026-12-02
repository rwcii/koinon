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
            if .review then .trailers += [.lines] end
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

def observations:
  map(. as $comment | (.body | trailers) as $blocks
    | {time: (.created_at // ""), id: (if (.id | type) == "number" then .id else 0 end),
       dated: (.created_at != null and .created_at == .updated_at), link: (.html_url | safe_link)} as $source
    | if ($blocks | length) == 0 then $source + ([] | read_trailer)
      else $blocks[] | read_trailer + $source end)
  | sort_by(.time, .id, .kind);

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
def finding_observer($reviews; $event):
  [$reviews[] | select(observes and .head == $event.first)] as $on_head
  | [$on_head[] | select(.verdict == "pass" and before(.; $event))] as $earlier
  | ($earlier[-1] // $on_head[-1] // {}) as $observer
  | { observer: column($observer; "reviewer"), observer_family: column($observer; "family"),
      observer_model: column($observer; "model"),
      prior: (if $event.first == unknown or $event.finding == unknown or ($event.dated | not) then unknown
        elif ($earlier | length) > 0 then "yes"
        elif any($reviews[]; (.kind == unknown or (observes and
                 (.head == unknown or (.head == $event.first and (.verdict == unknown or (.dated | not))))))
                 and (.time == "" or .time <= $event.time)) then unknown
        else "no" end) };

def events($notes):
  . as $pr
  | (.body | writer) as [$writer, $family, $model]
  | (if (.commits | length) > 0 then [.commits[] | $notes[(. | sha)] // $model]
     else [$notes[(.head | sha)] // $model] end
     | if $pr.missing_commits then . + [unknown] else . end | unique) as $models
  | {pr: .number, writer: $writer, writer_family: $family, models: $models} as $attribution
  | if .merged then
      (.comments | observations) as $reviews
      | ($attribution + ([] | read_trailer) + {type: "pr", head: (.head | sha), link: unknown}),
        ((if ($reviews | length) > 0 then $reviews[] else [] | read_trailer + {link: unknown} end)
         | $attribution + . + {type: "review"}),
        ([ $reviews[] | . as $review | .findings[] | $attribution + $review + . + {type: "finding"}
           | . as $event | . + finding_observer($reviews; $event) ]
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
| [.[] | events($notes)] as $events
| {rows: [["pr", "type", "writer", "writer_family", "writer_models", "head", "reviewer", "family",
           "model", "kind", "verdict", "severity", "first_head", "finding", "observer", "observer_family",
           "observer_model", "observer_approved_first", "comment"]] + [$events[] | row],
   report: ["# Pair quality", "",
     "Counts reflect recorded evidence. Rows marked unknown identify missing evidence. The same PR can appear under several writer models when provenance records them.", "",
     "Merged PRs: \([$events[] | select(.type == "pr")] | length)", "",
     "Skipped PRs that have not merged: \([$events[] | select(.type == "skipped") | "#\(.pr)"] | if length == 0 then "none" else join(", ") end)", "",
     (("family", "model") as $dimension | "## By \($dimension)", "",
     "| \($dimension) | PRs written | PRs reviewed | Findings reported | Later findings on a head they approved | Evidence gaps |",
     "| --- | ---: | ---: | ---: | ---: | ---: |", results($events; $dimension), "")]}
