---
name: handoff
description: "Write a timestamped snapshot of this agent's current work to its own directory under the Git-ignored _handoff/ so the next session of the same agent can resume it. Use at the end of a session, before a long or risky operation, when context is nearly full, or when the maintainer asks to hand off or save state. Each run adds a new file beside the earlier ones."
---

# Handoff

Koinon's procedure source is [WDR 005](https://github.com/rwcii/koinon/blob/develop/docs/engineering/wdr/005-private-handoffs-and-continuity.md). Invoking this skill or its task authorizes its steps
(WDR 002, Decision 1). Apply them with the adopting project's instructions, and use
`agents/skills/AGENTS.md` when you edit a canonical skill.

The `pickup` skill reads what this skill writes.

A handoff is a snapshot of one agent's work, true at the time it is written. The reader is the
next session of the same agent. Each agent writes its own directory, so handoffs from different
agents stay apart. Handoffs are session state: they stay in the ignored `_handoff/` directory of
the main checkout.

Beside its snapshots, each agent keeps one short progress note, `progress.md`, in the same
directory (step 6). The note is updated in place; each snapshot is a new file.

## 1. Name the agent

The agent ID is the native agent family in lower case, such as `claude`, `codex`,
`deepseek`, `agy` or `opencode`. When two
agents of one family work in this repository at the same time, the maintainer assigns each a role
suffix, for example `codex-review`. Use the same ID every session.

## 2. Create and check the directory

Resolve Handoff path from the project facts or the declared default. The examples below use
that default; apply an evidenced override consistently for writing and pickup.

All handoffs belong in the `_handoff/` directory of the main checkout (the repository
directory that holds `.git`), because a linked worktree and every file in it are removed when
its work merges. A relative `_handoff/` path in a worktree names the worktree's directory. A
session that runs outside a Git checkout, such as one in a workspace directory that holds
several repositories, keeps its handoffs in the directory where it started: Koinon registered
that directory for the session, a managed cycle reads the handoff there, and Git checks
nothing there. The commands below find the right directory from any worktree, or from the
directory where the session started. Run them every time; they create what is missing and
change nothing that already exists:

```sh
if common=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null); then
  wt=$(git config --file "$common/config" --get core.worktree 2>/dev/null || true)
  if [ -n "$wt" ]; then
    if ! root=$(CDPATH= cd -- "$common" && CDPATH= cd -- "$wt" && pwd -P); then
      echo "not ready: core.worktree could not be resolved"
      root=""
    fi
  else
    root=$(dirname "$common")
  fi
  if [ -n "$root" ]; then
    dir="$root/_handoff/<agent-id>"

    # 1. Make sure Git ignores _handoff/ before anything is written there.
    if ! git -C "$root" check-ignore -q "_handoff/<agent-id>/probe.md"; then
      mkdir -p "$common/info"
      printf '%s\n' '/_handoff/' >> "$common/info/exclude"
    fi

    # 2. Create the directory, private to this account, when it does not exist.
    [ -d "$dir" ] || (umask 077 && mkdir -p "$dir")

    # 3. Verify.
    if git -C "$root" check-ignore -q "_handoff/<agent-id>/probe.md" \
       && [ -z "$(git -C "$root" ls-files -- _handoff)" ] && [ -d "$dir" ]; then
      echo "ready: $dir"
    else
      echo "not ready: _handoff/ is not ignored, Git tracks files in it, or it could not be created"
    fi
  fi
else
  # Outside a Git checkout: the directory where the session started.
  dir="$PWD/_handoff/<agent-id>"
  [ -d "$dir" ] || (umask 077 && mkdir -p "$dir")
  if [ -d "$dir" ]; then echo "ready: $dir"; else echo "not ready: $dir could not be created"; fi
fi
```

- The repository's `.gitignore` lists `_handoff/`. When the checked-out branch does not, part 1
  adds the rule to `info/exclude` in the Git common directory. That file is local and applies to
  every worktree, so no tracked file changes.
- Part 2 creates `_handoff/` and `_handoff/<agent-id>/` with mode 0700 when they are missing.
  It leaves an existing directory and its mode as they are.
- `git check-ignore` asks Git itself, so it confirms that a file in the directory is ignored,
  whatever rule matches. `git ls-files` confirms that Git tracks nothing there; an ignore rule
  does not untrack a file that was committed earlier.

When the output is `not ready`, stop: tell the maintainer which check failed, with the output,
and write no handoff.

## 3. Take the timestamp from the shell

```sh
date -u +%Y-%m-%d-%H%M%S
```

Use UTC so that every agent's files sort in one order. The file is
`$dir/<timestamp>.md`, or `<timestamp>-<label>.md` when the maintainer gives a label.

## 4. Seed from the progress note and the last handoff of this agent

Use the progress note (step 6) only when it is newer than the last snapshot. Run this after the
block of step 2, which sets `dir`:

```sh
note="$dir/progress.md"
last=$(ls "$dir"/[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]-[0-9][0-9][0-9][0-9][0-9][0-9]*.md 2>/dev/null | LC_ALL=C sort | tail -1)
if [ -f "$note" ] && [ "$(wc -c < "$note")" -le 4096 ] && { [ -z "$last" ] || [ "$note" -nt "$last" ]; }; then
  echo "seed: note${last:+, then $last}"
elif [ -n "$last" ]; then
  echo "seed: $last; note older, absent or unusable"
else
  echo "seed: none"
fi
```

With `seed: note`, start from the note, then take what it does not cover from the last
snapshot, always with its Goal, Blockers and tasks, Next steps, Maintainer direction and My
proposals not yet raised sections. With
`seed: SNAPSHOT; note older, absent or unusable`, start from that snapshot and say in the new
handoff that the note was not used. Carry forward what is still true and still open, and leave
out work that is finished or abandoned. The new file is a complete snapshot, not a difference
from the last one.

## 5. Verify, then write

Check each volatile fact with a command before you write it: branch, tip commit, clean or dirty
state, pull request and issue states, CI state, and the state of each decision item that the
handoff names, with `decision_get` or the installed guide's command path. Write:

```markdown
# Handoff — <agent-id> — <timestamp> [<label>]

## Goal
- Goal: <the outcome that the work serves>; source: <the maintainer's words with their date and
  where they were given, or the issue or sprint that assigns it>, or unknown
- Success criteria: <the checkable conditions that complete the goal>

## Blockers and tasks
- Blocker 1: <what stops progress towards the goal now>; evidence: <a failing check, an open
  review finding, missing evidence or a decision item, with its identifier>
  - Task 1.1: <the work that clears it, and its approach>; state: <done, underway with its
    branch, commit, pull request or running job, or not started>; done: <what is finished>;
    remaining: <what is not>; depends on: <a task, or nothing>
- Open work without a blocker: <tasks that move the goal and wait on nothing, with the same fields>

## Next steps
1. <the first open task that you would do now: the next action>
2. <the open tasks after it, in order, to the goal; a step that belongs to the maintainer or to
   another agent names whose it is; put review-first checks ahead of new implementation>

## Where things stand
- Branch, base, tip commit, clean or dirty
- Open pull requests and issues this work touches, with their states
- Delivered: <identifiers>
- Sprint plan (when working on a sprint): plan path, governing branch, full chunk list with
  each chunk's state, and the user-visible acceptance check

## Maintainer direction
- "<the maintainer's words>" (<date>, <where: terminal, dashboard or board card REFERENCE>),
  answering: <the question or proposal it answered>
- Role direction: "<the maintainer's words assigning this session's role>" (<date>, <where>),
  with each correction of the role

## Judgements in force
- Deliverable or member: <what it builds and why>
- Design decision in force: <the decision, its primary source, and who made it (the decider)>
- Doubts: <open doubts bearing on work in flight; none when none apply>
- Claims: accepted: <verified claims accepted>; unverified: <claims not yet verified>
- Rulings given: <rulings issued during this session>
- What to check next: <the next verification or primary-source check>
- Changed understanding: <what changed in this session's understanding since the last handoff>

## My proposals not yet raised
- <a draft, open point or idea of yours that the maintainer has not seen>

## Resume here
- Next action: <step 1 of Next steps>
- Decisions waiting for the maintainer: <each decision item's reference, its state and revision as
  read now, and what waits on it; none when no item holds one>
- Anything mid-operation: <uncommitted edits and running jobs, each with the task that it serves>
- Running subagents: <each one's task, ID, state and where its result goes>

## Bridge identity
- Agent family, peer name, participant address, role and holder flag, and the installed guide command
- Last succession result or refusal, when the installed runtime reports one
- Codex or DeepSeek: this session's thread or session ID and its state directory
- In tmux: the values of `$TMUX` and `$TMUX_PANE`, which identify this terminal

## Context not recorded elsewhere
- <findings and rationale that are expensive to find again>

## Pointers
- <repository paths, issues and pull requests that hold the durable facts>
```

Obtain current guidance with the installed `koinon guide --agent <family>`; its Team operations
section has the runnable steps. Use MCP discovery to observe this session's peer name and
repository; the guide itself describes the runtime and returns no live observations. Record the
values you observed, and write unknown values as unknown. In a not-yet-upgraded installation,
follow that installed runtime's guidance.

Record the participant address, role, holder flag and last succession result from the
installed runtime's discovery/registration output, not from the peer name or directory.
An older runtime that has no participant fields is recorded as such. Record the current work
consumer, claim generation and lease when present, so pickup can distinguish continued
participant claims from predecessor-owned native claims. The claim and the address stay with
the participant while you write the handoff; native-session ownership follows the installed
guidance.

Record the native session ID from the family's trusted environment or the MCP caller metadata
when available: CODEX_THREAD_ID, CLAUDE_CODE_SESSION_ID, DSH_SESSION_ID, or the native
Antigravity/OpenCode identity. Record TMUX and TMUX_PANE when present. These private values go
in the ignored file.

List each subagent or background job that still runs: a context clear does not stop a Claude
Code background subagent, and its result arrives in the next conversation, which knows its task
only from this list (WDR 005, Decision 4).

The Goal section names the outcome that the work serves, not the current pull request or task: a
pull request is a task under a blocker. Its source is what assigned it, the maintainer's words
with their date or a verified issue or sprint, with the scope that the source gives; do not make
a larger goal from the pull request, and do not record your own proposal as the goal. When no
source records a goal, write unknown and continue the work that you are authorized to do. A
blocker is a fact, with its evidence, that stops progress towards the goal now; unfinished work
that waits on nothing is open work, not a blocker, and a fact that you could not check stays
unverified, not a blocker. When no blocker is verified, write none. Each blocker has one or
more tasks. The next steps are the open tasks in order, and Next action is the first; a step
that is the maintainer's or another agent's is named as theirs and gives you no new authority
(WDR 005, Decision 6).

Maintainer direction holds each direction that is still in force, in the maintainer's own words,
with its date, where it was given and the question or proposal it answered; a summary in your
words can narrow it. My proposals not yet raised holds your own drafts, open points and ideas
that the maintainer has not seen: write them as yours, not as questions from the maintainer or
as rules. The pause of a managed cycle is for that cycle; it is not a direction for the next
session.

Include the maintainer's role direction for this session and each correction of it under
Maintainer direction. Judgements in force holds, per deliverable or member, what it builds and
why, the design decision in force and its decider with primary sources, doubts bearing on work
in flight (never buried under My proposals not yet raised), accepted and unverified claims,
rulings given, what to check next, and what changed in understanding since the last handoff; a
handoff with no active judgements writes none and is not blocked by any runtime gate (#828;
WDR 005, Decision 5). Put review-first steps at the top of Next steps when an open judgement,
finding or review awaits verification before further implementation.

A decision waits for the maintainer only when a decision item on the board holds it. Name that
item by its reference, with the state and revision that you read when you write the handoff;
a verdict that you did not handle yet is named with it. A draft that the maintainer has not
seen goes under My proposals not yet raised, never as waiting or pending. A point that you
raised in a conversation without an item keeps where and when you raised it, and is not a
decision waiting for the maintainer. When the board cannot be read, write the claim as
unverified, with the error. The maintainer's direct instructions, the quoted directions and the
approvals that the maintainer gives in a conversation or a native prompt keep their own sources;
this rule adds no item before you act on them (WDR 005, Decision 5).

Use commit hashes, branch names, issue and pull request numbers, and repository-relative
paths. Leave out a section that has no content. The file stays on this machine: name a key or
credential by where it is kept, and summarize peer messages in your own words.

Then update the progress note in the same step (step 6), so that it agrees with the new
snapshot. Report the path of the new file.

## 6. Keep the progress note

The note is `$dir/progress.md`, in the resolved Handoff path, at most 4 KiB, with these fields:

```markdown
# Progress — <agent-id>
- Goal: <the goal and its source>; done when: <the success criteria>
- Blockers: <each blocker and its evidence, then its tasks with their states; or none>
- PR and head: <number and commit, or none>
- Completed: <stages and checks that are done>
- Decisions: <confirmed choices and their sources; maintainer directions are quoted in the snapshot>
- Waiting for the maintainer: <decision item references and states as read, or none>
- Next steps: <the open tasks in order; the first is the next action>
```

Update this short note after a completed stage, recording the current result and next steps.
Write verified values, with the same privacy rules as a snapshot, and replace the whole note
each time. Its Goal, Blockers and Next steps lines follow the rules of step 5 for the Goal,
Blockers and tasks and Next steps sections, in short; the snapshot holds them in full. Its
Waiting line follows the rule of step 5 for decisions that wait for the maintainer. A managed cycle reports the timestamped snapshot.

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
  "filename": ".koinon/skills/handoff.md",
  "fields": [
    {
      "heading": "Handoff path",
      "required": false,
      "default": "_handoff/<agent>/ in main checkout"
    },
    {
      "heading": "Extra verification",
      "required": false,
      "default": "none"
    }
  ]
}
```
