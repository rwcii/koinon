---
name: handoff
description: "Write a timestamped snapshot of this agent's current work to its own directory under the Git-ignored _handoff/ so the next session of the same agent can resume it. Use at the end of a session, before a long or risky operation, when context is nearly full, or when the maintainer asks to hand off or save state. Each run adds a new file beside the earlier ones."
---

# Handoff

Koinon's procedure source is [WDR 005](https://github.com/rwcii/koinon/blob/develop/docs/engineering/wdr/005-private-handoffs-and-continuity.md). Invoking this skill or its task authorizes its steps
(WDR 002, Decision 1). Apply them with the adopting project's instructions, and use
`agents/skills/AGENTS.md` when you edit a canonical skill.

Write one private timestamped snapshot, at most 6144 bytes (WDR 005, Decision 2).
Put private detail in separate ignored files inside the handoff directory or point at
existing durable sources. Keep claims, authority and the next action in the snapshot.
Never discard them to meet the size limit.

## 1. Name the agent

Use the stable family or family-role for this session, such as `claude` or `codex-review`.

## 2. Create and check the directory

Use the project fact or the default below. Handoffs stay in the ignored `_handoff/` directory of the main checkout.
Outside Git, use the directory from which this session started.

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

When the output is `not ready`, write no handoff, and open a decision board card with which check failed and its output (PDR 005, Decision 5).

## 3. Choose the snapshot

Use `date -u +%Y-%m-%d-%H%M%S` and write a new `<timestamp>.md`, with a
maintainer-supplied label if any.

## 4. Seed from the progress note and the last handoff of this agent

Use the newer usable note, supplementing it from the snapshot. For a legacy snapshot,
read the sections you need to carry forward what still applies. State when the note
was not used.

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

## 5. Verify and write

For runtime questions use the relevant part of the installed `koinon guide`. Verify named work, direct instructions and decision references, branch, exact head, dirty
state, CI, current bridge identity and claims. A claim about an
unavailable source remains unverified. Include applicable fields below and use relative
pointers for detail. Record native identity and pane only in private files. Distinguish
the participant's current claims from predecessor-owned claims. List each running subagent
and job with its task, ID, state and result destination. A Claude clear leaves its
running subagents in place.

```markdown
# Handoff — <agent> — <UTC timestamp>

## Goal
- Outcome, source and checkable success criteria.
- Use the outcome the work serves. Record the pull request as a task. If no source states the goal, record it as unknown.

## Blockers and tasks
- Verified blocker, evidence, tasks, owners, progress and dependencies.
- Open work without a blocker.

## Next steps
- First actionable step, then remaining steps in order. Put review-first work first.
- Keep steps owned by the maintainer or another agent with those owners.

## Where things stand
- Branch, base, exact head, dirty state, named PRs/issues, CI and active jobs.
- Sprint plan path, governing branch, full chunk list with state and user-visible acceptance check.

## Maintainer direction
- Exact active words with date, source and the question they answered.
- Role direction and each correction of the role, with the same evidence.

## Judgements in force
- Deliverable or member, what it builds and why, and design decisions with the decider and source.
- Accepted and unverified claims, open doubts, rulings given, what to check next and changed understanding.

## My proposals not yet raised
- Drafts and ideas owned by this agent.

## Resume here
- First action, named decisions with state/revision, and running jobs with task, ID, state and result destination.

## Bridge identity
- Agent and peer, participant/role/holder, succession, repository, cursor and lease/claim generation.
- Native session and pane, if observed. Use unknown for an unread value.

## Pointers
- Durable files with sections or ranges, issue/PR references, and private evidence files.
```

A managed cycle pauses only the old turn. Keep judgements in force through the handoff and
record the work to verify. Their absence is not blocked by any runtime gate (WDR 005,
Decision 5). A decision waits only if the board holds it. Record the reference, live state and revision,
and what waits on it. An unavailable board leaves the claim unverified. Put the open card
reference beside each maintainer-waiting step in Blockers and tasks or Next steps; if no card
exists yet, file it at once (PDR 005, Decision 5; WDR 005, Decision 5), and if filing fails,
write the handoff with the step marked unfiled and unverified with the reason (verify or file
any `pending: REF` in `progress.md`, or if unavailable, keep `pending: REF`, unverified, with
the reason). Keep drafts under
proposals; direct maintainer instructions keep their own authority.

Name credentials by where they are kept and summarize peer messages. Keep credential
values out of the snapshot and the detail files.
Before reporting ready, use `wc -c` on the new snapshot. If it exceeds 6144 bytes,
replace excess detail with pointers and measure again. Use a separate private detail file only for material that
has no source already. Report the path of the new file.

## 6. Keep the progress note

Replace `progress.md` after each completed stage and with the new snapshot. Keep it at
most 4096 bytes. Record goal and source, blockers and evidence, PR and head, completed
checks, confirmed decisions, waiting decision references and ordered next steps.
The cycle reports the snapshot.

## Repository facts

Read applicable Version 1 facts. Use the defaults if the file or heading is absent.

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
