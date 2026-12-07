# Chunk 02 — Guide and rules agree

Cites `../decision.md` (acceptance 3) and `../definition-of-done.md` (Guide and rules agree).
Issues #961, #930, #933, #923, #937.

## Outcome

Each `koinon` command that the guide or a skill tells an agent to run is in that family's
installed rules (except an explicit recorded maintainer exception; prose saying "asks first"
does not substitute for a rule). Grok gets read-only default rules. Codex can
run an approved command through `koinon verdict exec` with no prompt.

## Work

1. `internal/setup/command_rules_test.go` (new; in `setup` to read the installed rule lists):
   list the commands in the guide and the skills for each family; compare with the installed
   rules.
2. `internal/setup/permissions.go`: add `monitor` and the read-only `sessions` forms, or change
   the guide text "need no approval"; remove the dead Claude `cycle-status`, `cycle-ready`,
   `cycle-pickup` rules (the binary refuses them for Claude).
3. `internal/setup/grok_permissions.go` (new): the Grok default rules. Start from the
   `fix/930-grok-readonly-rules` commits (read-only `koinon` commands, web search and fetch,
   #933), rebased on develop. Add the read-only commands of #923 and of the 2026-12-06 report
   on #930 (`cat`, `ls`, `wc`, `tail`, `sha256sum`, `git show`, `git ls-tree`,
   `git rev-parse`, `git merge-base`) and the `git -C PATH` forms; per the 2026-12-06 PDR 003
   Decision 4 approval, `sed -n` and `cp` / `_handoff/` write rules stay out (chunk 04 writes
   the Grok handoff directly). The rule list goes to a board decision before the merge, as #930 Work step 5
   says ("Get a board decision for the rule list and the `rg --pre` limit before the merge").
   The maintainer on #930, 2026-12-04, about which rules go in: "be very careful adding these
   kinds of rules and permissions to the general project rules that are placed on projects
   using koinon in their development process."
4. Codex (#937): `codexVerdictRule` exists (`internal/setup/permissions.go:152, 528`). Find why
   `koinon install --plan` reports "current" when `$CODEX_HOME/rules/` has no Koinon rules file,
   and make the plan report it and install write it (this chunk's section of the shared
   `internal/install/plan.go`, lines 170 to 189, and `plan_setup_test.go`).
5. `agents/skills/peer-tmux/`: command rows for Grok, agy and OpenCode (#958 area A, A-2).
6. Check reviewer A's findings A-3, A-5, A-6, A-7 and A-8 one by one (all listed in #961); fix
   each that is true. A-8 changes the branch-name sentence of the catalog guidance block in the
   shared `internal/library/catalog.go`, a sentence that chunk 01 does not change.
7. Records: PDR 003 with the rule lists and their sources. docs/PERMISSIONS.md, guide
   (shared), CHANGELOG.

## Tests

As in the definition of done, Guide and rules agree.
