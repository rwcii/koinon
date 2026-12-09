# Agents work without a person at the pane — chunks

Each chunk cites `decision.md` and `definition-of-done.md`, and merges complete through ship
into develop. Claude drives, Codex observes (WDR 003). One open pull request at a time; a
bundle pull request of reviewed branches is allowed. Chunk 01 is the work that the maintainer
approved on the board on 2026-12-06 (#957). #960 is the next item after this sprint, with its
own card. The release number for the Chunks 01–06 cut is `v0.13.10` (approved 2026-12-08,
`decision.md`); Chunks 07–09 continue after `v0.13.10` ships.

| Chunk | Complete outcome | Issues | Depends on | Owns |
| --- | --- | --- | --- | --- |
| [01 Next action in view](chunks/01-next-action.md) | Each working skill, the first-connect text, pickup and each verdict notice name the next action; questions go on the board; a Claude hook sends AskUserQuestion to the board | #957 | none | `agents/skills/pair/`, `agents/skills/sprint/`, `agents/skills/check/`, `agents/skills/preflight/`, `agents/skills/release/`, `agents/skills/sprint-closeout/`, `agents/skills/peer-review/`, `agents/skills/record/`, `agents/skills/pickup/`, `agents/skills/coordinate/` except the monitor text in items 1 and 4 of `SKILL.md`, `internal/mcp/server.go`, `internal/core/decision_verdicts.go`, `internal/core/context_cycle_orient.go`, `internal/setup/claude_hooks.go`, `internal/setup/codex_hooks.go`, `internal/setup/ask_hook.go`, `internal/core/session_registered.go`, PDR 005 |
| [02 Guide and rules agree](chunks/02-rules.md) | Each command that the text tells an agent to run is allowed by installed rules (except recorded exceptions); Grok default rules; Codex runs `koinon verdict exec` | #961, #930, #933, #923, #937 | none | `internal/setup/permissions.go`, `internal/setup/agy_permissions.go`, `internal/setup/grok_permissions.go`, `agents/skills/peer-tmux/`, `internal/setup/command_rules_test.go`, PDR 003 |
| [03 Card checks and method](chunks/03-cards.md) | Required Context, `changes` and `review` fields, the earlier approved text beside a changing card, the card method, the relay rule in `manage` | #955, #956 | none | `internal/core/decisions.go`, `internal/core/decision_form.go`, `internal/core/dashboard_decisions.go`, `internal/core/web/decisions.html`, `internal/mcp/decision_tools.go`, `agents/skills/manage/`, `agents/skills/card/`, `internal/library/catalog.go`, PDR 007, PDR 008 |
| [04 Grok runs alone](chunks/04-grok.md) | Unsent wakes are sent again or reported; Grok dialogs raise alerts; auto-review reads the inbox message as the request | #932, #953, #954 | 02, 06 | `internal/core/wake_grok.go`, `internal/core/cycle_grok.go`, `internal/core/wake_agy.go` |
| [05 Sub-agents keep off the address](chunks/05-subagents.md) | An agy or OpenCode sub-agent never takes its parent's address | #934, #935, #957 (OpenCode hook) | 01 | `internal/core/succession.go`, PDR 001 |
| [06 Monitors are correct](chunks/06-monitors.md) | Team alerts only for members, rate-limited; a documented reset of a bad subscription row | #952, #946 | 01 | `internal/core/monitor.go` and `internal/core/monitor_test.go`; `heldAliasName` in `internal/core/participants.go`; `cmd/koinon/monitor.go` and `cmd/koinon/monitor_test.go` (new); the roster match, the `member_idle` send, and the inbox insert in `internal/core/pane_watch.go` and `internal/core/pane_watch_test.go`; `internal/mcp/monitor_body_test.go` (new); the monitor text in items 1 and 4 of `agents/skills/coordinate/SKILL.md` |
| [07 Daemon CPU](chunks/07-cpu.md) | Profiled; signal-driven wake and cycle passes; 60 s fallback capture for hook families; fewer observe wakes; batched sessions-page reads | #959, #928, #931 | 04 | `internal/core/context_cycle_controller.go`, `internal/core/context_cycle.go`, `internal/core/context_policy.go`, `internal/core/dashboard_cycles.go`, `internal/core/dashboard_cycle_reads_test.go`, `internal/core/idle_work_test.go` (new), `internal/core/store.go`, `internal/core/storage.go`, `chooseHolder` in `internal/core/participants.go`, `internal/mcp/observe.go`, `internal/mcp/observe_test.go`, `docs/CONTEXT-CYCLE-STORAGE.md`, PDR 006; `internal/core/pane_watch.go`, `internal/core/pane_watch_test.go`, and `internal/core/monitor_test.go` after chunk 06 |
| [08 Token load](chunks/08-tokens.md) | Shorter tool text, a core guide with sections on demand, one installed `koinon-NAME` listing and no second bare-name discovery link in this repository, byte budgets | #915 | 01, 02, 03, 05, 06 | `internal/mcp/work_tools.go`, `internal/contributor/token_budget_test.go`; shared files named below |
| [09 Test time](chunks/09-tests.md) | `internal/core` race tests finish inside a fixed budget | #905 | 01, 02, 03, 04, 05, 06, 07, 08 | `internal/core/testmain_test.go` |

Shared files are not owned: CHANGELOG.md, README.md, AGENTS.md, CONTRIBUTING.md, docs/USAGE.md, docs/PERMISSIONS.md,
PROTOCOL.md, `docs/sprints/2026-10-11-skills-library/definition-of-done.md` (08: this repository no longer commits the three discovery links), and these files in which each chunk changes only its own named section:
`internal/setup/guide.go` (each chunk its own guide section), `internal/setup/setup.go` (01 the
Grok question hook call and the agy hook entry, 02 the Grok rule call, 05 the OpenCode plugin source),
`internal/setup/remove.go` (01 the Grok and agy question hook removal), `internal/setup/command_rules_test.go` (02 the rules test, 06 the DeepSeek `monitor reset` entry, 08 the guide-section command tests), `internal/mcp/tools.go` (05 the sub-agent marker,
06 the `monitor` tool schema and dispatch, 08 the other tool descriptions),
`internal/install/plan.go` (02 the Codex rules check), `internal/install/install.go` (08 the
skill installation), `internal/core/wake.go` (04 `wakeNotice`, 07 the wake loop),
`internal/core/dashboard.go` (07 the sessions-page calls), `internal/core/routes.go` (01 the
`/v1/sessions/registered` entry), `internal/library/catalog.go` (01 the board sentence of the guidance
block, 02 its branch-name sentence, 08 the sentence that points at `--section family`),
`internal/mcp/decision_tools.go` (03 the new fields, 08 shorter text around the card form, which stays),
`internal/mcp/server.go` (01 the first-connect text, 08 the section names in that text),
`agents/skills/pickup/` (01 the next action, 08 the budget lines),
`agents/skills/peer-review/` and `agents/skills/coordinate/` (01 the next action, 08 the section reads),
`agents/skills/peer-tmux/` (02 the terminal steps, 08 the section reads),
`agents/skills/koinon-guide/`, `agents/skills/spin-up/`, `agents/skills/spin-down/`, `agents/skills/recover-team/` and `agents/skills/source-review/` (08 the section reads),
`internal/mcp/checkout.go` (08 the shorter checkout tool text),
`internal/contributor/isolation_test.go` (new; 08 points HOME, the XDG roots, DSH_HOME, CLAUDE_CONFIG_DIR, CODEX_HOME and GROK_HOME at a temporary directory and clears TMUX and the KOINON state variables, so a contributor test cannot read or write the user's agent configuration or Koinon state),
`internal/contributor/agent_primer_test.go`, `internal/contributor/contributor_test.go`, `internal/contributor/doc_text_test.go`, `internal/contributor/permissions_test.go`, `internal/contributor/record_sources_test.go` and `internal/contributor/review_worktree_cleanup_test.go` (08 the guide assertions; `contributor_test.go` also keeps GROK_HOME inside the install fixture),
PDR 003 (02 the rules, 08 the guide-section follow-up),
PDR 005 (01 the board rules, 08 the skill-index decision and the shorter decision text),
`internal/setup/permissions.go` and `internal/setup/agy_permissions.go` (02 the rule lists; 08 the guide section rules, recorded in PDR 003 Decision 4); the command dispatch in `cmd/koinon/main.go` (each chunk adds its own entry), the
skills README, the generated OpenCode wrappers, the store schema version, and PDR 002 (chunks
04, 06 and 07 each add their own decision updates, 04 after 06 and 07 after 04). Files marked "(new)" in a chunk do
not exist at the base. Each chunk adds
its own lines there, and merges develop before its head is frozen. An owned directory owns
every file under it.

## Parallel view

| Group | Chunks | Reason |
| --- | --- | --- |
| 1 | 01, 02, 03 | No dependencies. |
| 2 | 05, 06 | 05 and 06 depend only on 01. 06 follows 01 for items 1 and 4 of `agents/skills/coordinate/SKILL.md`. |
| 3 | 04 | Needs 02's Grok rules for its live check and 06's alert path; adds to PDR 002 after 06. |
| 4 | 07, 08 | 07 changes `wake.go` and `pane_watch.go` after 04; 08 shortens the text that 01, 02, 03, 05 and 06 write. |
| 5 | 09 | Measures the test time after every other chunk. |

## Pairing and review

The maintainer, in the terminal of the Koinon Claude session on 2026-12-06: "I've spun up a
team for you.  they await work." and "I want to test AGY as coordinator once we start work."
So
`agy-koinon` coordinates with `coordinate`: it dispatches each chunk when its dependencies
have merged and no chunk in progress owns an item in common (WDR 002, Decision 7), relays
verdicts, and answers prompts for approved work. `claude-koinon` and `grok-koinon` drive
chunks; `codex-koinon` observes each driver and reviews each exact frozen head with
`peer-review` (WDR 003). Chunk 01 goes to `claude-koinon`, which wrote its approved card.
Codex reviews the plan at its committed hash before the sprint starts; findings and
dispositions go in `review.md`.

## Complete

The sprint is complete when each chunk has merged, each criterion in
`definition-of-done.md` has its evidence, `verification.md` holds the live Grok check and the
cost measurements, and the issues in the table are closed or carry a filed follow-up.
