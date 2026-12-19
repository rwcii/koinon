---
wdr: "004"
title: "Publication and Verification"
status: draft
created: "2026-10-12"
updated: "2026-12-19"
authors:
  - "Robert Capps"
reviewers: []
supersedes: ""
superseded_by: ""
related:
  - "001"
  - "002"
  - "003"
tags:
  - workflow
  - agentic
  - ci
  - enforcement
---

# WDR 004: Publication and Verification

**Date:** 2026-10-12
**Status:** Draft
**Authors:** Robert Capps

---

## Executive Summary

This record describes how a Koinon change currently reaches `develop` and `main`: the branch
model, one open pull request per target branch on a head merged with the latest `develop`
(including the bundle path in Decision 2 for merging multiple reviewed branches into that
single PR), the required checks on Linux and macOS, auto-merge, the commit conventions and the
account of failed CI runs before a release, the docs gate before publication, the merge gates
(a preflight, the maintainer's item or merge-only board approval, and the maintainer's merge
into `main`), with what GitHub and the local hook enforce. One open pull
request (and the direction to bundle reviewed PRs), auto-merge, the commit account, the
"maintainer" naming, the failed-run account, the docs gate and the merge gates (Decision 2 and
Decision 8, apart from the parts marked as the agents' design) come from the maintainer's
words; the rest shipped without a recorded maintainer decision, so this record is a draft.

---

## Table of Contents

1. Problem Context
2. Decision 1: Feature branches, develop and main
3. Decision 2: One open pull request, current with develop
4. Decision 3: Required checks on Linux and macOS, and the peer-review status
5. Decision 4: Auto-merge
6. Decision 5: Signed, human-authored commits
7. Decision 6: Failed CI runs are accounted for before a release
8. Decision 7: A docs gate before publication
9. Decision 8: Preflight and the maintainer's approval before develop; the maintainer merges main
10. Conclusion
11. Document History

---

## 1. Problem Context

### The Problem

Several agent sessions publish to one public repository under one GitHub account. On
2026-10-08, pull requests against `develop` opened out of date or stacked (#241/#242,
#243/#244, #258/#259); because `develop` requires an up-to-date branch, the first to merge
made the others unmergeable and their CI runs were wasted. #255 and #260 merged before their
peer review finished. Agent tools add attribution to commits by default.

### Requirements

1. Integration and release lines change only through reviewed pull requests.
2. A merge into `develop` is tested on the exact head, on Linux and macOS.
3. Pull requests do not invalidate each other while they wait.
4. Public history carries the maintainer's identity and no tool attribution.
5. A CI failure that recurs is seen, even when each run looks like a single event.

### Scope

Covers branches, pull request order, checks, merging, commit conventions and the account of
failed CI runs before a release. Review roles and the verdict are in WDR 003; the release
skill is in WDR 002, Decision 6. Inventory rows: C035, C036, C037, C038, C039, C061, C062,
C085.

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
- This record: Decision 2 states how a branch is brought current, without its limits, and
  Decision 3 states the local checks without the push gate. Decision 6 drops the release
  approval that WDR 002 deprecated. The one open pull request, auto-merge, the commit
  conventions and the failed-run account keep their text.

### Change of 2026-10-26 (#493)

The maintainer decided two code refusals of this record on the decision board.

- Question (decision board item 493-5, 2026-10-26): keep or remove the requirement that a pull
  request to `develop` merges only when the reviewer's `peer-review` and `refusal-review` commit
  statuses pass at the exact head?
- Options: keep both statuses required, or remove them.
- Answer: Robert Capps, 2026-10-26: approved (493-5 in WDR 001, Decision 6), with no note, on the card's
  recommendation: "Keep both."
  ([#493 comment 6406505885](https://github.com/rwcii/koinon/issues/493#issuecomment-6406505885)).
- Intent and scope: both statuses stay required on `develop`, beside the four CI jobs. This is
  the maintainer's source for `peer-review` as a required status (Decision 3). The ruleset does
  not change. Reason, from the card: the statuses found two defects in PR #496 before its merge;
  without them, a pull request merges on CI alone.

- Question (decision board item 493-6, 2026-10-26): keep or remove the `.githooks/pre-commit`
  hook that stops a commit made directly on `main` or `develop`?
- Options: keep the hook, or remove it.
- Answer: Robert Capps, 2026-10-26: approved (493-6), with no note, on the card's
  recommendation: "Keep it: it stops a commit that the branch ruleset would refuse at push."
  ([#493 comment 6406509968](https://github.com/rwcii/koinon/issues/493#issuecomment-6406509968)).
- Intent and scope: work goes on a branch and reaches `develop` through a pull request; the hook
  stays (Decision 1). The code does not change.

---

## 2. Decision 1: Feature branches, develop and main

### Decision

Koinon currently builds changes on `feature/*`, `fix/*` or `chore/*` branches from `develop`,
squashes each pull request into `develop`, and promotes `develop` to `main` with a merge pull
request. Neither long-lived branch takes direct commits.

**Provenance:** Shipped in PR #1 (merge commit 3d2b5bf), which follows the branch policy of
rwcii/engineering-standards; no maintainer decision found. The `pre-commit` block on `main` and
`develop`: Robert Capps, 2026-10-26, kept it (493-6, [#493 comment 6406509968](https://github.com/rwcii/koinon/issues/493#issuecomment-6406509968); Problem
Context).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Trunk only | Pull requests merge straight to `main` | No integration line between merged work and a release |
| Rebase merges | Keep each branch's commits on `develop` | One squash commit per pull request keeps one change per commit |

### Rationale

1. `main` holds released code; `develop` collects reviewed work until a release is shown to install and upgrade.

### Enforcement

**Gate crossed:** merge-time and agent-time. The active `develop branch policy` and `main
branch policy` rulesets have no bypass actors. Each requires a pull request with resolved
review threads, blocks force pushes (`non_fast_forward`) and deletion, and allows one merge
method: squash on `develop`, merge commit on `main`. Repository settings allow squash and
merge commits, disallow rebase merges and delete merged head branches. `scripts/setup-repo.sh`
writes these settings and sets `core.hooksPath` to `.githooks`, whose `pre-commit` refuses a
commit on a local `main` or `develop`.

---

## 3. Decision 2: One open pull request, current with develop

### Decision

The repository currently keeps one open pull request per target branch, drafts included,
whatever agent family or tool opens it; the next opens after it merges or closes. Sessions
coordinate the publication turn through Koinon, and when a race leaves two open, the later one
closes until the first merges or closes. The author fetches and merges the latest
`origin/develop` into the branch before it pushes or freezes a head (the `ship` facts), so the
reviewed commits stay reachable. When `develop` moves after a verdict, the author merges it and
the reviewer binds the verdict to the new head (WDR 003).

**Before #487:** "Before a new pull request against `develop`, the author tells the other
active sessions through Koinon", "A head is pushed, opened or frozen for review only when it
contains the latest `origin/develop`", and a pushed branch "is not rewritten"; "a branch that
was never pushed may rebase."

**Provenance:** One open pull request: Robert Capps, 2026-10-08, session transcript: "I dont
approve any new prs to develop until the existing PRs are mergeable and merge. stop stacking PRs
based off develop, causing each stacked pr to be unmergeable as soon as the prior merges." and
"I don't understand why opening an additional pr when one or more are already open against the
target branch... ie stacking where the first pr to merge causes all the others to fail merge."
An earlier 2026-10-08 statement, "you keep stacking up prs ... this is wasteful.", is a memory
copy only; original not located. Current with `develop`, merge not rewrite: shipped in PR #260
(merge commit bd9c727) with the one-open rule; the up-to-date ruleset on `develop` shipped in
PR #1 (merge commit 3d2b5bf), and `main` stopped requiring it in PR #212 (merge commit
8e71104); no maintainer decision found. Changed by #487 (Problem Context).

**Bundling reviewed branches (#894):**

- **Decided by:** Robert Capps asked to bundle pull requests. The detailed bundle procedure
  below is **agents' design**.
- **Date and source:** 2026-12-02, session, recorded in [issue #894](https://github.com/rwcii/koinon/issues/894).
- **Context:** Under the one-open-PR rule, each finished and reviewed branch waited for its own
  preflight, CI run, merge card and merge. On 2026-12-02 the Koinon queue held about 30
  reviewed branches. The options were continuing one-issue-per-PR publication, lifting the
  one-open-PR limit, or bundling reviewed branches into the single open PR.
- **Maintainer direction:** Robert Capps asked to “bundle your PRs” and asked to “consider baking
  bundling into our skills and repo release strategy. This way all projects that run into this
  issue have a speed up method.”
- **Bundle procedure (agents' design):**
  - The one-open-PR rule per target branch stays: the bundle is that single pull request in
    flight.
  - Reviewed item branches for the same target branch merge into one bundle branch created from
    the latest base. A branch joins a bundle only when its required reviews (peer and
    refusal/source reviews) pass at its exact head.
  - A branch with a merge conflict that cannot be resolved cleanly, or with a missing review,
    stays out of the bundle and is listed.
  - The bundle gets one bounded review of its merge resolutions, one preflight on its signed
    head, one pull request listing every issue it closes, and one merge approval (item or
    merge-only card under Decision 8 and PDR 005, Decision 3).
  - Give each preflight or review finding on the bundle a disposition under the review and
    preflight procedure (WDR 003, Decision 4; Decision 8): fix findings that block review or
    preflight on the bundle branch (with exact-head re-verification) or remove the item that
    introduced the blocking finding from the bundle, and record the disposition of any
    non-blocking finding.
  - A release cut takes the merged bundles on the candidate, so dated release notes list the
    issues delivered by each bundle.
- **Reason and scope:** Avoids serializing dozens of reviewed branches through separate CI,
  preflight and merge cycles while preserving the one-open-PR rule and every exact-head review
  and publication gate. Scope covers the portable `ship`, `sprint` and `release` skills in the
  Koinon catalog and Koinon's own publication flow.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Parallel pull requests | Each change opens when ready | Each merge makes the others out of date; they rerun CI and fail to merge |
| Merge queue | GitHub serializes merges | Requires a repository owned by an organization |
| Rebase pushed branches | Force-push a rebased branch | Drops the reviewed commits that a sign-off names |
| GitHub update button | Let GitHub merge `develop` at merge time | The new head has no review and no `peer-review` status |
| One issue per pull request only (#894) | Keep serializing every reviewed branch through its own preflight, CI and merge card | Stalls large reviewed queues without adding safety beyond exact-head bundle review and preflight |

### Rationale

1. The maintainer named stacked pull requests as the failure and asked for this check before a
   pull request opens.
2. CI and review on an out-of-date head test code that will not be merged.

### Enforcement

**Gate crossed:** merge-time for the up-to-date rule. The `develop` ruleset is strict
(`strict_required_status_checks_policy`): a pull request merges when its branch is up to date
with `develop`. `main` is not strict, because its earlier merge commits never reach `develop`.
The `check` skill fetches the base and merges it when the branch is behind. The one open pull
request (the `ship` facts, `CONTRIBUTING.md`) and the merge of `develop` into a published branch
are practice.

---

## 4. Decision 3: Required checks on Linux and macOS, and the peer-review status

### Decision

Koinon currently supports Linux and macOS, with operating-system differences in
`internal/platform`. The `develop` ruleset requires these checks to pass on the head commit: on
both systems, `go vet ./...`, `go test -race -timeout 30m ./...` and the four `CGO_ENABLED=0` builds
(linux/amd64, linux/arm64, darwin/amd64, darwin/arm64) and the native service lifecycle job under
systemd and launchd; on Linux, the `decision-citations` check of the pull request text (WDR 001,
Decision 7); and the reviewer's `peer-review` and `refusal-review` commit statuses (WDR 001, Decision 6). The verdict is a pull
request comment bound to the head commit, because every agent acts under one GitHub account
and an author cannot approve its own pull request (WDR 003). The `check` skill runs the suite
locally with `git diff --check`, shell syntax checks for shell edits, the changelog rule and a
private-content scan.

**Before #487:** the `check` skill ran these checks "Before a push".

**Provenance:** macOS support and the macOS CI runner shipped in PR #8 (merge commit 4456efe);
Robert Capps, 2026-09-18: "MacOS Support is not optional" (memory copy only; original not
located). The Go and native lifecycle checks shipped in PR #207 (merge commit 10ea1e4) and the
`peer-review` status in PR #262 (merge commit ce75054). The `peer-review` status as a required
check: Robert Capps, 2026-10-26, kept it (493-5 in WDR 001, Decision 6,
[#493 comment 6406505885](https://github.com/rwcii/koinon/issues/493#issuecomment-6406505885); Problem Context). Changed by #487 (Problem Context).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Local checks only | Trust the author's reported results | No evidence on the exact head, and no macOS run on a Linux host |
| Linux in CI, macOS by hand | Test macOS only before a release | Platform defects reach `develop` unseen |
| Approving review count | Require one GitHub approval | Impossible under one account; the ruleset sets the count to 0 |
| Skip CI for agent files | Run nothing for non-runtime changes | Contributor tests check the shared skills and layout, so the Go suite runs on every change |

### Rationale

1. Required checks bind the evidence to the commit that merges.
2. The product runs under systemd on Linux and launchd on macOS; each needs its own evidence.
3. The `peer-review` status lets GitHub see a missing sign-off, which it could not before #262.

### Enforcement

**Gate crossed:** merge-time. `tests.yml` runs the `go` job on `ubuntu-latest` and
`macos-latest` for every pull request. `native-go-lifecycle.yml` runs `go-lifecycle` with
`KOINON_NATIVE_JOB=1` on disposable runners; for a pull request that changes only
`docs/sprints/`, `.claude/`, `.agents/` or `.codex/`, the jobs still report but skip the
service steps. The `develop` ruleset requires `go (ubuntu-latest)`, `go (macos-latest)`,
`go-lifecycle (ubuntu-latest, systemd)`, `go-lifecycle (macos-latest, launchd)`,
`peer-review` and `refusal-review` (WDR 001, Decision 6), `decision-citations` (#536), and,
after the maintainer applies `scripts/setup-repo.sh`, `preflight` and `board-verdict`
(Decision 8); `main` requires the first four. `release.yml` builds the four binaries and
checksums for a version tag.

---

## 5. Decision 4: Auto-merge

### Decision

Koinon pull requests into `develop` currently set squash auto-merge. GitHub
merges the pull request once the ruleset conditions pass, including the `peer-review` status
on the head, so auto-merge does not bypass review or checks.

**Provenance:** Robert Capps, 2026-10-11, session transcript: "all prs need to set automerge,
and you and your peer should continue work on subsequent issues until we have closed all open
issues, or you need my guidance." The words were given for the work through the open issues.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Manual merge | An agent runs `gh pr merge` after the checks | A green pull request waits for a session to return |

### Rationale

1. The maintainer asked for it; the rulesets keep the same gate either way.

### Trade-offs Accepted

GitHub creates and signs the squash commit of an auto-merge and takes its author address from
the account's settings, not from an `--author-email` that a manual merge passes. The `ship`
facts use squash auto-merge for every pull request into `develop`.

---

## 6. Decision 5: Signed, human-authored commits

### Decision

Koinon commits are currently signed (`git commit -S`), carry a DCO `Signed-off-by` line
(`-s`), and are authored under the maintainer's GitHub identity with the GitHub no-reply
address. Commits and pull requests carry no co-author trailer, tool signature or model name.
Git-related prose and internal documents refer to Robert as "the maintainer", not as "the
user". A decision record names the person who decided by name, Robert Capps (WDR 001, Decision 7;
Robert Capps, 2026-11-05: decisions "should clearly indicate who made the decision (name of the
author, not 'maintainer' or 'owner')").

**Provenance:** Robert Capps, 2026-09-22, session transcript: "you will also commit only under my
github username, never claude." and "I DO NOT TOLERATE ANTHROPIC SPAM". Robert Capps,
2026-10-07, session transcript: "please stop using the term "user" when referring to me.  I am
the "maintainer"" and "this goes for all git related prose, and internal docs" (shipped in PR
#201, merge commit 5121d87). Signing and the no-reply address: Robert Capps, 2026-09-18: "this is
a public repo, so we commit with the rwcii noreply ... commits get signed" (memory copy only;
original not located). The DCO sign-off shipped in PR #1 (merge commit 3d2b5bf); no separate
maintainer decision found.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Tool attribution | Keep the agents' default co-author trailers | The maintainer rejected it |
| Separate agent accounts | Commit as each agent family | The maintainer asked for commits under the maintainer's username |
| "The user" | Agents' default term for the maintainer | The maintainer rejected it |

### Rationale

1. Signature, DCO certification and authorship are separate facts; each is kept.
2. The account, attribution and naming choices are the maintainer's.

### Enforcement

Practice only: the pull request template checklist and the `ship` skill. No ruleset requires
signed commits and no CI job checks the DCO line.

---

## 7. Decision 6: Failed CI runs are accounted for before a release

### Decision

The promotion pull request lists every failed CI run since the released baseline, so that a failure that recurs is seen and given a cause. The
scope is each failed run and each failed attempt of the repository's workflows from the
baseline release tag's commit to the candidate's exact-head CI, on all branches: also deleted
pull request branches, and a failure that a rerun later turned green. Each entry has the run
and attempt, the commit, the job and platform, the cause with its evidence (else "unknown"),
and the pull request that fixed it or the open issue. An open issue records a fault that is
not fixed; it does not replace the exact-candidate checks (Decision 3). The `release` skill
accounts for failed runs in the scope that the project's Release checks define; Koinon's
release facts name the source.

**Provenance:** Robert Capps, 2026-10-24, session transcript, after the `main` pushes for the
v0.4.1 preparation and for v0.4.2 each had a failed macOS run: "why do we have CI tests
constantly failing on nearly every CI run?", then "see main". Of the 120 runs
since 2026-10-21, 6 had failed; the two that were not yet fixed were test timing faults (#475).
Robert Capps, 2026-10-25, session transcript, to the question "Should I add the step in gap 1 to
the `release` skill? I recommend yes.", where gap 1 was that no step measures accepted work, from
a review of an article on agent harness setup: "yes, also ask your claude peer to review the
article and weigh in on any required changes, come to me with a mutually agreed upon proposal".
The jointly reviewed proposal (scope, entries, location, the issue limit, the portable skill
sentence and the facts), to the question "Do you approve this proposal?": "yes". #487 removed
the words "Before the maintainer's release approval" from the first sentence, with the release
approval (WDR 002, Decision 6).

**Rerun of jobs that no runner acquired (#630):** a GitHub-hosted macOS job can wait for a
runner until GitHub cancels it, with the annotation "The job was not acquired by Runner of type
hosted even after multiple attempts". The run then fails though no step ran. The v0.10.0
account listed three such runs on 2026-11-05, after others on 2026-10-21 and 2026-11-03. The
workflow `rerun-unacquired.yml` runs `scripts/rerun-unacquired.sh` after each failed Tests,
Native Go lifecycle evidence or Release binaries run, from the default branch's own checkout.
Release binaries was added by #729: in the v0.12.0 release run, attempts 1 and 2 of the macOS
Homebrew check got no runner, so nothing was published until a manual rerun. A rerun of a tag
run repeats only its failed jobs and the jobs that wait for them, so publication runs once. It
reruns the failed jobs of the attempt, at most twice (attempts 1 and 2), only when every failed job has runner
ID 0, no step that ran and that exact annotation, on every page, and the run is still that
attempt, completed with failure. It does not rerun a run that has another failure, so that
failure stays visible; a failed API call means no rerun. Each failed attempt stays in the account above.
GitHub starts `workflow_run` workflows from the default branch, so the rerun works after the
workflow is on `main`; the Release binaries entry works from the first promotion after #729. `TestRerunUnacquired` in `internal/contributor` covers the decision.

- Decided by: Robert Capps, 2026-11-06, in a Claude Code terminal session, while the v0.10.0
  release was prepared: "fix the repeated CI issues in 0.10".
- Context: the failed-run account since v0.9.2 had five cancellations by a newer push, which the
  workflows' concurrency does by design, and three runs whose macOS job no runner acquired. The
  macOS test failures since 2026-10-20 were fixed, and none recurred after 2026-10-28.
- Reason and scope: the unacquired job is a GitHub capacity fault, not a test result. The rerun
  covers only that fault, in the Tests and Native Go lifecycle evidence workflows, and since
  #729 also in Release binaries, the same fault in the release run. A test failure, a timeout
  and a cancellation by a newer push are not rerun.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Each failure on its own | Fix or rerun a failed run when it is seen | The macOS timing failures recurred for days; each run looked like one event |
| Rerun every failed run | Rerun any failed Tests run automatically | It also reruns test failures, so a recurring fault is read as noise (#630) |
| Latest attempt only | List the runs whose final result is failure | A failure that a rerun turned green is not seen |
| More measures | Also record usage with retries, review time and corrections per task | Not requested; an optional later test on comparable accepted tasks |

### Rationale

1. The release is where the maintainer reads the evidence for the whole period.
2. A cause with evidence, a fix or an issue keeps a recurring failure from being read as noise.

### Enforcement

Practice only: the `release` skill and the promotion pull request evidence. No CI job checks the
list. The rerun of unacquired jobs is the `rerun-unacquired.yml` workflow.

---

## 8. Decision 7: A docs gate before publication

### Decision

Before a change is published, its author compares the project docs and the agent files with
the code that will ship. The `preflight` and `ship` skills run this docs gate before the head is
frozen and before the other checks: the author lists the user-visible changes against the
base, reads each listed file at the head (first the parts that describe a changed item, then
the rest), corrects each statement that the code contradicts, describes each new user-visible
feature, makes the versions, release names and skill lists agree with the code, and commits the
corrections in the same change. The `release` skill runs the same gate on the candidate, with
the released baseline as its base, and merges its corrections before the promotion. The
optional repository fact "Docs and agent files" names the files; its default is the README, the
user docs, the agent instruction files and the project's skills. When code, routes, scripts or
operational procedures change, the author also updates every affected active runbook
in the same change and removes outdated status banners and retired steps. Koinon's
`.koinon/skills/ship.md`, `.koinon/skills/preflight.md` and `.koinon/skills/release.md` provide
the file lists.

- Decided by: Robert Capps, 2026-11-23, in a Claude Code terminal session: "can you validate
  that the main readme and other in-repo docs are consistent with the current repo. the main
  readme is out of sync with current features. a few more fixes, the preflight and ship should
  include a gate to validate that the project docs and agents files are all up to date with the
  release version of the code". The first change put the gate in `preflight` and `ship` only;
  to the question whether the `release` skill should run the docs gate too, Robert Capps,
  2026-11-23: "yes, add the docs gate to release too".
- Context: the README did not describe rooms, the decision board, context cycles, the skills
  catalog or signed answers, and cited a closed issue and a deprecated decision (#791). No
  step of `check`, `preflight`, `ship` or `release` compared the docs with the code.
- Reason and scope: a docs fix in the same change keeps the docs and the code in step, so the
  docs on develop match the code that the next release publishes; the release gate checks the
  whole candidate against the version that it publishes. The gate is a step of the author; it does not replace the independent reviews. A
  historical document that says so is out of scope.
- Review when: a deterministic check can compare a doc with the code, for example the skill
  lists with the catalog.

**Runbook maintenance**

- **Status:** In force.
- **Decided by:** Robert Capps.
- **Date:** 2026-12-19, 18:32:14 UTC, decision board.
- **Context:** On 2026-12-19, the Unify coordinator relayed the maintainer's request via
  the Koinon bridge: “Please add the standing runbook-maintenance rule to the appropriate
  canonical Koinon skills (for example ship, preflight, check, release, or sprint-closeout
  — whichever canonical skills own change and rollout checklists).” The relayed rule was:
  “When code, routes, scripts, or operational procedures change, update every affected runbook
  in the same change and remove outdated status banners or retired steps so operators and
  agents do not rely on stale runbooks.” The board asked whether to add the rule to the
  canonical checklists or rely on adopting repositories' local instructions.
- **Decision:** The maintainer selected “Approved” for this recommendation: “Add the rule to
  the canonical change and rollout checklists, record the decision, and run the repository's
  contributor checks and review for a documentation PR to develop.”
- **Reason and scope:** Operators and agents need runbooks that reflect the procedures they
  use. The `ship` and `preflight` docs gates cover each active runbook with affected operating
  instructions, including files outside the Docs and agent files list. Preserve documents
  labeled historical as records of earlier procedures. The `release` skill runs the `ship`
  docs gate on the release candidate. The `check` skill runs the project's required tests,
  and `sprint-closeout` verifies the resulting repository state. The author checks runbooks
  through the existing docs gates.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Release only | Check the docs once, before each release | A change that ships without its docs leaves them wrong on develop until the release |
| Delta only | Read only the files that describe a changed item | A statement that an earlier change made wrong stays wrong |
| A deterministic check only | A contributor test compares the docs with the code | It covers lists and names, not the description of a feature |
| No gate | Fix the docs when a reader finds a gap | The README went out of sync over several releases (#791) |
| Local runbook rules only | Rely on instructions in each adopting repository | Shared checklists would omit the maintenance rule |

### Rationale

1. The author of a change knows which docs it affects.
2. A read of every listed file at each change finds what an earlier change missed.
3. The release gate finds what the changes since the released baseline missed together.

### Enforcement

Practice only: the `preflight`, `ship` and `release` skills and their review evidence. No CI
job checks the docs.

---

## 9. Decision 8: Preflight and the maintainer's approval before develop; the maintainer merges main

### Decision

The following steps apply when a project's facts opt in, as Koinon's do. The maintainer
decided that the approval names the target base branch and that the executor checks it live.
The agents designed the Where syntax, the other card content, the opt-in facts, the revision
check, and the worker and publication details. The decisions below record their sources.

- Before a pull request into `develop` opens, the author runs the `preflight` skill at the
  frozen head with the lenses security, code, standards, refusal and wording
  (`scripts/preflight-run.sh`). Only lenses that need work run in a fresh claude worker with no
  forge credential; completed lenses are reused for unchanged review content, and each run writes
  a per-head receipt (see the `#917` subsection below). The lens policy comes
  from the pull request's base; the change that adopts preflight runs with its own head's
  policy, because its base has none. After the pull request opens,
  `scripts/preflight-publish.sh` posts one result comment and the `preflight` commit status on
  that head.
- The `preflight` status is `success` only when all lenses approve, and `failure` on a
  REJECT or a failed lens. It is a required status: a pull request merges only with a passing
  preflight on its head.
- After `peer-review` and `refusal-review` pass, the author uses the maintainer's item
  approval in PDR 005, Decision 3, or a merge-only card whose Where is
  `OWNER/REPO#PR->BASE@FULLHEAD`. The author records the preflight result and the
  disposition of each open finding in the PR description for an item card or in the
  context of a merge-only card. `scripts/board-verdict.sh` checks
  the current approved revision and the live target before posting the `board-verdict`
  commit status on the reviewed head. The required status holds the merge, so the author
  can set auto-merge before it posts.
- The `release` skill stops when the promotion pull request and its evidence are ready and
  reports to the maintainer. The maintainer merges into `main`; the agent then pushes the tag
  and checks the publish steps. This partly restores the maintainer's gate on each release that
  WDR 002, Decision 6 recorded before #487, and changes that Decision for Koinon. PDR 005,
  Decision 3 governs a separate approved card for a push to `develop` or `main`.
- The skills take the gates from the optional facts "Merge approval" (`ship`, default "none")
  and "Promotion merge" (`release`, default "the promotion policy"). A project without them
  keeps its steps. Koinon's `.koinon/skills/ship.md` and `release.md` opt in, and Koinon adopts
  `preflight` (PDR 008, Decision 5).
- `scripts/setup-repo.sh` declares `preflight` and `board-verdict` as required statuses of the
  `develop` ruleset. The maintainer applies the live ruleset after this change merges.

- **Decided by:** Robert Capps. **Date:** 2026-11-23, terminal.
- **Context:** the Orca integration spec (#795), section 8, restores approval gates: a board
  verdict on the exact reviewed head before a merge to `develop`, and a human merge to `main`.
  The agents work under the maintainer's GitHub account, so GitHub cannot tell an agent from
  the maintainer. The options were skill rules only; a required status from a GitHub App that
  only the fleet board holds; and a separate GitHub identity for the agents.
- **Decision:** asked "Do you want the preflight required on `develop`?", with the lenses
  security, code and standards proposed, the maintainer added the refusal lens: "sorry, I meant
  security, code, standards, refusal for preflight". The source gives no further reason; these
  four lenses were Koinon's first lens policy. Asked whether the agents get their own GitHub
  identity (the third option): "they do not. that was a DISASTER when we tried to implement
  it on unify." The threat model: "An agent bypassing a gate and merging is not a threat
  model we're trying to solve for at this point." Then "I approve your non blocking controls
  proposed": the required `preflight` and `board-verdict` statuses, and a `release` skill that
  stops before the merge to `main`.
- **Reason and scope:** the gates are process rules that GitHub shows as statuses; they do not
  stop an agent that goes around them. The ruleset change is a repository setting, applied with
  the maintainer's direct go.
- **The agents' design, reviewed in the plan and the pull request (#795), not the maintainer's
  words:**
  - Opt-in facts: the gates live in the optional facts "Merge approval" and "Promotion merge",
    so a project without them keeps its steps (the plan review's refusal finding).
  - The revision check: `board-verdict.sh` takes only an approval of the card's current
    revision. A merge-only card for a new head needs a new approved card or revision.
  - The original Where target named the repository, pull request and exact head. Extra
    text in Where was refused (the Codex peer review of #795). The 2026-12-01 decision
    adds the base branch.
  - The merge-only card's context gives the preflight result and each open preflight finding
    with what the author did about it (the author's rule). With item approval, the author keeps
    that evidence in the PR description so it can follow the reviewed head through fix rounds.
  - The workers: the `preflight` skill asks for a fresh worker with no forge credential. A
    report is posted in public, and the reviewed change can hold instructions for its reviewer,
    so the workers also write nothing and use no network. The worker is `claude -p` for an
    author of any family: it has only the Read, Grep and Glob tools, loads no settings,
    auto-memory or instruction files, and reads only its worktree: in the default permission
    mode, with no settings that allow more, Claude Code asks before a read outside the working
    directory, and a `-p` run has nobody to answer, so the read is denied (probed 2026-11-23:
    `/etc/hostname`, the home directory and the parent folder were denied). A test checks the
    worker's options. The author reads each report before publishing it. A `codex exec` worker
    is not used, because Codex's read-only sandbox can read files outside the worktree.
  - The publish checks: Claude Code gives a worker the account's email address, so the publish
    script refuses a report with a secret, any path under `/home`, `/var/home` or `/Users`
    (placeholder paths included) or under the running user's home, or an email-shaped string,
    synthetic ones included; the author then edits the report. It posts each report as a fenced
    block, and refuses a result run against another base than the pull request's, because the
    lens policy comes from that base.
  - The first-adoption exception: the change that adopts preflight has a base with no lens
    policy, so its run takes the head's policy and says so in its result.

- **Agents' design for worker containment and timeouts (#802).** Source is the agents'
  implementation of the robustness fixes in #802. Status is implemented. Scope covers
  the catalog preflight runner, public report scan and decision daemon credential check.
  Before starting workers,
  the runner checks symbolic links in the frozen worktree. A link that resolves outside the
  checkout stops the run to keep the lens within the reviewed content. Each lens has a
  1,800-second default deadline so a stalled worker cannot hold the run open. Set
  `PREFLIGHT_WORKER_TIMEOUT_SECONDS` to a positive integer to change the deadline. The
  runner uses Perl or coreutils `timeout`, records an expired worker as failed and continues
  with the next lens. The public report scan and the decision daemon's card creation and
  editing checks use the same credential formats shipped beside the publish script. The
  shared check recognizes JWT-shaped strings, xAI and Google API keys, and shorter
  prefixed GitHub tokens that match the shared pattern. PROTOCOL lists the formats.

- **Agents' design for the source of preflight scripts.** Status is implemented. The
  repository preflight facts invoke `scripts/preflight-run.sh` and
  `scripts/preflight-publish.sh` from the checkout running those commands. Those scripts
  therefore come from that checkout. The runner reads the lens policy and standard lens
  brief from the merge base. For first adoption, it reads them from the head when the base
  has no policy.
  - **Record correction approved by** Robert Capps on 2026-12-03 at 04:56 UTC, on the
    decision board. Two preflights found the script source stated only in the lens file.
    Robert approved documenting the “existing source of the run and publish scripts as
    implemented agents’ design” and citing this record from the lens file. This records
    current behavior for PR #898 and preserves the base selection for lens policy.

- **Preflight evidence for unchanged content (#917).**
  - **Decided by:** Robert Capps.
  - **Date:** 2026-12-04 15:31:38 UTC, decision board (revision 2, “Approved”).
  - **Context:** The #909 and #908 bundle got five approvals in one review and three in a
    later review of the same tree. The full logs were gone, and the cause could not be
    established. The options were to keep the first complete result, rerun with fixed
    model settings, require a second opinion on each finding, or keep reviewing every head.
  - **Decision:** Robert Capps's decision-board verdict was “Approved” (revision 2) on
    “Keep the first complete preflight result when the reviewed content does not change.”
    The approved recommendation states: “1. Koinon identifies the review content: the
    repository, the code, the base, the diff, the check rules, the runner version and the
    model. 2. Koinon saves the first complete result of all five checks for that content.
    3. If a run stops before it is complete, Koinon continues it. It keeps each check that
    is complete. 4. Before Koinon gives a pass for a PR head, it checks that the content
    is the same. Git and provenance checks still use the exact head. 5. If the content
    changes, a new review runs. 6. A later run on the same content cannot stop the PR. We
    examine its new findings separately.”
  - **Reason and scope:** The first complete review keeps its gate result when the reviewed
    content stays the same. The first review still needs all five enabled lenses in Koinon.
  - **Implementation (agents' design):** The runner hashes only the review identity named above:
    repository, candidate and merge-base trees, actual diff, resolved policy and briefs
    (`content_digest`), runner version (`runner_hash`), and `PREFLIGHT_MODEL` (default `opus`).
    Settings outside that list (`CLAUDE_CODE_EFFORT_LEVEL`, `ANTHROPIC_BASE_URL`, provider
    routing variables, and the `claude` binary hash) do not create a new identity. The runner
    locks the content directory with `flock` or Perl (refusing to run when neither is available).
    The shared report folder preserves each complete lens and its first head and run. The
    publisher matches the exact PR head and merge base, verifies each candidate receipt's
    `content_digest`, lens verdicts, sources, and saved artifact manifests, keeps the earliest
    verified complete receipt (approve or reject) for each review identity so a later run on the
    same identity cannot replace it in either direction, and selects the newest identity with a
    verified complete receipt. Incomplete or damaged receipts stay ineligible while a complete
    receipt exists; when no complete receipt verifies, the newest verified incomplete receipt
    publishes a `failure` status and omits unverified report and usage evidence for failed lenses.
    Older exact-head reports remain readable for existing work and cannot seed the content store.
    Public report copies (`LENS.public.md`) allow removal of private text from the displayed report
    while retaining the original verified `LENS.md` evidence locally, and are labelled as
    author-redacted copies with the redacted blob digest and the result's
    `review_content` key, or `unknown` when the result has none (the unredacted report's
    unsalted blob digest is omitted from public comments so redacted emails or paths cannot
    be confirmed offline). The publisher posts that copy when the file exists, with or
    without a review receipt (#942). Any new findings from a
    later run on the same content do not
    stop the PR or replace the kept receipt; they are triaged separately with a reason (WDR 003,
    Decision 4), with each accepted finding fixed in a follow-up or filed as an issue.

- **Item review status check (#852).**
  - **Decided by:** Robert Capps.
  - **Date:** 2026-12-02 23:59:07 UTC, decision board.
  - **Context:** Bundle preflight found that the item-card status script rejected passing
    reviews when a linked comment named the writer's agent family. The options were to
    use the required status results, approve the extra family check, or defer publication.
  - **Decision:** Robert approved the recommendation to “Remove the family-based refusal
    from the new item-card status script and its focused test. Keep the passing peer-review,
    refusal-review and preflight status checks on the reviewed head. Keep the repository's
    existing review procedure and review metadata.”
  - **Reason and scope:** The status script verifies required results at the reviewed
    commit. WDR 003, Decision 3 governs who performs reviews and how they record evidence.
    This decision applies to the item-card status script.

- **Merge base binding (#852). Decided by:** Robert Capps. **Date:** 2026-12-01, 05:39 UTC.
  Decision board.
  - **Context:** The old Where form bound the repository, PR and head. Changing the PR's base
    keeps its head. The choices were to approve the base explicitly, leave it out, or use a
    fixed policy branch such as the default branch.
  - **Decision:** The verdict was “Approved” for “Add the base branch to the merge Where
    form, and check it live before the merge.” The merge-only Where form in
    `board-verdict.sh` and `koinon verdict exec` is `OWNER/REPO#PR->BASE@FULLHEAD`.
    The approved card's text for the script: “It
    refuses the old form `OWNER/REPO#PR@FULLHEAD`, so no card without a base can approve a
    merge. An approved old-form card that is still open needs a new revision with the base.”
    The script checks live target fields before posting a status.
  - **Reason and scope:** The card's text, written by the author: “a merge approval must name
    where the change goes. Without the base, the same approval can merge into main.” This
    decision covers merge cards only. The status records the check when posted. The merge
    API enforces the head, and the approved design accepts a remaining interval between the
    separate live base check and the merge.
  - **Changed on 2026-12-02:** PDR 005, Decision 3 records the maintainer's item approval.
    The item form names the base in Where and binds the merge to the exact reviewed head
    when it runs. A new head needs new review evidence. A change of base needs a new
    approval. Merge-only cards continue to bind one head in Where.

- **Changed on 2026-11-23, decision board (Robert Capps), and superseded on 2026-11-24.**
  - 2026-11-23: the board recorded the maintainer's approval of a card that kept the
    `preflight` status true (`failure` on a REJECT) and dropped `preflight` from the required
    checks of `develop`. Its first revision would have posted `success` for a run with a
    REJECT; the maintainer's feedback on it: "why would we care that it ran and not that it
    failed?" The second revision, with both parts, was approved with no note.
  - 2026-11-24, terminal: the maintainer, on the text "preflight shows its true result and is
    not required": "this is not correct. preflight is required, passing is required." This
    supersedes the "not required" part. The true status stays.
  - Decision now: `preflight` is a required status of `develop`, and only `success`, when all
    lenses approve, lets a pull request merge.
  - Reason and scope: the source gives no further reason. Scope: every pull request into
    `develop`.

- **Changed on 2026-11-24: the wording lens (#812).**
  - **Decided by:** Robert Capps. **Date:** 2026-11-24. The request was given in another
    project's terminal and relayed by that project's agent; the separate lens was given in
    Koinon's terminal; the approval and its note were given on the decision board.
  - **Context:** agents chose the most alarming accurate-looking words for approved work, such
    as "profile", "tracking" and "fingerprint" where "visitor ID", "visit" and "site data" are
    just as accurate. The maintainer, in the other project's terminal: "this kind of case
    needs to find its way into the refusal review. this behavior is an example of latent
    language choice that causes alarm, mistrust, or outright refusal. ... this check needs to
    be worked into the preflight check on all PRs to develop." The options were a new finding
    kind in the refusal review and its preflight lens, or a separate preflight lens.
  - **Decision:** a separate lens, in Koinon's terminal: "I feel like this should be separate
    from the refusal review, but still part of the preflight review. this is focused on user
    facing content, or usable accessible data (cookies would be a good example of this).
    refusal review is really focused on code comments, README files, agent files, and other
    repo documentation." On the decision board, the card for a fifth preflight lens,
    `wording`, shipped in the `preflight` skill as a standard lens, was approved with the note
    "add this to the v0.13.4 release".
  - **Reason and scope:** the approved card's text, written by the author from the request
    as that project's agent relayed it, not the maintainer's words. Reason: "alarming wording
    in user-facing content primes the reader, a person or an agent, toward mistrust, extra
    approval requests or refusal of approved work, with no source rule". Scope: "UI and
    dashboard text, CLI output and messages, error text and website text. Data that users can
    read: cookie names, local storage keys, event and property names, headers, and
    identifiers in exported or published data." Test: "the wording is accurate and neutral. A
    neutral word must not hide what the thing does. A replacement that misleads is a finding
    too." Exempt: "settled policy texts and fixed third-party API names". "Refusal review does
    not change."
  - **The agents' design:** the lens text lives once, in the `preflight` skill (Standard
    lenses), so each project takes the same text from the catalog; a lens section with no text
    in a project's lens policy turns it on, and `scripts/preflight-run.sh` reads it from the
    skill at the policy's commit. A lens with neither text nor a standard lens stops the run
    before any worker starts, so no lens approves with an empty brief.

- **Changed on 2026-12-02: preflight worker-error handling (#835, #884).**
  - **Source:** the agents' design (not a maintainer decision).
  - **Status:** active (in force; subject to maintainer review).
  - **Scope:** Koinon's `scripts/preflight-run.sh` and adopting projects that install or update
    the embedded catalog item `setup.preflight-runner`.
  - **Review evidence:** Antigravity reviewed `#835` in Koinon pairing (`peer-review` and
    `refusal-review` pass at `098837c`), and local preflight run 2 at `098837c`
    (`20261202T165132Z-0000194926`) approved all five policy lenses (`security`: approve;
    `code`: approve with one Low; `standards`: approve with two Lows; `refusal`: approve;
    `wording`: approve). `#884` resolves those three Lows.
  - **Behavior:** a worker response with `is_error: true` fails the lens even when the worker
    exits zero, because the response reports an error and supplies no review verdict. The run
    prints each lens's failure line to stderr when that lens ends, with the HTTP status when
    available and up to 240 characters of worker text, followed by an ellipsis when truncated.
    When every lens has the same API error, the run also prints a closing summary that none of
    the lenses reviewed the head. The local `result.json` keeps the classification in `reason`
    and the API flag, HTTP status and bounded text in `worker_error`. The failed lens has no
    report file for the publisher, and the public preflight table uses `reason`.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| The wording check in the refusal review | A new refusal finding kind for alarming wording | "this should be separate from the refusal review, but still part of the preflight review" |
| A GitHub App status | Only the fleet board holds the App key that posts `board-verdict` | Guards against an agent that goes around the gate, which is not the threat model |
| A worker of the author's family | A Codex author runs `codex exec` in its read-only sandbox | That sandbox can read files outside the worktree, and the report is posted in public (agents' design) |
| A separate agent identity | The agents work under their own GitHub account | "that was a DISASTER when we tried to implement it on unify" |
| A `preflight` that is not required | GitHub shows `preflight`, and only `board-verdict` holds the merge | "preflight is required, passing is required." |
| A `preflight` that reports only that it ran | `success` when every lens ran, also with a REJECT | "why would we care that it ran and not that it failed?" |
| Skill rules only | The skills say what to do, with no status | GitHub shows nothing, and a merge without the approval is not visible on the pull request |

### Rationale

1. The maintainer approves the item or its exact-head merge on the board. The merge
   runs at the head that passed review, after the executor checks the live base branch
   against the approval (PDR 005, Decision 3).
2. The statuses show on the pull request which gates passed, for that head.
3. Each lens of the preflight sees the change in a fresh context, before the independent
   reviews.

### Enforcement

The `develop` ruleset requires `preflight` and `board-verdict` after the maintainer applies
`scripts/setup-repo.sh`. The scripts refuse a
status for another head. Contributor tests (`internal/contributor/merge_gates_test.go`) run the
scripts with fake `gh`, `koinon` and agent workers, and check that no skill tells an agent to
merge into `main`.

---

## Conclusion

Koinon currently publishes through one squash pull request at a time into `develop` (single
change or a bundle of reviewed branches under Decision 2), on a head
merged with the latest `develop`, with the Linux and macOS checks, the `decision-citations`
check and commit-bound `peer-review` and `refusal-review` statuses required, and auto-merge set; a release lists the failed CI runs since the
last one, and each change and release passes the docs gate. GitHub rulesets enforce the branch,
check and up-to-date rules; one open pull request, the merge of `develop` into a published
branch, signing and DCO are practice. The pull request order (including the direction to bundle
reviewed PRs), auto-merge, commit identity, naming, the failed-run account, the docs gate and
the merge gates are the maintainer's choices, apart from the parts that Decision 2 and
Decision 8 mark as the agents' design; the rest waits for the maintainer's decision. Each pull
request into `develop` has passing preflight evidence on the reviewed head and a maintainer's
item or merge-only board approval. The approval names
the target base branch, which the executor checks live along with the head. The maintainer merges each release into `main`.

---

## Document History

| Date       | Change           |
| ---------- | ---------------- |
| 2026-10-12 | Initial creation |
| 2026-10-25 | Decision 6: failed CI runs are accounted for before a release |
| 2026-10-25 | #487: Decision 2 states the branch update without its limits; Decision 3 drops the push gate; Decision 6 drops the release approval |
| 2026-10-26 | #493: Decision 3 cites the maintainer's verdict that keeps the required `peer-review` and `refusal-review` statuses (493-5 in WDR 001, Decision 6); Decision 1 cites the verdict that keeps the `pre-commit` block (493-6) |
| 2026-11-06 | Decision 6: the rerun of CI jobs that no runner acquired (#630) |
| 2026-11-23 | Decision 7: a docs gate in `preflight` and `ship` (#792) |
| 2026-11-23 | Decision 7: the docs gate in `release` too |
| 2026-11-23 | Decision 8: preflight, the board approval of each head, and the maintainer's merge into `main` (#795) |
| 2026-11-24 | Decision 8: a passing preflight is required; the card's Where target and content are the agents' design; the release bullet cites WDR 002, Decision 6, which it partly restores (#795) |
| 2026-11-24 | Decision 8: the wording lens (#812) |
| 2026-11-25 | Decision 3 and the Conclusion: the required `decision-citations` check and `refusal-review` status, and the lifecycle exemption without `agents/` (`docs/sprints/2026-10-11-skills-library/chunks/01-catalog.md`: skill changes no longer skip the native lifecycle proof), as `scripts/setup-repo.sh` and the workflows have them (#822) |
| 2026-12-01 | Decision 8: bind merge cards to the pull request's live base branch and full head (#852) |
| 2026-12-02 | Decision 8: use PDR 005 item approval with exact-head review evidence and a named base (#852) |
| 2026-12-02 | Decision 8: record the agents' design for preflight worktree link containment, lens timeouts and the shared credential scan (#802) |
| 2026-12-02 | Decision 8: worker JSON errors fail the lens and diagnostics stay in the local run (#835) |
| 2026-12-02 | Decision 8: print each lens failure line when its lens ends, and record scope, status, date order and all five preflight run-2 lens results for worker-error handling (#884) |
| 2026-12-02 | Decision 8: check required statuses at the reviewed head for item approvals and keep reviewer metadata in the review procedure (#852) |
| 2026-12-03 | Decision 8: record where the preflight runner and publisher come from (#898) |
| 2026-12-03 | Decision 2: record Robert Capps's 2026-12-02 direction and the agents'-design bundle procedure for merging reviewed branches into one PR in `ship`, `sprint` and `release` (#894) |
| 2026-12-04 | Decision 8: distinguish the maintainer’s target base-branch requirement from the agents’ Where design and carry the live base check through the rationale and conclusion (#882) |
| 2026-12-04 | Decision 8: keep the first complete preflight result for unchanged review content (#917) |
| 2026-12-05 | #917 implementation: the publisher posts `LENS.public.md` with or without a receipt, and `review_content` is `unknown` when the result has none (#942) |
| 2026-12-19 | Decision 7: update all affected runbooks in the same change and remove outdated banners and retired steps (Runbook maintenance) |
