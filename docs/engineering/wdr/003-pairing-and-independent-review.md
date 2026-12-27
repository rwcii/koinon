---
wdr: "003"
title: "Pairing and Independent Review"
status: draft
created: "2026-10-12"
updated: "2026-12-21"
authors:
  - "Robert Capps"
reviewers: []
supersedes: ""
superseded_by: ""
related:
  - "001"
  - "002"
  - "004"
tags:
  - workflow
  - agentic
---

# WDR 003: Pairing and Independent Review

**Date:** 2026-10-12
**Status:** Draft
**Authors:** Robert Capps

---

## Executive Summary

Koinon is built by agent sessions that pair in one checkout and review each other's commits.
This record describes how that currently works: one driver changes the shared checkout while
the observer reads committed checkpoints, the pair trades roles at a committed increment, the
other agent family reviews a frozen commit and records the verdict, and each change is built in
its own worktree.

The maintainer approved the driver and observer split, the detached scratch copy for
observers (#795), the 2026-11-01 steps against swapping roles with an accepted blocker
or an unfinished fix or check, the built artifact checks and checkpoint evidence (#855), the pair quality report
at sprint closeout (#858), and programmatic daemon fix-loop detection with a round-3 stop (#1043; PR 1 ships tracking, API, CLI, and MCP; PR 2 ships the round-3 stop hook, alerts, and dashboard badges).
The other practices shipped in the shared skills without a recorded maintainer decision.
This record remains a draft.

---

## Table of Contents

1. Problem Context
2. Decision 1: One driver, one observer
3. Decision 2: Trade roles at a committed increment
4. Decision 3: The other family reviews and records the verdict
5. Decision 4: Findings carry evidence and a triage
6. Decision 5: Each change has its own worktree
7. Decision 6: Programmatic fix-loop detection, escalation, and round-3 stop (#1043)
8. Conclusion
9. Document History

---

## 1. Problem Context

### The Problem

Two agent sessions working in one directory can overwrite each other's changes, and a reviewer
that reads a working tree while it changes reviews something that never gets committed. An
author that reports on its own work gives no independent check. Before PR #262, #255 and #260
merged before their peer review finished, because nothing on GitHub showed that the sign-off
was missing.

### Requirements

1. One session at a time changes the shared checkout.
2. A review covers a fixed commit, and its verdict names that commit.
3. The review is done by a session other than the author.
4. Review findings are bounded by evidence, so a review ends.

### Scope

Covers the pair roles, the review of a frozen commit, built artifact check evidence at a pair
checkpoint and where change work happens. Branch policy, other required checks and merge
order are in WDR 004. What a peer request can authorize is in
WDR 002. Inventory rows: C030, C031, C032, C033, C034.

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
- This record: Decisions 3, 4 and 5 state the review and worktree steps without their limits.
  Decisions 1 and 2 are unchanged.

---

## 2. Decision 1: One driver, one observer

### Decision

Koinon currently pairs in one shared checkout with one driver and one observer. Only the driver
edits, stages, commits or runs commands that change the checkout. The observer reads committed
checkpoints with `git show` or `git diff`, and reproduces findings in a separate scratch
worktree or temporary location. The observer sends findings together at the committed
checkpoint, and interrupts earlier only to stop an imminent destructive or security mistake.
This governs writes to the shared checkout; it does not stop the observer from running tests
in its own scratch location. The `pair` skill describes the steps.

**The observer's scratch copy (#795):**

- **Decided by:** Robert Capps. **Date:** 2026-11-23, terminal.
- **Context:** the Orca integration spec, section 6, gives one Orca worktree to each pair,
  owned by the driver, and the observer a scratch location outside that worktree. The options
  were a change to Orca or the Koinon launcher, or a copy that the observer makes.
- **Decision (before #836):** "yes" to the recommendation: the observer makes its own detached
  `git worktree add` of the frozen checkpoint, outside the pair's worktree, for example under
  its own `$TMPDIR`, and removes it after the review. Orca and the Koinon launcher need no
  change.
- **Agents' implementation design for #836:** The observer makes the checkout with
  `koinon review-worktree add` at the full hash under `~/.cache/koinon/review-worktrees`.
  When the observer sends the findings, it removes the checkout with
  `koinon review-worktree remove` (PDR 003, Decision 4).
- **Reason and scope:** the observer reproduces findings at the exact checkpoint without
  writing to the driver's worktree. It applies to each pair, with or without Orca.

**Provenance:** Robert Capps, 2026-10-06, session transcript: "work in a pair programming
framework. share the checkout, with one driving, and one observing.  trade off from time to
time." Shipped in PR #177 (merge commit 0d0caed). An earlier statement, 2026-09-18: "you are
both active in the same directory, so you need to negotiate who has write access. i would
suggest delegating a driver and an observer role." (memory copy only; original not located).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Both sessions write | Each session edits the checkout when it needs to | Concurrent edits overwrite each other and leave no known state to review |
| Separate checkouts per session | Each session builds in its own worktree and they merge | Not what the maintainer asked for; the pair stops sharing one increment |
| Observer reads the live tree | Observer watches uncommitted changes | Reviews text that may never be committed; findings cannot name a hash |

### Rationale

1. The maintainer asked for a shared checkout with one session driving and one observing.
2. Committed checkpoints give both sessions the same fixed state to discuss.

---

## 3. Decision 2: Trade roles at a committed increment

### Decision

The pair currently trades the driver role at a committed increment whose checks pass and that
has no accepted blocker, not by elapsed time, and does not swap during an unfinished fix or
check. The driver commits, sends `wheel to you at <hash>` with the check results, and
the new driver verifies the hash and a clean checkout before it edits. The pair agrees the
first driver and the next increment before the first edit. When a checkpoint builds an
artifact named in the check facts, the driver carries its check evidence and the observer
verifies it at the checkpoint hash (#855).

**Provenance:** Shipped in PR #177 (merge commit 0d0caed); no maintainer decision found for the
hand-off point. The maintainer's 2026-10-06 words above ask the pair to "trade off from time to
time"; no source was found for the `pair` skill's sentence "Do not swap while fixes or checks
are unfinished" as a ban on an earlier, agreed swap. #487 removed the no-blocker condition and
that sentence from the skill; both are back, approved on the decision board, Robert Capps,
2026-11-01 (RESTORE-STEPS-487 in PDR 006, Decision 3). Intent:
each is a step of the procedure, so that drivers do not swap in the middle of a fix.

**Built artifact checks and checkpoint evidence (#855):**

- **Decided by:** Robert Capps. **Date:** 2026-12-01, board approval at 04:45 UTC.
- **Context:** In a container deployment, source checks and reviews passed. The built program
  had mode 0700, so the runtime user could not start it. Robert said, “This should probably be
  added to the koinon-pair skill,” as relayed by another project's coordinator on 2026-12-01
  at about 04:40 UTC. The board asked whether to “Add a ‘Built artifact checks’ fact to the
  check skill, and let pair require its evidence at a checkpoint.” The options were a shared
  check fact, a pair instruction alone or deferral until after the release.
- **Decision:** Robert's verdict was “Approved” for “Put the artifact command in the check facts,
  and have pair require its evidence.” The approved card states:

  > 1. The check skill gets a new optional fact heading, "Built artifact checks". Each entry
  >    names the artifact (an image, a binary, an install script or a unit), what makes it
  >    (a path glob or a build target), and one command. That command runs the built thing
  >    in its target form: the target user, the target entry point, and a health or version
  >    call. The default is none.
  > 2. Check skill text: when the change builds an artifact that the facts name, run its
  >    artifact check once on the built output, not on the source. Give the command, the
  >    exit code and the first lines of the output as evidence.
  > 3. Pair skill text, one sentence: a checkpoint that builds a named artifact carries
  >    its artifact check evidence. The observer checks that evidence at the checkpoint
  >    hash, and runs the check again when it can.

- **Reason and scope:** The check can expose file mode, runtime user and entry-point defects
  that source review missed. The check step applies whenever a change builds an artifact
  named by the project's facts. Pair carries that evidence at the checkpoint.
  The evidence covers startup in the target form and leaves production deployment checks to
  the project's release procedure.

The `check` skill's general report already names the exact tested commit. It includes the
built artifact results with its other results. WDR 004, Decision 3 governs the underlying
local checks.

**Koinon's host-native artifact check and output redaction (#864).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-02 15:37 UTC, decision board.
- **Context:** After #855 added the optional `Built artifact checks` fact, Koinon's own
  `.koinon/skills/check.md` had no named host artifact example, and #864 noted that a startup
  command can print private configuration. The options were naming the host-native CLI binary
  with a redaction rule, leaving artifact checks optional with no Koinon entry, or adding a
  deployment-style native check.
- **Decision:** Robert approved "Name the native Koinon CLI as a built artifact and check its
  version before sharing redacted evidence." The approved text says to "Record the exit and
  version output tied to the tested commit" and "remove private paths, credentials and private
  identifiers from artifact output before sharing it in review text."
  `.koinon/skills/check.md` names the host-native `./cmd/koinon` binary under
  `Built artifact checks`: when a change's checks build it, build it to a private temporary
  path, set `KOINON_BUILT_BINARY` to that exact path, run `"$KOINON_BUILT_BINARY" version` as
  the check user, and record the exit code and version output with the tested commit. Before
  sharing artifact output in review text, `agents/skills/check/SKILL.md` requires removing
  private paths, credentials and private identifiers while keeping the local exit status and
  safe output.
- **Reason and scope:** Running the built CLI exercises the produced executable in the target
  form this project can verify locally, and redacting the brief review excerpt prevents a
  startup diagnostic from exposing private configuration. Scope covers Koinon's own check
  facts and the `check` skill's shared output rule; native service-manager checks remain on
  disposable CI runners under WDR 006.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Swap on a timer | Trade roles after a fixed time | The new driver can start from a broken, uncommitted state |
| Never swap | One session drives the whole task | The maintainer asked the pair to trade off |
| No Koinon entry (#864) | Keep artifact checks optional with no entry in `.koinon/skills/check.md` | Leaves Koinon's own application of the procedure implicit with no local example |
| Deployment-style native check (#864) | Exercise service startup as the artifact check | Requires a disposable runner with a service manager; already covered by WDR 006 |

### Rationale

1. A committed, tested hash is a known state that the new driver can verify.
2. The check results travel with the hand-off, so the new driver does not repeat them.

---

## 4. Decision 3: The other family reviews and records the verdict

### Decision

Koinon's pairs are of different agent families, and the partner family's session reviews the
change. The reviewer reads one frozen commit in a checkout of its own and sends its findings to
the author. It posts its verdict as a pull request comment that names the commit, and records
the `peer-review` commit status on that full hash, linked to the comment. A commit status
belongs to one commit, so each new head gets its own review; a follow-up review covers the
accepted fixes and the behavior they affect, and carries forward unchanged content.

Every agent acts under one GitHub account. GitHub does not let a pull request's author approve
it, so a formal approving review is not available; the comment is the durable verdict and the
commit status is what the `develop` ruleset checks (WDR 004). The status identifies the GitHub
user, not the agent family; the reviewer records it as part of the review.

**Before #487:** the sign-off was posted "When none is open", "The author does not set
`peer-review` on its own pull request", and "A new commit has no status until its own review".
The status "holds the merge until the review when every agent follows this practice; it does
not authenticate the reviewer."

**Provenance:** Shipped in PR #104 (merge commit e3b908f) for the other-family review and the
commit-bound sign-off comment, and in PR #262 (merge commit ce75054) for the `peer-review`
commit status; no maintainer decision found. Changed by #487 (Problem Context).

**Reviewer sets `peer-review` and `refusal-review` statuses (#823).**

- **Decided by:** Robert Capps.
- **Date:** 2026-11-25, 21:24:07 UTC, decision board.
- **Context:** The `develop` ruleset requires the `peer-review` and `refusal-review` commit
  statuses on the pull request head (`scripts/setup-repo.sh`; WDR 004, Decision 3), and
  WDR 003 and `CONTRIBUTING.md` state that the reviewer records these statuses with each
  sign-off while the pull request author does not set review statuses on its own pull request.
  `codex-koinon` approved PR #822 at `47dc9bf` in a comment but did not set the statuses,
  because the pairing authorization named only "post the review verdict as a pull request
  comment" and did not name commit statuses.
  The question was whether to keep the comment-only authorization or let
  `codex-koinon` also set both required statuses on each exact head it reviews in
  `rwcii/koinon`. With the comment-only authorization, Codex left the statuses unset.
- **Decision:** Approved the recommendation: "Let codex-koinon set both review statuses on
  each head that it reviews and signs off." `codex-koinon` sets `peer-review` and
  `refusal-review` to `success` on the exact head of each pull request that it approves in
  `rwcii/koinon`, starting with PR #822 at `47dc9bf`.
- **Reason and scope:** The `develop` ruleset requires both statuses and the records assign
  them to the reviewer rather than the pull request author; without them, no pull request into
  `develop` can merge. Scope covers `codex-koinon` setting `peer-review` and `refusal-review`
  on exact heads it reviews and signs off in `rwcii/koinon` only; it grants no merge, push or
  release right, and does not expand the approval beyond `codex-koinon` in `rwcii/koinon`.

**Pair quality at sprint closeout (#858).**

- **Decided by** Robert Capps.
- **Date** 2026-12-01, 04:50 UTC, decision board.
- **Context** An earlier count across 56 PRs often lacked the observer, the order of the
  approvals and findings, or the model. The alternatives were to add fixed evidence to PRs
  and review comments or use only the optional provenance notes. The maintainer approved
  the change at 04:50 UTC on 2026-12-01; the server coordinator relayed the instruction at
  about 05:00 UTC ([public #858 comment](https://github.com/rwcii/koinon/issues/858#issuecomment-7301161962)).
  Separately from when approval happened, the work was scheduled to be built after #855 and
  after the next release.
- **Decision** Robert said, “let's make sure we capture these metrics at the end of each sprint,
  so we can validate models and families.” He approved “Record writer and observer family
  and model on each PR, and count pair quality per sprint at closeout.”
  His instruction, as relayed by the server coordinator in the [public #858 comment](https://github.com/rwcii/koinon/issues/858#issuecomment-7301161962),
  was “let's send this to claude-koinon to add the sprint closeout skill, to capture this data
  when agent pairs are in use.” The relayed condition was “the closeout step runs when the
  sprint used agent pairs, and gives one skip line when it did not.” The scheduled build
  order was after #855 and after the next release.
- **Agents’ recommendation, approved by Robert Capps** “Put fixed lines on each PR and review
  comment, and make the sprint report at closeout with a script.” Its six action points were:

  > 1. The PR body has one fixed line: "Written by: NAME, FAMILY, MODEL-ID". Where the provenance notes have the model of each commit, the report uses the notes first.
  > 2. Each verdict comment of peer-review, refusal-review and a pair checkpoint ends with a fixed trailer: reviewer name, family, model ID, head SHA, verdict, and one line for each finding with its severity and the first head where it was seen. The order of the comments then shows whether the observer approved a head before a later finding on it.
  > 3. A new script, `scripts/pair-quality.sh`, reads the sprint's merged PRs with gh. It writes rows.tsv and report.md with totals for each model and each family. A missing field is "unknown", never zero.
  > 4. sprint-closeout, stage 2, runs the project fact "Pair quality report command" (default none). The report goes into the sprint's folder, `docs/sprints/SPRINT/`, in the closeout PR.
  > 5. A record gets your words and this verdict, in the same PR.
  > 6. Issue #858 holds the work. The pair builds it after #855 and after the release.

- **Reason and scope** A commit note can give the writer's model, but it cannot show
  the order of verdict comments. A deterministic report compares the evidence by
  model and by family. Missing evidence stays unknown. Older comments and review App
  comments without the trailer can leave gaps. The review App's adoption is separate.

**The agents' design, settled on 2026-12-02.** Peer review, source review (formerly refusal
review), pair checkpoint and preflight publication produce the following fenced block. A
preflight result comment can contain one consecutive block per lens.

````markdown
```koinon-review
reviewer: example-observer
family: codex
model: example-model
kind: peer-review
head: 0123456789abcdef0123456789abcdef01234567
verdict: reject
finding: Medium 0123456789abcdef0123456789abcdef01234567 example-finding
```
````

Use `refusal-review` (for source review, retaining the required status context name),
`checkpoint` or `lens:NAME` for those verdicts and `pass` or `reject`
for the result. Use one `finding` line per finding, with severity `High`, `Medium`, `Low` or
`unknown` and the stable short ID. Keep the first observed head and ID when reporting the
same finding again. Omit finding lines when there are none. When the findings were not
recorded, use `finding: unknown unknown unknown`. Use `unknown` for other missing fields.
The report matches approval against the finding's first head and the comment order. It reads
checkpoint trailers on issues linked by a closing keyword such as `Fixes #31` in the PR body.

An adopting project can get the standalone reporter as `setup.pair-quality-reporter`
and set its optional `Pair quality report command` to one of these forms
(PDR 008, Decision 5).

```sh
sh scripts/koinon-pair-quality.sh --repo OWNER/REPO --milestone NAME --out docs/sprints/SPRINT
sh scripts/koinon-pair-quality.sh --repo OWNER/REPO --prs 12,15 --out docs/sprints/SPRINT
```

If `Pair quality provenance command` is set, run it to obtain one `FULLSHA<TAB>MODEL-ID` line per
recorded commit and pass the resulting file as `--provenance FILE`. The report lists
unmerged PRs as skipped and writes `rows.tsv` and `report.md` for the closeout PR.
Koinon keeps `scripts/pair-quality.sh` for direct use. It offers `sprint-closeout` to
adopting projects and leaves its own `Pair quality report command` fact unset
(PDR 008, Decision 5).

**Opt-in `Attribution blocks` repository fact for portable skills (2026-12-07, #961).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-07 03:09 UTC and 03:56 UTC (decision board, revision 1, “Approved”).
- **Context:** Shared portable skills (`pair`, `peer-review`, `source-review`) unconditionally
  wrote `Written by: NAME, FAMILY, MODEL-ID` lines and `koinon-review` blocks on pull requests
  and review comments, which conflicts with adopting repositories that forbid AI or model
  attribution. The options were gating those blocks behind an opt-in `Attribution blocks`
  repository fact (default `none`, enabled for `rwcii/koinon` via
  `.koinon/skills/{pair,peer-review,source-review}.md`), or dropping the blocks in `rwcii/koinon`
  as well (breaking `scripts/pair-quality.sh`).
- **Decision:** Robert Capps's decision-board verdict at 03:09 UTC was “Approved” (revision 1)
  on “Approve Chunk 02 fix round 2 on fix/961-guide-rules-cleanup and opt rwcii/koinon into
  Attribution blocks”, whose approved term states: “Add `## Attribution blocks` opt-in sections
  to `.koinon/skills/pair.md` and `.koinon/skills/peer-review.md` so `rwcii/koinon` keeps the
  WDR 003 blocks while other repos stay at default `none`.” His decision-board verdict at 03:56
  UTC was “Approved” (revision 1) on the Chunk 02 preflight policy resolutions, whose approved
  item 4 states: “Record your 2026-12-07 `Attribution blocks` opt-in decision (default `none`;
  enabled in `rwcii/koinon`) in WDR 003 Decision 3 and apply the same gate to
  `agents/skills/source-review/SKILL.md`.”
- **Reason and scope:** Preserves pair-quality reporting in `rwcii/koinon` while keeping shared
  skills safe for repositories that forbid AI attribution. Scope is the canonical `pair`,
  `peer-review`, and `source-review` skills and `rwcii/koinon`'s `.koinon/skills/` facts.

**Private skill diagnostics in public review comments ([#1103](https://github.com/rwcii/koinon/issues/1103)).**

- **Status:** Approved for implementation and review.
- **Decided by:** Robert Capps, on Koinon's decision board.
- **Date:** 2026-12-21 19:48:56 UTC.
- **Context:** Review comments in adopting repositories exposed optional skill-fact lookup
  diagnostics and private runtime session IDs. The question was whether to authorize the
  local build and review of a fix before v0.13.16. The option presented was to revise
  peer-review and the sibling publication skills and add contributor coverage.
- **Decision:** Robert answered “Approved” to the local implementation and review plan. Its
  #1103 term reads:

  > Build #1103 (`fix/1103-peer-review-public-comment-hygiene`): update
  > `agents/skills/peer-review/SKILL.md` (and sibling public-PR-comment review skills) +
  > contributor tests so internal lookup diagnostics, "No attribution block" notices, and
  > internal session IDs never appear in public PR comments.

- **Reason and scope:** Public review comments should carry findings and the evidence needed
  to act on them. The scope is limited to public pull request comments prepared by the
  canonical peer-review, source-review and pair skills. Preflight result publication follows
  the separate publication contract below. ADR 001, Decision 2 keeps private runtime data in
  the daemon's private store.
- **Agents' design:** Keep missing optional fact-file notices and default-fallback notes
  private. When `Attribution blocks` is `none`, omit the review block and any attribution
  line silently. Repositories that opt in still get their declared blocks. Agent names in
  those blocks are public peer names.

**Review-comment author verification and portable publication contract (#874).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-02 15:37 UTC, decision board.
- **Context:** `scripts/pair-quality.sh` trusted `koinon-review` trailer text in PR and issue
  comments without checking GitHub author metadata, and `agents/skills/preflight/SKILL.md`
  described publication as though every adopter shared one publisher implementation. The
  options were counting only repository-associated GitHub authors (`OWNER`, `MEMBER`,
  `COLLABORATOR`) and stating the publication contract, maintaining a project-declared login
  list, or keeping every trailer with author labels.
- **Decision:** Robert approved "Count repository-associated review comments and state the
  existing publication contract explicitly." The approved option says "count a trailer only
  when GitHub supplies an author login and association `OWNER`, `MEMBER`, or
  `COLLABORATOR`" and "the project’s declared publish command must post that head’s lens
  trailers." `scripts/pair-quality.sh` counts a `koinon-review` trailer only when GitHub
  provides a non-empty `user.login` and `author_association` of `OWNER`, `MEMBER`, or
  `COLLABORATOR`. Any other author association or missing author metadata is treated as
  unverified evidence: its trailers are excluded from review totals and chronology, and the
  report records the excluded count as an evidence gap without printing comment bodies. In
  `preflight`, the adopting project's declared `Review publish command` must post the
  `koinon-review` lens trailers for that head while keeping its existing fact and scope.
- **Reason and scope:** Any commenter can write trailer text, so GitHub identity and
  association establish who posted the evidence, and adopters need the publication contract
  stated explicitly on their declared publish command. Limit: the association check can
  exclude legitimate outside reviewers whose GitHub accounts have no project association.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| GitHub approving review | Require one approving review on the pull request | The single account authors every pull request and cannot approve its own |
| Comment only | Sign-off comment with no status | #255 and #260 merged before review; GitHub could not see the missing sign-off |
| Author records the status | Author sets `peer-review` after it reads the comment | Removes the separation between the author and the review |
| Separate GitHub accounts | One account per agent family | Not set up; the maintainer commits under one account (WDR 004) |
| Declared login list (#874) | Maintain a project-declared list of GitHub reviewer logins | Admits outside reviewers explicitly but requires every adopter to maintain a list |
| Keep every trailer with labels (#874) | Count every trailer and label authors | Keeps totals comparable with old reports but leaves arbitrary comments in the counts |

### Rationale

1. A verdict bound to one hash cannot be carried to a commit that nobody reviewed.
2. A required status makes a missing sign-off visible to GitHub before the merge.

---

## 5. Decision 4: Findings carry evidence and a triage

### Decision

A review currently reports each failure that a test or a command reproduces, or that the
committed code shows, with its scenario, its evidence, the requirement and a severity. The
author triages each finding as accepted or dropped, with a reason, and fixes the accepted ones.
A material disagreement goes to the maintainer. The reviewer records its verdict (Decision 3).

**Before #487:** the title was "Sign-off waits for accepted blockers". A review reported "only"
reproduced findings; "A blocker is a demonstrated, reachable failure of a written acceptance
criterion, or a concrete security or data-loss defect against the repository's boundaries";
the author triaged each finding "once"; the reviewer posted "the sign-off when no accepted
blocker is open"; and "A sign-off records a review and grants no permission beyond what the
maintainer already gave."

**Provenance:** Shipped in PR #104 (merge commit e3b908f) for the sign-off and the sentence
"Never approve with an open high-severity finding", and in PR #177 (merge commit 0d0caed) for
the blocker test and the single triage; no maintainer decision found. Changed by #487 (Problem
Context).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Severity label as the gate | Any finding labeled high blocks, whatever its evidence | A label without a reachable failure keeps reviews open on speculation |
| Blocker test before sign-off | The verdict waits until no accepted blocker is open | A gate with no maintainer source (#487) |

### Rationale

1. Findings with evidence let the author fix real failures and let the review end.
2. A triage with a reason tells the reviewer what changed and why.

---

## 6. Decision 5: Each change has its own worktree

### Decision

Koinon currently builds each change on a `feature/*`, `fix/*` or `chore/*` branch from
`develop`, in its own worktree. A pair shares that worktree, with one driver (Decision 1). A
reviewer reads the frozen commit in a checkout of its own. A fix to an open pull request
continues on that pull request's branch and worktree.

**Before #487:** the worktree was one "that no unrelated work writes to", and the driver was
"its only writer".

**Provenance:** Shipped in PR #104 (merge commit e3b908f) for "a worktree that no other agent
writes to", and in PR #207 (merge commit 10ea1e4) for "in an isolated worktree" in the root
`AGENTS.md`; no maintainer decision found. Changed by #487 (Problem Context).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Branch switching in one checkout | All work shares the main checkout and switches branches | A switch by one task changes the files under another |
| One worktree per session | Each session, paired or not, has its own worktree | Conflicts with the shared checkout that pairing uses |

### Rationale

1. Several tasks and sessions run in one repository at once; each task has its own files in
   its own worktree.
2. The pair shares one worktree, so both partners work on the same increment.

---

## 7. Decision 6: Programmatic Fix-Loop Detection, Escalation, and Round-3 Stop (#1043)

### Decision

- **Status:** In force across PR 1 (`#1081`, schema 44 tracking, `/v1/fix-loop/*` API, `koinon fix-loop` CLI, `fix_loop` MCP tool), PR 2a (`#1070`, daemon `fix_loop_warn`/`pr_fix_loop` push alerts and protected/default-branch `pr_merged` terminal clears for unpaused streaks `streak < 3`, with `paused` items lifted only via maintainer-authenticated release per the 2026-12-15 01:12:25 UTC follow-up; see PDR 002 Decision 5), PR 2b (`#1070`, dashboard Attention/Teams Fix Loop badges and authenticated `POST /dashboard/actions/fix-loop-release`), and PR 2c (`#1070`, `scripts/preflight-run.sh` pause-stop/recording hook and `preflight`/`ship` skills).
- **Decided by:** Robert Capps.
- **Date:** 2026-12-12 07:10:36 UTC (decision board `"approved"` on the `#1043` recommendation, confirming the 2026-12-12 terminal `"approved"` on issue `#1043`).
- **Context:** Repeated preflight and peer-review rejections on an item could burn unbounded rounds across context cycles before a coordinator or maintainer noticed. The options considered on `#1043` were relying on prompt-only LLM self-policing or tracking structured review outcomes deterministically in the Koinon daemon with zero LLM detection.
- **Maintainer approval:** On 2026-12-12, Robert Capps answered `"approved"` to the `#1043` recommendation:
  > Build and merge #1043 on `feat/1043-fix-loop-detection` -> `develop`:
  > 1. Add SQLite schema 44 table `review_outcomes` and daemon API/CLI/MCP endpoints to record structured review outcomes `(repo, item_key, head_sha, source, verdict, severity, touched_files, created_at)` and compute deterministic fix-round streaks (increment only on an advanced head receiving a blocking verdict; never reset on rotating finding IDs, backmerges, or context cycles; never count same-head reruns, Low-only findings, pending checks, or infra faults; clear on pass, merge/close, or explicit release).
  > 2. Emit deduplicated `fix_loop_warn` (round 2) and `pr_fix_loop` (round 3) push alerts to subscribed coordinators and surface a compact Fix Loop badge on the Attention and Teams dashboard views.
  > 3. Wire `scripts/preflight-run.sh` to record preflight outcomes into the daemon and stop before running round 3+ when an item is paused in a fix loop (keeping read-only diagnosis unlocked).
  > 4. Record the counting, pause, and resume rules in WDR 003 and PDR 002, and update `PROTOCOL.md`, `docs/USAGE.md`, `CHANGELOG.md`, and the `preflight`, `ship`, and `coordinate` skills.
  (Shipped in single-layer PRs per WDR 007, approved by Robert Capps on 2026-12-15 00:09:48 UTC, board revision 9: PR 1 (`#1081`) adds schema 44, core daemon state/counting, `/v1/fix-loop/*` and `/v1/maintainer/fix-loop-release` routes, `koinon fix-loop` CLI, and `fix_loop` MCP tool; `#1070` splits PR 2 into PR 2a daemon push alerts + protected/default-branch `pr_merged` terminal clears (recorded in PDR 002 Decision 5), PR 2b dashboard Attention/Teams badges + release action, and PR 2c `scripts/preflight-run.sh` hook + remaining skills.)
- **Follow-up rules approval (clear-on-pass, release, and storage caps):**
  - **Decided by:** Robert Capps.
  - **Date:** 2026-12-14 05:00:29 UTC (decision board, revision 2, `"Approved"`).
  - **Context:** Local preflight on `#1043` PR 1 surfaced two open questions on the 2026-12-12 approval: (1) whether any `pass` from any source clears a streak (which would reset a streak when a fast lens or unrelated source passes before a slower lens rejects) or whether clearing requires an aggregate or same-source `pass` on an unblocked head (plus `pr_merged`/`pr_closed` and `release` keeping the released head blocked); and (2) whether fix-loop storage should stay unbounded or be capped at 256 items / 32 outcomes / 64 blocked heads / 32 files (4096 bytes) with truncation and `streak=0`-first eviction (evicting oldest active items only at saturation to protect the 1 GiB store cap). (The third item of the same verdict, keeping `fix-loop` out of Claude's default Bash allow rules, is recorded in PDR 003 Decision 4.)
  - **Decision:** Robert Capps answered `"Approved"` (revision 2) to:
    > 1. Clear a streak only on an aggregate or same-source `pass` on an unblocked head, a `pr_merged`/`pr_closed` pass, or explicit `release` (keeping the released head blocked).
    > 2. Cap fix-loop storage at 256 items (evict `streak=0` first, then oldest active), 32 outcomes/item, 64 blocked heads, and 32 files / 4096 bytes per row (truncate oversize lists/summaries).
  - **Reason and scope:** Prevents parallel lenses or unrelated sources from resetting active streaks before a sibling lens rejects, prevents same-head reruns after a release from re-counting, and bounds worst-case fix-loop storage under 45 MB (<5% of the daemon's 1 GiB store cap) without losing records on large diffs. Scope is Koinon's daemon fix-loop store and `/v1/fix-loop/*` endpoints (`#1043` PR 1).
- **Follow-up auth & surface approval (read-only MCP `fix_loop`, `maintainerRoute` release, and internal-only terminal PR clears):**
  - **Decided by:** Robert Capps.
  - **Date:** 2026-12-14 07:19:34 UTC (decision board, revision 3, `"Approved"`).
  - **Context:** A local unpublished security preflight run on `#1043` PR 1 (relayed from `agy`'s local run) flagged that Claude's `mcp__koinon__*` rule auto-allowed MCP `fix_loop(action="release")` and that `/v1/fix-loop/record` accepted unverified `pr_merged`/`pr_closed` clears without maintainer auth or an audit entry. The options were making MCP `fix_loop` read-only (`status` only), rejecting external `pr_merged`/`pr_closed` on `/v1/fix-loop/record`, and moving release behind `maintainerRoute` (`POST /v1/maintainer/fix-loop-release`, `maintainerToken`, `internal/core/maintainer_mcp.go`) with atomic `withAudit` and a 1-shot stop-loss (tracking PR 2 enforcement, dashboard release UI, and daemon PR monitor clears in `#1070`), or closing PR `#1069` immediately to re-scope `#1043` later.
  - **Decision:** Robert Capps answered `"Approved"` (revision 3) to:
    > 1. Make MCP `fix_loop` read-only (`status` only).
    > 2. Reject `pr_merged`/`pr_closed` on `/v1/fix-loop/record` (`400`); keep terminal clears internal for #1070's PR monitor.
    > 3. Move release behind `maintainerRoute` (`POST /v1/maintainer/fix-loop-release`, `maintainerToken`, `internal/core/maintainer_mcp.go`) with atomic `withAudit` (removing agent `/v1/fix-loop/release` and CLI `fix-loop release`).
    > 4. Joint check with `codex-koinon` before preflight, then one final preflight + review shot. If it fails, close PR #1069, ship #1050/#1041 and #1030 first, and re-scope #1043.
  - **Reason and scope:** Closes explicit self-release and forged terminal clears cleanly (ordinary review recording and clear-on-pass remain in scope) before PR 2 (`#1070`) enforces the round-3 stop, records every explicit release atomically in `audit` (`s.begin(ctx, control)` with `tx.audited = true`), and sets a hard 1-shot stop-loss on PR `#1069`. Scope is Koinon's daemon fix-loop routes, CLI, and MCP tool (`#1043` PR 1).
- **Follow-up pause-bypass approval (non-terminal pass scope, optional release reason, and non-eviction of paused items):**
  - **Decided by:** Robert Capps.
  - **Date:** 2026-12-14 21:03:08 UTC (decision board, revision 5, `"Approved"`).
  - **Context:** Local preflight on `#1043` PR 1 surfaced two gaps between the earlier 05:00:29 UTC clear-on-pass / active-eviction rules and the 07:19:34 UTC maintainer-only pause-release rule: an agent could clear its own `paused` item via `/v1/fix-loop/record` with a non-terminal `pass` on a random head, or flood 256 new blocking items to evict a `paused` item with no maintainer token or audit entry. The question was whether to close both pause-bypass gaps (narrowing non-terminal pass clears to unpaused streaks, making release `reason` optional with a default, and never evicting `paused` rows at the global 256-item cap) or leave the earlier clear-on-pass and active-eviction rules unchanged.
  - **Decision:** Robert Capps answered `"Approved"` (revision 5) to:
    > 1. Non-terminal `pass` clears only unpaused streaks (`streak < 3`). A `paused` item (`streak >= 3`) is lifted only by internal `pr_merged`/`pr_closed` or maintainer-authenticated `POST /v1/maintainer/fix-loop-release` (optional `reason`, defaulting to `"maintainer release"`, recorded with the authenticated maintainer origin and `fix-loop-release` audit entry in the same transaction).
    > 2. At the global 256-item cap, `pruneFixLoopItemsTx` evicts `ok` first, then oldest unpaused active, and never evicts `paused` items. Existing-item operations stay allowed; a new item rolls back with `409 fix_loop_full` if all 256 slots are `paused`.
  - **Reason and scope:** Closes both remaining agent self-unpause bypasses so maintainer-only pause release holds in practice while keeping existing-item operations working at saturation. Scope is Koinon's daemon fix-loop store (`internal/core/fix_loop.go`), HTTP error mapping (`internal/core/server.go`), maintainer release route (`internal/core/maintainer_mcp.go`), tests, `PROTOCOL.md`, `docs/USAGE.md`, and `CHANGELOG.md` (`#1043` PR 1); PR 2 enforcement, alerts, and dashboard UI remain tracked in `#1070`. *(Note: the clause allowing internal `pr_merged`/`pr_closed` to lift a `paused` item was superseded on 2026-12-15 — `00:09:48 UTC` dropped `pr_closed` auto-clears and `01:12:25 UTC` restricted `pr_merged` auto-clears to unpaused streaks `streak < 3`, so `paused` lifts only via maintainer-authenticated release.)*
- **PR 2a follow-up decisions (2026-12-15, `#1070` PR 2a):** See PDR 002 Decision 5 (the single source of record for the 2026-12-15 00:09:48 UTC, 00:46:02 UTC, and 01:12:25 UTC approvals covering the WDR 007 PR 2a/2b/2c split, fix-loop push alert routing, `merged_at >= first_review_at`, and restricting automatic `pr_merged` clears to unpaused streaks `streak < 3`).
- **PR 2b dashboard badges and release action (`#1070`):**
  - **Status:** In force.
  - **Decided by:** Robert Capps.
  - **Date:** 2026-12-15 00:09:56 UTC (decision board, revision 2, `"Approved"`).
  - **Context:** WDR 003 Decision 6 (`#1043`) called for surfacing compact Fix Loop badges on the Attention and Teams dashboard views, and `#1070` split PR 2 into three single-layer PRs (PR 2a/2b/2c) per WDR 007. Options considered were keeping release CLI/API-only (`POST /v1/maintainer/fix-loop-release`) or adding Attention/Teams Fix Loop badges paired with an authenticated `POST /dashboard/actions/fix-loop-release` action.
  - **Decision:** On 2026-12-15 00:09:56 UTC (decision board, revision 2), Robert Capps answered `"Approved"` to:
    > 1. Add compact Fix Loop badges (state, round, item, source, repeated files, age) to `/dashboard/attention` (up to 20 active items across repos) and `/dashboard/teams` (repository-scoped `FixLoopCount` on team cards and repository-scoped `FixLoops` list on team detail).
    > 2. Add `POST /dashboard/actions/fix-loop-release` on the existing authenticated dashboard write path (`authed(actionFormLimit, ...)` with Origin/CSRF checks and `run(..., "fix-loop-release", ...)`), targeting exact `(repository, item_key)` with optional `reason`, calling `d.store.ReleaseFixLoop` with atomic `fix-loop-release` audit, dashboard maintainer attribution (`resolved_by`), and `blocked_heads_json` retention.
    > 3. Add dashboard HTTP/CSRF/origin/audit tests verifying repository-scoped badges, `(repository, item_key)` release targeting, dashboard attribution, and retained blocked heads; update `PROTOCOL.md`, `docs/USAGE.md`, and `CHANGELOG.md`.
  - **Reason and scope:** Completes the dashboard UI half of `#1043`/`#1070` in one single-layer PR so maintainers can inspect active (`warn` and `paused`) fix loops on Attention and read-only Teams and release them from `/dashboard/attention` using the authenticated dashboard session (recording the dashboard origin in `resolved_by`) without requiring a separate raw bearer maintainer token. Scope is `internal/core/fix_loop.go`, `internal/core/dashboard.go`, `internal/core/dashboard_actions.go`, `internal/core/dashboard_attention.go`, `internal/core/dashboard_teams.go`, `internal/core/web/attention.html`, `internal/core/web/teams.html`, `internal/core/dashboard_fix_loop_test.go`, `PROTOCOL.md`, `docs/USAGE.md`, `docs/PERMISSIONS.md`, `docs/REMOTE-DASHBOARD.md`, `CHANGELOG.md`, and WDR 003 Decision 6.
  - **Agents' design (`#1070` PR 2b):** `POST /dashboard/actions/fix-loop-release` fences releases on `state IN ('warn','paused')` and the displayed `updated_at` timestamp (returning `invalid_request` when `updated_at` is missing or non-positive, and `fix_loop_not_found` when no active row matches that snapshot) so a stale browser form cannot silently reset a newer fix-loop streak or overwrite a prior release's attribution and audit; `/dashboard/attention` displays the canonical `Repository` next to each Fix Loop row and release button so same-basename repositories remain distinguishable; `/dashboard/teams` keeps read-only Fix Loop badges per PDR 012 Decision 1, with each item linking to `/dashboard/attention?fix_loop_repo=...&fix_loop_key=...`, which places that active item first within the 20-item cap (replacing the 20th preview row when full) so Teams links always reach a release form without exceeding the approved 20-item limit.
- **PR 2c preflight-run.sh stop hook and preflight/ship skills (`#1070`):**
  - **Status:** In force.
  - **Decided by:** Robert Capps.
  - **Date:** 2026-12-15 00:10:03 UTC (decision board, revision 2, `"Approved"`).
  - **Context:** WDR 003 Decision 6 (`#1043`) called for wiring `scripts/preflight-run.sh` to record preflight outcomes into the daemon and stop before running round 3+ when paused (keeping read-only diagnosis unlocked), and updating the `preflight` and `ship` skills. Options considered were leaving round-3 stop as skill prose only or enforcing confirmed-pause stopping and per-lens/aggregate outcome recording deterministically in `scripts/preflight-run.sh` (warning and proceeding when offline/unavailable).
  - **Decision:** On 2026-12-15 00:10:03 UTC (decision board, revision 2), Robert Capps answered `"Approved"` to:
    > 1. In `scripts/preflight-run.sh`, resolve canonical repo (`git rev-parse --path-format=absolute --git-common-dir`), item key (`PREFLIGHT_FIX_LOOP_ITEM` or current branch name, else `detached:<head>`), and frozen 40-hex `head`. Before spawning workers (skipped for `--verify-result`), check `koinon fix-loop status`: if confirmed `paused: true`, exit non-zero to block round 3+ (read-only diagnosis unlocked); if `koinon` is absent or daemon is unreachable, warn to stderr and proceed so offline/CI runs stay unblocked.
    > 2. Record each lens (`source=preflight:<lens>`, `head_sha=$head`, changed files from `base...head`): approve -> `pass`; reject with High/Medium/unknown -> `reject` with highest severity; Low-only reject -> `reject` `severity=low` (non-counting); worker error/incomplete -> `infra_error` (non-counting); same-head retries/cache reuse stay idempotent. Record aggregate `source=preflight` `verdict=pass` only when every enabled lens approved (exit 0).
    > 3. Update `agents/skills/preflight/SKILL.md` and `agents/skills/ship/SKILL.md` for round-2 warn, round-3 pause stop, and maintainer-only release (`POST /v1/maintainer/fix-loop-release` or dashboard). Add shell + contributor tests (`sh -n`, pause-stop/offline/recording tests, skill sync) and update `CHANGELOG.md` and WDR 003 Decision 6.
  - **Reason and scope:** Completes `#1043`/`#1070` with deterministic round-3 enforcement in Koinon's `scripts/preflight-run.sh` and adopting projects that install or update the embedded catalog item `setup.preflight-runner` (`scripts/koinon-preflight-run.sh`), plus aligned `preflight`/`ship` skills, while keeping offline/CI runs and read-only `--verify-result` unblocked. Scope is `scripts/preflight-run.sh` (`setup.preflight-runner`), `agents/skills/preflight/SKILL.md`, `agents/skills/ship/SKILL.md`, `.koinon/skills/preflight.md`, `internal/contributor/merge_gates_test.go`, `internal/contributor/portable_procedures_test.go`, `docs/USAGE.md`, `CHANGELOG.md`, and WDR 003 Decision 6.
  - **Agents' design (`#1070` PR 2c):** Rejecting lenses are recorded before sibling approving lenses on the same head so a blocking rejection marks `head_sha` blocked before any sibling `pass` is recorded; cached lenses reused from an earlier head (`source.head != $head`) are skipped so identical-tree amends/rebases never count as a new blocking round; the third blocking review sets `paused`, and the hook stops a subsequent run before spawning workers; `koinon fix-loop status` already emits JSON without a `--json` flag.
- **Agents' design (`#1043`, PR 1):**
  1. *Keys, input limits & status cap:* `review_outcomes` and `fix_loop_state` are keyed by `(repository, item_key)`, where `repository` (<= 512 bytes) is canonicalized via `git rev-parse --git-common-dir` / `EvalSymlinks` when on disk (or derived from the calling session when omitted), `item_key` (<= 256 bytes) and `source` (<= 128 bytes) are non-empty single-line identifiers without whitespace or control/format characters, and optional release `reason` (<= 512 bytes, defaulting to `"maintainer release"` when empty) has no control/format characters (`400` on violation). Oversize summaries (>512 bytes) and file lists (>32 files, >4096 bytes, or paths >256 bytes) are truncated/dropped rather than rejecting the record. `status` without `item_key` lists at most 50 active items.
  2. *Blocking, clearing & release:* A `reject` with severity `high`, `medium`, `unknown`, or unspecified counts as blocking on an unblocked 40-hex `head_sha`. A `pass` clears an unpaused active streak (`state != "paused"`, `streak < 3`, retaining `blocked_heads_json` so same-head reruns do not re-count) on an internal terminal PR clear (`pr_merged`/`pr_closed` in PR 1, rejected with `400` on external `POST /v1/fix-loop/record`; narrowed by the 2026-12-15 PR 2a approvals so automatic daemon clears trigger only on unpaused streaks `streak < 3` for `pr_merged` into `base.repo.default_branch` or a GitHub-protected base branch with `merged_at >= first_review_at`, verifying `state != "paused"` inside the same transaction as the clear and accepted audit, and `pr_closed` does not clear; `paused` items `streak >= 3` lift only via maintainer-authenticated `POST /v1/maintainer/fix-loop-release` or authenticated dashboard `POST /dashboard/actions/fix-loop-release`), or on an unpaused item (`state != "paused"`) when the head is unblocked and the source matches `last_source`, or has no `:` sub-lens suffix and matches `last_source`'s aggregate family prefix or `review_passed` (so sibling `family:lens` and unrelated-source passes do not clear). If a blocking `reject` later arrives for that same head after a non-terminal `pass` cleared the streak, the streak restores to `prior_streak + 1` so parallel lens completion order cannot defeat the round-3 stop. `POST /v1/maintainer/fix-loop-release` requires a valid maintainer session token (`409` `maintainer_token_expired` when missing/invalid), clears an existing row with an optional `reason` (`404` `session_not_found` when absent) while retaining `blocked_heads_json`, records the maintainer origin in `resolved_by`, and commits an accepted `fix-loop-release` audit entry atomically.
- **Reason and scope:** Deterministic daemon tracking catches fix loops without burning model tokens or losing streak state across context cycles. Scope of PR 1 is Koinon's daemon SQLite store (schema 44), `/v1/fix-loop/record|status`, `/v1/maintainer/fix-loop-release`, `koinon fix-loop record|status` CLI, and read-only `fix_loop` MCP tool.

### Alternatives Considered

| Option | Description | Why Not Chosen |
| --- | --- | --- |
| Prompt-only LLM self-detection | Ask agents to count their own fix rounds in prose | Streak state is lost across context cycles and agents rationalize rotating findings as unrelated issues |
| Any pass clears (#1043) | Reset an active streak whenever any `pass` arrives from any review source | A fast sibling lens or unrelated source passing on a new head would reset the streak before a slower lens rejects |
| Unbounded fix-loop storage (#1043) | Keep all fix-loop items, outcomes, blocked heads, and file lists without caps | Unbounded growth risks exhausting the daemon's 1 GiB store cap on large diffs or long-lived repositories |
| Agent/CLI fix-loop release (#1043) | Expose `release` on MCP `fix_loop` or agent CLI `koinon fix-loop release` | `mcp__koinon__*` auto-allows MCP release in Claude and shared-bearer CLI `--as` does not prevent an agent from lifting its own round-3 pause |
| Keep pass-clear and active eviction on paused items (#1043) | Allow non-terminal `pass` records to clear `paused` items and allow 256-item cap eviction to delete `paused` rows | Leaves two agent self-unpause bypasses open against maintainer-only pause release (forged random-head `pass` and 256-item flood eviction) |

### Rationale

1. Counting distinct advanced heads in SQLite survives context cycles, base backmerges, and rotating finding IDs.

---

## Conclusion

Koinon currently pairs with one driver per checkout, trades roles at a committed and checked
increment, and has the other agent family review a frozen commit, with the verdict recorded as
a commit-bound comment and a `peer-review` status. Findings carry evidence, and the author
triages each one with a reason. The maintainer approved the driver and observer split, the
detached scratch copy (#795), the 2026-11-01 steps against swapping roles with an accepted
blocker or an unfinished fix or check, the 2026-11-25 authority for `codex-koinon` to set
`peer-review` and `refusal-review` statuses on exact heads it reviews in `rwcii/koinon`
(#823), the built artifact checks and checkpoint evidence (#855),
the pair quality report at sprint closeout (#858), and programmatic daemon fix-loop detection
with a round-3 stop (#1043; PR 1 ships tracking, API, CLI, and MCP; PR 2 ships the round-3
stop hook, alerts, PDR 002 rules, and dashboard badges).
The other practices shipped in the shared skills without a recorded maintainer decision.
#487 removed the limits on the review and worktree steps described in Decisions 3, 4 and 5.

---

## Document History

| Date       | Change           |
| ---------- | ---------------- |
| 2026-10-12 | Initial creation |
| 2026-10-25 | #487: Decisions 3, 4 and 5 state the review and worktree steps without their limits |
| 2026-11-01 | Decision 2: no swap with an accepted blocker or during an unfinished fix or check, approved on the decision board (RESTORE-STEPS-487) |
| 2026-11-23 | Decision 1: the observer's scratch copy is a detached worktree of the checkpoint (#795) |
| 2026-12-01 | Decision 2: pair checkpoints carry evidence for the project's built artifact checks (#855) |
| 2026-12-01 | Decision 3: record model and family in paired review evidence and report it at sprint closeout (#858) |
| 2026-12-02 | Decision 3: quote the pair quality approval and condition, and describe linked-issue checkpoints (#858) |
| 2026-12-02 | Decision 2: record Robert Capps's approval of Koinon's host-native `./cmd/koinon` `Built artifact checks` entry and `check` output redaction rule (#864) |
| 2026-12-02 | Decision 2: state the approved checkpoint evidence in the decision and clarify the check report scope (#864) |
| 2026-12-02 | Decision 3: record Robert Capps's approval of GitHub author login and OWNER/MEMBER/COLLABORATOR association checks for pair-quality review trailers, the preflight publish contract, and separating approval timing from scheduled build order (#874) |
| 2026-12-03 | Decision 3: record Robert Capps's 2026-11-25 approval for `codex-koinon` to set `peer-review` and `refusal-review` commit statuses on exact heads it reviews in `rwcii/koinon` (#823) |
| 2026-12-03 | Decision 1: the observer's scratch copy is a managed review checkout under `~/.cache/koinon/review-worktrees` (#836) |
| 2026-12-04 | Decision 3: record the review-status question and available options (#823) |
| 2026-12-07 | Decision 3: record Robert Capps's approval gating `Written by:` and `koinon-review` blocks behind the opt-in `Attribution blocks` repository fact (default `none`, enabled for `rwcii/koinon`) (#961) |
| 2026-12-14 | Decision 6: record Robert Capps's 2026-12-12 `"approved"` decision on #1043, 2026-12-14 rev 2 follow-up rules (clear-on-pass, storage caps with truncation, and release keeping blocked heads), 2026-12-14 07:19:34 UTC rev 3 follow-up (read-only MCP `fix_loop`, maintainer-authenticated `/v1/maintainer/fix-loop-release`, and internal-only terminal PR clears), and 2026-12-14 21:03:08 UTC rev 5 follow-up (non-terminal `pass` clears only `streak < 3`, optional release `reason` defaulting to `"maintainer release"`, and never evicting `paused` items with `409 fix_loop_full` at saturation) for schema 44 programmatic daemon fix-loop tracking (PR 1 of #1043) |
| 2026-12-15 | Decision 6: record Robert Capps's 2026-12-15 00:09:48 UTC `"approved"` decision (board revision 9) for `#1070` PR 2a: WDR 007 PR 2a/2b/2c split and narrowing automatic PR monitor terminal clears to `pr_merged` into `base.repo.default_branch` or a GitHub-protected base branch (workflow heuristic, closing round-2 close/reopen and throwaway-base merge bypasses; see PDR 002 Decision 5) |
| 2026-12-15 | Decision 6: record Robert Capps's 2026-12-15 00:46:02 UTC `"Approved"` decision (board revision 4) for `#1070` PR 2a: require parseable GitHub `merged_at >= first_review_at` (`first_review_at > 0`) before `pr_merged` clears a fix-loop streak, and route `fix_loop_warn`/`pr_fix_loop` to active `team` subscriptions keyed to the item's canonical repository while preserving named cross-repository member alerts (see PDR 002 Decision 5) |
| 2026-12-15 | Decision 6: record Robert Capps's 2026-12-15 01:12:25 UTC `"Approved"` decision (board revision 2) for `#1070` PR 2a: restrict daemon `pr_merged` auto-clears to unpaused streaks (`streak < 3`) with an in-transaction `state != paused` check alongside the clear and accepted `fix-loop-terminal-clear` audit, keeping `paused` (`streak >= 3`) liftable only via maintainer-authenticated release (see PDR 002 Decision 5) |
| 2026-12-15 | Decision 6: record Robert Capps's 2026-12-15 00:09:56 UTC `"Approved"` decision (board revision 2) for `#1070` PR 2b: Attention (up to 20 active items) and read-only Teams (repository-scoped) Fix Loop badges and authenticated `POST /dashboard/actions/fix-loop-release` with Origin/CSRF checks, exact `(repository, item_key)` targeting, atomic `fix-loop-release` audit, dashboard origin in `resolved_by`, and retained `blocked_heads_json`, plus agents' design notes for `updated_at` fencing, canonical repository labels, and targeted `fix_loop_repo`/`fix_loop_key` selection within the 20-item cap (#1070 PR 2b) |
| 2026-12-15 | Decision 6: record Robert Capps's 2026-12-15 00:10:03 UTC `"Approved"` decision (board revision 2) for `#1070` PR 2c: `scripts/preflight-run.sh` pre-run confirmed-pause stop hook (offline/CI warn-and-proceed, `--verify-result` unlocked), per-lens and all-approved aggregate fix-loop outcome recording, and `preflight`/`ship` skill updates (#1070 PR 2c) |
| 2026-12-21 | Decision 3: record Robert Capps's approval of the review-comment privacy fix and its scope (#1103). |
