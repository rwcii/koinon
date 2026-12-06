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
3. Set the CI package timeout for `internal/core` to 25 min in `.github/workflows/tests.yml`.
4. Record the three runs in `../verification.md`. CHANGELOG.

## Tests

As in the definition of done, Cost.
