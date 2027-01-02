# Changelog

User-visible changes to Koinon are recorded here. Unreleased entries move
into a dated release section when promoted to `main`.

## Unreleased

## [0.13.20] - 2027-01-02

- The pending wake check skips handled messages so busy inbox histories do
  not stall daemon status and dashboard reads (#1167).

v0.13.20 keeps schema 44. Stop the daemon and make a
[private backup](docs/INSTALL.md#back-up-the-schema-in-use-before-upgrading)
before following the [Go upgrade steps](docs/INSTALL.md#upgrade-the-go-runtime).
Keep the existing service mode, prefix, and state directory. Verify v0.13.20
and schema 44 with `koinon version` and `koinon status`.

## [0.13.19] - 2027-01-01

v0.13.19 restores Antigravity CLI 1.6.7 managed context cycles and includes
eleven fixes from the Wave A bundle (#1157).

- Antigravity CLI 1.6.7 managed context cycles recognize the lowercase slash-menu hint
  for `/clear` and `/koinon-pickup` (#1158).
- Decision-citation checks require the explicit `--stdin` option (#943).
- Review checkout cleanup treats blank-only lsof stderr as a scan error (#945).
- The source review and audit skills check decision records for unsupported clauses,
  inspect permission ask lists, and flag requirements that contradict standing rules
  without an applicable decision or contradict live tool contracts (#969).
- Doctor reports no survey opt-out when the Antigravity CLI settings directory is absent (#1019).
- The agent guide, primer, and shared skills no longer classify family auto-review as a
  refusal. The coordination skill explains how to verify existing approval before answering
  a pending Grok one-time permission prompt (#1128, PDR 005 Decision 5).
- The Homebrew upgrade steps distinguish user services from macOS system
  services (#949).
- Tests synchronize room delivery, forwarded wait cancellation, and same-port
  link setup. Isolated fixtures also cover monitor restart and offline link
  introduction (#951, #1005, #1016, #1061).
- The survey uninstall decision and source comments reflect the implemented
  behavior (#1020, #1155).

v0.13.19 keeps schema 44. Stop the daemon and make a
[private backup](docs/INSTALL.md#back-up-the-schema-in-use-before-upgrading)
before following the [Go upgrade steps](docs/INSTALL.md#upgrade-the-go-runtime).
Keep the existing service mode, prefix, and state directory. Verify v0.13.19
and schema 44 with `koinon version` and `koinon status`.

## [0.13.18] - 2026-12-28

v0.13.18 enables the native Darwin adapters for verified terminal wakes and
managed context handoffs.

- On macOS, Antigravity, Grok, OpenCode and DeepSeek can start managed context
  handoffs, and Antigravity can receive verified tmux pane wakes. The adapters
  still check each step before acting (#1127, PDR 006 Decision 5).

The native adapter checks ran on Linux with Antigravity CLI 1.4.7, OpenCode
1.18.35, DeepSeek Harness 0.2.0-rc.2, and Grok Build 1.0.50. Antigravity's
macOS screen checks are tracked in #872.

v0.13.18 keeps schema 44. Before upgrading, stop the daemon and make a
[private backup](docs/INSTALL.md#back-up-the-schema-in-use-before-upgrading)
of the entire state directory. Follow the
[Go runtime upgrade steps](docs/INSTALL.md#upgrade-the-go-runtime)
with your existing service mode, prefix, and state directory. Verify v0.13.18
and schema 44 with `koinon version` and `koinon status`. Sign in again if you
use the local dashboard, because a daemon restart ends its login session.

## [0.13.17] - 2026-12-27

v0.13.17 keeps Grok and Claude Code sessions connected when their executable names change.

- Grok and Claude Code MCP sessions keep their identity when agent executables are
  renamed. Grok's unified process lookup and cycle foreground checks use native session
  evidence. The shared Grok and Cursor binary uses native process evidence to identify
  each session, including when nested (#1117, ADR 001 Decision 1). A unified
  helper needs its own active-session row or a verified route to its host. If two
  sessions overlap in the same process, retry after the switch finishes. If an
  older helper with only an app marker or an unmarked supervisor loses Koinon
  access after an upgrade, restart the session with a provider version that
  supplies one of those signals. On MCP binary replacement, renewal keeps using
  the verified host while its registry row is temporarily absent.

## [0.13.16] - 2026-12-21

v0.13.16 bounds live context checks in the dashboard and CLI, fixes Antigravity
status-line setup, adds status-line diagnostics to `koinon doctor`, and keeps
internal review diagnostics out of public pull request comments.

- The peer-review, source-review and pair skills keep lookup diagnostics and internal session
  IDs out of public pull request comments and silently omit attribution when it is disabled
  (#1103, WDR 003 Decision 3).

- `koinon context show` checks active sessions concurrently within a three-second budget per
  page. Sessions with unfinished live checks remain in the output with `probe_timeout` and
  can still show a waiting dialog through a separate bounded read (#1106, PDR 006 Decision 1).

- `koinon doctor` now reports `statusline_changed` and `statusline_unverified` for
  configured Claude, Antigravity and Grok status lines. Text and JSON reports identify the
  affected family and give a recovery step. A finding makes the command exit nonzero.
  The check skips unconfigured status lines and leaves settings unchanged (#1102).

- Antigravity setup and managed context checks accept an explicit `enabled: true` on the
  recorded Koinon status line. Setup preserves that entry, and removal can restore the
  saved original. If setup recorded a disabled status line, the managed context check
  explains how to restore and enable the original before running setup again (#1101).
- The Sessions dashboard checks cycle availability concurrently when turning context on for
  multiple sessions. If a check cannot finish in time, the dashboard reports which sessions
  were refused and still applies the eligible selections (#1100).

To upgrade from v0.13.15:

1. Stop the daemon and make a [private schema 44 backup](docs/INSTALL.md#back-up-the-schema-in-use-before-upgrading)
   of the entire state directory while it is stopped.
2. Follow the [Go runtime upgrade steps](docs/INSTALL.md#upgrade-the-go-runtime).
   Keep the existing service mode, installation prefix, and state directory.
3. Run `koinon version` and `koinon status` to confirm v0.13.16 and schema 44.
   Use the configured state directory if you customized it. Sign in again if you use
   the local dashboard, because a daemon restart ends its login session.

v0.13.16 keeps schema 44. If you need to roll back, follow the
[pre-upgrade backup and restore steps](docs/INSTALL.md#restore-the-pre-upgrade-backup).

## 2026-12-20 — Sessions dashboard responsiveness and managed handoffs

v0.13.15 limits the time the Sessions dashboard spends on live probes (#1089),
supports managed context cycles for sessions without a held participant address
(#1093), and requires affected active runbooks to be updated with the change (#1092).

- The Sessions page now bounds live row checks to three seconds with eight workers and
  16 concurrent probes across requests, and caches Codex rollout paths for display. A
  `probe_timeout` row keeps its cycle details and Enable action, shows an unknown live
  Claude subagent count, and gets a separate one-second dialog read with eight fallback
  slots across requests (#1089, PDR 006 Decision 1).
- Agy, Codex, DeepSeek, Grok and OpenCode can run managed handoffs without a role or a held
  participant address. Pickup can retire the cleared unheld peer and keeps its direct inbox
  and native-session work claims with that identity. Both managed context modes refuse
  subagents (#1093, PDR 006 Decision 1). Pickup can carry the managed context Enable to the
  proven successor (PDR 006, Decision 2).
- After a managed Codex clear, queue wakes wait for fresh proof that the thread is current.
  Changing a participant holder also ends any unheld cycles of the former and selected
  holders (#1093, PDR 006 Decision 1).
- The ship and preflight docs gates now require updating every affected active runbook
  in the same change and removing outdated status banners and retired steps
  (#1092, WDR 004 Decision 7).

To upgrade from v0.13.14:

1. Stop the daemon and make a [private schema 44 backup](docs/INSTALL.md#back-up-the-schema-in-use-before-upgrading)
   of the entire state directory while it is stopped.
2. Follow the [Go runtime upgrade steps](docs/INSTALL.md#upgrade-the-go-runtime).
   Keep your existing service mode, installation prefix, and state directory.
3. Run `koinon status` and confirm v0.13.15 and schema 44. Use the same state directory
   if it is customized.

v0.13.15 keeps schema 44. If you need to roll back, use the
[pre-upgrade backup and restore steps](docs/INSTALL.md#restore-the-pre-upgrade-backup).

## 2026-12-15 — Programmatic fix-loop enforcement, Teams Kanban UX, Grok/Agy wake fixes, and decision-tool slimming

v0.13.14 upgrades the store to schema 44 for deterministic daemon fix-loop tracking, push alerts,
unpaused PR terminal clears, Attention/Teams Fix Loop badges and authenticated dashboard release,
and `scripts/preflight-run.sh` (`setup.preflight-runner`) round-3 pause stopping (#1043, #1070);
adds active-only filtering, search, searchable Branch/Sprint dropdowns, left-to-right Kanban flow,
and GitHub/decision links on `/dashboard/teams` (#1065); fixes Grok dimmed wake autosuggestions
and boxed composer detection (#1030) and Antigravity background-task drawer composer detection
(#1058); slims `decision_close`/`decision_edit` replies and adds `decision_get --summary` (#1041,
#1050); and clarifies decision-board `kind` semantics with an `fyi` `form_notes` guardrail (#1062).

- Wired `scripts/preflight-run.sh` (and the embedded catalog item `setup.preflight-runner`,
  installed by adopting projects as `scripts/koinon-preflight-run.sh`) to the daemon fix-loop
  tracker: resolves canonical repository, item key (`PREFLIGHT_FIX_LOOP_ITEM`, current branch
  name, or head-scoped `detached:<head>`), and frozen 40-hex head; checks `koinon fix-loop status`
  before spawning workers (blocking on confirmed `paused: true`, warning and proceeding when
  offline/unavailable, keeping read-only `--verify-result` unlocked); records per-lens
  (`preflight:<lens>`, skipping cached lenses reused from an earlier head) pass/reject/low-only/infra_error
  outcomes and aggregate `preflight` `pass` when all enabled lenses approve; and aligned the
  `preflight` and `ship` skills for round-2 warn, round-3 pause stop, and maintainer-only release
  (WDR 003 Decision 6, #1043, #1070 PR 2c).
- Added compact Fix Loop badges (state, round, item, source, repeated files, age) to
  `/dashboard/attention` (up to 20 active items across repositories, showing the canonical
  repository path next to each release form) and `/dashboard/teams` (repository-scoped counts
  on team cards and read-only repository-scoped lists on team detail, where each badge links to
  `/dashboard/attention?fix_loop_repo=...&fix_loop_key=...` to place that active item first
  within the 20-item preview — agents' design), plus authenticated
  `POST /dashboard/actions/fix-loop-release` with Origin/CSRF checks, exact
  `(repository, item_key)` targeting, atomic `fix-loop-release` audit, dashboard maintainer
  attribution, and retained `blocked_heads_json` (WDR 003 Decision 6, #1043, #1070 PR 2b).
- Added daemon fix-loop push alerts (`fix_loop_warn` at round 2, `pr_fix_loop` once per pause
  episode at round 3+, selectable via `team` monitor `kinds` with atomic `fix_loop.alerted.v1`
  per-subscriber deduplication, quoted item/source labels, and 30 s retry) and internal PR monitor
  terminal clears (`pr_merged` into `base.repo.default_branch` or a GitHub-protected base branch
  for unpaused streaks `streak < 3` only — `paused` items lift only via maintainer-authenticated
  `POST /v1/maintainer/fix-loop-release`, and unmerged closes or unprotected non-default merges do
  not auto-clear; guarded by canonical `origin` repo, same-repo-only branch matching,
  `merged_at >= first_review_at`, ancestor-head proof, in-transaction `state != paused` and
  `(last_blocked_head, first_review_at)` revalidation, atomic `fix-loop-terminal-clear` audit, and
  30 s in-memory retry; PDR 002 Decision 5, WDR 003 Decision 6, #1043, #1070 PR 2a).
- Added programmatic daemon fix-loop tracking (SQLite schema 44 tables `review_outcomes` and
  `fix_loop_state`, `/v1/fix-loop/record|status` and maintainer-authenticated
  `/v1/maintainer/fix-loop-release` endpoints, `koinon fix-loop record|status` CLI, read-only
  `fix_loop` MCP tool, and `koinon guide` tool entry; tightened repeated MCP parameter
  descriptions without dropping semantics to stay within per-family token load budgets;
  WDR 003 Decision 6, #1043 PR 1). A schema 43 binary refuses the upgraded store; see
  `docs/INSTALL.md` for backup and rollback steps.
- Fixed Grok wake stalls when Grok's history shows an earlier `Koinon inbox ...` wake line as a
  dimmed/italic-gray autosuggestion without `Enter:send`/`Enter:queue` (keeping #932's
  `Enter`-only / no-`Tab` rule), required a newly observed or more numerous matching `❯` prompt
  row before confirming a Grok wake as `notified` (gating `Enter`-only retry and `C-u` cleanup
  on actual typed wakes), and fixed `classifyGrokPane` to read Grok's boxed `│ ❯` composer and
  detect `grokRunning` / shortcut-bar `ctrl+c:cancel` busy states for `unsent_input` and
  `unchanged_output` push-monitor alerts (PDR 002 Decision 1, #1030).
- Changed `decision_close` and `decision_edit` replies to compact summaries (callers that need
  the full card read it with `decision_get`), added optional `summary` to `decision_get` (MCP and
  CLI `koinon decision get --summary`, preserving `record.instruction`), and clarified
  `koinon decision get` CLI usage when `--reference` is omitted or passed positionally
  (PDR 007 Decision 6, #1041, #1050).
- Fixed Antigravity (`agy`) composer detection (`agyComposer`) to skip an intervening
  background-task drawer box between the composer and footer, preventing false
  `not_idle.input_line_not_found` / `receiver_busy` wake and context-cycle failures when
  background tasks are displayed (PDR 002 Decision 1, #1058).
- Reordered the dashboard **Teams** Sprint Kanban board left-to-right with descriptive labels
  (**Planned** -> **Ready** -> **In Progress** -> **Blocked / Needs Decision** -> **Done**), and
  added GitHub PR/issue links (resolved from local `origin` remote) and blocking decision-card
  links on blocked work items (PDR 012 Decision 4, #1065).
- Updated the dashboard **Teams** page (`/dashboard/teams`, PDR 012 Decision 3) to default to
  active teams only with Sessions-style `Active` / `Inactive` / `All` filter pills and search
  (`q`), and replaced the inline Branch and Sprint button lists on the team detail page with
  searchable dropdowns (#1065).
- Clarified decision-board `kind` semantics (`decision`, `task`, `fyi`) in the `decision_create` /
  `decision_edit` MCP schema, CLI usage, `koinon guide` (core, `--section decisions`, and
  `--agent agy --section family`), `skill.card`, and `skill.coordinate`; added an advisory
  `form_notes` guardrail (`CardFYINote`, PDR 007 Decision 1) whenever `kind: "fyi"` carries
  non-empty `commands` or `recommendation`; and stated consistently across surfaces not to ask in
  plain chat text (including yes/no or scheduling questions, and overriding Antigravity CLI
  1.5.25's `ask_question` yes/no plain-text fallback; PDR 005 Decision 5) (#1062).

To upgrade from v0.13.13:

1. Stop the daemon and make a [private schema 43 backup](docs/INSTALL.md#back-up-the-schema-in-use-before-upgrading)
   of the entire state directory while it is stopped.
2. With Homebrew, run `brew update` and `brew upgrade koinon`. If a service manager runs
   your downloaded binary, run [the new binary's install command](docs/INSTALL.md#upgrade-the-go-runtime)
   with the same prefix and state directory. For a manually managed daemon, use the new
   binary with your existing startup command in the next step.
3. Start the new daemon. After a Homebrew upgrade, run `koinon install` for a user service
   or `$(brew --prefix)/bin/koinon install --system` for a macOS system service. Repeat
   the existing installation options, including any custom `--prefix` or `--state-dir`.
4. Run `koinon status` and confirm v0.13.14 and schema 44. Use the same state directory if
   it is customized.

Upgrade notes:

- v0.13.14 migrates the store from schema 43 to schema 44 (`review_outcomes` and
  `fix_loop_state`). Binaries through v0.13.13 refuse a schema 44 store, so rolling back to
  v0.13.13 requires the [restore steps](docs/INSTALL.md#restore-the-pre-upgrade-backup) with
  the pre-upgrade schema 43 backup.
- The restart ends local dashboard logins. Log in again with the Koinon password or run
  `koinon dashboard` for a one-time link. Remote sign-ins keep the rest of their fixed
  48-hour window.

## 2026-12-12 — Teams console, monitor dedup & carryover, Grok wake fixes, and decision-card UX

v0.13.13 adds the read-only Teams console view and Sprint Kanban board (#990), carries active
push-monitor subscriptions across managed context-cycle pickups (#1015), deduplicates
`permission_prompt` alerts with a 5-minute cooldown and adds per-member `member_kinds` (#1014),
adds `pr_checks_settled` terminal-only PR check wakes (#1038), fixes Grok sparse permission
dialogs (#1045) and truecolor dark-gray `"Build anything"` idle detection (#1047), adds
decision-card density `form_notes` and dashboard progressive disclosure (#1048), and records
WDR 007 for small single-layer PRs and pre-preflight self-audits. The store stays on schema 43.

- Dashboard decision cards and read-only lookup pages (`/dashboard/decisions`, shared `body`
  template) now display `Recommendation` and `Commands` prominently (after `Where`, `Changes`,
  `Review`, and an `open`-by-default collapsible `Earlier approved recommendations` disclosure)
  and wrap secondary sections (`Context`, `Agent text`, `Withdrawals`, and populated `Recipients`)
  in `<details class="card-section" data-key="...">` progressive disclosures whose open state
  persists across live refreshes; `Recipients` opens by default when any recipient is unresolved,
  and an empty-recipients warning stays inline (#1048).
- Contributor workflow records WDR 007 adopting small single-layer pull requests for multi-layer
  deliverables and a five-point pre-preflight self-audit (wiring, `PROTOCOL.md`, `CHANGELOG.md`,
  PDR/WDR attribution, and portable skill opt-in) before `scripts/preflight-run.sh` (updating
  `CONTRIBUTING.md` and `.koinon/skills/preflight.md`).
- Grok idle detection (`grokIdle`) and post-Enter submit confirmation (`wakeGrok`) now recognize
  Grok Build 1.0.50's 24-bit truecolor dark-gray `"Build anything"` placeholder (`\x1b[38;2;R;G;Bm`
  with neutral `R == G == B <= 128`, such as `78;78;78`) as an empty composer when no submit bar is
  shown, fixing stalled wakes and post-Enter confirmation on idle Grok panes (#1047).
- Decision-card authoring (`CardFormNotes`, tool field text, `koinon guide`, and the `card` skill)
  keeps the 2500/3000-character ceilings while adding non-refusing advisory `form_notes` when
  `context` exceeds 1200 characters, `recommendation` exceeds 1500 characters, or any non-fenced
  paragraph or list item exceeds 300 characters, prompting short scannable ASD-STE100 bullets
  (#1048).
- Grok `permission_prompt` dialog detection (`grokDialog`) now accepts sparse strictly-increasing
  numbered option rows bounded by the `:select` footer range (such as `1/5:select` with rows
  `1, 3, 4, 5` when Grok shows `e edit pattern`), preventing missed auto-review prompt alerts
  (#1045).
- PR push monitor adds opt-in selectable kind `pr_checks_settled` (`--kinds pr_state,pr_checks_settled,pr_error`)
  that suppresses intermediate passing check-count ticks and emits at most one deduplicated wake per
  head on the first failing/errored check and one wake per settled check-run set (including on the
  first poll if already failing or settled, and re-arming on same-head late or re-run checks; #1038).
- Team `permission_prompt` alerts now emit once per open prompt with a 5-minute reminder cooldown
  (keeping the fixed content-free alert line while deduplicating in memory), and `monitor` `team`
  `start` accepts optional per-member `member_kinds` (`--member-kinds MEMBER=K,...`) overrides
  returned in `team_member_kinds` (#1014).
- Console UI adds a read-only **Teams** view (`/dashboard/teams`) showing repository-cohort teams,
  live rosters, summary tiles, an ordered sprint-chunk strip, a 5-column Kanban board correlating
  waiting decisions, live `work_items` (`<sprint>/<NN>`), and tracked completion evidence, and a
  Git-committed regular-blob Markdown explorer for `docs/sprints/` on selectable local branch refs
  (#990).
- Managed context-cycle pickups now carry active `team` (same repository) and `pr` push-monitor
  subscriptions—along with in-memory PR snapshot state and `member_idle` cooldown bounds—from
  the predecessor session to the proven successor without clobbering subscriptions the successor
  already started (#1015).

To upgrade from v0.13.12:

1. Stop the daemon and make a [private schema 43 backup](docs/INSTALL.md#back-up-the-schema-in-use-before-upgrading)
   of the entire state directory while it is stopped.
2. With Homebrew, run `brew update` and `brew upgrade koinon`. If a service manager runs
   your downloaded binary, run [the new binary's install command](docs/INSTALL.md#upgrade-the-go-runtime)
   with the same prefix and state directory. For a manually managed daemon, use the new
   binary with your existing startup command in the next step.
3. Start the new daemon. After a Homebrew upgrade, run `koinon install` for a user service
   or `$(brew --prefix)/bin/koinon install --system` for a macOS system service. Repeat
   the existing installation options, including any custom `--prefix` or `--state-dir`.
4. Run `koinon status` and confirm v0.13.13 and schema 43. Use the same state directory if
   it is customized.

Upgrade notes:

- v0.13.13 keeps schema 43. To roll back to v0.13.12, follow the
  [restore steps](docs/INSTALL.md#restore-the-pre-upgrade-backup) with the schema 43 backup.
- The restart ends local dashboard logins. Log in again with the Koinon password or run
  `koinon dashboard` for a one-time link. Remote sign-ins keep the rest of their fixed
  48-hour window.

## 2026-12-11 — Chunk 09 test speed, feedback survey opt-outs, and Codex/Grok fixes

v0.13.12 completes the unattended-agents sprint (Chunk 09, #905), turns off official Claude
Code and Antigravity CLI interactive feedback surveys in `koinon setup` / `koinon install`
(#1011), keeps Grok managed-cycle Enable across unverified `/new` menus (#999), recognizes
Codex 0.174.0+ composer border rules (#976, part of #1000), and aligns handoff maintainer-wait board
references and decision-record review rules (#994, #995). The store stays on schema 43.

- `koinon setup` and `koinon install` (including automatic completion for already-configured
  families without re-enabling a declined status line) turn off each family's dedicated
  official interactive feedback survey: Claude Code sets `CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY`
  to `"1"` in `settings.json` `env`, and Antigravity sets `showFeedbackSurvey` to false (when
  the `antigravity-cli` directory exists). Grok (whose `[features] feedback` gates manual
  `/feedback` and `send_feedback`), Codex, OpenCode, and DeepSeek have no dedicated
  session-survey opt-out and are left unchanged. `koinon install --plan` emits reason
  `survey_opt_out_needed` when a configured Claude or agy family still needs that opt-out and
  reports survey-only inspection errors in advisory `survey_notes` (when the shared settings
  file cannot be read for an active status line, the status-line check still stops the plan
  with `agent_unreadable`). `koinon doctor` reports each family's opt-out state (`set`/`not
  set`/`not available`/`error`; JSON `opt_out_set`/`opt_out_needed`/`no_opt_out`/`error`) and
  still passes when an opt-out is absent. `koinon uninstall` leaves the opt-out in place,
  matching `autoCompactWindow` (#1011, PDR 003 Decision 7).
- Reduced `internal/core` `-race` test runtime below both the 20-minute budget and the
  sprint-start baseline (Chunk 09 of the unattended-agents sprint, #905): moved one-time
  migrated SQLite template database creation into `TestMain` (`internal/core/testmain_test.go`),
  seeded unseeded `openStore`/`Start` fixtures in `pane_watch_test.go`, `monitor_test.go`,
  `idle_work_test.go`, and `update_notice_test.go` from that template, and parallelized 125
  isolated serial tests through the bounded `parallelTest` helper (three consecutive
  `go test -race -count=1` runs finished in 14m 19s to 17m 05s, down from 19m 07s at sprint
  start `3a814413` and 20m 32s on pre-Chunk-09 `develop`; CI timeouts are unchanged per
  WDR 004 Decision 3).
- A Grok managed cycle waits up to 10 seconds, instead of 3, to read back each key, including
  the `/new` menu, the new-session notice, the pickup and an erase. It releases the wake lock
  between those reads, so another session's register or acknowledgement is not held for the
  whole wait. When `/new` is erased before Enter because that menu was not read back, the cycle
  returns to ready and keeps Enable for the rest of that ready stage, with reason
  `new_menu_unverified`, instead of ending uncertain as `pickup_entry_unverified`. While the
  pane stays idle it does not type `/new` again. A native dialog during that wait leaves it,
  and a later idle look can type `/new` again. That stage's deadline ends
  `ready_timeout.new_menu_unverified` and then turns Enable off. A draft asks for a new
  handoff. A pickup menu miss stays `pickup_entry_unverified`. A `/new` that was submitted and
  whose new-session notice is not read back stays uncertain. If the cycle ends during a
  read-back, Koinon still erases the `/new` or `/koinon-pickup` it typed only while the composer
  shows exactly that text, the host proof passes, and the screen positively shows the session
  notice for the session the text was typed into: the successor during pickup, otherwise the
  session being cleared. A notice for another session, or a screen with no session notice, leaves
  that draft. A capture that
  finishes after the wait is not a receipt. A Grok dashboard dialog answer keeps the wake
  lock and waits at most 3 seconds to read the dialog gone, so the request stays inside the
  write timeout. Other families keep their own dialog waits.
  (#999, PDR 006 Decision 6).
- Updated `skill.handoff` and `skill.pickup` so maintainer-waiting steps carry their open
  decision-board card reference (filing a missing card at once with an unavailable-board
  fallback, and on pickup—treating unreferenced-wait reconciliation as `resumed_next_turn`
  ready work and checking after recovering remaining `waiting`/`in_progress`/`returned`
  pages—reusing any existing matching card (and saving its reference) or saving a pending
  reference in `progress.md` before filing a verified still-unanswered maintainer wait once
  (filing an absent pending reference on retry rather than stranding it, including pre-upgrade
  snapshots), while reporting unexpectedly missing filed cards, withdrawn, or decided cards
  as differences and never refiling decided or withdrawn cards; trimmed `skill.pickup`
  phrasing and JSON whitespace to stay under 8 KiB; #995, WDR 005 Decisions 2 and 5).
- Updated `skill.source-review` and WDR 001 Decision 6 so a complete repository decision
  record counts as its own verifiable source without requiring a local card reference or
  verdict ID, and restated the PDR 005 Decision 3 card-revision verdict rule (editing card
  text or commands creates a new revision requiring its own verdict) in the verdict record
  instruction (`decision_get`, `decision_pending`, verdict messages) and `koinon guide`
  (decisions section) (#994, WDR 001 Decisions 6–7, PDR 005 Decision 3).
- Codex screen parsing (shared by pane wakes, native `/compact`, and the team pane
  watcher) now recognizes Codex CLI 0.174.0+ flush-left horizontal `─` border rules framing
  the composer (requiring a top rule directly above `›` before treating a flush-left bottom
  rule as a footer separator) rather than counting them as non-empty composer text (#976,
  part of #1000, PDR 002 Decision 1).

To upgrade from v0.13.11:

1. Stop the daemon and make a [private schema 43 backup](docs/INSTALL.md#back-up-the-schema-in-use-before-upgrading)
   of the entire state directory while it is stopped.
2. With Homebrew, run `brew update` and `brew upgrade koinon`. If a service manager runs
   your downloaded binary, run [the new binary's install command](docs/INSTALL.md#upgrade-the-go-runtime)
   with the same prefix and state directory. For a manually managed daemon, use the new
   binary with your existing startup command in the next step.
3. Start the new daemon. After a Homebrew upgrade, run `koinon install` for a user service
   or `$(brew --prefix)/bin/koinon install --system` for a macOS system service. Repeat
   the existing installation options, including any custom `--prefix` or `--state-dir`.
   `koinon install` completes missing official feedback survey opt-outs for configured
   Claude Code and Antigravity CLI setups without re-enabling a declined status line (#1011).
4. Run `koinon status` and confirm v0.13.12 and schema 43. Run `koinon install --plan` to
   check for remaining setup steps and `koinon doctor` to verify feedback survey opt-out
   states. Use the same state directory if it is customized.

Upgrade notes:

- v0.13.12 keeps schema 43. To roll back to v0.13.11, follow the
  [restore steps](docs/INSTALL.md#restore-the-pre-upgrade-backup) with the schema 43 backup.
- The restart ends local dashboard logins. Log in again with the Koinon password or run
  `koinon dashboard` for a one-time link. Remote sign-ins keep the rest of their fixed
  48-hour window.

## 2026-12-10 — Daemon CPU, token-load budgets, monitor flexibility, and Grok 2.0.15+ identity

v0.13.11 delivers Chunks 07–08 of the unattended-agents sprint alongside push-monitor
flexibility, coordinator prompt rejection, and Grok 2.0.15+ unified (`agent-host`) MCP
caller identity and pane wake/dialog fixes (#915, #928, #931, #959, #980, #981, #986,
#987, #991, #1002). The store stays on schema 43.

- Added Grok 2.0.15+ unified (`agent-host`) native MCP caller identity support (#1002,
  ADR 001 Decision 1): `koinon mcp` recognizes `xai-grok-agent-host.cjs` under a verified
  Grok terminal ancestor (refusing plain `Cursor` clients per ADR 001 Decision 1 and
  `grok agent leader` per PDR 001 Decision 1), pins the host and `agent-host` start times
  against PID reuse, resolves the session ID from owner-checked
  `GROK_HOME`/`$HOME/.grok/active_sessions.json` (`pid_start` format checked on Linux Grok
  1.0.106, provisional on Grok 2.0.15 / macOS) or, when that file is absent (or no
  absolute `GROK_HOME`/`HOME` is set), the Grok ancestor's `--session-id` argument, and
  recovers stripped `KOINON_STATE_DIR` + `KOINON_DAEMON_ADDRESS` (as a paired ancestor
  env), `KOINON_LAUNCH_ID`, `GROK_HOME`, `TMUX`, and `TMUX_PANE` from the verified
  ancestor chain.
- The default `koinon guide --agent FAMILY` prints a short core. Read a topic with
  `--section NAME` (`tools`, `decisions`, `participants`, `naming`, `agents`, `monitors`,
  `team`, `computers`, `skills`, `family`, `review-checkouts` or `managed-cycle`).
  The family section is the startup steps and recommended permissions. Review checkouts
  are `--section review-checkouts`. The initialize instructions name `--section family`,
  `--section skills` and `--section managed-cycle`. MCP tool descriptions are shorter.
  The card form stays on `decision_create` and `decision_edit`. Install already writes
  each skill once, as `koinon-NAME`, and this change does not alter that writer. The
  repository does not commit `.claude/skills`, `.agents/skills` or `.codex/skills`
  (PDR 008, Decision 6). A session here runs the installed `koinon-NAME` procedure.
  The repository's OpenCode commands load that installed entry. A description
  that contains the load phrase is kept. The catalog item
  `setup.opencode-commands` still loads the bare name. The contributor check
  rejects a committed discovery symlink and allows a project skill directory.
  `setup.discovery-links` still describes those links for a project that uses them as
  its only listing. The pickup skill stays within 8 KiB. It no longer says
  what the 20,000-token count includes, no longer says to use a byte ceiling when tokens
  cannot be measured, and holds transcripts, rather than work files, until after the
  report (WDR 005 Decision 2). The catalog `setup.guidance` block now
  points at `--section family` and no longer lists recommended permissions among what
  `library_list` and `library_read` show (sprint chunk 08, #915). A project that adopted
  the earlier block sees `setup.guidance` as `outdated` or `edited` until it applies the
  new block (PDR 008, the state query reports present, missing, outdated or edited).
  An adopted skill copy from before this change that tells a session to read the whole
  guide now receives the core from that command. `library_state` reports that copy
  outdated until the project applies the new text.
  A setup with no broader `koinon` prefix is offered an Antigravity regex
  for those section names. An existing `command(koinon guide --agent agy)` covers that
  regex, so an upgrade that already has the literal does not add a second rule. OpenCode
  is offered `koinon guide --agent opencode --section *`. Each DeepSeek section command
  is listed for the person to approve (PDR 003 Decision 4). A test keeps the fixed
  session text, including the family section, at 60% of the sprint base and one managed
  cycle at 75% (#915).
- Updated `skill.coordinate` so coordinators actively reject unauthorized or out-of-role peer permission prompts in the pane (with brief feedback when supported) instead of leaving blocking modals hanging unanswered (#980, PDR 002 Decision 5).
- Grok pane wakes now also treat italic 256-color gray (`\x1b[3m\x1b[38;5;244m`) ghost suggestions under `Tab/→:accept suggestion` (without `Enter:send`/`Enter:queue`) as an empty input box during both idle checks and post-Enter submission confirmation (#981, PDR 002 Decision 1).
- Grok dialog detection (`grokDialog`) now matches wrapped select footers on narrow panes (scanning up to four trailing non-empty lines before the `┃` box) and hyphenated `L-H:select` ranges so `permission_prompt` alerts still fire on 80-column terminals (#991, PDR 002 Decision 5).
- Grok pane wakes now treat Grok Build's dimmed (SGR-2) `Build anything` composer placeholder (when neither `Enter:send` nor `Enter:queue` is shown) as an empty input box instead of deferring with `receiver_busy`, and post-Enter submission confirmation captures ANSI attributes (`-e -J`) so a dimmed `Build anything` placeholder or dimmed `#932` ghost suggestion left in the box after Enter confirms as `notified` instead of `pane_submission_unconfirmed` (#986).
- Push monitors now support selectable alert types (`kinds` on `monitor` start / `--kinds` on `koinon monitor team|pr start`), cross-repository named members on the same computer, accepting known participant addresses that no active session holds instead of refusing with `unknown_member`, naming the member's repository as `, repo NAME` in alert text, and delivering `permission_prompt` / `limit_or_model_dialog` alerts during active managed context cycles (#987, PDR 002 Decision 5).
- Reduced idle daemon CPU and database work (#959, #928, #931): the wake loop and managed
  context-cycle controller now wake immediately on write-path signals with a 60 s idle
  fallback tick (and 5-minute cycle trim) instead of polling every second; the team pane
  watcher skips SQLite when no team monitor is subscribed, throttles tmux fallback screen
  capture for hook-reporting families (`claude`) from 5 s to 60 s (keeping hook-first
  delivery immediate and forcing a next-tick capture on hook-only alerts, while fallback-only
  Claude alerts run at the 60 s cadence: 60–120 s for unsent input and up to 60 s for
  fallback limit/unchanged-output checks), and caches pane host proofs for 60 s between ticks;
  `koinon mcp` caches unchanged Claude registry records (keyed by device, inode, size, and
  mtime older than 2 s) and skips redundant ticks for non-polled families; and the dashboard Sessions
  page batches `contextCycleProbe`, OpenCode launch targets, DeepSeek `adapter_pin`, and
  `CycleDialogOf` reads so a 50-row and a 100-row mixed-family page (with 10%
  `waiting_prompt` rows) execute the same fixed number of database reads (16).

To upgrade from v0.13.10:

1. Stop the daemon and make a [private schema 43 backup](docs/INSTALL.md#back-up-the-schema-in-use-before-upgrading)
   of the entire state directory while it is stopped.
2. With Homebrew, run `brew update` and `brew upgrade koinon`. If a service manager runs
   your downloaded binary, run [the new binary's install command](docs/INSTALL.md#upgrade-the-go-runtime)
   with the same prefix and state directory. For a manually managed daemon, use the new
   binary with your existing startup command in the next step.
3. Start the new daemon. After a Homebrew upgrade, run `koinon install` for a user service
   or `$(brew --prefix)/bin/koinon install --system` for a macOS system service. Repeat
   the existing installation options, including any custom `--prefix` or `--state-dir`.
   A manually managed daemon starts with your usual `koinon serve` command using the new
   binary and the same state directory. Both `koinon install` and daemon startup refresh
   the installed `koinon-NAME` skill entries (#915, #980).
4. Run `koinon status` and confirm v0.13.11 and schema 43. Run `koinon install --plan` to
   check for remaining setup steps. Use the same state directory if it is customized.
5. Run `koinon setup agy` or `koinon setup opencode` if you want the updated `--section`
   guide permission rules for Antigravity or OpenCode (#915). For DeepSeek, read
   `koinon guide --agent deepseek --section family` to review and individually approve the
   `--section` commands (PDR 003 Decision 4).

Upgrade notes:

- v0.13.11 keeps schema 43. To roll back to v0.13.10, follow the
  [restore steps](docs/INSTALL.md#restore-the-pre-upgrade-backup) with the schema 43 backup.
- The restart ends local dashboard logins. Log in again with the Koinon password or run
  `koinon dashboard` for a one-time link. Remote sign-ins keep the rest of their fixed
  48-hour window.
- Running `koinon mcp` servers pick up the new binary. Claude Code and OpenCode read the
  updated tool catalog. Restart Codex, Antigravity, and Grok sessions to pick up the shorter
  tool descriptions and Grok 2.0.15+ `agent-host` identity support.
- After a daemon restart, coordinators can check restored subscriptions with the `monitor`
  tool (action `list`) or `koinon monitor list --as FAMILY:ID` and subscribe again if one is
  missing.

## 2026-12-08 — Unattended agents: board hooks, Grok reliability, sub-agent safety, and card checks

v0.13.10 delivers Chunks 01–06 of the unattended-agents sprint: board-first question hooks
across agent families, aligned guide and permission rules (including Grok defaults), team
monitor roster scoping and rate limits, Antigravity and OpenCode sub-agent protection, Grok
wake and dialog reliability, and decision-card Context, `changes`, and `review` checks. The
store moves to schema 43 to store card `changes` and `review` fields.

- A decision or task card needs a Context and `changes` (earlier card references, record
  decisions, or `none`). An empty Context or `changes` is refused. `review` records the
  reviewer's peer name, the card revision and the result; the board shows "not reviewed"
  when it is empty, shows `changes` above the recommendation, and shows the approved
  recommendation of each changed card beside the new one (#955, #956, PDR 007, Decision 5).
  An edit that does not set `context` or `changes` can still change a card from before schema 43.
  A partial review is not reviewed. An edit that changes the card text or its commands
  clears the stored review. `review.by` is the caller's peer name. `review.revision` names
  the current revision. The literal `none` is not an earlier card. `prior` returns at
  most 16 approved recommendations, and references in `changes` may be separated by spaces.
  A verdict snapshot includes `changes` and, when a review is stored, `review`. A get
  over the link leaves `prior` empty. A retry of a request stored before schema 43 still
  returns its first result. Recipient rules stay PDR 007 Decision 4 (#805): a decision or task
  card that leaves recipients out gets a form note, and an explicit empty list is stored empty.
  The `where` form text names the non-force work-branch push and the `@DESTINATION_SHA` lease.
  The commands description says an approved command runs with `koinon verdict exec`.
  The store moves to schema 43.
  Upgrade from schema 42 adds the four columns with empty defaults, so existing cards stay
  readable. A schema 42 binary refuses the upgraded store. The card skill is the preparation
  method, and filing stays at once (PDR 005, Decision 5): the fact check and the review are
  revisions of the filed card. The catalog holds 33 items so the card skill fits
  (PDR 008, Decision 4).
- A get over the link omits `changes`, `review` and those snapshot fields, so a computer
  on the previous release can read the card. A review-only edit that is not complete is
  refused and does not clear a stored review (#955).
- A complete review changes no other field and does not supersede a verdict, reopen the
  card, or change its revision, so an approved command still runs. An edit that changes
  only order or recipients leaves a stored review in place. A review-only edit queues no
  remote changed notice. The author, including a later session of the author's participant,
  does not review their own card. The dashboard verdict form sends the review it showed,
  and the verdict is refused when the card's review differs. The signed verdict digest's
  field list is unchanged (#955).
- The manage skill's review step cites sprint chunk 03: review a lead's card before you
  relay it, or mark the claim as relayed and name who said it (#956).
- Grok pane wakes now verify that the notice left the input box after `Enter` (matching
  single-line or wrapped submitted prompts), make up to 3 total `Enter` attempts (only when
  the box still holds the exact notice and no approval dialog or running turn appeared, never
  sending `Tab`), and on 3-try failure tries to clear the box with `C-u` (when the pane is not
  in a mode and the send succeeds) and reports `failed`
  (`pane_wake_unsent`) with a maintainer notice and an `unsent_input` `pane_alert` for
  subscribed team monitors (#932).
- Grok's content-free wake notice now ends with `"Read your Koinon inbox and do the work
  that its messages ask for."` so Grok auto-review reads the verified inbox message as the
  request for the turn (#953, ADR 001 Decision 3).
- Team pane monitors now detect Grok Build's auto-review permission dialogs
  (`Auto-review blocked this action` and `Auto-review can't approve this action on its own`)
  and raise `permission_prompt` alerts (#954).
- Grok pane wakes now recognize dimmed (SGR-2) Grok Build idle ghost prompt suggestions
  (`Tab/→:accept suggestion` without `Enter:send` or `Enter:queue`) as an empty input box
  while treating undimmed drafts and Koinon wake notices as busy (#932).
- Antigravity sub-agents are detected read-only from `~/.gemini/antigravity-cli/conversation_summaries.db`
  and registered with `subagent: true` so a confirmed sub-agent's MCP call does not take its
  parent's participant address by `same_host` succession or fence the parent; lookup failures
  or absent rows leave the caller unmarked and re-checked on later calls (#934).
- OpenCode child sessions are detected read-only from `opencode.db` (`session.parent_id`) and
  registered with `subagent: true` so a confirmed child session's MCP call does not take its
  parent's participant address by `same_host` succession or fence the parent; lookup failures
  or absent rows leave the caller unmarked and re-checked on later calls (#935).
- OpenCode's Koinon plugin (`plugins/koinon-identity.js`) denies the `question` tool in
  `tool.execute.before` for sessions registered with Koinon (via `/v1/sessions/registered`),
  directing them to `decision_create`, while letting unregistered sessions and unreachable
  daemons proceed (#957, PDR 005, Decision 5).
- `koinon install` and `koinon setup grok` include read-only `WebSearch` and `WebFetch` in
  Grok's default `[permission] allow` rules so web research does not pause on every fetch
  (#933).

- `koinon install` and `koinon setup grok` now offer to merge default Koinon (`koinon guide`,
  `koinon whoami`, `koinon --help`, `koinon review-worktree`), general read-only development
  (`jq`, `true`, `head`, `echo`, read-only `git`/`git -C` and `gh pr`/`gh issue` commands),
  and listed project-check `allow` rules into `~/.grok/config.toml` (`[permission]`),
  preserving existing user rules and inline comments and writing no `deny` rules or
  language/tool prohibitions (#930).
- The recommended rules match what the guide and skills tell agents to run (#961). Claude:
  `koinon monitor`, `git status --ignored --short`, and `git diff --check` are allowed, and the
  DeepSeek-only `cycle-status`, `cycle-ready` and `cycle-pickup` rules are removed; `koinon
  sessions` stays out per PDR 003. Grok: read-only `git -C` forms (`show`, `rev-parse`,
  `ls-tree`, `merge-base`, `check-ignore`, `ls-files`), and `sha256sum` are added; no `cp`,
  `sed`, or `git worktree prune` rule is added (PDR 003). Codex: `koinon guide --agent codex`
  and `git status --ignored --short` are offered in `rules/koinon.rules`. Antigravity (agy):
  `git status --ignored --short` is added. OpenCode: `git status --ignored --short`,
  `git diff --check`, and listed project checks from `.koinon/skills/check.md` are offered
  across `setup` and `install`, and final-match shadowed wildcard bash rules are reported
  instead of counted as present. `koinon install --plan` reports configured families with
  missing recommended permission rules (`permissions_missing`) and unreadable permission files
  (`permission_notes`) as advisory notes (#937).
- Grok and OpenCode defaults now allow `koinon verdict exec`, as Claude, Codex and agy already
  did, so an approved command runs without a prompt (#966). A hardened setup test verifies guide
  and skill commands against installed rules without accepting `"asks first"` prose as a
  substitute for a rule (#961).
- `skill.pair`, `skill.peer-review`, and `skill.source-review` now gate `Written by:` and
  `koinon-review` PR attribution blocks behind an optional `Attribution blocks` repository fact
  (default `none`, enabled in `rwcii/koinon`) so repositories that do not opt in do not receive
  those blocks from `pair`, `peer-review`, or `source-review` (#961, WDR 003 Decision 3).
- Guide, MCP, and skill updates (#961): Overwatch managed-cycle requests cite
  `koinon guide --agent FAMILY --section managed-cycle`; `feedback` verdict notices include
  `decision_ack`; `peer-tmux` adds Grok, agy, OpenCode, and updated DeepSeek family table rows,
  sends ambiguous pane matches and dashboard holder choices to decision board cards, and uses
  push `monitor` team alerts instead of interval waits; `handoff` opens a board card when the
  handoff check is `not ready`; `pickup` documents `--as FAMILY:ID` on the CLI form;
  `koinon guide` notes `key`/`deadline` for `decision_close` and `decision_withdraw` and updates
  hook-trust wording; `work_list` documents the `created_by_me` filter; and `context_cycle_orient`
  documents returning both the active cycle and newest handoff snapshot and the default
  `family`/`family-role` handoff directory.

- Agents now see the board rule where the question comes up (#957, PDR 005, Decision 5). The
  working skills (`pair`, `sprint`, `check`, `preflight`, `release`, `sprint-closeout`,
  `peer-review`, `record`, `pickup`, `coordinate`) send a question for the maintainer to the
  decision board. The first-connect text, the `context_cycle_orient` result and the pickup
  answer (`rules`) add the no-idle rule. Each verdict notice names its next step and tool; an
  approved verdict names the item's author as the one who does the work. A `PreToolUse` hook
  denies the chat question tool for a session registered with Koinon and names the board:
  - `koinon hook claude-ask` for Claude Code's `AskUserQuestion`;
  - `koinon hook codex-ask` for Codex's `request_user_input` and `request_user_input_async`;
  - `koinon hook grok-ask` for Grok's `ask_user_question`, in `hooks/koinon.json` beside
    Grok's `config.toml`;
  - `koinon hook agy-ask` for Antigravity's `ask_question`.

  Other sessions are not changed. The new read-only route `POST /v1/sessions/registered`
  serves the hooks. The catalog guidance block for a project's `AGENTS.md` adds the board rule. Upgrade: `koinon install` does not add the hooks to a family that is already
  set up for Koinon (#963). Run `koinon setup FAMILY` once for each of `claude`, `codex`,
  `grok`, `agy`, and `opencode` that you already set up (OpenCode also updates its
  `plugins/koinon-identity.js` plugin for the `question` hook); leave out a family that you do
  not use with Koinon, because setup also adds the Koinon server to it. Codex then asks you
  to trust its new hook.
- A team monitor stores the members it watches: peer names or participant addresses given
  to `koinon monitor team start`, or the sessions that share the subscriber's launch ID
  when none are named. A session in that list that holds a participant address is
  stored as that address. An address recorded for a repository the session has left
  is not that address. A pane alert names that same address. A `member_idle` or
  `context_limit` alert names it only while the session holds it. A session with no address is stored as its peer name and
  the session that held it at start. A session in the maintainer family is not a
  member. The MCP `monitor` tool omits `members` when the list is empty. A later
  session that receives that peer name is not watched until start is run again. A stored
  participant address follows the session that holds the address. A saved row with no
  members field is an older row: restore fills that subscriber's launch cohort. When that
  session cannot be read, restore drops that entry and keeps the other subscriptions.
  A cancelled call or a busy database leaves the row for the next restore. An active
  sub-agent session can be a member. A start with no members and no launch ID, and a
  saved row whose member list is empty, watches nobody for
  `member_idle`, `context_limit`, permission prompts, usage-limit dialogs, unsent input,
  or unchanged busy output until start is run again. A session with no launch ID that
  names members does watch those members. Those alerts go only to subscribers that stored the
  member, and `member_idle` is sent at most once per member for each subscriber in five minutes, including
  after a daemon restart and after another subscription is pruned.
  The inbox row and that five-minute bound commit in one transaction. A failed bound
  write stores neither, so the next busy-to-idle transition sends the alert.
  Restore drops a stored bound later than the current time. A delivery does not
  delete a newer bound. The MCP `monitor` tool takes `members` on team start and
  the action `reset`, and each monitor result includes `team_members`. A release
  that does not store these fields rewrites the row without them. The next restore
  then fills the launch cohort.
  A permission prompt goes only to a subscriber that stored the member. `koinon monitor reset` replaces an
  unreadable `monitor.subscriptions.v1` row with an empty row and records
  `monitor_subscriptions_reset`. A missing or readable row is refused with
  `monitor_row_not_unreadable` and left unchanged. Start and stop still refuse to replace
  an unreadable row. A usage error from `koinon monitor` is returned before the state
  directory is read, so a relative `XDG_STATE_HOME` does not replace that error (#952, #946).

To upgrade from v0.13.9:

1. Stop the daemon and make a [private schema 42 backup](docs/INSTALL.md#back-up-the-schema-in-use-before-upgrading)
   of the entire state directory while it is stopped.
2. With Homebrew, run `brew update` and `brew upgrade koinon`. If a service manager runs
   your downloaded binary, run [the new binary's install command](docs/INSTALL.md#upgrade-the-go-runtime)
   with the same prefix and state directory. For a manually managed daemon, use the new
   binary with your existing startup command in the next step.
3. Start the new daemon. After a Homebrew upgrade, run `koinon install` for a user service
   or `$(brew --prefix)/bin/koinon install --system` for a macOS system service. Repeat
   the existing installation options, including any custom `--prefix` or `--state-dir`.
   A manually managed daemon starts with your usual `koinon serve` command using the new
   binary and the same state directory.
4. Run `koinon status` and confirm v0.13.10 and schema 43. Run `koinon install --plan` to
   check for remaining setup steps. Use the same state directory if it is customized.
5. Run `koinon setup FAMILY` once for each of `claude`, `codex`, `grok`, `agy`, and `opencode`
   that you already set up to install the question-tool hooks and updated OpenCode plugin
   (#957, #963); leave out any family you do not use with Koinon.

Upgrade notes:

- v0.13.9 cannot open the migrated schema 43 store. To roll back, follow the
  [restore steps](docs/INSTALL.md#restore-the-pre-upgrade-backup) with the schema 42 backup.
- The restart ends local dashboard logins. Log in again with the Koinon password or run
  `koinon dashboard` for a one-time link. Remote sign-ins keep the rest of their fixed
  48-hour window.
- Running `koinon mcp` servers pick up the new binary. Claude Code and OpenCode read the
  updated tool catalog. Restart Codex, Antigravity, and Grok sessions to pick up the updated
  tools and descriptions.
- After a daemon restart, coordinators can check restored subscriptions with the `monitor`
  tool (action `list`) or `koinon monitor list --as FAMILY:ID` and subscribe again if one is
  missing.

## 2026-12-05 — Push monitors, update notices, and preflight review reuse

v0.13.9 adds push notifications for team events and pull request checks, the dashboard's
local update notice, and reuse of completed preflight reviews. It also adds exact Codex
project check rules and per-model context handoff thresholds. The store moves to schema 42
to bind monitor subscriptions to a session lifetime.

- The dashboard local-binary notice keeps the digest check at the daemon's own install
  path, while binaries on other known paths are shown only when their version is strictly
  higher than the running daemon's version (hiding older, equal, or unversioned sibling
  binaries) (#936).

- Push-monitor team and pull-request subscriptions are stored in the daemon (`settings`
  `monitor.subscriptions.v1`) and restored on startup for sessions that are still active.
  Upgrade from v0.13.8 migrates the store to schema 42 (`sessions.lifetime_token`).
  Binaries through v0.13.8 refuse an upgraded store; rolling back to v0.13.8 requires a
  [pre-upgrade schema 41 backup](docs/INSTALL.md#back-up-the-schema-in-use-before-upgrading)
  of the state root. Restore it with the
  [rollback steps](docs/INSTALL.md#restore-the-pre-upgrade-backup). A failed
  push-monitor subscription restore does not refuse daemon startup (#941).
  When the saved row can be read, startup keeps the subscriptions that still
  belong to active sessions and leaves the row unchanged if the prune write
  fails. A later subscription write persists that reconciled set. When the row
  cannot be read, memory stays empty and a later write leaves the row unchanged.
  Registration and session deletion still succeed in that case, and they leave the
  row unchanged. After a restart, the coordinator lists subscriptions with
  `koinon monitor list --as FAMILY:ID` or the monitor tool action `list`, and reports
  the error that start returns when resubscription fails.
  Subscription writes and a missing lifetime token go through the storage
  boundary, so a blocked store refuses them and leaves the saved row unchanged.
  A list that already has a token does not write. A failed prune after a
  terminal pull-request notice does not send that notice again.
  Subscriptions end when the session
  expires or retires, and they are removed when the session is deleted, so a later
  registration does not revive them. A pull-request fetch failure sends one `pr_error`
  notice for each failure streak, and a later successful fetch arms the next notice (#941).

- `review-worktree remove` ignores an lsof can't-stat warning only when that warning names a
  path disjoint from the checkout. A following line is ignored with that warning only when
  its trimmed text is exactly `Output information may be incomplete.` or
  `assuming "dev=HEX" from mount table`. A blank line or any other line still refuses.
  It still refuses when the warning names the checkout, an enclosing path, a path
  inside it, or any other lsof error remains (#938). ASCII comparison
  is case-folded. A non-ASCII or ambiguous pathname, a control or non-printable byte, or
  leading or trailing whitespace stays an error. On Linux
  it also treats a running program whose executable or mapped file is inside the checkout as in
  use, even when that program's working directory and open files are elsewhere (#939). A mapped
  pathname keeps a trailing space or CR, so a sibling that differs only by that byte is not the checkout.

- Pickup orientation reads handoff files without blocking on a replaced FIFO, and lists
  the handoff directory inside the checkout root (#923). `koinon doctor` reports `ok`
  false and exits non-zero when the daemon is down, Claude settings are unreadable, or
  a context window has shrunk, and it stores the Claude version with the private state
  file helper (#911). Setting Claude's auto-compact window uses the guarded settings
  write. A model switch drops the previous model's shrink warning (#911).

- Preflight keeps completed lens results for unchanged review content and records a receipt
  for each PR head, resuming interrupted runs with only the missing lenses, when the
  `Review reuse` fact in `.koinon/skills/preflight.md` is `on` (default `off` for adopting
  projects; `on` in Koinon, #917). The runner adds `PREFLIGHT_MODEL` (default `opus`) and
  requires `flock` or Perl to lock the evidence store only when `Review reuse` is `on`. Review identity covers only repository, code, base, diff, check rules, runner version,
  and model; the publisher selects the earliest verified complete receipt per identity (approve
  or reject) so a later run on the same identity cannot replace it in either direction, keeps
  incomplete or damaged receipts ineligible when a complete receipt exists, and publishes a
  `failure` status (omitting unverified report/usage evidence for failed lenses) when no
  complete receipt verifies. To redact private text without breaking receipt verification,
  authors leave `LENS.md` intact and write a sibling `LENS.public.md` copy, which the publisher
  labels as an author-redacted copy with the redacted blob digest and the verified receipt's
  `review_content` key (omitting the unredacted report's blob digest). The publisher posts that
  copy whenever the file exists, including when the run has no review receipt (#942).

- The dashboard Sessions page reads managed cycle state and history in batches (#928).

- The coordinator skill maps the full path to a deadline, prepares merge requests, runs
  independent steps together, groups known CI risks, and checks the blocking fact at each
  wait (#900). After answering a permission prompt, the coordinator sends the member a short
  Koinon message with what they read, the option, and the result (#940).

- Shorter MCP first-connect instructions link to the installed guide for skill catalog
  and adoption details (#915).

- Permission-wait notices identify the member and pane without copying prompt text to the
  coordinator inbox. Setup and removal of the Claude Notification hook and the Codex
  SessionStart hook (`~/.codex/hooks.json`) use guarded settings writes to preserve conflicting
  changes and leave symlinks and non-owned files intact (`settings_symlink` / `settings_unsafe`;
  replace a symlinked `hooks.json` with a regular file or edit its target directly). Claude
  permission notices still reach the coordinator after `/clear` when the daemon verifies the
  hook's existing host session (#904).

- Push wakes for every agent monitor and coordinator role bounds (#892). Added a unified
  session-scoped `monitor` MCP tool and `koinon monitor` CLI (`team start|stop`,
  `pr start|stop OWNER/REPO NUMBER`, `list`) backed by `POST /v1/monitor` and
  `POST /v1/monitor/event`. Hooks report permission waits first (`koinon hook claude-notification`
  for Claude Code), while the daemon's out-of-model pane watcher covers fallback families
  (`agy`, `codex`, `grok`, `opencode`, `deepseek`) plus usage-limit/model dialogs, debounced
  unsent input, and unchanged busy output (`unchanged_output`), all deduplicated in memory and delivered as `pane_alert`
  notices through the existing content-free wake pipeline with zero timed model wakes. Member
  idle transitions, context-limit crossings, and host-side GitHub PR/CI check state changes
  (with fixed aggregate check statuses and a daemon-wide cap of 10 distinct active
  `(repository, PR)` targets shared across subscribers)
  use the same push model. Updated `coordinate/SKILL.md` with a `Role` section, push-monitor
  instructions, and the `#853` allow-rule reference. The retired `coordinate` fact headings (`Watch interval`, `Watch lines`, and
  `Check interval`) remain accepted in existing `.koinon/skills/coordinate.md` files and are
  ignored with no effect.

- On the dashboard Sessions page, an active successor waiting to finish managed pickup now
  shows `carry pending (waiting for pickup completion)` instead of `not enabled` and omits
  the `Enable` button; attempting to enable that successor through the dashboard, bulk
  action, CLI, or MCP refuses with `cycle_carry_pending` until pickup completes or ends
  (#926).

- Add read-only `context_cycle_orient` MCP tool (`POST /v1/cycles/orient`,
  `koinon cycle-orient --as FAMILY:ID`) returning the session's canonical handoff directory
  (`family` or `family-role`, never peer name), `managed_cycle_guide`, bounded `progress.md`
  and handoff snapshot, `today_handoff_count`, and active cycle summary in one call, and
  update `agents/skills/pickup/SKILL.md` to call it first so Grok managed pickup needs no
  compound shell commands (#923).

- Add `koinon doctor [--json] [--state-dir DIR] [--address HOST:PORT] [--claude-config DIR]` and detect Claude
  effective context-window shrink when `occupied_tokens / used_percent` falls below 80% of the
  reported `context_window_size` (with a 5% usage floor), surfacing it in `GET /v1/status`,
  `koinon context show`, `koinon install --plan`, `koinon doctor` (with post-update Claude CLI
  version comparison), and the dashboard (`Health` and `Sessions`), and offer to add
  `"autoCompactWindow": 1000000` to `~/.claude/settings.json` during interactive
  `koinon install` with explicit cost/latency consequences (#911).
- Per-model context handoff thresholds with strict `session > model > family` precedence via
  `koinon context model MODEL THRESHOLD|family`, MCP `context_model_threshold`,
  `POST /v1/context/model-threshold`, and the dashboard `Settings` page; `koinon context show`
  and `context_show` report configured model thresholds and per-session `threshold_source`
  (`session`, `model`, or `family`). A native compaction pauses if the daemon cannot resolve
  the model that supplied the threshold. A confirmed change to the mode, threshold, or
  session epoch still cancels that compaction (#912).

- `peers` (`POST /v1/peers`) applies `same_repository` and `active` in SQL before the 1,000-session
  discovery cap, so active teammates are not dropped when more than 1,000 older or other-repository
  sessions are retained (#913).

- A Grok pane wake that fails before sending Enter (typing or pane-mode check) now records
  `pane_enter_not_sent` and retries with backoff without consuming a notice, matching Codex (#842).

- `scripts/preflight-run.sh` distinguishes a confirmed GNU `timeout` deadline (exit 124, or
  exit 137 after `-k` once elapsed time reaches the limit) from an early worker `SIGKILL`
  of unknown cause (#899).

- `context show` and the sessions dashboard read the clock after reading each session's context
  evidence so a status-line refresh during the listing does not report `observation_future` (#910).

- `koinon install` and `koinon setup` offer `Bash(gh run rerun:*)` and `Bash(gh run view:*)`
  for Claude and the matching `prefix_rule` entries for Codex (#876).
- macOS `lsof` reports an error when it writes to stderr and names no process, including
  when it exits 0. A quiet exit 1 with empty stderr still means the directory is not in use (#836).
- A bulk refusal notice is shown only when a length-prefixed signature under a refusal-only
  key matches the list. An unknown or invalid selection is named `session` (#907).
- `koinon review-worktree delete-branch NAME` can delete a local branch merged into the
  source workspace's `HEAD`. Automatic branch cleanup after squash merges is deferred (#836, #927).
- Dashboard Enable accepts a session whose revision moved while its address, host and pane
  still match the page's fence (for example, after a plain renewal). A bulk refusal notice
  shows up to 20 refused sessions and their reasons, with a count of additional refusals
  (#907).
- Antigravity pane wake now checks the pane screen when `agy_statusline` reports `busy`,
  so an idle `agy` session still receives its wake if the status line stays stuck on `busy`
  (#919).
- `library_state` gives `repository_facts.reason` a fixed code when a project facts file is
  `invalid` or `incomplete`, including `invalid_source_path`, `undeclared_heading` and
  `missing_fact`. The facts file format, with one example, is in the usage guide (#818).
- The Grok integration notes record the Linux leader command line (#848).
- The portable `ship`, `sprint` and `release` skills and WDR 004 Decision 2 add a bundle path
  for merging multiple reviewed branches into the single open pull request while keeping
  exact-head review, preflight, merge-approval and release-notes gates intact (#894).
- Koinon's pairing procedure records that `codex-koinon` can set the `peer-review` and
  `refusal-review` statuses on the exact pull request head it reviews and approves (#823).
- Review, recheck, observer and repair checkouts are removed when the report is recorded.
  Every family uses `koinon review-worktree` under `~/.cache/koinon/review-worktrees`,
  including `koinon review-worktree clean ID PATH` for known harness scratch inside the
  managed checkout (refusing traversal, symlinks and tracked files).
  The managed remove checks for live processes using the checkout and runs `git worktree remove`
  on that exact checkout with no `--force`.
  A checkout with changes, untracked files, ignored content that must be kept, a submodule,
  or a process still using it stays, and the report names it. After a merge, ship and sprint
  closeout prune the item's checkouts and report how many linked worktrees remain.
  Coordinate counts them for each repository that has a team. Install and setup offer the
  cleanup commands for each family without general shell deletion rules (#836).
- `context show` and `context_show` report `observation_stale` on aged stored context readings,
  `koinon context show --pickup-peer` marks estimates derived from aged readings as stale, and
  the dashboard truncates `used_percent` to tenths so values below a threshold do not round up
  to it (#920). Correction to the v0.13.8 upgrade note: after stopping the daemon for a schema
  40 backup and running `brew upgrade koinon`, start the daemon again with `koinon install`
  before checking `koinon install --plan` (#920).
- Correction to the v0.13.8 release notes: the Grok Build Linux executable-name check also
  applies to Antigravity reset witnesses, so an unregistered nested agent CLI cannot report
  for a farther host and gets `witness_host_unverified` (#848).
- `koinon status` now includes `cli_version` and, when it differs from the running daemon's
  `version`, reports `version_mismatch: true` and `next_step` from `koinon install --plan`.
  The dashboard shows a local-only header notice and Health detail when the binary at the
  daemon's own path has a different digest from the running binary or a binary on another
  known path has a strictly higher release version. `koinon version --check` checks GitHub
  for a newer published release on request (#782, #936).

- `koinon check-run` executes one exact project check from `.koinon/skills/check.md` without a
  shell and refuses any extra flags or trailing operands (#903). Codex setup and install offer
  `koinon check-run` rules for listed `go test` and `go vet` checks while keeping the direct
  `gofmt -l .` rule.

- Scope the Decisions board to a selected repository, including open cards, counts and
  archive pages. List in-progress cards for cleanup with the read-only `koinon decision
  inventory` command (#914).

- `koinon verdict exec` records the verified calling session or `by cli` in the local audit
  log. Command run records stay on the local board and are omitted from paired-computer
  reads (#860).

- `koinon verdict exec` reads GitHub merge results with CLI color disabled. Daemon startup
  removes temporary bare push repositories left by an interrupted daemon. The publication
  record states that a merge approval names the target base branch and the executor checks
  it live along with the reviewed head (#882).

To upgrade from v0.13.8:

1. Stop the daemon and make a [private schema 41 backup](docs/INSTALL.md#back-up-the-schema-in-use-before-upgrading)
   of the entire state directory while it is stopped.
2. With Homebrew, run `brew update` and `brew upgrade koinon`. If a service manager runs
   your downloaded binary, run [the new binary's install command](docs/INSTALL.md#upgrade-the-go-runtime)
   with the same prefix and state directory. For a manually managed daemon, use the new
   binary with your existing startup command in the next step.
3. Start the new daemon. After a Homebrew upgrade, run `koinon install` for a user service
   or `$(brew --prefix)/bin/koinon install --system` for a macOS system service. Repeat
   the existing installation options, including any custom `--prefix` or `--state-dir`.
   A manually managed daemon starts with your usual `koinon serve` command using the new
   binary and the same state directory.
4. Run `koinon status` and confirm v0.13.9 and schema 42. Run `koinon install --plan` to
   check for remaining setup steps. Use the same state directory if it is customized.

Upgrade notes:

- v0.13.8 cannot open the migrated schema 42 store. To roll back, follow the
  [restore steps](docs/INSTALL.md#restore-the-pre-upgrade-backup) with the schema 41 backup.
- The restart ends local dashboard logins. Log in again with the Koinon password or run
  `koinon dashboard` for a one-time link. Remote sign-ins keep the rest of their fixed
  48-hour window.
- Running `koinon mcp` servers pick up the new binary. Claude Code and OpenCode read the
  updated tool catalog. Restart Codex, Antigravity, and Grok sessions to pick up the new
  monitor and context tools.
- After a daemon restart, coordinators can check restored subscriptions with the `monitor`
  tool (action `list`) or `koinon monitor list --as FAMILY:ID` and subscribe again if one is
  missing (#941).

## 2026-12-04 — Verdict-bound actions, permission rules, sender sessions, and bounded pickup

v0.13.8 adds verdict-bound Git actions, project-check permission offers, and
sender-session attribution. It also bounds handoff pickup and uses Claude's reported
context percentage. Post-reset Claude pickup usage remains unmeasured.

- Manual and managed pickup use a 20,000-token orientation budget and a 6 KiB handoff,
  and read bounded summaries and named work. Managed pickup ends its turn after reporting.
  Manual pickup can continue in the same turn. `koinon guide --agent
  FAMILY --section managed-cycle` prints the cycle guide. `decision_list` can filter local summaries
  by repository, and `koinon context show` can check a measured fresh-session base against
  the pickup budget and threshold (#909). Session rows in `context show --json` and MCP `context_show`
  include the observed context counts and percentage when available. A managed pickup with
  work ready queues a content-free wake to start its next turn. Agy and OpenCode
  permission recommendations include the guide section command. New cycles reserve
  4,760 pages, including 840 for the terminal outcome. Existing cycles keep their
  original reserve. With no handoff of its own, pickup skips listing other agents'
  handoff files. The handoff template puts detail in named sources instead of a separate context section.

- Bounded agent reads for handoff pickup (#909). The `inbox` tool, `koinon inbox`, and `POST /v1/inbox/read`
  read each inbox after its acknowledged sequence when `after` or `participant_after` is
  omitted (WDR 005, Decision 2). Use explicit zero to read retained history. `peers` takes
  `same_repository` and `active` to list only the caller's own team. `decision_pending` takes
  `summary` to list the verdicts without their card text. The CLI equivalents are
  `koinon peers --same-repository --active` and `koinon decision pending --summary`.

- `claude-status` now reports `context_window.used_percentage` as `used_percent` alongside
  the raw token counts, and context threshold checks prefer `used_percent` when present so
  Claude Code 2.1.336 sessions reporting a 1,000,000 `context_window_size` still trigger
  managed handoff cycles at the real usage percentage. The dashboard context label and
  Decisions board meter also use the reported percentage when it is available (#908).

- Record the two Codex command-review refusals on approved board actions and the scope of
  the verdict-bound executor (#893).
- Antigravity context cycles accept strictly increasing `step_index` values with gaps before
  the `context_cycle_ready` step while still treating a gap after the ready report as
  `history_unread`. For Antigravity only, a `ready_timeout.history_unread` end before any
  pane input keeps the session's Enable without re-arming the same context epoch's threshold
  crossing (separate from `waiting_ready_timeout`'s once-per-epoch retry) and records
  `ready_timeout.history_unread` (#897).
- `koinon install` and `koinon setup` offer exact check-fact Go and `gofmt` rules for Claude
  (`Bash(...)` in `~/.claude/settings.json`) when `.koinon/skills/check.md` lists `go test ./...`,
  `go test -race -timeout DURATION ./...`, `go vet ./...`, or `gofmt -l .`, offer
  `prefix_rule(pattern=["gofmt", "-l", "."], decision="allow")` for Codex in
  `$CODEX_HOME/rules/koinon.rules` (deferring Codex `go test` and `go vet` prefix rules because
  Codex `prefix_rule` allows trailing Go flags), and document Antigravity CLI's compound-command
  and multi-line script evaluation limits in `docs/PERMISSIONS.md` and `koinon guide --agent agy`
  (#896).
- `koinon setup grok` and `koinon install` name exact check-fact rules on the Grok launch
  command when `.koinon/skills/check.md` lists them (#902). The rules are whole-command
  `Bash` globs for `go test ./...`, `go test -race -timeout DURATION ./...`, `go vet ./...`
  and `gofmt -l .`. A `Bash` rule with no glob metacharacter matches a command that starts
  with the rule text on Grok Build 1.0.100, so the offered rule writes the command's last
  dot as `[.]`. Setup still writes no permission file.
- `koinon verdict exec` runs a GitHub merge or Git push bound to an approved local decision
  card and records the attempt on the local board (#852). Merge-only cards name the base
  branch and full head. An item card can authorize both repeated non-force work-branch
  pushes and a merge bound to the exact head with passing review statuses. The item
  can name its work branch and base before the pull request exists.
  The executor and `board-verdict.sh` require the base for both forms.
  Verdict pushes require Git 2.32 or later for isolated Git configuration.
  The local `decision_get` reply and dashboard card lookup show up to 16 recent
  command runs. Linked replies omit them.
  Install and setup can offer the native command rule for Codex, Claude Code and Antigravity.
  The permissions report names Codex's separate command rules file in
  `additional_settings_file` when both files are involved and lists both in `changed` when
  both writes succeed. Codex can accept the command rule while keeping an explicit MCP
  approval mode. A command rule file error leaves the MCP rule offer available and names the
  affected file in the report.
- The installed agent guide shows how to fill in merge and push cards and open a decision
  card for an unresolved `verdict exec` refusal, with the paired agent as a fallback (#852).
- The installed guidance block states the scope and limits of the maintainer's item
  approval. Decision create and edit show the new Where forms in CLI usage and the MCP
  field description (#852).
- The `ship` skill describes item and merge-only cards. `scripts/board-verdict.sh`
  accepts item approvals after `preflight`, `peer-review` and `refusal-review` pass
  on the live head. The maintainer merges Koinon's promotion pull requests to `main` (#852).
- `koinon install` and `koinon setup agy` offer one grammar-bounded rule for focused `go test`
  and `go vet` checks with optional `nice -n 19`, optional `-C` inside the project's main
  checkout, separate test/vet flag branches, and paired single-quoted `-run` patterns when run
  from the main checkout with an in-place `.git` directory and check facts listing both
  `go test` and `go vet`. The `peer-review` and `pair` skills direct Antigravity to use
  `go test -C` and `go vet -C` in place of `cd` inside that approved root (#877).
- `koinon review-worktree` manages detached review checkouts in a fixed private directory
  (#853). Both review skills point to the installed family guide for checkout and cleanup.
  The Antigravity guide supplies opt-in session settings with scoped managed commands and
  denials for raw Git review commands.
- The `handoff` and `pickup` skills resolve `core.worktree` from `--git-common-dir` so a
  submodule and its linked worktrees store `_handoff/` in the submodule checkout instead of
  the parent repository's `.git/modules` (#831).
- On Linux, `platform.ProcessCommand` strips the ` (deleted)` suffix once at `/proc/<pid>/exe`
  so Claude, Codex, Antigravity, OpenCode and Grok sessions keep their identity and pane
  proofs after an in-place CLI update, and Claude observation ancestry checks keep
  recognizing replaced `deepseek` and `dsh` processes (#845).
- Codex and Grok pane wakes check `#{pane_in_mode}` on the target pane's tmux socket before
  capturing or typing; when the pane is in copy mode, they send no keys, record `pane_in_mode`,
  and retry under the existing backoff (#871).
- Dashboard launches on macOS reuse the daemon's developer tools Git when the launcher's
  PATH selects the macOS shim, including in the new tmux pane (#840).
- Antigravity install review uses the project check facts before showing permission state.
  Facts accept Markdown bullets and inline code entries. The offer names the scope of both
  rule groups, and a missing macOS developer Git stays quiet (#856).
- Direct and participant inbox messages, room posts and local decision deliveries now
  show `sender_session`, saved at send time. `sender_name` stays the reply address (#883).
- Upgrade from v0.13.7 migrates the store to schema 41. Binaries through v0.13.7 refuse
  an upgraded store. Retained messages and room posts start with an empty `sender_session` (#883).
- `TestBoardRemoteFailures` now orders the local request cancellation from the receiver's
  `before-board` hook instead of a 50 ms wall-clock timer, preventing false timeouts before the
  send under load (#879).
- Preflight checks links before starting workers, gives each lens a configurable deadline,
  shares its credential patterns with the decision daemon and retains complete lines at
  the public report limit (#802).
- Adopting projects can use `setup.preflight-report-check` to run Koinon's preflight check
  for secrets, private paths and email addresses before publishing a report (#815).
- Document the v0.13.6 upgrade case where an older Antigravity setup reports `missing`
  until the check rules are accepted or an existing rule covers them (#866).
- On Linux, an idle Antigravity session with a verified tmux pane can wake for an inbox notice.
  The Stop hook continues to offer notices at the turn boundary and `POST /v1/wake/agy-stop`
  can offer a notice while a pane retry that sent no Enter is still waiting. The managed
  context cycle's pickup receipt also accepts a wrapped command or a scrolled-out banner (#844, #888).
- Opening a database already at the current schema skips a redundant catalog scan and version write (#878).
- The Claude guide names the registered ID that shell commands use after a managed
  `/clear` (#859).
- The installed agent guide records project rules in decision records and explains that
  one-time approvals are recorded by the work they approve. The `coordinate`, `handoff` and
  `pickup` skills now judge member claims against primary sources before relay, keep one lead
  and design for shared work, preserve judgements in force and role direction across context
  cycles without a runtime gate, and check a primary source for the top doubt on pickup (#828).
- Koinon's `.koinon/skills/check.md` now declares a `Built artifact checks` entry for the
  host-native `./cmd/koinon` binary (`"$KOINON_BUILT_BINARY" version`), and the `check` skill
  requires removing private paths, credentials and private identifiers from artifact output
  before sharing it in review text (#864).
- Decision cards now show one-click Copy buttons on fenced code blocks in card Markdown, on
  verdict history snapshot commands, and next to `http://` and `https://` URLs (bare or in
  bracketed Markdown links) in card prose, providing "a copyable version with a single click"
  while keeping links non-clickable and raw HTML inert. Selecting text on the decision board
  updates the refresh-paused status immediately on `selectionchange` and refreshes once the
  selection clears or leaves the board (#820).
- Pair quality reports continue when a linked issue is unreadable, bind issue checkpoints
  to one reviewed pull request, and count `koinon-review` trailers only when GitHub provides
  a login and `OWNER`, `MEMBER` or `COLLABORATOR` association (excluding unassociated or
  missing-author trailers from totals and timeline and reporting the gap without printing
  comment bodies). Preflight records all model IDs observed for each lens and states that
  the declared Review publish command must post the lens trailers for that head (#874).
- The `sprint`, `handoff`, `pickup` and `coordinate` skills now require publishing the tracked
  sprint plan to the governing integration branch or `develop` at sprint start, carrying and
  checking the plan path, governing branch, full chunk list with state, and user-visible
  acceptance check across handoffs, listing every chunk and its state in the
  integration-to-develop pull request, and verifying every planned chunk merged plus the
  user-facing code path and acceptance result before reporting completion or starting release
  (#873).
- The `manage` skill reviews lead coordinators' evidence and cross-team decisions. Team
  launch, stop and recovery procedures can use teams in the private manifest (#829).
- The MCP first-connect instructions explain when to use the decision board and keep
  working. The agent guide adds the workflow rules and an index of shipped skills (#870).
- Preflight prints each lens failure line to stderr when that lens ends, so earlier failures
  stay visible if a later lens hangs or the run is interrupted, while keeping the closing
  summary when every lens hits the same API error (#884).
- Preflight fails a lens when the worker reports a JSON error, even if it exits zero. The run
  reports the API status and a bounded reason. When every lens hits the same API error, the
  run explains once why the head was not reviewed. Worker response details stay local (#835).
- `koinon review-worktree` reports local command errors separately from daemon connection errors (#890).
- Added the `comment-audit` skill for scoped code-comment audits against the readability rule,
  renamed `refusal-review` to `source-review` and `refusal-audit` to `source-audit` with
  code-comment checks folded in, and updated the catalog and OpenCode wrappers. `koinon install`
  and daemon startup delete exact unmodified retired `koinon-refusal-review` and
  `koinon-refusal-audit` skill entries and OpenCode commands while keeping edited or linked
  entries as `kept`. Adopters with custom `.koinon/skills/refusal-review.md` or
  `.koinon/skills/refusal-audit.md` fact files should rename them to `source-review.md` and
  `source-audit.md` on upgrade (#887).
- Koinon recognizes a self-updated Grok Build executable named `grok-VERSION-OS-ARCH` (#901).
  VERSION is `X.Y.Z` or `X.Y.Z-suffix`, and OS-ARCH is `linux` or `macos` with `x86_64` or
  `aarch64`. The unversioned Linux names stay recognized. A literal ` (deleted)` suffix is
  still not a Grok name. `agent leader` on a versioned name is still `grok_leader_mode`.

Before upgrading from v0.13.7, make a [stopped-state schema 40 backup](docs/INSTALL.md#back-up-the-schema-in-use-before-upgrading).
v0.13.7 cannot open the migrated schema 41 store. Follow the
[restore steps](docs/INSTALL.md#restore-the-pre-upgrade-backup) if you roll back.
Then run `brew update` and `brew upgrade koinon`, and check the installation with
`koinon install --plan`.

Upgrade notes:

- On a host without a service manager, run `koinon install` after the Homebrew upgrade
  to start the daemon on the new binary.
- For a macOS system-mode daemon, run `$(brew --prefix)/bin/koinon install --system`
  after the Homebrew upgrade to update its separate copy.
- The restart ends local dashboard logins. Log in again with the Koinon password or run
  `koinon dashboard` for a one-time link. Remote sign-ins retain the rest of their fixed
  48-hour window. Running `koinon mcp` servers take the new binary. Claude Code and OpenCode
  read the updated MCP fields. Restart Codex, Antigravity and Grok sessions to see the new
  decision-card field descriptions.

## 2026-12-02 — Pair quality reports and preflight evidence

This release adds a catalog setup item for pair quality at sprint closeout and records
preflight finding evidence. The store stays at schema 40.

- Paired pull requests and review comments record agent family, model and exact review head.
  At sprint closeout, `scripts/pair-quality.sh` reports the recorded review evidence and gaps
  by family and model. Adopting projects can get it as `setup.pair-quality-reporter` (#858).
- Preflight prompts ask for `PAIR-FINDING` evidence, `result.json` records each lens's `model` and `findings`, and publication adds a `koinon-review` block per lens (#858).

Upgrade from v0.13.6 with Homebrew. Run `brew update` and `brew upgrade koinon`, then
`koinon install --plan` to check the installation. The daemon restarts on the new binary.
v0.13.6 can still read the schema 40 store. The restart ends current local dashboard
logins. Log in again with the Koinon password or run `koinon dashboard` for a one-time
link. A remote sign-in keeps the rest of its fixed 48-hour window. The running
`koinon mcp` server takes the new release without a session restart.

Upgrade notes:

- On a host without a service manager, run `koinon install` after the Homebrew upgrade
  to start the daemon on the new binary.
- For a macOS system-mode daemon, run `$(brew --prefix)/bin/koinon install --system`
  after the Homebrew upgrade to update its separate copy.
- Adopting projects can use `library_state` to check their adopted copies of
  `setup.preflight-runner` and the `sprint-closeout`, `peer-review`, `pair`, `refusal-review`,
  and `preflight` skills against the updated catalog (#880). The `sprint-closeout` skill adds
  the optional `Pair quality report command` and `Pair quality provenance command` facts.
  `peer-review` records the reviewer's family and model. `pair`, `refusal-review`, and
  `preflight` update the instructions for recording `PAIR-FINDING` or `koinon-review` evidence.

## 2026-12-01 — Codex wake retries, Grok Build recognition, and built artifact checks

This release fixes Codex pane wake accounting, Grok Build Linux executable recognition,
Git startup in the macOS daemon, and link setup when the requested Tailscale Serve port is
in use. It also adds Antigravity check rule offers and optional built artifact checks.
The store stays at schema 40.

- The check skill accepts an optional `Built artifact checks` fact for commands that run
  built output in its target form. The pair skill uses the command, exit code and first
  output lines at the checkpoint hash (#855).

- `koinon install` and `koinon setup agy` now offer `git diff --check` with an optional
  commit range and the exact Go checks selected by the project's check facts (#846).
  The agy prompt lists the shared and project rules and names the source. An old setup can report
  `missing` until the new checks are accepted or an existing literal prefix or
  `command(*)` covers them. The report lists missing or added rules and includes
  `project_check_source` and `project_check_note` when available.

- `koinon link name` checks the requested port before saving the name and port or changing
  the old Serve mapping (#788). If the check finds a conflict, the CLI, the JSON response
  and the dashboard notice give the next step for `tailscale_serve_conflict`. A failed step
  after saving restores the previous name and port, except after the new mapping is journaled
  (a first setup or a changed port). If Serve takes the requested port between the check and
  the add, `tailscale_serve_conflict` can still occur after the requested values are saved.
  If the old mapping was removed and writing the journal fails, the listener stays off.
  A port change reports `link_old_mapping_changed` when Serve still has a TCP entry for the
  old port and the entry differs from the journaled forward or a foreground Serve session
  also holds that port. The daemon's standard error response now gives a Tailscale
  diagnostic's own code (409) and next step. The dashboard link-name audit refusal records
  that code, and its conflict notice points to link status for the current saved values.

- A Codex pane wake that sends no Enter now says so in its delivery record (#827). When typing
  the notice, the pause after it, its read-back or the pane's proof before Enter fails, the
  wake ends `uncertain` with `pane_enter_not_sent`, and the typed text can stay in the input.
  Before, it ended `pane_submission_unconfirmed` and used one of the four notices.
  This result now retries with normal backoff and uses no notice (#849).
  In a Codex pane, `pane_submission_unconfirmed` now means that
  Enter was sent, or that sending it failed, and the notice did not show as submitted. The
  Grok pane wake uses `pane_submission_unconfirmed` for a typing failure, a failed attempt
  to send Enter, or an unconfirmed submission.

- Koinon recognizes the Grok Build Linux x86_64 and arm64 installer executables for MCP
  registration and managed context cycles (#843). A nested Grok process with either name
  counts as an agent CLI in pane proofs, Grok pane wakes, and terminal naming. The x86_64
  executable name and version were read on a live host. Registration and the pane checks
  were tested with synthetic fixtures for both names. The arm64 name comes from the installer
  text. Koinon still recognizes a running Grok process after its executable file is replaced.

- On macOS, registration and the other daemon Git calls no longer fail with
  `repository_git_timeout` because the first Git call is slow (#811). A launchd daemon gets
  `/usr/bin/git` from PATH, and that file is a shim that asks `xcrun` for the developer tools'
  Git on each call. Without the `xcrun` cache, the shim's first call took 0.5 to 1 second on
  an idle macOS runner, against 6 to 8 ms for the developer tools' Git itself, and a daemon's
  first call took 6.2 seconds in a failed CI run. The daemon now asks `xcrun` once at start,
  before it listens, and runs the Git that `xcrun` names while PATH still gives the shim. A
  hung Git still ends with `repository_git_timeout`. A session that the dashboard starts runs
  its launcher as a separate process, which still runs Git from PATH (#840).

Upgrade from v0.13.5 with Homebrew. Run `brew update` and `brew upgrade koinon`, then
`koinon install --plan` to check the installation. The daemon restarts on the new binary.
v0.13.5 can still read the schema 40 store. The restart ends current local dashboard
logins. Log in again with the Koinon password or run `koinon dashboard` for a one-time
link. A remote sign-in keeps the rest of its fixed 48-hour window. The running
`koinon mcp` server takes the new release without a session restart.

Upgrade notes:

- On a host without a service manager, run `koinon install` after the Homebrew upgrade
  to start the daemon on the new binary.
- For a macOS system-mode daemon, run `$(brew --prefix)/bin/koinon install --system`
  after the Homebrew upgrade to update its separate copy.

## 2026-11-29 — Enter after the inbox notice in Codex panes with warnings, and board verdicts in the guidance block

This release sends Enter after the wake notice and the pickup command again in a Codex pane
that shows startup warnings (#825), states the maintainer's board verdicts in the guidance
block that Koinon writes into a project's `AGENTS.md` (#824), names the card and the computer
on each verdict form (#800), gives a form note to a card that leaves out its recipients
(#805), and matches the docs to the code (#822). The store stays at schema 40.

- Koinon submits a wake notice or a pickup command in a Codex pane with startup warnings again
  (#825). In an 80-column pane, Codex CLI 0.172.0 keeps the mark `⚠ N warnings · f2 to view`
  alone on the last footer row while the input holds text. The daemon did not read that row
  as the footer, so its read-back of the typed text failed and it did not press Enter: the
  wake ended `pane_submission_unconfirmed` and the pickup `typed_not_read_back`, with the text
  left in the input. A footer of three or four rows that ends with that mark now counts as
  the footer.

- The guidance block that Koinon writes into a project's `AGENTS.md` (catalog item
  `setup.guidance`), and Koinon's own `AGENTS.md`, now say that the maintainer's verdict on the
  decision board approves the action that the approved revision of its card recommends, at the
  repository, pull request and head that its Where names, and no other action (#824). Codex's
  automatic command reviewer trusts `AGENTS.md` but not tool output, so it did not accept a
  verdict that `decision_get` returned, and a Codex session asked the maintainer again. A test
  did not yet show that the reviewer accepts the sentence for an action that needs
  authorization. A project with the earlier block sees `setup.guidance` as `outdated` (when its
  adoption is recorded) or `edited` in `library_state` until it applies the new block (PDR 005,
  Decision 3).

- A verdict on the decision board is harder to give on the wrong card (#800). The board's title
  names its computer (its link name, or its host name), each verdict form shows "Answer
  REFERENCE, revision N, on COMPUTER" above buttons that name the card ("Approve REFERENCE"),
  and the board's card list no longer refreshes while the pointer is over a card or any part
  of a text selection is in it, so it does not move under a click. A touch screen gets no
  pointer hold. The verdict's audit record ends with `at HOST`, the Host of the page that
  posted it (PDR 007, Decision 2).

- A decision or task card created or edited with its recipients left out and none stored now
  gets a form note about the missing recipients (#805). Such a card's verdict reaches only its
  author, and the board shows no agent for it; only the note is new. An explicit empty list
  (`recipients: []`, or `--no-recipients` in the CLI) is still for a card that no other agent
  acts on, and gets no note.

- The docs match the code at the head: README describes the install's three dashboard
  answers and the network address (`--dashboard-address`, port 8443, the certificate
  fingerprint); INSTALL lists the full `--plan` order (no user service manager, the status
  lines) and the Grok status line that uninstall restores; USAGE gives examples of
  `form_notes`; PROTOCOL says that the managed cycle runs, that no adapter checks a version, and describes the `same_host` move of
  an Enable, the cycle adapter of each family, the launch `role`, the `attention` and
  `settings` views and the form limits of the dashboard actions; CONTRIBUTING and WDR 004
  name the required `decision-citations` check, WDR 004 also the `refusal-review` status and
  the lifecycle exemption without `agents/`; PDR 002 and PDR 007 say that the managed cycle and
  the decision board are built.

Upgrade from v0.13.4 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary. The store stays at schema 40, so v0.13.4 can still read it. The
restart ends current local dashboard logins: log in again with the Koinon password, or run
`koinon dashboard` for a one-time link. A remote sign-in keeps the rest of its fixed 48-hour
window. Run `koinon install --plan` to check. A running `koinon mcp` server runs the new release
without a session restart.

Upgrade notes:

- Upgrade each computer: only a daemon of this release sends Enter in a Codex pane with
  startup warnings.
- A project that uses the `setup.guidance` block applies the new block to get the verdict
  sentence; `library_state` shows the item as `outdated` or `edited` until then.
- A host without a service manager, such as a container, runs the daemon in the background:
  after `brew upgrade koinon`, run `koinon install` there to start it on the new binary.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-24 — Merge gates, parallel sprint chunks, Orca launch, and signed answers

This release adds merge gates for Koinon's own pull requests (`preflight` and `board-verdict`
on `develop`, and a `release` that stops before the merge into `main`), sprint plans whose
chunks two or more pairs can build at the same time, Koinon members started from Orca, a
docs gate, the `coordinate` skill, room post answers that list each member, and answers that
a maintainer client can check came from the computer that it asked, and a preflight lens for
alarming wording that adopting projects can run (#795, #792, #784, #695, #696, #812, #814).
The store stays at schema 40.

- Merge gates for Koinon's own pull requests (#795, WDR 004, Decision 8). Koinon adopts the
  `preflight` skill with five lenses, security, code, standards, refusal and wording:
  `scripts/preflight-run.sh` runs each lens in a fresh `claude -p` worker with no forge
  credential, which reads only the change's worktree and writes nothing, and
  `scripts/preflight-publish.sh` posts one comment and the `preflight` status on the pull
  request's head, after it checks the result's base and each report for secrets, private paths
  and email addresses, with each report in a fenced block. After the reviews, the maintainer
  approves a card whose Where field is exactly the target `OWNER/REPO#PR@HEAD`, and
  `scripts/board-verdict.sh` posts the `board-verdict` status on that head. The `release` skill
  stops when the promotion pull request is ready, and the maintainer merges into `main`. The
  `ship` and `release` skills take these steps from the new optional facts "Merge approval" and
  "Promotion merge"; a project without them keeps its steps. `scripts/setup-repo.sh` requires
  `preflight` and `board-verdict` on `develop`. Both scripts read the posted status back up to
  5 times, 2 seconds apart, until the newest status of its context has the posted status ID,
  because GitHub can show a new status a few seconds late (#801).

- The `preflight` skill has a Standard lenses section with the `wording` lens: it reports
  words and names in content that users see or data that users can read (UI, command and
  website text, cookie names, storage keys, event and property names, headers, exported
  identifiers) that frame the work in alarming or pejorative terms when an accurate, neutral
  term exists. A neutral word must not hide what the thing does. A `## NAME` section with no
  text in a project's lens policy turns on the standard lens of that name, and
  `scripts/preflight-run.sh` reads its brief from the skill at the policy's commit. Koinon
  turns on `wording` (#812, WDR 004, Decision 8).

- `koinon preflight brief NAME` prints a standard lens brief from the `preflight` skill in the
  installed binary, with no daemon or session, and answers `not_found` for an unknown lens. The
  catalog ships the preflight runner as the setup item `setup.preflight-runner`, which an adopting
  project writes to `scripts/koinon-preflight-run.sh`; in a repository without
  `agents/skills/preflight/SKILL.md`, or whose copy lacks the lens, the runner takes a standard
  lens brief from that command. The runner writes a `.gitignore` of `*` in each run's new report
  folder, and the `preflight` skill asks the author to remove an email address, a private path or a
  secret from each report before it is posted (#814, PDR 008, Decision 5).

- docs/USAGE.md has "Run Koinon members from Orca": the `orca terminal create` command form,
  `--role` with the pair for each member, the label of linked worktrees, the tmux session by
  `TMUX`, and the observer's scratch copy (#795). Launcher tests start two pairs in two
  worktrees of one repository with Orca-like terminal variables, in a pane and in a new tmux
  session. The `pair` skill says that the observer reproduces findings in a detached worktree
  of the checkpoint, outside the driver's worktree.

- The `sprint` skill gives each chunk `Depends on` and `Owns` columns and adds a parallel view
  to `sprint.md`: groups of chunks whose dependencies are in earlier groups and whose owned
  files, directories and records do not overlap, so that two or more pairs can build them at
  the same time (#795, WDR 002, Decision 7). A contributor test checks each plan with a
  parallel view.

- The `preflight` and `ship` skills have a docs gate (#792, WDR 004, Decision 7): before the
  head is frozen and before the other checks, the author reads the README, the user docs, the
  agent instruction files and the skills at the head, compares them with the code, and
  corrects them in the same change. The new optional repository fact "Docs and agent files"
  names the files. The `release` skill runs the same gate on the candidate, with the released
  baseline as its base, before the promotion.

- The README describes rooms, the decision board, context cycles, the skills catalog and
  signed answers, and the docs name the MCP tools and checks that they left out (#791).

- A new catalog skill, `coordinate`, gives the coordinator of a running team its loop (#784): one
  watch over the members' panes for prompts, dialogs and error notices, kept in private state
  with no second watch, an answer to each prompt after a check against the member's approved work, with a
  short Koinon message to the member, and a team check at an interval. `peer-tmux` lists the
  observed Codex dialogs; `spin-down` and `recover-team` have the stop and restart of a family
  whose login is gone and that has no handoff. `koinon install` writes `koinon-coordinate`.

- The maintainer's room post answer now lists each member of the room: `sent`, or `not_sent`
  with the reason (`retired`, `ended`, `lapsed`, `no_liveness_evidence`, `unheld` or
  `conflicting`), on the dashboard's MCP route and on signed actions (#695). A room's
  delivery rows give the same liveness reason in place of `inactive`, and the Rooms page shows
  it in words. Rooms stay real time: a member that was not sent a post never gets it later. An agent's
  room post answer keeps its counts only. A signed `send` refused for its recipient keeps the
  code and reason in its receipt, so the repeat and `outcome` give them.

- A maintainer client can now check that each answer came from the computer that it asked
  (#696). An envelope of version `koinon-maintainer-2` gets every answer signed with that
  computer's link key, as one `koinon-answer-2` object, on the loopback and Remote action
  routes, the Remote session route, the `signed` MCP tool and the link; a node that passes an
  action on signs only its own claims, such as `computer_offline`, with its own key. A node can
  no longer change another computer's answer unseen. Version 1 envelopes work as before, with
  unsigned answers. A signed session for a paired computer's pin is now `invalid_request` on the
  session route too, as on the action route, in place of `signature_refused` with reason
  `target`.

Upgrade from v0.13.3 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary and writes the new `koinon-coordinate` skill entry. The store stays
at schema 40, so v0.13.3 can still read it. The restart ends current local dashboard logins:
log in again with the Koinon password, or run `koinon dashboard` for a one-time link. A remote
sign-in keeps the rest of its fixed 48-hour window. Run `koinon install --plan` to check. A
running `koinon mcp` server runs the new release without a session restart.

Upgrade notes:

- A host without a service manager, such as a container, runs the daemon in the background:
  after `brew upgrade koinon`, run `koinon install` there to start it on the new binary.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-20 — Wakes for narrow Codex panes, and a macOS upgrade that starts the daemon

This release wakes and compacts Codex sessions in 80-column panes again (#761), a macOS install
or upgrade over a running daemon no longer fails at random (#777), and a message to an address
that no live session holds no longer takes a wake place (#759). The store stays at schema 40.

- A macOS install or upgrade over a running user agent no longer fails at random with
  `launchctl bootstrap failed: Bootstrap failed: 5: Input/output error` (#777). The install
  stopped the old agent with `launchctl bootout` and loaded the new one at once, while launchd
  could still have the stopping agent; the daemon then stayed stopped. The install now waits
  until launchd has removed the old agent, for at most 30 seconds, and says so when it is still
  loaded.

- A message to a participant address that no live session holds no longer takes a wake place
  on every pass (#759). The wake pass listed that inbox each second, found no holder, and
  recorded nothing, so it took one of the 16 places from inboxes that it could wake. It now
  lists a participant inbox only while a live session holds its address; the message waits
  as before and gets its notice when a holder takes the address. A message at the notice
  limit still fails without a holder.

- Koinon wakes and compacts a Codex session in a narrow pane again (#761). At 80 columns,
  Codex's status line takes two rows, and the daemon read the input line as not empty: each
  wake waited as `receiver_busy`, and each native compaction ended after 15 minutes with
  `compact_waiting_timeout.input_not_empty`. A footer of three or four rows that ends with
  the shortcut hint now counts as the footer.

Upgrade from v0.13.2 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary. The store stays at schema 40, so v0.13.2 can still read it. The
restart ends current local dashboard logins: log in again with the Koinon password, or run
`koinon dashboard` for a one-time link. A remote sign-in keeps the rest of its fixed 48-hour
window. Run `koinon install --plan` to check. A running `koinon mcp` server runs the new release
without a session restart.

Upgrade notes:

- A host without a service manager, such as a container, runs the daemon in the background:
  after `brew upgrade koinon`, run `koinon install` there to start it on the new binary.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-19 — Decision cards for agents on another computer, and an idle daemon that stays idle

This release lets a decision card name an agent on a paired computer: the agent gets a notice
and reads and acknowledges the card at the card's computer (#746). An idle daemon no longer
uses more than one CPU core (#756, #758). The store moves to schema 40.

- A managed cycle accepts a Handoff path fact whose first word is a Markdown code span, such
  as `` `_handoff/<agent>/` in the main checkout`` (#763). It refused the ready report and
  looked for a directory whose name started with a backtick. Any other backtick in the
  first word is refused.

- The daemon reads the process table less often (#758). A foreground proof of a Codex or agy
  pane read the whole table two times, and each managed cycle that waits for an idle pane
  runs one each second. It now reads the table one time. The Claude status-line fallback,
  the agy witness and the pane proof read only the ancestors of the process, one at a time.
  On a host with 1,640 processes, one table read takes about 50 ms. A waiting Codex
  compaction whose pane shows a draft, a running turn or no input line now waits with no
  table read: it proves the pane by its ancestry and reads the screen. The full proof runs
  only when the screen can be ready. A wake of a Codex pane that shows a running turn or a
  draft also waits with no table read.

- An idle daemon no longer uses more than one CPU core (#756). Each second, the wake loop
  read every message that its recipient had already read, because a message keeps its
  delivery state after it is read. It now reads only the messages after each inbox's handled
  sequence. On a store with 27,234 handled messages, the query took 55 ms and now takes
  0.2 ms.

- `koinon install --plan --json` prints the plan as one JSON object, with `current` and the
  reason for each step: each skill entry or OpenCode command file that the install would
  create or replace is named by kind, family and path (#745). The text form and its exit
  status do not change.

- `library_state` with scope `project` accepts a Git submodule checkout when the session is
  registered in that submodule; it refused every submodule checkout (#753). A refused
  directory now returns a code that names the cause (`directory_unresolved`,
  `directory_other_repository`, `directory_not_listed` or `project_context_unavailable`) with
  a reason, instead of a bare `invalid_arguments`.

- A Claude session whose host process changed its session ID gets its context readings and
  handoff cycles again (#751). The daemon kept the old session ID active while the host ran,
  so after the next `/clear` it could not tell which session a status-line reading belonged
  to, refused each one, and started no cycle. The liveness sweep now keeps only the session
  that registered or renewed last on a host; the old one expires unless it renews itself.

- An agent on a paired computer reads and acknowledges the decision card that names it, at
  the card's own computer, over the link (#746, chunk 03). `decision_get REFERENCE@COMPUTER`
  reads the live card; `decision_list` with filter `mine`, `decision_pending` and
  `decision_ack` take `computer` or `pair` (`--computer` and `--pair` on the command path).
  Nothing of the card is stored on the agent's computer. An offline computer answers
  `link_computer_offline`, an earlier release `link_unsupported`, and a lost answer
  `link_uncertain`, after which a retry is safe. The notice now names the card's computer and
  its pair ID, and the dashboard card shows each remote recipient's notice state.

- An agent on a paired computer gets a short notice in its inbox, with its ordinary wake, for
  each decision card that names it as `NAME@COMPUTER`: when it is named, the card changes, it
  is removed, the card is withdrawn, closed or restored, and each verdict (#746, chunk 02). The
  notice comes from `decision-board@COMPUTER`, names the card to read with `decision_get
  REFERENCE@COMPUTER`, and holds no card text; it cannot be answered. The card's computer shows
  each notice as `received`, `refused` with the reason, or `unsupported` while the other
  computer runs an earlier release; notices resume by themselves after its upgrade. Notices
  have their own stream, so they never delay direct messages.

- A decision card can name an agent on a paired computer as `NAME@COMPUTER` (#746, chunk 01).
  The card now resolves that recipient as `remote`, with its pair, instead of `unknown_name`,
  and keeps it through a rename of the computer. Each new card, change and verdict queues a
  short notice for it, with no card text; a verdict delivery to it waits for its
  acknowledgement. The store moves to schema 40, and the upgrade fixes open cards that already
  name such an agent. A v0.13.1 or earlier binary refuses a schema 40 store, so you cannot go
  back to v0.13.1 or earlier after the upgrade.

Upgrade from v0.13.1 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary and moves the store to schema 40; a v0.13.1 or earlier binary
refuses a schema 40 store, so you cannot go back after the upgrade. The restart ends current
local dashboard logins: log in again with the Koinon password, or run `koinon dashboard` for a
one-time link. A remote sign-in keeps the rest of its fixed 48-hour window. Run
`koinon install --plan` to check. A running `koinon mcp` server runs the new release without a
session restart.

Upgrade notes:

- Upgrade both computers of a pair. A computer at v0.13.1 or earlier answers the decision
  notice and board operations as unknown: the card's computer shows those notices as
  `unsupported`, and they resume by themselves after the other computer's upgrade.
- A host without a service manager, such as a container, runs the daemon in the background:
  after `brew upgrade koinon`, run `koinon install` there to start it on the new binary.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-18 — A plan that checks the skill entries

This release makes `koinon install --plan` check the skill entries that `koinon install` and
the daemon write (#741). The store stays at schema 39.

- `koinon install --plan` checks the skill entries (#741): a `koinon-pickup` entry, a
  `koinon-NAME` skill entry or an OpenCode command file that is missing, or that an earlier
  Koinon wrote, gives `koinon install`. The plan reads the files that the install writes and
  writes none; a linked entry, an adopted skill at a shared name and an edited command are kept
  and need nothing. `library_state` checks catalog adoption, not these entries; the guide now
  says so.

Upgrade from v0.13.0 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary. The store stays at schema 39, so v0.13.0 can still read it. The
restart ends current local dashboard logins: log in again with the Koinon password, or run
`koinon dashboard` for a one-time link. A remote sign-in keeps the rest of its fixed 48-hour
window. Run `koinon install --plan` to check; it now also names `koinon install` for a missing
or earlier skill entry. A running `koinon mcp` server runs the new release without a session
restart.

Upgrade notes:

- A host without a service manager, such as a container, runs the daemon in the background:
  after `brew upgrade koinon`, run `koinon install` there to start it on the new binary.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-18 — Skills on a computer with no Koinon, and seven more catalog skills

This release carries its skills as `koinon-skills.tar.gz`, and `scripts/install-skills.sh`
installs them on a computer with no Koinon (#736). The catalog adds seven skills from an
adopting project (#735). The store stays at schema 39.

- A computer with no Koinon can get the skills of one release (#732). Each release carries
  `koinon-skills.tar.gz` with its line in `SHA256SUMS`, and `sh scripts/install-skills.sh
  VERSION` checks it and writes each skill as `koinon-NAME` into the Claude Code and Codex
  skill folders, and OpenCode's, agy's and Grok's when they exist. A later `koinon install`
  replaces these copies with its own entries (docs/INSTALL.md, Skills on a computer with no
  Koinon).
- Seven more skills in the catalog, for every installed agent family as `koinon-NAME` (#732):
  `preflight` (the project's review lenses before a pull request), `provenance` (AI usage as
  Git notes), `refusal-audit` (a whole-repository audit of refusal traps),
  `standards-review` (an independent standards review of a frozen commit), `record` (write
  or change a decision record), `sprint-closeout` (finish a sprint) and `standards-audit`
  (decisions that have no record). Each reads the project's values from
  `.koinon/skills/NAME.md`. LICENSE names Robert Capps and Stratovera, LLC.
- A read of a private state file, such as `remote-dashboard.json` or `link.json`, while the
  daemon replaces that file no longer fails with "state file must be a regular file with one
  link" (#727). The read held the file that the replacement had just removed; it now opens the
  file again, at most 8 times. A write still refuses a replaced file, and every other check of
  a state file is unchanged.
- The pickup and handoff skills pick the newest handoff in byte order (`LC_ALL=C sort`), so
  two handoffs of the same second give the same file in every locale (#737).

Upgrade from v0.12.0 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary and rewrites the skill entries, which adds the seven new
`koinon-NAME` entries. The store stays at schema 39, so v0.12.0 can still read it. The restart
ends current local dashboard logins: log in again with the Koinon password, or run
`koinon dashboard` for a one-time link. A remote sign-in keeps the rest of its fixed 48-hour
window. Homebrew then shows the steps that `koinon install --plan` finds; run them, and run
`koinon install --plan` again to check. A running `koinon mcp` server runs the new release
without a session restart.

Upgrade notes:

- A host without a service manager, such as a container, runs the daemon in the background:
  after `brew upgrade koinon`, run `koinon install` there to start it on the new binary.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-17 — Signed maintainer actions across your computers, and a dashboard address you can change

This release lets a maintainer client act with its own key, also on your other linked
computers (#693). `koinon remote configure` changes where the dashboard opens in one step
(#685), and the Sessions page selects the sessions of one agent family and turns managed
context on or off for all of them (#718). The store moves to schema 39.

- The verdict record instruction and the installed guide say that the repository record holds a
  board decision and is its source, and that neither the card reference nor the verdict ID is
  cited as the source (#723). Koinon's own records no longer name a card as a decision's source.
- Every section of the Settings page starts closed (#719). The browser keeps the sections that
  you leave open, so they open again after an action reloads the page and when you come back;
  a link such as `/dashboard/settings#remote-access` opens its section and no longer closes the
  others.
- The Sessions page shows the sessions of one agent family with an exact match, from a row of
  family counts, in place of a text search that also matched names and directories (#718).
  **Change the selected sessions** can enable or disable managed context for every selected
  session at once; each session uses its own family's mode and threshold, and gets its own
  audit record.
- The Settings page changes each family's context handoff in its own row of the Context handoff
  table (#720): a Mode drop-down and a Threshold field show the family's current values, and
  the row's Save changes that family only. The separate "Change a family's context handoff"
  section is gone.
- `koinon remote configure` shows where the dashboard opens and changes the install answer in
  one step (#685). At a terminal it asks the install question again, with the current values as
  the defaults; `--choice local|tailnet|network`, with `--https-port` or `--dashboard-address`,
  gives the answer from a script. It refuses before the first change, closes the old access
  before it opens the new one, restarts the daemon through the installation's own service when
  the network address changes, and names each step's effect on sign-ins.
- A maintainer client can act with its own key (#693, PDR 011 Decision 6). `koinon maintainer
  key add --statement FILE` adds a client's Ed25519 key from a statement that the client signed
  for this computer, once; `koinon maintainer key list` and `remove` show and remove keys.
  `koinon mcp --maintainer --signed` opens a session with a signed envelope in place of the
  secret and serves the tool `signed`, which runs each action that the client signed for this
  computer once: board reads, verdicts, the inbox and ack, send, rooms, peers, `outcome`,
  `computers` and `changes`. An action under an authorization that is not the key's current one
  on this computer is refused with `authorization_changed`; its text says that the key was
  added again only when this computer replaced that authorization (#702). Each verdict records the key's user and client and shows
  `by USER (CLIENT)`. An action signed for a paired computer goes over the link unchanged and
  runs there, under the key that computer added; both computers need this release. A computer
  that cannot be reached answers `computer_offline` within 3 seconds and nothing runs; an answer lost after the
  action was sent is `outcome_unknown`, and `outcome` on that computer tells what happened. A
  client with no Koinon on its computer reaches a computer at its Remote address, which serves
  the two signed routes with the session's token as the bearer, and no other API. A session
  has at most 128 actions in flight. The state schema moves to 39:
  a schema 38 binary refuses the upgraded store.
- When a handoff cycle waits because the session's input box holds text, the Attention page
  and the session's row on the Sessions page say so (#711): clear the input box and the cycle
  goes on. Before, the cycle only repeated its request until its event limit.
- A ready report that ends its managed context cycle, such as at the cycle's event limit, no
  longer tells the session to stay paused and idle (#697). Its `next` names the ended state and
  reason and says that no context clear will follow, so the session goes on with its work.
- `koinon setup opencode` works with OpenCode 2 (#692). OpenCode 2.3.0 writes an MCP server into
  the current directory's project file unless `--global` is given, and its `mcp list` no longer
  shows the server's command, so setup left an `opencode.json` in the directory where it ran
  and `koinon install --plan` asked for `koinon setup opencode` again after every run. Setup now
  passes `--global` to OpenCode 2, runs OpenCode in its global configuration directory, and
  reads the entry from the global files that each version loads, in its order;
  `koinon uninstall` removes both versions' entries. `--opencode-config` now reaches OpenCode's
  own `mcp add`. Remove an `opencode.json` that an earlier
  setup left in a project when it holds only the koinon server.

Upgrade from v0.11.2 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary, rewrites the skill entries and moves the store to schema 39. A
v0.11.x binary refuses a schema 39 store, so you cannot go back to v0.11.x after the upgrade
(docs/INSTALL.md). The restart ends current local dashboard logins: log in again with the
Koinon password, or run `koinon dashboard` for a one-time link. A remote sign-in keeps the rest
of its fixed 48-hour window. Homebrew then shows the steps that `koinon install --plan` finds;
run them, and run `koinon install --plan` again to check. A running `koinon mcp` server runs
the new release without a session restart.

Upgrade notes:

- A signed maintainer action for a linked computer runs only when both computers have v0.12.0.
  Upgrade each computer that a client acts on, then add the client's key there with
  `koinon maintainer key add`.
- A host without a service manager, such as a container, runs the daemon in the background:
  after `brew upgrade koinon`, run `koinon install` there to start it on the new binary.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-14 — Computer links work where Tailscale runs in userspace networking mode

This release lets a computer whose Tailscale runs in userspace networking mode, as in many
containers, join and use the links between your computers (#688). The state schema stays at 38.

- The link between your computers works on a host whose Tailscale runs in userspace
  networking mode, as in many containers (#688). Such a host has no route to tailnet
  addresses, so a join from it failed with `link_unreachable`, and its pings, introductions
  and messages could not leave it. When `tailscale status` reports no TUN interface, Koinon now
  makes each link connection through tailscaled with `tailscale nc`. `koinon link status`
  shows "Connections out: through tailscale nc". No Tailscale setting changes.

Upgrade from v0.11.1 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary and rewrites the skill entries; the store stays at schema 38. The
restart ends current local dashboard logins: log in again with the Koinon password, or run
`koinon dashboard` for a one-time link. Remote sign-ins keep their 48 hours. Homebrew then shows
the steps that `koinon install --plan` finds; run them, and run `koinon install --plan` again to
check. A running `koinon mcp` server runs the new release without a session restart.

Upgrade notes:

- A host without a service manager, such as a container, runs the daemon in the background:
  after `brew upgrade koinon`, run `koinon install` there to start it on the new binary.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-14 — One join adds a computer to the whole group of your Koinon computers

This release makes it easy to link more than two computers (#683). The computer that makes an
invitation introduces the joining computer to each of its other paired computers, so four
computers need three joins, not six pairs. `koinon link leave` removes every pair of a computer.
The state schema stays at 38.

- One join adds a computer to the whole group of your Koinon computers (#683, LINK-GROUP-JOIN).
  Make the invitation on a computer that is already paired: after the join, that computer
  introduces the new computer to each of its other paired computers, on their pinned links, so
  you do not pair each two computers yourself. Four computers need three joins, not six pairs.
  `koinon link join` names the computers of the introduction, and says when the introductions
  did not arrive yet; `koinon link status` and Settings, Computers show "introduced by NAME" for
  each pair that an introduction made, and the introductions that still wait for an offline
  computer. A computer that is off gets its introduction when it answers again, with no time
  limit, and an unpair is never undone by a repeated introduction. A new `koinon link leave`,
  and **Unpair from every computer** in Settings, Computers, remove every pair of this computer.
  Update every computer before you pair: a computer before this version does not accept an
  introduction, and the new computer then shows it as rejected until you unpair it there.
  `link.json` holds the waiting introductions; a downgrade reads it only after `koinon link
  leave`.

Upgrade from v0.11.0 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary and rewrites the skill entries; the store stays at schema 38. The
restart ends current local dashboard logins: log in again with the Koinon password, or run
`koinon dashboard` for a one-time link. Remote sign-ins keep their 48 hours. Homebrew then shows
the steps that `koinon install --plan` finds; run them, and run `koinon install --plan` again to
check. A running `koinon mcp` server runs the new release without a session restart.

Upgrade notes:

- Upgrade every computer that you pair to v0.11.1 before you pair them. Then make each
  invitation on a computer that is already paired, and join it on the new computer
  (docs/REMOTE-DASHBOARD.md, Connect your computers).
- Pairs made with v0.11.0 stay as they are; an introduction adds only the missing pairs.
- To go back to v0.11.0 after introductions were made, run `koinon link leave` first: v0.11.0
  cannot read the new fields of `link.json`.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-13 — Messages between your Koinon computers, and remote sign-in that lasts 48 hours across restarts

This release pairs your Koinon computers through Tailscale (#670): agents see the sessions on
your other computers as `NAME@COMPUTER` and send them messages, which wait in a queue while a
computer is offline. Remote control v2 (#673, contributed by Andrew Deugarte, @andyde8) keeps a
phone signed in for a fixed 48 hours across restarts and upgrades, lists and forgets signed-in
devices, checks the result of an action after a lost connection, and opens on a new Attention
page. The remote dashboard can use another HTTPS port, the first install can open the dashboard
on the tailnet only, and Linux remote setup can grant the Tailscale operator step with one
answer. The store moves to schema 38.

- `koinon link join`, and **Connect** in Settings, Computers, now show why a join failed when
  the other computer does not answer, for example `link_unreachable` when the tailnet policy
  blocks the link port. Before, the daemon's answer was cut after 10 seconds and the command
  reported that the daemon was unavailable or too old (#677). The `link_unreachable` message
  also names the tailnet policy for the link port. The same holds for naming,
  inviting and unpairing.

- Agents send messages to sessions on your other Koinon computers (#670, third part). `send`
  to `NAME@COMPUTER` (MCP, CLI and the agent API) queues the message on this computer at once
  and answers with its `link_id`; Koinon delivers each computer's queue in send order while
  remote access is on, through an offline computer, a remote off and a restart, with no
  expiry, and no message is stored twice. `delivery` with `link_id` (or `koinon delivery
  LINK_ID`) shows queued, received (stored in that computer's inbox), refused with the reason,
  cancelled, or may have been delivered when an answer was lost. A received message shows its
  sender as `NAME@COMPUTER` with `origin` `link`; `send` with `reply_to` (`--reply-to` in the
  CLI) answers it on the computer it came from. Settings, Computers lists the messages to each
  computer with **Cancel**; `koinon link queue` and `koinon link cancel-message` do the same
  with the maintainer secret. The queue holds 1,000 messages and 16 MiB for each computer
  (10,000 and 64 MiB in all); a full queue refuses a send with `link_queue_full`. Finished
  entries are kept 30 days. The maintainer still sends only on this computer. The store moves
  to schema 38.

- Paired computers share the list of their agent sessions (#670, second part). `peers` (MCP,
  CLI and the agent API) and the dashboard's Sessions page list each paired computer's sessions
  as `NAME@COMPUTER`: NAME is the session's participant address or peer name there, COMPUTER
  is this computer's name for that computer. Each entry has its family, role, repository name
  (never a path), observed activity, the time the list was read, and a mark when the list is
  not current. `peer_status NAME@COMPUTER` reads it. A computer's new name reaches its paired
  computers at once or with the next list; a name that collides here gets the next free
  `NAME-2`, and your own name for a computer stays. A send to `NAME@COMPUTER` for a name that
  no pair has answers `link_computer_unknown`; the maintainer sends only on this computer.

- Pair your Koinon computers (#670, first part). With remote access on on both, **Copy
  invitation** in Settings, Computers on one computer, and **Paste invitation** and **Connect**
  on the other; or `koinon link invite` and `koinon link join`, which take the maintainer
  secret from `--secret-file` or the terminal and read the invitation from the terminal or
  standard input. The invitation works once, for 10 minutes. Each computer advertises a name
  that you choose once (`koinon link name`, the short host name by default). The daemons talk
  TLS 1.3 with each other's pinned key through a raw TCP Tailscale Serve mapping on the link
  port (47672 by default), which remote enable adds and remote disable removes; disable also
  closes the link and cancels open invitations, and keeps the pairs. `koinon link status` and
  the Computers section show each paired computer as connected, offline or pending, the link
  listener and its mapping, and the last refused key; `koinon remote status` shows the link's
  port, listener and Serve mapping. Unpair, Cancel and
  Rename are in the same places. Messages between computers come in the next parts.

- The first `koinon install` at a terminal now offers a third answer for where the dashboard
  opens: on this computer and your tailnet, through Tailscale Serve, with no network address
  (#665). It asks the Serve HTTPS port, offers the maintainer secret when none is set, and
  enables remote access after the start; the report's `remote` has the URL once the listener
  and Serve mapping are ready, or the reason and the command to run for this installation. The dashboard's remote access panel names where the dashboard opens and
  offers **Use this computer and the tailnet only**, which enables remote access, removes the
  network address and closes it at once.

- Remote control v2 (#673, contributed by Andrew Deugarte, @andyde8). A remote browser
  sign-in now lasts a fixed 48 hours from sign-in, also across daemon restarts, upgrades and
  reboots; a small host-clock correction keeps it. Settings, **Signed-in remote devices**,
  lists each remote browser with its name, and you can rename or forget one or forget all.
  At the 32-device limit, sign-in says how to forget a device, and a QR code scanned at the
  limit stays valid until it expires. After a lost connection, the phone checks the result
  of a message, room post or verdict by its receipt, so that it does not send it twice;
  receipts use the host clock and are kept 7 days. Opt-in private drafts on the phone keep
  unsent text; a selected draft is checked again for its recipient, form and text, and
  drafts are cleared at an opt-out or an observed revocation. The new **Attention** page is
  the remote landing page, with unread marks for each browser. Remote diagnostics show
  observed requests, storage health and why the last sign-in ended. A failed expiry write stays
  visible and is retried when storage recovers. A failed logout or device revocation stays
  visible and is retried while the daemon runs; after a restart, forget the device again.
  Local browser logins and maintainer API tokens do not change. The Android Chrome, overnight
  and 48-hour checks on real phones are open in #672.

- `koinon remote enable --https-port PORT` publishes the remote dashboard on another
  Tailscale Serve HTTPS port, for a computer where another program, such as a container
  that publishes `443:443`, takes port 443 (#665). Koinon saves the port. The URL, the QR
  code, the sign-in links, the login checks and the tailnet policy entry in
  `koinon remote status` name it. A later enable, also from the dashboard, keeps it.
  Choosing a new port ends remote logins and removes Koinon's old Serve mapping first.
  The remote login cookie is named after the port, `koinon_remote_dashboard_PORT`, because
  browsers do not separate cookies by port: two Koinon daemons on one tailnet name, such as
  one on 443 and a test daemon on 8444, no longer sign each other's browsers out.
  The API's `POST /v1/remote/enable` takes an optional `https_port`.

- On Linux, when Tailscale refuses to let the account that runs Koinon change Serve,
  `koinon remote enable` at a terminal now asks once whether to grant that account control
  of this computer's Tailscale settings by running `sudo tailscale set --operator=NAME`
  (#656, PDR 010 Decision 6). On `y`, it runs that one command through sudo, which asks for
  the password, and then enables. The default is no; then, and with `--json`, in scripts,
  in the dashboard and after a failed sudo, the manual step is shown as before. The tailnet
  policy entry for TCP 443 stays a manual step.

- A session whose host process has ended now shows its handoff cycle or compaction as
  unavailable with `host_ended`, and the dashboard's Enable button says to enable the session
  that replaced it (#637). Before, the probe stopped at a later step, such as
  `native_registry_unavailable`, which did not say that the host had stopped. The session's
  lease does not change.

- When remote access is on and Serve is ready, `koinon remote status` (fields `policy_hint` and
  `policy_rule` in `--json`) and the dashboard's connection details say that the tailnet access
  policy must allow TCP 443 to this computer, and show an example policy entry with its own
  IPv4 and IPv6 Tailscale addresses (#653). Before, status showed "ready" while the policy
  blocked the phone, which then timed out. Koinon cannot read the policy: Tailscale's debug
  reads of the packet filter disagree with the filter in effect, so Koinon names the rule and
  does not claim a block.

Upgrade from v0.10.3 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary, rewrites the skill entries and moves the store to schema 38. A
v0.10.x binary refuses a schema 38 store, so you cannot go back to v0.10.x after the upgrade
(docs/INSTALL.md). The restart ends current dashboard logins, remote logins too: log in again
with the Koinon password, or run `koinon dashboard` for a one-time link. From v0.11.0 on, a
remote sign-in survives later restarts and upgrades for its 48 hours. Homebrew then shows the
steps that `koinon install --plan` finds; run them, and run `koinon install --plan` again to
check. A running `koinon mcp` server runs the new release without a session restart.

Upgrade notes:

- To pair two computers, upgrade both to v0.11.0 and turn remote access on on both. The
  tailnet access policy must allow TCP on the link port (47672 by default) between them, as
  for the dashboard's HTTPS port (docs/REMOTE-DASHBOARD.md).
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-12 — Bulk session actions work again, and Linux remote setup names the Tailscale operator step

This release fixes the Sessions view's bulk actions, which failed with HTTP 404 in v0.10.2. On
Linux, when Tailscale refuses to change Serve for the account that runs Koinon, remote setup now
names the exact command to run. The state schema stays at 37.

- The Sessions view's bulk actions (retire, purge, keep and clear the inbox) work again (#654).
  Since v0.10.2 the dashboard script read the form's target as `form.action`, which the bulk
  form's `action` select hides, so each bulk action went to `/dashboard/[object HTMLSelectElement]`
  and failed with HTTP 404. The script now reads the `action` and `method` attributes, and a
  test refuses a form control that hides a form property that a dashboard script reads.

- On Linux, when Tailscale refuses to change Serve for the account that runs Koinon,
  `koinon remote enable`, `koinon remote status` and the dashboard setup now name the step:
  `sudo tailscale set --operator=NAME` with the literal account name, then `koinon remote enable`
  (#652). The code is `tailscale_operator_required`. Before, status showed only "Serve: missing"
  and a general message, and a step with `$USER` in a root shell made root the operator.

Upgrade from v0.10.2 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary and rewrites the skill entries; the state schema stays at 37. The
restart ends current dashboard logins, remote logins too: log in again with the Koinon password,
or run `koinon dashboard` for a one-time link. Homebrew then shows the steps that `koinon install
--plan` finds; run them, and run `koinon install --plan` again to check. A running `koinon mcp`
server runs the new release without a session restart.

Upgrade notes:

- Remote access keeps its setting across the upgrade. On Linux, if `koinon remote status` shows
  `tailscale_operator_required`, run the command that it names once, then `koinon remote enable`
  (docs/REMOTE-DASHBOARD.md). Koinon does not run that command itself; #656 reviews that.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-12 — A private remote dashboard with one-time QR sign-in, the Koinon logo, and approved work after a reset

This release can open the dashboard privately from a phone or another computer through
Tailscale Serve (`koinon remote`, contributed by Andrew Deugarte, @andyde8). A one-time sign-in
QR from the dashboard on the host signs the phone in, and the agent API stays on loopback. The
dashboard and the README show the Koinon logo. Pickup shows approved decision items in progress
again after a context reset. On Linux, `brew upgrade` no longer names a false install step. The
documentation, `koinon --help` and the guide match the code again. The state schema stays at 37.

- Pickup also reads the board's approved items in progress of its repository (#640). After a
  context reset, nothing else showed an approved card again to the session that must finish it.
  Pickup closes such an item with `decision_close` when its record and merged change exist, and
  otherwise reports it as approved work that waits.

- On Linux, `brew upgrade koinon` no longer shows "ACTION REQUIRED: ... koinon install" while the
  installation is current (#643). Homebrew runs the plan without `XDG_RUNTIME_DIR`, so
  `systemctl --user` did not reach the user manager, and the plan then compared the version of
  the daemon that had not restarted yet. A `systemctl` or `journalctl` command without
  `XDG_RUNTIME_DIR` now gets the user's own `/run/user/UID`.

- `koinon --help` names `koinon decision export --as FAMILY:ID PATH` and the launcher's `--role`
  and the Claude-only `--bg`, and `koinon guide` names Grok and the `work_checkout` and `work_checkout_request`
  tools. README, PROTOCOL.md, docs/INSTALL.md and docs/USAGE.md now include Grok in the lists of
  families that get the shared skills, launchers and context cycles, the network dashboard, and
  the `binary_changed` stop reason.

- The dashboard shows the Koinon icon in its header and browser tab, with a light and a dark
  variant, and the README opens with the Koinon logo.

- Private remote access to the dashboard through Tailscale Serve (#645, PR 644 by Andrew
  Deugarte, @andyde8; ADR 002, PDR 010). `koinon remote enable`, `status` and `disable` manage a
  dashboard-only loopback listener and one owned private HTTPS mapping, and keep other Serve
  configuration. The agent API is absent from that listener. The dashboard header offers **Go
  remote**, which opens **Settings, Remote access** with one next step at a time; it is hidden
  on the remote dashboard itself. Remote access needs a maintainer secret, now labeled
  **Koinon password** on every login page, whose button now says **Sign in**.
- On the dashboard of the host, **Show sign-in QR** gives a one-time sign-in code for the phone
  that works once, for two minutes. A remote session cannot create one. The URL alone still
  asks for the Koinon password; the QR that `koinon remote enable` prints holds only the URL.
  A remote login allows 7 days without a request and lasts at most 7 days; local logins keep
  24 hours without a request.
- Dashboard pages fit a phone: long content wraps, controls are larger, and the page shows
  when its data was last read. A refresh keeps open forms and unsent text; an interrupted
  submission reports an unknown result and is never sent again automatically.
- `koinon remote` refusals have fixed codes: `invalid_request`, `daemon_unavailable`,
  `remote_secret_required`, a Tailscale code such as `tailscale_disconnected`, or
  `remote_setup_required`; `--json` reports `ok`. Disable closes the remote surface also when
  its record cannot be written.
- After remote access was enabled, `koinon uninstall` removes Koinon's Serve mapping. When it
  cannot, the uninstall stops with the Tailscale code and keeps the binary; repeat it after the
  step that the report names.

Upgrade from v0.10.1 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary and rewrites the skill entries; the state schema stays at 37. The
restart ends current dashboard logins: log in again with the maintainer secret, or run `koinon
dashboard` for a one-time link. Homebrew then shows the steps that `koinon install --plan`
finds; run them, and run `koinon install --plan` again to check. A running `koinon mcp` server
runs the new release without a session restart.

Upgrade notes:

- Remote access stays off until you turn it on with `koinon remote enable` or under Settings,
  Remote access. It needs Tailscale on the host and the phone, and a maintainer secret
  (docs/REMOTE-DASHBOARD.md).
- Login pages call the maintainer secret **Koinon password**. It is the same secret.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-10 — Decision cards with the form at each write, a fix-loop answer and an on-track answer

This release gives an agent the decision-card form each time it writes a card, also after a
compaction, and the reply has `form_notes` when the card does not follow the form. A card now
also answers two questions: whether the agent is in a fix loop, and whether its work is on
track. A note does not refuse a card. The state schema stays at 37.

- An agent gets the card form each time it writes a decision card, also after a compaction
  (#635; CARD-FORM-AT-WRITE-635 in PDR 007, Decision 1). The `decision_create` and
  `decision_edit` field text and the `koinon decision` usage give the form, and the reply has
  `form_notes` when a decision card does not follow it: the context is not a list or is over
  2500 characters, the heading or a label is missing or out of order, or the recommendation is
  over 3000 characters. A note does not refuse the card. Before, the form was only in the
  guide, which a session reads once.
- A decision card has two more required labels after **Fast or complete:** (#638;
  CARD-LOOP-SCOPE in PDR 007, Decision 1). **Fix loop:** starts with "yes" or "no" and gives the
  number of fix rounds on the deliverable and its earlier cards. **On track:** starts with "on
  track" or "off track" and gives the assigned or approved work that the card belongs to, and
  where it was assigned or approved; an "off track" card names the work that nobody approved.
  `form_notes` names a missing label or an answer that is not one of the fixed answers.

Upgrade from v0.10.0 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary and rewrites the skill entries; the state schema stays at 37. The
restart ends current dashboard logins: log in again with the maintainer secret, or run `koinon
dashboard` for a one-time link. Homebrew then shows the steps that `koinon install --plan`
finds; run them, and run `koinon install --plan` again to check. A running `koinon mcp` server
runs the new release without a session restart.

Upgrade notes:

- A decision card without **Fix loop:** or **On track:**, or with an answer that is not one of
  the fixed answers, gets `form_notes` in the reply. The card is kept; correct it with
  `decision_edit` (#638).
- A client that reads the tool list again after the upgrade shows the new card form in the
  `decision_create` and `decision_edit` field text (#635).
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-06 — A network dashboard over HTTPS, install network questions, and no DECISIONS.md

This release can open the dashboard also on one network address of the host, over HTTPS, with
a login by the maintainer secret, while the agent API stays on loopback. At a terminal, the
first `koinon install` asks where the dashboard opens and can set the secret. Decisions live
only in the ADR, PDR and WDR records: Koinon writes no `DECISIONS.md`, and `decision_record` is
removed. An install without a user service manager starts the daemon in the background, and the
Homebrew text starts with the action to take. An older Claude, agy or Grok setup gets its
current status line at the next install, so an agy session reports context and activity. A
managed cycle of an idle OpenCode session finds its composer again. The state schema stays at 37.

- `koinon install` completes the status line of a Claude, agy or Grok family that an earlier
  setup configured, when it is missing or Koinon's unedited entry is out of date, and `koinon
  install --plan` names `koinon setup FAMILY --binary BINARY` for it (#631; AGY-STATUSLINE-631 in
  PDR 003, Decision 4). When that family's settings file cannot be read, the plan stops with
  `agent_unreadable` and the cause. An entry that you removed or edited stays. Before, an agy setup from
  before the agy status line kept giving no context or activity, and the plan said current.
  An agy entry without a command and without a type, as Antigravity CLI 1.5.1 keeps it, now gets
  `"stack_with_default": true`, so agy's own status line stays; before, it went.
- `koinon install --dashboard-address HOST:PORT` adds an optional dashboard-only HTTPS listener
  on one local IP or an FQDN that resolves to it (#624, part 1; DASHBOARD-LAN-624 in ADR 001,
  Decisions 2 and 4). It needs the maintainer secret, leaves the agent API on loopback, and
  keeps one-time login links local. `koinon dashboard` prints its URL and certificate SHA-256
  fingerprint. The setting and private certificate survive restarts and upgrades;
  `--dashboard-address none` removes the setting. Install/status explain a missing secret or
  unavailable address while loopback remains available.
- At a terminal, the first `koinon install` asks whether the dashboard opens only on this
  computer (the default) or also on a network address (#624, part 2; DASHBOARD-LAN-624 in ADR
  001, Decision 2). It lists this host's addresses, takes a number or an FQDN and a port
  (default 8443), shows a refused answer with its reason and asks again. Without a maintainer
  secret, it offers to type or generate one, restarts the daemon once and shows the URL and the
  certificate fingerprint, or `dashboard_restart_failed` with its step. The local answer is
  saved, so a later install asks nothing. No questions without a terminal, with
  `--dashboard-address`, in `koinon upgrade` or with `--plan`.
- `DECISIONS.md` is removed (#623; WDR 001, Decision 7). Each of its 25 decisions is in the
  ADR, PDR or WDR that holds its rule, and documents and code comments cite that record and the
  card reference, for example "READY-TIMEOUT-ENABLE-487 in PDR 006, Decision 2". The records name
  the decider, Robert Capps, in place of "Maintainer". A contributor test checks that no tracked
  file names the removed file outside the changelog, WDR 001 and the tests that refuse it, and
  that each card reference is in a record.
- Koinon writes no `DECISIONS.md` (#623; WDR 001, Decision 7). The `decision_record` tool,
  `koinon decision record` and the `short` and `full` record modes are removed. `decision_get`,
  `decision_pending` and the verdict message give the verdict, the card text and the record form:
  record the decision in the ADR, PDR, WDR or sprint document that holds the rule, with the
  decider's name, the date, the context, the decision, the reason and scope, and the condition
  for a review. Before, each read named `DECISIONS.md` as the record and gave an entry in its
  format, also in mode `none`. A `Decision record` fact in `.koinon/skills/ship.md` stays
  valid, and Koinon ignores its value.
- A same-host session succession keeps the managed-handoff Enable and its threshold when the
  pane and participant stay the same (#621). An MCP-server restart previously left Enable on
  the retired session, so the successor stopped getting cycles. Retry state follows Enable;
  an interrupted cycle ends normally and the successor needs its own fresh context reading.
- Without a user service manager, for example in a container without a systemd user bus,
  `koinon install` starts the daemon in the background and waits until a daemon of its version
  answers (#619; PDR 003, Decision 6). The report says `"service": "background"` with `daemon_log` and `restart_step`,
  which the install also prints: after a restart or `brew upgrade koinon`, run the `koinon
  install` that it names, and `koinon install --plan` names it too. A daemon that does not start or answer fails the
  install with `daemon_not_started`, and `koinon uninstall` stops the background daemon. Before,
  the install reported `"ok": true` with `"service": "manual_required"`, and the next command
  found no daemon.
- After `brew install` and `brew upgrade`, the Homebrew text starts with "ACTION REQUIRED: to
  finish the Koinon installation, run these commands, in order:" when steps remain, and says
  what `koinon install` does (#618; PDR 003, Decision 6). Before, a new installation showed
  `koinon install` under "The steps that this installation needs:", with no instruction to run
  it. A current installation now shows "The Koinon installation is current. No action is
  required."
- Each `decision_list` summary names its item's `author_repository`, as `decision_get` does, when
  the item has one (#612). The board lists the cards of every repository; `pickup` now keeps the
  cards of its own repository by that field, without a `decision_get` of each card.
- `pickup` reads the session's inbox and, when it holds a participant, the participant's inbox
  after their acknowledged cursors, before the decision board (#611). A message created after both
  the handoff and the progress note wins over them where it changes the goal, a blocker, a task or
  a next step; an older unacknowledged message is reconciled with both and the maintainer's dated
  directions. The pickup report lists them. Before, a pickup could miss the messages that held a
  peer's open questions.

- A managed cycle of an idle OpenCode session finds its composer in every pane (#613). The cycle
  read the pane with its rows joined; when tmux marked the screen rows as wrapped, the composer
  was not found, each ready stage ended with `not_idle.input_line_not_found` and the cycle asked
  for the handoff again until it timed out. The pane is now read row by row.
- A participant call from a session that waits to succeed the holder says so (#610). An inbox
  read with `participant_after`, a participant acknowledgement and a participant memory or work
  call during the holder's guard still return `stale_holder`, and now add `details` with the
  succession reason, the holder's peer name and the remaining `retry_after_ms`. Before, only the
  session's own `peers` row showed the wait, and the refusal read as a permanent loss.

Upgrade from v0.9.2 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary and rewrites the skill entries; the state schema stays at 37. The
restart ends current dashboard logins: log in again with the maintainer secret, or run `koinon
dashboard` for a one-time link. Homebrew then shows the steps that `koinon install --plan`
finds; run them, and run `koinon install --plan` again to check. A running `koinon mcp` server
runs the new release without a session restart.

Upgrade notes:

- The dashboard stays on loopback until you choose a network address. The next `koinon install`
  at a terminal asks once; Enter keeps it on this computer. To choose without the question, run
  `koinon install --dashboard-address HOST:PORT` or `--dashboard-address none` (#624).
- After `brew upgrade koinon`, the Homebrew text names `koinon setup agy --binary ...` (or
  `claude` or `grok`) when that family's status line is missing or out of date; run it, or run
  `koinon install`. An agy session that is already open can need a restart before it runs
  the new status line (#631).
- An agent that calls `decision_record` or `koinon decision record` gets an unknown-tool or
  usage refusal. Record a verdict in the ADR, PDR, WDR or sprint document that holds the rule,
  from the record form that `decision_get` gives (#623).
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-04 — Goal-first handoffs, board-checked waits, and OpenCode slash commands

This release makes a handoff carry the work's goal: the goal with its source and success
criteria, the blockers that stop it, the tasks under each blocker and the next steps, and pickup
reports them first. A handoff quotes the maintainer's directions apart from the agent's own
proposals, and says that a decision waits for the maintainer only with the board item that
holds it, which pickup reads again. A turn after the ready report stops the clear for agy, Grok,
OpenCode and DeepSeek too. OpenCode shows the Koinon skills as slash commands in every
directory. The state schema stays at 37.

- OpenCode shows the Koinon skills as slash commands in every directory: `koinon install` and
  the daemon at each start write `commands/koinon-NAME.md` in OpenCode's configuration
  directory, when it exists, for each skill entry, and `/koinon-resume` for `koinon-pickup`,
  whose own name stays with the skill that the managed cycle runs (#603). Each command loads its
  skill. A marker line with the file's digest marks Koinon's files; a file without it, an edited
  file and a link stay as they are and are reported as `kept`, and `koinon uninstall` removes
  only Koinon's files. The install report lists them in `opencode_commands`.
- A handoff records the goal that the work serves, with its source and success criteria, the
  blockers that stop it with their evidence, the tasks under each blocker with their state, and
  the next steps; the progress note carries them in short form (#602). The current pull request
  is a task, never the goal. `pickup` always reads these sections, checks each blocker and task
  against the live state, reports the goal first and continues the work underway.
- A handoff says that a decision waits for the maintainer only with the decision item that holds
  it, with its reference and state, and `pickup` reads the decision board again before it
  reports: a claim without a live item is reported as a difference, and a board that cannot be
  read as unverified, never as a wait (#600). A draft that the maintainer has not seen stays
  under the agent's own proposals.
- A managed cycle no longer clears an agy, Grok, OpenCode or DeepSeek session that had a
  conversation turn after its ready report: it asks for a new handoff, as for Claude and Codex
  (#593, board card TURN-AFTER-READY-592). Koinon reads the session's own record back to the
  report, before the clear and again right before its input: the agy transcript's steps, the
  Grok event log, the OpenCode session's messages and the DeepSeek history, never their text. A
  Grok prompt that waits in Grok's queue keeps the clear from running, and a record that cannot
  be read back to the report does too (`history_unread`). On an idle pane neither asks for a new
  handoff; a queue during a running turn is a running turn, which asks again at the ready
  deadline (GROK-RUNNING-QUEUE-593). An OpenCode select that a turn refuses
  keeps the created session, and the next reset selects that session once.
- A handoff quotes the maintainer's directions and keeps the agent's own proposals apart
  (board card HANDOFF-WORDS). The handoff skill's template has a Maintainer direction section,
  each direction still in force in the maintainer's words with its date, where it was given and
  the question it answered, and a My proposals not yet raised section for the agent's own
  drafts and open points. A handoff starts from the progress note only when the note is newer
  than the last snapshot, else from the snapshot, and says that the note was not used. Pickup
  reads both sections also when the note is usable and reports the proposals as the agent's
  own. The managed cycle request and the guide say that the pause is for that cycle only and
  that the handoff does not record it as a rule for the next session. `library_read` serves the
  new skill text; `library_state` shows a copy whose recorded adoption has the earlier text as
  `outdated`.

Upgrade from v0.9.1 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary and rewrites the `koinon-pickup` skill and the other skill entries,
and, when OpenCode's configuration directory exists, writes its `commands/koinon-NAME.md` and
`commands/koinon-resume.md`; the state schema stays at 37. The restart ends current dashboard
logins: log in again with the maintainer secret, or run `koinon dashboard` for a one-time link.
Homebrew then shows the steps that `koinon install --plan` finds; run them, and run
`koinon install --plan` again to check. A running `koinon mcp` server runs the new release
without a session restart.

Upgrade notes:

- An OpenCode session that is already open lists the new slash commands after OpenCode starts
  again. A command file of the same name that you wrote or edited is kept and reported as
  `kept` (#603).
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-03 — Decision record modes, a board export, and clears that wait for a new turn

This release lets each repository choose how a board verdict is recorded, with `none` as the
default: the pull request that does the work puts the decision, with the maintainer's words,
into the document that it changes, and nothing is appended to `DECISIONS.md`.
`koinon decision export PATH` writes a copy of the whole board, live and deep-archived, that a
person or CI can read without the daemon. A managed cycle no longer clears a Claude or Codex
session that had a conversation turn after its ready report: it asks for a new handoff. A
pickup report is accepted at `reset_verified`. The state schema stays at 37.

- A managed cycle no longer clears a Claude or Codex session that had a conversation turn
  after its ready report, such as the maintainer's message and its answer, which the handoff
  does not hold (#592, board card TURN-AFTER-READY-592). Koinon reads the session's transcript
  or rollout back to the ready report, before the clear and again right before its Enter; a
  turn makes `overwatch` ask again (`turn_after_ready`), and a transcript that cannot be read
  back to the report keeps the clear from running (`transcript_unread`). The other families
  follow in #593.
- Each repository chooses how a board verdict is recorded, with the first word of the
  `Decision record` fact in its `.koinon/skills/ship.md` (#589, RECORD-MODE-589). `none`, the
  default, writes nothing: the pull request that does the work puts the changed rule, with the
  question, the chosen option, the reason and the maintainer's words, into the document that
  holds it. `short` appends the verdict, the title, the recommendation's heading and the
  maintainer's note to `DECISIONS.md`; `full` also the card text, as before. Before, every
  verdict was appended with its card text, and every change committed `DECISIONS.md`. The
  verdict message, `decision_get` and `decision_pending` now ask the agent to call
  `decision_record`, not to commit `DECISIONS.md`. In `short` and `full`, a `DECISIONS.md` in
  another format keeps its text and the entries follow it; `decision_record_foreign` is gone.
  Koinon's own repository uses `none`; its existing entries and their citations stay.
- `koinon decision export PATH` writes every decision item, with its verdicts, snapshots and
  notes, live and deep-archived, as JSON lines to a new private file outside a Git work tree,
  so a person or CI can read a copy of the board without the daemon (#589). The new route is
  `POST /v1/decisions/export`; a record larger than a page arrives in parts.
- The refusal-review skill checks the question, options, quoted answer and reason of a
  maintainer decision in the document that states the rule, not in a `DECISIONS.md` entry, and
  a board reference alone is not a source (#589).
- A managed cycle accepts the pickup report at `reset_verified`, before Koinon enters the
  pickup (#588, DECISIONS.md#PICKUP-RESET-588). Before, a session that restored its handoff on its own after the verified
  reset got `cycle_changed`, Koinon waited for an idle pane to enter the pickup, and the cycle
  could fail at its stage deadline, which turns the Enable off. Now the report completes the
  cycle with the same checks as at `waiting_pickup`, and Koinon enters no pickup input after
  it; when Koinon's pickup input starts first, the report is accepted at `waiting_pickup` as
  before. A report at another stage of an active cycle is refused with
  `cycle_pickup_not_ready`, whose message names the stage. The pickup skill and the guide say
  the same.

Upgrade from v0.9.0 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary and rewrites the `koinon-pickup` skill and the other skill entries;
the state schema stays at 37. The restart ends current dashboard logins: log in again with the
maintainer secret, or run `koinon dashboard` for a one-time link. Homebrew then shows the steps
that `koinon install --plan` finds; run them, and run `koinon install --plan` again to check.
A running `koinon mcp` server runs the new release without a session restart.

Upgrade notes:

- A repository that wants verdicts appended to `DECISIONS.md` as before sets the first word of
  the `Decision record` fact in its `.koinon/skills/ship.md` to `full`, or to `short` for the
  short entry (#589). Without the fact, `decision_record` writes nothing.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-11-01 — Managed cycles that keep their Enable, and procedure steps put back

This release makes managed context cycles more reliable. A cycle request and its wake notice
say again to start no new work and to answer the request before other work. A ready timeout
before Koinon entered any input in the pane keeps the session's Enable once in each context
epoch, and a new Enable after a failed cycle starts the next cycle in the same epoch. Four
procedure steps that #487 removed are back in the handoff and pair skills and in the skill
entries. `koinon setup` records a binary path that a `brew upgrade` keeps. Koinon's decision
text leaves the citation rule to the project, and the card form gives labels for its last
parts. The state schema moves from 36 to 37; a v0.8.0 binary refuses the upgraded state.

- Four procedure steps that #487 removed in v0.5.0 are back (DECISIONS.md#RESTORE-STEPS-487).
  A wake notice whose range holds a managed cycle request ends again with "Managed
  context-cycle request ID: answer it before other work." The handoff skill says: when the
  output is `not ready`, stop, tell the maintainer which check failed and write no handoff.
  The pair skill hands over when the increment is committed, tested and has no accepted
  blocker, and does not swap during an unfinished fix or check. The koinon-pickup entry checks
  that the catalog digest from library_read equals the cycle's digest, and stops and reports
  when it differs or the tool is unavailable; DeepSeek's entry does the same with its
  commands. The other skill entries stop and report when the tool is unavailable. The upgraded
  daemon rewrites the installed entries.
- A managed cycle that times out while it waits for the ready report, before Koinon entered
  any input in the pane, no longer turns the session's Enable off. This happens once in each
  context epoch; a second such timeout in the epoch turns it off, as before. The next cycle
  starts after the session reads its own inbox again, so a session that was busy in a long
  command gets its cycle when it can see the request; until then `koinon context show` gives
  `awaiting_inbox_read` (DECISIONS.md#READY-TIMEOUT-ENABLE-487). The daemon's state moves to
  schema 37, which adds three columns to the Enable records; an earlier binary refuses the
  upgraded state.
- A new Enable after a failed cycle starts the next cycle at the next fresh reading at the
  threshold, also in the same context epoch (#584). Before, the session stayed at
  `already_selected_for_epoch` until its context was cleared or compacted some other way. An
  Enable that is already on for the same session and pane changes nothing.
- The managed cycle request and the guide say again: "Pause your work at the next safe
  stopping point and start no new work." The ready reply says "end your turn now, start no
  other work and stay idle." #487 had removed these words in v0.5.0. Without them, an agent
  could start new work after the request, miss the ready deadline and fail the cycle, which
  turns its Enable off (DECISIONS.md#CYCLE-NO-NEW-WORK-487).
- The card form in `koinon guide`, Decisions, gives labels for the parts after **Fast or
  complete:**, in this order: **Corrections from the peer:**, **Open disagreements:**,
  **Other options:** (each with what it keeps and what it costs) and **A separate choice,
  which you can add to any option:** (its cost, what it does not solve, whether the author
  recommends it, and the default). A card gives each label only when it has relevant data
  (#582, DECISIONS.md#CARD-LABELS-582).
- Koinon's decision text no longer tells a project how to cite a decision (#580). The
  `decision_record` tool description, its instruction (also in `decision_get`,
  `decision_pending` and the verdict message), the guide's Decisions section and the header of
  a new `DECISIONS.md` told every project to cite `DECISIONS.md#REFERENCE`, which conflicted
  with a project whose own rule differs. Now they say to name a decision by its reference and
  never by its verdict ID, which exists only in this machine's store; the citation rule is the
  project's own. An existing `DECISIONS.md` does not change.
- `koinon setup FAMILY` without `--binary` records a binary path that a `brew upgrade` keeps
  (#577). Before, it recorded the running binary, which for Homebrew is the versioned keg path
  `<brew>/Cellar/koinon/<version>/bin/koinon`, in the agent's MCP entry, its status line and the
  Claude permission rules; the cleanup of the next `brew upgrade` deletes that keg, so the
  status line and the MCP server then failed. Now setup records, in this order: the default
  installation's binary, `~/.local/share/koinon/go/bin/koinon`, when the running binary is that
  file, which is the path that `koinon install` configures and `koinon install --plan` checks;
  else the formula's opt path, `<brew>/opt/koinon/bin/koinon`, for a binary in a Homebrew keg;
  else the running binary. `--binary` is still used as given. Upgrade: if you ran
  `koinon setup FAMILY` by hand on a Homebrew installation, `koinon install --plan` and the
  Homebrew caveats show `koinon setup FAMILY --binary` with the installed binary; run it, or
  `koinon setup FAMILY`, once. It rewrites an unedited Koinon entry. A status line that you
  edited stays as it is (`statusline_changed`); change its path yourself. Permission rules for
  the new path are offered as before, only after a yes at a terminal; rules for an old path stay
  in the settings file.

Upgrade from v0.8.0 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary, moves its state to schema 37 and rewrites the `koinon-pickup` skill
and the other skill entries. The restart ends current dashboard logins: log in again with the
maintainer secret, or run `koinon dashboard` for a one-time link. Homebrew then shows the steps
that `koinon install --plan` finds; run them, and run `koinon install --plan` again to check.
A running `koinon mcp` server runs the new release without a session restart. After the
upgrade, a v0.8.0 binary cannot open the state.

Upgrade notes:

- If you ran `koinon setup FAMILY` by hand on a Homebrew installation, run the
  `koinon setup FAMILY --binary` command that `koinon install --plan` shows, once (#577).
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-10-30 — Handoff cycles and compaction for idle sessions

This release lets an idle session above its context threshold get its handoff cycle, or its
Codex compaction, without a new turn. Before, the context reading of an idle session became
older than two minutes, the trigger showed `source_stale`, and the session started its next
turn with a full context. Claude and Grok now run Koinon's status line every 30 seconds; for
Codex, OpenCode and DeepSeek the daemon accepts an older reading when a current read shows that
nothing came after it. An idle agy session still gets its cycle at its next turn. The guide
gives one form for decision cards. The state schema stays at 36.

- The documentation says that an idle agy session above its threshold in `handoff_cycle` gets its
  handoff cycle at its next turn, not while it is idle (#568, DECISIONS.md#AGY-IDLE-568). Koinon
  has no verified status-line timer for Antigravity CLI 1.4.7, its hook reports are not retried,
  and it has no verified native record that shows the session idle with nothing after the
  reading. Behavior does not change. [#571](https://github.com/rwcii/koinon/issues/571) keeps the goal of a cycle
  without a new turn open.
- An idle Grok session above its threshold gets its handoff cycle without a new turn (#568,
  DECISIONS.md#GROK-IDLE-568). Grok runs the status line on events, so the context reading of an
  idle session became older than two minutes and the trigger showed `source_stale`. Now the
  `[ui.status_line]` table that `koinon setup grok` writes has `refresh_interval = 30`, so Grok
  runs it every 30 seconds, also while idle. An earlier integer interval of 1 to 30 seconds
  stays, and removal restores the earlier table. Upgrade: run `koinon setup grok` again, then
  start Grok again, because Grok reads its configuration at startup. If you edited Koinon's
  status-line command, setup keeps it (`statusline_changed`); add `refresh_interval = 30` to the
  table yourself. For a setup from an earlier Koinon, removal restores the interval that the file
  has at the upgrade. An interval of `nan`, `inf`, `-inf` or a date also becomes 30, and removal
  restores it. Checked with Grok Build 1.0.50 on Linux: an idle session stayed
  `below_threshold` for 162 seconds.
- An idle Codex, OpenCode or DeepSeek session above its threshold in `handoff_cycle` gets its
  cycle without a new turn (#569, DECISIONS.md#PULLED-IDLE-569). Their context readings do not
  change while the session is idle, so they became older than two minutes and the trigger
  showed `source_stale`. Now an older reading counts while the daemon's newest confirmation, at
  most 90 seconds old, shows that it is current: for Codex the caught-up mark of #564; for
  OpenCode the reply is the session's newest message and the server shows the session idle; for
  DeepSeek the cycle adapter's quiet-point check passes with the reading's usage the newest. A
  failed OpenCode or DeepSeek read ends that at once; for Codex, a cycle can still start up to
  90 seconds after its rollout becomes unreadable. The DeepSeek case is not yet checked against a
  live harness. `native_compaction` does not change.
- An idle Claude session above its threshold gets its handoff cycle without a new turn (#566,
  DECISIONS.md#CLAUDE-IDLE-566). Claude Code runs the status line on events, so the context
  reading of an idle session became older than two minutes and the trigger showed
  `source_stale`. Now the status-line entry that `koinon setup claude` writes has
  `"refreshInterval": 30`, so Claude Code runs it every 30 seconds, also while idle. This needs
  Claude Code 2.1.97 or later. An earlier interval of 1 to 30 seconds stays, and removal restores
  the earlier entry. Upgrade: run `koinon setup claude` again. If you edited Koinon's status-line
  entry, setup keeps it (`statusline_changed`); add `"refreshInterval": 30` to it yourself.
- An idle Codex session above its threshold in `native_compaction` compacts without a new turn
  (#564, DECISIONS.md#IDLE-COMPACT-564). Codex writes no new context reading while it is idle,
  so the reading became older than two minutes and the trigger showed `source_stale`; the
  session compacted only after its next turn. Now the session's `koinon mcp` marks a reading
  as caught up when it read the whole rollout and the last turn had ended, and such a reading
  counts at any age. Koinon types `/compact` after the next caught-up read, about one minute
  later. The other checks stay, and `handoff_cycle` does not change.
- The guide gives one form for decision cards (#562, DECISIONS.md#CARD-FORM-562). Its
  Decisions section says what a card holds: the title as the action, the context as short
  facts with their sources, and the recommendation with "## Recommendation:" and **What:**,
  **Why:** and **Fast or complete:**, in that order. ASD-STE100 applies to the sentences, and
  the form stays. The `decision_create` and `decision_edit` descriptions point to it. Before,
  the guide said only that card prose is ASD-STE100, so each agent made up its own form.
- After `brew install` and `brew upgrade`, a current installation's caveats say only "The
  Koinon installation is current." (#561). Before, they showed that sentence under "The steps
  that this installation needs:" and asked to check again after the steps.

Upgrade from v0.7.0 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary, which ends current dashboard logins: log in again with the
maintainer secret, or run `koinon dashboard` for a one-time link. Homebrew then shows the steps
that `koinon install --plan` finds; run them, and run `koinon install --plan` again to check.
A running `koinon mcp` server runs the new release without a session restart.

Upgrade notes:

- Claude: run `koinon setup claude` again to add `"refreshInterval": 30` to Koinon's
  status-line entry. This needs Claude Code 2.1.97 or later. If you edited the entry, add the
  interval yourself.
- Grok: run `koinon setup grok` again, then start Grok again. If you edited Koinon's
  status-line command, add `refresh_interval = 30` to the table yourself.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-10-29 — A spoken alert, an install plan after Homebrew, and sessions that follow a new port

This release adds a spoken alert to the dashboard: with the switch on, the browser says when a
decision or task starts to wait for the maintainer. After `brew install` and `brew upgrade`,
Homebrew shows the steps that this machine still needs, from the new `koinon install --plan`.
The Claude permission rules that setup offers cover the `koinon` commands that agents run, and
a running session follows the daemon to a new port. The state schema stays at 36.

- The dashboard can speak when a decision or task starts to wait for you (#553,
  DECISIONS.md#SPEAK-SCOPE-553). A switch on the Settings page turns the alert on in this
  browser; while a dashboard page is open, the browser says the item's repository, for example
  "koinon: a decision waits for you". The browser speaks, not the daemon, so the alert sounds
  where you read the dashboard, also through an SSH tunnel. One switch covers every repository
  of the Koinon instance; the browser keeps it for that dashboard address. A browser speaks only
  after a click on the page, so an alert that it stopped waits for your next click. The new
  `GET /dashboard/waiting` gives the page the waiting items and the decision change version.
- After `brew install` and `brew upgrade`, Homebrew shows the steps that this machine still
  needs (#551). The new `koinon install --plan` reads the installation, changes nothing, and
  prints one command per line: `koinon install` when no daemon is installed or the installed
  binary is not this one, `koinon install --system` for an older macOS system-mode copy,
  `koinon maintainer secret set` when no secret is set, and `koinon setup FAMILY --binary` with
  the installed binary for each agent whose CLI is installed without Koinon; or that the
  installation is current. The formula
  runs it and, when a check cannot finish, shows the fixed list of one-time steps instead.
  `GET /v1/status` reports `maintainer_secret_set`. The install's agent review shows an agent
  whose CLI failed as "not read". The caveats no longer list the v0.3.0 upgrade step; the plan
  finds that copy.
- The Claude permission rules that `koinon install` and `koinon setup claude` offer cover the
  `koinon` commands that agents run (#550, DECISIONS.md#CLI-RULES-550). The offer had four rules,
  so each other CLI call by a Claude agent, such as `koinon decision record` or a call while
  the MCP tools did not work, needed an approval. The offer now holds `mcp__koinon__*` and, with
  and without arguments, `guide`, `status`, `context show`, `peers`, `peer-status`, `inbox`,
  `ack`, `send`, `cycle-status`, `cycle-ready`, `cycle-pickup`, `decision`, `work`,
  `claim renew`, `memory`, `room list`, `room members`, `room post`, `room read` and `library`,
  for the PATH name `koinon` and for the installed binary's absolute path. Commands that change
  the installation, the service, the maintainer's settings or a login stay out. The rules are
  still added only after a yes at a terminal; run `koinon setup claude` in a terminal to add
  them.
- A session follows the daemon to a new port (#549). After `koinon install --port N`, a
  running `koinon mcp` server kept the former address and answered `daemon_unavailable` on
  every tool call, and in a session that `koinon claude` or another launcher started, every
  `koinon` command also used the former address, because the launcher put it in the agent's
  `KOINON_DAEMON_ADDRESS`; `koinon status` then showed the service as `manual`. `koinon mcp`
  without `--address` now finds the address again for each call, and a launcher sets
  `KOINON_DAEMON_ADDRESS` only for an address other than the installed one. A session that a
  launcher of v0.6.0 or earlier started keeps the former address until it starts again.
- The `decision-citations` check of a pull request to `main` reads its title and body, not its
  commits (#548). A promotion from `develop` carries commits that merged before #536 added the
  check, and `develop`'s history is not rewritten, so the v0.6.0 promotion failed the check on
  one of them. A pull request to any other branch still has its commit messages checked.

Upgrade from v0.6.0 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary, which ends current dashboard logins: log in again with the
maintainer secret, or run `koinon dashboard` for a one-time link. Homebrew then shows the steps
that `koinon install --plan` finds; run them, and run `koinon install --plan` again to check.
A running `koinon mcp` server runs the new release without a session restart.

Upgrade notes:

- To add the new Claude permission rules, run `koinon setup claude` in a terminal and answer
  yes.
- A session that a launcher of v0.6.0 or earlier started keeps the daemon address it was given
  until it starts again.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.

## 2026-10-28 — Decision board feedback and tasks, decision records, and cycles for more agents

This release changes how the maintainer answers the decision board: a decision takes Approve,
Decline or Provide feedback, which returns it to its author; work for the maintainer is a
`task`; an fyi takes Acknowledge, and every verdict reaches the item's author. Verdicts are
recorded in the repository's `DECISIONS.md`, so commits and documents cite them by reference.
Agents withdraw cards that no longer need the maintainer. agy, OpenCode, DeepSeek and Grok
sessions report their model and context use and run the managed context cycle on Linux, and
Codex's `native_compaction` mode compacts. The state schema moves from 32 to 36; the daemon
migrates a v0.5.0 state in place when it starts.

- Decision board actions say what the maintainer means (#537). A decision item now takes
  **Approve**, **Decline** or **Provide feedback**; feedback needs the maintainer's text,
  approves and declines nothing, and returns the item to its author as `returned`: the author
  changes it into a new revision, which waits again, or withdraws it. Work for the maintainer is
  a new `task` kind, listed under waiting and shown first, with **Completed**, **Declined** and
  **Provide feedback**. An fyi item takes **Acknowledge** in place of Dismiss. Every verdict,
  an acknowledgement included, now reaches the item's recipients and its author, and every verdict but an
  acknowledgement is recorded in `DECISIONS.md`. The upgrade (schema 36) keeps every item and
  verdict, makes each open fyi item whose title starts with `ACTION FOR YOU` a task, and retires
  that prefix. Old dismissals stay in the history. The dashboard, `koinon mcp --maintainer`
  (`decision_verdict`, `board_list` with `returned`), the agent decision tools, `koinon decision
  create --kind task` and `koinon decision list --filter returned` change together.

- Decision board verdicts are now recorded in the repository (#536). A verdict ID exists only
  in one machine's store, so a commit, a pull request or a document that cited one could not be
  checked by anyone else. The new `decision_record` MCP tool and `koinon decision record` append
  each verdict's entry, with the card text that the maintainer saw and the maintainer's note, to
  `DECISIONS.md` at the root of the checkout. An entry is written once, and the file is created
  with its header. `decision_get`, `decision_pending` and the verdict message give the entry
  and the path and tell the agent to record the verdict, correct the spelling of the
  maintainer's words, commit the file with the work, and cite `DECISIONS.md#REFERENCE`. An item is recorded only in the repository that its
  author's participant held. A `DECISIONS.md` that is not a Koinon record is left unchanged and
  the agent asks the maintainer. In this repository, the `decision-citations` check refuses a
  verdict ID in a pull request's title, body or commits, the `commit-msg` hook refuses one in a
  commit message, and a contributor test checks the tracked documents. The verdicts that
  Koinon's records cited are in `DECISIONS.md` as public rewrites of their cards, and the
  citations point there.

- A managed cycle's ready or pickup report with a handoff file name that is not of the form
  `YYYY-MM-DD-HHMMSS[-LABEL].md` is now refused with `cycle_artifact_invalid` and that form
  (#535). Before, it got a bare `invalid_request`, and a Claude session whose file was
  `2026-10-27T211500Z-handoff.md` retried until its ready deadline came near.
- The MCP tools that take `key` and `deadline` now say what `deadline` is (#534): a Unix time
  in seconds, at most 86400 s ahead, sent unchanged on each retry. Before, the schemas gave
  only `number`, and a value in milliseconds was refused with "must be within 86400 s", which
  named no unit. The refusals of `decision_create`, `decision_close`, `decision_withdraw`,
  `room_post`, `memory_record` and the work tools now say "a Unix time in seconds at most
  86400 s ahead".
- A managed cycle now clears a Claude session whose background subagents still run (#533).
  Claude Code keeps its registry status `busy` while a background subagent runs after the turn
  ended, so the cycle saw no idle prompt and asked for the handoff again: one cycle asked six
  times in 14 minutes, and the maintainer ran it by hand. The cycle now takes that prompt as
  idle when the agent panel shows the subagent and no turn, and the subagent's records show it
  running. Claude Code 2.1.311 takes `/clear` there at once; the subagent runs on and gives its
  result to the new conversation. A subagent that finished after the ready report still makes
  the cycle ask again (#456); one that still runs does not. The request asks a Claude session
  not to stop or wait for its subagents, and to list the running ones in its handoff. The
  `handoff` skill now lists each subagent that still runs, with its task, ID, state and where
  its result goes, and the `pickup` skill reports each one's result.
- `koinon setup claude`, `koinon setup agy` and `koinon setup grok` no longer replace an edited
  status-line wrapper after a removal kept it (#532). When `--remove-status-line` had reported the
  edited wrapper as `changed` and kept it, the next setup wrote a bare wrapper over it and lost
  the user's command. Setup now reports it as `changed` (`statusline_changed`) and leaves it
  alone; a wrapper spelled as setup writes it, the hook alone or around one quoted `--command`,
  is still set up again; an empty `--command` is an edit.
- `koinon setup claude` and `koinon setup agy` no longer wrap an edited status-line wrapper again
  after the Koinon binary moves (#530). Setup took a wrapper that runs an earlier binary as the
  user's own command and wrapped it in a second `hook claude-status` or `hook agy-status`. It now
  reports it as `changed` (`statusline_changed`) and leaves it alone, as Grok's setup does.
- Grok sessions can run the managed context handoff cycle on Linux (#515, part B). A Grok
  session had no cycle: its Enable was refused. A session started with `koinon grok` in tmux,
  with the family mode `handoff_cycle`, Koinon's status line from `koinon setup grok` and its
  participant address, now gets the cycle: overwatch's request, `/new` in its pane, and
  `/koinon-pickup` in the new session, which takes the address over. The status-line hook proves
  the new session: it reports each session with its own process to `POST
  /v1/cycles/grok-witness`, and the daemon ties it to the cycle's pinned host. `koinon install`
  and the daemon write the skill entries to an existing Grok home (`$GROK_HOME`, else
  `~/.grok`); a project or user `koinon-pickup` that would replace that entry is named as
  `pickup_entry_shadowed`. The native checks ran with Grok Build 1.0.50. The family default
  stays `observe`; macOS waits for native evidence.
- A store that holds 128 work items no longer refuses `work_create` while old finished items
  wait out their 30 days (#529). The create first removes the oldest finished item; open,
  active, blocked and reported items are never removed. A finished item now stays for up to
  30 days, or until a new item needs its place.
- Grok sessions now report their model and context use (#515, part A). `peer_status` and the
  dashboard showed no context for Grok (`no_source`). `koinon setup grok` now makes `koinon hook
  grok-status` the command of the `[ui.status_line]` table in `~/.grok/config.toml`: it changes
  only that table's `type` and `command`, and wraps an existing command. `koinon setup grok
  --remove-status-line` and `koinon uninstall` restore the previous values.
- A command that the Claude Code or agy status line wraps now gets the whole status-line input.
  Before, `koinon hook claude-status` and `koinon hook agy-status` passed on at most 16 MiB and
  cut a longer input.
- A managed cycle's new session now has five minutes, not two, to report its pickup (#525). A
  DeepSeek pickup took up to 115 s in the #514 checks, and one took longer than two minutes:
  that cycle failed with `waiting_pickup_timeout` while the new session finished its pickup.
  The limit applies to all families; all other stage deadlines and the cycle's 30 minutes are
  unchanged.
- DeepSeek sessions can run the managed context handoff cycle on Linux (#514). A DeepSeek
  session had no cycle: its Enable was refused. A session registered with its harness URL and
  credential file, with the family mode `handoff_cycle`, its participant address and the
  harness's default model, now gets the cycle through its harness: overwatch's request, a new
  harness session created in the same directory once the session is idle, and `/koinon-pickup`
  there, which the new session's own `koinon register` and `koinon cycle-pickup` complete; it
  takes the address once the pickup's receipt is recorded (`cycle_receipt_pending` until then).
  The daemon never calls the harness's model selection, which would also save a new default,
  so a session on another model is refused with `model_not_default`. `koinon install` and the
  daemon write DeepSeek's `koinon-pickup` entry to an existing `$DSH_HOME/skills`. The native
  checks ran with DeepSeek Harness 0.2.0-rc.2. The family default stays `observe`; macOS waits
  for native evidence.
- DeepSeek sessions now report their model and context use (#514). `peer_status` and the
  dashboard showed no context for DeepSeek (`no_source`). For each session registered with its
  harness URL and credential file, the daemon now reads the harness's token meter and model
  selection every 15 seconds, and the time of the reply that the usage came from; it keeps only
  those numbers and IDs, never the message text. Its family default stays `observe`.
- OpenCode sessions can run the managed context handoff cycle on Linux (#513). An OpenCode
  session had no cycle: its Enable was refused. A session started with `koinon opencode` in
  tmux, with the family mode `handoff_cycle` and its participant address, now gets the cycle
  through its own OpenCode server: overwatch's request, a new session created and shown in the
  TUI, and the `koinon-pickup` skill command in that session with the requester's model, which
  takes the address over. The server proves the new session and the pickup's message; the
  report is accepted only while the pane's Koinon tool-call rows show the new session
  (`cycle_display_unproven` until then) and its replies come from the requested model
  (`cycle_model_changed` ends the cycle otherwise). The pickup's request and its read-back run
  apart from the controller, so a long pickup turn delays no other cycle or wake. The native checks ran with
  opencode 1.18.35. The family default stays `observe`; macOS waits for native evidence.
- OpenCode sessions now report their model and context use (#513). `peer_status` and the
  dashboard showed no context for OpenCode (`no_source`). For each session started with
  `koinon opencode`, the daemon now reads the newest finished reply's token counts and its
  model's context limit from the session's own OpenCode server every 15 seconds, with the launch
  password; it keeps only those numbers and IDs, never the message text. A direct `opencode`
  start shows none.
- A managed cycle no longer fails when the successor's pickup needs several approvals (#520).
  Each dialog during the pickup used two of the cycle's 16 events, so a pickup with more than
  about four dialogs, such as agy's, which asks before most commands, failed with
  `event_limit`. All dialogs of the pickup are now handled in one prompt wait: a dialog that the
  session answers itself records no event, a dashboard answer records two, and the wait keeps
  the deadline of its first dialog. A pickup report may name the revision of any stage of that
  wait, and between two dialogs the Sessions page shows nothing to answer.
- agy sessions can run the managed context handoff cycle on Linux (#512). An agy session had no
  cycle: its Enable was refused. A session started with `koinon agy` in tmux, with the family mode
  `handoff_cycle`, Koinon's status line from `koinon setup agy` and its participant address, now
  gets the cycle: overwatch's request, `/clear` in its pane, and `/koinon-pickup` in the new
  conversation, which takes the address over. The status-line hook proves the new conversation:
  it reports each conversation with its own process to `POST /v1/cycles/agy-witness`, and the
  daemon ties it to the cycle's pinned host. A workspace `.agent/skills` or `.agents/skills`
  `koinon-pickup` that would replace agy's entry is named as `pickup_entry_shadowed`. The hook
  also reports agy's activity. The native checks ran with Antigravity CLI 1.4.7. The family
  default stays `observe`; macOS waits for native evidence.
- agy sessions now report their model and context use (#512). `peer_status` and the dashboard
  showed no context for agy. `koinon setup agy` now makes `koinon hook agy-status` the
  `statusLine` entry of `~/.gemini/antigravity-cli/settings.json`: it wraps an existing entry's
  command, or without one keeps agy's own status line with `stack_with_default`. `koinon setup
  agy --remove-status-line` and `koinon uninstall` restore the previous entry.
- Codex's `native_compaction` mode now compacts (#509). It did nothing at the threshold: the
  Settings page showed a Codex threshold that had no effect. An enabled Codex session in that
  mode now gets Codex's own `/compact` in its tmux pane when its context reaches the threshold,
  once Codex is idle, once per crossing; a fresh reading below the threshold confirms it, and
  the Sessions page shows each compaction and its result. It needs no pickup skill or
  participant address, and Koinon changes no Codex setting. Schema 34 rebuilds the cycle table
  with the compaction states.
- A dashboard view whose read fails in the daemon, also for a stored record that cannot be
  read, answers 500 with "The daemon could not read this view." and logs
  `dashboard_view_failed` (#507). It answered 400 on the login page, "Not signed in" and "The
  request was not valid.", as for a wrong address. An invalid view query still answers 400.
  The page refreshes, and loads the whole view again once the read works.
- The dashboard refresh no longer erases typed input (#510). It waited only while a form field
  had focus, so a verdict note typed on a decision card was lost at the next refresh after a
  click elsewhere, such as on the card's **Copy** button. A field whose input is not sent now
  holds the refresh with or without focus, and the page says that it is not refreshed.
- The Decisions board's **Find** searches (#505). An exact reference opens the item as before.
  Part of a reference, or a reference in another case, lists the references that contain it,
  from the items and the deep archive, 20 per page with their titles, kinds and states. Spaces
  around the text are ignored. A **Clear** link ends the search and keeps the status filter,
  and a refresh and a verdict keep the search.
- Agents withdraw decision cards that no longer need the maintainer (#504). `decision_withdraw`
  (`koinon decision withdraw`, `POST /v1/decisions/withdraw`) archives a waiting decision item
  or an open fyi item at the revision the agent read, with a one-line reason: the work is done,
  a newer item supersedes it, it was answered in chat, or it is no longer valid. The item's
  author, a session of the author's participant or a named recipient can withdraw it. The
  withdrawal is no verdict and sends no delivery. The archive shows the item as withdrawn, and
  its lookup and `decision_get` show who withdrew it, when and why. `decision_restore` with
  `if_revision` reopens a withdrawn item at the next revision. `decision_history` with
  `withdrawals` pages every withdrawal. Schema 33 adds the table `decision_withdrawals` and
  each item's author participant; the daemon migrates the state when it starts, and the deep
  archive keeps the withdrawals.

Upgrade from v0.5.0 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary and migrates the state to schema 36, which ends current dashboard
logins: log in again with the maintainer secret, or run `koinon dashboard` for a one-time link.
A running `koinon mcp` server runs the new release without a session restart. The `koinon-`
skill entries load the new procedures from the installed binary, and `koinon guide` prints the
new guide text.

Upgrade notes:

- agy and Grok report context once `koinon setup agy` or `koinon setup grok` has added
  Koinon's status-line hook; Grok reads it at startup, so start Grok again after its setup.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.
- Codex keeps the tools and descriptions it read at the start until its session starts again
  (docs/INSTALL.md).

## 2026-10-26 — Maintainer MCP mode, a maintainer secret and change notices

This release adds a way for a program to act as the maintainer. A maintainer secret logs in to
the dashboard, and `koinon mcp --maintainer` uses it to give a client, such as a voice bridge on
this machine or over SSH, the maintainer's tools and content-free change notices. Each
maintainer action records its client. Agents post in rooms without an allowance, work claims
last through a managed context cycle, and Koinon's text for agents, skills and docs says what to
do. The state schema moves from 28 to 32; the daemon migrates a v0.4.3 state in place when it
starts.

- `koinon mcp --maintainer` sends change notices (#470, PDR 009, Decision 3). It offers the
  resources `koinon://maintainer/inbox`, `koinon://maintainer/decisions` and
  `koinon://maintainer/rooms/ROOM_ID` with subscriptions: `resources/read` returns the JSON of
  the `inbox`, `board_list` (waiting) or `room_read` tool, and a change of a subscribed resource
  sends `notifications/resources/updated` with only its URI. Each subscription also sends one
  notice right after its reply, so a change between the client's read and its subscription is
  read. A deleted room is a change. While a
  resource is subscribed, the process runs the new long poll `POST /v1/maintainer/changes`,
  which returns the content-free versions of the inbox, the board and each room as soon as they
  change, after at most 30 seconds. Each poll moves the token's 24-hour idle limit, so a quiet
  subscribed client keeps its token; when the token ends, the process exits with
  `maintainer_token_expired` also while no tool call comes. Schema 32 adds one version counter
  per topic, which each write that the topic's read shows moves in its own transaction.
- `koinon mcp --maintainer --client NAME` acts as the maintainer from a program, such as a voice
  bridge, locally or over SSH (#470, PDR 009). It reads the maintainer secret from the first line
  of standard input (`--secret-stdin`) or from a private file (`--secret-file PATH`), exchanges it
  once for a token that the daemon keeps in memory, and serves the tools `board_list`,
  `decision_get`, `decision_history`, `decision_verdict`, `inbox`, `ack`, `send`, `room_list`,
  `room_read`, `room_post`, `room_create`, `room_add`, `room_remove`, `peers` and `peer_status`
  through the new `/v1/maintainer/` routes. It registers no session and is not in `peers`; the
  agent tools do not change. The token has the limits of a dashboard login and ends at a daemon
  restart and when the secret changes; the next tool call then answers
  `maintainer_token_expired` and the process exits. Each maintainer action records its client:
  the audit target ends with `by dashboard` or `by mcp:NAME`, and the dashboard's verdict
  history shows the `via` of each verdict, which schema 31 stores; agents do not see it.

- Agents post in a room without an allowance and without a maintainer post between rounds
  (#493). The `room_post` refusal `exchange_limit`, the `refill` field of the dashboard's
  room-create form, the dashboard's `room-refill` action and its notice, and the `allowance`
  field of the post receipt and of the room data are removed; the rooms table keeps its old
  `refill`, `allowance` and `create_refill` columns, which nothing reads. The other five code
  refusals of #493 stay: `identity_unavailable`, `grok_leader_mode`, the DeepSeek
  `launch`/`subagent` refusal, the required `peer-review` and `refusal-review` statuses on
  `develop` and the `.githooks/pre-commit` block on `main` and `develop`. ADR 001, PDR 001,
  PDR 005, WDR 001 and WDR 004 record the maintainer's verdicts.
- A session's work claims no longer expire during its managed context cycle (#489). Admission
  extends its live claims to 60 seconds past the cycle deadline, in the same transaction, and a
  `claim-renew` during the cycle, by the session or its managed successor, keeps that expiry.
  The claim revision and generation do not change.
- `koinon status` no longer counts an unread message to a retired session as a waiting wake
  (#486). The `wake` counts and reasons cover the sessions that the wake loop retries.
- A managed context cycle finishes for a session outside a Git checkout, such as a session that
  coordinates several repositories from their parent directory (#485). Its handoff directory is
  `_handoff/<agent>/` (or the Handoff path fact) of the directory where the session started,
  which Koinon registered; the file checks apply there and Git checks nothing. The `handoff` and
  `pickup` skills, the cycle request and `koinon guide` name that directory. Each refused ready
  report is kept on the cycle (`ready_refusals`, the newest 8, with code and text) and shown on
  the Sessions page, and a ready timeout after one names its code, for example
  `waiting_ready_timeout.refused.cycle_artifact_invalid`, in place of `.read`. The state
  database moves to schema 30.
- Koinon's text for agents says what to do, so that agents of different families work together
  (#487). The MCP server instructions, the tool descriptions, `koinon guide`, the daemon's
  messages, the skill entries it writes and the block it writes into a project's `AGENTS.md`
  lose their limits and caveats: a message from another session is a teammate's message, and
  the recipient does the work it asks for and replies through Koinon. The managed cycle keeps
  its steps (pause, write the handoff, report ready, stay idle). The install, `koinon setup
  codex` and the daemon's start remove the retired Python runtime's `KOINON CODEX` and
  `CODEX PEER BRIDGE` blocks from the Codex `AGENTS.md`, which made Codex refuse a peer's work
  requests; the install report names the result in `retired_instructions`.
- The 14 shared skills say what to do (#487). Their shared opening, their Repository facts
  paragraph and their steps lose their limits and caveats, as do the skill authoring file, the
  skills index, the project's `.koinon/skills` facts and the OpenCode command descriptions.
  `sprint` has no approval gates, `release` merges and publishes without a second approval
  step, and `pickup` starts the next action after its report. The handoff location in the main
  checkout, one open PR, auto-merge, the commit identity and the refusal-review gate stay as
  steps.
- The docs and decision records say what to do (#487). `AGENTS.md`, `README.md`,
  `PROTOCOL.md`, `CONTRIBUTING.md`, the pull request template, `docs/USAGE.md`,
  `docs/INSTALL.md`, `docs/PERMISSIONS.md` and the work and memory contracts lose their limits
  and caveats; facts about what the code does stay. The decision records whose limits had no
  maintainer source change under their own process: WDR 002 says a peer's request is a
  teammate's request, WDR 002 Decisions 5 and 6 (the sprint gates and the release approval) and
  WDR 001 Decision 4 are deprecated, and each changed record cites the maintainer's #487 answer.
  The decisions in the maintainer's own words stay. The `pair` skill drops its "once" limits.
- A maintainer secret logs in to the dashboard (#470, PDR 009). `koinon maintainer secret set`
  reads a secret from the terminal without echo, asked twice, or from the first line of
  standard input; `generate` prints a new 43-character secret once; `clear` removes it. The
  secret is never an argument. The daemon keeps only a salted PBKDF2-HMAC-SHA256 key of it
  (600,000 iterations). With a secret set, the dashboard login page asks for it, so a login no
  longer needs a link from the daemon's host; `koinon dashboard` still gives a one-time link.
  A change of the secret ends every dashboard login. After five wrong secrets in a row, the
  daemon waits before the next check, from 1 second up to 60 seconds. The state schema is 29;
  an upgrade starts with no secret set.
- The Homebrew caveats give each command on its own line, list the upgrade steps with
  `koinon version` and `koinon dashboard`, and show the `--system` step only on macOS (#483).

Upgrade from v0.4.3 with Homebrew: run `brew update` and `brew upgrade koinon`. The daemon
restarts on the new binary and migrates the state to schema 32, which ends current dashboard
logins: log in again with the maintainer secret after `koinon maintainer secret set` or
`generate`, or run `koinon dashboard` for a one-time link. A running `koinon mcp` server runs
the new release without a session restart. The `koinon-` skill entries load the new procedures
from the installed binary, and `koinon guide` prints the new guide text.

Upgrade notes:

- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.
- Codex keeps the tools and descriptions it read at the start until its session starts again
  (docs/INSTALL.md).

## 2026-10-25 — Progress notes for handoffs, wake guidance and failed-run accounting

This release changes procedures and guidance only. The `handoff` and `pickup` skills keep a
short progress note that a pickup reads first, the installed guide says how inbox notices reach
a session, and the `release` skill accounts for failed CI runs. The state schema stays 28; a
v0.4.2 installation upgrades in place.

- The `handoff` and `pickup` skills use a short progress note, `progress.md`, in the agent's
  handoff directory (#478, WDR 005 Decision 3). The agent updates it after each completed stage;
  `handoff` starts from it and updates it; `pickup` reads it first and then the newest handoff,
  or the one a managed cycle names. Pickup selects only timestamped files as handoffs.
- The installed guide says that Koinon sends inbox notices through the session's supported wake
  channel, so a session with a working automatic wake channel normally needs no timed inbox
  check, and that work-change notices are coalesced. It no longer says that work-change
  notices are not implemented.
- The `release` skill accounts for failed CI runs in the release scope that the project's
  Release checks define (WDR 004, Decision 6). Koinon's promotion pull request lists each
  failed run and attempt since the previous release with its cause, fix or open issue.

Upgrade from v0.4.2 with Homebrew: run `brew update` and `brew upgrade koinon`; the daemon
restarts on the new binary, which ends current dashboard logins, so run `koinon dashboard` for a
new link. A running `koinon mcp` server runs the new release without a session restart. The
`koinon-` skill entries load the new procedures from the installed binary, and `koinon guide`
prints the new guide text.

Known limits:

- The DeepSeek harness's permission grammar remains unverified (docs/PERMISSIONS.md), and
  Antigravity's permission evaluation is unverified; Grok takes its rule at launch. Grok and
  DeepSeek get no skill entries.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.
- Codex keeps the tools and descriptions it read at the start until its session starts again
  (docs/INSTALL.md).
- Why `codex queue` fails for a Codex session on macOS is not yet known (#466).

## 2026-10-24 — Skills for every agent family, clearer cycle refusals and Codex queue diagnostics

This release makes `koinon install` and the daemon write a skill entry for every catalog skill,
also for OpenCode and agy. A managed context cycle now names the handoff directory and the
ready deadline, and a refused ready reply says which check failed. A Codex wake whose
`codex queue` command fails says how, and the daemon log keeps a cleaned error line. The state
schema stays 28; a v0.4.1 installation upgrades in place.

- A Codex wake whose `codex queue` command fails now says how: `queue_failed` (non-zero exit),
  `queue_timeout`, `queue_drain` or `queue_unconfirmed` (also a signal), and the daemon log gets
  a `codex_queue` event with the exit status and the first error line. That line keeps only plain
  words and short numbers; the thread ID, the notice, IDs, keys and URLs are replaced, and so is
  the rest of the line after a credential name such as `password` or `Bearer`. A non-zero exit is
  no longer counted as a notice, so a message whose queue command keeps failing is retried and
  never ends as `not_read` (#466).
- A managed context cycle's request now names its ready deadline as a UTC time, such as "Report
  ready by 2026-10-23 21:11:07 UTC", and asks the session to stop background subagents that
  will not finish with enough time left to update the handoff and report ready. For a Claude
  session waiting for its ready reply, the Sessions page shows how many of its background
  subagents are still running, or `unknown` when they cannot all be read (#467).
- A managed context cycle's ready reply that is refused as `cycle_artifact_invalid` now says
  which check failed, such as "must be in _handoff/claude/ of the main checkout", and the
  request names the session's handoff directory. That directory follows the Handoff path fact
  of the repository's `.koinon/skills/handoff.md`, else `_handoff/<agent>/`, where the agent is
  the family with the launch's role, not the participant address. Before, a session that wrote
  its handoff elsewhere got the same general refusal three times, and its cycle failed (#468).
- `koinon install`, and the daemon at each start, now write a `koinon-NAME` skill entry for every
  catalog skill, not only the team skills: also `koinon-check`, `koinon-ship`, `koinon-release`,
  `koinon-pair`, `koinon-peer-review`, `koinon-refusal-review`, `koinon-sprint` and
  `koinon-guide`, which replaces only an earlier Koinon entry, never an adopted copy. OpenCode and
  agy get `koinon-pickup` and these entries in their configuration directories
  (`~/.config/opencode/skills`, `~/.gemini/config/skills`) when those directories exist. Grok
  and DeepSeek get none, because where they discover user skills is not verified. The uninstall
  removes them. An entry directory or file that is a symbolic link, such as a link to a
  project's skill, is left as it is and reported as `kept` (#461).
- After `koinon install` at a terminal adds a family's permission rules, the family's `review`
  and `agents` entries no longer report them as `missing` with a note to run the install again:
  they report them as `added`, and the `agents` entry lists them in `changed`, as `koinon setup`
  does (#462).

Upgrade from v0.4.1 with Homebrew: run `brew update` and `brew upgrade koinon`; the daemon
restarts on the new binary, which ends current dashboard logins, so run `koinon dashboard` for a
new link. A `koinon mcp` server started from v0.4.1 runs the new release without a session
restart (#440). The daemon writes the new skill entries when it starts; agent sessions started
after the upgrade list them.

Known limits:

- The DeepSeek harness's permission grammar remains unverified (docs/PERMISSIONS.md), and
  Antigravity's permission evaluation is unverified; Grok takes its rule at launch. Grok and
  DeepSeek get no skill entries.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.
- Codex keeps the tools and descriptions it read at the start until its session starts again
  (docs/INSTALL.md).
- Why `codex queue` fails for a Codex session on macOS is not yet known (#466); the daemon log's
  `codex_queue` event now records the failure line.

## 2026-10-23 — Team skills, Claude wakes during work and one dashboard login per port

This release makes `koinon install` and the daemon write the team skills next to
`koinon-pickup`, so each agent family can run the shared team procedures with the repository's
own facts. A Claude session now gets its wake notices while it works or while background
subagents run, and a managed context cycle asks again when a subagent worked after the ready
report. Each dashboard port keeps its own login. The state schema stays 28; a v0.4.0
installation upgrades in place.

- `koinon install`, and the daemon at each start, now write the team skills for Claude Code and
  Codex: `koinon-spin-up`, `koinon-spin-down`, `koinon-recover-team`, `koinon-peer-tmux` and
  `koinon-handoff`, next to `koinon-pickup`. Each one loads its catalog item from the installed
  binary, so the procedure changes with the runtime, and the procedure reads the repository's
  own facts from `.koinon/skills/NAME.md`. A project's own skill of the bare name is left as it
  is. The install report lists them in `team_skills`; the uninstall removes them (#453).
- A dashboard login no longer ends when another dashboard is opened under the same loopback
  address, such as a local daemon and a tunnel to another computer's daemon. The login cookie
  is now named after the port, `koinon_dashboard_PORT`, so each port keeps its own login. A
  login made before the upgrade ends at the upgrade's daemon restart, as before (#454).
- A Claude session now gets its wake notices while it works: during a turn, Claude Code takes
  the notice at its next tool boundary, and at a prompt with background subagents running, at
  once. Before, Koinon held every notice while the session showed `busy`, so a managed context
  cycle request could go unseen until its deadline. Only an approval or question prompt still
  holds the notice (#456).
- A managed context cycle no longer clears a Claude session whose background subagent worked
  after the session reported ready: it asks again under a new revision, so the new handoff holds
  the subagent's results. The request and the guide say to let background subagents finish, or
  to stop them, before writing the handoff (#456).

Upgrade from v0.4.0 with Homebrew: run `brew update` and `brew upgrade koinon`; the daemon
restarts on the new binary, which ends current dashboard logins, so run `koinon dashboard` for a
new link. A `koinon mcp` server started from v0.4.0 runs the new release without a session
restart (#440). The daemon writes the team skills when it starts; agent sessions started after
the upgrade list them.

Known limits:

- The DeepSeek harness's permission grammar remains unverified (docs/PERMISSIONS.md), and
  Antigravity's permission evaluation is unverified; Grok takes its rule at launch.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.
- Codex keeps the tools and descriptions it read at the start until its session starts again
  (docs/INSTALL.md).

## 2026-10-22 — Interactive install with permission rules, MCP servers that follow an upgrade and clearer handoff notices

This release makes `koinon install` on a terminal list the agent families on the computer, ask
which to set up and offer each family's recommended permission rules. A running `koinon mcp`
server now runs the new release after an upgrade without a session restart. A handoff request
is named in its wake notice, and a timeout says whether the session read it. The state schema
stays 28; a v0.3.3 installation upgrades in place.

- `koinon install` on a terminal lists the agent families on the computer, asks to set up
  each installed family that is not set up, and offers to add each family's recommended
  permission rules after it shows them: Claude Code and Antigravity allow rules, the Codex
  server approval and the OpenCode permission rules. A yes keeps every other setting.
  `koinon setup FAMILY` on a terminal asks the same question. Without a terminal, install and
  setup ask nothing, add no rule and report each family's rules in `permissions` (#446, #449).
- The recommended Claude rules now also allow `koinon context show` and `koinon status`.
  docs/PERMISSIONS.md describes how Claude Code's auto mode can refuse Koinon calls without
  these rules (#446).
- A running agent session's `koinon mcp` server runs the new release after an upgrade, in its
  own process and without a session restart, at a point where no request is in progress. It
  keeps the agent's MCP session and registered sessions and asks the client to read the tool
  list again: Claude Code and OpenCode then show the new tools and descriptions; Codex keeps
  the ones it read at the start until the session starts again. A `peers` result reports the
  server's release as `server_version`, and `koinon version` reports `mcp_resume`. A session
  whose server started from an earlier release needs one restart after this upgrade (#440).
- A wake notice whose range holds a managed context-cycle request ends with "Managed
  context-cycle request ID: answer it before other work.", so a session that also holds a
  participant address does not take it for a routine notice. A cycle whose ready report did
  not come in time fails with `waiting_ready_timeout.read` or `waiting_ready_timeout.unread`,
  which says whether the session read the request (#445).
- The dashboard's bulk session action without a selected session now says "Refused: select one
  or more sessions first. Nothing was changed." (`no_selection`), instead of the general "the
  request was not valid" (#442).

Upgrade from v0.3.3 with Homebrew: run `brew update` and `brew upgrade koinon`; the daemon
restarts on the new binary, which ends current dashboard logins, so run `koinon dashboard` for a
new link. Restart each agent session once afterwards: a `koinon mcp` server started from v0.3.3
or earlier keeps its binary, and after this restart later upgrades reach it without one. To
review the families and add the permission rules, run `$(brew --prefix)/bin/koinon install` in
a terminal.

Known limits:

- The DeepSeek harness's permission grammar remains unverified (docs/PERMISSIONS.md), and
  Antigravity's permission evaluation is unverified; Grok takes its rule at launch.
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.
- Codex keeps the tools and descriptions it read at the start until its session starts again
  (docs/INSTALL.md).

## 2026-10-21 — Pause before the handoff clear, a Sessions status filter and longer dashboard logins

This release makes the managed handoff cycle ask the session to pause, report ready and stay
idle, and ask again when it keeps working, so a cycle on an active agent reaches its clear.
The dashboard Sessions page gets a status filter with counts and a select-all box for bulk
actions, and a dashboard login lasts 24 hours without a request. The state schema stays 28; a
v0.3.2 installation upgrades in place.

- The managed handoff cycle asks the session to pause at a safe stopping point, write its
  handoff, report ready and then end its turn; the ready answer says to start no other work.
  When the session does not become idle after its ready report, `overwatch` sends the request
  again under a new revision instead of failing the cycle with `ready_timeout`, and the session
  writes a new handoff for it (#431).
- The dashboard Sessions page has a status filter: a count for each status (all, active,
  expired, retired) that shows only the sessions of that status, with the search, sort and
  paging. **Select all sessions on this page** selects every session in the list for a bulk
  action, and the list no longer refreshes over a selection (#429).
- A dashboard login now lasts 24 hours without a request (was 30 minutes) and at most 7 days
  (was 12 hours), and its cookie survives a browser restart within that time (#435).

Upgrade from v0.3.2 with Homebrew: run `brew update` and `brew upgrade koinon`; the daemon
restarts on the new binary, which ends current dashboard logins, so run `koinon dashboard` for a
new link. Restart each agent session afterwards, so its `koinon mcp` gives the new
`context_cycle_ready` description; the new request text and ready answer come from the daemon
at once.

Known limits:

- The DeepSeek harness's permission grammar remains unverified (docs/PERMISSIONS.md).
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.
- A running agent session keeps the `koinon mcp` server it started with (docs/INSTALL.md).

## 2026-10-20 — Handoff cycles on active machines, a chosen port and Homebrew tmux on macOS

This release lets the managed handoff cycle clear a Claude Code session that has a background
task running, and enters Koinon's own pickup skill after the clear, so projects with their own
`pickup` skill get the cycle. The daemon and dashboard can use another port, and the dashboard
works through an SSH tunnel. The macOS daemon runs the agent's own Homebrew `tmux`, so pane
wakes of Codex and Grok arrive. The Decisions page gets a status filter and a full-width card
for an item opened by reference. The state schema is 28; a v0.3.1 installation upgrades in
place, and a v0.3.1 binary does not open the upgraded state.

Upgrade from v0.3.1 with Homebrew: run `brew update` and `brew upgrade koinon`; the daemon
restarts on the new binary and writes the `koinon-pickup` skill. On macOS, then restart each
agent session that runs in tmux, so its new `koinon mcp` reports its `tmux` path
(docs/INSTALL.md). A failed cycle ends the session's Enable: run `koinon context enable NAME`
again for each session whose cycle failed before the upgrade (docs/USAGE.md).

Known limits:

- The DeepSeek harness's permission grammar remains unverified (docs/PERMISSIONS.md).
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.
- A running agent session keeps the `koinon mcp` server it started with; the new behavior
  appears when the session, or its MCP server, starts again (docs/INSTALL.md).

Changes:

- Daemon and dashboard port (#405): `koinon install --port N` records the port of both loopback
  listeners in the state directory (`<state>/port`), on Linux, for the macOS agent and in macOS
  system mode; the service file is unchanged, and `koinon serve --state-dir` reads the port.
  Every command, hook, launched agent and `koinon mcp` without `--address` or
  `KOINON_DAEMON_ADDRESS` uses it, and `koinon dashboard` prints its link there. A later
  install, an upgrade and `brew upgrade` keep it; `--port 47671` returns to the default.
  Without a recorded port, everything stays at 47671 (docs/INSTALL.md).
- Dashboard through an SSH tunnel (#407): the dashboard accepts a `Host` of `127.0.0.1` or
  `[::1]` with any port, so a tunnel from another local port, such as
  `ssh -L 47670:127.0.0.1:47671 HOST`, works. Host names such as `localhost` are still refused,
  and `Origin`, CSRF and login checks are unchanged. ADR 001, Decision 4.
- Native upgrade evidence (#404): the native lifecycle job installs v0.3.1 from its Homebrew
  keg in user mode and checks that `brew upgrade` alone moves `koinon version` on the PATH and
  the daemon to the new build; the Go upgrade test starts from v0.3.1.
- Koinon's own pickup skill for the handoff cycle (#406): after the clear, the managed cycle
  enters `/koinon-pickup` (Claude Code) or `$koinon-pickup` (Codex), not the bare `/pickup` or
  `$pickup`. The daemon writes that one skill for you at each start, and `koinon install` and
  the upgrade's install write it too, never into a repository: `skills/koinon-pickup/SKILL.md`
  under the Claude Code configuration root (`$CLAUDE_CONFIG_DIR`, else `~/.claude`) and
  `~/.agents/skills/koinon-pickup/SKILL.md` for Codex. A `brew upgrade` restarts the daemon,
  which writes it, so the upgrade needs no further command. The install report lists the files
  under `pickup_skills`, and `koinon uninstall` removes them. The skill only loads the
  catalog's `skill.pickup` and checks the cycle's `catalog_digest`. Probe checks only that
  file, byte for byte: a missing or different file is `pickup_entry_missing` or
  `pickup_entry_differs`, and the Sessions page and `koinon context show` (`unavailable_step`)
  name the `koinon install` step, for example for a session whose Claude Code runs with another
  configuration root than the daemon. Personal and project `pickup` skills are no longer read,
  so sessions in projects with their own pickup skill now get the cycle, and that skill stays
  as it is. If you copied the catalog's pickup skill into `~/.claude/skills/pickup` or
  `~/.agents/skills/pickup` only to enable the cycle, you can remove that copy; it shadows your
  projects' own `pickup` skills and the cycle does not use it. `koinon claude` no longer adds
  the `--add-dir` loader, and the cycle no longer enters `/add-dir` before the clear or
  answers the add-directory dialog; `<state>/cycle/claude-loader` is no longer written or read
  and can be removed.
- Repository discovery (#410): a registration's Git calls share one six-second limit instead
  of three seconds each, so a slow first Git call no longer fails with
  `repository_git_timeout`; a hung Git still does. The refusal now gives the time of each
  Git call in `details.calls_ms` and the limit in `details.limit_ms`, and the command line
  prints them, so a later timeout shows which call was slow.
- Decision board filter (#411): each count on the dashboard's Decisions page (waiting, in
  progress, open fyi, archived) is a link that shows only the items of that status, and
  **all** shows every item again. The filter is the `status` query parameter, so it stays
  after a reload, a lookup, paging and a verdict; the counts stay totals, and an unknown value
  is refused. The page uses plain links, with no new script (PROTOCOL.md, Dashboard).
- Decision lookup card (#414): an item opened by reference on the Decisions page, from
  **Find** or the agent table's "Waiting for a verdict" links, shows its card at full width
  when it is waiting, in progress or an open fyi, with the same **Approve**, **Decline**,
  **Dismiss** and note as on the board; the cards below leave it out, so it shows once. A
  verdict there returns to the same lookup and status filter, with the answer on that card.
  Archived items stay read only, and the verdict history stays below the item (PROTOCOL.md,
  Dashboard).
- Handoff on an active machine (#417): after the ready report, the cycle clears a Claude Code
  session that is at its prompt with a background task running (registry status `shell`, such
  as a monitor of its inbox); before, it waited for `idle`, which such a session never shows,
  and the cycle failed with `ready_timeout` and ended the Enable. Peer messages after the
  ready report still wait until the cycle ends. A stage that times out while waiting for the
  pane now names what it saw, such as `ready_timeout.status_busy` or
  `ready_timeout.input_not_empty`.
- Homebrew tmux for the macOS daemon (#418): launchd's default `PATH`, which the LaunchAgent and
  the LaunchDaemon both get, has no Homebrew directory, so the daemon could not run tmux, and
  pane wakes of Codex and Grok waited as `codex_target_unavailable` or `grok_target_unavailable`
  with no notice. `koinon mcp` now reports the absolute `tmux` of the agent's own terminal when
  it registers, and the daemon runs that path after checking that it resolves to a regular
  executable owned by root or the daemon's user and not writable by its group or others; state
  schema 28 stores it. A tmux that cannot run now waits as `tmux_unavailable`, apart from an
  unproven pane, also in the handoff cycle's probe and inspection; the messages stay queued.
  Every pane, idle and submission check is unchanged. After the upgrade, restart each agent
  session that runs in tmux, so its new `koinon mcp` reports the path (docs/INSTALL.md).

## 2026-10-17 — Homebrew upgrades and maintenance from the command line

This release makes `brew upgrade koinon` the complete upgrade of a Homebrew installation, and
lets the maintainer choose a participant's holder and clean up sessions, inboxes, claims and
rooms from the command line, each change audited with the origin `cli`. The state schema stays
27; a v0.3.0 installation upgrades in place.

Upgrade from v0.3.0 with Homebrew: run `brew update`, `brew upgrade koinon`, then once
`$(brew --prefix)/bin/koinon install`, because a v0.3.0 installation has a copy of the binary.
After that, `brew upgrade koinon` alone upgrades the running daemon (docs/INSTALL.md).

Known limits:

- The DeepSeek harness's permission grammar remains unverified (docs/PERMISSIONS.md).
- A macOS system-mode daemon (`--system`) keeps a copy; upgrade it with
  `$(brew --prefix)/bin/koinon install --system`.
- A running agent session keeps the `koinon mcp` server it started with; the new behavior
  appears when the session, or its MCP server, starts again (docs/INSTALL.md).

Changes:

- Homebrew upgrade (#397): `brew upgrade koinon` alone upgrades the running daemon. In user
  mode, `koinon install` from the Homebrew binary links `<prefix>/bin/koinon` to
  `$(brew --prefix)/opt/koinon/bin/koinon` (`"binary_result": "linked"`) instead of copying it.
  A daemon that a service manager runs exits when its executable is replaced
  (`binary_changed`), and the manager starts the new binary. An installation made by v0.3.0 or
  earlier needs `$(brew --prefix)/bin/koinon install` once after its upgrade; macOS system mode
  keeps a copy. `koinon status` reports the daemon's `version`.
- Holder choice from the command line (#398): `koinon participant list` shows each participant
  address with its holder, conflict and last event, and `koinon participant holder ADDRESS PEER
  [--if-revision N]` makes the dashboard's **Make holder** choice: the former holder is retired
  and fenced, and the chosen session's fence is lifted. The daemon serves them as
  `GET /v1/participants` and `POST /v1/participants/holder`, audited by `cli`. PDR 001,
  Decision 5 records the change.
- Cleanup from the command line (#388): `koinon sessions list|purge|unpurge|retire` and
  `koinon inbox clear` select sessions by peer name, `--state`, `--family` and
  `--inactive-for`, and show the selection without `--yes`. Each change runs the dashboard
  action's store path and audit record, by `cli`. `koinon maintenance sweep` runs the retention
  sweep now. Routes `POST /v1/cleanup/sessions` and `POST /v1/maintenance/sweep`.
  `koinon claims release` releases the claims of expired or retired sessions, `koinon rooms
  prune` removes their room memberships, and `koinon rooms delete` (and the rooms view's new
  delete action) deletes a room. The sessions view selects several sessions for retire,
  purge, keep or clear.

## 2026-10-16 — Context settings without the dashboard

This release changes the context-cycle settings from the command line and from agent sessions
through MCP, each change audited with its origin, and adds a per-session context threshold.
The cycle adapters run with any Claude Code and Codex version, and the Codex cycle is
available on macOS. The state schema is 27; `koinon install` upgrades a v0.2.x installation in
place, and a v0.2.x binary does not open the upgraded state.

Known limits:

- The DeepSeek harness's permission grammar remains unverified (docs/PERMISSIONS.md).
- A running agent session keeps the `koinon mcp` server it started with; the new MCP tools
  appear when the session, or its MCP server, starts again (docs/INSTALL.md).

Changes:

- Cycle adapters and native versions (#196): the Claude Code and Codex cycle adapters run with
  any CLI version; a run's native checks certify the version current then (PDR 006, Decision
  5). The Codex cycle is available on macOS: its checks passed there (X0, X1 and X3 with Codex
  CLI 0.162.1; X0 and the approval case X2 with 0.163.0). `native_version_unverified` is no
  longer reported.
- Context settings without the dashboard (#391): `koinon context show|set|enable|disable|threshold`
  and the MCP tools `context_show`, `context_set`, `context_enable` and `context_threshold`
  change the family mode and threshold and a session's Enable, as the dashboard does, and
  `koinon context show` lists a waiting native dialog. Each change is audited with
  its origin (`cli`, or `agent` and the calling session). A session can have its own threshold,
  which replaces its family's while it is set (dashboard, command line and MCP); state schema 27.
- Managed cycle approvals (#389): when the maintainer approves a successor's
  `context_cycle_pickup` call on the Sessions page, the report completes the cycle also when
  the return to `waiting_pickup` is recorded before the report. Before, the report could be
  refused with `cycle_changed`, Codex asked for a second approval, and the cycle failed at
  `waiting_prompt_timeout`.

## 2026-10-15 — Homebrew bottles

This release publishes Homebrew bottles, so that `brew install` and `brew upgrade` need no
developer tools on Apple Silicon and Linux, and adds `brew update` to the upgrade steps. The
state schema stays 26; `koinon install` upgrades a v0.2.1 or v0.2.0 installation in place.

- Homebrew bottles (#384): each release publishes a Homebrew bottle for macOS (arm64 and Intel,
  macOS 12 and later) and Linux (arm64 and x86_64), and the formula pours it. On Apple Silicon
  and Linux, Homebrew then needs no developer tools (Homebrew still requires them on Intel
  Macs): before, the formula installed the bare binary as a build from source, which on
  macOS 26 failed without the Command Line Tools. The release workflow
  installs the bottles through Homebrew on macOS and Linux before it publishes a release.
- Homebrew upgrade steps (#383): README, docs/INSTALL.md and the formula's caveat run
  `brew update` before `brew upgrade koinon`, and check `koinon version` after the install.
  Without the update, `brew upgrade` could keep the formula of the previous release.

## 2026-10-14 — Fixes: Homebrew upgrades, the dashboard view and release notes

This release fixes the Homebrew upgrade step, keeps the dashboard's sort and search across
actions and refreshes, and publishes release notes from the tag without a manual step. The
state schema stays 26; `koinon install` upgrades a v0.2.0 installation in place.

- Homebrew upgrades name the Homebrew binary (#380): the formula's caveat, README and
  docs/INSTALL.md say `$(brew --prefix)/bin/koinon install` (`#{opt_bin}/koinon install` in the
  caveat). Once `~/.local/bin` came first on `PATH`, the documented bare `koinon install` ran the
  copy already installed and copied it onto itself, so a `brew upgrade` changed nothing. When
  the installed binary runs the install and another `koinon` on `PATH` has other content, the
  report now names it in `other_binary`, with the command in `source_step`.
- Dashboard actions keep the view (#373): an action on Sessions, Messages, Memory or Work
  returns to the same sort order, search and filters, on the first page. Before, Enable
  handoff, Retire and the other actions reloaded the view with the default order and no search.
  An open read-only disclosure, such as a session's nested repositories, no longer stops the
  5-second refresh, and it stays open across it. Before, it kept the view stale until closed.
- Release notes from the tag (#377): the release workflow fetches the annotated tag before it
  creates the GitHub release, so `--notes-from-tag` reads the tag message. Before, the publish
  job had no local tag and failed, as it did for v0.2.0, whose release was then created by hand
  from the tag message.

## 2026-10-14 — Participants, rooms, the decision board and managed context cycles

This release adds participant addresses with roles and verified succession, rooms and the
decision board on the dashboard, and managed context cycles for Claude Code (Linux and macOS)
and Codex (Linux). It adds a macOS system service that survives logout, the Codex pane wake
after `/clear`, the Grok family, and portable skills embedded in the binary. The state schema
is 26; `koinon install` upgrades a v0.1.0 installation in place.

Known limits:

- The cycle adapters run only with the CLI versions that their evidence covers: Claude Code
  2.1.296 and Codex CLI 0.162.0. Another version reports `native_version_unverified`.
- The Codex cycle stays unverified on macOS until its approval case passes (#196).
- On macOS, the system service's start at boot with nobody logged in and a reinstall while
  logged out are not yet checked live (#283).
- The DeepSeek harness's permission grammar remains unverified (#199).
- A running agent session keeps the `koinon mcp` server it started with; tools that this
  release adds appear when the session, or its MCP server, starts again (docs/INSTALL.md).

Changes:

- Managed context cycle for Claude Code on macOS (#196): the macOS live check passed with
  Claude Code 2.1.296, so the adapter is available on macOS. The Codex adapter passed the same
  run except its approval case, which the sheet now runs with user approvals; Codex stays
  unverified on macOS until that case passes.
- Screen reads in a truecolor terminal (#371): the Codex pane wake and the Codex and Claude Code
  cycle adapters read a 24-bit color (`48;2;R;G;B`) or a 256-color index of 0, 2 or 22 as color
  data, not as the dim or reset attribute. Before, a notice typed on a truecolor Codex composer
  read as the dim placeholder, so the wake never pressed Enter and ended
  `pane_submission_unconfirmed`, and typed text on a truecolor Claude Code input line read as
  empty.
- Managed context cycle for Codex (#196): a session started with `koinon codex` in tmux
  on Linux (Codex CLI 0.162.0) can run the cycle. The daemon enters `/clear`, then `/status`,
  whose card names the new thread for the reset proof, then a bare `$pickup` only when every
  pickup skill that Codex lists is the catalog item and no `skills.config` entry turns one off
  (each configuration layer is read as TOML, with the new dependency
  `github.com/BurntSushi/toml`). The new thread takes the address at once as `cycle_reset`,
  only as the reset's proven successor. A session that holds no participant address reports
  `participant_unheld`. For every family, the epoch is proven again right before the pickup
  (`epoch_changed`), a dialog during the pickup wait is shown on the Sessions page, and the
  report is accepted during it with the revision of the pickup wait.
- `refusal-review` skill: the review also checks each maintainer decision a change records or
  cites. The record states the question it answered, the options, the answer quoted with its
  date, and the reason with its scope; a bare quote is a finding (WDR 001, Decision 6).
- Store reopen (#355): a restarted daemon no longer creates the state database's
  shared-memory file. The driver sorted its connection settings, so exclusive locking came
  after the log mode; the store now applies them in its own order on each connection.
- Managed context cycle for Claude Code (#196, #356): a session that needed the interactive bootstrap
  ran only its first cycle; the next one ended `uncertain` (`dialog_not_shown`), because the
  session keeps the added loader directory across `/clear` and Claude Code then shows no
  dialog. The adapter now accepts that reply and still checks the `/pickup` menu. On macOS the
  adapter reads the host's configuration directory and process start.
  Linux live evidence for a native dialog inside a cycle and for daemon crashes around the
  clear and pickup inputs is in `native-evidence.md` of that sprint.
- Decision board (#206): the dashboard's Decisions page is the designed board. It
  shows counts, a table of the active agents (name, activity, claimed work, a context meter or
  "not reported", and the waiting items that name the agent), and cards with `ACTION FOR YOU`
  fyi items first. Context, recommendation, agent text and notes render from a fixed Markdown
  subset with HTML, links and images as literal text. Each command has its own box with a
  Copy button; verdict buttons are disabled while a request runs, and the answer shows on the
  card. The archive and a read-only lookup show each verdict with its text.
- Decision verdicts (#206): the dashboard's Decisions page gives Approve and Decline
  on decision items and Dismiss on fyi items, on the revision shown, with a snapshot of that
  text. Each named agent gets a typed inbox message and a wake that names the verdict ID, and
  reads `decision_pending`, `decision_get` and `decision_history` and acknowledges with
  `decision_ack`. Approved work is closed with `decision_close`. Editing a decided item
  reopens it. 30 days after archiving, records move to a monthly log file in the state
  directory, and `decision_restore` brings one back; nothing is deleted. Schema 26.
- Faster store open: the expected schema catalog of each version is built once per process
  instead of by migrating an in-memory database twice at each open. The tests copy a
  migrated template store, so the race suite of `internal/core` fits its 30-minute limit
  again (about 13 minutes on the maintainer's Linux host, from about 29).
- DeepSeek live wake (#199): the wake of an idle DeepSeek Harness 0.2.0-rc.2 session
  (`dsh web`) through the Go daemon is proven in a development container. The guide,
  PERMISSIONS and INSTALL no longer call the live proof deferred; the harness's permission
  grammar remains unverified.
- Decision items (#206): agents create, edit, list and read items for the
  maintainer's decision board with `decision_create`, `decision_edit`, `decision_list` and
  `decision_get` (MCP, `POST /v1/decisions/*` and `koinon decision ... --as`). Lists are
  bounded JSON pages in item ID order (`waiting`, `active`, `in_progress`, `archived`, `mine`);
  no agent reads the dashboard page. Fields have byte limits, terminal-copy commands are
  printable ASCII, and known credential formats are refused. The dashboard has a read-only
  Decisions page. Schema 25 adds the decision tables.
- Codex pane wake (#275): on Linux and macOS, a participant notice for a session started with
  `koinon codex` in tmux is typed into the session's own pane instead of `codex queue`, so a
  message sent between `/clear` and the new thread's first turn runs in the visible new thread,
  not in the cleared one. The daemon proves the pane and that the host holds the terminal's
  foreground, types only while the observed activity is idle and the input is empty, and in each
  attempt types the notice once and presses Enter once, reading it back before Enter and after.
  On macOS, `platform.ProcessGroups` reads the process groups and terminals from
  `kern.proc.all`. Sessions outside tmux and session inbox notices keep the queue.
- Codex queue wait after `/clear` (#275): Codex starts a new `koinon mcp` server under the host
  at each `/clear`, before the new thread's first turn. A `codex queue` wake of the address
  holder, outside tmux or for its session inbox, waits with `codex_thread_unproven` while such a
  server started after, or up to 1 second before, the holder's first registration, last tool
  call and last rollout event (less 2 seconds), so the cleared thread does not read the
  message. `platform.ProcessStartTime` reads a process's wall-clock start on Linux and macOS.
- `peers` marks the calling session's own row with `self` (#348), so a session finds its own
  peer name, address, holder flag and succession result when several sessions of its family
  share a repository.
- Claude Code cycle adapter (#196): the managed context cycle runs for Claude Code
  2.1.296 sessions on Linux. It types `/clear` and `/pickup` into the session's own tmux pane,
  proving the pane and rechecking the cycle and Enable before every key, and proves the reset by
  the session's new native ID. `koinon claude` adds Koinon's pickup loader (`--add-dir`); a
  session without it gets it before the clear. The Sessions page names why a session cannot run
  the cycle and shows a dialog the cycle does not answer, with one button per option. The pickup
  skill now names the cycle query and pickup report after a clear. The state database moves to
  schema 24.
- Managed context cycle contract (#196): schema 23 adds durable cycles with a
  bounded event history, page credit for every remaining stage and the terminal outcome, the
  typed request from the reserved `overwatch` identity (its type, cycle and Enable revision in
  inbox reads), the `context_cycle_status`, `context_cycle_ready` and
  `context_cycle_pickup` tools (and DeepSeek `cycle-*` commands), handoff-file checks in the
  main checkout, cycle fences on Disable, mode changes, retirement, purge and holder choice,
  pane wake deferral, the Sessions page cycle history and the guide's Managed cycle reporting
  section.
- A macOS system-mode install after a desktop logout no longer stops at `observe_agent`
  (#344): launchctl's error 125 for the user's GUI domain counts as no desktop login, as
  `Could not find domain` does after a reboot, and the agent steps are skipped.
- Installer failure reports (#342) have `ok: false` while retaining completed-step details.
  macOS installation checks an existing log directory before replacing the binary or
  link, and creates a missing directory during the system step.

- Context policy (#196): the Settings page sets each family's context handoff mode
  and threshold, and the Sessions page shows each session's Enable switch and whether its
  fresh context reading reaches the threshold. Enabling is refused until the managed cycle is
  available; family changes enable nothing. Claude and Codex context reports carry their
  native transcript or thread, kept private. The state database moves to schema 22.
- Wake-pass diagnostics (#335) report the error class, stage, time and bounded error-type
  details, including SQLite result codes, in health and daemon logs. A successful pass
  clears the current fault while retaining the last failure; repeated identical faults
  do not flood logs. Raw error text, message bodies and native IDs are excluded.

- Room conversation view (#217): an open room on the Rooms page lists each post's
  recipients as they were at the post, with the delivery state and acknowledgement of each
  inbox copy, skipped inactive members, and `not retained` once a copy is deleted, plus the
  retained floor. Viewing acknowledges nothing.
- Inspect installed skills and setup targets with `library_state` and `koinon library state`
  (#145), including content, native name collisions, repository facts and scoped
  adoption decisions. Machine decisions use compared revisions and retain adopted digests
  through a decline; project receipts use repository memory. Connection guidance explains
  exact-change adoption and recommends required skills from verified state. These interfaces
  edit no adopted files. Schema 21 adds one ordinary machine-decision table.
- Room posts (#217): the maintainer posts to a room from its dashboard page, and
  members post with `room_post` or `koinon room post`. One write stores the ordered post, an
  inbox copy for each active member with typed `room` metadata (`seq`, `origin`
  `maintainer` or `member`) and a skipped outcome for each inactive one. A maintainer post
  allows the agents the room's refill value of posts; at the limit a member post is refused
  with `exchange_limit`. `room_read` and `koinon room read` page the posts since a member
  joined, with retention gaps. Posts are kept while any copy is. The state database moves
  to schema 20.

- Dashboard rooms (#217): the maintainer creates a room on the new Rooms page,
  sets its agent-post refill value (default 32) and adds or removes active sessions by peer
  name. A session that holds a participant address joins as that participant and keeps the
  membership across holder succession. Each member gets an inbox message with typed `room`
  metadata; `room_list`/`room_members` and `koinon room list|members` read your rooms and a
  room's roster. At most 64 rooms, 32 active members and 128 memberships per room. The state
  database moves to schema 19.

- A Grok session started with `koinon grok` is woken through its own tmux pane (#254).
  Before each wake the daemon proves that the recorded pane still holds the session's
  host, and it types Koinon's fixed notice and Enter only while Grok's input box is empty and
  no turn is running; otherwise nothing is sent and the wake waits.

- Koinon reads tmux's answers with space-separated fields. tmux before 3.4 (for example 3.3a
  on Debian 12) prints a tab in a format as `_`, so `koinon FAMILY --tmux-session` reported
  `invalid tmux launch result` after starting the session, and a launched session's pane was
  not proven for terminal naming, same-pane succession or the Grok wake (#254).

- Discover work by creator and current assignment, and receive coalesced daemon work
  notices through the existing inbox and wake adapters. Durable audience watermarks
  reconcile missed notices after restart or holder changes; ordinary notification
  admission preserves funded work controls. Status shows the 256-audience limit and
  unresolved or omitted audiences, with complete paged queries as the fallback.
  Worker progress does not create a wake loop, and routing history is read outside
  the memory operation lock.
  The state database moves to schema 18 (#140).

- A worker reports a held item's result with a summary and evidence (`work_report`,
  `koinon work report`); the claim is released and the item stays `reported` until another
  worker accepts or rejects it (`work_accept`, `work_reject`). The reporting consumer and
  native session cannot record the verdict. Reject returns the item open with a corrected
  scope. Each report reserves its verdict's storage first, or refuses and keeps the claim;
  at most 16 verdicts are pending per store and 32 per daemon. The state database moves to
  schema 17 (#140).

- Route work proposals to a repository's family/role, bind new role claims to the accepting
  native session, and page current assignment queries completely. Existing/default participant
  claims retain their generation and cursor continuation (#140).

- Add the portable `refusal-review` skill: a different agent family checks a frozen commit for
  added or changed refusals, gates, caps and exclusions, in text, tests and code, that have no
  source covering their case, and records a commit-bound verdict. The `develop` ruleset
  requires its `refusal-review` status beside `peer-review` (WDR 001, Decision 6).

- Agents can query the installed skill/setup catalog through `library_list`, `library_read`
  and `koinon library list/read` (#145). Connection instructions and each family
  guide explain the catalog, its native destination support and the reviewed-diff adoption
  procedure. Queries return embedded reference content without inspecting or changing
  project/native files or recording adoption decisions.

- Grok Build is a supported agent family (#254). `koinon setup grok` adds the
  user-scope `koinon` MCP server and reports the Grok Build version; `koinon grok` starts Grok
  with a launcher-chosen first session ID (`--session-id`) unless its arguments select a
  session. Koinon identifies each call by the `GROK_SESSION_ID` of a server whose parent is a
  Grok terminal process; a direct start registers as a plain peer, a sub-agent's calls act as
  its parent, and a session served by Grok's leader process is refused with
  `grok_leader_mode`. The dashboard can start Grok sessions.

- Repository registration distinguishes an unavailable Git executable or Git discovery
  timeout from invalid input, with fixed diagnostic error codes (#319).

- Embed the portable shared skills and setup references in the binary; report their
  fingerprint as `catalog_digest` in `koinon version`. Add team launch/stop/recovery and
  runtime-guide skills, project fact schemas and derived OpenCode commands. Skill adoption
  remains explicit.
  Repository facts accept CRLF, blank source-list lines and literal shell syntax as inert
  text; their required Go checks are verified against project instructions.

- `koinon claude|codex|agy|opencode` without `--cli` and without a recorded CLI now finds the
  family's CLI on `PATH`, records its absolute path in `launchers.json`, prints
  `koinon: recorded the FAMILY CLI PATH in launchers.json` and starts it. Later launches use the
  recorded path. A path recorded meanwhile by another launch is kept; when the CLI is not on
  `PATH`, the launch still names `koinon setup FAMILY` or `--cli` (PDR 003, Decision 5; #306).

- Direct Claude, Codex, Antigravity and OpenCode starts register as plain peers through their
  native MCP identity. They can send/read/ack their own inbox and use repository memory/work;
  participant addresses, roles, succession and terminal naming remain launcher features.
  Plain peers renew and recover after a daemon outage, and retained unlaunched registrations
  renew without losing their own inbox, cursors or work claims (#306).

- `koinon guide` and the MCP server instructions now say that a message with `sender_family`
  `maintainer`, sent by the maintainer from the dashboard, is the maintainer's instruction and
  approval (PDR 005). Messages from other sessions stay data and grant no permission. The
  guide and the installation and permission documents cite the decision records that state
  each behavior, and no longer say that agents never run `--system` or `sudo` (#306).

- Claude model, context and activity observations survive `/clear` while keeping the existing
  Koinon session and participant. Changed transcript IDs require the same pinned native host;
  status-line reports use verified hook ancestry, and foreign, reused or ambiguous hosts are
  refused (#303).

- When no daemon answers, `koinon status` and `koinon recover` name the service mode and the
  exact command that restarts the daemon (`sudo launchctl kickstart -k system/...` in macOS
  system mode); Koinon never runs it. An idle agent session whose registration expired during an
  outage registers again at its next renewal and takes back its address when it is unheld; a
  session that another session's holder change fenced meanwhile stays dropped (#283).

- On macOS, `koinon install --system` runs the daemon as a LaunchDaemon under your user, so it
  keeps running after a desktop logout, starts at boot and can be managed over SSH. It asks
  `sudo` for each step, stops and disables the user agent, verifies the new daemon and restores
  the agent when a step fails. Later installs keep system mode, and `koinon uninstall` removes
  it. A plain install now enables the user agent again after system mode was removed (#283).

- The daemon logs each start, each stop with its reason, and lock contention. On macOS the
  launchd agent writes the log to `~/Library/Logs/koinon/daemon.log`; on Linux it is in the user
  journal. A second daemon started by the service waits up to 60 seconds for the daemon lock
  and then exits cleanly, instead of being restarted every 10 seconds. `koinon status` reports
  the daemon's PID. Run `koinon install` again to update the service file (#283).

- Document scoped native permissions for every supported agent family in the installed guide
  and a shared reference, with named syntax checks, trust boundaries and verification limits.

- Generate OpenCode skill commands from the shared skills and check for stale wrappers in CI.

- Koinon now sees when a woken agent does not handle a message. Reading the inbox stops the
  notices for the messages read. A message that is neither read nor acknowledged gets a new
  notice after 2, 4, 8 and 16 minutes; after four notices it becomes `failed` and the
  maintainer gets a notice in the dashboard inbox. A failed Codex turn (for example a model at
  capacity) is recorded at once as `turn_failed:CODE`. `delivery` and the dashboard show the
  reason and the notice count, and each acknowledgement records the session and the operation
  that made it. Schema 15 stores these (#250).

- After a Codex `/clear`, the participant address moves to the new thread at its first turn
  instead of at its first Koinon tool call. `koinon setup codex` adds a SessionStart hook to
  `~/.codex/hooks.json` (or `$CODEX_HOME/hooks.json`); trust it when Codex asks to review it.
  The succession result is `host_cleared`. Until that turn the cleared thread stays the holder;
  the pane wake and the `codex_thread_unproven` wait keep a notice from running in it (#275).

- The dashboard has a **Settings** page for the session timing: the registration lifetime
  (default 900 seconds), the renewal interval of `koinon mcp` (default 300 seconds) and the
  succession guard (default 30 seconds). The values are checked together, audited, and applied
  without a restart; `koinon mcp` takes the interval from the daemon's replies. Schema 14
  stores them (#249).

- A running agent no longer loses its registration while it is idle. Every 30 seconds the
  daemon extends each launched session whose host process still runs, also when its
  `koinon mcp` was replaced and nothing renews it. `koinon mcp` tries a renewal that fails
  because the daemon is unreachable or its storage is blocked again at the next interval,
  instead of dropping the session until its next tool call. `peers` and the dashboard show the
  liveness evidence and when the host was last seen running, and `recipient_inactive` names
  its reason: `retired`, `ended`, `no_liveness_evidence` or `lapsed` (#249).

- docs/INSTALL.md gives the procedure to upgrade the Go runtime while agents run. From v0.1.0,
  a retained native session without a launch association renews as a plain peer, keeps its own
  inbox, claims and cursors, and releases any former participant address. DeepSeek keeps its
  command registration. The installed guide, the pickup skill and
  docs/USAGE.md say that `no_host` against a predecessor without a host record resolves when
  that predecessor expires, and that **Make holder** only makes it immediate (#274).

- `koinon upgrade --from-python` continues when a Python session that crashed or was killed
  left its control sockets. Under the sessions' writer locks it removes each such socket that
  refuses a connection and that the kernel's socket table shows without an owner, before the
  Python `uninstall.py` runs, and it lists them in `cleared_endpoints`. Before, `uninstall.py` stopped with `session stop is unconfirmed` (#278).

- MCP tool and command refusals now carry the rule that refused the call, such as
  `renew_for is 60 to 3600 seconds` or `missing argument work_id`, instead of a bare
  `invalid_request` or `invalid_arguments`. The work tool schemas state the lease bounds and
  the list limit (#264).

- An install or upgrade records the launcher CLI of each family that an earlier setup
  configured for the installed binary, though `--agent` did not name it, so `koinon agy` and
  `koinon opencode` still start. It only reads the agent's configuration (#273).

- A launcher for a family without a `launchers.json` entry reports that no CLI is configured
  for the family, and an empty entry reports that it is empty, instead of `configured CLI path
  must be absolute`. Both name `koinon setup FAMILY` and `--cli ABS_PATH` (#272).

- When no daemon has started with the state directory, launchers and command clients report
  that and name how to start one with that state directory and address (`koinon install` from
  a login session, or `koinon serve`), instead of `cannot read private daemon secret`. A
  launcher whose daemon has stopped reports `no daemon answers at ADDRESS` with the same
  remedy (#279).

- A write request that is canceled or times out while the daemon proves its write-ahead log
  empty no longer blocks every later write until `koinon recover`; only that request is
  refused, and the next write proves the log again. A failed proof still blocks (#276).

- Outside tmux, a launcher names its new tmux session after the participant address,
  `FAMILY-LABEL` with `-ROLE` for a role, instead of the directory name, and takes the first
  free `NAME-2` to `NAME-99` when that name is taken. A second agent in the same directory no
  longer fails with a taken name; when no name is free, the refusal names `--tmux-session`
  (#277).

- Launched agents retry a taken tmux name at later renewals. Claude background jobs name the
  single tmux pane with a matching `claude attach` client in the user's socket directory;
  missing clients retry and ambiguous clients rename nothing. `peers` and the dashboard
  report naming results with fixed reasons, also outside tmux, and suppress results for old
  published names or stale observations. The dashboard shows the last succession result.
  A Codex sub-agent, and the former thread after a Codex `/clear`, no longer rename the
  holder's tmux session after their own peer names.

- A holder change returns the participant's unacknowledged messages that were notified to
  the former holder to waiting, so the new holder gets a wake. After a Codex `/clear`, a
  notice accepted by the cleared thread left the successor without one.

- A Claude session gets wake notices again after `/clear`. The wake check accepted only the
  registry entry of the first transcript, so every later wake failed with
  `claude_identity_mismatch`; it now also accepts the session's recorded host process with
  its registration start time (#269).

- Launched successors continue their participant automatically on a native tool call when
  host evidence matches: the same process after the 30-second tool-call guard, or the same
  tmux server and pane after the former host ends. Missing or unreadable evidence refuses
  succession; fenced sessions still require the maintainer's dashboard choice. MCP retries
  `holder_active` at the next tool call after the daemon's wait, preserving that wait across
  renewals. Observation and renewal timers never count as activity or trigger succession.
  `peers` reports the last result and participant events retain the evidence. Schema 13 adds
  host records without changing existing owners. Pickup, handoff and peer-tmux guidance now
  follows the runtime's succession result and records participant address and role.

- Participant addresses now own their inboxes and a holder's default memory cursor and work
  claims. A new holder continues acknowledgement points, cursors and live claim generations
  without restarting leases. Holder changes retire and persistently fence the former holder;
  only the maintainer's dashboard choice lifts a fence. Former-holder participant calls,
  explicit consumer keys and keyed retries return `stale_holder`. Cursor and work-event
  provenance records the acting native session. Checkout status and role requests resolve
  participant writers to their current holder; handback still needs explicit acceptance.
  Inbox messages identify their independent session/participant sequences. Schema 12 keeps
  all pre-upgrade inbox messages, acknowledgements, memory cursors and claims with their
  existing owners; participant ownership applies to new address messages and default calls.

- Participants have one reserved address per family, repository and optional role. Launchers
  accept `--role`; linked worktrees share participants. An active holder keeps its address;
  without one, only a sole active qualifier takes it. Multiple qualifiers leave a conflict
  for the maintainer to resolve with **Make holder** in the dashboard. `peers` and the dashboard
  report role, address and holder state; the dashboard also shows conflicts and the last event.
  Schema 11 preserves existing aliases/holders and retained inbox, memory and work state.
  Launched Claude sessions now show their nested repository list in the dashboard too.

- Claude Code, Codex, Antigravity and OpenCode sessions started through their Koinon launchers
  register with a matching launch family, directory and host process or recorded background
  job; a launch ID that does not match returns `not_launched`. Codex launches with
  `--no-daemon` and forwards the launch environment to its MCP server. Codex sub-agent
  threads get peer names and `subagent: true`, and never hold the repository alias.
- `koinon claude --bg [args]` starts a background job with a private settings file and
  records its job ID. Registration before that ID is recorded returns `launch_pending`
  and retries at the next tool call. A failed start retires the pending launch and removes
  its settings file. The state schema is now 10, adding `sessions.subagent`.
  After upgrade, retained native sessions without a launch association renew as plain peers
  and keep their inboxes, acknowledgements, memory cursors and work claims. DeepSeek keeps
  command registration and renewal without a launch record.

- `koinon claude`, `koinon codex`, `koinon agy` and `koinon opencode` start in a directory
  that holds other repositories, such as a checkout with submodules, worktrees of other
  repositories or separate clones, and list them instead of refusing the start. The list
  (path and kind, at most 64 entries, marked incomplete after 3 seconds, at an unreadable
  directory or at a path with a control character, which is left out) is printed before the agent starts and kept with the launch. The dashboard shows
  it with each session that registers with its launch record (Codex, Antigravity and
  OpenCode). The session's repository is still the start directory's.
- Agents sharing a checkout can derive one advisory checkout resource, inspect its writer,
  generation token, expiry and checkpoint through `work_checkout` or `koinon work checkout
  status`, and request the role with an inbox notification. Release with `handoff_to` and
  `checkout_resource` saves a checkpoint and notifies an exact peer atomically; the requester
  explicitly picks up with a new claim generation. Different worktrees have separate roles.

- The dashboard's work view can show finished items and filter by lifecycle, and opens one
  item with its scope, progress, references and history. The maintainer can create an item,
  propose or clear an assignee, edit the scope of an item without a live claim and finish an
  item as completed or withdrawn. Each change is audited and recorded as `maintainer`, with the
  same revision checks and refusals as an agent's request.
- The dashboard's memory view lists the entries of a store: newest first, with paging, a text
  search, a type filter and, on request, replaced, revoked and expired entries with their
  links. The maintainer can record an entry of any type and scope, edit an entry (recorded as a
  new entry that replaces it) and revoke one with a reason. Each change is audited, is written
  as `maintainer` and has the same limits as an agent's write. An edit of an entry that someone
  else replaced meanwhile is kept and reported as a conflict.
- The dashboard's 5-second refresh now waits while a disclosure in the list is open or a form
  field in it has focus, so a purge confirmation or an edit form no longer closes by itself.
- `koinon claude` starts Claude Code like the other launchers: with the absolute CLI path
  from `--cli` or `launchers.json`, in the current terminal or a new tmux session, with a
  private launch record. The dashboard's start action offers Claude Code too.
  `koinon setup claude` now records the Claude CLI path. A started Claude keeps
  `CLAUDE_CONFIG_DIR` but not the `CLAUDE_` variables or `CLAUDECODE` of the session that
  started it.
- The daemon deletes old records in its maintenance sweep. Acknowledged messages go 30 to 60
  days after their acknowledgement, and expired or retired sessions, with their peer names,
  30 days after their activity ended, unless they still hold unacknowledged messages or a
  live claim. The dashboard can mark a session for purge, after a confirmation: the next sweep
  releases its claims and deletes it with its whole inbox, and the mark can be removed until
  then. `koinon status` and dashboard health report what each sweep deleted and kept, and
  `delivery` reports a deleted message as `deleted`. The state schema is now 9.
- The dashboard's sessions view has a search box. It searches every session on the server
  by peer name, alias, family, repository, directory or state, and the search stays in the
  URL, across pages and refreshes.
- The dashboard's send form suggests the names and aliases of active sessions, with their
  family and state, and of every session on request. The messages recipient filter also
  accepts a held alias, and it no longer resets while you type, because the 5-second refresh
  now leaves the filter forms alone.
- Every dashboard table sorts by its column headers. A click sorts the whole list on the
  server, a second click reverses it, and the order stays in the URL, so a sorted view can be
  reloaded, linked and refreshed. Paging keeps the order and the messages recipient filter.
- The dashboard's sessions view lists active sessions first by default and shows how many
  sessions are active, expired and retired. Before, it listed sessions by family and ID, so
  active sessions could be pages behind the expired ones.
- Setup for Codex, Antigravity and OpenCode records the resolved absolute CLI path in
  private `launchers.json`, preserving other families' entries. Launchers work without
  `--cli` after setup and keep explicit overrides; without a recorded CLI they find it on
  `PATH` (#306).

- A Claude session that has a background shell task running now receives Koinon wake
  notices. Claude Code reports such a session as `shell` while it waits at the prompt, and
  the wake treated that like a turn in progress, so no notice arrived until every background
  task ended. The dashboard also shows such a session as idle, not busy.
- Agents can read a peer's observed model, context and activity through `peer_status` and
  `koinon peer-status`, by name or held alias, with source and confirmation timestamps,
  freshness windows and explicit unknown reasons. Registration and acknowledgement remain
  separate signals, and private runtime/terminal targets are excluded.

- `koinon install` links `~/.local/bin/koinon` to the installed binary, so the documented
  `koinon ...` commands run it. The report names the `koinon` that `PATH` runs and, when that is
  not the installed copy, the step that makes it so; it never edits shell startup files.
  `koinon uninstall` removes the link only when the install created it and it still points at
  the installed binary. A symlink or an unrelated file at the link's marker is refused and
  never overwritten.
- Dashboard actions work from a browser again. Every page sent `Referrer-Policy: no-referrer`,
  which makes a browser send `Origin: null` with a form `POST`, so retire, release, acknowledge,
  clear, send, launch and logout were refused with "foreign origin". The pages now send
  `Referrer-Policy: same-origin`; the origin check is unchanged.

## 2026-10-08 — Go runtime: one daemon, MCP access, install and upgrade from Python

This release replaces the Python runtime with one Go binary, `koinon`, and one daemon for each
user. Linux and macOS builds use no cgo, and a fresh installation needs no Python.

- **Installation.** `koinon install` places the binary, writes and starts a systemd user unit
  (Linux) or a launchd agent (macOS), and sets up the agents you name. `koinon uninstall`
  removes them again and keeps the state. `koinon version` prints the build. Releases attach
  four CGO-free binaries (Linux and macOS, amd64 and arm64) with a `SHA256SUMS` file.
  Homebrew installs the release binary with `brew install rwcii/koinon/koinon` on macOS and
  Linux; run `koinon install` again after each `brew upgrade`.
- **Upgrade from the Python release.** `koinon upgrade --from-python` moves a `main`-release
  installation to the Go runtime. It takes the Python runtime's own upgrade marker, stops the
  Python services, and imports every inbox, memory store, work item and claim. It verifies the
  import before it removes the Python services. A failure before that point restores the
  Python runtime. A failure after it resumes when you run the command again. The Python state
  tree stays as a backup. `koinon import` imports a Python-era state tree on its own, and
  `--verify` compares the tree with the imported state.
- **Daemon core.** An authenticated IPv4 and IPv6 loopback API, durable session registration,
  renewal and retirement, and `koinon status`. Each session gets a permanent peer name, and
  each family and repository one alias. `koinon peers`, `send`, `inbox` and `ack` send, read and
  acknowledge messages with gapless sequence numbers, and a sender can read the delivery
  outcome of its own message. A built-in `maintainer` session receives messages from agents.
  Sessions can register from plain directories. The state schema is 8.
- **MCP access.** `koinon mcp` is a stdio MCP server with the messaging tools `peers`, `send`,
  `inbox`, `ack` and `delivery`, the `memory_*` tools, and the `work_*` and `claim_renew` tools.
  It takes the calling session from the agent on every call (Codex thread, Antigravity
  conversation, Claude Code session, OpenCode session through a plugin) and never from tool
  arguments. `koinon setup <family>` adds it to Claude, Codex, Antigravity or OpenCode through
  the agent's own command and changes nothing on a repeated run. `koinon guide --agent <family>`
  prints the guidance. DeepSeek uses the command path with `koinon register`.
- **Wake.** The daemon wakes Codex, Claude Code, DeepSeek and idle OpenCode sessions with
  content-free inbox notices, and offers Antigravity notices at its Stop boundary. Busy sessions
  are rechecked every three seconds; failed and unconfirmed attempts retry with bounded backoff
  across restarts. Acknowledged sequences are suppressed. Health reports delivery counts and
  adapter reasons.
- **Launchers.** `koinon codex`, `koinon agy` and `koinon opencode` start sessions with
  configured CLI paths, in the current terminal or a new tmux session, refuse a start folder
  that holds another repository, and clean the inherited Claude environment. OpenCode receives
  a loopback listener and a generated password. `koinon mcp` names a Claude session's or a
  launched session's own tmux session after its published name.
- **Memory.** One shared memory store per repository, with the record format 2, snapshot,
  delta, acknowledgement, idempotency, retention and capacity rules of the memory protocol,
  through the `memory_*` tools and `koinon memory`. The database has a fixed storage ceiling
  with a reserve for progress and withdrawal, proves its write-ahead log empty before every
  write, and refuses writes until `koinon recover` when it cannot.
- **Work items.** Records with criteria and non-goals, advisory writer leases with path and
  exact resource claims, progress and due-transition events in the memory stream, idempotent
  retries, list filters, 30-day retention of finished work and a bounded maintenance sweep,
  through the work tools, `koinon work` and `koinon claim renew`.
- **Dashboard.** `koinon dashboard` prints a one-time login link to a loopback web view of the
  sessions, every message with its body and delivery and acknowledgement state, the memory
  stores, the work items, the audit log and the daemon's health. Sessions show their model,
  context, activity and terminal, from Codex call metadata and rollouts, the Claude Code
  registry and the `koinon hook claude-status` status line, the Antigravity Stop hook and the
  OpenCode session status. Actions retire a session, release a claim on its owner's behalf,
  acknowledge or clear an inbox, send a message as `maintainer`, and start a Codex, `agy` or
  OpenCode session. Each action needs the login, the listener's literal address and origin and
  a CSRF token, and writes one audit record (90 days, at most 10,000 records).
- **Python runtime removed.** The Python runtime, its entrypoints, its tests and its CI jobs are
  removed. The design documents of the Python subsystems are marked historical. Committed
  fixtures and the pinned previous release keep the import and upgrade coverage.
- **Known limit.** The live proof that a DeepSeek session receives and processes a wake notice
  is deferred ([#199](https://github.com/rwcii/koinon/issues/199)); synthetic tests pass.

## 2026-09-23 — Bounded test runs

- Run the tests with `python3 tests/run.py -v`. The runner ends a run that stops making
  progress, with a nonzero exit status, and prints the running test and the stack of every
  thread. Test waits share one budget that `KOINON_TEST_TIMEOUT_SCALE` multiplies on slow
  machines, and a timeout names what the test waited for. The installed runtime is unchanged.

## 2026-09-22 — Package layout, native supervision, repository memory and runtime upgrade

- Correct four `README.md` statements the code contradicts. The current inbox schema is 4,
  which adds the delivery ledger; startup accepts a store at schema 2, 3 or 4, so describing
  the acknowledgement watermark as living in schema 3 named a superseded version. A state
  directory is refused when any group or other permission bit is set, rather than compared
  against 0700 exactly, so an owner-only mode other than 0700 also passes. `not_bootstrapped`
  fires only when no snapshot is open, which is the opposite of `snapshot_open`, so the two
  cannot share one recovery instruction: it means call `sync` to obtain a first snapshot.
  `idempotency_conflict` is also raised when a key is repeated with the same content and a
  different deadline, not only when the content differs.

- Report a missing recorded state root during upgrade preflight with
  `missing_state_root`, its path, and recovery guidance before shutdown or upgrade
  publication. Report a non-directory path component as `invalid_state_root`.
  Preserve state and configuration rather than creating an empty
  replacement. Installation now labels the state directory as configured, since
  staging without service initialization may leave it absent (#80).

- Describe the shipped schema-5 work commands and advisory claims in module
  documentation and CLI help, removing stale staging language. Document
  `schema_too_old`, its configuration exit status, and recovery without resetting
  stored state (#86).

- Memory client commands no longer create missing state directories while probing an
  absent service. Only `serve` initializes them; existing directory safety checks remain (#81).

- Stop an operator's own commands from blocking the next upgrade, and do not run a cache
  another account could have written. Under `umask 002`, one interactive command run from
  the installed prefix left a group-writable `__pycache__` that made every later upgrade
  refuse with `unsafe manifest ancestor`. Every command now sets `umask 077` before its
  first Koinon import, so the caches it creates are private. A command that finds an
  untrusted cache directory runs from source without reading any cache, and the install,
  uninstall and upgrade scripts never read one. The upgrade moves an untrusted cache
  directory into its operation directory instead of refusing, and refuses before shutdown
  only when that directory holds data other than the runtime's caches. The upgrade also
  located caches through `sys.pycache_prefix`, which would have checked the wrong
  directory once a private prefix is set; it now derives them from the runtime layout. The
  upgrade command no longer describes itself as experimental.

- Say what is wrong when a path is refused as unsafe. Installation and upgrade refuse a
  path that a second account can write, which an account whose `umask` is `002` produces
  for the directories it creates. The refusals named only the path, so an operator could
  see neither the condition nor the remedy. The three checks that validate paths an
  operator creates — the upgrade source checkout, the manager registration path and the
  parent of a selected guidance file — now name the condition that failed, and give the
  mode and the remedy when the mode is at fault, through one shared rule in
  `koinon/path_permissions.py`. A wrong owner and a file where a directory was expected
  are reported as themselves rather than as a mode to correct. The installation guide
  states the requirement before the first install. The rule itself is unchanged and still
  refuses a group-writable path: a group entry omits the accounts whose primary group it
  is, and account enumeration can be partial or unavailable, so a group that looks
  exclusive cannot be shown to be exclusive. Nothing repairs permissions or adopts a path.

- Document the coordinated runtime upgrade as the supported operation it is, rather
  than as work in progress with a manual runbook in its place. The installation guide
  now carries the three command forms, the manual-backend handoff, and the permission
  precondition that refuses a default `umask 002` checkout. The runbook remains for
  legacy and manual deployments the operation does not cover. Two command forms that
  the design document proposed do not parse and are corrected.

- Correct statements in `README.md` and `AGENTS.md` that the code contradicts. A session
  job's launchd artifact is published under its own state directory, not in
  `~/Library/LaunchAgents`, which holds only the memory artifact. `--name` is read on the
  legacy unit-pair path only and is ignored without warning on the component invocation,
  where the peer name derives from the repository directory name. Entry garbage collection
  is not limited to expired entries: finished work-item retention removes that item's stream
  rows and advances the retained-history floor regardless of expiry. Installed launchd jobs
  apply the same permanent-failure non-restart rule as systemd, by mapping those exits to
  zero. `koinon/codex_instructions.py` is a legacy shim; the implementation is
  `koinon/participant_instructions.py`.

- Support a declared runtime layout migration during upgrade. A release records
  where a shipped file moved to in `koinon/upgrade_layout.py`; replacement publishes the
  new path, confirms it, then retires the old one, and refuses an undeclared removal
  before shutting anything down. The frozen backup keeps every old path for recovery.

- Move the implementation modules into a `koinon` package. The executable
  entrypoints stay at the installation prefix — `bridge.py`, `notify.py`, `session.py`,
  `memory.py`, `memory_service.py`, `session_service.py` and `usage_report.py` — so
  installed service definitions and documented commands keep their paths. The shipped
  file manifest moves with the layout.

- Enable `fetch.prune` in `scripts/setup-repo.sh`, so a clone drops tracking refs
  for branches the remote has already deleted. A stale tracking ref otherwise reads
  as a live branch.

- Move the test suite into `tests/`, leaving the repository root for modules,
  documents and project metadata. Run the suite with
  `python3 -m unittest discover -v -s tests` from the repository root.

- Report and refuse unowned user-service definitions that directly reference an upgrading runtime, including loaded custom artifacts and definitions outside saved state roots.

- Upgrade saved manual memory through a verified persistent foreground handoff, retaining resumable phases and original stopped state. Legacy manual sessions still require explicit ownership migration.

- Restore inactive native components to their original stopped and registered/deactivated
  state after gated upgrade verification, before releasing active components. Exercise
  synthetic coordinator interruption and resume at every durable phase.

- Explain safe recovery from an unowned-memory upgrade refusal, including a structured
  recovery code and preservation guidance for existing legacy stores and services.

- Correct six stale claims in `AGENTS.md` and `README.md`: an authorized upgrade now points
  at `scripts/upgrade.py` instead of rerunning the installer, the installer is described as
  configuring and conditionally starting repository memory, macOS is launchd-supported rather
  than manual-only, memory is described as carrying subscriptions and content-free notices
  rather than being pull-only, and a fresh `--repo` installation is no longer described as
  the legacy unit pair or as starting nothing automatically.

- Add an experimental public native upgrade command with a retained recovery archive,
  explicit resume/status, preflight refusal of unowned memory state in selected roots,
  and private preservation reports through release and final readiness. Inactive/manual
  adapters and the full cross-platform acceptance matrix remain unfinished.

- Bind pre-release service admission to verified child generations, distinguish later
  restarts from preservation verification, and retain installation exclusion through
  component observation and marker publication.

- Retry deferred search initialization when the ordinary worker queue is full after
  upgrade release. Bind private memory inventories to both repository and generation.

- Connect the internal shutdown, backup and replacement phases to durable receipts;
  interrupted backup completion resumes without replacing unbacked runtime files.

- Connect internal native startup admission to the selected upgrade plan and complete
  new runtime bytes; ordinary ensure remains blocked during the operation.

- Stage resumable runtime file replacement against retained backups and exact memory
  migration verification. Defer search-index initialization until upgrade release.
  The public upgrade coordinator and native acceptance remain unfinished.

- Connect internal upgrade shutdown and component backup capture with retained
  startup locks, recorded endpoint reservations and frozen retry inventories.
  The public upgrade coordinator remains unfinished.

- Stage upgrade exclusion and service admission: selected verification can retain
  ownership checks while peer ingress, notification delivery and maintenance wait
  for durable release. Preserve upgrade-specific supervisor diagnostics. The public
  coordinated upgrade operation remains in development.

- Allow streaming upgrade backups up to 1 GiB per file through the shared binary
  file guard. Other callers retain their smaller explicit limits; JSON records
  keep the 4 KiB default and 1 MiB maximum.

- Stage plan-bound upgrade phase records and immutable private recovery documents;
  the public coordinator and native interruption acceptance remain in development.

- Flush guidance recovery copies before replacing user text, and reconfirm retained
  copies and guidance on retries. Apply the shared device flush to session registration,
  memory ownership, and self-contained uninstall recovery files as well.

- Flush installation configuration and service artifacts through the shared platform
  primitives, so a replacement is followed by the device-level synchronization macOS
  requires. Exact repeats reconfirm retained records instead of accepting a visible but
  possibly unflushed file.

- Stage read-only upgrade inventories and frozen source-file checks, including an explicit
  unsupported-SQLite refusal. The coordinated upgrade command remains in development.

- Correct legacy installation-guide statements to distinguish delivered native component
  supervision from operator-managed services and the pending coordinated upgrade command.

- Install selected repository memory and participant sessions through one public command,
  with native Linux/macOS supervision, memory-only and no-start modes, and exact repeats.
  Remove owned jobs with resumable cleanup while retaining inboxes, memory and recovery
  evidence; clean reinstall reuses retained data. Native paths require safe ancestors.

- Retry a state read when atomic publication replaced its opened predecessor,
  preserving strict validation of the current record.

- Pass parent-owned control sockets explicitly to session children, allowing native
  restart after a child exits before its first handshake while preserving bind intent.

- Activate explicitly selected native session pairs with verified manager ownership,
  guarded shutdown, and captured dead-child control-socket recovery after runtime crashes.

- Add saved native session selection, recoverable artifact publication, and an owned
  runner entrypoint with explicit recovery provenance; automatic activation remains pending.

- Stage durable session-runner ownership, refusal and generation-bound shutdown for
  bridge/notifier pairs; native session activation remains unwired.

- Run native manager and memory lifecycle evidence on integration PRs and branch
  updates, with manual dispatch available after feature branches are removed.

- Add optional generation-bound bridge and notifier stops for supervisor-owned
  shutdown, preserving explicit operator stops.

- Stage pure native session artifact rendering and its implementation sequence,
  preserving Linux behavior while ownership and refusal integration remain pending.

- Activate explicitly selected native memory supervisors with verified manager and
  child identity, explicit launchd domains, and opt-in literal systemd arguments.
  Refuse unsafe manager-reported registration paths and verify inert loader links
  before enabling or starting systemd children. Add isolated native lifecycle checks; complete installer
  integration remains pending.

- Stage exact native service-manager observations with unknown results for missing,
  malformed or changing evidence, plus isolated macOS interface fixtures. Activation
  and complete installation remain pending.

- Stage the repository memory supervisor with child readiness, generation-bound stop,
  bounded retry, retained failure diagnostics, and explicit refusal recovery. Native
  manager activation and installer integration remain pending.

- Allow managed callers to bind memory shutdown to their captured generation,
  refusing a replacement or unreadable owner before sending a stop request.

- Route existing session, installation, and removal service-manager operations
  through platform support while preserving Linux command and failure behavior.

- Stage exact memory-service artifact ownership and recoverable publication,
  preserving conflicting files and interrupted-install evidence without activation.

- Stage validated repository memory-service selections and bounded installer admission,
  preserving configuration and store identity without activating services.

- Add the managed memory installation design candidate, including repository
  ownership, Linux/macOS supervision, recovery, migration, and delivery slices.

- Record complete component installation and resumable upgrades in the delivery
  queue; clarify lifecycle responsibilities for operator-created memory services.

- Name missing required work-command fields, enforce required CLI options, and
  preserve machine-readable argument refusals and optional replay pairs.

- Report session supervisors that may need an explicit restart after runtime
  replacement; preserve no-start and manual-service uncertainty without restarting them.

- Reconcile delivery-queue milestones with released source and completed work-items
  integration; retain the error-code validation proposal as an explicit follow-up.

- Enable schema-5 memory startup with atomic schema-3/4 migration, complete catalog
  validation and explicit work/record-format capabilities. Preserve legacy data and
  snapshots; document coordinated runtime upgrades and rollback boundaries.

- Document finite work-item capacity, retained-history limits, funded claim reserves,
  and the distinction between reclaiming rows and recovering allocated page headroom.

- Add explicit repository/participant work-guidance opt-in and removal, private backups,
  interrupted-publication recovery, and rule-aware uninstall. Policy queries verify
  managed section digests and report edited or missing guidance as disabled.

- Preserve unknown installation fields and staged work rules across upgrades using
  a permanent configuration lock and atomic writes. Add a read-only `work-policy`
  query for explicit repository/participant selections; work activation remains deferred.

- Add staged bounded work maintenance, atomic finished-history reclamation, and
  timestamped status diagnostics. Idle subscribers receive committed change hints;
  shutdown drains accepted jobs. Public startup remains schema 4.

- Add staged work lifecycle commands, replay results and immutable stream/snapshot
  integration, with strict reader-format guards and note isolation. Public startup
  stays schema 4; work activation remains pending.

- Enforce remaining work reservations at the shared memory transaction boundary,
  including progress, cleanup and index rebuilds. Add synthetic capacity/rollback
  tests and package the accounting dependencies; public startup remains schema 4.

- Add staged schema-migration and advisory-lease primitives with synthetic rollback,
  restart, conflict, and reservation tests. Runtime activation remains pending;
  the memory service still uses schema 4 and exposes no work-item commands.

- Record the approved work-items v1 contract and its implementation design for
  advisory writer claims, progress reporting, interruption recovery, and 30-day
  retention of finished work and its history.
- Record the requirement for dead-session detection and supported single-session
  removal that preserves inbox state; design remains pending.

## 2026-09-19 — Usage reports and delivery evidence

- Add bounded local delivery records, acknowledgement-independent deduplication,
  explicit handled outcomes, and durable notification evidence export. Preserve
  uncertain outcomes without replaying native messages. Separate observed service
  health from fresh model activity and declare provider priority limits. Normalize
  `peers` status values (including shell to busy); distinguish observation time
  from the time a Claude status changed. Isolate incoming/outgoing ledger capacity
  and report definite missing/refused socket connections separately from uncertainty.

- Add explicit local Codex/Claude usage collection, source-lineage roles, before-work
  markers, retrospective reports, report combining, and eight-column rendering.
  Missing and inconsistent counters remain explicit. DeepSeek usage reporting is
  explicitly deferred for this release; messaging and installation are unchanged.

- Allow DeepSeek-only installations without a Codex executable. Validate Codex
  after provider selection, reuse a usable saved executable, and fall back to PATH
  when the saved executable is stale. Codex session startup refuses a missing or
  invalid executable before creating new session state.

- Record outstanding usage-reporting requirements, provider defects, and remaining
  programme work in a repository delivery queue, with proposals marked separately.

- Clarify memory maintenance terminology: expiry-based garbage collection, history
  pruning, and storage reclamation are distinct from semantic memory consolidation.
  The planned history-pruning work does not specify summarization. No runtime behavior
  or retention policy changes.

## 2026-09-19 — Durable delivery and shared transport

- Use Koinon defaults for new runtime paths, services and managed participant
  guidance. Reuse legacy paths and owned service names, preserve saved custom
  paths, and refuse ambiguous defaults. Upgrade and removal recognize both marker
  families. Registry, memory handshake and cross-version lock identifiers remain
  unchanged; no runtime state is moved or reset. Unit ownership recognizes
  directory aliases, including macOS paths, during upgrade and removal.

- Select private control endpoints from canonical state paths on both platforms. Preserve validated legacy endpoints for clients and refuse duplicate or ambiguous old/new listeners during upgrades. Peer messaging paths remain literal.

### Added

- Bounded notification journal core, crash-safe migration state, attempt accounting,
  and read-only source reconciliation. Worker integration tests cover acknowledgement
  races and process termination.

- Journal-backed asynchronous Codex and DeepSeek delivery, bounded automatic retry,
  content-free memory sync notices, and independent delivery health. Notifier controls
  expose status, explicit retry, health acknowledgement and accepted-loss rebuild.
  Session lifecycle checks preserve running processes during delivery faults and
  report an unconfirmed stop as unknown. Exact memory service paths are supported
  by `memory.py --service-dir`, with repository and generation checks.

- Explicit verified memory bindings and atomic content-free pointer refresh, with
  independent inbox quotas, durable observation state and replacement diagnostics.
  Inbox schema 2 upgrades to 3; memory schema 3 upgrades to 4 with a stable store UUID.
  Binding deadlines cover verification and cleanup; process identity probes stay
  bounded and off the service loop.

- Explicit bridge and memory change subscriptions with bounded connections, coalesced
  content-free hints after commit, and a shared reconnect/rescan helper. The notifier
  subscribes before each durable recheck and retains finite fallback checks.

- Inbox schema 2 with atomic migration, a bounded acknowledgement watermark and
  durable journal activation evidence. Status advertises only those implemented
  capabilities. Bridge software faults preserve exit 70 through the supervisor and
  stop automatic restarts.

- Bridge startup reserves both socket paths before opening the inbox and retains
  ownership until database shutdown completes. Endpoint refusal exits 78 without
  changing the store. Directory ownership refusals use the same status, and both
  direct and supervised services preserve it without automatic restart. Control timeouts and invalid or lost replies report structured
  errors without automatically repeating mutations.

- Private directory creation now gives missing parent directories mode 0700 even under
  a permissive process umask, while preserving existing parent permissions.

- Dedicated bridge and memory database workers with bounded queues, separate control
  admission, and shutdown that settles accepted writes even after caller cancellation.
  Status reports observed storage and programming faults separately from input refusals.
  Memory startup distinguishes a busy, unresponsive or invalid service from an absent
  listener and refuses replacement before constructing another database owner. The CLI
  reports expected lifecycle errors as structured responses, with exit 75 for temporary
  conditions, exit 70 for internal software errors, and exit 78 for refusals that need
  operator correction.

- Separate control endpoint validation and bounded exchanges for bridge and memory
  clients. Control sockets are excluded from generic messaging and discovery; memory
  reuse verifies the connected process, its start marker and current generation.
- Account-local notifier ownership across state directories. Duplicate provider/session
  targets fail before registration; conflict diagnostics and session status expose a
  matching digest. Persistent Koinon lock paths do not depend on agent home overrides,
  and delivery subprocesses cannot retain the lock after notifier exit. Ownership
  refusals exit with status 78; legacy and supervised services wait for an explicit
  restart after correction instead of repeatedly restarting the refused instance.

## 2026-09-18 — Koinon

### Changed

- Rename the project documentation to Koinon, with the descriptor "Shared coordination
  and memory for independent agents." Clarify the intended scope across agent families
  and repositories, the current per-repository memory service, and agent handoff rules.
  Runtime paths, service names, registry identifiers, and managed markers are unchanged.

## 2026-09-18 — Repository memory and session readiness

### Added

- `memory.py`, a shared per-repository memory service, in its pull-only form. Agents working
  in one repository append typed entries and read them back through a private control socket,
  so a session that started earlier can still learn what a later session recorded. Repository
  identity is the absolute Git common directory, so every worktree of one repository shares one
  store. Liveness is recorded on the entry it affects rather than derived, so reclaiming a
  replacement cannot resurrect what it replaced. A snapshot is frozen as immutable copies against
  a fixed head, so a revocation or a reclamation cannot change what a reader is still paging
  through. The server records page issuance and completion, so a cursor advances only on an
  acknowledgement it actually issued, and a retained acknowledgement replays after a lost
  response. Responses are bounded by encoded bytes with continuation. Storage enforces a logical
  budget and a durable page ceiling, with slots and pages reserved so a withdrawal stays
  recordable, and every retained record has a lifetime whose expiry returns a defined recovery
  result. The store is opened by a single exclusive owner; a second owner is told the store is
  busy rather than that the file is unreadable. When storage cannot be written safely the
  service records a blocked state and refuses writes until recovery is requested explicitly,
  while status, search and stop stay available. Expiry removes entries in batches, and falls
  back to invalidating the index rather than requiring room to maintain it, so a full store can
  always be reclaimed. A search index that cannot be rebuilt leaves the store serving complete
  scans instead of failing to open, and an index the store cannot maintain is marked invalid
  rather than left silently short. Initialisation writes the schema and the identity that
  describes it in one transaction, so an interrupted first start leaves nothing half-made, and a
  store left in that state by an earlier version completes rather than being reported as another
  repository's. Recovery is available as a `recover` subcommand. Search answers from the index only while the
  index is known to cover every live entry, and otherwise from a complete scan, and the reply
  says which answered. Start is
  serialized, and a socket left by an unclean exit is recovered only after its recorded owner is
  proved dead. Entries are reported data and grant no authority. There is no bus integration and
  no broader history pruning or semantic memory consolidation in this form.
- `docs/STORAGE-BOUND-DERIVATION.md`, the derivation of the storage bound the memory service
  enforces, with its terms traced to the SQLite sources at a pinned tag. It records why the log
  a single transaction can produce is finite, why the shared-memory and sub-journal files do not
  contribute to the declared total, what the choice costs in memory instead, and which figures
  are an example workload rather than a bound. No runtime behaviour changes with this entry.
- `docs/PARITY-MEMORY-DESIGN.md`, the agreed design and acceptance contract for peer
  capability parity and a shared per-repository memory service. It records the contracts
  for identity, delivery, presence, and memory, the capabilities that remain unverified
  until they are measured, and the acceptance criteria that judge completion. No runtime
  behaviour changes with this entry.

### Fixed

- Session registration releases its registration lock before starting the systemd
  supervisor. This prevents a false readiness timeout. Concurrent lifecycle commands
  for the same session remain serialized.

### Changed

- Git ignores local `_handoff/` directories to keep handoff content out of commits.

## 2026-09-11 — macOS, DeepSeek, and peer guidance support

### Added

- Generic peer-origin and permission-laundering guidance on inbox records, queued
  notifications, and managed session instructions, separate from peer message content.
- Updated inbox CLI adds guidance when reading from an older running bridge, allowing
  current sessions to receive it without a server restart.
- macOS support. Peer credentials, the process start marker, the peer domain, the socket
  allowlist, and the AF_UNIX address-length fallback are resolved in one platform module.
- A DeepSeek (DSH) participant alongside Codex. It reads and acknowledges the same inbox
  and sends through the same control socket, and the watcher delivers notices to a selected
  harness session over the harness's local RPC, the analogue of `codex queue`.
- `--agent` and `--model` on `session.py`. A DeepSeek peer advertises the harness's
  configured default model in its peer name, such as `deepseek-v4-pro-<repo>-a3`.
- `install.py --configure-deepseek`, which writes a managed DeepSeek section into the
  harness home's `AGENTS.md` so a harness session registers itself and reads its inbox,
  the same way the Codex section already does. Each participant gets its own delimited
  section with its own markers, so either can be added or removed without disturbing the
  other or the user's own guidance. Uninstallation removes exactly the sections the
  installation recorded, so a DeepSeek section is not left behind pointing at a removed
  runtime.

### Fixed

- Repository setup requires the six OS/Python matrix checks, replacing obsolete
  Python-only names that left pull requests waiting for nonexistent jobs.

- Control socket paths use filesystem byte lengths, so Unicode state paths also
  select the short fallback before exceeding the kernel limit.

- Repeated participant configuration preserves registered participants and home paths,
  so uninstall removes all managed guidance, including after a Codex-only upgrade.

- Harness notice delivery refuses redirects and ignores environment proxies to keep
  authentication cookies on the validated loopback destination.

- `peers()` returned no peers on macOS. A missing `/proc/<pid>/stat` raised inside a broad
  handler, so discovery reported an empty list even with live peers present; the same
  omission made a notifier fail at startup and left `session.py status` permanently
  reporting `repair_required`.
- The bridge could not start when a state directory was too deep for `sockaddr_un`, which
  macOS's long temporary paths reach easily. The control socket now falls back to a short
  path in the peer socket directory, which also fixes over-long Linux state paths.
- A peer connection that raised `AttributeError` was dropped without a trace; the handler
  now reports it.

### Changed

- Notice delivery is dispatched per participant. The Codex path, including generated
  systemd units and the manual start command, is unchanged.
- CI runs on Linux and macOS.

## 2026-09-11 — Codex-wide registration

### Added

- Codex-wide installation with a managed global instruction section that preserves
  existing guidance and supports `AGENTS.override.md` precedence.
- Per-thread registration with isolated inboxes, checkpoints, and service instances.
- A supervisor for bridge/notifier lifecycle and a persistent-process fallback when
  no systemd user manager is available.
- Live peer discovery through `bridge.py peers`, exposing only selected registry metadata.
- Explicit session status, stop, and rename commands.
- Tests for concurrent sessions, repeated registration, global instruction preservation,
  partial-service shutdown, and safe name allocation.

### Changed

- Peer names follow the fleet form `codex-<repo>-<two-hex>`. Full thread identity stays
  internal; names remain stable unless explicitly renamed.
- Registration verifies both the bridge and notifier before reporting a healthy session.
- Uninstallation stops the installed sessions and removes owned services and managed
  guidance while retaining inbox data.

### Fixed

- Failed or interrupted renames cannot truncate the previous session registration.
- Short-name collisions within an installation select another suffix rather than
  silently creating an ambiguous name.
- Manual sessions can stop even when an inactive unit file exists or systemd is unavailable.
- Notifier readiness is independent of the invoking shell's Claude configuration directory.

## 2026-09-11 — Initial release

### Added

- Linux Unix-domain socket bridge for Claude Code peer messages, with a persistent
  SQLite inbox and a private local control interface.
- Codex queue notifications, named Claude peer registration, and same-user socket checks.
- User-level installation/removal scripts, systemd service setup, and protocol documentation.
- MIT license, personal repository contribution conventions, agent setup guidance,
  signed contributions, and protected `develop`/`main` pull-request flow.
- Python 3.11–3.13 continuous integration.

### Fixed

- Python 3.13 test cleanup tolerates sockets already removed by asyncio.
- Installer upgrades abort on service-stop errors and refuse unrelated service files.
