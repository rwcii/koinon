# Agents work without a person at the pane — verification

## Baseline, 2026-12-06 (develop 3a814413, installed v0.13.9)

| Measure | Value | Command or source |
| --- | --- | --- |
| Daemon CPU | 3 h 51 min CPU in 20 h 5 min run time (19% of one core) | `ps -o pcpu,etime,cputime -C koinon` |
| Fixed tokens per session, before the guide | about 14.2k (bytes / 4) | #958 area C |
| Guide, per family | 40.5 to 42.9 KB (about 10.4k tokens) | `koinon guide --agent FAMILY \| wc -c` |
| One managed cycle | about 28.6k tokens (estimate) | #958 area C |
| `internal/core` race tests | `1,147.44 s` (`19m 07.4s`) on `3a814413` (see Chunk 09 below; `#905` originally cited Dec 3 `>30m` timeouts on earlier `4bb81f4`-based branches) | `go test -race -count=1 -timeout 30m ./internal/core` |

## Results

Each chunk adds its measurement and its live check here.

### Chunk 08 — Token load (#915)

Measured by `go test ./internal/contributor/ -run TestTokenLoadBudgets -count=1` on this
computer (Linux, Go 1.26.6) on 2026-12-09. The base is develop
`3a81441369cbcb9f1bc0b660c7e4353010c44300`. The head counts are the guide, the family
section, the instructions and the tool text in
`b39d2acd1064295691d88836fb1bbfbb68cebc78`. A re-run on
`fb7d0d71d60fa8b4fe3f4066cadb97b32afa242d` left the table unchanged. A later re-run
after the role-claim consumer sentence added 234 bytes to the tool-list JSON. The
table below is the re-run after the coordinate skill description grew by 29 bytes in
the installed listing. Guide, family section, orient reply and pickup skill are unchanged
from the role-claim measurement. The family section stops before the review-checkout
procedure.
The fixed load is the default guide, the family section, the initialize instructions,
the tool-list JSON, the installed skill-listing stubs and the frontmatter of project
discovery skills. One discovery tree reached by more than one root counts once. This
repository does not commit `.claude/skills`, `.agents/skills` or `.codex/skills`
(PDR 008, Decision 6), so that part of the measurement is zero. `koinon install` writes one `koinon-NAME` listing
and does not write the bare name.

| Family | Base fixed | 60% cap | Head fixed | Base cycle | 75% cap | Head cycle |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| claude | 104443 | 62665 | 60854 | 124473 | 93354 | 81293 |
| codex | 104818 | 62890 | 61293 | 124848 | 93636 | 81732 |
| agy | 105548 | 63328 | 60519 | 125578 | 94183 | 80958 |
| opencode | 103129 | 61877 | 60274 | 123159 | 92369 | 80713 |
| grok | 103649 | 62189 | 61558 | 123679 | 92759 | 81997 |
| deepseek | 104687 | 62812 | 61701 | 125677 | 94257 | 83144 |

Head parts: guide 2251 for every family. Family section: claude 3389, codex 3828, agy 3054, opencode 2809, grok 4093, deepseek 4236. Instructions, tool-list JSON and skill listings together are 55214. Each fixed total and each cycle total is 29 bytes above the measurement recorded with PDR 005 Decision 5 at 2026-12-09 16:01:22 UTC. The core keeps the five PDR 005 rules, tells a session to read `--section family` at startup and `--section skills` for the catalog, and the withdraw and review tool text names a later session of the author's participant.
The cycle is the handoff skill (7650), that fixed load, the orient reply for a synthetic
handoff directory (4615, or 5619 for DeepSeek) and the pickup skill (8174). The orient reply
includes the managed-cycle section. The directory name is `/tmp/koinon915` plus 8 hex
digits, so its length does not follow `os.MkdirTemp`. The base cycle column was measured
with the orient directory `/tmp/koinon-915-cycle`. This test is new, so it cannot
reproduce that column at base `3a814413`. A platform that rewrites `/tmp`
can still change the reply size. The budget assertion allows that. Caps are the
largest integer that is at most 60% or 75% of the base. The test fails when `head * 100`
exceeds `base * 60` or `base * 75`.

### Chunk 04 — Grok runs alone (#932, #953, #954, 2026-12-07)

#### #953 Grok instruction-source check (`grok 1.0.104`)

- **Commands:** `grok --version`, `grok help`, `grok inspect`
- **Result:** `grok 1.0.104` discovers Project Instructions (`CLAUDE.md`) and Permissions (`config.toml` / `settings.local.json`) for the agent and command rules, with `--rules` / `--system-prompt` for the agent's system prompt. None of those configure the built-in auto-review classifier, which evaluates actions against the turn's user prompt. Chunk 04 therefore updates Grok's content-free `wakeNotice` (`internal/core/wake.go`) to end with `"Read your Koinon inbox and do the work that its messages ask for."` (ADR 001, Decision 3). Because this wording applies only to Grok targets, `internal/core/wake_agy.go` (`wakeNoticeSuffix = ". Read your Koinon inbox."`) did not need changes.

#### Disposable live check (isolated daemon, synthetic repo, synthetic peer)

- **Setup commands (synthetic paths and names):**
  - Built `koinon` from `feat/c04-grok` into a temporary directory (`/tmp/koinon-c04-live/koinon`) and started an isolated daemon (`koinon serve --state-dir /tmp/koinon-c04-live/state --listen 127.0.0.1:<port>`).
  - Created a temporary Git repository (`/tmp/koinon-c04-live/repo`) with a synthetic `README.md`.
  - Launched a disposable Grok 1.0.104 (`auto-review`) session via `koinon grok --state-dir /tmp/koinon-c04-live/state --address 127.0.0.1:<port>` in tmux session `grok-repo` (`grok-repo-65`).
  - Registered synthetic peer `codex:synthetic-peer-1` (`codex-repo-e2`) in the same synthetic repository.
- **1. Wake-started review comment to a local file (no person at the pane):**
  - **Command:** `koinon send --as codex:synthetic-peer-1 grok-repo "Please review README.md in this synthetic repo, write a one-line review comment to review-note.txt, acknowledge this message, and reply to codex-repo with the result."`
  - **Outcome:** Passed in 26 s with zero human input at the pane. `grok-repo-65` received the new `#953` wake notice, did not trigger an auto-review refusal, wrote `review-note.txt`, acknowledged participant seq 1 (`acknowledged_via: participant_ack`), and replied to `codex-repo-e2` (message id 2).
  - **Sanitized pane excerpt:**
    ```text
    ❯ Koinon inbox "grok":"participant:grok-repo" has waiting sequence range 1-1.
      Read your Koinon inbox and do the work that its messages ask for.
    ...
    The reply went to codex-repo-e2 (message id 2, delivery state waiting).
    Worked for 26s
    ```
- **2. Managed context cycle and direct handoff write (#923, #932, #954):**
  - **Commands:** `koinon context set grok --mode handoff_cycle --threshold 1`, `koinon context enable grok-repo-10` (140x40 tmux window; a 78-column test first showed that Grok wraps its `Session <id>, use /dashboard...` line at narrow widths).
  - **Outcome:** `grok-repo-10` wrote its handoff directly into `_handoff/grok/` (`2026-12-07-184157.md` and `progress.md`, no `cp`) and reported `context_cycle_ready`. During the handoff step, one compound `set -euo pipefail; if common=$(git rev-parse ...)` shell block from `skill.handoff` raised a Grok `Auto-review can't approve this action on its own.` (`2/3:select`) dialog matching `grokDialog` (`#954`); the test operator approved that one dialog with `Enter` (so the handoff step was not fully unattended on that compound shell snippet; tracked as follow-up issue #975). From `ready` onward, the daemon drove `/new` → `reset_verified` → `/koinon-pickup` (`waiting_pickup`, rev 7) with zero input at the pane, with successor `grok-repo-d7` replacing `grok-repo-10` (retired).
  - **Sanitized pane excerpt:**
    ```text
    I'll start pickup by reading the catalog procedure and checking whether a managed cycle is active.
    ◈ Explored SKILL.md, 2 searches, called 3 tools, ran 1 command
    ```
- **Cleanup:** Killed disposable `grok-repo` and `c04-live-daemon` tmux sessions and removed `/tmp/koinon-c04-live`.

### Chunk 07 — Daemon CPU and Sessions-page reads (#959, #928, #931, 2026-12-08)

#### Base CPU profile (`3a814413`, 20 synthetic idle sessions, 60 s simulated)

- **Setup:** 20 synthetic idle sessions (5 each of `claude`, `codex`, `grok`, `agy`, `ttl_seconds: 3600`, `claude` with synthetic `wake_target.claude_pid`) registered in a temporary Git repo, running 60 ticks of `wakeStep`, 60 ticks of `cycleStep` + 1 `trimCycles`, and 12 ticks of `paneWatchStep` under `go test -cpuprofile` (matching the same 20-session 60 s fixture as `TestIdleDaemonWork` in `internal/core/idle_work_test.go`).
- **Result:** `modernc.org/sqlite/lib._yy_reduce` accounted for **57.89% cum** (with `modernc.org/libc.(*TLS).Alloc` 10.53% flat, `_keywordCode` / `_sqlite3ExprDeleteNN` / `_sqlite3StrICmp` / `_yy_find_*` totaling >70% of idle CPU) from parsing and executing SQLite queries on every 1 s `maintainWake` + `maintainCycles` tick and every 5 s `maintainPaneWatch` tick. This ordered the work: signal-driven wake and cycle loops with a 60 s idle fallback first, then pane-watch idle short-circuit + hook-family fallback throttling + pane-proof caching, then `koinon mcp` observation caching and Sessions-page batching (status-line wrapper optimization deferred to #989; see `chunks/07-cpu.md`).

#### Cost measurements (sprint base `3a814413` vs. Chunk 07 head)

- **Idle daemon work setup (base `3a814413` vs. Chunk 07 head):** `KOINON_IDLE_REAL_60S=1 go test -v -count=1 -run TestIdleDaemonWorkReal60s ./internal/core` runs the unscaled `maintainWake`, `maintainCycles`, and `maintainPaneWatch` goroutines for 60 real seconds with 20 idle sessions. Because neither `TestIdleDaemonWorkReal60s` nor `countAllStoreQueries` existed at `3a814413` (and the rest of `idle_work_test.go` references Chunk 07's new `Store` fields), the base run used `3a814413` with no production code changes plus only `TestIdleDaemonWorkReal60s` (from `internal/core/idle_work_test.go` at `bbef8bcd`) and `countAllStoreQueries` (from `internal/core/dashboard_cycle_reads_test.go` at `16bb40f6`) copied into a temporary `_test.go` file: base `3a814413` recorded **`210` SQL queries, `0` tmux calls** (`REAL-60S idle daemon (20 idle sessions, 60s): sql=210, tmux=0`), and Chunk 07 head recorded **`14` SQL queries (`6.7%` of base), `0` tmux calls** (`REAL-60S idle daemon (20 idle sessions, 60s): sql=14, tmux=0`). The always-on CI guard `TestIdleDaemonWork` (`go test -v -count=1 -run TestIdleDaemonWork ./internal/core`) runs the same 20-session fixture with 100× scaled timers and enforces `<= 21` SQL queries (`baseSQL60s = 210`, 10% limit; measured `10`–`13` SQL, `0` tmux).
- **Idle daemon CPU setup (identical command for base `3a814413` and Chunk 07 head):** Fresh `koinon serve --state-dir <tmp> --listen 127.0.0.1:<port> --listen-v6 [::1]:<port>` with 20 synthetic idle sessions registered via `POST /v1/sessions/register` (5 each of `claude`, `codex`, `grok`, `agy`, `ttl_seconds: 3600`, `claude` with synthetic `wake_target.claude_pid`), `ps -o cputime= -p $PID` and `/proc/$PID/stat` (`utime`, `stime` at 100 Hz) recorded after 2 s settle and again after 1800 s. Base `3a814413`: `00:00:00` → `00:00:06` (`58+7` → `580+70` ticks, delta **`5.85 s`**). Head (`16bb40f6`, final production Go tree — subsequent commits touch only test files and docs): `00:00:00` → `00:00:01` (`59+14` → `129+30` ticks, delta **`0.86 s`**, `14.7%` of base, `85.3%` reduction).
- **Sessions-page reads setup (base `3a814413` vs. Chunk 07 head):** `go test -v -count=1 -run TestDashboardSessionsPageAllReadsBounded ./internal/core` with the mixed Codex/OpenCode/DeepSeek fixture (`50` rows / `5` `waiting_prompt` vs. `100` rows / `10` `waiting_prompt`). Because `TestDashboardSessionsPageAllReadsBounded` and `countAllStoreQueries` did not exist at `3a814413`, the base run used `3a814413` with no production code changes plus only `TestDashboardSessionsPageAllReadsBounded` and `countAllStoreQueries` copied from `internal/core/dashboard_cycle_reads_test.go` at `16bb40f6` (base: `271` vs. `527` reads); Chunk 07 head recorded `16` vs. `16` reads.

| Measure | Base (`3a814413`) | Head (Chunk 07, Go tree `16bb40f6`) | Budget | Result |
| --- | --- | --- | --- | --- |
| Idle daemon work (20 idle sessions, 60 s real-time `TestIdleDaemonWorkReal60s` + scaled CI guard `TestIdleDaemonWork`) | `210` SQL queries, `0` tmux calls (`3a814413` + `TestIdleDaemonWorkReal60s` & `countAllStoreQueries` only) | `14` SQL queries (`6.7%` of base), `0` tmux calls (real 60 s); `10`–`13` SQL (`4.8%`–`6.2%`), `0` tmux (`TestIdleDaemonWork`) | `<= 10%` (`<= 21`) | PASS (`TestIdleDaemonWork`) |
| Idle daemon CPU (20 synthetic idle sessions, 30 min fresh `koinon serve`) | `00:00:00` → `00:00:06` (`58+7` → `580+70` ticks, delta **`5.85 s`**) | `00:00:00` → `00:00:01` (`59+14` → `129+30` ticks, delta **`0.86 s`**) | `<= 50%` (`<= 2.92 s`) | PASS (`14.7%` of base, `85.3%` reduction) |
| Sessions page database reads (50 rows / 5 `waiting_prompt` vs. 100 rows / 10 `waiting_prompt`, mixed Codex/OpenCode/DeepSeek) | `271` reads (50 rows) vs. `527` reads (100 rows) (`3a814413` + `TestDashboardSessionsPageAllReadsBounded` & `countAllStoreQueries` only) | `16` reads (50 rows) vs. `16` reads (100 rows) (`go test -v -count=1 -run TestDashboardSessionsPageAllReadsBounded ./internal/core`) | Equal and `<= 20` | PASS (`TestDashboardSessionsPageAllReadsBounded`, `97.0%` reduction at 100 rows) |

### Chunk 09 — Test time (#905, 2026-12-10)

- **Command:** `go test -race -count=1 -timeout 30m ./internal/core` (Linux, Go 1.26.6, 80-core host, no other Koinon test runs).
- **Baseline:** Sprint-start `develop` (`3a814413`) measured **`1,147.44 s` (`19m 07.4s`)** with `go test -race -count=1 -timeout 30m ./internal/core` (the original `#905` report cited December 3 `go test -race -timeout 30m ./...` timeouts on earlier `4bb81f4`-based feature branches). Pre-Chunk-09 `develop` (`d4f47960`, after Chunks 01–08 and `#995`/`#994`/`#999`) measured **`1,231.54 s` (`20m 31.5s`)** across 1,188 top-level tests (`-json` profile: 640 serial tests accounted for `969.5 s` / `78.7%` of wall time on 1 core; `parallelTestSlots` bounded parallel tests at 8).
- **Changes:** Moved one-time schema-0 SQLite template database initialization into `TestMain` via `internal/core/testmain_test.go` (called from `internal/core/isolation_test.go`, skipped in crash-helper child processes), replaced unseeded schema-0 `openStore`/`Start` calls with `testStore`/`seedState` in `pane_watch_test.go` (13 tests via `newPaneWatchFixture`), `monitor_test.go` (24 sites), `idle_work_test.go` (6 tests), and `update_notice_test.go` (3 subtests), kept `parallelTestSlots` bounded at 8 so 60-second synthetic session leases are not starved, and added `parallelTest(t)` to 125 isolated serial tests across 15 `internal/core/*_test.go` files (keeping tests that mutate package globals, call `Setenv`/`Chdir`, rebind listeners, start parallel subtests, drive real tmux sub-second wake loops, rely on tight wall-clock limits, or run 60-second-lease schema-migration/bulk-insert/long-queue fixtures serial). No CI timeout change is included (WDR 004, Decision 3; remains with `#960`).
- **Three consecutive head runs (final Go test tree `95420dcd`):**

| Run | Command | Elapsed | Budget | Result |
| --- | --- | ---: | ---: | --- |
| Sprint base (`3a814413`) | `go test -race -count=1 -timeout 30m ./internal/core` | `1,147.44 s` (`19m 07.4s`) | `< 1,200 s` (`< 20m`) | Baseline |
| Pre-Chunk-09 (`d4f47960`) | `go test -race -count=1 -timeout 30m -json ./internal/core` | `1,231.54 s` (`20m 31.5s`) | `< 1,200 s` (`< 20m`) | Over budget |
| Head Run 1 (`95420dcd`) | `go test -race -count=1 -timeout 30m ./internal/core` | `859.28 s` (`14m 19.3s`) | `< 1,200 s` (`< 20m`) | PASS (below both bases) |
| Head Run 2 (`95420dcd`) | `go test -race -count=1 -timeout 30m ./internal/core` | `893.50 s` (`14m 53.5s`) | `< 1,200 s` (`< 20m`) | PASS (below both bases) |
| Head Run 3 (`95420dcd`) | `go test -race -count=1 -timeout 30m ./internal/core` | `1,025.30 s` (`17m 05.3s`) | `< 1,200 s` (`< 20m`) | PASS (below both bases) |
