# Chunk 07 — Daemon CPU

Cites `../decision.md` (acceptance 7) and `../definition-of-done.md` (Cost). Issues #959,
#928, #931. Depends on 04.

## Outcome

The idle daemon and its helpers use less CPU, measured before and after on this computer.

## Work

1. Profile `koinon serve` (CPU profile over at least 1 hour of normal use) and record the top
   costs in `../verification.md` before any change.
2. `internal/core/wake.go` (1 s ticker, line 661) and
   `internal/core/context_cycle_controller.go` (1 s ticker, line 1471): run the pass on a
   signal from the write path, with a slow fallback tick.
3. `internal/core/pane_watch.go`: skip the screen capture for a family that reports its waits
   by hook; cache the pane proof between ticks.
4. `internal/mcp/observe.go` (5 s loop in each `koinon mcp` process) and the Claude status line
   in `internal/setup/hooks.go` (3 processes every 30 s): reduce the work per wake.
5. Sessions page (#928, #931): batch the per-row `CycleDialogOf` and `contextCycleProbe` reads in
   `internal/core/context_cycle_controller.go`; extend the test to a 100-row page with
   `waiting_prompt` rows.
6. CHANGELOG. Only the measured top costs change; each change keeps its existing tests.

## Tests

As in the definition of done, Cost.
