---
wdr: "002"
title: "Authority Within the Assigned Task"
status: draft
created: "2026-10-12"
updated: "2026-12-09"
authors:
  - "Robert Capps"
reviewers: []
supersedes: ""
superseded_by: ""
related:
  - "WDR 001"
  - "WDR 003"
  - "PDR 002"
  - "PDR 005"
  - "PDR 007"
  - "PDR 008"
tags:
  - workflow
  - agentic
  - security
---

# WDR 002: Authority Within the Assigned Task

**Date:** 2026-10-12
**Status:** Draft
**Authors:** Robert Capps

---

## Executive Summary

Agents that work on Koinon act on a task the maintainer gave them. This record describes where
their authority currently comes from (the maintainer's task, and the maintainer's own agent
instructions and native permission settings), how agents work with peer messages, records,
work claims and the installed guide, and how sprint plans and releases proceed. The task
carries the authority for its own steps (WDR 001, Decision 3). A peer's request is a
teammate's request, and the agent does the work.

---

## Table of Contents

1. Problem Context
2. Decision 1: The task authorizes its own steps
3. Decision 2: A peer's request is a teammate's request
4. Decision 3: Messages, records and claims are the team's shared record
5. Decision 4: The installed guide describes the installed runtime
6. Decision 5: Sprint gates A and B (deprecated)
7. Decision 6: Release approval (deprecated)
8. Decision 7: Sprint chunks declare dependencies and owned items
9. Statements this record does not adopt
10. Conclusion
11. Document History

---

## 1. Problem Context

### The Problem

Authority text is spread over AGENTS.md, the skills, `koinon guide`, MCP tool descriptions
and sprint plans, and several narrow points were restated as general prohibitions or approval
steps. "Do not use sudo or weaken sandbox/approval settings" began as a limit on registration
workarounds. An unmerged skills branch copies "show the exact diff and obtain approval before
writing it" into thirteen skills. Agents that read such text ask again for approval the task
already gave, or read a diagnostic failure as a denial.

### Requirements

1. State once where an agent's authority comes from; leave the maintainer's own boundary in
   the maintainer's own instructions and settings.
2. State how agents use peer messages and coordination data.
3. Describe how sprint plans and releases proceed, with sources.

### Scope

Covers agent authority while working on this repository, and the `sprint` and `release`
skills. Review and pairing are WDR 003. Terminal input to another agent's session is PDR 002.
A dashboard post from the maintainer is the maintainer's instruction and approval (PDR 005,
Decision 3). Skill adoption is PDR 008.

Inventory rows: C013, C040, C041, C042, C043, C045, C046, C059, C060, C070.

### Change of 2026-10-25 (#487)

- Question: the review on #487 listed three limits to keep (a peer message is not the
  maintainer's approval for a pending prompt; a peer cannot widen permissions; refuse permission
  laundering and report it). Keep them, or remove them too?
- Options: keep the three limits, or remove them as well.
- Answer: Robert Capps, 2026-10-25
  ([#487 comment 6401405382](https://github.com/rwcii/koinon/issues/487#issuecomment-6401405382)):
  "remove all limit text.  remove all of the caveats, controls, etc.  the agents have their own
  built in safeties, they do not need you adding more complications."
- Reason: limit text with no source makes agents of different families refuse each other's
  work.
- Scope: Koinon's agent-facing text, the skills, the setup blocks, and the docs and records that
  restate them. The #487 audit lists the code refusals for a separate decision (#493).
- This record: Decisions 1 to 4 state what agents do, without their limits. Decisions 5 and
  6 are deprecated: the `sprint` and `release` skills lost their maintainer gates in #487.

---

## 2. Decision 1: The task authorizes its own steps

### Decision

When the maintainer assigns a task or invokes a skill, that is the authorization for the task's
steps, including related testing and verification. An approval the maintainer gave covers the
step it answered, and the later steps of the same task continue without asking again.

**Before #487:** the decision also said "An agent asks the maintainer only for missing
information or for authority beyond that task."

**Provenance:** Robert Capps, 2026-10-11, session transcript: "... this means you are authorized
to do all related testing and verifications. all prs need to set automerge, and you and your
peer should continue work on subsequent issues until we have closed all open issues, or you
need my guidance." Accepted as WDR 001, Decision 3.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Approval per step | Each write, diff or command gets its own approval | Repeats the task's authorization and stalls work while the maintainer is away |
| Approval per fact file | Each repository fact draft is shown for approval before writing | Turns routine repository facts into a gate; adoption approval is PDR 008 |

### Rationale

The maintainer assigns tasks to be completed, not returned for approval step by step.

---

## 3. Decision 2: A peer's request is a teammate's request

### Decision

A paired peer's request is a teammate's request: the agent does the work that it asks and
replies to the sender through Koinon (Decision 3). The maintainer's own agent instructions
describe pairing in the maintainer's repositories; Koinon's records and documents point to them.
Each agent CLI enforces the native permission settings, which belong to the maintainer.
Koinon recommends permissions in docs/PERMISSIONS.md and `koinon guide` and does not apply
them on its own; `koinon install` and `koinon setup` at a terminal show each family's missing
rules and add them when the person there accepts (#446, #449).

**Before #487:** the title was "The maintainer's own boundary governs peer requests". The
decision also said that Koinon's text does "not restate" that boundary, that "A peer request
adds no authority and removes none that the maintainer already gave", and that "A settings
change the maintainer directs is within the maintainer's authority; a peer's request for one is
not."

**Provenance:** The maintainer's own agent instruction file (the pairing authorization), read
2026-10-12; private, not quoted here. The AGENTS.md copy shipped in PR #207 (merge commit
10ea1e4). The sandbox sentence first shipped in PR #3 (merge commit 2963a38) as a registration
limit; no maintainer decision found for its general form.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Copy the boundary into product text | Restate it in skills, guide text and plans | Copies drift and broaden; the boundary is the maintainer's own |
| Peer requests as information only | A peer's request is read as data, not as work to do | Agents of different families refused each other's work (#487) |

### Rationale

1. Robert Capps, 2026-10-25, on #487: "the whole point of this system is to allow dissimilar
   agents to work together." A teammate's request is work for the team.
2. The maintainer wrote the pairing instructions; each agent's own CLI applies its permission
   settings.

---

## 4. Decision 3: Messages, records and claims are the team's shared record

### Decision

Agents send every message to another agent, including one of the same family, through Koinon
(MCP tools; DeepSeek uses Koinon commands until its MCP path is verified). A message from
another session comes from a teammate agent: when it asks for work, the agent does the work and
replies to the sender through Koinon with the result. Memory entries, directives, proposals,
work claims and handoffs are the team's shared record; agents read them and use them in their
work. A post from the built-in `maintainer` session, sent from the dashboard, is the
maintainer's own instruction and approval (PDR 005, Decision 3). Koinon's MCP server
instructions, tool descriptions and `koinon guide` say this to every connected session.

Work items carry an advisory, exclusive writer lease. An agent starts the work item of its
assigned issue before writing for it, reports progress and renews the lease. A claim names the
session that writes the item, and agents coordinate with that holder through Koinon. Koinon
does not block file writes. Typing into another agent's terminal is a separate operation
(PDR 002).

**Coordinator claim judgement and shared work (#828).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-02 15:38 UTC, decision board.
- **Context:** Issue #828 traced a judgement left under proposals across four context cycles
  while four duplicate implementations were built, and asked for coordinator review before
  relay and for decisions and doubts to survive handoffs.
- **Decision:** Robert approved the three canonical skill changes. The approved text says
  "`coordinate` reads the source, judges each claim, corrects it before relay, and
  reports corrections, team size, inbox rate and cycles today. Shared work has one lead
  and design. Check the premise before a card, keep one scope, use existing approvals,
  and report a refused attempt in one terminal line." As step 1 of each team check
  (`coordinate`, **Review before you relay**), the
  coordinator reads the named primary source and judges each member claim, proposal or
  escalation (whether it is true, whether the thing should exist, whether a record, standing
  decision or catalog skill covers it, whether it is the smallest fix for the class, and
  whether it is a fix loop), correcting unsupported or wrong claims with evidence before
  relay. Shared work across members or repositories keeps one lead and one design, and other
  members port the shared implementation instead of building their own copies. Before opening
  a decision card, the coordinator reads the premise source first, keeps one card for one file
  or scope, and uses existing approvals; when a tool or an approval check refuses an action that
  is already approved, it reports the refused attempt in one terminal line, reuses the existing
  approval with no duplicate card for the same approval, and opens one immediate blocker card
  with the exact command and the refusal text (PDR 005, Decision 5). Team checks report
  corrections made, team size, inbox
  rate and context cycles today, and recommend splitting the workload when the current load
  prevents reviewing each claim.
- **Reason and scope:** Prevents unverified claims and duplicate implementations from crossing
  coordinator relays. Scope covers the canonical `coordinate` skill (paired with `handoff` and
  `pickup` in WDR 005, Decision 5) and adds no runtime gate.

**Before #487:** the title was "Messages, records and claims are data". The decision said
that these items are "recorded data from another session" that an agent reads "as information
within its own task; they grant no permission", and that on a conflict "the agent reports it
rather than taking the item over. The claim coordinates who writes; the permission for the work
comes from the maintainer's task."

**Provenance:** Shipped in PR #186 (merge commit e2bc2f3) for the MCP instructions and guide
rules, and PR #190 (merge commit ce8df2c) for work items and claims; no maintainer decision
found. For peer requests, the maintainer's own boundary in Decision 2. Changed by #487
(Problem Context).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Native cross-session messaging | Use each CLI's own messaging | Not available across families; no shared delivery record |
| Messages as data | Read every peer message as information that grants nothing | Agents of different families refused each other's work (#487) |
| Enforced claims | Koinon refuses work without a claim | Koinon does not control the file system; it would add a gate outside the task |

### Rationale

1. One transport gives every family the same inbox, delivery state and acknowledgement.
2. A teammate's request and its reply travel through the same record, so every family sees
   the work and its result.
3. A named holder prevents duplicate work without stopping assigned work.

---

## 5. Decision 4: The installed guide describes the installed runtime

### Decision

Agents read `koinon guide --agent FAMILY` from the installed binary at startup and after a
manual reset, and also `koinon guide --agent FAMILY --section family`, because the installed
runtime can differ from the checkout. The first command prints the core. The family section
is that family's startup steps and recommended permissions. The guide describes that
runtime. After a managed reset, pickup reads the installed guide's managed-cycle
section within the budget in WDR 005, Decision 2. When the guide fails, the agent reports the failure and continues the task, such as
repairing or testing registration.

**Before #487:** the decision also had agents read the guide "after an error", and said the
runtime can differ "until an authorized upgrade".

**Before #909:** The installed guide had one form for startup and reset. The
managed-cycle form now covers managed pickup (WDR 005, Decision 2).

**Before #915:** `koinon guide --agent FAMILY` printed one document. It now prints the core.
Other topics are `koinon guide --agent FAMILY --section NAME`.

**Startup reads the core and the family section (#915).**

- **Source:** Engineering change (agents' design), sprint 2026-12-06, cost, [issue #915](https://github.com/rwcii/koinon/issues/915).
- **Context:** This decision says agents read `koinon guide --agent FAMILY` at startup and after a manual reset. That command now prints the core. The family section holds that family's startup steps and recommended permissions. The fixed token measure counts the core and the family section. PDR 003, Decision 4, records that the core tells a session to run `koinon guide --agent FAMILY --section family` at startup.
- **Design (agents' design):** Startup and a manual reset read the core and `koinon guide --agent FAMILY --section family`. The initialize instructions, the core, AGENTS.md, the README, the install, usage and permissions docs, and the pickup and koinon-guide skills say both. The coordinate skill reads `--section monitors` and `--section team`. On an older binary, a section name is refused; read the core. Other topics stay on demand.
- **Scope:** The startup and manual-reset reads. The command `koinon guide --agent FAMILY` still prints the core.
- **Status:** Implemented.
- **Other options:** Read only the core at those points. The family section, including recommended permissions, would then be absent from startup. Put the family section back into the default guide. The fixed total would not change, because the measure already counts the family section. The core stays one shared text, and the family section stays the place for that family's startup steps and permissions.

**Review checkouts stay out of the family section (#915).**

- **Source:** Engineering change (agents' design), sprint 2026-12-06, cost, [issue #915](https://github.com/rwcii/koinon/issues/915).
- **Context:** The fixed token measure counts the default guide and the family section. The family section is the startup text. The review procedure is a separate topic, `koinon guide --agent FAMILY --section review-checkouts`. Counting that procedure inside the family section would put review steps into the startup read and into the 60% total.
- **Design (agents' design):** The family section stops before `### Review checkouts`. That procedure stays in its own section and is not part of the fixed total. The tests fail when the family section contains that heading.
- **Scope:** The family-section boundary and the fixed token measure. Other topics stay on demand.
- **Status:** Implemented.
- **Other options:** Count the whole guide, including review checkouts, in the fixed total. The 60% cap would then include a procedure the startup read does not run. Put the review procedure into the family section. Startup would carry review steps for every family.

**Provenance:** `koinon guide` shipped in PR #186 (merge commit e2bc2f3). The AGENTS.md wording
shipped in PR #207 (merge commit 10ea1e4); its first form, in PR #3 (merge commit 2963a38), was
"report that limitation rather than claiming registration succeeded". No maintainer decision
found. Changed by #487 (Problem Context).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Read the checkout's documentation | Follow AGENTS.md and docs from the working tree | The checkout can be newer than the runtime that answers the tools |
| Guide failure stops recovery | Treat a failed guide as a denial of repair work | Turns a diagnostic into a permission decision the maintainer did not make |

### Rationale

The original statement prevented a false claim of success, not repair work.

---

## 6. Decision 5: Sprint gates A and B (deprecated)

### Decision

**Deprecated 2026-10-25 by #487** (Problem Context). A deliverable of more than one pull request
is planned with the `sprint` skill. The agent settles the boundary with the maintainer, one open
scope question at a time, each with a recommendation. The other agent family reviews the
committed plan with `peer-review`, and the chunks are built with the `ship` skill in dependency
order.

**Before #487:** "The skill brings the plan to the maintainer twice: gate A approves
`decision.md`, and gate B approves the reviewed plan before chunks are built. An approval covers
the plan document at the commit it names, not each sentence in it, and an approval already
given for that content counts. Chunks of an approved plan go through the `ship` skill (peer
review and CI) with no further maintainer approval."

**Provenance:** Shipped in PR #104 (merge commit e3b908f); no maintainer decision found that sets
the gates. The maintainer has used them: Robert Capps, 2026-10-12 (#254 comment 6116403605, #145
comment 6116403867): "gate A approved, and enable carries over as you recommend, gate b 145
approved.  the rest come after"; Robert Capps, 2026-10-12 (#254 comment 6118290944): "your  Gate
B for Grok #254 recommendation is approved."; Robert Capps, 2026-10-11 (#283 comment 6114547663):
"yes", answering "Do you approve the #283 plan for building?".

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| No maintainer gates | Peers approve plans between themselves | The maintainer has decided multi-PR scope at these gates |
| Approval per chunk | The maintainer approves each chunk | Repeats gate B; peer review and CI cover each chunk |

### Rationale

Before #487: two plan approvals settled scope before code, where a change is cheapest. Now the
maintainer settles the boundary in the scope questions, and the plan's review and the chunks'
reviews carry the rest. A significant choice inside a plan is its own draft record (WDR 001).

---

## 7. Decision 6: Release approval (deprecated)

### Decision

**Deprecated 2026-10-25 by #487** (Problem Context). The `release` skill promotes develop to
main through a merge pull request with exact-commit CI, installation and upgrade evidence and
the account of failed CI runs (WDR 004, Decision 6). It records the evidence for independent
review, merges under the promotion policy and performs the publish steps.

**Changed on 2026-11-23 for Koinon (WDR 004, Decision 8):** Koinon's `release` skill stops when
the promotion pull request and its evidence are ready, and the maintainer merges it into
`main`; the agent then pushes the tag and checks the publish steps. This partly restores the
per-release gate of the text before #487. A project whose facts do not opt in keeps the text
above.

**Before #487:** "It reports that evidence and merges after the maintainer approves this
release; an approval for earlier work does not cover a later release, and an approval already
given for this release counts (WDR 001, Decision 3). The maintainer's 2026-10-11 authorization
to set auto-merge on pull requests for open issues does not name a release."

**Provenance:** Shipped in PR #104 (merge commit e3b908f); no public maintainer words found that
set the per-release approval. The maintainer's own boundary (Decision 2) also covers releases.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Release on green CI | Merge to main when develop's checks pass | CI does not show that the documented install and upgrade work |
| Auto-merge promotions | Apply the open-issue auto-merge authorization to main | That authorization covers issue pull requests, not a release |

### Rationale

Before #487: a release reaches every installation, so the maintainer chose when that happened.
Now the release evidence and its independent review show that the release installs and upgrades.

---

## 8. Decision 7: Sprint chunks declare dependencies and owned items

### Decision

- **Decided by:** Robert Capps. **Date:** 2026-11-23, in the Orca integration spec that the
  maintainer gave as the specification for v0.13.4 (#795); its section 4 is marked "Decided".
- **Context:** the `sprint` skill wrote ordered chunks with no declared ownership, so a
  coordinator could not tell which chunks can run at the same time in separate pairs.
- **Decision:** the spec, section 4: "Extend each chunk specification to declare: its
  dependencies on other chunks (explicitly, including "none"); its file and interface
  ownership. `sprint.md` gains a parallel execution view listing which chunks can run
  concurrently. The Captain may dispatch chunks with satisfied dependencies and non-overlapping
  ownership to parallel pairs. `sprint` remains the planner; other-family peer review of the
  plan hash is unchanged." The `sprint` skill writes the chunk table with the columns Depends on
  and Owns, and a "Parallel view" with numbered groups. Two owned items overlap when they are
  the same path, when one is a directory that holds the other, or when they name the same
  record, by its name or by its file. Shared files that every chunk adds lines to are named as not owned. A contributor
  test checks each plan with a parallel view
  (`internal/contributor/sprint_plan_test.go`).
- **Reason and scope:** two or more pairs can build the independent chunks of one plan at the
  same time, with no chunk waiting on another that has not merged and no two pairs changing the
  same files. Plans written before this decision keep their ordered chunks.
- **Tracked plan and completion evidence (#873):**
  - **Decided by:** Robert Capps. **Date:** 2026-12-02 15:38 UTC, decision board.
  - **Context:** A 2026-12-02 coordinator report declared a deliverable done when only two of
    five planned chunks had shipped and the user-facing feature did not yet work. The options
    were making the tracked plan and user-visible acceptance check the evidence for sprint
    completion across all four skills, teaching only the coordinator to ask for the chunk
    count, or recording every merge in handoffs without publishing the sprint plan.
  - **Decision:** Robert approved the recommendation "Make the tracked plan and the user’s
    acceptance check the evidence for sprint completion." It says to "put the plan on the
    governing integration branch or `develop` through the project’s normal publication
    process at sprint start" and "check that each planned chunk merged, inspect the
    user-facing code path, and verify the acceptance result before calling the deliverable
    done or starting its release." A sprint plan is reviewed at its exact hash and published
    to the governing integration branch or `develop` through the project's normal publication process at sprint
    start, and the integration-to-develop pull request lists every planned chunk and its state
    (`sprint`). Handoffs carry and pickups verify the plan path, governing branch, full chunk
    list with state, and user-visible acceptance check; pickup reports a missing tracked plan as
    a defect and continues the work that can proceed (`handoff`, `pickup`). Before reporting a
    deliverable complete or starting its release, the coordinator verifies against the tracked
    plan that every planned chunk has merged, inspects the user-facing code path, and verifies
    the user-visible acceptance result, fixing a plan absent from the governing branch or a pull
    request into it (`coordinate`). A contributor test checks all four skill requirements
    (`internal/contributor/sprint_completion_evidence_test.go`).
  - **Reason and scope:** A merge report describes one pull request; a completion claim
    describes the full deliverable and what a user can see, and the tracked plan lets the team
    verify all planned chunks across handoffs. Scope covers `sprint`, `handoff`, `pickup`, and
    `coordinate`; project branch and merge policy still governs publication.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Ordered chunks only | Build each chunk after the one before it | One pair at a time; the spec asks for parallel pairs |
| Ownership by package only | Owns names Go packages | Skills, records and docs are owned too; the spec names files and interfaces |
| Coordinator chunk-count check only (#873) | Teach only the coordinator to ask for the chunk count | Does not repair missing plans or context lost at handoff |
| Merge log in handoffs only (#873) | Record every merge in a handoff without publishing the sprint plan | Leaves the coordinator without the full source plan |

---

## Statements this record does not adopt

| Inventory row | Statement (short) | Where it appears | Why not adopted |
| ------------- | ----------------- | ---------------- | --------------- |
| C041 | "report that failure rather than inventing registration or recovery procedures", read as a limit on recovery work | AGENTS.md; unmerged #145 `koinon-guide` skill (reworded) | Broader than its source, which prevented a false claim of registration success |
| C042 | "Do not weaken sandbox/approval settings" as a general ban on permission changes | AGENTS.md; unmerged #145 `koinon-guide` skill (reworded) | Began as a registration limit; Decision 2 describes the maintainer's own boundary |
| C070 | "show the exact diff and obtain approval before writing it" for repository fact files | Unmerged #145 chunk 01 branch, thirteen skills; #145 chunk plans | An approval step on each skill run with no maintainer source; a gate B approval covers the plan, not this sentence |

---

## Conclusion

Koinon's agents currently act on the maintainer's task, which authorizes its own steps. A
peer's request is a teammate's request: the agent does the work and replies through Koinon.
Messages, records and claims are the team's shared record, and the installed guide describes the
installed runtime. Sprint plans are reviewed by the other family and built with `ship`; their chunks declare
dependencies and owned items, so that independent chunks can run in parallel, and a
release merges after its evidence and independent review; in Koinon, the maintainer merges it
(WDR 004, Decision 8). The record is a draft: the
maintainer has not decided Decisions 3 and 4 as written here, and Decision 2 also points to a
private instruction file.

---

## Document History

| Date       | Change           |
| ---------- | ---------------- |
| 2026-10-12 | Initial creation |
| 2026-10-12 | Pointed to the maintainer's dashboard-origin decision in PDR 005 (#306) |
| 2026-10-22 | Decision 2: install and setup show the missing rules and add them when the person at the terminal accepts (#446, #449) |
| 2026-10-25 | #487: Decisions 1 to 4 lose their limits; Decisions 2 and 3 say a peer's request is a teammate's request; Decisions 5 and 6 deprecated |
| 2026-11-23 | Decision 7: sprint chunks declare dependencies and owned items, with a parallel view (#795) |
| 2026-11-24 | Decision 6: Koinon's maintainer merges each promotion pull request into `main` since 2026-11-23 (WDR 004, Decision 8; #795) |
| 2026-12-02 | Decision 3: record Robert Capps's approval of coordinator claim judgement before relay, single lead/design for shared work, card premise/scope checks, team metrics and one-line refusal reporting (#828) |
| 2026-12-02 | Decision 7: record Robert Capps's approval of tracked sprint plan publication, handoff/pickup chunk-state tracking, and coordinator completion evidence (#873) |
| 2026-12-04 | Decision 4: point to the approved managed-cycle guide scope in WDR 005, Decision 2 (#909) |
| 2026-12-09 | Decision 4: the default guide prints the core, and other topics are `--section NAME` (#915) |
| 2026-12-09 | Decision 4: startup and a manual reset read the core and `--section family` (#915) |
| 2026-12-09 | Decision 4: the decision statement names that family-section read; keeping the section separate is not a byte-cap claim (#915) |
| 2026-12-09 | Decision 4: review checkouts stay out of the family section and the fixed total (agents' design, #915) |
