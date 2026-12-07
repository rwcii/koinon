# Chunk 06 — Monitors are correct

Cites `../decision.md` (acceptance 6) and `../definition-of-done.md` (Monitors are correct).
Issues #952, #946.

## Outcome

The team monitor alerts only on its own members, at a bounded rate. A bad subscription row has
a documented reset.

## Work

1. `koinon monitor team start` (and the `monitor` tool) takes the members as participant
   addresses or peer names; with none, the members are the sessions that share the
   subscriber's launch ID. The subscription stores the list. The `monitor` tool schema and its
   dispatch are this chunk's section of the shared `internal/mcp/tools.go` (lines 62 and 298).
2. `internal/core/monitor.go`, `onObservationMonitor`: alert only on the stored members; at most
   one `member_idle` alert for each member in a 5-minute window.
3. A reset for an invalid `monitor.subscriptions.v1` row (`koinon monitor reset`, in the shared
   dispatch), with its event and its doc.
4. Records: PDR 002, Decision 5 (shared; before chunk 04). PROTOCOL.md, USAGE, CHANGELOG.
5. The roster match in `internal/core/pane_watch.go` uses the address the session holds
   in its current repository. The same file's `member_idle` send and inbox insert are
   this chunk's. `internal/core/participants.go` holds that match for the roster and pane
   queries. A pane alert names that address, and an observation alert names it only
   while this session holds it. `cmd/koinon/monitor.go` is this chunk's command. Tests
   are `internal/core/monitor_test.go`, `internal/core/pane_watch_test.go`,
   `cmd/koinon/monitor_test.go` (new) and `internal/mcp/monitor_body_test.go` (new).
   The coordinate skill's monitor text is items 1 and 4: the launch cohort, stored
   addresses, peer-name keys, named members, and `koinon monitor reset`. Chunk 07
   changes `pane_watch.go` after this chunk. Chunk 01 owns the rest of the coordinate skill.

## Tests

As in the definition of done, Monitors are correct: two teams, three members each, a
controlled clock, expected recipients and counts.
