# Chunk 08 — Token load

Cites `../decision.md` (acceptance 7) and `../definition-of-done.md` (Cost). Issue #915.
Depends on 01, 02, 03 and 05, which write the text that this chunk shortens.

## Outcome

Each session loads less fixed Koinon text, and a test keeps it from growing again.

## Work

1. `internal/mcp/tools.go`: the shortest description and schema text that keeps each tool
   usable; the card form once, in the guide, not in each decision tool schema.
2. Guide (shared): a core guide by default, with family and topic sections on demand through
   `koinon guide --agent FAMILY --section NAME`.
3. `internal/install/`: one listing for each skill in a session, not both `koinon-NAME` and the
   bare name.
4. `internal/contributor/token_budget_test.go`: byte budgets for the server instructions, each
   tool, the skill list and the core guide.
5. Measure before and after in `../verification.md`. CHANGELOG.

## Tests

As in the definition of done, Cost.
