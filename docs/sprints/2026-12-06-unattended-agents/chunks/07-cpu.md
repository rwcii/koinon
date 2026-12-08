# Chunk 07 — Daemon CPU

Cites `../decision.md` (acceptance 7) and `../definition-of-done.md` (Cost). Issues #959,
#928, #931. Depends on 04. Chunk 06 owns the roster match, the `member_idle` send, and
the inbox insert in `internal/core/pane_watch.go`. This chunk changes that file after chunk
06, which 04 depends on.

## Outcome

The idle daemon meets the two idle budgets in the definition of done, and the sessions page
reads the same number of times for 50 and 100 rows.

## Work

1. Base: run the idle-work test and the idle-CPU command of the definition of done at the
   sprint's base and record both. Profile `koinon serve` in the same setup to order the work.
2. The wake pass (the loop section of the shared `internal/core/wake.go`, 1 s ticker at line
   661) and `internal/core/context_cycle_controller.go` (1 s ticker at line 1471): run on a
   signal from the write path, with a slow fallback tick.
3. `internal/core/pane_watch.go`: throttle the screen capture for a family that reports its
   waits by hook (`claude`) from 5 s to a 60 s fallback cadence (keeping PDR 002, Decision 5
   pane-fallback, unsent-input, and unchanged-output alerts active at the 60 s cadence —
   60–120 s for unsent input, up to 60 s for fallback limit/unchanged-output — with next-tick
   capture on hook-only alerts); cache the pane proof between ticks (invalidating when the
   host exits). Chunk 06 owns the roster match, the `member_idle` send, and the inbox insert
   in this file. This work comes after that.
4. `internal/mcp/observe.go` (5 s loop in each `koinon mcp` process): reduce the work per wake
   (cache unchanged Claude registry records and skip redundant ticks for non-polled families).
   - **Status-line wrapper deferral (#989 — agents' design):**
     - **Status and source:** No maintainer decision found. Agents' design within the 2026-12-06
       sprint Cost scope (`../decision.md`, Acceptance 7; `../definition-of-done.md`, Cost),
       tracked as follow-up issue #989.
     - **Design and reason:** The options were direct-executing simple absolute-path status-line
       commands in `internal/setup/hooks.go` or keeping `/bin/sh -c` (matching how Claude Code
       runs status-line commands, observed 2026-09-23 in
       `docs/sprints/2026-09-23-peer-status/chunks/02-claude-statusline.md`). Chunk 07 keeps
       `/bin/sh -c` because both idle-daemon budgets already pass without changing `hooks.go`,
       and defers any status-line wrapper optimization to #989. Scope is `internal/setup/hooks.go`.
5. Sessions page (#928, #931): batch the per-row `CycleDialogOf` and `contextCycleProbe`
   (`internal/core/context_policy.go:403`) reads, called from the shared
   `internal/core/dashboard.go` lines 523 and 621. The test compares a 50-row and a 100-row page.
6. Head: run the same two measures; both budgets must pass. CHANGELOG.

## Tests

As in the definition of done, Cost: the idle-work test and the 100-row page test carry their
counts as limits.
