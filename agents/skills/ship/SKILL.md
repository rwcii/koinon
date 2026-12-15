---
name: ship
description: "Take one change through the adopting project's branch, check, review, PR and merge policy."
---

# Ship

Koinon's procedure source is [WDR 004](https://github.com/rwcii/koinon/blob/develop/docs/engineering/wdr/004-publication-and-verification.md). Invoking this skill or its task authorizes its steps
(WDR 002, Decision 1). Apply them with the adopting project's instructions, and use
`agents/skills/AGENTS.md` when you edit a canonical skill.

Load the Work target, Commit policy, Required checks, Extra checks, PR and merge policy, Merge
approval, and Docs and agent files facts. Work on the
assigned branch in an isolated checkout, and hold the assigned work claim when the project's
runtime supplies one: read its checkpoint before writing, report progress and renew its lease.
Commit under the declared policy, with no automated attribution. Bring the branch current with
its work target, keeping published history. Run the docs gate below, then the check skill and its
required gates. Run the steps of the Extra checks fact at the points that it names. Follow
the project's PR limit, and coordinate the publication turn through the installed runtime.
Record each board decision that the change carries out in the ADR, PDR, WDR or sprint document
that holds the rule, in the form that the verdict read gives: decided by (the person's name),
date, context, decision, reason and scope, and review when. Koinon writes no record file. A
facts file can still hold the retired Decision record heading; Koinon ignores it.
Publish one complete increment; a follow-up goes on its own branch. Freeze the exact head and get
the peer-review verdict and the other review gates that the project declares. When the Merge
approval fact names a board approval, use the approved item card where the project supports it. Its Where takes the form `OWNER/REPO:refs/heads/WORK-BRANCH->BASE` before the pull
request exists or `OWNER/REPO:refs/heads/WORK-BRANCH#PR->BASE` for a known PR. One item approval
covers its scoped work and a merge at the exact reviewed head (PDR 005, Decision 3). A
merge-only card uses `OWNER/REPO#PR->BASE@FULLHEAD` and gives the review evidence. A different
head needs a new approved merge-only card or revision. After the reviews and approval pass,
run the fact's status command for that pull request, head and card. For fixes, carry
forward unchanged review and verify the accepted findings and the behavior they affect; collect
the failures and fix them together. When the adopting project's declared `Extra checks` or
`PR and merge policy` facts enable Koinon fix-loop tracking (WDR 003, Decision 6), record
peer-review and refusal-review outcomes with `koinon fix-loop record` using the work branch's
item key (`source` `peer-review` or `refusal-review`; `verdict` `pass` or `reject` with highest
severity, or `infra_error` on runner failure): at `warn` (round 2 blocked), diagnose the root
cause before round 3; once a third blocking review sets `paused` (round 3+, where the preflight
runner stops before spawning workers), follow the project's declared pause policy and open a
decision card for maintainer-only release (`POST /v1/maintainer/fix-loop-release` or
`/dashboard/attention`), because neither non-terminal passes nor daemon `pr_merged` clears lift
a `paused` item (unpaused streaks clear on a matching/aggregate `pass` or daemon `pr_merged`
into the default or a protected base branch). Merge with exact-head CI and the review gates passed, under
the declared merge policy, with auto-merge when the policy uses it. Read back the merge and
issue states. After the merge, remove each review checkout this item made with `koinon review-worktree remove ID`. Run `git worktree prune` once. Run `git worktree list` and report the count of linked worktrees that remain. A checkout that Git refuses stays, and the report names it. Pass no `--force` (PDR 003, Decision 4). Close the delivered issues, record the evidence and finish the issue's work item;
release it with a checkpoint when a later chunk or another driver has work left. Use the release
skill to publish a release.

## Bundling reviewed branches

Koinon's procedure source for bundling is WDR 004, Decision 2. When multiple reviewed branches
are ready for the same work target, you may bundle them into the single pull request allowed by
the project's PR limit:

1. Create one bundle branch from the latest work target and merge each eligible item branch into
   it. A branch joins the bundle only when the project's required reviews (such as peer and
   refusal or source reviews) pass at its exact head.
2. Leave out any branch that lacks a passing review or has a merge conflict that cannot be
   resolved cleanly, and list the excluded branches with their reasons.
3. Run one bounded review of the bundle's merge resolutions, the docs gate and required checks,
   and one preflight (when the project uses preflight) on the signed bundle head.
4. Give each review or preflight finding a disposition under the project's review and preflight
   procedure: fix findings that block review or preflight on the bundle branch and re-verify
   the new head, or remove the item that has the blocking finding from the bundle, and record
   the disposition of any non-blocking finding.
5. Open one pull request that lists every issue the bundle closes, obtain one merge approval
   under the Merge approval fact, and merge under the declared merge policy.

## Docs gate

Koinon's procedure source for this gate is WDR 004, Decision 7.
Before you freeze the head, compare the files in the Docs and agent files fact with the code at
the head:

1. List the user-visible changes against the base: commands, tools, flags, defaults, limits,
   error codes, routes, paths, versions, features and skills.
2. Read each file in the fact at the head. Check first the parts that describe a changed item,
   then the rest of the file, because a statement can be wrong from an earlier change.
3. Correct each statement that the code at the head contradicts.
4. Describe each new user-visible feature in the file where a reader looks for it.
5. Make the version numbers, release names and skill lists in those files agree with the code
   at the head.
6. Commit the corrections in this change. Name the files that you read and changed in the
   review evidence.

## Repository facts

The project's facts for this skill are local data in the file named below, in the current
worktree: Version 1, Skill, Sources and the headings declared here. An optional heading that
the file leaves out takes its default, and a skill with no required heading works without the
file. When a required fact is missing, derive it from the project's evidence and record it in
the file. The parser reads the file as plain text, up to 64 KiB.

<!-- koinon:repository-facts -->
```json
{
  "version": 1,
  "filename": ".koinon/skills/ship.md",
  "fields": [
    {
      "heading": "Work target",
      "required": true
    },
    {
      "heading": "Commit policy",
      "required": true
    },
    {
      "heading": "Required checks",
      "required": true
    },
    {
      "heading": "PR and merge policy",
      "required": true
    },
    {
      "heading": "Docs and agent files",
      "required": false,
      "default": "the README, the user docs, the agent instruction files such as AGENTS.md and CLAUDE.md, and the project's skills"
    },
    {
      "heading": "Extra checks",
      "required": false,
      "default": "none"
    },
    {
      "heading": "Merge approval",
      "required": false,
      "default": "none"
    }
  ]
}
```
