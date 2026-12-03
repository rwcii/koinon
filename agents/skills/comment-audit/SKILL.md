---
name: comment-audit
description: "Audit code comments in a named scope, classify each comment against the readability rule, apply the category action (delete, keep, shorten, move to a decision record, or file a root-cause issue), and report counts by category."
---

# Comment audit

Koinon's procedure source is [PDR 008](https://github.com/rwcii/koinon/blob/develop/docs/product/pdr/008-portable-skills-explicit-adoption.md), Decision 5 (see also [WDR 001](https://github.com/rwcii/koinon/blob/develop/docs/engineering/wdr/001-decision-records-govern-constraints.md), Decision 6). Invoking this skill or its task authorizes its steps
(WDR 002, Decision 1). Apply them with the adopting project's instructions, and use
`agents/skills/AGENTS.md` when you edit a canonical skill.

Read the project's root instruction files first, and the Instruction files fact. Follow the procedures that they name.

In this skill, the **owner** is the person in the Owner fact. By default, that is the human who is accountable for the project.

## What this audit does

Code comments are limited to what a human needs to read the code, not inline documentation of the code, how it works, or decisions (WDR 001, Decision 6).

This audit runs on any **scope** that the caller names, for example "this codebase", "this section of the code", "this package", or "this commit/PR". The list is not exhaustive. It classifies every comment block in the named scope, reports counts by category, and applies the action for each category when the task includes edits.

The diff-level partner of this audit is the skill in the Diff-level review fact (`source-review` by default). The combined repository audit is `source-audit`, which includes `comment-audit`.

## Categories and actions

Classify every comment block in scope into one category and take its action:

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

## Inputs and outputs

Inputs:

- the repository, the full commit hash, and the named scope to audit;
- the request for the audit, with its date;
- the project's decision records (from the Decision records fact) when classifying and moving `Decision record` comments.

Outputs, in the audit's artifact folder (step 1):

- `inventory.md`: counts by category (blocks and lines) and one row per comment block in scope;
- `proposals.md`: grouped root causes for `Excuse/Refusal` and `Task` issues, target records for `Decision record` moves, and the edit plan;
- `coverage.md`: what files in the scope were read in full, what was out of scope, and why.

## Step 1: Set up

1. Record the repository, the branch, the full Git object ID of the commit, and the exact named scope.
2. Choose the artifact folder for the audit from the Artifact folder fact. Set `out` to that folder.
3. Keep secrets and private data out of any report or issue you publish. Follow the Private data fact.
4. Record the request with its date. The request authorizes the audit and its report. Edits, issue creation, pushes and publication follow the authority of the task and the project's normal process.

## Step 2: Enumerate the comments in scope

1. List every source file in the named scope at the audited hash and save the list to `"$out/files.txt"`.
2. Extract or read every comment block in those files. Do not rely on keyword searches alone: tautologies, stale comments, inline documentation and commented-out code rarely share fixed keywords.
3. Separate machine directives (`//go:build`, `//go:embed`, `//nolint`, shebangs, license headers) as out of scope and count them so the total reconciles with the source files.

## Step 3: Classify each comment block

For each comment block in scope, record:

1. **Location:** `file:start-end` and line count.
2. **Excerpt:** the comment text (or first line when multi-line).
3. **Category:** one of the ten categories in "Categories and actions".
4. **Action:** keep, shorten to one line, delete, move to a named decision record (with no pointer comment left behind), or delete and file an issue.

When a comment mixes categories:

- If an exported-name doc comment contains a one-line summary plus how/why paragraphs, classify it as `Exported-name doc comment` (keep one line, delete how/why) and move any genuine non-obvious decision into its record.
- If an `Inline documentation` comment contains a real decision that is not yet recorded, move the decision into its ADR, PDR or WDR and delete the comment.
- Keep `Readability` strict: keep a short comment only when a human genuinely needs it to read the line (for example, a non-obvious ordering invariant or subtle edge case), not to narrate normal code.

## Step 4: Group root causes and route decisions

1. **Excuse/Refusal:** group comments that excuse the same underlying hack or unsourced work direction under one root cause. Prepare one issue per root cause to fix the implementation, not one issue per comment line.
2. **Task (`TODO`, `FIXME`, `XXX`):** group related tasks into tracked issues before deleting the comments.
3. **Decision record:** check whether the project's ADR, PDR or WDR already holds the decision. If it does, delete the comment without leaving a pointer comment. If it does not, route it with the `record` skill into the owning record and delete the comment without leaving a pointer comment.

## Step 5: Record coverage and counts

1. Summarize counts by category (blocks and lines, plus share of audited lines) at the top of `inventory.md`.
2. Record in `coverage.md` every file read in full, any file skipped (for example generated or vendored code), and the reason.

## Step 6: Apply actions and deliver

Do this step when the task includes applying the audit changes.

1. Apply the deletions and one-line exported doc trims in the named scope. Leave no pointer comments behind for moved decisions.
2. Move unrecorded decisions into their owning ADR, PDR or WDR with the `record` skill, keeping agent design distinct from owner decisions (WDR 001, Decision 7).
3. File one issue per root cause for `Excuse/Refusal` findings and tracked issues for `Task` findings.
4. Run the project's required checks and the diff-level review in the Diff-level review fact (`source-review` by default) through the Change process fact.
5. Report the final counts by category, the lines removed and kept, the records updated, and the issues filed.

## Mistakes to avoid

- Leaving pointer comments (such as `// See ADR 001`) after moving a decision to a record.
- Keeping inline how/why paragraphs inside exported-name doc comments.
- Filing one issue per comment line instead of grouping `Excuse/Refusal` findings by root cause.
- Deleting a `Machine directive` (`//go:build`, `//go:embed`, `//nolint`, shebang, license header).
- Deleting a genuine `Decision record` comment before confirming the decision is in its owning ADR, PDR or WDR.

## Report templates

### inventory.md

```markdown
# Comment audit inventory

- Repository: <owner/name>
- Commit: <full Git object ID>
- Scope: <named scope>
- Request: <date, and a locator>
- Auditor: <agent and its model family>

## Counts by category

| Category | Blocks | Lines | Action |
| --- | --- | --- | --- |
| Tautology | 0 | 0 | Delete |
| Excuse/Refusal | 0 | 0 | Delete; issue per root cause |
| Stale | 0 | 0 | Delete |
| Decision record | 0 | 0 | Move via `record`; no pointer |
| Inline documentation | 0 | 0 | Delete; move decision to record |
| Task | 0 | 0 | File issue; delete |
| Commented-out code | 0 | 0 | Delete |
| Readability | 0 | 0 | Keep |
| Exported-name doc comment | 0 | 0 | Keep one line |
| Machine directive | 0 | 0 | Out of scope |

## Comment blocks

| ID | File:lines | Lines | Category | Action / target | Excerpt |
| --- | --- | --- | --- | --- | --- |
| M001 | ... | 1 | ... | ... | ... |
```

### proposals.md

List each `Excuse/Refusal` root cause (with all matching comment locations and the issue to file), each `Task` issue, and each `Decision record` move (with target record).

### coverage.md

```markdown
| Scope path | Files audited | Files skipped | Reason |
| --- | --- | --- | --- |
```

## Repository facts

The project's facts for this skill are local data in the file named below, in the current worktree: Version 1, Skill, Sources and the headings declared here. An optional heading that the file leaves out takes its default, and a skill with no required heading works without the file. When a required fact is missing, derive it from the project's evidence and record it in the file. The parser reads the file as plain text, up to 64 KiB.

<!-- koinon:repository-facts -->
```json
{
  "version": 1,
  "filename": ".koinon/skills/comment-audit.md",
  "fields": [
    {
      "heading": "Owner",
      "required": false,
      "default": "the human accountable for the project"
    },
    {
      "heading": "Instruction files",
      "required": false,
      "default": "the root instruction files of each agent family"
    },
    {
      "heading": "Artifact folder",
      "required": false,
      "default": "the ignored task folder that the project names, else a folder outside the repository"
    },
    {
      "heading": "Decision records",
      "required": false,
      "default": "the project's ADR, PDR and WDR directories"
    },
    {
      "heading": "Diff-level review",
      "required": false,
      "default": "source-review"
    },
    {
      "heading": "Private data",
      "required": false,
      "default": "project policy"
    },
    {
      "heading": "Change process",
      "required": false,
      "default": "project policy"
    }
  ]
}
```
