# Repository facts — preflight

## Version
1
## Skill
preflight
## Sources
- AGENTS.md
- CONTRIBUTING.md
- docs/engineering/wdr/004-publication-and-verification.md
- docs/engineering/wdr/007-small-prs-and-self-audit.md
- docs/product/pdr/008-portable-skills-explicit-adoption.md
- .koinon/preflight/lenses.md
- scripts/preflight-run.sh
- scripts/preflight-publish.sh

## Review run command
Before this command, complete the WDR 007 pre-preflight self-audit (wiring, `PROTOCOL.md`,
`CHANGELOG.md`, PDR/WDR attribution, and portable skill opt-in). Then run
`scripts/preflight-run.sh --base origin/develop`, for an author of any family. It records
the exact head and keeps the first complete review of the content (WDR 004, Decision 8), and
consults the local Koinon daemon's fix-loop tracker when available (stopping before spawning
workers on a confirmed `paused: true` item, warning and proceeding when offline/unavailable,
keeping `--verify-result` unlocked, and recording per-lens plus all-approved aggregate outcomes;
pass `PREFLIGHT_FIX_LOOP_ITEM` in detached checkouts to match the branch key, because the
`detached:<head>` fallback is head-scoped; WDR 003, Decision 6).
Each missing lens uses a fresh Claude worker in a detached worktree with the change in
.preflight/change.diff, no forge credential and no Koinon connection. Use PREFLIGHT_MODEL
to select the Claude model. Its default is opus.
## Review publish command
scripts/preflight-publish.sh PR, with the author's gh login. It verifies the receipt for the
current head and merge base, checks the saved evidence and posts a comment and the preflight
commit status on that head. Read the reports before posting. If a report contains private
text, remove that text in a sibling LENS.public.md file and keep LENS.md intact. The publisher
scans the copy and posts it as a fenced block.
## Lens policy
.koinon/preflight/lenses.md at the base commit: security, code, standards, refusal and
wording. The wording section has no text, so the run takes the standard wording lens of
agents/skills/preflight/SKILL.md at the same commit. The change that adopts preflight runs
with the head's policy, because its base has none.
## Base ref
origin/develop
## Review reuse
on
## Route and image rules
The worker is `claude -p` on this computer, for an author of any family, with no MCP servers,
no forge token and no Git credential prompt. It has only the Read, Grep and Glob tools, loads
no settings, auto-memory or instruction files, and reads only its worktree: in the default
permission mode a -p run has nobody to grant a read outside it, so the read is denied. Claude
Code still gives it the account's email address. The author reads each report before the
publish command posts it. A codex worker is not used: Codex's read-only sandbox can
read outside the worktree. The publish command checks each report before it posts it.
## Report folder
_preflight/HEAD/RUN/ holds the head's receipt and its reports. _preflight/content-v1/ holds
the saved lens evidence. Use the same report folder across the checkouts that do the review.
## Review procedure
Accept or drop
each finding with a reason, as for peer-review findings (WDR 003, Decision 4);
fix the accepted ones, commit, and run again at the new head. When a later run on the same
content reports new findings, they do not stop the PR; triage each with a reason (WDR 003,
Decision 4) and fix accepted ones in a follow-up or file an issue.
## Docs and agent files
README.md, PROTOCOL.md, CONTRIBUTING.md, AGENTS.md, CLAUDE.md, CHANGELOG.md (Unreleased),
docs/USAGE.md, docs/INSTALL.md, docs/REMOTE-DASHBOARD.md, docs/PERMISSIONS.md,
docs/WORK-ITEMS-COMMANDS.md, agents/skills/README.md, agents/skills/AGENTS.md, each
agents/skills/*/SKILL.md, the guide text in internal/setup/guide.go (`koinon guide --agent
FAMILY`), the command usage text in cmd/koinon/main.go, and the ADR, PDR and WDR README
indexes. The historical documents that say so are out of scope.
