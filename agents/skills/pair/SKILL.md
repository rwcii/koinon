---
name: pair
description: "Pair as one driver and one observer, with fixed criteria, committed checkpoints and bounded review."
---

# Pair

Koinon's procedure source is [WDR 003](https://github.com/rwcii/koinon/blob/develop/docs/engineering/wdr/003-pairing-and-independent-review.md). Invoking this skill or its task authorizes its steps
(WDR 002, Decision 1). Apply them with the adopting project's instructions, and use
`agents/skills/AGENTS.md` when you edit a canonical skill.

Write observable acceptance criteria for the agreed task before the first edit. The observer
agrees or proposes corrections, and the pair settles them before building. Agree on one
work branch and checkout, the first driver and the next complete increment. The driver edits,
stages and commits. The observer reads a named committed checkpoint and reproduces findings in
its own scratch location: a detached worktree of that checkpoint outside the driver's worktree,
which the observer makes and removes after the review (WDR 003). Make that checkout with `koinon review-worktree add FULL_HASH` from the source workspace. The command prints the review ID and the absolute path under `~/.cache/koinon/review-worktrees` (PDR 003, Decision 4; #836). When you record the report, run `git status --ignored --short` in that checkout. When ignored content must be kept, leave the checkout and name its path in the report. When the only extra files are known harness files, remove them with `koinon review-worktree clean ID RELATIVE` from the source workspace (which enforces containment inside the checkout and refuses symlinks, path traversal and tracked files). Remove no checkout directory with `rm`. Then run `koinon review-worktree remove ID`. That command checks for live processes using the checkout and runs `git worktree remove` on the exact checkout, with no `--force` and no `rm`. It leaves a checkout that has changes, untracked files or ignored files. When Git reports that working trees containing submodules cannot be moved or removed, or a process is using the checkout, or removal returns another error, leave the checkout and name its path in the report. Pass no `--force`. Antigravity (`agy`) uses `go test -C` and `go vet -C` in place of `cd` when running focused Go checks in a checkout inside the approved main checkout root (`-C` for a managed review tree under the private cache is outside that root per PDR 003, Decision 4; #877). At a frozen checkpoint the observer sends one batch of verified
findings, each with its failure and its evidence. The driver triages each finding as
accepted or dropped, with a reason, and takes a material disagreement to the maintainer as a decision board card.
Verify the accepted fixes and the behavior they affect; unchanged content keeps its review.
For a checkpoint that builds an artifact named in the check skill's `Built artifact checks` fact,
the driver includes the check evidence at the checkpoint hash, and the observer verifies it and
runs the check again when possible.
When the increment is committed, tested and has no accepted blocker, hand over the exact hash
and the evidence, or finish. Do not swap during an unfinished fix or check. The new driver
verifies that hash and the checkout state, then continues. Use the project's extra gates and checkpoint location when the facts declare
them.

Keep skill lookup diagnostics private (WDR 003, Decision 3). Public pull request and issue
comments must omit missing optional fact-file notices, default-fallback notes, “No attribution
block” notices, and internal session IDs. Use public peer names for agent names in enabled
attribution.
When `Attribution blocks` is `none` (the default), silently omit the `Written by:` line and the
`koinon-review` block. When the project explicitly enables attribution, write one
`Written by: NAME, FAMILY, MODEL-ID` line on the paired pull request and end each checkpoint
verdict comment with the `koinon-review` block in WDR 003, Decision 3, using `kind: checkpoint`.
Carry the same finding ID and first observed head into later comments, and write `unknown` for
unavailable metadata.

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
  "filename": ".koinon/skills/pair.md",
  "fields": [
    {
      "heading": "Extra increment gates",
      "required": false,
      "default": "project policy"
    },
    {
      "heading": "Checkpoint location",
      "required": false,
      "default": "agreed task"
    },
    {
      "heading": "Attribution blocks",
      "required": false,
      "default": "none"
    }
  ]
}
```
