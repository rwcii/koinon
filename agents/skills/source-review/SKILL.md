---
name: source-review
description: "Review another agent family's frozen commit for unsourced refusals, gates and restrictions, maintainer decisions recorded without their context, and code comments outside the readability rule, and record a commit-bound verdict."
---

# Source review

Koinon's procedure source is [WDR 001](https://github.com/rwcii/koinon/blob/develop/docs/engineering/wdr/001-decision-records-govern-constraints.md), Decision 6. Invoking this skill or its task authorizes its steps
(WDR 002, Decision 1). Apply them with the adopting project's instructions, and use
`agents/skills/AGENTS.md` when you edit a canonical skill.

This review runs beside the code, security and standards reviews and has its own verdict. Bind
one exact hash and read the committed content in a separate checkout of your own. Each
restriction and each code comment needs a source or a readability reason to exist.

When the installed family guide gives checkout and cleanup steps for reviews, follow those
steps. Read them with `koinon guide --agent FAMILY --section review-checkouts`.
On an older binary, that section name is refused; read `koinon guide --agent FAMILY`.

Make that checkout with `koinon review-worktree add FULL_HASH` from the source workspace. The command prints the review ID and the absolute path under `~/.cache/koinon/review-worktrees` (PDR 003, Decision 4; #836). When you record the report, run `git status --ignored --short` in that checkout. When ignored content must be kept, leave the checkout and name its path in the report. When the only extra files are known harness files, remove them with `koinon review-worktree clean ID RELATIVE` from the source workspace (which enforces containment inside the checkout and refuses symlinks, path traversal and tracked files). Remove no checkout directory with `rm`. Then run `koinon review-worktree remove ID`. That command checks for live processes using the checkout and runs `git worktree remove` on the exact checkout, with no `--force` and no `rm`. It leaves a checkout that has changes, untracked files or ignored files. When Git reports that working trees containing submodules cannot be moved or removed, or a process is using the checkout, or removal returns another error, leave the checkout and name its path in the report. Pass no `--force`.

## 1. List the constraints and comments

Read the whole diff against its base. List every added or changed constraint, in any file:

- prohibitions, refusals and exclusions, however phrased, including positively phrased
  requirements that leave something out or appear to conflict with a higher-order standing repo
  rule or live tool contract;
- approval, stop, wait and permission steps (including `permissions.ask` and `deny` entries),
  and new reasons to ask the maintainer;
- caps, limits, scope boundaries and conditions in code that refuse or skip work;
- tests that assert a refusal or a limit;
- maintainer decisions the change records, restates or cites as a source, in any file (including
  inside ADRs, PDRs and WDRs themselves).

Also list every added or changed code comment in the diff, excluding machine directives
(`//go:build`, `//go:embed`, `//nolint`, shebangs, license headers).

Judge what the text, test, condition or comment actually does, not its wording. A keyword search
can help find candidates; the review is the reading.

## 2. Check each constraint's source

Each listed constraint needs a source that covers its case:

- a decision record (ADR, PDR or WDR) whose scope includes the case;
- the requirement of the issue or plan that the change delivers;
- the maintainer's own words, quoted with date and the question they answered;
- a verified native, platform, API or storage contract, or a reproduced correctness or
  security boundary.

A recorded decision states who decided it, by the person's name, not a role; the date; the
context, with the question it answered and the options that were on the table; the decision,
with the decider's words quoted when the record attributes it to them; the reason with its
scope (what it covers and what it does not); and, when one is known, the condition that calls
for its review. A bare quote, or one without its question or reason, cannot show its scope, so
a later agent may read it as a wider rule. Check these parts in the document that states the
rule, such as the ADR, PDR, WDR or sprint document that the decision changes. A complete
repository decision record with those required parts is itself the verifiable source for a
decision-board approval: do not require a local card reference or verdict ID. A bare "approved
on the decision board" or a decision board reference alone, without those parts, is a finding.

A routine argument check or a demonstrated capability limit has its source in the code or the
platform. Text that presents a plan proposal as decided, or a decision wider than its quoted
case, is a finding.

Check each superseding clause, recurring approval gate, or scope expansion against the whole
decision (WDR 001, Decision 6). Check the record itself and any downstream copies. Read the
question, options, approved recommendation, quoted words, and stated scope together. A decision
on where to ask covers how often only if it also addresses frequency. Check clauses labelled
as agents' design against their own source and scope. Also check positively phrased skill or
repository-fact requirements against standing repository rules and live tool contracts. Check
whether a more specific decision record covers an apparent conflict with a standing rule. For example, WDR 003,
Decision 3 covers attribution where the project opted in. Report a conflict with a standing
rule if no applicable decision covers it, and report contradictions of live tool contracts
(WDR 001, Decision 6; #969).

## 3. Check each added or changed code comment

Code comments are limited to what a human needs to read the code, not inline documentation of
the code, how it works, or decisions (WDR 001, Decision 6). Classify each added or changed
comment against this table:

| Category | Meaning | Action |
| --- | --- | --- |
| Tautology | Repeats what the code already shows | Delete |
| Excuse/Refusal | Lets a hacky implementation stand, or directs future work without the maintainer's consent or knowledge | Delete; file one issue for each root cause to fix the implementation |
| Stale | Names code or behavior that is no longer true | Delete |
| Decision record | An important, non-obvious decision | Move into the right ADR, PDR or WDR with the `record` skill; leave no pointer comment |
| Inline documentation | Explains how the code works, why it is so, or cites an issue for it | Delete; move a decision into its record |
| Task | TODO, FIXME, XXX | File an issue; delete |
| Commented-out code | Disabled or commented-out source lines | Delete |
| Readability | A short comment a human needs to read the line | Keep |
| Exported-name doc comment | Go doc comment on an exported name | Keep one line that says what the item is; delete how it works and why |
| Machine directive | `//go:build`, `//go:embed`, `//nolint`, shebang, license header | Out of scope |

Report a finding for any added or changed comment whose category action is not `Keep`, `Out of
scope`, or a one-line `Exported-name doc comment` that says only what the item is.

## 4. Record the verdict

Report a finding for each constraint with no source, one wider than its source, each maintainer
decision stated in a governing document without its question, options, quoted answer or reason,
and each added or changed code comment that fails step 3. Name the file and the text, test,
condition or comment, its effect or category, the missing or narrower source, and the fix.
Send findings in one batch. A follow-up review covers the accepted fixes and the constraints
or comments they add or change.

Record the verdict at the project's review checkpoint, bound to the full hash, in its declared
verdict format. The reviewer records its own gate. Read back the status and the evidence link.

Keep skill lookup diagnostics private (WDR 003, Decision 3). Public pull request comments
must omit missing optional fact-file notices, default-fallback notes, “No attribution block”
notices, and internal session IDs. Use public peer names for agent names in enabled attribution.
When `Attribution blocks` is `none` (the default), silently omit attribution. When the project
explicitly enables it, end the verdict comment with the `koinon-review` block in
[WDR 003](https://github.com/rwcii/koinon/blob/develop/docs/engineering/wdr/003-pairing-and-independent-review.md),
Decision 3. Use `kind: refusal-review` (matching WDR 003, Decision 3 and the required status
context name, unless the project's `Verdict format` fact declares another kind) and record the
actual reviewer family and model when known. Keep each finding's identifier and first observed
head on a recheck.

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
  "filename": ".koinon/skills/source-review.md",
  "fields": [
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
