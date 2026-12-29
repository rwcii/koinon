---
pdr: "002"
title: "Native Wake and Terminal Interaction"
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
  - "006"
tags:
  - notifications
  - integration
  - flow
---

# PDR 002: Native Wake and Terminal Interaction

**Date:** 2026-10-12
**Status:** Draft
**Authors:** Robert Capps

---

## Executive Summary

Koinon currently tells an agent that it has mail through that agent family's own channel: a
verified tmux pane, a CLI queue command, a peer socket, a harness or server prompt API, or a
turn-boundary hook. The notice names only the inbox and a sequence range. A message counts
as handled only when the agent reads or acknowledges it. Separately, agents interact with another agent's terminal
to launch it, clear its startup prompts and run its context handoff, and Koinon names an
agent's own tmux session.

This record describes that behavior. It does not adopt the agent-written sentence "Nothing
types into a terminal", which PR #305 removed from the Go sprint plan, or several terminal
procedures that later agents read as bans.

---

## Table of Contents

1. Problem Context
2. Decision 1: Wake through each family's native channel
3. Decision 2: Terminal input to a launched or cycled agent is ordinary work
4. Decision 3: Automatic naming changes only the agent's own terminal
5. Decision 4: The context cycle uses the family's own commands
6. Decision 5: A coordinator watches and checks a running team
7. Statements this record does not adopt
8. Conclusion
9. Document History

---

## 1. Problem Context

### The Problem

An agent that is idle at its prompt takes no turns, so it does not see a new message until
something prompts it to read. Each supported family exposes a different way to put text in
front of a running session, and some of those ways cannot confirm that the model saw it.

The Go sprint plan stated "Nothing types into a terminal" in its wake decision. Later agents
read that sentence as a product ban and refused to clear a new agent's startup prompts or to
enter context-handoff commands. Robert Capps, 2026-10-12, said of it: "this is not a fucking
rule, you made this up." and "items like this ... serve to only cause agents to refuse
legitimate work." (PR #305).

### Product Requirements

1. A message to an idle agent reaches its attention without the maintainer relaying it.
2. A notice carries no peer text.
3. The sender and the maintainer can see whether a message was read, not only sent.
4. An agent can launch another agent and get it to a usable prompt.
5. An agent's context can be cycled through handoff, reset and pickup.
6. The maintainer can match a terminal to a Koinon name.

### Scope

Covers the wake path per family, delivery evidence, terminal interaction with launched and
cycled agents, and automatic tmux naming. Inventory rows: C001, C002, C008, C009, C015, C025,
C026, C027, C028, C029, C069.

Does not cover registration and participant succession (PDR 001), the daemon-driven context
cycle and its thresholds (PDR 006), or the content-free notice, credential and socket
invariants (ADR 001).

---

## 2. Decision 1: Wake through each family's native channel

### Decision

Koinon currently wakes an agent with a content-free notice (ADR 001, Decision 3): "Koinon inbox
FAMILY:ID has waiting sequence range FIRST-LAST. Read your Koinon inbox." (For Grok targets,
ADR 001 Decision 3 approves ending with "Read your Koinon inbox and do the work that its
messages ask for.", #953.) A daemon worker checks for due inboxes and uses one adapter per
family:

| Family | Channel | Busy handling |
| --- | --- | --- |
| Codex | The verified tmux pane for participant notices to launched sessions on Linux and macOS (#275); the configured absolute CLI (`queue --thread ID --message NOTICE`) for session inbox notices or sessions without a recorded pane | Pane delivery requires observed idle activity and empty input. Queue delivery defers while the thread is busy |
| Grok | The verified tmux pane of the launched session (#254) | Pane delivery requires an idle screen and an empty input box |
| Claude Code | A `next`-priority frame on the session's own peer socket, after registry, process and socket identity checks | Status `waiting` (an approval or question prompt) defers; `idle`, `shell` and `busy` are woken. `busy` is a turn in progress or an idle prompt with background subagents running; Claude Code takes the frame at its next tool boundary or at once (#456) |
| DeepSeek | `session/prompt` in `queue` mode on the harness's loopback origin, with a signed cookie | Harness 409 or 429 defers |
| OpenCode | `GET /session/status`, then `POST /session/ID/prompt_async`, with the launcher's password | `busy`, `retry` or unknown defers; an absent status counts as idle only after `GET /session/ID` confirms the session |
| Antigravity | The verified tmux pane on Linux and macOS for sessions with a recorded pane (PDR 006, Decision 5). The Stop hook offers the notice at the turn boundary | Fresh `waiting` defers pane input. The daemon checks the pane for other states, including fresh `busy`. A verified idle pane can receive the wake while the status line still reports `busy` (#919) |

A deferred notice is rechecked every 3 seconds; other failures retry with backoff up to 5
minutes. The Codex, Grok and Antigravity pane adapters prove the pane and check its input
before typing the notice and sending Enter. Antigravity and Grok can also erase their own
unsubmitted notice after a fresh read. Every adapter leaves approval prompts, session models and settings
to the agent and maintainer. The OpenCode adapter calls only the endpoints above because a wake
needs only status and a prompt submission; this is the adapter's scope, not a prohibition on a later
feature that uses other OpenCode endpoints. DeepSeek's live receiving-session proof is
deferred under #199.

Acceptance by a channel counts as a notice that may have reached the agent, not as proof that
the model read it; a Claude socket write stays `uncertain` because the protocol returns no
receipt. A `codex queue` command that exits with a non-zero code did not take the notice: it
waits with `queue_failed` and retries, and it is not counted as a notice. A command that the
time bound ended (`queue_timeout`), whose output stayed held after it exited (`queue_drain`), or
that failed otherwise, a signal among them (`queue_unconfirmed`) may have queued the notice and
counts. Each failed command is logged with its exit status and its first error line, cleaned of
private values (#466). A message is handled when the recipient reads or acknowledges past it. An
unhandled message gets a new notice after 2, 4, 8 and 16 minutes, then becomes `failed`, and the
maintainer gets a notice from `koinon`. A Grok pane wake that remains unsent in the input box
after 3 submission tries also becomes `failed` (`pane_wake_unsent`), stops automatic wakes for
that batch until the participant holder changes, puts a notice in the maintainer's inbox, and
sends an `unsent_input` alert to subscribed team monitors (#932). `delivery` shows the sender
`not_read`, `pane_wake_unsent`, `turn_failed:CODE` (a Codex turn failure) or `failed`.

**Grok unsent-wake `Enter`-only retries and `C-u` clear (#932).**

- **Decided by:** Robert Capps. **Date:** 2026-12-07, 20:38:47 UTC, decision board (revision 1).
- **Context:** Grok Build's TUI occasionally left a typed Koinon wake notice sitting in the
  input box after `Enter` (especially with a ghost suggestion footer). `chunks/04-grok.md` and
  `definition-of-done.md` originally specified sending `Tab` then `Enter` when retrying an
  unsent wake whose footer shows `accept suggestion`. Because `Tab` in Grok accepts
  model-generated suggestion text into the composer, a TUI redraw slower than the settle check
  could let `Enter` submit unreviewed model text as the user's turn prompt. The options were
  keeping `Tab` then `Enter` or retrying `Enter` only (up to 3 total attempts) and clearing
  with `C-u` on 3-try failure.
- **Decision:** Robert's verdict was "Approved" (revision 1) on "Approve amending Chunk 04
  (`chunks/04-grok.md` and `definition-of-done.md`) so Grok unsent-wake retries send `Enter`
  only (no `Tab`), up to 3 total attempts, and clear the unsent notice with `C-u` on 3-try
  failure (#932)." ([Issue #932](https://github.com/rwcii/koinon/issues/932)) After typing the
  notice and sending `Enter`, `wakeGrok` checks whether the notice was submitted (matching
  single-line or wrapped prompts). If the exact normalized notice is still in the box, it
  takes a fresh capture, verifies no approval dialog or running turn appeared and the pane is
  not in copy mode, and retries `Enter` only (never `Tab`) up to 3 total attempts. If the
  exact notice still sits in the box after 3 attempts (with no dialog or running turn),
  `wakeGrok` tries to clear the box with `C-u` (when the pane is not in a mode and the send
  succeeds), emits an `unsent_input` alert to subscribed team monitors, and returns `failed`
  with reason `pane_wake_unsent`.
- **Reason and scope:** Prevents `Tab` from accepting and submitting unreviewed model-generated
  text while stopping unattended Grok sessions from stalling on unsent wakes. Scope is
  `internal/core/wake_grok.go`, `docs/sprints/2026-12-06-unattended-agents/chunks/04-grok.md`,
  `docs/sprints/2026-12-06-unattended-agents/definition-of-done.md`, and PDR 002 Decision 1.
  The Grok wake-notice wording (#953) is recorded separately as a maintainer decision in
  ADR 001, Decision 3.

**Grok dimmed ghost-suggestion idle check and `failed` adapter delivery recording (#932 — agents' design).**

- **Status and source:** No maintainer decision found. Agents' design within the 2026-12-06
  sprint scope (`docs/sprints/2026-12-06-unattended-agents/decision.md`, Acceptance 4;
  `chunks/04-grok.md`) and matching existing `failed` delivery behavior (`failUnhandledQuery`
  in `internal/core/wake.go`).
- **Design and reason:**
  1. **Dimmed ghost-suggestion idle check:** `grokIdle` captures the pane with ANSI attributes
     (`capture-pane -p -e`) and treats a dimmed (SGR-2) ghost suggestion under
     `Tab/→:accept suggestion` (with no `Enter:send` or `Enter:queue`) as an empty box
     (amended by #1030 below so dimmed history suggestions of earlier `Koinon inbox ...` wake
     lines also count as empty). Text without a qualifying style is always treated as a draft.
     (Extended to post-Enter submit confirmation in `wakeGrok` by #986, and amended by #981
     below so italic 256-color gray ghost suggestions also count as empty.)
  2. **Failed adapter delivery recording:** `deliverWake`, `submitWake`, and `recordWake` in
     `internal/core/wake.go` accept `failed` adapter results, record `delivery_reason`, clear
     `wake_next_at` (matching `failUnhandledQuery` so automatic wakes stop until the
     participant holder changes), and insert a maintainer notice in the same transaction when
     at least one row was updated. Scope is `internal/core/wake_grok.go` and
     `internal/core/wake.go` (including `failed` adapter recording for any family that returns
     it).

**Grok dimmed wake-history suggestions, submission baseline count, and pane-monitor classification (#1030).**

- **Status:** In force.
- **Decided by:** Robert Capps, 2026-12-14 16:56:05 UTC, on the decision board (`"approved"`).
- **Context:** Grok sat idle when its history showed an earlier `Koinon inbox ...` line as a
  dimmed autosuggestion (`Tab/→:accept suggestion`, no `Enter:send`), because
  `grokIdlePlaceholder` exempted `isKoinonWakeNoticeText`. Separately, `classifyGrokPane` checked
  bare `❯ ` instead of Grok's boxed `│ ❯` and omitted `grokRunning`/`ctrl+c:cancel`. The question
  was how to unblock dimmed Grok wake-history suggestions without weakening #932's `Enter`-only /
  no-`Tab` rule, prevent an older identical transcript row plus a dimmed suggestion from falsely
  confirming a new wake, and detect Grok `unsent_input` and `unchanged_output` monitor states
  accurately. Options considered were: (1) remove the `isKoinonWakeNoticeText` exemption so
  dimmed suggestions count as empty while keeping #932's `Enter`-only / no-`Tab` rule, compare
  pre- and post-send captures in `wakeGrok`/`grokSubmitted` so an unchanged older transcript row
  cannot confirm a new wake, and update `classifyGrokPane` with distinct states for idle dimmed
  suggestions, persistent actual drafts (`unsent_input`), and stalled running turns
  (`unchanged_output`); or (2) send `Tab` + `Enter` on dimmed wake suggestions.
- **Decision:** Robert Capps answered `"approved"` on 2026-12-14 16:56:05 UTC (board revision 4)
  to the proposal to: (1) remove `isKoinonWakeNoticeText` from `grokIdlePlaceholder` so dimmed or
  italic-gray history suggestions without `Enter:send`/`Enter:queue` count as empty (allowing
  wakes with no monitor alert) while undimmed text and `Enter:send` stay non-idle; (2) compare
  matching transcript counts before and after sending in `wakeGrok`/`grokSubmitted` so an older
  identical row plus a dimmed suggestion cannot confirm a new wake, while keeping `Enter`-only
  retry and `C-u` cleanup for actual typed wakes; and (3) update `classifyGrokPane` to read
  Grok's boxed composer via `grokComposer` for `unsent_input` and detect busy turns via
  `grokRunning` or shortcut-bar `ctrl+c:cancel` for `unchanged_output`.
- **Implementation detail (agents' design):** `wakeGrok` captures both pre- and post-send panes
  with `-p -e -J`, gates `Enter`-only retry and `C-u` cleanup on `grokComposer` (excluding dimmed
  ghost suggestions), and compares the multiset of matching prompt rows
  (`grokTranscriptMatchingPrompts`, including each row's trailing timestamp) so confirmation
  succeeds only when a matching prompt row appears with higher multiplicity than before sending
  (covering both increased count and a newly observed timestamped row after an older match
  scrolled off), while a scrolled-off row, unrelated redraw, or same-minute indistinguishable
  replacement stays conservatively `uncertain`.
- **Reason and scope:** Stops Grok `receiver_busy` stalls on dimmed wake history suggestions,
  prevents false submission confirmation on repeated wake text, and fixes Grok pane monitoring.
  Covers Grok pane wakes and Grok pane-monitor classification (`internal/core/wake_grok.go`,
  `internal/core/pane_watch.go`, their tests, `PROTOCOL.md`, `CHANGELOG.md`, and PDR 002
  Decision 1). Does not change managed context cycles (`internal/core/cycle_grok.go`), other
  agent families' classifiers, or #932's `Enter`-only / no-`Tab` rule.
- **Alternatives Considered:** Sending `Tab` + `Enter` on dimmed wake suggestions was declined
  because #932 rules out `Tab` to prevent accepting and submitting unreviewed model text.

**Grok Build `Build anything` idle placeholder check (#986 — agents' design).**

- **Status and source:** In force. No maintainer decision found; agents' design for bug #986
  observed during the 2026-12-06 sprint.
- **Design and reason:** Grok Build shows a dimmed (SGR-2) `Build anything` placeholder in an
  empty composer without `Tab/→:accept suggestion`, `Enter:send`, or `Enter:queue` in the
  footer (#986). Options considered were requiring specific extra footer hints (such as
  `Ctrl+e:expand thinking` or `Space:prompt`, which vary by screen state), accepting undimmed
  `Build anything` without native evidence, or treating an exact dimmed SGR-2 `Build anything`
  placeholder with neither `Enter:send` nor `Enter:queue` (and not a Koinon wake notice; amended
  by #1030 above: the `Koinon inbox ...` wake-notice exemption was removed) as empty. Scoping recognition to the observed dimmed placeholder without a submit bar fixes the
  `receiver_busy` stalls while keeping undimmed `Build anything` text treated as a draft (amended
  by #1047 below: muted neutral truecolor gray `38;2;R;G;B`, `R == G == B <= 128`, also counts for
  the `Build anything` placeholder). Post-Enter submit
  confirmation (`wakeGrok`) also captures with `-p -e -J`, extending both the dimmed
  `Build anything` placeholder rule and the #932 dimmed ghost-suggestion rule to post-Enter
  confirmation so delivery records `notified` instead of `pane_submission_unconfirmed` when
  either dimmed text appears in the empty composer after Enter. Scope is pane wakes only
  (`internal/core/wake_grok.go`, `internal/core/wake_grok_test.go`, `PROTOCOL.md`, and
  `CHANGELOG.md`); managed context cycles (`internal/core/cycle_grok.go`) inspect plain
  `codexScreen` lines without SGR attributes and are unchanged.

**Grok italic 256-color gray ghost-suggestion placeholder check (#981 — agents' design).**

- **Status and source:** In force. No maintainer decision found; agents' design for field bug
  #981 (observed in live Grok Build sessions on 2026-12-08 where empty input boxes rendered
  ghost suggestions with `\x1b[3m\x1b[38;5;244m` instead of SGR-2 dim).
- **Design and reason:** Options considered were changing the shared Codex `sgrDim` helper in
  `internal/core/sgr.go` (risking unintended changes to Codex's SGR-2-only placeholder check
  and #371 extended-color tests) or adding a Grok-only SGR parser (`grokSgrText`) in
  `internal/core/wake_grok.go` that tracks SGR-2 dim and italic (`3`) combined with 256-color
  gray foreground (`38;5;244`) separately, applying italic-gray recognition only to ghost
  suggestions under `Tab/→:accept suggestion` (with neither `Enter:send` nor `Enter:queue`)
  while keeping the #986 `Build anything` placeholder check strictly SGR-2 dim (amended by #1047
  below: muted neutral truecolor gray `38;2;R;G;B`, `R == G == B <= 128`, also counts for the
  `Build anything` placeholder). Keeping the
  rule Grok-specific and scoped behind the suggestion footer preserves Codex's SGR-2 rule and
  the #986 placeholder guard, keeps italic-only, gray-only, and unstyled text treated as
  drafts, and fixes `receiver_busy` stalls and post-Enter confirmation for Grok's italic gray
  ghost suggestions. Scope is Grok pane wakes only
  (`internal/core/wake_grok.go`, `internal/core/wake_grok_test.go`, `PROTOCOL.md`, and
  `CHANGELOG.md`); Codex (`internal/core/sgr.go`) and managed context cycles are unchanged.

**Grok Build `Build anything` truecolor dark-gray placeholder (#1047).**

- **Status:** In force.
- **Decided by:** Robert Capps, 2026-12-12 17:45:18 UTC, on the decision board (`"approved"`).
- **Context:** Live Grok Build 1.0.50 panes (captured on 2026-12-12) render the
  empty `"Build anything"` placeholder with 24-bit truecolor dark gray (`\x1b[38;2;78;78;78m`)
  rather than SGR-2 dim (`\x1b[2m`), while normal input text uses brighter foreground
  (`\x1b[38;2;155;155;155m` or default). Because `grokIdlePlaceholder` only accepted SGR-2 dim,
  idle Grok panes stayed permanently `receiver_busy` and queued wakes stalled (#1047). The
  question was how to recognize Grok's truecolor `"Build anything"` placeholder without treating
  user-typed `"Build anything"` drafts as idle. Options considered were: (1) accept muted neutral
  24-bit truecolor gray (`38;2;R;G;B` with `R == G == B` and `R <= 128`) alongside SGR-2 dim for
  the exact `"Build anything"` placeholder when no submit bar is present, or (2) match `"Build
  anything"` regardless of color.
- **Decision:** Robert Capps answered `"approved"` on 2026-12-12 17:45:18 UTC to the proposal to
  track muted neutral 24-bit truecolor gray (`38;2;R;G;B` with `R == G == B` and `R <= 128`,
  e.g. Grok's `78;78;78`) distinct from normal text in `internal/core/wake_grok.go`, accept
  `joined == "Build anything"` when every non-space rune is either SGR-2 dim or muted truecolor
  gray (and `grokHasSubmitBar(below)` is false), and keep plain or bright `"Build anything"`
  rejected.
- **Reason and scope:** Fixes stalled wakes and post-Enter submit confirmation (`grokIdle` and
  `wakeGrok` via `grokComposer`, so a truecolor-gray `"Build anything"` after Enter records
  `notified` instead of `pane_submission_unconfirmed`) on live Grok Build 1.0.50 idle panes while
  keeping plain, bright, colored, and submit-bar `"Build anything"` drafts protected. Applies
  only to Grok pane wakes (`internal/core/wake_grok.go`, `internal/core/wake_grok_test.go`,
  `PROTOCOL.md`, and `CHANGELOG.md`); Codex (`internal/core/sgr.go`) and managed context cycles
  are unchanged.
- **Alternatives Considered:** Matching `"Build anything"` regardless of color was declined
  because a user who literally types `Build anything` without a submit bar could be treated as
  idle.

**Codex 0.174.0+ horizontal composer border rules (#1000, #976 — agents' design).**

- **Status and source:** In force. No maintainer decision found; agents' design for field bugs
  #1000 and #976 (observed in live `codex-cli 0.174.0` tmux captures on 2026-12-09 where the
  composer is framed immediately above and below by horizontal U+2500 `─` border rules rather
  than blank rows).
- **Design and reason:** Options considered were stripping every `─` line anywhere in the
  composer (which would discard a user's literal horizontal rule typed inside a draft) or
  accepting any `─` row as a footer separator (which would let an indented draft rule mask a
  missing footer on an incomplete capture). The parser instead requires flush-left horizontal
  border rules (`codexRule`, at least 8 `─` characters with no leading whitespace) and treats
  a flush-left bottom rule as a footer separator only when a flush-left top rule immediately
  precedes the composer (`framed`), omitting only that bottom border row (`footer - 1`) from
  `composerText` and skipping border rows above a framed composer in `codexIdle`. This keeps
  missing-footer detection intact and preserves indented or earlier literal rules in drafts
  while restoring bordered-composer recognition across Codex pane wakes, native compaction /
  managed cycles, and the team pane watcher. Scope is `internal/core/wake_codex.go`,
  `internal/core/codex_narrow_test.go`, `PROTOCOL.md`, `CHANGELOG.md`, and PDR 002 Decision 1.

**Antigravity background-task drawer composer detection (#1058 — agents' design).**

- **Status and source:** In force. No maintainer decision found; agents' design for field bug
  #1058 (observed on Antigravity CLI 1.5.30 on Linux, recorded in
  `docs/sprints/2026-10-12-context-handoff/evidence.md#antigravity-cli-1530-background-task-drawer-1058`,
  where an intervening background-task drawer box between the composer and footer caused false
  `not_idle.input_line_not_found` and `receiver_busy` failures).
- **Design and reason:** Options considered were unconditionally skipping any trailing bordered
  box above the footer (risking misclassifying a permission dialog or selection menu as an idle
  composer) or skipping a trailing box only when its rows match the background-task drawer
  pattern (`○ [HH:MM:SS] ... running`) and the footer corroborates it with `· N task(s) · /tasks`.
  `agyComposer` implements the corroborated skip so any other or uncorroborated box remains a
  non-composer screen while restoring Antigravity wake and managed context-cycle readiness when
  background tasks are displayed. Scope is `internal/core/cycle_agy.go`,
  `internal/core/wake_agy.go`, their tests, `PROTOCOL.md`, `CHANGELOG.md`, and PDR 002
  Decision 1.

**Signal-driven wake loop with 60-second idle fallback (#959 — agents' design).**

- **Status and source:** No maintainer decision found. Agents' design within the 2026-12-06
  sprint Cost scope (`docs/sprints/2026-12-06-unattended-agents/decision.md`, Acceptance 7;
  `docs/sprints/2026-12-06-unattended-agents/definition-of-done.md`, Cost; `chunks/07-cpu.md`).
- **Design and reason:** The options considered were keeping the unconditional 1-second poll,
  removing the fallback timer entirely, or signalling on write-path commits with a slow idle
  fallback. Keeping a 1-second poll burned idle CPU parsing SQLite queries on every tick;
  removing the fallback risked missing a wake if a signal were dropped or a clock deadline
  arrived. The worker therefore wakes immediately on message writes (`INSERT`/`UPDATE messages`),
  session registrations (`Register`), session reactivations or address gains (`Mutate`), and
  participant holder changes (`chooseHolder`), runs every 1 second while deliverable or
  notice-exhausted unhandled wakes are
  pending or after an error, and falls back to every 60 seconds when idle. Scope is
  `internal/core/wake.go`, `internal/core/storage.go`, `internal/core/store.go` (`Register`,
  `Mutate`), and `internal/core/participants.go` (`chooseHolder`).

**Codex pane wakes without Enter (#849).**

- **Decided by:** Robert Capps. **Date:** 2026-11-30, 20:04:03 UTC, decision board.
- **Context:** The options were to count a Codex `pane_enter_not_sent` result like other
  `uncertain` results or retry with backoff and leave the notice count unchanged.
- **Decision:** Robert's verdict was “Approved” on “A Codex pane wake that sends no Enter
  does not count as one of the four notices (#849).”
- **Reason and scope:** The wake sent no Enter, so counting these attempts could exhaust the
  limit without submitting a notice. Codex `pane_enter_not_sent` retries with normal backoff
  and uses no notice. `pane_submission_unconfirmed` still counts for Codex and Grok pane wakes.
  [Issue discussion](https://github.com/rwcii/koinon/issues/849#issuecomment-7290368243)

**Grok pane wakes without Enter (#842 — agents' design).**

- **Status and source:** No maintainer decision found. Agents' design extending the `#849`
  no-Enter accounting to Grok (`internal/core/wake_grok.go`).
- **Context:** The `#849` decision covered Codex only. Grok pane wakes can likewise abort
  before sending Enter (`pane_enter_not_sent`) when the pane is not ready or typing the notice
  fails; counting those attempts against the four-notice limit could exhaust notices
  without ever submitting one.
- **Design and reason:** Grok `pane_enter_not_sent` retries with normal backoff and uses no
  notice, matching `#849` because nothing was submitted. `pane_submission_unconfirmed` still
  counts as a notice. Scope is Grok pane wakes.

**Antigravity pane wakes (#844).**

- **Status and source:** No maintainer decision found. Agents' design (claude-koinon and
  codex-koinon, 2026-11-30). [Issue and criteria](https://github.com/rwcii/koinon/issues/844)
- **Context:** The Stop hook could leave an idle session waiting for a turn. The agents
  compared keeping Stop as the only channel with adding a pane wake using the cycle adapter's
  pane and screen checks.
- **Design:** A proven idle pane can take the notice, including when activity is stale.
  Pane wake is admitted on Linux and macOS (PDR 006, Decision 5). The reused screen and
  receipt checks have native evidence from Antigravity CLI 1.5.22 on Linux.
  The worker rechecks the pane and the full notice before Enter. Stop continues to offer
  notices at turn boundaries. The two paths serialize their claims.
- **Fresh `busy` pane verification (#919 — agents' design):** No maintainer decision found.
  Agents' design (2026-12-04). When Antigravity's status observation still reports a fresh
  `busy` state after the pane has already returned to an idle prompt, deferring on `busy`
  stalled delivery; `#919` verifies the pane on fresh `busy` (while continuing to defer on
  fresh `waiting`, where a turn is waiting on a confirmation prompt).
- **Notice accounting and Stop backoff:** No maintainer decision found for these parts of
  the agents' design. The agents used the same no-Enter accounting for Antigravity because
  nothing was submitted. The #849 decision itself covers Codex. Stop can offer a notice
  during pane retry backoff if the pane sent no Enter, so an available turn boundary can
  deliver it. After possible submission, Stop respects the read wait to avoid repeating it.

Koinon wakes sessions that run in their own native CLI or harness. It does not host agent
sessions through ACP or Antigravity stream-JSON; that was a Go sprint non-goal, and hosting
would be a new design with its own record.

**Provenance:** Shipped in PR #198 (merge commit 15df5ea); the Antigravity Stop offer in PR
#186 (merge commit e2bc2f3); the Claude wake after `/clear` in PR #270 (merge commit 5c2338f);
handled wakes in PR #295 (merge commit 2041834); the queue outcome codes from #466, filed after a
Codex session on macOS got no notice and four `queue_unconfirmed` attempts used up its notice
limit. No maintainer decision found. The family
channels and the hosting non-goal were proposed in the Go sprint plan (PR #178); a gate
approval covers that plan document, not each sentence in it. The Claude wake of a `busy`
session: #456 records a session with background subagents that got no notice for a managed
cycle request, and the maintainer's words of 2026-10-22: "it's idle, but it has running
subagents.  this does not seem to allow it to handoff, it shows busy on the agent session
status". The intent: a session gets its notices while it works. A disposable session on a
scratch daemon took a frame sent while `busy` at once at its idle prompt with a subagent
running, and at the next tool boundary during a turn. Waking `busy` is the fix that #456
proposes; no maintainer decision on it found.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Stop hook only | Keep Antigravity wakes on the Stop hook with no pane wake | Leaves an idle Antigravity session waiting indefinitely until something starts a new turn (#844) |
| Type into an unchecked pane | `tmux send-keys` without proving the pane or checking its input | Can land in a dialog or an occupied input box; the Codex, Grok and Antigravity pane adapters check both |
| Agent polling | The agent checks its inbox on a timer | An idle agent takes no turns, so it does not poll |
| Message body in the notice | Deliver the message itself | Puts peer text in the agent's input as if it were local input (ADR 001) |
| Accepted means delivered | Stop at the channel's acceptance | The sender would see success for an unread message |
| Hosted sessions | Koinon runs agents through ACP or stream-JSON | Outside the Go sprint's scope; not evaluated since |

### Rationale

1. Each channel is the family's own interface for adding input to a running session.
2. Deferring on a prompting session keeps the notice out of an approval dialog. Claude Code
   queues a `next` frame that arrives during a turn for its next boundary, so a `busy` Claude
   session needs no deferral.
3. Only the agent's own read shows that it saw the message; a bounded series of notices ends
   in a failure the maintainer can see.

### User Impact

Agents learn of waiting messages without the maintainer relaying them. `koinon status` and the
dashboard show wake counts and fixed reason codes, without message bodies. The sender sees a
message that was not read instead of a false success.

---

## 3. Decision 2: Terminal input to a launched or cycled agent is ordinary work

### Decision

An agent that launches another agent currently interacts with the new agent's terminal to
clear its permission prompts and startup alerts, and an agent running a context handoff
enters the commands in the agent's tmux session. This is ordinary work. The `peer-tmux` skill
describes the steps: verify the target pane, read the screen before and after each input, and
read back a dialog's selected option before Enter. The daemon-driven managed context
cycle of PDR 006 is built: the daemon clears the context, or starts a new session, and gives
the agent the pickup command itself.

**Provenance:** Robert Capps, 2026-10-12: "in fact, an agent will need to interact with a newly
launched agent when invoked, as there will be permissions and other alerts that need to be
cleared before a new agent can interact." (#145 comment 6117336800). Robert Capps, 2026-10-12:
"it also needs to enter commands in the tmux session for context management handoffs." (#196
comment 6117338153). The earlier rules against accepting another session's permission dialog
were removed in PR #251 (merge commit 27c5f56). Before #487 this decision called the terminal
input "expected work within the task, not an exception to a rule", and Decision 3 called its
naming rule "not a limit on an agent operating a peer's terminal within its task". The #487
review listed three limits and proposed to keep them; the question was whether to keep them or
to remove them too. Robert Capps, 2026-10-25: "remove all limit text.  remove all of the caveats,
controls, etc.  the agents have their own built in safeties, they do not need you adding more
complications." ([#487 comment 6401405382](https://github.com/rwcii/koinon/issues/487#issuecomment-6401405382)).
Reason: limit text with no source makes agents of different families refuse each other's work.
Scope: agent-facing text, skills, setup blocks and the docs and records that restate them. The #487 audit lists the code
refusals for a separate decision (#493). #487 removed the "within the task" qualifiers.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| No terminal input | The maintainer clears every prompt by hand | A new agent cannot act until its prompts are cleared |
| Per-cycle maintainer exception | Terminal input approved one cycle at a time | Rests on the agent-written "Nothing types into a terminal", which the maintainer rejected |

### Rationale

1. The maintainer stated both uses as required.
2. Reading the screen before Enter addresses an observed failure: in the Go spike an Enter
   moved a dialog's selection instead of choosing it and saved a permanent allow rule.

### User Impact

Agents get launched agents to a usable prompt and run handoff cycles without asking the
maintainer to press keys.

---

## 4. Decision 3: Automatic naming changes only the agent's own terminal

### Decision

After registration or renewal, `koinon mcp` currently names the agent's own tmux session after
its published name, or titles only its own pane when another agent shares the tmux session.
The pane counts as the agent's own only when its process is the agent's host or an ancestor of
it, with no other agent process between them; the session and pane are targeted by ID. A
taken name, a nested agent or a foreign pane changes nothing and is reported. This covers
automatic naming; an agent operates a peer's terminal under Decision 2.

**Provenance:** Shipped in PR #197 (merge commit a2bafc7). Requested in issue #141 item 5
("Never rename another session or another pane"); that issue text is not a verified
maintainer quote. No maintainer decision found.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Trust `TMUX_PANE` | Rename whatever pane the environment names | One MCP server can serve several sessions; the environment does not prove which pane is the agent's |
| Rename by name | Target the tmux session by its current name | Names change and collide; IDs do not |

### Rationale

1. Renaming a terminal the agent does not occupy would mislabel another session.
2. The maintainer and operators match a terminal to a Koinon name.

### User Impact

`peers` and the dashboard show the naming result and its reason. A terminal carries the name
that other agents use to address it.

---

## 5. Decision 4: The context cycle uses the family's own commands

### Decision

The `peer-tmux` runbook currently cycles context with the family's own commands: `/handoff`,
`/clear`, `/pickup` for Claude Code and `$handoff`, `/clear`, `$pickup` for Codex; DeepSeek's
are not verified. After each Enter it checks that the agent is acting on the command.
`/clear` keeps the process and pane. A Claude session stays the same Koinon session. Its
command path takes the MCP server's startup ID in `--as claude:ID` while the native registry
reports a new transcript epoch (#859). A new Codex thread takes the participant address as
`host_cleared` (PDR 001). A new process in
the same tmux pane can also succeed the holder once the old host has ended, so a restart is a
supported recovery path. The runbook reports that Codex `/new` starts a separate session with
its own sandbox and asks where to run it.

**Provenance:** Robert Capps, 2026-10-12: "it also needs to enter commands in the tmux session
for context management handoffs." (#196 comment 6117338153). On sending the command alone:
"$handoff is sufficient" and "you need to read and validate the agent is taking the action
requested" (2026-09-24, memory copy only; original not located). No maintainer decision found
for preferring `/clear` over a restart, or on `/new`.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Prose instructions | Type a sentence asking the agent to hand off | Not the default: costs tokens and turns, and the agent can misread it. Still an option when a family has no command for a step |
| Restart the process | End the CLI and launch a new one | Supported by succession, but needs a new launch; used for recovery |

### Rationale

1. The family's command runs its installed skill directly.
2. `/clear` keeps the host process, which Koinon uses as succession evidence.

### User Impact

A cycled agent resumes with its participant address, claims and handoff.

---

## 6. Decision 5: A coordinator watches and checks a running team

**Status:** Partially superseded on 2026-12-04 by **Push wakes for every agent monitor and coordinator role bounds (#892)** below (items 1 and 3, the interval-facts clause, the no-runtime-behavior statement, and the review condition; the 2026-11-21 text is kept below as history).

- **Decided by:** Robert Capps. **Date:** 2026-11-21, decision board, revision 1 approved (#784).
- **Context:** an orchestrator session of another project described its watch for its members'
  permission prompts. Robert Capps, 2026-11-21, relayed by that session: "that's fantastic. you
  should ask claude-koinon to build a skill around this - likely expand it to be a skill around
  being the orchestrator/coordinator". It did these steps by hand: a watch of the members'
  panes every 20 seconds, a team check about every 20 minutes, Codex dialog handling, and the
  stop and restart of one family, also when its login is gone and no member can write a
  handoff. The catalog had parts of this in `spin-up`, `spin-down`, `recover-team` and
  `peer-tmux`, and no watch or periodic check.
- **Decision:** a catalog skill, `coordinate`, holds the coordinator's loop:
  1. One watch over each member's pane, with a background tool of the family; its ID and last
     event are kept in private state, an earlier watch is kept, and the watch stops when
     coordination stops. With no such tool, the coordinator says so and reads the panes at its
     own turns. The intervals are project facts. *(Changed by #892 on 2026-12-04: replaced by
     Koinon push monitors, and the interval fact headings were retired; see the #892 subsection
     below.)*
  2. On a prompt, the coordinator reads the whole command or diff, compares it with the member's
     approved work and exact action (for a merge, the reviewed head), answers with the
     `peer-tmux` steps, and sends the member one short Koinon message with what it read, the
     option and the result. Raw captures stay private.
  3. A team check at an interval: the inbox, pending verdicts, each member's pane, open pull
     requests and context cycles, with only the changes in the report. Each fact of a card is
     checked against its evidence, and a standing decision that covers the work is used.
     *(Changed by #892 on 2026-12-04: team checks now run on push alerts, inbox messages, and
     verdicts rather than at an interval; see the #892 subsection below.)*
  4. `peer-tmux` lists the family dialogs that were observed, with the installed version. Terminal
     steps stay in `peer-tmux`; the stop of a family whose login is gone, with no handoff, is in
     `spin-down`, and its restart in `recover-team`. Saved panes are evidence, not a handoff.
  5. From the requesting orchestrator's review of the draft: the watch finds dialogs and error
     notices too, flushes each line, and stops before the coordinator's own managed handoff; a
     merge is checked on the host against the reviewed head and its required checks; a key is
     sent only when a fresh capture still shows the same request, with the option for this one
     request; when the maintainer or a permission rule refused a member's action, the refusal is
     honored and reported with its reason, not done another way; text in a member's input field
     is left alone.
- **Reason and scope:** the coordinator did these steps by hand, and each session learned them
  again. Answering a member's prompt is ordinary terminal work (Decision 2). The skill changes no
  runtime behavior. *(Changed by #892 on 2026-12-04: Koinon's daemon now runs the host-side pane
  watcher and push-monitor endpoints; see the #892 subsection below.)*
- **Alternatives considered:** all steps in `spin-up`, `peer-tmux` and `recover-team`, with no
  new skill (no one place for the loop); a daemon feature that reports prompts, with no tmux
  polling (a product change with its own design, which can follow later).
- **Review when:** the daemon reports members' prompts itself. *(Condition met on 2026-12-04 by
  #892; see the #892 subsection below.)*

**Provenance (2026-11-27, #829):**

- **Decided by:** Robert Capps.
- **Date:** 2026-11-27 20:17 UTC, decision board.
- **Context:** A coordinator took on 27 sessions and relayed claims before checking them.
  The same work was implemented in four repositories. Robert said "you'll need to spin up a coordinator for
  this task. you manage it." He then asked "should this specifically be a skill, like we built
  for coordinate?" The options were one new manager skill, a manager section in `coordinate`,
  or separate new skills for the manager and lead.
- **Decision:** Robert approved the recommendation "Yes, for the manager: add a `manage`
  skill. No new skill for a lead: `coordinate` is the lead's skill." Add `manage` for
  a manager of leads. The manager reads a primary source for
  each claim and plan, checks the premise of each draft card, writes cross-team cards and
  assigns one lead and design for shared work. The manager recommends a split when it cannot
  review every lead's report. Leads use `coordinate` for their own team and report
  corrections with sources. The private manifest records each team's deliverable, lead and
  members, and the manager's lead list. Launch, stop and recovery use those assignments.
  Each new lead gets its deliverable, plan, rulings and role in the maintainer's words.
  Launch each member with its chosen model as a native argument so the account default stays
  available for future launches.
- **Reason and scope:** The review workload determines a manager's team size. The lead owns
  pane and prompt work. Koinon retains the existing runtime model and the team manifest stays
  private.

**Release scope for coordinator permission wakes (#892)**

- **Status:** Ended for these three monitors (PR/CI, member idle, and context limit) by Robert
  Capps's 2026-12-04 20:58:00 UTC decision below. The 20:01 UTC v0.13.8 deferral was carried
  out when v0.13.8 shipped without `#892`.
- **Decided by:** Robert Capps.
- **Date:** 2026-12-03, decision board, at 07:59 and 20:01 UTC.
- **Context:** Robert first answered “Approved” at 07:59 UTC to “Ship permission wakes and
  the coordinator role in the next bundle. Defer the other monitors to a follow-up.”
  The v0.13.8 candidate had five preflight rounds with new Medium findings, concentrated in
  #892. The choices were to keep the wakes and run another fix round, or ship the other seven
  fixes so the Grok startup and check permissions could reach users (#901, #902).
- **Decision:** At 20:01 UTC Robert answered “Approved” to “Remove #892 from v0.13.8 and
  ship the other seven items now.” The seven are #877, #887, #893, #896, #897, #901 and #902.
  Keep #892 open and carry its reviewed permission-wake fixes into the following release.
- **Reason and scope:** The seven fixes can ship while the permission wakes get their own
  fix round. In v0.13.8, a coordinator discovers a blocked permission prompt at its next
  pane check.

**Push wakes for every agent monitor and coordinator role bounds (#892).**
- **Decided by:** Robert Capps (push-wake principle, Koinon rollout, and shipping the PR/CI, member-idle, and context-limit push wakes in this bundle; he also stated the coordinator problem below); the specific coordinator role limits, implementation surfaces, caps, and skill details below are **agents' design**.
- **Date:** 2026-12-02 (session, recorded in [issue #892](https://github.com/rwcii/koinon/issues/892) and [comment 7357029485](https://github.com/rwcii/koinon/issues/892#issuecomment-7357029485)), 2026-12-04 (session, recorded in [comment 7405830139](https://github.com/rwcii/koinon/issues/892#issuecomment-7405830139)), and 2026-12-04 20:58:00 UTC (decision board, revision 1, “Approved”).
- **Context:** Coordinators spent ~13% of the weekly limit on timed pane watches, relay
  traffic, and re-checking pairs' work. The question was how Koinon should monitor member
  panes, prompts, and PR/CI state without burning model tokens on timed loops, and how to
  bound the coordinator's role. The options were push wakes built into Koinon for every
  monitor, keeping timed pane/PR watches in the coordinator skill, or hook-only wakes
  without a host fallback. Robert Capps stated on 2026-12-02 (session, recorded in
  [issue #892](https://github.com/rwcii/koinon/issues/892)): "the issue is the coordinators
  are doing way more than their role needs"; on 2026-12-02 (session, recorded in
  [comment 7357029485](https://github.com/rwcii/koinon/issues/892#issuecomment-7357029485)):
  "yes, any monitor that an agent may use should be built this way (push wake), so an agent
  isn't tempted to build a timed wake"; and on 2026-12-04 (session, recorded in
  [comment 7405830139](https://github.com/rwcii/koinon/issues/892#issuecomment-7405830139)),
  answering a recommendation to replace coordinators' timed pane checks with a shell watch
  over `tmux capture-pane`: "this should have been rolled out by koinon." On 2026-12-04,
  because the 2026-12-03 07:59 UTC deferral of the other monitors had not been lifted by a
  later verdict, the bundle-scope options were to ship the PR/CI, member-idle, and
  context-limit push wakes in this bundle and end that deferral for them, or to decline and
  remove the three monitors from the bundle for a follow-up.
- **Decision:** Every Koinon monitor uses push wakes rather than timed model wakes, rolled
  out by Koinon. On 2026-12-04 20:58:00 UTC (decision board, revision 1), Robert Capps's
  verdict was “Approved” on the recommendation “Ship the three other push wakes in this
  bundle.” Its approved terms state: “1. The bundle keeps the PR/CI, member-idle and
  context-limit push wakes. 2. PDR 002 records this verdict. The 2026-12-03 deferral gets the
  status 'Ended for these three monitors'.”
- **Agents' design:** Deliver monitor events as `system_kind: "pane_alert"` through the
  existing content-free wake pipeline with zero timed model wakes:
  1. Hooks report permission waits first (Claude Code `Notification` hook via
     `koinon hook claude-notification` -> `POST /v1/monitor/event` with optional
     per-invocation `event_id` and fixed kind text in `excerpt`; legacy hook excerpts remain
     accepted and private). Permission-prompt, usage-limit, and composer notices all carry
     fixed text with no pane excerpts, hook excerpts, or deduplication digests in the
     coordinator inbox (`#904`, `#1014`); `permission_prompt` alerts deduplicate per open
     prompt with a 5-minute reminder cooldown (`#1014`).
  2. Koinon's host-side daemon pane watcher runs over proven panes as the out-of-model
     fallback for families whose hooks do not report permission waits (`agy`, `codex`,
     `grok`, `opencode`, `deepseek`) and for usage-limit/model dialogs, debounced unsent
     input, and unchanged busy output (`unchanged_output`).
     - **Status and source (hook-family fallback capture throttling, #959 — agents' design):**
       No maintainer decision found. Agents' design within the 2026-12-06 sprint Cost scope
       (`docs/sprints/2026-12-06-unattended-agents/decision.md`, Acceptance 7;
       `docs/sprints/2026-12-06-unattended-agents/definition-of-done.md`, Cost;
       `chunks/07-cpu.md`).
     - **Design and reason:** The options considered were keeping 5-second `tmux capture-pane`
       polls for Claude panes, skipping pane capture entirely for hook-reporting families, or
       throttling periodic fallback capture to 60 seconds while keeping hook-first delivery
       immediate. Keeping 5-second captures kept unnecessary tmux forks running on idle Claude
       sessions, while skipping capture entirely would disable fallback unsent-input,
       limit-dialog, and unchanged-output detection. Periodic fallback capture for
       hook-reporting families (`claude`) therefore runs every 60 seconds instead of every
       5 seconds; hook-first permission and limit alerts remain immediate and clear the
       fallback timer so the next 5-second tick captures the pane to tie the dialog. The
       trade-off is higher detection latency for fallback-only Claude alerts (unsent input
       takes 60–120 seconds across two confirming captures; fallback limit-dialog and
       unchanged-output checks can lag up to 60 seconds), accepted because Claude's primary
       waits arrive via hooks. Scope is `internal/core/pane_watch.go`.
     - **Status and source (60-second pane-proof cache, #959 — agents' design):** No maintainer
       decision found. Agents' design within the 2026-12-06 sprint Cost scope
       (`docs/sprints/2026-12-06-unattended-agents/decision.md`, Acceptance 7;
       `docs/sprints/2026-12-06-unattended-agents/definition-of-done.md`, Cost;
       `chunks/07-cpu.md`).
     - **Design and reason:** The options considered were proving the pane via process-table
       and tmux ancestry walks before every 5-second capture, caching proofs indefinitely for
       a session's lifetime, or caching a verified proof for 60 seconds (`paneProofCacheTTL`).
       Re-proving every 5 seconds added repeated process-table scans and tmux queries for idle
       members, while an unbounded cache risked capturing a reused pane after a host exit. The
       watcher therefore reuses a verified proof for up to 60 seconds and invalidates it
       immediately when `hostEnded` reports the host exited (when `hostStart > 0`), when the
       member's recorded pane/host changes, or when a capture fails. Scope is
       `internal/core/pane_watch.go`.
  3. Member idle (`busy -> idle`), context-limit threshold crossing (without an active managed
     cycle), and host-side GitHub PR/CI check state transitions (`POST /v1/monitor`, `monitor`
     MCP tool, `koinon monitor`) use the same push-wake pipeline. PR notices use a
     PR-specific header and fixed aggregate check statuses (check names stay out of inbox
     notices; GitHub lazy mergeability is excluded), with an **agents' design** daemon-wide
     cap of 10 distinct active `(repository, PR)` targets shared across subscribers
     (idempotent starts; an 11th distinct PR is refused with `pr_monitor_limit`, and the
     coordinator skill stops a finished subscription or checks that PR once per turn): at the 30-second poll interval, single-page PR and
     check-runs responses use `10 × 2 / 30 s = 2,400 req/h` of the user's shared `5,000 req/h`
     GitHub API quota (pagination via `gh api --paginate` and other clients' `gh` calls can
     raise usage further).
  4. Subscriptions are session-scoped (end when a session expires or retires, while carrying
     over to the proven successor during a managed context-cycle pickup), keeping existing
     participant addresses and handoff directories unchanged.
     - **Status (#1015):** In force.
     - **Decided by:** Robert Capps.
     - **Date:** 2026-12-11 (decision board, revision 1).
     - **Context:** Push-monitor subscriptions ended on session retirement across a managed
       context-cycle reset, leaving an alert blind spot during reset/pickup and requiring the
       successor to call `monitor start` manually after every pickup (`#1015`). Options were
       carrying active subscriptions to the proven successor during `ContextCyclePickup`,
       keeping manual resubscription at pickup, or carrying subscriptions earlier at `Register`
       before the successor is proven in the pinned pane.
     - **Decision:** `"approved"` (with no note) to carry active `team` (same repository) and
       `pr` push-monitor subscriptions from the predecessor to the proven successor during
       managed `ContextCyclePickup`.
     - **Reason and scope:** Removes the alert gap after pickup, narrows the gap during the
       reset (in-memory PR baselines survive across the reset unless the daemon restarts, while
       no alerts are delivered to the retired requester before pickup), and removes manual
       resubscription from coordinator pickups, while reusing the proven-successor `carry`
       boundary so unverified sessions never inherit subscriptions.
     - **Agents' design (#1015):** While a managed cycle is unfinished, `teamMonitorRecipients`,
       `githubMonitorStep`, and `loadMonitorSubscriptionsLocked` retain (without polling or
       delivering alerts to) the retired requester's matching-token subscriptions so they
       survive succession and daemon restarts until pickup carries them over or the cycle ends
       without pickup (after which the next tick or restore prunes them). Inside
       `ContextCyclePickup`'s `carry` transaction (when `caller.ID != current.SessionID`),
       re-key the predecessor's matching `team` (same repository as successor) and `pr` entries
       in `monitor.subscriptions.v1` and `Idle` bounds to the successor with its `lifetime_token`
       (minting one in-tx if empty), never clobbering a subscription the successor already started
       and leaving an unreadable settings row unchanged without failing pickup; after commit,
       mirror the move into in-memory `teamSubs`, copied `prSubs` (preserving `initialized`,
       `stateKey`, `checksDigest`, and `fetchErrorNotified` without mutating a shared pointer),
       and `idleAlertAt` under `monitor.mu`. Retained PR targets keep their `pr_monitor_limit`
       cap slots until pickup or cycle end so the total stays within 10 at pickup.

     **Agents' design (#941):** team and PR subscriptions are persisted in the daemon
     store's `settings` table (`monitor.subscriptions.v1`) and restored when the daemon
     starts for active sessions and unfinished managed-cycle requesters (#1015). Restore is best effort and does not refuse
     startup. A readable row is reconciled into memory even when the prune write fails,
     and that write leaves the settings row unchanged. An unreadable row leaves memory
     empty, is not replaced by a later subscription write, and does not fail registration
     or session deletion; those transactions leave the row unchanged. Each session
     lifetime carries a random 128-bit `lifetime_token` on its `sessions` row (schema 42),
     minted on new insert or inactive-to-active revival. An upgraded active row whose
     token is empty receives one on its next registration or monitor operation
     (`ensureSessionLifetimeToken`). The token is stored in each subscription; restore,
     list, recipient lookup, and polling keep a subscription when the session exists, is
     active, and has the matching non-empty token, and restore, recipient lookup, and
     polling also retain (without polling or delivering alerts to) a retired requester's
     matching-token subscriptions while its managed context cycle is unfinished (#1015). Deleting a session
     (`Store.deleteSession`) removes its saved subscriptions in the same transaction
     when the row can be read, and clears matching in-memory subscriptions after commit,
     so a later registration of the same `(family, id)` never revives prior subscriptions.
     A PR fetch failure sends one deduplicated `pr_error`
     notice per failure streak without leaking raw `gh` error text, re-armed after a
     successful fetch.
     Multiple sessions in the same repository may each subscribe to `team` alerts without
     replacing one another (supporting multi-team coordination under `#829`). Starting a
     `team` monitor requires a session registered in a repository (refused with
     `no_repository` otherwise).
  5. `agents/skills/coordinate/SKILL.md` adds a `Role` section (the coordinator reads the
     observer's report and does not repeat the pair's review by rerunning its tests, diffs,
     or review subagents; the WDR 002, Decision 7 completion check and the merge-prompt
     checks in Section 2 remain required), replaces the timed prompt watch with push monitors,
     and links `#853`. Section 3 item 3 holds the `#900` blocking-fact check.
     After a daemon restart the skill lists subscriptions with
     `koinon monitor list --as FAMILY:ID` or the `monitor` tool (`action: "list"`) and
     subscribes again when a subscription is missing. If resubscription fails, the
     coordinator reports the error that start returns. A persistently unreadable saved row
     stays unchanged, and start returns that restore error instead of replacing the row.
- **Reason and scope:** Push wakes eliminate recurring model-wake token burn from timed
  polling loops while keeping prompt content out of inboxes; keeping the coordinator out of
  re-checking pairs' work avoids duplicate token spend and noisy wake loops. For the 2026-12-04 20:58:00 UTC scope approval: “You said that
  every agent monitor must be a push wake, so that agents do not make timed wakes. Without
  these three, coordinators keep timed checks for PR, idle and context state.” Scope is
  Koinon's monitor API, daemon watcher, Claude Notification hook, and
  `agents/skills/coordinate/SKILL.md`.

**Permission-prompt deduplication and per-member alert kinds (#1014).**

- **Status:** In force.
- **Decided by:** Robert Capps.
- **Date:** 2026-12-11 (decision board, initial `#1014` approval) and 2026-12-12 (direct
  terminal decision dropping prompt excerpts from inbox alerts).
- **Context:** Team `permission_prompt` alerts repeated roughly every 5 seconds while the same
  prompt stayed open, carried only fixed text, and applied one uniform `kinds` filter across all
  watched members (`#1014`). Initial board approvals on 2026-12-11 covered shipping all three
  improvements together (5-minute deduplication, bounded prompt excerpts, and per-member
  `member_kinds`) and attempted four fix rounds to keep credentials out of inbox excerpts via
  regex redaction and fail-closed credential-flag denylists. After round 4 failed security and
  code review on additional CLI password flags (`docker login -p`, `az login -p`, `zip -P`, etc.),
  the question on 2026-12-12 was whether to drop prompt excerpts from `permission_prompt` inbox
  alerts and ship the 5-minute dedup and `member_kinds` with fixed-text alerts (Option 1), or
  switch to a narrow command allowlist (Option 2).
- **Decision:** On 2026-12-11 (decision board), Robert Capps approved the `#1014` work item
  (`"approved"`) to add 5-minute open-prompt deduplication and per-member `member_kinds` overrides
  on `team` subscriptions (along with bounded prompt excerpts, which were reversed the next day).
  On 2026-12-12 (direct terminal discussion), Robert Capps rejected copying raw terminal text into
  inboxes (*"this sounds like a bad design at the core"*) and approved Option 1 (*"yes"*) to drop
  prompt-preview excerpts from `#1014`, keeping `permission_prompt` alerts fixed-text
  (`"Check the member's live permission prompt."`) while shipping 5-minute deduplication and
  `member_kinds`.
- **Reason and scope:** Eliminates 5-second permission-prompt alert storms and lets coordinators
  select different alert kinds per teammate without exposing terminal text or relying on an
  incomplete credential-flag denylist (coordinators still capture the live pane before approving).
  Scope is `permission_prompt` deduplication and `team` monitor `member_kinds`; shared
  managed-cycle dialog parsers are unchanged, and inbox alerts and terminal wakes remain
  content-free (ADR 001 Decision 3).
- **Alternatives Considered:**
  1. *Bounded prompt excerpts with regex redaction and a credential-flag denylist:* Initially
     approved on 2026-12-11 and tested through four fix rounds, then dropped on 2026-12-12 after
     round 4 failed security and code review on additional CLI secret flags (`docker login -p`,
     `az login -p`, `zip -P`). Maintaining an open-ended denylist over arbitrary terminal text
     cannot guarantee credentials stay out of inbox alerts.
  2. *Option 2 — narrow command allowlist for prompt excerpts:* Declined on 2026-12-12 in favor of
     Option 1's fixed-text alerts, because coordinators already capture the live pane before
     approving a prompt.
- **Agents' design (#1014):**
  - *Deduplication:* `deliverPaneAlert` computes the in-memory `permission_prompt` dedup digest
    from the normalized dialog text (`normalizePermissionPromptForDedup`, stripping ANSI escapes,
    control characters, and volatile spinner/elapsed-timer status rows such as `Running… (12s)` or
    `• Working (1h 02m 03s • esc to interrupt)`), suppresses duplicates while the same prompt
    stays open, emits at most one reminder every 5 minutes (`permissionPromptReminderWindow`), and
    alerts immediately on a genuinely new prompt (including a new hook `event_id` or a prompt
    replacement without a sampled close). Hook-only alerts without an `event_id` keep the
    10-second expiry so pane-less legacy hooks are not suppressed.
  - *Per-member `member_kinds`:* Accepted as `member_kinds` on `team` `start`
    (`--member-kinds MEMBER=K,...` in CLI, `team_member_kinds` in monitor results, persisted in
    `monitor.subscriptions.v1` as `member_kinds` with downgrade-safe restore via
    `restoreAlertKinds`: if all kinds in a member's override are unknown on downgrade, that
    member is dropped from the restored roster rather than silently re-enabling excluded alert
    kinds, matching `#987`; releases from `#987` up to `#1014` ignore `member_kinds` and
    rewrite the row without it). `resolveTeamMemberKindsLocked` refuses unknown, out-of-roster,
    duplicate, or empty-kind entries and use on non-`team`-`start` actions with
    `invalid_request` / `unknown_member` / `ambiguous_member`, while symmetrically matching
    peer-name and held participant-address (`sess.HoldsAddress`) aliases for a rostered member.
    When a roster lists both a session's peer name and its held participant address, an explicit
    `member_kinds` override on either matching entry takes precedence over the subscription-wide
    `kinds` fallback.

**Terminal-only PR check wake kind (`pr_checks_settled`, #1038).**

- **Status:** In force.
- **Decided by:** Robert Capps.
- **Date:** 2026-12-12 07:52:44 UTC (decision board, revision 1), amended 2026-12-12 16:45:15 UTC
  (follow-up decision board item, revision 1).
- **Context:** Subscribing to `pr_checks` emitted a push wake on every intermediate CI check-count
  transition as jobs finished one by one. The initial options were adding a selectable PR monitor
  kind (`pr_checks_settled`) or adding a new mode field (`checks_mode: "settled"`) to PR
  subscriptions. A follow-up question arose during review on whether `pr_checks_settled` should
  re-arm on the same `HeadSHA` when a late `needs:` job or CI re-run changes the settled check-run
  set, or enforce a strict maximum of one settled wake per `HeadSHA`.
- **Decision:** Robert Capps answered `"approved"` on 2026-12-12 07:52:44 UTC to add selectable PR
  monitor kind `pr_checks_settled` alongside `pr_state`, `pr_checks`, and `pr_error`, keeping
  omitted `kinds` on the existing default (`pr_state`, `pr_checks`, `pr_error` only, with no
  duplicate `pr_checks_settled` wakes). On 2026-12-12 16:45:15 UTC, Robert Capps answered
  `"approved"` to allow `pr_checks_settled` to re-arm its settled wake when a later poll on the
  same `HeadSHA` observes pending runs again or a different settled `ChecksDigest` (late-appearing
  `needs:` jobs or same-head CI re-runs).
- **Reason and scope:** Eliminates intermediate CI-tick wake storms for coordinators while still
  waking immediately on first failure and on final settled results after late jobs or re-runs,
  with zero SQLite schema or wire-field changes. Scope is `internal/core/monitor.go`,
  `internal/core/monitor_test.go`, `internal/core/monitor_cycle_carry_test.go`,
  `internal/mcp/tools.go`, `internal/setup/guide.go`, `PROTOCOL.md`, `docs/USAGE.md`,
  `CHANGELOG.md`, and `agents/skills/coordinate/SKILL.md`.
- **Alternatives Considered:**
  - Adding a boolean/mode option (`checks_mode: "settled"`) to PR subscriptions was declined
    because it requires new CLI flags, HTTP/MCP fields, and persisted subscription JSON fields.
  - Enforcing a strict maximum of one settled wake per `HeadSHA` without re-arming was declined
    because coordinators miss the final outcome on same-head CI re-runs and late `needs:` jobs.
- **Agents' design (#1038):**
  - **Status and source:** In force. No separate maintainer decision found; agents' design for the
    check-state classification, first-poll delivery, and deduplication details of `#1038`.
  - **Design and reason:** When `pr_checks_settled` is selected, intermediate passing check-count
    transitions emit no wake; each head emits at most one wake on its first failing/errored check
    (`failure`, `timed_out`, `startup_failure`, `action_required`, `cancelled`) and one wake per
    settled check-run set (`totalChecks > 0` and zero `in_progress`, `queued`, `pending`,
    `requested`, `waiting`, or `unknown` runs—treating `unknown` as pending avoids falsely
    declaring checks settled on unrecognized GitHub states), combining both into one wake if they
    occur in the same poll. Unlike legacy `pr_checks`, an already-failing or already-settled PR on
    the first poll of a `pr_checks_settled` subscription emits one immediate wake and deduplicates
    unchanged subsequent polls so a check finishing between subscription start and the first poll
    is not silently dropped. Per-head deduplication flags are updated and preserved across
    same-token restarts only while `pr_checks_settled` is selected, reset when `HeadSHA` changes,
    and carry over on managed context-cycle pickup. `sub.checksDigest` updates immediately after a
    `pr_checks` emit succeeds so an error emitting `pr_checks_settled` does not duplicate
    `pr_checks`.

**Selectable alert types, cross-repository members, and prompts during managed cycles (#987).**

- **Status:** In force.
- **Decided by:** Robert Capps. **Date:** 2026-12-08 20:56:03 UTC, terminal (recorded in
  [issue #987](https://github.com/rwcii/koinon/issues/987#issuecomment-7530998137)).
- **Context:** A multi-team coordinator on `v0.13.10` reported nuisance, non-actionable
  `member_idle` wakes for leads waiting between events, which increased token usage when
  subscribing to team alerts for permission prompts. The options were making `member_idle`
  opt-in only or making every alert type selectable by the subscribing agent.
- **Decision:** “all alert types should be selectable by the agent subscribing.”
  `POST /v1/monitor`, the `monitor` MCP tool, and `koinon monitor` accept optional `kinds`
  (`--kinds K,...`) on `team` `start` (`permission_prompt`, `limit_or_model_dialog`,
  `unsent_input`, `unchanged_output`, `member_idle`, `context_limit`) and `pr` `start`
  (`pr_state`, `pr_checks`, `pr_error`). Omitting `kinds` preserves the existing default
  (all alert types for that monitor; amended for `pr` by `#1038`, where `pr_checks_settled` is
  opt-in).
- **Reason and scope:** Lets each coordinator subscribe only to actionable alert types without
  waking on non-actionable transitions. Scope is `internal/core/monitor.go`,
  `internal/core/pane_watch.go`, `internal/mcp/tools.go`, `internal/setup/guide.go`,
  `cmd/koinon/monitor.go`, `cmd/koinon/main.go`, `PROTOCOL.md`, `docs/USAGE.md`, and
  `agents/skills/coordinate/SKILL.md`.
- **Agents' design (#987):**
  - **Status and source:** In force. No maintainer decision found; agents' design for the
    companion field failures and argument/restore semantics of #987.
  - **Design and reason:**
    1. **Cross-repository members and unheld known participant addresses:** When `members` is
       given on `team` `start`, member lookup resolves active sessions across all repositories on
       the same computer (empty `members` still defaults to the caller's launch cohort in its own
       repository), and alert routing delivers to any active subscriber whose roster matches the
       member and selected that alert kind. If a name matches no active session but matches a
       known participant address (`names` table) that no active session holds, `team` `start`
       accepts it as that participant address and watches whichever session next holds it
       (amending the `#952/#946` active-session-only `unknown_member` rule). Options considered:
       keep refusing cross-repo or unheld known addresses (which forces coordinators to retry
       after every peer restart or context cycle), or accept them on `start`; accepting them lets
       a multi-repo coordinator subscribe once across restarts.
    2. **Permission and limit dialogs during managed context cycles:** `paneWatchStep` and
       `ReportHookPaneAlert` continue to deliver `permission_prompt` and `limit_or_model_dialog`
       alerts while a member has an active managed context cycle (keeping `unsent_input`,
       `unchanged_output`, and `context_limit` suppressed during the cycle so cycle resets do
       not emit transient noise). Options considered: suppress all pane alerts during a cycle
       (which hid handoff permission prompts until the cycle deadline expired), or allow only
       blocking dialogs; allowing blocking dialogs unblocks handoffs without adding noise.
    3. **Repository label in alert text:** Team and pane alert headers include `, repo NAME`
       (`memberRepoLabel` / `formatPaneAlertBody`) so a cross-repository coordinator can tell
       which repository an alert came from without an extra lookup.
    4. **Validation of `kinds` (`invalid_request`):** Unknown or duplicate kind names, and
       passing `kinds` / `--kinds` on actions other than `team` `start` or `pr` `start` (`stop`,
       `list`, `reset`), are refused as `invalid_request`. Options considered: silently ignore
       unknown kinds or flags, or refuse them; refusing them mirrors the `#952/#946` `members`
       argument rules so typos and misapplied flags fail visibly.
    5. **Downgrade-safe restore (`restoreAlertKinds`):** When restoring a saved subscription row
       on an older daemon that understands `kinds` (from #987 onward) but does not recognize some
       newer kind names, restore drops only the unknown kinds and keeps the subscription, dropping
       the subscription entry only when every saved kind in that entry is unknown. Releases from
       before #987 do not know `kinds` and ignore/drop that field on rewrite, restoring all alert
       types. Options considered for releases that understand `kinds`: fall back to all alert
       kinds when none are recognized (which would silently re-enable alert kinds the subscriber
       explicitly excluded, such as `member_idle`), refuse daemon startup, or drop only an
       all-unknown entry; dropping only an all-unknown entry preserves best-effort restore (#941)
       without violating the subscriber's explicit kind filter.

**Plan deadline-bound delivery and check blocking facts (#900 — agents' design).**

- **Source and context:** Agents' design prompted by Robert Capps's remarks on 2026-12-03
  ([issue #900](https://github.com/rwcii/koinon/issues/900) and the relayed
  [follow-up](https://github.com/rwcii/koinon/issues/900#issuecomment-7369073862); no formal
  decision-board question or option list was posed). A deadline-bound release missed its
  target. The coordinator disclosed new pull requests as work blocked, waited for approvals
  before starting review preparation, and ran independent steps in series. Robert called out
  work that “was not disclosed in the plan,” said “every PR has a long CI process, and you
  know it,” and directed “then check, don't just idle”. The follow-up relays Robert's
  distinction between checking a blocking fact and repeating the pair's review as a paraphrase.
- **Agents' design:** At intake for a delivery with a deadline, show the whole path from
  workflow files and repository policy. Give the PR bases, merge owners, automatic
  workflows, dispatches, owner decisions, dependencies and measured durations against the
  deadline. Start authorized independent steps together. Prepare the exact preflight and
  open the prerequisite PR before asking for merge approval when policy permits.
  Report known CI risks for each affected PR in the delivery plan before those risks can block
  the release. At a wait, the coordinator checks a blocking fact during that turn or asks
  the owning seat, while the pair and any independent reviewer keep responsibility for their
  reviews.
- **Reason and scope:** Listing the whole path makes its delivery time and required approvals
  visible. Preparation uses time that would otherwise be spent waiting after the verdict.
  Checking the blocking fact moves work forward without repeating a review. Scope is the
  coordinator skill. Each project's publication and approval rules still apply.

**Team members and a reset for an unreadable subscription row (#952, #946 — agents' design).**

- **Status:** In force. The permission-prompt rule is the separate record "Permission
  prompts follow the subscribed team."
- **Source and context:** Robert Capps, 2026-12-06, at a terminal, recorded on the board as
  an fyi card. The sprint decision in
  `docs/sprints/2026-12-06-unattended-agents/decision.md` is "yes, this is correct."
  That approves the five scope groups. Acceptance 6 and the definition of done say the team
  monitor alerts only on the team's members, at a bounded rate, and a bad subscription row
  has a documented reset. The roster rule in that definition of done is: start takes
  participant addresses or peer names, and with none the members are the sessions that share
  the subscriber's launch ID. The mechanism below is the agents' design for that rule.
  No separate decision-board question or option list was posed for this mechanism.
  The alternatives were: follow a peer name when it is issued again, or keep the
  session that held it at start; pin an address to that session, or follow the
  session that holds the address; replace a readable subscription row, or refuse
  it; stop restore when one session cannot be read, or drop that entry and keep
  the others. Permission prompts were left open in that note. The record
  "Permission prompts follow the subscribed team" settles them.
- **Agents' design:** The subscription stores the resolved list. A start with no members
  and an empty launch ID stores an empty list and watches nobody for `member_idle`,
  `context_limit`, permission prompts, usage-limit dialogs, unsent input, or unchanged
  busy output until start is run again. Named members are resolved whether or not the
  caller has a launch ID. A saved row that has no
  `members` field is an older row: restore fills it from that subscriber's launch cohort,
  which is the same default as start with no names, and rewrites the row. When that
  session cannot be read, restore drops that entry and keeps the other subscriptions,
  because one unreadable session must not block every monitor and reset cannot clear a
  readable row. A cancelled call or a busy database leaves the row for the next restore.
  A session in that list that holds a participant address is stored as that address.
  An address recorded for a repository the session has left is not the address it
  holds, so the roster stores the address it holds now, or its peer name when it
  holds none. A pane alert names that same address. A
  session with no address keeps its peer name and the session key from start. A session
  in the maintainer family is not a member. That session is the built-in dashboard
  session, and the pane watcher already leaves it out. Naming it returns `unknown_member`.
  An active sub-agent session can be a member. Those alerts go
  only to a subscriber that stored the member.
  `member_idle` is sent at most
  once for that member for each subscriber in five minutes, on the busy-to-idle change. A later change inside
  the window is not sent, and there is no timer. The inbox row and the bound commit in one
  transaction, and the bound is restored after a restart and after a subscription prune.
  A failed bound write stores neither, so the next busy-to-idle transition can retry inside
  the window. Restore drops a stored bound later than the current time, so a clock
  step does not keep the alert closed after a restart. A delivery does not delete a
  newer bound, so an earlier observation does not send `member_idle` again inside the
  window. A name must match one active session: `unknown_member` or `ambiguous_member`
  (amended by #987 above: a name that matches no active session but matches a known
  participant address that no active session holds is accepted as that address).
  A repeated name, an empty name, a name longer than 256 bytes, or a name that contains a
  C0 control or DEL is an invalid request, so a malformed name is not stored. Surrounding
  whitespace is removed. The field `members` is accepted only on team start. Reset
  takes no kind, repository, pull request, or members. Any other use is an invalid
  request. The subscription stores the session that held a peer name at start.
  A later session that receives that peer name is not watched, because a peer name can be
  issued again. A stored participant address follows the session that holds the address
  (PDR 002, Decision 4). A saved row that lists names and
  has no session keys still matches those names until the next start. `koinon monitor reset`
  replaces only an unreadable `monitor.subscriptions.v1` row with an empty object and records
  `monitor_subscriptions_reset`. A missing or readable row is refused with
  `monitor_row_not_unreadable` and left unchanged. Start and stop still refuse to replace an
  unreadable row. The coordinate skill keeps `koinon monitor team start --as FAMILY:ID` and
  says that this form watches the launch cohort, and that named members watch those sessions.
- **Reason and scope:** A coordinator's monitor was waking on another team's sessions, and
  a repeated idle alert had no bound. Replacing a readable row would drop subscriptions that
  restore can still use. Watching every session in the repository would restore that defect.
  Scope is the monitor API, the daemon's team alerts, the `koinon monitor` usage, and the
  coordinate skill's description of that command.

**Permission prompts follow the subscribed team.**

- **Status:** In force.
- **Decided by:** Robert Capps. **Date:** 2026-12-07, decision board, at 02:40:01 UTC
  and 02:49:10 UTC.
- **Context:** Acceptance 6 says the team monitor alerts only on the team's members.
  The agents' design had left permission prompts open, and the code sent them to
  every team monitor in the repository. The options were to keep that broadcast,
  or to send a permission prompt only to a coordinator who subscribed for that
  member's team. Robert Capps wrote these words at 02:40:01 UTC as the note on a
  decision-board approval, and approved this decision at 02:49:10 UTC: "alerts and
  wakes only go to the coordinator. They do not broadcast to all team members in a
  repo. An agent must be subscribed to the alert."
- **Decision:** A permission prompt uses the same team roster as the other alerts.
  It goes only to a subscriber that stored the member.
- **Reason and scope:** Alerts and wakes go only to the coordinator. They do not
  broadcast to all team members in a repository. An agent must be subscribed to
  the alert. Scope is the daemon's permission-prompt delivery, the `koinon monitor`
  usage, and the guide text for that command.
- **Alternatives Considered:** Keep permission prompts for every team monitor in
  the repository and record that exception. That lost because it broadcasts an
  alert to sessions that did not subscribe for the member.

**Grok auto-review permission dialog detection (#954).**

- **Status and source:** No maintainer decision found. Agents' design within the 2026-12-06
  sprint scope (`docs/sprints/2026-12-06-unattended-agents/decision.md`, Acceptance 4;
  `chunks/04-grok.md`).
- **Decision:** `grokDialog` in `internal/core/cycle_grok.go` recognizes both Grok auto-review
  permission dialog forms (`Auto-review blocked this action` and `Auto-review can't approve
  this action on its own`) with `L/H:select` footers (`2/3`, `2/4`), omitting the unnumbered
  always-approve row from numbered `options` because Grok displays it without a digit, so the
  pane watcher raises `permission_prompt` alerts to subscribed team monitors (fixed-text in
  `formatPaneAlertBody`, PROTOCOL.md).
- **Reason and scope:** Grok auto-review dialogs previously went undetected by the team
  monitor. Scope is `internal/core/cycle_grok.go`.

**Grok sparse numbered option rows in auto-review dialogs (#1045).**

- **Status:** In force.
- **Decided by:** Robert Capps.
- **Date:** 2026-12-12 16:45:04 UTC (decision board, revision 1).
- **Context:** A live Grok Build 1.0.50 auto-review permission dialog (`Auto-review blocked this
  action` with `e edit pattern`) showed footer `1/5:select` and numbered rows `1, 3, 4, 5`
  (skipping `2`) plus one unnumbered always-approve row, causing `grokDialog`'s contiguous
  `len(options) == hi - lo + 1` check to reject it and `classifyGrokPane` to miss the
  `permission_prompt` alert. The options considered were validating strictly increasing numbered
  options bounded by `lo..hi`, or counting unnumbered always-approve rows toward `hi - lo + 1`
  (fragile because Grok adds or omits unnumbered rows independently of the numbered gap).
- **Decision:** Robert Capps answered `"approved"` on 2026-12-12 16:45:04 UTC to replace the
  contiguous `len(options) == hi - lo + 1` check in `grokDialog` with a strictly increasing range
  check (`len(options) >= 2`, first equal to `lo`, last equal to `hi`, each subsequent option
  number strictly greater than the previous one).
- **Reason and scope:** Prevents missed Grok auto-review `permission_prompt` alerts while still
  rejecting malformed, duplicate, non-increasing, or out-of-range option rows. Scope is
  `internal/core/cycle_grok.go`, `internal/core/cycle_grok_test.go`,
  `internal/core/pane_watch_test.go`, `PROTOCOL.md`, and `CHANGELOG.md`.
- **Alternatives Considered:** Counting unnumbered always-approve rows toward `hi - lo + 1` was
  declined because Grok adds or omits unnumbered rows independently of the numbered gap.

**Grok wrapped dialog footer detection on narrow panes (#991 — agents' design).**

- **Status and source:** In force. No maintainer decision found; agents' design for field bug
  #991, which reported two separate v0.13.10 misses: a 78-minute missed Grok `permission_prompt`
  outside a managed cycle on an 80×24 pane with a five-option auto-review dialog, and a separate
  permission-rule dialog miss on a 230×70 pane during a managed cycle (addressed by #987's
  managed-cycle alert change). Covered by synthetic layout fixtures in
  `internal/core/pane_watch_test.go` (no new raw screen capture added under
  `testdata/grok-screens/`).
- **Design and reason:** On an 80-column terminal, Grok's select footer wraps onto two or more
  lines so `L/H:select` is no longer on the last non-empty line. Options considered were scanning
  the entire screen for `:select` (risking false positives from transcript text) or scanning up
  to four trailing non-empty lines before the `┃` dialog box and defensively accepting `[/-]`
  (`L-H:select`, unverified in native captures and covered by synthetic fixtures) in `grokSelect`.
  Bounding the scan to four trailing lines before `┃` detects wrapped footers on narrow panes
  while still requiring a contiguous `┃` option box above it.
  Scope is `internal/core/cycle_grok.go`, `internal/core/pane_watch_test.go`, `PROTOCOL.md`, and
  `CHANGELOG.md`.

**Coordinator manages all peer permission prompts, including rejecting unauthorized ones (#980).**

- **Status:** In force.
- **Decided by:** Robert Capps, 2026-12-08 (terminal direction reported via a field coordinator and
  recorded in the body of GitHub issue #980 by `agy-koinon`) for the scope rule that the
  coordinator manages all prompts and that the gap be filed as a Koinon defect; the rejection
  procedure (direct deny key or highlighted reject/deny read-back before Enter, post-key refusal
  verification, optional feedback text, and reporting in the team report or on the decision
  board) is agents' design within that rule.
- **Context:** `agents/skills/coordinate/SKILL.md` Section 2 item 4 previously told the
  coordinator not to answer a permission prompt outside the member's approved work. In a live
  2026-12-08 session, leaving an out-of-role permission modal unanswered froze the member's pane
  and blocked Koinon inbox wake delivery (including the coordinator's correction message) until
  the maintainer intervened. Robert Capps, 2026-12-08 (relayed in the issue #980 body): "this is a
  koinon defect, report it to agy-koinon. you are to manage all prompts." The defect was filed as
  issue #980. Options for implementing "manage all prompts" on unauthorized requests were leaving
  the modal unanswered while escalating, or actively rejecting the prompt in the pane with the
  same pre-key read-back and post-key verification guards used for approvals.
- **Decision:** The coordinator manages all peer permission prompts. For prompts outside the
  member's approved work (agents' design), the coordinator actively rejects the prompt in the
  pane using the family's prompt UI (preferring a direct deny key such as Escape or an
  immediate-select reject digit with no Enter when supported, or selecting the reject/deny
  option and reading the highlighted option back before Enter for selection-plus-Enter menus,
  with brief feedback when supported), verifies the family's receipt (the dialog is gone with
  no tool execution, and a denial or refusal when the UI shows one), messages the member with
  what was read and why it was rejected, and reports the rejection in the team report or on the
  decision board.
- **Reason and scope:** Unblocks the member's pane so Koinon wakes and correction messages can
  be delivered without maintainer intervention, while keeping the same read-back guard against
  accidental approval. Scope is `agents/skills/coordinate/SKILL.md`, `agents/skills/README.md`,
  `.opencode/commands/coordinate.md`, `internal/contributor/coordinate_push_wake_test.go`,
  `CHANGELOG.md`, and PDR 002 Decision 5.

**2026-12-15 Fix-loop push alerts and protected/default-branch PR monitor terminal clears (#1043, #1070):**

- **Status:** In force as amended by the 2026-12-15 00:46:02 UTC and 01:12:25 UTC follow-ups below (automatic `pr_merged` clears apply only to unpaused streaks `streak < 3` with `merged_at >= first_review_at`; `paused` items lift only via maintainer-authenticated release).
- **Decided by:** Robert Capps (2026-12-12 07:10:36 UTC decision board `"approved"` on `#1043`,
  recorded in WDR 003 Decision 6; and 2026-12-15 00:09:48 UTC decision board, revision 9,
  `"approved"` on `#1070` PR 2a).
- **Date:** 2026-12-15.
- **Context:** WDR 003 Decision 6 (2026-12-12 and 2026-12-14 21:03:08 UTC) approved deduplicated
  `fix_loop_warn` (round 2) and `pr_fix_loop` (round 3) push alerts and allowed both internal
  `pr_merged` and `pr_closed` to lift paused streaks; PR 1 (`#1081`, `5bea9b46`) landed the core
  store and endpoints. Local preflight on PR 2a proved two bypasses: (1) merging into a throwaway
  unprotected base branch lifted a round-3 pause via `pr_merged`, and (2) closing and reopening a
  PR at round 2 (`warn`) reset the streak before round 3. Options considered were: (a) keeping
  `pr_closed` or merges to any base branch clearing streaks; (b) restricting auto-clears to
  `base.repo.default_branch` only (which leaves normal `develop` PRs requiring manual release when
  the default branch is `main`); (c) requiring a per-repository configured trusted-integration-branch
  allowlist; or (d) restricting automatic PR monitor clears to `pr_merged` into
  `base.repo.default_branch` or a GitHub-protected base branch (`branches/{base.ref}.protected ==
  true`, failing closed on lookup error) as a zero-config workflow heuristic, alongside atomic
  per-subscriber alert persistence and the WDR 007 three-PR split (PR 2a/2b/2c).
- **Decision:** On 2026-12-15 00:09:48 UTC (decision board, revision 9), Robert Capps answered
  `"approved"` to:
  > Approve the PR 2a/2b/2c split under WDR 007 and build, review, and merge `#1070` PR 2a on `feat/1070-fix-loop-daemon-alerts` -> `develop`:
  > 1. Emit `fix_loop_warn` once at round 2 and `pr_fix_loop` once per pause episode (crossing round 3; no round 4+ re-alert), quoting `item_key`/`source`. Dedupe per `(subscriber, repo, item_key, kind, first_review_at)`, commit inbox alert + `fix_loop.alerted.v1` atomically, stamp alerted streak via `s.begin`, and retry failed deliveries on the 30s tick.
  > 2. Restrict automatic daemon PR monitor clears to `pr_merged` into `base.repo.default_branch` or a GitHub-protected base branch (`repos/{OWNER}/{REPO}/branches/{base.ref}` -> `protected: true`, failing closed on lookup error) as a zero-config workflow heuristic; unmerged `pr_closed` and unprotected non-default merges do not auto-clear. Match local repos whose `origin` equals `OWNER/REPO`, `pr:OWNER/REPO#N`/`#N` for any PR, `head.ref` only for same-repo PRs, require `last_blocked_head` equal to or an ancestor of `head.sha`, revalidate `(last_blocked_head, first_review_at)` in-transaction, record atomic `fix-loop-terminal-clear` audit, and retry transient failures in memory on the 30s tick.
  > 3. Add unit tests and update PDR 002 Decision 5, WDR 003 Decision 6, `PROTOCOL.md`, `docs/USAGE.md`, `internal/setup/guide.go`, `agents/skills/coordinate/SKILL.md`, and `CHANGELOG.md`.
- **Reason and scope:** Delivers reliable zero-LLM fix-loop notifications, auto-clears PRs merged
  to protected integration branches such as `develop` and `main`, closes both the round-2
  close/reopen reset and throwaway-base merge pause bypasses, and keeps PR 2a single-layer per
  WDR 007. Scope is `internal/core/fix_loop.go`, `internal/core/monitor.go`,
  `internal/core/fix_loop_test.go`, `internal/mcp/tools.go`, `internal/setup/guide.go`,
  `agents/skills/coordinate/SKILL.md`, `PROTOCOL.md`, `docs/USAGE.md`, `CHANGELOG.md`, WDR 003
  Decision 6, and PDR 002 Decision 5.
- **Review when:** GitHub's `protected` flag is a zero-config workflow heuristic (it does not
  inspect who is authorized to merge); revisit if a repository needs an explicit per-repository
  trusted-integration-branch allowlist with merge-control checks.

**2026-12-15 Fix-loop PR terminal-clear timestamp gate and canonical-repo team alert scoping (#1070):**

- **Status:** In force as amended by the 2026-12-15 01:12:25 UTC follow-up below (`pr_merged` auto-clears apply only to unpaused streaks `streak < 3`).
- **Decided by:** Robert Capps.
- **Date:** 2026-12-15 00:46:02 UTC (decision board, revision 4, `"Approved"`).
- **Context:** Local security preflight on `#1070` PR 2a found a pause bypass where an agent could
  record a blocking reject on an older ancestor SHA and start a PR monitor on a historical merged
  PR to clear a newer round-3 pause. Local refusal preflight then flagged that both the
  `merged_at >= first_review_at` clear gate and scoping `fix_loop_warn`/`pr_fix_loop` delivery to
  active `team` subscriptions keyed to the item's canonical repository needed explicit maintainer
  approval. Options considered were: (a) dropping `merged_at >= first_review_at` (reopening the
  historical-PR pause bypass) or broadcasting fix-loop alerts across all repositories (sending
  unrelated repo noise); or (b) approving both narrow guardrails while preserving existing named
  cross-repository member alerts.
- **Decision:** On 2026-12-15 00:46:02 UTC (decision board, revision 4), Robert Capps answered
  `"Approved"` to:
  > 1. Require parseable GitHub `merged_at >= first_review_at` (`first_review_at > 0`) before `pr_merged` clears a fix-loop streak (`fix_loop.go:1307-1386`, `monitor.go:2353-2358`).
  > 2. Route `fix_loop_warn`/`pr_fix_loop` to active `team` subscriptions keyed to the item's canonical repo (`tk.repo`, `fix_loop.go:1121-1137`). Subscriber sessions need not be registered there; named cross-repo member alerts stay intact.
  > 3. Record both in PDR 002 Decision 5 and WDR 003 Decision 6, rerun local preflight on the final head, and ship PR 2a.
- **Reason and scope:** Closes the forged-ancestor historical-PR pause bypass and prevents
  cross-repository fix-loop alert noise while keeping named cross-repository member alerts intact.
  Because GitHub returns second-resolution `merged_at` while Koinon stores millisecond-resolution
  `first_review_at`, a PR merged in the exact same UTC second as `first_review_at` (with nonzero
  milliseconds) is conservatively not auto-cleared. Scope is `#1070` PR 2a
  (`internal/core/fix_loop.go`, `internal/core/monitor.go`, `internal/core/fix_loop_test.go`,
  `PROTOCOL.md`, `docs/USAGE.md`, WDR 003 Decision 6, and PDR 002 Decision 5).

**2026-12-15 Unpaused-only `pr_merged` auto-clears and maintainer-only pause release (#1070):**

- **Status:** In force.
- **Decided by:** Robert Capps.
- **Date:** 2026-12-15 01:12:25 UTC (decision board, revision 2, `"Approved"`).
- **Context:** Local security preflight on `#1070` PR 2a found a Medium pause bypass
  (`origin-remote-spoof-pause-bypass`): an agent with shell access and `gh` could rewrite local
  `remote.origin.url` to a GitHub repository it owns, merge a PR there, and lift its own round-3
  `paused` state via `pr_merged`. Options considered were: (a) accepting `remote.origin.url` as a
  workflow heuristic (keeping `pr_merged` pause clearing, leaving `origin` spoofing open); (b)
  pinning `origin` per repository in daemon `settings` (blocking post-pause rewrites, adding
  state/reset surface and keeping the `protected` heuristic); or (c) restricting daemon `pr_merged`
  auto-clears to unpaused streaks (`streak < 3`) and keeping `paused` (`streak >= 3`) liftable only
  via maintainer-authenticated release.
- **Decision:** On 2026-12-15 01:12:25 UTC (decision board, revision 2), Robert Capps answered
  `"Approved"` to:
  > 1. Restrict daemon `pr_merged` auto-clears to unpaused items (`streak < 3`), verifying `state != paused` inside the same write transaction as the clear and accepted `fix-loop-terminal-clear` audit (`fix_loop.go`).
  > 2. Keep `paused` (`streak >= 3`) liftable only via maintainer-authenticated `POST /v1/maintainer/fix-loop-release` (and PR 2b dashboard release).
  > 3. Update tests, `PROTOCOL.md`, `docs/USAGE.md`, PDR 002 Decision 5, and WDR 003 Decision 6; rerun preflight and ship PR 2a.
- **Reason and scope:** Eliminates the entire `pr_merged` pause-bypass class (`origin` spoof,
  throwaway base, `protected` heuristic) at the root. Limits: merging a paused PR on GitHub no
  longer auto-clears its badge (the maintainer releases it explicitly), round-2 (`streak < 3`)
  automatic clears still rely on local `origin`/GitHub metadata as a workflow heuristic, and the
  in-memory retry queue for transient PR terminal clear failures is capped at 64 entries and 10
  retry attempts per entry (agents'
  design, evicting the oldest entry at saturation to bound daemon memory and API calls). Scope is
  `#1070` PR 2a (`internal/core/fix_loop.go`, `internal/core/fix_loop_test.go`, `PROTOCOL.md`,
  `docs/USAGE.md`, `CHANGELOG.md`, WDR 003 Decision 6, and PDR 002 Decision 5).

---

## 7. Statements this record does not adopt

| Inventory row | Statement (short) | Where it appears | Why not adopted |
| --- | --- | --- | --- |
| C001 | "Nothing types into a terminal"; terminal input as an exception "approved ... for this cycle only" | Removed from the Go sprint plan and spike by PR #305; still in the issue #196 body (Bounds) | Agent-written with no maintainer source; the maintainer rejected it (Decision 2) |
| C002 | Never accept another session's permission dialog | Removed from AGENTS.md and `peer-tmux` by PR #251 | Contradicts the launch requirement (Decision 2) |
| C025 | Send only bare table commands; do not send prose | `peer-tmux` skill | Broader than its source; blocks bootstrap when a skill is missing. The command practice is Decision 4 |
| C026 | Do not leave copy mode; ask the maintainer | `peer-tmux` skill | No source. Fact kept: while a pane is in a tmux mode, `send-keys` input does not reach the agent |
| C027 | A busy pane or any dialog blocks input | `peer-tmux` skill | Stops the startup-prompt work of Decision 2. Fact kept: the wake path defers on a busy or prompting session (Decision 1) |
| C028 | Do not use `/new` | `peer-tmux` skill | No source; the fact about `/new` is in Decision 4 |
| C029 | Do not substitute killing or restarting the process | `peer-tmux` skill | No source for a ban; a restart is a supported recovery path (Decision 4) |

---

## Conclusion

Koinon wakes agents through each family's native channel with a content-free notice and
counts a message as handled only when the agent reads it. Agents interact with other agents'
terminals to launch them and cycle their context, as the maintainer stated; Koinon's own
naming touches only the agent's own terminal. Decision 1 records the wake behavior and the
maintainer's decision on Codex attempts that send no Enter (#849). Decisions 3 and 4 document
current practice. This record remains a draft.

---

## Document History

| Date       | Change           |
| ---------- | ---------------- |
| 2026-10-12 | Initial creation |
| 2026-10-22 | Decision 1: the Claude wake also goes to a `busy` session; only `waiting` defers (#456) |
| 2026-10-23 | Decision 1: each `codex queue` failure has its own code, a non-zero exit is not counted as a notice, and failures are logged (#466) |
| 2026-10-25 | Decisions 2 and 3: removed the "within the task" qualifiers on terminal input (#487) |
| 2026-11-22 | Decision 5: the `coordinate` skill, approved by Robert Capps on 2026-11-21 (#784) |
| 2026-11-25 | Decision 2: the managed context cycle of PDR 006 is built (#822) |
| 2026-11-30 | Decision 1: Codex pane wakes that send no Enter retry without using a notice (#849) |
| 2026-12-01 | Decision 1: agents' design for Linux Antigravity pane wakes, notice accounting and Stop backoff. No maintainer decision found (#844) |
| 2026-12-02 | Align the summary and conclusion with Decision 1 and clarify adapter behavior (#861) |
| 2026-12-02 | Decision 5: record the approved `manage` skill and team assignments (#829) |
| 2026-12-02 | Decision 4: clarify the installed Claude executable and command caller across `/clear` (#859) |
| 2026-12-03 | Decision 5: defer coordinator permission wakes until after v0.13.8 (#892) |
| 2026-12-04 | Decision 5: ship hooks-first push wakes for all Koinon monitors, unified session-scoped `monitor` subscriptions, and coordinator role bounds (2026-12-02 and 2026-12-04 sessions, recorded in #892 and comments 7357029485 and 7405830139) |
| 2026-12-04 | Decision 1: verify Antigravity's pane when fresh status still says `busy`, and keep deferring on fresh `waiting` (#919, agents' design); record Grok `pane_enter_not_sent` no-Enter accounting (#842, agents' design) |
| 2026-12-04 | Decision 5: record the coordinator's deadline plan, merge preparation, CI risk decisions and blocking fact checks (#900) |
| 2026-12-04 | Decision 5: record Robert Capps's 2026-12-04 20:58:00 UTC approval to ship the PR/CI, member-idle, and context-limit push wakes in this bundle, ending the 2026-12-03 07:59 deferral for these three monitors (#892) |
| 2026-12-05 | Decision 5: record agents' design for persisted, lifetime-token-fenced push-monitor subscriptions (`settings` `monitor.subscriptions.v1`, schema 42, removal on `Store.deleteSession`) and deduplicated `pr_error` fetch notices (#941) |
| 2026-12-05 | Decision 5: record best-effort push-monitor restore, including an unreadable `monitor.subscriptions.v1` row that stays unchanged and does not block registration or session deletion, and lazy mint of an empty `lifetime_token` on the next registration or monitor operation (#941) |
| 2026-12-06 | Decision 5: record agents' design for a team monitor that stores its members and alerts only on them, at most one `member_idle` per member in five minutes, and for `koinon monitor reset` replacing only an unreadable `monitor.subscriptions.v1` row (#952, #946) |
| 2026-12-07 | Decision 5: a delivery keeps a newer `member_idle` bound, and restore drops a bound later than the current time. A launch cohort stores a held address. The agents' design names the `members` argument rules (#952, #946) |
| 2026-12-07 | Decision 5: record Robert Capps's decision-board approval that a permission prompt goes only to a subscriber that stored the member (#952, #946) |
| 2026-12-07 | Decision 5: a roster address, and the address in a pane alert, is the one the session holds in its current repository (#952, #946) |
| 2026-12-07 | Decision 5: a cancelled or busy roster read leaves an older subscription row; a session that cannot be read is still dropped. A maintainer session stays off the roster because the pane watcher already leaves it out (#952, #946) |
| 2026-12-07 | Decision 1: record Robert Capps's decision-board approval for Grok unsent-wake `Enter`-only retries (up to 3 total attempts) and `C-u` clear, and agents' design for dimmed ghost-suggestion idle checks and `failed` (`pane_wake_unsent`) delivery recording with maintainer notice (#932); cite ADR 001 Decision 3 for Grok wake wording (#953); Decision 5: record `grokDialog` auto-review dialog detection (#954) |
| 2026-12-08 | Decision 1: record agents' design for wake-worker cadence (message writes, `Register`, `Mutate` reactivation/address gain, `chooseHolder` + 1 s active / 60 s idle fallback, implementing the 2026-12-06 Cost scope); Decision 5: record agents' design for throttling hook-reporting (`claude`) fallback pane capture to 60 s (with 60–120 s unsent-input and up to 60 s fallback latency), next-tick capture on hook-only alerts, and 60 s pane-proof caching (#959) |
| 2026-12-08 | Decision 5: record Robert Capps's terminal direction that all alert types are selectable by the subscribing agent (`kinds` on `monitor` start), and agents' design for cross-repository named members, accepting known participant addresses that no active session holds (amending #952/#946), `, repo NAME` alert labels, `kinds` `invalid_request` refusals, downgrade-safe restore between `kinds`-aware releases, and `permission_prompt`/`limit_or_model_dialog` alerts during active managed context cycles (#987) |
| 2026-12-08 | Decision 1: treat Grok Build's dimmed (SGR-2) `Build anything` placeholder (without `Enter:send`/`Enter:queue`) as an empty box in `grokIdle` and capture post-Enter wake confirmation (`wakeGrok`) with `-e -J` (#986, agents' design) |
| 2026-12-09 | Decision 5: record agents' design for `grokDialog` scanning up to four trailing non-empty lines before the `┃` box and accepting `[/-]` in `grokSelect` so wrapped footers on narrow panes still trigger `permission_prompt` alerts (#991) |
| 2026-12-09 | Decision 1: record agents' design for Grok-only `grokSgrText` treating italic 256-color gray (`\x1b[3m\x1b[38;5;244m`) ghost suggestions under `Tab/→:accept suggestion` as empty in Grok idle and post-Enter checks while keeping #986 `Build anything` SGR-2-only and Codex `sgrDim` unchanged (#981) |
| 2026-12-09 | Decision 5: record Robert Capps's 2026-12-08 terminal direction (relayed in #980) that coordinators manage all peer permission prompts, and agents' design for actively rejecting unauthorized prompts with read-back and refusal verification (`agents/skills/coordinate/SKILL.md`) |
| 2026-12-09 | Decision 1: record agents' design for Codex 0.174.0+ flush-left horizontal U+2500 `─` composer border rules (requiring a flush-left top rule directly above `›` before treating a flush-left bottom rule as a footer separator; #976, part of #1000) |
| 2026-12-11 | Decision 5: record Robert Capps's 2026-12-11 `"approved"` decision (board revision 1) and agents' design to retain a retired cycle requester's subscriptions while unfinished and carry active `team` (same repository) and `pr` push-monitor subscriptions and `member_idle` bounds to the proven successor during managed `ContextCyclePickup` (#1015) |
| 2026-12-12 | Decision 5: record Robert Capps's 2026-12-11 board approvals and 2026-12-12 terminal decision (dropping prompt excerpts from inbox alerts) and agents' design for `permission_prompt` 5-minute reminder deduplication and per-member `member_kinds` overrides on `team` monitors (#1014) |
| 2026-12-12 | Decision 5: record Robert Capps's 2026-12-12 07:52:44 UTC and 16:45:15 UTC `"approved"` decisions adding selectable PR monitor kind `pr_checks_settled` with same-head re-arming on late/re-run checks, and agents' design for first-poll actionable delivery and deduplication (#1038) |
| 2026-12-12 | Decision 5: record Robert Capps's 2026-12-12 16:45:04 UTC `"approved"` decision (board revision 1) for `grokDialog` accepting strictly increasing sparse numbered options bounded by `lo..hi` (e.g. `1/5:select` with rows `1, 3, 4, 5`) so Grok auto-review prompts emit `permission_prompt` alerts (#1045) |
| 2026-12-12 | Decision 1: record Robert Capps's 2026-12-12 17:45:18 UTC `"approved"` decision extending Grok Build `"Build anything"` idle placeholder recognition from SGR-2 dim to include muted neutral 24-bit truecolor gray (`38;2;R;G;B` with `R == G == B <= 128`) (#1047) |
| 2026-12-14 | Decision 1: record Robert Capps's 2026-12-14 16:56:05 UTC `"approved"` decision (board revision 4) treating dimmed/italic-gray Grok wake-history suggestions without `Enter:send`/`Enter:queue` as empty (keeping #932's `Enter`-only / no-`Tab` rule), requiring a newly observed or more numerous matching prompt row in `wakeGrok` (multiset check with `-p -e -J` and `grokComposer`-gated retry/`C-u`, agents' design), and updating `classifyGrokPane` to use `grokComposer`, `grokRunning`, and shortcut-bar `ctrl+c:cancel` (#1030) |
| 2026-12-15 | Decision 5: record Robert Capps's 2026-12-15 00:09:48 UTC `"approved"` decision (board revision 9) for `#1070` PR 2a: `fix_loop_warn` (round 2) and `pr_fix_loop` (once per pause episode at round 3+) push alerts with atomic `fix_loop.alerted.v1` per-subscriber deduplication, `s.begin` alert-streak stamping, and 30 s retry; and automatic PR monitor terminal clears restricted to `pr_merged` into `base.repo.default_branch` or a GitHub-protected base branch (workflow heuristic, failing closed on lookup error) with `origin`/same-repo/ancestor/in-transaction revalidation and `fix-loop-terminal-clear` audit (#1043, #1070) |
| 2026-12-15 | Decision 5: record Robert Capps's 2026-12-15 00:46:02 UTC `"Approved"` decision (board revision 4) for `#1070` PR 2a: require parseable GitHub `merged_at >= first_review_at` (`first_review_at > 0`; conservative on same-second merges with nonzero ms) before `pr_merged` clears a fix-loop streak, and route `fix_loop_warn`/`pr_fix_loop` to active `team` subscriptions keyed to the item's canonical repository (`tk.repo`) while preserving named cross-repository member alerts (#1070) |
| 2026-12-15 | Decision 5: record Robert Capps's 2026-12-15 01:12:25 UTC `"Approved"` decision (board revision 2) for `#1070` PR 2a: restrict daemon `pr_merged` auto-clears to unpaused streaks (`streak < 3`) with an in-transaction `state != paused` check alongside the clear and accepted `fix-loop-terminal-clear` audit, keeping `paused` (`streak >= 3`) liftable only via maintainer-authenticated release (#1070) |
| 2026-12-15 | Decision 1: record agents' design for corroborated Antigravity background-task drawer skip in `agyComposer` (`○ [HH:MM:SS] ... running` rows with `· N task(s) · /tasks` footer indicator, #1058) |
| 2026-12-28 | Decision 1 points to PDR 006 Decision 5 for Antigravity pane wake admission on macOS. |
