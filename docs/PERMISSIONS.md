# Agent permissions

These are the recommended permission rules for each agent family. `koinon setup` connects a
native CLI and installs its owned hooks/plugin. It adds these permission rules when the person
at the terminal accepts them (see "Adding the rules at install" below). To merge them by hand,
add the examples to the existing settings and keep the other entries.

Use the **installed** `koinon guide --agent FAMILY` at startup and after a manual reset.
That command prints the core. Also read `koinon guide --agent FAMILY --section family`
for that family's startup steps and recommended permissions. Read another topic with
`--section NAME`.
After a managed reset, use `--section managed-cycle` for pickup. The installed guide
matches the installed binary, and an upgrade brings a checkout's changes to it (WDR 002, Decision 4).

## Feedback surveys

`koinon setup` and `koinon install` (including already-configured families upgraded via
`koinon install`) turn off an official interactive feedback survey when the family publishes a
dedicated opt-out. This is not a permission rule. Other settings in the same file stay, and
`koinon uninstall` leaves the opt-out in place (matching `autoCompactWindow`). `koinon doctor`
reports each family's opt-out state and does not fail because an opt-out is absent. See
[PDR 003, Decision 7](product/pdr/003-runtime-installation-and-recovery.md#8-decision-7-setup-turns-off-each-familys-official-feedback-survey).

- Claude Code: `CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY` set to `"1"` in the `env` object of
  `~/.claude/settings.json`.
- Antigravity: `showFeedbackSurvey` set to false in `~/.gemini/antigravity-cli/settings.json`
  (when the `antigravity-cli` directory exists). Doctor reports `no_opt_out` when that directory
  is absent.
- Grok, Codex, OpenCode, and DeepSeek publish no dedicated session-survey opt-out (Grok's
  `[features] feedback` gates manual `/feedback` and `send_feedback`). Setup does not invent
  one and does not change their configuration for this.

## Adding the rules at install

`koinon install` on a terminal (standard input and standard error are terminals) first lists
each family: its CLI on `PATH`, whether the Koinon server is set up for this binary, and
the state of its question hook and permission rules. It offers setup for each unconfigured
installed family and for configured families with a missing or outdated question hook.
For a configured family with a declined status line, install repairs the hook directly.
If the status line is unreadable, install skips the full setup offer and reports the error
while install proceeds.
`--agent FAMILY` sets up the named family without asking. For each family that is set up, it shows the missing rules of the sections below and
the file, and asks to add them. An empty answer or `y` is yes. A yes appends the rules and keeps
every other setting; `koinon setup FAMILY` on a terminal asks the same question.

Without a terminal, as for scripts and agents, install and setup ask nothing and change no rule;
their output reports each family's rules in `permissions`: `present`, `missing`, `different`
(the file sets a rule's key to another value; the file is not changed), `unreadable` (with
`reason`) or
`manual` (DeepSeek). At a terminal, when Codex reports `different` for
`config.toml`, it can still offer the command rule in the separate file named by
`additional_settings_file`. If the MCP rule was added and the command rule write failed,
the report is `added` with a `reason` and lists the `config.toml` change in `changed`.
A command rule file error is reported in `command_rule_note` with that file’s path. An
unreadable command rules file leaves the MCP setting available for review and acceptance.
A symbolic link, a file without
user ownership, a file over 1 MiB or a file in an unexpected form is refused. `koinon
uninstall` leaves the rules in place.

## Run a command from an approved card

For a supported merge or push, put the full command in the decision card's `commands` list
and give its target in Where.
After the maintainer approves the card, run `koinon verdict exec --reference REF -- COMMAND`.
Koinon checks the local board's approved revision, matches the arguments and checks
the live target. The card's lookup page and `decision_get` show each run. On a refusal,
open a decision card with the command and the refusal text, and continue work that can
proceed. See PDR 005, Decision 3. Other approved commands follow their existing procedures.

Native matching for the five `koinon verdict exec` rules in this document has yet to be
verified in all corresponding native clients.

The supported forms use GitHub.com. Replace each placeholder with the actual value before
you add the command to the card. Keep `REVIEWED_HEAD` and, for a future PR, `ITEM_PR` literal in the template.

- Pull request merge. Use Where `OWNER/REPO#PR->BASE@HEAD_SHA` and the command
  `gh api --hostname github.com --method PUT repos/OWNER/REPO/pulls/PR/merge -f sha=HEAD_SHA -f merge_method=squash`.
  `merge` and `rebase` are also valid merge methods. Koinon verifies the base before
  the merge call. GitHub enforces the approved head during the merge, so a base change
  between the live check and the merge call can still affect the destination. A card
  using the old form without a base needs a new approved revision. Koinon's promotion
  to `main` is merged by its maintainer (WDR 004, Decision 8).
- Work-branch push. Use Where `OWNER/REPO:refs/heads/WORK-BRANCH` and the command
  `git push https://github.com/OWNER/REPO.git refs/heads/WORK-BRANCH:refs/heads/WORK-BRANCH`.
  Run from the checkout containing the item's own work branch. Koinon resolves that
  branch into the isolated Git directory, then Git applies its normal non-force update
  rules. This form is for the item's own work branch. `develop` and `main` are outside it.
- Item push and merge. Use Where `OWNER/REPO:refs/heads/WORK-BRANCH->BASE` before a PR
  exists, or `OWNER/REPO:refs/heads/WORK-BRANCH#PR->BASE` to bind a known number. List the
  work-branch push command and the merge template. For a future PR, the template is
  `gh api --hostname github.com --method PUT repos/OWNER/REPO/pulls/ITEM_PR/merge -f sha=REVIEWED_HEAD -f merge_method=squash`.
  For a numbered item, use the PR number in the template in place of `ITEM_PR`. When
  running the merge, supply the full reviewed SHA and, for a future PR, replace
  `ITEM_PR` with the number of the only open PR from the specified branch in the same
  repository to the approved base. The
  other arguments, including the merge method, must match the approved command. The open
  PR and its named work branch in the approved repository must both have that head, the
  live base must match, and its required GitHub status checks must pass on that SHA.
  The executor reads active rulesets and classic protection and excludes the
  `board-verdict` approval status. In projects that share a GitHub login, independent
  review procedures establish who reviewed the commit. If the base has no other required
  checks, use the merge-only form with the full reviewed head. Follow the project's
  existing procedure for PR creation.
- Git push with an exact destination lease. Use Where `OWNER/REPO:refs/heads/BRANCH@DESTINATION_SHA` and the command
  `git push --force-with-lease=refs/heads/BRANCH:DESTINATION_SHA https://github.com/OWNER/REPO.git SOURCE_SHA:refs/heads/BRANCH`.
  Use full commit SHAs. Run from the checkout that holds
  `SOURCE_SHA`. The lease requires the destination to retain its approved SHA. For a
  new branch, use 40 zeroes in Where and an empty value after the lease's colon. Git
  then requires the destination ref to be absent.
  Both push forms require Git 2.32 or later for configuration isolation (PDR 005, Decision 3).

The daemon uses the local `gh` installation and its GitHub.com login. It executes the
approved arguments directly and uses a temporary bare Git directory for pushes. If the
result is unconfirmed, check the live target before you retry. An already completed
merge or exact-lease push cannot run again on that verdict while its audit entry is
retained. A completed work-branch push can run again at a different source commit.
If the daemon cannot record the result, startup recovery marks the running entry unknown. PR creation
is deferred.

Install and setup can offer these native command rules. Each rule admits the Koinon
entry point. The daemon checks the card and target for every run.

| Family | File | Rule |
| --- | --- | --- |
| Codex | `rules/koinon.rules` in the Codex home | `prefix_rule(pattern=["koinon", "verdict", "exec"], decision="allow")` |
| Claude Code | `settings.json` | `Bash(koinon verdict exec:*)` and the same rule with the installed binary path |
| Antigravity | `antigravity-cli/settings.json` | `command(regex:^koinon\x20verdict\x20exec\x20--reference\x20[A-Za-z0-9-]{1,32}\x20--(\x20[A-Za-z0-9_./:=-]+)+$)` |
| OpenCode | `opencode.json` | `"koinon verdict exec *": "allow"` under `permission.bash` |
| Grok Build | `config.toml` | `Bash(koinon verdict exec *)` under `[permission] allow` |

## Review checkout cleanup

Install and setup offer the commands that remove a review checkout (#836, PDR 003).
`koinon review-worktree add` of a full hash creates the checkout under
`~/.cache/koinon/review-worktrees`. When the report is recorded, run
`koinon review-worktree remove` on that ID. The managed command checks for live
processes using the checkout, runs `git worktree remove` on the exact checkout, and
passes no `--force`. After a merge, `git worktree prune` runs once, and `git worktree list`
reports how many linked worktrees remain. The separate `koinon review-worktree delete-branch NAME`
command can delete one local branch whose tip is merged into the source workspace's `HEAD`.
A checkout that
is in use or that Git refuses stays, and the report
names its path. Known harness files inside the managed checkout may be removed with
`koinon review-worktree clean ID PATH` (which verifies containment inside that exact
checkout and refuses traversal, symlinks and tracked files) before the managed remove;
install and setup offer no general shell deletion rule. Antigravity's opt-in review
session still denies raw `git worktree add` and `git worktree remove`.

## What the Koinon tools enable

The scoped server rules below cover every tool registered by `internal/mcp`, including
shared memory/work. For narrower permissions, replace the server rule with individual names
using the same native syntax. Confirm the registered names with the native MCP tool list;
registration itself happens automatically on a supported session's tool call and has no
separate MCP `register` permission.

Observational tools return coordination data. Session registration/renewal, snapshots and
wake accounting can still update internal metadata while these tools read that data.

| Tool | Purpose |
| --- | --- |
| `peers` | Discover registered peers and held addresses. |
| `peer_status` | Read native activity/context observations. |
| `inbox` | Read waiting messages before handling and acknowledging them. |
| `delivery` | Check delivery and acknowledgement of a sent message. |
| `context_cycle_status` | Read this session's own managed context cycle; it moves no cursor. |
| `context_cycle_orient` | Read this session's pickup orientation (canonical handoff dir, progress note, handoff snapshot, today's handoff count, managed-cycle guide, and active cycle) in one read-only call; it moves no cursor. |
| `context_show` | Read the family context settings and each active session's Enable, threshold, trigger state and managed cycle. Observations include `limit_tokens`, `used_tokens`, `used_percent` and Claude's `occupied_tokens` when available. |
| `library_list` | Page the installed skill/setup catalog metadata for the calling family. |
| `library_read` | Read one catalog item's canonical content and destination metadata. |
| `library_state` | Inspect bounded catalog targets, collisions, repository facts and decisions in the native client's verified scope. |
| `library_decision` | Record compared-revision machine adoption or decline data; it edits no adopted files. |
| `room_list` | List the dashboard rooms of this session or its participant, current and former. |
| `room_members` | Read the current roster of a room in which the caller is a member. |
| `room_read` | Page a room's retained posts from the caller's membership start. |
| `memory_status` | Inspect this repository's memory inventory and limits. |
| `memory_sync` | Page a snapshot or process a cursor delta. |
| `memory_recall` | Find retained memory entries. |
| `work_get` | Read a work item and its current claim. |
| `work_list` | Discover work items without taking a claim. |
| `work_checkout` | Read the checkout's advisory writer role. |
| `decision_list` | Page decision-board item summaries; it moves no cursor. |
| `decision_get` | Read one decision-board item and its recipients; it moves no cursor. |
| `decision_history` | Page a decision-board item's verdicts and snapshots; it moves no cursor. |
| `decision_pending` | List this session's unacknowledged verdict deliveries; it moves no cursor. |
| `fix_loop` | Inspect deterministic fix-loop status for one item or list active items; it changes no fix-loop state. |

State-changing tools send messages, advance acknowledgements or write shared work/memory.

| Tool | Purpose |
| --- | --- |
| `send` | Send a message to a peer. |
| `room_post` | Post to a room in which the caller is a member. |
| `ack` | Acknowledge inbox sequences after handling them. |
| `context_cycle_ready` | Report that this session paused and wrote its handoff for the managed cycle that its Enable authorized. |
| `context_cycle_pickup` | Report the restored checkpoint after the managed cycle cleared the context. |
| `context_set` | Set a family's context mode and threshold; the audit log names this session. |
| `context_enable` | Turn a session's managed handoff cycle on or off; the audit log names this session. |
| `context_threshold` | Set or clear a session's own context threshold; the audit log names this session. |
| `context_model_threshold` | Set or clear a per-model context handoff threshold; the audit log names this session. |
| `monitor` | Manage this session's push-monitor subscriptions for team alerts and GitHub PR/CI checks. |
| `memory_ack` | Advance the memory cursor after processing all pages/deltas. |
| `memory_record` | Write a memory entry. |
| `decision_create` | Create a decision-board item for the maintainer, who gives the verdict in the dashboard or a maintainer client. |
| `decision_edit` | Change a decision-board item at the revision that was read; an edit of a decided item reopens it. |
| `decision_ack` | Acknowledge handled verdict deliveries. |
| `decision_close` | Close an approved item in progress when its work is done. |
| `decision_withdraw` | Withdraw a waiting or open fyi item that no longer needs the maintainer, with a reason. |
| `decision_restore` | Bring a deep-archived decision item back into the archive, or reopen a withdrawn item. |
| `work_create` | Record a proposed work item's scope. |
| `work_propose` | Record an assignee proposal without transferring a claim. |
| `work_edit` | Revise a work item's recorded scope. |
| `work_start` | Acquire the advisory writer claim before work. |
| `work_update` | Report progress on a held work item. |
| `work_release` | Release a held claim with its checkpoint. |
| `work_finish` | Record completion or withdrawal of a held item. |
| `claim_renew` | Renew an existing claim's lease. |
| `work_report` | Report a held item's result with evidence; the claim is released. |
| `work_accept` | Record acceptance of another worker's report. |
| `work_reject` | Record rejection of another worker's report with corrected scope. |
| `work_checkout_request` | Ask the observed checkout writer for a handoff. |

## Claude Code

In `~/.claude/settings.json` (`$CLAUDE_CONFIG_DIR/settings.json` when overridden), merge:

```json
{
  "permissions": {
    "allow": [
      "mcp__koinon__*",
      "Bash(koinon guide)",
      "Bash(koinon guide *)",
      "Bash(koinon status)",
      "Bash(koinon status *)",
      "Bash(koinon context show)",
      "Bash(koinon context show *)",
      "Bash(koinon peers)",
      "Bash(koinon peers *)",
      "Bash(koinon peer-status)",
      "Bash(koinon peer-status *)",
      "Bash(koinon inbox)",
      "Bash(koinon inbox *)",
      "Bash(koinon ack)",
      "Bash(koinon ack *)",
      "Bash(koinon send)",
      "Bash(koinon send *)",
      "Bash(koinon decision)",
      "Bash(koinon decision *)",
      "Bash(koinon work)",
      "Bash(koinon work *)",
      "Bash(koinon claim renew)",
      "Bash(koinon claim renew *)",
      "Bash(koinon memory)",
      "Bash(koinon memory *)",
      "Bash(koinon monitor)",
      "Bash(koinon monitor *)",
      "Bash(koinon room list)",
      "Bash(koinon room list *)",
      "Bash(koinon room members)",
      "Bash(koinon room members *)",
      "Bash(koinon room post)",
      "Bash(koinon room post *)",
      "Bash(koinon room read)",
      "Bash(koinon room read *)",
      "Bash(koinon library)",
      "Bash(koinon library *)",
      "Bash(koinon review-worktree)",
      "Bash(koinon review-worktree *)",
      "Bash(git worktree prune)",
      "Bash(git worktree list)",
      "Bash(git status --ignored --short)",
      "Bash(git diff --check)",
      "Bash(koinon verdict exec:*)",
      "Bash(gh run rerun:*)",
      "Bash(gh run view:*)"
    ]
  }
}
```

The first rule covers the configured `koinon` server; an individual rule is, for example,
`mcp__koinon__inbox`. The Bash entries permit, with and without their arguments, the commands
that agents run (CLI-RULES-550 in PDR 003, Decision 4): `guide`,
`status`, `context show`, `peers`, `peer-status`, `inbox`, `ack`, `send`,
`decision`, `work`, `claim renew`, `memory`, `monitor`, `room list`,
`room members`, `room post`, `room read`, `library` and `review-worktree`. They also permit
`git worktree prune`, `git worktree list`, `git status --ignored --short`, and `git diff --check`. Use
`koinon review-worktree clean` for known scratch, `koinon review-worktree remove` for
the managed checkout and `koinon review-worktree delete-branch` for a merged local branch.
They leave out `install`, `uninstall`,
`upgrade`, `serve`, `setup`, `maintainer`, `dashboard` (it gives a login), `context set`,
`enable`, `disable`, `threshold`, `sessions`, `participant holder`, and `fix-loop` (PDR 003,
Decision 4: agents inspect fix-loop state through the read-only `fix_loop` MCP tool, and
explicit release is maintainer-authenticated via `POST /v1/maintainer/fix-loop-release` or
the authenticated dashboard `POST /dashboard/actions/fix-loop-release`).
The offered Bash rules match only `context show` among the `context` subcommands.
For per-model thresholds (#912, PDR 006 Decision 1), Claude can also use the
`context_model_threshold` tool under the server rule.
Install and setup also offer each Bash rule for the absolute path of the installed binary, which the Claude
configuration runs and agents also call, for example `Bash(/home/me/.local/share/koinon/go/bin/koinon status *)`;
a path that the shell must quote is quoted, as in `Bash('/Users/Me Two/bin/koinon' status *)`.
The `verdict exec` entry permits the approved-card command (PDR 005, Decision 3). Install
and setup offer it for the PATH name and installed binary. They also offer
`Bash(gh run rerun:*)` and `Bash(gh run view:*)` for reading and rerunning CI runs on an
unchanged head (#876, PDR 003 Decision 4); flags on those two commands never dispatch
another `gh` subcommand, though `--repo` reaches other repositories under the same `gh`
credential and `gh run view --web` opens the configured browser. Claude Code 2.1.312 accepted
the server rule and CLI-RULES-550 entries in `claude doctor`. Inspect the effective rules in
`/permissions`. Repository-local permissions can instead live in `.claude/settings.local.json`.

Install and setup check the user settings file. A rule counts as present when
`permissions.allow` holds it, `mcp__koinon` for the server rule, or, for a Bash rule,
`Bash(PROGRAM *)` or `Bash(PROGRAM:*)` of its own program: `koinon` covers the PATH-name rules
and the absolute path covers its own rules, never the other's. Other rules that cover it, and
rules in project settings files, are not read. A yes appends the missing rules to
`permissions.allow`.

Run setup or install from a worktree to also include exact project check rules from
`Required checks` in `.koinon/skills/check.md` (#896, PDR 003 Decision 4). Matching lines for
`go test ./...`, `go test -race -timeout DURATION ./...`, `go vet ./...`, and `gofmt -l .` are
offered as exact `Bash(...)` rules in `~/.claude/settings.json` (for example,
`Bash(go test -race -timeout 30m ./...)`). Existing broader prefix grants such as `Bash(go *)` or
`Bash(go test *)` cover the matching check rule and stay in place. These user-level rules apply in
all workspaces; ad hoc focused `go test -run` or package-list commands stay on Claude's normal
permission flow. Verified with Claude Code **2.1.335** using disposable settings: `claude doctor`
accepted all four exact `Bash(...)` rules with zero settings errors (and rejected an invalid rule
control), and a disposable `claude -p --setting-sources "" --settings FILE --permission-mode
default` session ran `gofmt -l .` with no permission denials while blocking the nearby unlisted
command `gofmt -l main.go` (`permission_denials` recorded).

Without these rules, each Koinon call in auto mode goes to Claude Code's auto-mode classifier,
which judges it against the whole session. After an unrelated refusal in the same session,
for example of a merge, the classifier also refused `ack`, `peer_status` and
`koinon context show` with the reason of that refusal (#446). The session then cannot
acknowledge its inbox, read peer and cycle state or renew a work-item lease.

Verified the server rule and CLI-RULES-550 entries with Claude Code **2.1.307**, using
isolated settings and `claude doctor`. Those rules passed the check. A deliberately invalid
MCP rule with parentheses produced one. Doctor can exit zero with invalid settings, so read
its findings. This check parsed the settings; it made no model tool call. See the
[Claude permission reference](https://code.claude.com/docs/en/permissions).

Run setup once and start sessions through `koinon claude`, including `koinon claude --bg`
for background jobs. Setup also adds hook and status-line commands, which run at session
startup.

## Codex

Merge this key into the existing `[mcp_servers.koinon]` table in
`$CODEX_HOME/config.toml` (default `~/.codex/config.toml`):

```toml
[mcp_servers.koinon]
default_tools_approval_mode = "approve"
```

Keep the existing command/args and launcher environment entries. This approves the tools of
that server. A per-tool alternative is `[mcp_servers.koinon.tools.inbox]` with
`approval_mode = "approve"`; with individual entries, list every tool of the workflow from the
tables above.

Install and setup add the key as one line at the end of the `[mcp_servers.koinon]` table that
`codex mcp add` wrote, and keep every other line. Another value of the key is kept and reported
as `different`. The file is parsed before and after the change: a file that is not valid TOML,
has no `koinon` server or keeps it other than as a `[mcp_servers.koinon]` table is refused, and
the result must differ only in that key. Codex **0.163.0** with isolated configuration: `codex app-server --strict-config`
accepted a file that setup wrote, and rejected an unknown-field control.

Install and setup offer the startup guidance rule in `$CODEX_HOME/rules/koinon.rules`
(default `~/.codex/rules/koinon.rules`):

```python
prefix_rule(pattern=["koinon", "guide", "--agent", "codex"], decision="allow")
```

It covers that command prefix. Install and setup also offer the
`prefix_rule(pattern=["koinon", "verdict", "exec"], decision="allow")` entry for an
approved card command, plus `prefix_rule(pattern=["gh", "run", "rerun"], decision="allow")`
and `prefix_rule(pattern=["gh", "run", "view"], decision="allow")` for reading and
rerunning CI runs on an unchanged head (#876, PDR 003 Decision 4; flags never dispatch
another `gh` subcommand, while `--repo` reaches other repositories under the same `gh`
credential and `gh run view --web` opens the configured browser).

Install and setup also offer these review-checkout rules (PDR 003):

```python
prefix_rule(pattern=["koinon", "review-worktree", "add"], decision="allow")
prefix_rule(pattern=["koinon", "review-worktree", "clean"], decision="allow")
prefix_rule(pattern=["koinon", "review-worktree", "remove"], decision="allow")
prefix_rule(pattern=["koinon", "review-worktree", "delete-branch"], decision="allow")
prefix_rule(pattern=["git", "worktree", "prune"], decision="allow")
prefix_rule(pattern=["git", "worktree", "list"], decision="allow")
prefix_rule(pattern=["git", "status", "--ignored", "--short"], decision="allow")
```

The `delete-branch` command accepts one literal branch name and passes no force flag to Git.

An explicit MCP approval mode in `config.toml` stays in place.
The command rules are offered separately in that case.

Run setup or install from a worktree to also include the approved project check rules in
`$CODEX_HOME/rules/koinon.rules` when `.koinon/skills/check.md` lists them (#896, #903,
PDR 003 Decision 4):

- `prefix_rule(pattern=["gofmt", "-l", "."], decision="allow")` (direct rule retained as
  approved on 2026-12-03; trailing path arguments are treated by `gofmt -l` as paths to list
  rather than write flags)
- `prefix_rule(pattern=["koinon", "check-run", "go", "vet", "./..."], decision="allow")`
- `prefix_rule(pattern=["koinon", "check-run", "go", "test", "./..."], decision="allow")`
- `prefix_rule(pattern=["koinon", "check-run", "go", "test", "-race", "-timeout", "DURATION", "./..."], decision="allow")`

An existing shorter allow prefix (such as `["gofmt", "-l"]` or `["koinon", "check-run"]`)
covers the matching rule and stays in place.

`koinon check-run` is a no-shell exact check runner that validates the four built-in check
forms (`go test ./...`, `go test -race -timeout DURATION ./...`, `go vet ./...`, and
`gofmt -l .`) against `.koinon/skills/check.md` and rejects any extra flag or trailing operand
(`-exec`, `-toolexec`, `-vettool`, `-w`, or `gofmt -l . extra.go`) before `go` or `gofmt`
starts (#903).

Verified with Codex **0.173.0** using isolated `codex execpolicy check`:
`gofmt -l .` and the `koinon check-run` `go test` / `go vet` rules matched `decision: "allow"`,
while raw `gofmt -w .`, `go vet ./...`, and `go test ./...` matched no rule. The built
`koinon check-run` binary refused trailing flags and extra operands (`-exec`, `-toolexec`,
`-vettool`, `-timeout 0s`, `gofmt -l . -w`, `gofmt -l . extra.go`) with `invalid_request`.

Verified configuration syntax with Codex **0.162.0** using isolated configuration and
`codex app-server --strict-config`: server and per-tool entries were accepted, and an
unknown-field control was rejected. No thread or model request was created. An isolated
`codex execpolicy check --rules FILE -- koinon guide --agent codex` matched the rule;
`koinon install` matched none. These checks parsed the configuration and the rule; they made
no MCP call. See the
[Codex MCP reference](https://developers.openai.com/codex/mcp/) and
[configuration reference](https://developers.openai.com/codex/config-reference/).

Start through `koinon codex`; it forwards the native launch environment and uses
`--no-daemon`. When Codex shows "Hooks need review", trust both of setup's hooks: the
SessionStart hook and the `request_user_input` question hook (#957). Codex
keeps hook trust and MCP tool approval as two settings (#275).

## Antigravity CLI

In `~/.gemini/antigravity-cli/settings.json`, merge:

```json
{
  "permissions": {
    "allow": [
      "mcp(koinon/*)",
      "command(koinon guide --agent agy)",
      "command(koinon guide --agent agy --section managed-cycle)",
      "command(regex:^koinon\\x20guide\\x20--agent\\x20agy\\x20--section\\x20(tools|decisions|participants|naming|agents|monitors|team|computers|skills|family|review-checkouts|managed-cycle)$)",
      "command(regex:^koinon\\x20verdict\\x20exec\\x20--reference\\x20[A-Za-z0-9-]{1,32}\\x20--(\\x20[A-Za-z0-9_./:=-]+)+$)",
      "command(git worktree prune)",
      "command(git worktree list)",
      "command(git status --ignored --short)",
      "command(regex:^koinon\\x20review-worktree\\x20add\\x20([0-9a-f]{40}|[0-9a-f]{64})$)",
      "command(regex:^koinon\\x20review-worktree\\x20clean\\x20review\\.[0-9]+\\x20([A-Za-z0-9._/-]+|'[^'\\r\\n]+')$)",
      "command(regex:^koinon\\x20review-worktree\\x20remove\\x20review\\.[0-9]+$)",
      "command(regex:^koinon\\x20review-worktree\\x20delete-branch\\x20[A-Za-z0-9_][A-Za-z0-9_-]*(\\.[A-Za-z0-9_-]+)*(/[A-Za-z0-9_][A-Za-z0-9_-]*(\\.[A-Za-z0-9_-]+)*)*$)"
    ]
  }
}
```

An individual tool entry is `mcp(koinon/inbox)`. The allow list includes the core guide,
each guide section and the managed-cycle section. The anchored rule covers approved-card execution.
The other allow entries cover managed review checkout cleanup. The CLI settings
location differs from Koinon's default Stop-hook customization
root, `~/.gemini/config`; put this example in the CLI settings file.
Install and setup append missing rules to `permissions.allow`. An existing literal command
prefix with the same leading words covers a narrower rule. An existing `command(*)` covers
every command rule. Both forms leave the existing grant in place.

For review work, `koinon install` and `koinon setup agy` offer `git diff --check` at a
terminal (PDR 003, Decision 4). The rule accepts the bare command or one range, `A..B`
or `A...B`, between two commit names such as `origin/develop` and `HEAD`. It takes
no path arguments. The same offer includes the managed `add`, `clean`, `remove` and
`delete-branch` operations, plus `git worktree prune`, `git worktree list`, and
`git status --ignored --short`.
Raw `git worktree add`, `git worktree remove`, `git diff`, `git checkout`, `git apply`
and `git -C` stay in agy's normal permission flow. The opt-in review session denies
those raw commands.

The bare `git diff --check` reads the working tree and can refresh the index. During that
work Git can invoke a `core.fsmonitor` hook or a `filter.<name>.clean` command configured
in the repository's local Git configuration.
The commit-range forms compare committed trees and skip the working-tree refresh.

The opt-in review session uses four anchored `koinon review-worktree` rules for `add`,
`remove`, `apply` and `checkout`.
They match one command at a time. Koinon checks the repository and paths before it runs Git.
Run each command from the source workspace. Use the ID from `add` for `remove`, `apply`, and
`checkout`. Use a full local commit hash for `add` and `checkout`. Use a relative path for
`apply` and `checkout`. Unquoted paths use letters, digits, `.`, `_`, `/` and `-`. Single-quote
paths with other characters. The allow rules do not cover a path with a single quote or
line break. See the review checkout workflow in [Usage](USAGE.md#review-checkouts).

To opt into review-session permissions, copy the Session-only review permissions JSON
from `koinon guide --agent agy --section review-checkouts` to a private settings file and load it with `--settings`.
The JSON includes all four scoped allows and six deny prefixes. The prefixes deny every
`git -C DIR ...` and raw `git diff` call in that session, including read-only comparisons
and `git diff --check`. Use `git show`, `git diff-tree` or a saved diff from the workspace. See
[PDR 003, Decision 4](product/pdr/003-runtime-installation-and-recovery.md#5-decision-4-services-and-configuration-change-through-koinons-commands).

In disposable Linux Antigravity 1.5.22 sessions, all four managed operations ran without a
prompt. All 14 raw cases in print mode and six interactive cases were denied without a
prompt. Bare `git status`, `git show HEAD`, `git worktree list` and `git diff-tree HEAD`
remained available in the controls. macOS evidence is tracked in #872.

Run setup or install from a worktree to include its check rules. Koinon scans
`Required checks` in `.koinon/skills/check.md`. Standalone lines, `- ` and `* ` bullets,
and lines inside a code fence can select `go test ./...`, `go vet ./...`, or `gofmt -l .`.
An entire command on a line may be enclosed in single backticks.
For `go test`, `-race` and `-timeout DURATION` are optional and go before `./...`.
When `Required checks` selects both `go test ./...` and `go vet ./...` and setup runs from
the main checkout with its own in-place `.git` directory, Koinon also offers one
grammar-bounded rule
for focused `go test` and `go vet` checks (#877, PDR 003 Decision 4): optional `nice -n 19`,
optional `-C ROOT[/sub...]` inside the resolved main checkout root (single-quoted as
`-C 'ROOT[/sub...]'` when `ROOT` contains characters outside `[A-Za-z0-9_./-]`; paths
containing a single quote or control character omit the focused rule with a note), separate
flag branches so test flags (`-race`, `-v`, `-count=N`, `-timeout N[smh]`, paired single-quoted
`-run`) never match `go vet`, and one or more `./pkg` or `./...` paths. A `-C` argument outside
`ROOT` — including a managed review tree under `~/.cache/koinon/review-worktrees` — stays
outside the grant and still prompts. From a linked worktree or a separate-git-dir layout,
setup offers the baseline grants and notes that running setup from the main checkout offers
the focused rule.
Other flags, operands or command lines leave that check in the normal permission flow.
A skipped line leaves subsequent checks eligible. The project rules appear under their
own heading with the source file.

The Antigravity CLI permission file belongs to the user. The shared and project check rules
apply in every workspace after acceptance. Running a check such as `go test` executes
code from the directory it runs in. Go can fetch modules or its toolchain. The CLI documents a session-only `--settings`
override and a global permission file. Koinon uses the global file for this offer.

Non-terminal `koinon setup agy` and `koinon install --agent agy` report the proposed
rules in the agy setup result. For a manual merge, copy the full strings from
`permissions.missing`. At a terminal, accepted rules appear in the existing
`permissions.added` list. The report includes the check facts source and explains a
lookup or validation failure when one occurs. Missing Git, including the macOS shim's
missing developer tools response, a directory with no worktree, and a worktree with no
eligible check get no diagnostic. Install reads the facts when
it finds the agy CLI during its terminal review or when agy is selected. Removing the
agy status line with `koinon setup agy --remove-status-line` skips the lookup.

On Antigravity CLI **1.5.20**, headless `accept-edits` tests used disposable settings.
An `&&` chain needed a matching rule for each command that required approval. The
whole chain was denied when the Git rule was absent. A whitespace-separated regex
matched leading tokens even with extra arguments. A single regex with escaped spaces
and anchors matched the whole command, so a harmless extra flag was denied. A compound
invocation of commands covered by those regex rules was denied. Run each check as its
own shell command to use the offered rules. In a disposable worktree, the initial four
rules allowed the three exact Go checks and `git diff --check HEAD^..HEAD`. The updated
rules allowed `git diff --check`, `git diff --check HEAD^...HEAD` and
`go test -race -timeout 30m ./...` as separate commands. A standalone
`command(*)` allowed the control command. An embedded
`*` inside a literal command rule did not match an argument. In `--print` mode,
operations that would prompt were returned in `denied_actions`.

On Linux Antigravity CLI **1.5.22**, disposable `--print` `accept-edits` sessions loaded
only the generated focused Go check rule via `--settings` (no live daemon or real settings
file changed). All five allowed standalone `go test` and `go vet` commands (with `-race`,
`-v`, `-count=1`, `-timeout 30s`, single-quoted `-run`, optional `nice -n 19`, and `-C`
inside `ROOT`) ran without prompting. All seven refused standalone forms (`-exec`,
`-toolexec`, `-o`, `-C` on a managed review tree outside `ROOT`, `-C ROOT/../other`,
`go vet -race`, unquoted `|`) and both compound commands (`cd ... && go test ./pkg` and
`go vet ./pkg && go test ./pkg`) returned `denied_actions`. macOS evidence is tracked in #872.

On Antigravity CLI **1.5.22–1.5.23** (#896), compound commands (`&&`, `;`, `|`) and
multi-line `set -eu` scripts prompt even when every constituent line is covered by an
anchored allow rule. Antigravity also ignores a `PreToolUse` hook `allow` decision and
`permissionOverrides` grants for compound commands unless the command is rewritten into a
single allowed command (for example, `bash -c '...'` when `command(bash -c)` is allowed).
Koinon does not offer a global `command(bash -c)` grant. Without a host-specific wrapper,
run each allowed check as its own standalone terminal call, or place multi-step checks in a
script file.

Antigravity **1.3.2** was inspected locally. The example passes JSON parsing and follows the
[official CLI permission reference](https://www.antigravity.google/docs/permissions?tab=cli).
`agy mcp list` lists the server configuration; it does not evaluate permission settings, and
no provider-free native permission validator was available.

On Linux or macOS, start through `koinon agy` in tmux to record the pane for idle wakes. Koinon
verifies that pane before waking an idle conversation for a waiting-message notice. Setup installs the
Stop hook (which offers notices at turn boundaries) and the PreToolUse question hook (`agy-ask`).

## OpenCode

In `$XDG_CONFIG_HOME/opencode/opencode.json` (default
`~/.config/opencode/opencode.json`, or its existing `.jsonc` file), merge:

```json
{
  "permission": {
    "koinon_*": "allow",
    "bash": {
      "koinon guide --agent opencode": "allow",
      "koinon guide --agent opencode --section managed-cycle": "allow",
      "koinon guide --agent opencode --section *": "allow",
      "koinon review-worktree *": "allow",
      "koinon verdict exec *": "allow",
      "git worktree prune": "allow",
      "git worktree list": "allow",
      "git status --ignored --short": "allow",
      "git diff --check": "allow"
    }
  }
}
```

OpenCode names MCP tools `<server>_<tool>`, so an individual rule is
`"koinon_inbox": "allow"`. Keep existing Bash rules when merging. The last matching rule
wins, and agent-specific rules can override global entries; check the effective agent's
settings. Project `opencode.json` can also supply scoped rules.

Install and setup append the missing members to `permission` and to its `bash` object, so they
come last. At a terminal, install and setup also offer each exact Go or `gofmt` check listed in
`.koinon/skills/check.md` as a `bash` allow key (the offer warns that those grants apply in all
workspaces). A `permission` or `bash` value that is one action is kept: `"allow"` covers the
rules, another action is reported as `different` and nothing is added. When a later wildcard
entry in `permission.bash` shadows an allow rule (because OpenCode applies the last matching
rule), inspection reports that entry as `different` with `(shadows ...)`. A configuration in
`opencode.jsonc` is reported for a manual merge. OpenCode **1.18.35**: `opencode debug config --pure` resolved a
file that setup wrote with the server wildcard and the guide command.

Verified configuration syntax with OpenCode **1.18.35**, using private configuration and
`opencode debug config --pure`: the resolved config retained the scoped wildcard and guide
command, and an invalid permission action was rejected. No provider call was made. See the
[OpenCode permissions](https://docs.opencode.ai/docs/permissions/) and
[configuration](https://docs.opencode.ai/docs/config/) references.

Use `koinon opencode`, with the Koinon plugin (`plugins/koinon-identity.js`) installed by setup,
so tools identify the exact native session and its wake endpoint. The same plugin denies
OpenCode's `question` tool for registered sessions by reading the private `secret` and `port`
files and checking `POST /v1/sessions/registered` on the loopback daemon (#957, PDR 005, Decision 5).

## Grok Build

Grok takes permission rules as `ToolPrefix(glob)` with `--allow` and `--deny`, in the terminal
and in headless mode. Allow the Koinon tools, and the exact project checks this worktree
lists, for a launch:

```sh
koinon grok --allow 'MCPTool(koinon__*)' \
  --allow 'Bash(go test ./..[.])' \
  --allow 'Bash(go test -race -timeout 30m ./..[.])' \
  --allow 'Bash(go vet ./..[.])' \
  --allow 'Bash(gofmt -l [.])'
```

The managed `koinon review-worktree` command covers `delete-branch`, which accepts one literal
branch name for deletion and uses Git's merge check.

The four check `Bash` rules in the launch example are the shapes in `.koinon/skills/check.md` when that file
lists them: `go test ./...`, `go test -race -timeout DURATION ./...`, `go vet ./...` and
`gofmt -l .` (#902, #896, PDR 003 Decision 4). Setup and install name only the listed shapes.
`30m` above is one duration; a duration such as `1.5s` keeps its own dot.

A `Bash` rule with no glob metacharacter matches a command that starts with the rule text.
On Grok Build **1.0.100**, a disposable settings file whose allow list was `Bash(gofmt -l .)`
ran both `gofmt -l .` and `gofmt -l . extra`. The offered rule writes the command's last `.`
as `[.]`, and Grok then matches the whole command. In disposable configurations (`GROK_HOME`
and `HOME` set aside, `permission_mode = dontAsk`, no copied user rules):

- The launch flag `--allow 'Bash(gofmt -l [.])'` ran `gofmt -l .` and left `gofmt -l . extra`
  unrun.
- The launch flag `--allow 'Bash(go test -race -timeout 1.5s ./..[.])'` ran
  `go test -race -timeout 1.5s ./...`.
- A settings file with the four whole-command rules ran `gofmt -l .`, `go test ./...`,
  `go test -race -timeout 30m ./...` and `go vet ./...`. It left unrun `gofmt -l . extra`,
  `gofmt -w .`, `gofmt -l main.go`, `go test ./... -count=1`,
  `go test -exec /tmp/no-such-helper ./...`, `go test -toolexec /tmp/no-such ./...`,
  `go vet -vettool=/tmp/no-such ./...` and `go test ./internal/setup`.
- `grok inspect` loaded those four rules. The same inspection skipped a malformed allow
  entry (`Bash(not a rule`) and named the missing parenthesis.

`koinon install` and `koinon setup grok` offer to merge Koinon's default `[permission]`
`allow` rules (plus any listed project check rules) into `~/.grok/config.toml` (or
`$GROK_HOME/config.toml`), preserving every existing user `allow`/`deny` rule, inline
comments, and every other table (#930, #933). Defaults cover only general development needs
(`MCPTool(koinon__*)`, `WebSearch`, `WebFetch`, `koinon guide`, `koinon whoami`,
`koinon --help`, `koinon review-worktree`, `koinon verdict exec` (PDR 005, Decision 3), `git worktree list`, `jq`, `true`, `head`, `echo`,
read-only `git` and `git -C` subcommands (`git -C` with `status`, `log`, `diff`, `worktree list`, `show`,
`rev-parse`, `ls-tree`, `merge-base`, `check-ignore` and `ls-files`), `sha256sum`, and read-only
`gh pr`/`gh issue` subcommands; `Bash(git worktree prune)` stays out of read-only `config.toml` defaults (#930) and can be added manually or at launch with `--allow 'Bash(git worktree prune)'` for post-merge cleanup (#836)) and include no `deny` rules and no language or tool
prohibitions. `Bash(rg *)`, `Bash(grep *)`, and `Bash(find *)` are omitted from defaults so
Koinon writes no `Bash` deny rules (any `Bash` deny rule causes Grok to prompt on unsplit
commands such as `$(...)`, subshells, and control flow); Grok's built-in read-only list
already covers `rg` and `grep` while excluding `rg --pre`, and Grok's daemon route or `auto`
mode handles `find`. Koinon adds no `cp` or `sed` rule: a glob cannot keep a `cp` target inside
`_handoff/`, and a `sed` script can write files with its `w` command (#961). Because
`~/.grok/config.toml` applies in all workspaces and Grok uses `*` globs rather than regexes,
these opt-in rules can match options such as `-c`, `difftool`, or `--output`, and `WebFetch`
can send data in URL parameters (accepted for opt-in Grok defaults in PDR 003, Decision 4;
shell redirection under `echo`/`head`/`jq` is tracked in #968). You can also pass `--allow` flags at launch instead of writing
`config.toml`. Grok names MCP tools `<server>__<tool>`, so an individual rule is
`MCPTool(koinon__inbox)`.
The MCP syntax comes from Grok Build **1.0.50**'s documentation; the check-fact and read-only
permission evidence above is Grok Build **1.0.100**.

Use `koinon grok` in Grok's default mode, so tools identify the exact native session. A
session served by Grok's leader process is refused with `grok_leader_mode`, and a Grok
sub-agent's calls act as its parent session (PDR 001, Decision 2).

## DeepSeek command path

DeepSeek uses explicit native-session commands. Run them with the session's own
`DSH_SESSION_ID`:

```sh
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
koinon register --as "deepseek:$DSH_SESSION_ID"
koinon peers --as "deepseek:$DSH_SESSION_ID"
koinon peer-status --as "deepseek:$DSH_SESSION_ID" NAME
koinon inbox --as "deepseek:$DSH_SESSION_ID"
koinon send --as "deepseek:$DSH_SESSION_ID" NAME 'message'
koinon ack --as "deepseek:$DSH_SESSION_ID" SEQ
```

Replace NAME, message and SEQ with the recipient, the message body and the handled sequence.
Registration uses the harness's `DSH_WEB_URL` and `DSH_HOME` wake metadata; renew the
15-minute registration while active. Repository selection and shared memory/work commands
follow the installed guide and [work command reference](WORK-ITEMS-COMMANDS.md), with the
same `--as` caller. Discovery/inbox commands read coordination data; registration, send/ack
and memory/work mutations change runtime state.

For managed pickup, DeepSeek uses the following command forms in the session's own
approval flow (PDR 006, Decision 4).

```sh
koinon cycle-orient --as "deepseek:$DSH_SESSION_ID"
koinon guide --agent deepseek --section managed-cycle
koinon peers --as "deepseek:$DSH_SESSION_ID" --same-repository --active
koinon inbox --as "deepseek:$DSH_SESSION_ID" --limit 5
koinon decision list --as "deepseek:$DSH_SESSION_ID" --filter FILTER --repository REPO --limit 5
koinon decision pending --as "deepseek:$DSH_SESSION_ID" --summary --limit 5
koinon cycle-pickup --as "deepseek:$DSH_SESSION_ID" CYCLE_ID REVISION HANDOFF_FILE resumed_next_turn 'report'
```

Use `waiting` and `in_progress` for `FILTER` and the registered repository for `REPO`.

The live wake was proven with DeepSeek Harness 0.2.0-rc.2 in a development container
(#199): the harness accepted the wake, and the session read and acknowledged the message
through these commands. The harness's permission grammar was not tested here, so this
document gives no persistent DeepSeek allowlist syntax.

## Processes, paths and local connections

The configured MCP process executes the installed binary, resolves the repository with Git,
reads its private state/auth files as the same user, and connects to the daemon's configured
loopback address. Koinon coordination needs no credentials in prompts and no broad
home-directory exception. When a native policy refuses an operation, report the refusal and the
access that the operation needs.

MCP coordination needs no file-tool access to Koinon secrets and no public-network access.
Native provider access is the native CLI's own configuration.

Terminal inspection/input, tmux handoffs, dashboard-launched sessions, installation, upgrades
and service operations use native command, path and socket rules. Terminal input to a launched
or cycled agent is ordinary work (PDR 002, Decision 2). For a terminal operation, the
recommended rule is the exact command and the socket/path that it needs.
