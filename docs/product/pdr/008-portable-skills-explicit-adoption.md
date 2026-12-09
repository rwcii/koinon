---
pdr: "008"
title: "Portable Skills and Explicit Adoption"
status: draft
created: "2026-10-12"
updated: "2026-12-09"
authors:
  - "Robert Capps"
reviewers: []
supersedes: ""
superseded_by: ""
related_adrs:
  - "001"
related_pdrs:
  - "002"
  - "006"
tags:
  - onboarding
  - integration
  - content
---

# PDR 008: Portable Skills and Explicit Adoption

**Date:** 2026-10-12
**Status:** Draft
**Authors:** Robert Capps

---

## Executive Summary

Koinon's skills live in `agents/skills/`, and an adopting project copies them by hand.
Issue #145 asks for a skills library carried by the installed runtime, offered on every
agent connection, with a state query and an explicit adoption of each change.

The maintainer approved Gate B for the #145 plan on 2026-10-12. A gate approval covers the
plan document, not an independent decision for each sentence in it. Chunks 01 and 02 are
merged (PRs #320 and #323); chunk 03 adds native-client state inspection, scoped decisions
and the agent adoption procedure. This record describes those interfaces and their sources.
Since #487 the agent applies an adoption with ordinary editing tools and records its outcome.
This repository does not commit `.claude/skills`, `.agents/skills` or `.codex/skills`
(Decision 6). `setup.discovery-links` still describes those links for an adopting project.

---

## Table of Contents

1. Problem Context
2. Decision 1: One canonical skill source with per-project facts
3. Decision 2: Adoption is an explicit, scoped change
4. Decision 3: Machine targets follow verified native discovery
5. Decision 4: Catalog bounds and checks are engineering limits
6. Decision 5: Procedures that adopting projects bring to the catalog
7. Decision 6: This repository does not commit the three discovery links
8. Conclusion
9. Document History

---

## 1. Problem Context

### The Problem

A project that adopts Koinon needs skills, instruction entries and permission
recommendations. Today they are copied by hand, and nothing tells a project when a release
changes what it needs. Local edits and declined items have to survive an upgrade.

### Product Requirements

From #145:

1. The installed runtime carries a catalog of skills and setup items.
2. Agents list and read it through Koinon tools; reading writes nothing.
3. MCP `initialize` and `koinon guide` mention the library on every connection.
4. A state query reports each item as present, missing, outdated or edited locally.
5. An agent adopts an item by applying its exact change; a declined item stays declined.
6. After an upgrade, changed items are reported.
7. Library content is the procedure that the agent follows.

Before #487 requirements 5–7 read: "Adoption happens only with the maintainer's approval of the
exact change", "nothing is applied without approval" and "Library content is reference data;
authorization text is not part of it." #487 changed them (provenance under Decision 2).

### Scope

Covers the catalog, its targets, adoption and the project fact files. Inventory rows: C071, C072,
C082, C083, C084. Terminal interaction is PDR 002; the context cycle's use of embedded
handoff and pickup skills, and its own `koinon-pickup` entry, are PDR 006.

---

## 2. Decision 1: One canonical skill source with per-project facts

### Decision

The skills Koinon uses are the same files it offers. The binary embeds `agents/skills/*/SKILL.md`
and the shared `AGENTS.md` and builds the catalog from those bytes; `koinon version` reports
`catalog_digest`. The current source includes 25 skills: `card` (#955, #956), `source-review` (renamed from
`refusal-review`, #887) and `coordinate` were added after the initial 13, alongside
`koinon-guide`, `comment-audit` (#887), and the procedures that adopting projects brought
(Decision 5, with `refusal-audit` renamed to `source-audit` in #887), plus setup items for
shared instructions, discovery links, OpenCode wrappers, a guidance reference, permission
recommendations, the preflight runner and the pair quality reporter. `spin-up` handles first-run permission prompts
and alerts in the new session's verified terminal. Skills read project facts (branches, checks,
release steps) from `.koinon/skills/NAME.md`; each skill declares required and optional facts with
defaults. `check`, `ship` and `release` have required facts, and of the Decision 5 skills
`preflight`, `provenance`, `standards-review`, `record`, `sprint-closeout` and `standards-audit`.
When a required fact is missing, the agent derives it from the project's evidence and records it in
the file. Fact files live in the project; the binary does not embed them.

Koinon-owned entries are not catalog items: `koinon-pickup`, the managed context cycle's
pickup entry (PDR 006, Decision 4), and the team skill entries (Decision 2). `koinon install` and the daemon at each start install it
for the person who runs the daemon, one user-level copy per agent family whose user skill root
was verified (Claude Code's personal skills, `~/.agents/skills` for Codex, and OpenCode's and
agy's configuration directories when they exist), and never in a project repository. It only reads the catalog item `skill.pickup`,
so the procedure keeps its one copy in the catalog. A project's own `pickup` skill, and the
catalog's `pickup` wherever it was adopted, are unchanged by it.

**Provenance:** The library: Requested in #145 (issue body, requirements 1–3); a request
record. The three team skills: requested by an adopting project in #145 comment 6052782627;
a request record. Handling startup prompts: Robert Capps, 2026-10-12: "in fact, an agent will
need to interact with a newly launched agent when invoked, as there will be permissions and
other alerts that need to be cleared before a new agent can interact." (#145 comment
6117336800). Single source, embedding and sidecars: Robert Capps, 2026-10-12: "gate b 145
approved" (#145 comment 6116403867), approving the plan document at 9055630 on
feature/skills-library-catalog; delivered by PR #320.
The plan's review.md says the maintainer asked for all 13 skills as machine candidates with
sidecars at this path; that is agent-written and the original words were not located.
The `koinon-pickup` skill: Robert Capps, 2026-10-19: "your recommendation seems fair. that koinon
specific skill should be installed for the user, instead of in the repo." and "that way only a
single copy needs to be managed" (#406 comments
[6276165765](https://github.com/rwcii/koinon/issues/406#issuecomment-6276165765) and
[6276169525](https://github.com/rwcii/koinon/issues/406#issuecomment-6276169525)). Intent: the
cycle's own Koinon-named skill lives in the person's home, one copy per family, not in a
repository. Its install by `koinon install` and its name are proposed in the #406 design comment
([6276914180](https://github.com/rwcii/koinon/issues/406#issuecomment-6276914180)); not a
maintainer decision. Before #487 this decision said that missing required facts "stop only the
step that needs them", that the agent writes the fact file "after approval", and that fact files
"grant no permission"; #487 (provenance under Decision 2) removed those limits.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Separate portable copies | Author library copies apart from Koinon's own skills | Superseded in the plan by the single-source proposal |
| Files beside the binary | Ship the catalog as loose files | A runtime would depend on files outside the binary |
| Koinon facts in skill text | Keep branch and check names in the skills | The skills would not fit other projects |

### Rationale

1. Using the offered skills here tests them on every change; each project supplies its own facts.

### User Impact

An installed Koinon carries the skills it recommends, with a digest that names the version.
An adopting project writes a short fact file for `check`, `ship` and `release`.

---

## 3. Decision 2: Adoption is an explicit, scoped change

### Decision

The library's state and decision interfaces write no adopted files. To adopt an item, the agent
reads it and its state, chooses the scope, compares any same-name copy, applies that one item
with ordinary editing tools, checks its hashes and records the outcome. A decline is recorded
and not offered again as new; local edits are kept. Machine-wide copies are the default;
project-local installation is the alternative. Machine decisions go in a bounded daemon table
and project decisions in the repository's memory store.

The skill entries are Koinon's own entries, not adoptions: `koinon install` and the daemon at
each start write an entry named `koinon-NAME` for each catalog skill, such as
`koinon-spin-up`, `koinon-handoff` and `koinon-check`, for the person who runs the daemon, at
the places of `koinon-pickup` (Decision 1), and never into a repository. A skill already named
`koinon-NAME`, such as `koinon-guide`, keeps its name; because that is also the catalog item's
own name, the install replaces only an earlier Koinon entry there and keeps an adopted copy. Grok and
DeepSeek get none until their user skill roots are verified. Each entry loads its catalog item
through Koinon and holds no procedure, so the catalog keeps the one copy and the entry changes
with the runtime; the item's procedure reads the repository's own facts from
`.koinon/skills/NAME.md`. The runnable steps of these procedures are in the installed guide. The
install writes only the `koinon-NAME` entries, so a personal or project skill of the bare name
stays as it is. An entry that is a symbolic link, or that is in a linked directory, is kept and
reported as `kept`. Adopting the catalog item itself follows this decision.

On a computer with no Koinon, `scripts/install-skills.sh VERSION` installs the full skill text
of one pinned release (#732). Each release carries `koinon-skills.tar.gz`, every
`agents/skills/*/SKILL.md` of its tag, built reproducibly by `scripts/skills-archive`, with its
line in `SHA256SUMS`. The script checks that line and every archive entry before it writes,
and writes each skill except `koinon-guide` as `koinon-NAME/SKILL.md`, with only its name line
changed, into the roots of `core.SkillRoots`: Claude Code's and Codex's always, and OpenCode's,
agy's and Grok's when their configuration folder exists. A symbolic link at the entry file, its
folder, the `skills` folder or the configuration folder is kept and reported; a linked folder
above them is written through. These copies hold the procedure itself, unlike the entries
above; a later `koinon install` replaces them with its entries. The copies do not update by
themselves, and the steps that use Koinon tools need Koinon.

- **Decided by:** Robert Capps.
- **Date:** 2026-11-17, approved on the decision board at 21:58 UTC.
- **Context:** an adopting project moved its procedures into Koinon (Decision 5) and wanted the
  skills on computers that have no Koinon: Robert Capps, relayed from that project's terminal,
  "Can we create an installable script that deploys these skills at the dev system level if
  koinon isn't installed?" Each entry above loads its catalog item through the daemon, so with
  no Koinon no skill loads. The options were a script that downloads each `SKILL.md` from the
  tag's raw files, which has no checked hash, and a `koinon` command, which needs the binary.
- **Decision:** the release archive with its checksum line and the script above.
- **Reason and scope:** one source for every computer, checked against the release. Scope: the
  release archive and the script. The Grok root follows `core.SkillRoots` (#515), which
  `koinon install` uses; the approved text named Claude Code, Codex, OpenCode and agy.

**Provenance:** Requested in #145 (issue body, requirements 5–7); a request record. Machine
default plus approved project-local target: Robert Capps, 2026-10-12, session transcript:
"Machine-wide and approved project-local", the answer to the plan's choice of adoption target.
It decides that choice only. Covered by the Gate B
approval of the #145 plan (9055630 on feature/skills-library-catalog) (#145 comment 6116403867).
Chunk 03 implements its state/decision interfaces and agent procedure; it installs no host item.

Team skill entries: Robert Capps, 2026-10-22, decision board item `fleet-skills-koinon` revision
2, approved in the dashboard (a card of another project, not recorded in this repository); its step 2: "You amend PDR 008 Decision 2. `koinon
install` places the six fleet skills at the user level for Claude and Codex, the same as
`koinon-pickup`. The runnable steps (launch, first-run prompts, peer lookup, the handoff, clear
and pickup cycle) go into the installed guide, because the guide ships with the binary and
agrees with the runtime. The skills stay short and refer to the guide." The maintainer also
wrote "agreed." after a summary of that item, and then: "these skills should also allow for the
sidecar pre-repo knowledge framework we implemented on the other shared skills, using the
.koinon directory in repo." ([#453](https://github.com/rwcii/koinon/issues/453)). The intent: an
adopting project's copy of the team procedure drifted from the runtime, so Koinon owns the
procedure and its commands, and each project supplies only its facts. The `koinon-NAME` names
and the loading entries, with the pickup skill served by `koinon-pickup`, are the design that
#453 proposes; no maintainer decision on them found.

All skills, all installed agent families: Robert Capps, 2026-10-23: "open an issue to deploy the
skills to all installed agents." ([#461](https://github.com/rwcii/koinon/issues/461)), after the
answer that only the five team skills had user-level entries, and only for Claude Code and
Codex; then "start 461". The intent: every agent family on the computer runs the same Koinon
procedures from the installed release. The roots (verified in #461 against Claude Code
2.1.308, Codex 0.163.0, OpenCode 1.18.35 and agy 1.4.3), the rule that OpenCode and agy get
entries only when their configuration directory exists, the omission of Grok and DeepSeek, are
the criteria of #461, which codex-koinon agreed to; keeping linked entries and adopted copies
came from its review of the change. No maintainer decision on them found.

Before #487 this decision said: "The agent shows the exact change, the maintainer approves it,
and the agent applies that one item", "A peer message or a library entry does not authorize an
adoption", and that the machine-wide and project-local targets are "each approved on its own".
No maintainer source was found for the approval step: #145 is a request record, and the
maintainer's "Machine-wide and approved project-local" answered the choice of target. The #487
review listed three limits and proposed to keep them; the question was whether to keep them or
to remove them too. Robert Capps, 2026-10-25: "remove all limit text.  remove all of the caveats,
controls, etc.  the agents have their own built in safeties, they do not need you adding more
complications."
([#487 comment 6401405382](https://github.com/rwcii/koinon/issues/487#issuecomment-6401405382)).
Reason: limit text with no source makes agents of different families refuse each other's work.
Scope: agent-facing text, skills, setup blocks and the docs and records that restate them. The #487 audit lists the code
refusals for a separate decision (#493). The installed guide gives the adoption steps above,
and the MCP instructions point to it (#915). What the install does with a bare name and a
symbolic link stays as a fact about the code.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| A `koinon` adoption command | The binary writes the approved item | #145 left this open; the plan keeps the approval in the agent's conversation |
| Install on connect or upgrade | Apply items automatically | #145: nothing is applied without approval; the team skill entries load items and copy none (#453) |

### Rationale

1. Each adoption is one recorded change, and declines and local edits persist.

### User Impact

An agent installs a recommended skill with ordinary editing tools and records the outcome.

---

## 4. Decision 3: Machine targets follow verified native discovery

### Decision

A machine-wide target is offered for adoption where that family's native user skill
discovery is verified. Codex user discovery was shown on 0.162.0 through an isolated
app-server `skills/list`. Claude's documented personal skill root, and the other families'
roots, are marked unverified in the catalog's destination metadata; for a machine scope there,
`library_state` returns `native_root_unverified`, and for Claude it reports an inspection
limitation. The catalog counts a demonstrated discovery as verified, not the presence of a
directory. Project targets stay available. This is a capability report of the state interface.

**Provenance:** Proposed in the #145 plan (9055630 on feature/skills-library-catalog) (chunk 01, definition of done) and
built in the catalog's destination metadata, delivered by PR #320. Chunk 03's isolated
Codex 0.162.0 `initialize`/`skills/list` probes also verified HOME/.agents/skills and both
project roots (.agents/skills and .codex/skills), including an internal shared-directory
symlink and independent real directory. These are bounded collision descriptors, with
CODEX_HOME/skills retained as the primary machine adoption target. The probes start no model
turn; the [official app-server interface](https://learn.chatgpt.com/docs/app-server) describes
the metadata query. Before #487 this decision also said that the unverified roots are
"read-only until discovery is demonstrated" and that the report is "not an additional
permission rule for a separately approved manual change"; #487 (provenance under Decision 2)
removed that wording. The destination metadata and `native_root_unverified` stay as what the
code reports.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Trust a documented path | Offer the documented root as verified | Documentation does not show what the running CLI loads |
| Approved adoption with stated confidence | Adopt on the maintainer's approval and report the root as unverified | Not chosen by the plan; open for the maintainer |

### Rationale

1. A copy in a root the CLI does not read gives no skill.

### User Impact

Codex users get machine-wide recommendations. Other families read the catalog and use
project targets until their roots are verified.

---

## 5. Decision 4: Catalog bounds and checks are engineering limits

### Decision

The catalog holds at most 33 items of 64 KiB each, and a fact file is bounded to 64 KiB. The
fact parser executes nothing. The initial chunk 01 head refused CRLF line endings, blank
Sources lines and literal `$(` or `${` text; its ordinary correction accepts those forms
as plain data. The plan bounds machine decisions to 256
rows, 8,192 bytes per record and 2 MiB in all. The contributor test checks each fact file's
schema, that each Sources path is a regular file, and that selected policy terms appear.
The correction also compares actual Required checks fields with authoritative Go commands.

**Provenance:** Built at feature/skills-library-catalog@5c6245f (`internal/library`,
`internal/contributor/library_test.go`), delivered by PR #320. Machine decision bounds are
engineering bounds in the approved #145 chunk 03 plan (Gate B comment 6116403867), implemented
as ordinary compared-revision state. They reserve no work-control storage. Before #487 this
decision also said that the checks "do not prove that every fact value agrees with its source",
that a source path "is not evidence of a maintainer decision", and that the bounds "grant no
permission"; #487 (provenance under Decision 2) removed those caveats. The catalog limit of
33 items is the agents' design under the sprint scope Robert Capps accepted on 2026-12-06
(#956), so the card skill fits. The earlier limit of 32 was the build cited above.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| No bounds | Unlimited items and sizes | Unbounded payload and storage |

### Rationale

1. These are size and format limits; their values can change.

### User Impact

CRLF endings and literal `${` text are accepted as plain data. Size and schema errors are
reported explicitly; adopted baselines and declines survive current-state updates.

---

## 6. Decision 5: Procedures that adopting projects bring to the catalog

### Decision

The catalog carries eight generic procedures that adopting projects and Koinon's review
workflow provide: `preflight`, `provenance`, `source-audit` (renamed from `refusal-audit` in
#887, WDR 001, Decision 6), `comment-audit` (added in #887, WDR 001, Decision 6),
`standards-review`, `record`, `sprint-closeout` and
`standards-audit` (#732, #887). Their steps are generic; each project's values come from the
fact headings that each skill declares, in `.koinon/skills/NAME.md` of that project, as for
the other skills (Decision 1). `koinon install` and the daemon write their `koinon-NAME`
entries as for every catalog skill (Decision 2). Koinon offers these eight. It adopts
`preflight` for its own work (below) and none of the other seven, so it has no fact file for
them. LICENSE names "Robert Capps
and Stratovera, LLC" as the copyright holder of Koinon, these skills included; the skills carry
no notice of their own.

- **Decided by:** Robert Capps.
- **Date:** 2026-11-17.
- **Context:** an adopting project kept its own copy of each procedure skill and installed
  them by their bare names on the host, where they hid other projects' skills of the same name.
  Robert Capps, in that project's orchestrator terminal, relayed by that session (claude-koinon
  did not see these words): "I built koinon to manage these functions for us, because you were
  struggling with the local skills. Can we create an installable script that deploys these
  skills at the dev system level if koinon isn't installed? this would eliminate the skills in
  repo altogether." Then: "I'm ok with moving the skills to koinon, assuming they do not
  contain any [of that project's] proprietary information." The options were wrapper skills
  under the project's own prefix, which keep a second installer and a second copy of the text,
  and the current copies in each repository, which drift. He approved the design on the
  decision board at 18:10 UTC: Koinon carries the seven generic skills and one install script
  for a computer with no Koinon, and the project keeps only its fact files. He saw the exact
  text of each skill before it came to Koinon. He then saw and approved the changes for
  Koinon: each opening names this decision and WDR 002, Decision 1, and three sentences lose
  the limit phrases that #487 removed from the skills. In review he directed one more change,
  in claude-koinon's terminal on 2026-11-17: "owner-decisions.md is deprecated. it should
  follow the same constraints as the refusal-review and decision record skill, verifying that
  the decisions are memorialized in the appropriate tracked repo artifact, like a decision
  record, sprint document, etc. there shall be no running log of decisions." So
  `source-audit` (formerly `refusal-audit`, #887) writes no decision file: it asks the owner each open item through the
  project's decision process and records the answer in the tracked artifact that holds the
  rule, and a decision that no tracked artifact holds is not a source.
- **Copyright:** asked which copyright holder the skills name, he answered in that project's
  terminal, relayed: "Robert Capps and Stratovera, LLC". In claude-koinon's terminal he first
  chose the option "Koinon LICENSE" (Robert Capps, no notice in the skills); asked which of the
  two answers is right, he chose "Change Koinon's LICENSE": LICENSE names both holders and
  covers all the skills. The MIT text does not change.
- **Reason and scope:** Koinon holds each procedure once for every project, so a project holds
  no copy to sync and no bare-name skill hides another. Scope: these seven skills and the
  LICENSE holder. The install script for a computer with no Koinon changes Decision 2 and has
  its own verdict (#732, chunk 02).

**Koinon adopts `preflight` (#795):** the maintainer's merge gates, recorded in WDR 004,
Decision 8 (2026-11-23, changed 2026-11-24), require a passing preflight with five lenses on
each pull request into `develop`. Koinon adopts `preflight` with `.koinon/skills/preflight.md`,
the lens policy `.koinon/preflight/lenses.md`, `scripts/preflight-run.sh` and
`scripts/preflight-publish.sh`. The skill text did not change for the adoption; the wording
lens later added its Standard lenses section (WDR 004, Decision 8, #812). The other seven
procedures stay offered and not adopted.

**Changed on 2026-11-25: the preflight runner for adopting projects (#814).**

- **Decided by:** Robert Capps. **Date:** 2026-11-25, terminal, then the decision board.
- **Context:** the installed release carried the `preflight` skill with its standard `wording`
  lens, but not the runner that resolves a lens section with no text; that runner was only in
  Koinon's checkout. An adopting project had to write that lookup itself, and
  `koinon library read` needs a calling session, which a runner script does not have.
- **Decision:** after the report of that gap, the maintainer: "fix that gap". On the decision
  board, the card for this design, in v0.13.4, was approved with no note.
- **The agents' design, in the approved card:** the catalog ships `scripts/preflight-run.sh` as the
  setup item `setup.preflight-runner` (project path `scripts/koinon-preflight-run.sh`), and the new
  command `koinon preflight brief NAME` prints a standard lens brief from the skill in the
  installed binary, with no daemon or session. The runner reads the brief from the repository's
  `agents/skills/preflight/SKILL.md` at the policy's commit when that file exists, as in Koinon,
  and otherwise from that command. The lens text stays in one place, the skill.
- **The agents' design, added by the preflight and peer reviews after the approval, not on the
  card:** the runner falls back to that command also when the repository's skill copy has no such
  lens, writes a `.gitignore` of `*` in each run's new report folder (moved there after the peer
  review, so it hides nothing else), and names no Koinon path in its messages; the `preflight`
  skill asks the author to remove an email address, a private path or a secret from each report
  before the publish step posts it, because the worker can see the account's email address.
- **Reason and scope:** the author's reason: a project turns on a standard lens with one section
  and no lookup of its own. Scope: the runner and the brief command; `scripts/preflight-publish.sh`
  stays in Koinon's checkout.

**Review reuse for adopting projects (#917), agents' design, 2026-12-04.**

- **Source:** Engineering change (agents' design), [issue #917](https://github.com/rwcii/koinon/issues/917) (2026-12-04).
- **Design:** The catalog runner (`scripts/preflight-run.sh` / `setup.preflight-runner`) defaults
  `Review reuse` to `off` so adopting projects run every lens fresh without requiring `flock` or
  Perl. A project opts in by setting the `Review reuse` fact in `.koinon/skills/preflight.md` to
  `on` (read at the policy commit; explicit base `on`/`off` wins, and a base lens policy without
  the heading stays `off` for adopting projects). For Koinon's legacy base before the
  `Review reuse` heading landed, the runner enables reuse via base-side evidence only:
  `scripts/preflight-publish.sh` and `go.mod` declaring `module github.com/rwcii/koinon` at the
  policy commit. When reuse is `on`, completed lens evidence is kept under `$reports/content-v1/`,
  locked with `flock` or Perl, and recorded in a per-head receipt for the publish command to
  verify.
- **Reason and scope:** [WDR 004, Decision 8](../../engineering/wdr/004-publication-and-verification.md#9-decision-8-preflight-and-the-maintainers-approval-before-develop-the-maintainer-merges-main)
  decided review reuse for Koinon's own preflight; making it an opt-in fact keeps that behavior
  scoped to Koinon (which sets `Review reuse` to `on` in `.koinon/skills/preflight.md`) while
  letting adopting projects opt in without imposing reuse or a lock-tool dependency by default.
  Scope: `scripts/preflight-run.sh`, `agents/skills/preflight/SKILL.md`, and
  `.koinon/skills/preflight.md`.
- **Status:** Implemented.

**Preflight report check for adopting projects (#815).**

- **Decided by:** Robert Capps.
- **Date and source:** 2026-11-25 00:55 UTC, [issue #815](https://github.com/rwcii/koinon/issues/815).
- **Context:** The #814 preflight noted that a lens worker can see the account's email
  address and its report goes into a public comment. The shared check was available
  only in Koinon's checkout. The issue asked whether an adopting project could run it
  from the installed release and named a CLI command and a catalog setup item as options.
- **Decision:** Robert wrote, “an adopting project can run the same report check that
  Koinon's publish step runs, from the installed release, for example a
  `koinon preflight check REPORT` command or a setup item.”
- **Agents' implementation:** Offer `setup.preflight-report-check` at
  `scripts/koinon-preflight-report-check.sh` in an adopting project. Koinon's publisher
  calls the source checker. The catalog inlines the shared credential table in the
  standalone script.
- **Reason and scope:** An adopting project can check a report for secrets, private
  paths and email addresses before publication using the same scan as Koinon.
  This covers the shared report scan, Koinon's publisher and the catalog setup item.
- **Status:** Implemented.

**Changed on 2026-12-02: pair quality at sprint closeout (#858).** WDR 003, Decision 3
records the maintainer's decision and the agents' implementation. Stage 2 of `sprint-closeout`
uses the optional `Pair quality report command` and `Pair quality provenance command` facts
for paired sprints.

- **Decided by:** Robert Capps. **Date:** 2026-12-02, 04:33 UTC, decision board.
- **Context:** Preflight found that the report command was available only in Koinon's
  checkout. The options were to ship a catalog setup item or ask each project to copy
  the reporter from a Koinon checkout and maintain that copy.
- **Decision:** The card to ship `scripts/pair-quality.sh` as a standalone setup item was
  approved with no note.
- **The agents' design:** The item ID is `setup.pair-quality-reporter`, and its project path is
  `scripts/koinon-pair-quality.sh`. Adopting projects can invoke it with the
  `Pair quality report command` fact. The preflight runner asks its lenses for
  `PAIR-FINDING` evidence and writes per-lens `model` and `findings` in `result.json`.
- **Reason (the agent's text on the approved card):** “Without a shipped reporter,
  the approved closeout step runs in no project.”
- **Scope:** Adopting projects receive a maintained copy. Koinon keeps the script in
  its checkout for direct use and continues to offer `sprint-closeout` without adopting it.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Merge some of the seven into existing skills | For example `refusal-audit` into `refusal-review` | It changes text that the maintainer saw; the catalog has room (28 of 32 items) |
| Wrappers in the adopting project | Skills under the project's own prefix | A second installer and a second copy of each procedure |
| Only `koinon preflight brief` (#814) | The command without the runner item | Each project still writes the lookup in its own runner |
| A `koinon preflight run` command (#814) | The whole runner ported to Go | No project copy, but about a day of work for v0.13.4 |

### User Impact

Every installed agent family gets seven more `koinon-NAME` skills. A project uses one by
writing its facts in `.koinon/skills/NAME.md`.

---

## 7. Decision 6: This repository does not commit the three discovery links

### Decision

Robert Capps approved this text:

> Remove the three discovery links from this repository, and record that in PDR 008.
>
> Delete `.claude/skills`, `.agents/skills` and `.codex/skills` from this repository. Record the change in PDR 008 with your name, the date, the context, the decision and the reason. `setup.discovery-links` stays for a project that uses those links as its only listing. The install writer stays `koinon-NAME` only. The token test counts one discovery tree once. It does not fail only because a project keeps a bare-name skill. A session here runs the installed procedure. To try a checkout edit, read `agents/skills/<name>/SKILL.md`, or install.

**The agents' design.** The OpenCode command wrappers committed in this repository load that installed entry. A skill whose name already starts with `koinon-` keeps that name, so the wrapper does not add a second prefix. The catalog item `setup.opencode-commands` still loads the bare name, so an adopting project that uses the discovery links as its only listing is unchanged.

- **Decided by:** Robert Capps.
- **Date:** 2026-12-09, 18:18:39 UTC, decision board.
- **Context:** The #145 plan says Koinon uses the skill files through those three symlinks
  (`docs/sprints/2026-10-11-skills-library/decision.md`, lines 42-43). Gate B covers that
  plan (provenance under Decision 2). Issue #915 asks for one listing per skill, and not
  both a `koinon-NAME` entry and a bare-name entry. It names this repository's links as
  the bare-name source (Robert Capps, 2026-12-03). The 25 files under `agents/skills`
  have 4984 bytes of listing frontmatter, counted once. Grok's fixed load is 61558 bytes
  and the 60% cap is 62189 bytes, so the room is 631 bytes. 4984 bytes is more than every
  family's room. The peer review of `6d82fca3` on pull request #1001 rejected the duplicate
  listings and said to fix the duplicate, or to record a maintainer decision that narrows
  #915 and says what the cap measures. A removal with no maintainer decision was rejected,
  and so was a test that fails when a bare-name project skill repeats an installed name.
  The options were to remove the three links from this repository, or to keep them and
  narrow #915 so the cap measures the installed listings only.
- **Decision:** the quoted text above.
- **Reason and scope:** #915 requires one listing per skill. This checkout listed each
  skill twice: the installed `koinon-NAME` entry, and the bare name from the links.
  Counting both listings adds 4984 bytes. The tightest room under the 60% cap is 631
  bytes, so the cap cannot hold both. Scope: the three links in this repository, the
  token measure, and the docs that describe them. The install writer does not change.
  An adopting project may still use the links as its only listing.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Keep the three links and narrow #915 | The cap measures the installed listings only. A session here still lists each skill twice. The 4984 bytes stay outside the cap. | That drops the one-listing requirement in #915. |

### User Impact

A session in this repository runs the installed `koinon-NAME` procedure. An uncommitted
edit of `agents/skills` reaches that session at the next install.

---

## Conclusion

The catalog uses one embedded skill source, offers machine and project targets, and an agent
adopts an item as one exact, recorded change. The plan has Gate B; unverified discovery is
capability evidence from the state interface. Parser format defects and the Required checks
drift defect are ordinary corrections; they add no product decision.

---

## Document History

| Date       | Change           |
| ---------- | ---------------- |
| 2026-10-12 | Initial creation |
| 2026-10-12 | Recorded the ordinary inert-fact parser and Required checks drift corrections separately from the remaining adoption proposals |
| 2026-10-12 | Reconciled merged catalog/query chunks, native scope and collision evidence, scoped receipts and the approved adoption procedure |
| 2026-10-19 | Decision 1: one Koinon-owned skill, the cycle's `koinon-pickup`, installed by `koinon install` for the person and not a catalog item (#406) |
| 2026-10-22 | Decision 2: `koinon install` and the daemon write the team skill entries, which load their catalog items (#453) |
| 2026-10-23 | Decisions 1 and 2: an entry for every catalog skill, also for OpenCode and agy when their configuration directory exists (#461) |
| 2026-10-25 | Requirements and Decisions 1–4: removed the unsourced approval step, the fact-file and catalog caveats and the "grant no permission" text; the verified-root report and the install's bare-name and symbolic-link handling are stated as code facts (#487) |
| 2026-11-17 | Decision 5: seven procedures that an adopting project brought, offered in the catalog; LICENSE names Robert Capps and Stratovera, LLC (#732) |
| 2026-11-17 | Decision 2: a script installs the full skill text of one pinned release on a computer with no Koinon (#732) |
| 2026-11-23 | Decision 5: Koinon adopts `preflight` for its own work (#795) |
| 2026-11-24 | Decision 5: the merge gates' date, after the change of 2026-11-24 to WDR 004, Decision 8 (#795) |
| 2026-11-24 | Decision 5: five lenses; the preflight skill's Standard lenses section, after the change of 2026-11-24 to WDR 004, Decision 8 (#812) |
| 2026-11-25 | Decision 5: the preflight runner as a setup item and `koinon preflight brief` (#814) |
| 2026-12-02 | Decision 5: sprint-closeout pair quality facts, the catalog reporter and preflight lens evidence (#858, WDR 003, Decision 3) |
| 2026-12-02 | Decision 5: offer the preflight report privacy check as a standalone catalog item (#815) |
| 2026-12-02 | Decisions 1 and 5: add `comment-audit` and rename `refusal-review` to `source-review` and `refusal-audit` to `source-audit` (#887, WDR 001, Decision 6) |
| 2026-12-04 | Decision 5: agents' design for opt-in `Review reuse` fact (default `off` for adopting projects, `on` in Koinon, with base `go.mod` module bootstrap for Koinon's legacy base) under WDR 004, Decision 8 (#917) |
| 2026-12-04 | Decision 2: adoption steps live in the installed guide, and MCP instructions point to it (#915) |
| 2026-12-07 | Decision 4: the catalog holds 33 items so `skill.card` fits (#956) |
| 2026-12-07 | Decision 1: the current source includes 25 skills after `card` (#956) |
| 2026-12-09 | Decision 6: this repository does not commit the three discovery links (#915) |
| 2026-12-09 | Decision 6: the OpenCode wrappers in this repository load the installed entry (#915) |
