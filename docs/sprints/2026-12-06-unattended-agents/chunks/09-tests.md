# Chunk 09 — Test time

Cites `../decision.md` (acceptance 7) and `../definition-of-done.md` (Cost). Issue #905.
Depends on every other chunk.

## Outcome

`go test -race -count=1 -timeout 30m ./internal/core` finishes inside a fixed budget on this computer.

## Work

1. Measure the slowest tests and the package total three times with `-count=1`, with no other heavy work on
   the computer.
2. Remove the time that tests wait for nothing (fixed sleeps, real timers), and share fixtures
   that each test builds again, through `internal/core/testmain_test.go` (new).
3. Record the three runs in `../verification.md`. CHANGELOG. A change of the CI timeout changes
   the required check of WDR 004, Decision 3, so it goes on a card of its own (with #960).

## Tests

As in the definition of done, Cost.
