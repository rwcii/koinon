---
name: pickup
description: "Verify and resume work from this agent's own handoff under the Git-ignored _handoff/. Report the next action before a managed work turn. Use at session start or when asked to pick up, resume or continue. Read another agent's handoff when the maintainer names it."
---

# Pickup

Koinon's procedure source is [WDR 005](https://github.com/rwcii/koinon/blob/develop/docs/engineering/wdr/005-private-handoffs-and-continuity.md). Invoking this skill or its task authorizes its steps
(WDR 002, Decision 1). Apply them with the adopting project's instructions, and use
`agents/skills/AGENTS.md` when you edit a canonical skill.

## 1. Budget and managed cycle

Keep pickup within 20,000 added tokens over the fresh-session base, including the skill,
guidance, files, and tool replies (WDR 005, Decision 2). Prefer a smaller result. If you
cannot measure tokens, budget with bytes as a conservative ceiling for the text you request.
Take size and field limits before displaying output. At the budget, report what remains
unverified or unread with pointers or cursors. Read extra project facts by heading, within
this budget. Leave work files and transcripts for after the report. In a managed pickup
work starts in the next turn. In a manual pickup it can start in the same turn.

Use `koinon guide --agent FAMILY --section managed-cycle` for optional detail when available.
Read your cycle with `context_cycle_status` or
`koinon cycle-status --as deepseek:$DSH_SESSION_ID`. For a cycle in
`reset_verified` or `waiting_pickup`, restore the handoff file named by that reply.
After orientation, use `context_cycle_pickup` with the current ID, revision, file,
outcome and brief report. DeepSeek uses
`koinon cycle-pickup --as deepseek:$DSH_SESSION_ID ID REVISION FILE OUTCOME REPORT`.
On a stage refusal, read the cycle again and report when it is at one of these stages.
Keep the reporting deadline.

## 2. Read the progress note, then find the newest handoff

Use your stable agent ID unless the maintainer names a different agent or file. Resolve the
project's Handoff path or the default below.

```sh
if common=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null); then
  wt=$(git config --file "$common/config" --get core.worktree 2>/dev/null || true)
  if [ -n "$wt" ]; then
    if ! root=$(CDPATH= cd -- "$common" && CDPATH= cd -- "$wt" && pwd -P); then
      echo "no handoff root: core.worktree could not be resolved"
      root=""
    fi
  else
    root=$(dirname "$common")
  fi
else
  root=$PWD
fi
if [ -n "$root" ]; then
  dir="$root/_handoff/<agent-id>"
  note="$dir/progress.md"
  file=$(ls "$dir"/[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]-[0-9][0-9][0-9][0-9][0-9][0-9]*.md 2>/dev/null | LC_ALL=C sort | tail -1)
  if [ -z "$file" ]; then
    echo "no handoff for <agent-id>"
  else
    echo "newest handoff: $file"
  fi
fi
```

A managed cycle uses its named file. Otherwise use the newest timestamped file. When there is
no snapshot, ask the maintainer what to resume. Start with `progress.md` if it fits
within 4096 bytes. Reconcile an older note with the snapshot before relying on it.
Read Maintainer direction, Judgements in force and My proposals not
yet raised even when the note is usable. Read the
goal, authority, blockers, identity and next-action sections needed to verify or fill
its gaps, at most 6144 bytes from the snapshot even for a larger
legacy file. Reconcile differences and name other unread sections in the report. Follow a
pointer only for the one primary-source check below.

## 3. Verify the work

Check exact branch, head and dirty state. Read state and required fields only for the issue,
PR, work item, CI job and decision references in the handoff. For a sprint, verify the plan path, governing branch, full chunk list and its state, and the
user-visible acceptance check from the named plan's relevant rows. Report a missing tracked
plan as a defect and continue the work that can proceed after the report. Keep current claim and lease checks before any write. Check each volatile claim
once and report an unavailable source as unverified. Observe running jobs without restarting them. Restate this session's role from the
maintainer's quoted direction or say there is no role direction or role correction recorded.

## 4. Reconnect and check new direction

Use current session registration and successor evidence. Compare the held participant and
role with the saved identity. When needed, call `peers` with `same_repository: true` and
`active: true`. The CLI uses `--same-repository` and `--active`. On older runtimes inspect
the saved peer by name. Retain current participant claims only for the same
verified holder. A succession refusal leaves identity and claims unverified until resolved.

Read one inbox page (limit 5), from the session's and held participant's acknowledged cursors.
Omit cursors when they start at acknowledgement. On older runtimes, use saved
cursors and report gaps.
Compare message `created_at` with the snapshot and note. Flag newer direction and older
messages not already covered. Report a refused or unread inbox with its error.
The maintainer's latest direction applies. Acknowledge only handled
messages. Carry unread cursors and pending work into the report.

- Read one summary page per `decision_list` filter, `waiting` and `in_progress`, with the
  exact registered `repository` and `limit: 5`. Use `--repository` on the CLI. With no
  repository or on an older daemon, check named references and report the
  summary reads as unverified with the reason.
  Carry any approved in-progress item missing from the snapshot into the work after
  the report. Read it there and carry out its remaining approved steps or close it
  if evidence shows it is complete. Carry the page cursor there for further recovery.
- Read one `decision_pending` page with `summary: true` and `limit: 5`, or
  `koinon decision pending --summary --limit 5`. Carry unhandled
  deliveries forward and acknowledge them after handling. If summaries are unavailable,
  report pending verdicts as unverified with the reason and carry the read forward.
- Use `decision_get` only for handoff-named cards, within the remaining budget. Record
  active decision/task revisions as waiting. Report an approved, returned, reopened,
  withdrawn, missing or fyi item as a difference. Close completed items after the
  report with `decision_close` and evidence. An interrupted or unavailable read
  leaves the claim unverified. The agent's proposals stay distinct from maintainer waits.

## 5. Report

Briefly name the goal, blockers and tasks, differences, identity and claim, pending messages
and verdicts, and the next action. Keep quoted maintainer directions separate and name
proposals as your own. Report each listed subagent and its result, or say it has yet to arrive. Say what
you question first about whether the work in flight still serves the goal. Read one primary
source for the top unresolved doubt. Reserve room for that check ahead of optional
reads and use the relevant passage. If the source cannot be read, keep it unverified
and put the check first in the reported next action. With no open doubt say so.
Give today's handoff count if known without loading other snapshots.

For a managed pickup with work ready, use `resumed_next_turn` in the cycle report and end
this turn. Read the daemon's continuation from your own inbox in the next turn and start
the reported work action. Use `paused` when there is no action ready. On an older runtime
that only accepts `resumed` or `paused`, send the report before continuing the work.
For an ordinary manual pickup, start the next action unless the request was for orientation only.

## Repository facts

Read only the applicable declared headings in this worktree's Version 1 facts.

<!-- koinon:repository-facts -->
```json
{
  "version": 1,
  "filename": ".koinon/skills/pickup.md",
  "fields": [
    {
      "heading": "Handoff path",
      "required": false,
      "default": "_handoff/<agent>/ in main checkout"
    },
    {
      "heading": "Extra resume checks",
      "required": false,
      "default": "none"
    }
  ]
}
```
