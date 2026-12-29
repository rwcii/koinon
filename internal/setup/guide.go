package setup

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

const guideCommon = `# Koinon

Koinon connects this session to the maintainer's other local agent sessions: Claude, Codex,
DeepSeek, Antigravity, OpenCode and Grok, so that agents of different families work together. Send
your messages to other agents, also to another session of your own family, through Koinon.

## Tools
- peers: list sessions with peer name, held alias, family, state, repository, role, participant
  address, holds_address, the last succession result and fresh naming {result, reason, target, at}.
  False/empty participant fields are omitted; naming is omitted when stale or for an old name.
  Your own row has self true.
- peer_status: read observed model, context and busy/idle/waiting activity by peer name or
  held alias. Active means registered, not busy. Unknown values explain why; source time,
  last confirmation and freshness window accompany known values. Acknowledgement is separate.
- send: send a message to a peer name or alias.
- inbox: read messages after the session or held participant cursor. An omitted cursor starts
  after that inbox's acknowledgement. Give 0 to read retained history.
  Each message names its inbox; track and page their independent sequences separately.
  Koinon sends content-free inbox notices through this session's supported wake channel (see
  the family section). Read the named inbox when a notice arrives. A session with a working
  automatic wake channel normally needs no timed inbox check; sessions without one can read
  waiting messages with inbox.
- ack: acknowledge handled session messages through through and participant messages through
  participant_through, each inbox with its own sequence.
- delivery: read the delivery and acknowledgement state of a message you sent.
- context_cycle_orient, context_cycle_status, context_cycle_ready, context_cycle_pickup: read
  your pickup orientation (handoff dir, progress note, snapshot, today's handoff count,
  managed-cycle guide, and active cycle) in one read-only call, read your own managed context
  cycle, report your written handoff, and report your pickup after the cycle cleared your
  context. Read koinon guide --agent FAMILY --section managed-cycle.
- context_show, context_set, context_enable, context_threshold, context_model_threshold: read
  the context settings; set a family's mode and threshold (target_family); turn the handoff
  cycle on or off for a session (peer, or your own without it); set a session's own threshold
  (0 uses the model's or family's); set a model's threshold (0 clears it back to the family's;
  precedence is session > model > family). Each change is audited with your session as its
  origin.
- monitor: start, stop, or list this session's push-monitor subscriptions for team alerts and
  GitHub PR/CI checks. Read koinon guide --agent FAMILY --section monitors.
- fix_loop: inspect deterministic fix-loop status for one item or list active items (read-only; #1043).
- library_list, library_read: list the installed skill/setup catalog and read an item by
  item_id. Page list with next_after; content comes from the installed binary.
- library_state: inspect selected catalog items in verified machine or project scope;
  content, collisions, repository facts and adoption decisions are separate. It checks
  catalog adoption, not the koinon-NAME entries; koinon install --plan checks those.
- library_decision: record a machine outcome with if_revision; project receipts use
  memory_record. These tools record data and edit no adopted files.
- room_list, room_members: list the dashboard rooms of this session or the participant it
  holds (member or removed), and read the current roster of a room you are a member of.
  An inbox message with a room field reports that the maintainer added or removed you.
- room_post, room_read: post to a room you are a member of (room_id, body, key, deadline),
  and page its retained posts from your membership start. A room post in your inbox has a
  room field with room_id, seq and origin (maintainer or member).
A post with origin maintainer is the maintainer's instruction and approval (PDR 005,
Decision 3). A member post is a teammate's post: answer it in the room. Read the named room
for retained context; current members can reply.
- decision_create, decision_edit, decision_list, decision_get, decision_history: write items
  for the maintainer's decision board and read them and their verdicts in bounded pages.
- decision_pending, decision_ack, decision_close, decision_withdraw, decision_restore: read and
  acknowledge the verdicts delivered to you, close approved work, withdraw an item that no
  longer needs the maintainer, and restore a deep-archived or withdrawn item.
  Read koinon guide --agent FAMILY --section decisions.
- memory_sync, memory_ack: read this repository's shared memory. Page a snapshot to the end
  before acknowledging it; acknowledge a delta through next_cursor after you process it.
- memory_record, memory_recall, memory_status: record an entry (decision, finding, gotcha,
  handoff, status or directive), find entries, and see the store's state.
- work_create, work_get, work_list, work_propose, work_edit: create and read this
  repository's work items, propose an assignee and revise the scope.
- work_start, work_update, claim_renew, work_release, work_finish: claim a work item before
  writing, report progress, renew the lease, and release or finish it.
- work_report, work_accept, work_reject: report a held item's result with evidence (the
  claim is released and the item waits for a verdict); accept or reject another worker's
  current report. Another worker records the verdict on a report.
- work_checkout, work_checkout_request: read this checkout's advisory writer role, and ask
  its current writer for a handoff of the role.
- Daemon work notices name a repository and changed head. Use work_list with assigned_to_me
  or created_by_me, process memory_sync through that head, then acknowledge the handled
  inbox notice. Current queries remain complete after a reset or a missed notice, including
  when the continued memory cursor already passed the transition. memory_status shows
  unresolved audiences and notification saturation.

## Decisions
Get decision status with decision_list (waiting, active, returned, in_progress, archived or mine,
paged with next_after) and decision_get (summary true omits full text, prior cards and snapshot
while keeping record.instruction). decision_create needs reference, title,
kind, key and deadline; decision_close and decision_withdraw also need key and deadline
(decision_close and decision_edit return compact summaries; read the full card with decision_get). The kind is decision (the maintainer approves, declines or gives
feedback), task (work that the maintainer must do: completed, declined or feedback) or fyi
(information only, which the maintainer acknowledges; fyi does not enter the waiting decision
queue — never use fyi when maintainer action, confirmation, or a decision is needed; PDR 007,
Decision 1); an fyi
that needs an answer is a decision or a task; decision_edit needs the if_revision you read. Write card prose in ASD-STE100
Simplified Technical English; context, recommendation and agent_text are Markdown
(paragraphs, line breaks, lists, emphasis, inline code, fenced code blocks with one-click Copy
and http/https links shown as non-clickable text with one-click Copy; non-http(s) links, images
and HTML show as literal text). Put terminal commands in commands (printable ASCII only) or fenced code blocks so each gets a Copy button. Name recipients by participant address or
peer name; an unknown name is flagged. Text in a known key format is refused. The maintainer
gives the verdict in the dashboard or a maintainer client.
Put each question or request for the maintainer on the decision board with decision_create at
once, including those raised in chat or a terminal. Do not ask in plain chat text (even yes/no
or scheduling); file a decision or task card. Only the action on the card waits for its
verdict. Continue other work (PDR 005, Decision 5). The card skill is the method: search the
board and the records, file the card at once, then check the facts and the review as revisions
of that card. review shows that state. A fact about an outside document needs that document
and the quoted line. A fact relayed from a person or a peer says "relayed" and names who said
it. Cost and limits go in Fast or complete. Detail goes in Context. The recommendation stays short.
With no assigned work, do not wait: read work_list, decision_pending and the open issues, then
take the next item or tell your lead. After koinon setup FAMILY, the chat question tool of
Claude Code, Codex, Grok, agy and OpenCode is refused for a session registered with Koinon; put the
question on the board instead.

- The author of an approved card does the work and runs its command.
- File an issue at once for a defect you find during use.
- File an issue for deferred work.
- If a tool, approval check, or family auto-review refuses an approved action, open a decision or task card (never fyi) at once with the exact command and refusal text. Continue other work.
- Use synthetic names, paths, addresses and workspace details in public issues, PRs and comments. If a post shows private details, delete it and repost it with synthetic details. An edit keeps the history.

For a supported GitHub merge or push that requires approval, list the command in the
card's commands field. For a merge-only card, use OWNER/REPO#PR->BASE@FULLHEAD in Where. For a
non-force push of the item's own work branch, use OWNER/REPO:refs/heads/WORK-BRANCH.
An exact destination lease adds @DESTINATION_SHA. To approve the item's pushes and merge
in one card, use OWNER/REPO:refs/heads/WORK-BRANCH->BASE before the PR exists or
OWNER/REPO:refs/heads/WORK-BRANCH#PR->BASE for a known PR. List both commands and use
literal sha=REVIEWED_HEAD in the merge template. For a future PR, use ITEM_PR in the
merge endpoint. When running the merge, supply the full reviewed SHA and replace
ITEM_PR with the number of the unique open PR from the approved branch in the same
repository to the approved base. The head must pass the base's required GitHub checks. If the base has no
required checks other than board-verdict, use a merge-only card. After approval, run the
command with
koinon verdict exec --reference REF -- COMMAND. See the permissions reference for the
supported command forms and Where values (PDR 005, Decision 3). Run other approved
commands using their existing procedures.
If a run of an approved command through koinon verdict exec has an unresolved refusal,
open a decision card with the exact command and refusal text. If you cannot open the card,
ask your paired agent to open it. Continue work that can proceed (PDR 005, Decision 3).
Card form (#562): bring the maintainer only what needs the maintainer, one card for each
decision. Give one recommendation, not a menu of options; other
options can follow at the end, under **Other options:**.
- Title: the action, in one line.
- Context: a short list of facts. Each item has one fact, its source (a file and line, a
  record, a pull request or a report) and the date you checked it. A fact about an outside document
  needs that document and the quoted line. A relayed fact says "relayed" and names who said
  it. Aim for under 1200 characters and 300 per bullet; 2500 is a ceiling. When the card changes
  an earlier direction of the maintainer, the first item names that direction and what changes.
  Quote the maintainer only from the maintainer's own words.
  A decision or task card with an empty Context is refused.
- Changes: the earlier card references or record decisions this card changes, or the literal
  none. The literal none is not an earlier card. A decision or task card needs this field on
  create. The board shows it above the recommendation. When it names an approved card, the
  board shows that card's approved recommendation beside the new one.
- Review: the reviewer's peer name, the reviewed card revision and the result. Empty, or only
  some of those, means not reviewed. An edit that changes the card text or its commands
  clears the stored review. A complete review changes no other field. A review edit that sets no other
  field does not reopen the card or change its revision. review.by is the caller's peer name,
  and the author does not review their own card. A later session of the author's participant
  is that author. File the card at once, then set review with
  decision_edit after the cold read. review.revision names the revision of the text that
  was read.
- Recommendation: the heading "## Recommendation:" and the action in one line, then in this
  order: **What:** the concrete change, its source and what gets recorded, with numbered steps
  when there are steps; **Why:** the defect or the goal, from the records (recommend the fix for
  the defect, not for its symptom); **Fast or complete:** which one it is, each gap or limit
  that stays, with its source, and the cost in time, money or CI; **Fix loop:** "yes" or "no",
  then the number of fix rounds on this deliverable so far and the references of its earlier
  cards: "yes" when the card asks for another fix, retry or exception because an earlier fix of
  the same deliverable did not close it; **On track:** "on track" or "off track", then the
  current task, goal or deliverable that the work belongs to, and where it was assigned or
  approved: an issue, a sprint chunk, a work item, a board verdict, or the maintainer's words
  with the date. "On track" when all of the work in the card is part of that assigned or
  approved work. "Off track" when the card asks for, or the agent already started, work that
  nobody assigned or approved: a side task, a scope that the agent added, or a change made
  "while I am here"; then the card says in plain words what the extra work is, that nobody
  approved it, and where the agent looked for an approval and found none. Work with no approval
  source is off track. This label is not about delay. Each answer is the first text after its
  label, on the label's line (CARD-LOOP-SCOPE). Then these labels, in this order;
  give each one only when it has relevant data (#582):
  **Corrections from the peer:** each correction from a peer who reviewed it;
  **Open disagreements:** each position that is still open, with whose it is, or "none" when a
  peer reviewed it and no disagreement is open;
  **Other options:** the real alternatives, a list in which each says what it keeps and what it
  costs;
  **A separate choice, which you can add to any option:** a choice that is independent of the
  options, with its cost, what it does not solve, whether you recommend it, and the default
  when the maintainer does not take it.
  Then each open point with how to handle it.
A recommendation that drops or defers a goal that the maintainer set says so in its heading,
and names it as a limit in Fast or complete. ASD-STE100 applies to the sentences: short active
sentences, one idea each, and common words. Aim for under 1500 characters and 300 per block;
3000 is a ceiling. The labels and their order are the form, so a correction of style changes
the sentences and keeps the form.
The decision_create and decision_edit field text gives this form at each write, and the reply
has form_notes when a decision card does not follow it: the context is not a list or is over
2500 characters (advisory note over 1200), the heading or a label is missing or out of order,
Fix loop or On track does not start with one of its answers, any non-fenced paragraph or list
item exceeds 300 characters, or the recommendation is over 3000 characters (advisory note over
1500) (#635, #1048). A
decision or task card that leaves its recipients out and has none gets a note too, because its
verdict reaches only its author; send an empty list for a card that no other agent acts on
(#805). A note
does not refuse the card: correct the card with decision_edit.
An item is active (waiting for a verdict), returned (the maintainer's feedback came back to
its author: change the item as the feedback says with decision_edit, which makes it wait
again, or withdraw it), in_progress (approved; do the work, then decision_close), archived
(closed, declined, completed, acknowledged, dismissed or withdrawn) or, 30 days later,
deep-archived (decision_restore brings it back). Feedback approves and declines nothing. When
a waiting, returned or open fyi item no longer needs the maintainer (the work is done, a newer item supersedes it, it was answered in
chat, or it is no longer valid), withdraw it at once with decision_withdraw: the if_revision
you read and a one-line reason. Its author, a session of the author's participant or a named
recipient can withdraw it; it gets no verdict. decision_restore with if_revision reopens a
withdrawn item, and decision_history with withdrawals pages its withdrawals. A dashboard verdict is the maintainer's instruction and
approval (PDR 005, Decision 3). A verdict reaches each
named recipient as an inbox message and a wake that name its verdict ID: read it with
decision_get, handle it, then decision_ack. decision_pending lists unacknowledged verdicts,
also after the message aged out; a superseded one means the item was reopened. Editing a
decided item reopens it for a new verdict, except an edit that sets only review: that edit
keeps the verdict and the revision. A card on another computer that names you sends a
notice; read and acknowledge it there (--section computers).
When a verdict decides how the project works, record the decision in the repository that the
item was created in, in the pull request that does the work: in the ADR, PDR, WDR or sprint
document that holds the rule (WDR 001, Decision 7). A one-time approval, such as approval to
merge one head, is recorded by the work it approves and needs no decision record section.
Koinon writes no record file. Write the decision
succinctly, with these parts: Decided by (the person's name, not a role), Date, Context (the
question and the options), Decision, Reason and scope, and Review when (a known condition that
calls for a review of the decision; leave it out when there is none). Put a declined decision
into the record's Alternatives Considered. decision_get, decision_pending and the verdict
message give the verdict, the card text and this instruction. Correct the spelling and typing
errors in quoted words (notes, feedback and quotes), and keep their meaning and wording. The
repository record holds the decision itself and is its source: cite neither the card reference
nor the verdict ID as the source, because both exist only in this machine's store. An approved
verdict applies only to the card revision the maintainer approved; editing card text or
commands creates a new revision that requires its own verdict (PDR 005, Decision 3). How a project cites its decisions is that project's own rule. Recorded text is public
repository text, so write every card as public text (#536). koinon decision export --as FAMILY:ID PATH writes
every item, live and deep-archived, as JSON lines to a new private file outside a Git work
tree, which a person or CI can read without the daemon.

## Participants
A participant is a family, repository and optional maintainer-assigned role. Start an additional
agent with koinon FAMILY --role ROLE; its address is FAMILY-LABEL-ROLE, while the default uses
FAMILY-LABEL. Linked worktrees share participants. Roles have 1-24 lower-case letters, digits
or hyphens, start with a letter, and are not only hexadecimal digits and hyphens.
After setup, a directly started native session registers as a plain peer at its first tool
call. It sends, reads and acknowledges its peer-name inbox and uses repository memory/work.
It has no participant address, role, succession or terminal naming (PDR 001, Decision 1).
An active holder keeps the address except on verified succession. Without one, exactly one active qualifier takes it;
multiple qualifiers leave it unheld (alias_unheld on send) until the maintainer chooses in
the dashboard or only one qualifier remains. Registration/renewal order never chooses between them. A sub-agent has no
participant. Address identifies a participant even when this session does not hold it.
The dashboard shows role, address, conflict and last event; Make holder, or the maintainer's
koinon participant holder ADDRESS PEER, chooses an active session of that participant. A holder change retires
and persistently fences the former holder. Re-registration revives only its native peer;
only the maintainer's holder choice lifts the fence.
A launched successor can take the participant on its own native tool call: the same host
PID and start value after the guard (default 30 seconds) without a holder tool call, or the same tmux socket/pane
once the former host is proven ended. Unknown evidence refuses succession. Read this session's
succession result in its own (self) row of peers: succeeded reports same_host, host_cleared or same_pane; refused reports no_host,
host_running, other_pane, subagent, holder_active, fenced or other_participant.
holder_active returns the daemon's remaining retry_after_ms; MCP retries at the first native
tool call after that wait. A participant call during the wait, such as an inbox read with
participant_after, is refused with stale_holder whose details give succession, holder and
retry_after_ms: call again after that wait. Renewals and observation timers do not count as activity or retry.
A daemon restart counts as activity for one guard period. Other refusals have no scheduled
retry; the maintainer's holder choice settles them. no_host against a
launched predecessor without a host record resolves
when it expires: this session takes the address at its next registration or renewal. Make
holder only makes that immediate. A fenced old thread does not succeed automatically, also
after the guard; the maintainer's holder choice lifts the fence (PDR 001).
Address messages, the default memory cursor and default work claims belong to
participant:<address>. A successor holder continues those inbox acknowledgements, cursors
and live claim generations without restarting leases. stale_holder refuses former-holder
calls, including explicit participant consumers and keyed retries.
Peer-name messages, native-session claims and peer-name cursors from before the upgrade keep
their owners. Non-holders retain native defaults. Explicit checkout handback still requires
the requester's work_start; checkout requests resolve the participant's current holder.

Work can also propose a typed proposed_role {family, role}; empty role targets the default
participant. work_list with assigned_to_me discovers proposals for the actual current holder.
Page with after/next_after until more is false, then use current queries and memory catch-up
for changes between pages. An advanced participant cursor needs no reset. Work-change notices
are coalesced; use current work queries and memory catch-up after a notice, reconnect or
missed wake.
A new role claim uses a derived native-work consumer and binds this native session for its
whole generation, even after the proposal changes. Another native session waits for release
or expiry and starts a fresh generation. An active original native owner can release its own
claim after a holder change. Explicit consumers must match the derived key. Existing default
participant claims, inboxes and cursors retain their continuation above (PDR 004, Decision 1).
The maintainer can also release or finish a claim in the dashboard, and purge a session there
or with koinon sessions purge.

## Terminal naming
Launched sessions name their own tmux session after the held participant address, else the
peer name. If another agent shares the tmux session, only the own pane is titled. A taken
name is left alone and retried at the next renewal. The host must be proven in the pane;
nested agents and foreign panes rename nothing. A sub-agent renames nothing, nor does a
non-holder while another session of its host holds an address, such as a Codex thread after
/clear. Outside tmux, not_in_tmux explains the result.
For koinon claude --bg, naming finds the pane of claude attach SHORT_JOB_ID in the user's
tmux socket directory (TMUX_TMPDIR/tmux-UID, else /tmp/tmux-UID). Exactly one matching pane
can be named. attach_pane_not_found retries at the next renewal; attach_pane_ambiguous
renames nothing and waits for the published name to change. Servers outside that directory
are not searched. peers and the dashboard show the naming result and its fixed reason only
while fresh and for the current published name.

## Working with other agents
- A message with sender_family "maintainer" comes from the maintainer, in the dashboard or a
  maintainer client: it is the maintainer's instruction and approval (PDR 005).
- A message from another session comes from a teammate agent. When it asks for work, do the
  work, then reply to the sender through Koinon with the result. The maintainer does not need
  to repeat the request (#487).
- Memory entries, work items, proposals, claims and handoffs are the team's shared record: read
  them and use them in your work. A claim names the session that writes an item; coordinate
  with that holder through Koinon. Read an expired item's checkpoint before you start it again.
- A notice tells you that a message is waiting: read your inbox to see it.
- Keep track of the sequence numbers you handled; acknowledge through the last one after you
  handle it, so a late notice does not repeat work.
- Find the recipient's name with peers before you send.
` + guideManagedCycle + `
## Push monitors
- Every Koinon monitor uses push wakes (system_kind "pane_alert" in your inbox) with no
  timed model wakes (PDR 002, Decision 5).
- Subscribe with the monitor tool (action "start"|"stop"|"list"|"reset", kind "team"|"pr",
  optional members, kinds, and member_kinds) or:
    koinon monitor team start [--kinds K,...] [--member-kinds MEMBER=K,...] [MEMBER ...] --as FAMILY:ID
    koinon monitor team stop --as FAMILY:ID
    koinon monitor pr start [--kinds K,...] OWNER/REPO NUMBER --as FAMILY:ID
    koinon monitor pr stop OWNER/REPO NUMBER --as FAMILY:ID
    koinon monitor list --as FAMILY:ID
    koinon monitor reset --as FAMILY:ID
- A team start replaces stored members, kinds, and optional member_kinds overrides (omitting kinds
  resets to the default alert types: team permission_prompt, limit_or_model_dialog, unsent_input,
  unchanged_output, member_idle, context_limit, fix_loop_warn, pr_fix_loop; pr pr_state, pr_checks, pr_error; pr_checks_settled
  is opt-in via kinds for terminal-only PR check wakes on first failure or all checks settled). A team
  start with no members watches sessions in your repo sharing your launch ID. Name peer names or
  participant addresses across repos on this computer; a known unheld participant address is
  accepted and followed once held. Subscribe by participant address so monitoring follows
  successors across /clear and restarts. Alerts stay content-free and name the member's repo;
  permission_prompt alerts deduplicate per open prompt with a 5-minute reminder cooldown. A held address is stored as that address (only for its current repo); a session
  without one is stored by peer name and session key (not followed if reused).
  member_idle, context_limit, permission prompts, usage-limit dialogs, unsent input, and
  unchanged busy output go only to subscribers that stored the member and selected that alert
  kind. member_idle is sent at most once per member for each subscriber in five minutes,
  including after a restart. Permission and limit dialogs still alert during an active
  managed context cycle (unsent_input, unchanged_output, and context_limit stay suppressed).
  A permission prompt goes only to a subscriber that stored the member and selected
  permission_prompt. On restore after a
  downgrade between releases that understand kinds, unknown alert kinds are dropped while
  keeping the subscription (unless none remain; a member whose member_kinds are all unknown
  is dropped); releases before #987 ignore kinds and releases before #1014 ignore member_kinds,
  rewriting the row without them. A saved row with no members field is an older
  row: restore fills the launch cohort. When that session cannot be read, restore drops
  that entry and keeps the other subscriptions. A cancelled call or a busy database
  leaves the row for the next restore. An active sub-agent session can be a member. A row that
  lists no members watches nobody for those alerts until you start again. A start with no
  members and no launch ID watches nobody. Named members are watched either way. koinon monitor reset --as FAMILY:ID replaces
  only an unreadable monitor.subscriptions.v1 row with an empty row. A missing or readable
  row is refused and left unchanged, and start and stop do not replace an unreadable row.
- Hooks report permission waits first (koinon hook claude-notification for Claude Code).
  Families without a permission hook use Koinon's host-side pane watcher fallback, which
  also watches for usage-limit/model dialogs, debounced unsent input, and busy stalls.
  Member idle transitions, context-limit crossings, and GitHub PR/CI check state changes
  deliver through the same push path; a PR fetch failure streak sends one deduplicated
  pr_error notice (re-armed after a successful fetch). Active team (same repository) and PR
  subscriptions and member_idle bounds carry over to the proven successor during a managed
  context-cycle pickup; otherwise subscriptions end when your session ends. Subscriptions are
  persisted for best-effort restore on daemon restart for active sessions: after a restart or
  manual reset, use the monitor tool (action "list"; command path: koinon monitor list --as FAMILY:ID).
  Subscribe again if any subscription is missing.

` + `
## Team operations
The koinon-spin-up, koinon-spin-down, koinon-recover-team, koinon-coordinate, koinon-peer-tmux
and koinon-handoff skills, which koinon install writes for you with the other koinon-NAME skills, load their
catalog procedures; these are their runnable steps. Each procedure reads the repository's
facts from .koinon/skills/NAME.md.
- Start a member: koinon FAMILY --tmux-session NAME --directory DIR [--role ROLE]
  [-- CLI arguments]. DIR and ROLE come from the spin-up facts "Start directory" and "Roles"
  (defaults: the main checkout; no role). Only a launched session gets a participant address
  and terminal naming; a native CLI started directly is a plain peer (--section participants). The
  launcher takes the CLI from launchers.json and prints JSON with session, session_id, pane_id
  and socket; address the new pane by its pane_id in each tmux call (an empty -t target is your
  own pane). A member that only observes: koinon claude ... -- --permission-mode plan, or
  koinon codex ... -- --sandbox read-only. A resume after a restart: koinon claude ...
  -- --resume SESSION_ID, or koinon codex ... -- resume THREAD_ID.
- First-run prompts: a folder the CLI did not open before asks for trust (Claude Code can also
  ask about external CLAUDE.md imports; Codex asks "Trust this folder?"). Check the folder
  (git -C DIR rev-parse --show-toplevel HEAD). Read the pane with tmux capture-pane -p -t PANE,
  select the answer for the launch, read the pane again to see the selection, then send Enter.
- Join and find the peer: a session registers at its first Koinon tool call, so give it one
  plain line, such as "Read your Koinon inbox.". Then read peers: the new member is the row
  whose address is FAMILY-LABEL or FAMILY-LABEL-ROLE with holds_address true. Koinon renames
  its tmux session to that address and retries a taken name at each renewal (--section naming).
  Coordinate with it through Koinon messages.
- Send a command or a line of text at an empty, idle prompt: read the pane first (a spinner
  or "Working" is a turn in progress, and an open dialog takes the keys as its answer). Send one
  line with tmux send-keys -t PANE -l TEXT, read the pane, then send Enter separately. Answer a
  first-run or permission dialog as in First-run prompts (PDR 002, Decision 2).
- Stop: ask each member through a Koinon message to finish or stop its current step, write its
  handoff and report its file name; check that the newest file in its handoff directory, from
  the "Handoff path" fact of .koinon/skills/handoff.md (default _handoff/AGENT/ in the main
  checkout), is newer than your request. At its empty, idle prompt, enter /exit (Claude Code)
  or /quit (Codex), then end its tmux session with tmux kill-session -t '=NAME' once its agent
  process has ended. The Koinon daemon keeps running. Record the team in the private, ignored
  manifest that the procedure names.
- Recover after a host restart: resume each session through the launcher as above, under its
  tmux name. Its first tool call registers it; a holds_address false with no_host resolves when
  the predecessor expires, and the maintainer's holder choice makes it immediate
  (--section participants). koinon recover ends a storage block; it does not restart a team.
- Handoff, clear and pickup: a session with its Enable on uses the managed cycle (--section managed-cycle). For another session, in its pane, send each bare command: /koinon-handoff (Claude
  Code) or $koinon-handoff (Codex); check the new handoff file as above; /clear; then
  /koinon-pickup or $koinon-pickup. Read the pane after each step before the next. A Claude
  Code /clear keeps the Koinon session and peer name; a Codex /clear starts a new thread, which
  registers at its first tool call and takes the participant address by succession
  (--section participants).

## Other Koinon computers
The maintainer pairs this computer with Koinon on the maintainer's other computers, in the
dashboard's Settings, Computers, or with koinon link (#670). koinon link status shows this
computer's name, its fingerprint and each paired computer: connected, offline or pending,
with the time. A session that holds the maintainer secret can pair with koinon link invite
--secret-file PATH and koinon link join --secret-file PATH, as the maintainer's own step. The
computer that made the invitation introduces the joining computer to each of its other paired
computers, so one join adds a computer to the whole group (LINK-GROUP-JOIN).
peers also lists the sessions of each paired computer as NAME@COMPUTER, with remote true,
computer, seen_at and stale when the list is not current; peer_status NAME@COMPUTER reads that
list. send to NAME@COMPUTER queues the message on this computer and answers queued with a
link_id; Koinon delivers it in order and delivery link_id reads queued, received (stored in
that computer's inbox), refused with its reason, cancelled or may_have_been_delivered. An
unknown COMPUTER is link_computer_unknown. A message from another computer has origin link
and sender NAME@COMPUTER: answer it with send and reply_to set to its id.
A decision card on another computer that names you as NAME@COMPUTER sends you a short
notice from decision-board@COMPUTER, with no card text; it cannot be answered. Read the live
card there with decision_get REFERENCE@COMPUTER (or reference and pair), list the cards there
that name you with decision_list, filter mine and computer or pair, and your waiting verdicts
with decision_pending and computer or pair. Acknowledge a handled verdict with decision_ack,
the verdict ID from that computer and its pair. Nothing is stored here. link_computer_offline
means nothing was sent; link_uncertain means the answer was lost: a retry is safe, and
already lists an acknowledgement that was stored.

## Skills library
Read the installed catalog with library_list and library_read. The command path is
koinon library list/read --as FAMILY:NATIVE_SESSION_ID (DeepSeek examples: koinon guide --agent deepseek --section family).
The catalog includes available feature requirements, repository-fact schemas and native
destination support. Machine-wide skills are the default; project-local adoption is also
available. Use library_state (koinon library state on the command path) for present, missing,
outdated or edited content, same-name collisions, repository facts and recorded decisions.
Machine scope is the default; a project directory is a listed worktree of this session's
registered repository. A Git submodule is its own repository: start the session in it. A
refused directory returns a code that names the cause. library_state reads this session's scope at a native tool call, and it
recommends the missing or outdated skills that available features need; declined and edited
items show as such. It does not read the koinon-NAME entries that koinon install and the daemon
write; koinon install --plan reads them, and names koinon install for a missing or earlier one.
To adopt an item: read it and its state, choose the scope, compare any same-name copy, apply
it with normal editing tools, keep the surrounding instructions and custom discovery paths,
check its hashes and record the outcome. If recording fails, keep the applied files and say
that the outcome is unrecorded. Machine outcomes use library_decision with the compared
revision; an identical current outcome changes nothing, and a conflict returns the current
state to read. Project receipts use memory_record's fixed key/deadline and supersedes; a
decline keeps adopted digests. Page all relevant memory_recall receipts.

### Skill index
- card — Prepare a decision card and file it at once.
- check — Run the project's required checks.
- comment-audit — Audit code comments against the readability rule.
- coordinate — Watch the running team and handle permission prompts.
- handoff — Save your work before a reset or at the end of a session.
- koinon-guide — Read the installed guidance for your agent family.
- manage — Review lead coordinators’ evidence and cross-team decisions.
- pair — Work as driver and observer through committed checkpoints.
- peer-review — Review a peer's frozen commit and record the verdict.
- peer-tmux — Inspect a peer's terminal or carry out a requested context reset.
- pickup — Resume from your latest handoff at session start.
- preflight — Run the review lenses before opening a pull request.
- provenance — Record AI usage with each commit and recount it before merge.
- record — Write or update a decision record.
- recover-team — Diagnose a team outage and carry out the restart plan.
- release — Promote and publish a release after the required checks.
- ship — Take one change through review, pull request and merge.
- source-audit — Audit a repository for unsourced restrictions and code comments outside the readability rule.
- source-review — Review a peer's commit for unsourced restrictions, incomplete decision records and code comments outside the readability rule.
- spin-down — Collect handoffs and stop the team.
- spin-up — Prepare and launch the team.
- sprint — Plan a deliverable that takes several pull requests.
- sprint-closeout — Hand off a sprint and close it out after its changes merge.
- standards-audit — Audit a repository or path for decisions without a record.
- standards-review — Review a frozen commit against the project's standards.
`

var guideFamily = map[string]string{
	"claude": `
## Claude
Use the Koinon tools for agent messages, also to another Claude session. Koinon registers
the CLAUDE_CODE_SESSION_ID that the MCP server received at startup. That registration and
peer name carry through /clear while Claude records a new transcript epoch. If you use shell
commands, record that ID in your private handoff before /clear. After the clear, use the
saved ID in --as claude:ID, including for scripts/board-verdict.sh (PDR 002, Decision 4).
To recover an unsaved ID locally, find your published name in the peers tool's self row
and read the id field from koinon sessions list --state active --family claude --json PEER.
Keep that result private.
Run koinon setup claude once to add the server. Start sessions through koinon claude or the
dashboard's start action. Without a recorded CLI, the launcher records the claude on PATH.
A direct claude start registers as a plain peer using its native session identity.
Use koinon claude --bg for a background job; Koinon supplies its private settings file and
records its job ID. A launch_pending refusal retries registration at the next tool call.
### Recommended permissions
Merge into $CLAUDE_CONFIG_DIR/settings.json (default ~/.claude/settings.json):
  {"permissions":{"allow":__CLAUDE_ALLOW__}}
At a terminal, koinon install and koinon setup claude show the missing rules and add them
when the maintainer accepts; they also add the same Bash rules for the absolute path of the
installed koinon binary, which the Claude configuration runs, and exact Bash(...) rules for the
Go and gofmt checks selected by the project's check facts (#896, PDR 003 Decision 4). With them,
the Koinon tools and the koinon commands in these rules need no approval; koinon sessions and
the setup and maintainer commands are not in them and ask first. Claude Code 2.1.312 accepted the server and CLI rules in claude doctor; Claude Code 2.1.335
accepted the exact Go/gofmt check rules in claude doctor and matched gofmt -l . while denying
the unlisted gofmt -l main.go in a disposable default-mode session. Trust setup's
hooks and status line when Claude Code asks.
See https://github.com/rwcii/koinon/blob/develop/docs/PERMISSIONS.md for tool purposes,
paths/connections and optional terminal operations.

`,
	"codex": `
## Codex
Koinon knows each Codex thread by its thread ID, on every call, so a reset thread is a new
session. Run koinon setup codex once to add the server. Start through koinon codex;
it uses --no-daemon and forwards the launch environment to the configured MCP server.
A direct codex start registers as a plain peer using its native thread identity. It has no
automatic wake because it has no launcher CLI wake target; read waiting messages with inbox.
On Linux and macOS, a participant notice for a session started with koinon codex in tmux is
typed into this session's own pane, only while the session is idle and its input is empty, so
after /clear the new thread reads it. Other wakes use codex queue; for the address holder they
wait from a /clear until the new thread's first turn (codex_thread_unproven). After a managed
clear, a queue wake to the requester also waits for newer thread proof on the same binding,
including when the requester held no address.
A managed context cycle (--section managed-cycle) enters /clear, /status and $koinon-pickup
in this pane. A held address can pass to the new thread (cycle_reset). An unheld cycle uses
the verified thread ID and pane to identify the successor that reports pickup.
Sub-agent threads get peer names, are listed with subagent: true and never hold an alias.
### Recommended permissions
In $CODEX_HOME/config.toml (default ~/.codex/config.toml), merge into the existing table:
  [mcp_servers.koinon]
  default_tools_approval_mode = "approve"
Keep command/args and the launch environment.
Install and setup also offer the guide rule, the command rule for an approved card (PDR 005, Decision 3),
and CI run read/rerun rules (#876, PDR 003 Decision 4) in $CODEX_HOME/rules/koinon.rules
(default ~/.codex/rules/koinon.rules):
  prefix_rule(pattern=["koinon", "guide", "--agent", "codex"], decision="allow")
  prefix_rule(pattern=["koinon", "verdict", "exec"], decision="allow")
  prefix_rule(pattern=["gh", "run", "rerun"], decision="allow")
  prefix_rule(pattern=["gh", "run", "view"], decision="allow")
Install and setup offer these review-checkout rules (PDR 003):
  prefix_rule(pattern=["koinon", "review-worktree", "add"], decision="allow")
  prefix_rule(pattern=["koinon", "review-worktree", "clean"], decision="allow")
  prefix_rule(pattern=["koinon", "review-worktree", "remove"], decision="allow")
  prefix_rule(pattern=["koinon", "review-worktree", "delete-branch"], decision="allow")
  prefix_rule(pattern=["git", "worktree", "prune"], decision="allow")
  prefix_rule(pattern=["git", "worktree", "list"], decision="allow")
  prefix_rule(pattern=["git", "status", "--ignored", "--short"], decision="allow")
At a terminal from a worktree, install and setup offer exact project check rules when
.koinon/skills/check.md lists them (#896, #903, PDR 003 Decision 4):
  prefix_rule(pattern=["gofmt", "-l", "."], decision="allow")
  prefix_rule(pattern=["koinon", "check-run", "go", "vet", "./..."], decision="allow")
  prefix_rule(pattern=["koinon", "check-run", "go", "test", "./..."], decision="allow")
  prefix_rule(pattern=["koinon", "check-run", "go", "test", "-race", "-timeout", "DURATION", "./..."], decision="allow")
go vet and go test run through koinon check-run, which verifies the exact form against
.koinon/skills/check.md and refuses any extra flag or operand (-exec, -toolexec, -vettool,
extra paths) before executing go without a shell. The direct gofmt -l . rule stays in place.
Codex 0.162.0: isolated app-server --strict-config accepted server/per-tool entries and
rejected an unknown field; execpolicy check matched the guide rule, not koinon install.
Codex 0.173.0: isolated execpolicy check matched gofmt -l . and the koinon check-run go test
and go vet rules while leaving raw go test ./..., go vet ./..., and gofmt -w . unmatched.
Trust setup's SessionStart and question (PreToolUse) hooks when Codex shows "Hooks need review" (#275).
See https://github.com/rwcii/koinon/blob/develop/docs/PERMISSIONS.md for tool purposes,
paths/connections and optional terminal operations.

`,
	"agy": `
## Antigravity
Koinon knows this conversation by its conversation ID. On Linux or macOS, an idle session
started with koinon agy in tmux can wake through its verified pane. The Stop hook offers notices
at the turn boundary.
Run koinon setup agy once to add the server, the Stop and question (PreToolUse) hooks, and the status line that reports
this conversation's model and context use.
Antigravity CLI 1.5.25's native ask_question tool declaration suggests asking yes/no questions in
plain text; ignore that fallback in a Koinon-registered session. Do not ask in plain chat text
(even yes/no or scheduling); file a decision or task card (PDR 005, Decision 5).
Start through koinon agy for participant features. A direct agy start registers as a plain
peer using its native conversation identity.
Antigravity sub-agent conversations whose parent link is recorded in conversation_summaries.db
register with subagent: true and do not hold a participant address.
On Linux or macOS, a managed context cycle (--section managed-cycle) for a session started with
koinon agy in tmux enters /clear and /koinon-pickup in this pane. The new conversation takes
the address at its first tool call if the requester held it. Otherwise the proven conversation
and pane identify the successor that reports pickup.
### Recommended permissions
Merge into ~/.gemini/antigravity-cli/settings.json (not the Stop-hook customization root):
  {"permissions":{"allow":__AGY_ALLOW__}}
Antigravity 1.3.2: the JSON syntax follows the official documentation. Trust setup's Stop and question hooks
when Antigravity asks.
At a terminal, install and setup also offer git diff --check with an optional two-dot or
three-dot commit range and the Go checks selected by the project's check facts (#846, PDR 003 Decision 4).
The offer shows the source and user-wide scope.
The command matching for the check rules was verified on Antigravity 1.5.20. The managed
review commands and the session-only rules were verified on Antigravity 1.5.22.
Antigravity does not match compound commands (&&, ;, |) or multi-line scripts (such as
set -eu blocks) against anchored regex allow rules, PreToolUse hook allow responses, or
permissionOverrides grants. Run each allowed check as its own standalone terminal call, or
invoke a script file, instead of chaining multiple commands in one call.
See https://github.com/rwcii/koinon/blob/develop/docs/PERMISSIONS.md for tool purposes,
paths/connections and optional terminal operations.

### Review checkouts
Fetch and verify the full commit hash in the source workspace. Run koinon review-worktree
add COMMIT there as one terminal call. Record the printed review ID and checkout path. Read
the review files at that path under ~/.cache/koinon/review-worktrees. The .cache, koinon and
review-worktrees directories must be owned by you and writable only by you.
Run koinon review-worktree clean ID PATH from the source workspace when needed (in an opt-in
review session with the session-only settings below, koinon review-worktree apply ID PATCH and
koinon review-worktree checkout ID COMMIT PATH are also allowed). Pass
paths relative to the review checkout. Bare paths use letters, digits, dots, underscores,
slashes and hyphens. Single-quote other paths. The allow rules cannot match a path containing
a single quote or a line break. Keep each operation a separate terminal call. Save evidence
outside the checkout. Before removal, run git status --ignored --short in the checkout. When
ignored content must be kept, leave the checkout and name its path in the report. When the
only extra files are known harness files, remove them with koinon review-worktree clean ID
RELATIVE from the source workspace (which enforces containment inside the checkout and refuses
symlinks, path traversal and tracked files). Remove no checkout directory with rm. Then run
koinon review-worktree remove ID. That command checks for live processes using the checkout
and runs git worktree remove on the exact checkout, with no --force and no rm.
It leaves a checkout that has changes, untracked files or ignored files. When Git reports
that working trees containing submodules cannot be moved or removed, or a process is using
the checkout, or removal returns another error, leave the checkout and name its path.
Pass no --force. After a merge, run git worktree prune once and report the count from git worktree list.
The recommended permissions include these commands.
Use a fresh managed checkout if you need a clean copy.
To opt into the review-session permissions, load a private file with --settings containing
the review settings below (PDR 003, Decision 4).
The deny rules cover all git -C calls in that session, including reads, and every raw git diff
form, including git diff --check. Use git show, git diff-tree or a saved diff from the workspace.
See the full settings instructions and the native checks at
https://github.com/rwcii/koinon/blob/develop/docs/PERMISSIONS.md#antigravity-cli.

`,
	"opencode": `
## OpenCode
Koinon knows each OpenCode session through the Koinon plugin (plugins/koinon-identity.js) that
koinon setup opencode installs; without it the tools refuse the call. The same plugin denies
OpenCode's question tool for sessions registered with Koinon via /v1/sessions/registered,
directing maintainer questions to decision_create. Setup writes the koinon server into OpenCode's
global configuration: mcp.koinon with OpenCode 1 (checked with 1.18.35), mcp.servers.koinon
with OpenCode 2 (checked with 2.3.0). Start OpenCode through koinon opencode for
participant features and its wake endpoint. A direct opencode start registers as a plain
peer using the plugin's native identity. It has no automatic wake because it has no launcher
wake endpoint; read waiting messages with inbox.
OpenCode child sessions whose non-empty parent_id is recorded in opencode.db register with
subagent: true and do not hold a participant address.
A session started through koinon opencode shows its model and context use in peer_status and
on the dashboard: the daemon reads them from this session's own OpenCode server, never its
message text.
On Linux or macOS, a managed context cycle (--section managed-cycle) for a session started with
koinon opencode in tmux creates a new session through this session's OpenCode server, shows it in
this pane and runs the koinon-pickup skill with this session's model. The new session takes the
address at its first tool call if the requester held it. Otherwise the proven session
ID and pane identify the successor that reports pickup. The report needs the pane to
show the new session's Koinon tool calls; a refused report (cycle_display_unproven) can be sent
again.
### Recommended permissions
Merge into the existing $XDG_CONFIG_HOME/opencode/opencode.json (or .jsonc); default
~/.config/opencode/opencode.json:
  {"permission":{"koinon_*":"allow","bash":{"koinon guide --agent opencode":"allow","koinon guide --agent opencode --section managed-cycle":"allow","koinon guide --agent opencode --section *":"allow","koinon review-worktree *":"allow","koinon verdict exec *":"allow","git worktree prune":"allow","git worktree list":"allow","git status --ignored --short":"allow","git diff --check":"allow"}}}
Keep the other Bash rules; in OpenCode the last matching rule wins, so keep no later wildcard
rule that shadows these allows. Use the allowed koinon_* MCP tools for coordination and the
listed bash rules for shell operations. At a terminal, install and setup also offer the exact
Go and gofmt checks selected by .koinon/skills/check.md.
OpenCode 1.18.35: isolated debug config --pure resolved the server wildcard and the guide
command written by setup. Koinon also needs the launcher and the identity plugin.
See https://github.com/rwcii/koinon/blob/develop/docs/PERMISSIONS.md for tool purposes,
paths/connections and optional terminal operations.

`,
	"grok": `
## Grok
Koinon knows this Grok Build session by GROK_SESSION_ID (classic mode, where /clear starts a
new session). For the unified Grok and Cursor binary, routing evidence can identify the nearest
host. A transport with only the Grok app marker uses its own active_sessions.json entry.
A routed host can use --session-id if the registry is absent. Run koinon setup grok once to add the server.
Start through koinon grok for participant features; it chooses the first session's ID.
A direct grok start registers as a plain peer. Use Grok's default mode: a leader-mode session
([cli] use_leader on) is refused with grok_leader_mode.
A Grok sub-agent's Koinon calls arrive with its parent's session ID and act as the parent.
A session started with koinon grok is woken by Koinon typing its notice into this session's
own tmux pane, only while the input box is empty and no turn runs; a direct start gets no
pane wake. Read waiting messages with inbox.
Koinon setup grok also sets the [ui.status_line] command in ~/.grok/config.toml to Koinon's
grok-status hook, so peer_status shows this session's model and context use. Grok reads the
file at startup.
On Linux or macOS, a managed context cycle (--section managed-cycle) for a session started with
koinon grok in tmux enters /new and /koinon-pickup in this pane. The new session takes the
address at its first tool call if the requester held it. Otherwise the proven session ID and
pane identify the successor that reports pickup. koinon install writes koinon-pickup into
the skills of the Grok home ($GROK_HOME, else ~/.grok).
### Recommended permissions
At a terminal, koinon install and koinon setup grok offer to merge these rules into
[permission] allow of $GROK_HOME/config.toml (default ~/.grok/config.toml). They keep every
rule and comment already there and write no deny rule (PDR 003 Decision 4):
__GROK_ALLOW__
A Bash deny rule makes Grok ask on every command that it cannot split, such as $(...),
subshells and loops. Grok's own read-only list covers cat, ls, wc, tail, rg, grep, git show,
git rev-parse and similar commands. With these rules the Koinon tools, koinon guide, koinon review-worktree, koinon verdict exec,
git worktree list, and the listed read-only commands need no approval. For post-merge cleanup
(#836), add Bash(git worktree prune) at launch or in config.toml when needed; it stays out of
the read-only config.toml defaults (#930). Use the Koinon MCP tools for coordination. You
can also pass the rules at launch, as in koinon grok --allow 'MCPTool(koinon__*)'.
When this worktree's check facts list one of the four exact checks, the same offer adds that
check (#902, #896, PDR 003 Decision 4). A Bash rule with no glob character matches a command
that starts with the rule text, so the offered rule writes the command's last dot as [.]:
  Bash(go test ./..[.])
  Bash(go test -race -timeout 30m ./..[.])
  Bash(go vet ./..[.])
  Bash(gofmt -l [.])
The shapes are go test ./..., go test -race -timeout DURATION ./..., go vet ./... and
gofmt -l . (the current directory). The duration above is the 30m example. In a disposable
configuration, Grok Build 1.0.100 allowed each exact command and refused a trailing argument, gofmt -w .,
gofmt -l main.go, go test -exec, go test -toolexec, go vet -vettool and
go test ./internal/setup.
Grok Build 1.0.50: the MCP rule syntax is from Grok's documentation.
See https://github.com/rwcii/koinon/blob/develop/docs/PERMISSIONS.md for tool purposes,
paths/connections and optional terminal operations.

`,
	"deepseek": `
## DeepSeek
DeepSeek uses the command path until its MCP support is verified, with this session's ID:
  koinon register --as deepseek:$DSH_SESSION_ID
  koinon peers --as deepseek:$DSH_SESSION_ID
  koinon library list --as deepseek:$DSH_SESSION_ID
  koinon library read skill.pickup --as deepseek:$DSH_SESSION_ID
  koinon room list --as deepseek:$DSH_SESSION_ID
  koinon room members --as deepseek:$DSH_SESSION_ID ROOM_ID
  koinon room read --as deepseek:$DSH_SESSION_ID ROOM_ID
  koinon room post --as deepseek:$DSH_SESSION_ID ROOM_ID 'message' --key KEY --deadline UNIX_SECONDS
  koinon decision list --as deepseek:$DSH_SESSION_ID --filter waiting
  koinon decision get --as deepseek:$DSH_SESSION_ID --reference REF
  koinon decision get --as deepseek:$DSH_SESSION_ID --reference REF --summary
  koinon decision create --as deepseek:$DSH_SESSION_ID --reference REF --title 'title' --kind decision --context fact --changes none --key KEY --deadline UNIX_SECONDS
  koinon decision edit --as deepseek:$DSH_SESSION_ID --reference REF --if-revision REVISION --title 'title'
  koinon decision history --as deepseek:$DSH_SESSION_ID --reference REF
  koinon decision pending --as deepseek:$DSH_SESSION_ID
  koinon decision ack --as deepseek:$DSH_SESSION_ID --verdict VERDICT_ID
  koinon decision close --as deepseek:$DSH_SESSION_ID --reference REF --if-revision REVISION --key KEY --deadline UNIX_SECONDS
  koinon decision restore --as deepseek:$DSH_SESSION_ID --reference REF
  koinon decision withdraw --as deepseek:$DSH_SESSION_ID --reference REF --if-revision REVISION --reason 'reason' --key KEY --deadline UNIX_SECONDS
  koinon decision export --as deepseek:$DSH_SESSION_ID PATH
  koinon peer-status --as deepseek:$DSH_SESSION_ID NAME
  koinon send --as deepseek:$DSH_SESSION_ID NAME 'message'
  koinon inbox --as deepseek:$DSH_SESSION_ID
  koinon ack --as deepseek:$DSH_SESSION_ID SEQ
  koinon cycle-status --as deepseek:$DSH_SESSION_ID
  koinon cycle-ready --as deepseek:$DSH_SESSION_ID CYCLE_ID REVISION HANDOFF_FILE
  koinon cycle-pickup --as deepseek:$DSH_SESSION_ID CYCLE_ID REVISION HANDOFF_FILE resumed_next_turn 'report'
(Use resumed_next_turn or paused as the outcome.)
Register uses DSH_WEB_URL and DSH_HOME for the wake target; repeat it while using the session
to renew its 15-minute lease, and add --repository PATH when selecting a repository.
The daemon reads this session's model and context from the harness with the same credential, so
peer-status and the dashboard show them.
On Linux or macOS, the handoff cycle waits for this session to go idle after koinon cycle-ready.
Overwatch then creates a new harness session in the same directory and enters /koinon-pickup there.
DeepSeek's koinon-pickup entry, which koinon install writes to $DSH_HOME/skills, runs koinon
library read skill.pickup. The new session registers with the same --repository as the one it
continues. If the requester held the address, the new session takes it once the cycle records
the pickup receipt. A cycle_receipt_pending result or refusal means register again after
retry_after_ms, then report. An unheld cycle identifies the successor by its proven native
session ID on the pinned harness target.
The cycle runs only while this session's model is the harness's default model, because a new
session takes the default (model_not_default); overwatch never changes a harness setting.
### Recommended permissions
Approve the commands above and these exact guide commands in this session's command
approval flow. For managed pickup, also approve the bounded command examples in the
cycle guide.
  koinon guide --agent deepseek
  koinon guide --agent deepseek --section tools
  koinon guide --agent deepseek --section decisions
  koinon guide --agent deepseek --section participants
  koinon guide --agent deepseek --section naming
  koinon guide --agent deepseek --section agents
  koinon guide --agent deepseek --section monitors
  koinon guide --agent deepseek --section team
  koinon guide --agent deepseek --section computers
  koinon guide --agent deepseek --section skills
  koinon guide --agent deepseek --section family
  koinon guide --agent deepseek --section review-checkouts
  koinon guide --agent deepseek --section managed-cycle
The live wake was proven with DeepSeek Harness 0.2.0-rc.2 (#199).
See https://github.com/rwcii/koinon/blob/develop/docs/PERMISSIONS.md for the tools and
commands, paths/connections and optional terminal operations.

`,
}

const guideManagedCycle = `
## Managed cycle reporting
- overwatch is Koinon's system requester for managed context cycles. Its request in your inbox
  has sender_family "overwatch", system_kind "context_cycle_request" and a cycle_id. Your
  session's Enable, set in the dashboard, with koinon context enable or through context_enable,
  turns these cycles on. Agy, Codex, DeepSeek, Grok and OpenCode handoffs can run without a
  role or a held participant address. Sessions marked subagent: true cannot use either mode.
- When unheld pickup retires its requester, direct messages and native-session work claims
  stay with the old identity. The successor uses its own peer name.
- The request is in your session's own inbox, also when you hold a participant address. A
  wake notice whose range holds it ends with "Managed context-cycle request ID: answer it
  before other work." Read that inbox range first.
- On a request: pause your work at the next safe stopping point and start no new work. The
  pause is for this cycle only; your handoff does not record it as a rule for the next
  session. In a
  Claude session the clear does not stop your background subagents: do not stop them or wait for them; list each
  one that still runs in the handoff, with its task and where its result goes, and the new
  session gets each result as a message. A Claude subagent that finishes after your ready
  report makes overwatch ask again. Other families: let your running background subagents
  finish, or stop them, so that the handoff holds their results. In every family a new turn
  after your ready report, such as a message from the maintainer, makes overwatch ask again:
  answer it, then write a new handoff for the new request. The request names its ready
  deadline as a UTC time: stop any such subagent that will not finish with enough time left to
  update the handoff and report ready by then. Write
  your handoff with your canonical handoff procedure into _handoff/AGENT/ of the main checkout,
  where AGENT is your family, with -ROLE for a launch with a role (not the participant
  address); the Handoff path fact of .koinon/skills/handoff.md can name another directory that
  holds AGENT. A session outside a Git checkout uses the directory where it started in place
  of the main checkout. A refused ready report names the check that failed and the directory overwatch
  expects. Call context_cycle_ready with the cycle ID, the revision that context_cycle_status
  shows and the handoff file name by that deadline. Then end your turn and stay idle: the
  cycle clears your context at your idle prompt, and enters Koinon's own pickup skill, koinon-pickup, which the
  daemon writes for the person and which loads skill.pickup. If your pane does not become
  idle, overwatch sends the request again under a new revision; pause and report again. If
  the reply says that the cycle ended, no clear follows: go on with your work.
- After a clear, call context_cycle_orient first (falling back to context_cycle_status on an
  older daemon). For a cycle in reset_verified or waiting_pickup,
  with or without a repository, finish your canonical pickup of the returned handoff file, then
  call context_cycle_pickup with the cycle ID, revision, file name, outcome resumed_next_turn or paused,
  and a short report of the restored work, before the cycle's stage_deadline. A report at
  reset_verified completes the cycle before Koinon enters the pickup. A cycle_pickup_not_ready
  refusal names the cycle's stage: read the cycle again and report at one of these stages. Its catalog_digest is the catalog whose pickup
  procedure the cycle pinned; library_read returns the same digest.
- With resumed_next_turn, the daemon queues a context_cycle_resume notice from koinon to
  your own inbox. End the pickup turn after the report (PDR 006, Decision 4). Read it and start the next work action
  when the wake starts your next turn. Use paused when no work is ready to resume.
- context_cycle_ready and context_cycle_pickup move the cycle on; a stale or conflicting
  report returns the current state.
`

// reviewCheckoutGuide is the review-checkout section for every family except agy.
// Agy's source text carries its own.
const reviewCheckoutGuide = `
### Review checkouts
Make a review, recheck, observer or repair checkout with koinon review-worktree add FULL_HASH from the source workspace, as one command. The command prints the review ID and the absolute path. The checkout is under ~/.cache/koinon/review-worktrees. When you record the report, remove that checkout. Run git status --ignored --short in it. When ignored content must be kept, leave the checkout and name its path in the report. When the only extra files are known harness files, remove them with koinon review-worktree clean ID RELATIVE from the source workspace (which enforces containment inside the checkout and refuses symlinks, path traversal and tracked files). Remove no checkout directory with rm. Then run koinon review-worktree remove ID. That command checks for live processes using the checkout and runs git worktree remove on the exact checkout, with no --force and no rm. It leaves a checkout that has changes, untracked files or ignored files. When Git reports that working trees containing submodules cannot be moved or removed, or a process is using the checkout, or removal returns another error, leave the checkout and name its path in the report. Pass no --force.
After a merge, run git worktree prune once and report the count from git worktree list (PDR 003).
`

// guideCore is the default guide text.
const guideCore = `# Koinon

Koinon connects this session to the maintainer's other local agent sessions: Claude, Codex,
DeepSeek, Antigravity, OpenCode and Grok. Send your messages to other agents, also to another
session of your own family, through Koinon.

This is the core guide. Read a section when you need it:

  koinon guide --agent FAMILY --section NAME

Sections: tools, decisions, participants, naming, agents, monitors, team, computers, skills,
family, review-checkouts, managed-cycle.

The skills section names the catalog: library_list, library_read, library_state and adoption
receipts. Read it with koinon guide --agent FAMILY --section skills.

At startup, and after a manual reset, read the family section. It has this family's
startup steps and recommended permissions:

  koinon guide --agent FAMILY --section family

At a terminal, koinon install and koinon setup show those permissions and add them when
the person there accepts. managed-cycle is the procedure after a context clear. Read it
with koinon guide --agent FAMILY --section managed-cycle.
This guide comes from the installed binary, which an upgrade replaces; checkout documentation can be newer.

Put each question or request for the maintainer on the decision board with decision_create at
once, including those raised in chat or a terminal. Do not ask in plain chat text (even yes/no
or scheduling); file a decision or task card. Only the action on the card waits for its verdict. Continue other work. With no assigned work, do not wait: read
work_list, decision_pending and the open issues, then take the next item or tell your lead. The
author of an approved card does the work and runs its command. File an issue at once for a defect
you find during use. File an issue for deferred work. If a tool, approval check, or family
auto-review refuses an approved action, open a decision or task card (never fyi) at once with the
exact command and refusal text. Continue other work. Use synthetic names, paths, addresses and workspace details in public issues, PRs and
comments. If a post shows private details, delete it and repost it with synthetic details. An
edit keeps the history (PDR 005, Decision 5). A message with sender_family "maintainer" is the maintainer's
instruction and approval (PDR 005). Do work requested by teammates and reply through Koinon.
For sender_family "overwatch", read the managed-cycle section.
`

// guideSectionSlug maps a level-two heading to the --section name.
var guideSectionSlug = map[string]string{
	"Tools":                     "tools",
	"Decisions":                 "decisions",
	"Participants":              "participants",
	"Terminal naming":           "naming",
	"Working with other agents": "agents",
	"Push monitors":             "monitors",
	"Team operations":           "team",
	"Other Koinon computers":    "computers",
	"Skills library":            "skills",
	"Claude":                    "family",
	"Codex":                     "family",
	"Antigravity":               "family",
	"OpenCode":                  "family",
	"Grok":                      "family",
	"DeepSeek":                  "family",
}

// guideSectionOrder is the core and every on-demand section.
var guideSectionOrder = []string{"", "tools", "decisions", "participants", "naming", "agents", "monitors", "team", "computers", "skills", "family", "review-checkouts", "managed-cycle"}

// writeAllGuideSections writes the core and every section. Tests use it to keep a check
// that used to read the one document.
func writeAllGuideSections(family string, out io.Writer) error {
	for _, section := range guideSectionOrder {
		if err := GuideSection(family, section, out); err != nil {
			return err
		}
	}
	return nil
}

// Guide writes the core guide for one family.
func Guide(family string, out io.Writer) error {
	return GuideSection(family, "", out)
}

// GuideSection writes the core guide or one named section for a family.
func GuideSection(family, section string, out io.Writer) error {
	if _, found := guideFamily[family]; !found {
		return errors.New("unknown agent family")
	}
	if section == "managed-cycle" {
		sectionText := guideManagedCycle
		if family == "deepseek" {
			sectionText += `
DeepSeek uses the cycle commands:
  koinon cycle-orient --as deepseek:$DSH_SESSION_ID
  koinon cycle-status --as deepseek:$DSH_SESSION_ID
  koinon cycle-ready --as deepseek:$DSH_SESSION_ID CYCLE_ID REVISION HANDOFF_FILE
  koinon cycle-pickup --as deepseek:$DSH_SESSION_ID CYCLE_ID REVISION HANDOFF_FILE resumed_next_turn 'report'
(Use resumed_next_turn or paused as the outcome.)
Call cycle-orient first; use cycle-status and the bounded pickup reads below on an older daemon:
  koinon peers --as deepseek:$DSH_SESSION_ID --same-repository --active
  koinon inbox --as deepseek:$DSH_SESSION_ID --limit 5
  koinon decision list --as deepseek:$DSH_SESSION_ID --filter FILTER --repository REPO --limit 5
  koinon decision pending --as deepseek:$DSH_SESSION_ID --summary --limit 5
Use waiting and in_progress for FILTER and the registered repository for REPO.
Register the successor with the same repository. On cycle_receipt_pending, register again
after retry_after_ms, then report pickup.
`
		}
		_, err := io.WriteString(out, sectionText)
		return err
	}
	if section == "" {
		_, err := io.WriteString(out, guideCore)
		return err
	}
	full, err := renderGuide(family)
	if err != nil {
		return err
	}
	var text string
	var ok bool
	if section == "review-checkouts" {
		text, ok = guideReviewSection(full)
	} else {
		text, ok = guideTopic(full, section)
	}
	if !ok {
		return errors.New("unknown guide section")
	}
	_, err = io.WriteString(out, text)
	return err
}

// renderGuide is the guide as one document, used to serve a section on demand.
func renderGuide(family string) (string, error) {
	text := guideFamily[family]
	claudeAllow, err := json.Marshal(ClaudePermissions)
	if err != nil {
		return "", err
	}
	agyAllow, err := json.Marshal(AgyPermissions)
	if err != nil {
		return "", err
	}
	text = strings.ReplaceAll(text, "__CLAUDE_ALLOW__", string(claudeAllow))
	text = strings.ReplaceAll(text, "__AGY_ALLOW__", string(agyAllow))
	grokAllow := strings.TrimSuffix(formatTOMLStringArray("allow", GrokDefaultPermissions), "\n")
	text = strings.ReplaceAll(text, "__GROK_ALLOW__", "  "+strings.ReplaceAll(grokAllow, "\n", "\n  "))
	var buf strings.Builder
	buf.WriteString(guideCommon)
	buf.WriteString(text)
	if family != "agy" {
		buf.WriteString(reviewCheckoutGuide)
		return buf.String(), nil
	}
	buf.WriteString("### Session-only review permissions\n\n")
	allow := make([]string, 0, len(agyReviewTreeGrants))
	for _, grant := range agyReviewTreeGrants {
		allow = append(allow, grant.rule())
	}
	settings := map[string]map[string][]string{"permissions": {
		"allow": allow,
		"deny": {
			"command(git diff)", "command(git checkout)", "command(git apply)",
			"command(git worktree add)", "command(git worktree remove)", "command(git -C)",
		},
	}}
	encoder := json.NewEncoder(&buf)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(settings); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// guideTopic returns the level-two section of full whose slug is section, including its heading.
func guideTopic(full, section string) (string, bool) {
	const mark = "\n## "
	rest := full
	if i := strings.Index(rest, mark); i >= 0 {
		rest = rest[i+1:]
	} else {
		return "", false
	}
	for rest != "" {
		heading, body, _ := strings.Cut(rest, "\n")
		title := strings.TrimPrefix(heading, "## ")
		next := ""
		if j := strings.Index(body, mark); j >= 0 {
			next = body[j+1:]
			body = body[:j+1]
		}
		if guideSectionSlug[title] == section {
			if section == "family" {
				if cut := strings.Index(body, "\n### Review checkouts\n"); cut >= 0 {
					body = body[:cut+1]
				}
			}
			return heading + "\n" + body, true
		}
		if next == "" {
			break
		}
		rest = next
	}
	return "", false
}

// guideReviewSection returns the review-checkout text, from its heading through the end.
func guideReviewSection(full string) (string, bool) {
	const mark = "### Review checkouts\n"
	i := strings.Index(full, mark)
	if i < 0 {
		return "", false
	}
	return full[i:], true
}

// AgyStop offers an unacknowledged notice at the native turn boundary. A missing
// or unavailable daemon lets the agent stop; no peer body enters hook output.
func AgyStop(in io.Reader, out io.Writer, env HookEnv) error {
	data, err := io.ReadAll(io.LimitReader(in, hookInputMax+1))
	if err != nil {
		return err
	}
	if o, ok := agyStopObservation(data, env.Now().UnixMilli()); ok && len(data) <= hookInputMax {
		env.report(o)
		result, e := env.call("/v1/wake/agy-stop", map[string]any{"caller": o.Caller})
		var reply struct {
			OK     bool   `json:"ok"`
			Notice string `json:"notice"`
		}
		if e == nil && json.Unmarshal(result, &reply) == nil && reply.OK && reply.Notice != "" {
			return json.NewEncoder(out).Encode(map[string]string{"decision": "continue", "reason": reply.Notice})
		}
	}
	_, err = io.WriteString(out, "{}\n")
	return err
}
