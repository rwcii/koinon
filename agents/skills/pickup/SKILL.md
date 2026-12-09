---
name: pickup
description: "Verify and resume work from this agent's own handoff under the Git-ignored _handoff/. Report the next action before a managed work turn. Use at session start or when asked to pick up, resume or continue. Read another agent's handoff when the maintainer names it."
---

# Pickup

Koinon's procedure source is [WDR 005](https://github.com/rwcii/koinon/blob/develop/docs/engineering/wdr/005-private-handoffs-and-continuity.md). Invoking this skill or its task authorizes its steps
(WDR 002, Decision 1). Apply them with the adopting project's instructions, and use
`agents/skills/AGENTS.md` when you edit a canonical skill.

## 1. Budget and managed cycle

Keep managed and manual pickup orientation within 20,000 added tokens above the
fresh-session base (WDR 005, Decision 2). Include the skill, guidance, files and replies.
Use a conservative byte ceiling if tokens cannot be measured. Bound output and report unread or unverified
evidence with pointers or cursors. Leave work files and transcripts for after the report.

Call `context_cycle_orient` (or `koinon cycle-orient --as deepseek:$DSH_SESSION_ID`)
first for the canonical handoff dir (`family` or `family-role`, never peer name),
`managed_cycle_guide`, `progress_note`, `handoff`, `today_handoff_count`, and `cycle`
in one read-only call. After a manual reset, read `koinon guide --agent FAMILY`
and `koinon guide --agent FAMILY --section family`.
On an older binary, `--section family` is refused; read `koinon guide --agent FAMILY`.
On an older daemon, read `koinon guide --agent FAMILY`
(`--section managed-cycle` for managed pickup) and `context_cycle_status` (or
`koinon cycle-status --as deepseek:$DSH_SESSION_ID`). For a cycle in
`reset_verified` or `waiting_pickup`, restore the handoff file named by that reply.
Then call `context_cycle_pickup` (DeepSeek:
`koinon cycle-pickup --as deepseek:$DSH_SESSION_ID ID REVISION FILE OUTCOME REPORT`)
with ID, revision, file, outcome and brief report. On a stage refusal,
read the cycle again and report when it is at one of these stages. Keep the deadline.

## 2. Read the progress note, then find the newest handoff

Use the files and count from `context_cycle_orient`. Otherwise use your family (or
`family-role`, never peer name or address) unless the maintainer names another agent
or file, and resolve the Handoff path or default:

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

Use the cycle's named file, or else the newest timestamped file; with no snapshot,
put a card on the decision board that asks the maintainer what to resume. Start with `progress.md` if <= 4096 bytes; if missing,
unreadable or oversized, use the snapshot and say why. Reconcile an older note with the
snapshot and check a newer or different note against live state. Read Goal, Blockers and
tasks, Next steps, Maintainer direction, Judgements in force and My proposals not
yet raised even when the note is usable. Legacy files use Goal and success
criteria and Resume here for the goal and action. Read authority and identity as
needed. New snapshots are <= 6144 bytes. Read required legacy sections within budget,
report differences, and reserve room to check the primary source (WDR 005, Decision 2).

## 3. Verify the work

Verify branch, head and dirty state. Read required fields of named issues, PRs, work items,
CI jobs and decisions. For a sprint verify the plan path, governing branch, full chunk list
and its status, and user-visible acceptance check; report a missing tracked plan as a defect
and continue the work that can proceed after the report. Verify claims and leases before writes.
Check volatile claims once and mark unavailable sources unverified.
Observe running jobs without restarting them.
Reuse successful jobs for the current head without rerunning them.
Continue open work while another person handles a blocker, within the turn boundary below.
Restate this session's role from maintainer direction. With no role direction or role correction, keep the current role.

## 4. Reconnect and check new direction

Compare current registration, successor evidence, held participant and role with the saved
identity. When needed, call `peers` (`same_repository: true`, `active: true`; CLI:
`--same-repository --active`), or inspect the saved peer on older runtimes. Retain participant
claims only for the same verified holder; a succession refusal leaves them unverified.

Read one inbox page (limit 5) from the session's and held participant's acknowledged cursors
(omit cursors at ack; on older runtimes use saved cursors and report gaps).
Compare message `created_at` with the snapshot and note. Flag newer direction and older
uncovered messages. Report a refused or unread inbox with its error. The maintainer's latest direction applies.
Acknowledge only handled messages. Carry unread cursors and pending work into the report.

- Read one summary page per `decision_list` filter, `waiting` and `in_progress`, with the
  exact registered `repository` and `limit: 5` (CLI: `--repository`). With no repository or
  on an older daemon, check named references and report summary reads unverified with the
  reason. After the report, recover remaining pages and complete or close approved items.
- Read one `decision_pending` page with `summary: true` and `limit: 5` (CLI:
  `koinon decision pending --as FAMILY:ID --summary --limit 5`). Carry unhandled deliveries forward and
  ack after handling; if unavailable, report unverified with the reason.
- Use `decision_get` only for handoff-named cards (WDR 005, Decision 5). Record
  active decision/task revisions as waiting; report approved, returned, reopened,
  withdrawn, missing or fyi item as a difference. Close completed items after the
  report with `decision_close` and evidence. An interrupted read leaves the claim unverified.
  The agent's proposals stay distinct from maintainer waits.

## 5. Report

Briefly name the goal, blockers and tasks, differences, identity and claim, pending
messages and verdicts, and the next action. Give the recorded goal when asked.
Keep the maintainer's and peers' steps with their owners. Separate quoted maintainer
directions and your proposals. Report subagents and their results or pending state.
Say what you question first about whether the work in flight still serves the goal.
Read one primary source for the top unresolved doubt. Reserve room before optional
reads for the relevant passage. If unreadable, mark it unverified and make the check
the first next action. Say when there is no open doubt.
Give today's handoff count from the filenames in your own handoff directory.

For managed pickup with work ready, report `resumed_next_turn` and end the turn
(PDR 006, Decision 4). Next turn, read the continuation in your inbox and start the reported
work. Report `paused` when no work is ready. If the runtime only accepts `resumed` or
`paused`, report before continuing.
For an ordinary manual pickup, start the next action unless the request was for orientation only.
Continue in the same turn after reporting and read any remaining pages as needed.

## Repository facts

Read applicable Version 1 facts. Use the defaults if the file or heading is absent.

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
