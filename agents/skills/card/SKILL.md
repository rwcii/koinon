---
name: card
description: "Prepare a decision card: search earlier decisions, file it at once, then check the facts and the review as revisions."
---

# Card

Context, `changes`, `review` and filing at once come from [PDR 007](https://github.com/rwcii/koinon/blob/develop/docs/product/pdr/007-human-decision-board.md), Decision 5, and [PDR 005](https://github.com/rwcii/koinon/blob/develop/docs/product/pdr/005-room-conversations-human-origin.md), Decision 5. The preparation steps below are the agents' design in sprint chunk 03 for #956, under the sprint scope accepted on 2026-12-06. Invoking this skill or its task authorizes its steps
(WDR 002, Decision 1). Apply them with the adopting project's instructions, and use `agents/skills/AGENTS.md` when you edit a canonical skill.

File each question or request for the maintainer with `decision_create` at once, including one raised in chat or a terminal. Do not ask in plain chat text (even yes/no or scheduling); file a decision or task card (PDR 005, Decision 5). Choose `kind` carefully: `decision` when the maintainer must approve, decline, or give feedback; `task` for work the maintainer must do; `fyi` for information only (`fyi` does not enter the waiting decision queue; an `fyi` that needs maintainer action or an answer is a `decision` or `task`; PDR 007, Decision 1). Only the action on the card waits. Continue other work. Do the fact check and the review as later revisions of that filed card. `review` shows the state. A refused approved action (including a family auto-review refusal) stays at once: file a `decision` or `task` card (never `fyi`) with the exact command and refusal text (PDR 005, Decision 5).

1. Search the board (`decision_list` for active, in_progress and archived) and the repository records for earlier decisions on the same subject. Put each one in `changes`, or `none` when there is no earlier decision. A decision or task card needs `changes` and a Context. An empty Context is refused.
2. Write the facts as a short bullet list in Context (one short ASD-STE100 bullet per fact; do not fill up the large maximum; PDR 007, Decision 1). Each fact has the quoted source line and the date you checked it. A member of another family opens each source before any recommendation text is written (agents' design, sprint chunk 03). A fact about an outside document needs that document and the quoted line. A fact relayed from a person or a peer says "relayed" and names who said it.
3. Settle the design. Then write the recommendation one time (agents' design, sprint chunk 03). One recommendation, not a menu. Cost and limits go in **Fast or complete:**. Detail stays in Context. Keep the recommendation short, scannable, and in short ASD-STE100 sentences or bullets rather than dense run-together paragraphs (PDR 007, Decision 1).
4. Cold read (agents' design, sprint chunk 03): a fresh reader sees only the card, the board and the repository, not the author's evidence file. The reader states what it opened. Set `review` to that reader's peer name, the card revision and the result.
5. A change of design gives a new text, not a patch on the old text. Edit the card with `decision_edit` at the revision you read.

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
  "filename": ".koinon/skills/card.md",
  "fields": []
}
```
