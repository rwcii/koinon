# Chunk 03 — Card checks and method

Cites `../decision.md` (acceptance 2) and `../definition-of-done.md` (Card checks and method).
Issues #955, #956.

## Outcome

A card that changes an earlier decision says so in a required field, and the board shows the
earlier approved text beside it. A card with an empty Context is refused. Agents have a method
to prepare a card, and a lead opens a source before it relays a claim.

## Work

1. `internal/core/decisions.go`, `internal/core/decision_form.go`: refuse an empty Context on
   decision and task cards; add `changes` (required on decision and task cards) and `review`;
   store migration (shared schema version).
2. `internal/mcp/decision_tools.go`: the new fields in `decision_create`, `decision_edit` and
   `decision_get`.
3. `internal/core/dashboard_decisions.go`, `internal/core/web/decisions.html`: show `changes`
   above the recommendation, "not reviewed" with no review, and the approved recommendation of
   each changed card beside the new one.
4. `agents/skills/card/`: the card method from #956: search the board and the records for
   earlier decisions; facts with quoted sources, opened by a member of another family before
   the recommendation; settle the design, then write once; a cold read against the board and
   the repository; a new design gives a new text. Link it from the guide's Decisions section
   (shared). Change "at once" to "at once after the facts are checked" (a refusal card stays
   "at once"); a fact about an outside document needs the document and the quoted line; a
   relayed fact says "relayed"; cost and limits go in Fast or complete.
5. `agents/skills/manage/`: review before you relay, as in `coordinate`.
6. Records: PDR 007 with the maintainer's words of 2026-12-06 from #955. PROTOCOL.md for the
   new fields (shared). CHANGELOG.

## Tests

As in the definition of done, Card checks and method.
