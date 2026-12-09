# Agents work without a person at the pane — definition of done

Each check uses synthetic data and a temporary home, config and state directory, never the
person's real configuration (AGENTS.md, Build and test). Each chunk passes `check` (go vet,
gofmt, `go test -race -timeout 30m ./...`, `git diff --check`, the changelog rule, the
private-content scan) and, for runtime or installation changes, the four `CGO_ENABLED=0`
builds. CI passes on Linux and macOS at the frozen head (WDR 004, Decision 3). Review follows
WDR 003. Records change in the pull request that does the work (WDR 001, Decision 7). Tracked
evidence uses synthetic names, paths and sessions only (PDR 005, Decision 5, public text).

## Next action in view (chunk 01; acceptance 1)

The text in view at each event, and its check:

| Event | Text in view | Check |
| --- | --- | --- |
| First connect, inbox message, refusal, no assigned work | MCP `initialize` instructions | `TestAgentPrimerOnConnect` asserts the board rule, the teammate and maintainer message rules, the refusal rule and the no-idle rule |
| Wake | The wake notice ("... Read your Koinon inbox.") | Existing wake tests; the Grok wake text is chunk 04 |
| Decision point | The open skill | A contributor test fails when `pair`, `sprint`, `check`, `preflight`, `release`, `sprint-closeout`, `peer-review`, `record`, `pickup` or `coordinate` tells the agent to ask or report to the maintainer with no board card; a control text with "ask the maintainer" and no card fails |
| Verdict | The verdict notice | One synthetic case for each verdict: approved and declined (decision), completed and declined (task, PDR 007, Decision 2), feedback, acknowledged (fyi) and dismissed; each notice names its next step and its tool |
| Context cycle | `context_cycle_orient` and the pickup output | A test asserts the board rule and the no-idle rule in both |
| A chat question in Claude Code | The `AskUserQuestion` hook | Below |

- `koinon hook claude-ask`: with PreToolUse input for `AskUserQuestion` and a session that is
  registered with the daemon, the hook prints a deny decision with the board text. A
  post-`/clear` session that the daemon finds through its host process is treated the same.
  For an unregistered session, a daemon that does not answer, a bad input, or another tool
  name, it prints nothing and exits 0 (the call goes on). The daemon route
  `/v1/sessions/registered` has tests for an active, a retired, an expired and an unknown
  session. Setup adds one hook group, keeps the person's other hooks, writes it again with no
  change, and `koinon uninstall` removes only its own group.
- For each other family: a written check of its question tool and hook points, recorded in
  PDR 005, Decision 5 (chunk 01). Codex (`request_user_input`, `request_user_input_async`,
  `PreToolUse` in `hooks.json`) and Grok (`ask_user_question`, `PreToolUse` in
  `~/.grok/hooks/koinon.json`, with a case where the input session differs from
  `GROK_SESSION_ID`) and agy (`ask_question`, `PreToolUse` in Koinon's entry of
  `~/.gemini/config/hooks.json`) get the same hook and test in chunk 01. The OpenCode hook and
  its test are in chunk 05. Each family with no hook point gets an issue.
- The catalog guidance block (`setup.guidance`, which a project adopts or declines) has the
  board rule only (approved item 6; the no-idle rule is checked at first connect and after a
  context cycle); a contributor test reads it for each family. Setup edits no project
  file.

## Card checks and method (chunk 03; acceptance 2)

- `decision_create` and `decision_edit` refuse a decision or task card with an empty Context
  (error code and text tested).
- A card has `changes` (references of earlier cards or record decisions, or `none`) and
  `review` (peer name, card revision, result). `changes` is required on decision and task
  cards. The store migration keeps every existing card readable; a test opens a store from the
  previous schema.
- The dashboard shows `changes` above the recommendation and "not reviewed" when `review` is
  empty. When `changes` names an approved card, the page shows that card's approved
  recommendation beside the new one. Dashboard render tests for each case.
- Filing stays "at once" (PDR 005, Decision 5): the method does its fact check and review as
  revisions of the filed card, and the `review` field shows the state. A contributor test
  checks that the guide and the card skill keep "at once".
- The card method (#956) is in `agents/skills/card/` (new), linked from the guide's Decisions
  section; `manage` has "review before you relay". Contributor tests check both.

## Guide and rules agree (chunk 02; acceptance 3)

- A test lists each `koinon ...` command that the guide or a skill tells an agent
  to run, for each family, and fails when that command is not in the family's installed rules
  or an explicit recorded maintainer exception (prose such as "asks first" does not pass). A
  control text with an unlisted command fails even alongside "asks first" prose.
- The dead Claude `cycle-*` rules are gone, or the binary accepts those commands for Claude.
- Grok: the default rules are written into a temporary Grok `config.toml`, merged with the
  person's rules, and contain only read-only commands and web search/fetch (no `cp` or
  `_handoff/` write rule; per the 2026-12-06 PDR 003 Decision 4 approval, Grok writes its
  handoff directly in chunk 04). The rule list has the maintainer's board decision before the
  merge (#930, Work step 5).
  The `git -C PATH` form matches. #923's read-only pickup commands match.
- Codex (#937): the rule `codexVerdictRule` already exists (`internal/setup/permissions.go:152,
  528`). `koinon install --plan` keeps `current: true` (because the person may have declined the
  rules) and reports any configured family with missing recommended rules in
  `permissions_missing` and unreadable rule files in `permission_notes` (advisory stderr `Note:`
  lines in text mode; PDR 003, Decision 4, 2026-12-07 follow-up). Tests show the plan reports
  both cases and install writes missing rules when accepted.
- PDR 003 records the rule lists with the maintainer's words where they exist.

## Grok runs alone (chunk 04; acceptance 4)

- Grok wake fixture (synthetic screens built from the 2026-12-06 captures on #932): the notice
  is in the input box with the `accept suggestion` footer after Enter. The wake re-checks that
  no dialog or running turn appeared, retries Enter only (no Tab, per the 2026-12-07 board
  amendment recorded in PDR 002, Decision 1), checks again, and stops after 3 total attempts.
  A wake that is still unsent tries to clear the box with C-u when the pane is not in a mode,
  records a failed delivery with a reason (`pane_wake_unsent`) and a maintainer notice, and
  sends the team lead an `unsent_input` pane alert. The idle check does not treat Koinon's own
  unsent notice as an empty box.
- `grokDialog` finds both auto-review forms from the #954 captures ("blocked this action" with
  3 options and "can't approve this action on its own" with 4), and `classifyGrokPane` reports
  a `permission_prompt` with the command text.
- #953: the written result of the check of Grok's instruction sources. If Grok reads a project
  or user rule, setup writes it and a test checks it. A changed wake text keeps ADR 001,
  Decision 3 (content-free) and the agy matcher in `internal/core/wake_agy.go` matches it.
- Live check: a disposable Grok session launched in a temporary synthetic repository, with a
  synthetic peer, runs one managed cycle and one wake-started review comment to a local file
  with no person at the pane. `verification.md` records the commands, the outcome and the
  pane text with synthetic names only.

## Addresses are not stolen (chunk 05; acceptance 5)

- For each family (Claude, Codex, Grok, agy, OpenCode, DeepSeek), a written check of how the
  host starts a sub-agent and what Koinon sees from it. For each family that can start one: a
  sub-agent session under the parent's host calls a Koinon tool, and succession refuses it with
  the reason `subagent`; the parent's acknowledgement still works.
- Positive control next to each refusal: the parent's own successor after a reset or
  `/clear` still takes the address by `same_host` succession, as PDR 001, Decision 4 permits.
- The Codex sub-agent test stays green.
- OpenCode `question` hook (chunk 05): the plugin denies `question` for a registered session
  with the board text, and lets it through for an unregistered session or a daemon that does
  not answer; tested with a synthetic plugin call.
## Monitors are correct (chunk 06; acceptance 6)

- Roster source: `koinon monitor team start` takes the members as participant addresses or
  peer names; with none, the members are the sessions that share the subscriber's launch ID.
  The subscription stores the list.
- Fixture: two teams in one synthetic repository, three members each, a controlled clock.
  Team A's monitor alerts only on team A's members (expected recipients listed). A burst of 10
  busy and idle changes of one member within 60 s gives exactly 1 `member_idle` alert in a
  5-minute window, and the next change after the window gives 1 more.
- A store with an invalid `monitor.subscriptions.v1` row: the documented reset restores a
  valid empty row with an event, and start and stop work after it.

## Cost (chunks 07, 08, 09; acceptance 7)

Each measure runs the same command at the base (develop at the sprint start) and at the
chunk's head, on this computer, with nothing else heavy running (no host-wide load).
`verification.md` records both values.

| Measure | Command | Budget | Guard |
| --- | --- | --- | --- |
| Idle daemon work (07) | A test starts a store with 20 registered idle sessions and no messages, advances 60 s, and counts SQL queries and tmux calls | at most 10% of the base count | The test, with the count as its limit |
| Idle daemon CPU (07) | A fresh `koinon serve` with a temporary state directory and 20 registered synthetic idle sessions; read `ps -o cputime= -p PID` of that daemon at start and after 30 min; the delta | at most half of the base delta | Recorded in `verification.md` |
| Sessions page reads (07) | A test renders a 50-row and a 100-row page, each with 10% `waiting_prompt` rows, and counts the database reads of each | the two counts are equal, and each is at most 20 | The test |
| Fixed tokens per session (08) | Bytes of the `initialize` instructions, the tool list, the skill list, the default guide and the family section, for each family. The skill list is the installed listings plus one copy of each project discovery tree. The family section is the startup text the core tells every session to read. Review checkouts stay in their own section (WDR 002, Decision 4) | at most 60% of the base total | `internal/contributor/token_budget_test.go` (new) |
| One managed cycle (08) | Bytes of the text that one cycle reads, with a synthetic handoff directory: the `handoff` skill, the managed-cycle guide section, the fixed load after the clear, the orient output and the `pickup` skill | at most 75% of the base | The same test |
| `internal/core` race tests (09) | `go test -race -count=1 -timeout 30m ./internal/core`, three runs | each run under 20 min | Recorded in `verification.md`; a CI timeout change goes on its own card (WDR 004, Decision 3) |

Chunk 07 must meet its two idle budgets whatever the profile shows; the profile chooses the
order of the work, not whether it is done.
