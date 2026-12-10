# Shared agent skills

The skills in this directory work in every agent that develops Koinon. `koinon install`
writes each skill once, as `koinon-NAME`, into the user skill directory and does not also
write the bare name. This repository does not commit `.claude/skills`, `.agents/skills` or
`.codex/skills` (PDR 008, Decision 6), so a session here runs the installed procedure. To
try an edit in this checkout, read `agents/skills/<name>/SKILL.md`, or install. OpenCode
also has generated slash-command wrappers that load the installed `koinon-NAME` entries.
Rules for writing a
skill are in [AGENTS.md](AGENTS.md).

## Skills

| Skill | Use it to |
| --- | --- |
| [handoff](handoff/SKILL.md) | Write a snapshot of this agent's work to the ignored `_handoff/<agent>/` at the end of a session. |
| [pickup](pickup/SKILL.md) | Resume from this agent's newest handoff and verify it against the live repository. |
| [sprint](sprint/SKILL.md) | Plan a deliverable of more than one pull request: decision, definition of done, chunks with their dependencies and owned items, a parallel view, peer review of the plan. |
| [check](check/SKILL.md) | Run the checks that must pass before a push. |
| [pair](pair/SKILL.md) | Share one checkout, trade the driver role at committed checkpoints, and finish within fixed criteria and bounded review. |
| [ship](ship/SKILL.md) | Take one change through the project's branch, review and merge policy. |
| [peer-tmux](peer-tmux/SKILL.md) | Inspect a peer terminal or run a handoff, context reset and pickup cycle through tmux. |
| [peer-review](peer-review/SKILL.md) | Review another agent's frozen commit and record the verdict bound to it. |
| [source-review](source-review/SKILL.md) | Check another agent's frozen commit for unsourced refusals, gates and restrictions, maintainer decisions without context, and code comments outside the readability rule. |
| [release](release/SKILL.md) | Promote and publish a release after project-specific checks. |
| [spin-up](spin-up/SKILL.md) | Prepare and carry out a team launch, including first-run prompts. |
| [spin-down](spin-down/SKILL.md) | Collect each session's handoff and complete the team stop plan. |
| [recover-team](recover-team/SKILL.md) | Reconcile team state and carry out a restart plan. |
| [coordinate](coordinate/SKILL.md) | Coordinate a running team: subscribe to push monitors for permission prompts and team events, answer approved prompts and reject unauthorized ones, and hand stops and restarts to spin-down and recover-team. |
| [manage](manage/SKILL.md) | Review team leads' evidence and settle decisions that affect more than one team. |
| [koinon-guide](koinon-guide/SKILL.md) | Read installed runtime guidance and catalog recommendations. |
| [preflight](preflight/SKILL.md) | Run the project's enabled review lenses locally before a pull request, and post one result bound to the head. |
| [provenance](provenance/SKILL.md) | Record each commit's AI-development usage as a Git note, and recount the branch before the merge. |
| [source-audit](source-audit/SKILL.md) | Audit a named scope or whole repository for refusal traps and non-readability code comments, combining `comment-audit` with root-cause proposals. |
| [comment-audit](comment-audit/SKILL.md) | Audit code comments in a named scope against the readability rule, apply each category's action, and report counts by category. |
| [standards-review](standards-review/SKILL.md) | Start an independent standards review of a frozen commit in a fresh context, bound to the head. |
| [record](record/SKILL.md) | Write or change a decision record: route it to its kind and repository, number it and run the record checks. |
| [card](card/SKILL.md) | Prepare a decision card: search earlier decisions, file it at once, then check the facts and the review as revisions. |
| [sprint-closeout](sprint-closeout/SKILL.md) | Finish a sprint: a handoff while its candidates wait, a closeout after they merge, and a read-only policy check. |
| [standards-audit](standards-audit/SKILL.md) | Audit a repository or path in a fresh context for decisions that have no record. |

A typical change runs `check`, then `ship`, with the other agent family running `peer-review` and `source-review`.
A larger deliverable starts with `sprint`. `release` prepares the promotion of the result to `main`.
A project's facts can add a `preflight` before the pull request and the maintainer's board
approval by item or merge-only approval for an exact head (`ship`, "Merge approval").
The facts can also reserve the merge into `main` for the maintainer (`release`, "Promotion merge").

## Run a skill

| Agent | Command |
| --- | --- |
| Claude Code | `/koinon-handoff`. A name that already starts with `koinon-` is unchanged. |
| Codex | `$koinon-handoff`, or select the installed entry from `/skills`. A name that already starts with `koinon-` is unchanged. |
| OpenCode | `/handoff` in this repository; the command loads the installed `koinon-NAME` entry. |
| Any other agent | Tell the agent: "Read `agents/skills/<name>/SKILL.md` and follow it." |

## OpenCode commands

From the repository root, generate the wrappers after adding, renaming, retiring or changing
skill metadata:

```sh
go run ./scripts/skill-commands
go run ./scripts/skill-commands --check
```

The command needs only Go and the checkout. It reads each skill's `name` and `description`
from single-line YAML strings (plain, JSON-style double quoted, or YAML single quoted).
Quote descriptions containing YAML punctuation, such as `description: "Reason: detail"`.
Names match the directory and `[a-z0-9-]+`; native OpenCode command names and aliases are
reserved. The wrappers contain the description and a skill-loading template with one literal
`$ARGUMENTS`. They do not copy skill instructions.

Generated files have an ownership comment. Generation repairs or removes only those files,
and narrowly adopts the nine original wrappers when their template is unchanged. A custom
command that collides with a skill name, modified legacy template or managed symlink causes
an error before any changes. Custom commands and native OpenCode package files are preserved.

Check mode compares bytes and the executable bit without writing; it accepts checkout
permissions from the user's umask. Go contributor tests run it on Linux and
macOS, so missing, changed or obsolete wrappers fail CI. Native discovery was verified with
OpenCode 1.18.35 in a scratch repository with private configuration and no provider calls.
See OpenCode's [commands](https://opencode.ai/docs/commands/) and
[TUI command names](https://opencode.ai/docs/tui/).

## Handoffs

Each agent writes its own `_handoff/<agent>/` in the main checkout, and `pickup` reads the
caller's own directory, or another agent's when the maintainer names it. `_handoff/` is ignored
by Git: handoffs are session state, not part of the product. They go in the main checkout
because a linked worktree is removed when its work merges.

## Layout

```text
agents/skills/          the tracked skills, embedded as the catalog
.opencode/commands/    generated slash commands that load the skills
_handoff/<agent>/       ignored handoffs, one directory per agent (main checkout only)
```

`setup.discovery-links` describes `.claude/skills`, `.agents/skills` and `.codex/skills`
links for a project that adopts the canonical tree as its only listing. This repository
does not commit those links (PDR 008, Decision 6). Install does not add a second
bare-name copy beside `koinon-NAME`.

To add a skill, create `agents/skills/<name>/SKILL.md`, add a row to the table above, and run
`go run ./scripts/skill-commands`. Commit the generated wrappers with the skill change.

## Embedded library and project facts

The Go package here embeds `*/SKILL.md` and the shared `AGENTS.md`; the binary builds its catalog
directly from those bytes. `koinon version` reports `catalog_digest` without reading a checkout.
Setup link/command descriptors derive from the shared layout/metadata; the permissions
recommendation embeds `docs/PERMISSIONS.md` from its own source directory. The setup items
`setup.preflight-runner` and `setup.pair-quality-reporter` embed `scripts/preflight-run.sh` and
`scripts/pair-quality.sh`, respectively. The catalog holds the
skills, the shared authoring file and these setup items; root instructions, sprint plans,
repository fact values and handoffs stay in the checkout. The library tools read the catalog and
record adoption state.

A project using `sprint-closeout` can read `setup.pair-quality-reporter` with `library_read`
and adopt it at `scripts/koinon-pair-quality.sh`. Set `Pair quality report command` to
invoke it with `sh` and the project and sprint arguments. See the
[pair quality instructions](../../docs/USAGE.md#pair-quality-at-sprint-closeout).

All skills are portable machine-wide and project-local candidates. Read the adopting project's
policy and the schema at the end of each skill. Required facts live in that worktree's
`.koinon/skills/NAME.md`; optional facts use declared defaults. Koinon's own fact files cite
public policy/CI sources. Koinon adopts `preflight` for its own work, and offers `comment-audit`, `provenance`,
`record`, `source-audit`, `sprint-closeout`, `standards-audit` and `standards-review` without
adopting them (PDR 008, Decision 5), so it has no fact file for those seven. A missing required
fact is derived from the project's evidence and recorded in the file. Skill adoption and native configuration changes are their own steps.

Codex user discovery was verified in an isolated native home on 0.162.0. The catalog reports
Claude's documented personal location and the other families' user roots as unverified, for
reading, until native discovery is shown. Each destination uses the same canonical bytes; a
user copy and a project copy of one name with different content are reported as a conflict.
