# Agents work without a person at the pane — definition of done

Each check uses synthetic data and a temporary home, config and state directory, never the
person's real configuration (AGENTS.md, Build and test). Each chunk passes `check` (go vet,
gofmt, `go test -race -timeout 30m ./...`, `git diff --check`, the changelog rule, the
private-content scan) and, for runtime or installation changes, the four `CGO_ENABLED=0`
builds. CI passes on Linux and macOS at the frozen head (WDR 004, Decision 3). Review follows
WDR 003. Records change in the pull request that does the work (WDR 001, Decision 7).

## Next action in view (chunk 01; acceptance 1)

- A contributor test fails when one of `pair`, `sprint`, `check`, `preflight`, `release`,
  `sprint-closeout`, `peer-review`, `record`, `pickup` or `coordinate` tells the agent to ask or
  report to the maintainer with no board card. A control skill text with "ask the maintainer"
  and no card fails.
- The MCP `initialize` reply has the board rule and the no-idle rule (extend
  `TestAgentPrimerOnConnect`). The `context_cycle_orient` and pickup output have both rules.
- Verdict notices: one test for each verdict (approved, declined, feedback, acknowledged)
  checks that the notice names the next step and the tool for it.
- `koinon hook claude-ask`: with PreToolUse input for `AskUserQuestion` and a session that is
  registered with the daemon, the hook prints a deny decision with the board text. For an
  unregistered session, a daemon that does not answer, a bad input, or another tool name, it
  prints nothing and exits 0 (the call goes on). Setup adds one hook group, keeps the
  person's other hooks, writes it again with no change, and `koinon uninstall` removes only
  its own group.
- For each other family: a written check of its hook points. A family with an equivalent tool
  and hook point gets the same hook and test. Each gap gets an issue.
- The adoption item: `library_list` shows it, and `library_state` reports it as an item that
  the project can accept or decline. Setup edits no project file.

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
- The card method (#956) is in a skill or guide section, linked from the guide's Decisions
  section; `manage` has "review before you relay". Contributor tests check both.

## Guide and rules agree (chunk 02; acceptance 3)

- A contributor test lists each `koinon ...` command that the guide or a skill tells an agent
  to run, for each family, and fails when that command is not in the family's installed rules
  and the text does not say that it prompts. A control text with an unlisted command fails.
- The dead Claude `cycle-*` rules are gone, or the binary accepts those commands for Claude.
- Grok: the default rules are written into a temporary Grok `config.toml`, merged with the
  person's rules, and contain only read-only commands, web search and fetch, and the cycle's
  writes inside `_handoff/`. No rule allows a program that runs any code (`python`, `curl`).
  The `git -C PATH` form matches. #923's read-only pickup commands match.
- Codex: the installed rules let `koinon verdict exec` run with no approval prompt, tested on
  a temporary Codex configuration.
- PDR 003 records the rule lists with the maintainer's words where they exist.

## Grok runs alone (chunk 04; acceptance 4)

- Grok wake fixture (from the 2026-12-06 pane captures on #932): the notice is in the input box
  with the `accept suggestion` footer after Enter. The wake sends Tab, then Enter, checks
  again, and stops after a fixed number of tries. A wake that is still unsent is a failed
  delivery with a reason, and the team lead gets a pane alert. The idle check does not treat
  Koinon's own unsent notice as an empty box.
- `grokDialog` finds both auto-review forms from the #954 captures ("blocked this action" with
  3 options and "can't approve this action on its own" with 4), and `classifyGrokPane` reports
  a `permission_prompt` with the command text.
- #953: the written result of the check of Grok's instruction sources. If Grok reads a project
  or user rule, setup writes it and a test checks it. A changed wake text keeps ADR 001,
  Decision 3 (content-free) and the agy matcher in `internal/core/wake_agy.go` matches it.
- Live check on this computer: one Grok managed cycle and one wake-started review with no
  person at the pane, with the pane captures in `verification.md`.

## Addresses are not stolen (chunk 05; acceptance 5)

- Agy and OpenCode: a sub-agent session under the parent's host calls a Koinon tool. The test
  shows that succession refuses it with the reason `subagent`, and the parent's
  acknowledgement still works. The same test for Codex stays green.

## Monitors are correct (chunk 06; acceptance 6)

- Two teams in one repository: the team monitor alerts only on its own members. A burst of
  busy and idle changes gives at most one alert for each member in the rate window.
- A store with an invalid `monitor.subscriptions.v1` row: the documented reset command
  restores a valid empty row, and start and stop work after it.

## Cost (chunks 07, 08, 09; acceptance 7)

- `verification.md` records the 2026-12-06 baseline and the result on this computer, with the
  command for each: daemon CPU over at least 1 hour idle (`ps` cputime), fixed tokens per
  session for each family (bytes / 4 of server instructions, tool list, skill list and
  guide), one managed cycle, the `internal/core` race test time, and a 100-row sessions page
  with `waiting_prompt` rows.
- Chunk 07: a profile before the change; the wake pass and the cycle controller run on a
  signal with a fallback tick; the pane watcher skips panes whose family reports by hook. A
  test counts the queries and tmux calls of an idle tick.
- Chunk 08: a contributor test with a byte budget for the server instructions, each tool's
  description and schema, the skill list and the default guide. One listing per skill.
- Chunk 09: `go test -race -timeout 30m ./internal/core` completes in a fixed budget on this
  computer, measured three times, with nothing else heavy running (no host-wide load).
