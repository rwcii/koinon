# Chunk 08 — Token load

Cites `../decision.md` (acceptance 7) and `../definition-of-done.md` (Cost). Issue #915.
Depends on 01, 02, 03, 05 and 06, which write text that this chunk shortens.

## Outcome

The fixed Koinon text per session meets the budget in the definition of done, and a test keeps
it from growing again.

## Work

1. Tool descriptions and schemas (the shared `internal/mcp/tools.go`, except the sub-agent
   marker of chunk 05 and the `monitor` tool of chunk 06, and `internal/mcp/work_tools.go`): the shortest text that keeps each
   tool usable. The card form stays in the decision tool schemas (PDR 007, Decision 1).
   Chunk 08 shortens the text around that form, including `internal/mcp/decision_tools.go`.
2. Guide (shared): a core guide by default, with family and topic sections on demand through
   `koinon guide --agent FAMILY --section NAME`.
3. The skill installation section of the shared `internal/install/install.go` already writes one `koinon-NAME` listing and does not also write the bare name. Checked at the sprint base. This chunk does not change that writer. This repository no longer commits `.claude/skills`, `.agents/skills` or `.codex/skills`. A session here lists the installed names and not a second bare-name copy. `setup.discovery-links` still describes those links for a project that adopts the canonical tree as its only listing. The token test counts a project discovery tree once and fails when a discovery name repeats an installed name.
4. `internal/contributor/token_budget_test.go` (new): the byte budgets.
5. Base and head values in `../verification.md`. CHANGELOG.

## Tests

As in the definition of done, Cost.
