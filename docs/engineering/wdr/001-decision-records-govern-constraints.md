---
wdr: "001"
title: "Decision Records Govern Constraints"
status: modified
created: "2026-10-12"
updated: "2026-12-30"
authors:
  - "Robert Capps"
reviewers: []
supersedes: ""
superseded_by: ""
related: []
tags:
  - workflow
  - agentic
  - enforcement
---

# WDR 001: Decision Records Govern Constraints

**Date:** 2026-10-12
**Status:** Modified
**Authors:** Robert Capps

---

## Executive Summary

Koinon is written almost entirely by agents. Agents recorded single decisions as broad rules
in skills, sprint plans, guide text, documentation, tests and code, and later agents applied
those rules as constraints that the maintainer never set. This record adopts the ADR, PDR and
WDR record system from rwcii/engineering-standards so that every significant constraint has a
record with its source, scope, alternatives and status, and it sets how existing and new
constraints are routed into records.

A decision is stated once, in its record, as "Koinon currently does X because Y". Other text
cites the record instead of restating it as a general rule. A decision that sets how the
project works is recorded in the document that holds its rule, with the decider's
name, the date, the context and the condition for its review, and never by its verdict ID.

---

## Table of Contents

1. Problem Context
2. Decision 1: Adopt the record machinery
3. Decision 2: Significance first, then route by subject
4. Decision 3: Carriers cite records
5. Decision 4: Code-enforced blocks follow their PDR (deprecated)
6. Decision 5: A record covers the case it answered
7. Decision 6: A separate source review gate
8. Decision 7: Decisions are recorded in the document that holds the rule
9. Conclusion
10. Document History

---

## 1. Problem Context

### The Problem

The maintainer's words, 2026-10-12:

- "you and your peer need to review the audit findings and make a recommendation as to how we
  remove all of these silently intrduced constraints."
- "the issue is that you will take a decision and then extrapolate it in to a very vague
  "rule" which is then interpreted by a later agent."
- On stating engineering choices as "Koinon currently does X because Y": "yes!!! this is the
  correct framing.  do we not have decision records in place for thie project?  in line with
  rwcii/engineering-standards?"
- On the jointly reviewed method that this record states: "approved, proceed with step 1."

Two audits of the repository on 2026-10-12 found approval gates, prohibitions and code-enforced
refusals with no recorded source. Examples: a sprint non-goal "Nothing types into a
terminal" that later work read as a product ban (removed in #305), and new approval and stop
gates added to skills while they were moved into a catalog (#145, chunk 01 review). Koinon's
sprint `decision.md` files have context and decisions but no alternatives, status or
supersession, so a sprint's scope choice reads as a permanent rule and nothing marks it
replaced.

### Requirements

1. Each significant constraint has one record with its source, scope, alternatives, reason
   and status.
2. A maintainer decision is recorded with the maintainer's words and date, scoped to the case
   it answered.
3. Routine work proceeds under the existing mandate, with no record and no new approval.
4. A change of decision is visible: the old record is superseded, not silently edited.

### Scope

Covers the record system, how constraints become records, and how other text refers to them.
Does not decide any product behavior; those decisions are PDRs. Tracked in issue #306.

The first records cite rows (C001 to C086) of a constraint inventory made for #306 on
2026-10-12. Each row holds a constraint's exact text, every copy found, its source and its
actual effect. The inventory quotes private session history, so it is kept outside the
repository; each record states the provenance it relies on.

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
  restate them. The #487 audit listed the code refusals for a separate decision; #493 decided
  them (Change of 2026-10-26).
- This record: Decision 4 is deprecated. Decision 5 states the procedure without its block
  rules. Decision 3 drops the skill's question limit, as the skills did in #487.

### Change of 2026-10-26 (#493)

- Question (decision board item 493-5, 2026-10-26): keep or remove the requirement that a pull
  request to `develop` merges only when the reviewer's `peer-review` and `refusal-review` commit
  statuses pass at the exact head?
- Options: keep both statuses required, or remove them.
- Answer: Robert Capps, 2026-10-26: approved (493-5), with no note, on the card's
  recommendation: "Keep both."
  ([#493 comment 6406505885](https://github.com/rwcii/koinon/issues/493#issuecomment-6406505885)).
- Intent and scope: both statuses stay required on `develop`, beside the four CI jobs. The
  ruleset does not change. The reason for the `refusal-review` gate is its 2026-10-12
  provenance (Decision 6).
- This record: Decision 6 cites this verdict. WDR 004 (Decision 3) records it for
  `peer-review`.

---

## 2. Decision 1: Adopt the record machinery

### Decision

Koinon vendors the ADR, PDR and WDR processes, the PDR template, the directory guides and the
indexes from rwcii/engineering-standards at
425b2efc7d829c1f61c9f44df671c4525d5d9158, adapted to Koinon's review skills and commit style.
Upstream records, including its accepted baseline, are not Koinon decisions; a Koinon record
can adopt one by citing it. Each series is numbered from 001 in this repository. No setup
script or repository setting is part of this adoption. Record checks are part of the existing
`sprint`, `peer-review` and `check` skills; the source review is its own gate (Decision 6).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Sprint files only | Keep decisions in `docs/sprints/*/decision.md` | No alternatives, status or supersession; scope choices read as permanent rules |
| Rules in AGENTS.md | State constraints as instructions to agents | The failure this record addresses: ungoverned guidance that later agents extrapolate |
| Full template adoption | Import the upstream baseline records, review command and setup script | Imports decisions the maintainer has not made for Koinon and a parallel review path |

### Rationale

1. The maintainer named this standard as the expected practice.
2. Status and supersession make a change of mind visible to later agents.
3. Vendoring keeps the records in the repository that they govern, with no runtime dependency.

---

## 3. Decision 2: Significance first, then route by subject

### Decision

A record is written only for a significant choice with real alternatives. Routine fixes,
mechanics, runbooks and conventions continue under the existing mandate with no record and no
new approval. Each significant constraint is routed by its subject, not by its source:

| Kind | Route |
| ---- | ----- |
| Maintainer decision with recorded words | Record with status `accepted`, quoting the words and date, scoped to the case answered |
| Product behavior choice | PDR, `draft` until the maintainer decides |
| Architecture choice | ADR |
| Workflow choice | WDR |
| Native permission boundary (the maintainer's own agent instructions and settings) | Stated once where agents read it; not copied as a product rule |
| Technical invariant | Kept in its record with the reachable failure it prevents |
| Current implementation fact | Plain description with its version |
| Unsourced policy with no reason | Deleted |

A retrospective record of shipped behavior describes what shipped and where, and does not
claim an endorsement the maintainer did not give. A disputed or new consequential behavior
choice stays a proposal until the maintainer settles it; an established prior acceptance or
delegation counts. A quote is evidence of where a decision came from, not a permission
mechanism. A missing quote is an unresolved provenance result; it does not show that a decision was
never approved; a significant item without one becomes a record, not a silent deletion.
Quotes taken from agent memory are checked against their original source.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Record everything | One record per constraint, however small | Buries decisions in records of mechanics and adds approval steps to routine work |
| Delete everything unsourced | Remove each constraint without a quote | Removes real invariants and shipped behavior whose reason was never written down |
| Route by source | Maintainer words become WDRs, agent text becomes PDRs | A maintainer decision can be about architecture, product or workflow |

### Rationale

1. The significance test is the upstream standard's own "When NOT to write" guidance.
2. Routing by subject keeps a product behavior and its mechanism in separate records that
   cite each other.

---

## 4. Decision 3: Carriers cite records

### Decision

Sprint plans, skills, PROTOCOL.md, docs/USAGE.md, docs/INSTALL.md, `koinon guide` text and skill
sidecars cite records by type and number (PDR 001, WDR 001; the series reuse numbers) and
describe behavior as "Koinon currently does X because Y". A skill is a list of work steps:
invoking the skill or the task is the authorization for those steps. Old sprint non-goals carry
a header that marks them historical. Root AGENTS.md holds pointers to the records.

**Before #487:** the skill sentence went on "and a skill asks only for missing information or
for authority beyond that task", and AGENTS.md also held "the boundaries the maintainer stated".

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Restate in each carrier | Each document carries its own copy of the rule | Copies drift and broaden as later agents edit them |

### Rationale

1. One statement per decision; a change edits one place.
2. A citation lets a later agent read the decision's scope instead of guessing it.

---

## 5. Decision 4: Code-enforced blocks follow their PDR (deprecated)

### Decision

**Deprecated 2026-10-25 by #487** (Problem Context). A change to a refusal or restriction in
code is an ordinary code change (WDR 004). It has positive tests that the intended operation
works. Records and documents describe each refusal that the code returns as current behavior.

**Before #487:** "A refusal or restriction in code that is a disputed consequential behavior
changes only after the maintainer decides its PDR. The change has positive tests that the
intended operation works, and tests that wrong-target and data-corruption cases stay handled."
No maintainer decision set this rule.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Remove blocks with the wording | Change code in the same pass as the documents | Changes product behavior before the maintainer decides it |

### Rationale

1. A disputed consequential block is product behavior, and the maintainer decides product
   behavior. A routine fix to code-enforced behavior, such as a parser that refuses ordinary
   input, continues under the existing mandate (Decision 2).

---

## 6. Decision 5: A record covers the case it answered

### Decision

A decision changes or adds its record, and other text cites that record (Decision 3). A record
covers the case and scope that it answered. Agents judge another case on its own facts, and
record it when it is itself significant. A change of mind supersedes the record, and later
agents read its status. The source review (Decision 6) reads the actual effect of new text,
tests and code conditions.

**Before #487:** the title was "No extrapolation". The decision also said that a decision "is
not restated as a general rule elsewhere", that "a behavior block is justified by its record's
observed failure, affected scope, alternatives and reason; an incident or concern alone does
not justify a block", and that reviewers "treat an unrecorded new block as a finding"; its gate
was merge-time. The extrapolation failure is the maintainer's (Problem Context); these rules
had no maintainer source.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Keyword scan | Reject new text that contains words such as "never" or "approval" | Misses positively phrased requirements, tests and code conditions; blocks legitimate text |

### Rationale

1. Extrapolation from one decision to a vague rule is the failure the maintainer named.

---

## 7. Decision 6: A separate source review gate

### Decision

Every pull request into `develop` gets a source review beside its peer review. A different
agent family reviews the exact head for added or changed refusals, gates, caps, exclusions and
approval or stop steps, in text, tests and code conditions, and finds a source that covers each
case (Decision 5), and checks added or changed code comments against the readability rule
below (#887). It records its own verdict comment and commit status on the full hash. The
`source-review` skill describes the steps.

The required status context remains `refusal-review` under the #493 decision below.
The agents' implementation keeps the `refusal-review` comment kind for pair-quality
reports and the `refusal` preflight lens name. See `.koinon/skills/source-review.md`,
`.koinon/preflight/lenses.md` and `scripts/pair-quality.sh`.

The same review checks each decision that the change records or cites as a source. The
record has the parts of Decision 7: who decided it, by name; the date; the context, with the
question and the options that were on the table; the decision, with the decider's words quoted
when the record attributes it to them; the reason with its scope, what the decision covers and
what it does not; and the condition for its review, when one is known. A bare quote, or one
without its question or reason, is a finding, as is a decision applied beyond its stated scope.
The review checks these parts in the document that states the rule. A complete repository
decision record with those required parts is itself the verifiable source for a decision-board
approval (reviewers do not require a local card reference or verdict ID), while a bare
"approved on the decision board" or a board reference alone is not a source, because a reviewer
on another machine cannot read the board (#589, #623, #994; provenance in Decision 7 and the
#994 record below).

**Review the scope of each clause (#969), agents' design, 2026-12-30.**

- **Context:** Text in a complete decision record, or copied from it, can introduce an
  approval gate or scope change larger than the decision covers.
- **Options:** Check the quoted answer alone, or read it with the question, options,
  approved recommendation and stated scope.
- **Decision:** Source review and audit use the whole decision to check each superseding
  clause, recurring approval gate and scope expansion. Clauses labelled as agents'
  design are checked against their own source and scope.
- **Reason and scope:** A short answer such as "Approved" gets its meaning from the
  proposal. The check covers records and downstream copies and distinguishes the
  approved decision from a separately sourced implementation design.
- **Status:** Implemented in the source-review and source-audit skills (#969).

**Check requirements against standing rules and live tool contracts (#969), agents' design,
2026-12-30.**

- **Context:** A positive requirement in a skill or repository fact can conflict with root
  instructions or require behavior the current tool cannot provide.
- **Options:** Check only the requirement's own source, or also compare it with the
  repository's standing rules and the tool's live contract.
- **Decision:** Source review and audit compare those requirements with the standing
  repository rules and the live tool contracts. A contradiction is a finding, subject
  to the recorded exception below for standing rules.
- **Reason and scope:** Check positive requirements as well as prohibitions. The check
  covers skills, repository facts and related instructions, including tool requirements
  such as the handoff paths accepted by `context_cycle_orient`.

**Honor requirements covered by specific decisions (#969).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-30.
- **Context:** The standing-rule check could flag attribution under WDR 003, Decision 3,
  in a repository that opted in. The proposal was to flag every apparent conflict or
  recognize requirements explicitly covered by a more specific decision.
- **Decision:** “Approved” the fix round that includes the scoped exception. A requirement
  covered by a more specific recorded decision does not violate the general standing rule
  within the scope of that decision.
- **Reason and scope:** A general contradiction check would otherwise flag requirements
  already covered by a more specific recorded decision, such as attribution in a repository
  that opted in. The exception applies to standing-rule checks in source review and audit.

**Before #994:** Decision 6 ended with: "The review checks these parts in the document that
states the rule. A board reference alone is not a source, because a reviewer on another machine
cannot read the board (#589, #623; provenance in Decision 7)." Both the explicit statement that
a complete repository decision record is itself the verifiable source and the clause that a
bare "approved on the decision board" mention is not a source are new in #994.

**Provenance:** Robert Capps, 2026-10-12, approving Gate B for #140: "make sure you and your
peer didn't slip more refusal language in these two projects. if you have spare time, build a
gate for identifying this same refusal language in future PRs to run alongside our code
review, security review, and standards review gates." Intent: an audit of the #140 and #217
plans had to find unsourced refusals after they were written; the gate finds them in each
pull request. This replaces Decision 1's earlier "not a separate review command" for this
check.

**Provenance (decision context):** Robert Capps, 2026-10-14, in the stratovera.io repository.

- What happened: an agent recorded "don't log the privacy setting, leave it off" as a bare quote,
  then read it as a ban on all consent logging and rejected a plugin for it. The maintainer had
  answered a question about one plugin's log, which stored very little and capped its entries.
- Raised by the maintainer, not in answer to a question: "this is the problem with you storing
  limited snippets and no context for capturing decisions", then "go ahead and fix the other
  records too - this will require some modifications to the prompt used for doing refusal
  reviews", and "refusal checks can be completed by any agent, not just codex".
- Question then asked: where to change the refusal-review skill, given that the stratovera.io
  copy is byte-for-byte from Koinon. Options: change Koinon first, then copy it (recommended:
  every project using Koinon gets the rule); or change the stratovera.io copy only for now, so
  the copies drift. Answer: "Koinon first, then copy (Recommended)".
- Reason: the maintainer's first message above. Scope: how the refusal review checks recorded
  maintainer decisions, for any agent family that runs it.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Records lens inside peer review | Keep the check as one item of the general review | The #140 and #217 plans passed peer review with unsourced refusals |
| Keyword scan in CI | Fail a build on words such as "never" or "only" | Decision 5: misses positively phrased limits and code, and blocks legitimate text |

### Rationale

1. A separate verdict makes the check visible on every head, as the maintainer asked.

**Provenance (2026-10-26, #493):** the maintainer kept the required `refusal-review` status on
the decision board (493-5, [#493 comment 6406505885](https://github.com/rwcii/koinon/issues/493#issuecomment-6406505885); Problem Context).

**Provenance (code comments and source-review rename, #887):**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-02.
- **Context:** Code comments in the repository had grown into inline documentation,
  decision explanations and issue citations (~13,090 Go comment lines). The question was what
  code comments should remain and how review gates should enforce the rule. The options were:
  (1) combine code-comment review into the existing refusal review gate (`source-review`) and
  audit (`source-audit`) as one lens alongside a scoped `comment-audit` skill, (2) add a
  separate second review lens for code comments, or (3) leave code comments ungated.
  The full category table and actions were specified in
  [issue #887](https://github.com/rwcii/koinon/issues/887).
- **Decision:** Robert Capps stated the rule: “Overall, code comments should be limited items
  needed for human readability of code only, not inline documentation of the code, how it
  works, or decisions.” In session on 2026-12-02 he approved the full issue #887 scope: “your
  scope is approved.”
- **Reason and scope:** Reason: keep code comments limited to what a human needs to read the
  code instead of accumulating inline documentation, decision explanations, or unapproved
  excuses, while keeping one combined review lens instead of adding a second gate. Scope (as
  specified in the approved [issue #887](https://github.com/rwcii/koinon/issues/887) table):
  keep only short readability comments and a one-line Go doc comment on an exported name saying
  what it is (machine directives are out of scope); move non-obvious decisions into their
  owning ADR, PDR or WDR with the `record` skill and leave no pointer comment; delete
  `Excuse/Refusal` comments (which let a hacky implementation stand or direct future work
  without the maintainer's consent or knowledge) and file one issue per root cause; rename
  `refusal-review` to `source-review` and `refusal-audit` to `source-audit`, and add
  `comment-audit` for scoped comment audits.

**Gate crossed:** merge-time. The `develop` ruleset requires the `refusal-review` status.

---

## 8. Decision 7: Decisions are recorded in the document that holds the rule

### Decision

A decision that sets how the project works, from the decision board or given directly, is
recorded in the repository that it decides for, in the pull request that does the work, in
the ADR, PDR, WDR or sprint document that holds the rule. The work itself records a one-time
approval, such as approval to merge one head. Koinon writes no record file, and a repository
keeps no separate log of verdicts. The record is succinct and free of spelling and typing
errors, and has these parts:

- **Decided by:** the name of the person who made the decision, not a role such as
  "maintainer" or "owner".
- **Date:** the date of the decision.
- **Context:** the question that the decision answered and the options that were on the table.
- **Decision:** what was chosen, with the decider's words quoted when the record attributes it
  to them, spelling-corrected with their meaning kept.
- **Reason and scope:** why, and what the decision covers and does not cover.
- **Review when:** a known condition that calls for a review of the decision. A record with no
  known condition leaves this part out.

A declined decision goes into the record's Alternatives Considered. The repository record
holds a board decision itself and is its source. A commit, a pull request or a document cites
that record, and cites neither the card reference nor the verdict ID as the source, because both
exist only in one machine's store (#723). Recorded text is public, so agents write every card as public text.
A decision from another repository is recorded in a checkout of the repository that it names
(`author_repository`), with no new approval. A verdict read (`decision_get`, `decision_pending`, the verdict message) gives the verdict,
the card text, and this record form, plus the PDR 005 Decision 3 revision rule that an
approved verdict applies only to the card revision the maintainer approved and editing card
text or commands creates a new revision that requires its own verdict (#994); the installed
guide gives this form and that revision rule, and the ship skill gives this record form. `koinon decision export --as FAMILY:ID PATH` writes every item, live and
deep-archived, as JSON lines to a new private file outside a Git work tree, so a person or CI
can read a copy of the board without the daemon. The ship skill no longer declares the
`Decision record` fact: a `.koinon/skills/ship.md` that holds it stays valid, and Koinon
ignores its value.

**Complete repository records as source and card-revision verdict rule (#994 — agents' design).**

- **Before #994:** The verdict read instruction (`decision_get`, `decision_pending`, verdict
  messages) and `koinon guide` gave the record form without restating the PDR 005 Decision 3
  card-revision verdict rule.

- **Source:** Engineering change (agents' design), [issue #994](https://github.com/rwcii/koinon/issues/994) (2026-12-10), derived from Decision 7 (#723) and PDR 005 Decision 3; no new maintainer decision.
- **Context:** Following Decision 7's rule not to cite local card references or verdict IDs caused source-verification review lenses to reject board-approved repository records as unverifiable, and editing card text during a fix round did not remind agents at verdict-read time that a changed revision requires a new verdict.
- **Design (agents' design):** Clarified Decision 6 and `skill.source-review` that a complete repository decision record containing Decision 7's required parts is itself the verifiable source (reviewers do not require a local card reference or verdict ID, while bare "approved on the decision board" mentions remain findings), and restated PDR 005 Decision 3's card-revision verdict rule ("an approved verdict applies to the card's current revision"; "A changed card revision requires its own verdict") in the verdict record instruction and `koinon guide` (decisions section) using the agents' wording that an approved verdict applies only to the card revision the maintainer approved and editing card text or commands creates a new revision that requires its own verdict.
- **Scope:** `agents/skills/source-review/SKILL.md`, `internal/core/decision_record.go`, `internal/core/decision_record_test.go`, `internal/setup/guide.go`, `internal/setup/guide_citation_test.go`, `PROTOCOL.md`, `docs/USAGE.md`, `CHANGELOG.md`, and WDR 001 Decisions 6 and 7. Does not change Koinon's `ship` skill or impose Koinon's branch-protection policy on adopting projects.
- **Status:** In force.
- **Other options:** (1) Require exporting or committing local board cards as public artifacts (rejected by Decision 7 #723 because cards exist only in one machine's store). (2) Put Koinon's full `develop`/`main` item-card policy into the shipped verdict instruction and guide (rejected because adopting projects govern their own branch policies).

Koinon's own repository moved the entries of its former `DECISIONS.md` into the records that
hold each rule and removed the file (#623); a citation names the record and the card reference,
for example "READY-TIMEOUT-ENABLE-487 in PDR 006, Decision 2". A contributor test checks that
the file is gone, that no other tracked file names it except CHANGELOG.md, this record and the
tests that refuse the name, and that each of its 25 card references is in an ADR, PDR or WDR.
The `decision-citations` check refuses verdict IDs in pull request text in CI, and the
`commit-msg` hook refuses them in commit messages.

**Provenance (2026-11-27, #828):**

- **Decided by:** Robert Capps.
- **Date:** 2026-11-27 20:47 UTC, decision board.
- **Context:** The installed guide told agents to record every decision except an fyi
  acknowledgement. The verdict instruction limited records to decisions that set how the
  project works. Agents reading the two texts reached different conclusions about a one-time
  approval. The alternatives were to record each approval or align the guide with the verdict
  instruction.
- **Decision:** Robert approved the recommendation "Record a verdict in an ADR, PDR, WDR
  or sprint document only when it sets how the project works." The approved text says
  "a one-time approval, such as a merge of one head, is recorded by the work that it
  approves, and needs no record section." For a head-bound merge, the status on the head
  and the merged pull request provide that evidence (WDR 004, Decision 8).
- **Reason and scope:** Recording every one-time approval would make the project rules harder
  to find. The installed guide takes the existing verdict instruction's condition.

**Provenance (2026-11-16, #723):**

- **Decided by:** Robert Capps, on the decision board (approved).
- **Date:** 2026-11-16.
- **Context:** this decision said that a commit, a pull request or a document names a board
  decision by its card reference. A card, like a verdict ID, exists only in one machine's
  store, so a reviewer of the repository cannot read it, and a record that points to a card
  holds no source. Pull requests of another project failed review on 2026-11-16 because they
  cited a card as a source. claude-dev-7f@nebula relayed his words on 2026-11-16: "a board card
  is never a source. a board card MUST be memorialized in an in repo/tracked artifact that
  governs the repo (sprint plan, decision record, etc.)" The question: keep naming a board
  decision by its card reference, or make the repository record its source.
- **Decision:** the repository record holds the decision itself and is its source; no text
  cites the card reference or the verdict ID as the source. A label in a record, such as
  "READY-TIMEOUT-ENABLE-487 in PDR 006, Decision 2", stays: its citation names the record.
- **Reason and scope:** a card cannot be read from the repository. Scope: Koinon's verdict
  instruction, guide, PROTOCOL.md, USAGE.md, AGENTS.md and the Koinon records that named a card
  as a source. Other repositories change their own records. The `decision-citations` check
  keeps refusing verdict IDs and does not refuse card references.

**Provenance (2026-11-05, #623):**

- **Decided by:** Robert Capps.
- **Date:** 2026-11-05.
- **Context:** Robert Capps asked why the decision record module still instructed agents to
  write to `DECISIONS.md`. Every verdict read gave `record.path: "DECISIONS.md"` and an entry in
  the file's format in each record mode, also in `none` (#623). Robert Capps then gave the rule,
  and was asked to approve a two-PR plan: remove the record modes, the `Decision record` fact,
  `decision_record` and `koinon decision record`, and give one record form in the verdict reads
  (PR 1); move the existing entries into their records and remove the file (PR 2).
- **Decision:** "nothing should be written to decisions.md. this has been superseded. all
  decisions should be written to a durable portion of the repo's own files, such as decision
  records such as ADR, etc, or sprint docs. decisions should be succinct and should be free of
  typographic errors, and should clearly indicate who made the decision (name of the author, not
  'maintainer' or 'owner'), the date of the decision, and the context in which the decision is
  made. If there are circumstances that would warrant a review of the decision, it should also
  be recorded." Then: "let's clean this up, once and for all. deprecate decisions.md
  completely." The plan: "yes".
- **Reason and scope:** a record file beside the decision records kept telling agents to write
  there. The decision covers where and in what form every decision is recorded, and what the
  refusal review checks (Decision 6). It replaces the record modes below.

**Provenance (record modes, 2026-11-03; replaced on 2026-11-05):** Requested in #589 (issue body: a short entry form,
and a refusal review that accepts a short entry). An adopting project's coordinator reported on
2026-11-03 that one shared `DECISIONS.md` made parallel branches conflict at each merge, put
peer agents' words into commits, and restarted reviews; it reported that the maintainer had told
it to stop tracking decisions in the repository file. The question to the maintainer, in a
Claude Code terminal session on 2026-11-03: how does `decision_record` record a verdict? The
options: one mode for all repositories, as before (full entries); a mode for each repository
(full, short or none) with full as the default; a records branch or repository that the daemon
writes to. The maintainer's answer: "agreed 1 - default none, show me item 2." Then, on the
refusal-review check: "agreed 2, put it on the board." The maintainer approved it on the
decision board on 2026-11-03 at 06:59 UTC (RECORD-MODE-589), which also set the default `none` for Koinon's own
repository. Reason and scope: the decision goes into the repository in the document that it
changes, with the maintainer's words, and not into one shared file; it covers how a verdict is
recorded and what the refusal review checks (WDR 001, Decision 6), not how a project cites its
decisions (#580). It changes the earlier direction below: the decision is still tracked in the
repository, in the document that it changes.

**Provenance (2026-10-27):** DECISION-RECORDS-536
records the design that the maintainer approved on 2026-10-27 (revision 2). Context: "IF these
kind of references will be added, they MUST be tracked in repo." Then, on a first proposal, an
export command into `.koinon/decisions/`: "can this be part of the MCP, where the act of reading
the card prompts the agent to record it or update the decision record? can we also standardize
where the decisions live. I'm thinking it should probably be somewhere visible in the repo. not
.koinon like I first believed. this should be a changelog like append file." A verdict ID lives
only in one machine's store (ADR 001, Decision 2), so it did not resolve for another contributor,
a clone or CI. The approved design: one append-only `DECISIONS.md` at the repository root, a
`decision_record` tool, citations by card reference, and every card written as public text.
This decision (2026-11-05, above) replaces the file. The
maintainer then set these requirements while the change was built (#536; the times are UTC):

- Robert Capps, 2026-10-27 23:39, on a card of another project that the backfill was about to record here:
  "why would you write a [another project] card to koinon?" Intent: an item is recorded only in the
  repository that it decides for.
- Robert Capps, 2026-10-28 00:02, on verdict IDs in pushed commit messages and pull request
  bodies: "yeah, that's what pointed me at the issue." Intent: the rule covers commit and pull
  request text.
- Robert Capps, 2026-10-28 00:03: "old cards need to be rewritten for public consumption, PRIOR
  to moving them to the decisions record." Asked at 00:04 whether each rewrite should come back
  for a new verdict: "they need to be rewritten in the record once and then we move on."
  Intent: one public rewrite of each old card, with no new verdict.
- Robert Capps, 2026-10-28 00:04, on the proposed protection for another project's
  `DECISIONS.md` in a different format: "in such a case, the agent should bring this to the
  attention of the maintainer." Intent: the tool leaves that file unchanged, and the maintainer
  decides. This answer covers the foreign file only; an item from another repository is
  recorded where its repository names, with no new approval. The maintainer then decided on
  2026-11-03 (record modes, above, from #589): the tool appends after the text of that file.
- Robert Capps, 2026-10-28 00:08: "make sure that text entered by the human is spell and typo
  checked. we don't need to memorialize a typo forever more in the repo", then "this should be
  part of the agent instructions". Intent: the maintainer's words are spelling-corrected
  wherever an agent puts them into the repository; the installed guide says so.
- Robert Capps, 2026-10-28 00:09, asked whether a CI check and a commit-message hook should
  refuse verdict IDs in pull request and commit text: "approved as recommended. continue".

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| An export command into `.koinon/decisions/` | One file per item, written on request | The maintainer asked for MCP and one visible append file |
| Full entries in every repository (until 2026-11-03) | One `DECISIONS.md` with the card text, committed with each change | Parallel branches conflict at each merge, a record commit restarts a review, and peer agents' words go into commits (#589) |
| Koinon keeps `full` while other repositories use `none` | Koinon's citations stay `DECISIONS.md#REFERENCE` | The maintainer approved `none` for Koinon too (RECORD-MODE-589) |
| Record modes none, short and full (2026-11-03 to 2026-11-05) | Each repository chooses whether `decision_record` appends to `DECISIONS.md` | Every verdict read still named the file in each mode (#623); Robert Capps, 2026-11-05: "deprecate decisions.md completely." |
| A records branch or repository that the daemon writes to | No commit in the work branch | The daemon would run Git writes and pushes, and parallel writers can still conflict |
| The daemon writes the file at the verdict | No agent step | An item names no repository, and the write would land outside any branch and review |
| A comment on the GitHub issue per verdict | As for #493 | Not in the repository |
| A new verdict on each rewritten old card | Every entry is text the maintainer saw | The maintainer: "they need to be rewritten in the record once and then we move on." |

### Rationale

1. The rule and the maintainer's words are in the document that holds the rule, so they resolve
   for every contributor, clone and CI run, and change with the work in the same review.
2. No shared file conflicts between parallel branches, and no agent is told to write to one.
3. The export gives a copy of the board that does not depend on one machine.

---

## Conclusion

Every significant constraint lives in one record with its source, scope and status. Routine
work needs no record. Other text cites records. A record covers the case it answered, and a
source review checks the source of each new constraint. Each decision is recorded in the
document that holds its rule, with the decider's name, the date, the context and the condition
for its review.

---

## Document History

| Date       | Change           |
| ---------- | ---------------- |
| 2026-10-12 | Initial creation |
| 2026-10-12 | Decision 6: separate refusal review gate |
| 2026-10-14 | Decision 6: the refusal review also checks that each recorded maintainer decision states its question, options, quoted answer and reason with scope |
| 2026-10-25 | #487: Decision 4 deprecated; Decision 5 states the procedure without its block rules; Decision 3 drops the skill's question limit and the AGENTS.md boundaries |
| 2026-10-26 | #493: Decision 6 cites the maintainer's verdict that keeps the required `refusal-review` and `peer-review` statuses (493-5) |
| 2026-10-28 | Decision 7: board verdicts are recorded in `DECISIONS.md` and cited there (#536); Decision 6's quotes are spelling-corrected |
| 2026-11-03 | Decision 7: record modes none (the default), short and full; an export of the board; Koinon uses none (#589, RECORD-MODE-589). Decision 6: the four parts are checked in the governing document |
| 2026-11-05 | Decision 7: decisions are recorded only in the document that holds the rule, in one form with the decider's name; the record modes, `decision_record` and new `DECISIONS.md` entries end (#623); Decision 6 checks the same parts |
| 2026-11-05 | Decision 7: the entries of `DECISIONS.md` are in their records and the file is removed; the records name Robert Capps as the decider (#623) |
| 2026-11-16 | Decision 7: Robert Capps decided that the repository record is a board decision's source; no text cites a card reference or a verdict ID as the source (#723) |
| 2026-12-02 | Decision 7: distinguish project rules recorded in the governing document from one-time approvals evidenced by the approved work (#828) |
| 2026-12-02 | Decision 6: Robert Capps limited code comments to human readability and approved the #887 scope (`comment-audit`, `source-review` and `source-audit` replacing `refusal-review` and `refusal-audit`) (#887) |
| 2026-12-03 | Decision 6: distinguish the source review name from the status context, comment kind and lens name (#887) |
| 2026-12-04 | Rename remaining "refusal review" references in Decisions 1 and 5 and the conclusion to "source review" (#887) |
| 2026-12-10 | Decisions 6 and 7: state explicitly that a complete repository decision record is itself the verifiable source for a board approval (not a bare board mention), and restate the PDR 005 Decision 3 card-revision verdict rule in the verdict record instruction and guide (#994) |
| 2026-12-30 | Decision 6: read the whole decision and check requirements against standing rules and live tool contracts. Robert Capps approved the exception for requirements covered by a more specific recorded decision (#969). |
