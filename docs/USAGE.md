# Using Koinon

Read [INSTALL.md](INSTALL.md) for installation, managed/manual startup and legacy upgrade.
The daemon and every client must select the same state directory and loopback address.
`koinon --help` lists the installed binary's commands. Errors report `ok: false` and a code.
The examples call `koinon` from `PATH`, which the install links at `~/.local/bin/koinon` on Linux
and macOS. When `PATH` does not reach the installed binary, follow the install report's
`path_step`, or call `~/.local/share/koinon/go/bin/koinon` directly.

`koinon status` includes `cli_version` alongside the running daemon's `version`. When the
invoked CLI differs from the running daemon, it adds `version_mismatch: true` and `next_step`
from the same installation planner as `koinon install --plan` (preserving `Version`,
`--state-dir`, Homebrew opt paths, and `--system`). At startup, the daemon records its own
executable's path, SHA-256, and compiled version; on dashboard reads it hashes only
recognized Koinon binaries (`debug/buildinfo` matching `github.com/rwcii/koinon/cmd/koinon`
and `github.com/rwcii/koinon`) at known install paths, never executing any file or running
the install planner, for every daemon build including development builds. At the daemon's own
install path, a different SHA-256 shows the notice in the dashboard header and Health view
with the path, the version when available, and `koinon install --plan`. At another known path,
a recognized binary is shown only when its version is strictly higher than the running
daemon's version (lower, equal, and unknown versions are hidden, and development daemons hide
other paths) (#782, #936). To check GitHub for a newer published release on
demand, run `koinon version --check` (compares releases by SemVer precedence; development
builds report `latest_release` with `update_available: false`) (#782).

## Skills and setup catalog

Use `library_list` to page the installed catalog and `library_read` with an `item_id` such as
`skill.pickup` to read its exact content. Both use this session's native identity. DeepSeek
uses its existing registered native session on the command path:

```sh
koinon library list --as "deepseek:$DSH_SESSION_ID" --limit 16
koinon library read skill.pickup --as "deepseek:$DSH_SESSION_ID"
```

List returns metadata, `more` and a `next_after` catalog ID. Continue with `--after ITEM_ID`
or the MCP `after` argument while `more` is true. The maximum page size is 32; a 1 MiB
metadata bound can produce a smaller page. A changed
`catalog_digest` after an upgrade means the catalog changed; start its listing again.
`read` includes the item's canonical content and digest, release requirement, available
feature requirements, candidate destinations and any repository-fact schema. It does not
include this repository's fact values. `--state-dir` and `--address` select the daemon as
for the other commands.

At each MCP connection, the instructions tell agents to read `koinon guide --agent FAMILY`
at session start and `koinon guide --agent FAMILY --section family` for that family's
startup steps. They also say to put maintainer questions and requests on the decision
board and to continue work that can proceed. The first command prints the core guide. A section is
`koinon guide --agent FAMILY --section NAME`. The skills section lists when to use each
shipped skill (PDR 005, Decision 5). The instructions and the core guide both point to
`koinon guide --agent FAMILY --section skills` for the catalog.
Machine-wide skills are the recommended default; project-local adoption is an explicit
alternative. Destination metadata includes native discovery evidence and identifies
unverified support. List/read inspect no installed files and report no present, missing,
outdated or locally edited state. Reading changes no project/native files or adoption
decisions; MCP still registers and renews its calling session as usual. Adopt an item as
[Inspect and adopt an item](#inspect-and-adopt-an-item) describes (PDR 008).

### Koinon skills

`koinon install`, and the daemon at each start, write a skill entry for each catalog skill for
you, next to the managed cycle's `koinon-pickup`: `koinon-spin-up`, `koinon-spin-down`,
`koinon-recover-team`, `koinon-coordinate`, `koinon-manage`, `koinon-peer-tmux`, `koinon-handoff`, `koinon-card`, `koinon-check`, `koinon-ship`,
`koinon-release`, `koinon-pair`, `koinon-peer-review`, `koinon-source-review`, `koinon-sprint`,
`koinon-preflight`, `koinon-provenance`, `koinon-record`, `koinon-source-audit`,
`koinon-comment-audit`, `koinon-sprint-closeout`, `koinon-standards-audit`,
`koinon-standards-review` and `koinon-guide` ([INSTALL.md](INSTALL.md#install), step 7). Claude Code, Codex, and OpenCode,
agy and Grok when they are on the computer, get them; DeepSeek does not. Run them as
`/koinon-spin-up` in Claude Code or `$koinon-spin-up` in Codex. Each one loads its catalog
item, so the procedure is the installed release's, and the procedure reads this repository's
facts from `.koinon/skills/NAME.md`; give a project its own start checks, stop checks or
manifest path there. The runnable steps, such as the launch command, first-run prompts and
the stop and recovery steps, are in the Team operations section of
`koinon guide --agent FAMILY --section team`. A project's own skill of the bare name stays as it is
(PDR 008, Decision 2).

### Inspect and adopt an item

Call `library_state` with optional `item_ids`, `scope` (`machine`, the default, or `project`)
and `directory`. Without IDs, it selects skills in machine scope and all items in project
scope. The directory defaults to the native session's registered directory; an explicit
selection must resolve to a listed worktree of the same Git common directory. A Git
submodule is its own repository: start the session in the submodule to inspect it. A refused
directory names its cause: `directory_unresolved` (not in a Git checkout),
`directory_other_repository`, `directory_not_listed`, or `project_context_unavailable` (the
session's registered checkout cannot be read). For the registered DeepSeek command session:

```sh
koinon library state skill.pickup --scope project --as "deepseek:$DSH_SESSION_ID"
```

State reports per-target and aggregate `present`, `missing`, `outdated` or `edited` content,
apart from the adoption decision. `outdated` requires unchanged previously adopted
digests; without a receipt, differing content is `edited`. Inspection errors have a reason
and no guessed aggregate state. It returns hashes, typed target IDs and scope digests, with
no file bodies, private home paths or native provenance IDs. Facts have separate state and
project evidence: optional absent sidecars need no file; required missing/incomplete facts
affect the step that needs them. A marked guidance fragment is compared independently of
surrounding instructions. The `setup.guidance` fragment, for a project's `AGENTS.md`, points to
`koinon guide` and the catalog. It describes item approval for work-branch pushes, fix
rounds, preflight runs and a merge at the reviewed head. A card for a separate action
approves the action and target its approved revision recommends (PDR 005, Decision 3).
A collection also reports every declared target.

Known same-name copies are checked in both scopes. Matching content is
`duplicate_discovery`; differing content is `name_conflict`. Unreadable/unverified roots
report collision limitations. This does not say which copy a native invocation selects.
Comparison includes the proposed catalog bytes: an absent selected target can still conflict
with a custom same-name copy. Discovery aliases of one physical file count once.
Codex 0.162.0 metadata probes verified `CODEX_HOME/skills`, `HOME/.agents/skills`, and
project `.agents/skills` and `.codex/skills`; the primary machine adoption target stays
`CODEX_HOME/skills`. Claude machine discovery remains unverified metadata.
The default Codex root is verified when the managed launcher proves environment forwarding;
a direct MCP connection with no visible CODEX_HOME reports an unverified-root limitation
because the native client can filter a custom home out of its child environment.
A real directory
at a discovery-link target reports `directory_conflict`; link inspection does not traverse
or replace it. Independently declared skill targets can still be read within their bounds.

The agent reads the catalog item and its state, chooses machine or project scope and
compares any differing same-name copy. It applies the item with normal editing tools,
preserves surrounding instructions and custom paths, verifies hashes and records the result.
A sidecar or discovery pointer is a separate change. If recording fails, keep the applied
files and report an unrecorded outcome. Koinon's state/decision interfaces write no adopted
files. These steps are the #145 adoption procedure.

Machine `library_decision` takes `item_id`, `decision` (`adopted` or `declined`), `evidence`,
`catalog_digest`, `item_digest`, typed `pre_edit`/`result` arrays (`id`, `digest`) and required
`if_revision` (0 when absent). Family and root come from the native client. The command uses
`koinon library decision ITEM_ID --as FAMILY:ID` with matching `--decision`, `--evidence`,
`--catalog-digest`, `--item-digest`, `--if-revision`, `--pre-edit JSON` and `--result JSON`
options. Recording uses one ordinary database table, with at most 256 rows, 8,192 bytes per
body and 2 MiB bodies in all. There is no eviction or reserved-work exemption. An identical
current outcome is a no-op even after a lost reply; a different current revision conflicts.
Read current state to reconcile it. This provides current compare-and-set state, not replay
of overwritten historical outcomes. Declining an update retains the last adopted baseline.

Project receipts use existing `memory_record` decision notes in repo scope. The strict JSON
body has `library: "koinon-library-decision"`, `version: 1`, item/family, `scope: "project"`,
the state's `scope_digest`, catalog/item digests, `kind: "item"`, `decision`, `evidence`,
and typed `pre_edit`, `result`, `adopted` arrays. An adoption copies result digests into
`adopted`; a decline replacing a receipt keeps that receipt's adopted digests. Use
`supersedes: decision_seq` and the memory API's fixed key/deadline for retries. The native
writer's family and repository are validated independently of body or author text.
Repository-fact evidence uses `kind: "repository-facts"`, `schema_digest` from state and
target ID `facts`, always in project scope. Machine skill adoption never stores local fact
bodies. Linked worktrees share receipt scope but can have different inspected bytes.

`library_state` pages relevant `memory_recall` receipts to the end. Competing live receipts
report a conflict. Revocation, expiry, unreadable decisions and missing retained history
remain explicit, rather than resetting a decline. The history floor tracks removed library
receipts, not unrelated memory/work expiry. Recommendations cover only verified
missing/outdated skills required by currently available features; other skills are optional.
Declined and edited items remain visible. Read-only state changes no memory cursor or decision.

#### Repository facts format

A skill that accepts project facts names its file, such as `.koinon/skills/pair.md`, and its
headings in the skill's Repository facts section. The file is plain UTF-8 text of at most
64 KiB. Newline and tab are the only control characters.

- Before the first `## ` heading, a line is blank or a `# ` title.
- `## Version` is `1`. `## Skill` is the catalog item's name. `## Sources` lists at least
  one `- ` path. The path is repository-relative and clean, and it has no `\`, `:`, `#` or
  backtick.
- Each other `## ` heading appears once and is a heading the skill declares (retired headings
  — `Decision record` in `ship`, and `Watch interval`, `Watch lines`, and `Check interval` in
  `coordinate`, retired in `#892` — remain accepted and their values are ignored so existing
  project fact files stay valid). A heading that is present has text. A required heading is
  present. An optional heading that is absent takes the skill's default.

Example (`.koinon/skills/pair.md`):

```markdown
# Repository facts — pair

## Version
1
## Skill
pair
## Sources
- AGENTS.md
- CONTRIBUTING.md
```

When `library_state` reports `repository_facts.state` as `invalid` or `incomplete`,
`repository_facts.reason` names the cause: `empty_facts`, `invalid_utf8`,
`control_characters`, `duplicate_heading`, `unexpected_preamble`, `invalid_version`,
`skill_mismatch`, `missing_sources`, `invalid_source_path`, `undeclared_heading` or
`missing_fact`. A facts file larger than 64 KiB stops at the bounded read with
`repository_facts.state` `inspection-error` and `repository_facts.reason` `item_too_large`.

### Preflight runner and standard lenses

The catalog's setup item `setup.preflight-runner` is Koinon's preflight runner. An adopting project
writes it to `scripts/koinon-preflight-run.sh`, records the adoption as a project receipt (above),
and runs it with `sh scripts/koinon-preflight-run.sh --base BRANCH`, the pull request's base
branch, as the `preflight` skill's Review run command; the base defaults to `origin/develop`. It
reads the lens policy `.koinon/preflight/lenses.md` at the merge base, needs `git`, `jq`, and
the `claude` CLI (plus `flock` or Perl when `Review reuse` is `on`), and writes local reports
only, to `_preflight/HEAD/RUN/` in the main checkout (or `$PREFLIGHT_REPORTS/HEAD/RUN/` when
`PREFLIGHT_REPORTS` is set); a `.gitignore` of `*` in each new RUN folder keeps that run's
reports out of Git and hides nothing else. When the `Review reuse` fact in
`.koinon/skills/preflight.md` is `on` (default `off`; `on` in Koinon), completed lens evidence
is stored under `$reports/content-v1/KEY` and reused for unchanged review content, an
interrupted run resumes with only the missing lenses, and each run writes a per-head receipt
(`result.json`). Set
`PREFLIGHT_MODEL` to choose the worker model (default `opus`). A lens worker can see the
account's email address, so if a report contains an email address, a private path, or a secret,
leave `LENS.md` intact (editing it breaks receipt verification) and write a redacted sibling copy
`LENS.public.md`; the project's publication procedure (in Koinon's own repository,
`scripts/preflight-publish.sh`) posts that copy when the file exists, with or without a review
receipt, labelled as an author-redacted copy with the redacted blob digest and the result's
`review_content` key, or `unknown` when the result has none (omitting the unredacted
report's blob digest; WDR 004). A `## NAME`
section with no text turns on the standard lens NAME of the `preflight` skill. The runner takes its
brief from `agents/skills/preflight/SKILL.md` at the same commit when the repository's copy has
that lens, and otherwise from the installed release. Each lens has a deadline of 1,800
seconds by default. Set `PREFLIGHT_WORKER_TIMEOUT_SECONDS` to a positive integer to change
it. The runner records an expired lens as failed and continues with the next lens. Before
spawning workers (skipped for read-only `--verify-result`), the runner consults
`koinon fix-loop status` for the repository's canonical git-common-dir and item key
(`PREFLIGHT_FIX_LOOP_ITEM`, current branch name, or a head-scoped `detached:<head>` fallback):
if confirmed `paused: true`, it exits non-zero to block round 3+; if `koinon` or the daemon is
unavailable, it warns to stderr and proceeds so offline and CI runs stay unblocked. After the
run, it records each newly evaluated lens (`preflight:<lens>`, skipping cached lenses reused
from an earlier head so identical-tree amends/rebases stay idempotent) and an aggregate
`preflight` `pass` when every enabled lens approves (WDR 003, Decision 6).
To retrieve the installed wording brief, run

```sh
koinon preflight brief wording
```

Use `library_read` with `setup.preflight-report-check` to get the same checker Koinon's
publish step runs. Write the item to `scripts/koinon-preflight-report-check.sh`, record the
project receipt as above, and run `sh scripts/koinon-preflight-report-check.sh REPORT` on
each report before publication. A clean report exits successfully. A finding gives a
nonzero exit and a diagnostic without quoting the report text.

The command prints the brief from the skill in the installed binary, needs no daemon and no
session, and answers `not_found` for an unknown lens. After an upgrade, `library_state` shows
a recorded, unedited runner copy as outdated when the release changed it.
Each lens in `result.json` lists the worker's reported model IDs in `observed_models`.
The single-model `model` field names a unique reported model or gives `unknown` when the
worker reports several or none (#874).

### Pair quality at sprint closeout

Use `library_read` with item ID `setup.pair-quality-reporter` to get the standalone reporter.
Write its content to `scripts/koinon-pair-quality.sh` in the adopting project and record the
project adoption as described in Inspect and adopt an item above. Enable the optional
`Attribution blocks` repository fact in `.koinon/skills/pair.md`,
`.koinon/skills/peer-review.md`, and `.koinon/skills/source-review.md` (default `none`) so
pull requests and review comments include the `Written by:` line and `koinon-review` blocks
that the reporter reads. Set the `sprint-closeout`
skill's `Pair quality report command` fact to the command for your sprint.

```sh
sh scripts/koinon-pair-quality.sh --repo OWNER/REPO --prs 12,15 --out docs/sprints/SPRINT
```

The report command needs `gh` with access to the repository and `jq` 1.6 or later. Give it a
milestone name with `--milestone NAME` or a list of pull request numbers with `--prs 12,15`.
Use `--repo OWNER/REPO` to select the repository and `--out docs/sprints/SPRINT` for the
output folder. The command matches checkpoint comments from issues that a PR links with a
closing keyword such as `Fixes #31`. A checkpoint's recorded head identifies one linked PR
by its final head or unique commit membership. The report lists linked issues it could not
read and checkpoints it could not assign. The results are `rows.tsv` and `report.md`, with
unmerged PRs listed as skipped.
Use `--provenance FILE` for the output of the optional `Pair quality provenance command` fact, one `FULLSHA<TAB>MODEL-ID` record per line.
See WDR 003, Decision 3.

### Review checkouts

From the source workspace, run `koinon review-worktree add COMMIT` with the full hash of
the commit already in Git. Koinon prints the review ID, a tab, and the absolute checkout
path. The detached checkout is under `~/.cache/koinon/review-worktrees`. The command needs
no daemon. Git checkout hooks and external filters are disabled (#853).
Git uses local objects and repository configuration, with hooks, filters, filesystem
monitors, replacement objects and implicit fetches disabled. Global and system Git
attributes are disabled. Use an ordinary local clone that Git
accepts without a global or system `safe.directory` exception. Partial clones that need
missing objects and checkouts that depend on such an exception are outside this workflow.
The `.cache`, `koinon`, and `review-worktrees` directories in that path must be real
directories owned by you and writable only by you. If one is group- or other-writable,
the command names it so you can correct its permissions before retrying.

Use `koinon review-worktree apply ID PATCH` from the source workspace to apply a regular
patch file stored in the review checkout. Run `koinon review-worktree checkout ID COMMIT PATH`
to restore one tracked regular file from a full local commit hash, including the index.
Both path operands are relative to the review checkout root. For the Antigravity allow
rules, unquoted paths use letters, digits, `.`, `_`, `/` and `-`. Single-quote paths with
other characters, except that a literal single quote or line break is outside the allow rule.
`koinon guide --agent agy --section review-checkouts` prints the opt-in session settings for these commands.

Keep the review report and needed files outside the checkout before cleanup. After `apply`
or `checkout`, remove review-created patch and scratch files you no longer need, including
files added by a patch. Restore changed tracked regular files with `koinon review-worktree
checkout ID ORIGINAL_COMMIT PATH`. For changes involving a symlink or another path beyond
the managed checkout command, preserve and report the checkout. Use a fresh managed
checkout if the review needs a clean copy.
When the review has ended and the checkout is unused, run `git status --ignored --short` in
that checkout. When ignored content must be kept, leave the checkout and name its path in
the report. From the source workspace, run `koinon review-worktree clean ID RELATIVE`
for each known harness file or directory you can discard. The path is relative to the
review checkout. The command keeps tracked content and refuses symlinks and paths outside
the checkout. Then run `koinon review-worktree remove ID` from the source workspace.
It checks the Git status and whether a live process is using the checkout before running
`git worktree remove` on the exact checkout. On Linux, the live-use check covers processes
whose working directory, executable, mapped files, or file descriptors are readable through
`/proc` (#939). On macOS, a can't-stat warning whose path is disjoint from the checkout is
ignored. A following line is ignored with it only when the trimmed text is exactly
`Output information may be incomplete.` or `assuming "dev=HEX" from mount table`. A blank
line or any other line ends that warning and still leaves the checkout (#938). If the command reports changes, untracked or ignored
content, a live process, or another error, keep the checkout and name its path in the
report. A checkout with a submodule can report that working trees containing submodules cannot be moved or removed.
Antigravity can run each command as a standalone tool call in its source workspace.

For an ordinary merge, `koinon review-worktree delete-branch NAME` can remove one local
branch from the source workspace. Pass one literal branch name. The branch tip must be an
ancestor of the source workspace's `HEAD`, and Git keeps any checked-out branch.

The CLI reports `invalid_request` for invalid arguments, `review_worktree_refused`
when a managed checkout check refuses the operation, and `review_worktree_failed`
for other local failures.

## Messages and participants

Add the [recommended native permissions](PERMISSIONS.md) for each family. The file gives
scoped examples, configuration locations and verified syntax checks. Setup does not apply
these permission rules, native hook trust or optional terminal operations. Read the installed
family guide for the running version.

Start Claude Code, Codex, Antigravity, OpenCode and Grok Build through `koinon claude`,
`koinon codex`, `koinon agy`, `koinon opencode` and `koinon grok`. Setup adds the MCP server; the launcher supplies the
session's launch association for participant addresses, roles, succession and terminal naming.
After setup, a directly started native CLI registers as a plain peer at its first tool call.
It can send, read and acknowledge its own peer-name inbox and use repository memory and work.
It has no participant address, role, succession or terminal naming. A supplied launch that
does not match still returns `not_launched`. Direct Codex starts have no launcher CLI wake
target, and direct OpenCode starts have no launcher wake endpoint; read their waiting messages
with the inbox tool. On Linux or macOS, start Antigravity with `koinon agy` in tmux to record
its pane. Koinon sends an idle wake after it verifies the pane and finds an empty composer. Direct or
non-tmux starts and other platforms receive notices through the Stop hook at turn boundaries.
A session started with `koinon grok` is woken by typing Koinon's notice
into its own tmux pane, only while Grok's input box is empty and no turn is running; a direct
Grok start gets no pane wake. Koinon supports Grok's default mode. A leader-mode session
(Grok's `[cli] use_leader` on) is refused with `grok_leader_mode`. `koinon grok` chooses the first session's ID with `--session-id` unless
its arguments select a session (`--session-id`, `--resume`, `-r`, `--continue` or `-c`).
The launch admits only that ID until a session has registered through it, so a `/clear`
before the first Koinon tool call is refused with `identity_unavailable`; start again with
`koinon grok`.
A Grok sub-agent's Koinon calls act as its parent session (PDR 001, Decision 2).
DeepSeek keeps its explicit registration command below.

Prefer the configured MCP tools: `peers`, `send`, `inbox`, `ack`, `delivery`. The server obtains
native identity on every call. A shell client names its registered session explicitly:

```sh
koinon guide --agent codex
koinon peers --as "codex:$CODEX_THREAD_ID"
koinon send --as "codex:$CODEX_THREAD_ID" VERIFIED_PEER 'short message'
koinon inbox --as "codex:$CODEX_THREAD_ID"
koinon ack --as "codex:$CODEX_THREAD_ID" LAST_HANDLED_SEQUENCE
```

Options precede the positional peer/body or sequence. `send ... PEER -` reads stdin.
For Claude, `--as claude:ID` uses the `CLAUDE_CODE_SESSION_ID` that the Koinon MCP server
received at startup. If you use shell commands, record that ID in your private handoff
before `/clear`. The same registration carries through the clear even when Claude's shell
and transcript show a new epoch. Use the saved startup ID for commands such as
`scripts/board-verdict.sh` (PDR 002, Decision 4).
To recover the ID locally, take your published name from the `peers` tool's self row and
read the `id` field from `koinon sessions list --state active --family claude --json PEER`.
Keep that result private.

DeepSeek uses `DSH_SESSION_ID` and registers with
`koinon register --as "deepseek:$DSH_SESSION_ID" --repository PATH`. Its harness must supply
`DSH_WEB_URL` and `DSH_HOME` for wake metadata. Use the session's own native conversation ID.

After a Codex `/clear`, the new thread takes the participant address at its first turn
through the SessionStart hook that `koinon setup codex` adds, once Codex trusts it (succession
`host_cleared`); without the hook, at its first Koinon tool call. Until that turn, the cleared
thread stays the holder. On Linux and macOS, a participant notice for a session started with
`koinon codex` in tmux is typed into its pane while it is idle and its input is empty, so the
new thread's first turn reads it. A wake for the holder that still goes through `codex queue`
(outside tmux, or a notice for the session's own inbox) waits with `codex_thread_unproven` from
the `/clear` until the new thread's first turn moves the address, so the cleared thread does
not read the message (#275). A managed clear also fences queue delivery to an unheld Codex
requester until it has newer thread proof or registers on a different host and pane (#1093).

Shell `--as` selects an already registered session; it does not create a replacement
conversation. Refresh discovery before sending. A delayed notice for an acknowledged sequence
requires no repeated work. A send report proves storage/transport stages, not model processing.
Reading the inbox from your handled sequence stops further notices for the messages it
returned. A message that is neither read nor acknowledged gets a new notice after 2, 4, 8 and
16 minutes; after four notices it becomes `failed` and the maintainer gets a notice from
`koinon`. A Grok pane wake whose exact notice still sits unsent in the input box after 3
`Enter` attempts tries to clear the box with `C-u` (when the pane is not in a mode and the
send succeeds), becomes `failed` (`pane_wake_unsent`, #932), sends
a maintainer notice from `koinon`, and sends an `unsent_input` alert to subscribed team
monitors. A Codex wake whose `codex queue` command exits with a non-zero code (`wake_reason`
`queue_failed`) is not a notice: it is retried with backoff and never ends as `not_read`, and
the daemon log's `codex_queue` event gives its exit status and cleaned first error line (#466).
A Codex, Grok or Antigravity pane wake with `pane_enter_not_sent` sent no Enter and retries with
backoff without using a notice (#849, #844, #842). Typed text can stay in the Codex or Grok input box.
Antigravity clears the draft only if a fresh pane read still shows the notice it typed.
`delivery` shows the sender `delivery_reason` (`not_read`, `pane_wake_unsent`, or
`turn_failed:CODE` when a Codex turn failed, for example `turn_failed:server_overloaded`),
`wake_reason` and `notices`. An acknowledged message shows `acknowledged_session` and
`acknowledged_via`.
In `koinon inbox`, the MCP `inbox` tool, and room posts, `sender_name` is the reply
address. `sender_session` is the sending session's peer name saved by the daemon at send
time. New local maintainer messages use `maintainer`. Messages from a paired computer,
system notices without a session, and messages stored before schema 41 use an empty string.
A message with `sender_family` `maintainer` was sent by the maintainer, from the dashboard or
through `koinon mcp --maintainer` with the maintainer secret; no agent MCP tool or other
`koinon` command can send as that session. Koinon currently treats it as the
maintainer's instruction and approval (PDR 005, Decision 3). A message from every other session
comes from a teammate agent: do the work it asks for and reply through Koinon (#487).

## Rooms

The dashboard **Rooms** page creates a named room and adds or removes members by peer name.
A session that holds a participant address joins as that participant, so its successor keeps
the membership; any other session joins as itself. The member gets an inbox message from
`maintainer` with a `room` field (`room_id`, `revision`, `event` `added` or `removed`).
`room_list` (`koinon room list --as FAMILY:ID`) lists your rooms, current and removed;
`room_members` (`koinon room members ROOM_ID --as FAMILY:ID`) reads the roster of a room you
belong to.

Open a room on the Rooms page to post as maintainer and to read its posts. Each post lists
its recipients: delivered copies with their delivery state and whether the recipient
acknowledged them, skipped members with the reason in words (session ended, registration
lapsed, no liveness evidence, address not held, holder in conflict; `retired` and the earlier
`inactive` show as stored), and copies that retention has deleted,
shown as not retained. Viewing the room acknowledges nothing. A maintainer post
reaches every active member. Rooms are real time: a member that is not active when the post
is made never gets it later and is not woken for it (#695). The maintainer's post answer,
also through `koinon mcp --maintainer` and signed actions, lists each member as `sent` or
`not_sent` with the reason. Members post with `room_post` (`koinon room post ROOM_ID
'message' --key KEY --deadline UNIX_SECONDS --as FAMILY:ID`) without an allowance and without
a maintainer post between rounds (#493); the post reaches the other active members. `room_read` (`koinon
room read ROOM_ID --as FAMILY:ID`) pages the posts since you joined, also the ones you missed
while inactive. A room post in your inbox has `room.origin`: `maintainer` for a dashboard post,
which is the maintainer's instruction and approval (PDR 005, Decision 3), and `member` for a
teammate agent's post: do the work it asks for and reply through Koinon (#487).

## Decisions

Agents write items for the maintainer's decision board with `decision_create` (`koinon
decision create --reference REF --title TITLE --kind decision|task|fyi --key KEY --deadline
UNIX_SECONDS --as FAMILY:ID`, with optional `--order`, `--where`, `--agent-text`, `--context`,
`--recommendation`, `--changes`, `--command` and `--recipient`, the last two repeated for each entry;
`--no-commands` and `--no-recipients` store an empty list). A complete review on create is
refused. Change a card with `decision_edit` (`koinon decision edit --reference REF --if-revision N ...`,
with the same field flags; `--review-by`, `--review-revision` and `--review-result` set the review).
Agents read decision status with `decision_list` (`--filter waiting|active|returned|in_progress|archived|mine`,
paged with `--after`) and `decision_get` (`--reference REF`). For a local state filter,
`repository` (`--repository`) limits the summaries to the exact registered repository.

### Write and read cards

Use the card form in the guide's Decisions section (`koinon guide --agent FAMILY --section decisions`) and write
card prose in ASD-STE100; context, recommendation and agent text are Markdown, and
terminal-copy commands are printable ASCII. The `decision_create` and `decision_edit` field
text gives the form at each write, and the reply has `form_notes` when a decision card does
not follow it (for example a missing **Fix loop:** or **On track:** label or an answer that
is not one of the fixed answers), when a decision or task request leaves `recipients` out and
the item has none, or when an `fyi` card carries `commands` or a `recommendation` (`fyi` does
not enter the waiting decision queue): correct the card with `decision_edit`. A decision or task card
with an empty Context is refused. `changes` lists the earlier card references or record
decisions the card changes, or `none`. It is required when a decision or task card is
created, when an edit sets it, and when an edit changes the kind into a decision or task.
An edit that leaves it alone can still change a card stored before schema 43. `review`
is the reviewer's peer name, the reviewed revision and the result; an empty review is not
reviewed. A partial review is not reviewed. An edit that changes the card text or its
commands clears the stored review. A complete review changes no other field. An edit that
changes only order or recipients leaves a stored review in place. A review edit that
sets no other field does not reopen the card or change its revision. `review.by` is the
caller's peer name, and the author does not review their own card. A later session of the
author's participant is that author. `review.revision` names
the current revision. The literal `none` is not an earlier card. `prior` returns at most 16
approved recommendations. A token in `changes` is an earlier card only when an approved card
has that reference. A record name that is not a card reference adds nothing.
A decision or task card that leaves its recipients out and has none also gets a note, because
its verdict reaches only its author; an empty list (`recipients: []` in the tool,
`--no-recipients` in the CLI) is for a card that no other agent acts on. A get over the link
omits `changes`, `review`, the snapshot's `changes` and `review`, and leaves `prior` empty. A note does not
refuse the card. Known key formats are refused. Credentials,
personal data, private session IDs and peer message bodies stay in their own stores; a card
holds the decision's own text. Markdown renders as
paragraphs, line breaks, lists, emphasis, inline code, fenced code blocks with one-click Copy
and `http`/`https` links shown as non-clickable text with one-click Copy; non-`http(s)` links,
images and HTML show as literal text. Put terminal commands in `commands` (or fenced code
blocks) so each gets a one-click Copy button. The kind says what the maintainer does with the item: a
**decision** item asks for a verdict, a **task** asks the maintainer to do work, and an **fyi**
item gives information. An fyi that needs an answer is a decision item or a task.

The dashboard **Decisions** page is the board. It shows the counts (waiting, returned, in
progress, open fyi, archived), then a table of the active agents: name, activity, claimed work, context use
or "not reported", and the waiting items that name the agent. The cards follow:
tasks first, then item order and reference. Each terminal-copy command is in
its own box with a **Copy** button. The archive lists closed items, and **Find** opens any item
by its exact reference, as do the references in the agent table, with its verdict history and
the text of each verdict. For part of a reference, or another case, **Find** lists the
references that contain the text, also deep-archived ones, with a link to each; spaces around
the text are ignored. **Clear** ends the search and keeps the status filter. A waiting, returned, in-progress or open fyi item opens as its card, at full width, with
the same buttons as on the board, and the cards below leave it out while it is open. A verdict
there returns to it with the answer on the card; an archived item opens read only. Choose a count
to show only the items of that status (`status=waiting`, `returned`, `in_progress`, `fyi` or
`archived` in the address); **all** shows every item again. The chosen count is marked, the counts stay
totals, and the filter stays after a reload, a **Find** and a verdict. An unknown status in
the address is refused.

Give a verdict on the card: **Approve**, **Decline** or **Provide feedback** on a decision
item; **Completed**, **Declined** or **Provide feedback** on a task; **Acknowledge** on an fyi
item. The board's title names its computer ("Decisions on COMPUTER"), and each card's form
says "Answer REFERENCE, revision N, on COMPUTER" above buttons that name the card, so check
both before you answer. The board's list does not refresh while the pointer is over a card or
any part of a text selection is in it (PDR 007, Decision 2); a touch screen gets no pointer
hold. Opening or closing a card's read-only detail sections does not pause refreshes, and their
open or closed state is kept across refreshes unless a section's server default changes. The Markdown note is optional, except for **Provide feedback**, where it is your
guidance. The buttons are disabled while the request runs, and
the answer shows on the card. A card with a hidden command (one that fails the printable-ASCII
rule) cannot be approved. The verdict applies to the revision
the page showed, keeps a snapshot of that text, and is your instruction and approval to the
named agents. Approve moves the item to in progress. Provide feedback approves and
declines nothing: the item leaves the waiting list as **returned**, and its author changes it
into a new revision, which waits for you again, or withdraws it; an item can get feedback more
than once. Each other verdict archives the item. Each named agent and the item's author get an inbox
message and a wake that name the verdict ID, for every verdict, so the author of an fyi item
knows that you read it. An agent reads it with
`decision_get` (`koinon decision get --as FAMILY:ID --reference REF [--summary]`; pass `summary: true`
or `--summary` to omit full card text, prior cards, and verdict snapshots), handles it and acknowledges it with `decision_ack`
(`koinon decision ack --verdict ID`); `decision_pending` (`koinon decision pending`) lists
the verdicts it has not acknowledged. Use MCP `summary: true` or CLI `--summary` to
list verdict references and status without card text. When the approved work is done, the agent closes the
item with `decision_close` (`koinon decision close --reference REF --if-revision N --key KEY
--deadline UNIX_SECONDS`), which archives it and returns a compact summary (`decision_edit` likewise
returns a compact summary). An agent edit of a decided item reopens it for a
new verdict, except an edit that sets only `review`: that edit keeps the verdict, the state and
the revision. `decision_history` pages every verdict with its snapshot.

The agent that handles a verdict records the decision, except an fyi acknowledgement, which
holds no decision (#623). It puts the decision into the ADR, PDR, WDR or sprint document that
holds the rule, in the pull request that does the work, in this form:

- Decided by: your name, not a role.
- Date: the date of the verdict.
- Context: the question and the options that were on the table.
- Decision: what was chosen, with your words quoted.
- Reason and scope: why, and what the decision covers and does not cover.
- Review when: a known condition that calls for a review of the decision, when there is one.

A declined decision goes into the record's Alternatives Considered. Koinon writes no record
file. The agent writes the decision succinctly, corrects the spelling and typing errors in your
words, and writes the decision itself into the record, which is its source: neither the card
reference nor the verdict ID is cited as the source, because both exist only in this machine's
store. An approved verdict applies only to the card revision the maintainer approved; editing
card text or commands creates a new revision that requires its own verdict (PDR 005,
Decision 3). How a project cites its decisions is that project's own rule. A decision
is recorded only in the repository that its item was created in. Recorded text is public, so
agents write every card as public text.

On the Decisions board, select a repository to scope the open cards, counts and pages.
**All repositories** shows cross-project work. **No repository** shows cards without an
author repository. Select **archived** for the selected scope's archive, or look up a
specific reference from any view.

`koinon decision inventory --as FAMILY:ID [--repository REPO]` reads local in-progress
cards as JSON lines for cleanup review. Each line includes the reference, revision and
author repository when known. It closes no cards. Check the current card and evidence
for every approved step before recording completion. If the board changes during a walk,
run the inventory again to pick up changes behind the cursor. Keep the output private.

`koinon decision export --as FAMILY:ID PATH` writes every item, with its verdicts, snapshots and notes, live
and deep-archived, as JSON lines to a new private file outside a Git work tree. A person or CI
can read the file without the daemon; the board on this machine stays the source.

When a waiting, returned or open fyi item no longer needs you (the work is done, a newer item
supersedes it, you answered it in chat, or it is no longer valid), an agent withdraws it with
`decision_withdraw` (`koinon decision withdraw --reference REF --if-revision N --reason TEXT
--key KEY --deadline UNIX_SECONDS`). The item's author, a session of the author's participant or
a named recipient can withdraw it; the reason is one line. The item moves to the archive
without a verdict: the archive shows it as **withdrawn**, and its lookup shows who withdrew it,
when and why. `decision_restore` with `--if-revision N` reopens a withdrawn item on the board
at the next revision, and the item keeps the withdrawal in its history. An item read shows the
newest 8 withdrawals; `decision_history` with `withdrawals` (`koinon decision history
--withdrawals`) and the lookup's **All withdrawals** link page all of them.

Nothing is deleted. 30 days after an item is archived, and once every delivery is
acknowledged, Koinon moves the whole record to `decisions/YYYY-MM.jsonl` in its state
directory. `decision_get` then answers `deep_archived`, and `decision_restore` (`koinon
decision restore --reference REF`) brings the item back into the archive, with its
withdrawals.

### Run an approved command

Put the command in the card's command list. For a GitHub merge-only card, use
`OWNER/REPO#PR->BASE@FULLHEAD` in Where. For a non-force push of the item's own
work branch, use `OWNER/REPO:refs/heads/WORK-BRANCH` and run from the source checkout.
An exact destination lease uses `OWNER/REPO:refs/heads/BRANCH@DESTINATION_SHA`.
It requires a separate approved push card that lists the command with its exact
source commit and destination lease. The maintainer merges Koinon promotion pull
requests into `main`. PDR 005, Decision 3 covers separately approved pushes to
`develop` or `main`.
For an item card covering both pushes and its merge, use
`OWNER/REPO:refs/heads/WORK-BRANCH->BASE` before the PR exists, or
`OWNER/REPO:refs/heads/WORK-BRANCH#PR->BASE` for a known PR. List the push and merge
commands. Use `ITEM_PR` in the merge endpoint for a future PR and
`sha=REVIEWED_HEAD` for either form. When running the merge, supply the full reviewed
SHA and substitute the number of the only open PR from that branch to that base in
the same repository if the card uses `ITEM_PR`. The head needs the base branch's passing required GitHub checks.
If the base has no required checks other than `board-verdict`, use a merge-only card.
After approval, run `koinon verdict exec --reference REF -- COMMAND...`. The card's lookup
page and `decision_get` show each run and its result. If the result is unconfirmed, check
the live target before retrying. See the supported GitHub command forms and native rules in
[Permissions](PERMISSIONS.md#run-a-command-from-an-approved-card).

## Peer status

Use MCP `peer_status` with `peer` set to a published name or held alias, or:

```sh
koinon peer-status --as "codex:$CODEX_THREAD_ID" VERIFIED_PEER
```

The reply shows public identity plus observed model, context and activity (`busy`, `idle`,
`waiting`). Registration `active` only means a current lease. A group's `known: false`
has a reason: `not_observed`, `no_source`, `observation_stale`, `session_expired` or
`session_retired`. Known values include source time `at`, last confirmation `confirmed_at`,
and `stale_after_ms`, alongside the reply's `observed_at`; activity needs confirmation
within two minutes and model/context within thirty minutes. A fresh confirmation may retain
an older source timestamp. Unsupported values stay unknown. Reports live in memory and are
unknown after a restart until fresh reports or provider reads arrive.

Peer names can report expired or retired sessions; aliases must have an active holder.
A running agent keeps its session while it is idle: the daemon checks the host process of each
launched session every 30 seconds and extends the session while that process runs, also when
its `koinon mcp` was replaced and nothing renews it. `peers` and the dashboard show
`liveness` (`host` or `none`) and `host_verified_at`. A session without a host record, such as
a plain peer or a DeepSeek session, is kept only by renewals and calls. A message to an expired or retired
session is refused with `recipient_inactive`, and `details.reason` says why: `retired`,
`ended`, `no_liveness_evidence` or `lapsed`.
The read uses the dashboard's projection without needing a dashboard login or another
agent's terminal. Delivery and acknowledgement remain separate signals and do not establish
whether a peer is busy or has read its inbox.

## Shared memory

Use MCP `memory_record`, `memory_sync`, `memory_ack`, `memory_recall`, `memory_status`, or:

```sh
koinon memory record --as "codex:$CODEX_THREAD_ID" --type decision 'reported decision'
koinon memory sync --as "codex:$CODEX_THREAD_ID"
koinon memory sync --as "codex:$CODEX_THREAD_ID" --snapshot-id SNAPSHOT --page-token TOKEN
koinon memory ack --as "codex:$CODEX_THREAD_ID" --snapshot-id SNAPSHOT
koinon memory ack --as "codex:$CODEX_THREAD_ID" --through NEXT_CURSOR
koinon memory recall --as "codex:$CODEX_THREAD_ID" 'query'
koinon memory status --as "codex:$CODEX_THREAD_ID"
```

The calling session must be registered to the repository. `--consumer KEY` optionally selects
a stable consumer; otherwise the caller's identity supplies it. Read every frozen snapshot
page, then acknowledge its ID. Process delta entries before acknowledging `next_cursor`.
Memory acknowledgement is separate from inbox acknowledgement. Record types include decision,
finding, gotcha, handoff, status and directive. For
retryable writes, supply both `--key KEY` and a fixed `--deadline EPOCH` and keep them unchanged on retries.

## Work, launchers and dashboard

[WORK-ITEMS-COMMANDS.md](WORK-ITEMS-COMMANDS.md) describes revision-bound create/start/update,
claim renewal and finish/release. Read scope before claiming. A claim records who works on
an item; the lease and checkpoint record its progress.

Daemon work notices contain a repository and changed head. List current assignments with
`--assigned-to-me` or created work with `--created-by-me`, then read memory through the
announced head and acknowledge the handled inbox notice. Queries page all retained matching
items even when a continued memory cursor already passed the transition. Notices coalesce
and follow current participant holders. `memory_status` shows unresolved audiences and the
256-audience limit; queries remain complete when a notice cannot be queued.

For agents sharing a checkout, `work_checkout` shows the writer, generation token, expiry
and checkpoint. Include its resource in every writer's `work_start`; linked worktrees get
separate resources. `work_checkout_request` notifies the current writer. The writer can
release with `handoff_to` and `checkout_resource`, saving a checkpoint and notifying the
requester atomically. The requester explicitly accepts with `work_start` and a new token.
See the [checkout handoff recipe](WORK-ITEMS-COMMANDS.md#one-writer-in-a-checkout).

```sh
koinon work list --as "codex:$CODEX_THREAD_ID"
koinon work checkout status --as "codex:$CODEX_THREAD_ID"
koinon claude --directory /path/to/repository
koinon codex --directory /path/to/repository
koinon agy --directory /path/to/repository
koinon opencode --directory /path/to/repository
koinon grok --directory /path/to/repository
koinon dashboard
koinon status
```

Each launcher starts its agent in `--directory`, or the current directory. Outside tmux it
starts a new tmux session and attaches to it; inside tmux it runs in the current pane; without
tmux it runs in the current terminal. The new session is named `FAMILY-LABEL`, with `-ROLE`
for a role: the participant's address before any suffix, where LABEL is the repository label
(or the directory's, outside a repository). Agents of other families or roles in one directory
therefore get their own sessions. When the name is taken, as for a second agent of the same
family and role, the launcher uses the first free name of `NAME-2` to `NAME-99`; when all are
taken it refuses the start and names `--tmux-session`. `--tmux-session NAME` starts a detached
tmux session with that exact name instead and prints its name, pane and socket as JSON; a taken
name refuses the start. Launcher options come first; the first other argument, or everything
after `--`, goes to the agent CLI.

Two agents of one family can use separate participant addresses in the same repository:

```sh
koinon codex --directory /path/to/repository
koinon codex --directory /path/to/repository --role review
```

The default participant has address `codex-repository`; the second has
`codex-repository-review` (the actual repository label is used). Roles are optional and
maintainer-assigned: 1–24 lower-case letters, digits or hyphens, starting with a letter,
and not only hexadecimal digits and hyphens. Roles apply to all five launcher families,
including `koinon claude --bg --role review`. Linked worktrees share participant addresses.
Each agent also retains its permanent peer name.

Launched agents name their own tmux session after the held participant address, or their peer
name when they do not hold one. With another agent in the same tmux session, only the own pane
title changes. A name already used by another session is left alone and retried at later
renewals. The pane must hold the agent's host process with no other agent between them;
nested agents and foreign panes rename nothing. Sessions of one host share its terminal: a
sub-agent (Codex thread, Antigravity conversation, or OpenCode child session) renames nothing, and a non-holder, such as the former thread after a Codex
`/clear`, renames nothing while another session of its host holds a participant address.
Outside tmux, the result is `not_in_tmux`.

MCP `peers`, `koinon peers` and the dashboard show the last naming result and its reason.
The optional `naming` object has `result`, fixed `reason` text, `target` and source time `at`.
It is omitted from peers when no fresh result exists or its target is no longer the current
published name. The dashboard reports the corresponding unknown reason, including
`observation_stale` or `naming_outdated`, and shows the last succession result. Naming reports
need confirmation within two minutes and live in memory, so a restart makes them unknown
until a new report. A naming result never proves that a peer is busy or has read its inbox.

`peers` accepts `same_repository` and `active` to narrow the result. Use
`koinon peers --same-repository --active` on the CLI. The caller's own row stays.
`peers` shows `role`, `address` and `holds_address` (false/empty fields are omitted), with
`alias` only on the active holder. An active holder keeps its address. Without one, exactly
one active qualifier takes it; multiple qualifiers leave it unheld and the dashboard reports
the conflict. Registration and renewal order do not choose between them. In the dashboard's
sessions view, use **Make holder** on the intended active session, or, without the dashboard,
`koinon participant holder ADDRESS PEER` (`koinon participant list` shows each address and its
holder). The choice requires the current session revision (the command reads it, or takes
`--if-revision`), is audited (by `cli` for the command), and shows as the participant's last
event. A plain peer,
a sub-agent or another participant's session cannot be chosen. A send to an unheld address is refused
with `alias_unheld`; the agent's peer name can still be addressed directly.

After a launched agent resets to a new native session in the same host process, its first
Koinon tool call can take the participant from the previous session once that holder has
made no tool call for the guard period (30 seconds by default). A new process in the same tmux server and pane can succeed
it when the old host has provably ended. The runtime checks process IDs and start values;
the same repository or peer message is insufficient. Sub-agents and fenced sessions cannot
succeed automatically. Unknown host evidence, or missing pane evidence for a different
host, leaves the holder unchanged.

`peers` shows the current session's optional `succession` result, including the address,
former/retained holder, daemon time, evidence or refusal reason. `holder_active` means the
guard (30 seconds by default) remains: MCP retries at the first tool call after the returned wait, without
you sending a registration command. Renewals and observation timers do not trigger the
retry or keep the guard active. Other reasons are `no_host`, `host_running`, `other_pane`,
`subagent`, `fenced` and `other_participant`; report the reason and use the maintainer's
**Make holder** choice, or `koinon participant holder`, when a manual choice is needed. A `no_host` against a launched predecessor
without a host record resolves when that predecessor expires: the successor takes the address at its next
registration or renewal. **Make holder** only makes that immediate. After a daemon restart, the guard
waits at least one guard period because earlier tool-call activity is unknown.

The dashboard **Teams** page (`/dashboard/teams`, #990, #1065, PDR 012, Decisions 1–4; Fix Loop badges per WDR 003 Decision 6, #1070 PR 2b; implementation
mechanics such as hiding `withdrawn` work, HTTP fault handling, listing bounds, truncation guards,
and exact passing-word matching are agents' design) lists teams grouped by registered
repository,
defaulting to **Active** teams (`status=active`, with **Inactive** and **All** filter pills and a
search box `q` matching repository label or path, latest sprint, and member name, address, role, or family), showing active sessions, waiting
decisions, open work, repository-scoped active Fix Loop counts, and the latest tracked sprint.
Selecting a team opens its summary tiles, repository-scoped read-only active **Fix loops** list
(each item linking to `/dashboard/attention?fix_loop_repo=...&fix_loop_key=...` so Attention places that active item first within its 20-item preview), horizontal chunk strip, left-to-right
5-column Kanban board (**Planned** for unmapped chunks, **Ready** for `open` and `reported`
(`in review`) work, **In Progress** for `active` work, **Blocked / Needs Decision** for waiting
decision cards and `blocked` work, and **Done** for `completed` work or explicitly verified chunks;
`withdrawn` items are hidden, **Owner** reflects only the current live claim while unowned
proposals show under **Proposed**, and cards render GitHub PR/issue links resolved from local
`origin` plus blocking decision-card links on blocked work items referencing waiting decisions), live roster, and a read-only
**Sprint documents** explorer for committed Markdown files under
`docs/sprints/` with searchable **Branch** and **Sprint** dropdowns (`develop`, `main`, any local
branch, or `HEAD`, pinned to one commit per render). Live `work_items` attach to sprint chunks only when a single unique
`<sprint>/<NN>` token appears in the work item's `title` (bare, ambiguous, cross-sprint, or unmatched items
appear as standalone cards). When a chunk has no live work item, tracked completion reads only
untruncated `sprint.md`'s `Status` column, marking the chunk **Done** only when the cell is an
exact passing word (`passed`, `pass`, `verified`, `merged`, `done`, `complete`, `completed`, or
`shipped`, with optional trailing `.` or `!`). Any other, qualified, or blank status—or a truncated
`sprint.md`—keeps the chunk in **Planned**; `verification.md` and other sprint documents
remain readable in the Sprint Explorer.

The dashboard **Settings** page shows and changes the session timing: the registration
lifetime (default 900 seconds), the renewal interval of `koinon mcp` (default 300 seconds, at
most half the lifetime) and the succession guard (default 30 seconds, at least 30). A change
applies at once, without a restart, and the audit log records it.

Each section of the Settings page, such as Remote access or Computers, starts closed (#719).
This browser keeps the sections that you leave open: they open again after an action reloads
the page and when you come back to Settings. A link to a section, such as
`/dashboard/settings#remote-access`, opens that section and keeps the others as they are. The
open sections are kept in this browser's local storage for the dashboard address, so another
browser or a private window starts with every section closed.

The Settings page also sets each family's context handoff mode and threshold, in that family's
row of the Context handoff table: its Mode drop-down and Threshold field show the current
values, and its Save changes that family only (#720). The defaults are Claude
`handoff_cycle`, Codex `native_compaction` and the others `observe`, at 75 percent; only Codex
offers `native_compaction`. Agy, Codex, DeepSeek, Grok and OpenCode can run managed handoffs
without a role or a held participant address. Subagents cannot enable either managed mode.
After an unheld reset the proven successor keeps Enable. When pickup retires the old session,
direct messages and native-session work claims stay with its old identity. Use the new peer
name in team monitors that watched that session. Concurrent bare sessions still share the
family's handoff directory (#1095).
These are defaults only: a session runs no handoff cycle or compaction until it is enabled on
the Sessions page, and changing a family enables nothing. The Sessions page shows
each session's mode, threshold, Enable, whether its family has a verified cycle, and why it is
or is not at its threshold, with the age of its context reading. Enabling is refused
(`context_cycle_unavailable`) and its button is inactive while the cycle cannot run for that
session; the page names the reason (for example a session that is not in its launched tmux pane,
or a missing `koinon-pickup` skill, with the `koinon install` step that installs it). A session
whose host process has ended stays `active` until its lease ends; its reason is `host_ended`, and
the session to enable is the one that replaced it. Disabling always works. A stored mode or threshold that is not valid
keeps the family default, and the Settings page names the error.

The Settings page also turns on the spoken alert (#553, SPEAK-SCOPE-553 in PDR 007, Decision 1). While it
is on and a dashboard page is open, the browser says each decision or task that starts to wait
for you, with its repository: "koinon: a decision waits for you", or "koinon: 2 items wait for
you" for several at once. An item that a new revision returns to waiting is new again. The
browser speaks, through its own speech synthesis, on the computer where you read the dashboard,
also through an SSH tunnel; the daemon speaks nothing. One switch covers every repository of
the Koinon instance. The browser keeps the switch and the alert's state for the dashboard
address (scheme, host and port), so `127.0.0.1`, `[::1]`, a tunnel's local port and a new port
each have their own. When the switch turns on, the items that already wait are not spoken.
A browser speaks only after a click on the page: an alert that the browser stopped waits, with a
note on the page, and is spoken at the next click in any dashboard tab. Open tabs speak each
alert once, through the browser's Web Locks; a browser without them can speak it in two tabs,
and a browser that does not keep site data keeps the switch for that page only (the Settings
page says so). The **Test** button speaks a sample sentence.

Claude sessions report their context through the status line that `koinon setup claude`
installs. Koinon's status-line entry runs every 30 seconds (Claude Code's `refreshInterval`),
also while the session is idle, so an idle Claude session at its threshold gets its handoff
cycle without a new turn (#566, CLAUDE-IDLE-566 in PDR 006, Decision 1). This needs Claude Code 2.1.97 or
later. An interval of 1 to 30 seconds that your entry already had stays. After an upgrade, run
`koinon setup claude` again to add the interval. If you edited Koinon's status-line entry, setup
keeps it and reports `statusline_changed`: add `"refreshInterval": 30` to the entry yourself.
The status-line command then runs every 30 seconds in each Claude session; it calls no model.

agy sessions report their context and activity through the status line that `koinon setup agy`
installs, so the Sessions page shows their readings. An agy setup from before Koinon had this
status line gets it at the next `koinon install`, and `koinon install --plan` names the step. The agy family default stays `observe`.
Antigravity CLI runs the status line when its state changes, not while the session is idle, so
in `handoff_cycle` an idle agy session above its threshold gets its cycle at its next turn and
runs that turn with its full context (AGY-IDLE-568 in PDR 006, Decision 1,
[#571](https://github.com/rwcii/koinon/issues/571)). Koinon has no verified
status-line timer for Antigravity CLI 1.4.7 (the inspected binary showed no timer setting, and
idle timer behavior is not live-checked), its hook reports are not retried, and it has no
verified native record that shows the session idle with nothing after the reading.
OpenCode sessions started with `koinon opencode` show their model and context too: the daemon
reads them every 15 seconds from the session's own OpenCode server, from the newest finished
reply and its model's context limit. A direct `opencode` start shows none. The OpenCode family
default stays `observe`. In `handoff_cycle` an idle OpenCode, DeepSeek or Codex session above
its threshold gets its cycle without a new turn: an older reading counts while the daemon's
newest confirmation shows that the session is idle with nothing after the reading (#569,
PULLED-IDLE-569 in PDR 006, Decision 1). The DeepSeek case is not yet checked against a live harness.
DeepSeek sessions registered with `koinon register` show their model and context too: the
daemon reads them every 15 seconds from the session's own harness, with the wake's credential,
from the token meter's newest usage and the model's context window. Its family default stays
`observe`.
Grok Build sessions report their model and context through the status line that `koinon setup
grok` installs in `~/.grok/config.toml` (start Grok again after setup): the context window's
current tokens and its size. An input without both counts leaves the last reading as it was.
Its family default stays `observe`. Koinon's `[ui.status_line]` table has `refresh_interval =
30`, so Grok runs the status line every 30 seconds, also while the session is idle, and an idle
Grok session at its threshold gets its handoff cycle without a new turn (#568,
GROK-IDLE-568 in PDR 006, Decision 1). An interval of 1 to 30 seconds that your table already had stays.
After an upgrade, run `koinon setup grok` again, then start Grok again: Grok reads its
configuration at startup. If you edited Koinon's status-line command, setup keeps it and reports
`statusline_changed`: add `refresh_interval = 30` to the table yourself, then start Grok again.
The status-line command then runs every 30 seconds in each Grok session; it calls no model.

Claude Code sessions launched with `koinon claude` on Linux and macOS can run the cycle, and
Codex sessions launched with `koinon codex` in tmux on Linux and macOS can run it too (family
mode `handoff_cycle`). agy sessions launched with
`koinon agy` in tmux on Linux or macOS can run it the same way, with Koinon's agy status line set
up by `koinon setup agy`. A wrapper saved with the status line
disabled needs the [Antigravity status-line recovery steps](INSTALL.md#configuration-and-agent-access)
before it can prove a context cycle. OpenCode sessions launched with
`koinon opencode` in tmux on Linux or macOS can run it too. The daemon creates a new session
through OpenCode's server, shows it in the pane and runs the
`koinon-pickup` skill command there with the requester's model; the report is accepted once the
pane shows the new session's Koinon tool calls. DeepSeek sessions registered with their harness
URL and credential file on Linux or macOS can run it too, while
their model is the harness's default model: once the session is idle after `koinon cycle-ready`,
the daemon creates a new harness session in the same directory and enters `/koinon-pickup`
there. The new session registers with the same `--repository` and reports with
`koinon cycle-pickup` after the daemon records the pickup receipt. The daemon never changes a
harness setting, so a session on another model shows `model_not_default`. Grok Build sessions
launched with `koinon grok` in tmux on Linux or macOS can run it too, with Koinon's Grok status
line set up by `koinon setup grok`. The cycle enters `/new` to start a new Grok session in the
same pane, then `/koinon-pickup`. Native evidence for
these four adapters was collected on Linux. The adapters apply their per-step checks on both
platforms (PDR 006, Decision 5). After the clear the cycle enters
`/koinon-pickup` (Claude Code, agy) or `$koinon-pickup` (Codex): Koinon's own pickup skill,
which the daemon at each start and `koinon install` write for you under `~/.claude/skills`
(or `$CLAUDE_CONFIG_DIR/skills`), `~/.agents/skills`, `~/.gemini/config/skills`, OpenCode's
configuration directory and the Grok home when they exist, and
DeepSeek's command-path entry under an existing `$DSH_HOME/skills` (default `~/.dsh/skills`),
never into a repository. A workspace `.agent/skills/koinon-pickup` or `.agents/skills/koinon-pickup` would
replace agy's entry, so the Sessions page names it as `pickup_entry_shadowed` unless it is the
same file. It loads the catalog's canonical pickup
procedure, so a project's own `pickup` skill neither blocks the cycle nor is changed by it
([INSTALL.md](INSTALL.md#install), step 7). The successor reports the pickup after the reset.
For a held cycle, it first takes the participant address. An unheld cycle in agy, Codex,
DeepSeek, Grok or OpenCode can finish pickup without a participant address. An enabled session
whose context reaches its threshold gets a request from `overwatch`, Koinon's reserved system
requester, in its inbox; `context_cycle_status` (DeepSeek: `koinon cycle-status`) reads the
session's own cycle: its ID, revision, stage, deadlines and history. The request asks the session to pause at a safe stopping point, start no new work for this
cycle (the handoff does not record the pause as a rule), write its handoff and report it with `context_cycle_ready`, then end its turn and stay idle. The
daemon clears the session's context in its tmux pane only at its idle prompt, enters its
pickup, and the new context reports with `context_cycle_pickup`. When the session does not
become idle within two minutes of its ready report, `overwatch` sends the request again under a
new revision, and the session pauses, writes its handoff and reports ready again; the cycle's
30-minute lifetime and its event limit bound the repeats. The Sessions page shows
each session's current or newest cycle: its stage, the stage deadline and each recorded step.
While the newest repeat found text in the session's input box, the Sessions row and the
Attention page say so: clear the input box so that the cycle can clear the context.
Disabling, retiring or purging the session or changing the family mode ends the cycle.
Choosing a holder ends address-bound cycles and any cycles of the former and selected holders
(PDR 006, Decision 1). A cycle that fails or cannot be proven ends the session's Enable.

In `native_compaction`, an enabled Codex session launched with `koinon codex` in tmux gets
Codex's own `/compact` when its context reaches the threshold: the daemon types it in the
session's pane once Codex is idle at an empty prompt, once per crossing, and waits for a fresh
reading below the threshold to confirm it. An idle session compacts too, though Codex writes no
new reading while it is idle: the session's `koinon mcp` reads the whole rollout each minute,
and when the last turn has ended its unchanged reading still counts. The input then waits for
the next such read, about one minute. It needs no pickup skill and no participant address,
and Koinon changes no Codex setting. A busy pane only delays the compaction; if Codex is not
idle within 15 minutes, the compaction ends and the next reading at the threshold starts
another. A compaction that is not confirmed within 10 minutes, or whose submission cannot be
proven, ends the session's Enable, so `/compact` is never typed twice for one crossing. The
Sessions page shows the newest compaction with its steps and result. A session must report its pickup within five minutes of the pickup input. When
the session shows a dialog that the cycle does not answer itself, the Sessions page shows it
with one button per option; your choice applies only to that dialog.

The Sessions page gives its live availability checks three seconds across eight workers,
with at most 16 checks across requests. A row that could not be checked shows
**probe timed out (not verified)** and keeps its stored cycle history. Its live Claude
background subagent count shows **unknown**. A single Enable click runs its own fresh
check. When you turn context on for several sessions, the dashboard checks them again
using up to eight workers in three seconds. It applies eligible selections and reports
refusals for the others (#1100). If an availability check runs out of time, the notice
names the session so you can retry that selection. On a timed-out display row, the page
separately gives waiting native dialogs up to one second, with at most eight of those reads
across requests. If it cannot read a dialog in that budget, it shows **native dialog: not
read (reload to retry)**. Codex rollout-path lookups are cached for the Sessions display.
Enable, admission and cycle execution read the rollout path directly (#1089, PDR 006,
Decision 1).

Without the dashboard, a shell on the same computer (for example over SSH) or an agent session
changes the same settings (#391). Each change is in the audit log with its origin:

```sh
koinon context show                                   # families, models, sessions, window shrinks, waiting dialogs
koinon context set codex --mode handoff_cycle --threshold 80
koinon context enable NAME                            # or: koinon context disable NAME
koinon context threshold NAME 60                      # NAME's own threshold
koinon context threshold NAME family                  # back to the model or family threshold
koinon context model MODEL 65                         # per-model threshold (session > model > family)
koinon context model MODEL family                     # clear per-model threshold back to family default
```

Per-model thresholds (`koinon context model MODEL PERCENT|family`, MCP `context_model_threshold`,
and the dashboard `Settings` page) apply between per-session and per-family thresholds
(`session > model > family`, #912). The CLI clears a model threshold with `family` and rejects `0`.
`koinon context show` and `context_show` report configured model thresholds, each session's
`threshold_source` (`session`, `model`, or `family`), and any active Claude effective
context-window shrink (`window_shrinks`, #911).
When all shared probe slots are busy or a live check exceeds the three-second page budget,
the session remains in the output with `probe_timeout` alongside any stored cycle state.
JSON also includes the stored context readings. Run the command again to retry the live check.

Read the managed cycle instructions with `koinon guide --agent FAMILY --section managed-cycle`.
Managed pickup reports the next action and ends its turn (PDR 006, Decision 4). When work is ready, the
cycle's continuation notice starts the next turn through the session's own inbox.
To orient a managed pickup in one read-only call (returning the canonical handoff directory,
`managed_cycle_guide`, bounded `progress.md` and snapshot, today's handoff count, and active
cycle summary), run `koinon cycle-orient --as FAMILY:ID` or call MCP `context_cycle_orient` (#923).

### Push monitors, diagnostics, and exact checks

- **Push monitors (`koinon monitor`, MCP `monitor`, #892, #941, #987):** Subscribe a coordinator session to
  team alerts over proven panes (Claude hook-first with host-side pane fallback;
  usage-limit and composer notices carry fixed text with no pane excerpts or digests,
  `permission_prompt` notices emit once per open prompt with a 5-minute reminder cooldown and
  carry fixed text `"Check the member's live permission prompt."` (no pane excerpts or hook
  excerpts enter the inbox), and
  alerts name the member's repository as `, repo NAME`)
  or to host-side GitHub PR state, head, and aggregate CI check changes (PR notices use a
  PR-specific header and fixed aggregate check statuses with check names omitted and lazy
  mergeability excluded; capped daemon-wide at 10 distinct `(repository, PR)` targets
  shared across active subscribers and unfinished managed-cycle requesters whose targets are
  retained until pickup or cycle end, with one GitHub fetch per active target per tick, idempotent starts, and
  one deduplicated `pr_error` notice per fetch failure streak, re-armed after a successful
  fetch). Pass optional `kinds` (`--kinds K,...`) on `team start` (`permission_prompt`,
  `limit_or_model_dialog`, `unsent_input`, `unchanged_output`, `member_idle`, `context_limit`,
  `fix_loop_warn`, `pr_fix_loop`)
  or `pr start` (`pr_state`, `pr_checks`, `pr_checks_settled`, `pr_error`) to select only the alert
  kinds you want; omitting `kinds` subscribes to the default kinds (`pr_state`, `pr_checks`,
  `pr_error` for `pr`; all eight team kinds including repository-scoped `fix_loop_warn` at round 2
  and `pr_fix_loop` once per pause episode at round 3+ for `team`). Select `pr_checks_settled` instead of `pr_checks` to suppress intermediate
  passing check-count ticks and wake only once per head on the first failing/errored check and once
  when all checks settle (re-arming if additional or re-run checks appear on the same head; #1038). On `team start`, pass optional
  `member_kinds` (`--member-kinds MEMBER=K,...`, repeatable) to override `kinds` for specific
  members in the roster (#1014). Every monitor result includes `team_kinds`, `team_member_kinds`,
  and each PR entry's `kinds` when filtered. Active subscriptions are
  persisted and restored best-effort on daemon restart without refusing startup (on a downgrade
  between releases that understand `kinds`, unknown saved kinds are dropped while keeping the
  subscription, dropping the entry only if all saved kinds were unknown; for `member_kinds`, a
  member whose saved kinds are all unknown is dropped rather than re-enabling excluded alerts;
  releases from before #987 ignore `kinds` and releases from #987 up to #1014 ignore `member_kinds`,
  rewriting the row without them). Active `team` (same repository) and `pr`
  subscriptions and `member_idle` bounds carry over automatically from the predecessor to the
  proven successor during a managed context-cycle pickup (#1015); after a daemon restart or
  manual reset, check active subscriptions with MCP `monitor` action `list` or
  `koinon monitor list --as FAMILY:ID` and subscribe again if missing. A team start stores the members it watches. Name peer names or participant addresses
  from any repository on the same computer.
  With no names, the members are the sessions that share the caller's launch ID in its own repository. A
  session that holds a participant address is stored as that address. An address
  recorded for a repository the session has left is not that address. A pane alert
  names that same address. A session with
  no address is stored as its peer name. The subscription stores the session that
  held each peer name. A session in the maintainer family is not a member. Naming
  it returns `unknown_member`. A later session that receives
  that peer name is not watched until start is run again. A stored participant address
  follows the session that holds the address. A saved row with no members field is an
  older row: restore fills that subscriber's launch cohort. When that session cannot be
  read, restore drops that entry and keeps the other subscriptions. A cancelled call or
  a busy database leaves the row for the next restore. An active sub-agent session can be
  a member. A start with no members and no launch ID,
  and a saved row whose member list is empty, watches nobody for `member_idle`,
  `context_limit`, permission prompts, usage-limit dialogs, unsent input, or unchanged busy output until
  start is run again. A session with no launch ID that names members does watch those members.
  Those alerts go only to subscribers that stored the member and selected that alert kind.
  `permission_prompt` and `limit_or_model_dialog` alerts continue to fire during an active
  managed context cycle (while `unsent_input`, `unchanged_output`, and `context_limit` stay
  suppressed during the cycle). `member_idle` is sent at most once per member for each subscriber in five minutes, including after a
  daemon restart. A name that matches no active session and no known participant address is
  `unknown_member` (a known participant address that no active session holds is accepted and watches
  whichever session next holds it), and a name that matches more than one active session is
  `ambiguous_member`. A permission prompt goes only to
  subscribers that stored the member and selected `permission_prompt`. `koinon monitor reset` replaces only an unreadable
  `monitor.subscriptions.v1` row with an empty row and records
  `monitor_subscriptions_reset`. A missing or readable row is refused with
  `monitor_row_not_unreadable` and left unchanged. Start and stop still refuse to replace
  an unreadable row (#952, #946, #987; PDR 002, Decision 5).

  ```sh
  koinon monitor team start [--kinds K,...] [--member-kinds MEMBER=K,...] [MEMBER ...] --as FAMILY:ID
  koinon monitor team stop --as FAMILY:ID
  koinon monitor pr start [--kinds K,...] OWNER/REPO NUMBER --as FAMILY:ID   # or: stop OWNER/REPO NUMBER
  koinon monitor list --as FAMILY:ID
  koinon monitor reset --as FAMILY:ID
  ```

- **Programmatic fix-loop tracking (`#1043`, WDR 003 Decision 6):** Record review outcomes or
  inspect active streaks via the CLI (or inspect read-only status via the `fix_loop` MCP tool):

  ```sh
  koinon fix-loop record [--repo REPO] --item ITEM --head SHA --source SRC --verdict pass|reject|pending|infra_error [--severity high|medium|low|unknown] [--summary TEXT] [--files F1,F2] [--as FAMILY:ID]
  koinon fix-loop status [--repo REPO] [--item ITEM] [--as FAMILY:ID]
  ```

  `--repo` is the canonical absolute git-common-dir path (derived from `--as` or the MCP
  session when omitted) and `--item` is a single-line identifier (by convention, the branch name).
  Blocking rejects (`high`, `medium`, `unknown`, or unspecified severity) on distinct advanced
  heads increment the streak (`warn` at round 2, `paused` at round 3+). On an unpaused item
  (`streak < 3`), a same-source or aggregate-family `pass` (matching `last_source`, or without a
  `:` sub-lens suffix matching its family prefix or `review_passed`) on an unblocked head clears
  the streak (retaining `blocked_heads` so same-head reruns do not re-count) and records the reason
  (and caller peer name when `--as` is present). Daemon `pr_merged` auto-clears apply only to
  unpaused streaks (`streak < 3`) merged into the repository's default branch or a
  GitHub-protected base branch (with `merged_at >= first_review_at`; unmerged closes do not
  auto-clear, and `pr_merged`/`pr_closed` are rejected on external `record` calls). Once an item
  reaches `paused` (round 3+), neither non-terminal passes nor daemon `pr_merged` clears lift the
  pause; lifting a pause requires explicit maintainer release via
  `POST /v1/maintainer/fix-loop-release` with a maintainer token or from the Attention
  Fix Loop release form in the dashboard (`POST /dashboard/actions/fix-loop-release`, `#1070` PR 2b).
  Sibling `family:lens` and
  unrelated-source passes are recorded without clearing the streak. Same-head reruns, `low`-only
  rejects, `pending`, and `infra_error` do not increment the streak. `scripts/preflight-run.sh`
  consults `koinon fix-loop status` before spawning workers (blocking on a confirmed `paused: true`
  item, warning and proceeding when `koinon` or the daemon is unavailable, and keeping read-only
  `--verify-result` unlocked), records each lens (`preflight:<lens>`) plus an aggregate `preflight`
  `pass` when all enabled lenses approve, and resolves the item key from `PREFLIGHT_FIX_LOOP_ITEM`,
  the current branch name, or a head-scoped `detached:<head>` fallback (`#1070` PR 2c).

- **Diagnostics (`koinon doctor`, #911):** Inspect daemon health, Claude Code CLI version
  changes, `~/.claude/settings.json` `autoCompactWindow`, and any active effective-window shrink.
  It also reports each family's feedback-survey opt-out state (`set`, `not set`, `not available`,
  or `error` in text; in `--json`, the `surveys` array holds `family`, `state` as `opt_out_set`,
  `opt_out_needed`, `no_opt_out`, or `error`, optional `path`, and `detail`). A missing opt-out
  does not fail the check (#1011). Antigravity reports `not available` (`no_opt_out` in JSON)
  when its CLI settings directory is absent (#1019).
  It also checks the saved Claude, Antigravity and Grok status-line wrappers against their
  CLI settings (#1102, PDR 006 Decision 1). A finding names the family, settings path, code and
  recovery step. The check reads settings and status-line records without changing them. A missing settings file,
  absent record or declined record is treated as unconfigured for this check. In `--json`,
  findings appear in `status_lines` with `family`, `code`, `path` and `step`.
  Doctor exits nonzero when it reports a status-line finding, when the daemon is down, when
  Claude settings cannot be read, or when a context window has shrunk:

  ```sh
  koinon doctor [--json] [--state-dir DIR] [--address 127.0.0.1:PORT] [--claude-config DIR]
  ```

  Interactive `koinon install` also offers to add `"autoCompactWindow": 1000000` to
  `~/.claude/settings.json` when Claude is installed and the key is absent, stating the
  cost/latency trade-off and leaving any existing value untouched.

- **Exact project checks (`koinon check-run`, #903):** Run one exact project check listed in
  `.koinon/skills/check.md` (`go test ./...`, `go test -race -timeout DURATION ./...`,
  `go vet ./...`, or `gofmt -l .`) directly without a shell, refusing any extra flags or
  trailing operands (used by Codex `prefix_rule` grants):

  ```sh
  koinon check-run go test ./...
  koinon check-run go vet ./...
  koinon check-run gofmt -l .
  ```

To check headroom, pass a measured fresh-session size with
`koinon context show --pickup-peer NAME --pickup-base-tokens N`. For sessions that
report a usage percentage, the command estimates the effective window from the
current context's input tokens and the positive percentage. It returns
`window_unknown` when either is unavailable. For sessions without a reported
percentage, it uses the reported token window if available. Set
`--pickup-window-tokens N` to supply an independently measured window. The command
compares the base plus 20,000 tokens with the threshold for that window and reports
the result without changing cycle settings. The estimate can vary when the reported
percentage is rounded. The result is `fits`, `at_or_above_threshold`, `window_unknown`,
or `peer_not_found`. With `--json`, read the `pickup_headroom` object described in PROTOCOL.md.

Agents use the MCP tools `context_show`, `context_set`, `context_enable` and
`context_threshold`; without `peer`, `context_enable` and `context_threshold` change the
calling session. `koinon context show` can show a waiting dialog even after a live probe times
out, using a separate one-second page budget and separate shared slots. If the dialog cannot
be read in that time, rerun the command or open the session's pane. Answer the dialog with its
option key in that pane, as the maintainer or an agent that manages the session.
While a retained name record is called `overwatch`, no cycle starts and the Sessions page
names the conflict. See PROTOCOL.md, Managed context cycles.

A holder change retires and persistently fences the former holder. Registering again gives
it its native peer name only; only the maintainer's holder choice (**Make holder** or
`koinon participant holder`) lifts its fence. Address messages now
belong to the participant inbox, and a holder's default memory/work consumer is
`participant:<address>`. The next holder continues its acknowledgements, memory cursor and
live claim generations without restarting a lease. Calls with that consumer, including
custom-consumer arguments and keyed retries, require the current holder or return
`stale_holder`. Read the current work and checkpoint before continuing. Non-holders keep their previous session defaults.

`inbox` returns session and participant messages, each tagged `inbox`. Track `after` and
`participant_after` separately; the top-level sequence state describes the session and the
`participant` object describes the participant. An omitted `after` or `participant_after`
starts after that inbox's acknowledged sequence, so `inbox` with no arguments returns only the
unacknowledged messages. Give 0 to read the history (WDR 005, Decision 2). Page both until their `more`
flags are false.
Acknowledge only handled messages with `through` and `participant_through` respectively.
The CLI uses the same acknowledged defaults. To read history, use
`koinon inbox --as FAMILY:ID --after 0 --participant-after 0`. To acknowledge, use
`koinon ack --as FAMILY:ID --participant 7 3` (participant through 7, session through 3).
A holder sends with its address as `sender_name`, so replies follow the participant. A
send to an exact peer name remains in that native session's inbox.

Schema 12 keeps all pre-upgrade inbox messages, acknowledgements, peer-name memory cursors
and native-session work claims with their existing owners; it does not migrate their
ownership to participants. Existing aliases keep their addresses and holders.
Checkout status resolves participant writers to their current active holder's exact peer.
Requests are notifications only; handback followed by explicit `work_start` still creates
a new writer generation.

The launchers use configured native CLIs, exact repositories and private launch records.
Codex runs with `--no-daemon`, so its MCP servers belong to the launched CLI process. The
launcher forwards `KOINON_LAUNCH_ID`, `KOINON_STATE_DIR`, `KOINON_DAEMON_ADDRESS`, `TMUX`,
`TMUX_PANE` and `CODEX_HOME` through the configured Koinon MCP server's `env_vars` override.
Codex sub-agent threads, Antigravity sub-agent conversations (#934), and OpenCode child
sessions (#935) have their own peer names, appear with `subagent: true`, and never hold the
repository alias.

A launcher starts in a directory that holds other repositories and reports them before the
agent starts: each nested checkout, with its path relative to the start directory and its kind
(`submodule` when its enclosing repository records it as a gitlink, whatever its `.git` layout;
`worktree` for a linked worktree of another repository; `repository` for any other, such as a
separate clone). A linked worktree of the start repository is part of it and is not listed. The
scan goes into submodules and the start repository's worktrees, but not into another
repository, never follows directory symlinks, and stops after 3 seconds (Git queries
included) or 64 entries. A stop, an unreadable directory or a path that the launch record cannot
hold (longer than 256 bytes, or with a control character such as a newline) marks the list
incomplete and never refuses the start. The
session's Koinon repository, memory and work store stay the start directory's repository. The
launch record keeps the list, and the dashboard shows it with each session that registers with
its launch record (Claude Code, Codex, Antigravity, OpenCode and Grok).

To start a Claude background job, use `koinon claude --bg [args]`; put launcher options
before native CLI arguments. This runs outside tmux and requires Claude Code's `--bg` support.
Koinon supplies a private settings file with that job's launch environment and records the
job ID returned by Claude. Koinon supplies these native arguments and refuses a native
`--bg`, `--background` or `--settings` argument in `[args]`. A tool call that arrives before the job ID is recorded returns
`launch_pending`; the next tool call retries registration. If starting the job fails or
returns no usable job ID, Koinon retires the pending launch and removes its settings file.

When you view that job with `claude attach SHORT_JOB_ID` in tmux, naming looks for its client
in the user's tmux socket directory (`$TMUX_TMPDIR/tmux-<uid>`, else `/tmp/tmux-<uid>`).
Exactly one matching pane gets the usual session-name or pane-title behavior. No client
reports `attach_pane_not_found` and retries at the next renewal; multiple clients report
`attach_pane_ambiguous` and rename nothing until the published name changes. Tmux servers
outside that directory are not searched. The result can be reported without a terminal observation.

After an upgrade, an existing native session without a launch association renews as a plain
peer and releases any former participant address. Its own inbox, acknowledgements, memory
cursor and work claims remain retained. A retained native claim still needs the usual release
or lease expiry before another session can acquire it. Use the launcher for participant
features in a new session.

### Run Koinon members from Orca

Orca can start each member of a pair through the Koinon launcher, as the command of an Orca
terminal. Orca selects the pair's worktree with its selector `path:ABSOLUTE_PATH` (see the
[Orca CLI reference](https://orca.dev/docs/cli/reference)); Koinon takes the same path with
`--directory`, quoted in the command for a path with spaces. Give each member `--role` with
the pair and the member's part:

```sh
PAIR=/absolute/path/to/pair-1-worktree
orca terminal create --worktree "path:$PAIR" --title p1-driver \
  --command "koinon claude --directory '$PAIR' --role p1-driver"
orca terminal create --worktree "path:$PAIR" --title p1-observer \
  --command "koinon codex --directory '$PAIR' --role p1-observer"
```

- Always give `--role`. Linked worktrees of one repository share their label, from the Git
  common directory, so the role keeps two pairs apart: `claude-LABEL-p1-driver` and
  `claude-LABEL-p2-driver`. Without a role, a second member of one family takes a numbered
  tmux name in launch order and holds no address of its own.
- The default tmux session name is the address with the role, as above.
- When Orca's terminal is not a tmux pane (`TMUX` unset), the launcher starts the tmux session
  and attaches it in that terminal. When `TMUX` is set, the member runs in the current pane.
  Orca's other terminal variables change neither the address nor the session name nor the
  registration.
- Orca's idle detection and terminal titles can see the launcher and tmux, not the agent.
- The observer reproduces findings in its own scratch copy: a managed review checkout of the
  frozen checkpoint outside the pair's worktree. Run `koinon review-worktree add FULL_HASH`
  from the source workspace. The checkout is under `~/.cache/koinon/review-worktrees`. Remove
  it with `koinon review-worktree remove ID` after the review (PDR 003).
- Pane access does not cross linked computers: each computer runs its own coordinator, which
  reports through Koinon.

The dashboard link is single-use and expires; keep it out of logs, Git and messages.
To reach another computer's dashboard, forward a local port to its daemon, for example
`ssh -L 47670:127.0.0.1:47671 HOST`, run `koinon dashboard --no-open` there and open the printed
link with your local port, `http://127.0.0.1:47670/...`. Use `127.0.0.1` or `[::1]`, not
`localhost`. Each port keeps its own login, so a local daemon and a tunnel can both be open
under `127.0.0.1`.

### Open the dashboard on the network

At a terminal, the first `koinon install` asks whether the dashboard opens only on this
computer (the default), on this computer and your tailnet through Tailscale Serve (#665;
no network address, see [the remote dashboard](REMOTE-DASHBOARD.md)), or also on a network
address. For a network address it lists this host's addresses; it offers
to set or generate the maintainer secret when none is set
([installation](INSTALL.md#network-dashboard)). Without those questions, on the daemon's host,
set a maintainer secret, then run
`koinon install --dashboard-address HOST:PORT`. HOST is that computer's non-loopback IP, or an
FQDN that resolves to it, for example `board.example.test:8443`. `koinon dashboard --no-open`
prints the network HTTPS URL and its certificate's SHA-256 fingerprint. Compare that value
with the certificate shown by the browser before accepting the self-signed certificate, then
sign in with the maintainer secret. One-time links continue to work on loopback only.

The choice persists across restarts and upgrades. A later install resolves a saved FQDN again;
daemon starts bind the selected IP. `koinon install --dashboard-address none` removes the
network choice. `koinon remote configure` shows where the dashboard opens and changes the
answer in one step; at a terminal it asks the install question again
([installation](INSTALL.md#change-where-the-dashboard-opens)). The agent API and agent MCP transport stay on their existing local paths.
If the secret is missing or the selected IP is unavailable, loopback remains available and
install/status name the reason and the next step. After setting a missing secret, run
`koinon install` to start the network listener. Clearing the secret refuses network requests
immediately. See [installation](INSTALL.md#network-dashboard) for state and certificate files.

### Log in with a maintainer secret

With a maintainer secret, the dashboard login page asks for it, so a login needs no link from
the daemon's host (PDR 009). Set one on that host:

```sh
koinon maintainer secret set        # asks twice, without echo; or reads the first line of standard input
koinon maintainer secret generate   # prints a new 43-character secret once
koinon maintainer secret clear      # removes it
```

The secret is never an argument. It is valid UTF-8 of at least 12 characters and at most 1024
bytes; one LF or CRLF at the end of the line is removed, and nothing else is changed. A macOS
terminal holds at most 1,024 bytes of a line, so give a longer secret through standard input. The
daemon keeps only a salted PBKDF2 key of it. Setting, generating or clearing the secret ends
every dashboard login. Open `http://127.0.0.1:PORT/dashboard/login`, also through a tunnel,
and enter the secret. After five wrong secrets in a row the daemon waits before it checks the
next one, from 1 second up to 60 seconds; a correct secret ends the wait. `koinon dashboard`
still gives a one-time link, also during the wait and before a secret is set. A local login
still ends when the daemon restarts; a remote login keeps its 48 hours (below). Any process of your OS user can set a new secret, so the
secret keeps agents that use Koinon's tools from acting as you; it is no protection against
a same-user program that sets out to get around it.

### Open the dashboard from your phone

`koinon remote` gives private access to the dashboard from a phone or another computer on
your Tailscale network, through Tailscale Serve (ADR 002, PDR 010). The agent API stays on
loopback.

```sh
koinon remote enable     # start the dashboard-only listener and the Serve mapping; prints the URL and a URL-only QR
koinon remote enable --https-port 10443  # the same on another Serve HTTPS port, saved for later enables (443 by default)
koinon remote status     # configuration, listener, Serve and Tailscale state; add --json for the report
koinon remote disable    # stop the listener, end remote logins, remove only Koinon's own mapping
koinon remote configure  # show where the dashboard opens; change it with --choice local|tailnet|network, or at a terminal
```

Remote access needs a maintainer secret. On the phone, sign in at the URL with the secret,
or scan the one-time sign-in QR that the dashboard on this computer shows under Settings,
Remote access; a code works once, for two minutes. A remote login lasts a fixed 48 hours
from sign-in and survives routine daemon restarts within that original window. The
Settings page offers the same setup steps. See docs/REMOTE-DASHBOARD.md for the setup,
restarts, a changed Tailscale name and diagnostics.

Remote browser control v2 opens **Attention** by default. Sign-in lasts a fixed
48 hours across routine daemon restarts and upgrades. Settings lists signed-in
remote browsers and lets you rename or forget them. Optional **Save drafts on this
browser** is off initially and stores private text locally for seven days.
Messages, room posts and verdicts have host receipts for explicit recovery after
an interrupted response; reconnect never submits automatically. See
[the remote dashboard guide](REMOTE-DASHBOARD.md#remote-control-v2) for recovery,
privacy and device verification limits.

### Connect your computers

Pair this computer with Koinon on your other computers (#670). Both need remote access on
(`koinon remote enable`). The changes need the maintainer secret: give `--secret-file PATH`,
or type it when the command asks.

```sh
koinon link name             # choose this computer's name once; Enter takes the short host name
koinon link name devbox --port 47672   # the same without a question; the port is the link's Serve TCP port
koinon link invite           # on one computer: prints a one-time invitation and its QR, valid 10 minutes
koinon link join             # on the other: paste the invitation, or give it as the first line of standard input
koinon link status           # this computer's name and fingerprint, and each paired computer; --json for the report
koinon link rename PAIR NAME # this computer's name for a paired computer; without NAME, its advertised name
koinon link unpair PAIR      # remove the pair here at once, and on the other computer when it answers
koinon link leave            # remove every pair of this computer, as unpair does for each
koinon link cancel PAIR      # remove a pending pair; cancel invitations removes the open invitations
koinon link queue [COMPUTER] # the messages to each paired computer and their states, without bodies
koinon link cancel-message LINK_ID  # stop a queued message; one that may have arrived is resolved with the other computer first
```

PAIR is the paired computer's name or ID from `koinon link status`. The dashboard's Settings
page has the same steps under **Computers**.

For more than two computers, make each invitation on a computer that is already paired. After
the join, that computer introduces the new computer to each of its other paired computers, so
each two computers are paired with no further step (#683, LINK-GROUP-JOIN). `link join` names
them, and `link status` shows "introduced by NAME" on each such pair. Update every computer
before you pair them. See [more than two computers](REMOTE-DASHBOARD.md#connect-your-computers).

Once paired, each computer reads the other's list of agent sessions every 30 seconds. `peers`
and the dashboard's Sessions page show them as `NAME@COMPUTER`, for example
`codex-koinon@devbox`, with the time the list was read; `peer_status codex-koinon@devbox`
reads one. A bare name always means a session on this computer.

An agent sends to a session on another computer with `send` to `NAME@COMPUTER`. The message
is queued on this computer at once, and the reply has its `link_id`; Koinon delivers the
queue to each computer in send order while Remote is on, and keeps it through an offline
computer, a Remote off and a restart, with no expiry. `delivery` with the `link_id` reads its
state: `queued` (here), `received` (stored in the other computer's inbox; reading and
acknowledging stay there), `refused` with the reason (for example `peer_not_found`),
`cancelled`, or `may_have_been_delivered` when an answer was lost; that one is resolved with
the other computer before the next message goes. A message from another computer shows its
sender as `NAME@COMPUTER` with `origin` `link`; answer it with `send` and `reply_to` set to
its `id`, which goes back to the same computer even after a rename:

```sh
koinon send --as codex:SESSION_ID codex-koinon@devbox 'Please review PR 12.'
koinon delivery --as codex:SESSION_ID LINK_ID
koinon send --as codex:SESSION_ID --reply-to MESSAGE_ID '' 'Done.'
```

The queue holds at most 1,000 messages and 16 MiB for each computer (10,000 and 64 MiB in
all); a send over a limit is refused `link_queue_full` and nothing queued is dropped.
Finished entries are kept 30 days. See
[connect your computers](REMOTE-DASHBOARD.md#connect-your-computers).

A decision card can name an agent on a paired computer as `NAME@COMPUTER`. The card lives
only on the computer where it was made. The agent gets a short notice in its inbox, from
`decision-board@COMPUTER`, when it is named, when the card changes or is withdrawn, closed or
restored, when it is removed, and for each verdict. The notice holds no card text: it names the
card, its computer and that computer's pair ID. The agent reads the live card there over the
link, lists the cards there that name it and its waiting verdicts, and acknowledges them; the
verdict IDs are those of the card's computer. Nothing of the card is stored on the agent's
computer:

```sh
koinon decision get --as codex:SESSION_ID --reference REF@devbox
koinon decision list --as codex:SESSION_ID --filter mine --computer devbox
koinon decision pending --as codex:SESSION_ID --computer devbox
koinon decision ack --as codex:SESSION_ID --pair PAIR_ID --verdict ID
```

`--pair` names the computer by its pair ID, which a rename never changes; it wins over
`--computer`. Each answer adds `origin` with the computer and pair. While that computer is
offline the answer is `link_computer_offline` and nothing was sent; an earlier release there
answers `link_unsupported`. `link_uncertain` means that the request was sent and its answer
was lost: a retry is safe, and an acknowledgement that was already stored comes back in
`already`. On the card's computer, the card shows each such recipient as `remote`, with its
newest notice state.

### Act as the maintainer from another program

`koinon mcp --maintainer` is a stdio MCP server that acts as the maintainer, for a client that
is not a browser, such as a voice bridge (PDR 009). It uses the maintainer secret from above:

```sh
koinon mcp --maintainer --client koinon-voice --secret-stdin        # the first input line is the secret
koinon mcp --maintainer --client koinon-voice --secret-file ~/.config/koinon-voice/secret
ssh HOST /opt/homebrew/bin/koinon mcp --maintainer --client koinon-voice --secret-stdin
```

With `--secret-stdin` the client writes the secret as the first line, then the MCP stream; over
SSH the secret is not on the remote command line. Give the binary's full path, such as
`/opt/homebrew/bin/koinon` or `~/.local/bin/koinon`: macOS runs a non-interactive SSH command
without `path_helper`, so its `PATH` may hold neither `~/.local/bin` nor `/opt/homebrew/bin`. A
secret file is a regular file of your user with mode 0600 or 0400, not a symbolic link.
`--client NAME` (a-z, 0-9 and `-`, at most 32 characters) names the client: each action records
`mcp:NAME` as its via in the audit log and in the verdict history, as the dashboard's actions
record `dashboard`. Agents see `sender_family` `maintainer` and never the via of a verdict.

The tools are `board_list`, `decision_get`, `decision_history`, `decision_verdict` (at the
revision that `decision_get` showed), `inbox`, `ack`, `send`, `room_list`, `room_read`,
`room_post`, `room_create`, `room_add`, `room_remove`, `peers` and `peer_status`. The process
registers no agent session and is not in `peers`. It exchanges the secret for a token with the
limits of a dashboard login; each request to the daemon moves the 24-hour idle limit. When the
token ends, at a daemon restart, after 24 hours without a request, 7 days after it started or
when the secret is set, generated or cleared, the next tool call answers
`maintainer_token_expired` and the process exits; start it again. A refused start writes its
code to standard error before any MCP output: `maintainer_secret_invalid`,
`maintainer_secret_unset`, or during the wait after wrong secrets `maintainer_secret_backoff`
with `retry_after_seconds`.

A client learns of changes without reading on a timer. It subscribes with `resources/subscribe`
to `koinon://maintainer/inbox`, `koinon://maintainer/decisions` (the waiting items and the
board's counts) or `koinon://maintainer/rooms/ROOM_ID`; `resources/list` names them with the
current rooms. Right after the subscribe reply the process sends one notice for the URI, so a
change between the client's last read and its subscription is not lost. On each change the
process sends `notifications/resources/updated` with only the
URI, and the client reads it again with `resources/read`, which returns the same JSON as the
`inbox`, `board_list` or `room_read` tool. A deleted room gets one last notice, and reading it
then gives `room_not_found`. While a subscription stands, the process keeps a long poll open to
the daemon, and each poll moves the idle limit, so a client that stays connected and quiet
keeps its token until a daemon restart, the 7-day limit or a secret change. Then the process
writes `maintainer_token_expired` to standard error and exits with status 1, also when no tool
call comes. `resources/unsubscribe` ends a subscription; after the last one the process polls no
more.

#### Signed actions with a client key

A maintainer client can instead keep its own Ed25519 key and sign each action (#693, PDR 011
Decision 6). The client writes an enrollment statement for a computer; on that computer, add
the key with the computer's own login:

```sh
koinon maintainer key add --statement voice-enroll.json   # within 10 minutes of the statement
koinon maintainer key list          # the current keys: key ID, user (client), when and how added
koinon maintainer key list --all    # also the removed ones
koinon maintainer key remove SHA256:...   # the computer refuses the key's actions from now on
```

A statement adds a key once on a computer, also after a removal; to add a key again, the client
signs a new statement. The client then runs `koinon mcp --maintainer --signed`: the first line
of its standard input is a signed session envelope in place of the secret, and the server has
one tool, `signed`, which takes an envelope that the client signed and answers the computer's
answer unchanged. Each action names its computer and a request ID. A read, and a write that has
not run yet, must arrive within 5 minutes of its signing. A write runs once: for 7 days, while its
key's authorization stands, the same envelope or `outcome` gives its first answer again; reads
keep no receipt. The user and client of the key
show on each verdict (`by USER (CLIENT)`), in the history, on the dashboard and in the audit
log. A signed session ends when its key is removed, not when the secret changes. A computer
runs an action signed for itself, and passes one signed for a paired computer over the link
unchanged, with that computer's answer; the key must be added on the computer that runs the
action, and both computers need v0.12.0 or later. When the computer cannot reach the other one,
the answer is `computer_offline` and nothing ran; when the answer is lost after the action was
sent, it is `outcome_unknown`: ask `outcome` of that computer, or send the same envelope again.
A client with no Koinon on its computer reaches a computer at its Remote address
(`koinon remote enable`, on the maintainer's tailnet) on the same two signed routes, with the
session's token as `Authorization: Bearer TOKEN`; that address serves no other API, and the
key must be added on each computer that runs the actions.

An envelope of version `koinon-maintainer-2` gets its answer signed (#696): the computer that
ran the action signs its answer with its link key, as one `koinon-answer-2` object, on the
loopback action route, the Remote routes, the `signed` tool and the link; the local session
route answers unsigned. An enrollment statement stays version `koinon-maintainer-1`. A computer
that passes an action on signs only its own claims, such as `computer_offline` or
`outcome_unknown`, with its own key. The client checks each answer against the digest of the
envelope that it sent, the target computer's pin and the pin of the computer that it asked, so
no computer can change another computer's answer unseen. Some answers stay unsigned: the local
session route and the first line of `koinon mcp --maintainer --signed`,
`maintainer_token_expired`, `too_many_calls`, a body that does not parse as a version 2
envelope, and the `signature_refused` with reason `version` of a computer of an earlier release.
An answer that does not pass the check is "answer not verified": for a write, the outcome stays
unknown until a verified signed `outcome`, and an unsigned answer never confirms that a write
did not run. A version 1 envelope works as before, with an unsigned answer. PROTOCOL.md has the
envelopes, the answer and the operations.

Administrative actions require CSRF protection and are
audited. Health reports unknown observations explicitly.

### Clean up sessions without the dashboard

A shell on the same computer cleans up sessions and inboxes in bulk (#388). Select sessions by
peer name, `--state active|expired|retired|purge-marked`, `--family FAMILY` and
`--inactive-for DURATION` (such as `72h` or `30d`; since the retirement, otherwise the
expiry). A change needs a selection; the maintainer session is never selected. Without
`--yes`, a change prints the sessions it would change, with their unacknowledged counts and
claims, and changes nothing:

```sh
koinon sessions list --state expired                  # add --json for the daemon's reply
koinon sessions purge --inactive-for 7d --yes         # mark for purge; retires an active one
koinon sessions unpurge NAME                          # remove a mark before the sweep
koinon sessions retire --family codex --yes           # retire active sessions
koinon inbox clear --state retired --yes              # acknowledge every message
koinon maintenance sweep                              # run the retention sweep now
koinon claims release --held-by NAME --yes            # release an inactive session's claims
koinon rooms prune --yes                              # remove inactive members from every room
koinon rooms delete ROOM_ID --yes                     # delete a room with its posts
```

`koinon claims release` lists, and with `--yes` releases, the claims held by expired or
retired sessions; a participant's claims stay with the participant. `koinon rooms prune`
removes members whose session is expired or retired; a participant member stays. In the
dashboard, the sessions view selects sessions with the box before each name, or every session
on the page with **Select all sessions on this page**, and applies retire, purge, keep or clear
to each; the rooms view deletes a room. While a session is selected, the list does not refresh,
so the selection stays. The counts above the list (all, active, expired, retired) show only the
sessions of one status when chosen (`status=active`, `expired` or `retired` in the address);
**all** shows every session again. The chosen count is marked, the counts stay totals, and the
search, the sort and the next pages keep the status.
A second row of counts shows the sessions of one agent family (`family=codex` in the address),
by an exact match of the family name: a session whose name, alias or directory only contains the
word is not shown, and an unknown family shows none (#718). **all families** shows every family
again. These counts are totals of the whole list too, and the search, the status, the sort,
the next pages and the return after an action keep the family; choosing a family starts at the
first page. With a family chosen, **Select all sessions on this page** selects that family's
sessions. **Change the selected sessions** then also offers **Enable managed context** and
**Disable managed context**: each selected session's Enable turns on or off as its own Enable
button turns it, so each session runs its family's mode at its family's threshold, or at its
own threshold when it has one. A session whose Enable changed since the page was loaded, or
whose cycle is unavailable, is refused with its own audit record, and the others change.

Each changed session gets the dashboard action's audit record (`purge`, `unpurge`, `retire`,
`clear`) with the origin `by cli`; a session that changed since the selection is refused with
`revision_changed`, and the others continue. The sweep deletes purge-marked sessions with
their whole inbox, under the same claim rule as the scheduled sweep, and prints its counts.

## Launcher paths in launchers.json

`koinon setup claude|codex|agy|opencode|grok` records its resolved absolute CLI path in
`launchers.json` under the Go state root, so subsequent launches need no `--cli`:

```sh
koinon setup codex --cli /opt/agents/bin/codex
koinon codex --directory /path/to/repository
```

The default file is `~/.local/state/koinon/go/launchers.json`, or
`$XDG_STATE_HOME/koinon/go/launchers.json`; setup and launch can select the same custom
root with `--state-dir DIR`. Its format is a JSON object mapping family to absolute path,
such as `{"codex":"/opt/agents/bin/codex","agy":"/opt/agents/bin/agy"}`. The file must
be owned by the current user, a regular file with one link, mode 0600 and at most 16 KiB,
in a private user-owned directory. Unsafe files are refused, with permissions left intact.

Repeat setup with `--cli /new/absolute/path` to update one family while preserving the
others. A launch's `--cli` overrides the stored path without changing it. Uninstall retains
the file.

When the family has no entry or an empty entry and no `--cli` is given, the launcher finds
the family's CLI on `PATH`, records its absolute path, prints
`koinon: recorded the FAMILY CLI PATH in launchers.json` and starts it (PDR 003, Decision 5).
It reads the file again under the lock first; an entry that another launch or setup recorded
meanwhile is used, not replaced. Later launches use the recorded path and do not search
`PATH`. When the CLI is not on `PATH`, the launch refuses with
`no FAMILY CLI is configured in launchers.json` or `the FAMILY CLI entry in launchers.json is
empty` and names the two remedies: run `koinon setup FAMILY` (with `--state-dir DIR` for a
custom root) to record the CLI, or start with `--cli ABS_PATH`. An invalid file refuses with
`invalid launcher configuration`, and a relative entry with `configured CLI path must be
absolute`; neither is changed.
