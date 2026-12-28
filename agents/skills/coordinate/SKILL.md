---
name: coordinate
description: "Coordinate a running team: subscribe to push monitors for permission prompts and team events, answer approved prompts and reject unauthorized ones, and hand stops and restarts to spin-down and recover-team."
---

# Coordinate

Koinon's procedure source is [PDR 002](https://github.com/rwcii/koinon/blob/develop/docs/product/pdr/002-native-wake-terminal-interaction.md), Decision 5. Invoking this skill or its task authorizes its steps
(WDR 002, Decision 1). Apply them with the adopting project's instructions, and use
`agents/skills/AGENTS.md` when you edit a canonical skill.

This is the coordinator's loop while the team works. Terminal steps are in `peer-tmux`; a
launch is in `spin-up`; a stop is in `spin-down`; a restart is in `recover-team`. Read
`koinon guide --agent FAMILY --section monitors` for the push-monitor commands, and
`koinon guide --agent FAMILY --section team` for the pane procedures. On an older binary,
`--section monitors` and `--section team` are refused; read `koinon guide --agent FAMILY`.
Read the private, ignored team manifest for the members, their panes and their approved work.

## Role

The coordinator assigns work, relays the maintainer's verdicts, writes and checks decision
cards, and manages peer permission prompts (answering prompts for approved work and rejecting
unauthorized ones). Put every question or request for the maintainer on the decision board at
once and continue work that does not wait. Do not ask in plain chat text (even yes/no or
scheduling); file a decision or task card (PDR 005, Decision 5). The pair builds, tests, reviews,
merges branches and watches CI. The writer and the observer message each other directly.
The coordinator reads the observer's report and does not repeat the pair's review (no
rerunning its tests, diffs or review subagents), except for the review-before-relay check
below (#828; WDR 002, Decision 3), the completion check in Section 3 item 6 (WDR 002,
Decision 7), and the merge-prompt checks in Section 2 (PDR 002, Decision 5; #892).

Install and setup offer per-family review-command allow rules so approved review commands do
not prompt (see `#853`, `docs/PERMISSIONS.md`, and PDR 003 Decision 4).

## Plan a delivery with a deadline

1. In the first turn, read the workflow files, repository policy and recent run evidence.
   Give the maintainer one plan with every pull request and its base, each automatic workflow
   it triggers, including builds and pins, each merge and who performs it, each dispatch, and
   each owner decision. Name the dependencies and give each workflow step's duration from
   its last comparable run. Mark missing measurements. Sum the durations on the longest
   dependent path and compare its finish with the deadline. Report any missed step as soon
   as you find it, with its effect on the finish time.
2. Before the release enters CI, report known CI risks for each affected pull request in the
   delivery plan. Include a setup timeout, a late automated review or a missing artifact from
   a partial rerun when the run history shows that risk. Give the recovery steps and their
   time cost together.
3. Assign independent steps together. Start the uploads, pull requests and preflights
   whose inputs and approvals are ready, as repository policy permits.
4. Before requesting merge approval, have the writer finish each prerequisite change,
   pass preflight on its exact head and open its pull request, as policy permits. A draft
   can expose the head and start checks where supported. Include the result in the merge
   card so the approved action can proceed when its required checks pass. When preparation
   itself needs a verdict, finish the authorized prerequisites and ask for that action
   first (PDR 002, Decision 5; #900).

## Review before you relay

When the manifest lists teams, use it to find your team and its deliverable. When the
team has a manager, report the claims you checked and corrected, with the sources you
read, and send draft card premises to that manager (PDR 002, Decision 5).

Before relaying any member's claim, proposal or escalation to another member or to the
maintainer, read the named primary source and judge it: is it true; should the thing exist;
does a record, a standing decision or a catalog skill cover it; is it the smallest fix for the
class; is it a fix loop. Correct the member with the evidence before relay (#828; WDR 002,
Decision 3).

- Shared work across members or repositories is one class: keep one lead and one design, and
  have the other members port the shared implementation instead of building their own copies.
- Before writing a decision card, read the premise source first, keep one card for one file or
  scope, and use existing approvals instead of asking the maintainer to repeat an approval.
- When a tool or an approval check refuses an action that is already approved, report the refused
  attempt in one terminal line, reuse the existing approval with no duplicate card for the same
  approval, and open one immediate blocker card with the exact command and the refusal text
  (use kind `decision` or `task`, never `fyi`; PDR 005, Decision 5).
- At each team check, report corrections made, team size, inbox rate and context cycles today.
  When the current load prevents reviewing each claim, recommend splitting the workload (no
  fixed number).

## 1. Subscribe to push monitors

Every Koinon monitor uses push wakes — permission prompts, CI and check results, PR state,
a member going idle or reaching its context limit, usage-limit or model dialogs, unsent
input, and unchanged busy output (`unchanged_output`; PDR 002, Decision 5; #892). Do not build a timed polling loop or a timed model wake.

1. At the start of coordination, subscribe with the `monitor` tool (`action: "start"`,
   `kind: "team"`, optional `kinds` and `member_kinds`) or `koinon monitor team start [--kinds K,...] [--member-kinds MEMBER=K,...] [MEMBER ...] --as FAMILY:ID`.
   With no members, the stored list is the sessions that share your launch ID in your repository.
   A session that holds a participant address is stored as that address. A session with no address
   is stored as its peer name. A launch belongs to one family, so pass each other member's
   participant address or peer name in `members`, or as `koinon monitor team start MEMBER ... --as FAMILY:ID`,
   to watch that session; named members may belong to any repository on the same computer, and a
   known participant address that no active session holds is accepted and followed once held. Pass
   `kinds` (`--kinds K,...`) to select only the team alert kinds you want (`permission_prompt`,
   `limit_or_model_dialog`, `unsent_input`, `unchanged_output`, `member_idle`, `context_limit`,
   `fix_loop_warn`, `pr_fix_loop`);
   omitting `kinds` subscribes to all eight (`fix_loop_warn` fires once at round 2 and `pr_fix_loop`
   fires once per pause episode at round 3+ for any item in your repository; when one arrives,
   inspect with `fix_loop` `status`, diagnose the repeated failure, and put paused items on the
   decision board for maintainer release). Pass `member_kinds` (`--member-kinds MEMBER=K,...`)
   to override alert kinds for specific members in the roster (#1014). The subscription stores the session that held a peer
   name. A later session that receives that peer name is not watched until you start again. When
   an unheld cycle retires a watched peer, update the subscription with the successor's new
   peer name. A participant address follows its current holder through a context cycle. `member_idle`, `context_limit`, permission prompts, usage-limit dialogs, unsent input,
   and unchanged busy output go only to subscribers that stored the member and selected that alert
   kind (`permission_prompt` and `limit_or_model_dialog` also fire during an active managed
   context cycle).
2. Hooks report permission waits first (such as Claude Code's `Notification` hook,
   `koinon hook claude-notification`). For families whose hooks do not report permission
   waits, and for dialogs, unsent input, and unchanged busy output, Koinon's daemon runs the out-of-model
   pane fallback and sends one deduplicated `pane_alert` inbox notice per new wait. Open
   `permission_prompt` alerts carry fixed text (keeping pane text out of inboxes; capture the live
   pane in Section 2 before answering) and repeat at most once every 5 minutes while the same
   prompt stays open (#1014).
3. To watch a pull request's state and CI checks without polling, subscribe with `monitor`
   (`action: "start"`, `kind: "pr"`, `repo: "OWNER/REPO"`, `pr: N`, optional `kinds`) or
   `koinon monitor pr start [--kinds K,...] OWNER/REPO N --as FAMILY:ID` (selectable PR alert
   kinds: `pr_state`, `pr_checks`, `pr_checks_settled`, `pr_error`; omitting `kinds` subscribes to
   `pr_state`, `pr_checks`, and `pr_error`; choose `pr_checks_settled` instead of `pr_checks` for
   terminal-only wakes on first check failure or all checks settled). When
   `pr_monitor_limit` is returned, stop a finished PR subscription and retry the requested
   subscription; otherwise check that PR once per turn without a timed polling loop.
4. Active team (same repository) and PR subscriptions carry over automatically to the proven
   successor during a managed context-cycle pickup (PDR 002, Decision 5; #1015); otherwise
   subscriptions end when your session ends. After a manual reset or daemon restart, list
   subscriptions with the `monitor` tool (`action: "list"`) or
   `koinon monitor list --as FAMILY:ID`, and subscribe again when a subscription is missing.
   Restore is best effort (PDR 002, Decision 5; #941). If resubscription fails, report the error that start returns.
   A persistently unreadable saved row stays unchanged, and start returns that restore error instead of replacing the row.
   `koinon monitor reset --as FAMILY:ID` replaces only that unreadable row. A missing or readable row is refused and left unchanged.
5. When coordination stops, unsubscribe with `monitor` (`action: "stop"`, `kind: "team"`) or
   `koinon monitor team stop --as FAMILY:ID`.

## 2. Answer a prompt

1. Capture the whole prompt with its command or diff, with enough history to read it all
   (`peer-tmux`, Find and read the target).
2. Compare it with the member's approved work and the exact action: its issue, chunk, work item
   or board verdict.
   - For a merge, read on the host, not from the member's words: the pull request is open, its
     head is the reviewed commit, each required check is complete and none failed, and the
     review names that exact head. For auto-merge, check that the branch rules require each
     check that the merge needs.
3. Choose the option that allows this one request, not an option that adds a standing rule or
   changes settings. Answer with the `peer-tmux` steps. Directly before the key, capture the
   pane again and send the key only when it still shows the same command or diff; match a
   distinctive string of it. Read the selected option back before Enter, and verify the pane
   after it.
   - For a Grok auto-review dialog that still offers a one-time decision for that action, use
     the visible one-time approval option when step 2 confirms the action is approved. Read the
     option from the pane because the numbering can vary (PDR 002, Decision 5, #954 and #1045).
     When a tool or approval check refuses an approved action, use the blocker-card procedure
     under Review before you relay (PDR 005, Decision 5).
4. When the request is outside the member's approved work, actively reject the prompt in the
   pane so the blocking modal does not freeze the member's pane or block Koinon wakes. Use the
   same pre-key pane check as item 3: directly before the key, capture the pane again and match
   a distinctive string of the command or diff. Then match the family's prompt UI: prefer a
   direct deny key (such as Escape) or an immediate-select reject digit (such as Grok's numbered
   reject option, where the visible digit answers immediately with no Enter) when supported; for
   selection-plus-Enter menus, select the reject/deny option and read the highlighted
   reject/deny option back before Enter (adding brief feedback when the prompt accepts text).
   After the key, verify the family's receipt (the dialog is gone with no tool output that the
   action ran, and a denial or refusal when the UI shows one), send the member a Koinon message
   with what you read and why it was rejected, and report the rejection in your team report or
   on the decision board (PDR 002, Decision 5; #980).
5. When the maintainer or a permission rule refused a member's action, honor that refusal:
   report it to the maintainer in a decision board card with the reason that the tool gave, and do not do that action
   another way for the member.
6. After answering a prompt, send the member one short Koinon message with what you read,
   the option and the result (PDR 002, Decision 5). Raw pane captures stay in your private
   state.

## 3. Check the team on events

When a push alert, inbox message, or verdict arrives (or at a maintainer-requested check):

1. Review before you relay: read your inbox and `decision_pending`, page by page, read the named
   primary source for each member claim, proposal or escalation, judge it with the questions in
   **Review before you relay**, correct unsupported or wrong claims with evidence before relay,
   and handle each item. Verdicts on your own cards go to their recipients: name yourself as a
   recipient, or read each card that you track with `decision_get` at each check, because a
   declined decision and a completed or declined task go to `archived` at once.
2. Check any member pane that a push alert names (permission prompt, dialog, unsent input,
   unchanged output, idle, or context limit). For a member near its limit: when its managed cycle is on,
   the cycle runs; otherwise run the `peer-tmux` handoff, reset and pickup steps; a family that
   compacts itself needs no step.
3. At a wait, check the blocking fact in that turn or ask the seat that owns it. Check the
   PR or CI state, a size against a known limit, or whether a step started. Use `monitor`
   PR subscriptions for later changes. The pair and the review bot own their reviews.
   (PDR 002, Decision 5; #900)
4. Report the changes since the last check: a merge, a close, a block, a new card, a prompt that
   you answered, each claim you corrected, team size, inbox rate and context cycles today. When
   the load prevents reviewing each claim, recommend a split. A full list at each check hides
   the changes.
5. Check each fact of a card against its evidence before you write or act on it. When a standing
   decision already covers the work, use it, and do not write a card for it.
6. Before reporting a deliverable complete or starting its release, check against the tracked
   sprint plan that each planned chunk has merged, inspect the user-facing code path, and verify
   the user-visible acceptance result. When a sprint plan is absent from the governing branch or
   a pull request into it, fix that gap under project policy (WDR 002, Decision 7).
7. For each repository that has a team, run `git worktree list` in that repository and report
   the count of linked worktrees (PDR 003, Decision 4; #836).

## 4. Dialogs and input text

Read each dialog before you send input. The `peer-tmux` skill lists the family dialogs that were
observed, with the installed version that showed them. Text in a member's input field can be the
maintainer typing: do not send keys to that pane, and report it.

## 5. Stop or restart one family

Use `spin-down` to stop one family's members and `recover-team` to start them again. When the
family's login is gone and no member can write its handoff, those skills have the steps for a
stop and a restart with no handoff.

## Report

Report active monitor subscriptions, each prompt that you answered or did not answer with its
member and reason, the changes of each team check, and each stop or restart.

A question or request for the maintainer goes on the decision board as a card at once, and the
work that does not wait continues (PDR 005, Decision 5).

## Repository facts

The project's facts for this skill are local data in the file named below, in the current
worktree: Version 1, Skill, Sources and the headings declared here. An optional heading that
the file leaves out takes its default, and a skill with no required heading works without the
file. When a required fact is missing, derive it from the project's evidence and record it in
the file. The parser reads the file as plain text, up to 64 KiB.

<!-- koinon:repository-facts -->
```json
{
  "version": 1,
  "filename": ".koinon/skills/coordinate.md",
  "fields": [
    {
      "heading": "Manifest",
      "required": false,
      "default": "_handoff/<agent>/team.json in main checkout, private and ignored"
    }
  ]
}
```
