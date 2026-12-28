---
pdr: "006"
title: "Context Monitoring and Managed Handoffs"
status: draft
created: "2026-10-12"
updated: "2026-12-28"
authors:
  - "Robert Capps"
reviewers: []
supersedes: ""
superseded_by: ""
related_adrs:
  - "001"
related_pdrs:
  - "001"
  - "002"
  - "008"
tags:
  - flow
  - notifications
  - integration
  - error-handling
---

# PDR 006: Context Monitoring and Managed Handoffs

**Date:** 2026-10-12
**Status:** Draft
**Authors:** Robert Capps

---

## Executive Summary

Koinon currently observes context use for some families (the Claude status line, Codex
rollouts, the agy status line, #512, a launched OpenCode session's own server, #513, a DeepSeek session's harness, #514, and the Grok status line, #515) and shows it in `peer_status` and the dashboard. It does nothing when a session
nears its limit. Issue #196 asks for a managed cycle: the daemon watches context against a
threshold, asks the session over Koinon to write its handoff, and after the ready reply enters
the family's reset and pickup commands in the agent's own tmux pane.

The cycle is built (#196), from a plan that the maintainer approved at Gate A and Gate B. The maintainer's recorded words cover
Enable carry-over across a verified reset and terminal commands as a required part of the
cycle. The rest is requested in #196 or proposed in its plan.

---

## Table of Contents

1. Problem Context
2. Decision 1: Family defaults with a per-session Enable
3. Decision 2: Enable carries over a verified managed reset or same-host succession
4. Decision 3: Ask, wait for ready, then enter commands in the agent's pane
5. Decision 4: Verify the reset, report every step, and pick up through Koinon's own skill
6. Decision 5: A native check certifies the CLI version current then
7. Decision 6: A Grok `/new` erased before Enter stays unsubmitted
8. Statements this record does not adopt
9. Conclusion
10. Document History

---

## 1. Problem Context

### The Problem

Today the maintainer watches each terminal and runs the handoff, reset and pickup by hand.
A reset before the handoff, in the wrong pane, or without pickup context loses the session's place.

### Product Requirements

1. Compare each session's observed context use with a threshold (#196).
2. For an enabled session, ask it to write its handoff and wait for its ready reply.
3. Then enter the family's reset and pickup commands in its own pane, reading it after each step.
4. Show each step, wait and failure in the dashboard and the audit log, on Linux and macOS.

### Scope

Covers monitoring, enabling, the handoff request, terminal commands for reset and pickup,
verification and reporting. Inventory rows: C077, C078. Pane identity and general terminal
interaction are PDR 002. Handoff and pickup skills and the embedded catalog are PDR 008.

---

## 2. Decision 1: Family defaults with a per-session Enable

### Decision

The dashboard holds family defaults for context mode and threshold. Each session is off
until it is enabled; family defaults enable no session by themselves. A session can have its
own threshold, which replaces its family's threshold while it is set. The family settings, a
session's Enable and its own threshold change in the dashboard (login and CSRF token), with
`koinon context` on the command line, or by an agent session through MCP. Every change is
audited with its origin: the dashboard, `cli`, or `agent` and the calling session's peer name.
Claude defaults to the handoff cycle and Codex to its native compaction. The daemon starts a
cycle from a fresh, verified observation of the session: a context source at most two minutes
old that the daemon confirmed in the last 90 seconds. For unknown or stale context it shows the
reason, such as `context_unknown`, `source_stale` or `confirmation_stale`. In
`native_compaction` a Codex reading older than two minutes also counts when the daemon's newest
confirmation of it is caught up: the reader read the rollout to its end, the last record was
complete, no read failed and the last turn had ended. An idle Codex rollout records no new
reading, so an idle session above its threshold compacts without a new turn. The input then
waits for one more caught-up confirmation of the same rollout, size and turn, and right before
its first key the daemon reads the rollout itself: it types nothing unless the file and its size
are still the same. In `handoff_cycle` a Codex, OpenCode or DeepSeek reading older than two
minutes also counts when the daemon's newest confirmation of it, at most 90 seconds old and of
the same epoch, shows that it is current: for Codex the same caught-up mark; for OpenCode, in
one round, the reply that gave the reading is the session's newest message and
`GET /session/status` shows that session idle; for DeepSeek, in one round, the cycle adapter's
quiet-point check passes and the newest usage, with no model or context change after it, is
the reading's. For OpenCode and DeepSeek the daemon reads the source itself, so a failed read or
a read without that proof ends it at once. The Codex reader's report that ends its mark is best
effort: for up to 90 seconds after its rollout becomes unreadable, the last mark can still
start a cycle, whose own ready report and checks still apply. A Claude session's context comes
from its status line, which Claude Code runs on events. The status-line entry that `koinon setup claude` writes runs it at least every
30 seconds (`refreshInterval`), also while the session is idle, so an idle Claude session keeps a
fresh reading and gets its cycle at the threshold under the same clocks. This needs Claude Code
2.1.97 or later; Koinon does not check the version (Decision 5). A Grok session's context also
comes from its status line, which Grok runs on events. The `[ui.status_line]` table that `koinon
setup grok` writes has `refresh_interval = 30`, so Grok runs it every 30 seconds, also while the
session is idle, and an idle Grok session gets its cycle at the threshold under the same clocks.
Grok reads its configuration at startup, so a running session gets the interval when Grok starts
again. An earlier integer interval of 1 to 30 seconds stays; that range is Koinon's choice, not
one that Grok documents. An agy session's context comes only from its status line, which
Antigravity CLI runs when its state changes, so in `handoff_cycle` an idle agy session above its
threshold gets its cycle at its next turn, not while it is idle, and runs that turn with its full
context. Koinon has no verified status-line timer for Antigravity CLI 1.4.7 (the inspected binary
showed no timer setting, and idle timer behavior is not live-checked), its hook reports are not
retried, and it has no verified native record that shows the session idle with nothing after
the reading. [#571](https://github.com/rwcii/koinon/issues/571) keeps the idle goal open.

In Codex's `native_compaction` mode the same trigger makes the daemon enter Codex's own
`/compact` in the enabled session's pane while Codex is idle, once per crossing. A fresh reading
below the threshold after the submission confirms it; the Sessions page shows each compaction
and its result. Koinon edits no Codex configuration. A compaction that ends before the daemon
types anything, or because the context epoch changed, keeps the session's Enable, and the next
reading at the threshold can start another. A compaction that the daemon sent but cannot
confirm within 10 minutes, or whose submission it cannot prove, turns the Enable off, so the
daemon never types `/compact` twice for one crossing; the session then gets no compaction
until it is enabled again.

**Claude's native percentage (#908).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-04 00:23:37 UTC, decision board.
- **Context:** Claude Code 2.1.336 reported 348,135 tokens against a 1,000,000-token
  window for a session that it showed at 85%. In #908, the agents proposed using
  `context_window.used_percentage` when present, with counts as a fallback, or
  deriving the effective limit from it. [Issue #908](https://github.com/rwcii/koinon/issues/908)
- **Decision:** Robert approved the proposal to “use the valid native percentage
  for thresholds, retain raw counts” and “estimate headroom using current
  input and cache counts with the native percentage or a separately measured window.”
  Use a valid native percentage for thresholds when available. Keep
  the raw counts and use their ratio for thresholds when no percentage is available.
  For pickup headroom, use a separately measured window when supplied. Otherwise,
  estimate the effective window from the sum of the latest input, cache creation and
  cache read tokens divided by the positive percentage as a fraction. If the
  percentage is reported but the estimate is unavailable, report unknown. In the
  absence of a percentage, use the reported window when available.
- **Reason and scope:** The raw-count ratio would miss the observed 40% threshold.
  The headroom estimate uses the input components from the same status report as the
  percentage. These changes apply to Claude. Other providers retain their own observations.

**Claude effective context-window shrink detection and `autoCompactWindow` offer (#911).**

- **Source:** **Agents' design** prompted by Robert Capps's question in the terminal on
  2026-12-03 and his follow-up on 2026-12-04 ([issue #911](https://github.com/rwcii/koinon/issues/911));
  no separate maintainer decision was recorded for the detection thresholds, `doctor` exit
  status, surfaces, or install offer.
- **Date:** 2026-12-03 and 2026-12-04, terminal ([issue #911](https://github.com/rwcii/koinon/issues/911)).
- **Context:** Claude Code reduced its automatic compact window to roughly 400k tokens while
  its status line still reported a 1,000,000-token `context_window_size`. Setting
  `"autoCompactWindow": 1000000` in `~/.claude/settings.json` restored the 1M automatic
  compact window. The question was how Koinon should detect and surface the shrink and whether
  `koinon install` should offer to raise `autoCompactWindow`. The options were detecting the
  shrink from observed token counts vs reported window and offering an opt-in
  `autoCompactWindow` setting during interactive install, silently editing `~/.claude/settings.json`,
  or ignoring the shrink and relying on raw reported limits. Robert Capps asked (2026-12-03):
  "How do we handle the context window shrink in Koinon? Do we offer to increase it as part of
  the `koinon install` step if we detect the shrink?" On 2026-12-04 he added: "Koinon hands
  off at 400k tokens; the undisclosed change to 400k compaction/context has thrown the entire
  dev process for a loop. It was unacceptable that Anthropic made that change unannounced."
- **Agents' design:** Detect an effective-window shrink when a fresh Claude observation's
  `occupied_tokens / used_percent` (with `used_percent >= 5%`) falls below 80% of the
  reported `context_window_size`, and clear it automatically upon recovery. Track the
  Claude Code CLI version reported by `claude_statusline` (`version`) across fresh
  observations so a post-update effective-window drop is flagged only on real before/after
  version evidence, and surface detected shrinks immediately in `koinon doctor` (reporting
  `ok: false` and exiting non-zero while a shrink is present), `koinon install --plan`,
  `koinon context show`, `GET /v1/status`, and the dashboard (`Health` and `Sessions`).
  During interactive `koinon install`, whenever Claude is installed and `autoCompactWindow`
  is absent from `~/.claude/settings.json`, offer to add `"autoCompactWindow": 1000000`
  (naming the setting, not a model window) with an explicit statement of the consequence:
  larger requests, more cost, and higher latency per turn. Apply it only when accepted,
  leave any existing different value untouched, and keep thresholds as percentages.
- **Reason and scope:** Koinon must not depend on an undisclosed Claude Code default staying
  fixed; reporting the gap immediately lets the maintainer decide whether to opt into the
  1M automatic compact window. Applies to Claude Code installations and observations.

**Status-line findings in `koinon doctor` (#1102).**

- **Status:** Approved and in force for the #1102 doctor check.
- **Decided by:** Robert Capps, on Koinon's decision board.
- **Date:** 2026-12-21 15:24:51 UTC.
- **Context:** Issue [#1102](https://github.com/rwcii/koinon/issues/1102) asks doctor to report
  configured status-line mismatches and recovery steps. The options were to make a finding
  fail the command, as an effective-window shrink does, or to report it while preserving the
  previous exit status, as the feedback-survey check does.
- **Decision:** Robert Capps answered “Approved” to “Return `ok: false` and a nonzero exit
  when doctor reports `statusline_changed` or `statusline_unverified`.” This applies to
  configured Claude, Antigravity and Grok status lines in text and JSON modes. An absent or
  declined record or a missing settings file is unconfigured for this check.
- **Reason and scope:** An invalid configured hook can stop live context readings or cycle
  evidence. The exit status lets scripts detect the same finding that doctor reports to the
  user. The decision applies to doctor diagnostics. The check reads settings and status-line
  records without changing them.

**Per-model context handoff thresholds (#912).**

- **Decided by:** Robert Capps (direction to set handoff levels by model); precedence, clear
  semantics, and surfaces below are **agents' design**.
- **Date:** 2026-12-03, terminal ([issue #912](https://github.com/rwcii/koinon/issues/912)).
- **Context:** One family can run models with different effective windows or cost/latency
  profiles, so a single family percentage can hand off different models at very different
  token counts. The question was how to configure handoff thresholds per model alongside
  family and per-session thresholds. The options were adding a per-model layer between
  session and family (`session > model > family`), replacing family thresholds with model
  thresholds, or requiring per-session overrides for every session. Robert Capps stated
  (2026-12-03): "It also points out that we need to be able to set handoff levels by model,
  not just by family."
- **Decision:** Handoff thresholds can be set by model as well as by family and session.
- **Agents' design:** Support per-model handoff thresholds (`1..100`) via
  `koinon context model MODEL THRESHOLD|family` (the CLI clears with `family` and rejects
  `0`), MCP `context_model_threshold`, `POST /v1/context/model-threshold`, and the
  dashboard `Settings` page (API, MCP, and dashboard clear with `0`). Precedence is
  strictly **session, then model, then family**, using the session's fresh observed model
  ID (an unknown or stale model falls back to the family default for display and new
  admissions; for a native compaction already admitted on a model threshold, `mode_changed`
  and `threshold_changed` — including an edited or removed override for the admitted model —
  cancel first, a known `epoch_changed` cancels before unresolved-model deferral, and an
  unchanged override waits as `context_unknown`). `koinon context show`
  and `context_show` report configured model thresholds and each session's `threshold_source`
  as `session`, `model`, or `family`.
- **Reason and scope:** Allows tuning handoff percentages per model without overriding
  every session individually. Mode remains per-family.

**Dashboard Sessions probe bounds ([#1089](https://github.com/rwcii/koinon/issues/1089)).**

- **Status:** In force.
- **Decided by:** Robert Capps.
- **Date:** 2026-12-17 01:40 UTC, 01:44:49 UTC and 02:24:41 UTC.
- **Context:** The authenticated Sessions page could run past the server's 10-second write
  timeout and return a proxy 502 (EOF). The page probed each row in sequence, and each Codex
  rollout lookup scanned the session directory tree. Raising the timeout would leave that work
  on the request path.
- **Decision:** Robert reported the 502 and said “fix it.” His 01:44:49 UTC verdict was
  “Approved” on revision 1 of the cache and probe recommendation. It called for a
  “bounded cache, os.Stat verification before falling back to filepath.Glob” and per-session
  probes “concurrently with a bounded worker pool and a shared short context budget (well
  under the 10s WriteTimeout).” His 02:24:41 UTC verdict was “Approved” on revision 2 of
  the dialog follow-up. It said “Restore `waiting_prompt` dialog controls on timed-out rows
  in `internal/core/dashboard.go` and add timeout/slot-cap tests.”
- **Reason and scope:** Keep the Sessions page responsive without extending the connection
  timeout. Keep a waiting native dialog actionable when the page can still verify it, even
  if the row's availability probe took too long.
- **Agents' design:** Only the Sessions page caches Codex rollout paths, using 15-second hits
  and 5-second misses, with a fresh file stat for cached hits. Enable, admission and cycle
  execution resolve paths directly. The page preserves display order while probing with eight
  workers, a shared three-second budget and 16 concurrent reads across requests. An unfinished
  or slot-capped row retains stored cycle state and reports `probe_timeout`. Its Enable
  action remains available for a fresh check, and a Claude background subagent count shows
  unknown without a live read. An unfinished row at `waiting_prompt` gets an independent
  one-second dialog read, with eight concurrent fallback reads across requests. If that read
  does not finish, the page shows “native dialog: not read (reload to retry).” Completed
  probe rows keep their inline dialog read, and Choose still checks the cycle revision and
  dialog digest.
- **Provenance:** December 17 terminal report, cache and probe recommendation, and dialog
  follow-up described above. The old branch's fix-loop release was specific to that branch.
  The TTLs, worker counts, slot limits and display wording are implementation choices.

**Bulk context-on availability deadline ([#1100](https://github.com/rwcii/koinon/issues/1100)).**

- **Status:** In force.
- **Decided by:** Robert Capps.
- **Date:** 2026-12-21 04:11:31 UTC.
- **Context:** Checking selected sessions' cycle availability in sequence could exhaust the
  dashboard write timeout. When checks moved to a shared deadline, an unfinished check could
  be reported as an unavailable cycle. The options were to keep that refusal or report that
  the check did not finish.
- **Decision:** Robert answered “Approved” to this recommendation:

  > Use a distinct dashboard bulk context-on refusal code `context_probe_timeout` when a live
  > probe does not finish or cannot get a slot before the three-second probe deadline. Tell
  > the maintainer the check did not complete and to retry the refused selection. Keep actual
  > completed unavailable probes under `context_cycle_unavailable`. Preserve existing
  > validation precedence, selection order, signed partial notices and per-session audit.

  The signed partial result names the refused session and the per-session audit records
  `context_probe_timeout`.
- **Reason and scope:** An unfinished check leaves availability unknown. A completed check
  that finds no available cycle still gives `context_cycle_unavailable`. Existing refusal
  precedence and selection order apply. This decision covers the modifying bulk action.

**Bounded context show probes ([#1106](https://github.com/rwcii/koinon/issues/1106)).**

- **Status:** Approved for implementation and review.
- **Decided by:** Robert Capps, on Koinon's decision board.
- **Date:** 2026-12-21 19:48:56 UTC.
- **Context:** Serial session probes could exhaust the client timeout on busy hosts. The
  question was whether to authorize the local build and review of a fix before v0.13.16.
  The option presented was to replace the serial reads with bounded concurrent probes and
  add a regression test with many slow sessions.
- **Decision:** Robert answered “Approved” to the local implementation and review plan,
  including “bound and parallelize per-session probes in `context show` with a multi-session
  slow-probe regression test.”
- **Reason and scope:** Keep the read-only CLI and MCP context listings responsive as the
  number of active sessions grows.
- **Agents' design:** Each page shares the Sessions page's probe pool and three-second budget.
  A row whose probe cannot get a slot or misses the budget keeps its stored data and reports
  `probe_timeout`. A timed-out row at `waiting_prompt` can still read a dialog through the
  separate shared one-second dialog budget. The dialog does not verify the availability probe.

**Managed cycles without a held participant ([#1093](https://github.com/rwcii/koinon/issues/1093)).**

- **Status:** In force.
- **Decided by:** Robert Capps.
- **Date:** 2026-12-19 22:14 UTC, with the subagent and retirement decision on
  2026-12-20 00:11:48 UTC.
- **Context:** Codex's original handoff adapter required the requester to hold a participant
  address because only the new address holder could report pickup. Agy, DeepSeek, Grok and
  OpenCode adopted that requirement too. Sessions sharing a repository without roles could
  therefore lose managed context even in separate panes. The choices were to keep the
  requirement or identify the successor from the reset itself, to exclude subagents from
  one or both modes, and to keep the old peer inbox with its session or move it on pickup.
- **Decision:** On December 19 Robert directed, “an agent does not need a role to get context
  management” and “fix it.” On December 20 he approved refusing sessions marked
  `subagent: true` in both `handoff_cycle` and `native_compaction`, and retiring the
  cleared unheld requester when it holds no alias. Direct-to-peer messages remain in that
  session's inbox (PDR 001, Decision 6). Native-session claims remain with their owner
  (PDR 004, Decision 1).
- **Reason and scope:** A verified session can manage context without claiming a role or
  the repository's address. Subagents can share their parent's pane, so neither a clear
  nor a compaction may act there for the subagent. Applies to the five adapters, the
  shared admission, dashboard, effect and reporting paths, holder choice, Codex wake
  delivery, and the protocol, usage, storage and installed guide documentation. Shared
  handoff directories are tracked separately in [#1095](https://github.com/rwcii/koinon/issues/1095).
- **Agents' design:** Remove the five adapters' holder checks. Use the proven successor
  epoch and pinned host and pane, or DeepSeek harness target, in both status and the
  dashboard. Preserve address matching for held cycles and Claude. Keep the DeepSeek
  target fence on every cycle and its holder check and address-transfer wait for held cycles.
  A maintainer holder change fences address-bound cycles and cycles belonging to the chosen
  and former holders. Check the subagent flag at probe, Enable, admission under the write
  transaction, requester reports and the effect fence. Recheck the requester's binding
  when carrying Enable and monitor subscriptions, and retire it only while it is still
  bound there and alias-free. For a launched Codex requester, compare the timestamps of
  qualifying clear or reset events on the same binding with the latest thread proof. A
  definitely-unsent return to readiness resolves its clear intent and a timeout does not
  move the time of the clear evidence. Fund the additional retirement write with a 912-page
  terminal reservation and keep existing reservations.

**Provenance (#1093):** Robert Capps's December 19 terminal instruction set the policy
on roles. His December 20 verdict was “Approved” on revision 2. The two policy provisions
in the approved recommendation were:

> 1. Record maintainer approval in PDR 006 Decision 1 to refuse `subagent: true` sessions
>    in both `handoff_cycle` and `native_compaction` (`sessionProbe`, `setContextEnable`,
>    `admitContextCycle`, `cycleFence`, `requesterPinned`).
> 2. Keep retiring the cleared unheld requester on pickup (when it holds no alias) and
>    document in `PROTOCOL.md` and PDR 006 that direct-to-peer messages sent to the old
>    peer name do not transfer.

On December 19 at 23:13:57 UTC, Robert Capps gave the verdict “Approved” on revision 2 of
“Ship PR #1094 without changing handoff directories, and defer #1093 item 3 to a follow-up
issue.” The alternatives were to isolate concurrent bare sessions' handoff directories as
part of #1093, including the WDR 005 skill and upgrade changes, or to track that work
separately in [#1095](https://github.com/rwcii/koinon/issues/1095).

The adapters' reset and binding checks, holder-choice scope, effect fences, pickup binding
check, Codex event-timestamp comparison and storage accounting are the implementation
design described above.

**Provenance:** Monitoring, the threshold and per-session enabling: Requested in #196 (issue
body, "The cycle the user decided" and "Bounds"); a request record, no maintainer quote in
it. Family defaults with per-session enabling: Robert Capps, 2026-10-12, session transcript:
"Family defaults; enable each session (recommended)", the answer to the plan's choice of how
the cycle is enabled (relayed in #196 comment 6115978138). It decides that choice only. The
CLI and agent changes with audit, and the per-session threshold: Robert Capps, 2026-10-16,
#391, the request: "I'd like to be able to modify settings like enabling handoff and modifying
handoff type and thresholds from CLI and MCP. Sometimes I am not able to access the
console/dashboard, but I can SSH or ask an agent to enable its session (or one it's managing)
for handoff, and to change the threshold." Then "approved, allow CLI and agents with audit"
(#391 Decision 1), and "ok" to keep the family threshold with an optional per-session
threshold (#391 Decision 2). The
Codex default and freshness rule:
Proposed in the unpublished #196 plan draft (9206a1d); not decided. The daemon's trigger has
both; its code cites the #196 definition of done, approved at Gate B. Before #487 this record
gave the freshness rule as "only fresh, verified observations from the session start a cycle"
from the plan; #487 states it as what the trigger checks (#487 provenance under Decision 3).
Current observations: Shipped in PR #193 (merge commit a19bc2b); no maintainer decision found.
Koinon-triggered native compaction: Robert Capps, 2026-10-26, session transcript. The question:
"does the native compaction mode for context handoff actually perform the compaction?" The
answer was no: the mode did nothing at the threshold. Then: "I want an issue that FIXES the
gap." The intent, as recorded in #509: when a Codex session in `native_compaction` reaches its
threshold, Koinon makes Codex compact its context, so the mode does what its name and the
Settings page say. When a compaction turns the Enable off: Robert Capps, 2026-10-27, decision
board item COMPACT-ENABLE-509 (revision 1), "approved". The question: "Native
compaction: when does a compaction turn the Enable off? (#509)". The card listed the four rules
above, in that order, as rules 1 to 4 of PR #517, and recommended: "Approve the rules as they
are in PR #517. Rules 3 and 4 stop a second `/compact` for one crossing, also after a restart.
Rules 1 and 2 let a busy or changed session try again without your action." The choices were
to approve the four rules unchanged, or to decline and name the wanted rule for a new PR after
#517. The verdict decides these rules only. The confirmation rule (a fresh reading recorded after the submission's
receipt, before the deadline) and that a reading of another epoch ends a compaction
(`epoch_changed`) are implementation details of #509, agreed with the Codex peer; no
maintainer decision. An older reading of an idle Codex session: Robert Capps, 2026-10-29,
decision board item IDLE-COMPACT-564 (revision 1), "approved". The card
recommended: "in native_compaction, accept an older reading of an idle Codex session when a
caught-up read shows that it is current", with the input after a new caught-up confirmation.
The verdict decides that rule for `native_compaction` only; the two-minute and 90-second clocks
of the #196 definition of done stay for every other case. Context: a Codex rollout gets no new
`token_count` while the session is idle, so the reading of an idle session is always older than
two minutes, though it is still its current context (#564). Reason: a caught-up read shows the
same thing as the two-minute age. The Claude status line every 30
seconds: Robert Capps, 2026-10-29, decision board item CLAUDE-IDLE-566 (revision 1), "approved". The card
recommended: "koinon setup claude sets refreshInterval to 30 seconds in Koinon's status-line
entry", keeping an earlier valid interval of 1 to 30 seconds and an entry that the person
edited. Before the card, about a Claude Code version without the setting, the maintainer said
"in such a case, we can specify a minimum client version, and move on." (2026-10-29, session
transcript); the docs give 2.1.97, the version that added the setting. Context: Claude Code runs the
status line on a new event, so an idle Claude session's reading got older than two minutes, and
a crossing while it was idle got no cycle (#566). Reason: the defect is that the source of an
idle session reports nothing, not the two-minute clock; each 30-second run is a new reading. An older reading of an
idle Codex, OpenCode or DeepSeek session in `handoff_cycle`: Robert Capps, 2026-10-29, decision
board item PULLED-IDLE-569 (revision 1), "approved". The card
recommended: "in handoff_cycle, accept an older reading of an idle Codex, OpenCode or DeepSeek
session when the reader shows that the reading is current", with the proof of each reader above
and the 90-second Codex window as a stated limit. The verdict decides that rule for
`handoff_cycle` and these three families only; `native_compaction` stays as IDLE-COMPACT-564
decided. Context: the reading of an idle session in each of the three families gets older than two
minutes, though it is still its current context (#569). Reason: for these sources, a read that
shows the session idle with nothing after the reading shows the same thing as the two-minute
age. Review when: the DeepSeek live check runs in its development container; until that run,
the DeepSeek idle trigger is unverified (#514). The Grok status line
every 30 seconds: Robert Capps, 2026-10-29, decision board item GROK-IDLE-568 (revision 1), "approved". The card
recommended: "koinon setup grok also owns refresh_interval and sets it to 30 seconds", keeping an
earlier integer of 1 to 30, the restart of Grok after setup, and, for a record saved before the
interval was owned, the interval in the file at the upgrade as the one that removal restores. Context: Grok's documentation says that an idle session does not re-run the status-line script,
so an idle Grok session's reading got older than two minutes (#568). Reason: with the timer,
each 30-second run is a new reading from Grok.
The Grok live check of the card was done on 2026-10-29 with Grok Build 1.0.50 on Linux
at branch head 1448548: setup wrote `refresh_interval = 30`, and an idle session in
`handoff_cycle` stayed `below_threshold` in ten `koinon context show` readings over 162 seconds
(docs/sprints/2026-10-12-context-handoff/evidence.md, "Grok idle status line (#568)"). An idle
agy session gets its cycle at its next turn: Robert Capps, 2026-10-29, decision board item
AGY-IDLE-568 (revision 1),
"approved". The card recommended: "partial fix of #568 for agy: the docs say that an idle agy
session gets its cycle at its next turn, and a new issue keeps the idle goal open", with no agy
idle reader and no trigger change; [#571](https://github.com/rwcii/koinon/issues/571) holds the rest of
the goal. Reason: Koinon has no verified status-line timer for Antigravity CLI 1.4.7, its
hook reports are not retried, and no verified native record shows the session idle with nothing
after the reading. Review when: a verified Antigravity status-line timer exists, or a native
record ties a reading to a closed turn with its model and window (#571).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Derive the window for threshold checks | Infer a window from Claude's count and percentage | The native percentage directly states threshold usage. An estimate is useful for headroom |
| Family-wide enable | Turning on a family enables all its sessions | Replaced by the per-session choice recorded on #196 |
| Per-session settings only | Each session sets its own mode and threshold | More dashboard work for the same values; a per-session threshold that replaces the family's is adopted (#391) |
| Dashboard-only changes | Only the dashboard changes the settings and the Enable | The maintainer cannot always reach the dashboard (#391) |
| Require the participant address | Make every simultaneous managed session take a role | A proven reset can identify its successor without a held address (#1093) |
| Refuse subagents only in handoff mode | Allow native compaction on a subagent's pane | The pane may be shared with its parent in either mode (#1093) |
| Move unread direct messages | Transfer the retired peer's inbox to its successor | PDR 001, Decision 6 keeps peer inboxes with their native sessions (#1093) |
| Raise the server write timeout | Give serial Sessions probes longer to finish | Leaves repeated directory scans and serial waits on the request path (#1089) |
| Disable Enable on a timed-out row | Treat an unavailable display probe as an unavailable cycle | The Enable action can run its own current checks (#1089) |
| Mark a timed-out row verified | Reuse the stored cycle view as proof of current availability | Stored cycle state provides no current adapter evidence (#1089) |
| Report an unfinished bulk context-on check as an unavailable cycle | Return `context_cycle_unavailable` when the bulk probe stops at its deadline | An unfinished probe leaves availability unknown. A distinct refusal tells the maintainer which selection to retry (#1100) |
| Keep the previous doctor exit status | Report the status-line finding while keeping the exit status, as the feedback-survey check does | A configured hook can stop live context readings or cycle evidence. A nonzero exit lets scripts detect the finding (#1102) |

### Rationale

1. Defaults avoid repeating settings; a per-session switch keeps the cycle on only where
   the maintainer turned it on.

### User Impact

The maintainer sets mode and threshold once per family and turns the cycle on per session,
from the dashboard, a shell or an agent; a session can keep its own threshold.

---

## 3. Decision 2: Enable carries over a verified managed reset or same-host succession

### Decision

A session's Enable carries over to a proven managed successor. The successor of a held cycle
or a Claude cycle proves the same pane and participant. An unheld agy, Codex, DeepSeek, Grok
or OpenCode cycle proves the successor's exact native epoch in the pinned pane or harness,
as recorded in Decision 1. If the unheld requester has moved when pickup completes, it keeps
its own Enable and subscriptions. Enable also carries over on a successful succession with evidence `same_host`, when the host process, the pane (including
its tmux socket) and the participant stay the same (#621). A different pane or participant,
or a succession with evidence `host_cleared` or `same_pane` outside the existing managed-reset
proof, does not carry it. A failed or uncertain cycle otherwise ends the Enable; the
maintainer enables again, and
the new Enable lets the next fresh reading at the threshold start a cycle in the same epoch
(#584). Under the October 31 exception, a cycle that times out while it waits for the ready
report, before Koinon entered any input in the pane, keeps the Enable once in each context
epoch. A second such timeout in the epoch ends the Enable, a new Enable gives one more
retry, and the next cycle starts only after the session reads its own inbox after the
timeout. The December 3 Antigravity exception is recorded below.

The same-host carry-over keeps the session's own threshold and its ready-timeout retry state.
A spent retry stays spent in the same native context epoch, and an inbox read still owed in
that epoch is still required. A fresh epoch gets its own retry. An unfinished cycle stays on
the retired session and ends under its existing outcome rules; it does not continue on the
successor through this succession. Only the successor's own fresh, verified context reading
can start its next cycle. This is implemented in #621. The existing freshness and
terminal-input rules still apply.

**Refusal while Enable carry is pending (`cycle_carry_pending`, #926).**

- **Agents' design** (defect fix under Decision 2's Enable carry-over rule; [issue #926](https://github.com/rwcii/koinon/issues/926), 2026-12-04):
  While an in-flight managed cycle is at `reset_verified` or `waiting_pickup` and carrying its
  predecessor's Enable to the active successor, the dashboard `Sessions` page shows
  `carry pending (waiting for pickup completion)` and omits the `Enable` button, and any
  attempt to enable that successor through the dashboard, bulk action, CLI, or MCP refuses
  with `cycle_carry_pending` and writes nothing until pickup completes or ends.
- **Reason and scope:** Prevents creating a second `context_enables` row that competes with
  the in-flight carry while keeping Decision 2 unchanged (a failed pickup still ends the
  Enable). Applies to `context_enable` across dashboard, CLI, and MCP.

**Dashboard Enable fence and signed bulk refusal notices (#907).**

- **Status and source:** No maintainer decision found; **agents' design** (2026-12-04,
  [issue #907](https://github.com/rwcii/koinon/issues/907)).
- **Context:** Dashboard `context-enable` previously refused any session whose registration
  revision changed between page load and submit (`revision_changed`). Because active sessions
  periodically renew their registration without changing identity, host, or pane, a renewal
  caused the maintainer's Enable click to fail. The options were to keep refusing all
  session-revision changes, drop the concurrency guard, or accept a moved session revision
  when a 64-hex fence over the session's address, host, and pane still matches.
- **Design and reason:** On dashboard single and bulk `context-enable` actions, Koinon
  accepts any moved session revision when the 64-hex fence over address, host, and pane still
  matches (which checks those fields rather than proving the change was a plain renewal),
  while still requiring the Enable revision itself to match
  (`Store.setContextEnable` in `internal/core/context_policy.go`, called from
  `internal/core/dashboard_actions.go`) and
  refusing `revision_changed` when address, host, or pane changed. Bulk action partial-refusal
  notices are authenticated with a length-prefixed signature under a refusal-only key so
  arbitrary query strings cannot forge a refusal banner.

**Provenance (unheld managed pickup):** Robert Capps's December 19 and 20 decisions on
#1093 are recorded under Decision 1. The binding recheck at pickup and the controlled carry
of Enable to the proven successor implement that scope.

**Provenance (same-host succession):** Robert Capps, 2026-11-05, decision board item
`ENABLE-SAME-HOST-621`, revision 1, "approved"
([#621](https://github.com/rwcii/koinon/issues/621#issuecomment-6665010648)). The question was
whether Enable should survive an MCP-server restart that registers a new native session in
the same host and pane, taking the same participant address. Before the fix, Enable stayed on
the retired session, and an above-threshold successor got `not_enabled`. The card recommended:
"A succession with the evidence `same_host` keeps the Enable when the pane and the participant
are the same." Before #621, the rule kept Enable carry-over limited to a verified managed reset,
requiring the maintainer to enable the session again after such a restart. The approved scope
is `same_host` with the same pane and participant; other succession evidence does not gain
carry-over. The reason is that this restart changes neither the host process, the pane nor
the participant, so it continues the same work without a new Enable action.

**Provenance (ready timeout):** approved on the decision board, Robert Capps, 2026-10-31
(READY-TIMEOUT-ENABLE-487),
after the note "do the complete/correct fix." on
CYCLE-NO-NEW-WORK-487. Intent:
Koinon reset nothing in that case, so the Enable stays on, and the managed cycles do not stop
until the maintainer notices. Context: on 2026-10-31 a cycle request reached a session during a long
turn, and the session read it after the 15-minute ready wait. The timeout turned the Enable off,
though Koinon had entered nothing in the pane (#584). The other option: keep this decision as it
was, and enable the session again after each timeout. Scope: only a ready timeout before any
pane input. At the time, every other end of a cycle kept the rule above. The December 3
Antigravity decision below adds a case.

**Antigravity `ready_timeout.history_unread` (#897):**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-03, 00:26:34 UTC, in chat with the coordinator.
- **Context:** An Antigravity transcript with skipped `step_index` values before the ready
  report failed at `ready_timeout.history_unread` and silently turned Enable off. The
  coordinator proposed the #897 fix for the next bundle: “output from a background task
  does not count as new work after the ready report; an end like this keeps the cycle
  setting on.” The coordinator also asked whether to turn that session's cycles back on.
- **Decision:** Robert replied, “yes, and the issue (and fix) should reflect the actual
  issue discovered”. An Antigravity cycle that ends at `ready_timeout.history_unread`
  before any pane input keeps Enable. The alternative was to keep the earlier rule and
  require the maintainer to enable the session again after this timeout.
- **Reason and scope:** The unread-history timeout ends the current cycle without silently
  disabling future eligible cycles. The exception applies to Antigravity and this pre-input
  failure reason.
- **Implementation (agents' design):** The transcript parser accepts strictly increasing
  `step_index` values with gaps through the ready report and requires contiguous indices
  after it so a missing step cannot hide a user input. The cycle records `enable_kept` with
  reason `ready_timeout.history_unread` and preserves the separate `waiting_ready_timeout`
  retry. During the same daemon run, the crossing stays selected until a new epoch or a
  reading below the threshold clears it. The daemon keeps that crossing in memory. After
  restart a fresh eligible reading may start a cycle in the same epoch.

**Provenance:** Robert Capps, 2026-10-12: "gate A approved, and enable carries over as you
recommend, gate b 145 approved.  the rest come after" (#196 comment 6116403721), answering
the recommendation quoted in that comment.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Enable ends at every reset | The maintainer re-enables after each cycle | Not chosen; the maintainer took the recommendation |
| Keep carry-over limited to a managed reset | An MCP-server restart on the same host needs Enable again | The maintainer approved same-host carry-over when the pane and participant stay the same (`ENABLE-SAME-HOST-621`) |
| Carry over on any successor | Follow the participant to any new session | Not recommended; a different pane is not proven to be the same agent |

### Rationale

1. A proven successor in the pinned pane or harness can continue the managed work. Held and
   Claude cycles prove the address holder. Other unheld cycles prove the successor epoch.

### User Impact

A long-running session keeps its cycle across proven resets without re-enabling, including
when an unheld cycle identifies the next native session by epoch. If the old peer is retired,
direct messages and native-session claims stay with it. A same-host MCP-server restart in the same pane and participant
also keeps Enable; it starts a new cycle from a fresh reading rather than resuming an
interrupted one.

---

## 4. Decision 3: Ask, wait for ready, then enter commands in the agent's pane

### Decision

At the threshold, Koinon asks the session to start its handoff through `overwatch`, a
reserved system identity like `maintainer`, with its own sender and never maintainer origin.
No native session registers, aliases or holds that name. The request identifies its cycle
and the maintainer's Enable; its system origin comes from stored metadata that only the daemon
sets. A wake notice whose range holds the request ends with "Managed context-cycle request ID:
answer it before other work."
(RESTORE-STEPS-487).
The agent
pauses its work at an appropriate stopping point, starts no new work, writes its handoff,
replies that it is paused and ready, and stays idle; Koinon takes the ready reply from the session that it asked. After the reply, Koinon enters the family's commands in the
agent's own pane, proven as in the #156 rename (the pane process is an ancestor of the
agent's host with no other agent between them): `/clear` then `/koinon-pickup`, or `/clear`
then `$koinon-pickup` for Codex (Decision 4), with no appended task text (PDR 002, Decision 4);
for Codex the clear step
also enters the local `/status`, whose card names the new thread for the reset proof (#196
chunk 04). It reads the pane
after each step and handles prompts or alerts shown during the cycle (PDR 002, Decision 2). It
reports an outcome it cannot reconcile rather than counting it as a completed step. Koinon
enters only the family's fixed commands.
The ready reply is the signal that the session is ready for its handoff (#417): from the
reply until the cycle ends, Koinon's own wakes to the session wait, and the commands go in
once the session is at its prompt with an empty input line. A background task that the
session leaves running does not hold the cycle back; a turn in progress, a draft and a native
dialog do. When the session does not become idle after its ready reply,
`overwatch` asks it again to pause and hand off, under a new revision, within the cycle's
lifetime and event bounds (#431). A Claude session whose background subagent finished after
the ready reply is asked again at once, without a clear: its result came to the session after
the handoff (#456). A Claude subagent that still runs does not hold the cycle back: the clear
does not stop it, and it gives its result to the new conversation; a Claude session at its
prompt whose registry says busy only because such a subagent runs is ready for the clear and
the pickup (#533). Koinon reads only the file times of the session's subagent transcripts,
compared with the ready report itself, and whether each one's meta file says it finished; a
dialog resolved after it does not move that time. A transcript directory that cannot be read
in full keeps the session from the clear.
A session that had a conversation turn after its ready reply, such as the maintainer's message
and its answer, is asked again the same way, without a clear: the handoff does not hold that
exchange (#592 for Claude and Codex, #593 for agy, Grok, OpenCode and DeepSeek). Koinon reads
the record types and times in the session's own record back to the ready reply, never its text,
before the clear and again right before the clear's input: the Claude transcript, the Codex
rollout, the agy transcript, the Grok event log, the OpenCode session's messages and the
DeepSeek history. A record that cannot be read back to the ready reply keeps the session from
the clear. A Grok prompt queued during a running turn is in no file until its turn starts, so
while the pane shows the queue the session is kept from the clear too. An unread record and a
queued prompt on an idle pane ask for no new handoff: the cycle waits. A queue during a running
turn is a running turn: a ready stage that times out on it asks again, as for any family
(GROK-RUNNING-QUEUE-593).
The handoff that the ready reply names is in the session's own handoff directory of the main
checkout: the directory that the Handoff path fact of the repository's
`.koinon/skills/handoff.md` names, else `_handoff/<agent>/`, where the agent is the family with
the launch's role, not the participant address. A session registered without a repository,
such as one that coordinates several repositories from their parent directory, uses its
registered directory in place of the main checkout, and Git checks nothing there (#485). The
request names that directory, and a ready reply that a check refuses says which check and
which directory (#468). The cycle keeps each refused ready reply with its code and text, and a
ready timeout after one names the refusal's code; the Sessions page lists them (#485). The request also
names its ready deadline as a UTC time. It asks a Claude session not to stop or wait for its
background subagents, and to list each one that still runs in the handoff with its task and
where its result goes (#533); it asks other sessions to stop background subagents that will
not finish with enough time left to update the handoff and report ready by then. For a Claude
session at that stage, the Sessions page shows how many of its background subagents are still
running (#467).
The session's live work claims last through the cycle: admission extends them to a minute past
the cycle deadline, and a renewal during the cycle keeps that expiry (#489).
The new session has five minutes from the pickup input to report its pickup (`waiting_pickup`);
all other stage deadlines and the cycle's 30 minutes are unchanged:
Robert Capps, 2026-10-27, decision board item PICKUP-WAIT-525 (revision 1),
"approved". The question: "Make the pickup deadline longer than 2 minutes? (#525)". The card
gave the #514 DeepSeek pickups, 81 s, 106 s and 115 s, and one over 120 s that failed with
`waiting_pickup_timeout` while the new session finished its pickup after the cycle ended, and
recommended: "Make the `waiting_pickup` limit 5 minutes for all families. The full cycle limit
(30 minutes) does not change. A slow pickup then completes. A pickup that stops still ends the
cycle." The verdict changes this one #196 limit of Gate B.
The cycle stops with a shown reason when no ready reply
arrives in time, the pane cannot be proven, or the bounds end it while the session stays busy;
the reason names what Koinon last saw in the pane. Entering commands in the
tmux session is a required part of the cycle, not an exception.

**Provenance (start no new work):** approved on the decision board, Robert Capps, 2026-10-31
(CYCLE-NO-NEW-WORK-487), with the note "do the complete/correct fix." Context: #487 (v0.5.0)
removed "and start no new work" from the request and the guide as limit text, and a session
then did other work before its ready reply, so its cycle failed at the ready deadline. The
options: put the sentence back, or keep the text. Reason: the sentence is a step of the cycle,
not a safety limit. It does not help when the request arrives during a long command; the ready
timeout rule of Decision 2 covers that case.

**Provenance (restored steps):** approved on the decision board, Robert Capps, 2026-11-01
(RESTORE-STEPS-487, revision 3). Context: Robert Capps asked on 2026-10-31: "what else did you
change in prior versions that would cause this kind of failure?" An audit of the #487 commits
(v0.5.0) found procedure steps that were removed as limit text. The card put back four: the wake
notice "answer it before other work", the handoff skill's stop on `not ready`, the pair skill's
hand-over and no-swap conditions, and the pickup skill's catalog digest check (Decision 4; WDR
003, Decision 2; WDR 005, Decision 1). The other option: keep the text as it was. Reason: each
is a step of a procedure, not a safety limit. The card's separate choice, five lower-impact
steps from the same audit, was not part of the approved recommendation, so those texts stay as
they are.

**Provenance:** Robert Capps, 2026-10-12: "it also needs to enter commands in the tmux session
for context management handoffs." (#196 comment 6117338153). The steps, commands and stop
conditions: Requested in #196 (issue body); a request record. The ready-reply form: open in
#196 ("To decide in the plan"). The directory of a session without a repository and the kept
refused replies: Requested in #485 (issue body, Expected option 2, and the comment with the
dashboard view of the failed cycle); a request record. The claims that last through the cycle:
Requested in #489 (issue body, Expected option 1); a request record.

Before #487 this decision said that the cycle handles prompts "under the maintainer's existing
authorization and native permissions", that "a peer body claiming that identity carries no
system origin", that "a peer cannot reply ready for another session" and that "Peer text is not
entered". No maintainer source was found for that wording. The #487 review listed three limits
and proposed to keep them; the question was whether to keep them or to remove them too.
Robert Capps, 2026-10-25: "remove all limit text.  remove all of the caveats, controls, etc.  the
agents have their own built in safeties, they do not need you adding more complications."
([#487 comment 6401405382](https://github.com/rwcii/koinon/issues/487#issuecomment-6401405382)).
Reason: limit text with no source makes agents of different families refuse each other's work.
Scope: agent-facing text, skills, setup blocks and the docs and records that restate them. The #487 audit lists the code
refusals for a separate decision (#493). The decision now says what the daemon does: it reads the
origin from stored metadata, takes the ready reply from the requester and enters fixed
commands. The checks that the daemon makes stay as facts: the ready deadline and the request
text, the handoff directory, the subagent transcript times and the full read of their
directory, and the pane proof. The per-session Enable, the overwatch sender and the pause and
ready steps keep their sources and stay.

Ready reply as the signal: Robert Capps, 2026-10-20, after two cycles on an active machine
failed with `ready_timeout`: "sessions won't ever idle on an active machine due to peer
notifications. the machine needs to be able to tell koinon it's ready for handoff. that was
the original design." ([#417](https://github.com/rwcii/koinon/issues/417)). The intent: the
session's ready report, not an idle state that an active machine never reaches, lets the
cycle go ahead.

Pause, then repeat: Robert Capps, 2026-10-20, after watching a v0.3.2 cycle in which the agent
wrote its handoff and went on to its next work item. No question or options were put to the
maintainer. The words followed Claude's report that the clear waits for an idle prompt that
an active agent never reaches, with a proposed fix that changed only the request, guide and
ready texts: "the process needs to be a koinon
overwatch message to the agent that needs to cycle, asking it to pause at appropriate stopping
point, write a handoff, and then respond to overwatch that the agent is paused and ready. then
overwatch verifies the agent is idle, and runs the clear/koinon-pickup. if the agent does not
idle it needs to repeat the pause/handoff request again."
([#431](https://github.com/rwcii/koinon/issues/431)). The intent: an active agent is asked to
pause, not left to reach idle by chance, and the cycle asks again when it keeps working.

Subagent work after the ready reply: Robert Capps, 2026-10-22, after a Claude session with
running subagents reported ready: "but when the subagent finishes it will have an invalid
handoff.", then "you can reproduce the conditions locally and figure out how to manage this"
([#456](https://github.com/rwcii/koinon/issues/456)). The intent: a clear never restores a
handoff that lacks work done after it. Asking again on a newer subagent transcript is the fix
that #456 proposes; no maintainer decision on it found.

A turn after the ready reply: Robert Capps, 2026-11-03, after Koinon cleared a session of another
project in cycle 55bec803 seconds after the maintainer's message and the session's answer: "the
handoff process is wiping out active sessions on this box. see the last session with
[another project]", "I was mid conversation when the clear was dropped on the agent", "no handoff"
([#592](https://github.com/rwcii/koinon/issues/592)). Robert Capps, 2026-11-03, decision board
item TURN-AFTER-READY-592 (revision 1), "approved", no note. The question: "Do not clear a
session that had a new conversation turn after its ready report; ask for a new handoff
(#592)". The card recommended: the Claude adapter reads only the type and time of the
session's transcript entries newer than the ready report, and the Codex adapter the same in its
rollout; a user prompt or a delivered message after the report means the handoff is out of
date, and the controller does not clear and asks for a new handoff, as for a subagent that
finished after the report (#456), within the usual request limit and deadlines; a transcript
that cannot be read means no clear; agy, OpenCode, DeepSeek and Grok follow in an issue
(#593). The second read right before the clear's Enter is from the pair's review. #593 applies
the same decision to those four families; its native reads, Grok's queue and the waits without a
new request for an unread record or a queued prompt are from the pair's review. The intent: a
clear never drops a conversation that came after the handoff.

A Grok queue during a running turn: the #593 criteria said that while the pane shows the queue,
the cycle sends no new request. The pair's review found that a queue during a running turn
cannot wait that way: `input_queued` does not ask again, so at the ready stage's 2-minute
deadline it would fail the cycle and end the Enable during a long turn. The card recommended
that the pane stays `turn_running` also with a queue, so the cycle asks again at the deadline,
and the queued turn asks again when it starts; the alternatives were `input_queued` as written,
and a wait without a deadline failure in the shared cycle deadline logic. The maintainer
approved it on the decision board on 2026-11-03, with no note (GROK-RUNNING-QUEUE-593). The
intent: a long turn with a queued prompt does not end the Enable, and the clear never runs while
a turn runs.

Background subagents through the clear: Robert Capps, 2026-10-27, after a Claude session
planned to stop its running review subagents before its cycle: "context handover won't
interrupt the review agents", then "file an issue on koinon to have it clarify this guidance";
after that cycle asked again six times while two subagents ran and the maintainer ran the
cycle by hand: "I consider that a failed handoff"
([#533](https://github.com/rwcii/koinon/issues/533)). The intent: a Claude session's running
subagents are neither stopped nor waited for, and the cycle completes without the maintainer.
Robert Capps, 2026-10-27, decision board item SUBAGENT-CLEAR-533 (revision 1), "approved". The question: "Let the managed cycle clear a Claude session while its background
subagents run? (#533)". The card gave the native check with Claude Code 2.1.311 (`/clear` runs
at once in the background-agent wait, the subagent finishes after it and its result arrives in
the new conversation) and recommended: the clear when the pane shows only that wait, the input
line is empty and the subagent records show running subagents; a new request only for a
subagent that finished after the ready report (#456); and request and guide text that says not
to stop or wait for the subagents and to list each running one in the handoff. The other option
on the card: "If you decline: the session must stop its subagents or wait for them before the
clear, as today."

Handoff directory and refusal detail: found on 2026-10-23, when a session's three ready replies
were refused while its handoff was in a directory named after its participant address; the
maintainer: "diagnose, this may be another handoff failure scenario", then "let's work
through all open items to prepare for the next release"
([#468](https://github.com/rwcii/koinon/issues/468)). The intent: a session can see why its
ready reply is refused and correct it. Reading the Handoff path fact, and naming the check
and the directory, are the design of #468; no maintainer decision on them found.

Ready deadline in the request: Robert Capps, 2026-10-23, after a session held its ready reply
for its subagents and the Sessions page showed only `waiting_ready`: "[another project] is mid
handoff, and looks to be waiting for overwatch to take action. nothing is happening.", then
"yes, watch it and file the issue" ([#467](https://github.com/rwcii/koinon/issues/467)). The
intent: a session can plan its stop against the real deadline, and the maintainer can see why
a cycle waits. The deadline text, the stop rule and the subagent count are the design of #467;
no maintainer decision on them found.

Sender provenance: Robert Capps, 2026-10-13, answering the recommendation for a distinct daemon
sender: “I agree, let's call it "overwatch"”
([record](https://github.com/rwcii/koinon/issues/196#issuecomment-6136143253)); then “its a
reserved system identity as well” ([record](https://github.com/rwcii/koinon/issues/196#issuecomment-6136161569)).
Gate B approves the reviewed three-chunk plan with the sender addition
([record](https://github.com/rwcii/koinon/issues/196#issuecomment-6136155493)). Eventual
agentic capabilities are future context, outside this managed-cycle deliverable.

**Signal-driven cycle controller cadence and 5-minute trim (#959 — agents' design).**

- **Status and source:** No maintainer decision found. Agents' design within the 2026-12-06
  sprint Cost scope (`docs/sprints/2026-12-06-unattended-agents/decision.md`, Acceptance 7;
  `docs/sprints/2026-12-06-unattended-agents/definition-of-done.md`, Cost; `chunks/07-cpu.md`).
- **Design and reason:** The options considered were keeping the unconditional 1-second
  controller tick and 1-minute trim, removing the fallback timer entirely, or signalling on
  cycle write commits with a 60-second idle fallback and a 5-minute trim. Polling SQLite every
  second and trimming finished cycles every minute burned idle daemon CPU when no cycles were
  active, while removing the fallback risked missing a deadline or dropped signal. The
  controller therefore wakes immediately from its 60-second idle wait on cycle write signals
  (writes while a cycle is already active run on the 1-second active tick), runs every 1 second
  while any cycle is active or after a step error, falls back to every 60 seconds when idle, and
  trims finished cycles every 5 minutes (`cycleActiveDefault`, `cycleIdleDefault`,
  `cycleTrimInterval`). Scope is `internal/core/context_cycle_controller.go`,
  `internal/core/storage.go`, `PROTOCOL.md`, and `docs/CONTEXT-CYCLE-STORAGE.md`.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Maintainer resets by hand | Koinon only alerts | The manual work #196 removes |
| Reset without a ready reply | Enter commands at the threshold | Can reset before the handoff is written |

### Rationale

1. The ready reply puts the reset after the handoff; pane proof and read-back target the
   right session and catch an unexpected screen.

### User Impact

The maintainer sees a session hand off, reset and pick up without typing in its terminal.

---

## 5. Decision 4: Verify the reset, report every step, and pick up through Koinon's own skill

### Decision

**Continuation after a bounded pickup (#909).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-04 00:23:37 UTC, decision board.
- **Context:** The agents proposed the turn boundary in #909, as quoted in WDR 005,
  Decision 2. To implement it, Koinon could wait for an independent wake or
  queue a continuation with the completed pickup. [Issue #909](https://github.com/rwcii/koinon/issues/909)
- **Decision:** Robert approved the proposal to “end that turn and deliver one
  content-free continuation to the verified successor.” The proposal also says to
  “add exact recommended guide-section permissions for Agy and OpenCode, and
  document the existing session-level approval flow for DeepSeek.” The explicit
  `resumed_next_turn` outcome commits the cycle result
  and one continuation message together. Normal wake delivery reaches the verified
  reporting session through its own inbox. A retry returns the same receipt.
  Recommend the exact managed-cycle guide command for Agy and OpenCode and use
  DeepSeek's existing session-level approval flow for its bounded commands.
- **Reason and scope:** A queued continuation starts the work turn on an unattended
  session. The wake and its message contain no private report text. Older `resumed`
  reports complete without a continuation. A `paused` report leaves work paused.
  The recommendations cover the guide and apply through the existing permission
  configuration flow (PDR 003, Decision 4).

Each step, wait, failure and outcome appears in the dashboard and the audit log. The plan
proposes that native reset, the session's registration and the receiving model's pickup be
verified separately; transport acceptance or a low context value is not enough. A restart
does not repeat terminal commands or count an uncertain reset as done. A session without an
installed handoff skill can use the embedded catalog's skill for this cycle. Families without
the native proofs tracked in #275 and #199 stay shown as unavailable.

The cycle picks up through its own Koinon-named skill, installed in the home of the person who
runs the daemon (Claude Code's personal skills, `~/.agents/skills` for Codex), never in a
project repository. A project's own `pickup` skill stays unchanged and no longer affects the
cycle. One user-level copy per agent family replaces per-project copies and the per-session
loader directory that Claude Code launches added (`--add-dir`).

As proposed in #406: the skill is named `koinon-pickup`, and its body calls `library_read` for
the catalog item `skill.pickup` and follows the returned procedure, so the procedure itself has
one copy, in the binary's catalog. `koinon install`, and the install
that an upgrade runs, writes it as `skills/koinon-pickup/SKILL.md` under the Claude Code
configuration root and `~/.agents/skills/koinon-pickup/SKILL.md` for Codex. The daemon also
writes both files at each start when one is missing or differs, so `brew upgrade`, which
restarts the daemon, installs it without another command; a failed write is logged and leaves
the install step shown. After the clear the
cycle enters `/koinon-pickup` or `$koinon-pickup`. Before each input the cycle checks only that
file, byte for byte; a missing or different file makes the cycle unavailable with a reason that
names the install command, and an entry that cannot be proven stops the cycle before reset.
Personal and project `pickup` skills are not read. The per-session `--add-dir` loader and the
`/add-dir` step before the clear are removed. Claude Code's discovery of the personal skill has
no separate native record (PDR 008, Decision 3); the pickup step's menu check, which submits
only when the command menu lists the skill's description first, proves it in each cycle.

The new session can report its pickup from the verified reset on (`reset_verified`), also
before Koinon entered the pickup and also without a repository; Koinon then enters no pickup
input. The report and the pickup input compete under the cycle's revision, and one of them
wins. A report at an earlier stage is refused with a code that names the stage (#588).

**Provenance (report at reset_verified):** Requested in #588 (issue body, Expected: accept the
report, or name the expected stage). Robert Capps, 2026-11-01, in a Claude Code terminal session:
"continue with the open issues, start with 588.  589 needs discussion first". Approved on the
decision board, 2026-11-01
(PICKUP-RESET-588): accept the report at
`reset_verified`, and name the stage in the refusal at an earlier stage. Context: after a clear, a
session reported its pickup while the cycle was at `reset_verified`, and Koinon refused it with
`cycle_changed`, because it accepted a report only at `waiting_pickup` (#588). The issue gives
the call time only as "about 05:35Z", the stage deadline, so it does not show that the call came
before the deadline, and why the session started its pickup without input is not known. The
other option: keep the refusal and only name the stage. Decision: a report at `reset_verified`
is accepted only from the cycle's successor (or the pinned requester) in the epoch that the
reset verified, for the cycle's artifact, before the stage and cycle deadlines, and after the
existing display, host-less and artifact checks. Reason: such a session restored its handoff,
which is the purpose of the cycle. Scope: the stage at which a report is accepted, not a late
report.

**Provenance:** Reporting: Requested in #196 (issue body, step 4); a request record. Reset
verification is open in #196 ("To decide in the plan"). Separate verification and restart
handling: Proposed in the unpublished #196 plan draft (9206a1d); not decided. The embedded
handoff fallback: Proposed in the same draft, and named in the planning scope comment (#196
comment 6115978138), which is not a maintainer quote.

The Koinon-named pickup skill: Robert Capps, 2026-10-19, answering #406's proposed fix (give the
cycle's pickup entry a name that no project uses, and type that name instead of the bare
`pickup`): "your recommendation seems fair. that koinon specific skill should be installed for
the user, instead of in the repo."
([record](https://github.com/rwcii/koinon/issues/406#issuecomment-6276165765)). Intent: the
cycle uses its own Koinon-named pickup skill, installed in the home of the person who runs the
daemon, never in a project repository, and a project's own `pickup` skill no longer affects the
cycle. The reason: "that way only a single copy needs to be managed"
([record](https://github.com/rwcii/koinon/issues/406#issuecomment-6276169525)). Intent: one
user-level copy per agent family replaces per-project copies and the per-session loader. The
name `koinon-pickup`, the paths, the install step, the typed commands, the byte check and its
reasons, and the loader's removal: Proposed in the #406 design comment
([record](https://github.com/rwcii/koinon/issues/406#issuecomment-6276914180)), for review in
the pull request; not a maintainer decision. The daemon's write at each start follows the
maintainer's words on #397 (2026-10-17), recorded in that issue's body: "'brew upgrade koinon'
is a full command. running '$(brew --prefix)/bin/koinon install' after is an undocumented
requirement". Intent recorded there: `brew upgrade koinon` alone is the complete upgrade, and a
second step is a defect. Writing at the daemon's start is how this change meets it; the
mechanism is proposed, not a maintainer decision. Before #487 the skill's body also required
its catalog digest to equal the cycle's and said to stop and report otherwise; #487
(provenance under Decision 3) removed that from the skill text, and the skill says it again,
approved on the decision board, Robert Capps, 2026-11-01
(RESTORE-STEPS-487). Intent: after a
clear without the tools, the agent stops and reports instead of a pickup without the procedure.
The cycle's byte check of the skill file, its menu check and its stop before reset stay as what
the daemon checks.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Wait for an independent wake | End managed pickup and leave work ready until another wake arrives | Ready work can stay idle without another event |
| Trust the command send | Count the cycle done once commands are entered | Cannot tell a failed clear from a good one |
| Install missing skills first | Adopt the catalog's skills before the first cycle | Adoption is a separate step (PDR 008); `koinon-pickup` is Koinon's own entry, not a catalog item |
| The bare `pickup` entry | Enter `/pickup` or `$pickup`, which a personal or project skill, or Koinon's loader, answers | A project's own skill blocked the cycle, and a personal copy shadows every project's own (#406) |
| A per-session loader | Add a loader directory to each Claude Code session (`--add-dir`, or `/add-dir` before the clear) | Replaced by one user-level copy per family, "only a single copy" to manage (#406) |

### Rationale

1. A visible, audited outcome lets the maintainer see where a cycle stopped and why.
2. A name that no project uses keeps the cycle's entry and a project's own `pickup` apart.

### User Impact

Every cycle has a visible result. A family that cannot be proven shows why it is unavailable.
A session in a project with its own `pickup` skill gets the cycle, and that skill is left as
it is; `koinon install` keeps the one Koinon skill per family that the cycle needs.

---

## 6. Decision 5: A native check certifies the CLI version current then

### Decision

The six cycle adapters are available on Linux and macOS. Antigravity pane wake uses the
same platform admission as its cycle. Each adapter accepts any version of its CLI. Native
checks record the version they ran with. The Antigravity checks ran with Antigravity CLI 1.4.7 on
Linux (#512), the OpenCode checks with opencode 1.18.35 on Linux (#513), the DeepSeek checks with
DeepSeek Harness 0.2.0-rc.2 on Linux (#514), the Grok checks with Grok Build 1.0.50 on Linux
(#515).
Koinon shows no certified or not-certified status for a session's version; the release notes
and the native evidence record name the versions that the checks ran with. The adapter's
per-step proofs (pane, fence, read-back, or the provider API checks the adapter uses) must
pass before it proceeds.

- **Decided by:** Robert Capps.
- **Date:** 2026-12-28.
- **Context:** Antigravity returned `platform_unverified` on Darwin arm64 in tmux. The
  same Linux-only admission excluded macOS for Grok, OpenCode and DeepSeek. The
  options were to admit Darwin with the existing checks or keep the gate until native
  macOS evidence was available for each adapter.
- **Decision:** Robert approved “Add darwin to the four adapter platform maps (or remove
  the OS refusal) and rely on per-step pane proofs.” Koinon adds Darwin to the four
  maps, including the shared Antigravity wake check.
- **Reason and scope:** The shared process APIs have Darwin implementations. Approving
  the operating system lets the adapter evaluate the actual target while retaining its
  pane, fence and read-back checks. This changes platform admission for those four
  cycles and Antigravity pane wake. The Antigravity macOS screen checks remain tracked
  in [#872](https://github.com/rwcii/koinon/issues/872).

**CLI version provenance:** Robert Capps, 2026-10-16, #196. The question: the macOS checks of the Codex
adapter passed across two Codex CLI versions (0.162.1: X0, X1, X3; 0.163.0: X0, X2), so no
single version had every row, and the adapter refused every version outside an exact list.
The answer: "codex is a moving target.  we will never be able to clear all versions, nor do
we want to be in that business." (comment 6225646772). Asked whether the Claude Code adapter's
version check goes too: "we certify then the current version, if it moves, it moves."
(comment 6225649452). Then: "the cycle can check version, but what version passed is but a
point in time." (comment 6225660579), and, replacing a proposal to show a not-certified
status: "we dont even need to show certification status." (comment 6225667112).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Exact version list | Refuse every CLI version without its own full check run | The CLIs move faster than the checks can follow (the maintainer's reason above) |
| Show certification status | Run any version, but mark versions outside the checked list | Replaced by the maintainer's last answer above |

### Rationale

1. A check run is evidence for the version of its day; the per-step proofs, not a version list,
   stop a cycle on a screen that changed.

### User Impact

A CLI upgrade does not turn the managed cycle off. A changed native screen still stops a
cycle at the step that no longer matches.

---

## 7. Decision 6: A Grok `/new` erased before Enter stays unsubmitted

### Decision

**A slow Grok `/new` menu does not end the cycle at once (#999 — agents' design).**

- **Status and source:** No maintainer decision found. Requested for
  [issue #999](https://github.com/rwcii/koinon/issues/999) after a managed Grok clear ended
  `uncertain` with `pickup_entry_unverified` about three seconds after the clear intent, with
  Enable turned off, while the pane was still the old session and Enter had not been sent.
- **Date:** 2026-12-10.
- **Decider:** agents' design, recorded by grok-koinon on 2026-12-10. No maintainer decided this.
- **Scope:** a Grok managed cycle's key read-back and a Grok dashboard dialog answer.
  Files: `internal/core/cycle_grok.go`, the Grok paths in `internal/core/context_cycle_controller.go`
  and `internal/core/context_cycle.go`, `PROTOCOL.md` and `CHANGELOG.md`. It does not change
  Claude, Codex, agy, OpenCode or DeepSeek dialog answers or their key waits, and it does not
  add an Enable keep.
- **Design:** Grok's read-back after a cycle key waits 10 seconds. Between reads it releases
  the wake lock. The API write timeout is 10 seconds, so holding the lock for the whole wait
  would drop a register or an acknowledgement after it had committed. A dashboard dialog
  answer does not release that lock: the controller ends a `prompt_intent` it observes, so a
  released read-back would record the answer as unreceipted while it is still in progress.
  Only that Grok answer waits at most 3 seconds, which stays inside the write timeout. Other
  families keep their own waits. The next key still
  waits for its fence. Ordinary wakes to the pane still wait while the cycle holds the pane. If the
  cycle ends during the wait, the typed text is still erased only when the composer shows
  exactly that text, the host proof passes, and the screen positively shows the session notice
  for the session the text was typed into: the successor during pickup, otherwise the session
  being cleared. A notice for another session, or a screen with no session notice, leaves that
  draft. A capture that finishes
  after the wait is not a receipt. A `/new` whose menu row is not read back, and that is
  erased before Enter so the composer is empty again, is reason `new_menu_unverified`. The
  cycle returns to ready and keeps Enable. While the pane stays idle it does not type `/new`
  again. A native dialog during that wait leaves the stage. When the dialog is gone the cycle
  is ready with `prompt_resolved`, and a later idle look can type `/new`. A draft asks for a
  new handoff. The idle stage's deadline ends the cycle `failed` as
  `ready_timeout.new_menu_unverified`, including after a restart that drops the in-memory pane
  note, and that end turns Enable off, as a ready timeout on input that has not started does.
  A pickup menu that is not read back stays `pickup_entry_unverified`. A `/new` that was
  submitted and whose new-session notice is not read back stays `submit_not_read_back` and
  uncertain. An erase that does not show an empty composer stays unreceived.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Keep the 3 second wait and end uncertain | The menu miss ends the cycle and turns Enable off | The composer was empty and Enter was never sent, so the session had not been reset |
| Only wait longer | Keep `pickup_entry_unverified` and the uncertain end | The reason names a pickup, and Enable still turns off when the menu is slow |
| Keep Enable after the ready timeout | Treat the deadline like a first `waiting_ready_timeout` | A ready timeout on input that has not started does not keep Enable, and this note does not add a new keep |
| Hold the wake lock for the whole read-back | Keep other writes out until the key sequence finishes | A 10 second hold meets the API write timeout, so a register or acknowledgement can commit and then lose its reply |
| Shorter read-back under the lock | Stay inside the write timeout without releasing the lock | The menu miss that this issue recorded did not finish within 3 seconds |
| Read back on a worker | Never hold the wake lock, as an OpenCode pickup receipt does | Grok's keys stay on the cycle step; only the wait between reads releases the lock |
| Retry `/new` on the next idle inspection | Type `/new` again while the pane stays idle, as the other ready refusals do | The recorded cycle left `/new` in the composer for the whole read-back, and Enter was never sent. Another `/new` in that same idle stage repeats that read before the deadline. This note does not add a retry |
| Release the lock during a dashboard dialog answer | Let other writes proceed during the answer's read-back | The controller would see `prompt_intent` and end the cycle `prompt_unreceipted` while the answer is still in progress |

### Rationale

1. A menu that paints slowly is not a submitted reset. Ending the cycle and turning Enable
   off strands a session that never left.
2. The pickup miss and the clear miss are different steps. The recorded reason names the
   step that failed.
3. The recorded cycle left `/new` in the composer for the whole read-back, and Enter was never
   sent. Typing `/new` again in that same idle stage repeats that read before the deadline.
   The stage waits instead.
4. The read-back and the API write timeout are the same length. Releasing the wake lock
   between reads of a cycle step lets another session's register or acknowledgement finish.
   The fence still guards the next key. A dashboard dialog answer keeps the lock and waits
   at most 3 seconds, because the controller would end it while the answer is in progress.

### User Impact

A notice for another session, or a screen with no session notice, leaves that draft when this
cycle ends during a read-back. A capture that finishes after the wait is not a receipt. While
that ready stage waits, Enable stays on and the cycle shows `new_menu_unverified`. It does not type `/new`
again on a later idle look in that stage. A native dialog leaves that stage, and a later
idle look can type `/new` again. If the stage reaches its deadline with the pane still idle,
the cycle fails as `ready_timeout.new_menu_unverified` and Enable turns off. A draft asks
for a new handoff. A pickup that does not match, and a `/new` that was submitted without a
new-session notice, still end as before. A dashboard dialog answer keeps the wake lock and
waits at most 3 seconds.

---

## 8. Statements this record does not adopt

| Inventory row | Statement (short) | Where it appears | Why not adopted |
| ------------- | ----------------- | ---------------- | --------------- |
| C078 | Terminal input is an exception to Go sprint decision 6, approved for this cycle only | Earlier #196 issue body ("Bounds"); the original #196 plan draft (9206a1d) decision.md (constraints); both corrected in the reconciliation | The earlier Go sprint decision numbered 6 was agent-written with no maintainer source and was removed in #305; the maintainer stated the cycle needs terminal commands (#196 comment 6117338153) |
| C078 | Only the bare reset commands may be typed; the skill bootstrap must fit a bare-command restriction | Earlier #196 issue body ("Bounds"); the original #196 plan draft (9206a1d) decision.md (criterion 4, constraints); both corrected in the reconciliation | A limit with no maintainer source; it would block clearing prompts that appear during the cycle, which the agent-written intent in #196 comment 6117338153 counts as part of the same work |

---

## Conclusion

The managed cycle monitors context, asks the agent to hand off, and after its ready reply
enters the reset and pickup commands in its own pane, with visible outcomes. Enable carry-over
and terminal commands have the maintainer's words; the rest is requested or proposed.
Decision 6 is agents' design for a Grok `/new` that is erased before Enter (#999).

---

## Document History

| Date       | Change           |
| ---------- | ---------------- |
| 2026-10-12 | Initial creation |
| 2026-10-13 | Recorded Gate B and the maintainer's reserved overwatch system sender |
| 2026-10-12 | Reconciled the framing and active issue body with intended terminal commands and prompt handling; retained bare native commands without appended task text |
| 2026-10-14 | Recorded the Codex `/status` read in the clear step (#196 chunk 04) |
| 2026-10-16 | Decision 1: settings and Enable change also from the command line and by agents through MCP, audited with their origin; a per-session threshold (#391) |
| 2026-10-16 | Decision 5: a native check certifies the CLI version current then; no version gate and no certification status (#196) |
| 2026-10-19 | Decisions 3 and 4: the cycle picks up through Koinon's own `koinon-pickup` skill, installed for the person, never in a repository; the loader and its bootstrap are removed (#406) |
| 2026-10-22 | Decision 3: a Claude subagent that worked after the ready reply makes the cycle ask again (#456) |
| 2026-10-23 | Decision 3: the handoff directory follows the Handoff path fact; the request names it, and a refused ready reply names the check (#468) |
| 2026-10-23 | Decision 3: the request names its ready deadline; the Sessions page counts a Claude session's running subagents (#467) |
| 2026-10-25 | Decisions 1, 3 and 4: removed the unsourced authorization and peer-text wording; the freshness rule and the checks are stated as what the daemon does; the `koinon-pickup` body loads `skill.pickup` and follows it (#487) |
| 2026-10-26 | Decision 3: a session without a repository keeps its handoff in its registered directory; refused ready replies are kept and named by the ready timeout (#485) |
| 2026-10-26 | Decision 3: the session's work claims last through the cycle (#489) |
| 2026-10-26 | Decision 1: `native_compaction` enters Codex's own `/compact` at the threshold (#509) |
| 2026-10-27 | Decision 1: when a compaction keeps or turns off the session's Enable, approved on the decision board (COMPACT-ENABLE-509) |
| 2026-10-27 | Decision 5: the agy adapter is listed, from its Linux checks with Antigravity CLI 1.4.7 (#512) |
| 2026-10-27 | Executive summary: OpenCode context is read from a launched session's own server (#513) |
| 2026-10-27 | Decision 5: the OpenCode adapter is listed, from its Linux checks with opencode 1.18.35 (#513) |
| 2026-10-27 | Executive summary: DeepSeek context is read from the session's harness (#514) |
| 2026-10-27 | Decision 5: the DeepSeek adapter is listed, from its Linux checks with DeepSeek Harness 0.2.0-rc.2 (#514) |
| 2026-10-27 | Decision 3: five minutes for the pickup report, approved on the decision board (PICKUP-WAIT-525) |
| 2026-10-27 | Executive summary: Grok context is read from its status line (#515) |
| 2026-10-27 | Decision 3: a Claude session's running background subagents do not hold the cycle back, and the request asks to list them in the handoff (#533), approved on the decision board (SUBAGENT-CLEAR-533) |
| 2026-10-27 | Decision 5: the Grok adapter is listed, from its Linux checks with Grok Build 1.0.50 (#515) |
| 2026-10-29 | Decision 1: in `native_compaction` an older reading of an idle Codex session counts when a caught-up read confirms it (#564), approved on the decision board (IDLE-COMPACT-564) |
| 2026-10-29 | Decision 1: Koinon's Claude status line runs at least every 30 seconds, so an idle Claude session gets its cycle; Claude Code 2.1.97 or later (#566), approved on the decision board (CLAUDE-IDLE-566) |
| 2026-10-29 | Decision 1: in `handoff_cycle` an older reading of an idle Codex, OpenCode or DeepSeek session counts when its reader shows that it is current (#569), approved on the decision board (PULLED-IDLE-569) |
| 2026-10-29 | Decision 1: Koinon's Grok status line runs at least every 30 seconds, so an idle Grok session gets its cycle after Grok starts again (#568), approved on the decision board (GROK-IDLE-568) |
| 2026-10-31 | Decision 3: the request and the ready reply say again to start no new work, which #487 had removed, approved on the decision board (CYCLE-NO-NEW-WORK-487) |
| 2026-10-31 | Decision 2: a ready timeout before any pane input keeps the Enable once in each epoch, and the next cycle waits for the session's inbox read, approved on the decision board (READY-TIMEOUT-ENABLE-487); a new Enable clears the selected crossing (#584) |
| 2026-11-01 | Decisions 3 and 4: the wake notice asks to answer the request before other work, and the `koinon-pickup` entry checks the catalog digest and stops and reports, which #487 had removed, approved on the decision board (RESTORE-STEPS-487) |
| 2026-11-01 | Decision 4: a pickup report is accepted at `reset_verified`, before Koinon enters the pickup (PICKUP-RESET-588) |
| 2026-11-03 | Decision 3: a Claude or Codex conversation turn after the ready reply makes the cycle ask again (#592), approved on the decision board (TURN-AFTER-READY-592) |
| 2026-11-03 | Decision 3: an agy, Grok, OpenCode or DeepSeek conversation turn after the ready reply makes the cycle ask again too (#593), under the same board item (TURN-AFTER-READY-592) |
| 2026-11-03 | Decision 3: a Grok queue during a running turn is a running turn, and a ready timeout on it asks again (#593), approved on the decision board (GROK-RUNNING-QUEUE-593) |
| 2026-11-05 | Decision 2: same-host succession in the same pane and participant keeps Enable and its retry state; an interrupted cycle does not transfer (#621), approved on the decision board (ENABLE-SAME-HOST-621) |
| 2026-12-03 | Decision 2: allow skipped `step_index` values before an Antigravity ready report, keep contiguous checking after it, and retain Enable on `ready_timeout.history_unread` before any pane input (#897) |
| 2026-12-04 | Decisions 1 and 4 record Robert Capps's approval of Claude's native usage percentage (#908), the continuation wake and the guide permissions for managed pickup (#909). |
| 2026-12-04 | Decision 1 records agents' design prompted by Robert Capps's question for Claude effective-window shrink detection, post-update doctor/dashboard reporting (including non-zero `koinon doctor` exit on a shrink), and opt-in `autoCompactWindow` install offer (#911), and Robert Capps's direction with agents' design for per-model context handoff thresholds with `session > model > family` precedence (#912). |
| 2026-12-04 | Decision 2: refuse `context_enable` with `cycle_carry_pending` and hide the dashboard `Enable` button while a managed cycle is carrying Enable to its active successor (#926) |
| 2026-12-04 | Decision 2: accept dashboard `context-enable` across a plain session renewal when the address/host/pane fence matches, and sign bulk refusal notices under a refusal-only key (#907, agents' design) |
| 2026-12-08 | Decision 3: record agents' design for signal-driven context-cycle controller cadence (1 s active, 60 s idle fallback) and 5-minute finished-cycle trim (#959) |
| 2026-12-10 | Decision 6: a Grok `/new` erased before Enter stays unsubmitted, with a 10 second read-back wait and reason `new_menu_unverified` (#999, agents' design) |
| 2026-12-10 | Decision 6: the Grok read-back releases the wake lock between reads, and an ended cycle still erases the typed text (#999, agents' design) |
| 2026-12-10 | Decision 6: a dashboard dialog answer keeps the wake lock and waits at most 3 seconds (#999, agents' design) |
| 2026-12-10 | Decision 6: an ended cycle erases typed text only when a session notice names the session it was typed into; a missing notice leaves the draft, and a capture after the wait is not a receipt (#999, agents' design) |
| 2026-12-20 | Decisions 1 and 2 record unheld managed handoffs, subagent refusal in both modes and the scope of requester retirement on pickup (#1093). |
| 2026-12-20 | Decision 1 records the Sessions probe bounds, dashboard-only rollout cache and fallback native-dialog reads (#1089). |
| 2026-12-21 | Decision 1 records Robert Capps’s approval of a distinct timeout refusal for unfinished bulk context-on checks (#1100). |
| 2026-12-21 | Decision 1 records Robert Capps’s approval that configured status-line findings fail `koinon doctor` (#1102). |
| 2026-12-21 | Decision 1 records Robert Capps’s approval of bounded concurrent context show probes and the agents’ dialog fallback design (#1106). |
| 2026-12-28 | Decision 5 records Robert Capps’s approval to admit macOS for Antigravity pane wake and the Antigravity, Grok, OpenCode and DeepSeek cycle adapters with per-step checks. |
