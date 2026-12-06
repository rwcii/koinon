# Chunk 04 — Grok runs alone

Cites `../decision.md` (acceptance 4) and `../definition-of-done.md` (Grok runs alone).
Issues #932, #953, #954. Depends on 02 (Grok rules) and 06 (alert path).

## Outcome

A Grok session completes a managed cycle and a wake-started review with no person at the pane.
An unsent wake is sent again or reported as failed. A Grok permission dialog raises an alert.

## Work

1. `internal/core/wake_grok.go`: after Enter, check that the notice left the input box. If not,
   send Enter again, or Tab then Enter when the footer shows `accept suggestion`; stop after a
   fixed number of tries; report a still-unsent wake as a failed delivery with a reason and a
   pane alert for the team lead. Start from `fix/932-grok-wake-unsent` (259174c9) and change
   its ghost-suggestion rule so that Koinon's own unsent notice is not read as an empty box.
2. `internal/core/cycle_grok.go`: `grokDialog` finds both auto-review forms (fixtures from the
   #954 captures).
3. #953: check whether Grok auto-review reads a project or user instruction. If it does, setup
   writes a rule that a verified inbox message is the request for the turn. If it does not,
   change the Grok wake text (move `wakeNotice` into `internal/core/wake_notice.go`) within
   ADR 001, Decision 3 (content-free), and update the agy matcher in
   `internal/core/wake_agy.go`.
4. Records: PDR 002 (shared; after chunk 06's section). CHANGELOG.
5. Live check on this computer, recorded in `../verification.md`.

## Tests

As in the definition of done, Grok runs alone.
