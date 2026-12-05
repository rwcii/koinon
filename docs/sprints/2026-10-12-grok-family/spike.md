# Sprint 2026-10-12 — Grok agent family — Evidence (chunk 01)

Recorded 2026-10-12 by Claude in the development container that `definition-of-done.md`
describes: Grok Build 1.0.50 (`grok 1.0.50 (c58f321264ba)`, npm `@xai-official/grok`, the
`latest` tag), signed in with `grok login --device-auth`, Grok 4.7 model, UID 1000, all
capabilities dropped, `no-new-privileges`, no host mounts and no route to the host's loopback
services (a connection to the host daemon's port was refused on 127.0.0.1 and timed out on
the Docker gateway). Native session IDs are replaced by labels (A, B, …); equal labels mean
equal IDs. Only the chosen `--session-id` value in fact 3 is real, because the probe chose it.

The probe MCP server logged its PID, parent PID, working directory, `GROK_SESSION_ID`,
`TMUX_PANE` and every JSON-RPC message, and answered one tool, `probe_echo`, with its own PID
and `GROK_SESSION_ID`. It was registered with `grok mcp add probe -- node <probe>`. Sessions ran
in tmux with `--always-approve`.

## 1. Spawn topology

**Default (no leader).** Each TUI session starts its own stdio MCP server as a direct child of
the `grok` TUI process. Two TUIs in two panes gave two servers (parents 946 and 1097), each
with its own `GROK_SESSION_ID`, the TUI's working directory and its own `TMUX_PANE`. The
client identifies itself in `initialize` as `clientInfo.name = "grok-shell-<server>"`,
`version = "1.0.50"`, protocol `2025-11-25`.

**Leader mode** (`[cli] use_leader = true` in `~/.grok/config.toml`, or `--leader`; off by
default per Grok's `02-authentication.md`). The first TUI starts `grok-native agent leader
--no-exit-on-disconnect --relay-on-demand --grok-ws-url wss://code.grok.com/ws/code-agent` and
`~/.grok/leader.sock` (socket mode 0755 in the owner's `~/.grok`). Each session still gets its
own MCP server, but as a child of the leader, not of its TUI. Every server inherits the first
TUI's working directory and `TMUX_PANE`: the second session, in pane `%1` and directory `w5`,
had a server with `cwd` `w4` and `TMUX_PANE=%0`.

## 2. Per-call identity

A `tools/call` carries only `params._meta.progressToken`, the tool name and the arguments. No
session marker reaches the server in either mode. Each server received only its own session's
calls, and its `GROK_SESSION_ID` named that session, in both modes:

- default: `from-g1` reached the server of A, `from-g2` the server of
  B;
- leader: `from-L2` reached only the second session's server (L2).

So the server process's `GROK_SESSION_ID` identifies the calling session. In leader mode the
server's parent process, working directory and `TMUX_PANE` do not identify its session.

## 3. Launch-fixed identity

`grok --session-id 7f3c2a10-0000-4000-8000-00000000c0de` started a session whose MCP server
had exactly that `GROK_SESSION_ID`. A launcher can choose the ID of the first session.

## 4. Reset and resume

- `/clear` ("Start a new session") in a default TUI started a new MCP server (PID 1352) under
  the same TUI process and pane, with a new `GROK_SESSION_ID` (B′). The next call
  reached only the new server. **The old server (PID 1198) kept running with stdin open**, so a
  Koinon MCP server in that position would keep renewing the cleared session.
- `grok --resume <id>` in a new TUI process started a server with the resumed session's
  original `GROK_SESSION_ID` and the new process as parent.

## 5. Subagents

A subagent ran as its own Grok session (A-sub, its own directory under
`~/.grok/sessions`), but its `probe_echo` call went to the **parent session's** server and
carried the parent's `GROK_SESSION_ID`, with no subagent marker. The MCP server cannot tell a
subagent's call from its parent's.

A `PreToolUse` hook can (Grok's `10-hooks.md`; probed with a `[[hooks.PreToolUse]]` entry in
the user `config.toml`, matcher `probe__.*`, which ran without a trust prompt):

- The hook's input names the **calling** session: the parent's call carried `sessionId` C and
  no `subagentType`; the subagent's call carried its own `sessionId` C-sub and
  `subagentType: "general-purpose"`. `permissionMode` was `default` or `bypassPermissions`.
- A `deny` (`hookSpecificOutput.permissionDecision: "deny"`) for the subagent's call blocked
  it: the call never reached the MCP server, and the model saw "Hook denied: …". The parent's
  call in the same turn ran normally. Tested without `--always-approve`, with `--allow
  "MCPTool(probe__*)"`.
- An `updatedInput` rewrite was **not** applied to MCP tool calls, with or without
  `--always-approve`, neither for an undeclared field nor for the declared `text` field. So a
  hook cannot stamp the caller into the call.
- Hooks fail open: a hook that crashes, times out or prints malformed output never blocks a
  call (`10-hooks.md`, "Fail open"). A subagent's call then reaches the server as the
  parent's call.

## 6. Wake

- Default mode: no external interface to a running TUI session was found; the TUI runs its
  backend in process and opens no socket.
- Leader mode: a local ACP client (`grok agent --leader stdio`) sent `initialize`, then
  `session/load {sessionId, cwd}` and `session/prompt {sessionId, prompt}` for the second
  session. The prompt appeared in that session's TUI pane, the turn ran, and its tool call
  reached only that session's server; the first session's pane showed nothing. The leader
  also reports `_x.ai/queue/changed` with the queued prompt. This is an exact-session prompt
  path; a Koinon wake through it would carry only Koinon's fixed content-free notice.

## 7. Permissions

Grok merges allow/ask/deny rules from its own `config.toml` scopes, `--allow`/`--deny` and
Claude-style `.claude/settings*.json`. MCP tools are named `server__tool`; the narrowest allow
rule for Koinon's tools is `MCPTool(koinon__*)` (or `mcp__koinon` in the Claude spelling).
Models reach MCP tools through Grok's `search_tool`/`use_tool` meta-tools.

## Consequences for the plan

- Per-call identity exists for top-level sessions: one MCP server per session with the
  session's `GROK_SESSION_ID`. A subagent's call carries its parent's ID at the server; only a
  `PreToolUse` hook sees the real caller, and it can refuse the call but not relabel it.
- Host, pane and directory evidence from process ancestry and environment holds only in the
  default mode. In leader mode it names the leader and the first TUI for every session.
- An exact-session wake exists only in leader mode.
- `/clear` leaves the previous session's MCP server running.

Chunks 02 and 03 are specified from these facts in `chunks/02-adapter.md` and
`chunks/03-wake.md`.

## Linux installer executable names (#843)

This #843 check ran on 2026-11-30 on a Linux x86_64 workstation outside a container, separate
from the 2026-10-12 container evidence above. The workstation had Grok Build 1.0.92 stable
(build `b06756fd6256`) from the vendor's standalone installer. The Grok configuration recorded
`installer = "internal"`.
Running `readlink -f "$(command -v grok)"` resolved the installed command to
`~/.grok/downloads/grok-linux-x86_64` (home directory abbreviated). Running that build with
`--version` confirmed the version above.

The [vendor installer](https://x.ai/cli/install.sh), read on 2026-11-30, maps Linux to
`linux`, maps x86_64 and arm64 to `x86_64` and `aarch64`, and names the destination file
`grok-$platform` in the download directory. It links `grok` to that file, giving
`grok-linux-x86_64` and `grok-linux-aarch64`. Only the x86_64 executable ran on the host.
The arm64 filename comes from the installer text, and arm64 coverage used synthetic tests.
The host check recorded the executable name and version. The registration and foreground
checks were exercised by the Go regression tests.

The installer moves the completed download into the fixed destination path. A Linux check
with a temporary stand-in executable confirmed that replacing its file while it was running
changed the `/proc/PID/exe` basename from `grok-linux-x86_64` to
`grok-linux-x86_64 (deleted)`.

On 2026-12-04 the installed build was read again on this Linux x86_64 host.
`readlink -f "$(command -v grok)"` resolved to
`~/.grok/downloads/grok-1.0.100-linux-x86_64`, and `--version` reported Grok
Build 1.0.100 stable (build `a43f92cc35ed`). One process ran that file with
`--leader`, a private `--leader-socket` under `/tmp`, and a new session id.
The leader child was a direct child of that process. Its `/proc/PID/cmdline`,
split on NUL, was the same nine entries recorded in the next section: the
program path plus eight arguments. They are argument 0 `~/.grok/bin/grok`,
argument 1 `agent`, argument 2 `leader`, then
`--no-exit-on-disconnect`, `--relay-on-demand`, `--grok-ws-url`,
`wss://code.grok.com/ws/code-agent`, `--grok-ws-origin`, and `https://grok.com`.
`/proc/PID/exe` was `~/.grok/downloads/grok-1.0.100-linux-x86_64`. Arguments 1
and 2 are `agent` and `leader`, so the refusal predicate was not changed. The
parent process group was stopped after the read. The child had its own process
group and had exited by the next check. No socket was left at
`~/.grok/leader.sock`.

## Versioned Linux executable and leader arguments (#901, #848)

This #848 check ran on 2026-12-03 on the same Linux x86_64 workstation. Grok Build 1.0.92
stable (build `b06756fd6256`) was still the file `~/.grok/downloads/grok-linux-x86_64`. The
`grok` command resolved through `~/.grok/bin/grok` to `~/.grok/downloads/grok-1.0.100-linux-x86_64`,
Grok Build 1.0.100 stable (build `a43f92cc35ed`). `[cli] use_leader` was unset. One process
ran the 1.0.92 file with `--leader`, a private `--leader-socket` under `/tmp`, and a new
session id. It was stopped after the leader child appeared. No leader socket was left under
`~/.grok`.

The public installer, read the same day, still stores a download as
`grok-$os-$arch` and downloads the artifact `grok-$version-$os-$arch`. The self-update
left the artifact name on disk. `$os` is `linux` or `macos`, and `$arch` is `x86_64` or
`aarch64`. The version form in that installer is `X.Y.Z` or `X.Y.Z-suffix`.

`/proc/PID/cmdline` of the leader child, split on NUL the way `ProcessCommand` splits it,
was:

```
[0] ~/.grok/bin/grok
[1] agent
[2] leader
[3] --no-exit-on-disconnect
[4] --relay-on-demand
[5] --grok-ws-url
[6] wss://code.grok.com/ws/code-agent
[7] --grok-ws-origin
[8] https://grok.com
```

Argument 0 was the absolute path of that file. The home directory is abbreviated here, as in
the #843 note above.

`/proc/PID/exe` for that child was `~/.grok/downloads/grok-1.0.100-linux-x86_64`. The 1.0.92
process started the leader through `~/.grok/bin/grok`, so the child was the 1.0.100 file.

`grokProcess` in `internal/mcp/identity.go` returns `grokLeader` when the executable is a
Grok name and `args[1]` is `agent` and `args[2]` is `leader`. Those two arguments match this
command line. The extra `--grok-ws-origin` argument is after them. The argument shape does
not differ from the 2026-10-12 check, and the refusal predicate was not changed.

On this date `GrokExecutable` admitted `grok`, `grok-native`, `grok-linux-x86_64` and
`grok-linux-aarch64`. The leader's executable basename was `grok-1.0.100-linux-x86_64`,
which was not one of those names. `grokProcess` reads the executable path, not `args[0]`.
`args[0]` was `~/.grok/bin/grok`, whose basename is `grok`. With the names admitted on
this date, this leader was not classified as a Grok process, so `grok_leader_mode` did
not run for it. #901 admits that versioned basename and keeps this `agent` `leader` check.
