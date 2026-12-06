# Chunk 06 — Monitors are correct

Cites `../decision.md` (acceptance 6) and `../definition-of-done.md` (Monitors are correct).
Issues #952, #946.

## Outcome

The team monitor alerts only on its own members, at a bounded rate. A bad subscription row has
a documented reset.

## Work

1. `internal/core/monitor.go`, `onObservationMonitor`: take the members from the team's
   participants (or the subscription's member list), not from every session in the
   repository. Rate-limit `member_idle` for each member.
2. A reset for an invalid `monitor.subscriptions.v1` row (a `koinon monitor reset` entry in the
   shared dispatch, or a `koinon recover` step), with its event and its doc.
3. Records: PDR 002, Decision 5 (shared; before chunk 04). PROTOCOL.md, USAGE, CHANGELOG.

## Tests

As in the definition of done, Monitors are correct.
