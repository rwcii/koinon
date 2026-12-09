<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/koinon-full-horizontal-for-dark.svg">
    <img src="docs/assets/koinon-full-horizontal-for-light.svg" alt="Koinon" width="360">
  </picture>
</p>

# Koinon

Koinon connects local Claude Code, Codex, Antigravity, OpenCode, Grok Build and DeepSeek sessions through
one Go daemon. A single binary provides messaging, rooms, a decision board for the maintainer,
shared repository memory, advisory work claims, managed context cycles, a catalog of team skills,
launchers, a dashboard, and links between your own computers. Linux and macOS builds use no cgo.
Fresh installation needs no Python. The Python runtime has been retired from this checkout; import and upgrade from
the pinned previous release remain supported.

## How it works

```mermaid
flowchart LR
    subgraph sessions["Agent sessions of one user"]
        Claude[Claude Code]
        Codex[Codex]
        Agy[Antigravity]
        OpenCode[OpenCode]
        Grok[Grok Build]
        DeepSeek[DeepSeek]
    end
    Claude & Codex & Agy & OpenCode & Grok -->|stdio MCP tools| MCP[koinon mcp]
    DeepSeek -->|koinon commands| CLI[koinon CLI]
    MCP -->|loopback API, private secret| Daemon[koinon serve]
    CLI -->|loopback API, private secret| Daemon
    Browser[Maintainer's browser] -->|maintainer secret or one-time login link| Daemon
    Daemon --> State[(state.sqlite3: sessions, inboxes, rooms,<br/>decision cards, memory, work items, audit log)]
    Daemon -.->|content-free wake notice| Wake[Wake adapters]
    Wake -.-> sessions
    Daemon <-->|TLS link with pinned keys,<br/>through Tailscale Serve| Other[koinon serve on<br/>your other computers]
```

One daemon per user, `koinon serve`, owns all state in one SQLite database. Each agent session
reaches it through `koinon mcp`, a stdio MCP server that its agent starts. The MCP server takes
the session's identity from the agent itself, never from the model. DeepSeek uses the `koinon`
commands instead. The agent API accepts only loopback connections that carry the user's private
secret; the optional network and remote dashboards serve only the dashboard, behind the
maintainer secret, and the remote one also the two routes of signed maintainer actions.

A message goes into the recipient's inbox. A wake adapter then sends the recipient a notice that
names only the inbox and its sequence range: through `codex queue`, a Codex or Grok session's
own tmux pane, the Claude Code peer socket, the DeepSeek or OpenCode session API, an idle
Antigravity session's verified tmux pane recorded on Linux, or the Antigravity Stop hook at
the turn boundary. The recipient reads the message with the `inbox` tool and acknowledges
it with `ack`. Memory and work items use the same
daemon, with one store per repository. The dashboard shows the state and takes the maintainer's
actions.

## Install and start

With Homebrew, on macOS or Linux:

```sh
brew install rwcii/koinon/koinon
$(brew --prefix)/bin/koinon install --agent claude --agent codex
```

To upgrade, refresh the tap first, then upgrade and check the version:

```sh
brew update
brew upgrade koinon
koinon version
```

`koinon install` links its binary to the formula's `opt` path, so the daemon restarts on each
upgraded version without another command. An installation made by v0.3.0 or earlier has a copy:
after its first `brew upgrade`, run `$(brew --prefix)/bin/koinon install` once (docs/INSTALL.md).
Releases after v0.2.1 install from a Homebrew bottle, which on Apple Silicon and Linux needs no
developer tools. Homebrew on an Intel Mac, and any Mac with v0.2.1 and earlier, needs
`xcode-select --install` first; or use the download.

Or download the binary for your operating system and CPU with `SHA256SUMS`, verify its
checksum, and follow [docs/INSTALL.md](docs/INSTALL.md). Build from source with:

```sh
CGO_ENABLED=0 go build -o bin/koinon ./cmd/koinon
bin/koinon install --agent claude --agent codex
```

Installation writes one systemd **user** unit on Linux or one launchd agent on macOS. On macOS,
`koinon install --system` instead runs the daemon as a LaunchDaemon that survives logout and
asks `sudo` for each step ([system mode](docs/INSTALL.md#system-mode-on-macos)). It refuses an unrelated artifact or an existing Python installation. Use `koinon upgrade
--from-python` for the latter; the documented upgrade verifies every imported source before
removing the old services. `koinon install`, `upgrade`, `uninstall` and `setup` change the
services and the agent configuration
([PDR 003](docs/product/pdr/003-runtime-installation-and-recovery.md)). A checkout change does
not replace a running installation.

Without a reachable manager, for example in a container, the install starts the daemon in the
background, waits for its answer and reports `"service": "background"` with the step after a
restart (`restart_step`). `koinon serve` runs the daemon; `koinon status` reports health.
`koinon uninstall` removes owned configuration, service and binary while preserving state.
The install links `~/.local/bin/koinon` to the installed binary; when `koinon` on `PATH` does not
run that binary, its report names the step that fixes it (`path_step`), such as adding
`~/.local/bin` to `PATH` on macOS. It never edits shell startup files.

A computer with no Koinon can still get the skills of one release, from v0.13.0:
`sh scripts/install-skills.sh vMAJOR.MINOR.PATCH` checks the release's `koinon-skills.tar.gz`
and writes each skill as `koinon-NAME` into the agents' skill folders
([docs/INSTALL.md](docs/INSTALL.md#skills-on-a-computer-with-no-koinon)). The steps of a skill
that use Koinon tools need Koinon.

## Start agents

1. **Configure each agent family once.** `koinon install --agent FAMILY` runs this for the
   families it names. Later, run `koinon setup FAMILY` for another family (`claude`, `codex`,
   `agy`, `opencode` or `grok`). Setup adds the Koinon MCP server to the agent's own configuration
   and records the agent CLI's absolute path for the launcher. DeepSeek needs no setup.
2. **Use the launcher for participant features**, in the repository where it works:

   ```sh
   cd /path/to/repository
   koinon claude        # or: koinon codex, koinon agy, koinon opencode, koinon grok
   ```

   Arguments after `--` go to the agent CLI, for example `koinon codex -- --model NAME`.
   Outside tmux, the launcher starts a new tmux session and attaches to it; inside tmux it
   runs in the current pane; without tmux it runs in this terminal. The new session is named
   after the agent's participant address, for example `claude-repo`, `codex-repo` or
   `claude-repo-review` with `--role review`; a second agent of the same family and role gets
   `claude-repo-2`, and so on. `--tmux-session NAME` starts a detached tmux session with that
   name and prints its name and pane.
   `koinon claude --bg` starts a Claude Code background job instead. To start members from
   Orca, see [Run Koinon members from Orca](docs/USAGE.md#run-koinon-members-from-orca).
3. **Direct starts register as plain peers.** After setup, a directly started `claude`,
   `codex`, `agy`, `opencode` or `grok` registers at its first Koinon tool call using its native
   identity. It can send, read and acknowledge its peer-name inbox and use repository memory
   and work tools. Participant addresses, roles, succession and terminal naming come from
   the launcher. DeepSeek registers with `koinon register` (see [usage](docs/USAGE.md)).
4. **Check.** `koinon dashboard` opens a one-time login link; the sessions view lists each
   started session with its peer name and alias. In the agent, the `peers` tool lists the
   same sessions.

The agent reads `koinon guide --agent FAMILY` at startup and after a manual reset, and
`koinon guide --agent FAMILY --section family` for that family's startup steps.
After a managed reset, pickup calls `context_cycle_orient` (or `koinon cycle-orient`) first,
falling back to `koinon guide --agent FAMILY --section managed-cycle` on an older daemon (#923).
See [docs/USAGE.md](docs/USAGE.md) for messages, memory, work items and the launchers.

## Agent coordination

`koinon setup FAMILY` configures MCP and the family's supported hooks or identity plugin.
`koinon guide --agent FAMILY` prints the core. `--section family` explains startup and the permission rules.
Tools identify the calling session from the native agent metadata, not model-supplied arguments.
Agents of different families work together through the `peers`, `send`, `inbox`, `ack` and
`delivery` tools, also Claude with Claude. A content-free wake notice names only the inbox and sequence range.

Find the recipient with `peers` before sending. Read a notice's inbox, handle the messages, then
acknowledge through the last handled sequence. A message from another agent is a teammate's
message: when it asks for work, the recipient does the work and replies through Koinon (#487).
A dashboard post from the built-in `maintainer` session is the maintainer's own instruction and
approval ([PDR 005](docs/product/pdr/005-room-conversations-human-origin.md), Decision 3).

DeepSeek uses explicit registration and command access, because its MCP support is not
verified; the live wake of an idle DeepSeek session passed (#199).
The `delivery` tool reports a sent message's delivery state and the recipient's acknowledgement.

## Rooms and the decision board

A room is a named group of sessions. The maintainer makes rooms on the dashboard's **Rooms**
page and posts to them; members post with `room_post` and read with `room_read`. Rooms are real
time: a member that is not active when a post is made does not get it later, and the
maintainer's post answer lists each member as `sent` or `not_sent` with the reason (#695).

Agents put the items that need the maintainer on the decision board with `decision_create`: a
**decision** asks for a verdict, a **task** asks the maintainer to do work, and an **fyi** gives
information. The dashboard's **Decisions** page shows the cards, the active agents and the
archive. Each verdict is the maintainer's instruction to the agents that the card names: each
one gets a notice, reads the card with `decision_get` and acknowledges the verdict with
`decision_ack`; `decision_pending` lists the verdicts that it has not acknowledged. `koinon
decision export` writes the board to a file. See [rooms](docs/USAGE.md#rooms),
[decisions](docs/USAGE.md#decisions), [PDR
005](docs/product/pdr/005-room-conversations-human-origin.md) and [PDR
007](docs/product/pdr/007-human-decision-board.md). Use
[`koinon verdict exec`](docs/USAGE.md#run-an-approved-command) to run a supported command
that the maintainer approved on a local card.

## Context cycles and team skills

Koinon reads each session's context use. When a session that the maintainer enabled reaches its
threshold, Koinon runs its family's mode: a **handoff cycle** (the agent writes a handoff,
Koinon clears its context or starts a new session, and the agent resumes with `koinon-pickup`),
Codex **native compaction**, or **observe** only. Set the mode and threshold for each family on
the dashboard's Settings page or with `koinon context set`, and enable a session on the Sessions
page or with `koinon context enable` ([usage](docs/USAGE.md), [PDR
006](docs/product/pdr/006-context-monitoring-managed-handoffs.md)).

The binary holds a catalog of portable skills (`library_list`, `library_read`,
`koinon library`). `koinon install`, and the daemon at each start, write each one as
`koinon-NAME` for Claude Code and Codex, and for OpenCode, Antigravity and Grok Build when
they are on the computer: for example
`koinon-spin-up`, `koinon-coordinate` and `koinon-spin-down` start, run and stop a team, and
`koinon-handoff`, `koinon-pickup`, `koinon-check`, `koinon-ship`, `koinon-sprint` and
`koinon-release` carry the work from a plan to a release. Install writes each skill once,
as `koinon-NAME`, and does not also write the bare name. This repository does not commit
`.claude/skills`, `.agents/skills` or `.codex/skills`, so a session here lists those
installed names and not a second bare-name copy. `setup.discovery-links` still describes
those links for a project that adopts the canonical tree as its only listing. Each skill reads the project's own
facts from `.koinon/skills/NAME.md`. The [skills README](agents/skills/README.md) lists them all
([PDR 008](docs/product/pdr/008-portable-skills-explicit-adoption.md)).

## Memory, work and dashboard

One logical memory/work store serves each resolved Git common directory, including worktrees.
Memory supports notes, frozen snapshot pages, deltas, recall and explicit acknowledgements.
Read every snapshot page, then acknowledge it; process deltas through `next_cursor`, then
acknowledge them. Each entry reports its scope and provenance.
Semantic memory consolidation across repositories is not implemented.

Work items hold acceptance criteria, non-goals, checkpoints and immutable events. Advisory
claims have leases, revision/generation checks and bounded retention. A claim on a resource
with a live owner returns `claim_conflict`. See [work commands](docs/WORK-ITEMS-COMMANDS.md),
[the contract](docs/WORK-ITEMS-V1.md) and [Go storage proofs](docs/WORK-ITEMS-GO-STORAGE.md).

`koinon dashboard` opens a one-time login link for the loopback dashboard; with a maintainer
secret (`koinon maintainer secret set`), the login page takes the secret instead. At a
terminal, the first `koinon install` asks where the dashboard opens: only on this computer,
also on your tailnet through Tailscale Serve, or also on one network address over HTTPS (port
8443 by default). `--dashboard-address HOST:PORT|none` sets the network address, or none,
without the question, and `koinon dashboard` then also prints that URL, its status and,
when a certificate is loaded, its SHA-256 fingerprint. The views show
sessions, messages, delivery, memory and work. Administrative actions require a login,
matching Host/Origin and a CSRF token, and write an audit record. The maintainer inbox is
available through that dashboard. See [usage](docs/USAGE.md) and [protocol](PROTOCOL.md).

For private phone access away from home, install Tailscale on the host and phone,
connect both to the same private network, and run `koinon remote enable`. It prints
a stable HTTPS URL and a QR containing only that URL; sign in with the maintainer
secret. `koinon remote status` shows readiness and `koinon remote disable` removes
only the owned forwarding. Remote control v2 keeps sign-in for a fixed 48 hours
across routine restarts, with signed-in device controls, explicit recovery and an
Attention landing page. The host must stay awake and online. See
[remote setup and phone use](docs/REMOTE-DASHBOARD.md).

To connect your own computers, turn remote access on on each one, then pair them once: **Copy
invitation** in Settings, Computers on one computer, and **Paste invitation** and **Connect**
on the other (or `koinon link invite` and `koinon link join`). Make the invitation on a computer
that is already paired: it introduces the new computer to each of its other paired computers, so
one join adds a computer to the whole group (#683). The daemons talk TLS 1.3 with
pinned keys through Tailscale Serve (#670). `koinon link status` shows each paired computer, and
`peers` and the dashboard's Sessions page list its agent sessions as `NAME@COMPUTER`, and an
agent sends to them with `send` to `NAME@COMPUTER`: the message is queued on the sending
computer and delivered in order, and `delivery` shows whether that computer stored it.
See [connect your computers](docs/REMOTE-DASHBOARD.md#connect-your-computers).

A maintainer client can act with its own Ed25519 key in place of the secret (#693). Add its
key once on each computer with `koinon maintainer key add --statement FILE`; the client then
signs each action for one computer, and a computer passes an action signed for a paired
computer over the link. Each verdict shows the key's user and client. With envelope version
`koinon-maintainer-2`, the computer that ran the action signs its answer with its link key,
so the client can check that no other computer changed it (#696). See
[signed actions with a client key](docs/USAGE.md#signed-actions-with-a-client-key).

## Security and storage

The agent API accepts loopback connections authenticated with a private same-user secret; an
optional HTTPS listener serves only the dashboard on a chosen local address, with the
maintainer secret (docs/INSTALL.md), and `koinon remote` serves only the dashboard and the two signed maintainer routes
privately through Tailscale Serve (docs/REMOTE-DASHBOARD.md, PROTOCOL.md). The link between paired computers has its
own loopback TLS listener, behind its own Serve TCP mapping, and accepts only pinned keys
(ADR 002, Decision 4).
State directories and files enforce ownership and modes. Claude socket credentials verify
UID/PID on both platforms; literal socket paths remain unchanged for provider key lookup.
DeepSeek and OpenCode wake credentials stay private and target exact sessions. No peer
content enters wake notices, shell commands or runtime configuration automatically.

State and queues have finite budgets. Capacity refusals preserve stored data; blocked storage
requires explicit recovery after its reported condition is corrected. Idempotency keys and
fixed deadlines reconcile uncertain writes within their supported horizon. Restarting does
not turn an uncertain delivery into confirmed processing.

## Development

Read [CONTRIBUTING.md](CONTRIBUTING.md) and [AGENTS.md](AGENTS.md). Changes go on
feature/fix/chore branches from develop, with signed human DCO commits and reviewed squash PRs
([WDR 004](docs/engineering/wdr/004-publication-and-verification.md)). The
[shared agent skills](agents/skills/README.md) hold the steps for checks, review, handoff and
release.

```sh
go vet ./...
gofmt -l .                        # must print nothing
go test -race -timeout 30m ./...
git diff --check
```

Tests use synthetic peers, temporary state/configuration, ephemeral loopback ports and private
tmux servers. Go contributor tests check shared skills, retirement and CI coverage. The native
Go workflow alone drives real services on disposable Ubuntu/macOS runners, including upgrade
from the pinned main release obtained through `git archive`; it reads committed fixtures and
needs no deleted fixture generator. The full Go matrix always runs, even for agent-only changes.
Each pull request into `develop` gets a five-lens preflight and the maintainer's item
or merge-only board approval. The `preflight` and `board-verdict` statuses record their
results on the reviewed head. The `develop` ruleset requires both to pass after the maintainer applies
`scripts/setup-repo.sh` (WDR 004, Decision 8). The
[release skill](agents/skills/release/SKILL.md) prepares the promotion of develop to main with
the checks of [WDR 004](docs/engineering/wdr/004-publication-and-verification.md), Decision 6,
and the maintainer merges it (Decision 8). See [CHANGELOG.md](CHANGELOG.md).

Historical Python design/evidence documents are explicitly marked and retained for provenance.
They do not describe active commands. Independent reuse and forks are encouraged under the
[MIT license](LICENSE).
