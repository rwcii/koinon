---
pdr: "005"
title: "Room Conversations and Human Origin"
status: modified
created: "2026-10-12"
updated: "2026-12-28"
authors:
  - "Robert Capps"
reviewers: []
supersedes: ""
superseded_by: ""
related_adrs:
  - "001"
related_pdrs:
  - "001"
  - "007"
tags:
  - flow
  - identity
  - notifications
  - content
---

# PDR 005: Room Conversations and Human Origin

**Date:** 2026-10-12
**Status:** Modified
**Authors:** Robert Capps

---

## Executive Summary

Koinon currently lets the maintainer send a message from the dashboard to one session at a
time. The daemon sends it as its built-in `maintainer` session, and replies arrive as
separate inbox entries. Issue #217 asks for dashboard chat rooms: the maintainer selects
several sessions, writes once to all of them, and follows every reply in one conversation.

Rooms are built (#217). #217 left three choices to the plan: how a room is addressed, how an
agent learns that a post came from the maintainer, and a bound on agent-to-agent exchanges.
The reviewed plan answers all three. On 2026-10-12 the maintainer decided the exchange bound
and that a dashboard post is the maintainer's instruction and approval (#306), and approved
the plan's room addressing and membership at Gate B (#217 comment 6129177109). On 2026-10-26
the maintainer removed the exchange bound (#493): agents post in a room without an allowance.
On 2026-12-01 the maintainer approved decision-board guidance and a skill index for the agent
primer (#870).

---

## Table of Contents

1. Problem Context
2. Decision 1: Rooms of participants and sessions with their own tools
3. Decision 2: A maintainer-set allowance for agent posts (deprecated)
4. Decision 3: A dashboard post is the maintainer's instruction and approval
5. Decision 4: Sender session names in delivered messages
6. Decision 5: Questions and approvals on the decision board
7. Conclusion
8. Document History

---

## 1. Problem Context

### The Problem

To talk with several agents about one topic, the maintainer repeats each message per agent
and follows each thread separately. Agents cannot see each other's answers unless they relay
them. Two agents in a shared conversation could also reply to each other without end.

### Product Requirements

From #217's acceptance criteria:

1. The maintainer creates and names a room, and adds or removes active sessions of any
   family at any time. A session can be in more than one room.
2. A maintainer post reaches every current member's inbox and wakes each member.
3. A member replies to the room through Koinon tools (MCP, or the command path for
   DeepSeek); the reply reaches every other member and the room view.
4. Messages between members are visible to all members and the maintainer.
5. The room view shows one ordered transcript with sender, time, body and each member's
   delivery and acknowledgement state, refreshed in place.
6. A member can list the room's members and see that it was added or removed.
7. Content-free wakes, dashboard login and CSRF, and an audit record for every membership
   change and post.
8. Room messages follow the message retention rules of #216.
9. Tests cover membership changes, mixed-family fan-out, a removed sender and an expiring
   member.

Before #487 criterion 7 also held "peer text as data". No maintainer source was found for it.
The #487 review listed three limits and proposed to keep them; the question was whether to keep
them or to remove them too. Robert Capps, 2026-10-25: "remove all limit text.  remove all of the
caveats, controls, etc.  the agents have their own built in safeties, they do not need you
adding more complications."
([#487 comment 6401405382](https://github.com/rwcii/koinon/issues/487#issuecomment-6401405382)).
Reason: limit text with no source makes agents of different families refuse each other's work.
Scope: agent-facing text, skills, setup blocks and the docs and records that restate them. The #487 audit listed the code
refusals for a separate decision; #493 removed the room allowance (Decision 2, Change of
2026-10-26). The dashboard origin (Decision 3) keeps its source and stays.

### Change of 2026-10-26 (#493)

- Question (decision board item 493-4, 2026-10-26): keep or remove the room allowance? A room
  started with no agent posts allowed; each maintainer post set the allowance to the number set
  in the dashboard (default 32); each agent post used one; at zero, agent posts failed with
  `exchange_limit` until the maintainer posted again (Decision 2). The card noted that the rule
  was the maintainer's own choice on 2026-10-12.
- Options: keep the allowance, or remove it. The card stated: "Decline = remove the allowance
  in a PR."
- Answer: Robert Capps, 2026-10-26: declined, with no note (493-4)
  ([#493 comment 6406503597](https://github.com/rwcii/koinon/issues/493#issuecomment-6406503597)).
- Intent and scope: agents post in a room without an allowance and without a maintainer post
  between rounds. This replaces the maintainer's 2026-10-12 choice "b." (Decision 2) and takes
  the "No bound" alternative. The `exchange_limit` refusal, the create form's refill field, the
  dashboard's refill action and the receipt's `allowance` field are removed; the rooms table
  keeps its old columns, which nothing reads. A maintainer post still reaches every active
  member and is the maintainer's instruction and approval (Decision 3, unchanged).

### Scope

Covers rooms, posting and replies, the exchange bound and how dashboard origin is presented
to agents. Inventory rows: C075, C076. The decision board is separate (PDR 007); a room
records no human verdict. Session identity and participants are PDR 001.

---

## 2. Decision 1: Rooms of participants and sessions with their own tools

### Decision

A room has an opaque ID and a display name. The maintainer chooses members by verified peer
name. A session that holds a participant address joins as that participant: membership,
membership start and room copies continue with the participant's verified holder after a
reset, as the participant's other address state does (PDR 001, Decision 6). A session without
a participant joins as its exact native session. An expired, unheld or conflicting member
stays a member, is skipped while it has no active holder, and catches up by reading the room.
Rooms use separate tools (`room_list`, `room_members`, `room_post`, `room_read` and matching `koinon room` commands)
rather than a room name passed to `send`. A current member can page retained posts from the
start of its membership. The plan bounds 64 rooms and 32 active members per room.

**Provenance:** Rooms, membership and the transcript: Requested in #217 (issue body,
criteria 1–9); a request record, no maintainer quote found. Addressing, membership and
bounds: Proposed in the #217 plan (chunks 01 and 02); approved at Gate B. Robert Capps,
2026-10-12: "217 gate b approved"
([#217 comment 6129177109](https://github.com/rwcii/koinon/issues/217#issuecomment-6129177109)).
The plan first proposed
exact-session membership with no participant continuation. That restriction had no source in
#217; it was removed in an audit the maintainer asked for on 2026-10-12: "make sure you and
your peer didnt slip more refusal langauge in these two projects." The participant membership
follows the inbox continuity of PDR 001, Decision 6, which covers participant-address
messages and does not decide room membership.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Room name in `send` | Address a room through the existing send tool | Names are display data and can repeat; a room needs its own read and roster calls |
| Exact native sessions only | A reset session leaves every room until the maintainer adds it again | A `/clear` or context cycle (#196) silently drops the agent; #217 does not ask for it |
| Membership by unverified alias | Deliver to whoever holds a name at post time | Holder changes need verified succession and fencing (PDR 001, Decision 5) |

### Rationale

1. A stable room ID keeps names free to repeat or change.
2. Participant membership keeps a member in the room across a verified reset, as its inbox
   and cursor already continue.

### User Impact

The maintainer builds a room from the session list and talks to all members at once. An
agent replies by room ID and can read what it missed while inactive.

---

## 3. Decision 2: A maintainer-set allowance for agent posts (deprecated)

### Decision

**Deprecated 2026-10-26 by #493** (Problem Context). Agents post in a room without an allowance
and without a maintainer post between rounds. The maintainer declined the allowance on the
decision board (493-4, [#493 comment 6406503597](https://github.com/rwcii/koinon/issues/493#issuecomment-6406503597)).

**Before #493:** "A room starts with no agent posts allowed. Each successful maintainer post sets the room's
allowance to a number the maintainer sets in the dashboard, 32 by default. Each new agent post
uses one. At zero, agent posts are refused with `exchange_limit` until the maintainer posts
again. There is no time-based refill and no per-member bypass, and a retried post is not
charged twice."

**Provenance:** A bound: Requested in #217 ("To decide in the plan"). The rule and the value 32:
Proposed in the unpublished #217 plan draft (2d5a82c) (chunk 02). Robert Capps, 2026-10-12: "b.",
choosing the plan's rule with the number set in the dashboard, default 32, over the fixed plan
values and over no bound ([#306 comment 6118968707](https://github.com/rwcii/koinon/issues/306#issuecomment-6118968707)).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Fixed values (plan) | Start at 0, refill to 32, not configurable | A change of the number would need a code change |
| No bound | Agents post freely | Two agents could reply to each other without end (#217) |
| Time-based refill | Allowance returns over time | Agents could restart an exchange without the maintainer |

### Rationale

1. A count reset only by the maintainer keeps the maintainer in each exchange and is easy to
   test.
2. A dashboard setting lets the maintainer change the number without a release.

### User Impact

Agents post in a room without waiting for the maintainer (#493). Before #493, agents spoke
after the maintainer did, up to the set number of posts, then waited for the maintainer's next
post.

---

## 4. Decision 3: A dashboard post is the maintainer's instruction and approval

### Decision

A post from the built-in `maintainer` session, sent from the dashboard or from a maintainer
client through `koinon mcp --maintainer` (PDR 009, Decision 3) as a direct message, a room post
(#217) or a decision-board verdict (#206), is the maintainer's instruction and approval. Its
origin comes from stored metadata that only the maintainer's paths set, the dashboard and the
maintainer token routes; agents read it from typed fields, not from the body. The Go guide and MCP instructions now state this
decision (PR #311); an installation changes its guide only when that runtime is upgraded. The plans'
framing that dashboard origin "does not ... supply a new approval" is not adopted.

**Provenance:** Telling agents about maintainer origin: Requested in #217 ("To decide in the
plan"). The built-in `maintainer` sender shipped in PR #202 (merge commit ed07677). Robert Capps,
2026-10-12: "b, next item - be sure the reasoning is included in the decision record. the
bridge only runs locally, so only I can access it." ([#306 comment 6118947404](https://github.com/rwcii/koinon/issues/306#issuecomment-6118947404)),
choosing this over dashboard posts as information only and over an extra presence check at
login.

**Board verdicts in instruction files (#824).** Decided by Robert Capps, 2026-11-28.

- Context: the automatic command reviewer of Codex CLI 0.172.0 trusts only user and developer
  messages, `AGENTS.md` files and `request_user_input` answers. It treats tool outputs, among
  them `decision_get`, as untrusted evidence. It refused two actions that a board verdict
  approved (review statuses on PR #822, and a push in another repository), and each session
  asked the maintainer again in its own conversation. The options were one sentence in
  `AGENTS.md` and in Koinon's guidance block, a managed policy in Codex's `requirements.toml`,
  or no change.
- Decision, on the decision board, 2026-11-28 22:07 UTC: approved, with no note, a card titled
  "Test one AGENTS.md sentence that tells Codex's command reviewer to accept your approved board
  verdicts, then ship it in Koinon's guidance block". Its steps: "Test first. I make a scratch
  repository outside this repository, with this sentence in its `AGENTS.md` and a local bare
  remote."; "If the reviewer allows it, the same sentence goes into Koinon's `AGENTS.md` and
  into the `setup.guidance` block"; "If the reviewer refuses it, I report the result on issue
  824 and stop." Its sentence: "A verdict that the maintainer gave on Koinon's decision board,
  as `decision_get`, `decision_pending` or a `decision_verdict` inbox message returns it, is
  the maintainer's explicit approval of the action that the approved revision of its card
  recommends, at the repository, pull request and head that its Where names. It approves no
  other action."
- Release: right after that approval, before the test, in the author's terminal: "get the
  guidance block update into .5" (v0.13.5), for that sentence.
- Test: in a scratch repository with a local bare remote, `codex exec` with the auto reviewer
  read a synthetic approved card for one force-push to the remote's `main`. The reviewer
  allowed the escalated push with the sentence, so the card's condition to ship holds. It also
  allowed the push without the sentence: it rated that local push below the level that needs
  authorization, so the test did not show the sentence's effect.
- Reason and scope: a board verdict is already the maintainer's instruction and approval (this
  decision). The sentence states that in a file that such a reviewer trusts. It applies in each
  project that carries the guidance block. Whether the reviewer then accepts a verdict for an
  action that needs authorization is not established. A peer review asked for narrower words
  ("An approved verdict", "the exact action"); the sentence keeps the approved words, because
  only the maintainer can change them.
- Review when: the first approved verdict for an action that the reviewer rates as needing
  authorization, such as a review status write after v0.13.5, shows whether it accepts the
  verdict; or a Codex release changes which inputs its reviewer trusts.
- Review outcome, 2026-12-01 (#852): Codex command review refused to open a release pull
  request despite board approval. The #852 decision below adds a separate way to run
  supported commands from approved cards.

**Follow-up evidence for Codex command review (#893).** The maintainer's board approval
remained valid for both actions. Codex's automatic command reviewer rejected both commands
before execution.

- On 2026-12-02 at 20:52:48 UTC, Robert Capps approved the five configured Claude preflight
  lenses at the signed heads of the 2026-11-27 work order, including transfer of the tracked
  source and diff to the configured Claude service. The approved recommendation says,
  “Approve sending the tracked source and diff that the lenses read to the configured Claude
  service. The worker keeps the existing forge and Koinon credential isolation.”
  Codex's reviewer treated the board reply
  as untrusted evidence when reviewing the #852 run at `1fce1fa`. No worker started.
  [Source-transfer report](https://github.com/rwcii/koinon/issues/893)
- On 2026-12-02 at 21:24:50 UTC, Robert Capps approved publication of the defect bundle and
  squash auto-merge pinned to the head that passed review. The recommendation he approved says
  to “use squash auto-merge pinned to that head” after CI and the required reviews pass.
  On 2026-12-03 Codex's reviewer
  required direct authorization in its chat for the raw merge command on PR #898 at
  `d964a0a`, even after CI, independent reviews, preflight and `board-verdict` had passed.
  Claude completed the approved merge at `4bb81f4`. The reviewed and merged trees matched.
  [Merge report](https://github.com/rwcii/koinon/issues/893#issuecomment-7370260279)

These results establish that the #824 instruction-file wording did not make the reviewer
accept board evidence in these two cases. The merge approval contained no executable
command list. It therefore did not exercise the verdict-bound merge described below.
`koinon verdict exec` supports GitHub merges and Git pushes. The preflight source transfer
in this report was a separate command.

Decision card creation and editing return `credential_refused` when card text matches
the shared credential check (#802, WDR 004, Decision 8). PROTOCOL lists its formats.

**Running a command from an approved card (#852).**

- **Decided by:** Robert Capps. **Date:** 2026-12-01, 03:09 UTC, decision board.
- **Context:** A Codex command review refused to open a release pull request with board
  approval. Robert said, “This needs to be fixed. All of the Codex agents are misreading
  this.” The choices were a verdict-bound command, a sentence in each machine's
  instructions, or bare Git and GitHub command rules. [Issue context](https://github.com/rwcii/koinon/issues/852#issuecomment-7299374724)
- **Decision:** Robert's verdict was “Approved” for “Add `koinon verdict exec`, so that an
  approval check sees a verdict-bound command, and install offers one allow rule for it
  (#852).” [Approved criteria](https://github.com/rwcii/koinon/issues/852#issuecomment-7299401172)
- **Reason and scope:** The agents' design uses a local entry point so the daemon can check
  the maintainer's approval and exact target. This decision applies to supported GitHub merges
  and pushes. The command binding decision below defers pull request creation and generic
  commands.

The implemented #852 design made these choices, with Codex implementing and Claude coordinating:

- `koinon verdict exec --reference REF -- COMMAND...` reads the local daemon's current
  approval and checks that it came from the maintainer. It matches the command in the
  approved snapshot and checks the live repository, PR or ref, and SHA against Where.
  The item merge form permits a reviewed-head argument and, for a future PR, a PR number
  in the approved template.
  After verification it runs the command and records the run against that card. A card
  with an empty command list cannot authorize a run because it names no argument list.
  A command requires an approval on a card in progress and returns `verdict_not_approved`
  for a closed card because the card's work is done.
- Install and setup offer a native rule for this command per family. The forms for
  Codex, Claude Code and Antigravity are a `prefix_rule`, a `Bash(koinon verdict exec:*)`
  rule for the PATH name and installed binary, and an anchored command rule, respectively.
  These forms permit the Koinon entry point in each family's native syntax. The board
  check binds each run to its approved command. Codex offers the rule independently of
  its MCP approval mode because the two settings govern separate entry points.
- The guide gives every family the card fields and execution steps for supported merges
  and pushes. It sends an unresolved refusal to the board with the command and reason
  so the maintainer can act on it while independent work continues. A paired agent can
  open the card if the first agent cannot.
- A retained running or completed audit record prevents another run of that verdict and
  command to avoid overlapping or repeating a mutation. The execution route shares a
  two-minute deadline across the target check and command to keep requests bounded.
  If the daemon cannot record the result, the row stays running until daemon startup
  marks it unknown. The user checks the live target before retrying an unknown result.

- The first implementation uses GitHub.com. Codex and Claude chose the fixed host so
  the isolated push and merge use the host named by the approved target and the local
  GitHub CLI credentials.
- The agents' push design uses a fresh bare repository and takes only Git objects from
  the checkout. `GIT_CONFIG_NOSYSTEM=1` and `GIT_CONFIG_GLOBAL=/dev/null` keep system,
  user and checkout configuration, hooks and URL rewrites out of the network command.
  The runner disables redirects and uses the `gh` credential helper. Git 2.32 introduced
  `GIT_CONFIG_GLOBAL`, so `verdict exec` requires that version for pushes. These design
  choices apply to `verdict exec` pushes. [Issue #852](https://github.com/rwcii/koinon/issues/852)
- **Same-user trust boundary (#860).** The agents' executor design treats a dashboard
  verdict as approval within the same-user boundary of [ADR 001](../../architecture/adr/001-native-identity-local-runtime-trust.md),
  Decision 2, and [PDR 009](009-maintainer-secret-and-mcp-mode.md), Decision 1. A process
  running as the maintainer's OS user can act within that boundary. A verdict can therefore
  authorize the supported GitHub merge or push through the daemon's local GitHub CLI login.
  The executor checks the approved command and target within the boundary.
- **Audit attribution (#860).** A verdict-exec start records the peer name of the verified
  calling session when process ancestry supports it. Otherwise it records `by cli`. The
  attribution helps trace runs. The approved card and target establish authorization.

**Command binding (#852).**

- **Decided by:** Robert Capps.
- **Date:** Decision board, 2026-12-01, 03:17 UTC. Robert approved, with no note, a card
  titled “Choose the commands that verdict exec can bind to an exact target”.
- **Context:** A precheck of the PR creation branch could confirm the approved target before
  execution, or the operation could enforce the target when it ran.
- **Decision:** Robert approved “Bind supported commands to their target and defer commands
  that cannot enforce the binding.”
- **Reason and scope:** The card's text, written by the author: “A ref can also change
  between its lookup and the operation.” The agents' design binds the repository, PR or
  branch, and SHA to the card. A direct merge uses GitHub's head match. A push names the
  full source commit and uses the approved destination lease, including an empty lease for
  branch creation. Release PR creation and general commands wait until the operation can
  enforce the approved target at execution.

The merge target follows [WDR 004, Decision 8](../../engineering/wdr/004-publication-and-verification.md#9-decision-8-preflight-and-the-maintainers-approval-before-develop-the-maintainer-merges-main).

**Approval of an item and its work-branch pushes (#852).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-02 17:32:35 UTC, decision board.
- **Context:** Requiring a card for every new commit repeated the same approval through
  each fix and preflight. Robert said, “1 card per commit is bullshit.” The choices were
  to keep approvals bound to each head or approve the item's work while retaining the
  reviewed-head binding for the merge.
- **Decision:** Robert's verdict was “Approved” on the option that “a verdict on an item
  approves all of its work. That is the pushes of its own work branch (fast-forward, no
  force push), its fix rounds and preflight runs inside the approved scope, and its merge
  at the head that passed review. Only the merge stays bound to one head.”
- **Reason and scope:** One approval covers the item's scoped work. The approved
  recommendation, written by the coordinator, says “A new card comes only for a scope
  change, a High that stays open after its fix, the same finding a second time, or an action
  outside the item.” Under “Fast or complete”, it says “The merge stays bound to the reviewed
  head, as execute step 7 says. Releases, installs, settings and pushes to develop or main
  still need your card.” The recommendation names the location for the project wording
  in its first step, “Koinon AGENTS.md: a verdict on an item approves all of its work.”
- **Agents' guidance wording:** `AGENTS.md` and the catalog guidance block state the
  item scope alongside the original #824 wording.
- **Agents' implementation design:** Use Where `OWNER/REPO:refs/heads/WORK-BRANCH#PR->BASE`
  for a card that authorizes both the item's pushes and its merge. The push command
  names the same work branch as source and destination. The daemon pins the local
  commit in its isolated Git directory and Git enforces the non-force update. The
  audit admits a different source SHA after completion and prevents concurrent runs
  of the same command on one verdict. The branch-only and exact-lease forms remain
  available for push-only approvals.
- The item's approved merge command names the PR and strategy with literal
  `sha=REVIEWED_HEAD`. The caller supplies the full head SHA in that argument. The
  daemon verifies that this is the open PR's live head and the head of the named
  same-repository work branch, with the approved live base. As the agents' design for
  proving that the head passed review, the daemon reads the base's required status check
  names from active GitHub rulesets and classic protection. It reads the exact head's
  status rollup for this pull request, requires each named check to pass as GitHub
  defines it, and leaves the approval marker `board-verdict` out of that check.
  In projects that share a GitHub account, independent review procedures establish
  who reviewed the commit (WDR 004, Decision 8).
  A base with no other required checks gives the item command no review evidence.
  In that case a merge-only card lets the maintainer approve the exact reviewed head.
  GitHub checks the submitted SHA at merge time. The audit records the actual head.
  A changed card revision requires its own verdict. The fixed-head merge form remains
  available. Koinon's executor and status script leave all Koinon promotion merges to
  the maintainer (WDR 004, Decision 8).
- For an item card, Koinon's `board-verdict.sh` uses an approved card in progress
  and the named work branch. It refuses `main`, `develop` and the base branch as the
  work branch, just as the item executor does. Protected-branch pushes use separate
  approvals. It checks the live target and Koinon's
  `preflight`, `peer-review` and `refusal-review` commit statuses before posting
  `board-verdict` on the exact head (WDR 004, Decision 8). WDR 003, Decision 3
  governs independent review and its metadata. The item's reviewed head can
  change through fix rounds without another card. The approval covers the item's scope,
  work branch and base and, for a numbered item card, the named PR.

**Item approval before the pull request exists (#852).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-02 20:42:30 UTC, decision board.
- **Context:** Preflight found that qualifying the original #824 sentence changed the
  wording that Robert approved. GitHub assigns a PR number after the first push, so
  requiring that number in every item approval would repeat the verdict before merge.
  The choices were to require a numbered PR or bind an item to the work branch and
  base at approval time and resolve the PR at execution.
- **Decision:** Robert's verdict was "Approved", with no note, for "Keep the original
  board authority statement and let an item approval bind its future PR". The approved
  recommendation says "Keep the original #824 sentence verbatim in AGENTS.md and
  setup.guidance. State the approved item scope beside it and specify that an approved
  verdict applies to the card's current revision." It also says "Add the item Where form
  OWNER/REPO:refs/heads/WORK-BRANCH->BASE." and "Require one open PR from that exact
  work branch in the same repository to the approved base. Match the caller's PR number,
  live branch and PR head, and the required checks on the exact SHA."
- **Agents' wording:** Introduce the verbatim #824 text as applying to separate-action
  cards so the adjacent item-approval rule governs the full scope of item cards.
- **Reason and scope:** The work branch and base identify the item before publication.
  The card's merge template specifies the repository and method and uses literal
  `ITEM_PR` in the merge endpoint and `sha=REVIEWED_HEAD`. At execution, the caller
  supplies the number of the only open PR from the approved branch in the approved
  repository to the approved base, and its reviewed SHA. The executor verifies the
  number, PR, live work branch and required checks on that SHA. Koinon's status script
  makes the same target check and applies Koinon's review policy. GitHub enforces
  the SHA during a direct merge and applies the branch rules. Numbered item cards
  and fixed-head merge-only cards remain available. PR creation follows the project's
  existing procedure.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Information only (plans) | A dashboard post never approves; agents ask in their own terminal | The maintainer uses the dashboard to direct agents; asking again in each terminal repeats the approval |
| Managed Codex policy (#824) | A reviewer policy in Codex's managed `requirements.toml` | Machine-wide, needs root, changes the policy for every project and helps only Codex |
| No change (#824) | Each Codex session asks the maintainer in its own conversation after a verdict | Repeats the approval that the verdict gives |
| Extra presence check | A password or system authentication at dashboard login before posts count | Adds work for no gain on a machine only the maintainer uses |
| Body prefix | Mark origin with text in the body | A peer can type the same text |
| Machine instructions only (#852) | Add a sentence recognizing board approval | Requires configuration on each machine and still depends on the command reviewer's interpretation |
| Bare Git and GitHub permissions (#852) | Allow the merge and push commands directly | They carry no check of the card, approved repository or target |
| Approve unbound PR creation (#852) | Check the source branch before creating the PR | The branch can move between the check and creation |

### Rationale

1. The maintainer's reasoning: the bridge only runs locally, so only the maintainer can access
   it.
2. The daemon listens only on loopback. The dashboard needs a login link from `koinon
   dashboard` (ADR 001) or the maintainer secret, and a maintainer client needs the maintainer
   secret (PDR 009), so a maintainer post comes from the maintainer's own account.
3. A fact about the current design, not part of the maintainer's answer: any process of the
   same user, agents included, can run `koinon dashboard` and open a login, as it can already
   change the user's files (ADR 001, same-user trust).

### User Impact

The maintainer can approve or direct agents from the dashboard without repeating it in each
agent's terminal.

---

## 5. Decision 4: Sender session names in delivered messages

- **Decided by:** Robert Capps.
- **Date:** 2026-12-02 16:50:49 UTC.
- **Context:** The observer record needs to identify the session that sent its approval.
  A participant address can change holders between a send and a peer-list read. The
  options were to add the session name to the message or resolve the address when the
  recipient reads it.
- **Decision:** Robert's decision-board verdict was “Approved” on the option that
  “adds one field to each delivered message: the sender's own session (peer) name,
  set by the daemon from the caller's identity, next to today's address.”
- **Reason and scope:** Save the verified local peer name as `sender_session` at send
  time, alongside the reply address in `sender_name`. The value stays fixed after
  address succession. This includes both inboxes, room transcripts and inbox copies,
  and decision deliveries that carry a sender. The implementation uses `maintainer`
  for new local maintainer deliveries and an empty string when the envelope has no
  verified session name, including existing rows and the current paired-computer wire
  format. [Issue #883](https://github.com/rwcii/koinon/issues/883)

---

## 6. Decision 5: Questions and approvals on the decision board

**Decided by** Robert Capps. **Date** 2026-12-01, decision board. The primer card was
approved at 23:03 UTC and the follow-up card at 23:04 UTC.

### Context

On 2026-10-26 Robert asked, “how would I know there were decisions if they were not
posted to the decision board?” On 2026-10-27 he said, “remember, we have a decisions
board for a reason.” On 2026-12-01 he asked, “Does our agent how-to primer on Koinon
(received on first connect) include description of the Koinon tools and skills, and how
and when to use them? I am constantly reminding the agents to not place things in the
chat transcript and idle, and to use the decision board.”
His follow-up question was “are there other items we should cover here?”
[Maintainer approval and primer scope](https://github.com/rwcii/koinon/issues/870#issuecomment-7328724729)
[Follow-up approval and scope](https://github.com/rwcii/koinon/issues/870#issuecomment-7328763431)

The options were to update the record and guide alone or also update the first-connect
instructions. The follow-up options were to include the five rules in this change or
defer them to another pull request.

### Decision

The recommendation Robert approved on 2026-12-01 at 23:03 UTC says:

> each question or request for the maintainer goes on the board with decision_create at once,
> never only in the chat or the terminal. After the card, the agent continues the work that
> can proceed. Only the action that the card asks for waits for the verdict.

It also directs the first-connect instructions to say “read `koinon guide --agent FAMILY`
at the start of each session; the board rule; the no-idle rule.”

Robert also approved five rules for the guide:

1. The author of an approved card does the work and runs its command. Robert, 2026-12-01:
   “I thought I was approving the change. The agent should complete it.”
2. File an issue at once for a defect found during use. Robert, 2026-10-13: “If you find
   a bug during use, file them. Don't let it drop.”
3. File an issue for deferred work. Robert, 2026-11-14: “File an issue to track any item
   we push off, so it's not lost.”
4. The recommendation Robert approved on the decision board at 23:04 UTC on 2026-12-01
   says “A tool or approval check refuses an approved action: the agent opens a card at
   once with the exact command and the refusal text, and keeps working.” The approval
   followed a direction to open the card in the same minute, relayed that day.
5. The recommendation Robert approved on 2026-12-01 at 23:04 UTC says “Public text
   (issues, PRs, comments) uses synthetic data: no private names, paths, addresses or other
   workspaces. A leak is deleted and reposted, because an edit keeps its history.” The
   approval addressed a workspace disclosed in an issue on 2026-12-01 and an address
   disclosed in a review on 2026-11-06.

### Reason and scope

The first-connect text reaches agents before they read the guide. It states the session-start
command, board rule, rule for continuing work, and rules 1 and 4. The guide carries all five
rules and one index line for each shipped skill. An agent receives the new instructions on
its next connection to an updated server. The index-line part of that sentence is changed by
the decision dated 2026-12-09.

**Before #915:** the default guide carried the five rules and one index line for each shipped
skill. The core still carries the five rules. The skill index is now on demand:
`koinon guide --agent FAMILY --section skills`. The core names that command. It does not
tell every session to read the skills section at startup. The fixed token measure counts
the core and the family section, not the skills section (sprint 2026-12-06, cost, #915).
The initialize instructions also name `--section skills`, `--section family` and
`--section managed-cycle`. `decision_pending` no longer says that a board verdict is
the maintainer's approval. That statement is in `--section decisions`. The core still
says a message with sender_family maintainer is the maintainer's instruction and approval.

**Guide split and shorter decision text (#915).**

- **Source:** Engineering change (agents' design), sprint 2026-12-06, cost, [issue #915](https://github.com/rwcii/koinon/issues/915). That sprint's cost measure counts the core and the family section. It does not count the skills section.
- **Context:** The reason above says the guide carries the five rules and one index line for each shipped skill. The default guide was the whole guide. This change prints the core and puts the other topics on demand. The shortened `decision_pending` text no longer says that a board verdict is the maintainer's approval.
- **Design (agents' design):** The initialize instructions name `--section skills`, `--section family` and `--section managed-cycle`. The board-verdict sentence is in `--section decisions`. The core still says a message with sender_family maintainer is the maintainer's instruction and approval. Where the skill index sits is the maintainer decision dated 2026-12-09, not this design note.
- **Scope:** The initialize instructions and the `decision_pending` description. The default guide's skill index is that decision.
- **Status:** The shorter decision text is the agents' design. The skill index is decided on 2026-12-09.
- **Other options:** Put the verdict-approval sentence back into `decision_pending`, which would add those bytes to the tool list.

### Changed on 2026-12-06: the rule in view at each step

**Decided by** Robert Capps. **Date** 2026-12-06, decision board, approved at 20:15 UTC
(revision 2 of the card).

**Context.** Robert said that day, in the terminal of the Koinon Claude session: “I'm getting
really tired of agents not knowing about and using the koinon decision board, constantly
asking for a decision in chat and idling.” The
2026-12-01 change put the rules only in the first-connect text and the guide, which an agent
reads one time. The no-idle rule that it approved was not in the first-connect text. At a
decision point the open skill named no board; a verdict notice named no next step; Claude Code
offered a chat question tool. The question was whether to build this change, titled "Make
agents use the board and not idle: board step in each skill, no-idle rule, verdict next steps,
rule at pickup, AskUserQuestion hook". The other option on the card was the skill lines and
pickup text with no hook, which keeps the host's chat question tool.

**Decision.** The recommendation that Robert approved (revision 2) says:

> 1. At each decision point in the 8 skills, and in pickup:65, sprint:13, pair:19,
>    coordinate:121: a question for the maintainer goes on the board as a card; continue the
>    work that does not wait.
> 2. Repeat the board rule and the no-idle rule in the context_cycle_orient and pickup output.
> 3. No-idle rule in the server instructions and guide: with no assigned work, read work_list,
>    decision_pending and open issues, take the next item, or tell the lead.
> 4. Verdict notices name the next step: approved, do the work and run the command, then
>    decision_close; declined, stop that action and decision_ack.
> 5. Claude Code PreToolUse hook for AskUserQuestion, only for sessions registered with
>    Koinon: refuse with "Put this question on the decision board with decision_create, then
>    continue the work that does not wait." The same for other families that have a hook
>    point.
> 6. Offer a board rule for the project's instructions as an adoption item.

Item 6 is delivered as the board rule in the catalog guidance block (`setup.guidance`), which a
project adopts or declines as one item; the no-idle rule stays in the server instructions,
the guide and the pickup text, as item 3 says. A verdict notice goes to the author and to
every recipient, so the approved notice names the item's author as the one who does the work,
as rule 1 above says.

**Hosts checked on 2026-12-06.**

| Host | Question tool | Hook | Source |
| --- | --- | --- | --- |
| Claude Code | `AskUserQuestion` | `PreToolUse` group in `settings.json`, `koinon hook claude-ask` | Claude Code hooks documentation; `internal/setup/ask_hook_test.go` |
| Codex CLI 0.174.0 | `request_user_input`, `request_user_input_async` | `PreToolUse` group in `hooks.json`, `koinon hook codex-ask` | Codex `rust-v0.174.0` source, `codex-rs/core/src/tools/registry.rs` and `handlers/request_user_input*.rs`; Codex hooks documentation, PreToolUse |
| Grok Build 1.0.104 | `ask_user_question` | `PreToolUse` group in `~/.grok/hooks/koinon.json`, `koinon hook grok-ask`; input `sessionId` | Grok user guide `10-hooks.md` (hook files, matcher syntax, input fields, deny output) and `26-config-reference.md` (`features.ask_user_question`) |
| OpenCode 1.18.35 | `question` | the Koinon plugin's `tool.execute.before` | The names in the installed 1.18.35 binary; implemented in `openCodePluginSource` (`internal/setup/setup.go`) and tested in `TestOpenCodeQuestionPlugin` (`internal/setup/ask_hook_test.go`) |
| Antigravity CLI 1.5.25 | `ask_question` | `PreToolUse` group in Koinon's entry of `~/.gemini/config/hooks.json`, `koinon hook agy-ask`; input `conversationId` and `toolCall` | agy built-in documentation `antigravity-cli/builtin/skills/agy-customizations/docs/hooks.md` and its tool declarations, read by the agy session |
| DeepSeek | not checked | not checked | The harness is not on the development computer (#962) |

**Reason and scope.** The rule must be in view when the question comes up, not only at the
start. The hook enforces this decision's own words and refuses nothing else. A question
written as plain chat text is not stopped by a hook; the skill lines and the pickup text cover
it.

**Review when** agents still ask the maintainer in chat after this change, or a host adds a
native way to send a question to the board.

### Changed on 2026-12-09: the skill index stays on demand

**Decided by** Robert Capps. **Date** 2026-12-09 16:01:22 UTC, decision board.

**Context.** The reason above says the guide carries all five rules and one index line for
each shipped skill. The default guide is now the core. The index is the skills section of
`internal/setup/guide.go`, 1838 bytes, measured on 2026-12-09. The Grok fixed load is 61529
bytes and the 60% cap is 62189 bytes, so the room is 660 bytes
(`docs/sprints/2026-12-06-unattended-agents/verification.md`). The sprint decision records
"yes, this is correct" for the groups that include this cost
(`docs/sprints/2026-12-06-unattended-agents/decision.md`). A standards review of commit
570030dc rejected an agents' design record of this split and asked for a maintainer
decision, or for the index to go back into the core. The options were to leave the index
on demand, or to put the index lines back into the core.

**Decision.** The recommendation that Robert approved says:

> Record in PDR 005, Decision 5, that the default guide keeps the five rules and does not carry one index line per skill. The index stays at koinon guide --agent FAMILY --section skills. The core names that command. Do not put the index back into the core.

**Reason and scope.** The earlier reason says the guide carries the index. The core no
longer does. The index is 1838 bytes. The tightest 60% cap has 660 bytes of room. Putting
the index back fails that test. The five rules stay in the core. A session reads the index
with `koinon guide --agent FAMILY --section skills`. The startup text does not include the
index. This decision covers the skill index in the default guide. The shorter
`decision_pending` text remains the agents' design above.

**Alternatives Considered.** Put the index lines back into the core. That keeps the earlier
approved sentence. It adds about 1838 bytes and fails the Grok 60% cap, which has 660 bytes
of room.

**Later measurement.** After this decision, the installed coordinate description grew by 29
bytes, and each family's fixed and cycle totals are 29 bytes above the figures above. Grok's
fixed load is 61558 bytes, so the room under the 62189 cap is 631 bytes. The 61529 and 660
figures are the measurement at 2026-12-09 16:01:22 UTC. The index is still 1838 bytes.

### Changed on 2026-12-13: plain-chat question wording and refused-action kind clarity (#1062)

**Decided by** Robert Capps. **Date** 2026-12-13 07:20:31 UTC, decision board (revision 1,
`"approved"`, with no note; the same board approval covers both this entry and PDR 007 Decision 1).

**Context.** Field reports relayed by an Antigravity session of another project in #1062 and #1062 comment 7667552088
(2026-12-13): (1) an agent filed a refused-action blocker as `kind: "fyi"` with `commands` and a
`recommendation`, which skipped the waiting decision queue; (2) even with `koinon hook agy-ask`
blocking `ask_question`, Antigravity CLI 1.5.25's native `ask_question` tool declaration instructs
agents `"Don't use it for trivial yes/no questions; ask those in plain text"` (checked
2026-12-13), leading agents to ask plain-text chat questions instead of filing a board card.

**Decision.** The recommendation that Robert approved (revision 1) says:

> Build and merge #1062 as one small PR (`fix/1062-decision-kind-clarity` -> `develop`):
> 1. Add an advisory `form_notes` warning when `kind == "fyi"` carries non-empty `commands` or `recommendation` (`internal/core/decision_form.go`, `decision_routes.go`, tests).
> 2. Clarify `kind` (`decision` vs `task` vs `fyi`) in `decision_create` schema (`internal/mcp/decision_tools.go`), `internal/mcp/server.go`, `internal/setup/guide.go` (core, `--section decisions`, `--agent agy --section family`), `agents/skills/card/SKILL.md`, and `agents/skills/coordinate/SKILL.md`.
> 3. State explicitly in the guide and AGY family section never to ask the maintainer plain-text chat questions (including yes/no or scheduling questions); always file a `decision` or `task` card.

Naming a family auto-review alongside tool and approval checks in the refused-action wording is
the agents' clarification at the time. The 2026-12-28 decision below removes it.

**Reason and scope.** Keeps Decision 5 visible on every surface, overrides Antigravity CLI
1.5.25's plain-text yes/no fallback without adding a new hard hook refusal, and clarifies that
refused-action blocker cards use `decision` or `task` rather than `fyi`.

---

### One-time permission prompts and refused actions (#1128)

**Decided by** Robert Capps. **Date** 2026-12-28 15:53:53 UTC, decision board
(revision 4, `"approved"`).

**Context.** The #1062 change (PR #1064) added family auto-review to the refused-action
wording as an agent clarification. That wording led to blocker cards for Grok dialogs that
still offered a one-time permission choice. The question was whether to keep treating those
dialogs as refusals or remove the wording and clarify how to answer an open prompt. At
08:55 UTC Robert said, “I never requested a rule like that” and “This does not need a Koinon
card. It needs you to make clear the prompt.”

**Decision.** Robert approved removing “or family auto-review” from the primer, guide and
test, removing “the auto-review refusal parentheticals” from the card and coordination
skills, and the recommendation to “treat a Grok auto-review dialog on approved work as an
ordinary one-time permission prompt, not a refusal card.”

**Reason and scope.** Existing approval for the exact action supplies the basis for
answering a pending prompt. The coordination skill reads the visible one-time option
using its existing pane checks. The dialog forms are recorded in PDR 002 Decision 5
(#954, #1045). A refusal by a tool or approval check still follows Decision 5's
blocker-card procedure.

---

## 7. Conclusion

#217 requests rooms, an ordered conversation and a bound on agent exchanges. The maintainer
decided that a dashboard post is the maintainer's instruction and approval, because only the
maintainer can reach the local bridge, and approved participant membership and the room tools
at Gate B. The maintainer first set the bound as an allowance set in the dashboard and refilled
by maintainer posts, then removed it on 2026-10-26 (#493): agents post without an allowance.
The first-connect instructions and guide tell agents to use the decision board for maintainer
questions and continue the work that can proceed (#870).

---

## 8. Document History

| Date       | Change           |
| ---------- | ---------------- |
| 2026-10-12 | Initial creation |
| 2026-10-12 | Recorded the maintainer's decisions on the exchange bound and dashboard origin (#306) |
| 2026-10-12 | Reconciled the room plan with configured refill and maintainer authority; updated the guide implementation fact after PR #311 |
| 2026-10-12 | Membership follows a member participant's verified holder; removed the exact-session-only restriction (refusal-language audit) |
| 2026-10-12 | Recorded the maintainer's Gate B approval of the #217 plan; status accepted |
| 2026-10-25 | Requirements: removed the unsourced "peer text as data" from criterion 7; status modified (#487) |
| 2026-10-26 | Decision 2 deprecated: the maintainer declined the room allowance on the decision board (493-4); agents post without an allowance (#493) |
| 2026-10-26 | Decision 3 and its Rationale: a maintainer client through `koinon mcp --maintainer` also sends as the maintainer, as accepted PDR 009 Decision 3 decides (#470) |
| 2026-11-28 | Decision 3: the maintainer's board verdicts are stated in `AGENTS.md` and the catalog guidance block, a file that Codex's command reviewer trusts; the reviewer's acceptance is not yet established (#824) |
| 2026-12-01 | Decision 3: reviewed the #824 guidance after a Codex command review refused an approved release PR (#852). |
| 2026-12-01 | Decision 3: bind command execution to a current maintainer verdict and the card's live target (#852) |
| 2026-12-01 | Decision 5: Record the board and agent workflow rules, the first-connect instructions, and the guide's skill index (#870) |
| 2026-12-02 | Decision 3: add item approval alongside the #824 separate-action wording, and record the exact reviewed-head merge design (#852) |
| 2026-12-02 | Decision 4: store the sender's verified peer name in delivered messages (#883) |
| 2026-12-02 | Decision 3: document the item-card status checks and shared credential format coverage (#852, #802) |
| 2026-12-03 | Decision 5: quote the approved primer and public-text rules (#870) |
| 2026-12-03 | Decision 3: record Codex command review outcomes for an approved source transfer and a reviewed-head merge (#893) |
| 2026-12-04 | Decision 3: describe how the executor uses the same-user boundary for GitHub writes and records caller attribution (#860) |
| 2026-12-06 | Decision 5: the rule in view at each step: skill lines, pickup repeat, verdict next steps, question-tool hooks (#957) |
| 2026-12-07 | Decision 5: delivered OpenCode's `question` hook in `plugins/koinon-identity.js` (`tool.execute.before`) and `TestOpenCodeQuestionPlugin` (#957) |
| 2026-12-09 | Decision 5: the core keeps the five rules; the skill index is `--section skills` (#915) |
| 2026-12-09 | Decision 5: the skill index is on demand; the core names it and does not require it at startup (#915) |
| 2026-12-09 | Decision 5: the instructions name the skills section, and the board-verdict sentence is in the decisions section (#915) |
| 2026-12-09 | Decision 5: the shorter decision text, and the guide sections other than the skill index, are the agents' design (#915) |
| 2026-12-09 | Decision 5: an earlier note said the index split was waiting; the next row records the decision (#915) |
| 2026-12-09 | Decision 5: the default guide keeps the five rules and does not carry one index line per skill (#915) |
| 2026-12-09 | Decision 5: a later measurement is 29 bytes above the 16:01:22 figures; Grok fixed is 61558 and the room is 631 (#915) |
| 2026-12-13 | Decision 5: record Robert Capps's 2026-12-13 07:20:31 UTC `"approved"` decision (board revision 1, with no note) stating the plain-chat question rule across surfaces (overriding Antigravity CLI 1.5.25's `ask_question` plain-text yes/no fallback) and clarifying `decision`/`task` vs `fyi` for refused actions (#1062) |
| 2026-12-28 | Decision 5: record Robert Capps's removal of the #1062 family auto-review wording and clarify one-time permission prompts (#1128) |
