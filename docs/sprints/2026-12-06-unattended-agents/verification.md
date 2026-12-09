# Agents work without a person at the pane — verification

## Baseline, 2026-12-06 (develop 3a814413, installed v0.13.9)

| Measure | Value | Command or source |
| --- | --- | --- |
| Daemon CPU | 3 h 51 min CPU in 20 h 5 min run time (19% of one core) | `ps -o pcpu,etime,cputime -C koinon` |
| Fixed tokens per session, before the guide | about 14.2k (bytes / 4) | #958 area C |
| Guide, per family | 40.5 to 42.9 KB (about 10.4k tokens) | `koinon guide --agent FAMILY \| wc -c` |
| One managed cycle | about 28.6k tokens (estimate) | #958 area C |
| `internal/core` race tests | over 30 min on three full runs | #905 |

## Results

Each chunk adds its measurement and its live check here.

### Chunk 08 — Token load (#915)

Measured by `go test ./internal/contributor/ -run TestTokenLoadBudgets` on this computer.
The base is develop `3a81441369cbcb9f1bc0b660c7e4353010c44300`. The head is
`fix/915-token-load`. The four-part load is the default guide, the initialize
instructions, the tool-list JSON and the installed skill-listing stubs.

| Family | Base fixed | 60% cap | Head fixed | Base cycle | 75% cap | Head cycle |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| claude | 104443 | 62665 | 55835 | 124473 | 93354 | 76231 |
| codex | 104818 | 62890 | 55835 | 124848 | 93636 | 76231 |
| agy | 105548 | 63328 | 55835 | 125578 | 94183 | 76231 |
| opencode | 103129 | 61877 | 55835 | 123159 | 92369 | 76231 |
| grok | 103649 | 62189 | 55835 | 123679 | 92759 | 76231 |
| deepseek | 104687 | 62812 | 55835 | 125677 | 94257 | 77235 |

Head parts, every family: guide 1512, instructions 1143, tools 41909, skill listings 11271.
The cycle is the handoff skill (7650), that fixed load, the orient reply for a synthetic
handoff directory (4612, or 5616 for DeepSeek) and the pickup skill (8134). The orient reply
includes the managed-cycle section. Caps are the largest integer that is at most 60% or 75%
of the base. The test fails when `head * 100` exceeds `base * 60` or `base * 75`.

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
