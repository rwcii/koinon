---
pdr: "007"
title: "Human Decision Board"
status: draft
created: "2026-10-12"
updated: "2026-12-14"
authors:
  - "Robert Capps"
reviewers: []
supersedes: ""
superseded_by: ""
related_adrs:
  - "001"
related_pdrs:
  - "004"
  - "005"
tags:
  - ux
  - flow
  - content
  - notifications
---

# PDR 007: Human Decision Board

**Date:** 2026-10-12
**Status:** Draft
**Authors:** Robert Capps

---

## Executive Summary

The maintainer currently approves or declines agent decisions on a board that only one agent
family can read. Issue #206 asks for a
decision board in the Koinon dashboard: agents create and update decision items, only the
human records a verdict in the dashboard, and every family reads the verdict record itself.

The board is built (#206; PRs #353, #358 and #360). Its plan
(`docs/sprints/2026-10-12-decision-board/`) was reviewed, and the maintainer approved it (Gate B)
on 2026-10-13 (#206 comment 6150911355). The decisions below are what
#206 requests. #206 says its settled points "were settled with the requester"; that sentence
is agent-written and the requester's original words were not located.

---

## Table of Contents

1. Problem Context
2. Decision 1: A dashboard board of daemon-owned rows and agent-written items
3. Decision 2: Only a maintainer action records a verdict; a later text change reopens the item
4. Decision 3: Command code blocks hold printable ASCII only
5. Decision 4: Each recipient reads the verdict record once
6. Decision 5: A card that changes an earlier decision says so, and names its review
7. Decision 6: Compact replies on `decision_close` and `decision_edit`, opt-in `summary` on `decision_get` (#1041, #1050)
8. Conclusion
9. Document History

---

## 1. Problem Context

### The Problem

A verdict on the current board reaches one family only; the maintainer repeats it in other
agents' terminals, or an agent relays it and may copy it wrong.

### Product Requirements

From #206's twelve requirements, in short:

1. Daemon-filled agent rows: name, busy/idle/unknown, work in progress, context used and
   limit or "not reported", and the decision refs each agent waits on.
2. Agent-written decision items, `fyi` items with Dismiss only, manual work sorted first,
   line breaks shown in context and recommendation.
3. Human-only verdicts with a snapshot of what the human saw.
4. Printable-ASCII command boxes.
5. Delivery of each verdict to each named recipient once, an archive, and a waiting query.
6. Loopback dashboard only (#206); since PDR 009, also a maintainer client through `koinon mcp
   --maintainer`. No credentials, keys, personal data, session IDs or peer bodies.
7. Since #537: feedback on a decision item, Acknowledge on an `fyi` item, and a task kind for
   the maintainer's own work, which waits with Completed, Declined and Provide feedback.

### Scope

Covers the board's items, verdicts and delivery. Inventory rows: C079, C080, C081. It does
not cover agent-to-agent work verdicts (PDR 004) or dashboard rooms (PDR 005); how agents
are told that dashboard input comes from the maintainer is in PDR 005.

---

## 2. Decision 1: A dashboard board of daemon-owned rows and agent-written items

### Decision

The board lives on the loopback dashboard. The daemon fills the agent rows from its own
session, claim and context data; agents do not write them, and the rows have no role, group
or order. Agents create and update decision items (ref, order, title, where, agent text,
context, recommendation, kind, optional commands, `relayTo`). An item follows the lifecycle
active (waiting for a verdict), returned (the maintainer's feedback is back with the author;
#537), in progress (approved; the agent does the work and closes it), archive (closed,
declined, completed, acknowledged, dismissed or withdrawn; readable by reference) and deep
archive (after 30 days, moved to a log file; nothing is deleted, and it can be restored). An
agent withdraws an active or returned item that no longer needs the maintainer (the work is done, a newer item
supersedes it, it was answered in chat, or it is no longer valid): the item's author, a session
of the author's participant or a named recipient, at the revision it read, with a reason. The
withdrawal is not a verdict; the item keeps it in its history, and a restore reopens the item. The board does
not fail at a fixed number of items. An item is one of three kinds (#537): a `decision` item,
a `task` (work that the maintainer must do) and an `fyi` item (information). A waiting query
lists active decision items and tasks, and the board shows tasks first. An `fyi` item has only
Acknowledge, which archives it, tells its recipients that the maintainer read it, and is not an
approval; an fyi that needs an answer is a decision item or a task. The `ACTION FOR YOU` title
marker on an `fyi` item, from the existing board design, is retired: the upgrade makes each open
one a task. Card text (context, recommendation and comments) is rendered from
Markdown, code and commands appear in code blocks, and agents write card prose in ASD-STE100
Simplified Technical English. Agents use one card form, which the guide's Decisions section
gives (#562): the title is the action; the context is short facts, each with its source and
date; the recommendation has the heading "Recommendation:", then What, Why, Fast or complete,
Fix loop and On track, in that order, then, each only when it has relevant data, Corrections from the peer,
Open disagreements, Other options and A separate choice, which you can add to any option
(#582). Fix loop starts with "yes" or "no", then the number of fix rounds on the deliverable so
far and the references of its earlier cards; "yes" when the card asks for another fix, retry or
exception because an earlier fix of the same deliverable did not close it. On track starts with
"on track" or "off track", then the task, goal or deliverable that the work belongs to and where
it was assigned or approved; "off track" when the card asks for, or the agent already started,
work that nobody assigned or approved, and the card then names that work, says that nobody
approved it and where the agent looked for an approval. On track is about scope, not delay
(CARD-LOOP-SCOPE, #638). ASD-STE100 applies to the sentences, and the form stays.
The tool field text and the command usage give the form at each write, and the daemon checks the
text of each `decision` item that an agent creates or edits. The reply has `form_notes` when the
context is not a list or is over 2500 characters (with a soft-target advisory note over 1200
characters), when the heading or a label is missing or out of order, when Fix loop or On track
does not start with one of its answers, when any non-fenced paragraph or list item exceeds 300
characters, or when the recommendation is over 3000 characters (with a soft-target advisory note
over 1500 characters). The 2500/3000-character ceilings stay for rare exceptions and are not
targets to fill (#1048). A note refuses nothing and changes
no state; the author corrects the card with `decision_edit` (CARD-FORM-AT-WRITE-635, #635).
A `decision` or `task` card that leaves its recipients out and has none also gets a form note;
Decision 4 holds that note (#805). An `fyi` card that carries non-empty `commands` or a
non-blank `recommendation` also gets an advisory form note warning that `fyi` does not enter
the waiting decision queue (#1062).

**Provenance:** Requested in #206 (issue body, requirements 1, 2, 5, 6, 8, 10, 11, 12 and
the settled point on rows); a request record. Agent withdrawal: requested in #504 (issue body,
2026-10-26: stale cards "pile up", and "The maintainer had to sort them by hand"); Robert Capps,
2026-10-26: "resolve 504 and 505". Intent: the board shows only what still needs the
maintainer, and an agent removes a card it no longer needs without moving that work back to
the maintainer. Kinds and actions: Robert Capps, 2026-10-27: "the decision board needs an option to approve, decline, or 'provide feedback'. provide feedback providing guidance where approve or decline would be misleading. the FYI also is not very useful as it stands. I get tasks placed here, where I have to 'dismiss' is the only option to close or acknowledge an issue. valid options should be acknowledge. tasks should be in the waiting category with, completed, decline, or 'provide feedback' as options." ([#537](https://github.com/rwcii/koinon/issues/537));
the design, with the answers to its four questions, approved on the decision board
(BOARD-VERDICTS-537). The answers: feedback returns the card to its author ("agreed, your
recommendation is correct"); a task kind replaces the "ACTION FOR YOU" prefix ("I agree");
Acknowledge on an fyi tells the author ("yes"); the other uses keep their current behavior, and
the full design goes on one card ("agreed"). Intent: each
action says what the maintainer means; work for the maintainer waits as a task with its own
actions, and an fyi item is acknowledged, not dismissed. Using the existing board's UI design:
#206 comment 6065771626, 2026-10-08: "let's also apply the current decision board skill UI
design to the dashboard." (posted from the maintainer's account without agent framing;
authorship not otherwise verified). Card text: Robert Capps, 2026-10-12: "card comments should be
formattable in markdown. code should be displayed in code blocks so it's readable, and all
prose should be in asd-ste100" (#206 comment 6119203856). Card form: Robert Capps, 2026-10-29,
relayed by a session of another project: "we need to add some guidance to agents using koinon, not leave it up
to the agent to make it up." (#562); the form, with its guide text, approved on the decision
board (CARD-FORM-562). Context: the guide gave no card form, and the cards of another
project changed their headings and sentence form between revisions. The other option, a catalog
skill for the form, was not chosen: a second copy can drift. Intent: every agent
writes a card in the same form, so the maintainer reads each card the same way. Labels after
Fast or complete: approved on the decision board, Robert Capps, 2026-10-31, with the note "add
them as standard options, but they don't all need to be present in ALL cards if there is no
relevant data." (CARD-LABELS-582, #582).
Intent: each card gives these parts under the same labels, and a card leaves out a label that
has nothing to say. Card form at the write:
- **Decided by:** Robert Capps, 2026-11-07, on the decision board, "approved", with no note.
- **Context:** cards had drifted from the form, and the form text had not changed. The form was
  only in the guide, which a session reads once and can lose at a compaction. Robert Capps: "the
  point of koinon is to allow agents to run semi-autonomously. I won't be there to prompt it to
  re-read every time it compacts." The question: how the form reaches an author with no prompt.
  The card's separate choice, a message after each compaction to read the guide again, was not
  taken, so its default applies: no message.
- **Decision:** the form goes into the tool field text and the command usage, and the replies
  carry `form_notes`.
- **Reason and scope:** the tool text and the reply come with each write, in each family. The two
  sizes come from the cards with a list context since 2026-10-31: 75% have a context under 2280
  characters and a recommendation under 3114. A note does not refuse, under "remove all limit
  text" (#487), so an agent can leave a note unanswered. Scope: the text form notes are for
  `decision` items; tasks and fyi items get none. The recipients note on `decision` and `task`
  cards is in Decision 4 (#805); it is the agents' design, not part of this decision. The
  advisory `fyi` note for non-empty `commands` or `recommendation` is a separate 2026-12-13
  maintainer decision recorded below (#1062).
- **Review when:** agents leave notes unanswered and cards drift again.

Card density and soft-target advisory notes (#1048, PR 1 of the two-PR approval):
- **Decided by:** Robert Capps, 2026-12-12, in terminal direction (17:33–17:35 UTC) and on the
  decision board (17:42:41 UTC, `"approved"`, with no note — covering both PR 1 below and PR 2
  under "dashboard card progressive disclosure" at the end of Decision 1).
- **Context:** Robert Capps reported that recent decision cards had become "dense, and super
  long. not asd-ste100, not easily understood or actioned. lots of dense run together paragraphs"
  and directed: "it's good to have large maximums, but there's no need to fill it up." The
  question was how to curb dense, ceiling-filling cards without lowering the 2500/3000-character
  maximums. The two options were: (1) keep the 2500/3000-character ceilings and add non-refusing
  advisory `form_notes` for dense paragraphs and soft length targets, or (2) lower the hard
  ceilings. Robert Capps's terminal direction ruled out lowering the hard ceilings and his board
  approval selected option (1).
- **Decision:** Keep the 2500-character context and 3000-character recommendation ceilings, and
  add non-refusing advisory `form_notes` for soft length targets and dense blocks, with matching
  guidance in the write field text, `koinon guide`, and the `card` skill. The specific advisory
  thresholds (`1200` context characters, `1500` recommendation characters, and `300` characters
  per non-fenced paragraph or list item) are the agents' design approved on the board ("Keep the
  2500/3000-rune ceilings in `internal/core/decision_form.go`. Add non-refusing advisory
  `form_notes` for dense run-together paragraphs (>300 runes on one line/paragraph) and soft
  target lengths (>1200 context / >1500 recommendation).").
- **Reason and scope:** Guides agents toward short, active ASD-STE100 bullets at write time
  without blocking legitimate complex cards. Applies to `decision` cards in `CardFormNotes`.

Advisory `fyi` guardrail note and `kind` clarity (#1062):
- **Decided by:** Robert Capps, 2026-12-13 07:20:31 UTC, on the decision board (revision 1,
  `"approved"`, with no note; the same board approval covers both this entry and PDR 005
  Decision 5).
- **Context:** Field report relayed by an Antigravity session of another project in #1062 (2026-12-13): an agent filed a
  refused-action blocker as `kind: "fyi"` with `commands` and a `recommendation`; because `fyi`
  cards skip the waiting decision queue, the blocker went unseen. The other option listed on the
  card was: "Reject `fyi` cards with commands/recommendation as hard errors: breaks existing
  callers; advisory `form_notes` matches Koinon's card-form pattern."
- **Decision:** The recommendation that Robert approved (revision 1) says:
  > Build and merge #1062 as one small PR (`fix/1062-decision-kind-clarity` -> `develop`):
  > 1. Add an advisory `form_notes` warning when `kind == "fyi"` carries non-empty `commands` or `recommendation` (`internal/core/decision_form.go`, `decision_routes.go`, tests).
  > 2. Clarify `kind` (`decision` vs `task` vs `fyi`) in `decision_create` schema (`internal/mcp/decision_tools.go`), `internal/mcp/server.go`, `internal/setup/guide.go` (core, `--section decisions`, `--agent agy --section family`), `agents/skills/card/SKILL.md`, and `agents/skills/coordinate/SKILL.md`.
  > 3. State explicitly in the guide and AGY family section never to ask the maintainer plain-text chat questions (including yes/no or scheduling questions); always file a `decision` or `task` card.
- **Reason and scope:** Prevents blockers from disappearing into `fyi` without refusing any
  card; applies to `fyi` creates and edits carrying non-empty `commands` or a non-blank
  `recommendation`, and clarifies `kind` across the schema, CLI usage, guide, and skills.

Fix loop and On track:
- **Decided by:** Robert Capps, 2026-11-09, on the decision board, "approved", with no note.
- **Context:** Robert Capps: "I see claude consistently get stuck in an infinite fix loop." Many
  cards on a local board asked for one more fix, retry or exception after earlier fixes of the
  same deliverable. On the meaning of on track: "I'm mostly concerned that the agent is working
  on something that is not on its current set of tasks/goals/deliverables, or if it has decided
  on its own to take on additional unsanctioned/unapproved work and is trying to justify it
  through opaquely worded decision records. While I'd love to know if it's delayed in meeting its
  goals, that's not my intention for the on track question." The question: how a card shows a
  fix loop and work outside the assigned or approved scope. Not taken: a dashboard highlight of
  the answers.
- **Decision:** two required labels after Fast or complete, Fix loop and On track, each starting
  with a fixed answer, and `form_notes` for a missing label or an answer that is not one of them.
- **Reason and scope:** each card states both facts in a fixed place, where the maintainer sees
  them first. The answers are the author's statement: the daemon checks that they are present and
  in the fixed words, not that they are true. A note refuses nothing. Existing cards do not
  change. Scope: `decision` items.

The `ACTION FOR YOU` marker: Proposed in the #206 plan; approved with the plan at Gate B (#206 comment 6150911355); retired by #537. Lifecycle: Robert Capps, 2026-10-13:
"we don't build systems that fail at some arbitrary limit. closed items should be archived.
after 30 days, archived items should be moved to a log file in case an old decision needs to
be resurrected. nothing gets deleted, but the lifecycle becomes active > in progress >
archive > deep archive" (#206 comment 6150321526); the meaning of each state was confirmed
in #206 comment 6150362521. Intent: the board keeps working as it grows, and no decision is
lost.

**Provenance (spoken alert, SPEAK-SCOPE-553):**

- **Decided by:** Robert Capps, on the decision board (revision 1), "approved".
- **Date:** 2026-10-28.
- **Context:** #553. Robert Capps asked: "can we make it distinct per project?", and chose that
  the speech runs in the browser. The alert speaks when a decision or task starts to wait, and
  names its repository. The question: one switch for all repositories, or one for each.
- **Decision:** one switch on the Settings page for every repository on that Koinon instance;
  the browser keeps it. The note: "One switch for all repositories running on that Koinon
  instance. We may change this later, but let's keep it simple for now."
- **Reason and scope:** each alert names its repository, so it is distinct for each project; a
  switch for each repository adds a list to maintain. The decision covers the switch only.
- **Review when:** Robert Capps wants to mute one repository.

**Provenance (dashboard card progressive disclosure, #1048, PR 2 of the two-PR approval):**

- **Status:** In force.
- **Decided by:** Robert Capps, 2026-12-12 17:42:41 UTC (two-PR approval, `"approved"`, with no
  note) and 2026-12-12 19:05:06 UTC (branch approval confirming `app.js` collapse-state
  persistence and `open`-by-default `Earlier approved recommendations`, `"approved"`, with no note).
- **Context:** On 2026-12-12 17:33 UTC in the terminal, Robert Capps reported that recent decision
  cards had become "dense, and super long. not asd-ste100, not easily understood or actioned. lots
  of dense run together paragraphs." In `internal/core/web/decisions.html`, every section
  (`Context`, `Earlier approved recommendations`, `Agent text`, `Withdrawals`, `Recipients`)
  expanded inline before or around `Recommendation` and the verdict buttons. The question was how
  to keep every section accessible on the card without burying `Recommendation`. Options considered
  were: (1) keep `Recommendation` and `Commands` inline while wrapping secondary sections in
  `<details>` progressive disclosures, or (2) keep all sections expanded inline.
- **Decision:** Robert Capps answered `"approved"` (with no note) on 2026-12-12 17:42:41 UTC to
  the two-PR proposal whose PR 2 text stated: "In `internal/core/web/decisions.html`, show
  `Recommendation` and `Commands` first and wrap secondary sections (`Context`, `Prior`,
  `AgentText`, `Withdrawals`, `Recipients`) in `<details>` disclosures." On 2026-12-12 19:05:06
  UTC, Robert Capps answered `"approved"` (with no note) to the follow-up proposal confirming the
  exact layout and refresh persistence: keep `Earlier approved recommendations` right above
  `Recommendation` in `<details class="card-section" data-key="prior ..." open>` (preserving
  Decision 5 visibility with 1-click collapse), show `Recommendation` and `Commands` inline, wrap
  `Context`, `Agent text`, `Withdrawals`, and populated `Recipients` (`open` when any recipient is
  unresolved; empty-recipients warning stays inline) in `<details>` below `Commands`, and update
  `internal/core/web/static/app.js` to save and restore both `true` and `false` `d.open` states
  for `details[data-key]` across live refreshes.
- **Reason and scope:** Surfaces the recommendation, commands, and recipient warnings immediately
  on desktop and phone while keeping supporting context one click away and ensuring collapsed
  default-open disclosures stay collapsed across live refreshes. Covers active, returned, and
  in-progress cards as well as archived/withdrawn read-only lookup pages that share the `body`
  template (`internal/core/web/decisions.html`, `internal/core/web/static/app.css`, and
  `internal/core/web/static/app.js`). Does not cover verdict-history `<details>` snapshots
  (`decisions.html:27-30`), which are unchanged.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Keep the single-family board | Relay verdicts by hand | The problem #206 names |
| A title marker for manual work | `ACTION FOR YOU` on an `fyi` item (the #206 plan) | Retired by #537: an `fyi` item has one action, and the maintainer's work needs Completed, Declined and Provide feedback |
| Keep all card sections expanded inline | Show full `Context`, `Earlier approved recommendations`, `Agent text`, `Withdrawals`, and `Recipients` inline | Buries `Recommendation` and verdict buttons on dense cards (#1048) |

### Rationale

1. The dashboard already serves every family and has login, CSRF and audit.

### User Impact

The maintainer sees all agents and open decisions on one page in the dashboard.

---

## 3. Decision 2: Only a maintainer action records a verdict; a later text change reopens the item

### Decision

A verdict is `approved`, `declined` or `feedback` on a decision item, `completed`, `declined`
or `feedback` on a task, and `acknowledged` on an `fyi` item (#537); an earlier `dismissed`
verdict on an `fyi` item stays in the history. It has its time (`at`; #206 calls it
`verdictAt`), a note, an audit record, and a `snapshot` (#206's `verdictOn`): a copy of the
title, context, recommendation and commands the human saw. The note is optional, except for
feedback, where it is the maintainer's guidance. Approve moves the item to in progress.
Feedback approves and declines nothing: it returns the item to its author, who changes it into
a new revision, which waits for a new verdict, or withdraws it; an item can get feedback more
than once. Each other verdict archives the item.
No agent interface (MCP, CLI or bearer API) writes a verdict field. A maintainer action does:
an authenticated dashboard action, or a `decision_verdict` call of a maintainer client through
`koinon mcp --maintainer` with its maintainer token (PDR 009, Decisions 3 and 4), with no
further check under the same-user trust model (PDR 005, Decision 3). Each verdict records its
client as `via`: `dashboard` or `mcp:NAME`. Decided text
stays unchanged in ordinary use. When the facts around a decision change, the text can change:
the change reopens the item for a new verdict, and the record keeps every earlier verdict with
the text it was given on. A concurrent edit cannot make a verdict apply to unseen text. This
covers the maintainer's verdicts on this board, not agent-to-agent work verdicts (PDR 004).

The board shows which card and which computer a verdict is for (#800). Its title names this
computer, by its link name or, without one, its host name ("Decisions on COMPUTER"). Each
verdict form shows "Answer REFERENCE, revision N, on COMPUTER" above buttons that name the
reference. The board's card list does not refresh while the pointer is over a card or any part
of a text selection is in the list, so a click does not land in another card's form. The
pointer hold applies only when the main pointer can hover (`(hover: hover)`): after a tap, a
touch screen keeps `:hover` on the card until the next tap, which would stop the refresh with
no pointer there. The audit record of a dashboard verdict names the Host of the page that
posted it.

**Provenance:** Requested in #206 (issue body, requirements 3 and 4, and the settled point
on verdict writes); a request record, original words not located. The concurrent-edit
guarantee: Proposed in the #206 plan (criterion 4); approved with the plan at Gate B (#206 comment 6150911355).
Text changes after a verdict: Robert Capps, 2026-10-13, on the statement "A decision's text
can't change after your verdict.": "it can, if the facts surrounding the decision dictate a
change.  but in general use, they do not." Asked whether the item then reopens for a new
verdict: "yes, reopen it for a new verdict.  history of decisions is carried on the record."
(#206 comments 6148016252 and 6148194337). Intent: a verdict always matches the text the
maintainer saw, and the history stays on the record. The verdicts of each kind and the return
of an item with feedback: Robert Capps, 2026-10-27, on #537 (quoted in Decision 1), and the
answer "agreed, your recommendation is correct" on the state after feedback
(BOARD-VERDICTS-537). Intent:
feedback hands the item back to its author for a revision; it is not a verdict that closes the
question.

**Provenance (2026-11-27, #800):**

- **Status:** In force.
- **Decided by:** Robert Capps.
- **Date:** 2026-11-27.
- **Context:** on 2026-11-23 (v0.13.3), a note that Robert Capps typed for a card of another
  computer's board was stored on this computer's card `c04-exact-target` as a decline. The
  verdict action stores the verdict on the card that the posted form names, and the records
  could not show which page sent it. Two paths can put a click in the wrong form: the board's
  title did not name its computer, which only the small connection line showed ("Host NAME"),
  so two computers' boards look alike; and the 5-second refresh replaced the card list while
  the pointer was over it. The question: close both paths, or only name the computer and the
  card.
- **Decision:** on the decision board, "approved", for the recommendation "Close both paths to a
  wrong-card verdict in one PR": the board names its computer, each verdict form shows "Answer
  REFERENCE, revision N, on COMPUTER" and each button names the action and the reference, the
  list refresh also holds while the pointer is over a card or a text selection is in the list,
  and the verdict's audit record adds the Host of the page that posted it.
- **Reason and scope:** the recommendation's reason: a verdict is the maintainer's instruction
  and approval (PDR 005, Decision 3), so a verdict on a card that the maintainer did not read
  can decline or approve work that the maintainer never saw, and the cause of #800 cannot be
  found from the records. The scope is the decision board's page and list, and the audit
  record of a dashboard verdict; the other views keep their refresh. A held refresh shows
  older data while the pointer rests on a card. On a touch screen no pointer rests on a card,
  so this hold does not protect a tap; that is a separate decision.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Agents relay verdicts | A peer writes the verdict it was told | #206: the record is the authority, not a peer's relay |
| A separate human-identity check | Extra authentication beyond the dashboard login | #206 settled point: no further check under the same-user model |
| Editable after verdict, verdict kept | Update the item and keep the verdict | The verdict would no longer match the text the human saw |
| Frozen after verdict | New facts need a new item | Robert Capps, 2026-10-13: the text can change when the facts change |
| Only name the computer and the card | No change to the refresh | Not chosen on 2026-11-27 (#800); the recommendation's reason: a list that moves at a click can still put the click in another card's form |

### Rationale

1. A verdict written only by the maintainer, in the dashboard or a maintainer client (PDR 009),
   on the revision the human saw, means what the human saw; a later change asks for a new
   verdict.

### User Impact

The verdict actions exist only for the maintainer, in the dashboard or a maintainer client
(PDR 009); agents read verdicts but cannot set them.
When the facts change, an agent edits the decided item; it returns to the board for a new
verdict, and the earlier verdict stays in its history.

---

## 4. Decision 3: Command code blocks hold printable ASCII only

### Decision

Each command appears in its own code block with a copy action and holds printable ASCII only.
Code blocks in card text that are shown only to read are not limited by this rule.
The page does not show an entry with a zero-width, bidirectional or look-alike character, so
the human pastes what they see. The plan rejects such commands on write, hides them on read, and
does not let a hidden command be approved as displayed. A valid command that needs non-ASCII
text cannot be shown in a command box under this rule.

**Provenance:** Requested in #206 (issue body, requirement 7). Robert Capps, 2026-10-12: "yes,
next item", keeping the printable-ASCII check for code blocks that the maintainer copies into a
terminal ([#306 comment 6119251724](https://github.com/rwcii/koinon/issues/306#issuecomment-6119251724)). Reject on write and hide on read: Proposed in the #206 plan (criterion 6); approved with the plan at Gate B (#206 comment 6150911355).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Show any Unicode | Display commands as written | Invisible or look-alike characters can make a pasted command differ from the shown one |
| Mark suspicious characters | Show the command with warnings | #206 asks that such entries not be shown |

### Rationale

1. What the human copies is what the human read.

### User Impact

Command boxes show plain ASCII. A command with other characters is refused when written.

---

## 5. Decision 4: Each recipient reads the verdict record once

### Decision

Each new verdict, an `fyi` acknowledgement included, reaches each named recipient (#206's
`relayTo`) and the item's author (#537) once, with no loss and no
duplicate record; the notice can repeat. A recipient that does not resolve is flagged, and
its delivery is recorded as skipped with the reason. A `decision` or `task` card that leaves
its recipients out and has none gets a form note in the create or edit reply, because its
verdict reaches only its author and the board shows no agent for it; an explicit empty list,
for a card that no other agent acts on, gets none (#805). Each recipient has a durable delivery record with an
acknowledgement. The content-free wake notice carries the verdict ID; it can repeat after a
crash, and the receiver ignores an ID it has handled. Each agent reads the verdict record
itself through an interface every family can use. The records are stored data that agents
query in bounded pages through Koinon; agents get decision status from those queries, not
by reading or parsing the dashboard HTML. A reopen does not cancel an unacknowledged delivery.
A read of a decided item, the pending list and the verdict notice also tell the agent how to
record the decision, other than an `fyi` acknowledgement: in the ADR, PDR, WDR or sprint
document that holds the rule, in the pull request that does the work, with the decider's name,
the date, the context, the decision, the reason and scope, and the condition for a review
(#623; WDR 001, Decision 7). Koinon writes no record file. The item read gives the verdict with
its card text. `koinon decision export --as FAMILY:ID PATH` writes every item, live and deep-archived, as JSON
lines to a new private file outside a Git work tree, which a person or CI can read without the
daemon (#589). Repository text names a decision by its reference, never by its verdict ID,
which exists only in this machine's store. How a project cites its decisions is that project's
own rule; Koinon's own repository follows WDR 001, Decision 7 (#580).

A recipient `NAME@COMPUTER` on a paired computer is a remote recipient (PDR 011, Decision 2,
amendment BOARD-LINK-746). Its verdict delivery is recorded at the card's computer, with the
pair ID, and waits there for the agent's acknowledgement. The agent hears of a new card, each
change and each verdict through a short notice with no card text, and reads the card and
acknowledges at the card's computer over the link. A name for a computer that is not paired
is flagged with `link_computer_unknown`.

**Provenance:** Requested in #206 (issue body, requirement 9 and the settled point on
delivery); a request record. Stored, queryable
records: Robert Capps, 2026-10-13: "are agents reading the HTML, or are the decision records a
dataset they can query efficiently?  I ask, because this was an issue in the original
incarnation, the page grew unbounded and each agent had to pull down a full html file and parse
it to get status of decisions." (#206 comment 6148016252). Intent: an agent's cost to read
decision status does not grow with the board.

Before #487 this decision also said "Delivery or acknowledgement does not show that an action
was done.", from the plan's criterion 8 ("Not proof that an action was performed"), which Gate B
approved with the plan (#206 comment 6150911355); no maintainer words on it were found. The
#487 review listed three limits and proposed to keep them; the question was whether to keep
them or to remove them too. Robert Capps, 2026-10-25: "remove all limit text.  remove all of the
caveats, controls, etc.  the agents have their own built in safeties, they do not need you
adding more complications."
([#487 comment 6401405382](https://github.com/rwcii/koinon/issues/487#issuecomment-6401405382)).
Reason: limit text with no source makes agents of different families refuse each other's work.
Scope: agent-facing text, skills, setup blocks and the docs and records that restate them. The #487 audit lists the code
refusals for a separate decision (#493). The command boxes (Decision 3) and ASD-STE100 card prose
(Decision 1) keep their sources and stay.

The recipients note: a defect found during use on 2026-11-24 (#805, a request record; the
agents' design, with no maintainer decision). A stop card was created with no recipients, and
Robert Capps saw that no agent was tagged on it. A verdict on a card with no recipients goes
only to its author (#537).
The note does not refuse the card, under "remove all limit text" (#487). Alternatives
considered: refuse a decision or task card with no recipients, which #487 rules out; add the
author as a default recipient, which changes nothing because the author already gets the
verdict; also note an explicit empty list or an fyi card, which would note a card that an
author made with no recipients on purpose. Limit: whether a card's empty list was explicit is
not stored, so an edit that leaves `recipients` out of such a card gets the note; the author
sends the empty list again.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Wake only | Send a notice and no stored record | A lost wake loses the verdict |
| Peer relay | One agent forwards the verdict | #206: the record is the authority |

### Rationale

1. A stored per-recipient record with an acknowledgement survives crashes and repeats.

**Repository scope and in-progress inventory (#914 — agents' design):**

- **Status and source:** No maintainer decision found; **agents' design** (2026-12-04,
  [issue #914](https://github.com/rwcii/koinon/issues/914)).
- **Context:** One Koinon daemon serves multiple repositories, so an unscoped Decisions board
  mixes open cards, counts, and archive pages across unrelated projects, and teams had no
  read-only CLI view to audit stale `in_progress` cards for cleanup.
- **Design:** The dashboard Decisions view provides an inline repository picker (`scope`) with
  `"All repositories"` (`all`, selected first when `scope` is empty or `all`), each repository
  (`repo:PATH`), and `"No repository"` (`unassigned`, matching items with an empty
  `author_participant` or an empty repository segment in `author_participant`); unknown or
  malformed values return HTTP 400. Empty `scope` and `scope=all` both cover all repositories,
  with the unscoped view showing open cards and archive by default and an explicit `scope`
  showing open cards by default (archive under `status=archived`). `koinon decision inventory`
  lists in-progress items read-only for cleanup.
- **Reason and scope:** Repository scoping lets the maintainer focus on one repository's cards
  and counts without hiding unassigned items, and the read-only inventory command supports
  cleanup of completed `in_progress` cards without mutating state. Scope is the dashboard
  Decisions view and `koinon decision inventory`.

### User Impact

The maintainer decides once; each named agent receives the verdict without a terminal relay.

---

## 6. Decision 5: A card that changes an earlier decision says so, and names its review

### Decision

A decision or task card needs a Context. `decision_create` and `decision_edit` refuse an empty
Context. The card has `changes`: the earlier card references or record decisions it changes, or
the literal `none`. The dashboard shows `changes` above the recommendation. When `changes` names
an approved card, the page shows that card's approved recommendation beside the new one. The
card has `review`: the reviewer's peer name, the reviewed card revision and the result. An empty
review is not reviewed. A review that sets only some of those is not reviewed. On create,
a complete review is refused and an incomplete review is not stored. On an edit that changes
the card text or its commands, an incomplete review is not refused.
A review-only edit that is not complete is refused and does not clear a stored review.
An edit that changes the card text or its commands clears the stored review. A complete
review on that edit is refused. An edit that changes only order or recipients, including
one that sets an incomplete review, leaves a stored review in place. A complete review
changes no other field. A complete review edit that sets no other field does not
supersede a verdict, reopen the card, or change its revision, and it queues no remote
changed notice. `review.by` is the caller's peer name (ADR 001). The author does not review their own card (agents' design, sprint
chunk 03), so a complete review is a later edit by another peer. A later session of the
author's participant is that author. `review.revision` names
the current revision. `prior` returns at most 16 approved recommendations. References in `changes` may
be separated by spaces, commas, semicolons or new lines. A token is an earlier card only
when an approved card has that reference. A record name that is not a card reference adds
nothing. `decision_create` refuses an empty `changes` on a decision or task. An edit
refuses an empty Context or `changes` when it sets that field, or when it changes the kind into
a decision or task. An edit that leaves those fields alone can still change a card stored before
schema 43. The literal `none` is not an earlier card. A get over the link omits `changes`,
`review`, and the snapshot's `changes` and `review`, and leaves `prior` empty. The dashboard
verdict form sends the review it showed, and that verdict is refused when the card's review
differs. The signed verdict digest stays the field list in the signed-maintainer contract:
reference, revision, kind, title, where, context, recommendation, agent text and commands.
A review is not part of that digest. A review-only edit does not change those fields.
The agent files the card at once, then does the fact check and the review
as revisions of that card (PDR 005, Decision 5). Who receives a verdict stays Decision 4 (#805):
a decision or task card that leaves its recipients out gets a form note, and an explicit empty
list is stored empty.

**Provenance:** Robert Capps, 2026-12-06, in #955: "you and your agents keep flip flopping on
decisions because you bring unverified cards that are not fully thought out and reviewed, then
you silently change positions in a new or revised card I already approved." That complaint is
the context. The Context refusal, `changes`, `review` and the display of the earlier approved
text are the agents' design for it. Robert Capps accepted the sprint scope on 2026-12-06
("yes, this is correct"), including acceptance 2 of
`docs/sprints/2026-12-06-unattended-agents/decision.md`. The preparation method in the card
skill is the agents' design in sprint chunk 03 for #956, under that same scope. The rule
that the author does not review their own card is that same design, not ADR 001. ADR 001
requires `review.by` to be the caller. The checks on how a review is written are agents'
design, 2026-12-08, not the maintainer's words: a complete review on create is refused; a
complete review that sets another field is refused; `review.revision` must name the current
revision; an incomplete review-only edit is refused. Each one keeps the review on the exact
text that was read. A later session of the author's participant is that author, as a
withdrawal by that participant is (#504). The dashboard refuses a verdict when the review
the page showed differs. That extends Decision 2, which says a concurrent edit cannot make
a verdict apply to unseen text. Decision 2's snapshot does not include `review`, so this
extension is agents' design. Koinon
can check that the fields are present. It cannot prove that `changes` of `none` is true.
Recipients stay Decision 4.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Hold the card until the review is done | Do not file until the cold read is finished | PDR 005, Decision 5: file at once, and continue other work. The review is a revision. |
| Refuse `changes` of `none` without proof | Reject a card that claims no earlier decision | Koinon cannot see every record. The review reads the facts. |
| Store a complete review on create | The author would review their own card | The review is a later edit by another peer. |
| Let a review change other fields | The review would name text the edit replaces | A complete review changes no other field. |
| Let the author's next session review the card | That session is the same participant | The cold read is by another peer. |
| Ignore a review change on the verdict form | The verdict could apply to a review the page did not show | Decision 2: a concurrent edit cannot apply to unseen text. |

### Rationale

The maintainer was given cards that reversed an earlier decision and did not say so. The fields
make that reversal visible, and the review field shows whether anyone read the card.

---

## 7. Decision 6: Compact replies on `decision_close` and `decision_edit`, opt-in `summary` on `decision_get` (#1041, #1050)

### Decision

`decision_close` (including retries) and `decision_edit` return compact summary replies by default
(omitting full Markdown card bodies, `prior` cards, and verdict snapshots; callers that need the
full card read it with `decision_get`). `decision_get` keeps returning the full card by default
and adds optional `summary: true` (MCP and CLI `koinon decision get --summary`) to omit full
Markdown bodies, `prior` cards, and verdict snapshots while keeping `record.instruction`.

- **Status:** In force.
- **Decided by:** Robert Capps.
- **Date:** 2026-12-14 05:36:52 UTC (decision board, revision 3, `"Approved"`).
- **Context:** Issues `#1041` and `#1050` reported that `decision_close`, `decision_edit`, and
  `decision_get` returned full card bodies, verdict snapshots, and `prior` cards (~20 KB per
  call), spending agent context windows on fields callers already held. The options were returning
  compact summaries by default on `decision_close` and `decision_edit` while keeping `decision_get`
  full by default with opt-in `summary: true`, or making `decision_close` and `decision_edit`
  opt-in summary too (leaving existing callers paying ~20 KB per write).
- **Decision:** Robert Capps answered `"Approved"` (revision 3) to:
  > 1. Return compact summary replies from `decision_close` and `decision_edit` (callers read the full card with `decision_get`).
  > 2. Add optional `summary: true` to `decision_get` and `--summary` to `koinon decision get` (omits markdown bodies, prior cards, and verdict snapshots while keeping the record instruction).
  > 3. Clarify `koinon decision get` CLI usage when `--reference` is omitted or passed positionally.
- **Reason and scope:** Stops `decision_close` and `decision_edit` from spending ~20 KB of agent
  context per write without changing `decision_get`'s default full-card read contract. Scope is
  the daemon decision routes, MCP `decision_close`/`decision_edit`/`decision_get` tools, and
  `koinon decision get` CLI (`#1041`, `#1050`).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Opt-in summary on `decision_close` and `decision_edit` | Keep returning full ~20 KB items by default on close and edit unless callers pass `summary: true` | Leaves existing agent write calls spending ~20 KB of context on card text they just wrote or closed |
| Compact summary by default on `decision_get` | Omit full card bodies on `decision_get` unless callers ask for full text | Breaks callers whose purpose in calling `decision_get` is reading the full card text and verdict snapshot |

---

## Conclusion

#206 asks for one board in the dashboard where agents write items, only the human records
verdicts, and every family reads each verdict once. A change to decided text reopens the item
for a new verdict, and agents query stored records, never the page. The maintainer
decided that card text is Markdown with code blocks and ASD-STE100 prose, and that command code
blocks, which the maintainer copies into a terminal, hold printable ASCII only. The plan's manual-work marker and write-time rules were approved with the plan at Gate B.

---

## Document History

| Date       | Change           |
| ---------- | ---------------- |
| 2026-10-12 | Initial creation |
| 2026-10-12 | Recorded the maintainer's card text requirement and the ASCII decision for command code blocks (#206, #306) |
| 2026-10-13 | Recorded the maintainer's reopen-on-change decision and the stored-query requirement (#206) |
| 2026-10-25 | Decision 4: removed the unsourced "does not show that an action was done" caveat (#487) |
| 2026-10-26 | Decision 2, requirement 6, Rationale and User Impact: a maintainer client also records a verdict, with its `via`, as accepted PDR 009 Decisions 3 and 4 decide (#470) |
| 2026-10-26 | Decision 1: agents withdraw active items with a reason, and a restore reopens them (#504) |
| 2026-10-28 | Decision 4: a verdict read asks the agent to record the verdict in the repository's record file (#536; WDR 001, Decision 7) |
| 2026-10-28 | Decisions 1, 2 and 4, requirement 7: the task kind, feedback that returns an item to its author, and Acknowledge on an `fyi` item, delivered to the recipients; the `ACTION FOR YOU` marker is retired (#537; BOARD-VERDICTS-537) |
| 2026-10-29 | Decision 1: the card form in the guide's Decisions section (#562; CARD-FORM-562) |
| 2026-10-31 | Decision 1: the card form's labels after Fast or complete (#582; CARD-LABELS-582) |
| 2026-10-31 | Decision 4: the product text names a decision by its reference and leaves the citation rule to the project (#580) |
| 2026-11-03 | Decision 4: `decision_record` applies the repository's record mode, and the board has an export (#589, RECORD-MODE-589; WDR 001, Decision 7) |
| 2026-11-05 | Decision 4: a verdict read gives the record form; Koinon writes no record file, and `decision_record` is removed (#623; WDR 001, Decision 7) |
| 2026-11-05 | Decision 1: the spoken-alert decision (SPEAK-SCOPE-553), moved into this record (#623) |
| 2026-11-07 | Decision 1: the card form at each write, and `form_notes` in the replies (#635, CARD-FORM-AT-WRITE-635) |
| 2026-11-09 | Decision 1: the card labels Fix loop and On track (#638, CARD-LOOP-SCOPE) |
| 2026-11-18 | Decision 4: remote recipients on a paired computer get notices and read and acknowledge at the card's computer (#746; PDR 011, Decision 2, amendment BOARD-LINK-746) |
| 2026-11-25 | Executive summary: the board is built (#353, #358, #360) (#822) |
| 2026-11-27 | Decision 2: the board names its computer and each verdict form its card, the refresh holds under the pointer and a selection, and the verdict audit names the page's Host (#800) |
| 2026-11-28 | Decision 4: a `decision` or `task` card with no recipients that left them out gets a form note; Decision 1 points to it (#805) |
| 2026-12-04 | Decision 4: record repository `scope` filtering on the Decisions board and read-only `koinon decision inventory` (#914, agents' design) |
| 2026-12-07 | Decision 5: a decision or task card needs Context and `changes`, and `review` shows the read. Recipients stay Decision 4 (#955, #956) |
| 2026-12-07 | Decision 5: the Context refusal and the new fields are the agents' design accepted with the sprint scope, not a request stated in the #955 quote. A review-only edit does not reopen a card. Commands clear a stored review. `prior` returns at most 16 recommendations (#955) |
| 2026-12-07 | Decision 5: a review-only edit keeps the revision. `review.by` is the caller's peer name (ADR 001). The author does not review their own card (agents' design, sprint chunk 03) |
| 2026-12-08 | Decision 5: a complete review on create is refused. A review-only edit that is not complete is refused. A get over the link omits `changes` and `review` |
| 2026-12-08 | Decision 5: a complete review changes no other field. An order or recipient edit leaves a stored review. A review-only edit queues no remote changed notice. The dashboard verdict form sends the review it showed. The signed digest's field list is unchanged |
| 2026-12-08 | Decision 5: the review-write refusals and the dashboard review check are agents' design. A later session of the author's participant is that author |
| 2026-12-12 | Decision 1: record Robert Capps's 2026-12-12 terminal direction and board approval keeping the 2500/3000-character ceilings while adding non-refusing advisory `form_notes` for soft targets (1200/1500) and dense blocks (>300 characters) (#1048) |
| 2026-12-12 | Decision 1: record Robert Capps's 2026-12-12 17:42:41 UTC and 19:05:06 UTC `"approved"` decisions (with no note) for dashboard decision-card and read-only lookup `<details>` progressive disclosure (`Earlier approved recommendations` collapsible and open by default above `Recommendation`; `Context`, `Agent text`, `Withdrawals`, and `Recipients` collapsed below `Commands`, with unresolved recipients open by default) and `app.js` open/closed state persistence across live refreshes (#1048) |
| 2026-12-13 | Decision 1: record Robert Capps's 2026-12-13 07:20:31 UTC `"approved"` decision (board revision 1, with no note) adding the advisory `fyi` `form_notes` warning (`CardFYINote`) for non-empty `commands` or `recommendation` and clarifying `kind` across schema, CLI usage, guide, and skills (#1062) |
| 2026-12-14 | Decision 6: record Robert Capps's 2026-12-14 05:36:52 UTC `"Approved"` decision (board revision 3) making `decision_close` and `decision_edit` return compact summaries by default, adding opt-in `summary` / `--summary` to `decision_get` (preserving `record.instruction`), and clarifying `koinon decision get` CLI usage (#1041, #1050) |
