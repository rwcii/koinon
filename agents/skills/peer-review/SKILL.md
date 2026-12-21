---
name: peer-review
description: "Review another agent family's frozen commit and record a commit-bound verdict with reproduced findings."
---

# Peer review

Koinon's procedure source is [WDR 003](https://github.com/rwcii/koinon/blob/develop/docs/engineering/wdr/003-pairing-and-independent-review.md). Invoking this skill or its task authorizes its steps
(WDR 002, Decision 1). Apply them with the adopting project's instructions, and use
`agents/skills/AGENTS.md` when you edit a canonical skill.

Bind one exact hash and read the committed content in a separate checkout of your own. Compare
the change with its written criteria, the project's standards, its security boundaries and the
platform contract. Report each failure that a test or a command reproduces, or that the committed
code shows: name the scenario, the evidence, the requirement and the severity. Run the checks
that fit the change, and reuse the author's verified results for identical content. Antigravity
(`agy`) runs focused Go checks with `go test -C` and `go vet -C` in place of `cd`
when checking a checkout inside the approved main checkout root (`-C` for a managed
review tree under the private cache is outside that root per PDR 003, Decision 4; #877). State what the evidence covers. For paired work, send one batch. A follow-up review covers the accepted
fixes, the behavior they affect and the required gates, and carries forward unchanged content.
Record the verdict at the project's review checkpoint, bound to the full hash, in its declared
format, with the extra review gates that the project declares. Read back the status and the
evidence link.
Keep skill lookup diagnostics private (WDR 003, Decision 3). Public pull request and issue
comments must omit missing optional fact-file notices, default-fallback notes, “No attribution
block” notices, and internal session IDs. Use public peer names for agent names in enabled
attribution.
When `Attribution blocks` is `none` (the default), silently omit attribution. When the project
explicitly enables it, end the verdict comment with the `koinon-review` block in WDR 003,
Decision 3, using `kind: peer-review` and recording the actual reviewer family and model when known.
For each finding, keep its short identifier and first observed head in subsequent reviews.

When the installed family guide gives checkout and cleanup steps for reviews, follow those
steps. Read them with `koinon guide --agent FAMILY --section review-checkouts`.
On an older binary, that section name is refused; read `koinon guide --agent FAMILY`.

Make that checkout with `koinon review-worktree add FULL_HASH` from the source workspace. The command prints the review ID and the absolute path under `~/.cache/koinon/review-worktrees` (PDR 003, Decision 4; #836). When you record the report, run `git status --ignored --short` in that checkout. When ignored content must be kept, leave the checkout and name its path in the report. When the only extra files are known harness files, remove them with `koinon review-worktree clean ID RELATIVE` from the source workspace (which enforces containment inside the checkout and refuses symlinks, path traversal and tracked files). Remove no checkout directory with `rm`. Then run `koinon review-worktree remove ID`. That command checks for live processes using the checkout and runs `git worktree remove` on the exact checkout, with no `--force` and no `rm`. It leaves a checkout that has changes, untracked files or ignored files. When Git reports that working trees containing submodules cannot be moved or removed, or a process is using the checkout, or removal returns another error, leave the checkout and name its path in the report. Pass no `--force`.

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
  "filename": ".koinon/skills/peer-review.md",
  "fields": [
    {
      "heading": "Extra review gates",
      "required": false,
      "default": "project policy"
    },
    {
      "heading": "Verdict format",
      "required": false,
      "default": "project policy/agreed checkpoint"
    },
    {
      "heading": "Attribution blocks",
      "required": false,
      "default": "none"
    }
  ]
}
```
