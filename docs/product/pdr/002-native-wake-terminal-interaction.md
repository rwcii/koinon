---
pdr: "002"
title: "Native Wake and Terminal Interaction"
status: draft
created: "2026-10-12"
updated: "2026-11-30"
authors:
  - "Robert Capps"
reviewers: []
supersedes: ""
superseded_by: ""
related_adrs:
  - "001"
related_pdrs:
  - "001"
  - "006"
tags:
  - notifications
  - integration
  - flow
---

# PDR 002: Native Wake and Terminal Interaction

**Date:** 2026-10-12
**Status:** Draft
**Authors:** Robert Capps

---

## Executive Summary

Koinon currently tells an agent that it has mail through that agent family's own channel: a
CLI queue command, a peer socket, a harness or server prompt API, or a turn-boundary hook. The
notice names only the inbox and a sequence range, and a message counts as handled only when
the agent reads or acknowledges it. Separately, agents interact with another agent's terminal
to launch it, clear its startup prompts and run its context handoff, and Koinon names an
agent's own tmux session.

This record describes that behavior. It does not adopt the agent-written sentence "Nothing
types into a terminal", which PR #305 removed from the Go sprint plan, or several terminal
procedures that later agents read as bans.

---

## Table of Contents

1. Problem Context
2. Decision 1: Wake through each family's native channel
3. Decision 2: Terminal input to a launched or cycled agent is ordinary work
4. Decision 3: Automatic naming changes only the agent's own terminal
5. Decision 4: The context cycle uses the family's own commands
6. Decision 5: A coordinator watches and checks a running team
7. Statements this record does not adopt
8. Conclusion
9. Document History

---

## 1. Problem Context

### The Problem

An agent that is idle at its prompt takes no turns, so it does not see a new message until
something prompts it to read. Each supported family exposes a different way to put text in
front of a running session, and some of those ways cannot confirm that the model saw it.

The Go sprint plan stated "Nothing types into a terminal" in its wake decision. Later agents
read that sentence as a product ban and refused to clear a new agent's startup prompts or to
enter context-handoff commands. Robert Capps, 2026-10-12, said of it: "this is not a fucking
rule, you made this up." and "items like this ... serve to only cause agents to refuse
legitimate work." (PR #305).

### Product Requirements

1. A message to an idle agent reaches its attention without the maintainer relaying it.
2. A notice carries no peer text.
3. The sender and the maintainer can see whether a message was read, not only sent.
4. An agent can launch another agent and get it to a usable prompt.
5. An agent's context can be cycled through handoff, reset and pickup.
6. The maintainer can match a terminal to a Koinon name.

### Scope

Covers the wake path per family, delivery evidence, terminal interaction with launched and
cycled agents, and automatic tmux naming. Inventory rows: C001, C002, C008, C009, C015, C025,
C026, C027, C028, C029, C069.

Does not cover registration and participant succession (PDR 001), the daemon-driven context
cycle and its thresholds (PDR 006), or the content-free notice, credential and socket
invariants (ADR 001).

---

## 2. Decision 1: Wake through each family's native channel

### Decision

Koinon currently wakes an agent with a content-free notice: "Koinon inbox FAMILY:ID has
waiting sequence range FIRST-LAST. Read your Koinon inbox." A daemon worker checks for due
inboxes once per second and uses one adapter per family:

| Family | Channel | Busy handling |
| --- | --- | --- |
| Codex | The verified tmux pane for participant notices to launched sessions on Linux and macOS (#275); the configured absolute CLI (`queue --thread ID --message NOTICE`) for session inbox notices or sessions without a recorded pane | Pane delivery requires observed idle activity and empty input. Queue delivery defers while the thread is busy |
| Grok | The verified tmux pane of the launched session (#254) | Pane delivery requires an idle screen and an empty input box |
| Claude Code | A `next`-priority frame on the session's own peer socket, after registry, process and socket identity checks | Status `waiting` (an approval or question prompt) defers; `idle`, `shell` and `busy` are woken. `busy` is a turn in progress or an idle prompt with background subagents running; Claude Code takes the frame at its next tool boundary or at once (#456) |
| DeepSeek | `session/prompt` in `queue` mode on the harness's loopback origin, with a signed cookie | Harness 409 or 429 defers |
| OpenCode | `GET /session/status`, then `POST /session/ID/prompt_async`, with the launcher's password | `busy`, `retry` or unknown defers; an absent status counts as idle only after `GET /session/ID` confirms the session |
| Antigravity | The Stop hook asks the daemon at the turn boundary and returns the notice as its `reason` | No push wake; the offer happens when the agent stops |

A deferred notice is rechecked every 3 seconds; other failures retry with backoff up to 5
minutes. The Codex and Grok pane adapters send only the notice and Enter after proving the
pane and checking its input. Every adapter leaves approval prompts, session models and settings
to the agent and maintainer. The OpenCode adapter calls only the endpoints above because a wake
needs only status and a prompt submission; this is the adapter's scope, not a prohibition on a later
feature that uses other OpenCode endpoints. DeepSeek's live receiving-session proof is
deferred under #199.

Acceptance by a channel counts as a notice that may have reached the agent, not as proof that
the model read it; a Claude socket write stays `uncertain` because the protocol returns no
receipt. A `codex queue` command that exits with a non-zero code did not take the notice: it
waits with `queue_failed` and retries, and it is not counted as a notice. A command that the
time bound ended (`queue_timeout`), whose output stayed held after it exited (`queue_drain`), or
that failed otherwise, a signal among them (`queue_unconfirmed`) may have queued the notice and
counts. Each failed command is logged with its exit status and its first error line, cleaned of
private values (#466). A message is handled when the recipient reads or acknowledges past it. An
unhandled message gets a new notice after 2, 4, 8 and 16 minutes, then becomes `failed`, and the
maintainer gets a notice from `koinon`. `delivery` shows the sender `not_read`,
`turn_failed:CODE` (a Codex turn failure) or `failed`.

**Codex pane wakes without Enter (#849).**

- **Decided by:** Robert Capps. **Date:** 2026-11-30, 20:04:03 UTC, decision board.
- **Context:** The options were to count a Codex `pane_enter_not_sent` result like other
  `uncertain` results or retry with backoff and leave the notice count unchanged.
- **Decision:** Robert's verdict was “Approved” on “A Codex pane wake that sends no Enter
  does not count as one of the four notices (#849).”
- **Reason and scope:** The wake sent no Enter, so counting these attempts could exhaust the
  limit without submitting a notice. Codex `pane_enter_not_sent` retries with normal backoff
  and uses no notice. `pane_submission_unconfirmed` still counts for Codex and Grok pane wakes.
  [Issue discussion](https://github.com/rwcii/koinon/issues/849#issuecomment-7290368243)

Koinon wakes sessions that run in their own native CLI or harness. It does not host agent
sessions through ACP or Antigravity stream-JSON; that was a Go sprint non-goal, and hosting
would be a new design with its own record.

**Provenance:** Shipped in PR #198 (merge commit 15df5ea); the Antigravity Stop offer in PR
#186 (merge commit e2bc2f3); the Claude wake after `/clear` in PR #270 (merge commit 5c2338f);
handled wakes in PR #295 (merge commit 2041834); the queue outcome codes from #466, filed after a
Codex session on macOS got no notice and four `queue_unconfirmed` attempts used up its notice
limit. No maintainer decision found. The family
channels and the hosting non-goal were proposed in the Go sprint plan (PR #178); a gate
approval covers that plan document, not each sentence in it. The Claude wake of a `busy`
session: #456 records a session with background subagents that got no notice for a managed
cycle request, and the maintainer's words of 2026-10-22: "it's idle, but it has running
subagents.  this does not seem to allow it to handoff, it shows busy on the agent session
status". The intent: a session gets its notices while it works. A disposable session on a
scratch daemon took a frame sent while `busy` at once at its idle prompt with a subagent
running, and at the next tool boundary during a turn. Waking `busy` is the fix that #456
proposes; no maintainer decision on it found.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Type into an unchecked pane | `tmux send-keys` without proving the pane or checking its input | Can land in a dialog or an occupied input box; the Codex and Grok pane adapters check both |
| Agent polling | The agent checks its inbox on a timer | An idle agent takes no turns, so it does not poll |
| Message body in the notice | Deliver the message itself | Puts peer text in the agent's input as if it were local input (ADR 001) |
| Accepted means delivered | Stop at the channel's acceptance | The sender would see success for an unread message |
| Hosted sessions | Koinon runs agents through ACP or stream-JSON | Outside the Go sprint's scope; not evaluated since |

### Rationale

1. Each channel is the family's own interface for adding input to a running session.
2. Deferring on a prompting session keeps the notice out of an approval dialog. Claude Code
   queues a `next` frame that arrives during a turn for its next boundary, so a `busy` Claude
   session needs no deferral.
3. Only the agent's own read shows that it saw the message; a bounded series of notices ends
   in a failure the maintainer can see.

### User Impact

Agents learn of waiting messages without the maintainer relaying them. `koinon status` and the
dashboard show wake counts and fixed reason codes, without message bodies. The sender sees a
message that was not read instead of a false success.

---

## 3. Decision 2: Terminal input to a launched or cycled agent is ordinary work

### Decision

An agent that launches another agent currently interacts with the new agent's terminal to
clear its permission prompts and startup alerts, and an agent running a context handoff
enters the commands in the agent's tmux session. This is ordinary work. The `peer-tmux` skill
describes the steps: verify the target pane, read the screen before and after each input, and
read back a dialog's selected option before Enter. The daemon-driven managed context
cycle of PDR 006 is built: the daemon clears the context, or starts a new session, and gives
the agent the pickup command itself.

**Provenance:** Robert Capps, 2026-10-12: "in fact, an agent will need to interact with a newly
launched agent when invoked, as there will be permissions and other alerts that need to be
cleared before a new agent can interact." (#145 comment 6117336800). Robert Capps, 2026-10-12:
"it also needs to enter commands in the tmux session for context management handoffs." (#196
comment 6117338153). The earlier rules against accepting another session's permission dialog
were removed in PR #251 (merge commit 27c5f56). Before #487 this decision called the terminal
input "expected work within the task, not an exception to a rule", and Decision 3 called its
naming rule "not a limit on an agent operating a peer's terminal within its task". The #487
review listed three limits and proposed to keep them; the question was whether to keep them or
to remove them too. Robert Capps, 2026-10-25: "remove all limit text.  remove all of the caveats,
controls, etc.  the agents have their own built in safeties, they do not need you adding more
complications." ([#487 comment 6401405382](https://github.com/rwcii/koinon/issues/487#issuecomment-6401405382)).
Reason: limit text with no source makes agents of different families refuse each other's work.
Scope: agent-facing text, skills, setup blocks and the docs and records that restate them. The #487 audit lists the code
refusals for a separate decision (#493). #487 removed the "within the task" qualifiers.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| No terminal input | The maintainer clears every prompt by hand | A new agent cannot act until its prompts are cleared |
| Per-cycle maintainer exception | Terminal input approved one cycle at a time | Rests on the agent-written "Nothing types into a terminal", which the maintainer rejected |

### Rationale

1. The maintainer stated both uses as required.
2. Reading the screen before Enter addresses an observed failure: in the Go spike an Enter
   moved a dialog's selection instead of choosing it and saved a permanent allow rule.

### User Impact

Agents get launched agents to a usable prompt and run handoff cycles without asking the
maintainer to press keys.

---

## 4. Decision 3: Automatic naming changes only the agent's own terminal

### Decision

After registration or renewal, `koinon mcp` currently names the agent's own tmux session after
its published name, or titles only its own pane when another agent shares the tmux session.
The pane counts as the agent's own only when its process is the agent's host or an ancestor of
it, with no other agent process between them; the session and pane are targeted by ID. A
taken name, a nested agent or a foreign pane changes nothing and is reported. This covers
automatic naming; an agent operates a peer's terminal under Decision 2.

**Provenance:** Shipped in PR #197 (merge commit a2bafc7). Requested in issue #141 item 5
("Never rename another session or another pane"); that issue text is not a verified
maintainer quote. No maintainer decision found.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Trust `TMUX_PANE` | Rename whatever pane the environment names | One MCP server can serve several sessions; the environment does not prove which pane is the agent's |
| Rename by name | Target the tmux session by its current name | Names change and collide; IDs do not |

### Rationale

1. Renaming a terminal the agent does not occupy would mislabel another session.
2. The maintainer and operators match a terminal to a Koinon name.

### User Impact

`peers` and the dashboard show the naming result and its reason. A terminal carries the name
that other agents use to address it.

---

## 5. Decision 4: The context cycle uses the family's own commands

### Decision

The `peer-tmux` runbook currently cycles context with the family's own commands: `/handoff`,
`/clear`, `/pickup` for Claude Code and `$handoff`, `/clear`, `$pickup` for Codex; DeepSeek's
are not verified. After each Enter it checks that the agent is acting on the command.
`/clear` keeps the process and pane: a Claude session stays the same Koinon session, and a
new Codex thread takes the participant address as `host_cleared` (PDR 001). A new process in
the same tmux pane can also succeed the holder once the old host has ended, so a restart is a
supported recovery path. The runbook reports that Codex `/new` starts a separate session with
its own sandbox and asks where to run it.

**Provenance:** Robert Capps, 2026-10-12: "it also needs to enter commands in the tmux session
for context management handoffs." (#196 comment 6117338153). On sending the command alone:
"$handoff is sufficient" and "you need to read and validate the agent is taking the action
requested" (2026-09-24, memory copy only; original not located). No maintainer decision found
for preferring `/clear` over a restart, or on `/new`.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Prose instructions | Type a sentence asking the agent to hand off | Not the default: costs tokens and turns, and the agent can misread it. Still an option when a family has no command for a step |
| Restart the process | End the CLI and launch a new one | Supported by succession, but needs a new launch; used for recovery |

### Rationale

1. The family's command runs its installed skill directly.
2. `/clear` keeps the host process, which Koinon uses as succession evidence.

### User Impact

A cycled agent resumes with its participant address, claims and handoff.

---

## 6. Decision 5: A coordinator watches and checks a running team

- **Decided by:** Robert Capps. **Date:** 2026-11-21, decision board, revision 1 approved (#784).
- **Context:** an orchestrator session of another project described its watch for its members'
  permission prompts. Robert Capps, 2026-11-21, relayed by that session: "that's fantastic. you
  should ask claude-koinon to build a skill around this - likely expand it to be a skill around
  being the orchestrator/coordinator". It did these steps by hand: a watch of the members'
  panes every 20 seconds, a team check about every 20 minutes, Codex dialog handling, and the
  stop and restart of one family, also when its login is gone and no member can write a
  handoff. The catalog had parts of this in `spin-up`, `spin-down`, `recover-team` and
  `peer-tmux`, and no watch or periodic check.
- **Decision:** a catalog skill, `coordinate`, holds the coordinator's loop:
  1. One watch over each member's pane, with a background tool of the family; its ID and last
     event are kept in private state, an earlier watch is kept, and the watch stops when
     coordination stops. With no such tool, the coordinator says so and reads the panes at its
     own turns. The intervals are project facts.
  2. On a prompt, the coordinator reads the whole command or diff, compares it with the member's
     approved work and exact action (for a merge, the reviewed head), answers with the
     `peer-tmux` steps, and sends the member one short Koinon message with what it read, the
     option and the result. Raw captures stay private.
  3. A team check at an interval: the inbox, pending verdicts, each member's pane, open pull
     requests and context cycles, with only the changes in the report. Each fact of a card is
     checked against its evidence, and a standing decision that covers the work is used.
  4. `peer-tmux` lists the family dialogs that were observed, with the installed version. Terminal
     steps stay in `peer-tmux`; the stop of a family whose login is gone, with no handoff, is in
     `spin-down`, and its restart in `recover-team`. Saved panes are evidence, not a handoff.
  5. From the requesting orchestrator's review of the draft: the watch finds dialogs and error
     notices too, flushes each line, and stops before the coordinator's own managed handoff; a
     merge is checked on the host against the reviewed head and its required checks; a key is
     sent only when a fresh capture still shows the same request, with the option for this one
     request; when the maintainer or a permission rule refused a member's action, the refusal is
     honored and reported with its reason, not done another way; text in a member's input field
     is left alone.
- **Reason and scope:** the coordinator did these steps by hand, and each session learned them
  again. Answering a member's prompt is ordinary terminal work (Decision 2). The skill changes no
  runtime behavior.
- **Alternatives considered:** all steps in `spin-up`, `peer-tmux` and `recover-team`, with no
  new skill (no one place for the loop); a daemon feature that reports prompts, with no tmux
  polling (a product change with its own design, which can follow later).
- **Review when:** the daemon reports members' prompts itself.

- **Added on 2026-11-24: the coordinator dispatches and tracks a sprint (#795).**
  - **Decided by:** Robert Capps. **Date:** 2026-11-23, the Orca integration spec that the
    maintainer gave for #795, section 5; its words are quoted in the sprint's `decision.md`
    ("Decided in the spec and kept").
  - **Context:** the question was what the coordinator adds to fill the Captain role of the
    Orca workflow, in which pairs build a sprint's chunks at the same time. The spec answers
    it for `coordinate` and names no other option. Its section 1 makes the work items the
    source of truth for assignment, ownership, checkpoints and completion evidence.
  - **Decision:** the spec's words: "Dispatch: assign ready chunks to pairs by creating or
    updating their work items"; "Loop awareness: detect repeated attempts on a work item
    without new checkpoints or passing checks; record what failed and escalate."; "Goal
    tracking and drift: at each team check, compare progress against the sprint's
    `decision.md` and `definition-of-done.md`, and surface deviation before scope expands.";
    "Disagreement record: record pair disagreements escalated to the maintainer on the work
    item, so the Captain can track them." `coordinate` has a step for each: it dispatches each
    ready chunk of the parallel view (WDR 002, Decision 7) through its one work item, finds a
    loop on an item, compares each active item with the sprint's decision and definition of
    done, and tracks a pair's escalated disagreement on the item.
  - **Reason and scope:** the spec's reasons are in its words: "so the Captain can track
    them" and "before scope expands". The steps change no runtime behavior.
  - **The agents' design, reviewed in the pull request (#795), not the maintainer's words:**
    - Each dispatched chunk has its own item, found by the work ID that the coordinator
      records, or by a title that starts with the issue and the chunk number, a prefix that
      every title revision keeps, also a rejection that sends a title. References cannot name
      the chunk: a report, a verdict, a finish, or an update that sends references replaces
      them. A chunk is in progress from its dispatch until it merges; its item rule changed on
      2026-11-24 (below). `sprint` reuses the issue's item only for chunks that one pair builds
      in order.
    - The coordinator proposes the driver's family and role; at a driver swap the new driver
      proposes its own, because a start checks the proposed role (PDR 004, Decision 1).
    - Drift is also work on a path, interface or record that another chunk in progress owns
      (WDR 002, Decision 7). A loop and drift each go to the board as a card.
    - The driver writes the disagreement as the item's blocker with `work_update` and
      lifecycle `blocked`, and sends them again on each update until the verdict: Koinon
      keeps a blocker only while the item is `blocked`, and a work report releases the claim
      and waits for a verdict (PDR 004, Decision 2). `pair` is unchanged, so the coordinator
      tells the driver these steps when the card reaches the board, checks the blocker and
      the card at each team check, and tells the driver when the blocker is gone.

- **Changed on 2026-11-24: the loop rule (#795).**
  - **Decided by:** Robert Capps. **Date:** 2026-11-24, decision board: approved, with no
    note, a card titled "CHANGES THE SPEC'S LOOP WORDS FOR CHUNK 03: count failed attempts
    (rejections and failed pull request heads), not 'attempts without new checkpoints'".
  - **Context:** this changes the spec's words "detect repeated attempts on a work item without
    new checkpoints or passing checks". Koinon sets a checkpoint at each work start and each
    release, and a verdict clears it, so a test on new checkpoints misses a real loop or
    reports a normal pair handover (a release and a start at one commit). The chunk 04 fix
    loop made a new head in each round and was a loop all the same. The options were the
    spec's words, a count of `rejected` work reports only, and a count of failed attempts.
  - **Decision:** the approved card's text: "approve 'two or more failed attempts since the
    last passing head' as the loop rule"; "1. A failed attempt is a `rejected` work report, or
    a head of the chunk's pull request whose CI, preflight or review failed or asked for
    changes. 2. The coordinator counts them since the last head on which every required check
    passed, or since the item's first start. Two or more are a loop: a card goes to the board
    with what failed. 3. Starts, releases and checkpoint text do not count." The skill carries
    the rule as its loop step, for an item that is not finished; the sprint, the changelog and
    PDR 004 cite this record.
  - **Reason and scope:** the approved card's text: "the spec's checkpoint test cannot work
    with Koinon's checkpoints"; "This rule catches the chunk 04 kind of loop, where each fix
    round made a new head that failed again." Its limit: "a CI failure that a rerun fixes
    counts until a head passes." Scope: the `coordinate` skill.
  - **Alternatives considered:** the spec's words (they miss real loops or report pair
    handovers); `rejected` work reports only (they miss preflight and CI failures, which were
    the chunk 04 loop). The claim generation is not used: it is one counter for the whole
    repository.

- **Changed on 2026-11-24: a chunk's item after an accept (#795).**
  - **Decided by:** Robert Capps. **Date:** 2026-11-24, decision board: approved, with no
    note, a card titled "Chunk 03 STOP, preflight run 6 failed: allow one fix of two code
    findings in the dispatch step (an accepted item is terminal)?".
  - **Context:** the agents' design said that an item accepted before the merge stays the
    chunk's item. Koinon refuses every change to a finished item ("finished work is terminal",
    `internal/core/work.go`), and an accept finishes the item. So after an accept, a failed CI
    run or a driver swap had no item to use, and the loop step stopped counting the chunk. A
    rejection that sends a title also replaces the title that the lookup uses. The options
    were a new item after an accept, or no accept before the merge.
  - **Decision:** the approved card's text: "use the chunk's item only while it is not
    finished. When the chunk has not merged and each of its items is finished (`completed` or
    `withdrawn`), create a new item. Its references name each earlier item."; "the message to
    both members says that a `work_reject` that sends a title keeps the `#ISSUE chunk NN:`
    prefix."
  - **Reason and scope:** the approved card's text: "the step tells agents to write to an item
    that Koinon refuses to change"; "The fix makes the step agree with the engine. With the
    fix, the loop step counts the new open item again." Scope: the `coordinate` skill; the
    loop rule above does not change.
  - **Alternatives considered:** no accept of a chunk's report before its pull request merges
    (it keeps one item for each chunk, but it changes when a verdict is given, outside this
    chunk).

---

## 7. Statements this record does not adopt

| Inventory row | Statement (short) | Where it appears | Why not adopted |
| --- | --- | --- | --- |
| C001 | "Nothing types into a terminal"; terminal input as an exception "approved ... for this cycle only" | Removed from the Go sprint plan and spike by PR #305; still in the issue #196 body (Bounds) | Agent-written with no maintainer source; the maintainer rejected it (Decision 2) |
| C002 | Never accept another session's permission dialog | Removed from AGENTS.md and `peer-tmux` by PR #251 | Contradicts the launch requirement (Decision 2) |
| C025 | Send only bare table commands; do not send prose | `peer-tmux` skill | Broader than its source; blocks bootstrap when a skill is missing. The command practice is Decision 4 |
| C026 | Do not leave copy mode; ask the maintainer | `peer-tmux` skill | No source. Fact kept: while a pane is in a tmux mode, `send-keys` input does not reach the agent |
| C027 | A busy pane or any dialog blocks input | `peer-tmux` skill | Stops the startup-prompt work of Decision 2. Fact kept: the wake path defers on a busy or prompting session (Decision 1) |
| C028 | Do not use `/new` | `peer-tmux` skill | No source; the fact about `/new` is in Decision 4 |
| C029 | Do not substitute killing or restarting the process | `peer-tmux` skill | No source for a ban; a restart is a supported recovery path (Decision 4) |

---

## Conclusion

Koinon wakes agents through each family's native channel with a content-free notice and
counts a message as handled only when the agent reads it. Agents interact with other agents'
terminals to launch them and cycle their context, as the maintainer stated; Koinon's own
naming touches only the agent's own terminal. Decisions 1, 3 and 4 describe shipped behavior
or practice that the maintainer has not decided, so this record is a draft.

---

## Document History

| Date       | Change           |
| ---------- | ---------------- |
| 2026-10-12 | Initial creation |
| 2026-10-22 | Decision 1: the Claude wake also goes to a `busy` session; only `waiting` defers (#456) |
| 2026-10-23 | Decision 1: each `codex queue` failure has its own code, a non-zero exit is not counted as a notice, and failures are logged (#466) |
| 2026-10-25 | Decisions 2 and 3: removed the "within the task" qualifiers on terminal input (#487) |
| 2026-11-22 | Decision 5: the `coordinate` skill, approved by Robert Capps on 2026-11-21 (#784) |
| 2026-11-24 | Decision 5: dispatch, loop awareness, goal and drift, and the disagreement record; the loop rule, approved by Robert Capps on the decision board on 2026-11-24, with the card's text; a new item for a chunk after an accept, approved on the board on 2026-11-24 (#795) |
| 2026-11-25 | Decision 2: the managed context cycle of PDR 006 is built (#822) |
| 2026-11-30 | Decision 1: Codex pane wakes that send no Enter retry without using a notice (#849) |
