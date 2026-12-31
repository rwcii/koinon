---
pdr: "003"
title: "Runtime Installation and Recovery"
status: draft
created: "2026-10-12"
updated: "2026-12-30"
authors:
  - "Robert Capps"
reviewers: []
supersedes: ""
superseded_by: ""
related_adrs:
  - "001"
related_pdrs:
  - "001"
tags:
  - onboarding
  - error-handling
  - installation
---

# PDR 003: Runtime Installation and Recovery

**Date:** 2026-10-12
**Status:** Draft
**Authors:** Robert Capps

---

## Executive Summary

Koinon runs as one daemon per user. This record describes how Koinon currently installs that
daemon, when it uses a system service, what it keeps when it is upgraded, removed or
unreachable, and which commands change services and agent configuration. Each decision states
what Koinon currently does, why, and where it came from.

The record is a draft. The maintainer decided the launcher PATH lookup (Decision 5), the
post-install and post-upgrade instructions (Decision 6), the official feedback-survey opt-outs
(Decision 7), and the removal of an operation ban on
agents (not adopted); the macOS system mode traces to the
approval of a plan, and the rest is shipped behavior without a maintainer decision.

---

## Table of Contents

1. Problem Context
2. Decision 1: The default install uses the user's own service manager
3. Decision 2: macOS system mode with `--system`
4. Decision 3: State is kept across install, upgrade, removal and outages
5. Decision 4: Services and configuration change through Koinon's commands
6. Decision 5: A launcher records the CLI it finds on PATH
7. Decision 6: After install and upgrade, Koinon says clearly what the person must do
8. Decision 7: Setup turns off each family's official feedback survey
9. Statements this record does not adopt
10. Conclusion
11. Document History

---

## 1. Problem Context

### The Problem

A person installs Koinon on Linux or macOS and expects the daemon to keep running, to come back
after a restart and to keep messages, memory and work through upgrades. On macOS the launchd
agent runs in the desktop login's `gui/<uid>` domain, so it stops when that login ends and
cannot be managed over SSH (#283). Installation guidance written by agents also accumulated
statements about sudo, system services and state resets that read as bans on operations the
maintainer has asked for.

### Product Requirements

1. An install works without administrator rights on a machine with a user service manager, and
   says what to run when there is none.
2. A person can choose a daemon that survives logout on macOS.
3. Install, upgrade, removal and an outage do not lose state.
4. A refusal names its cause and the command that resolves it.

### Scope

Covers `koinon install`, `koinon upgrade`, `koinon uninstall`, `koinon setup`, `koinon recover`
and the macOS system mode. Registration after an outage is in
PDR 001. Same-user trust, the single daemon lock and the legacy uninstaller are in ADR 001.
Who authorizes an agent's work is in WDR 002; live service evidence is in WDR 006.

One implementation fact needs no decision: the native upgrade test starts from the pinned main
release, taken from Git history, and from committed fixtures in
`internal/importer/testdata/python-state`. Their Python generator was removed with the Python
runtime in PR #207 (10ea1e4), and a contributor test fails if it returns. "The fixture generator
is retired" in AGENTS.md states that fact; it is not a ban on new test tooling.

Inventory rows: C016, C050, C051, C052, C054, C057.

---

## 2. Decision 1: The default install uses the user's own service manager

### Decision

Koinon currently installs the binary and one service in the user's own service manager: a
systemd user unit on Linux, or a launchd agent in `gui/<uid>` on macOS. The default install
uses no sudo, system service, lingering or permission change. When no user manager answers, it
starts the daemon in the background and reports the step after a restart (Decision 6). When
no daemon answers, launchers, `koinon status` and `koinon recover` name the command that starts
or restarts it. The system service that Koinon installs is the explicit
`--system` mode on macOS (Decision 2).

**Provenance:** Shipped in PR #205 (merge commit f65ad6e) and PR #302 (merge commit 7780c8c); no
maintainer decision found. The first installation guide, PR #1 (3d2b5bf), said "Do not silently
introduce sudo, system services, lingering, or permission changes." PR #207 (10ea1e4) restated
it in AGENTS.md as "Never use sudo, system services, lingering or permission changes as a
workaround." Before #487 this decision also said that docs/INSTALL.md tells the person not to
use sudo, system services, lingering or permission changes to work around a refusal. No
maintainer source was found for that instruction. The #487 review listed three limits and
proposed to keep them; the question was whether to keep them or to remove them too.
Robert Capps, 2026-10-25: "remove all limit text.  remove all of the caveats, controls, etc.  the
agents have their own built in safeties, they do not need you adding more complications."
([#487 comment 6401405382](https://github.com/rwcii/koinon/issues/487#issuecomment-6401405382)).
Reason: limit text with no source makes agents of different families refuse each other's work.
Scope: agent-facing text, skills, setup blocks and the docs and records that restate them. The #487 audit lists the code
refusals for a separate decision (#493). #487 removed the instruction here and in Decisions 3 and 4.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| System service by default | Install a root-managed service on every host | Needs administrator rights for every install, and the daemon serves one user |
| Enable lingering | Turn on systemd lingering so the user unit runs while logged out | Changes the host's login policy, which the installer does not manage |
| Fail without a manager | Refuse when no user manager answers | Leaves hosts without a user manager with no supported start |

### Rationale

1. The daemon, its secret and its state belong to one user, so a user service matches its
   trust boundary (ADR 001).
2. A service the installer did not write carries no ownership marker, so later installs and
   uninstalls cannot track or remove it.

### User Impact

An install needs no password. On a host without a user manager, the report gives the exact
command to run. A refusal names the command that starts or restarts the daemon.

---

## 3. Decision 2: macOS system mode with `--system`

### Decision

On macOS, `koinon install --system` currently installs the daemon as a LaunchDaemon that runs
as the installing user, with the agent's state directory and `Umask` 077, starts at boot and
restarts after any exit. The command refuses to run as root (`system_mode_root`) and asks
`sudo` for each privileged step: it runs `sudo` with that step's command. Whether `sudo` asks
for a password depends on the host's sudo policy and cached credentials. It
disables the user agent, verifies that the system daemon answers, and restores the agent if a
step fails. Later installs keep system mode; `koinon uninstall` removes the owned plist and
keeps the state. `koinon recover` prints the `sudo launchctl kickstart` command and does not run
`sudo` itself. On Linux, `--system` is refused (`system_mode_unsupported`).

**Provenance:** Requirements in issue #283. Robert Capps, 2026-10-11: "yes", the answer to "Do you
approve the #283 plan for building?" (#283 comment 6114547663, plan at 3b5f9ce); this approves
the plan document, not each sentence in it. Shipped in PR #301 (merge commit 496ec52). The Linux
refusal is in the approved plan ("the issue names only macOS"); no maintainer words on Linux were
found. The maintainer's live checks on a Mac are open on #283.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Keep only the launchd agent | Document the logout limit | The daemon stops at logout and cannot be managed over SSH (#283) |
| Run the daemon as root | A LaunchDaemon without `UserName` | Breaks the same-user state and secret boundary (ADR 001) |
| Run the installer under `sudo` | `sudo koinon install --system` | Refused (`system_mode_root`): the daemon runs as the user, and the whole installer would run as root |
| Linux system unit | Add a system-wide systemd unit | Not requested; #283 names only macOS |

### Rationale

1. A LaunchDaemon survives logout and can be managed from SSH (#283; Background-session proof in
   #283 comment 6114915869).
2. Each privileged operation is a separate `sudo` command under the host's own sudo policy.
3. One daemon holds the state; the user agent stays disabled while system mode is installed.

### User Impact

A Mac user who wants the daemon to survive logout runs `koinon install --system` as themselves
and authenticates to `sudo` as the host's policy requires. Linux users keep the user unit and get a fixed error for
`--system`.

---

## 4. Decision 3: State is kept across install, upgrade, removal and outages

### Decision

Koinon currently keeps the state directory through every install, upgrade and uninstall.
`koinon uninstall` removes only the configuration, service file and binary that carry its
ownership, and reports the kept state path. The Python-era upgrade verifies the import before it
removes the previous services, and a failure before that point restores the previous runtime.
The daemon deletes messages and sessions by its fixed retention rules and by the maintainer's
purge mark, set in the dashboard or with `koinon sessions purge` (#388); `koinon maintenance
sweep` runs the deletion at once. `koinon recover` ends a storage block after the person corrected
its cause; an unreachable daemon is answered with the restart command, not with new state or a
new secret.

**Provenance:** Shipped in PR #205 (merge commit f65ad6e), PR #240 (merge commit b7beffc) and PR
#302 (merge commit 7780c8c); no maintainer decision found. Before #487 this decision also quoted
AGENTS.md: "Do not reset a cursor/checkpoint, alter a secret, purge a registry or delete
retained state." It came from PR #207 (10ea1e4), which merged and broadened the Python-era "Do
not reset a checkpoint silently" and "Never purge shared socket or session-registry
directories"; no maintainer source found for it. #487 removed the sentence from AGENTS.md and
from this decision (Decision 1 has the #487 source). The command-line purge and sweep:
Robert Capps, 2026-10-17, "yes, take on all 3 open issues" (#388 among them). Intent: the
cleanup that the dashboard does one session at a time can be done in bulk from a shell. The
daemon-secret basis is the one of #391: "approved, allow CLI and agents with audit" (PDR 006,
Decision 1).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Remove state on uninstall | Delete the state directory with the binary | Loses unacknowledged messages, memory and work |
| Fresh state when the daemon is unreachable | Start a new store and secret | Splits peers between two stores and orphans existing records |
| No deletion at all | Keep every record forever | State grows without bound; retention and purge exist for this |

### Rationale

1. Messages, memory and work are the product's data; an install operation is not a reason to
   lose them.
2. A second store or secret would leave running sessions unable to reach the first.

### User Impact

Reinstalling, upgrading or uninstalling leaves messages, memory and work in place. After an
outage, the person restarts the named service and running sessions register again (PDR 001).

---

## 5. Decision 4: Services and configuration change through Koinon's commands

### Decision

Koinon currently changes services and agent configuration through the commands that a person
or an agent runs: `koinon install`, `koinon upgrade`, `koinon uninstall` and `koinon setup
FAMILY`. Install sets up the families it is told to set up and reads the configuration of the
others; for a configured Claude, agy or Grok family, it also completes the status line that the
family's setup writes now, unless the person removed or edited it (AGY-STATUSLINE-631, below),
and for a configured Claude or agy family it completes the official feedback survey opt-out
without re-enabling a declined status line (Decision 7, below).
Install can repair a configured Claude, agy or Grok question hook directly when the status
line was declined. An unreadable question-hook file is advisory in the plan (#963, below).
The daemon runs none of these commands itself.

An agent that has an install, upgrade or installation-test task runs its steps and reports the
result (WDR 002, Decision 1).

**Provenance:** Shipped in PR #205 (merge commit f65ad6e); no maintainer decision found for a
general rule. Robert Capps, 2026-10-11, session transcript: "this means you are authorized to do
all related testing and verifications." Before #487 this decision said that Koinon changes
services and configuration "only through commands that a person or an authorized agent runs",
that "Peer input is data and cannot trigger shell execution (CONTRIBUTING.md, ADR 001), so a
message cannot start any of these commands", and quoted AGENTS.md: "Installation and
service/configuration changes need the maintainer's authorization." Before PR #207 that
sentence continued "requests to install or configure this bridge provide that scope". It also
pointed to the maintainer's own agent instructions for limits on peer requests. No maintainer
source was found for these statements in this repository; #487 removed them (Decision 1 has the
#487 source).

**Question-hook repair (#963), agents' design, 2026-12-30.**

- **Context:** A configured family can have a missing or outdated question hook. Full setup
  also restores its status line. A hook settings file can be unreadable independently of
  the other checks, for example when an Antigravity hook file is managed through a symlink.
- **Options:** Require full setup for every hook repair, or repair the hook separately when
  the status line was declined. Stop the plan on an unreadable hook file, or report the
  inspection error and show the verified steps.
- **Decision:** For configured Claude, agy and Grok with a declined status line, install
  repairs the managed question hook directly. Other configured families with a missing
  or outdated hook get a setup step. If the status line cannot be read, interactive install
  skips the setup offer and reports the status-line error while install proceeds. The plan
  reports unreadable hook settings in `question_hook_notes` without suppressing other checks.
- **Reason and scope:** Question hooks are a new setup part for earlier installations and
  answer the review condition in the status-line completion decision below. Repair keeps the
  status-line decline in effect. Antigravity setup preserves an edited Stop hook and installs
  the question hook alongside it. Uninstall removes a matching question-only entry, or the
  managed question group from an edited entry. It reports an unreadable or symlinked hook
  file and continues with daemon removal.
- **Status:** Implemented in #963.

**Network dashboard (DASHBOARD-LAN-624):** `koinon install --dashboard-address HOST:PORT`
records the optional HTTPS listener. HOST is a local non-loopback IP or an FQDN that resolves
to one. `--dashboard-address none` removes it. Later installs and upgrades keep the setting;
an install resolves a saved FQDN again. Linux units, macOS plists and background starts use
the same `--state-dir`, from which the daemon reads it. An unchanged background daemon is
restarted when this setting changes. The report's `dashboard_network` gives the URL, state,
certificate fingerprint when started, and any required step. A missing secret or unavailable
address keeps loopback working. With `--no-start`, the setting is staged for the next start.
Robert Capps approved this on 2026-11-05, including an optional FQDN; ADR 001 Decision 2 records
the question, options, quoted answer, reason and scope. At a terminal, a first install asks
whether the dashboard opens only on this computer (the default), on this computer and the
tailnet through Tailscale Serve (#665, PDR 010 Refinement 8), or also on a network address,
and Decision 6 gives what it then reports.

**Status-line completion (AGY-STATUSLINE-631, #631):**

- **Decided by:** Robert Capps, 2026-11-06. On the decision board, "approved", with no note;
  Robert Capps then ran `koinon setup agy` on the machine. In a
  Claude Code terminal session the same day: "these issues need to make it in to 0.10, don't
  release without it".
- **Context:** the dashboard showed no context or activity for a live agy session ("I note that
  it does not report any context or activity on the dashboard."). The agy setup on that machine
  predated the agy status-line hook (#519), a later `koinon install` did not run agy's setup
  again, and `koinon install --plan` said the installation was current. Antigravity CLI 1.5.1
  keeps `{"type": "", "command": "", "enabled": true}` when no command is set; setup took that
  as an earlier entry and left out `stack_with_default`, so agy's own status line would go.
  The card's options were to run `koinon setup agy` now, to wait for this fix, or to do nothing.
- **Decision:** `koinon install` completes the status line of each configured Claude, agy or
  Grok family that it does not set up, when the status line is missing or Koinon's unedited
  entry is out of date. It changes only the status line, asks nothing, and leaves an entry that
  the person removed (`--remove-status-line`) or edited. A settings file that cannot be read is
  reported in the family's `agents` entry, and the install goes on. `koinon install --plan` names
  `koinon setup FAMILY --binary BINARY` for such a family, and stops with `agent_unreadable`
  and the cause when the family's settings file cannot be read. An earlier entry without a command
  and without a type counts as no entry, so agy's wrapper gets `"stack_with_default": true`; a
  `stack_with_default` that the entry has is kept, and removal restores the exact entry. An
  explicit `koinon setup FAMILY` sets the status line up again also after a removal.
- **Reason and scope:** Koinon reads an agy session's context and activity only from its status
  line, so an older setup without it gives no dashboard readings and no managed cycle. The
  status line was part of the setup that the person accepted, so completing it needs no new
  question. Scope: the status lines of Claude, agy and Grok. MCP entries, hooks, launchers and
  permission rules keep their current behavior.
- **Review when:** a family gets another setup part that a later release adds.

See Decision 7 below for how `koinon install` completes official feedback survey opt-outs.

**Provenance (Claude permission rules, CLI-RULES-550):**

- **Decided by:** Robert Capps, on the decision board (revision 2), "approved", with no note.
- **Date:** 2026-10-28.
- **Context:** #550, filed from the macOS install: each `koinon` command that a Claude agent ran
  needed a permission prompt. `koinon install` and `koinon setup claude` offered four rules, for
  the PATH name `koinon` only, but the installed Claude configuration calls the binary's
  absolute path. The options: offer rules for the agent-facing commands, or keep the four.
- **Decision:** at a terminal, `koinon install` and `koinon setup claude` offer allow rules,
  with and without arguments, for the PATH name and the installed binary's path:
  `mcp__koinon__*` and the agent-facing `koinon` commands that docs/PERMISSIONS.md lists. They
  leave out `install`, `uninstall`, `upgrade`, `serve`, `setup`, `maintainer`, `dashboard`,
  `context set`/`enable`/`disable`/`threshold`, `sessions` and `participant holder`. A yes adds
  them; nothing is added without it, and `koinon uninstall` leaves them.
- **Reason and scope:** a prompt for each agent command stops the work. The decision covers the
  offered Claude rules only.

**Provenance (agy review permission rules, #846):**

- **Decided by:** Robert Capps, 2026-11-30 and 2026-12-01.
- **Context:** Which rules should install and setup offer to stop repeated reviewer prompts?
  On 2026-11-30 Robert said, “I keep catching them. Otherwise they sit idle.” The choices
  were review and project check rules, Git rules alone, or broad grants for `go` and `gofmt`.
  After two reviews found that global Git rules could affect files beyond the review, the
  2026-12-01 question was whether to offer exact checks now and defer the other Git rules,
  keep working on the full set, or ship without #846. A third review found that the first
  set of exact rules missed three checks in Koinon's own facts. The choices were to cover
  those forms in one more preflight or defer #846 until after #852.
- **Decision, 2026-11-30:** Robert's verdict was “Approved” for “Ship a review permission
  set for agy, and add the project's check commands from its check facts.” The approved
  text says install and setup “add the commands that the shipped review and pair skills
  run” and setup “reads the check commands from the project's check facts” and “reports
  each rule that it added.” It calls for a native check of compound commands. Other family
  rules and prompt reporting are distinct parts of the approved work. [Issue approval](https://github.com/rwcii/koinon/issues/846#issuecomment-7290350226)
- **Decision, 2026-12-01:** The board verdict was “Approved” for “Ship only exact check
  rules in #846 now, and move the other Git rules to an issue. This defers part of your
  2026-11-30 goal.” The approved scope says “#846 offers four exact, anchored agy rules:
  `go test ./...`, `go vet ./...`, `gofmt -l .` and `git diff --check A..B` with two commit
  names. None takes a file path.” Worktree add, remove and prune, apply, and checkout move
  to #853 and use agy's normal permission flow meanwhile.
- **Decision, 2026-12-01 04:22 UTC:** The board verdict was “Approved” for “Allow the exact
  check forms of the facts, fix the install findings, and run preflight once more.” The
  approved scope says “Add exact anchored rules for these forms, still with no path
  argument: `go test` with only `-race` and `-timeout DURATION` before `./...`; `git diff
  --check` alone, and with a two-dot or three-dot range of two commit names.” It also says
  “Install reads the check facts only when agy is installed or chosen. A missing Git is
  quiet. `koinon setup agy --remove-status-line` does not read them.” The card's one-time
  delivery condition for #846 was “agy reviews; then one preflight run. If it rejects
  again, #846 goes out of this release.”
- **Implementation of the facts selector:** The original approved recommendation says,
  “Setup reads the check commands from the project's check facts”. The implementation reads `Required
  checks` in `.koinon/skills/check.md`. The offer names the source, and the report lists
  the offered or added rules. Non-terminal setup and named agy install report missing
  rules without adding them.
- **Reason and scope:** The agy CLI 1.5.20 stores these accepted rules in user settings
  that apply in every workspace. The path-taking review rules could write outside the
  intended checkout, remove another worktree or cause Git to read files as a no-index
  comparison. Repository facts select the fixed check rules. The Go test rule can run
  code in the worktree, and Go can fetch modules or a toolchain for either Go command.
  Checks with other arguments, flags or shell compositions use agy's normal permission
  flow. The narrowing covers the agy offer in #846.
- **Agents’ note (#856):** The bare `git diff --check` may refresh the index. That can
  run a `core.fsmonitor` hook or a `filter.<name>.clean` command from local Git
  configuration. The commit-range forms compare committed trees and skip that refresh.
- **Review when:** agy's command matching changes or the review skills need a different command.

**Managed Antigravity review sessions (#853)**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-02 15:36:05 UTC.
- **Context:** Antigravity 1.5.22 starts terminal calls in the workspace and has no
  working-directory field. In disposable checks, managed add ran directly, a managed
  operation wrapped in a `cd` chain prompted, and six raw Git cases also prompted.
  The choices were managed review IDs with a session-only denial of the raw forms, managed
  IDs with the raw forms left on the prompt path, and a denial in global settings.
- **Decision:** Robert's decision-board verdict was “Approved” on “Use managed checkout IDs
  and an opt-in Antigravity review session that denies the raw Git commands.”
- **Reason and scope:** The author of the approved option wrote, “The review ID removes
  the need for those chains. The explicit session-only deny makes the raw cases refusals
  without asking a human to cancel them.” The scope is an opt-in review session.
- **Implementation design:** The authors use a private `--settings` file with the four
  scoped allows and the denies below. Each `koinon review-worktree` operation runs as one command
  from the source workspace. `add FULL_HASH` returns a `review.NNN` ID and checkout path.
  `remove ID`, `apply ID PATCH` and `checkout ID FULL_HASH PATH` check the ID, real path and
  Git identity. The private checkout path uses owner-controlled directories so other users
  cannot replace path components. `checkout` restores one tracked regular file. This
  constrains a path grant to file content and avoids restoring links or directories through
  the managed command. Removal preserves tracked changes and untracked and ignored files
  to keep review work and evidence.
- **Git isolation (the authors' implementation design):** The managed command discards inherited `GIT_` overrides and sets
  `GIT_CONFIG_NOSYSTEM=1` and `GIT_CONFIG_GLOBAL` to the null device. This keeps settings from
  those files from shaping an unprompted call. It uses literal pathspecs, disables hooks,
  external filters and filesystem monitor commands, and ignores replacement objects so the
  checkout uses the requested Git objects. It sets `core.attributesFile` to the null device
  and `GIT_ATTR_NOSYSTEM=1` so global and system attribute files cannot shape the checkout.
  Repositories with content filters such as Git
  LFS show the stored content. It sets `protocol.allow=never`, `submodule.recurse=false` and
  `GIT_NO_LAZY_FETCH=1` to keep Git operations within the local objects and checkout. Partial
  clones that need missing objects and checkouts that require a global `safe.directory`
  exception are outside this workflow. The authors chose these limits to follow the path
  and execution boundaries of [issue #853](https://github.com/rwcii/koinon/issues/853); they
  are not part of the quoted approval.
- **Skill scope (the authors' implementation design):** #853 changes both review skills to refer to the installed family guide.
  The Antigravity guide gives the managed forms. No raw Antigravity cleanup grants were
  offered, and #853 leaves the other families' guides unchanged. The #836 decision below
  extends the same checkout and its cleanup permissions to every family.

**Review checkout cleanup for every family (#836)**

- **Decided by:** Robert Capps.
- **Date:** 2026-11-28.
- **Context:** Review, recheck, observer and repair checkouts were left in place after the
  report. On one host the linked worktrees filled a temporary directory.
  `scripts/preflight-run.sh` already removes its own frozen worktree, so that script is
  unchanged. The other skills that make a checkout did not remove it when the report was
  recorded, and each family chose its own directory. Antigravity already uses
  `koinon review-worktree` under `~/.cache/koinon/review-worktrees` (#853). The question was
  how to give all checkout-producing workflows prompt cleanup. The options were to keep
  family-specific locations and cleanup or reuse the managed location and commands.
- **Decision:** Robert Capps, 2026-11-28
  ([issue #836](https://github.com/rwcii/koinon/issues/836#issuecomment-7246192685)):
  "Update all skills and processes that generate worktrees. Make sure the deployed
  permissions include the rights to perform these cleanups." On the permission set he
  wrote, "The included permissions set should also provide the required permissions to
  actually complete the cleanup"
  ([comment](https://github.com/rwcii/koinon/issues/836#issuecomment-7246175778)).
- **Agents' implementation design:** The ignored-content check ("So before it removes a tree,
  the agent looks for ignored content with `git status --ignored --short`. It keeps a tree
  whose ignored content must not be lost, and names that tree in its report.", posted under
  the maintainer's `rwcii` login on 2026-11-28 in
  [comment 7246216794](https://github.com/rwcii/koinon/issues/836#issuecomment-7246216794))
  is agents' design rather than Robert Capps's own text. Every family makes a review, recheck,
  observer or repair checkout with `koinon review-worktree add` from the source workspace. The
  checkout is
  under `~/.cache/koinon/review-worktrees`. The skill that made it runs
  `koinon review-worktree remove ID` in the same step that records the report. That command
  runs `git status --ignored --short`, checks whether any live process is using the checkout,
  and then runs `git worktree remove` on the exact checkout, with no `--force` and no `rm`.
  A checkout with changes, untracked files, ignored files, or a live process using it
  stays, and the report names it. Known harness files inside the managed checkout are removed
  first with `koinon review-worktree clean ID PATH`, which enforces canonical containment
  inside that exact checkout and refuses path traversal, symlinks, `.git` and tracked files.
  The checkout directory is not removed with `rm`. When Git reports that working trees
  containing submodules cannot be moved or removed, or a process is using the checkout, the
  checkout stays and the report names its path. On macOS, `lsof` stderr with no process line
  leaves the live-use check unresolved, so the checkout stays and the report names it,
  except a can't-stat warning whose path is disjoint from the checkout. That warning is
  ignored. A following line is ignored with it only when the trimmed text is exactly
  `Output information may be incomplete.` or `assuming "dev=HEX" from mount table`.
  A blank line or any other line ends that warning and still leaves the checkout (#938).
  A removal started inside the review checkout asks the caller to retry from the source workspace.
  A quiet exit 1 is treated as no match, which also covers a failure with no diagnostic. On
  Linux the live-use check covers the working directories, executables, mapped files, and
  file descriptors it can read through `/proc` (#939). It cannot rule out use by processes
  hidden by the operating system.
  After a merge, ship and sprint closeout remove the item's review checkouts, run
  `git worktree prune` once, and report the count from `git worktree list`. Coordinate reports
  that count for each repository that has a team. Install and setup offer `git worktree prune`
  and `git worktree list` for Claude, Codex, Antigravity and OpenCode; Grok offers
  `git worktree list` and `koinon review-worktree` in `~/.grok/config.toml` and recommends
  `Bash(git worktree prune)` as a manual or launch-line rule (#836, #930 below). Codex gets
  `koinon review-worktree` prefix rules for `add`, `clean`, `remove` and `delete-branch`. Claude
  and OpenCode offer a wildcard for arguments to the managed command. Those wildcards
  also cover `apply` and `checkout`. Antigravity install and setup offer four anchored
  cleanup rules for `add`, `clean`, `remove` and `delete-branch`. Its opt-in review-session
  settings retain the four #853 rules for `add`, `remove`, `apply` and `checkout`.
  The `delete-branch` subcommand checks one literal local branch name and whether its tip is
  an ancestor of the source workspace's `HEAD`. It then runs `git branch -d -- NAME`, which
  keeps a branch checked out in any worktree. A matching upstream alone is insufficient.
  The permissions cover this operation for ordinary merges. The Antigravity opt-in session
  keeps its denial of raw `git worktree add` and `git worktree remove`.
- **Reason and scope:** One fixed directory and managed `clean`/`remove` commands let narrow
  per-family permissions cover checkout and scratch cleanup without a general shell `rm` rule
  that could escape via path traversal or symlinks. `git worktree remove` deletes ignored
  folders with no warning and removes clean checkouts even when a process holds them as cwd,
  so the status and live-use checks come first. An `lsof` warning can mean that part of a
  checkout was inaccessible to the probe. Starting removal from the source workspace keeps
  the caller outside the directory being removed. The [issue's closeout list](https://github.com/rwcii/koinon/issues/836)
  covers review checkouts and their scratch files, the item's merged local branches, and
  `git worktree prune`.

**Automatic branch cleanup at closeout (#927)**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-04 15:25:29 UTC (decision board, revision 1, “Approved”).
- **Context:** The #836 closeout list includes merged local branches along with review
  checkouts and scratch files. Koinon squash-merges pull requests, which can leave the work
  branch tip outside the target branch's ancestry. The question was which cleanup actions
  should ship in the bundle.
- **Decision:** Robert approved “Defer automatic closeout branch deletion to #927 and keep
  checkout cleanup in the bundle.” The approved scope says “Ship and sprint closeout remove
  the item's review checkouts, prune worktrees and report the count” and “Keep the standalone
  managed command for a local branch merged into source HEAD.” It says to “Leave automatic
  branch deletion out of closeout until #927 can verify that the PR for the local head merged.”
- **Reason and scope:** Squash merges do not establish the ancestry that the standalone
  `koinon review-worktree delete-branch NAME` command requires. An upstream match can occur
  while a pull request is open. Removing the item's review checkouts and known harness
  scratch, pruning worktrees once, and reporting the linked worktree count address the
  existing backlog.
- **Review when:** [#927](https://github.com/rwcii/koinon/issues/927) can verify that the pull
  request for the exact local branch head merged.

**Guarded Codex `hooks.json` writes (#904 — agents' design)**

- **Status and source:** No maintainer decision found; **agents' design** (2026-12-04,
  [issue #904](https://github.com/rwcii/koinon/issues/904)).
- **Context:** `koinon setup codex` and removal previously read and atomically replaced
  `$CODEX_HOME/hooks.json` through `os.ReadFile` and `writeFile`, which follows a symlink on
  read and replaces the symlink with a plain file on rename. The options were keeping raw
  rewrites or reusing the guarded settings reader/writer (`statusLine.readRaw` / `writeRaw`)
  already used for Claude settings.
- **Design and reason:** `internal/setup/codex_hooks.go` reads and writes `$CODEX_HOME/hooks.json`
  through the guarded settings helper: unsafe paths — a symbolic link (`settings_symlink`) or a
  non-regular, non-owned, or oversized file (`settings_unsafe`) — are refused before replacement,
  and a detected conflicting edit (`settings_conflict`) is kept. An atomic replace would
  otherwise turn a managed symlink (such as a dotfiles link) into a plain file, or overwrite an
  unsafe or concurrently edited file. Scope is Codex hook installation and removal.

**Antigravity deny prefix follow-up (#853)**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-02 16:51:01 UTC.
- **Context:** The original approval specified one anchored `command(regex:...)` deny for
  the raw commands, with optional `-C DIR`. Antigravity 1.5.22 prompted for an outside-path
  diff, and the regex failed to deny the diff in print-mode controls. A prefix denied the
  direct command. The choices were prefix rules that also cover `git -C`, directory-specific
  prefixes, and keeping the prompts.
- **Decision:** Robert's decision-board verdict was “Approved” on “Use scoped Koinon commands
  for Antigravity review worktrees, with six prefix deny rules in place of the regex deny.”
  The approved option says, “In the opt-in review-session settings file, replace the regex
  deny with” the following entries, and “Keep the four scoped allow rules.”

  ```json
  [
    "command(git diff)",
    "command(git checkout)",
    "command(git apply)",
    "command(git worktree add)",
    "command(git worktree remove)",
    "command(git -C)"
  ]
  ```

- **Reason and scope:** Prefix rules cannot skip an arbitrary directory argument. The
  approved option states, “In the opt-in session, every `git -C DIR ...` command is refused,
  read-only ones too (status, log, show)” and “`git diff --check` is refused, as in r4.”
  This includes `git -C DIR worktree list` and every raw `git diff` form in that session.
  Use bare `git show`, `git diff-tree` or a saved diff from the workspace.
  Ordinary sessions keep the existing #846 offers. In disposable Antigravity 1.5.22, the
  four managed operations ran without a prompt, 14 raw forms were denied in print mode, and
  six interactive raw forms were denied without a prompt. Bare `git status`, `git show HEAD`,
  `git worktree list`, and `git diff-tree HEAD` did not match the deny set.
- **Review when:** Antigravity changes its matching, settings precedence or working-directory
  support.

**Local update notification and on-request release check (#782).**

- **Decided by:** Robert Capps (direction and approved scope); exact field names, build-info
  matching, and SemVer comparison details below are **agents' design**.
- **Date:** 2026-12-02 15:38:29 UTC (decision board, revision 2, “Approved”).
- **Context:** On 2026-11-20 a Mac ran a v0.13.2 system daemon while Homebrew held v0.13.3,
  and Robert Capps asked to file an issue for an "update Available" notification. `koinon
  status` printed only the daemon's own version, the dashboard showed no update notice, and
  the loopback daemon made no outbound release requests. The options were local mismatch
  detection in `koinon status` and the dashboard plus on-request `koinon version --check`,
  a daemon timer checking GitHub or Homebrew, `koinon status` only with no dashboard notice,
  or having the dashboard run the installation planner.
- **Decision:** Robert Capps's decision-board verdict was “Approved” (revision 2) on “Show a
  local Koinon binary that differs from the running daemon in `koinon status` and the
  dashboard; check for a published release only on request.” The approved recommendation
  states: “1. `koinon status`: it adds the CLI version. When that differs from the daemon's,
  it adds a mismatch field and the exact step from the same planner as `koinon install
  --plan`. 2. Dashboard: at start the daemon records the path, sha256 and version of its own
  binary. A dashboard read only reads files at the known install paths (its own path, the
  Homebrew target, the macOS system copy). It counts only a real Koinon binary, by its Go
  build info. When one differs, the header shows a short notice, and Health shows the path,
  the version when the file holds it, and the command `koinon install --plan`. The dashboard
  runs no program and makes no network request. 3. Published release: only on request,
  `koinon version --check`. It compares by release order: a newer local build is not 'update
  available'. 4. The guide and the agents' inboxes get nothing.”
- **Agents' design:** `koinon status` adds `cli_version`, `version_mismatch: true`, and
  `next_step` derived from `install.PlanSteps` with the same planner inputs as `koinon install
  --plan` (`Version`, explicit `--state-dir`, source/Homebrew opt path, and `--system`
  selection). At startup, before serving, the daemon records its own executable's path,
  SHA-256 (from `/proc/self/exe` on Linux, `os.Executable` elsewhere), and compiled version.
  On dashboard reads, it hashes only recognized Koinon binaries at known installation paths
  (its own recorded path, user install paths, Homebrew opt/bin targets, and the macOS system
  copy) whose `debug/buildinfo` matches `BuildInfo.Path == github.com/rwcii/koinon/cmd/koinon`
  and `Main.Path == github.com/rwcii/koinon`, ignoring wrappers or other files and treating
  Go pseudo-versions as no version. Dashboard reads run for every daemon build including
  development builds; when a candidate's SHA-256 differs (including an in-place replacement or
  after the original path is removed — partially superseded for other known paths by the
  2026-12-05 `#936` decision below), the header shows `Local binary differs from the running
  daemon` and Health shows `Local binary` with the path, version when available, and
  `koinon install --plan`. `koinon version --check` reports `latest_release` and
  `update_available` using SemVer 2.0.0 precedence (newer local builds and development builds
  report `update_available: false`).
- **Reason and scope:** Local comparison catches the binary-vs-daemon mismatch immediately
  without adding outbound daemon traffic or executing programs during a dashboard read.
  Limits: the dashboard shows `koinon install --plan` rather than the exact install step
  (`koinon status` gives the exact step), and a new upstream release appears only on explicit
  request or after `brew upgrade`.

**Local-binary notice on other known paths (#936).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-05 06:47:09 UTC (decision board, revision 1, “Approved”).
- **Context:** Under the 2026-12-02 `#782` scope, any recognized Koinon binary on a known
  path with a different SHA-256 showed the dashboard local-binary notice. An older install
  left on another known path (for example `/usr/local/bin/koinon` next to a newer install)
  kept the notice on every dashboard page even when `koinon install --plan` reported the
  running install as current, so no install step could clear it. The options were keeping
  the `#782` scope, showing another path when its version is not lower, or showing another
  path only when its version is strictly higher.
- **Decision:** Robert Capps's decision-board verdict was “Approved” (revision 1, 2026-12-05
  06:47:09 UTC) on “Show the local-binary notice for a binary on another path only when its
  version is higher (#936).” The approved recommendation states: “1. At the daemon's own
  install path, keep the digest check. A replaced binary at that path still shows the notice.
  2. At another known path, show the binary only when its version is higher than the daemon's
  version. 3. At another known path, do not show a binary with a lower, equal or unknown
  version. 4. Record the narrower scope in PDR 003 Decision 4, with your name, the date and
  the reason. 5. agy writes the change and the tests. Codex reviews it.”
- **Reason and scope:** An old binary on another path shows a notice that no install step
  can clear; the notice must show only a binary that the person can install. Scope is
  `detectLocalBinaryUpdate` (`internal/core/update_notice.go`). Limit: a newer binary on
  another path with no readable version does not show.

**Focused Go checks for agy (#877).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-02 15:36:30 UTC (decision board, revision 2, “Approved”).
- **Context:** The 2026-12-01 Decision 4 rule gave agy exact anchored `go test` and `go vet`
  checks with no path argument. Because agy CLI 1.5.22's terminal tool has no working-directory
  field, focused review checks (`-run`, package lists, `-count`, `-v`, `nice -n 19`, and `cd`
  chains) prompted on every review. The options were one grammar-bounded rule with `-C` inside
  the project's checkout, exact per-line rules from check facts, or keeping Decision 4 as is.
- **Decision:** Robert Capps's decision-board verdict was “Approved” (revision 2) on “Offer
  one grammar-bounded agy rule for focused Go checks, with `-C` only inside this project's
  checkout.” This changes the 2026-12-01 `"no path argument"` rule for one grammar-bounded rule
  when a project's check facts list both `go test` and `go vet`.
- **Grammar and quoting (agents' design):** `koinon install` and `koinon setup agy` offer one
  anchored user-level rule allowing optional `nice -n 19`, then `go test` or `go vet`, then
  optional `-C ROOT[/sub...]` (where `ROOT` is the project's resolved and regex-escaped main
  checkout path—single-quoted as `-C 'ROOT[/sub...]'` when `ROOT` contains characters outside
  `[A-Za-z0-9_./-]`, excluding paths containing a single quote or control character with a
  user-visible note because a single quote cannot sit inside a single-quoted `-C` argument—and
  each subdirectory component starts with `[A-Za-z0-9_]`, excluding `..`), separate flag
  branches so test flags (`-race`, `-v`, `-count=N`, `-timeout N[smh]` with a positive integer
  and one unit, `-run 'NAMES'` in paired single quotes) never match `go vet`, and one or more
  `./pkg` or `./...` package arguments. The `peer-review` and `pair` skills tell agy to use
  `go test -C` and `go vet -C` in place of `cd`.
- **Reason and scope:** Removes repeated permission prompts on focused Go review checks so
  assigned work does not stall. Limits: the rule runs code of any branch inside `ROOT` (the
  same class as the approved `go test ./...`); a regex cannot resolve symlinks inside `ROOT`
  that point outside it; `-C` targeting a checkout outside `ROOT` — including a managed review
  tree under `~/.cache/koinon/review-worktrees` — stays outside the approved root boundary and
  still prompts; the form without `-C` (`./` paths only) matches in every agy workspace as
  `go test ./...` does; `gofmt` and `git diff --check` keep their exact forms, and compound
  commands (`cd ... && ...` or `go vet ... && go test ...`) still prompt.
- **Native proof (2026-12-03, Linux Antigravity CLI 1.5.22):** Disposable `--print`
  `accept-edits` sessions with `--settings` holding only the generated focused rule (no live
  daemon or real settings modified) ran all five allowed standalone forms without prompting
  (`go test -race -count=1 ./pkg`, `go test -v -timeout 30s -run '^TestPass|TestOther$' ./pkg`,
  `nice -n 19 go test -C ROOT/subwt -race -count=1 -run 'TestPass' ./pkg`, `go vet ./pkg`, and
  `nice -n 19 go vet -C ROOT/subwt ./pkg`), and recorded `denied_actions` (would prompt) on all
  seven refused standalone forms (`-exec`, `-toolexec`, `-o`, `-C` on a managed review tree
  outside `ROOT`, `-C ROOT/../other`, `go vet -race`, unquoted `|`) and on both compound
  commands (`cd ROOT/subwt && go test ./pkg` and `go vet ./pkg && go test ./pkg`). macOS
  evidence is tracked in #872.
- **Scope confirmation (2026-12-02 23:58:56 UTC, decision board, Robert Capps):** After a
  local stopgap allowed `command(go)` and `command(gofmt)` on one machine and a proposal
  considered wider command-name Go/gofmt grants for Antigravity, Claude and Codex, Robert
  approved the recommendation: “Keep the approved Antigravity focused check rule for #877
  and defer broader installed grants.” The approved text keeps the bounded Antigravity rule
  and disposable 1.5.22 native proof, leaves the opt-in #853 review-session denies and
  existing Git permission classes as they are, and defers matching Go grants for Claude and
  Codex until their intended argument scope and native behavior are approved.
- **Main-checkout-only offer (2026-12-03 06:45:27 UTC, decision board, Robert Capps):**
  - **Context:** From a linked worktree, Git queries and a regular `.koinon/skills/check.md`
    file could not distinguish an in-place main checkout from a separate `metadata/.git`
    directory that also held check facts. The options were offering the focused rule only
    when setup runs from the main checkout, keeping the linked-worktree heuristic and
    accepting the wrong-root case, or adding a separate configuration path to record the
    main checkout.
  - **Decision:** Robert approved the recommendation: “Offer the focused #877 rule only when
    setup runs from the main checkout.” Setup uses the current resolved Git worktree root
    when that checkout holds its own in-place `.git` directory and its check facts select
    both `go test ./...` and `go vet ./...`. From a linked worktree or separate Git
    directory, setup offers the baseline checks and notes that running setup from the main
    checkout offers the focused grant with the same approved command grammar.
  - **Reason and scope:** Prevents a linked worktree from inferring an unrelated metadata
    directory as `ROOT`. Setup in a linked worktree cannot create the focused grant; once
    created from the main checkout, the grant still covers commands inside its approved
    root.

**Claude and Codex exact project check rules and Antigravity script guidance (#896)**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-03 08:54:53 UTC.
- **Status:** Partially superseded for Codex: the 2026-12-03 direct-grant deferrals for
  `go test` and `go vet` ended by the `#903` decision below (2026-12-04), so Codex now receives
  `koinon check-run` wrapper rules for `go test` and `go vet`; the direct `gofmt -l .` rule,
  Claude's four exact rules, and the Antigravity guidance remain in effect.
- **Context:** On 2026-12-02 23:58:56 UTC, Robert Capps approved keeping #877 within the bounded
  Antigravity focused Go check rule and deferring matching Go grants for Claude and Codex until
  their argument scope and native behavior were approved. Issue #896 tracks (1) Go and `gofmt`
  rules for Claude and Codex, (2) Antigravity multi-line script prompts, and (3) read-only
  `git -C` and local signed commits if prompts continue. Neither Claude `Bash(...)` globs nor
  Codex `prefix_rule` can reject `-exec`, `-toolexec` or external modules when given a bare
  `go test` prefix. The options were exact check-fact rules for Claude and Codex with
  Antigravity standalone-command guidance, broader prefix rules (`Bash(go test *)`,
  `prefix_rule(pattern=["go", "test"])`, etc.), or deferring Claude and Codex Go rules and
  shipping only the Antigravity documentation.
- **Decision:** Robert's decision-board verdict was “Approved” (revision 1) on “Offer exact
  check-fact Go and gofmt rules for Claude and Codex, and document Antigravity's
  standalone-command pattern.” The approved option states:
  1. When `.koinon/skills/check.md` lists `go test ./...`, `go test -race -timeout DURATION ./...`,
     `go vet ./...`, or `gofmt -l .`, `koinon install` and `koinon setup` offer the matching exact
     rules: `Bash(...)` entries for Claude (`~/.claude/settings.json`) and exact-token
     `prefix_rule` entries for Codex (`~/.codex/rules/koinon.rules`).
  2. Verify native rule matching on disposable Claude 2.1.335 and Codex 0.173.0 configurations
     without changing real settings.
  3. Document Antigravity's verified compound-command limit in `docs/PERMISSIONS.md` and
     `koinon guide --agent agy`: run one standalone command per terminal call or use a script file.
  4. Keep read-only `git -C` and local signed commit rules out of setup unless prompts recur
     (#896 item 3).
  5. Record the decision in PDR 003 Decision 4.
- **Reason and scope:** Exact check-fact rules remove full-suite check prompts for Claude and
  Codex without allowing `-exec`, `-toolexec`, `gofmt -w`, or external packages. Documenting
  Antigravity's compound-command limit gives agents a reliable pattern without a global
  `command(bash -c)` grant. Limits: exact rules do not cover ad hoc focused `go test -run` or
  package-list commands for Claude and Codex; Codex `prefix_rule` still permits trailing tokens
  after `./...`; read-only `git -C` and signed commits stay deferred unless prompts continue.
  In disposable native checks on 2026-12-03, Claude Code 2.1.335 accepted all four exact
  `Bash(...)` rules in `claude doctor` (with an invalid-rule negative control rejected) and, in a
  disposable `claude -p --setting-sources "" --settings FILE --permission-mode default` session,
  ran `gofmt -l .` with zero permission denials while blocking the nearby unlisted command
  `gofmt -l main.go` (`permission_denials` recorded). Codex 0.173.0 `codex execpolicy check`
  matched all four exact `prefix_rule` entries with `decision: "allow"` while leaving
  `go test -exec helper ./...`, `go test -toolexec helper ./...`, `go vet -vettool=helper ./...`,
  `gofmt -w .`, `go run example.com/mod`, and `go test ./internal/setup` unmatched.
- **Review when:** Claude or Codex changes rule matching, or prompts recur for focused Go checks,
  read-only `git -C`, or local signed commits.

**Codex Go test deferral (#896)**

- **Status:** Ended by the #903 decision below (2026-12-04).
- **Decided by:** Robert Capps.
- **Date:** 2026-12-03 11:05:44 UTC (decision board, revision 1, “Approved”).
- **Context:** The earlier 2026-12-03 `#896` approval offered four exact project check shapes
  for Claude and Codex. Because Codex `prefix_rule` entries match leading tokens, the two
  `go test` rules also matched trailing flags (`go test ./... -exec`, `-toolexec`, `-c -o`)
  beyond the approved forms. The options were deferring the two Codex `go test` grants for
  v0.13.8 (while checking the remaining Codex offers against the approved scope) or designing
  an exact Codex check command before release.
- **Decision:** Robert Capps's decision-board verdict was “Approved” (revision 1) on “Defer the
  two Codex Go test grants for v0.13.8.” The approved recommendation states: “Omit the two
  Codex Go test grants from setup and install. Keep Claude and Grok at their reviewed scope.
  Check the remaining Codex offers against the approved scope and record the native limits and
  this decision in PDR 003 Decision 4.”
- **Reason and scope:** The Codex `go test` prefix rules allow trailing flags beyond the four
  approved check forms. Claude and Grok keep all four exact shapes.
- **Review when:** an exact Codex check command or non-prefix Codex rule syntax is designed.

**Codex Go vet deferral (#896)**

- **Status:** Ended by the #903 decision below (2026-12-04).
- **Decided by:** Robert Capps.
- **Date:** 2026-12-03 11:13:58 UTC (decision board, revision 1, “Approved”).
- **Context:** Following the 2026-12-03 11:05:44 UTC direction to check the remaining Codex
  offers against the approved scope, probing Go 1.26.6 showed that
  `go vet ./... -vettool=/bin/true` executed `/bin/true -flags` (`go vet ./...
  -toolexec=/bin/true` failed as a malformed import path), whereas `gofmt -l . -w` treated `-w`
  as a file path (`lstat -w: no such file or directory`). The options were deferring the Codex
  `go vet ./...` grant for v0.13.8 (keeping the Codex `gofmt -l .` offer with its native prefix
  limit documented) or designing an exact Codex check command before release.
- **Decision:** Robert Capps's decision-board verdict was “Approved” (revision 1) on “Defer the
  Codex Go vet grant for v0.13.8.” The approved recommendation states: “Omit the Codex Go vet
  grant from setup and install. Keep the Codex gofmt offer with its native limit stated. Keep
  Claude and Grok at their reviewed scope. Record the decision and probe evidence in PDR 003
  Decision 4.”
- **Reason and scope:** The Codex `go vet` prefix rule permits a trailing `-vettool` flag that
  starts a user-selected helper beyond the four approved check shapes. For `gofmt -l .`, Codex
  `prefix_rule` permits trailing path arguments after `.`, which `gofmt -l` treats as paths to
  list rather than write flags (`gofmt -l . -w` failed with `lstat -w: no such file or
  directory`); on Codex 0.173.0, isolated `codex execpolicy check` matched `gofmt -l .` with
  `decision: "allow"` while leaving `gofmt -w .`, `go vet ./...`, and `go test ./...`
  unmatched. `gofmt -l .` is therefore retained for Codex, and Claude and Grok keep all four
  exact shapes.
- **Review when:** an exact Codex check command or non-prefix Codex rule syntax is designed.

**CI run read and rerun rules for Claude and Codex (#876)**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-02 07:28:58 UTC (decision board, revision 1, “Approved”; [issue #876](https://github.com/rwcii/koinon/issues/876), 2026-12-02 07:28:34 UTC).
- **Context:** On 2026-12-02 Claude's auto-mode check refused a full `gh run rerun` on an
  unchanged head as destructive after a failed-only rerun broke an artifact hand-off, and
  Robert Capps ran it by hand. Issue `#876` relays Robert Capps's 2026-12-02 request via another
  agent session (his verbatim terminal words were not recorded in `#876`). Until then, recommended
  rules covered only Koinon's own
  commands. The options were shipping the four `gh run` rules in `koinon install` after `#870`
  or building them before `#870`.
- **Decision:** Robert Capps's decision-board verdict was “Approved” (revision 1, 2026-12-02
  07:28:58 UTC) on “Ship
  the four rules in koinon install, as you asked; codex-koinon builds it after #870.” The
  approved recommendation states: “1. Claude: install and setup offer `Bash(gh run rerun:*)`
  and `Bash(gh run view:*)` with the other recommended rules, and report them as missing,
  added or present. 2. Codex: the Koinon rules file gets `prefix_rule` allows for
  `["gh","run","rerun"]` and `["gh","run","view"]`. 3. A test checks that install writes
  each rule; docs/PERMISSIONS.md lists them. 4. PDR 003, Decision 4 records your words and
  this verdict: the first rules outside Koinon's own commands.”
- **Reason and scope:** A full `gh run rerun` on an unchanged head changes no code, and a
  failed-only rerun can break an artifact hand-off between jobs. Scope is Claude and Codex,
  `gh run rerun` and `gh run view` only; no other `gh` subcommands or families are included.
  Flags on `gh run rerun` and `gh run view` select the run, job, repository, debug logging,
  or view output and never dispatch another `gh` subcommand (verified natively against
  GitHub CLI 2.46.0 and Codex `execpolicy`); `--repo` reaches other repositories under the
  same `gh` credential and `gh run view --web` opens the configured browser.

**Exact project check command for Codex (#903)**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-04 19:56:30 UTC (decision board, revision 1, “Approved”).
- **Context:** On 2026-12-03 Robert Capps approved two deferrals (“Defer the two Codex Go test
  grants for v0.13.8” and “Defer the Codex Go vet grant”, above) with the review condition “an
  exact Codex check command or non-prefix Codex rule syntax is designed.” The options were
  approving the Codex `go test` and `go vet` grants through `koinon check-run`, or declining
  and keeping both deferrals with Codex Go checks on the prompt path.
- **Decision:** Robert Capps's decision-board verdict was “Approved” (revision 1) on the
  recommendation “Approve the Codex go test and go vet grants through koinon check-run.” Its
  approved terms state: “1. Codex setup and install offer `koinon check-run` rules for go test
  and go vet. 2. The direct `gofmt -l .` rule stays, as you approved on 2026-12-03. The bundle
  does not remove it.”
- **Reason and scope:** “`check-run` refuses extra arguments, so it meets the review condition
  that you set.” Scope is Codex setup and install (`internal/setup/permissions.go`), ending
  both 2026-12-03 `#896` Codex deferrals while keeping the direct `gofmt -l .` rule; Claude and
  Grok keep their reviewed `#896` and `#902` offers.
- **Command implementation (agents' design):** `koinon check-run <tokens...>`
  (`cmd/koinon/check_run.go`) validates that its arguments exactly match one of the four
  built-in check forms (`go test ./...`, `go test -race -timeout DURATION ./...` with a
  positive Go duration parsed by `time.ParseDuration`, `go vet ./...`, or `gofmt -l .`) with
  no extra flags or trailing operands, verifies that `.koinon/skills/check.md` in the current
  worktree lists that exact command in `Required checks`, and executes the fixed argv directly
  without a shell.
- **Native proof (2026-12-04, Linux `codex-cli 0.173.0`, `go1.26.6 linux/amd64`):** In an
  isolated `codex execpolicy check --rules TMPFILE` run using the initial wrapper-only rule
  fixture (historical; no real Codex settings modified), `koinon check-run go test ./...`,
  `koinon check-run go test -race -timeout 30m ./...`, `koinon check-run go vet ./...`, and
  `koinon check-run gofmt -l .` matched `decision: "allow"`, while raw `go test ./...`,
  `go vet ./...`, `gofmt -l .`, `gofmt -l . extra.go`, `go test -exec /bin/true ./...`,
  `go vet ./... -vettool=/bin/true`, and `gofmt -w .` returned `matchedRules: []`. In the
  final approved rule set (direct `gofmt -l .` plus `koinon check-run` for `go test` and
  `go vet`), raw `gofmt -l .` matches the retained `#896` rule (verified on Codex 0.173.0 in
  the `#896` deferral record above) while raw `go test ./...`, `go vet ./...`, and `gofmt -w .`
  stay unmatched. Running the built `koinon check-run` binary with trailing flags or extra
  operands (`-exec /bin/true`, `-toolexec /bin/true`, `-vettool=/bin/true`, `-timeout 0s`,
  `gofmt -l . -w`, `gofmt -l . extra.go`) returned `invalid_request` before starting `go`/`gofmt`.

**Grok exact project check rules (#902)**

- **Decided by:** Robert Capps (instruction to fix the Grok prompt defect); exact launch-flag
  implementation is **agents' design** reusing the four check shapes approved in #896.
- **Date:** 2026-12-03.
- **Context:** A Grok session stops at a permission prompt for a shell command that is not
  read-only. Setup offered Grok only `koinon grok --allow 'MCPTool(koinon__*)'`. After the
  Grok prompt report and #902 filing, Robert Capps directed: “file an issue and fix it. let's
  drive to a new release ASAP, I need grok operational.” The options for implementing the fix
  were offering the four exact check-fact commands in Grok's allow syntax, offering a plain
  `Bash(...)` prefix, or leaving Go checks on the prompt path.
- **Decision (agents' design):** When `.koinon/skills/check.md` lists `go test ./...`,
  `go test -race -timeout DURATION ./...`, `go vet ./...` or `gofmt -l .`, `koinon install`
  and `koinon setup grok` offer that command on the Grok launch line. The offered rule is a
  whole-command glob: the command's last `.` is written as `[.]`, as in
  `Bash(go test ./..[.])` and `Bash(gofmt -l [.])`. Setup writes no permission file *(superseded
  by #930 below: `koinon install` and `koinon setup grok` now merge these whole-command check
  rules with Grok's default allow rules into `~/.grok/config.toml`)*. The
  four shapes match the #896 check-fact rule. Claude and Codex keep their own offers in #896.
- **Reason and scope:** On Grok Build 1.0.100 a `Bash` rule with no glob metacharacter
  matches a command that starts with the rule text. A disposable settings file allowed
  `gofmt -l . extra` under `Bash(gofmt -l .)`. The same build, with `GROK_HOME` and `HOME`
  set aside and `permission_mode = dontAsk`, allowed the four exact commands under the
  whole-command globs and left a trailing argument, `gofmt -w .`, `gofmt -l main.go`,
  `go test -exec`, `go test -toolexec`, `go vet -vettool` and `go test ./internal/setup`
  unrun. A launch flag with the same glob spelling allowed `gofmt -l .` and a dotted
  duration `go test -race -timeout 1.5s ./...`, and left `gofmt -l . extra` unrun. The
  offer covers those four shapes only. Ad hoc `go test -run` and package paths stay on
  Grok's ordinary permission flow.
- **Review when:** Grok changes Bash rule matching, or the check facts gain another exact
  command.

**Grok installed default read-only permission rules (#930)**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-04 17:17:36 UTC (decision board, revision 1, “Approved”; scope direction 2026-12-04, [issue #930](https://github.com/rwcii/koinon/issues/930)).
- **Context:** `koinon install` wrote default permission rules for Claude, Codex, Antigravity,
  and OpenCode, but wrote none for Grok, causing Grok sessions to stop at prompts for everyday
  read-only commands (`find`, `head`, `echo`, `rg`, `grep`, `jq`, `git -C PATH status/log/diff/worktree list`,
  and compound `&&`/`|` pipelines). An evaluation also asked whether Koinon defaults should
  include Python deny rules. Robert Capps stated (2026-12-04): “the python limit provided by
  the claude orchestrator may include prohibitions on python or other languages. this is a
  general rule for projects I develop, this may not be a general rule for all projects. be very
  careful adding these kinds of rules and permissions to the general project rules that are
  placed on projects using koinon in their development process.” The question was whether to
  offer default read-only allow rules and narrow search-flag deny bounds for Grok's
  `~/.grok/config.toml`; the options were merging the 22 allow and 6 narrow deny rules into
  `~/.grok/config.toml` with no language or tool prohibitions, dropping `rg` and `find` from
  defaults to avoid deny rules, or keeping launch-only `--allow` flags.
- **Decision:** Robert Capps's decision-board verdict was “Approved” (revision 1) on “Approve
  the 22 default allow rules and 6 search flag deny bounds for Grok's `config.toml`.” The
  approved scope is:
  1. `koinon install` and `koinon setup grok` offer to merge 22 allow rules
     (`GrokDefaultPermissions`) into `~/.grok/config.toml` (`[permission] allow`):
     `MCPTool(koinon__*)`, `Bash(koinon review-worktree *)`, `Bash(git worktree list*)`,
     `Bash(rg *)`, `Bash(grep *)`, `Bash(jq *)`, `Bash(true)`, `Bash(find *)`, `Bash(head *)`,
     `Bash(echo *)`, `Bash(git status*)`, `Bash(git log*)`, `Bash(git diff*)`,
     `Bash(git -C * status*)`, `Bash(git -C * log*)`, `Bash(git -C * diff*)`,
     `Bash(git -C * worktree list*)`, `Bash(gh pr view *)`, `Bash(gh pr list*)`,
     `Bash(gh pr checks *)`, `Bash(gh issue view *)`, and `Bash(gh issue list*)`, plus listed
     `#902` project check rules (`git worktree prune` stays out of installed defaults because
     it removes local worktree records).
  2. Pair `rg` and `find` with 6 narrow deny rules (`GrokDefaultDenyPermissions`) in
     `[permission] deny`: `Bash(rg *--pre*)`, `Bash(find *-exec*)`, `Bash(find *-ok*)`,
     `Bash(find *-delete*)`, `Bash(find *-fls*)`, and `Bash(find *-fprint*)`.
  3. Keep all existing user rules and comments intact (missing rules are appended in place
     without reserializing existing entries; non-plain `[permission]` tables or invalid TOML
     are refused unchanged). Add no language or tool prohibitions; those remain each project's
     own choice.
- **Native proof (2026-12-04, Linux, Grok Build `1.0.100`, isolated temp `GROK_HOME` + empty `HOME`):**
  `grok inspect` loaded all 28 default rules (22 allow, 6 deny) with 0 skipped. In headless
  single-turn runs, `echo ... && find ... | head ... && git -C . status --short && git -C . worktree list && git -C . log -n 1 --oneline && git -C . diff --stat`
  ran without a prompt, while write commands (`mv`, `rm`), `git worktree prune`, and compound
  mutable search flags (`echo hi && find sub -name sample.txt -delete`,
  `true && find sub -name sample.txt -exec rm {} +`,
  `true && rg --pre /bin/echo hello sub/sample.txt`) were blocked by permission policy before
  execution. Shell `for ... do ... done` loops still require approval in Grok Build 1.0.100.
- **Reason and scope:** Eliminates routine read-only permission prompts in Grok while narrow
  deny rules keep `rg` and `find` read-only in effect and installed defaults stay free of
  project-specific language or tool prohibitions. Scope is Grok (`~/.grok/config.toml`
  `[permission]`).
- **Review when:** a Grok build changes permission rule matching, or shell `for` loops can be
  covered safely without broad shell grants.
- **Update (2026-12-04, Robert Capps, terminal):** Robert Capps directed: “remove the deny
  rules.”
  - **Context:** Grok's documentation (`22-permissions-and-safety.md`, Bash Rules) states that
    when any `Bash` restriction (`deny` rule) is configured, commands that cannot be split into
    simple segments (`$(...)`, subshells, backticks, `&`, control flow) prompt as a single
    unit, even when read-only. In isolated Grok Build `1.0.100` tests (`GROK_HOME` + empty
    `HOME`, `--permission-mode dontAsk`, `use_leader = false`), adding `Bash(rg *--pre*)` to
    `[permission] deny` caused `echo $(echo ok)` to be blocked because it could not be checked
    against permission rules with command substitution. The same isolated tests confirmed that
    with an empty `config.toml`, Grok's built-in read-only list already runs `rg` and `grep`
    without prompting while blocking `rg --pre`.
  - **Decision (Robert Capps):** Remove all six `Bash` deny rules (`GrokDefaultDenyPermissions`)
    and all deny-list writes from `koinon install` and `koinon setup grok`.
  - **Follow-on allow-list narrowing (agents' design; keeping `find` out was approved at
    2026-12-04 19:06 UTC):** Leave `Bash(rg *)`, `Bash(grep *)`, and `Bash(find *)` out of
    `GrokDefaultPermissions` so defaults do not auto-approve `rg --pre` or `find -exec`/`-delete`
    without deny rules; Grok's built-in read-only list already covers `rg` and `grep` (excluding
    `--pre`), and Grok's daemon route or `auto` mode classifier handles `find`. Keep every other
    approved allow rule and keep existing user `allow`/`deny` rules and comments untouched.
- **Follow-up (read-only `koinon` CLI rules for Grok, #930):**
  - **Decided by:** Robert Capps.
  - **Date:** 2026-12-04 19:06:47 UTC (decision board, revision 2, approval with no note).
  - **Context:** A new Grok session stopped on permission prompts for `koinon guide --help`,
    `koinon whoami`, `koinon --help`, and `find`. Each managed pickup tells Grok to read
    `koinon guide` (#923), and the earlier `#930` allow list included only
    `Bash(koinon review-worktree *)`. The options were adding the three read-only `koinon`
    rules while keeping `find` on its prompt, or also adding `Bash(find *)`.
  - **Decision:** Add `Bash(koinon guide *)`, `Bash(koinon whoami)`, and `Bash(koinon --help)`
    to `GrokDefaultPermissions`. Keep `find` on its prompt because without `Bash` deny rules,
    `Bash(find *)` also allows `find -exec` and `find -delete`; Grok can use its built-in
    `Glob` tool and read-only `rg`.
  - **Native proof (2026-12-04, Linux, Grok Build `1.0.100`, isolated temp `GROK_HOME` + empty `HOME`, `use_leader = false`, `--permission-mode dontAsk`):**
    Before the addition, `ls` ran without prompting (built-in read-only), while
    `koinon guide --help`, `koinon whoami`, `koinon --help`, and `find . -maxdepth 1` were
    blocked. With the three rules added (24 rules loaded, 0 skipped), `koinon guide --help`,
    `koinon whoami`, and `koinon --help` all executed with zero permission denials while `find`
    kept its prompt.
  - **Reason and scope:** Allows new Grok sessions to read their installed guide and identity
    without blocking managed pickup, while keeping `find` out of installed defaults to avoid
    unbounded `-exec`/`-delete` grants. Scope is Grok (`~/.grok/config.toml` `[permission] allow`).

**Grok base allow rules for read-only web search and fetch (#933)**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-04 17:38:58 UTC (decision board, revision 1, “Approved”; [issue #933](https://github.com/rwcii/koinon/issues/933)).
- **Context:** A Grok research session stopped on a permission prompt for each web fetch
  (`Allow Fetch: URL`), requiring repeated approvals during a 20-minute pass. The
  `claude-public-website` session relayed Robert Capps's words on 2026-12-04: “relay this major
  permission issue to claude-koinon for inclusion in the grok base permissions.” Because the
  earlier 2026-12-04 17:17:36 UTC `#930` approval named an exact rule list with no web rule,
  the question was whether to confirm those words and add read-only web search and public-page
  web fetch to Grok's base allow rules. The options were adding `WebSearch` and `WebFetch` to
  the base allow rules, allowing only a fixed list of domains, or declining and keeping fetch
  prompts.
- **Decision:** Robert Capps confirmed his relayed direction on the decision board (“Approved”,
  revision 1) for “Add web search and web fetch of public pages to the grok base allow rules.”
  `koinon install` and `koinon setup grok` include `"WebSearch"` and `"WebFetch"` in
  `GrokDefaultPermissions` (`~/.grok/config.toml`, `[permission] allow`), merged with the
  existing `#930` rules without removing user rules or comments. No write, post, or
  command-execution rule is added.
- **Native proof (2026-12-04, Linux, Grok Build `1.0.100`, isolated temp `GROK_HOME` + empty `HOME`):**
  Grok Build `1.0.100`'s embedded permissions documentation recognizes `WebSearch` and
  `WebFetch` as tool names and states that a bare tool prefix without parentheses matches all
  invocations of that type. `grok inspect --json` loaded all 30 default rules (24 allow
  including `WebSearch` and `WebFetch`, 6 deny) with `0` skipped.
- **Reason and scope:** Removes repeated web-fetch permission prompts during Grok research
  while keeping installed defaults read-only (web search and fetch only read public pages and
  do not write files or run commands). A fetched page can contain text that tries to give
  instructions to the agent; that risk already exists when approving each fetch prompt. Scope
  is Grok (`~/.grok/config.toml` `[permission] allow`).
- **Review when:** a Grok build changes `WebSearch` or `WebFetch` rule syntax or matching.

**Claude and Grok rules match the commands that the guide gives (#961)**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-06 22:17:37 UTC (decision board, revision 1, “Approved”).
- **Context:** The guide and the coordinate skill tell agents to run `koinon monitor`, but
  Claude's defaults did not allow it. Claude's defaults allowed `koinon cycle-status`,
  `cycle-ready` and `cycle-pickup`, which the binary refuses for every family except DeepSeek
  (`cmd/koinon/main.go`). On 2026-12-06 a Grok session waited 9 hours at a prompt for one
  chained command: `cp -p` of its handoff from `_handoff/grok/` into `_handoff/FAMILY-ROLE/`,
  with `wc`, `git check-ignore` and `git status`. The copy exists only because the Grok
  handoff is written to `_handoff/grok/` while pickup reads `_handoff/FAMILY-ROLE/` (#923).
  Grok 1.0.104's built-in read-only list covers `git show`, `rev-parse`, `ls-tree`,
  `merge-base` and `check-ignore`, but not their `git -C PATH` forms or `sha256sum`. The
  options were the rule list below with no `cp` rule, or a `cp` allow rule with ask rules for
  `..`, absolute paths, `~` and `$`. Grok's `*` glob matches `..`, spaces and slashes, so a
  `cp` rule stays inside `_handoff/` only with ask or deny rules, and those bring back the
  prompt on every command that Grok cannot split (see the 2026-12-04 update above).
- **Decision:** Robert Capps's decision-board verdict was “Approved” (revision 1) on “Approve
  this rule list for chunk 02, with no cp rule.” The approved terms state:
  1. “Claude defaults: remove the 3 DeepSeek-only cycle rules; add koinon monitor. koinon
     sessions stays out; the guide says it asks first.”
  2. “Grok defaults: add `Bash(git -C * show*)`, `Bash(git -C * rev-parse*)`,
     `Bash(git -C * ls-tree*)`, `Bash(git -C * merge-base*)`, `Bash(git -C * check-ignore*)`
     and `Bash(sha256sum *)`. No deny or ask rules.”
  3. “No cp rule. Instead, the Grok handoff is written directly into the folder that pickup
     reads, so no copy is needed.” Sprint chunk 04 (Grok runs alone) does this.
  4. “sed -n stays out: a sed w command can write files, and a prefix rule cannot exclude it,
     as with rg --pre.”
- **Reason and scope:** “The rules must match what the guide tells agents to run (#961). The
  Grok stall was a copy that should not exist (#923), not missing read rules.” Scope is
  Claude's recommended rules and Grok's `~/.grok/config.toml` `[permission] allow`. Until
  chunk 04 lands, a Grok handoff copy still asks.
- **Review when:** a Grok build changes Bash rule matching, or the guide or a skill tells an
  agent to run another command.
- **Follow-up (`koinon verdict exec` for Grok and OpenCode, #966):**
  - **Decided by:** Robert Capps.
  - **Date:** 2026-12-06 (terminal).
  - **Context:** The guide tells every family to run an approved command with
    `koinon verdict exec --reference REF -- COMMAND` (PDR 005, Decision 3). Claude, Codex and
    agy defaults allowed it; Grok's and OpenCode's did not, so a Grok session stopped at a
    prompt on each approved command. The rules test of #961 found the gap. The options were
    adding the rule to both families or keeping the prompt.
  - **Decision:** Robert Capps directed: “Yes, … add it! This is a bug, a defect in your
    original config.” Grok's defaults add `Bash(koinon verdict exec *)`; OpenCode's bash
    allows add `koinon verdict exec *`.
  - **Reason and scope:** `koinon verdict exec` runs only a command that an approved card
    names and refuses any other (PDR 005, Decision 3), as for Claude, Codex and agy. Scope is
    Grok's `~/.grok/config.toml` `[permission] allow` and OpenCode's `permission.bash`.
- **Follow-up (`koinon fix-loop` kept out of Claude default Bash allow rules, #1043):**
  - **Decided by:** Robert Capps.
  - **Date:** 2026-12-14 05:00:29 UTC (decision board, revision 2, “Approved”).
  - **Context:** `#1043` PR 1 adds `koinon fix-loop` (CLI) and `fix_loop` (MCP tool). The
    options were keeping `fix-loop` out of `ClaudeCommands` in `internal/setup/permissions.go`
    or adding `Bash(koinon fix-loop record *)` and `Bash(koinon fix-loop status *)` while
    keeping `release` prompted.
  - **Decision:** Robert Capps answered “Approved” to: “Keep `fix-loop` out of `ClaudeCommands`
    in `internal/setup/permissions.go`; agents use the `fix_loop` MCP tool and Bash wildcard
    would auto-allow `release`.”
  - **Reason and scope:** Agents inspect fix-loop state through the read-only `fix_loop` MCP
    tool under the server rule, and explicit release is maintainer-authenticated via
    `POST /v1/maintainer/fix-loop-release` (2026-12-14 07:19:34 UTC follow-up; see WDR 003
    Decision 6), so `koinon fix-loop` needs no Claude default Bash allow rule. Scope is Claude's
    recommended default Bash rules (`ClaudeCommands` and `docs/PERMISSIONS.md`).
- **Follow-up (Chunk 02 preflight policy resolutions: review/check rules, bare `git diff --check`, Grok glob/`WebFetch` risk acceptance, attribution opt-in, and acceptance 3, #961, #930, #933, #937):**
  - **Decided by:** Robert Capps.
  - **Date:** 2026-12-07 03:56 UTC (decision board, revision 1, “Approved”).
  - **Context:** Preflight security, code, standards, and refusal lenses on Chunk 02 flagged
    (1) `Bash(git diff --check *)` (Claude) and `git diff --check *` (OpenCode) allowing
    `--output=PATH` overwrites, (2) Grok's `*` glob limitation (`-c core.fsmonitor=...`,
    `difftool`, `--output=PATH`) and bare `WebFetch` outgoing-URL exfiltration risk,
    (3) five added rules without a PDR 003 record (`Bash(git -C * ls-files*)` for Grok;
    `git status --ignored --short` for Claude, Codex, agy, and OpenCode; bare `git diff --check`
    for Claude and OpenCode; `koinon guide --agent codex` for Codex; and OpenCode project-check
    rules), (4) recording the `Attribution blocks` opt-in in WDR 003 and `source-review`, and
    (5) replacing the `"or the text says that it prompts"` prose loophole in sprint acceptance 3.
    The options were approving the recommendation below, or removing `git diff*`, `git log*`,
    `git -C * ...`, and `WebFetch` from Grok defaults (restoring routine prompts during reviews
    and research).
  - **Decision:** Robert Capps's decision-board verdict was “Approved” (revision 1) on
    “Approve the Chunk 02 preflight policy resolutions, drop the `git diff --check *` wildcards,
    record the rule/attribution decisions, and fix the 9 code/doc bugs in one commit.” The
    approved terms state:
    1. “Drop the trailing `*` on Claude (`Bash(git diff --check *)`) and OpenCode
       (`"git diff --check *"`) so only bare `git diff --check` is offered (prevents
       `--output=PATH` overwrites).”
    2. “Keep the previously approved Grok rule set (`#930`, `#933`, `#961`) plus
       `Bash(git -C * ls-files*)` and `"WebFetch"`/`"WebSearch"`, explicitly recording in
       PDR 003 Decision 4 that Grok's `*` glob limitation (`-c` / `difftool` / `--output`) and
       `WebFetch` outgoing-URL risk are accepted for opt-in Grok defaults because Grok has no
       regex rules.”
    3. “Approve and record in PDR 003 Decision 4 the remaining added rules:
       `git status --ignored --short` (Claude, Codex, agy, OpenCode), bare `git diff --check`
       (Claude, OpenCode), `koinon guide --agent codex` (Codex), and OpenCode project-check
       rules.”
    4. “Record your 2026-12-07 `Attribution blocks` opt-in decision (default `none`; enabled in
       `rwcii/koinon`) in WDR 003 Decision 3 and apply the same gate to
       `agents/skills/source-review/SKILL.md`.” (Recorded in WDR 003, Decision 3.)
    5. “Approve replacing the "or the text says that it prompts" loophole in sprint acceptance 3
       with explicit recorded maintainer exceptions.”
  - **Reason and scope:** Closes `--output=PATH` overwrites on Claude and OpenCode without
    breaking unattended Grok review and research workflows, records every added rule and known
    Grok glob/`WebFetch` limitation in PDR 003, and enforces explicit recorded exceptions in
    `TestGuideAndSkillCommandsMatchInstalledRules`. Scope is `internal/setup`, `docs/PERMISSIONS.md`,
    `docs/sprints/2026-12-06-unattended-agents/`, and (for item 4) WDR 003 and the review skills.
  - **Review when:** Grok adds regex or anchored permission rules, or domain-scoped `WebFetch`
    (native verification of shell output redirection under `Bash(echo *)`, `Bash(head *)`, and
    `Bash(jq *)` is tracked in #968).
- **Follow-up (Chunk 02 polish: Grok user-wide disclosure, `notAgentRun` coordinator/runner exemptions, and `#937` advisory plan notes):**
  - **Decided by:** Robert Capps.
  - **Date:** 2026-12-07 05:21 UTC (decision board, revision 1, “Approved”).
  - **Context:** Preflight `security` and `standards` lenses flagged three documentation/record
    gaps: (1) surfacing Grok's accepted user-wide `*` glob and `WebFetch` limitations in the
    terminal offer, `docs/PERMISSIONS.md`, and `docs/INSTALL.md`; (2) recording why
    coordinator/runner commands (`preflight`, `claude`, `codex`, `grok`, `agy`, `opencode`,
    `deepseek`) stay out of ordinary agent default rules (`notAgentRun` in
    `internal/setup/command_rules_test.go`); and (3) recording `#937`'s advisory
    `permissions_missing`/`permission_notes` design (keeping `current: true` because the person
    may have declined the rules). The options on the table were making one targeted polish commit
    and rerunning preflight for a 5/5 green receipt, or freezing at `8a26b118`, triaging the
    three findings as follow-ups, and accepting a failing head-bound preflight receipt unless
    preflight reran or was bypassed.
  - **Decision:** Robert Capps's decision-board verdict was “Approved” (revision 1) on
    “Approve one targeted polish commit on fix/961-guide-rules-cleanup for the 3 new Medium
    findings and rerun preflight once for a 5/5 green receipt.” The approved terms state:
    1. “Add a concise user-wide glob/`WebFetch` limitation disclosure to the Grok terminal offer
       (`internal/setup/permissions.go`), `docs/PERMISSIONS.md`, and `docs/INSTALL.md`.”
    2. “Record in PDR 003 Decision 4 (and cite in `command_rules_test.go`) that
       coordinator/runner commands (`preflight`, `claude`, `codex`, `grok`, `agy`, `opencode`,
       `deepseek`) stay out of ordinary agent default rules (`notAgentRun`).”
    3. “Record `#937`'s advisory `permissions_missing`/`permission_notes` (`current: true`)
       design in PDR 003 Decision 4 and update `definition-of-done.md:74-77` to match.”
  - **Reason and scope:** Makes Grok's user-wide opt-in disclosure visible at the prompt and
    records both `notAgentRun` and `#937`'s advisory plan contract in PDR 003. Scope is
    `internal/setup`, `internal/install/plan.go`, `docs/PERMISSIONS.md`, `docs/INSTALL.md`,
    and `docs/sprints/2026-12-06-unattended-agents/definition-of-done.md`.
- **Follow-up (guide section commands, #915):**
  - **Decided by:** Robert Capps.
  - **Date:** 2026-12-09 08:08:37 UTC (decision board, Approved).
  - **Context:** `koinon guide --agent FAMILY` prints a short core. Other topics use
    `--section NAME`. The core tells a session to run
    `koinon guide --agent FAMILY --section family` at startup. The offered Antigravity
    list had `command(koinon guide --agent agy)` and the managed-cycle literal, and did
    not name the other sections. OpenCode's exact keys did not include a `--section` key
    except managed-cycle. DeepSeek has no allow file. The options were to record the
    three rules below, to leave the section commands unallowed, or to replace the
    OpenCode glob with one exact key for each section name.
  - **Decision:** Robert Capps approved: "Approve these three guide-section rules and
    record them in PDR 003, Decision 4." The approved recommendation says: "It records
    the Antigravity regex for `koinon guide --agent agy --section` and the closed list of
    section names, the OpenCode allow key `koinon guide --agent opencode --section *`,
    and the DeepSeek manual list of `koinon guide --agent deepseek --section NAME` for
    each section name." Antigravity's install list adds
    `command(regex:^koinon\x20guide\x20--agent\x20agy\x20--section\x20(tools|decisions|participants|naming|agents|monitors|team|computers|skills|family|review-checkouts|managed-cycle)$)`.
    OpenCode's bash allows add `koinon guide --agent opencode --section *`. DeepSeek has
    no allow file; the family section lists each command for the person to approve. The
    section names are `tools`, `decisions`, `participants`, `naming`, `agents`,
    `monitors`, `team`, `computers`, `skills`, `family`, `review-checkouts` and
    `managed-cycle`. The approved recommendation says: "The OpenCode key is wider than
    the Antigravity list, because OpenCode matches a glob and not a closed name list. A
    later change can tighten that glob. That gap stays until then."
  - **Reason and scope:** The core tells each session to run the family section command.
    A setup with no broader `koinon` prefix receives the Antigravity regex. An existing
    literal prefix with the same leading words covers that regex, as it covers the other
    Antigravity regex grants. The OpenCode glob stays wider than the closed list until
    OpenCode can use one. Scope is the Antigravity allow list, the OpenCode bash allows,
    and the DeepSeek family-section text.
  - **Review when:** OpenCode can match a closed list of section names, or the section list
    changes.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Fresh approval per step | Ask the maintainer before each install, restart or test step | Blocks work the maintainer already assigned |
| Self-installing runtime | The daemon installs or repairs services on its own | A message would change the host without anyone running a command |
| Git rules alone (#846) | Offer the review rules and leave out project checks | Keeps the prompts for Go checks |
| Broad Go grants (#846) | Offer `command(go)` and `command(gofmt)` | Applies to Go commands beyond the project checks |
| Repair the full Git set now (#846) | Keep the path-taking review commands and run another review | Two rounds found further risks in the user-wide path rules |
| Defer all of #846 | Ship the release without the agy checks | Keeps the prompts for all of the checks |
| Managed IDs with raw Git prompts (#853) | Keep prompting for the raw Git review forms | The #853 acceptance tests require the listed forms to be refused without a prompt |
| Global raw Git denial (#853) | Deny the forms in ordinary Antigravity settings | Blocks legitimate author Git work across projects |
| Anchored raw Git deny regex (#853) | Use one `command(regex:...)` entry with an optional `-C DIR` prefix | Antigravity 1.5.22 did not apply the deny entry |
| Directory-specific `git -C` prefixes (#853) | Put each checkout directory before the command in its deny rule | Review checkout directories vary |
| A temporary directory per family (#836) | Each skill picks its own checkout path | The checkouts were left behind and filled the temporary directory |
| Raw `git worktree remove --force` (#836) | Force-remove every review checkout | Deletes ignored content, and a harness check refuses the variable form of `rm` |
| Automatic cleanup for ordinary merges (#927) | Run the managed branch deletion command during closeout for ordinary merges | Leaves automatic cleanup after squash merges open |
| Remove #836 from the bundle (#927) | Keep the existing closeout procedure | Delays review checkout and scratch cleanup |
| Daemon release timer (#782) | Have the daemon poll GitHub or Homebrew on a timer | Adds outbound network traffic and an external dependency to the loopback daemon |
| `koinon status` only (#782) | Omit the dashboard notice | Missed when watching only the dashboard |
| Dashboard runs planner (#782) | Invoke `install.PlanSteps` on dashboard reads for the exact step | A page read can execute the service manager or agent CLIs |
| Exact per-line rules (#877) | Offer fixed literal commands from check facts | Avoids a new grammar, but ad hoc `-run` and package choices still prompt |
| Keep Decision 4 as is (#877) | Leave the 2026-12-01 rule unchanged | Keeps agy waiting at a prompt on every focused check |
| Linked-worktree root heuristic (#877) | Infer the main checkout from `--git-common-dir` and check facts when setup runs in a linked worktree | Cannot distinguish an in-place main checkout from a separate `metadata/.git` directory that also holds check facts |
| Separate main-checkout configuration (#877) | Add a configuration path to record the main checkout for linked worktrees | Adds more design and configuration surface when running setup from the main checkout already suffices |
| Broader Claude and Codex Go prefixes (#896) | Offer `Bash(go test *)`, `Bash(go vet *)`, `Bash(gofmt -l *)` for Claude and `prefix_rule(pattern=["go", "test"])`, `["go", "vet"]`, `["gofmt", "-l"]` for Codex | Allows `-exec`, `-toolexec`, `gofmt -w` after `-l`, and external packages |
| Antigravity documentation only (#896) | Defer Claude and Codex Go rules and ship only the Antigravity multi-line script documentation | Leaves Claude and Codex prompting on full-suite Go checks |
| Plain Grok `Bash` prefix (#902) | Offer `Bash(go test ./...)` and `Bash(gofmt -l .)` as written | Grok Build 1.0.100 matches a trailing argument, including `gofmt -l . extra` |
| No Grok check rule (#902) | Leave every Go check on the permission prompt | A full-suite check waits for an answer in the pane |
| Design an exact Codex check command before v0.13.8 (#896) | Build a non-prefix wrapper or exact Codex rule before releasing v0.13.8 | Delays the release bundle for new design and native proof |
| Keep the `#782` scope (#936) | Continue showing any recognized Koinon binary on another known path whose SHA-256 differs | Leaves an unclearable notice whenever an older install remains on another known path |
| Show other paths when version is not lower (#936) | Hide strictly older versions on other paths while keeping unknown versions visible | Keeps the same unclearable-notice defect for unversioned old builds |
| Drop `rg` and `find` from Grok defaults (#930) | Omit `rg` and `find` allow rules so no deny rules are needed | Initially rejected for keeping search prompts; later adopted by the 2026-12-04 Update when Grok deny rules were removed |
| Keep launch-only `--allow` flags for Grok (#930) | Write no `~/.grok/config.toml` permission rules | Leaves routine read-only commands prompting in Grok sessions |
| Allow only some domains for Grok web fetch (#933) | Restrict `WebFetch` in defaults to a fixed domain list | Keeps a smaller scope, but each new research topic needs new domains and new prompts |
| Decline Grok web search and fetch defaults (#933) | Leave `WebSearch` and `WebFetch` out of `GrokDefaultPermissions` | Grok keeps prompting on every web fetch during research |
| Leave the section commands unallowed (#915) | Add no Antigravity, OpenCode or DeepSeek section rule | OpenCode and DeepSeek would have no grant for the section commands. A setup with no broader `koinon` prefix would not receive the Antigravity regex. An existing `command(koinon guide --agent agy)` already covers that regex |
| One exact OpenCode key per section (#915) | Replace `koinon guide --agent opencode --section *` with one allow key for each section name | The approved rule keeps OpenCode's glob. A later change can tighten it to the closed list |
| Claude Bash rules for `fix-loop record`/`status` (#1043) | Add `Bash(koinon fix-loop record *)` and `Bash(koinon fix-loop status *)` to `ClaudeCommands` while keeping `release` prompted | Claude already has the `fix_loop` MCP tool, so adding default Bash allow rules widens shell permissions unnecessarily |

### Rationale

1. Every service change comes from a command whose report a person can read.
2. Repeated questions stall the assigned work.

### User Impact

Nothing on the host changes until someone runs a Koinon command. An agent assigned an install or
upgrade task carries it out and reports the result.

---

## 6. Decision 5: A launcher records the CLI it finds on PATH

### Decision

Decided: when `launchers.json` has no CLI path for the family, `koinon <family>` finds the
family's CLI on PATH, records its absolute path in `launchers.json`, reports the path it chose
and starts the agent. Later launches use the recorded path; `--cli` still overrides it.

Implemented: `launchCLI` in `internal/launcher` searches `PATH` only when there is no `--cli`
and the family has no entry or an empty entry. It reads the file again under
`launchers.lock` and uses an entry recorded meanwhile instead of replacing it. When the CLI is
not on `PATH`, the launch stops and names `koinon setup <family>` or `--cli`, as before. An
invalid file or a relative or missing recorded path still refuses and is not changed.

**Provenance:** The recorded-path-only launcher shipped in PR #186 (merge commit e2bc2f3); no
reason recorded.
Robert Capps, 2026-10-12: "b, next item", choosing the PATH lookup that records and reports the
path over the recorded-path-only launcher ([#306 comment 6119328447](https://github.com/rwcii/koinon/issues/306#issuecomment-6119328447)).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Recorded path only (previous behavior) | Stop and ask for `koinon setup` when no path is recorded | Adds a step before the first launch |
| Search PATH on every launch | Resolve the CLI anew each time | A change to PATH or an upgrade could start a different program than the one recorded |

### Rationale

1. The first launch works without an extra step.
2. The printed path shows which program ran, and later launches use that same path.

### User Impact

`koinon codex` works on a machine where only the Codex CLI is installed and prints the path it
recorded.

---

## 7. Decision 6: After install and upgrade, Koinon says clearly what the person must do

### Decision

Decided: the text that Homebrew shows after `brew install koinon` and `brew upgrade koinon`
clearly says what the person must do. When steps remain, it starts with an action line, then
gives each command on its own line, in order, and says what `koinon install` does. When no
step remains, it says that no action is required. A change to this text keeps it clear.

Decided: an install never appears to succeed when Koinon does not work. Without a user
service manager, the install starts the daemon itself and names the task that remains: start
it again after a restart.

Implemented: the `caveats` method of the formula that `scripts/homebrew-formula.sh` writes. The
action line reads "ACTION REQUIRED: to finish the Koinon installation, run these commands, in
order:". The commands come from `koinon install --plan`, or are the fixed steps when the plan
cannot check everything. A current installation shows "The Koinon installation is current. No
action is required." `TestHomebrewFormula` in `internal/contributor` keeps this text.

Implemented: when no user service manager answers, `startAgent` in `internal/install` starts
`koinon serve` in its own session, with its output in `daemon.log` in the state directory,
and waits until a daemon of its version answers. An older daemon exits for its new binary
first; the install sends it no signal, because a manager that the install cannot reach may run
it. The report says `"service": "background"`, and `restart_step`, also
printed on the terminal, says to run `koinon install` again after a restart or after `brew
upgrade koinon`. A daemon that does not start or answer fails the install with
`daemon_not_started`. Without a manager, `koinon install --plan` names `koinon install` when no
daemon of its version answers, and the uninstall stops a daemon that still answers after the
managed services are gone. `TestBackgroundInstall`, `TestBackgroundStart`, `TestPlanSteps` and
`TestUninstallStopsBackgroundDaemon` cover these outcomes.

Implemented: the network dashboard questions of a first `koinon install` at a terminal
(DASHBOARD-LAN-624, part 2, in ADR 001 Decision 2) end with what the person must know: the
URL and the certificate's SHA-256 fingerprint, with the instruction to compare it once in the
browser, or the code and step that remain. A network address without a maintainer secret gets
the offer to set or generate one; a generated secret is shown once on the terminal. After a
secret set there, the install restarts the daemon once and reports the status after that
restart, never the status from before it: a failed restart is `dashboard_restart_failed` with
its step, and the install fails with `daemon_restart_failed`. The tests in
`internal/install/dashboard_questions_test.go` cover these outcomes.

**Provenance:** #551 replaced the fixed steps with the plan's commands under the heading "The
steps that this installation needs:", without the sentence that said what `koinon install`
does. On a new Linux machine, v0.9.2 showed `koinon install` with no instruction to run it.
Robert Capps, 2026-11-05: "the brew installer no longer prompts the user to run 'koinon install'
a user would never know they need to run that command." and "post install/upgrade needs to
CLEARLY identify what the user needs to do.  this content keeps getting replaced without any
request to do so" (#618).
On a Linux container without a systemd user manager, `koinon install --port 47687` reported
`"ok": true` with `"service": "manual_required"`, and `koinon dashboard` then found no daemon.
Robert Capps, 2026-11-05: "this needs to be part of the installer, or raise a post install task
for the user.  it can't appear to succeed and then not work." (#619). Asked whether the install
should start the daemon in the background and report the step after a restart, in place of a
failed install that names a command to run in a session that stays open, the maintainer
answered "yes".

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Plan commands under a heading (previous behavior) | "The steps that this installation needs:" and the commands | It does not tell the person to run them; the maintainer found it unclear |
| Report `manual_required` with `"ok": true` (previous behavior) | The install succeeds and the report holds the start command | The install appears to succeed and Koinon does not work |
| Fail the install with the start command | The person starts `koinon serve` in a session that stays open | A step that the installer can take itself |

### Rationale

1. A person who has just run `brew install` does not know that Koinon needs more steps.
2. The action line comes first, so the person sees what to do before the upgrade notes.
3. The installer takes the step that it can take; the person gets only the step that it cannot.

### User Impact

After `brew install koinon` on a new machine, the person reads that they must run
`koinon install`, and what it does. On a host without a user service manager, `koinon install`
starts the daemon and says to run it again after a restart.

---

## 8. Decision 7: Setup turns off each family's official feedback survey

### Decision

**Maintainer direction (Robert Capps, 2026-12-10, terminal, tracked in #1011):**
- **Context:** Unattended agents stall in live CLI panes when an interactive quality/feedback
  survey prompt appears; the options were turning those prompts off in `koinon setup` or leaving
  users to configure each CLI manually.
- **Decision:** "`I note that agents get stuck when there's a survey prompt. we need to turn
  these off in the koinon setup.`"
- **Reason and scope:** Keep unattended agents from stalling on interactive survey prompts in
  their CLI panes; applies to `koinon setup`.

**Uninstall handling (Robert Capps, 2026-12-11, decision board):**
- **Context:** Tracking ownership and restoring prior survey values on `koinon uninstall`
  required a multi-root private state-file and rollback state machine that caused repeated
  edge-case bugs. The options were to remove that machinery and leave the opt-outs in place
  (matching `autoCompactWindow`, #911), keep the machinery, or defer #1011 past `v0.13.12`.
- **Verdict:** "approved" on revision 2.
- **Decision:** Remove the ownership-record and uninstall-restoration machinery.
  `koinon uninstall` leaves `CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY="1"` and
  `showFeedbackSurvey=false` in place.
- **Reason and scope:** Avoids ongoing state-machine complexity for two opt-out keys.
  Applies to the Claude Code and Antigravity CLI feedback survey opt-outs.

**Agents' design (implementing the direction and answering Decision 4's review condition for a
new setup part added in a later release):**
- Scope of opt-outs: supported agent families that publish a dedicated official session-survey
  opt-out (Claude Code, Antigravity CLI). Families without a dedicated session-survey opt-out
  (Grok, Codex, OpenCode, DeepSeek) are left unchanged.
- `koinon setup` writes the official opt-out for Claude Code and Antigravity CLI (when the
  `antigravity-cli` directory exists, matching the status-line directory check), keeping every
  other setting in the file. Any non-opt-out value (including an explicit "on" value or wrong
  scalar type) is overwritten to the opt-out; a survey write error is recorded in the setup
  report's note rather than aborting the rest of setup or install.
- `koinon install` completes the opt-out for already-configured Claude and agy families that
  the install does not explicitly set up (`CompleteSurveyOptOut`), without changing a declined
  or edited status line.
- `koinon install --plan` emits reason `survey_opt_out_needed` when a configured Claude or agy
  family's opt-out is not set (using `koinon setup FAMILY --binary ...` when the status line is
  not declined, or `koinon install` when the status line is `declined` so the declined status
  line is not re-enabled; skipped for `agy` when the config directory is absent). When the
  status-line check still succeeds (for example a declined status line or a non-object Claude
  `env`), an unreadable survey setting is reported in advisory `survey_notes` without blocking
  the plan; when the shared settings file itself cannot be read for an active status line, the
  status-line check still stops the plan with `agent_unreadable` (Decision 4).
- `koinon doctor` reports every family's opt-out state (`opt_out_set`, `opt_out_needed`,
  `no_opt_out`, or `error` in JSON; `set`, `not set`, `not available`, or `error` in text) and
  does not fail because an opt-out is absent. For Antigravity, an absent CLI settings directory
  reports `no_opt_out` (#1019).

The audit on 2026-12-10 and 2026-12-11 found these official settings:

| Family | What setup writes | Source |
| ------ | ----------------- | ------ |
| Claude Code | `CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY` set to `"1"` in the `env` object of `settings.json` (`CLAUDE_CONFIG_DIR`, else `~/.claude`) | [Environment variables](https://code.claude.com/docs/en/env-vars) and [data usage](https://code.claude.com/docs/en/data-usage). The variable disables the "How is Claude doing?" session-quality survey. `feedbackSurveyRate` is a separate rate; setup does not change it. |
| Antigravity CLI | `showFeedbackSurvey` set to false in `settings.json` (`AgySettings`, else beside `AgyRoot`, else `~/.gemini/antigravity-cli/settings.json`) | [CLI settings](https://antigravity.google/docs/cli/settings/). The key "Displays periodic quality feedback surveys upon active task completions." The documented default is true. |
| Grok | nothing | Grok's configuration reference (`26-config-reference.md`) and [feedback.rs](https://github.com/xai-org/grok-build/blob/main/crates/codegen/xai-grok-shell/src/extensions/feedback.rs) document `[features] feedback` (`GROK_FEEDBACK_ENABLED`) as the general switch gating manual `/feedback` submissions and `send_feedback`, not an unsolicited session-survey opt-out. Setup leaves `config.toml` unchanged. |
| Codex | nothing | [Environment variables](https://developers.openai.com/codex/environment-variables) lists `CODEX_NON_INTERACTIVE` for the installer, not a session survey. `approval_policy` in `config.toml` is command approval, not a feedback survey. |
| OpenCode | nothing | The OpenCode config reference (`opencode.json`, `cli.json`, and environment variables such as `OPENCODE_DISABLE_PROJECT_CONFIG`) has no survey or feedback-prompt key. |
| DeepSeek | nothing | No published survey opt-out. Setup still changes nothing for DeepSeek. |

### Alternatives Considered (Agents' design)

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC` | Claude's broader traffic switch | It also disables auto-updates, `/feedback`, and release notes |
| `DISABLE_FEEDBACK_COMMAND` | Disables Claude's `/feedback`, `/bug`, and `/share` | It does not turn off the session-quality survey |
| `IS_DEMO=1` for Antigravity | Hides the survey in a demo session | It also hides account information |
| `[features] feedback = false` for Grok | Grok's general feedback switch | Disables manual `/feedback` and `send_feedback` rather than a documented unsolicited survey prompt |
| Disable Grok telemetry | A different Grok switch | The direction is the feedback survey, not telemetry |
| Invent a setting for Codex, OpenCode, or DeepSeek | Write a key those products do not document | It would not turn a prompt off |

### Rationale

1. An interactive survey in the CLI pane stops an agent that is waiting for a normal prompt.
2. Setup writes the dedicated official opt-out and keeps the person's other settings.
3. A family with no dedicated session-survey opt-out is reported and left unchanged.

### User Impact

After `koinon setup` or `koinon install`, Claude Code and Antigravity have their official
feedback surveys turned off (including already-configured families upgraded via `koinon install`).
`koinon doctor` lists each family's opt-out as `set`, `not set`, `not available`, or `error`
(`opt_out_set`, `opt_out_needed`, `no_opt_out`, `error` in JSON). `koinon uninstall` leaves the
opt-out in place, matching `autoCompactWindow` (#911).

---

## Statements this record does not adopt

| Inventory row | Statement (short) | Where it appears | Why not adopted |
| ------------- | ----------------- | ---------------- | --------------- |
| C052 | Agents never run `--system` or `sudo` on the maintainer's machine | AGENTS.md (Installation, upgrade and security); docs/INSTALL.md (System mode on macOS); docs/sprints/2026-10-11-macos-system-service/decision.md (Sudo boundary) | No maintainer words found; #283 and its comments were checked. Its only source is a sentence in the plan approved at Gate B, and that approval covers the plan, not each sentence. It bans an operation the maintainer may assign; the host's sudo policy and the native permission settings already govern each privileged step. Robert Capps, 2026-10-12: "a, next item", removing the sentence ([#306 comment 6119281303](https://github.com/rwcii/koinon/issues/306#issuecomment-6119281303)); the step 2 wording pull request removes it from AGENTS.md and docs/INSTALL.md. |

---

## Conclusion

Koinon currently installs into the user's own service manager, offers a macOS LaunchDaemon
through an explicit `--system` install, keeps state through install operations and outages, and
changes the host through its own commands. A launcher records the CLI it finds on PATH, the
text after install and upgrade clearly says what the person must do, an install without a
service manager starts the daemon itself, setup turns off each family's official feedback
survey, and agents can
run `--system` or `sudo`, as the maintainer decided. The macOS system mode traces to
the approval of a plan; the rest is shipped behavior the maintainer has not yet decided.

---

## Document History

| Date       | Change           |
| ---------- | ---------------- |
| 2026-10-12 | Initial creation |
| 2026-10-12 | Recorded the maintainer's decisions on the launcher PATH lookup and the `--system`/`sudo` sentence (#306) |
| 2026-10-12 | Decision 5 implemented: the launcher records the CLI it finds on PATH (#306) |
| 2026-10-25 | Decisions 1, 3 and 4: removed the unsourced sudo workaround, state-reset and authorization text (#487) |
| 2026-11-05 | Decision 6: the maintainer's decisions on the post-install and post-upgrade instructions, implemented (#618, #619) |
| 2026-11-05 | Decision 4: the Claude permission rules decision (CLI-RULES-550), moved into this record (#623) |
| 2026-11-06 | Decisions 4 and 6: the network dashboard questions of `koinon install` (#624, part 2) |
| 2026-11-06 | Decision 4: install completes the status line of an older setup, and an empty earlier entry keeps agy's default line (AGY-STATUSLINE-631, #631) |
| 2026-12-01 | Decision 4: record the agy review approval, its narrowing, and the exact check forms (#846, #853) |
| 2026-12-02 | Decision 4: use workspace-bound review IDs and a private opt-in Antigravity rule set (#853) |
| 2026-12-02 | Decision 4: replace the Antigravity review-session deny regex with six command prefixes (#853) |
| 2026-12-02 | Decision 4: document managed Git configuration isolation and separate the Antigravity implementation design from the approvals (#853) |
| 2026-12-02 | Decision 4: label the Git isolation and skill scope bullets as the authors' implementation design (#853) |
| 2026-12-02 | Decision 4: specify the check facts selector and distinguish bare and commit-range Git checks (#856) |
| 2026-12-02 | Decision 4: clarify the Antigravity review-skill scope and the remaining non-Antigravity cleanup work (#890) |
| 2026-12-02 | Decision 4: record Robert Capps's approval of local binary-vs-daemon update notices in `koinon status` and the dashboard, and on-request `koinon version --check` (#782) |
| 2026-12-02 | Decision 4: record Robert Capps's approval of one grammar-bounded agy rule for focused `go test` and `go vet` checks with `-C` inside the project's main checkout (#877) |
| 2026-12-03 | Decision 4: record Robert Capps's approval to offer the `#877` focused Go check rule from the main checkout only and record the Linux Antigravity CLI 1.5.22 native proof (#877) |
| 2026-12-03 | Decision 4: record exact check-fact Go and `gofmt` rules for Claude and Codex and Antigravity standalone-command guidance (#896) |
| 2026-12-03 | Decision 4: offer Grok the four exact check-fact commands as whole-command launch rules (#902) |
| 2026-12-03 | Decision 4: defer Codex `go test` and `go vet` prefix rules due to trailing Go flags, retain `gofmt -l .` for Codex, quote Robert Capps's `#902` direction, and support single-quoted `#877` main checkout roots (#896, #902, #877) |
| 2026-12-03 | Decision 4: every family removes its review checkout with `koinon review-worktree`, and install offers that cleanup (#836) |
| 2026-12-04 | Decision 4: offer managed deletion of a single merged local branch for every family and keep checkouts when the macOS live-use probe reports an error (#836) |
| 2026-12-04 | Decision 4: record the approved deferral of automatic closeout branch deletion to #927 and record the #836 ignored-content instructions (comment 7246216794) as agents' design posted under the maintainer's login |
| 2026-12-04 | Decision 4: offer `gh run rerun` and `gh run view` allow rules for Claude and Codex (#876) |
| 2026-12-04 | Decision 4: record Robert Capps's approval of Codex `koinon check-run` rules for `go test` and `go vet`, end both `#896` Codex deferrals, and retain the direct `gofmt -l .` offer (#903) |
| 2026-12-04 | Decision 4: record guarded `$CODEX_HOME/hooks.json` refusals (`settings_symlink`, `settings_unsafe`, `settings_conflict`, #904, agents' design) and add the decision-board source on `#927` |
| 2026-12-04 | Decision 4: record Robert Capps's approval of the 22 default read-only allow rules and 6 search-flag deny bounds for Grok's `config.toml` (#930) |
| 2026-12-04 | Decision 4: record Robert Capps's approval adding read-only `WebSearch` and `WebFetch` to Grok's default allow rules (#933) |
| 2026-12-04 | Decision 4: record Robert Capps's direction to remove Grok's default `Bash` deny rules, and the follow-on agents' design dropping `Bash(rg *)`, `Bash(grep *)`, and `Bash(find *)` from defaults (#930) |
| 2026-12-04 | Decision 4: record Robert Capps's approval adding `Bash(koinon guide *)`, `Bash(koinon whoami)`, and `Bash(koinon --help)` to Grok's default allow rules while keeping `find` on its prompt (#930) |
| 2026-12-05 | Decision 4: the Linux live-use check includes the executable and mapped files, and a disjoint macOS can't-stat warning includes its indented continuation lines (#938, #939) |
| 2026-12-05 | Decision 4: an ignored can't-stat warning drops only `Output information may be incomplete.` and `assuming "dev=HEX" from mount table`; a blank line or any other line stays an error (#938) |
| 2026-12-05 | Decision 4: record Robert Capps's approval to narrow the `#782` dashboard local-binary notice on other known paths to strictly higher versions while keeping the own-path digest check (#936) |
| 2026-12-06 | Decision 4: record Robert Capps's approval of the chunk 02 rule list: Claude adds `koinon monitor` and drops the DeepSeek-only cycle rules; Grok adds read-only `git -C` forms and `sha256sum`; no `cp` rule (#961) |
| 2026-12-06 | Decision 4: record Robert Capps's direction to add `koinon verdict exec` to the Grok and OpenCode default rules (#966) |
| 2026-12-07 | Decision 4: record Robert Capps's approval dropping `git diff --check *` wildcards on Claude/OpenCode, recording the added review/check rules, and accepting Grok's `*` glob and `WebFetch` outgoing-URL limitations for opt-in defaults (#961, #930, #933, #937); amend earlier Grok launch-line and `git worktree prune` notes to match `~/.grok/config.toml` defaults |
| 2026-12-07 | Decision 4: record Robert Capps's approval adding user-wide Grok glob/`WebFetch` disclosure, recording `notAgentRun` coordinator/runner exemptions, and recording `#937`'s advisory `permissions_missing`/`permission_notes` (`current: true`) plan design (#961, #937) |
| 2026-12-09 | Decision 4: record Robert Capps's approval of the guide section rules: an Antigravity regex for the closed section-name list, the OpenCode allow key `koinon guide --agent opencode --section *`, and the DeepSeek manual list of each section command (#915) |
| 2026-12-11 | Decision 7: record the official feedback survey opt-outs and the maintainer's "approved" verdict on revision 2 leaving the opt-outs in place on uninstall (#1011) |
| 2026-12-14 | Decision 4: record Robert Capps's approval keeping `koinon fix-loop` out of Claude's default Bash allow rules (`ClaudeCommands` / `docs/PERMISSIONS.md`) because agents use the `fix_loop` MCP tool and a wildcard Bash rule would auto-allow `release` (#1043) |
| 2026-12-30 | Decision 4 records question-hook repair with declined status lines and advisory plan notes (#963). |
