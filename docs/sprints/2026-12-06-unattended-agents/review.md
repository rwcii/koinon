# Agents work without a person at the pane — plan review

Each finding of the plan review and its disposition. The reviewer reviews the committed plan
hash with `peer-review` (WDR 003).

| Finding | Severity | Disposition |
| --- | --- | --- |
| Round 1, `codex-koinon` at c3eb7fb2: reject | | |
| card-timing: chunk 03 delayed card filing for checks; PDR 005, Decision 5 requires filing at once | High | Fixed. Filing stays "at once"; the check and review are revisions of the filed card, shown by `review`. A contributor test keeps "at once" (chunk 03, DoD). |
| ownership: `tools.go` (05, 08), `wake.go` (04, 07) and `decision_tools.go` (03, 08) had two owners | High | Fixed. `tools.go`, `wake.go`, `dashboard.go`, `routes.go`, `setup.go` and `catalog.go` are shared, with each chunk's section named; the card form moves out of the tool schemas in 03, so 08 does not change `decision_tools.go`. |
| cost-gates: no fixed base, budget or guard for each cost; 07 conditional on the profile | High | Fixed. DoD Cost has one command, budget and guard for each measure; 07 must meet both idle budgets, and the profile orders the work only. |
| succession: risk to legitimate `same_host` successors; only three families tested | Medium | Fixed. 05 changes only which callers are marked; PDR 001, Decision 4 stays; a positive control next to each refusal; a check of each of the six families. |
| verdict-coverage: no task `completed` case; no checks for wake, inbox and refusal text | Medium | Fixed. DoD lists each event with its text and check, and a case for each verdict value. |
| base-citations: wrong marker line; the Codex rule exists; sessions-page call sites | Medium | Fixed. `tools.go` line 449; #937's gap is `install --plan` reporting "current" without the rules file; `dashboard.go` 523 and 621 and `context_policy.go` 403. |
| synthetic-evidence: live pane captures in tracked text; no roster, window or fixture for 06 | Medium | Fixed. The Grok live check uses a disposable session in a synthetic repository; 06 has the roster source, a 5-minute window and a two-team fixture with counts. |
| scope-957: 01 removed the catalog branch names (A-8), outside the approved card | Medium | Fixed. A-8 moves to chunk 02 under #961, which is in the approved scope. |
| New paths not marked | Note | Fixed. Each is marked "(new)". |
| Round 2, `codex-koinon` at 74fd9a45: reject; six round-1 findings closed | | |
| ownership (repeated): 06's new member list is in the `monitor` tool section of `tools.go`, not assigned; `internal/install/` owned by 08 while 02 changes `plan.go` | High | Fixed. `tools.go` names 06's `monitor` schema and dispatch section and excludes it from 08; 08 depends on 06; `plan.go` (02) and `install.go` (08) are shared with named sections, and 08 owns no `internal/install/` path. |
| cost-gates (repeated): the cycle measure covered only orient and pickup and allowed equality; race runs could reuse the test cache; `ps` had no daemon PID; one 100-row count cannot show constant reads | High | Fixed. The cycle measure covers all text one cycle reads, budget 75% of the base; `-count=1`; `ps -o cputime= -p PID` delta of the selected daemon; the page test compares 50 and 100 rows, equal counts, each at most 20. Acceptance 7 requires each head value to be lower than the base, except the page reads, which stay the same. |
| Round 3, `codex-koinon` at 766beae8: pass. Both remaining findings closed; the repeated-finding card request was withdrawn (the item-card rule does not apply to a plan reviewed under a scope fyi). | | |
| Plan change after round 3 (chunk 01 finding): OpenCode has a `question` tool and a `tool.execute.before` hook. The hook goes into chunk 05, which owns the plugin section; 05 now depends on 01 (the route) and moves to group 2; chunk 01 records it in PDR 005. | Note | Bounded re-review requested. |
| Round 4, `codex-koinon` at ade60673: reject, opencode-chunk-gate: chunk 01 and the DoD still required every host hook in 01, so 01 would wait for 05 | Medium | Fixed. 01 does the check, the PDR 005 entry and the Codex hook; 05 implements and tests the OpenCode hook. 01 also owns `internal/setup/codex_hooks.go` (no other chunk changes it). |
| Chunk 01 review finding (ask-host-selection) and grok-koinon's correction: Grok maps `AskUserQuestion` to `AskQuestion`, not to `ask_user_question`; Grok gets its own hook in chunk 01, in named sections of the shared `setup.go` and `remove.go`. | Note | Bounded re-review with chunk 01. |
| agy-koinon's correction: agy 1.5.25 has `ask_question` and a `PreToolUse` hook; the agy hook joins chunk 01, in named sections of the shared `setup.go` and `remove.go`. | Note | Bounded re-review with chunk 01. |
| Chunk 01 preflight at e87add79 (code, standards, refusal reject): the plan promised a separate adoption item while the code adds the rule to the catalog guidance block; chunk 02 had an unsourced `gh pr comment` gate and a paraphrase of #930 | Medium, Low | Fixed. Chunk 01, the DoD and `sprint.md` name the guidance block (`setup.guidance`) and split `catalog.go` by sentence; chunk 02 quotes the maintainer's #930 words for the limit. |
