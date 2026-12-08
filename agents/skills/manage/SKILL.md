---
name: manage
description: "Review team leads' evidence and settle decisions that affect more than one team."
---

# Manage

Koinon's procedure source is [PDR 002](https://github.com/rwcii/koinon/blob/develop/docs/product/pdr/002-native-wake-terminal-interaction.md), Decision 5. Invoking this skill or its task authorizes its steps
(WDR 002, Decision 1). Apply them with the adopting project's instructions, and use
`agents/skills/AGENTS.md` when you edit a canonical skill.

Read the private team manifest described in `spin-up`. Use the deliverable, lead and members
of each team to route work. Leads use `coordinate` for their own members' panes, prompts and
messages. The manager's work is review and decisions.

1. Read each lead's report. Check one primary source for each claim and plan. Send the lead
   any correction with the source you read. A report that repeats claims without a checked
   source needs the lead's review before you rely on it.
2. Compare the reports for repeated work or the same finding in several teams. Name one lead
   for that scope, settle one design, and have the other leads stop the copies and use that
   design.
3. Review before you relay (agents' design, sprint chunk 03; #956). Read the premise source
   of each card a lead drafts before it goes on the board. Open that source, or mark the claim
   as relayed and name who said it. Use an existing decision when it covers the case. Write
   any card that decides for more than one team.
4. Report the claims you corrected, the shared work and its lead, and the cards you reviewed.
   When you cannot check each lead's report at the current load, report that to the maintainer
   and recommend a split based on the work and evidence each resulting manager would review.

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
  "filename": ".koinon/skills/manage.md",
  "fields": [
    {
      "heading": "Manifest",
      "required": false,
      "default": "_handoff/<agent>/team.json in main checkout, private and ignored"
    }
  ]
}
```
