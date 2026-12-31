# Install and enable Koinon

## The Go runtime

The Go runtime is one `koinon` binary and one daemon per user. It needs no Python. The checkout no longer carries the Python runtime. The pinned previous release
remains a supported input to the import and upgrade commands below. Every command prints a JSON report, except `koinon install --plan`, which prints commands (Next steps, below; `--json` gives them with their reasons); a refusal prints `ok: false` with a fixed `code`.

Install and uninstall keep completed-step details in their report when a later step fails;
the report then has `ok: false`, and the command exits unsuccessfully.
On macOS, both agent and system-mode installs check an existing log directory before
replacing the binary or its link.

### Homebrew

On macOS or Linux, the tap `rwcii/koinon` installs the release binary for your platform:

```sh
brew install rwcii/koinon/koinon
$(brew --prefix)/bin/koinon install --agent claude --agent codex
```

Homebrew pours the release's bottle for your platform (`koinon-VERSION.TAG.bottle.tar.gz`, which
holds the same binary) and checks it against the release's `SHA256SUMS` entry. A bottle needs no
build, so on Apple Silicon and Linux Homebrew needs no developer tools; Homebrew still requires
them for any install on an Intel Mac (its Installation page, footnote 3). The release workflow
installs each release's bottles through Homebrew on macOS and Linux before it publishes them.
Releases up to v0.2.1 have no bottles: Homebrew treats their install as a build from source,
which on macOS needs the Command Line Tools (`xcode-select --install`); without them, use the
download below.

The formula does not use `brew services`: `koinon install` manages the service, as the next
sections describe. Run from the Homebrew binary in user mode, the install links
`<prefix>/bin/koinon` to the formula's stable path, `$(brew --prefix)/opt/koinon/bin/koinon`,
instead of copying it. Each `brew upgrade` moves that path to the new version, the daemon finds
that its executable changed and exits, and the service manager starts the new binary, which
migrates the state. Before upgrading to v0.13.18 from a release that uses schema 44, make a
[stopped-state schema 44 backup](#back-up-the-schema-in-use-before-upgrading).

Choose the upgrade steps for the way your daemon is managed:

- **macOS system service**. Run `brew update` and `brew upgrade koinon`, then use
  `$(brew --prefix)/bin/koinon install --system` with your existing installation options.
- **Manually managed daemon**. Run `brew update` and `brew upgrade koinon`, then start the
  upgraded binary with your usual `koinon serve` command and state directory.

#### Upgrade a user service

Use the following block for a daemon installed as a user service. The `koinon install` step
starts the daemon after the stopped backup. Repeat any existing installation options,
including a custom `--prefix` or `--state-dir`.

```sh
brew update
brew upgrade koinon
koinon install
koinon version
```

`brew update` first: `brew upgrade` refreshes a third-party tap only when its auto-update interval
has passed, and otherwise keeps the formula of the previous release. Within about 15 seconds,
`koinon status` reports the new `version` and its `schema`.

After `brew install` and `brew upgrade`, Homebrew shows what this machine still needs (PDR 003,
Decision 6). When steps remain, the text starts with "ACTION REQUIRED: to finish the Koinon
installation, run these commands, in order:", then gives the commands of `koinon install --plan`
(see Next steps below), or, when the plan cannot check everything, the fixed list of one-time
steps, and says what `koinon install` does. When none remain, it shows "The Koinon installation
is current. No action is required." Homebrew runs it
without `XDG_*`, `CLAUDE_CONFIG_DIR`, `CODEX_HOME` and `KOINON_*`, so it checks the default
locations; with other locations, run `koinon install --plan` yourself.

An installation made by v0.3.0 or earlier has a copy, and its daemon does not check its
executable. Upgrade it once with `$(brew --prefix)/bin/koinon install` after `brew upgrade`.
Each later `brew upgrade` is complete: the restarted daemon also writes the managed cycle's
`koinon-pickup` skill and the other skill entries (Install, step 7). A macOS system-mode daemon (`--system`) keeps a copy,
because brew can replace the linked file; upgrade it with
`$(brew --prefix)/bin/koinon install --system`. A Python-era installation upgrades with
`$(brew --prefix)/bin/koinon upgrade --from-python`, as below.

### Download and check

Each release attaches four binaries, `koinon-linux-amd64`, `koinon-linux-arm64`,
`koinon-darwin-amd64` and `koinon-darwin-arm64`, their Homebrew bottles
(`koinon-VERSION.TAG.bottle.tar.gz`), from v0.13.0 `koinon-skills.tar.gz` (see
[Skills on a computer with no Koinon](#skills-on-a-computer-with-no-koinon)), and a
`SHA256SUMS` file that lists every one of them. Check the binary before you run it:

```sh
sha256sum --check --ignore-missing SHA256SUMS      # Linux
# macOS: check the selected file against its SHA256SUMS entry with shasum -a 256.
chmod +x koinon-linux-amd64 && ./koinon-linux-amd64 version
```

### Install

```sh
./koinon-linux-amd64 install --agent claude --agent codex
```

`koinon install [--prefix DIR] [--state-dir DIR] [--port N] [--dashboard-address HOST:PORT|none] [--agent FAMILY]... [--no-start] [--system]`
does this:

1. It copies the running binary to `<prefix>/bin/koinon`. The default prefix is
   `$XDG_DATA_HOME/koinon/go`, which is `~/.local/share/koinon/go`. The copy is atomic, and it is
   checked against the source's SHA-256. A Homebrew binary in user mode is linked instead
   (`"binary_result": "linked"`): the binary is in a keg,
   `<brew>/Cellar/koinon/<version>/bin/koinon` with the keg's `INSTALL_RECEIPT.json`, and
   `<prefix>/bin/koinon` becomes a link to `<brew>/opt/koinon/bin/koinon`. An install from any
   other binary, and every system-mode install, replaces that link with a copy.
2. It links `~/.local/bin/koinon` to that copy, on Linux and macOS, and records the link in
   `<prefix>/link`. An existing link to the copy is kept; any other file or link at that path
   is never replaced (`"link_result": "occupied"`). A symlink or an unrelated file at
   `<prefix>/link` is refused (`link_marker_invalid`) and left as it is. The report names the
   `koinon` that `PATH` runs (`on_path`), reading relative and empty `PATH` entries against the
   current directory, as a shell does. When that is not the installed copy, `path_step` names
   the one step that makes it so, for example adding `~/.local/bin` to `PATH` in the shell's
   startup file; on macOS that directory is not on `PATH` by default. When another `koinon`,
   such as the Homebrew binary, comes first on `PATH`, the report names it. When the installed
   binary itself ran the install, it copies nothing; if another `koinon` on `PATH` has other
   content, such as a newer download or Homebrew binary, the report names it in
   `other_binary` and `source_step` gives the command that installs it. The install never
   edits shell startup files.
3. It writes one service that runs
   `<prefix>/bin/koinon serve --state-dir <state> --lock-wait 60s`, then enables and
   (re)starts it:
   - on Linux, the systemd user unit `~/.config/systemd/user/koinon.service`, enabled for login;
   - on macOS, the launchd agent
     `~/Library/LaunchAgents/io.github.rwcii.koinon.daemon.plist`, bootstrapped in `gui/<uid>`.

   The file carries the marker `koinon-go-daemon-v1`. An existing file at that path without the
   marker is refused (`service_artifact_unowned`), never replaced.
4. It waits until the daemon answers `status`.
5. It runs `koinon setup` for each `--agent`, with the installed path.
6. For each other launcher family (`claude`, `codex`, `agy`, `opencode`, `grok`) without a usable
   `launchers.json` entry, it reads the family's MCP configuration through the CLI on `PATH`.
   When the enabled `koinon` server runs exactly the installed binary, as an earlier setup left
   it, the install records that CLI in `launchers.json` and lists the family under `agents`.
   It changes nothing in the agent's configuration. A family without such an entry or CLI is
   left out; set it up with `koinon setup FAMILY`.
7. It writes the managed context cycle's pickup skill, `koinon-pickup` (PDR 006, Decision 4),
   for you, whichever agents it names: `skills/koinon-pickup/SKILL.md` under the Claude Code
   configuration root (`$CLAUDE_CONFIG_DIR`, else `~/.claude`) and
   `~/.agents/skills/koinon-pickup/SKILL.md`, which Codex lists for every session. When
   OpenCode's configuration directory (`$XDG_CONFIG_HOME/opencode`, else `~/.config/opencode`),
   agy's (`~/.gemini/config`) or the Grok home (`$GROK_HOME`, else `~/.grok`) exists, it writes
   `skills/koinon-pickup/SKILL.md` there too; it makes none of these directories. When the DeepSeek Harness home (`$DSH_HOME`, else `~/.dsh`) exists, it
   writes DeepSeek's own `koinon-pickup` entry, which reads `skill.pickup` through `koinon library
   read`, to `skills/koinon-pickup/SKILL.md` there, and no other skill entry; it makes no harness
   home. It never writes into a repository. A missing directory is created private to you; a file with other
   content is replaced. `pickup_skills` in the report gives each path and its result
   (`created`, `replaced` or `unchanged`); a file that cannot be written fails the install with
   `pickup_skill_failed` after the service and setup steps, and a repeated install completes it.
   The daemon also writes these files at each start, from its own environment, when one is
   missing or holds other content, so an upgrade that only restarts it, such as
   `brew upgrade`, installs the skill too; a file it cannot write is logged as a
   `pickup_skill` event with `write_failed`, and the daemon keeps running. A session whose
   Claude Code runs with another configuration root than the daemon shows the step that
   installs the skill there (`koinon install` with that `CLAUDE_CONFIG_DIR`).
   The skill only reads the catalog's `skill.pickup` through Koinon, so it changes only when
   this entry changes. A personal or project `pickup` skill is left as it is.
   At the same places it writes a skill entry for each other catalog skill, named
   `koinon-NAME`, such as `koinon-spin-up`, `koinon-handoff`, `koinon-check` and `koinon-ship`;
   `koinon-guide` keeps its name. Because that name is also the catalog item's own, its entry
   replaces only an earlier Koinon entry: an adopted copy of the item stays (PDR 008,
   Decision 2). Each
   one loads its catalog item through Koinon, whose procedure reads the repository's own facts
   from `.koinon/skills/NAME.md`; the entry holds no procedure of its own. `team_skills` in the
   report gives each family, name, path and result, a file that cannot be written fails the
   install with `team_skill_failed`, and the daemon writes them at each start too (logging a
   `team_skill` event for a failure or for a `removed` or `kept` retired entry). A personal or project skill of the bare name, such as
   `handoff`, is left as it is. An entry directory or file that is a symbolic link, such as a
   link to a project's skill, is yours: the install, the daemon and the uninstall leave it and
   what it points at unchanged and report it as `kept`. On upgrade, the install and the daemon
   at each start also remove exact unmodified copies of retired Koinon skill entries
   (`koinon-refusal-review` and `koinon-refusal-audit`) and their OpenCode commands while
   leaving edited or linked copies unchanged and reporting them as `kept` (#887). Adopting
   projects that customized `.koinon/skills/refusal-review.md` or
   `.koinon/skills/refusal-audit.md` should rename those fact files to
   `.koinon/skills/source-review.md` and `.koinon/skills/source-audit.md` so `source-review`
   and `source-audit` continue reading their project facts.
   OpenCode lists skills for its skill tool but shows none as a slash command, so when its
   configuration directory exists the install and the daemon at each start also write
   `commands/NAME.md` there for each `koinon-NAME` entry, which makes `/koinon-NAME` available in
   every directory (#603). Each command lists the entry's description and loads the entry with
   the skill tool; it carries a marker line `<!-- koinon:command sha256=... -->` with the SHA-256
   of the rest of the file. `koinon-pickup` gets no command of its name: a command file of that
   name would take the skill's place in OpenCode's command list, where the managed cycle runs
   it. `/koinon-resume` loads `koinon-pickup` instead. A command
   file whose rest still matches its marker is Koinon's, of any version, and is replaced or
   removed. A file without the marker, an edited one and a linked file or `commands` directory
   are yours: they stay unchanged and are reported as `kept`. `opencode_commands` in the report
   gives each name, path and result; a file that cannot be written fails the install with
   `opencode_command_failed`, and the daemon logs an `opencode_command` event for a failure
   (`write_failed`), a `kept` file, or a `removed` retired command and keeps running.
   The install, `koinon setup codex` and the daemon at each start also take the retired Python
   runtime's blocks (`<!-- BEGIN KOINON CODEX -->` and `<!-- BEGIN CODEX PEER BRIDGE -->`, each
   to its end marker) out of the Codex `AGENTS.md` (`$CODEX_HOME`, else `~/.codex`), and keep
   the rest of the file byte for byte. `retired_instructions` in the install report gives its
   path and `removed`, `unchanged` or `absent` (#487).

When no user service manager answers, for example in a container without a systemd user bus,
the install starts the daemon itself in the background, in its own session, with its output in
`daemon.log` in the state directory, and waits until a daemon of its version answers (PDR 003,
Decision 6). A daemon of its version that already answers stays when the binary is unchanged;
another one exits for its new binary, and the install waits for that before it starts the new
one. The report
says `"service": "background"` and gives `daemon_log`, the `start_command` and `restart_step`,
which the install also prints on the terminal: nothing starts the daemon again after the
machine or container restarts, or after `brew upgrade koinon`, when the daemon exits for its new
binary; then run the `koinon install` command that it names, with the installation's
`--prefix` and `--state-dir` when they are not the defaults. `koinon install --plan` names that install when no
daemon of its version answers. When the daemon does not start or does not answer, or an old
daemon still answers, the install fails with `daemon_not_started`; a start that does not answer
is stopped. The default install never uses sudo, system
services, lingering or permission changes (PDR 003, Decision 1); `--system` on macOS (below) is an
explicit choice whose privileged steps run through `sudo` under the host's sudo policy.
`--no-start` writes the binary and the service file and starts nothing. A repeated install replaces the binary in place and restarts the service. The Go state
defaults to `$XDG_STATE_HOME/koinon/go`, which is `~/.local/state/koinon/go`.

When a Python-era installation is present (`~/.local/share/koinon/install.json`), the install is
refused with `python_install_present`. Use the upgrade instead.

### Next steps

`koinon install --plan [--json] [--prefix DIR] [--state-dir DIR]` reads this machine's installation and
prints, one per line, only the commands that it still needs, or `The Koinon installation is
current.` It changes nothing: it writes no file and no service, and asks nothing. Each command
names the running binary, or the formula's opt path for a Homebrew binary, and repeats a given
`--prefix` and `--state-dir`. In order:

1. A Python-era installation: `koinon upgrade --from-python`, and nothing more.
2. No daemon installed: `koinon install`, and nothing more; the install offers to set up each
   agent it finds.
3. A macOS system daemon whose copy differs from this binary: `koinon install --system`. Run
   it as yourself; it asks `sudo` for each privileged step.
4. An installed binary that is not this one (in user mode with Homebrew, not the link to the opt
   path): `koinon install`, and nothing more.
5. No macOS system daemon, no user service manager, and no daemon of this version answers:
   `koinon install`, and nothing more; without a manager nothing starts the daemon after a
   restart (#619).
6. A `koinon-pickup` entry, a `koinon-NAME` skill entry or an OpenCode command file that is
   missing, or that an earlier Koinon wrote: `koinon install`, and nothing more (#741). The plan
   reads the same files that the install writes and writes none. A linked entry, another skill
   at a shared name such as an adopted `koinon-guide`, and an edited command are kept and need
   nothing. `library_state` does not check these entries: it checks catalog adoption.
7. No maintainer secret: `koinon maintainer secret set`. The daemon reports this in
   `GET /v1/status`; the plan waits up to 20 seconds for it, since the daemon restarts after
   `brew upgrade`.
8. Each agent family whose CLI is on `PATH` without the koinon server for the installed binary,
   each configured Claude, agy or Grok family whose status line is missing or out of date
   (#631), each configured Claude, Codex, agy or Grok family with a missing or outdated
   question hook (#963), and each configured Claude or agy family whose official feedback
   survey opt-out is unset (#1011, skipped for agy when its config directory is absent):
   `koinon setup FAMILY --binary <prefix>/bin/koinon`. For a configured family with a declined
   status line, the plan gives `koinon install` for question-hook or survey opt-out repair.

The port is not in the plan; a change is optional (Port, below). When a check cannot finish,
for example when the daemon does not answer, a daemon of an earlier release does not report the
secret, a binary or a skill entry cannot be read (`skill_entry_unreadable`, naming the path),
an agent's CLI fails or its output does not end, or 30 seconds pass, the plan prints no step, exits with 1 and
writes the error's code to standard error.

`koinon install --plan --json` does the same checks and prints one JSON object for scripts and
agents (#745): `ok`, `current` (true exactly when `steps` is empty), `steps` (each with its
`command` and its `reasons`), and optional advisory fields `permissions_missing` (configured
families missing recommended permission rules, #937), `permission_notes` (per-family
diagnostics when a permission rules file could not be inspected, each with `family` and `note`),
`survey_notes` (per-family diagnostics when a configured family's feedback survey opt-out
could not be inspected or edited, #1011), and `question_hook_notes` (per-family diagnostics
when question-hook settings are unreadable, #963). Each note leaves the other plan steps
available. If an active status-line check cannot read its settings, the check still stops
the plan with `agent_unreadable`.
Each reason has a `code`: `python_install`, `not_installed`,
`binary_differs`, `homebrew_link_differs`, `no_current_daemon` (no service manager and no daemon
of this release answers), `entry_needs_install` (one for each entry, with `kind`
`pickup_skill`, `skill` or `opencode_command`, `family`, `path` and `result` `created` or
`replaced`), `maintainer_secret_unset`, `agent_not_set_up`, `status_line_needed`,
`question_hook_needed` or `survey_opt_out_needed` (with `family`). For a missing or outdated
question hook in a configured Claude, Codex, Grok or Antigravity family, the plan lists
`koinon setup FAMILY --binary BINARY`, or `koinon install` when the status line was declined.
Interactive install offers setup for the configured family with a missing or outdated hook.
When the status line was declined, install updates the question hook directly and preserves
that choice. The `question_hook_notes` diagnostic reports unreadable hook settings without
suppressing other plan steps. An install or upgrade step for daemon, binary or skill checks
comes alone and lists the reasons from the checks that the plan reached. A `koinon install`
step for `question_hook_needed` or `survey_opt_out_needed` on a declined status line can
appear alongside secret or other setup steps. In the text form, `permissions_missing`,
`permission_notes`, `survey_notes` and `question_hook_notes` are printed as advisory `Note:`
lines on standard error so stdout stays command-only. A check that cannot finish gives the same error, and no
plan. The text form stays the one for people and the Homebrew caveats.

### Port

The daemon and its dashboard listen on `127.0.0.1` and `[::1]` at one port, 47671 by default.
`koinon install --port N` (1 to 65535) records another port in the state directory, in the file
`<state>/port` (mode 0600), before it writes and restarts the service, and waits for the daemon at
`127.0.0.1:N`; the report's `port` names it. An SSH tunnel to a remote host's dashboard can use
any local port (docs/USAGE.md), so a remote port only needs to change when it conflicts on that
host. The service file stays the same
on Linux, for the macOS agent and in macOS system mode: `koinon serve --state-dir <state>` without
`--listen` or `--listen-v6` reads the recorded port, and each of those options, when given,
replaces only its own family's listener. A later `koinon install` without `--port`, an upgrade
and `brew upgrade` keep the recorded port, because they keep the state directory. To return to
the default, run `koinon install --port 47671`. A port file that is not a private file of this
user holding one port is refused with `port_invalid`, by the daemon and by every command, and
never read as the default.

Each command, hook, launched agent and `koinon mcp` finds the daemon at its `--address`, else at
`KOINON_DAEMON_ADDRESS`, else at `127.0.0.1` and the port that its state directory records,
else at `127.0.0.1:47671`. A launcher passes `KOINON_DAEMON_ADDRESS` to its agent, with
`KOINON_STATE_DIR`, only when the launch address is not where that state directory's installed
service listens, also when the launcher's `--address` names it, and the variable applies only to
that state directory. `koinon mcp` without `--address`, in agent and in maintainer mode, finds
the address again for each call, so a running session follows `koinon install --port` with no
restart; a maintainer-mode server then exits with `maintainer_token_expired`, because the
restart ended its token. `koinon mcp --address` stays at the address that it names. `koinon dashboard` prints its login link at that
address. Without a recorded port, everything stays at 47671. A session that a launcher of
v0.6.0 or earlier started keeps the former address in its environment, also after `/clear`;
start it again after the change.

### Private remote dashboard

For phone access away from home, install and connect Tailscale on the host and
phone, enable its HTTPS certificate permission, and set the existing maintainer
secret. Then run:

```sh
koinon remote enable
koinon remote status
```

Enable prints a stable private HTTPS dashboard URL and a QR containing only that
URL. The phone signs in with the maintainer secret. Status distinguishes local
listener and dependency readiness from phone reachability, which remains
unverified until checked on the phone. Follow the full
[remote setup guide](REMOTE-DASHBOARD.md), including its cellular action check.
The host must be awake and online. Ordinary local use needs no Tailscale.

The optional listener has its own saved loopback port in the private, owner-checked
`remote-dashboard.json`, and the daemon restores it after restart. Serve uses a
persistent background mapping. Orderly daemon shutdown removes the owned mapping
before releasing the backend port, keeping the enabled journal for restoration
on the next start. A port conflict is reported and its owned forwarding removed
instead of changing ports. An unavailable dependency leaves the local API
running. Upgrade retains the setting. Remote browser sign-in survives routine
restart and upgrade until its original fixed 48-hour deadline, provided the private
state, origin, password and browser cookie remain valid. Local browser sessions
still end on restart. The [remote guide](REMOTE-DASHBOARD.md#url-restarts-and-configuration-ownership)
describes the unresolved loopback ownership window after abrupt termination or
failed shutdown cleanup.

`koinon remote disable` stops only this listener, ends its logins, and removes
only its recorded Serve root mapping. Unrelated mappings and the Tailscale login
stay. A changed mapping is preserved and reported. Cleanup failures retain
ownership intent for a repeat or restart. This is separate from the LAN HTTPS
listener below; neither exposes `/v1/`. See ADR 002 and PDR 010.

### Network dashboard

At a terminal, the first `koinon install` asks where the dashboard opens:

```text
Where should the dashboard open?
  1. Only on this computer
  2. On this computer and your tailnet, through Tailscale Serve, with a login by the maintainer secret (recommended on a computer in a tailnet; no network address)
  3. Also on a network address, over HTTPS, with a login by the maintainer secret
Choice [1]:
```

Enter, or 1, keeps it on this computer and saves that answer in `dashboard-local.json` in the
private state directory, so a later install asks nothing. 2 keeps it off the network address
too and saves the same answer (#665). It asks for the Tailscale Serve HTTPS port (Enter takes
443). After the daemon starts it offers the maintainer secret when none is set, as below, and
then enables remote access, as `koinon remote enable --https-port PORT` does, with the
[remote dashboard](REMOTE-DASHBOARD.md) and its operator question on Linux. When the
daemon reports remote access on, with its listener and Serve mapping ready, the terminal
shows the tailnet URL, and the report's `remote` has it with the port. When remote access
cannot be enabled yet, for example because Tailscale is not set up, the install still
completes: the terminal and `remote.error` and `remote.step` name the reason and the
command to run, with this installation's `--address` and, when not the default, its
`--state-dir`. With `--no-start`, it names the start and that command. 3 lists this host's network
addresses, numbered; type a number or a fully qualified name of this host, then a port (Enter
takes 8443). A refused address is shown with its reason, and the question comes again. When no
maintainer secret is set, the install then offers to type one (twice, with echo off), to
generate one, which it shows once on the terminal, or not now. After a secret set there, it
restarts the daemon once and shows the URL and the certificate's SHA-256 fingerprint, which the
report's `dashboard_network` also has. A failed restart is reported as
`dashboard_restart_failed` with its step; "not now" saves the address and reports
`dashboard_secret_required`. Ending the input (Ctrl-D) or Ctrl-C during the choice, address or
port question saves no answer; at the secret question, they keep the address already saved and
set no secret, as "not now" does. There are no questions
without a terminal (Homebrew, scripts, CI), with `--dashboard-address`, in `koinon upgrade` or
with `--plan`; `--no-start` saves the address and skips the secret and the start.

Without the questions, set a maintainer secret on the daemon's host with `koinon maintainer
secret set` or `koinon maintainer secret generate`, then run:

```sh
koinon install --dashboard-address board.example.test:8443
koinon dashboard --no-open
```

Use your host's non-loopback IP or an FQDN that resolves to it. The installer selects one local
address and saves it in the private state directory. It refuses wildcard addresses, loopback
addresses and names that resolve only elsewhere. All service modes and background startup read
the same setting through `--state-dir`. IPv6 link-local addresses require an interface zone,
which this setting does not carry; use a local IPv4 or routable IPv6 address instead. A damaged
saved setting's refusal names `dashboard-address.json` and the commands to replace or remove
it, retaining the same state directory. Correct unsafe file ownership, mode 0600 or links first.
A later install or upgrade keeps the setting; a later install
resolves a saved FQDN again. `koinon install --dashboard-address none` removes it and saves
the local-only answer. With `--no-start`, the setting waits for the next daemon start.

Open the printed network HTTPS URL and compare the browser's certificate SHA-256 fingerprint
with `koinon dashboard`'s output. The certificate is self-signed, so the browser shows a warning
until you accept it. Sign in with the maintainer secret. One-time links work on loopback only;
the network listener serves the dashboard and no agent API or MCP routes.

The state directory holds `dashboard-address.json`, `dashboard-local.json` and the owner-checked, mode-0600
`dashboard-tls.pem` certificate and private key. Restarts reuse the certificate; a changed
identity or expired certificate replaces it and changes the fingerprint. Keep these files with
the private state. A missing secret or unavailable selected IP leaves the loopback daemon
working. Install/status show `dashboard_network` with the reason and next step. Set a missing
secret, then run `koinon install` to start the listener. If a selected IP went away, run install
again with an available address; a saved FQDN is resolved again. The daemon log names a failed
network bind and its address.

### Change where the dashboard opens

The install asks its question once. To see or change the answer later, use one command
(#685; PDR 010, section 10):

```sh
koinon remote configure                        # shows the choice; at a terminal, asks the question again
koinon remote configure --choice local         # 1. Only on this computer
koinon remote configure --choice tailnet [--https-port PORT]           # 2. this computer and your tailnet
koinon remote configure --choice network [--dashboard-address HOST:PORT]  # 3. also on a network address
```

It shows the saved answer in the words of the install question, and on separate lines what
the daemon runs now: the network address and the tailnet. A saved state with both a network
address and the tailnet is named as such; any answer replaces it. When the daemon does not
answer, what runs now is unknown, and the saved answer still shows. At a terminal, without
`--choice`, it then asks the install question with the current values as the defaults: the
answer, the Serve HTTPS port, and the network host and port. Without a terminal and without
`--choice`, it only shows the choice. `--https-port` goes only with `--choice tailnet`, and
`--dashboard-address` only with `--choice network`; without them, the saved port or address is
kept, else the port is 443, and a network answer without a saved address needs
`--dashboard-address`.

Before the first change it checks the options, that the daemon answers, the network address
(as install does), and that this installation's binary is present (give `--prefix` when the
installation has one). When the answer needs a daemon restart, a user service file must be the
one that install writes for this binary and state directory; another one, or none while a
service manager answers, is refused with `service_mismatch`, and the file is not changed. The tailnet and network answers need the maintainer secret: at a
terminal it offers to set or generate one, and without a terminal it is refused with
`remote_secret_required`. A refusal, "not now" or ended input (Ctrl-D) changes nothing.

Then it closes the old access before it opens the new one, with only the steps that the answer
needs, and reports each one:

| Step | Effect |
| --- | --- |
| `remote_disable` | Turns remote access off. Remote sign-ins on your tailnet end. |
| `save_no_network_address` or `save_choice` | Saves the local answer and removes a saved network address. |
| `save_network_address` | Saves the new network address. |
| `daemon_restart` | Starts the daemon again through this installation's service: the user service, the background process, or on macOS the LaunchDaemon of system mode. Open dashboard pages reconnect; a page on an old network address loses its connection. |
| `network_address_open` | Checks that the network address runs at the chosen address and port. |
| `remote_enable` | Turns remote access on at the port, as `koinon remote enable --https-port PORT` does. A new port on remote access that is on ends remote sign-ins. |
| `tailnet_open` | Checks that the tailnet URL is ready at the chosen port. |

An answer that is already saved, and runs at its own address or port, changes nothing. When a step fails, the command
stops: the earlier steps stay done, and the result names the command that finishes the failed
step. `--json` gives the result as a report. Install and `--dashboard-address` keep working as
above.

### System mode on macOS

The launchd agent runs in the desktop login's `gui/<uid>` domain, so it stops when that login
ends, and it cannot be managed from SSH or tmux. `koinon install --system` instead runs the
daemon as a LaunchDaemon, `/Library/LaunchDaemons/io.github.rwcii.koinon.daemon.plist`. It runs
as you (`UserName`, `GroupName` and `HOME` of the installing user, never root), with the same
arguments, state directory and log file as the agent. It starts at boot (`RunAtLoad`), restarts
after any exit (`KeepAlive`, at most every 10 seconds) and keeps `Umask` 077. With FileVault on,
it starts only after the disk is unlocked at boot.

Run it as yourself, not with `sudo`: it refuses to run as root (`system_mode_root`) and runs
`sudo` with each privileged step's command. Whether `sudo` asks for a password depends on the
host's sudo policy and cached credentials (PDR 003, Decision 2).

Before replacing the binary or its link, the installer checks an existing log directory
against the same ownership and mode requirements used by the system step. A missing directory
is created by that step; an existing invalid directory is left unchanged.

The steps:

1. Render the plist to a private temporary file and check it with `plutil -lint`. Record whether
   the user agent is loaded and whether it is disabled.
2. `sudo launchctl disable gui/<uid>/<label>` and `sudo launchctl bootout gui/<uid>/<label>`, then
   verify with `print-disabled` and `print` that the agent is disabled and not loaded.
3. `sudo install -o root -g wheel -m 0644` the plist, `sudo launchctl bootstrap system` it and
   `sudo launchctl kickstart -k system/<label>`.
4. Wait up to 90 seconds until `koinon status` answers with the PID that `sudo launchctl print
   system/<label>` reports. A daemon that answers with another PID is the former agent.
5. Remove the agent plist that the install wrote.

A failure in steps 2 to 4 removes the system service and plist again and restores the agent as
it was recorded: loaded or not, enabled or disabled. The error names the step
(`system_step_failed: STEP`). When the restore fails too, the error lists the `sudo` commands that
finish it (`rollback_failed`).

Without a desktop login, after a reboot or a desktop logout, the user has no `gui/<uid>`
domain: no agent runs, and `launchctl` refuses every command on that domain (`Could not find
domain` after a reboot, error 125 after a logout). The install then skips
the agent steps and removes the agent plist that it wrote, so nothing starts at the next login.
It refuses an agent plist with the daemon's label that it did not write, because that one would
start then.

There is one daemon. The presence of the system plist records system mode: a later `koinon
install`, with or without `--system`, stops and disables the agent again if it was started,
replaces the binary, rewrites the plist only when its content changed, bootstraps the service
when it is not loaded, restarts it and verifies it as in step 4. It never writes, enables or
starts the user agent, and the report says `"service": "system"`. `--no-start` is refused in
system mode (`system_mode_no_start`); on Linux `--system` is refused
(`system_mode_unsupported`), and the systemd user unit stays.

The system plist is shared by every user of the Mac. An existing one is used only when its
`Label` is the daemon's and its `UserName` is you; a daemon of another user is never stopped,
rewritten or removed (`system_plist_mismatch`, naming the field). A LaunchDaemon that you wrote
yourself, without the Koinon marker, counts as system mode when its `ProgramArguments` are `<prefix>/bin/koinon serve --state-dir <state>` (a trailing `--lock-wait`
is allowed) and its `UserName` is you. The install never rewrites it; it replaces the binary and
restarts the service. Any other plist at that path is refused before anything changes, with
`system_plist_mismatch` and the differing field.

`koinon uninstall` boots out and removes an owned system plist through `sudo`, and keeps the
state. The user agent stays disabled; a later plain install, with no system plist present,
enables and starts it again.

The LaunchDaemon's `PATH` is launchd's default, `/usr/bin:/bin:/usr/sbin:/sbin`, which holds no
Homebrew directory, so the daemon does not find a Homebrew `tmux` there (#418). The user
LaunchAgent sets no `PATH` either and gets the same default. The daemon
runs the `tmux` of the session's own terminal instead: `koinon mcp`, which runs under the
agent's `PATH`, reports the absolute `tmux` path when it registers the session, at the session's
first Koinon tool call and again when its record had expired or was retired. The daemon runs
that path only after it resolves every link to a regular executable owned by root or you and not
writable by its group or others. Nothing is reinstalled and no `PATH` is changed. After the
upgrade that brings this, restart each agent session that runs in tmux, for example with
`koinon codex`: a `koinon mcp` server that started before the upgrade reports no path. Until
a new one registers, a pane wake that finds no `tmux` on the daemon's `PATH` leaves its messages
queued with the reason `tmux_unavailable`.

### Upgrade the Go runtime

Before upgrading to v0.13.18 from a release that uses schema 44, make a
[stopped-state schema 44 backup](#back-up-the-schema-in-use-before-upgrading).

With Homebrew, follow the upgrade and restart steps under Homebrew above.
Otherwise, run `koinon install` with the new binary, with the same `--prefix` and `--state-dir`:
name the new binary by its path, such as the downloaded file, because the install copies the
binary that runs it. Check `koinon version` after the install. It replaces the binary in place
and restarts the daemon, and the state stays, with the recorded port (see Port above). A daemon that a service manager runs also exits
when its executable is replaced, and the manager starts the new binary (`binary_changed` in
the daemon log). A launched session continues:
`koinon mcp` tries a renewal that fails during the restart again at the next interval, and
the daemon keeps a session whose host process runs (liveness, see PROTOCOL.md). A session
without a host record, such as a DeepSeek session or one registered before host records, is
kept only by its renewals and tool calls.

A running session's `koinon mcp` server checks the path it was started by every 5 seconds, as
the daemon does (#440). When an upgrade replaces the file, the server runs the new program in
its own process at a point where no request is in progress. It keeps its process ID, standard
input and output, the agent's MCP session and the sessions it registered, which it renews at
once, and it sends `notifications/tools/list_changed`. A `peers` result reports the server's
release as `server_version`. What the agent sees then depends on its client:

| Client | After the replacement |
| --- | --- |
| Claude Code (checked with 2.1.306) | Reads the new tools and descriptions. |
| OpenCode (checked with 1.18.35) | Reads the new tools and descriptions. |
| Codex (checked with 0.163.0) | Keeps the tools and descriptions it read at the start. The new program answers its calls; a tool that the new version adds appears when the session starts again. |
| agy, Grok | Not checked: restart the session to be sure of the new tools and descriptions. |

DeepSeek uses the `koinon` commands, not `koinon mcp`. Both programs must have the replacement:
a server that started from an earlier release has no check and keeps its program until the
session, or its MCP server, starts again, so restart each agent session once after the upgrade
that brings this. The server also keeps its program, and writes one line to its standard
error, when the new file's `koinon version` fails or does not report the same `mcp_resume`, for
example after a downgrade: restart the session then.

#### Upgrade from a build without launch admission

v0.1.0 has no Claude launcher. It records a launch only for a session that `koinon codex`,
`koinon agy` or `koinon opencode` started. With the new daemon, a retained native session
without a launch association renews as a plain peer. It keeps its own inbox, acknowledgements,
native-session memory cursors and work claims. It releases any former participant address;
the participant's inbox, cursor and claims stay with that participant. DeepSeek retains its
command registration and participant behavior.

Run `koinon install` with the new binary. Start new sessions through their launcher when they
need a participant address, role, succession or terminal naming. Before replacing a native
session that has work, handle its inbox, finish or release its native claims and write a
handoff for the next session. A successor does not inherit those native claims or cursors.

A launched session retained without host evidence can still report `succession: refused`
with `no_host` when its successor calls. The maintainer's **Make holder** choice, or
`koinon participant holder ADDRESS PEER`, selects the successor immediately; otherwise the ordinary expiry and qualifier rules apply.
`koinon codex` uses `--no-daemon`; a directly started Codex session can still use the shared
app-server, and its registration remains active while its MCP server renews it.

### Upgrade from the Python runtime

```sh
./koinon-linux-amd64 upgrade --from-python --agent claude --agent codex
```

`koinon upgrade --from-python [--python-prefix DIR] [--prefix DIR] [--state-dir DIR]
[--agent FAMILY]... [--repository KEY=PATH]... [--python PATH]` is the supported path from the
`main` release. It records one attempt in `<state>/upgrade/journal.json` and runs these steps:

1. **Preflight.** The Python `install.json` is readable and in the `installed` state. The
   installed runtime honours the upgrade marker and has `scripts/uninstall.py`. The Go state
   database is absent or empty, and no Go daemon runs on it.
2. **Exclude and stop.** The upgrade writes the Python runtime's own upgrade marker
   (`installation_state: upgrading`) under its `.install.lock`. While the marker is present,
   the Python install, `ensure`, uninstall, upgrade and memory-service start all refuse. The
   marker is written only while `install.json` is still the configuration that the preflight
   inspected. Under the marker, the state root and the list of Python services must still
   equal the preflight's; otherwise the result is `source_changed`. Then the upgrade stops each
   Python service: the session supervisors, the memory services and the legacy pair. It does
   not remove them. It records each service as its own to restart before its stop begins, and
   it waits until the manager reports the service stopped.
3. **Import.** This is the import that `koinon import` describes below, into a staging database.
   Only a fully verified set replaces the Go state database.
4. **Remove Python.** The upgrade changes the marker to `installation_state: removing`. In that
   state the Python install, `ensure` and memory-service start still refuse. Then it runs the
   installed `uninstall.py`. That script removes the Python services, the Python-managed Codex
   and DeepSeek guidance sections, and the Claude guidance and status line. It keeps the Python
   state tree, which stays as a backup.

   `uninstall.py` stops each Python session, and it takes a control socket that remains for
   the session as a running session. A session that crashed or was killed leaves its sockets:
   `control.sock` and `notifier/control.sock` in the session directory, or
   `/tmp/cc-socks/HASH-control.sock` when the direct path is too long. Before `uninstall.py`
   runs, the upgrade holds the writer locks of every session directory, which a running
   supervisor and notifier hold. Under those locks it removes each such file that is a socket
   of this user, refuses a connection and has no owner. A refused connection alone is no proof:
   a socket that is bound but not yet listening refuses, and so does a full listener on macOS.
   The owner check reads the kernel's socket table after the refusal: `/proc/PID/net/unix` for
   each network namespace of this user's processes on Linux, `netstat -anf unix` on macOS. The
   upgrade lists each removed file in `cleared_endpoints` of the report and the journal. A held
   lock, a socket that accepts a connection or a socket in the table gives `python_running`. A file that it cannot prove dead gives `python_endpoint_unverified` with
   the path: stop its owner, make sure that it is gone, remove the file and run the same
   command again.
5. **Start Go.** The upgrade installs and starts the Go service, as `koinon install` does, and
   runs `koinon setup` for each `--agent`.

The upgrade recovers as follows:

- **A failure in steps 1–3.** The attempt ends. The staging database is deleted,
  `install.json` gets its original bytes back, and every service that the attempt stopped
  starts again. The Python runtime runs as before, and the report names the phase and the
  `code`. Run the command again for a fresh attempt. It takes a fresh copy, so messages and
  memory that Python received in the meantime are included.
- **A failure after the rename.** This covers steps 4–5, and also a failure just after the
  verified import replaced the state database. The import stays, and the Python runtime stays
  excluded. Fix the cause named in the report, then run the same command again to resume.
- **A crash.** A crashed run is resumed by running the same command again. A resume first
  observes each recorded action again. It refuses with `source_changed` when `install.json`
  (apart from the marker) or the list of Python services changed after the attempt began.
  A state database counts as this attempt's import only when two things hold: its import
  records equal the source digests that the attempt recorded before the rename, and a fresh
  capture of the excluded sources verifies against it. Records from any other writer end the
  attempt with `target_not_empty`, and the Python runtime is restored. When that check cannot
  be completed, the Python runtime stays excluded until the next run.

`koinon upgrade --status [--state-dir DIR]` prints the journal. The upgrade does not roll back
a completed attempt. The Python state tree is never deleted.

After the upgrade, an instruction file that you wrote yourself may still name the Python
`session.py`. Change it to `koinon guide --agent FAMILY`.

### Import

`koinon import [--from DIR] [--python-prefix DIR] [--state-dir DIR] [--repository KEY=PATH]...
[--verify]` runs the import on its own. It stops nothing. While a Python installation exists, it
holds the upgrade marker for the duration of the import, then gives `install.json` its original
bytes back. It refuses with `python_running` while any Python service runs. It refuses with
`daemon_running` while a Go daemon runs on the state directory. It records each attempt in
`<state>/import/journal.json` before it writes the marker. After an interruption, the next
`koinon import` first restores `install.json` from that record and removes the attempt's
staging files.

- **Sources.** The import reads every Codex and DeepSeek session inbox, a legacy single-thread
  inbox, and every memory store with its work items and claims. Each source's writer locks are
  held, and each database is captured with `VACUUM INTO` inside a held write lock. The capture
  includes the write-ahead log. The sources are never written.
- **Staging.** The captures are mapped and staged in `state.sqlite3.import-<attempt>`, one
  transaction per source. Each source is verified by count and by canonical digest. The staging
  database then replaces the state database by an atomic rename.
- **Repeats.** The import writes only into an absent or empty state database. A second run with
  the same sources reports `"result": "unchanged"`. Any other non-empty target is refused with
  `target_not_empty`.
- **`--verify`.** This option compares the sources with the state database and changes nothing.
- **Repositories.** A memory store's repository is taken, in this order, from the saved memory
  selection, then an inbox memory binding, then a session's repository through Git. The
  recorded path must hash to the store's key. When no source names it, the import is refused
  with `repository_unresolved` and the key. Supply the path with `--repository KEY=PATH`.

[PROTOCOL.md](../PROTOCOL.md#import-of-python-era-state) defines how each record maps.

### Uninstall

```sh
~/.local/share/koinon/go/bin/koinon uninstall
```

`koinon uninstall [--prefix DIR] [--state-dir DIR] [--agent FAMILY]...` removes these:

- What `koinon setup` added for each agent (all families by default):
  - the MCP entry, through the agent's own CLI, only while it still runs this binary,
    whether it is enabled or disabled;
  - for OpenCode, which has no remove command, the `mcp.koinon` (OpenCode 1) or
    `mcp.servers.koinon` (OpenCode 2) entry in `opencode.json` or `opencode.jsonc`, both when
    an upgrade left both;
  - the `agy` Stop and `ask_question` hooks, and the `agy` status line, whose saved original is restored;
  - the Codex SessionStart hook and the `request_user_input` question hook in
    `$CODEX_HOME/hooks.json` (default `~/.codex/hooks.json`), only while they run this binary;
  - the OpenCode Koinon plugin (`plugins/koinon-identity.js`, identity and `question` hook);
  - the Claude status line (whose saved original is restored), and the Claude `Notification`
    and `AskUserQuestion` hook groups in `<claude config>/settings.json` (only while they match
    this binary);
  - the Grok `[ui.status_line]` entry, whose saved original is restored, and the
    `ask_user_question` group in `hooks/koinon.json` beside Grok's `config.toml`.
- The service file that carries the marker. It is removed only after the manager reports the
  service stopped. When the manager refuses the stop, or still reports the service running,
  uninstall refuses with `service_stop_failed` and keeps the service file and the binary.
- A daemon that still answers on the state directory after the managed services are gone, such
  as one that the install started in the background without a manager, also when the manager
  answers again: the uninstall sends it SIGTERM and waits until it no longer answers, else it
  refuses with `service_stop_failed` (#619).
- In system mode on macOS, the LaunchDaemon plist that carries the marker: `sudo launchctl
  bootout system/<label>`, then `sudo rm`. A plist without the marker is kept, and the error
  gives the commands that remove it (`service_artifact_unowned`).
- The remote dashboard's and the computer link's recorded Serve mappings, after the daemon is stopped,
  only while it still matches Koinon's owned target. Unrelated Serve mappings
  stay. A cleanup failure retains the journal and binary so repeating uninstall
  can finish it; inspect the reported step before retrying. If Tailscale is missing,
  install Tailscale again, then repeat the same uninstall command; the saved
  disabled ownership journal needs no manual edit.
- The binary.
- The `~/.local/bin/koinon` link, only when the install created it (`<prefix>/link`) and it still
  points at the installed binary. Any other link or file there is kept (`"link_result": "kept"`).
- Each `koinon-pickup` skill file (Install, step 7) that still holds this binary's skill, and its
  then empty directory; another content is kept (`pickup_skills`, `"result": "kept"`). The other
  skill entries are removed the same way (`team_skills`).
- Each OpenCode command file whose content still matches its Koinon marker, of any version, and
  then the empty `commands` directory; any other file is kept (`opencode_commands`).

It keeps the state directory and reports its path. A repeated uninstall changes nothing.

## Requirements and manual operation

Fresh installation needs Linux or macOS and the binary for that operating system and CPU.
No Python interpreter is needed. Building from source needs the Go version in `go.mod`.
Git resolves repository identity for shared memory/work and repository launchers; a launcher
reports, and never refuses, other repositories nested in its start directory. Agent setup
requires the selected agent CLI. Codex must support `queue`, `--no-daemon` and the
`mcp_servers.koinon.env_vars` configuration override (verified with Codex CLI 0.161.0).
OpenCode must support its server. Claude background jobs require Claude Code's `--bg` and
`--settings` support. The handoff cycle of an idle Claude session needs Claude Code 2.1.97 or
later, for the status line's `refreshInterval` (#566); setup does not check the version. Grok Build must support `--session-id` and `grok mcp list --json`
(verified with Grok Build 1.0.50); setup reports another version and does not refuse it. The
handoff cycle of an idle Grok session needs Grok's status-line `refresh_interval` (#568,
verified with Grok Build 1.0.50), which Grok reads at startup; start Grok again after `koinon setup grok`.
DeepSeek requires a running harness (live wake verified with DeepSeek Harness 0.2.0-rc.2, #199).

A legacy upgrade additionally needs Python 3.11+ to run the **installed previous release's**
uninstaller. The Go importer reads SQLite itself; it does not import a Python package from
this checkout. Keep the old installation and state until the upgrade has verified the import:
the upgrade reads them, and it removes the previous services only after that check (PDR 003,
Decision 3).

Without a reachable user manager, run the returned `start_command` in a persistent managed
session. The equivalent manual command is `koinon serve --state-dir STATE`; terminate that
owned process gracefully when finished. There is one daemon, not a bridge/notifier pair.
Until a daemon has started with the state directory, launchers and command clients refuse
with `no daemon has started with state directory STATE`. When the daemon has stopped, a
launcher refuses with `no daemon answers at ADDRESS`. The launcher does not start the agent.
Both refusals name how to start the daemon with that state directory, shell-quoted: at the
installed service's address, `koinon install --state-dir STATE` from a login session or `koinon serve
--state-dir STATE` in a persistent managed session. The installed service listens only at the
state directory's port (47671 unless `koinon install --port` recorded another), so at another
address the refusal names only `koinon serve --state-dir STATE --listen IPV4 --listen-v6 IPV6`,
with the address and the other loopback family on its port.
The default install uses no sudo, system service, lingering or permission change; with no user
service manager it reports the manual start command above. The system service that Koinon
supports is the explicit `--system` mode on macOS (PDR 003, Decisions 1 and 2). A host change
such as enabling systemd lingering is a separate operation, outside `koinon install`.

## Configuration and agent access

Add the [recommended native permissions](PERMISSIONS.md) for each family. The file gives
scoped examples, configuration locations and verified syntax checks. On a terminal,
`koinon install` lists the agent families on the computer and offers setup for unconfigured
families and configured families with a missing or outdated question hook. A declined status
line gets direct hook repair. An unreadable status line suppresses the setup offer and is
reported while install proceeds. Install shows the recommended permission rules before asking to
add them. Without a terminal it asks nothing, sets up the `--agent` families and adds no rule.
Native hook trust and optional terminal operations remain separate. Read the installed family guide for the running version.

`koinon setup FAMILY` installs the MCP entry through the selected agent's CLI. Families are
`claude`, `codex`, `agy`, `opencode`, `grok` and `deepseek`; DeepSeek uses the explicit command path
until its MCP support is verified. For OpenCode, setup runs `opencode mcp add` in OpenCode's
global configuration directory (`$XDG_CONFIG_HOME/opencode`, default `~/.config/opencode`) and
reads the entry back from its files (#692): OpenCode 1 writes `mcp.koinon` (checked with
1.18.35); OpenCode 2, whose `mcp add` lists `--global`, gets `--global` and writes
`mcp.servers.koinon` (checked with 2.3.0). Without `--global`, OpenCode 2 writes a project file
in the current directory, which Koinon does not use. Setup reads the files that each version
loads: OpenCode 1 merges the entry's fields from `config.json`, `opencode.json` and
`opencode.jsonc`; OpenCode 2 reads `opencode.json`, then `opencode.jsonc`, whose entry replaces
the earlier one. A later file that disables or changes the entry makes setup fail with that
message. `--opencode-config DIR` selects another global directory: OpenCode 2 gets it as
`OPENCODE_CONFIG_DIR`; for OpenCode 1, which uses `$XDG_CONFIG_HOME/opencode`, DIR must be named
`opencode`.
`--cli ABS_PATH` selects the native CLI and `--binary
ABS_PATH` selects the installed Koinon binary, as given. Without `--binary`, setup records, in
this order (#577): the default installation's binary, `<prefix>/bin/koinon` of the default
prefix, when the running binary is that same file, which is the binary that `koinon install`
configures and `koinon install --plan` checks; else the formula's opt path,
`<brew>/opt/koinon/bin/koinon`, for a binary in a Homebrew keg, because `brew upgrade` and its
cleanup remove the versioned keg; else the running binary. An installation with another
`--prefix` needs `--binary`. If an earlier Koinon ran `koinon setup FAMILY` by hand on a
Homebrew installation, `koinon install --plan` shows `koinon setup FAMILY --binary` with the
installed binary; run it once. It rewrites an unedited Koinon MCP entry and status line. A
status line that you edited stays as it is (`statusline_changed`); change its path yourself.
Permission rules for the new path are offered as before, only after a yes at a terminal; rules
for an old path stay. Setup does not create an agent conversation.
Codex and Antigravity identify the calling conversation on every MCP call. Claude Code
uses the native session environment it gives Koinon's MCP server. OpenCode needs the
managed identity plugin. Older classic Grok uses the MCP server's `GROK_SESSION_ID`.
For the unified Grok and Cursor binary, native routing can identify the nearest host.
Koinon reads the host's owned registry entry, or the host's `--session-id` when that
registry is absent. A parent with only the Grok app marker needs its own registry
row. If two sessions overlap in that host, retry the tool after the session switch
finishes. If an already open Grok session keeps returning `identity_unavailable`
after a Koinon upgrade, restart the agent session so the MCP transport can establish
a fresh host binding. A provider version whose helper lacks both a matching row and
a verified routing argument needs an upgrade. Grok and Claude caller identity work
when the agent executable is renamed (ADR 001, Decision 1).
Start Claude Code, Codex, Antigravity, OpenCode
and Grok Build through `koinon claude`, `koinon codex`, `koinon agy`, `koinon opencode` and
`koinon grok` for participant features. After setup, a
native CLI started directly registers as a plain peer at its first tool call. It can use its
own inbox and repository memory/work, with no participant address, role, succession or
terminal naming (PDR 001, Decision 1). DeepSeek keeps command registration without a launch.

`koinon setup grok` adds the user-scope `koinon` server with `grok mcp add --scope user`,
reports the Grok Build version it saw, and offers to merge Koinon's default `[permission]
allow` rules (Koinon tools, [review checkout cleanup](PERMISSIONS.md#review-checkout-cleanup)
(#836), general development commands (#930), `WebSearch`/`WebFetch` (#933), and any listed whole-command project
check rules (#902)) into `~/.grok/config.toml` (or `$GROK_HOME/config.toml`), preserving
existing user rules and adding no language or tool prohibitions. These merged rules apply in all
workspaces and carry Grok's `*` glob and `WebFetch` limitations (see
[PERMISSIONS.md](PERMISSIONS.md#grok-build) and PDR 003, Decision 4). You can also pass `--allow`
flags to `koinon grok` at launch. Koinon supports Grok's default mode. A session
served by Grok's leader process (`[cli] use_leader` on in Grok's configuration) is refused
with `grok_leader_mode` (#254).

`koinon setup claude` also adds a `Notification` hook group, `'BINARY' hook claude-notification`,
to `<claude config>/settings.json` (default `~/.claude/settings.json`) so Claude permission waits
and usage-limit dialogs push directly to the daemon's monitor event path (#892, #904). Setup and
removal use guarded settings writes that preserve unrelated settings, keep other hooks, and leave
symlinks intact; `koinon uninstall` removes the group only while it still matches this binary.

It also adds a `PreToolUse` hook group with the matcher `AskUserQuestion`, `'BINARY' hook
claude-ask` (#957, PDR 005, Decision 5). For a session registered with Koinon, the hook denies
the chat question tool and tells the agent to put the question on the decision board with
`decision_create`, then continue the work that does not wait. For any other session, or when
the daemon does not answer, the call goes on. Setup and removal keep other `PreToolUse` groups.

It also sets `CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY` to `"1"` in `env` of `<claude config>/settings.json`
to turn off Claude's interactive feedback survey (#1011, PDR 003 Decision 7); `koinon uninstall`
leaves it in place.

During interactive `koinon install`, when Claude is installed and `"autoCompactWindow"` is absent
from `~/.claude/settings.json`, install offers to add `"autoCompactWindow": 1000000` with an
explicit notice of the consequence (larger requests, more cost, and higher latency per turn, #911).
It writes the key only when accepted and leaves any existing value untouched.

`koinon setup codex` also adds a SessionStart hook, `'BINARY' hook codex-session-start`, to
`$CODEX_HOME/hooks.json` (default `~/.codex/hooks.json`). It also adds a `PreToolUse` group with the matcher
`^(request_user_input|request_user_input_async)$`, `'BINARY' hook codex-ask`, which denies
Codex's question tools for a session registered with Koinon and names the decision board, as
the Claude hook does (#957). Setup and removal use guarded settings
writes that keep every other hook: unsafe paths — a symbolic link (`settings_symlink`) or a
non-regular, non-owned, or oversized file (`settings_unsafe`) — are refused before replacement,
and a detected conflicting edit (`settings_conflict`) is kept (PDR 003, Decision 4; #904); if
`hooks.json` is a symlink (for example from a dotfiles repository), replace the symlink with a
regular file or edit its target directly. A group
counts as Koinon's only in exactly the form setup writes; setup leaves one such group, for
this binary, in place of the first, and removal takes out every copy for this binary. Codex runs a new or changed hook only
after you trust it: at its next start it shows "Hooks need review"; choose to trust both
Koinon hooks. Without the SessionStart hook, a participant moves to the thread that `/clear`
started only at that thread's first Koinon tool call, not at its first turn. Without the
question hook, `request_user_input` stays open in a registered session. Run `koinon setup codex`
again after an upgrade that changes these hooks.

`koinon setup opencode` writes `plugins/koinon-identity.js` under OpenCode's config directory
(`$XDG_CONFIG_HOME/opencode`, default `~/.config/opencode`). In `tool.execute.before`, the plugin
adds `koinon_session` to Koinon tool calls and denies OpenCode's `question` tool for sessions
registered with Koinon by checking `POST /v1/sessions/registered` on the loopback daemon using
`KOINON_STATE_DIR` (or `$XDG_STATE_HOME/koinon/go`, default `~/.local/state/koinon/go`),
`KOINON_DAEMON_ADDRESS` (literal loopback only) or the private `port` file, and the private
`secret` file (#957, PDR 005, Decision 5). For any unregistered session, invalid/non-private
state file, non-loopback address, or unreachable daemon, the `question` call proceeds. Run
`koinon setup opencode` again after upgrading from an earlier identity-only plugin to install
the `question` hook; `koinon uninstall` (or `koinon uninstall --agent opencode`) removes either version while unedited.

`koinon setup agy` also makes `'BINARY' hook agy-status` the `statusLine` entry of
`~/.gemini/antigravity-cli/settings.json`, so the agy session's model and context use show in
`peer_status` and the dashboard, and the managed context cycle proves agy's new conversation
after `/clear` from it ([PROTOCOL.md](../PROTOCOL.md#agy-cycle-adapter)). It wraps an existing
entry's command and keeps its other fields; without one, or with an entry that has no command
and no type (Antigravity CLI keeps `{"type": "", "command": "", "enabled": true}`), it sets
`"stack_with_default": true` and agy's own status line stays as it was. A `stack_with_default`
that the entry has is kept. When the CLI adds only `enabled: true` to the wrapper, setup keeps
the marker and updates its saved wrapper to match. The previous entry is saved in the Go state
directory. `koinon setup agy --remove-status-line` or `koinon uninstall` restores it while the
wrapper still matches, including with the added marker. If setup wrapped an originally disabled
Antigravity status line, the managed context check asks you to restore the recorded wrapper if
it was edited, run `koinon setup agy --remove-status-line`, set the restored entry's
`statusLine.enabled` to `true`, and run `koinon setup agy` again. The Antigravity status line
is separate from the Claude status line. Setup skips it when the `antigravity-cli` directory does
not exist. When that directory exists, `koinon setup agy` also sets `showFeedbackSurvey` to
`false` in `~/.gemini/antigravity-cli/settings.json` (#1011, PDR 003 Decision 7);
`koinon uninstall` leaves it in place.

Run `koinon doctor` to check saved Claude, Antigravity and Grok status lines against their
settings files. For a missing hook, run the reported `koinon setup FAMILY` command with the
same state directory and settings. If a settings symlink is managed elsewhere, restore the
saved wrapper in the source that supplies the settings. For an edited wrapper, use the saved
`wrapper` from the record named by `koinon doctor` to restore its fields before running setup
again. In Grok's TOML file, restore only the saved fields of `[ui.status_line]`. For an originally disabled Antigravity
wrapper, follow the removal, enable and setup sequence above. The check itself leaves the
settings and status-line records unchanged.

`koinon install` completes missing or outdated status lines for configured Claude, agy and
Grok, and sets the official feedback survey opt-out for Claude and agy. Status-line completion
preserves wrappers you edited or removed with `--remove-status-line`. When a configured
family has a declined status line, install completes its missing or outdated question hook
directly and leaves the status line declined. Survey opt-out completion also preserves that
choice. The `agents` report lists changes or reports a settings error while install proceeds
(PDR 003, Decisions 4 and 7).

The plan names `koinon setup FAMILY --binary BINARY` for discovered setup work and
`koinon install` for a question-hook or survey opt-out repair with a declined status line.
Unreadable question-hook settings produce an advisory note. A managed settings link is
left alone so the person can check the source that owns it (#963). Antigravity uninstall reports
an unreadable or symlinked hook file and continues removing the daemon.

`koinon setup agy` keeps one `koinon` entry in `~/.gemini/config/hooks.json` with the Stop hook
and a `PreToolUse` group for `ask_question`, `'BINARY' hook agy-ask` (#957). For the registered
agy conversation, it denies the question and names the decision board; any other call goes on.
The file's other entries stay.

`koinon setup grok` also writes `hooks/koinon.json` beside Grok's `config.toml` with a `PreToolUse`
group for `ask_user_question`, `'BINARY' hook grok-ask` (#957). For the registered Grok session
whose `GROK_SESSION_ID` matches the hook input, it denies the question and names the decision
board; any other call goes on. Grok runs a user hook only in a trusted folder. Removal keeps the
file's other groups.

`koinon setup grok` also makes `'BINARY' hook grok-status` the `command` of the
`[ui.status_line]` table in `~/.grok/config.toml` (or `$GROK_HOME/config.toml`), so the Grok
session's model and context use show in `peer_status` and the dashboard
([PROTOCOL.md](../PROTOCOL.md)). It changes only the table's `type` and `command`, wraps an
existing command, and keeps every other line of the file. The previous values are saved in the
Go state directory, and `koinon setup grok --remove-status-line` or `koinon uninstall` restores
them while the entry is still Koinon's. Setup refuses, unchanged, a file that keeps
`ui.status_line` as an inline table or dotted keys. Grok reads the file at startup: start Grok
again after setup. Setup skips the status line when the Grok home does not exist.

`koinon codex` uses `--no-daemon` and forwards the launch environment to its configured MCP
server. `koinon claude --bg [args]` passes a job-specific private settings file and binds
registration to the returned job ID; see [USAGE.md](USAGE.md) for background launch usage.
When upgrading, existing launcher-family sessions without launch associations cannot renew
and expire at their existing deadlines. Their inboxes, acknowledgements, memory cursors and
claims are retained; start subsequent sessions through the launchers without replacing retained
state. [Upgrade from a build without launch admission](#upgrade-from-a-build-without-launch-admission)
gives the procedure.

For two agents of the same family in one repository, assign the additional agent a role
at launch, for example `koinon codex --role review`. The role
selects the participant address `<family>-<repository-label>-<role>`; without a role the
short address is retained. Roles use 1–24 lower-case letters, digits or hyphens, start with
a letter, and cannot consist only of hexadecimal digits and hyphens. Outside tmux, the
launcher names its new tmux session after that address, so each agent gets its own session.
Inside tmux, separate panes can use the same
repository. See [USAGE.md](USAGE.md) for holder conflicts and the maintainer's dashboard choice.
After registration, the held participant address (else the peer name) becomes the session's
tmux name once its host is verified in the pane. If another agent shares that tmux session,
only the own pane title changes. A taken name is retried at later renewals. Outside tmux,
`not_in_tmux` explains why naming did nothing. For `koinon claude --bg`, a single matching
`claude attach SHORT_JOB_ID` client in the user's tmux socket directory supplies the candidate
pane; no client retries and multiple clients rename nothing. A private server outside
`$TMUX_TMPDIR/tmux-<uid>` (else `/tmp/tmux-<uid>`) is not searched. `peers` and the dashboard
show fresh naming results with reasons for the current published name; see [USAGE.md](USAGE.md).
Schema 11 preserves existing aliases and holders as participants without a role; inboxes,
acknowledgements, memory cursors and work claims keep their existing owners.

Launched sessions record their host PID and process start value; MCP reports a tmux socket
and pane only after verifying that the pane holds the host, with the absolute `tmux` it runs.
Schema 28 adds that path to the session record; existing sessions start without one and run
`tmux` from the daemon's `PATH` until they register again (see System mode on macOS). A new native session in the same
host can succeed after the tool-call guard (30 seconds by default), and a new host in the same pane can
succeed once the former host is proven ended. `peers` reports `succession` with the evidence
or refusal. A `holder_active` refusal retries at the next tool call after the daemon's wait;
renewal and observation timers never trigger succession. A fenced old thread needs the
maintainer's dashboard choice. Schema 13 adds host records and succession results without
moving existing inboxes, cursors or claims; missing host records cannot prove succession.
Schema 14 adds the session timing settings with their defaults; a binary from before schema
14 refuses the upgraded database. Schema 15 adds read tracking, per-message notice counts and
the acknowledgement record; a binary from before schema 15 refuses it. After the upgrade, a
message that was notified and is still unacknowledged gets one new notice, because no read
of it was recorded before.

Read `koinon guide --agent FAMILY` at startup and after a manual reset, and
`koinon guide --agent FAMILY --section family` for that family's startup steps. After a managed
reset, pickup uses `koinon guide --agent FAMILY --section managed-cycle`. Find the recipient with
`peers`, read notices through `inbox`, do the work a teammate's message asks for, reply through
Koinon, and acknowledge the messages you handled. Use MCP when available; command examples
and memory/work operations are in [USAGE.md](USAGE.md). Setup and runtime replacement change the
host; run them as the install and upgrade steps above describe.

## Installed skills and setup catalog

The binary carries the canonical skill/setup catalog; installation needs no checkout or
catalog directory beside it. Query it with `library_list`/`library_read`, or
`koinon library list/read --as FAMILY:NATIVE_SESSION_ID` for the existing command path.
See [USAGE.md](USAGE.md#skills-and-setup-catalog) for paging and examples. The version
report's `catalog_digest` identifies the catalog, including its canonical content and
metadata. Every MCP connection and family guide mention the query paths.

Machine-wide skills are the recommended default; project-local adoption is an explicit
alternative. The metadata includes supported destinations and native discovery evidence.
Unknown/unverified native roots support catalog reading; reading is not evidence of an
installed skill. List/read inspect no project or native-home files and record no adoption
decision. Installation and upgrade apply no catalog items; the skills they write, the managed
cycle's `koinon-pickup` and the other skill entries (Install, step 7), are Koinon's own entries,
which load catalog items and are not copies of them (PDR 008, Decisions 1 and 2). Locally
edited files remain as they are.
`library_state` and `koinon library state` inspect declared targets in the calling native
client's verified environment. Codex's effective `CODEX_HOME` selects its machine target;
known same-name shared-user and project discovery copies are checked for collisions.
Unverified roots report an inspection limitation. Machine decisions are shared across
repositories for that family/root; project receipts share the repository's Git common
directory. Schema 21 preserves existing state and adds ordinary bounded machine decisions.
See [the adoption procedure](USAGE.md#inspect-and-adopt-an-item) before applying an item.

### Skills on a computer with no Koinon

Each release from v0.13.0 carries `koinon-skills.tar.gz`, every catalog skill of that
release, with its line in `SHA256SUMS` (PDR 008, Decision 2). On a computer with no Koinon,
`scripts/install-skills.sh` of a checkout or of the release's source installs them for the
person who runs it:

```sh
sh scripts/install-skills.sh vMAJOR.MINOR.PATCH
```

It checks the archive's hash and every entry before it writes, and writes each skill as
`koinon-NAME/SKILL.md`, with only its name line changed, into the roots that `koinon install`
uses: Claude Code's configuration root (`$CLAUDE_CONFIG_DIR`, else `~/.claude`), `~/.agents`
for Codex, and OpenCode's, agy's and Grok's configuration folders when they exist.
`koinon-guide` needs the binary and is not written. Each entry is reported as created,
replaced, unchanged or kept. A symbolic link at the entry file, its folder, the `skills`
folder or the configuration folder is kept; a linked folder above them, such as a linked home,
is written through. (`koinon install` checks only the entry file and its folder.) A
destination that is not a folder or a regular file, such as a folder named `SKILL.md`, stops
the script before it writes any root. The copies do
not update by themselves: run the script again for a new release, or install Koinon, whose
`koinon install` replaces them with its own entries. The steps of a skill that use Koinon tools,
such as messages, work claims and the decision board, need Koinon.

## Launcher paths in launchers.json

After successful `koinon setup claude`, `codex`, `agy`, `opencode` or `grok`, setup records the absolute
native CLI path it resolved in `launchers.json` under the selected Go state root:
`~/.local/state/koinon/go/launchers.json`, or `$XDG_STATE_HOME/koinon/go/launchers.json`.
`--state-dir DIR` selects a different root. The file is a JSON object, for example:

```json
{"claude": "/opt/agents/bin/claude", "codex": "/opt/agents/bin/codex", "agy": "/opt/agents/bin/agy", "opencode": "/opt/agents/bin/opencode"}
```

The root must be owned by the current user and private (normally mode 0700); the file
must be owned by that user, be a regular file with one link, have mode 0600 and fit within
16 KiB. Symbolic links and unsafe existing files are refused without changing permissions.
Setup preserves other families' entries, uses a private `launchers.lock` for concurrent
updates and replaces the JSON atomically. Repeat setup with the same path leaves it unchanged.

An install or upgrade runs setup for each `--agent` family. For another family it records the
CLI only when an earlier setup configured that family for the installed binary (step 6 of
the install). A launcher for a family without an entry records the family's CLI from `PATH`
and reports it; when the CLI is not on `PATH`, it refuses with `no FAMILY CLI is configured
in launchers.json` and names `koinon setup FAMILY` or `--cli ABS_PATH`; see
[USAGE.md](USAGE.md#launcher-paths-in-launchersjson).

To change a recorded path, rerun setup with
`koinon setup codex --cli /absolute/path/to/codex` (or the other family). A launcher searches
`PATH` only when the family has no entry; with an entry it uses the recorded absolute path.
`koinon codex --cli /absolute/path/to/codex` overrides it for that
launch without editing the file. Match `--state-dir` between setup and launches. Uninstall
preserves this state-root configuration along with other retained state.

## State, recovery and compatibility

### Back up the schema in use before upgrading

1. Before replacing the binary you are running, stop the daemon and keep it stopped while you copy
   the state. Use the service manager that runs it:
   - Linux user service: `systemctl --user stop koinon.service`.
   - macOS user agent: `launchctl bootout "gui/$(id -u)/io.github.rwcii.koinon.daemon"`.
   - macOS system service: `sudo launchctl bootout system/io.github.rwcii.koinon.daemon`.
   - Manual service: stop the process running `koinon serve` and wait for it to exit.
2. Copy the entire state directory, including any SQLite sidecar files, to a new directory
   inside a private backup directory you own. Use `cp -a` to preserve modes. Use storage
   outside shared or synced folders. Name the backup for the schema in use before the
   upgrade. For a schema 44 store in the default state location, use:

   ```sh
   umask 077
   backup=$(mktemp -d "$HOME/koinon-schema44.XXXXXX")
   cp -a "${XDG_STATE_HOME:-$HOME/.local/state}/koinon/go" "$backup/state"
   ```

   If you use `--state-dir`, copy that directory instead. Keep the backup until the
   rollback window ends.
3. Continue the upgrade. For a service managed by systemd or launchd, run
   `koinon install` with the upgraded binary and the same installation options. Include
   `--system` for macOS system mode and any custom `--prefix` or `--state-dir`.
   For a manually managed daemon, run your usual `koinon serve` command with the upgraded
   binary and the same state directory.

### Restore the pre-upgrade backup

Stop the daemon as above. Save the upgraded state in a separate private directory and
restore a copy of the pre-upgrade backup to the configured state directory. The backup
contains the secret, signing keys and remote sign-ins as of the copy. Restoring it also
undoes revocations saved after that time.

Before the first start of the release you return to, move any restored `remote-dashboard.json` and
`dashboard-address.json` out of the restored state directory and keep them private. This
keeps both optional listeners off during recovery. Start that release against the restored
state. To roll back from v0.13.18 to an earlier schema 44 release, use the
pre-upgrade schema 44 backup from that release. Run `koinon remote disable`
to end restored remote logins and set a new password with
`koinon maintainer secret set`. Reapply post-backup key changes and revocations before
reconfiguring either listener.

### State directory and compatibility

The Go default state root is `~/.local/state/koinon/go` (or `$XDG_STATE_HOME/koinon/go`). It
holds `state.sqlite3`, the private secret and daemon lock, and the `port` file that `koinon
install --port` writes. Directories are owned by the current UID and private; credentials never
belong in Git or logs. The agent API binds loopback only; the optional network dashboard uses
its separate HTTPS listener. Custom state and agent API address must match
between the daemon, command clients and MCP server; a recorded port matches by itself for every
client of that state directory.
The local dashboard uses one-time login links, or the maintainer secret (`koinon maintainer secret
set`, docs/USAGE.md), a login cookie and CSRF-protected actions. A login ends after 24 hours
without a request, 7 days after it was made, or when the daemon restarts; then log in again
with the secret, or run `koinon dashboard` for a new link. A login on the private remote
surface (`koinon remote`, docs/REMOTE-DASHBOARD.md) instead has a fixed 48-hour
window from sign-in and survives routine restart/upgrade within that window.
First upgrade to remote control v2 requires fresh sign-in. Its versioned remote
session and receipt records add no table. The same release, v0.11.0, moves the store
to schema 38 for messages between computers (#670), and a v0.10.x binary refuses a
schema 38 store, so a v0.11.0 store cannot go back to v0.10.x. v0.12.0 moves the store to
schema 39 for signed maintainer actions (#693), and a v0.11.x binary refuses a schema 39 store,
so a v0.12.0 store cannot go back to v0.11.x. v0.13.0 and v0.13.1 keep schema 39. v0.13.2
moves the store to schema 40 for decision cards that name agents on another computer (#746),
and a v0.13.1 or earlier binary refuses a schema 40 store, so a v0.13.2 store cannot go back to
v0.13.1 or earlier. v0.13.3 through v0.13.7 keep schema 40. v0.13.8 upgrades the store
to schema 41 for sender-session attribution (#883). After the migration, binaries through
v0.13.7 refuse the store. A rollback to v0.13.7 requires a private pre-upgrade schema 40
backup of the state root. v0.13.9 upgrades the store to schema 42
for push-monitor subscription lifetime fencing (#941). After the migration, binaries
through v0.13.8 refuse the store. A rollback to v0.13.8 requires a private pre-upgrade
schema 41 backup of the state root. v0.13.10 upgrades the store to schema 43 for
decision-card `changes` and `review` fields (#955). After the migration, binaries through
v0.13.9 refuse the store. A rollback to v0.13.9 requires a private pre-upgrade schema 42
backup of the state root. v0.13.11, v0.13.12, and v0.13.13 keep schema 43. v0.13.14 upgrades the
store to schema 44 (`#1043`), adding `review_outcomes` and `fix_loop_state` for programmatic
fix-loop detection; after upgrading to schema 44, binaries through v0.13.13 refuse the store, so
rolling back to v0.13.13 requires a private pre-upgrade schema 43 backup of the state root.
v0.13.15 through v0.13.18 keep schema 44. See the backup and rollback steps above.

Schema 29 originally added the secret's salted-key table; upgrading a pre-secret store
starts with no secret set.

The daemon applies supported Go schema migrations transactionally and refuses an unknown
future schema. `koinon status` reports health, storage, delivery and retention counts. The
daemon deletes acknowledged messages 30 to 60 days after their acknowledgement, and expired or
retired sessions 30 days after their activity ended, when they hold no unacknowledged message
and no live claim. Unacknowledged messages, memory entries and work items are kept by these
rules; a purge mark, from the dashboard or `koinon sessions purge`, deletes a session with its
whole inbox at the next sweep, which `koinon maintenance sweep` runs at once (docs/USAGE.md). Correct the
reported condition before using `koinon recover` for blocked storage. Capacity refusals
preserve existing records; a failed or timed-out request alone does not prove a write failed.
Use the same idempotency key and deadline to resolve uncertain writes within their horizon.

`koinon recover` asks a running daemon to end a storage block, after you corrected its cause.
When no daemon answers, `koinon recover` and `koinon status` fail with `daemon_unavailable` and
name the installed service mode (`service`: `system`, `agent`, `systemd` or `manual`) and the
`restart_command`: `sudo launchctl kickstart -k system/io.github.rwcii.koinon.daemon` in macOS
system mode, `launchctl kickstart -k gui/<uid>/io.github.rwcii.koinon.daemon` for the launchd
agent (which needs your desktop login session), `systemctl --user restart koinon.service` on
Linux, or the `koinon serve` command when no service is installed. Koinon prints the command
and never runs `sudo` itself. Both commands use loopback HTTP, not launchd, so they work over
SSH; in system mode the daemon also runs without a desktop login.

After an outage longer than the session lifetime, a running agent session does not need a
restart. `koinon mcp` registers it again with the same identity at its next tool call, or at
its next renewal when it is idle, and it takes back its participant address when no other
session took the address meanwhile. When another session took it, that holder change retired
the old session, which then stays retired.

The daemon writes one JSON line to standard error for each lifecycle event: `start` (version,
state directory, listeners), `stop` with its `reason` (`signal` and its name, `canceled`,
`error` with a fixed code, `lock_held`, or `binary_changed`, which exits non-zero so that the
service manager starts the new binary), `lock_wait` and `lock_acquired`. The lines hold no
secret, message body or session ID. On macOS the launchd agent writes them to
`~/Library/Logs/koinon/daemon.log` (directory mode 0700). Installation refuses an existing log
directory that is not private to this user (`service_log_unsafe`) and does not change it. On
Linux the lines are in the user journal (`journalctl --user -u koinon`). Read them to find when and why a daemon stopped. `koinon
status` reports the daemon's `pid`.

Only one daemon holds the daemon lock. The service starts the daemon with `--lock-wait 60s`: a
second daemon, for example a service started while a manual `koinon serve` runs, waits up to 60
seconds for the lock and then exits with status 0 and `lock_held` in the log. The launchd agent
and the systemd unit do not restart a clean exit, so it stays stopped instead of restarting
every few seconds. A manual `koinon serve` without the flag still fails at once.

Memory and work share the daemon database, with one logical store per resolved Git common
directory, including worktrees. Snapshot pages and deltas still require explicit
acknowledgement. Work claims are advisory leases. See
[PROTOCOL.md](../PROTOCOL.md), [the work contract](WORK-ITEMS-V1.md) and
[Go storage limits](WORK-ITEMS-GO-STORAGE.md). Python-era implementation evidence under
historically marked documents is retained for migration provenance, not as an active recipe.

For a renamed Tailscale host that retains an old-name Serve root, follow
[name-change recovery](REMOTE-DASHBOARD.md#name-change-recovery), run remote disable,
then repeat uninstall. The old network/name may need its account owner; Koinon
retains the disabled journal until that mapping can be inspected and removed.
