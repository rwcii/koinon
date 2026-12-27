---
adr: "001"
title: "Native Identity and Local Runtime Trust"
status: draft
created: "2026-10-12"
updated: "2026-12-22"
parent_adr: ""
authors:
  - "Robert Capps"
reviewers: []
supersedes: ""
superseded_by: ""
related: []
tags:
  - architecture
  - security
  - auth
  - api
  - integration
  - persistence
---

# ADR 001: Native Identity and Local Runtime Trust

**Date:** 2026-10-12
**Status:** Draft
**Authors:** Robert Capps

---

## Executive Summary

Koinon is one daemon per user that carries messages, memory and work items between that user's
agent sessions. This record describes how the Go runtime currently decides who a caller is and
whom it trusts. Identity comes from each agent's own per-call metadata. The agent API serves only
loopback callers that hold a private same-user secret, and keeps all state in one store. Wake
notices carry no peer text, and provider socket paths stay literal. The dashboard has its own
browser login and request checks. The upgrade from the Python runtime runs that runtime's own
uninstaller.

This draft records shipped behavior and marks the decisions that have a maintainer source. The private Tailscale Serve dashboard
surface, accepted by Robert Capps on 2026-11-12 (#645), is recorded in [ADR 002](002-private-remote-dashboard-transport.md);
it retains the loopback agent API boundary and the existing LAN dashboard. Its Decision 4 adds
a second loopback listener for the link between the maintainer's Koinon computers (#670).

---

## Table of Contents

1. Problem Context
2. Decision 1: Identity from native per-call metadata
3. Decision 2: Same-user loopback daemon with one private store
4. Decision 3: Content-free wakes and literal provider socket paths
5. Decision 4: Dashboard login and request checks
6. Decision 5: Upgrade through the previous release's uninstaller
7. Statements this record does not adopt
8. Conclusion
9. Document History

---

## 1. Problem Context

### The Problem

The Python runtime spoke over Unix sockets, which sandboxed Codex could not reach. The Go runtime
replaced it with one daemon per user, reached through `koinon mcp` and the `koinon` commands. It
has to know which session calls when a model can write any argument, who may reach the daemon,
what a peer's message may cause, how a browser reaches it, and how a Python installation moves
over. The answers were spread across AGENTS.md, sprint plans, README.md and PROTOCOL.md, partly
as blanket statements with no reason.

### Requirements

1. A tool call is attributed to the session that made it, not to a session the model names.
2. Only the user's own processes on the same host reach the daemon.
3. A peer's message reaches the recipient through its inbox, where the recipient reads and
   acknowledges it.
4. The dashboard can act as the maintainer without letting another web origin act through it.
5. An upgrade, a refusal or a failed write keeps stored data.

### Scope

Covers caller identity, the daemon's trust boundary and store, wake content, dashboard checks
and the Python upgrade. Registration rules are PDR 001, wake delivery and terminal input PDR 002,
installation and recovery PDR 003.

Inventory rows: C006, C007, C044, C047, C053, C058, C063, C064, C065, C066, C067, C068.

---

## 2. Decision 1: Identity from native per-call metadata

### Decision

Koinon takes the calling session from the agent's own source: Codex `_meta.threadId`
(client named `codex…`), Antigravity `_meta["antigravity.google/conversation_id"]`, Claude
`CLAUDE_CODE_SESSION_ID` in the MCP server's environment (client `claude-code`), the
OpenCode plugin's `koinon_session` argument (client `opencode` only), or Grok's classic
`GROK_SESSION_ID` in the MCP server's environment (client `grok-shell-koinon` with an
inspectable parent process). For Grok unified mode (client `Cursor`), Koinon identifies a
host through a routing argument, or resolves the marked parent from its own live registry
row. Koinon pins the nearest evidenced host and reads its owned
`active_sessions.json` on each call. The native `--session-id` supplies the ID when the
registry is absent. A call whose arguments
hold `caller`, `family`, `id`, `as`, `session` or `session_id` is refused with
`identity_unavailable`. DeepSeek uses the `koinon` commands with `--as`.

On that identity, a caller reads and acknowledges only its own inbox and the participant inbox it
holds. An acknowledgement only moves forward, and a memory snapshot is acknowledged only after
every page was issued.

Koinon also reads native status metadata, read-only, where the agent publishes it: the session's
own Codex rollout file under `CODEX_HOME/sessions` (model, context window, token counts, task
start and end, only when its first record names the session; no conversation text is kept), Claude
Code's registry record for its parent process, OpenCode's status endpoint and the Antigravity
Stop hook. To detect sub-agents without reading conversation text (PDR 001, Decision 2),
`koinon mcp` also opens two host SQLite databases read-only (`mode=ro`) after verifying with
`platform.OpenOwned` (`O_NOFOLLOW`, regular file owned by the current user):
`$HOME/.gemini/antigravity-cli/conversation_summaries.db` (reading only
`conversation_summaries.parent_conversation_id`, `conversation_summaries.nesting_depth`, and
`conversation_parents.parent_id`; #934) and `$XDG_DATA_HOME/opencode/opencode.db` (default
`$HOME/.local/share/opencode/opencode.db`, reading only `session.parent_id`; #935).
`koinon codex` starts Codex with `--no-daemon` and passes its launch variables through
`-c` overrides for that launch, so the launched CLI hosts its own MCP servers in its pane. The
user's shared Codex app-server and its configuration file stay as they are.

**Provenance:** Shipped in PR #186 (merge commit e2bc2f3); inbox acknowledgement in PR #184
(11fdabf); memory acknowledgement in PR #188 (3cbe830); rollout reading in PR #193 (a19bc2b);
`--no-daemon` in PR #263 (fec77b1). No maintainer decision found. Before #487 this decision
said "Koinon does not use, stop or change the user's shared Codex app-server or its
configuration file", and Requirement 3 said "A peer's message reaches the recipient as data; it
does not run or configure anything." #487 restated both as what the code does. The #487
review listed three limits and proposed to keep them; the question was whether to keep them or
to remove them too. Robert Capps, 2026-10-25: "remove all limit text.  remove all of the caveats,
controls, etc.  the agents have their own built in safeties, they do not need you adding more
complications." ([#487 comment 6401405382](https://github.com/rwcii/koinon/issues/487#issuecomment-6401405382)).
Reason: limit text with no source makes agents of different families refuse each other's work.
Scope: agent-facing text, skills, setup blocks and the docs and records that restate them. The #487 audit listed the code
refusals for a separate decision (#493).

`identity_unavailable`: Robert Capps, 2026-10-26, on decision board item 493-1, which asked
whether to keep or remove the refusal of a Koinon MCP tool call whose arguments contain
`caller`, `family`, `id`, `as`, `session` or `session_id` (`internal/mcp/identity.go`):
approved (493-1), with the note "keep it"
([#493 comment 6406425541](https://github.com/rwcii/koinon/issues/493#issuecomment-6406425541)).
The card's recommendation and reason: "Keep it. It sends each message, claim and cycle to the
session that made the call, and it stops no work." Without the refusal, a call could name an
identity, and an agent could read another session's inbox or send as that session. Scope: this refusal; the code does not
change. The Grok leader-mode refusal is PDR 001 (Decision 1).

**Grok and Claude caller identity across executable renames (#1117).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-22 (terminal direction and 17:42:29 UTC decision board approval).
- **Context:** Grok's updated `agent-host-2.0.25-linux-x86_64` could no longer call Koinon's
  MCP tools. The choices were adding the new filename to the allowlist or using the
  agents' native evidence across executable renames.
- **Decision:** Robert said, “We cannot build these brittle controls. They cause
  operational failures when a lab changes the binary name of their agent. We don't need
  to be this strict.” He approved the recommendation to “Remove brittle binary/script-name
  gates in `internal/mcp/identity.go`, `internal/core/cycle_grok.go`, and
  `internal/platform/agents.go`” and “Identify Grok and Claude via MCP `clientInfo.name`,
  Grok env/flags, Koinon `launches`, or `active_sessions.json` without filename allowlists
  (keep forged-caller-arg and `agent leader` refusals).”
- **Reason and scope:** Agent releases can rename the executable or helper without
  changing the session identity they provide. The approved work covers Grok and Claude
  caller identity and removes the executable-name condition from Grok cycle foreground proof.
- **Agents' design:** A routing argument is needed to follow an ancestor. A transport
  with only the app marker resolves through its own matching registry row. This keeps
  an inherited marker from binding the transport to an enclosing session. A `--grok-host-server` reference to
  `/proc/PID/exe` binds the lookup to that PID within the process walk, so an outer
  Grok's registry row cannot override an inner routed host. Koinon pins the immediate parent at
  initialization and the nearest host when it is identified. It reads the
  live session on each call, and retries discovery if the registry was not ready.
  An existing registry remains authoritative over the launch-time session argument.
  The daemon uses a Koinon launch record during registration to bind the identified
  session to its native host and pane. A launch alone identifies the original launch,
  so it cannot supply the current caller after the same process starts a new session.
  The Grok cycle keeps its pinned foreground and screen checks when registry evidence
  is missing or ambiguous. A verified registry session that differs from the cycle's
  expected session refuses the key. A new session can take over the same process
  before its pane redraws, so the previous session's visible text alone cannot
  authorize input. The input sequence checks for a change of
  executable after its first read so an exec between keys cannot redirect input.
  Pane guards also recognize a live Grok PID in its owned registry.

**Follow-up for nested Grok startup (#1117).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-22 18:30:50 UTC (decision board, revision 2, “Approved”).
- **Context:** Review found that a renamed inner Grok can be skipped while its registry
  entry is being written. The lookup could then pin the outer session. The options were
  to retain the released identity behavior or limit discovery to the nearest host and
  verified relays.
- **Decision:** Robert approved the recommendation to “Keep the caller unresolved until
  evidence identifies the nearest native host. Do not use the outer host when a nearer
  process could be the caller.” It also says to “Recover the daemon pair only from a
  verified process and preserve positive host pins through replacement.”
- **Reason and scope:** The same user's nested Grok processes can each have their own
  messages and work. A late registry entry must bind calls to the inner session once
  native evidence appears. This applies to #1117 in Unreleased.
- **Agents' design:** The process walk stops at an unresolved candidate unless a verified
  routing argument identifies it as a relay or the parent routes to an explicit PID in
  the same ancestry. Command names do not select or exclude a host.
  Before the host resolves, Koinon can read the daemon pair from the pinned routed parent.
  If startup had no supplied pair, a late verified host can supply it before its first call.
  On binary replacement, the recovered pair is retained and missing saved host evidence leaves
  a newly verified pin intact.
  The existing pane checks may still recognize legacy agent commands to exclude a known
  intervening agent from somebody else's pane.

**Session evidence for the unified Grok and Cursor binary (#1117).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-22 18:46:56 UTC (feedback) and 18:47:53 UTC (decision board,
  revision 2, “Approved”).
- **Context:** Robert said, “Grok and Cursor are one and the same. Grok CLI isn't a
  thing anymore. They merged them into one binary.” The choices were to require a
  routing argument in every case or to accept direct evidence of the transport's
  own live session as an alternative.
- **Decision:** Robert approved the recommendation to “Use a verified routing argument
  to follow an ancestor route. For a marker-only transport, use its own matching
  active-session registry row. Never infer the session of an outer host from the app
  marker.” It also says to “Verify the process start and preserve the session and
  daemon binding through binary replacement. Keep the leader and forged-field refusals.”
- **Reason and scope:** Processes using the same binary and MCP client name can own
  different sessions. An app marker can be passed through a shell and survive exec.
  Its own registry row can identify a live host, while an ancestor's row belongs
  to that ancestor. The same-user loopback daemon and private state remain the trust
  boundary.
- **Agents' design:** Ancestor traversal stops at an unresolved process unless it has
  an explicit relay argument or the native route names the host PID. An older supervisor
  that provides neither signal is unresolved unless a PID route covers it. In classic
  mode, the leader check looks through shell wrappers and stops at a direct terminal
  even when a leader is farther up the process tree.

**Overlapping sessions in one Grok process (#1117).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-22 19:16:48 UTC (decision board, revision 1, “Approved”).
- **Context:** During a session change, the owned registry can show two live sessions
  for a renamed Grok process. Treating the overlap as missing evidence allowed
  Koinon to walk past the process and use an outer session. The choices were to keep
  the released behavior and defer the change or separate process and session proof.
- **Decision:** Robert approved the recommendation to “Separate proof that a registry row
  belongs to a live PID from proof of one current session ID. Stop at that PID and leave the
  caller unresolved while multiple IDs match.” It also says to “Use verified PID evidence
  in nested-host guards.”
- **Reason and scope:** The outer session cannot identify the current session of a
  nearer process. This applies to unified caller lookup and pane guards in #1117.

**Verified Grok host during MCP replacement (#1117).**

- **Decided by:** Robert Capps.
- **Date:** 2026-12-22 19:50:57 UTC (decision board, revision 1, “Approved”).
- **Context:** A replacement starts renewing immediately. The verified host's
  registry row can be temporarily missing while both pinned processes stay alive.
  The choices were to preserve the verified binding for renewal or to leave the
  branch unpublished.
- **Decision:** Robert approved the recommendation to “Use the saved unified host
  for renewal and environment lookups when both saved process starts still match.
  Preserve leader refusal and require a unique current provider session for MCP
  tools. Align the pane guard's handling of relative GROK_HOME with caller discovery.”
- **Reason and scope:** Renewal needs the existing host and launch before the
  first tool call. A saved process binding can provide those host facts during MCP
  replacement while current-session proof still governs Grok tool calls.

**Grok 2.0.15+ unified (`agent-host`) native identity and stripped-environment recovery (#1002 — agents' design).**

This subsection records the original #1002 design. The #1117 decisions above supersede
its filename conditions, host discovery, pin timing, and daemon-pair recovery.

- **Status and source:** Proposed (draft ADR; agents' design for field bug `#1002` under ADR 001
  Requirement 1 and WDR 001 Decision 2; ships with `#1002` before a separate record-confirmation
  verdict and stays open to the Review-when condition below).
- **Context:** Field bug `#1002` (observed 2026-12-09 against Grok Build 2.0.15 `[unified]` /
  `agent-host` under Koinon `v0.13.10`): `koinon mcp` is spawned by `xai-grok-agent-host.cjs`
  (with `--grok-host-server`, `--hosted-mcp-routing`, or
  `GROK_AGENT_HOST_HOST_APP_NAME=grok-build-tui`, optionally under a
  `grok-agent-host-supervisor` process under `grok`), initializes MCP with
  `clientInfo.name = "Cursor"`, does not set `GROK_SESSION_ID`, and strips `KOINON_*`, `TMUX`,
  `TMUX_PANE`, and `GROK_HOME`, returning `identity_unavailable` on every MCP call. Question:
  how should `koinon mcp` identify unified Grok sessions without weakening ADR 001 Requirement 1?
  Options considered were trusting `clientInfo.name = "Cursor"` on its own (rejected: any Cursor
  process could impersonate Grok) or verifying the `agent-host` and Grok terminal ancestry,
  pinning the host and parent process start times, and resolving the session ID from
  owner-checked `active_sessions.json` (or `--session-id` when that file is absent).
- **Decision:** Accept `clientInfo.name = "Cursor"` as Grok only when the direct parent is
  `xai-grok-agent-host.cjs` (with `--grok-host-server`, `--hosted-mcp-routing`, or
  `GROK_AGENT_HOST_HOST_APP_NAME=grok-build-tui`) and walking at most four ancestors (bounded
  against process-table cycles) through optional `grok-agent-host-supervisor` processes
  (matching executable basename `grok-agent-host-supervisor` or any argument containing
  `grok-agent-host-supervisor`) reaches a `platform.GrokExecutable` process (still refusing
  `agent leader` with `grok_leader_mode`, PDR 001 Decision 1). Pin both the Grok host's and
  `agent-host` parent's `platform.ProcessStart` at `initialize` (carrying both across binary
  replacement in `resumeState`) and refuse `grokSessionID` and `hostEnv` if `ProcessStart`
  fails or changes (preventing PID-reuse impersonation under ADR 001 Requirement 1). Before
  `initialize`, `koinon mcp` uses that same verified ancestry to recover `KOINON_STATE_DIR` and
  `KOINON_DAEMON_ADDRESS` as a pair from the same ancestor into the process environment
  (unsetting any pre-existing `KOINON_DAEMON_ADDRESS` if the ancestor sets only
  `KOINON_STATE_DIR`), keeping `core.DaemonAddress`'s state-directory pairing check and
  recorded-port following (#549). Once `initialize` confirms `clientInfo.name = "Cursor"` under
  verified `agent-host`/Grok ancestry (`grokUnified`), `koinon mcp` ignores any `GROK_SESSION_ID`
  in its environment (which in unified mode could only have been inherited from an outer session)
  and resolves the session ID from owner-checked (`platform.OpenOwned`, capped at 1 MiB to bound
  memory) `active_sessions.json` under `GROK_HOME` (or `$HOME/.grok`) — matching `pid` and
  requiring any non-null `pid_start` to parse as an integer matching the pinned host's
  `platform.ProcessStart`. When `active_sessions.json` exists, unreadable files, `ProcessStart`
  errors, missing PID rows, mismatched/non-integer `pid_start` values, and ambiguous multi-ID
  matches all refuse with `identity_unavailable` as a technical invariant under ADR 001
  Requirement 1 rather than falling back to launch-time `--session-id` (which could attribute
  calls to a stale pre-`/clear` session). Only when `active_sessions.json` does not exist (or
  neither `GROK_HOME` nor `HOME` yields an absolute directory) does it fall back to the Grok
  ancestor's `--session-id` argument. It also recovers stripped `KOINON_LAUNCH_ID`, `GROK_HOME`,
  `TMUX`, and `TMUX_PANE` from the `agent-host` or Grok ancestor and proves the tmux pane against
  the Grok host PID.
- **Reason and scope:** Restores MCP caller identity, launch registration, and tmux pane
  attribution for Grok 2.0.15+ unified `agent-host` sessions without weakening ADR 001
  Requirement 1 for plain `Cursor` clients, PID reuse, or `grok agent leader`. Covers `Cursor`
  clients under verified `xai-grok-agent-host.cjs` + Grok terminal hosts on Linux (`active_sessions.json`
  array schema and `/proc/<pid>/stat` field-22 `pid_start` checked live on Linux Grok 1.0.106 on
  2026-12-09) and provisionally on Grok 2.0.15 / macOS; does not cover plain `Cursor` clients,
  non-Grok hosts, or leader mode. Live verification on a Grok 2.0.15 unified host and macOS
  `pid_start` units is named in `#1002` (assigned to `agy-koinon`, WDR 006 Decision 3).
  Implementation files: `internal/mcp/identity.go`,
  `internal/mcp/server.go`, `internal/mcp/replace.go`, `internal/mcp/tools.go`,
  `internal/mcp/observe.go`, `internal/mcp/terminal_name.go`, `internal/mcp/grok_unified_test.go`,
  `cmd/koinon/main.go`, `cmd/koinon/main_test.go`, `internal/setup/guide.go`, `docs/INSTALL.md`,
  `PROTOCOL.md`, `CHANGELOG.md`, PDR 001 Decision 2, and ADR 001 Decision 1.
- **Review when:** Live verification on a Grok 2.0.15 unified host (and macOS `pid_start` units)
  shows different `agent-host` flags/ancestry or a macOS `pid_start` unit that differs from
  `platform.ProcessStart` (microseconds since epoch).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Caller in arguments | The model passes `caller` on each call | A model can name any session and read or acknowledge its inbox |
| Environment of the MCP server | Read identity from the server's variables | One server can serve several sessions; Codex removes variables from MCP servers |
| Shared Codex app-server | Let launched Codex join the user's daemon | Its MCP servers lose `TMUX` and the launch ID and report the daemon's pane |
| Edit `config.toml` | Write `--no-daemon` or the variable list into the Codex configuration | Changes every Codex session of the user, not only launched ones |
| Trust `Cursor` client name alone (#1002) | Accept `clientInfo.name = "Cursor"` as Grok without checking `agent-host` and Grok ancestry | Any plain Cursor process could impersonate a Grok session |

### Rationale

1. Each family already sends a session ID that the model cannot set.
2. Inboxes, memory cursors and work claims are keyed by that identity; a wrong one would act on
   another session's state.
3. Model, context and activity are useful only when they come from the agent itself.
4. Trade-off: the command path takes `--as`, so any process of the user that holds the secret
   can act as any session there (Decision 2).

---

## 3. Decision 2: Same-user loopback daemon with one private store

### Decision

Koinon currently runs one daemon per user. Its agent API listens on literal loopback addresses
(`127.0.0.1`, `[::1]`). An optional separate HTTPS listener serves only the dashboard on a
chosen address of this host (DASHBOARD-LAN-624, below). Every agent API request needs a bearer
256-bit secret from the state directory, and a request with an `Origin` header or a non-loopback
`Host` is refused. The state directory is mode 0700 and owned by the user; state files are opened
without following links, mode 0600 and owner-checked. macOS system mode runs the same daemon as
the user through the plist's `UserName`.

All state is one SQLite database in that directory, with one memory and work store per Git
common directory, so worktrees share their repository's store. The daemon holds an exclusive
lock on `daemon.lock`; a second daemon on the same directory exits. A capacity or validation
refusal changes nothing. A failed log proof blocks writes with `storage_blocked`, reads continue,
and `koinon recover` clears it. Upgrade and uninstall keep the state. Runtime data stays there;
the repository holds code and synthetic fixtures, and `koinon mcp` does not log a secret, session
ID or message body.

**Provenance:** Shipped in PR #180 (d7a7901) and PR #188 (3cbe830); lock exit in PR #300
(5abb46b); system mode in PR #301 (496ec52). No maintainer decision found. The 2026-10-06 Go
sprint plan says loopback plus a user-only secret replaces Unix socket permissions; that is
agent-written plan text.

**Provenance (network dashboard, DASHBOARD-LAN-624):**

- **Decided by:** Robert Capps.
- **Date:** 2026-11-05, revision 2, "approved".
- **Context:** with a maintainer secret available, should the dashboard also be reachable on a
  system address, and should installation guide that setup? The options were a separate HTTPS
  dashboard listener, plain HTTP, a flag without installation questions, or keeping the SSH
  tunnel. The request: "can we walk the user through the network setup when running the koinon
  install command?" ([#624](https://github.com/rwcii/koinon/issues/624#issuecomment-6671597502)).
- **Decision:** keep loopback for agents and add an optional dashboard-only HTTPS listener on
  one chosen local IP. The approval note adds: "it should also take in an optional FQDN to bind
  to" ([record](https://github.com/rwcii/koinon/issues/624#issuecomment-6671638898)). An FQDN is
  resolved during installation to one address of this host. Its selected address is saved;
  requests use no DNS. The certificate covers that IP and the configured name. The login needs
  the maintainer secret, while one-time links remain on loopback. The installation questions
  are the second part, below.
- **Reason and scope:** HTTPS protects the secret and cookie on the network. The separate
  listener exposes the dashboard while the agent API and MCP remain on their existing paths.
  The default stays local. Plain HTTP sends credentials in clear text; a listener on every
  interface exposes interfaces the person did not choose. A self-signed certificate requires
  the person to compare its SHA-256 fingerprint once in the browser. This decision changes the
  earlier loopback-only rule for the dashboard, not for the agent API.

Implementation: `install --dashboard-address HOST:PORT` records one local, non-loopback IP or
FQDN; `none` removes it. A later install resolves a saved FQDN again; daemon starts keep the
selected IP. Several local DNS answers choose one in canonical sorted order. An unavailable
address or failed network bind leaves loopback available and names the address and error in
the daemon log and status. No secret means no network bind; status gives the secret and start
steps. A secret removed while running refuses network requests immediately. State and private
key files keep this decision's existing ownership checks; the certificate and key are one
private PEM file, reused on restart and replaced for a changed identity or expired certificate.
IPv6 link-local TCP binds need an interface zone, which this setting does not carry. Such
addresses are refused at installation instead of saving a bind that cannot start; IPv4
link-local and routable IPv6 addresses remain supported. A saved-setting refusal names its file
and the replacement/removal commands for the same state directory, retaining the private-file
ownership, mode and link checks.

Implementation (part 2, the installation questions): at a terminal, a first `koinon install`
asks "Where should the dashboard open?", with the answers only on this computer (default), on
this computer and the tailnet through Tailscale Serve (#665, PDR 010 Refinement 8), or also on
a network address. It
asks nothing with a saved network setting, a saved local-only answer, `--dashboard-address`,
`koinon upgrade`, `--plan` or without a terminal. The local answer, also an empty one, is saved
in the private, owner-checked `dashboard-local.json`, which the daemon does not read;
`--dashboard-address none` saves it too, and so does the tailnet answer, which then enables
remote access after the start. The dashboard's access switch (#665) also saves it and
removes the network setting, then closes the network listener at once. A network answer lists this host's addresses without
loopback, multicast and IPv6 link-local addresses, takes a number or an FQDN, then a port
(default 8443), and checks the answer as `--dashboard-address` does. A refused answer is shown
with its reason and asked again. Ended input or a cancel in the choice, address or port
question saves nothing; at the secret question, it keeps the address already saved and sets no
secret. Without a maintainer secret, the
install offers to read a new one twice with echo off, or to generate one that it shows once on
the terminal and never in the report; it sets the secret through the daemon's secret route and
restarts the daemon once through the same backend. The report has the status after that
restart, with the URL and the certificate fingerprint, or `dashboard_restart_failed` with its
step. "Not now" keeps the network setting and reports `dashboard_secret_required` with its
step. `--no-start` saves the answer and skips the secret, the start and the restart. One
buffered reader serves every question of an install, so no answer typed ahead is lost.

**Changed 2026-11-12 (#670, ADR 002 Decision 4, LINK-670-PAIR):** while Remote is on and the
link is set up, the daemon also opens a link listener on `127.0.0.1`, reached through a raw TCP
Tailscale Serve mapping. It serves no agent API route: it accepts only TLS 1.3 with a client
key that is paired, or the pairing operation of an open invitation. Since #670 chunk 02 it
also answers a paired key's request for the receiver directory (names, family, role,
repository name and activity; no session ID, path or credential). Since #670 chunk 03 it
also takes a paired key's `deliver` and `cancel` on that pair's ordered stream: a received
message goes into the local inbox in one store transaction with the stream's mark. The queue to
the other computers (`link_outbox`), the streams (`link_streams`) and the bodies are runtime
data in the same private store as every other message. The agent API stays on loopback with
its bearer secret.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Unix sockets | The Python runtime's transport | Sandboxed Codex refused `connect()` on them |
| Agent API on other interfaces or `localhost` | Expose the agent API beyond loopback, or bind a name | Exposes state beyond the host; the optional network dashboard is a separate listener with its own checks (#624) |
| Store per worktree | Key memory by checkout path | Worktrees of one repository would not share memory |
| Fresh store or second daemon | Start new state where the current one refuses or is unreachable | Its sessions and history are separate, so peers do not see them |

### Rationale

1. Loopback TCP works from the agents' default sandboxes where Unix sockets did not.
2. The private secret limits callers to processes that can read the user's state.
3. One store gives one record of what was sent, delivered and handled; a refusal names its
   recovery path instead of losing data.
4. Trade-off: an agent runs as the user and can read the secret. The audit log records
   administrative actions; the daemon does not tell an agent from the user.

---

## 4. Decision 3: Content-free wakes and literal provider socket paths

### Decision

Koinon currently wakes a recipient with a fixed notice that names only the inbox, JSON-quoted,
and its sequence range, and asks it to read its Koinon inbox (for Grok targets, `"Read your
Koinon inbox and do the work that its messages ask for."`, #953). Koinon builds notices, wake
commands and runtime configuration from fixed text, IDs, names and numbers only. Codex gets the
notice as an argument of `codex queue`, without a shell. Daemon notices to the maintainer hold
fixed text, IDs, names and reason codes. Work item references are stored strings; Koinon stores
and returns them.

For the Claude wake, Koinon checks the socket's owner, mode and kernel UID/PID, and resolves
directories only to compare them with the allowlist. It hashes the literal, unresolved socket
path to find Claude's key file. The tmux socket directory is kept as tmux names it.

**Provenance:** Shipped in PR #198 (15df5ea); tmux socket directory in PR #271 (5751938). No
maintainer decision found. Before #487 this decision said "No peer body or provider output
enters a notice, a shell command or a runtime configuration" and "Work item references are
stored strings that Koinon does not fetch or run", and Rationale 2 said "A notice with only IDs
and numbers carries no instructions." #487 restated them as what the code does (Decision 1 has
the #487 source).

**Grok wake notice wording (#953).**

- **Decided by:** Robert Capps. **Date:** 2026-12-07, 18:59:10 UTC, decision board.
- **Context:** Grok Build 1.0.104 has no user or project instruction file for its built-in
  auto-review classifier (`grok help`, `grok inspect`), which evaluates tool calls against the
  turn's user prompt and blocked wake-started teammate work when the wake prompt only said
  `"Read your Koinon inbox."`. The options were to amend Decision 3 so Grok's content-free
  wake notice ends with `"Read your Koinon inbox and do the work that its messages ask for."`,
  or keep `"Read your Koinon inbox."` and accept auto-review stalls on unattended Grok tasks.
- **Decision:** Robert Capps's verdict on 2026-12-07 at 18:59:10 UTC (revision 1) was
  "Approved" on "Approve amending ADR 001 Decision 3 to allow Grok's wake notice to end with
  \"Read your Koinon inbox and do the work that its messages ask for.\" (#953)." The approved
  card keeps all wake notices free of message bodies, senders, or task text and leaves other
  families on `"Read your Koinon inbox."`.
- **Reason and scope:** Unblocks unattended wake-started Grok work while keeping Koinon's own
  board, rules, and permission boundaries in place. The approved card explicitly noted the
  scope and security trade-off: "Known security trade-off: Grok's auto-review will treat
  verified Koinon inbox requests (from local peers or paired computers) as within the turn's
  user request; Koinon's own board/rules/permission boundaries still apply, and `grok` still
  blocks destructive or unauthorized commands." Scope is Grok's branch of `wakeNotice` in
  `internal/core/wake.go` and the docs that describe it.
- **Review when:** Grok adds a dedicated user or project instruction setting for its
  auto-review classifier.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Body in the notice | Push the text into the recipient's prompt | Peer text would reach the model outside the inbox and its acknowledgement |
| Shell-built wake commands | Run the notice through a shell | A quoting fault would let content run |
| Canonical socket paths | Resolve links before hashing (macOS `/tmp` is a link) | Claude names its key from the literal path; a resolved path finds no key |

### Rationale

1. The inbox stays the one place where a message is read and acknowledged.
2. A notice holds only fixed text, IDs and numbers.
3. The provider's own naming decides the key lookup, so Koinon matches it.

---

## 5. Decision 4: Dashboard login and request checks

### Decision

Koinon currently serves the dashboard on the same listener with its own login. `koinon
dashboard` gets a one-time 256-bit link token that works once within 60 seconds. When the
maintainer has set a secret (PDR 009, Decision 1), the login form also accepts it: the daemon
derives the PBKDF2-HMAC-SHA256 key of the posted secret with the stored salt and compares it
in constant time, one check at a time, with a daemon-wide wait after repeated failures. The
form is a `POST` and needs an `Origin`; no login exists yet to derive a CSRF token from. Its
success, or the link's use, sets an
`HttpOnly`, `SameSite=Strict` cookie scoped to `/dashboard/` and named after the port in
`Host`, `koinon_dashboard_PORT` (#454); the daemon keeps only hashes in
memory, so a restart ends every login. A login ends after 24 hours without a request or 7 days
after it was made, and the cookie's `Max-Age` is those 7 days (#435). On loopback a request is
refused unless `Host` is a literal loopback IP with a port (`127.0.0.1:PORT` or `[::1]:PORT`, not
`localhost`) and any `Origin` is `http://` plus that `Host`. The port need not be the listener's, so an SSH tunnel from another
local port reaches the dashboard. A request other than `GET` or `HEAD` also needs a CSRF token
derived from the session. Responses carry a strict content security policy and deny framing.
**Changed 2026-11-12 (#645, ADR 002):** the policy also allows `blob:` images (`img-src 'self'
blob:`), on every dashboard surface, so the dashboard on the host can show the sign-in QR that
its page fetches as an image; scripts, styles and connections stay `'self'`.
Each administrative action writes an audit record.

The optional network listener (DASHBOARD-LAN-624, Decision 2) accepts exactly the selected
IP:port and configured FQDN:port. HTTPS host case and the default port 443 normalize under
[RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html#section-4.2.3), including the browser's
omitted default port. Its origin is `https://` plus that authority. It has the same
session, secret backoff and CSRF checks, and its cookie also has `Secure`. Login and static
resources are available to reach the secret form; the board requires a session. A one-time
login token is refused there without consuming it. Every route outside `/dashboard/` is absent,
including `/v1/` and MCP routes. Its login page offers the secret form only.

**Provenance:** Shipped in PR #193 (a19bc2b); actions and audit log in PR #202 (ed07677). No
maintainer decision found. Until #407, `Host` had to be the address of the listener that
accepted the request, port included. #407 records the maintainer's report on v0.3.1: "on the
dashboard host, I can't even remap the port in the ssh forwarding level.
http://127.0.0.1:47670/dashboard/login?token=... results in a "foreign host" error". The tunnel
forwarded local port 47670 to the remote daemon's 47671. Accepting any port is the fix that #407
proposes; no maintainer decision on it found. Until #435 a login ended after 30 minutes without a
request or 12 hours after it was made, with a browser-session cookie. #435 records the
maintainer's report of 2026-10-21, made unprompted, not in answer to a question: "also
address the dashboard timeout, you seem to have added a shorter timeout, as I frequently have
to create a new link". The intent: a login lasts long enough that a new link is rarely needed.
The limits had not changed since #193. The 24-hour and
7-day limits are the fix that #435 proposes; no maintainer decision on the values found.
Until #454 the cookie was named `koinon_dashboard` for every port. #454 records the
maintainer's report of 2026-10-22: "I'm getting really tired of having to log in to the board
every time I go back to access it.  the timeout is TOO SHORT". The intent: a login lasts until
its limits also when the maintainer moves between boards. The cookie named after the port is
the fix that #454 proposes; no maintainer decision on the name found. The secret login is PDR 009, Decision 2, approved by the maintainer on 2026-10-25 (#470):
"no on option C, PDR 009 approved".

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| API secret in the browser | Reuse the bearer secret | Page scripts could read and replay it |
| No login on loopback | Trust every local browser request | Any web page can send requests to a loopback port |
| Accept `localhost` | Match a host name | Allows DNS rebinding |
| Match the listener's port | `Host` must be the accepting listener's address, port included | Refuses an SSH tunnel from another local port (#407), and adds nothing against DNS rebinding |

### Rationale

1. Other sites' pages can reach loopback ports, so the dashboard checks host, origin and token,
   while the API refuses browsers outright.
2. Message bodies are shown there, so a login gates the view.
3. A DNS-rebinding page reaches the daemon under its own host name, never under a literal IP, so
   a literal loopback IP with any port keeps that protection. A browser takes `Host` and
   `Origin` from the URL it opens, so through a tunnel both name the tunnel's port.

### Trade-offs Accepted

Browsers do not separate cookies by port, so a browser sends the login cookie of every port of
an IP to each of its ports. The daemon reads only the cookie named after the request's port; the
others reach it unread, and every daemon on these loopback ports belongs to the same user.

---

## 6. Decision 5: Upgrade through the previous release's uninstaller

### Decision

`koinon upgrade --from-python` currently accepts only a Python installation that honors the
upgrade marker and has its own installed `scripts/uninstall.py`. It stops the Python services,
imports their state into a staging database and swaps it in only when fully verified. It then
runs that installed `uninstall.py` from the installation prefix, with `PYTHON*` variables
removed, and installs and starts the Go service. A failure before the swap restores the Python
runtime; a failure after it keeps the import and resumes. The Python state tree stays as a backup.

**Provenance:** Shipped in PR #205 (f65ad6e). No maintainer decision found.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Go removes Python artifacts | Reimplement the uninstall in Go | Guesses at services and files the Go repository no longer describes |
| Run code from a checkout | Use Python modules from a source tree | The checkout no longer carries the Python runtime |

### Rationale

1. The installed release knows its own services and guidance sections.
2. Importing before removal means a failed import loses nothing.

---

## Statements this record does not adopt

| Inventory row | Statement (short) | Where it appears | Why not adopted |
| ------------- | ----------------- | ---------------- | --------------- |
| C006 | "Koinon does not read Codex's private state files" | 2026-10-08 participants sprint `decision.md` | Contradicts shipped behavior: `koinon mcp` reads the session's own rollout metadata (Decision 1); no source found for a blanket read ban |

---

## Conclusion

Koinon currently trusts the native agent for identity, the user account for access and a browser
login for the dashboard. Peer content stays in the inbox, and provider paths are used as the
provider names them. One store holds all state, and upgrades and refusals keep it. The main cost
is that any process of the user can act as any session, because the boundary is the user, not the
agent.

---

## Document History

| Date       | Change           |
| ---------- | ---------------- |
| 2026-10-12 | Initial creation |
| 2026-10-12 | Added Grok Build's identity source (#254 chunk 02) |
| 2026-10-19 | Decision 4: dashboard `Host` is a literal loopback IP with any port (#407) |
| 2026-10-22 | Decision 4: the login cookie is named after the `Host` port (#454) |
| 2026-10-25 | Decision 4: the login form accepts the maintainer secret (PDR 009, #470) |
| 2026-10-25 | Requirement 3, Decisions 1 and 3: the peer-data and "does not" statements are restated as what the code does (#487) |
| 2026-10-26 | Decision 1: the maintainer kept the `identity_unavailable` refusal (493-1, #493) |
| 2026-11-11 | Link the private remote surface in ADR 002 and PDR 010. |
| 2026-11-12 | The remote surface is accepted by Robert Capps (#645); Decision 4 records the `blob:` image source of the content security policy. |
| 2026-11-12 | Decision 2: the link listener for paired Koinon computers (ADR 002 Decision 4, #670). |
| 2026-11-13 | Decision 2: the link listener also answers the receiver directory (#670 chunk 02). |
| 2026-11-13 | Decision 2: the link listener takes messages of paired computers; the outbox and streams are in the private store (#670 chunk 03). |
| 2026-12-07 | Decision 1: record read-only owner-checked sub-agent lookups in Antigravity `conversation_summaries.db` and OpenCode `opencode.db` (#934, #935; 2026-12-06 sprint scope decision, PDR 001 Decision 2). |
| 2026-12-07 | Decision 3: record Robert Capps's decision-board approval amending Grok's content-free wake notice wording (#953). |
| 2026-12-09 | Decision 1: record agents' design for Grok 2.0.15+ unified `agent-host` (`xai-grok-agent-host.cjs` under verified Grok terminal ancestor) identity with pinned host/parent start times, owner-checked `GROK_HOME`/`active_sessions.json` (`pid_start` checked on Linux Grok 1.0.106) and `--session-id` lookup, and stripped `KOINON_*`/`GROK_HOME`/`TMUX*` ancestor recovery (#1002). |
| 2026-12-22 | Decision 1: record native caller identity across Grok and Claude executable renames (#1117). |
