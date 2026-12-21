# Koinon protocols

## Go daemon core

The Go daemon is the Koinon runtime. Its HTTP API uses a
private user secret from the selected Go state root, passed in `Authorization: Bearer SECRET`.
No API endpoint is anonymous. Each agent API listener must be a literal loopback address; foreign
browser origins and non-loopback Host headers are refused. The API accepts no browser cookies.
The daemon listens on `127.0.0.1` and `[::1]` at the port that the state root's `port` file
records, 47671 when there is none; `koinon install --port N` writes that file, one decimal
port and a newline, and `koinon serve --listen` or `--listen-v6` replaces one listener. A
client takes the daemon address from `--address`, else from `KOINON_DAEMON_ADDRESS` when
`KOINON_STATE_DIR` (or, unset, the default) names the same state directory, else
from `127.0.0.1` and the recorded port; a `port` file that holds no valid port is refused
with `port_invalid` (docs/INSTALL.md). A launcher sets `KOINON_DAEMON_ADDRESS` for its agent
only when the launch address is not the state root's installed address, and `koinon mcp`
without `--address` resolves the address for each daemon call, so both follow a new recorded
port.

An optional separate dashboard HTTPS listener is configured by `koinon install
--dashboard-address HOST:PORT`, or removed by `--dashboard-address none` (#624;
DASHBOARD-LAN-624 in ADR 001, Decisions 2 and 4). The private `dashboard-address.json` file
contains `host`, the selected local `ip`, and `port`. A literal IP must belong to this host
and be non-loopback, non-wildcard and non-multicast. An FQDN must resolve to a local address.
IPv6 link-local addresses need an interface zone, which this setting does not carry, and
are refused with `dashboard_address_invalid`, also when they are an FQDN's only local answers.
IPv4 link-local addresses and routable IPv6 addresses remain supported. With an invalid saved
setting, the refusal names `dashboard-address.json` and gives a replacement or removal command
for the same state directory; unsafe ownership, mode or links must be corrected first.
Several local answers choose one in canonical sorted order. Installation resolves it again;
daemon starts use the saved IP and requests use no DNS. Invalid input is
`dashboard_address_invalid`, unresolved or unavailable addresses are
`dashboard_address_unavailable`, and an invalid private setting is
`dashboard_configuration_invalid`. At a terminal, a first install asks for the setting; its
local-only answer, and `--dashboard-address none`, are saved in the private, owner-checked
`dashboard-local.json` (`{"choice":"local"}`), which only the installer reads; the answer
"this computer and your tailnet" (#665) saves it too, then enables remote access with its
port and reports `remote` (`https_port`, and `url`, or `error` and `step`). The dashboard's
authenticated `dashboard-access` action (`mode` `tailnet`) enables remote access with the
saved port, saves `dashboard-local.json`, removes `dashboard-address.json` and closes the
network listener after its own response; a failed enable changes neither file, and a failed
write keeps the listener open (`dashboard_access_partial`). `koinon remote configure` (#685) reads
the same files and the daemon's status, and changes the answer with the same steps in one
order: remote disable, the two files, one daemon restart, then remote enable; it refuses
before the first change, and a failed step stops it with `dashboard_change_incomplete`. After a secret
set at those questions, the install restarts the daemon once; a failed restart reports
`dashboard_network.code` `dashboard_restart_failed` with its step, and the install fails with
`daemon_restart_failed`.

The network listener has no agent API or MCP routes. It uses TLS 1.2 or later and a self-signed
certificate with the selected IP and configured FQDN in its SAN. The private
`dashboard-tls.pem` contains its certificate and key, mode 0600 and owner-checked; starts reuse
it, and a changed identity or expired certificate generates a replacement. A missing secret
skips the bind with `dashboard_secret_required`, and a secret state that cannot be read with
`dashboard_secret_unavailable`; a `dashboard-tls.pem` that cannot be used or replaced is
`dashboard_certificate_invalid`. Status gives the secret/start steps; once the
secret is set, `dashboard_restart_required` names `koinon install` as the next step. A failed
bind or unavailable pinned IP leaves loopback available, with the address and error in the
daemon log. The loopback status and login-link reply include nullable `dashboard_network`:
`address`, `bind`, `url`, `sha256_fingerprint` when known, `code`, and optional `error` and `step`.
Status reads also check that a running listener's pinned IP still belongs to this host; if it
went away, only the network server closes and the loss is logged once. An install retries a
previously failed network listener even when its binary and saved address did not change.
The secret and state files are user-owned regular files, mode 0600; the state root is private.
Secrets, runtime session identifiers and response bodies stay in the state directory, outside
repositories.

An additional optional browser surface is managed by `koinon remote enable|status|disable|configure`
(ADR 002, PDR 010). Tailscale Serve supplies private HTTPS on the host's `.ts.net`
name and forwards to a dedicated `127.0.0.1` HTTP listener. That listener serves
only the dashboard and static assets, with `/` redirecting to `/dashboard/`, and the two
signed maintainer routes `POST /v1/maintainer/signed/session` and `POST /v1/maintainer/signed`
(Signed maintainer actions, Sessions); every other `/v1/` path is absent. It accepts the exact
configured external Host and validates
dashboard write Origin against the saved HTTPS origin, ignoring proxy identity and
forwarding headers as authority. The existing LAN HTTPS listener is independent.

The private, owner-checked mode-0600 `remote-dashboard.json` records version,
enabled state, ownership intent, external origin, and the loopback target port.
Enable checks existing Serve use before recording new ownership intent and
uses targeted persistent background setup. Disable closes the listener and
invalidates remote sessions first, then journals its state (the surface stays closed
when the journal cannot be written), then removes only the
exact owned root target with explicit `--set-path=/`. An unavailable dependency
or changed mapping retains the journal for diagnosis and retry; it never causes
a Serve reset or removal of unrelated mappings. Starts restore the listener and
retry the dependency while it becomes available; an occupied saved port is
reported instead of changing the port. Upgrade retains the configuration;
uninstall removes its owned mapping after stopping the daemon. See
[remote setup](docs/REMOTE-DASHBOARD.md).

The link between the maintainer's Koinon computers (#670, ADR 002 Decision 4, LINK-670-PAIR)
is part of Remote. Its files are private, owner-checked, mode 0600 and written atomically:
`link-key.pem` holds the daemon's Ed25519 key and a self-signed certificate, renewed with the
same key, so the pin (SHA-256 of the SubjectPublicKeyInfo, hex) does not change; `link.json`
holds the version, the advertised name, the link port, at most 64 pairs (ID, advertised,
override and effective names, pin, tailnet name, Tailscale addresses, port, state `pending` or
`paired`, role `inviter` or `joiner`, created time) and at most 16 open invitations as SHA-256
hashes of their secrets with their expiry. The valid invitations are the ones that the daemon
holds in memory for the open link: closing the link (Remote disable, a restart) revokes every
earlier invitation, also when `link.json` could not be updated, and Remote disable then reports
that write error. `remote-dashboard.json` adds `link` (the link port
and the loopback target) and `link_owned`, under the same write-ahead ownership rules as the
dashboard mapping. Setup (`link-name`) validates the name (lower-case letters, digits,
hyphens and dots, at most 253 bytes, labels of 1 to 63 bytes with alphanumeric ends) and the
port (1 to 65535, not the dashboard's HTTPS port; 47672 by default), checks the port with
Serve (a new port, or the saved port of a rename) before it saves anything, journals the
mapping, opens a `127.0.0.1` TLS listener and adds `tailscale serve --bg --tcp=PORT
tcp://127.0.0.1:N`. If the initial check finds the requested port in use, setup returns
`tailscale_serve_conflict` (409) and its next step. The saved name, port and mapping stay as
they were (#788). A failed step after the save puts the saved name and port back, except
after the new mapping is journaled (a first setup or a changed port). A failed removal of the
old mapping also opens the old link again. If the old mapping was removed and writing the
journal fails, the listener stays off. If Serve still has a TCP entry for the old port,
removal returns `link_old_mapping_changed` (409) when the entry differs from the journaled
forward or a foreground Serve session also holds that port. A missing TCP entry lets the
port change proceed.
If Serve takes the requested port between the check and the attempt to add the new mapping,
a first setup or port change can still return `tailscale_serve_conflict` after the journal write.
Link status then shows the requested port. The daemon's standard error response for a
Tailscale diagnostic carries its code and next step (409). The dashboard link-name action
also records the diagnostic code in its audit refusal. Its `tailscale_serve_conflict` notice
gives recovery advice and directs the user to link status for the current saved values.
A diagnostic without its own notice text appears by code. Remote enable and restore open
the listener, then the mapping; remote disable closes link connections and the listener and
cancels open invitations, then removes the mapping; pairs stay. A disable whose record
write fails keeps the link closed.

The listener takes TLS 1.3 only, with a client certificate required and session tickets off;
`VerifyConnection` admits a paired or pending key, or any key while an invitation is open, and
refuses every other key in the handshake with the `bad_certificate` alert, before any
application data, and records it as the last refused key. On the TLS stream each frame is a
4-byte big-endian length and a JSON object (`op`, `body`, or `error` and `detail`), at most 128
KiB (1 MiB for `maintainer` and its reply `maintainer-ok`, and for the reply `board-ok`), with
unknown fields refused; a connection carries at most 64 frames. The operations are
`directory` and `name-update` (below), `deliver` and `cancel` (Messages, below), `notice`
(Decision notices, below), `board` (Decision board over the link, below), `maintainer`
(Signed maintainer actions, Other computers),
`pair-hello` (`secret`, `name`, `dns`, `ips`, `port`; only an unpaired key with an open
invitation's secret, which is used at once; the reply `hello-ok` has the pair `id` and `name`),
`pair-confirm` (`id`), `ping` (`id`), `unpair` (`id`), and `introductions`, `introduced` and
`introduce` (Introductions, below). Each open of the link starts a generation: a
connection is attached to it before its handshake (inbound) or before its handshake ends
(outbound), and the close ends every dial, handshake and connection of that generation at
once. Each join, unpair and monitor pass keeps the generation in which it began, through its
Tailscale read, connection and retry: work of a closed generation never connects, attaches or
commits in a later one. With the link closed, the daemon opens no
outbound connection: an unpair is then local, and the other computer learns it at its next
connection. The client dials a pair's saved
Tailscale addresses with its pin checked in `VerifyConnection`. When `tailscale status --json`
reports `TUN` false (userspace networking), the host has no route to tailnet addresses, and
each dial runs `tailscale nc HOST PORT` and carries the connection over that command's standard
input and output (#688); the mode is read at most once a minute, a failed read keeps the last
answer, and `koinon link status` reports `transport` `tailscaled`. When no saved address
connects, the client reads `tailscale status --json`, takes the addresses of the peer whose full tailnet name matches
exactly, and saves new addresses only after a connection with the pinned key. A wrong pin is
`link_key_mismatch`, at once, at no other address. The invitation is `koinon-link-1:` and
base64url JSON (`v`, `dns`, `ips`, `port`, `pin`, `name`, `secret` of 128 bits), at most 2,048
bytes, valid 10 minutes. A join checks the pin before it sends the secret; a refused key is
`link_invitation_refused`. Refusals: `link_remote_required`, `link_setup_required`,
`link_name_invalid`, `link_name_used`, `link_port_invalid`, `link_old_mapping_changed`,
`link_invitation_invalid`, `link_invitation_self`, `link_invitation_refused`, `link_already_paired`,
`link_key_mismatch`, `link_unreachable`, `link_limit`, `link_pair_not_found`. A pair is shown as
`connected` for 3 ping intervals after an authenticated connection of the open link's
generation, `offline` (with the error), `pending`, or
`rejected` (`link_key_mismatch`, or `link_key_refused` when the other computer refused this
key). An observation counts only in the generation of its connection: one that ends after
its generation closed is dropped.

The directory (#670 chunk 02, LINK-670-WHAT items 2 and 3): `directory` (`id`, the pair ID) is
answered only for a paired key whose pair has that ID, with `directory-ok`: `name` (the
advertised name) and `entries`, each `name` (peer name), `address` (the held participant
address, or absent), `family`, `role`, `repository` (the repository directory's base name,
never a path), `activity` and `activity_at` (the daemon's own current activity observation and
its time in milliseconds); every active agent session that can receive, sub-agents included,
not the maintainer, ordered by family and name, at most 256 entries and 48 KiB, with
`truncated` true when some were left out. After each successful `ping` the monitor asks for
it; the reply commits only in the generation in which the pass began and for the same pair ID
and pin, and is kept in memory per pair with its time; unpair drops it, and a closed link keeps
it, marked stale. A reply whose `name` differs from the pair's advertised name updates it, as
`name-update` (`id`, `name`) does: a computer whose name changes sends it to each paired
computer, best effort, and the receiver sets the pair's advertised name and, without an
override, its effective name or the next free `NAME-N`, in one write that changes no other
pair. Entries with a malformed field are dropped. Every inbound operation that writes
(`pair-hello`, `pair-confirm`, `ping`, `unpair`, `name-update`) commits only while the generation
of its connection is the open link's; a name-update from this computer goes in the generation
that the setup left open.

Introductions (#683, LINK-GROUP-JOIN): a join saves its pair with `asking` true. After
`pair-confirm`, the joining computer sends `introductions` (`id`, the pair ID) in the same
exchange, and again after each successful `ping` while `asking` holds, with no time limit. The
inviting computer answers only for a paired pair of its own invitation with that key
(`link_pair_not_found`). Its first answer for the pair adds to `intros`, in one `link.json`
write with the pair's `introduced`, one introduction for each other paired pair: `id` (a new
pair ID), `new` and `old` (the two pair IDs), `new_sent` and `created`. All are added or none:
at most 256 wait, and an answer that needs more is refused with `link_introductions_full`. The
reply `introductions-ok` has `introductions`: for each introduction that the joining computer
has not acknowledged, `id`, `name` (the advertised name), `dns`, `ips`, `port` and `pin` of the
other computer. The joining computer stores each as a paired pair with that ID, its effective
name or the next free `NAME-N`, and `via` (the pair ID of the computer that introduced it),
and records each listed ID in the asking pair's `seen`; an ID that is already in `seen` is
never added again, so a repeated answer cannot undo an unpair. It skips an entry whose key or
ID another pair has, an invalid entry, its own or the sender's key, and, at 64 pairs, the rest.
Then it sends `introduced` (`id`, its pair's ID; `ids`, the introductions that it holds):
those get `new_sent`, the others are dropped; the reply is `introduced-ok`, after which the
joining computer clears `asking` and `seen`, as it does after an empty list or after
`link_operation_unknown` from an inviting computer of an earlier version (which makes no
introductions). The join's result has `introduced` (the names), `introductions_waiting` while
`asking` holds, and `introductions_skipped` (the entries left out at 64 pairs). For each
acknowledged introduction, the inviting computer sends `introduce` (`id`, `name`, `dns`,
`ips`, `port`, `pin` of the new computer) to the other computer, from a single delivery that
runs after each acknowledgement and each monitor pass of the open generation. It checks that
the introduction and both pairs still exist and writes the frame under one lock, which every
unpair and leave takes after its write: no introduction of a removed pair is sent after the
unpair returns. The receiver accepts `introduce` only from a paired key
(`link_pair_not_found`), refuses its own and the sender's key and a malformed entry
(`invalid_request`) and a full pair list (`link_limit`), and answers `introduce-ok` with
`added`: true when it stored the pair, with `via`, false when a pair already had that key. Any
answer or refusal ends the introduction, except `link_remote_required`; a connection failure
keeps it for the next pass, with no expiry. Unpair, cancel and leave drop the introductions of
the removed pairs; one whose pair is gone is dropped. `koinon link status` shows
`introductions` (the count that wait) and, for each pair that an introduction made,
`introduced_by` (the effective name of the introducing pair while it exists). `link.json`
without `intros`, `via`, `asking`, `seen` and `introduced` stays readable by earlier versions.

`NAME@COMPUTER` is split at the last `@`: NAME has 1 to 256 bytes and no `@`, COMPUTER has the
advertised-name grammar, and the address has at most 510 bytes; a recipient without `@` is
local. `POST /v1/peers` and the maintainer's `peers` add a row for each cached entry: `name`
NAME@COMPUTER with the peer name, `address` NAME@COMPUTER with the held address or the peer
name, `remote` true, `computer`, `seen_at` (milliseconds), `stale` when the directory is older
than 3 ping intervals or was read in an earlier generation, the link is closed or the pair is
not observed as connected in the open generation, `directory_truncated`, `family`, `role`,
`repository`, `activity_state` and `activity_at`. `POST /v1/peers/status` and `peer-status`
answer NAME@COMPUTER from the cache (by peer name or address), with `observed_at` the
directory's time and the activity observation with source `remote`, or
`link_computer_unknown`, `peer_not_found` or `link_address_invalid`; they open no connection.
Messages (#670 chunk 03, LINK-670-WHAT items 1, 3 and 4, LINK-670-OFFLINE).
`POST /v1/messages/send` to NAME@COMPUTER checks the body and the caller, refuses
`link_computer_unknown` (no pair has that name; no lookup, no connection) or
`link_address_invalid`, and otherwise stores the message in this daemon's outbox before it
answers: `message` has `recipient` NAME@COMPUTER, `delivery_state` `queued`, `link_id` (the
cross-node ID, 32 hex characters), and `id` and `seq` 0. NAME is resolved by the other
computer. With `reply_to` (a received message's `id` that the caller can read in its own or
its held participant's inbox), the reply goes to that message's sender on the pair it came
from; `to` is then empty or that NAME@COMPUTER (`link_reply_target` otherwise, or for a message
the caller cannot read); a pair that was unpaired since, also one paired again under the same
name, refuses `link_reply_pair_gone`; a message from this computer refuses `link_reply_local`.
The outbox holds at most 1,000 unfinished messages and 16 MiB of their bodies for each paired
computer, and 10,000 and 64 MiB in all; a send over a limit is refused `link_queue_full` and
nothing queued is dropped. `POST /v1/messages/outcome` with `link_id` in place of `message_id`
(exactly one of them) reads the state for the session that sent it, or the current holder of
the participant address that sent it, otherwise `link_message_not_found`: `queued` (here, not
yet answered), `received` (the other computer stored it in an inbox; its wake, read and ack
stay there), `refused` with `delivery_reason` (`peer_not_found`, `alias_unheld`,
`recipient_inactive`, `link_origin_refused`, `link_recipient_local`), `cancelled`, or
`may_have_been_delivered`. The
maintainer's `send` and the dashboard's send to NAME@COMPUTER answer `link_maintainer_remote`
(LINK-670-WHAT item 5). Recipient fields take 510 bytes.

One worker for each paired computer delivers that pair's messages in send order while the
link is open, one at a time, on the pair's stream (the pair ID; a new pairing is a new
stream). A message gets the stream's next sequence when it becomes the head; the sequence and
`digest` (SHA-256 over the length-prefixed sequence, cross-node ID, recipient, sender, family
and body) are bound to it and never reused. Before each frame write the head is stored as
`may_have_been_delivered`, so a crash, a Remote disable or a closed generation after the write
never shows it as queued again. `deliver` (`id` the pair, `seq`, `xid`, `recipient`, `sender`
the sender's name on its computer, `family`, `body` as bytes in base64, `digest`) and `cancel`
(`id`, `seq`, `digest`) are answered with `deliver-ok` (`id`, `seq`, `digest`, `result`,
`reason`); the sender takes only an answer whose three values match its head. The receiver
answers only a paired key for its own pair ID, in the open generation, and keeps for each
incoming stream its high-water mark, the last result and the last digest:

- at high-water + 1, one transaction stores the result, the digest and the new mark: `received`
  with the inbox row (sender `NAME@COMPUTER`, `origin` `link`, the sender's family, which must
  be an agent family: an empty one, the maintainer's, overwatch's or the daemon's own is
  `refused` `link_origin_refused`), or `refused` for an unknown, unheld or inactive NAME, or
  `link_recipient_local` for a NAME that is not an agent's inbox, such as `maintainer`
  (LINK-670-WHAT item 5); a `cancel` stores `cancelled` and inserts nothing;
- at the mark, the stored result again, when the digest is the stored one;
- below it, `stale`, which resolves nothing; a gap, a changed digest, or a cross-node ID that
  an inbox row of the pair already holds is `link_protocol_error`, and nothing is stored;
- a busy or full store answers `retry` and stores nothing.

A refusal settles its message and the next one goes. `retry` and a lost or mismatched answer
leave the head in place: it is sent again with the same sequence and digest after a wait of
1 second, doubling to 60 seconds. A head that was already `may_have_been_delivered` before an
attempt keeps that state until a matching `received`, `refused` or `cancelled`, so a `retry`
never hides a delayed earlier attempt. The maintainer's cancel (`link-cancel-message`, the
dashboard's **Cancel**) ends a message without a sequence at once (`cancelled`); a head with a
sequence shows `may_have_been_delivered` and is resolved by `cancel` for its sequence: the
stored result decides, so a body that arrived first stays `received`. Later messages to that
computer wait until then. Unpair cancels the pair's messages without a sequence (reason
`unpaired`), leaves an attempted head `may_have_been_delivered` and deletes the pair's
streams; each open of the link finishes this for a pair that the link state no longer lists.
A retired message is finished and never a head again, and a worker whose pair is no longer in
the link state stores nothing more and sends no further frame. Remote off pauses delivery
only; a restart keeps the queue, its order and its IDs. The worker
connects again before a connection's frame limit. Finished outbox entries are deleted 30 days
after their result; unfinished ones never age out. Inbox ack, message retention and purge do
not touch the streams. A rename of a pair changes the shown sender of its received messages.

Decision notices (#746 chunk 02). Each pair has a second ordered stream, `notice`, with its own
worker and connection, so notices and direct messages never wait for each other. A notice
(Schema 40, `decision_notices`) is sent as `notice` (`id` the pair, `seq`, `xid`, `digest`,
`reference`, `recipient` the NAME, `address` as the card names it, `event`, `revision`, and for
a `verdict` event `verdict_id` and `verdict`), answered with `notice-ok` (`id`, `seq`,
`digest`, `result`, `reason`). The `digest` is SHA-256 over the length-prefixed sequence,
revision, verdict ID, cross-node ID, reference, recipient, address, event and verdict. A notice
holds no card text; a frame at every field bound is a few KiB. The sequence, the attempt
before the write, `retry`, a lost answer, the high-water rules, unpair and the generation
fence are those of messages. The receiver resolves NAME as for a message and stores one inbox
row: `sender_family` `link` (reserved: no agent, maintainer or overwatch has it, and no frame
or send can choose it), sender `decision-board@COMPUTER`, `origin` `link`, `system_kind`
`decision_notice`, a body that names the card, the event and the card's computer with its
pair ID (and, for a verdict, the `decision_ack` call with that pair), and the typed `decision_notice`
(`reference`, `computer` the current name of the card's computer, `pair`, `event`, `revision`,
`verdict_id`, `verdict`, and `get`, `REFERENCE@COMPUTER`); or `refused` with `peer_not_found`,
`alias_unheld`, `recipient_inactive` or `link_recipient_local`. A rename keeps the sender and
the typed computer current. `send` with `reply_to` set to a notice is refused with
`link_reply_notice`, and nothing is queued. A computer at an earlier release answers
`link_operation_unknown`: the pair's live notices show `unsupported` with that reason and keep
their sequence and digest, and the worker tries again after its wait, so the notices arrive
by themselves after that computer's upgrade. The origin's `decision_get` shows each remote
recipient's newest notice state as `notice` and its reason as `notice_reason`, and each verdict
delivery its own verdict notice's.

Decision board over the link (#746 chunk 03). The card lives only on its own computer; an
agent on a paired computer reads and acknowledges it there, and nothing of the answer is
stored on the agent's computer. The agent's computer sends `board` (`id` the pair, `op` `get`,
`list`, `pending` or `ack`, `names`, and `reference` for `get`, `after` and `limit` for `list`
and `pending`, `verdict_ids` for `ack`). `names` are the caller's peer name and the
participant address it holds, which the agent's computer takes from the admitted caller: one
or two, each at most the address bound and with no `@`. `verdict_ids` are 1 to 32 IDs of the
card's computer, and `limit` is at most 100; any other request, also one with `edit` or
`verdict` as its `op`, is `invalid_request`, and the request frame stays at 128 KiB. The card's
computer answers only for its rows of this pair whose remote name is one of `names`, under the
link lock from the pair check through the read or the acknowledgement's commit, so an unpair
or a Remote off that comes first leaves no later answer or acknowledgement. `get` returns the
card as the local `decision_get` does, only while it names one of `names` now; any other
reference is `not_found`. `list` pages the cards that name one of `names` now, with the local
page bounds. `pending` pages the queued verdict deliveries to `names`, each `entry` from the
verdict's own snapshot, so a recipient that an edit removed keeps its earlier verdicts and no
later card text. `ack` acknowledges those deliveries in one ordinary write and answers
`acknowledged` and `already` (IDs of these names acknowledged earlier); an ID of another
recipient is in neither. The answer is `board-ok`, at most 1 MiB: a card at every field bound,
with its verdict snapshot, 32 recipients and their deliveries, in the worst JSON escaping,
fits. A computer at an earlier release answers `link_operation_unknown`, which the agent sees
as `link_unsupported`. One budget of 8 seconds, inside the local request's own deadline,
covers the whole call: the caller's names, every lock wait, the dial, the TLS handshake and
the exchange; a cancel of the local request ends it at once, and a call that gives up before
its write never sends it later. After the connection is made, the pair is checked again, so an
unpair during the dial is `link_computer_unknown`. A failure before the request frame is
written is `link_computer_offline` (`details`: `computer`, `pair`, `reason`) and nothing was
sent; a definite refusal of the card's computer
keeps its code; any other failure after the write began is `link_uncertain`, and an
acknowledgement may have been stored: a retry is safe and reports it in `already`.

The table lists the core routes. The sections of each feature describe its own routes: context
and cycles, rooms, decisions, work items and checkouts, cleanup and maintenance, the library,
and maintainer keys.

| Route | Operation |
| --- | --- |
| `GET /v1/status` | Daemon readiness, the release `version`, `pid`, listeners, schema, session counts, storage, content-free wake health and `maintainer_secret_set`. The `koinon status` CLI adds `cli_version`, and when `cli_version` differs from `version`, adds `version_mismatch: true` and `next_step` from `install.PlanSteps` with `Version` and any explicit `--state-dir` (#782). `koinon version --check` adds `latest_release` and `update_available` (SemVer 2.0.0 precedence; `false` for development builds) on explicit request. The dashboard records the daemon executable's SHA-256 at start and hashes only recognized Koinon binaries at known install paths without executing any process or planner: at the daemon's own install path a differing SHA-256 shows the path, version when available, and `koinon install --plan`, while at another known path a binary is shown only when its version is strictly higher than the running daemon's version (lower, equal, or unknown versions are hidden, and development daemons hide other paths; #782, #936). |
| `GET /v1/sessions` | Up to 1,000 records ordered by family and ID; `truncated` reports more records. |
| `POST /v1/sessions/register` | Register or reactivate one session identified by `(family, id)`. |
| `POST /v1/sessions/renew` | Renew an active session's expiry. |
| `POST /v1/sessions/retire` | Mark an active session retired, retaining its record. |
| `POST /v1/peers` | Each session's `name`, held `alias`, `family`, `state`, `repository`, optional `role` and `address`, true-only `holds_address` and `subagent`, and optional `succession` and fresh `naming`, for an active caller; never a wake target, directory or session ID. Optional `same_repository` keeps local rows in the caller's repository and keeps only the caller's row outside a repository. Optional `active` keeps active rows. Both filters apply in SQL before the 1,000-row discovery cap (#913), so `truncated` reports whether more than 1,000 matching local sessions exist. The caller's own row always stays, marked with true-only `self` (#909). When the list is truncated, the caller's row follows the listed rows, before the maintainer row. |
| `POST /v1/peers/status` | Resolve a published peer name or held alias and read public identity plus observed model, context and activity for an active caller. |
| `POST /v1/messages/send` | Store one message for the session that a peer name or alias names, or queue one to NAME@COMPUTER on a paired computer; `reply_to` answers a message from another computer on its pair. |
| `POST /v1/inbox/read` | Read session and held participant inboxes after their independent sequences. |
| `POST /v1/inbox/ack` | Acknowledge handled session and held participant messages through independent sequences. |
| `POST /v1/messages/outcome` | Read the delivery and acknowledgement state of a message the caller sent, by `message_id`, or by `link_id` for a message to another computer. |
| `POST /v1/wake/agy-stop` | Offer an unhandled notice for this Antigravity conversation at its native Stop boundary (including during pane retry backoff after a no-Enter attempt). |
| `POST /v1/launches` | Retain a launcher target and return its generated launch ID. |
| `POST /v1/launches/job` | Record a pending Claude background launch's native job ID once. |
| `POST /v1/launches/retire` | Delete a pending background launch with no recorded job ID. |
| `POST /v1/memory/record` | Record an entry in the caller's repository memory store. |
| `POST /v1/memory/sync` | Read a snapshot page or a delta batch; never moves a cursor. |
| `POST /v1/memory/ack` | Acknowledge a fully issued snapshot or a delta through a sequence. |
| `POST /v1/memory/recall` | Find live entries whose body contains a query, newest first. |
| `POST /v1/memory/status` | Report the store's head, floor, usage, limits, lifetimes and consumers. |
| `POST /v1/library/list` | Page embedded skill/setup catalog metadata for the active caller's family. |
| `POST /v1/library/read` | Read one catalog item's canonical content and family-specific metadata. |
| `POST /v1/sessions/observe` | Record allowlisted observations (model, context, activity, terminal) for an active session; see "Dashboard and session observations". |
| `POST /v1/sessions/registered` | Read-only: `{family, session_id, claude_reporter?}` returns `registered`, true only for an active, unretired, unexpired agent session; the `maintainer` family or an invalid key is refused with `invalid_request`; a post-`/clear` Claude hook is resolved through its host process as for observations. The question-tool hooks of Claude Code, Codex, Grok, agy and OpenCode read it (#957). |
| `POST /v1/cycles/agy-witness` | Give one agy status-line conversation with its reporting hook process (`conversation`, `reporter` with `pid` and `start`), kept only for the agy cycle whose pinned host is the reporter's nearest native host; see "agy cycle adapter". |
| `POST /v1/cycles/grok-witness` | Give one Grok status-line session with its reporting hook process (`conversation` is the session ID; `reporter` with `pid` and `start`), kept only for the Grok cycle whose pinned host is the reporter's nearest native host; see "Grok cycle adapter". |
| `POST /v1/dashboard/links` | Issue a one-time dashboard login link (`path`, `expires_in`). |
| `GET /v1/remote/status` | Remote configuration, URL, listener readiness, observed Tailscale/Serve state, actionable error when present, and phone reachability `unverified`. When Serve is ready, `policy_hint` says that the tailnet policy must allow TCP on the remote HTTPS port (443 unless chosen) to the host, and `policy_rule` is an example policy entry with the host's Tailscale addresses (`tailscale.tailscale_ips`), absent when no valid address is known. Local bearer API only. |
| `POST /v1/remote/enable` | JSON object with an optional `https_port` (#665): Serve's HTTPS port, 1 to 65535; absent or 0 keeps the saved port, or 443 for a first enable; another value or type is `invalid_request` before any change. The remote origin is `https://HOST.TAILNET.ts.net`, with `:PORT` when the port is not 443, and every remote URL, QR code, ticket and Host and Origin check uses it. A new port on an owned mapping first takes the disable steps for the old one. Check setup, persist ownership intent, start the dashboard-only listener, and ensure the private Serve root mapping. Local bearer API only. |
| `POST /v1/remote/disable` | Empty JSON object; stop the remote surface, invalidate its sessions, persist disabled intent, and remove only its exact owned mapping. The surface stays closed when the record cannot be written; the reconciler then retries the write instead of opening it. Local bearer API only. |
| `GET /v1/link/status` | The link (#670): `configured`, `name` (or `suggest_short` and `suggest_long` before setup), `port`, `fingerprint`, `remote`, `listener`, `serve`, open `invitations`, `pairs` (`id`, `name`, `advertised`, `override`, `state`, `role`, `observed` with `state`, `at` and `error`, `created`, `waiting` (the count of waiting messages to that computer) and `queue`: its oldest 20 waiting messages, the head first, and its newest 20 finished ones, as `link-queue` lists them) and `rejected` (`fingerprint`, `at`). `GET /v1/remote/status` adds `link_port`, `link_listener` and `link_serve`. Local bearer API only. |

A refused `enable` or `disable` is 409 `{"ok": false, "code": ..., "error": ...}`. The code is
`remote_secret_required` when no maintainer secret is set, the Tailscale diagnostic's own code
(such as `tailscale_disconnected`, `tailscale_identity_changed`, `tailscale_serve_conflict` or, on Linux,
`tailscale_operator_required` with the `sudo tailscale set --operator=NAME` step),
or `remote_setup_required` for another failure. The daemon never runs sudo. On Linux,
`koinon remote enable` at a terminal, without `--json`, answers `tailscale_operator_required`
with one `[y/N]` question; on yes it runs `sudo tailscale set --operator=NAME` as a fixed
argument list and posts `enable` once more (PDR 010, Decision 6).
| `POST /v1/maintainer/secret` | Set, generate or clear the maintainer secret (`action`, `secret`); ends every dashboard login and maintainer token. |
| `POST /v1/maintainer/session` | Exchange the maintainer secret for a maintainer token (`secret`, `client`); see Maintainer mode. |
| `POST /v1/maintainer/ROUTE` | The maintainer's reads and actions with a maintainer token: `board-list`, `decision-get`, `decision-history`, `decision-verdict`, `fix-loop-release`, `inbox`, `ack`, `send`, `room-list`, `room-read`, `room-post`, `room-create`, `room-add`, `room-remove`, `peers`, `peer-status`, the link's `link-name`, `link-invite`, `link-join`, `link-unpair`, `link-leave`, `link-cancel`, `link-rename`, `link-queue` and `link-cancel-message`, and the long poll `changes`; see Maintainer mode. |
| `GET /v1/participants` | Each participant's `address`, `family`, `repository`, optional `role`, active `holder` peer name, `conflict` and `last_event`, at most 1,000 with `truncated` (`koinon participant list`, #398). |
| `POST /v1/participants/holder` | The maintainer's holder choice from the command line (`koinon participant holder`, #398): `address`, `peer` and an optional `if_revision`, the session's current revision when absent. It makes what the dashboard's **Make holder** makes and is audited as `participant-holder` by `cli`. It returns `holder` and `former`; refusals are `invalid_request`, `peer_not_found`, `not_participant`, `session_not_active` and `revision_changed`. |
| `POST /v1/storage/recover` | Prove the write-ahead log empty again, return free pages and clear a blocked state. |

Wake health keeps `fault` as the current wake-pass error class, empty after a successful
pass. `last_fault` retains the latest failure's `class`, fixed operation `stage`, Unix-ms
`at`, bounded `error_types` and optional numeric `sqlite_code` until daemon restart.
The daemon logs `wake_fault` when these diagnostics change and `wake_recovered` on recovery;
repeated identical failures update the health time without flooding logs. Diagnostics hold
no raw error/provider text, message body, credential or native session ID. Normal shutdown
cancellation creates no wake fault. Provider delivery outcomes remain in the existing counts
and reason codes, apart from pass failures.

POST requests use `Content-Type: application/json`, at most 16 KiB, with unknown fields refused.
Registration fields are `family` (`claude`, `codex`, `deepseek`, `agy`, `opencode`, `grok`), `id` (1–256
bytes), an absolute `directory` path, an optional absolute `repository` path,
optional `wake_target` JSON (up to 8 KiB),
optional `launch_id`, optional `ancestors` (at most 256
process IDs), optional `subagent` (boolean),
and optional `ttl_seconds` (60–3,600; without it, the lifetime setting, 900 by default). Claude,
Codex, Antigravity, OpenCode and Grok register as plain peers when `launch_id` is absent. They get
a peer name and can send/read/ack their own inbox and use repository memory/work, with no
participant address, role, succession or terminal naming. A supplied launch ID must be known
and match the registering session's family and canonical directory; an unknown, malformed or
mismatched association returns `not_launched` (409), without falling back to plain mode.
A foreground launch's `host_pid` must occur in `ancestors`; Claude also requires
`wake_target: {"claude_pid": PID}` with that same PID. A plain Claude registration also carries
its native worker PID, without recording a launch host. Other native families accept no
`wake_target` override except an empty object. The stored wake target comes from the launch,
with Claude's worker PID added and any OpenCode password omitted.
A Grok launch with a recorded `session_id` admits only that native ID until a session has
registered through it, and refuses another ID with `identity_unavailable` (409); later
sessions under the same host, such as after `/clear`, are not limited.
A background Claude launch instead admits only the session whose native ID equals its
recorded full job ID, or the full session ID whose first eight characters are its recorded
short job ID. Until that job ID is recorded, admission returns `launch_pending` (409)
and registers nothing. DeepSeek retains registration without a launch ID and rejects a
launch ID or `subagent: true`. The daemon derives the canonical absolute
Git common directory when a repository is selected; the working directory must then belong
to that repository. Worktrees share the repository identity. A session in a plain directory
can omit `repository`; its stored repository is empty. Memory and work operations require a
selected repository. Wake targets are local registration metadata used by the adapters below.

Renew/retire take `family`, `id`, and `if_revision`; renew also accepts `ttl_seconds`. A stale
revision, expired session or retired session is refused with `session_conflict`. When a renewal
names a session that is no longer active, the refusal's `details` give its `state` (`expired`
or `retired`) and `fenced` (true when a holder change fenced it), whatever revision it named. Re-register to return an expired/retired session to
active without deleting its retained data.

Liveness keeps a running session without renewals. Every 30 seconds the daemon reads the host
process of each active, launched session that is not a sub-agent and has a host record. When
that process still has the recorded start value, the daemon records the time, and when less
than half of the lifetime setting, or less than two sweep intervals (60 seconds), remains it
moves `expires_at` to that lifetime from now (900 seconds by default, so at 450 seconds left). This change keeps the
revision, so the session's own renewals still apply. The daemon reads the hosts outside its
write and checks the clock and the row again inside it: a session that expired meanwhile, or
whose revision changed (renewed, registered again, as a sub-agent too, or retired), is left as
it is. A session whose host ended (no process,
or another start value) or cannot be read, a sub-agent, and a session without a host record
(DeepSeek, or one registered before host records) expire at their deadline. A host process
runs one session at a time: when another active session of the same family on the same host
registered or renewed later, as when a Claude host changed its session ID, only that later
session is extended, and the earlier one expires at its deadline unless it renews itself
(#751). The write checks this again. Two sessions with the same time are both extended
until the next registration or renewal of one orders them. The status line's lookup after `/clear` accepts exactly one active session on the
host. The daemon never revives an expired session. A session record shows `liveness`: `host` or `none`, and
`host_verified_at`, the last time that the daemon read the host as running (kept in memory, so
it is empty until the first check after a daemon start). Concurrent
registrations update one row, never create two records for the same key. Times are Unix
milliseconds. Expiry is computed from the current wall clock; clock jumps can change effective
expiry, never remove records or imply a model stopped. Restart preserves records and revisions.
Sessions without a launch association renew as plain peers, including records retained from
older installations. Renewal releases any former participant address and clears launch role,
host and succession metadata, retaining inboxes, acknowledgements, memory cursors, work claims
and persistent participant fences. DeepSeek renewals keep their command path and participant.

Each session record carries its peer `name` and, while it is active and holds one, its `alias`.
Sub-agent records additionally carry `subagent: true`; false is omitted. Schema 10 adds
`sessions.subagent` with false as the default for retained sessions. A sub-agent gets a
peer name and never acquires an alias on registration or renewal. A session stays a sub-agent
once registered as one; a session that held the alias before it was marked gives it up.
The daemon gives each session a permanent peer name `<family>-<label>-<2 hex>`. The label is the
repository directory name (the folder that holds `.git`, or a bare `NAME.git` without `.git`),
or the working directory name for a session without a repository: lower case, characters other
than `a-z`, `0-9` and `-` replaced with `-`, at most 32 characters, `session` when empty. The two
hex digits start at the first byte of SHA-256 of `family NUL id` and take the next free value;
when all 256 are taken, the name takes 4, 6, … hex digits of that digest. A renewal or a new
registration of the same key keeps the name.

### Participants and roles

A participant is a family, Git common directory and optional role. Its reserved address is
`<family>-<label>` without a role and `<family>-<label>-<role>` with one. Worktrees share
participants. The maintainer sets a role at launch with `koinon FAMILY --role ROLE`; the
role has 1–24 lower-case letters, digits or hyphens, starts with a letter, and cannot consist
only of hexadecimal digits and hyphens. Registration takes the role from the launch record,
never from a tool argument. DeepSeek's command registration has no role. A native plain peer,
a sub-agent or a session without a repository has no participant.

Peer names and participant addresses share one namespace. A taken address uses the existing
4, 6, … hexadecimal digest suffix fallback, hashing the common directory (and `NUL role` for
a role). Address reservations persist. Schema 11 adds `sessions.role`, `names.role`,
`names.conflict` and `participant_events`; existing aliases retain their addresses and holders
as participants without a role. Migration keeps inboxes, acknowledgements, memory cursors and
work claims unchanged.

An active holder keeps the address when another session registers or renews, except for
verified succession below. When no active
holder remains, registration or renewal counts the active, non-retired, non-sub-agent sessions
of that participant, excluding native plain peers. Exactly one qualifier takes it; multiple qualifiers leave it unheld,
record their peer names as `conflict`, and wait for the maintainer's choice or for only one
qualifier to remain.
An expired holder that re-registers follows these same rules. Renewal order cannot break a
conflict. Sending to an unheld address returns `alias_unheld`.

Session records carry optional `role` and `address`, true-only `holds_address`, and a
`conflict` list when present. `address` identifies the participant even for a non-holder;
`alias` is present only on its active holder. MCP and CLI `peers` expose role, address and
holds-address alongside their existing fields. Participant events record holder and conflict
changes with daemon time, former/new peer names, reason and actor, under the audit log's
retention bounds. The dashboard shows the conflict and last event. Its bounded participant
lookup contains at most 1,000 participants; sessions outside that lookup still show their
role, address and holder flag.

Schema 12 gives each participant the key `participant:<address>`. An address send enters
that participant's inbox, represented by an internal `sessions` row with that ID which never
expires and is excluded from agent listings, counts and qualifiers. Native IDs with the
`participant:` prefix are refused. Exact peer-name sends keep their native recipient.
Holder changes retire an active former holder and record a persistent fence in the same
transaction. A fenced session can register again as a native peer but is never a qualifier;
only the maintainer's dashboard choice removes its fence. A holder defaults to the
participant consumer for memory and work. Every participant call validates the current
native holder, family and repository, including explicit consumer keys, read paths and
stored retries, before returning a replay or writing. Refusals use `stale_holder` (409).
While the caller's last succession result is refused with a wait (`holder_active` or
`cycle_receipt_pending`), an inbox read with `participant_after`, a participant
acknowledgement and a participant memory or work call return `stale_holder` with `details`
`{succession, holder, retry_after_ms}`: the reason, the holder's peer name and the remaining
wait. The first tool call after that wait tries the succession again with the current checks:
it takes the participant, or it is refused again, for example with a new wait when the holder
was active during this one (#610).
Split memory/work calls serialize against holder changes, and each write transaction checks
its native caller again. The successor continues participant inbox acknowledgements, memory
cursors and live claims with their existing generations and deadlines.
Pre-upgrade messages, acknowledgements, peer-name cursors and native-session claims keep
their original owners; migration does not transfer them to the participant.

### Session timing settings

Schema 14 adds the `settings` table. The maintainer sets three values on the dashboard
**Settings** page; a value without a row has its default:

| Setting | Default | Range | Use |
| --- | --- | --- | --- |
| `lifetime_seconds` | 900 | 60–3,600 | The lifetime of a registration or renewal without `ttl_seconds`, and of a liveness extension. |
| `renewal_seconds` | 300 | 30 to half the lifetime | How often `koinon mcp` renews; register and renew replies carry it as `renewal_seconds`. |
| `guard_seconds` | 30 | 30–600 | How long after the holder's last tool call same-host succession waits. |

The action `settings` checks the three values together and stores them in one transaction
with its audit record (target: the three values); a refused change stores nothing and is
audited as refused. A change applies from its commit, without a restart: the next
registration, renewal, liveness sweep and succession check read it, and each `koinon mcp`
takes the interval from its next reply. A stored set that is not valid as a whole is not
applied at start, and the defaults apply.

### Context policy

The managed context handoff (#196, PDR 006) is configured per family and switched on per
session; chunk 01 added the policy, the Enable switch and the trigger selection, and the
cycle itself is under Managed context cycles. The `settings` table holds `context_mode_FAMILY` (0 `observe`, 1
`native_compaction`, 2 `handoff_cycle`), `context_threshold_FAMILY` (1–100 percent of the
context limit) for each supported family, `context_model_threshold_MODEL` (1–100 percent) for
each configured per-model override (#912), and `cycle.threshold:ID` (JSON `{source, model?}`
recording the admission threshold provenance of an active native compaction cycle, removed when
the cycle ends, #912). Defaults: Claude `handoff_cycle`, Codex
`native_compaction`, every other family `observe`; threshold 75. `native_compaction` is
Codex's only: at the threshold the daemon enters Codex's own `/compact` in the session's pane
([Native compaction](#native-compaction)). No mode edits a native setting. A
stored pair that is not valid keeps the family's default, and the Settings page names the
error. The action `context-family-settings` (`family`, `mode`, `threshold`) stores one family
in one transaction with its audit record and applies after the commit; it enables no present
or future session.

Schema 22 adds `context_enables`, one private row per session with its Enable switch and
revision and the session revision, participant address, host and tmux pane it was set for;
none of these stored values leave the store. The action `context-enable` (`peer`, the
session `revision`, optional `fence` from the page, `if_revision` of the Enable, and
`enabled` `on` or `off`) changes one session with its audit record. The fence is a
64-character lowercase hexadecimal hash of the shown participant address, host and tmux
pane. A malformed fence is `invalid_request`. Enabling needs an active session whose family adapter's Probe passes for its
pinned host and pane (the cycle adapters below; in `native_compaction`, the compaction's own
checks); otherwise it refuses with
`context_cycle_unavailable` and writes nothing. Before the adapter's Probe, a session with a
host process (every family but DeepSeek) whose recorded host is gone, or whose process ID now
names a process with another start, is unavailable as `host_ended` (#637); a recorded start of
0 or another read error leaves the decision to the Probe. Disabling is always
accepted. A session marked `subagent: true` has probe reason `subagent` and cannot enable
either managed mode. Admission, requester reports and the input fence also refuse a requester
classified as a subagent (PDR 006, Decision 1). Enabling an active successor while an in-flight
managed cycle is carrying
its predecessor's Enable refuses `cycle_carry_pending` and writes nothing (PDR 006, Decision 2; #926). When the session revision has moved, a matching fence permits the action so a
plain renewal can keep the Enable request valid. A missing or non-matching fence with
a moved revision is `revision_changed`. A changed Enable is `context_enable_changed`.
Deleting a session deletes its Enable.

Schema 27 (#391) adds `context_enables.threshold`: a session's own threshold, 1 to 100, or 0
for its family's threshold. The trigger, the admission and the Sessions page use the session's
threshold while it is set. Changing it keeps the Enable and its revision, so an admitted cycle
continues; for a session without an Enable row it adds a row that is off, pinned as an Enable
would be. A verified reset moves the threshold to the successor with the Enable. A
`same_host` succession in the same tmux socket and pane, such as an MCP restart, also moves an
Enable still pinned to the former session's host, pane and participant, with its threshold, to
the successor; it carries no observation and no unfinished cycle (#621). The dashboard
action `context-threshold` (`peer`, `threshold` 0 to 100) sets it.

The same changes have `/v1` routes for the command line and MCP (#391). Each runs the
dashboard action's store path and writes its audit record, whose target ends with
` by cli`, or with ` by agent PEER` when the request names a `caller` (the MCP server adds the
calling session). Without `peer`, a request with a caller names the caller's own session.

- `POST /v1/context/show` (`context_show`, `koinon context show`) takes an optional `after` (a
  peer name) and returns `families` (mode, threshold, error) and up to 100 `sessions` by peer
  name after it, with `next_after` when a full page may continue (`koinon context show` reads
  every page). Each is an active agent session's `peer`, `family`, `enabled`,
  `enable_revision`, `mode`, and observed `limit_tokens`, `used_tokens`,
  `used_percent` and Claude's `occupied_tokens` when available, true-only `observation_stale`
  when the stored context reading is older than the context freshness window (#920),
  `threshold`, `threshold_source` (`session`, `model`, or `family`),
  `available`, `unavailable`, `eligible`, `reason`, and its newest cycle's `cycle_id`,
  `cycle_revision`, `cycle_state`, `cycle_reason` and waiting native `dialog` (`lines`,
  `options`, `digest`). The table shows the cycle's reason after its state.
  Live checks use a shared concurrency limit and a three-second budget per page. A session
  whose check cannot get a slot or misses that budget stays in the response with `available: false`
  and `unavailable: "probe_timeout"`. Its stored context and cycle data still appear. Timed-out
  rows at `waiting_prompt` get a separate dialog read with shared slots and a one-second page
  budget. The table shows the probe timeout alongside the cycle state (PDR 006, Decision 1).
- The CLI's `context show --json` adds `pickup_headroom` when `--pickup-peer` and
  `--pickup-base-tokens` are supplied. It contains `peer`, `required_tokens`,
  and `state` (`fits`, `at_or_above_threshold`, `window_unknown` or `peer_not_found`).
  When a window is available, `threshold_tokens` gives the threshold and
  `window_source` is `measured`, `estimated_from_usage` or `reported`.
- `POST /v1/context/set` (`context_set` with `target_family`, `koinon context set`) takes
  `family`, `mode` and `threshold`, as `context-family-settings`.
- `POST /v1/context/enable` (`context_enable`, `koinon context enable|disable`) takes `peer`
  and `enabled` (boolean) and applies them at the session's and the Enable's current revisions.
- `POST /v1/context/threshold` (`context_threshold`, `koinon context threshold`) takes `peer`
  and `threshold` 0 to 100, as `context-threshold`.
- `POST /v1/context/model-threshold` (`context_model_threshold`, `koinon context model`) takes
  `model` (valid observed model ID) and `threshold` 0 to 100 (0 clears back to the family
  default in HTTP/MCP/dashboard; the CLI uses `family` and rejects `0`), as
  `context-model-threshold` (#912). Precedence is `session`, then `model`, then
  `family`; `POST /v1/context/show` returns `models` and `window_shrinks` (when active)
  alongside `families` and `sessions`, and each session view reports `threshold_source` as
  `session`, `model`, or `family`, plus `effective_window_tokens` and `window_shrunk` (#911).
  `claude_statusline` context observations may carry `cli_version` from Claude Code's status
  payload so `window_shrinks` records `changed_after_update` only on fresh before/after
  version transitions. `GET /v1/status` also includes `window_shrinks` when active.

No route, command or MCP tool answers a native dialog: the Sessions page does, or keys in the
session's own pane (#391).

The Sessions page shares a three-second row-probe budget across eight workers, with at most
16 live probes across requests (#1089, PDR 006, Decision 1). Its Codex rollout-path cache
keeps hits for 15 seconds and misses for five seconds, checks a hit still exists, and stores
no ambiguous result as a verified path. Enable, admission and cycle execution resolve the
rollout directly. A deadline or full probe pool leaves the stored row visible with
`probe_timeout` and the live Claude subagent count unknown. Single-session Enable runs a
fresh availability check. Bulk `context-on` runs fresh checks across up to eight workers
within a shared three-second budget, using the same 16 live probe slots as the Sessions
page (#1100). Both actions probe independently of the Sessions page. For a timed-out row at
`waiting_prompt`, the page attempts the native dialog separately, with a one-second budget
and at most eight concurrent fallback reads across requests. A missed deadline or slot shows a reload hint. Completed probe rows
keep their inline dialog reads. Choosing an option still needs the current cycle revision
and dialog digest.

The trigger selection reads the session's state, Enable, family policy, cycle availability
and its stored context observation. When `used_percent` is present, it must be between 0
and 100 inclusive, and the trigger compares it with the threshold. When the percentage
is absent, the trigger compares used tokens against the threshold percentage of a
positive limit. Equality meets the threshold, as does usage above it. The context source
must be at most 120 seconds old, its last confirmation at most 90 seconds old, and the
observation's native epoch must not have been selected already. In `native_compaction` an older
source also counts when the newest confirmation carries the reader's caught-up mark (#564,
IDLE-COMPACT-564 in PDR 006, Decision 1). In `handoff_cycle` an older source counts when the newest
confirmation carries that mark or the daemon reader's proof that an `opencode_server` or
`dsh_projections` reading is current (#569, PULLED-IDLE-569 in PDR 006, Decision 1; see "Session
observations"). A source or confirmation time later
than the daemon's clock is `observation_future`. Otherwise it names one reason:
`session_inactive`, `mode_observe`, `not_enabled`,
`context_cycle_unavailable`, `context_unknown`, `context_counts_unavailable`,
`context_counts_invalid`, `epoch_unverified`, `observation_future`, `source_stale`,
`confirmation_stale`, `below_threshold`, `awaiting_inbox_read` or
`already_selected_for_epoch`. When the observation has no percentage and either token
count is missing, the reason is `context_counts_unavailable`. An out-of-range percentage,
or a counts-only reading with a nonpositive limit or negative usage, gives
`context_counts_invalid`. A new epoch, a fall below the threshold or a new Enable clears the
selected epoch. `overwatch_name_conflict` applies to the
handoff cycle only. Selection writes nothing; the Sessions
page shows its result and the source and confirmation ages. After a restart the observations
are unknown, so no session is eligible until fresh native reports arrive.

### Managed context cycles

Chunk 02 adds the durable cycle. A context observation that makes an enabled session eligible
admits a cycle when the family has a registered cycle adapter, the session still has the host
and tmux pane that its Enable pinned, it has no unfinished cycle (nor has its host), and fewer
than 16 cycles are unfinished. Chunk 03 registers the Claude Code adapter, chunk 04 the Codex
adapter, #512 the agy adapter, #513 the OpenCode adapter, #514 the DeepSeek adapter and #515
the Grok adapter, so every family has one; each adapter's probe limits it to the platforms
where its native checks passed and checks no version (PDR 006, Decision 5). Admission is one ordinary transaction: the
cycle row, its first event `requested admitted`, an audit record and the typed request in the
session's own inbox. The request's sender is the reserved system identity `overwatch`
(`sender_family` and `sender_id` `overwatch`, `sender_name` `overwatch`), with `system_kind`
`context_cycle_request`, `cycle_id` and `cycle_enable_revision`; its fixed body names the cycle
and its revision and asks the session to pause at the next safe stopping point, start no new
work (for this cycle only; the handoff does not record the pause as a rule for the next
session), write its handoff, report it with `context_cycle_ready`, then end its turn and stay
idle (#431). A wake whose range holds the request of an unfinished cycle ends its notice with `
Managed context-cycle request ID: answer it before other work.`, after any decision verdict
suffix; a finished cycle's request adds nothing (#445). No session, alias or participant can
take the name `overwatch`, it has no inbox, and no tool or command can send as it. Inbox reads
return `system_kind`, `cycle_id` and `cycle_enable_revision` with the message. A name record
called `overwatch` retained from before schema 23 is kept unchanged; while one exists no cycle
is admitted, and the session's trigger reason is `overwatch_name_conflict`.

Schema 23 adds `context_cycles` (state, compared revision, the pinned session, host, pane,
participant, Enable revision and pre-reset epoch, the policy snapshot, deadlines, artifact
metadata, adapter version, catalog digest, successor, outcome, the private pickup report, the
remaining page credit and whether the requester held its participant address) and `context_cycle_events` (at most 16 per cycle, keyed by cycle and ordinal,
with fixed stage, result and reason codes), and three message columns for the typed request.
The states are `requested`, `waiting_ready`, `ready`, `clear_intent`, `clear_received`,
`reset_verified`, `pickup_intent`, `waiting_pickup`, `waiting_prompt`, `prompt_intent`, and the terminal
`complete`, `cancelled`, `failed` and `uncertain`. The last event slot is kept for the
terminal outcome; a stage that would take it fails the cycle with `event_limit`.

Schema 24 rebuilds `context_cycles` with two more states, `bootstrap_intent` and
`bootstrap_verified`, copying every row unchanged. They belonged to the Claude loader's
interactive bootstrap, which #406 removed: no cycle enters them now, a cycle that an earlier
binary left in `bootstrap_intent` ends `uncertain` (`bootstrap_unreceipted`), and one left in
`bootstrap_verified` goes on to its clear.

The session reports through three own-cycle calls. The native client names the caller and
attaches its current native epoch: Claude's transcript session from the registry record of
its pinned host process, Codex's thread, agy's conversation, an OpenCode session's own ID, which
the identity plugin names (#513), a DeepSeek session's own ID. No argument names a
caller, epoch, host, pane, socket or another session.

- `POST /v1/cycles/status` (`context_cycle_status`, `koinon cycle-status --as deepseek:ID`)
  returns the caller's unfinished or newest cycle, as requester or managed successor, with its
  history. It reads only and moves no inbox, memory or work cursor.
- `POST /v1/cycles/orient` (`context_cycle_orient`, `koinon cycle-orient --as FAMILY:ID`)
  returns the caller's pickup orientation in one read-only call (#923): canonical
  `agent_dir_name` (`family` or `family-role`, never peer name) and `handoff_dir` (reusing
  `handoffDirectory`), bounded `progress_note` (`<= 4096` bytes), target `handoff` (active
  cycle artifact in `reset_verified`/`waiting_pickup`, else newest timestamped file, bounded
  to `6144` bytes with `truncated` when larger), `today_handoff_count`, `managed_cycle_guide`,
  and active `cycle` summary. `rules` repeats the board rule and the no-idle rule of PDR 005,
  Decision 5 (#957). Optional `agent` and `file` override the directory or file
  when the maintainer names another target. It moves no inbox, memory, decision, or work cursor.
- `POST /v1/cycles/ready` (`context_cycle_ready`) takes `cycle_id`, the `revision` shown and the
  handoff file name. The requester under its pre-reset epoch moves a `waiting_ready` cycle to
  `ready` when the file is `<main checkout>/<handoff directory>/<name>`. The handoff directory
  is the first word of the Handoff path fact in the main checkout's `.koinon/skills/handoff.md`,
  parsed with the catalog's facts schema for `skill.handoff`, else its default
  `_handoff/<agent>/`; `<agent>` is the family, with `-ROLE` for a launch with a role. It must
  be a clean relative path inside the checkout that names `<agent>`, and each of its directories
  a real directory, not a link. The file is a canonical
  timestamped name of at most 128 bytes, a regular file of 1 byte to 1 MiB modified after the
  current request (after a repeat, the repeated one), ignored by Git, in a directory where Git tracks nothing. The main checkout is the
  first worktree that Git lists for the registered common directory. The daemon reads only
  the file's metadata and, of the checkout's files, the handoff facts as one bounded read of an
  opened regular file of at most 64 KiB, through a root opened at the main checkout, and keeps its device, inode,
  size and modification time; a change to any of them is a changed file. The
  registered directory must itself be a worktree that Git lists. A session registered without
  a repository has its registered directory in place of the main checkout: the same handoff
  directory, facts file and file checks apply there, and Git checks nothing (#485). Each
  refused report at the current `waiting_ready` revision is kept in the cycle's
  `ready_refusals`, the newest 8, with its revision, time, code and text; it takes no revision
  and no event. The newest refusal's code and revision are also kept in the cycle's own
  fixed-width slot, which is written in place even when ordinary storage is full
  (docs/CONTEXT-CYCLE-STORAGE.md). A successful report also
  returns `next`, the instruction to end the turn, start no other work and stay idle, because the clear waits for the
  idle prompt. A report that ends the cycle, such as at its event limit, answers the ended cycle,
  and its `next` names the state and reason, says that no context clear will follow and that
  the session goes on with its work.
- `POST /v1/cycles/pickup` (`context_cycle_pickup`) takes `cycle_id`, `revision`, the same file
  name, `outcome` `resumed_next_turn`, `resumed` or `paused`, and a `report` of 1 to
  1,024 UTF-8 bytes. `resumed_next_turn` also queues one `context_cycle_resume`
  message in the successor's session inbox in the completion transaction with
  `sender_family`, `sender_id` and `sender_name` all `koinon`. It names the cycle
  and asks the session to continue from its report. The normal content-free
  wake starts the next turn. The private report is kept in the cycle. A successful answer also has
  `rules`, the board rule and the no-idle rule of PDR 005, Decision 5 (#957).
  `resumed` and `paused` complete the cycle without scheduling a wake. A cycle at
  `reset_verified` or `waiting_pickup` completes when the caller runs under a new epoch (the
  epoch that the adapter proved) and is the requester itself or a managed successor: an active
  non-subagent session of the same family in the pinned host and pane. Claude cycles and cycles
  admitted with a held participant address require the successor to hold that address. For an
  unheld agy, Codex, DeepSeek, Grok or OpenCode cycle, the successor's native session ID must
  equal the proven successor epoch. DeepSeek also checks both registrations against the pinned
  harness target in place of the pane. At `reset_verified` the session restored the handoff
  before Koinon entered the pickup (#588). The `revision` is one that the caller read while
  the cycle accepted the report: that of its `reset_verified` or `waiting_pickup` stage, or of
  a later stage of a prompt wait that began at either (#520). The
  report is also accepted in that prompt wait (`waiting_prompt` or `prompt_intent` with
  `prompt_from` `reset_verified` or `waiting_pickup`), because the call that the prompt approves
  can be the report itself; an answer changes the revision, and the approved call can arrive
  after it, so the report keeps the revision that it read. At `reset_verified` the report and
  Koinon's pickup input compete under the cycle's revision: after the report, Koinon enters no
  pickup input; after the input's intent, the report is accepted again at `waiting_pickup`. A
  report to an active cycle at another stage is refused with `cycle_pickup_not_ready` (HTTP 409)
  and the current cycle in `details`; its `error` names the stage, says "the reset is not
  verified yet" before `reset_verified` and "Koinon is entering the pickup" at `pickup_intent`.
  A successor's completion enables it. For an unheld cycle, pickup rechecks the requester's
  recorded binding in the write transaction before disabling its Enable, carrying its monitor
  subscriptions or retiring it. If the requester is still bound there and holds no alias, pickup
  retires it. Direct messages and native-session work claims remain with the old session. Team
  monitors that watch its peer name need the successor's peer name. If the requester moved,
  pickup leaves its registration, Enable and monitor subscriptions in place. The report is
  private runtime data. Status, audit and the dashboard show its size only.

Ready and pickup check in their write transaction that the cycle is before its stage and cycle
deadlines, that the Enable that admitted it is unchanged, and that the caller is still in the
pinned host and pane: the requester active with the same participant address, still holding it
if it held it at admission, or a managed successor as above.

An identical retry of an accepted report returns the current cycle without a write: a ready
retry while the reported file is unchanged, a pickup retry with the same successor, epoch,
file, outcome and report. A stale or conflicting one is refused with `cycle_changed` (HTTP 409) and the current cycle in
`details`. Another session's call is `cycle_not_found`, an epoch that does not fit
`cycle_epoch_unverified`, a file or file name that fails a check `cycle_artifact_invalid`, in
the ready and the pickup report alike, whose `error` names the check that failed, for a name the
form `YYYY-MM-DD-HHMMSS[-LABEL].md` (#535), and, for the directory, the directory it expects, with each path
cut to 240 bytes so the text stays within the 1024 bytes a client passes on (#468). The
request message names the session's directory and its ready deadline as a UTC time, the stage
deadline: 15 minutes after the request, or the end of the cycle's lifetime when that comes first
(#467). A message, an
acknowledgement or a peer's report advances no cycle.

The controller wakes immediately from its 60-second idle wait on context-cycle write signals
(writes while a cycle is already active run on the 1-second active tick), runs every 1 second
while any cycle is active or after a step error, falls back to every 60 seconds when idle, and
trims finished cycles every 5 minutes (the wake loop likewise wakes immediately on message
writes, runs every 1 second while unhandled wakes are pending or after an error, and falls
back to every 60 seconds when idle; #959). Each external input is preceded by its recorded
intent and holds the wake lock, except that a Grok cycle step's read-back releases that lock
between pane reads so its 10 second wait stays inside the API write timeout (PDR 006 Decision 6,
#999). A dashboard dialog answer keeps the lock. Only a Grok dialog answer bounds that
read-back, at 3 seconds, because its own wait is otherwise 10 seconds. On a
fresh idle inspection a `ready` cycle records `clear_intent`,
clears and records `clear_received`; a proven new epoch in the same host and pane gives
`reset_verified`; an idle inspection then records `pickup_intent`, enters pickup and records
`waiting_pickup`. Right before the pickup input the adapter must read the proven new epoch
again; another one, or none, fails the cycle with `epoch_changed`, so a second clear never gets
the pending pickup. A recognized prompt records `waiting_prompt` and its preceding stage, in
`waiting_pickup` too (a native approval of the successor's first calls); the response is
entered after its recorded `prompt_intent`, and one that is read back returns to that stage. A
prompt wait that began in `waiting_pickup` does not return: every dialog of the successor's
pickup is handled in it, until the report or the wait's deadline (#520). A dialog that the
native session answers there records no event, and a dashboard answer records its
`prompt_intent` and the return to `waiting_prompt`; neither changes the deadline of the wait's
first dialog. Between two dialogs the dashboard shows nothing to answer. A
dashboard answer whose approved call completed the cycle first counts as received. Just before the clear or the pickup input, the daemon checks the reported file
again: a changed or missing file returns a `ready` cycle to `waiting_ready`
(`artifact_changed`) under the current request's readiness deadline (that of the newest
repeat, #431), and fails a `reset_verified` one. An input that fails or is not received is `uncertain`. An intent found without its
receipt, as after a restart, is never sent again: a clear is reconciled only by a proven new
epoch, otherwise it is `uncertain`. Deadlines: 15 minutes from the request for
`waiting_ready`, five minutes for `waiting_pickup` (the report, #525), two minutes for each other stage,
ten for a prompt, and 30 minutes for the whole cycle; no stage deadline passes the cycle's. A
report at or after a deadline is `cycle_changed`. While a cycle is in `ready` through
`waiting_pickup`, ordinary wakes to its pane wait, still due and not delivered, so peer
messages after the ready report start no turn (#417). A `ready` stage whose deadline passes
while the pane was read and was not idle asks again (#431): in one ordinary transaction the
cycle returns to `waiting_ready` with reason `not_idle.<code>`, drops the reported file, gets a
readiness deadline 15 minutes from the repeat (within the cycle's), and `overwatch` puts a new
typed request with the new revision in the session's inbox; `waiting_ready` does not hold the
pane, so its wake goes out. The codes are `status_busy` (a turn in progress), `status_waiting`
(a native wait), `status_unknown`, `input_not_empty` (a draft), `input_line_not_found`,
`turn_running` and `turn_not_ended` (Codex), `transcript_unread` (#592), or
`pane_not_ready`. `history_unread` (a record that could not be read back to the ready report),
`input_queued` (input that the session accepted and has not started, such as Grok's queue or
DeepSeek's inbox) and `new_menu_unverified` (a Grok `/new` erased before Enter because its menu
row was not read back, #999, PDR 006 Decision 6) wait without a new request; their timeout ends
the cycle (#593; for `agy` `ready_timeout.history_unread` Enable retention, see below, #897).
`ready_timeout.new_menu_unverified` fails the ready stage and turns Enable off. A `ready`
stage that sees `subagent_after_ready` (Claude, #456) or `turn_after_ready` (every family:
Claude and Codex, #592; agy, Grok, OpenCode and DeepSeek, #593) asks again at once, the same
way. An input refused before it was made, for a turn, unread history, queued input or a Grok
`/new` whose menu was not read back, returns the cycle to `ready` with that code as its reason;
the report and its time stay. A repeat refused because the
cycle changed, its Enable or pin ended, or the store is full ends the cycle as a timeout; the
lifetime, the event limit (`event_limit`) and the page credit end repeated requests. A `ready`
stage whose pane could not be read or proven, and a `bootstrap_verified` or `reset_verified`
stage, that times out names what the pane last showed after a dot: `ready_timeout.home_unknown`,
`.rollout_unreadable`, `.tmux_unavailable` (tmux could not run, #418), `.pane_unproven`,
`.harness_unreadable` (DeepSeek's harness could not be read) or `.pane_unreadable`, and for the later stages also the not-idle codes above, `.native_dialog`
and `.status_thread_differs`. After a daemon restart no inspection has run, so the timeout reads the pane
once without sending a key; a pane in copy mode then gives `.pane_in_mode`. The ready report
holds the wake lock, so a wake already being submitted ends before `ready` commits. The reason
is shown on the
Sessions page, in `koinon context show` and in the audit record. A `waiting_ready` timeout
says whether the session read or acknowledged its inbox through the newest request:
`waiting_ready_timeout.read` or `waiting_ready_timeout.unread` (#445). When the daemon refused a
ready report at the stage's revision, the reason names the newest refusal's code instead, for
example `waiting_ready_timeout.refused.cycle_artifact_invalid`, and a `cycle_timeout` in
`waiting_ready` adds the same `.refused.CODE` (#485). The Sessions page lists the refused
reports with their text; the audit record keeps the code. A timeout of another stage keeps its
plain `<stage>_timeout`.

A cycle's admission extends the session's live work claims in its repository's store to 60
seconds past the cycle deadline, in the admission's own transaction (#489): the claims whose
consumer is the session's peer name, its `FAMILY:ID` or its role-bound native work actor, and
those of its participant address when it held the address at admission. The claim's revision,
generation, renewal time and progress do not change, and an expired claim stays expired. While
the cycle is unfinished, `claim-renew` of such a claim, by the session or by its managed
successor, keeps the longer of the new and the current expiry, preserving the floor set at
admission (cycle deadline plus 60 seconds). A longer expiry stays after the cycle ends. The
pickup procedure renews the claims as it reconciles them.

A new native epoch of the requester before the managed clear (`waiting_ready`, `ready`, or a
stored `bootstrap_intent` or `bootstrap_verified`) cancels the cycle (`epoch_changed`; uncertain
in `bootstrap_intent`, whose input is unproven). Disable, a family mode change (it ends the
family's cycles of the other modes), retiring or purging the
requester or successor, and deleting it end the cycle in their own transaction. A maintainer
holder change ends held and Claude cycles for the chosen address and any cycle of the former
or newly chosen holder (PDR 006, Decision 1). A cycle that ends after an input whose effect is not
proven (an intent, or `clear_received` without a proven reset) is `uncertain`, with the
reason of whatever ended it. Failed, cancelled and uncertain cycles end the session's Enable; a
later cycle needs a new Enable and a new handoff. PDR 006, Decision 2 records two exceptions.
Under the October 31 decision, a cycle that fails at its ready deadline
(`waiting_ready_timeout`), with no input event at any stage, keeps the Enable once for each
epoch and Enable revision; the lifetime deadline (`cycle_timeout`) keeps the rule above. The
session's Enable record holds the retry (schema 37: `kept_epoch`, `kept_revision`,
`kept_read`), and the cycle's history gets an `enable_kept` event. Its crossing stays
selected: the trigger reason is `awaiting_inbox_read` until the session itself reads its inbox
after the timeout, which sets `kept_read`; an empty read counts, under any epoch, and a read
before the timeout or by another session does not. The next fresh reading at or above the
threshold then admits a cycle. A second such timeout in the same epoch and Enable revision ends
the Enable. The record survives a restart and the retention of finished cycles, which is
unchanged. A new Enable (off to on) has a new revision, so it gives one more retry, and clears
the selected crossing (#584); an Enable that is already on for the same session, host and pane
changes nothing. Under the December 3 decision (#897), an `agy` cycle that fails in `ready`
with `ready_timeout.history_unread` and no input event keeps the Enable
and writes an `enable_kept` event with reason `ready_timeout.history_unread`. It preserves
the `waiting_ready_timeout` retry and leaves the crossing selected in memory until a new
epoch or a reading below the threshold clears it. After a daemon restart, a fresh eligible
reading can start another cycle in the same epoch. Admission funds every remaining transition:
a credit of 4,832 pages covers 14 stages of 280 pages and a terminal outcome of 912.
Existing cycles keep their remaining credit, including their 840-page or 491-page terminal
reservation. Each
stage, and each audit record it writes, is a control write that debits 280 pages; the terminal
outcome and these controls release the rest. The page debt includes every unfinished cycle's
remaining credit ([derivation](docs/CONTEXT-CYCLE-STORAGE.md)). Finished cycles are kept for 30 days, at most
the newest 1,024, with their events; unfinished cycles are never removed.

### Claude Code cycle adapter

Chunk 03 adds the adapter for Claude Code (version `claude-tmux-1`). It acts only in the
session's own tmux pane, on the stored socket and pane ID. Before every key it proves the pane
again (the host's PID and start, the pane's process ancestry, no other agent between them) and
rechecks, in one read transaction, that the cycle is still at its revision and stage, before its
deadlines, under the Enable that admitted it. A failed check stops the input before that key.
Typed text that is not submitted is erased again with one Backspace per typed character (the
input line was empty before). The erase passes the same proof and fence and runs only while the
input line still holds exactly that text: after a rejected fence, or over another draft, the
input line stays as it is. A failed step is recorded as
the cycle's reason (`typed_not_read_back`, `escape_changed_input`, `submit_not_read_back`,
`pickup_entry_not_listed`, `erase_not_read_back`, `pane_unproven`, `tmux_unavailable`).

Probe decides whether a session's cycle can run, for Enable, at admission and before each
input. It needs Linux or macOS (`platform_unverified` elsewhere); the host's
own Claude Code registry record (`sessions/<pid>.json` under the host's `CLAUDE_CONFIG_DIR`, else
`~/.claude`, read from the host's initial environment) for the same process start
(`native_registry_unavailable`; on macOS the record's start is `ps -o lstart` text in UTC, compared
to the whole second), with any Claude Code version (PDR 006, Decision 5; the native checks ran with 2.1.296);
the pane (`pane_unproven`, or `tmux_unavailable` when tmux could not run); and the
cycle's pickup entry, the Koinon-owned skill `koinon-pickup` (#406):
`skills/koinon-pickup/SKILL.md` under the host's configuration root. It must be byte-equal to
the binary's skill: a missing file is `pickup_entry_missing`, another content
`pickup_entry_differs`, a file that cannot be read `pickup_entry_unreadable`, and an unknown
host home `pickup_entry_unverified`. Each of the first three comes with the step "run koinon
install to install the koinon-pickup skill at PATH", which the Sessions page and `context show`
(`unavailable_step`) show beside the reason. Personal and project `pickup` skills, and legacy
commands of that name, are not read and take no part in the cycle. The Sessions page shows
Probe's reason, or `pickup through koinon-pickup`.

The skill's body only reads `skill.pickup` with `library_read` and requires its catalog digest
to equal the cycle's `catalog_digest`, which `context_cycle_status` returns; it holds no
procedure of its own. The daemon writes it at each start, from its own environment
(`$CLAUDE_CONFIG_DIR`, else `~/.claude`, and `~/.agents/skills`, and OpenCode's and agy's
configuration directories and the Grok home (`$GROK_HOME`, else `~/.grok`) when they exist), when it is missing or holds other content, and
`koinon install` writes it for the person who runs it; neither writes into a repository (see
[INSTALL.md](docs/INSTALL.md)). The install report lists it in `pickup_skills` and the other
skill entries in `team_skills`, one row per file with `family`, `name` (for an entry), `path`
and `result`: `created`, `replaced` or `unchanged` for an install, `removed` or `kept` on
install for an intact or edited retired Koinon entry (#887; absent retired entries are
omitted), `removed` or `absent` for an uninstall, and `kept` for a file with other content at
uninstall or a symbolically linked entry directory or file, which neither writes through.
`opencode_commands` lists OpenCode's `commands/koinon-NAME.md` files, with `koinon-resume`
for `koinon-pickup`, in the same rows (#603); a command file without an intact Koinon marker
is `kept`, and an install reports `removed` or `kept` for a retired command (#887). `koinon
install --plan` reads these files with the same rules and writes none: a file that the install
would create or replace gives `koinon install`, and a kept file gives nothing. A skill entry
that is not a bounded regular file, or any entry path that cannot be inspected, ends the plan
with `skill_entry_unreadable` (#741); an OpenCode command file that is not a small regular
file is kept, as the install keeps it. A write the daemon cannot make is logged
(`pickup_skill`, `team_skill`, or `opencode_command` with `write_failed`) and does not stop
it; the daemon also logs `team_skill` and `opencode_command` events for `removed` and `kept`
retired entries (and `kept` OpenCode commands). `koinon claude` adds no directory to a launch,
and the cycle adds none to a running session.

The adapter is ready for input when the registry `status` is `idle` or `shell` and the input
line (`❯` followed by a no-break space) is empty. `shell` is the prompt with a background shell
task running, such as a monitor of the session's inbox; Claude Code 2.1.303 takes `/clear`
there without a dialog, and the task, with its `shell` status, stays through the clear (#417).
`busy` is also the prompt while a background subagent runs after the turn ended: the panel
below the input line then shows the subagent's row (`◯`) and no `esc to interrupt`, and the
subagent's records show it running (its meta file has no `"finished": true`). That is ready
too: Claude Code 2.1.311 takes `/clear` there at once, and the subagent runs on and gives its
result to the new conversation as a message (#533). Before the clear, a subagent that finished
after the ready report asks again (#456); one that still runs does not. A conversation turn
after the ready report asks again too (`turn_after_ready`, #592): a user record in the
session's transcript (`projects/PROJECT/SESSION.jsonl` in the configuration root) after the
last record whose time is at or before the report, unless its content is an array of only
`tool_result` blocks, such as the ready report's own result. A prompt, a delivered message, a
task notification, mixed blocks and unknown content count. Koinon reads only the record type,
the time and the block types, never the text, from the transcript's end, in a window that
doubles from 1 MiB to 16 MiB until it holds such a record; a whole file needs none. A missing
or ambiguous transcript, a partial last record, a record after the report that does not parse,
a window without the report, or a file whose size changes during each of three reads that
find no turn is `transcript_unread`: the pane is not ready and nothing is entered. The clear
reads the transcript again with the menu open and after the Enter's proof and fence, right
before the key; a turn found then erases the typed command and returns the cycle to `ready`
with reason `turn_after_ready`, whose next step asks again. Another `busy` (a turn
in progress) and `waiting` (a native wait) are not ready; text drawn dim there is a placeholder or a suggestion,
any other text a draft, and the cycle waits. A pane in copy mode is returned to its prompt
first. The clear and the pickup type the command, read it back (for `/koinon-pickup`, the
menu's first entry must have the skill's description, with or without a scope such as
`(user)` after it), close the menu with Escape, wait 400 ms (an escape byte
followed at once by Enter reaches Claude Code as Alt+Enter, which does not submit), read back
that the input line holds exactly the command with the menu closed, and submit with one Enter. The reset is proven by a new registry `sessionId` for the same host process; Koinon
registration is unchanged, because the MCP process keeps its caller across `/clear`.

The adapter answers no dialog itself. A dialog (`native_dialog`) puts the cycle in
`waiting_prompt`, and the Sessions page shows its text and
numbered options. Before entering a dashboard option the adapter proves the pane, passes the
fence and reads the dialog again. The session's native permission settings, or the maintainer in the session,
may answer it; the cycle returns to its stage once it is gone, or the prompt wait ends it. The
dashboard action `context-cycle-answer` (`cycle_id`, `revision`, `digest` of the dialog as shown,
`option` 1 to 9) records `prompt_intent` with the action's audit record, enters the option only
while the pane still shows the same dialog, and records the return to the cycle's stage. A
changed dialog before any key returns the cycle to `waiting_prompt` (`cycle_dialog_changed`); an
unproven answer is uncertain. Enable starts the managed cycle; the native permission interface
handles native permission choices.

### Codex cycle adapter

Chunk 04 adds the adapter for Codex (version `codex-tmux-1`), on the facts of Codex CLI 0.162.0
([chunk 04](docs/sprints/2026-10-12-context-handoff/chunks/04-codex-cycle.md)). It acts only in
the session's own tmux pane. Before every key it proves the pane and that the pane's terminal
gives input to the host (as the Codex pane wake below), and passes the cycle's fence. Typed
text that is not submitted is erased with Backspace while the composer still holds exactly it.

Probe needs Linux or macOS (`platform_unverified` elsewhere); the session
thread's own rollout under the host's `CODEX_HOME` (else `~/.codex`), whose first record is the
thread's `session_meta` from the interactive CLI (`native_registry_unavailable`), with any
`cli_version` (PDR 006, Decision 5; the native checks ran with 0.162.0, 0.162.1 and 0.163.0); the pane
(`pane_unproven`, or `tmux_unavailable`); and the pickup
entry, the `koinon-pickup` skill in the host's `~/.agents/skills` (#406), a root that Codex
lists for every session. It is checked as for Claude Code (`pickup_entry_missing`,
`pickup_entry_differs`, `pickup_entry_unreadable`, each with the install step). Other skills,
a project's own `pickup` included, are not read. Codex turns a skill off only through
`skills.config` entries, so Probe reads the effective entries of the host's configuration as
TOML, from the lowest layer to the highest: `/etc/codex/config.toml`, `$CODEX_HOME/config.toml`,
the profile that the host's `-p`/`--profile` selects (`$CODEX_HOME/<name>.config.toml`, on top
of the user file; a selected profile without its file is `pickup_entry_unverified`), the
host's own `-c`/`--config` arguments and `/etc/codex/managed_config.toml`. Tables merge, and any
other value of a higher layer replaces the lower one. A project's `.codex/config.toml` loads, but
its `skills.config` does not change the skills that the launched Codex lists, so it takes no
part. An effective entry, or an entry
in `/etc/codex/requirements.toml`, whose
`enabled` is not `true` and that names `koinon-pickup`, the checked file or its directory, or
a path that does not resolve, gives `pickup_entry_unverified`, as does another value on that
path; a layer that does not parse gives `pickup_entry_unreadable`. The Sessions page shows
`pickup through koinon-pickup`.

The adapter is ready for input when the composer (`›`) holds no text, no running turn shows, and
the current thread is proven idle from its own rollout, read at that moment; each input step
reads this again right before its first key, and a draft that someone started is left as it is:
before the clear the requester's last turn ended and no turn started after the ready report (an
`event_msg` record of type `task_started` after the last record at or before the report, read as
for Claude, #592: else `turn_after_ready`, or `transcript_unread` when the rollout cannot be
read back to the report; the clear reads it again after the Enter's proof and fence, right
before the key, and a turn then erases `/clear`); after it the pane's `/status` card names the
cycle's successor, which has no rollout and no prompt after the card, or whose last turn ended.
The clear types `/clear`, reads it back and submits it with one Enter; the cleared screen is the
receipt. In the same step it enters `/status` the same way: Codex writes nothing for a new
thread before its first turn, and the card names it. The reset is proven by that card's
`Session:` thread, read from the pane and its history without input, below the latest banner
with nothing of a turn before it. The pickup checks the skill file again, types `$koinon-pickup`
and submits it only when the open skill menu is complete and lists exactly one `koinon-pickup`
row, so no other entry of that name can run; then Escape, a 400 ms wait, the read-back and one
Enter. A dialog (an MCP tool approval or a command approval) is never answered by the adapter:
the cycle shows it in `waiting_prompt`, and a dashboard option is one digit, entered only while
the same dialog shows.

### agy cycle adapter

#512 adds the adapter for agy (version `agy-tmux-1`), on the facts of Antigravity CLI 1.4.7 on
Linux ([evidence](docs/sprints/2026-10-12-context-handoff/evidence.md#agy-cycle-adapter-512)). It
acts only in the session's own tmux pane. Before every key it proves the pane and that the pane's
terminal gives input to the host: the host leads the terminal's foreground process group, and
every other member of that group is an ancestor of the host or a descendant that is no agent CLI
(agy keeps its `koinon mcp` server and its status-line command in its own group). It passes the
cycle's fence. Typed text that is not submitted is cleared with `C-u`, only while a fresh read
shows exactly that text.

Probe needs Linux (`platform_unverified` elsewhere: macOS has no native evidence yet); the
host's `HOME` (`native_registry_unavailable`); the pane (`pane_unproven`, or `tmux_unavailable`);
before the clear, the
session's own conversation as its latest context epoch (`epoch_unverified`); Koinon's status
line (`statusline_unverified`, with the setup step); and the effective pickup entry. The
`statusLine` entry of the host's `~/.gemini/antigravity-cli/settings.json` must match the enabled
entry that `agy-statusline.json` records and run `hook agy-status`. The check treats an absent
`enabled` field as equivalent to `enabled: true` and requires all other fields to match.
An explicitly disabled wrapper cannot prove the active hook required for context cycles
(#1101), even when it matches the saved wrapper. The probe reports `statusline_unverified`
and gives the removal and setup steps for a recorded disabled wrapper. Setup preserves the
disabled setting until the user enables the original entry and runs setup again.

Antigravity lists
`~/.gemini/config/skills/koinon-pickup/SKILL.md` as `/koinon-pickup` unless the session's
directory has `.agent/skills/koinon-pickup/SKILL.md` or `.agents/skills/koinon-pickup/SKILL.md`,
which replaces it (in that order; a workspace `.gemini/skills` does not). The personal file must
be the binary's skill byte for byte (`pickup_entry_missing`, `pickup_entry_differs`,
`pickup_entry_unreadable`, each with the install step), and a workspace file must be too
(`pickup_entry_shadowed`, naming the file); an unknown directory is `pickup_entry_unverified`.
The pickup checks the entry again, after the clear reloaded the skills.

The adapter is ready for input when the composer between the last two rules (skipping a trailing
background-task drawer box of `○ [HH:MM:SS] ... running` rows when corroborated by a
`· N task(s) · /tasks` footer indicator, as observed on Antigravity CLI 1.5.30 on Linux, #1058,
`docs/sprints/2026-10-12-context-handoff/evidence.md#antigravity-cli-1530-background-task-drawer-1058`;
any other or uncorroborated box remains a non-composer screen) holds no text, no
menu is open, the footer shows `? for shortcuts` (a running turn shows `esc to cancel`) and no
dialog shows; after the clear the screen must still be the cleared one. A draft is reported as
`input_not_empty` and left as it is. The clear types `/clear` and submits it with one Enter only
while the composer holds exactly it and the menu selects its one `/clear` row; the receipt is an
idle composer below the latest banner, with nothing of a turn between them.

Before the clear, a user input after the ready report asks again (`turn_after_ready`, #593).
agy 1.4.12 writes the conversation's transcript to
`~/.gemini/antigravity-cli/brain/CONVERSATION/.system_generated/logs/transcript.jsonl`, one step
per line with non-negative `step_index` values; its times have only seconds, so the step order
places the report: the first step with a `call_mcp_tool` call of Koinon's `context_cycle_ready`
whose arguments name the cycle and the request revision that the report answered. A repeated
or refused call later is not the report. A `USER_INPUT` step after it is a turn: agy records a
prompt and a message that Koinon types into the pane that way. Its model's steps
(`PLANNER_RESPONSE`, `GENERIC`) and its own (`SYSTEM_MESSAGE`, `CHECKPOINT`) are not. Koinon
reads only the step's kind, source, index and the Koinon call's arguments, never the text.
Strictly increasing `step_index` values with gaps before and including the ready report are
accepted; after the ready report, each step must advance `step_index` by `+1` (#897). A
transcript that is missing, over 16 MiB, changes during the read or ends in a partial line, a
negative, duplicate or decreasing `step_index`, a gap or out-of-order step after the ready
report, no such call, and a step after it of another kind or source is `history_unread`:
the cycle waits and asks for no new handoff. The clear reads the transcript again after the
Enter's proof and fence, right before the key; a turn found then erases the typed `/clear` and
returns the cycle to `ready`.

The reset is proven by a witness. The agy status-line hook sends each conversation it reports to
`POST /v1/cycles/agy-witness` with its own PID and start; agy runs it as `sh -c` under the host.
The daemon keeps a report, in memory, only for an agy cycle from `clear_intent` to the pickup. It
reads the reporter's start, the process ancestry itself and the reporter's start again; the
reporter's nearest ancestor that hosts a live session or such a cycle, or runs an agent CLI, must
be that cycle's pinned agy host with its pinned start; an ancestor whose command cannot be read
proves nothing. A conversation that is already an agy session, live or retired, must have been
registered in that host. Otherwise the report is refused with `witness_host_unverified`. A witness registers no
session and moves no holder, claim or cursor. agy starts the new conversation at `/clear`, and its
status line reported it about 0.5 s after the Enter, before any turn or tool call; the report can
come before the receipt is recorded, so reports are kept from the intent. In `clear_intent` no
report proves the reset, so an unreceipted clear ends `uncertain` and is never entered again. In
`clear_received` exactly one conversation other than the cycle's epoch proves it; two or more, or
more than 8 in all, prove nothing. Before the pickup the newest one must still be the proven
successor. A restarted daemon has no witnesses and proves no reset.

The pickup types `/koinon-pickup` and submits it with one Enter only while the menu selects its
one row and that row shows the skill's description, as far as the pane shows it before its `...`
cut; the receipt is the command as a new submitted prompt above an empty composer (checked against
Antigravity CLI 1.5.22 on Linux: the receipt check ignores whitespace, covers wrapped
continuation rows, and still works after the startup banner has scrolled out of tmux history). A dialog is
never answered by the adapter. The evidenced command approval (`Requesting permission for:`,
`Run this command?`, numbered options and the `↑/↓ Navigate · tab Amend` hint) is shown in
`waiting_prompt` with its visible options; a dashboard option is its digit, which moves the
selection and is read back, then one Enter while the same request still shows it selected with
the same option text (the list may scroll), and the end of the request is read back. Any other dialog, such as an MCP tool approval (not observed) or
the folder-trust question, stays in the pane for the native session or the maintainer.

### Grok cycle adapter

#515 adds the adapter for Grok (version `grok-tmux-1`), on the facts of Grok Build 1.0.50 on
Linux ([evidence](docs/sprints/2026-10-12-context-handoff/evidence.md#grok-cycle-adapter-515)). It
acts only in the session's own tmux pane, with the agy adapter's proof before every key: the pane,
the host leading the terminal's foreground process group, every other member of that group an
ancestor of the host or a descendant that is no agent CLI (Grok keeps its `koinon mcp` servers
and its status-line command in their own groups), and the cycle's fence. The host's command is
also read at each proof, because an exec keeps the PID and start: it must be a Grok terminal
session using `grok-native`, `grok`, `grok-linux-x86_64`, `grok-linux-aarch64`, or
`grok-VERSION-OS-ARCH` (see the
[Linux installer evidence](docs/sprints/2026-10-12-grok-family/spike.md#linux-installer-executable-names-843)).
The Grok executable check ignores the ` (deleted)` suffix that Linux reports for a replaced
executable. Koinon refuses a Grok process with arguments that begin with `agent leader`.
Typed text that is not submitted is cleared with `C-u`, which clears the whole input box, only
while a fresh read shows exactly that text.

Probe needs Linux (`platform_unverified` elsewhere); the host's `HOME`, and its environment read
for `GROK_HOME` (`native_registry_unavailable`: a failed read is not an unset variable); the pane (`pane_unproven`, or `tmux_unavailable`); before the reset, the session itself as its latest context epoch
(`epoch_unverified`); Koinon's status line: the `[ui.status_line]` `type` and `command` of the
host's Grok `config.toml` (in the host's `$GROK_HOME`, else `~/.grok`) must equal the enabled
wrapper that `grok-statusline.json` records and run `hook grok-status` (`statusline_unverified`,
with the setup step); and the effective pickup entry. Grok lists skills from several roots and
keeps one per name: the session directory's `.agents/skills` copy wins over every user copy, and
among the user skills `~/.grok/skills` (the Grok home's) wins over `~/.agents/skills`, which wins
over `~/.claude/skills`. The effective entry is the first of these that exists. It must be the binary's skill byte for byte (`pickup_entry_missing`,
`pickup_entry_differs`, `pickup_entry_unreadable` for the Grok home's own file, each with the
install step; `pickup_entry_shadowed` for another root); a later user skill is replaced and is not
checked. A copy whose order is not verified (other project skills and `commands/koinon-pickup.md`
files in `.grok`, `.agents`, `.claude` and `.cursor` up to the repository root, the user `.cursor`
skill and commands files, and `koinon-pickup` under a `[skills] paths` entry) may be the effective
entry, so it must be the skill too (`pickup_entry_shadowed`, naming the file); without a verified
copy, such a copy is the entry. A copy that `[skills] ignore` names is no candidate. `[skills] disabled` with
`koinon-pickup` removes the entry from the menu (`pickup_entry_disabled`). A config that is not
valid TOML, or an unknown directory, is `pickup_entry_unverified`. The pickup checks the entry again.

The adapter is ready for input when the input box holds no text, no menu is open, no turn runs
(the shortcut bar below the box shows `Ctrl+c:cancel` during a turn) and no dialog shows; after the
reset the screen must show the successor's `/new` notice. A draft is reported as `input_not_empty`
and left as it is. The clear types `/new` and submits it with one Enter only while the input box
holds exactly it and the menu above it selects its `/new` row, `Start a new session`. Grok then
starts a new session in the same host and keeps the earlier one live. The receipt is the notice
`Session ID, use /dashboard to switch between sessions` above an empty input box, naming a session
other than the cycle's epoch and other than any that the screen named before the Enter.

Before the clear, a turn after the ready report asks again (`turn_after_ready`, #593). Grok Build
1.0.50 keeps each session's events in
`$GROK_HOME/sessions/ESCAPED-CWD/SESSION/events.jsonl`, one event per line with `ts` in
milliseconds; Koinon takes the one directory whose unescaped name is the host's `PWD` and that
holds the session, so no escaping rule is assumed; it writes `turn_started` when
a prompt starts its turn. A `turn_started` after the ready report is a turn; the report's own
turn started before it, and its tool call's completion, `loop_started` and `turn_ended` are not.
Its own context, such as a system reminder, starts no turn. The log is read as the Claude
transcript is, from its end back to the last event at or before the report; an event after the
report without a valid time, a time earlier than the one before it (the log's times never went
back in 49 sessions), a partial last line, a missing log or an unknown working directory is
`history_unread`. A prompt typed during a running turn waits in Grok's queue, shown as
`▾ Queued N` and its numbered rows right above the input box and the menu, with
`Enter:send now` in the shortcut bar; no file holds it until its turn starts, about 0.1 s after
the running turn ends (two live runs). While that queue shows, the pane is not ready
(`input_queued`): the cycle waits and asks for no new handoff, and the queued turn, once
started, asks again. While a turn runs the pane is `turn_running`, also with a queue: the queued
turn starts after it and asks again then, and a ready stage that times out on a running turn asks
again, as for any family. This is an exception to the #593 criterion "while the pane shows
`▾ Queued N`, no new request" (decision GROK-RUNNING-QUEUE-593, approved by the maintainer on
2026-11-03): `input_queued` does not ask again, so during a long turn it would fail the cycle at
the ready stage's 2-minute deadline and end the Enable, and the clear never runs while a turn
runs. A queue that shows when the clear would type `/new` refuses it with
nothing typed; the clear reads the queue and the log again after the Enter's proof and fence,
right before the key, and a queue or a turn found then erases the typed `/new`. Both return the
cycle to `ready`.

Each Grok read-back after a cycle key waits 10 seconds (PDR 006 Decision 6, #999): the `/new`
menu, the new-session notice, the pickup menu and its receipt, and an erase. Between those
reads the cycle releases the wake lock. The next key still waits for its fence. If the cycle
ends during the wait, the typed text is still erased only when the composer shows exactly it,
the host proof passes, and the screen positively shows the session notice for the session the
text was typed into: the successor during pickup, otherwise the session being cleared. A notice
for another session, or a screen with no session notice, leaves that draft. A capture that
finishes after the wait is not a receipt. When `/new` is typed and the menu row `Start a new session` is not read
back, the adapter erases `/new` before Enter. The cycle returns to `ready` with
`new_menu_unverified`. While the pane stays idle it does not type `/new` again. A native
dialog during that wait leaves the stage. When the dialog is gone the cycle is ready with
`prompt_resolved`, and a later idle look can type `/new`. The idle stage's
deadline ends it `failed` as `ready_timeout.new_menu_unverified`, which turns Enable off. A
draft (`input_not_empty`) asks for a new handoff, as any other draft does. After a restart an
idle pane keeps that reason. A pickup menu that is not read back stays
`pickup_entry_unverified`. A `/new` that was submitted and whose new-session notice is not read
back stays `submit_not_read_back` and uncertain. An erase that does not show an empty composer
stays unreceived. A dashboard dialog answer keeps the wake lock for its whole read-back and
waits at most 3 seconds for the dialog to go, so the controller does not end it
`prompt_unreceipted` while the answer is still in progress.

The reset is proven by a witness, with the agy contract: the Grok status-line hook sends each
session it reports to `POST /v1/cycles/grok-witness` with its own PID and start, also for an input
without usable counts; Grok runs it as `sh -c` under the host. A report is kept only for a Grok
cycle, and the session after `/new` is not registered yet when it sends its first input. After
`/new` the inputs named the new session from the same host PID. The rules of `clear_intent`,
`clear_received`, the bound of 8, the successor check before the pickup and a restarted daemon are
those of the agy adapter.

The pickup types `/koinon-pickup` and submits it with one Enter only while the menu selects its
one row and that row shows the skill's description; the receipt is one more submitted
`❯ /koinon-pickup` line than the screen showed before the Enter, above an empty input box. A
dialog is never answered by the adapter. A Grok approval dialog (a shell command, an MCP tool,
a permission-rule prompt such as `A permission rule asks before this action.`, or an auto-review
dialog such as `Auto-review blocked this action` or `Auto-review can't approve this action on
its own`) is a `┃` box above a footer `L/H:select` or, defensively, `L-H:select` (such as
`1/N:select`, `2/3:select`, `2/4:select`, `1/5:select`, or a defensive `1-5:select` range, scanned across up
to four trailing non-empty lines before the `┃` box so narrow 80-column panes with wrapped
footers still match, #991), with at least two strictly increasing numbered options bounded by `L`
and `H` (`N (●) text` or `N (○) text`; intermediate digits may be skipped, #1045); the preselected
option and the meaning of each digit come from the dialog's own rows. In `1/N:select` shell and
MCP approval dialogs, option 1 is always-approve mode and remains selectable by digit; in
`2/3:select`, `2/4:select`, and `1/5:select` auto-review and permission-rule dialogs (including
`1/5:select` forms that skip `2` and number rows `1`, `3`, `4`, `5` alongside `e edit pattern`,
#1045), the unnumbered always-approve row (`(○) Yes, and don't ask again ...`) has no digit on
Grok's screen and is therefore omitted from the numbered `options` list (#954), while a
five-option menu with explicitly numbered rows `1`–`5` exposes all five digits (#991). It is shown in `waiting_prompt` with its numbered options; a dashboard option
is its digit, entered while a fresh read shows the same dialog. In Grok the digit answers the
dialog at once: no Enter follows, and the receipt is the dialog gone.

### OpenCode cycle adapter

#513 adds the adapter for OpenCode (version `opencode-server-1`), on the facts of opencode 1.18.35
on Linux ([evidence](docs/sprints/2026-10-12-context-handoff/evidence.md#opencode-cycle-adapter-513)).
It acts through the session's own loopback server, the one that `koinon opencode` started, with
the launch password, and reads the pinned tmux pane without input. Each request has a two-second
timeout, an exact 200, no redirect and at most 8 MiB; the pickup's own request is the exception
below. OpenCode's TUI has no `/clear` that the cycle can use and lists no skill as a slash
command (a typed `/koinon-pickup` shows `No matching items`), so the reset creates a new session
and the pickup runs the skill command by API.

Probe needs Linux (`platform_unverified` elsewhere); the session's launched server
(`native_registry_unavailable`); the pane (`pane_unproven`, or `tmux_unavailable`); the model
that the pickup asks for
(`model_unavailable`): the `providerID` and `modelID` of the requester's newest finished reply,
with no `/` in the provider, so that the command's `provider/model` string gives them back
unchanged; and the effective pickup entry. `GET /command` must list exactly one
`koinon-pickup` (two give `pickup_entry_unverified`, none `pickup_entry_missing`), with source
`skill` and the template that OpenCode makes from the skill: the binary's skill body, then
`Base directory for this skill: DIR` and OpenCode's line on relative paths
(`pickup_entry_differs` otherwise). `DIR` must be `koinon-pickup` in a skill root that OpenCode
reads for the session (its configuration root's `skills`, `~/.claude/skills`, `~/.agents/skills`,
or `.opencode/skills`, `.claude/skills` or `.agents/skills` in the session's directory;
`pickup_entry_unverified` otherwise), and its `SKILL.md` must be the binary's skill byte for
byte (`pickup_entry_missing`, `pickup_entry_differs`, `pickup_entry_unreadable`, each with the
install step). An equal copy in another root is allowed.

The adapter is ready for input when the subject session (the requester, and after the proven
reset the created session) has no pending permission or question (`GET /permission` and `GET
/question`, filtered by its exact ID), the pane shows a session view whose composer holds no
text, and `GET /session/status` shows the subject idle; after the reset the created session must
also have no messages and an empty view. A draft is reported as `input_not_empty` and left as it
is. The session view is read from the current screen (`capture-pane -p -e -J`, no history): the
composer is the last block of `┃` rows at the left margin above its `╹▀` rule; the rule's width
is the message column's, left of the sidebar. The home screen's centered composer is no session
view (`input_line_not_found`).

Before the reset, a user message after the ready report asks again (`turn_after_ready`, #593): a
prompt, or a message that Koinon delivered. `GET /session/{id}/message?limit=50` lists the
requester's newest messages, oldest first, and names the page before them in `X-Next-Cursor`,
which `before` takes; the oldest page has no cursor, also when it is full (opencode 1.18.35).
Koinon reads back a page at a time, at most 20, to a message created at or before the report or
to the oldest page, then the newest message again, which must be the same, so a message that
came during the read is not missed; it reads only each message's ID, role and `time.created`,
never its parts. A message without a role or a valid time, a page out of order, a failed page, a
newer message after the read and a read past the bound is `history_unread`: the cycle waits and
asks for no new handoff.

The clear stage creates the successor (`POST /session` with the title `koinon-cycle-CYCLE`,
after a fresh read and the fence). Right before the request, after the fence, the requester's
messages are read again; a turn after the report, or messages that cannot be read, refuse the
create with nothing created, and the cycle returns to `ready`. The created ID is recorded with
the receipt, in the write that enters `clear_received`; a create whose response is lost has no
recorded ID and ends `uncertain`, and nothing is created again. In `clear_received` the select's
intent is recorded first, as the same-state event `clear_received` `select_sent`, then `POST
/tui/select-session` with the created ID is sent once; a refusal ends `uncertain`
(`select_unreceived`), and a restart never selects again. The select reads the requester's
messages again after its fence, right before the request: a turn after the report, or messages
that cannot be read, refuse it unsent. The cycle then returns to `ready` with that reason and
keeps the created session. That `ready` event after the intent is the durable proof that the
intent was not sent, so a later select is sent once again; any other intent may have been sent
and is never sent again. The next create uses the kept session while the server shows it with
the cycle's title and no messages; a kept session that no longer is ends the cycle `uncertain`
(`successor_not_empty`), and no other session replaces it. OpenCode accepts the select with `true` but gives no read-back of the session that the
TUI shows. The reset is proven by the server and the pane: the recorded session exists with the
cycle's title and no messages, and the pane shows an empty session view with an empty composer.
That proves the creation, not the display: another empty session looks the same. The pre-pickup
recheck reads the same proof.

The pickup is sent from a worker, never under the wake lock, because OpenCode answers `POST
/session/{id}/command` only after the whole turn. Under the freshly recorded `pickup_intent`, one
worker per cycle (at most 4 at once; without a free one the cycle waits in `reset_verified`,
recording nothing) checks the entry, the model and a fresh read again, passes the fence and
sends `{command: koinon-pickup, arguments: "", messageID, model: "PROVIDER/MODEL"}` once, with a
5-second timeout; the turn goes on without it. The daemon's stop cancels the workers and waits
for them. The message ID sorts as OpenCode's own: `msg_`, 12 hex digits of the intent's time in
milliseconds times 4096, then 14 base-62 digits from the cycle and the created session, so a
restarted daemon derives it again. The worker then reads the receipt back by API, every 250 ms,
until it is there or a read made after the request ended shows that it is not; a failed read is
tried again for at most 30 seconds. The receipt is the created session's only user message with
that ID, the requester's `providerID` and `modelID`, and one text part that is the entry's
template as OpenCode enters it (trimmed); the text is compared and never kept. The worker
publishes the result, and the next controller step applies it under the cycle's revision,
making no request itself, so a slow server delays no other cycle. With the receipt the cycle
moves to `waiting_pickup`; without it, the cycle ends `uncertain` (`pickup_unreceipted`), and the
pickup is never sent again. After a restart, which has no worker and no result, a worker reads
the receipt back, sending nothing.

The pickup report needs the pane's own proof that it shows the created session. The identity
plugin adds `koinon_session=ID` as the last argument of each Koinon tool call, and the TUI
renders the call as a row at a five-space indent: the `⚙` glyph alone in one color, a space in
another, then `koinon_TOOL [ARGUMENTS]` in the glyph's color; long arguments wrap onto rows at a
seven-space indent in the same color. A user or tool-output row (`┃`) and reply text in the
text's own color are no such row. While the cycle waits for the report, each controller step
reads the current view without input, and the first view with a row of the created session and
none of another session is recorded once, as the same-state event `waiting_pickup`
`pickup_displayed`. The report itself needs a current view that shows the created session and
no other: the daemon reads the pane again for at most 2 seconds, so that the report call's own
row can render, and never past the stage's or the cycle's deadline; a view read after that does
not count. A recorded earlier view
proves nothing about the current one, because another empty session looks the same. Without it
the report is refused with `cycle_display_unproven` (HTTP 409), the cycle stays in its stage and
the report may be sent again. The report also needs the created session's replies from the model
that its pickup asked for: the receipted message's `model` pair, and at least one assistant
message, each with the same `providerID` and `modelID` (OpenCode runs a command whose model it
cannot resolve on another one). A known other model ends the cycle `uncertain`
(`model_changed`) and the report is refused with `cycle_model_changed`; a read that fails can be
retried. The report's write checks the deadlines at the time after these reads. Until the
display proof has been recorded once, a deadline, a Disable or another end of a waiting pickup is
`uncertain`, not `failed` or `cancelled`. An identical retry of a completed report stays valid
when the pane changed later.

A dialog is never answered by the adapter. A pending permission of the subject session shows in
`waiting_prompt` as `OpenCode asks permission: PERMISSION`, its patterns and the options `1`
(once), `2` (always) and `3` (reject); a dashboard option is sent as `POST
/permission/{id}/reply` while the same request is pending, and its end is read back. A pending
question shows with no option and is answered in the pane.

### DeepSeek cycle adapter

#514 adds the adapter for DeepSeek (version `dsh-session-1`), on the facts of DeepSeek Harness
0.2.0-rc.2 on Linux ([evidence](docs/sprints/2026-10-12-context-handoff/evidence.md#deepseek-cycle-adapter-514)).
A DeepSeek session has no host process and no pane: the adapter acts only through the session's
harness API, with the wake's pinned loopback origin and signed cookie and the transport of the
`dsh_projections` source (each request names its arguments as the method's descriptor does:
`session/list` takes `_request`, `session/modelCatalog` none, the others `request`). Its Enable
and cycle pin no host or pane, and one unfinished cycle is allowed per session. No harness
request runs on the controller's tick or under the wake lock: the quiet point and the probe
(`ready`, `reset_verified`), the create (`clear_intent`) and the reset's proof
(`clear_received`) each run in one of the bounded cycle workers, as the pickup does, and a later
step applies the result only while the cycle is still at the revision and stage that started
it; at a stage timeout the tick reads no harness. Each effect's fence checks that the
requester remains registered with the pinned harness target. For a held cycle it also checks
that the requester still holds the address (PDR 006, Decision 1). The cycle's
request asks the session to run `koinon cycle-ready`, and the ready reply says that overwatch
starts a new harness session once this one is idle.

Probe needs Linux (`platform_unverified`), the session's harness target
(`harness_target_missing`, `harness_unreachable`), its `session/list` row with an absolute `cwd`
(`harness_session_unknown`), and its model, `modelSelection.next` or else `lastUsed` from
`session/projections`, equal in provider, model and reasoning effort to the harness default of
`session/modelCatalog` (`model_unknown`, `model_not_default`). A new harness session takes that
default, and `session/selectModel` would also save a new default, so the adapter never calls it
and changes no harness setting; the step of `model_not_default` names the harness setting that
the person can change. `skills/list` for the session must list one `koinon-pickup`
(`pickup_entry_missing`, `pickup_entry_unverified`) whose `SKILL.md` is DeepSeek's entry byte for
byte (`pickup_entry_differs`), in whichever root the harness lists it. Admission stores the pin,
schema 35's `adapter_pin` of at most 640 bytes: SHA-256 fingerprints of the harness target and
the `cwd`, and the model. Every later Probe, before each input, compares it:
another target or `cwd` fails the cycle with `target_changed`, another model with
`model_changed`.

The quiet point, before the reset (the requester) and before the pickup (the created session),
is one stable read: `running` false in the session's `session/list` row, empty `next-turn` and
`next-step` inbox lists and no active user question at one `asOfSeq`, and the history pinned at
that `asOfSeq` (`session/page` `throughSeq`) back to the newest `turn/start`, which must have a
later `turn/end`, with no `compaction/start` without its `compaction/end` after it; then the
projections and the row are read again unchanged (`harness_changed` otherwise). A budget of 4
pages of 200 messages that ends before the newest `turn/start` proves nothing. An
`approval/asked` without its `approval/decided` inside a closed turn is a crash orphan and does
not block. A created session is ready for its pickup only while it has no turn and no user
message (`successor_not_empty`). The harness has no client read of a running `/compact` other
than these events.

Before the reset, a conversation turn after the ready report asks again (`turn_after_ready`,
#593): a `user/message` or `turn/start` event whose `time` is after the report, also a message
without a turn, such as one that Koinon delivered. The scan reads the requester's history back
from its newest event, past the newest `turn/start`, to the `turn/start` at or before the report,
the start of the turn that made it, or to the log's start, in contiguous pages within the same
budget, and then the projections again, whose `asOfSeq` must not have moved. The session reports
ready from a tool call inside a turn, so that turn did not end at or before the report: a
`turn/start` at or before the report whose `turn/end` is also at or before it is not the
report's turn. Going back, each event's time must be at or before the newer one's. That
turn, an event without a valid `time`, a time out of order, a gap, a moved end and an
exhausted budget are `history_unread`: the cycle waits and asks for no new handoff. Only a
harness clock that goes back across the report's own turn could still hide a turn. Its worker
publishes the turn like any other read, and the step asks again.

The reset creates the successor: under the recorded `clear_intent` and after the pin, the
fence and a read that shows no session with the chosen ID, `session/create` with
`{sessionId, cwd}`: `session-` and a UUID derived from the cycle ID, and the requester's `cwd`.
The created ID is recorded with the receipt in the write that enters `clear_received`. A lost
or failed response leaves the cycle in `clear_intent`: the next step reads the chosen ID first.
Only a verified successful null from `session/projections` proves that it does not exist, and
then the same create is sent again; a session with that ID in the pinned `cwd` without a turn or
user message is the created one, and any other is `session_conflict`, never adopted. Before the
fence the create's worker reads the requester's quiet point again, because the ready step
applied an earlier read: a requester that is no longer quiet gets no create, and the cycle waits
in `clear_intent` and ends `uncertain` with that code at the stage deadline. After the fence,
right before `session/create`, it reads the history back to the ready report again: a turn
since, or a history that cannot be read, refuses the create with nothing created, and the cycle
returns to `ready`, whose next step asks again or waits. An
unreadable harness waits until the stage deadline, then ends `uncertain` (`reset_unproven`). The
`select_sent` event is recorded and nothing is sent: the harness has no server record of the
session that a browser shows. The reset is proven when the created session exists in the
pinned `cwd`.

The pickup runs from a worker, as OpenCode's does, under the recorded `pickup_intent`: after the
pin, the fence, a read that shows no receipt yet, a new read of the created session that is
still quiet and without a user prompt, and the created session's own selection
(`modelSelection.next`, else `lastUsed`, else the default that the pin already matched) equal to
the pinned model, `session/prompt` `{requestId, sessionId,
mode: queue, content: [{type: text, text: "/koinon-pickup"}], clientTimeZone: UTC}`, whose
request ID is a UUID derived from the cycle and the intent's time. The prompt is sent at most
once: the harness admits a repeated request ID again as another prompt, so a lost response is
never answered by a resend, only by reading the receipt back. The receipt is the
created session's only user prompt, with `source.kind` `user`, that `source.rpcId` and exactly
that text. Each admission is in the inbox while queued and then in one `agent/inbox/spliced`
entry, before its turn's `user/message`: the inbox and spliced entries with the request ID must
be exactly one, the `user/message` entries at most one, and any other user prompt fails it. A
created session that is no longer quiet, or has a user prompt, gets no pickup, and the receipt
read ends the cycle `uncertain` (`pickup_unreceipted`). The worker bounds and the step that
applies the result are OpenCode's; a restart reads the receipt back and sends nothing.

The created session runs `koinon-pickup`, DeepSeek's entry, which reads `skill.pickup` with
`koinon library read`, registers with `koinon register` (see Verified succession) and reports
with `koinon cycle-pickup`. For a held cycle, a report before the created session takes the
address returns `cycle_receipt_pending` (HTTP 409). The cycle stays in its stage and the
session registers and reports again. For an unheld cycle, pickup matches the proven successor
epoch without waiting for an address (PDR 006, Decision 1). From the create on,
`koinon cycle-status` returns the cycle to the created session as its successor. The report needs the created session and the requester still
registered with the pinned target, and reads the harness again within the deadlines: the
created session's `request/header` configs and the `message.source` of each `assistant/message`
name the pinned provider and model (and reasoning effort for the headers), with at least one of
each; without them the report proves nothing yet and can be retried. A known other model ends the cycle `uncertain` (`model_changed`) and the
report is refused with `cycle_model_changed`; a harness that cannot be read refuses it with
`cycle_harness_unreadable` (HTTP 409), which can be retried. The Sessions page names the created
session's ID and the harness's loopback web origin, where the person can open it.

### Native compaction

In `native_compaction` (#509) a Codex session's crossing admits a compaction, a cycle row with
mode `native_compaction` under the same trigger, Enable, host and pane pins, limits and audit
as the handoff cycle. It sends no request, protects no claim and needs no pickup skill or
participant address: the compaction's Probe checks the platform, the thread's rollout and the
pane only (the Sessions page shows `compaction through /compact`), and there is no Codex
version gate (PDR 006, Decision 5). Schema 34 rebuilds `context_cycles` with its three states,
copying every row unchanged:

- `compact_waiting`: admitted, holding no pane. Each controller step inspects the pane; while
  it is not ready (a dialog, a draft, a running turn) the compaction waits and records what the
  pane showed. Right before the input the session's newest reading must still select it under
  the trigger's rules (fresh source and confirmation, same epoch, at the threshold); the
  crossing's own latch does not count. Without a reading or a recent confirmation, such as after
  a restart, it waits (`context_unknown`, `confirmation_stale`). When only the caught-up mark
  admits the reading (#564), the step records that mark as its choice, in memory, and waits
  (`confirmation_pending`); the input goes after a later confirmation with the same mark and
  reading. Another mark makes a new choice, a confirmation without one ends the compaction
  (`source_stale`), and a restart forgets the choice. It ends `cancelled` with
  `mode_changed`, `threshold_changed`, `epoch_changed` or the trigger's reason (such as
  `source_stale` or `below_threshold`) when the mode, the threshold or the reading no longer
  admit it, and `failed` with the Probe's reason. For a compaction admitted on a per-model
  threshold (`cycle.threshold:ID`, #912): when the current model observation is missing or stale,
  an edited or removed override for the admitted model cancels as `threshold_changed`, a known
  epoch mismatch cancels as `epoch_changed` before unresolved-model deferral, and an unchanged
  override waits as `context_unknown` (with the input fence deferring input until fresh model
  evidence returns). A compaction whose pane is not ready within 15
  minutes of its admission ends `cancelled` (`compact_waiting_timeout.SEEN`).
- `compact_intent`: recorded before the first key. The adapter types `/compact` only while the
  composer is empty and the thread's rollout shows its last turn ended (when the step chose a
  caught-up mark, #564, the adapter reads the rollout itself at the first key and needs the same
  file, by device and inode, and the same size, from one opened file; else
  `rollout_changed`, `rollout_unreadable` or `turn_not_ended`, and no key), reads it back and
  submits it with one Enter while the composer holds exactly it. Text that is not submitted is
  erased and the compaction returns to `compact_waiting` with the step's reason, to retry when
  the pane is idle. The fence before each key also holds the family mode and the session's
  threshold, so a mode or threshold change during the input stops it. An Enter that may have been sent without its receipt (the empty composer)
  ends the compaction `uncertain`, and a compaction found in `compact_intent`, also after a
  restart, ends `uncertain` (`compact_unreceipted`); neither is entered again.
- `compact_sent`: holds the pane, so no wake notice interleaves. Before the stage and cycle
  deadlines, a fresh context reading (source and confirmation within the trigger's ages, neither
  later than the daemon's clock) of the same epoch, that its source recorded after the
  submission's receipt and below the threshold that the compaction recorded, completes it
  (`complete`, `compacted`). Codex 0.164.0 runs `/compact` as a turn
  that writes a `compacted` record and then a `token_count` of 0 input tokens in the same
  thread. Without that reading within 10 minutes it ends `failed` (`compact_unconfirmed`).

A reading of another epoch ends a compaction `cancelled` (`epoch_changed`). A compaction that
ended in `compact_waiting` (whatever the reason, a Probe failure included) or with
`epoch_changed` keeps the session's Enable, and its crossing is cleared, so the next fresh
reading at the threshold admits another; every other end turns
the Enable off as for the handoff cycle. One cycle runs per session and host at a time, so a
compaction and a handoff cycle never type into the same pane. The Sessions page shows the
newest compaction with its stages, times and result.

### Verified succession

Schema 13 adds a private host record to each session: host PID, process start value,
tmux socket and pane, plus its last `succession` result. Existing records start with no host
evidence; their owners, messages, acknowledgements, cursors and claims remain unchanged.
The daemon reads the host start through `internal/platform.ProcessStart`: Linux `/proc` field
22 or macOS `kern.proc.pid`, without cgo. A PID with a different start identifies a different
process; an inspection error proves nothing. The host is the launch's process, or the Claude
background job's process reported by its MCP server.

Registration accepts `tool_call` (default false), `clear` (default false) and optional
`tmux: {socket, pane, executable}`.
The socket is an absolute clean path without control characters, at most 4,096 bytes; the
pane matches `%` followed by 1–9 digits. The optional `executable` (#418) is the absolute tmux
that the session's own terminal runs, with the same path rules as the socket. Invalid values
return `invalid_request`.

Schema 44 (#1043) adds `review_outcomes` (`id`, `repository`, `item_key`, `head_sha`, `source`,
`verdict`, `severity`, `summary`, `touched_files_json`, `created_at`, indexed on
`(repository, item_key, id)`) and `fix_loop_state` (`repository`, `item_key`, `streak`,
`last_blocked_head`, `blocked_heads_json`, `last_source`, `last_summary`, `last_touched_json`,
`repeated_files_json`, `first_review_at`, `updated_at`, `state`, `warn_alerted_streak`,
`pause_alerted_streak`, `prior_streak`, `cleared_head`, `resolved_by`, `resolved_reason`,
`resolved_at`) for deterministic
fix-loop tracking. Existing databases migrate cleanly with both tables empty. Each
`(repository, item_key)` keeps at most the latest 32 rows in `review_outcomes` (with
`touched_files_json` bounded to 32 files and 4096 bytes) and at most 64 blocked heads in
`blocked_heads_json`; `fix_loop_state` keeps at most 256 items globally (pruning oldest
cleared `ok` items first, then oldest unpaused active items (`streak > 0`, `ok` or `warn`),
along with their `review_outcomes` rows; `paused` items are never evicted, and a new item is
refused with `409 fix_loop_full` when every slot is `paused`, WDR 003 Decision 6).
A schema 43 binary refuses the upgraded store.

Schema 43 (#955) adds `changes TEXT NOT NULL DEFAULT ''`, `review_by TEXT NOT NULL DEFAULT ''`,
`review_revision INTEGER NOT NULL DEFAULT 0` and `review_result TEXT NOT NULL DEFAULT ''` to
`decision_items`. Existing cards stay readable and start with those columns empty. A decision
or task card needs a non-empty `context` and `changes` (`changes` is earlier card references,
record decisions, or the literal `none`). `review_by`, `review_revision` and `review_result`
are empty until a reviewer records a read of that card revision. A new `decision` or `task`
needs a non-empty `context` and `changes`. An edit that does not set those fields can still
change a card from before the upgrade. An empty recipient list stays empty (PDR 007,
Decision 4). A schema 42 binary refuses the upgraded store.

Schema 42 (#941) adds `lifetime_token TEXT NOT NULL DEFAULT ''` to `sessions`. Each new
session registration or inactive-to-active revival mints a fresh random 128-bit hex token
(active renewals preserve a non-empty token, and an upgraded active row with an empty
token receives one on its next registration or monitor operation). Persisted push-monitor
subscriptions in `settings` (`monitor.subscriptions.v1`) store the subscriber's
`lifetime_token`. Restore, list, recipient lookup, and polling keep a subscription
when the session exists, is active, and has the matching non-empty token; restore,
recipient lookup, and polling also retain (without polling or delivering alerts to)
a retired requester's matching-token subscriptions while its managed context cycle
is unfinished (#1015). Deleting a
session (`Store.deleteSession`) removes its saved subscriptions in the same transaction
and clears matching in-memory subscriptions after commit. An unreadable
`monitor.subscriptions.v1` value is left unchanged and does not fail registration or
session deletion. On startup a readable row is reconciled into memory even when
rewriting it fails, and that failed write leaves the row unchanged. Each team entry
stores `members`, the peer names or participant addresses that member alerts use,
`member_keys`, the `family/id` of the session that held each peer name at start,
optional `kinds`, the selected alert kinds when filtered (`json:"kinds,omitempty"`, also
stored on each PR entry; #987), and optional `member_kinds`, per-member alert kind
overrides (`json:"member_kinds,omitempty"`, #1014).
An empty key means that `members` entry is a participant address (#952).
The row also stores `idle`, an array of `{recipient, member, at}` for `member_idle`
bounds still inside five minutes. Restore drops a bound later than the current time.
A delivery does not delete a newer bound. A release that does not store `members`,
`member_keys`, `kinds`, `member_kinds`, or `idle` rewrites the row without those fields
(so a release from before #987 drops `kinds` and restores all alert types, and a release
from #987 up to #1014 drops `member_kinds`). Restore then treats
a row without `members` as an older row and fills the launch cohort. On a downgrade
between releases that understand `kinds` or `member_kinds`, restore drops unknown saved
kinds while keeping the subscription, dropping the entry only if all saved `kinds` were
unknown (#987) and dropping a member from the restored roster if all saved kinds in that
member's `member_kinds` override were unknown (#1014).
A subscription prune keeps that array. A row with no
`members` field is an older row: restore fills the subscriber's launch cohort and rewrites
the row. When that session cannot be read, restore drops that entry and keeps the other subscriptions.
A cancelled call or a busy database leaves the row for the next restore.
A start with no members and no launch ID, or a row whose `members` array is
empty, watches nobody for `member_idle`, `context_limit`, permission prompts,
usage-limit dialogs, unsent input, or unchanged busy output until start is run again. A row that lists names and has
no `member_keys` still matches those names until the next start. A later session that
receives a stored peer name is not watched, because the row has the key of the session
that held the name at start. A stored participant address follows the session that holds
the address. An address recorded for a repository the session has left is not the
address it holds. A pane alert names that address. `koinon monitor reset` replaces only
an unreadable row with an empty object and records `monitor_subscriptions_reset` (#946; PDR 002, Decision 5).
A missing or readable row is refused with `monitor_row_not_unreadable` and left unchanged.
Start and stop still do not replace an unreadable row. A schema 41 binary refuses the
upgraded store.

Schema 41 (#883) adds `sender_session TEXT NOT NULL DEFAULT ''` to `messages` and
`room_posts`. Existing rows retain their sender name and start with an empty sender
session. Newly delivered local messages and room posts capture the verified sender
session name when it is available.

Schema 40 (#746 chunk 01) rebuilds `decision_recipients` (SQLite cannot widen a CHECK in
place) so that `kind` adds `remote`, with `pair_id` and `remote_name`; adds `pair_id` and
`remote_name` to `decision_deliveries`; adds `decision_notices` (one short notice per event and
remote recipient: cross-node ID, pair, item, reference, recipient NAME, the address as named,
event `named`, `changed`, `removed`, `withdrawn`, `closed`, `restored` or `verdict`, revision,
verdict ID and verdict, sequence and digest once sent, state `queued`, `sending`, `uncertain`,
`received`, `refused`, `unsupported` or `unpaired`, reason and times; no card text); rebuilds
`link_streams` with `stream` `message` or `notice` in its key, copying each existing row as
`message`; and adds `decision_notice` to `messages`. Every row is copied unchanged. The
migration reads the paired computers first: on each card that is not archived, a recipient
`NAME@COMPUTER` of a paired computer becomes `remote` with a `named` notice, and the current
verdict's delivery to it, when `skipped` with `unknown_name`, becomes a queued remote delivery
with a `verdict` notice. A missing link file is no pair; an unreadable one stops the open
before the migration. A schema 39 binary refuses the upgraded store.

Schema 39 (#693) adds `maintainer_authorizations` (each authorization of a maintainer client
key: its ID, key ID, public key, user, client, the statement's created time, when and by whom it
was added, and its removal time; rows are never deleted, and at most one per key is current),
`signed_receipts` (one per authorization and request: op, digest, state `recorded` or
`refused`, code, result and times, kept 7 days), and `signer_user`, `signer_key` and
`signer_client` on `decision_verdicts`, empty for a verdict that no key signed. A schema 38
binary refuses the upgraded store.

Schema 38 (#670 chunk 03) adds `link_outbox` (the queue to paired computers: cross-node ID,
pair, sender, recipient NAME, the pair's name at send, body, sequence and digest once at the
head, state, reason, the cancel request, the sticky earlier-unknown flag, and its times),
`link_streams` (each pair's outgoing next sequence and incoming high-water mark, last result
and last digest), and the nullable `link_pair`, `link_xid` and `link_sender` on `messages`
with a unique index on (`link_pair`, `link_xid`). Local messages keep null. A schema 37
binary refuses the upgraded store.

Schema 37 adds `kept_epoch` (text), `kept_revision` and `kept_read` (0 or 1) to
`context_enables`, all with defaults, for the ready-timeout retry
(READY-TIMEOUT-ENABLE-487 in PDR 006, Decision 2). A schema 36 binary refuses the upgraded store.

Schema 36 rebuilds `decision_items` and `decision_verdicts` (#537), because SQLite cannot widen
a CHECK in place: `kind` adds `task`, `state` adds `returned`, and `verdict` adds `feedback`,
`completed` and `acknowledged`. Every row is copied with its ID, each table keeps its
AUTOINCREMENT high-water mark, so an ID of a deep-archived item or verdict is never used again,
and the indexes are created again; the waiting index becomes `(id)` over only the waiting
items (`state='active' AND kind!='fyi'`), so a waiting page reads one range in item ID order
and never passes open fyi items. An `active` `fyi` item whose title starts with
`ACTION FOR YOU` becomes a `task`; its title does not change.

Schema 34 rebuilds `context_cycles` with the native compaction states `compact_waiting`,
`compact_intent` and `compact_sent` (#509, [Native compaction](#native-compaction)), copying
every row unchanged.

Schema 33 adds the table `decision_withdrawals` (#504): each agent withdrawal of a decision
item with the item, the revision it withdrew, the withdrawing peer's family and name, the
reason, the time, and the time and peer of the reopen that undid it. An upgrade starts it empty.
It also adds `decision_items.author_participant`, the author's participant (family, repository
and role) at create, or `''` for an author without one. The upgrade fills it from the author's
session where that session is still stored.

Schema 32 adds the table `change_versions` of the maintainer mode's change notices (PDR 009,
Decision 3): one row each for `inbox` and `decisions` and one for each room by its ID, each with
a 20-digit counter as text. The upgrade starts a row at `00000000000000000001` for the
maintainer's inbox, the decision board and each existing room; a room's creation inserts its
row and its deletion deletes it. Each write that changes what the maintainer's read of a topic
shows moves its counter in the same transaction: an inbox message to the maintainer, the daemon's
notices, a work notice to the maintainer, an acknowledgement of the maintainer's inbox and the
retention of its messages; a decision create, edit (also a reopen), verdict, close, withdrawal,
restore (also a reopen of a withdrawn item) and the move to the deep archive; a room's add, remove, post and post retention. A write that rolls
back, a retry that writes nothing and a refused write move nothing. The counter has a fixed
width, so an increment overwrites it in place and allocates no page, also in a control write.

Schema 31 adds `decision_verdicts.via`, the maintainer client that gave each verdict
(`dashboard` or `mcp:NAME`, PDR 009, Decision 4); a verdict from before it has `''`.

Schema 29 adds the table `maintainer_secret` (see Dashboard and session observations, PDR
009); an upgrade starts with no secret set.

Schema 28 adds `sessions.tmux_path`, which stores `executable` with the socket and pane and is
cleared with them; existing sessions start with `''`. It is a tool path, not identity: an Enable
and a cycle pin the socket and pane, and read the session's `tmux_path` when they act. `koinon
mcp` looks `tmux` up on its own `PATH`, which is the agent's, and reports the absolute path
with the pane; a path that is not absolute and clean is left out. The daemon runs it for the
session's pane proof, pane wake and cycle input only after it resolves every symbolic link to
a regular file with an execute bit, owned by root or the daemon's user and not writable by its
group or others. It reads no shell configuration and guesses no installation directory. Without
a recorded path it runs `tmux` from its own `PATH`. A recorded path that fails the check, a tmux
that is not found, and a tmux that cannot start give the fixed reason `tmux_unavailable`, apart
from a pane that tmux answered for but that does not hold the host. `koinon mcp` sends the
path at each registration: the session's first Koinon tool call, a tool call after its record
expired or was retired, and the renewal of an expired record. An ordinary renewal carries no
pane. A session whose `koinon mcp` started before the upgrade has no path until it is restarted
(docs/INSTALL.md, System mode on macOS).
`koinon mcp` sets `tool_call` for registrations triggered by native tool calls and reports a
pane only after the terminal-naming ancestor check proves it holds the host, without a
nested agent between them. Neither identity, host nor pane comes from tool arguments.

Only a tool-triggered registration can succeed another active holder of the same family,
repository and role. It requires readable host records and either the same host PID and
start value, or the same tmux socket and pane with the former host proven ended or replaced.
A candidate whose host already holds another participant is refused. Same-host succession
also requires the guard setting (30 seconds by default) without a tool call from the holder. The daemon stamps actual tool
routes, including reads, using its own clock; observation, renewal, wake and maintenance
requests do not count. Stamps are kept in memory; a daemon restart conservatively counts as
a call for the first guard period. The guard reads the stamp in the registration transaction.

`clear` is accepted only for Codex and only with `tool_call`; otherwise registration returns
`invalid_request`. `koinon hook codex-session-start` sets it. Codex runs that SessionStart
hook as a child of its host process at the first turn of the thread that `/clear` started,
with `source: "clear"`; the hook registers that thread through its own launch and ancestors,
writes nothing and always exits 0. A `clear` registration with the holder's host PID and
start value succeeds at once with `host_cleared`, also within the guard: the host itself no
longer shows the holder.

A managed cycle's reset links the holder to one successor (#196, chunk 04). After the fenced,
sub-agent, host and other-participant checks and before the guard, a candidate succeeds with
`cycle_reset` only when, in the same transaction, an unfinished cycle of this address has the
holder as its requester, is pinned to the candidate's host PID, start value, tmux socket and
pane, has proven the candidate's ID as its new native epoch (a Codex thread's ID is its epoch),
is in `reset_verified`, `pickup_intent` or `waiting_pickup` (or a prompt wait that began in
one of them), still has the Enable that admitted it and is before its stage and cycle
deadlines. This is not a general address move: every other candidate keeps the rules above. The hook has no terminal, so a cleared thread that registers without
a pane keeps the holder's recorded tmux socket, pane and tmux path (each wake proves it again). Every
other rule applies unchanged. Codex runs no hook at `/clear` itself, so until the new thread's
first turn the cleared thread stays the holder (#275). On Linux and macOS a participant notice
for a launched holder with a tmux pane is typed into that pane (see the Codex pane wake
below), so it runs as the new thread's first turn.

The session and `peers` expose `succession: {result, reason, address, holder, at,
retry_after_ms}` when present; `at` is daemon Unix milliseconds and `holder` is the former or
retained holder's peer name. Success reports `result: succeeded` with `same_host`,
`host_cleared`, `cycle_reset`, `cycle_session` or `same_pane`. Refusal reports `result: refused` with `no_host`, `host_running`, `other_pane`,
`subagent`, `holder_active`, `cycle_receipt_pending`, `fenced` or `other_participant`. `no_host` covers missing host
records; `host_running` includes a former host that cannot be proven ended; `other_pane`
includes missing pane evidence. A refused succession still registers the native peer.

A DeepSeek session has no host record, so `no_host` would refuse every DeepSeek candidate. A
DeepSeek cycle's created session succeeds with `cycle_session` (#514), checked first, before
`no_host`, only when, in the registration's transaction: the holder's unfinished cycle of this
address has the DeepSeek adapter (`dsh-session-1`), no host or pane, and the candidate's ID as
the session that its reset created; the cycle is in `waiting_pickup` or a prompt wait that began
there, under the Enable revision that admitted it and before both deadlines; the candidate's
registered harness target is the one that the cycle pinned; and it is not fenced, not a
sub-agent and holds no other alias, and the holder is still registered with that target too. In `pickup_intent`, before the pickup's receipt is recorded,
the same candidate is refused with `cycle_receipt_pending` and `retry_after_ms` 1000: it registers
again after that. A DeepSeek `koinon register` is the session's own call (`tool_call`), so it can
succeed; its renewals are registrations too.

For `holder_active`, the daemon returns a remaining `retry_after_ms`. MCP waits that duration
from receipt, rather than comparing client and daemon wall clocks, then registers at the
next native tool call even within its normal five-minute registration cache. A later call
from the holder can cause another refusal and wait. Renewals preserve the pending wait and
never initiate succession; other refusals have no scheduled retry. A fenced session cannot
succeed automatically even after the guard; only the maintainer's dashboard choice lifts it.
Each change and each new refusal records a participant event with candidate, evidence,
refusal reason, host PID and pane; repeated refusals for the same reason and holder do not
repeat the event. A successful change retires and fences the former holder atomically and
continues the participant's inbox, cursor and claims. Every holder change, including the
maintainer's choice, also returns the participant's unacknowledged `notified`, `uncertain` and
`failed` messages to `waiting` with no attempts and no notices, and sets its `read_through` back
to `acked_through`, so the new holder gets a wake: a notice accepted for the former holder,
such as a Codex thread after `/clear`, never reaches it, and what the former holder read it
did not handle. The notice budget of a participant inbox belongs to its holder.

Registration and renewal replies carry `host_holder: true` when another active session with
the same host PID and start value holds a participant address. `koinon mcp` then leaves the
terminal name to that session, and a sub-agent never names its terminal. Listings never carry
the flag.

Message calls name their `caller` as `{"family": ..., "id": ...}`; the caller must be an active
session, or the call fails with `caller_inactive`. A caller reads and acknowledges only its own
native inbox and its currently held participant inbox. It reads only outcomes of messages
its native session sent; another sender's message reads as
`message_not_found`.

- Send takes `caller`, `to` (a peer name or alias, or NAME@COMPUTER: see Messages under the
  link), an optional `reply_to`, and `body` (1–65,536 bytes of UTF-8; the
  request may be up to 6 × 64 KiB + 4 KiB, for JSON escaping). The message, the sender's peer name
  and reply address (participant address while held, otherwise peer name), and the next
  sequence number of the receiving inbox are stored in one
  transaction; sequence numbers per inbox are gapless and ordered. The reply's `message` carries
  `id`, the receiving `recipient` peer name or participant address, `seq` and `delivery_state`. Errors:
  `peer_not_found` (404) for an unknown name, `alias_unheld` (409) for an alias with no active
  holder, `recipient_inactive` (409) for an expired or retired recipient, with `details.reason`:
  `retired`; `ended` (its host process ended); `no_liveness_evidence` (no host record, a
  sub-agent, or a host that cannot be read, and its lifetime passed); or `lapsed` (its host
  runs, but its registration expired before a check kept it, as while the daemon was stopped;
  its next tool call registers it again).
- Read takes `caller`, optional `after` and optional `participant_after`, and
  `limit` (1–100, default 50) per inbox. An omitted `after` or `participant_after` starts
  that inbox after its `acked_through`, so a reader that gives no cursor gets only the
  messages that it has not acknowledged. Give 0 to read retained history (WDR 005,
  Decision 2). The reply's `inbox` has `messages`, `last_seq`,
  `acked_through` and `more` for the session; while a participant is held it adds
  `participant: {address, last_seq, acked_through, more}`. Messages are ordered within each
  inbox, session first then participant, and tagged `inbox: session|participant`. Each inbox
  page stops after about 1 MiB of bodies. Track and page both independent sequences;
  an explicit `participant_after` without a held participant returns `stale_holder`.
  Each message has `id`, `seq`, `sender_family`, `sender_name`, `sender_session`, `body`,
  `created_at`, `delivery_state`, `delivery_reason`, `acknowledged` and, for an acknowledged
  message, `acknowledged_by`: `recipient` or `maintainer`. From schema 15 an acknowledged
  message also has `acknowledged_session` (the peer name of the session that acknowledged
  it, or `maintainer`) and `acknowledged_via` (`ack`, `participant_ack`, or `maintainer` for
  an acknowledgement by the maintainer). Agents do not see the maintainer's client (PDR 009,
  Decision 4); the dashboard and the maintainer mode show it as `dashboard` or `mcp:NAME`.
  The daemon sets `sender_session` from the verified local caller's own peer name at send
  time. It stays fixed if the reply address in `sender_name` changes holders. New local
  maintainer messages, membership notices and verdict deliveries use `maintainer`.
  Paired-computer messages and decision notices, system notices without a session, and
  pre-schema-41 rows use the empty string. The paired link continues to supply
  `sender_name` as `NAME@COMPUTER`. See PDR 005, Decision 4.
  A read records the highest sequence that it returned from each inbox as that inbox's
  `read_through`, when the read started at or below `max(read_through, acked_through)`; a
  read that skips unread messages records nothing (see Handled wakes).
- Acknowledge takes `caller`, `through` (default 0) and optional `participant_through`.
  The reply adds `participant: {address, acked_through}` when it acknowledges that inbox;
  `sessions.acked_by` records the acting native session (`FAMILY:ID`). Each message that an
  acknowledgement covers records the session's peer name and the operation (#250). Without a held
  participant, an explicit participant acknowledgement returns `stale_holder` before either
  inbox changes. Each inbox's acknowledgement only moves forward: an earlier
  sequence leaves `acked_through` unchanged, and a sequence beyond the last fails with
  `ack_beyond_last` (409). A message is acknowledged when its `seq` is at most `acked_through`.
- Outcome takes `caller` and `message_id` and returns `id`, `recipient`, `seq`, `delivery_state`,
  `delivery_reason`, `wake_reason`, `notices`, `updated_at`, `acknowledged`, `acknowledged_by`,
  `acknowledged_session` and `acknowledged_via` (#82, #250). For a message that
  retention or a purge deleted, it returns `ok: true` with `id` and `delivery_state` `deleted`;
  the other fields are empty, zero or false. Any issued ID that the daemon no longer holds reads as `deleted`, also when another
  session sent it; a held message of another sender stays `message_not_found`.

The daemon has one built-in session, family `maintainer` and peer name `maintainer` (schema 7).
It has an inbox, never expires, has no repository, alias or wake target, and is never woken.
`peers` lists it last, so agents can send to `maintainer`; the session list and the session
counts leave it out. No `/v1/` caller can act as it, register it, renew it or retire it
(`invalid_request`); only the dashboard and a maintainer token (see Maintainer mode) send,
read and acknowledge as the maintainer.
The daemon sends the maintainer a message failure notice with `sender_name` `koinon`
(see Handled wakes). The notice holds fixed text, message IDs, a recipient name and
reason codes. The daemon also sends managed pickup continuations as `koinon` to the
successor's session inbox.

A message that the dashboard or a maintainer client sends as this session reaches the
recipient with `sender_family` `maintainer` and `sender_name` `maintainer`. Because `/v1/`
refuses family `maintainer` as a caller, no agent MCP tool or other `koinon` command can send a
message with that `sender_family`; only the dashboard, after a login, and `koinon mcp
--maintainer`, with the maintainer secret, can. The field is set from the sending
session, never from the body. Koinon currently treats such a message as the maintainer's
instruction and approval, because the bridge runs only locally (PDR 005, Decision 3). A message
from every other session comes from a teammate agent: the recipient does the work it asks for
and replies through Koinon (#487). The MCP server instructions, the `inbox` tool description and
`koinon guide` state both.

Each message has exactly one delivery state: `waiting`, `notified`, `uncertain`, or `failed` with
a reason. Messages are stored as `waiting`; the adapters below update delivery independently
of inbox storage and acknowledgement. While a message waits for a further notice,
`delivery_reason` says why its last notice was not handled (`not_read`, `turn_failed:CODE`, or
`pane_wake_unsent`); a failed message keeps that reason.

Replies include `ok`. Success returns `session` or `sessions`; failures report a fixed `code`:
`unauthorized` (401), `foreign_origin` (403), `invalid_request` (400), `session_not_found` (404),
`session_conflict` (409), `repository_git_unavailable` (503), `repository_git_timeout` (503),
the message codes above, or `storage_error` (500). Repository discovery reports the Git
execution or timeout category without returning command stderr or machine paths. Its Git
calls for one request share a six-second limit. A `repository_git_timeout` refusal gives
`details.calls_ms`, the time of each Git call of the request in order, and `details.limit_ms`.
On macOS the daemon asks `xcrun` once at start for the developer tools' Git, and listens only
after that lookup, which is bounded at ten seconds. While PATH gives the `/usr/bin/git` shim,
as it does for a launchd job, the daemon runs that Git, so no request pays for the shim's
lookup; without an answer from `xcrun`, when that Git is no longer an executable file, or
with another Git first on PATH, it runs Git from PATH.
The dashboard launcher and its tmux pane re-exec receive the daemon's resolved candidate.
Each uses it only when its own PATH selects the shim and the candidate is still executable.
This handoff stays in the launcher processes and avoids another `xcrun` call (#840).
Invalid-input/repository validation remains unchanged. Mutations commit before replying. A lost reply does not prove rollback;
read the retained record before retrying.

Launch creation takes `family` (`claude`, `codex`, `agy`, `opencode`, `grok`), absolute `directory` and `cli`,
and positive `host_pid`, and an optional `role` (see Participants and roles). Grok may add `session_id`, a canonical lower-case UUID that the
launcher passes to Grok as `--session-id`; other families refuse it. OpenCode also requires `address` (literal loopback with a nonzero
port) and `password` (64 hex characters). Other families refuse those credential fields.
Optional `background: true` is accepted only for Claude; `job_id` cannot be supplied at
creation.
`POST /v1/launches/job` takes `launch_id` and `job_id`, recording the native job ID
after startup: eight lower-case hex characters, or a canonical lower-case full session ID.
Repeating the same ID succeeds; changing an already recorded ID returns `session_conflict`. `POST /v1/launches/retire` takes `launch_id` and deletes only a background
launch with no recorded job ID; a recorded job prevents deletion with `session_conflict`.
Unknown launch IDs return `session_not_found`. These routes do not stop native jobs.
Optional `nested` lists at most 64 repositories inside the directory that are not part of its
repository, each `{"path", "kind"}`: a clean relative path of at most 256 bytes with no control
character, and `kind` `submodule`, `worktree` or `repository`. Optional `nested_incomplete`
says that the launcher's scan stopped early. The session target carries both; they never
change the session's repository.
The response returns `ok` and `launch_id`. The credential stays only in private launch storage;
session responses contain a `launch_id` reference and target metadata with no password field.
Launch records survive a
restart, and can bind successive native session identities from one CLI process, such as a
Codex context reset. They are stored state until the agent registers and wake adapters
use its target. All launch calls use the existing bearer authentication, request limits and
origin checks; a launch ID is an association key, not a replacement authentication secret.

### Wake delivery

Schema 6 adds durable attempt counts, retry deadlines and fixed wake reason codes to messages
in the same atomic migration as `user_version`, preserving sessions, inboxes, memory and work.
Unknown future schemas are refused before migration.

The worker wakes immediately on message writes (`INSERT` or `UPDATE` on `messages`), session
registrations (`Register`), session reactivations or address gains (`Mutate`), and participant
holder changes (`chooseHolder`), runs every 1 second while
unhandled wakes are pending or after an error, falls back to every 60 seconds when idle, and
handles at most 16 due inboxes per pass. Before any
provider side effect, it commits `uncertain` with `attempt_in_progress`. Busy or unreachable
results become `waiting`; confirmed queue acceptance becomes `notified`; ambiguous results
remain `uncertain`. Busy receivers are rechecked every 3 seconds without increasing the failed
attempt count. Other waiting and uncertain messages retry after 1, 2, 4, ... seconds, capped at
5 minutes. Attempts survive restart; a backward clock jump cannot strand a retry more than
the maximum backoff ahead. Acknowledgement and withdrawal share the submission boundary:
an acknowledgement committed before submission is never included. Provider calls have a
3-second deadline bounded by session expiry. No peer body or provider output enters a notice.

Each notice names only the quoted family/ID inbox and its sequence range: the first run of
due unhandled messages, which stops before a message whose read wait has not ended. A participant
notice names `participant:<address>` and is delivered to its current active holder's native
wake endpoint; without one its messages wait. Codex uses
the configured absolute CLI with `queue --thread ID --message NOTICE`, except for the pane
wake below. Claude requires a
same-user registry record matching its native session ID and CLI entrypoint, the status
`idle` or `shell` (the prompt with a background shell task running; the session takes the
`next`-priority notice at its turn boundary), an owned private socket/directory, and the
connected kernel UID/PID. The statuses `busy` (a turn in progress) and `waiting` (an approval
or question prompt) are a busy receiver. Key filenames hash the literal unresolved socket
path. The daemon's private same-process reply listener accepts no commands and needs no
registry entry. A Claude write remains `uncertain` because the socket
protocol provides no verifiable queue receipt; a duplicate notice is possible until inbox ack.

DeepSeek validates a canonical HTTP(S) loopback authority and pins all resolved addresses
before reading its private same-user browser-session credential. An authority-bound signed
cookie accompanies `session/prompt`, `mode: queue`, for the exact session. No proxy or redirect
is permitted. Only `ok: true` with `value.accepted: true` confirms queue acceptance. OpenCode
uses the launcher's private password on its literal loopback server. A fresh `/session/status`
read precedes `/session/ID/prompt_async`; an omitted status counts as idle only when read-only
`GET /session/ID` confirms this exact ID exists. Busy/retry and unknown sessions are not woken.

Grok (#254) types the notice into the session's own tmux pane: the socket and pane that
`koinon mcp` proved at the launched session's registration to hold its host, never a path or
pane from model input. Its screen checks currently have Linux evidence (Grok Build 1.0.50 on
Linux; macOS evidence is not yet recorded, #871). Before each wake the daemon proves the pane again: the host process
still has its recorded start value, and the pane's process is the host or an ancestor of it
with no other agent process between them. Otherwise the wake waits with
`grok_target_unavailable` and sends nothing; when tmux could not run (see Verified succession),
it waits with `tmux_unavailable`. Before reading or typing into the pane it checks
`#{pane_in_mode}` on the same tmux socket; when the pane is in a mode such as copy mode, it
sends nothing, waits with `pane_in_mode`, and retries with normal backoff (#871). It then reads the pane and types only when Grok
is idle: every line of the last input box (`│ ❯` and its bordered continuation lines) is
empty (a dimmed SGR-2 or italic 256-color gray `3`+`38;5;244` ghost suggestion with footer
`Tab/→:accept suggestion`, or Grok Build's dimmed SGR-2 or neutral dark truecolor gray
(`38;2;R;G;B` with `R == G == B <= 128`) `Build anything` placeholder, is
treated as empty only when neither `Enter:send` nor `Enter:queue` appears in the footer;
this includes a dimmed or italic-gray history suggestion of an earlier `Koinon inbox …` wake line,
while text without a qualifying style is always treated as a draft; #986, #981, #1030), no line is the running-turn status (a spinner glyph that ends with `[stop]`), and no
line below the box shows a cancel shortcut (Grok Build 1.0.50 keeps the box empty during a
turn; conversation text that mentions `[stop]` does not count). Otherwise it waits with `receiver_busy`. For Grok targets, the content-free wake notice ends with `"Read your Koinon inbox and do the work that its messages ask for."` (#953). It sends the notice with `send-keys -l`, rechecks the pane mode, and
then sends Enter. When typing the notice or checking the pane mode before Enter fails, it sends no Enter and records `uncertain` with `pane_enter_not_sent` (#842); typed text can stay in the input box, the attempt uses none of the four notices, and a later attempt that sees the retained text waits as `receiver_busy`. After Enter, it checks whether the notice left the input box: if the box still holds the exact
typed notice Koinon sent (after normalizing whitespace/wrapping, excluding dimmed ghost suggestions), it takes a fresh capture, verifies
no approval dialog or running turn appeared and the pane is not in copy mode, and retries
`Enter` only (never `Tab`) up to 3 total attempts. It records `notified` only when a read after Enter shows the box empty
and a new submitted prompt (`❯ NOTICE`, single-line or wrapped, with a matching prompt row appearing at higher multiplicity than in the pre-send capture—for example, an additional matching row or a new timestamped prompt after an older match scrolled off; a same-minute scrolled-off replacement stays conservatively `uncertain`; #1030). If the exact typed notice still sits in the input box after 3 attempts (with no dialog or running turn), it tries to clear the box with `C-u` (when the pane is not in a mode and the send succeeds) so later batches are not stuck on `receiver_busy`, records `failed` with `pane_wake_unsent` (stopping automatic wakes for that batch until the participant holder changes, putting a notice in the maintainer's inbox in the same transaction when a row was updated, and sending a fixed-text `unsent_input` `pane_alert` to subscribed team monitors; #932); otherwise (including when sending Enter fails or a dialog appears) it records `uncertain` with
`pane_submission_unconfirmed`. A directly started Grok session has no host record and gets
no pane wake. Leader mode stays refused.

Codex (#275): after `/clear`, `codex queue --thread` reaches the cleared thread, which the host
no longer shows. On Linux and macOS, a participant notice for a session started with
`koinon codex` and a recorded tmux socket and pane is typed into that pane instead. Before each
key the daemon proves the pane as for Grok and proves that the pane's terminal gives input to
the host: the host shares the pane process's terminal and is in its foreground process group,
and every other member of that group is an ancestor of the host. A child of the host that holds
the foreground is refused. Otherwise the wake waits with `codex_target_unavailable`, or with
`tmux_unavailable` when tmux could not run (#418); the message stays queued and is tried again.
Before reading or typing into the pane it checks `#{pane_in_mode}` on the same tmux socket; when
the pane is in a mode such as copy mode, it sends nothing, waits with `pane_in_mode`, and retries
with normal backoff (#871). Codex CLI
0.162.0 shows no busy marker while a reply streams, so the wake also requires the session's
observed activity to be `idle`. An unknown or busy activity waits with `receiver_busy`, as does
a screen that shows the running-turn status (`Working (… esc to interrupt)` on the nearest
non-blank, non-border row above the composer) or whose input area holds text: any text after
the mark (`›`) other than the dim placeholder, or on any row from there down to the footer
(excluding a flush-left Codex CLI 0.174.0+ horizontal border rule of at least 8 `─`
characters directly above the footer when a flush-left top border rule also appears
directly above `›`, while preserving any indented or earlier literal `─` rule inside a
draft; #976, part of #1000).
The footer is the last run of rows after a blank row (or, when the composer is framed by a
flush-left top border rule, a flush-left horizontal `─` border rule): at most
two rows, or three or four rows whose last row is the shortcut hint (`? for shortcuts`), as in
an 80-column pane where the status line wraps (#761), or the startup warnings mark alone
(`⚠ N warnings · f2 to view`), which Codex CLI 0.172.0 keeps there while the input holds text
(#825). A screen without that footer counts as busy (this same screen parser is shared by Codex
pane wakes, native compaction / managed cycles, and the team pane watcher). Each attempt sends the notice once with `send-keys -l`,
reads the input back, and sends Enter once, only when the input holds exactly the notice. It
records `notified` only when a later read shows the input empty and the notice as the latest
submitted prompt. When typing the notice, the pause after it, the read-back or the pane's proof
before Enter fails, it sends no Enter and records `uncertain` with `pane_enter_not_sent`; the
typed text can stay in the input. This result retries with normal backoff and uses none of
the four notices. A later attempt that reads the retained draft in a proven pane waits as
`receiver_busy`. If the pane cannot be proved, the attempt can wait as
`codex_target_unavailable` or `tmux_unavailable`. When sending Enter fails, or a read after
Enter does not show the submitted notice, it records `uncertain` with
`pane_submission_unconfirmed`. Enter may have reached the pane, so this result counts as
a notice and starts the read wait. A message still unread after its read wait gets a new
attempt. A session inbox notice, a session without a pane and a direct start keep the queue.

The `codex queue` command has 3 seconds, or less when the session expires sooner. Exit 0 is
`accepted`. A normal non-zero exit is `waiting` with `queue_failed`: the queue did not take the
notice, so it is not counted as a notice and is retried with backoff. The time bound is
`uncertain` with `queue_timeout`, output still held 100 ms after the exit `queue_drain`, and any
other wait error, a signal among them, `queue_unconfirmed`; these may have queued the notice and
count under the notice limit, and an exhausted message keeps that code in its wake reason. Each
failure writes a `codex_queue` daemon log event with `reason`, `exit_status` (-1 when there is
none) and `detail`: the first line of the command's stderr, cut to 256 bytes. The notice (also
escaped) becomes `<notice>` and the thread ID `<thread>`. Of the other words, only a plain word
of lower-case letters (one capital first, joined by `-`, `/` or `_`) and a number of up to six
digits are kept; any other word becomes `<private>`. A word that names a credential, such as
`password`, `client_secret`, `token`, `key` or `Bearer`, ends the kept text: the rest of the
line becomes one `<private>`. No provider text is stored (#466).

Before a `codex queue` wake of a launched Codex session that holds its participant address, the
daemon checks that the host still shows that thread (#275). Codex CLI 0.162.0 with
`--no-daemon`, as `koinon codex` starts it, starts a new `koinon mcp` server under the host at
each `/clear`, before the new thread's first turn, and for a sub-agent thread. The daemon reads
the children of the session's recorded host process (PID and start value), keeps those whose
executable is `koinon` with first argument `mcp`, and reads when each started (Linux:
`/proc/<pid>/stat` start ticks against `/proc/uptime`; macOS: `p_starttime`). A server that
started after the holder's latest proof, at the same time or up to 1 second before it (the
start read can be early by that much), makes the wake wait with `codex_thread_unproven`, so no
turn runs in a thread that the host may no longer show. The proof is the latest of the holder's
first registration, its last tool call, and its last `codex_rollout` activity event less 2
seconds (a turn that `/clear` ends can record its end at about the time the new server starts).
While the wait lasts, a cleared thread runs no turn, so a later event or call proves the
holder; a new thread that takes the address (`host_cleared` or same-host succession) ends the
wait too. A process table, host, child command or server start that cannot be read also waits,
unless the child has ended. A sub-agent's server starts within the holder's turn, while the
wake waits for the turn anyway; one started in the last 2 seconds of that turn delays the wake
until the holder's next call or turn. Tool-call stamps and observations are kept in memory:
after a daemon restart the proof is the first registration until the session's server reports
the rollout again. A managed Codex handoff, held or unheld, also makes the queue wait with
`codex_thread_unproven` if the same recorded host and pane have a qualifying event at or
after that proof. Qualifying events are `clear_received`, `reset_verified` and a
`clear_intent` without a later definitely-unsent return to `ready` or `waiting_ready`.
An unrelated transition such as a timeout does not advance that event's time. Newer proof
or registration on another binding lifts the managed-clear fence (PDR 006, Decision 1).

On Linux (checked against Antigravity CLI 1.5.22), Antigravity (#844) can take a session or
participant notice in the tmux pane recorded by `koinon agy`. On other platforms the wake worker
does not list Antigravity inboxes and leaves them to the Stop hook.
A fresh `waiting` activity observation defers with `receiver_busy`. For each other state,
including a fresh `busy` report, the daemon proves the pane's ancestry and captures its screen.
An idle screen can establish readiness while the status line still reports `busy` (#919).
A draft, a running turn or an approval dialog defers with `receiver_busy`, except that a leftover draft
matching the current or earlier typed notice for this target (with no running turn, menu or
dialog) is erased with `C-u` on a later pass so the wake can recover. An idle screen has an empty
composer (as the agy cycle adapter reads it, including the corroborated background-task drawer
skip, #1058) with its menu closed and its idle footer. Only then does the daemon prove the host
and foreground group as the Antigravity cycle adapter does and read the screen again.
Tmux copy mode defers with `pane_in_mode` and the daemon sends no keys while it is active.
A failed proof or capture waits with
`agy_target_unavailable`, or `tmux_unavailable` when tmux could not run. The wake worker
leaves a session or holder without a recorded pane for the Stop hook.

The daemon types the literal notice once, proves the pane again and reads back the full
notice before sending Enter once. A wrapped notice is compared across its rows. A new
submitted notice above an empty composer records `notified`, including when the startup
banner has scrolled out of tmux history. An attempt that sends no
Enter records `uncertain` with `pane_enter_not_sent` and uses no notice. After such an
attempt the daemon can send `C-u` to erase the draft only if it still proves the pane and a
fresh read shows the full notice as the draft. The pane wake has up to 12 seconds, with up
to 3 seconds for each read-back and less time if the session expires sooner. A send or receipt
failure at or after Enter records `uncertain` with `pane_submission_unconfirmed` and counts
as a notice. The pane worker and Stop hook serialize their claims and records under the same
lock while pane I/O runs outside it.

`POST /v1/wake/agy-stop` takes `caller` with family `agy` and the hook's native conversation ID.
It offers an unhandled notice at that turn boundary, leaving delivery `uncertain` with
`stop_offered`. The offer counts as a notice (see Handled wakes). Stop can offer a notice
during pane retry backoff when the pane sent no Enter. A pane wake that may have submitted
the notice keeps its read wait. The
Stop hook returns `{"decision":"continue","reason":NOTICE}` only for that offer; otherwise `{}`,
including when the daemon is unavailable. `GET /v1/status` and dashboard health expose `wake`
counts (`waiting`, `uncertain`, `notified`, `failed`), grouped fixed reason codes and a storage
fault, without message bodies or credentials. The counts cover messages that are neither
acknowledged nor read. Queue acceptance does not prove model processing.

#### Handled wakes

Schema 15 (#250) adds `sessions.read_through` and, on messages, `wake_notices`, `ack_session`
and `ack_via`. A message is handled when its `seq` is at most `acked_through` or
`read_through`; the worker wakes only for messages that are not handled. A read therefore
ends the notices for what it returned, even before the agent acknowledges it.

A result that may have put the notice in front of the agent counts as a notice: `notified`,
or `uncertain` other than `attempt_in_progress`, `invalid_adapter_result` and
`pane_enter_not_sent`. An Antigravity Stop offer counts as a notice. Each message counts its
own notices; a notice whose range spans a
message that is not yet due leaves that message's count and wait unchanged. After its 1st, 2nd, 3rd and 4th notice it waits 2, 4, 8 and 16
minutes for a read. When the wait ends and it is still not handled, it gets `delivery_reason`
`not_read` and a new notice; the adapters' busy check defers that notice without counting it.
Results that never reach the agent (`waiting` reasons and `pane_enter_not_sent`) keep the
backoff above and do not count. An adapter `failed` delivery (currently Grok `pane_wake_unsent`,
#932) records its fixed `delivery_reason`, clears `wake_next_at` so automatic wakes stop for
that message range until the participant holder changes, and puts a notice in the maintainer's
inbox in the same transaction.

A Codex turn that fails reports the fixed code of `codex_error_info` from the rollout on the
idle activity observation as `turn_error`: `server_overloaded`, `usage_limit_exceeded`,
`unauthorized`, `response_too_many_failed_attempts`, `context_window_exceeded`,
`internal_server_error`, `http_connection_failed`, `response_stream_connection_failed`,
`response_stream_disconnected`, `bad_request`, `sandbox_error`, `cyber_policy`,
`misalignment_policy_violation`, or `other`. The error's message text is never read. A failure
observed after a message's last notice sets `delivery_reason` to `turn_failed:CODE` at once,
in the session's own inbox and in the participant inbox that it holds; each reported failure
is applied once, for every Codex session;
the next notice keeps the wait, so a capacity outage does not use the notices up in a minute.
Other families report no turn result; for them the read wait applies.

A message that is still not handled when the wait after its 4th notice ends, or that has a
failed turn after its 4th notice, becomes `failed` with that reason, and its notices stop. This
applies in every family's inbox, Antigravity's included, and to a participant inbox with no
active holder. A read that a holder change overtook does not advance the new holder's read. In
the same transaction the daemon puts one notice in the maintainer's inbox naming the message
IDs, the recipient, the notice count and the reasons. The recipient still finds the message
unread. Wakes stay content-free: a further notice never carries peer text and never changes
the recipient's model or settings. Expired/retired sessions keep their inboxes,
until retention deletes them, and receive no new wake until registered again.

### Retention

The maintenance loop runs a retention sweep after each work sweep (#216). Schema 9 adds three
session columns for it: `ack_mark` and `ack_mark_at`, the sweep's acknowledgement mark, and
`purge_at`, the time of the maintainer's purge mark (0 when unmarked). The periods are fixed:

- **Acknowledged messages: 30 days.** When an inbox has acknowledged messages and no mark waits,
  the sweep records a mark: every message at or below the acknowledged sequence was
  acknowledged by that time. Thirty days after the mark, the sweep deletes those messages. A
  message is therefore deleted between 30 and 60 days after its acknowledgement, never sooner.
  An unacknowledged message is never deleted by retention.
- **Inactive sessions: 30 days** after their activity ended: the retirement time of a retired
  session, otherwise the expiry time (0 for an imported session without one). The sweep deletes
  such a session with its peer name when it holds no message and no active claim bundle owned
  by its consumer key `FAMILY:ID`. A session with unacknowledged messages stays until they are
  acknowledged, by the recipient or by the dashboard `clear`, and their own retention has
  passed. The deleting transaction reads every condition again, so a session that registered
  again meanwhile stays. The address that it held stays reserved for its participant; the
  holder rules apply at a later registration or renewal. Its released peer name is free at once,
  so a later session can receive the same name; a default memory consumer, which is the peer
  name, then continues the earlier cursor.
- **Purge.** A session that the maintainer marked for purge is deleted by the next sweep with its
  whole inbox, unacknowledged messages included, and its names, without a retention period.
  Its live claims are released first, each as the owner's release with the checkpoint
  `Released by the maintainer's purge of the session` and a work event that names family and
  name `maintainer`. A claim whose lease expired waits for the work sweep's reconciliation; a
  claim that cannot be released keeps the session until a later sweep. Removing the mark stops
  the purge: the sweep reads the mark again before it releases each claim, under the lock that
  removing a mark also takes, and in each transaction that deletes messages or the session.
  Claims released and messages deleted before the removal stay so.

The command line marks and changes sessions in bulk (#388). `POST /v1/cleanup/sessions` takes
`action` (`list`, `purge`, `unpurge`, `retire` or `clear`), a selection (`names` as peer
names, `state` of `active`, `expired`, `retired` or `purge-marked`, `family`,
`inactive_for_seconds` by the retention rule) and `apply`. A change without a selection is
`invalid_request`; an unknown name is `peer_not_found`; the maintainer session is never
selected. It returns at most 1,000 `sessions` (`name`, `family`, `id`, `state`,
`inactive_since`, `unacknowledged`, `live_claim`, `purge_marked`, `revision`) with
`truncated`, narrowed to those the action applies to (retire: active; purge: unmarked;
unpurge: marked). With `apply`, each runs the dashboard action's store path at its revision
and writes its audit record by `cli`; `results` lists each `name`, `result` and refusal
`code`. `POST /v1/cleanup/claims` (`held_by` peer names, `apply`) lists at most 1,000 live claims
held by expired or retired sessions, by the sweep's live-claim rule (`holder`, `repository`,
`work_id`, `title`, `revision`, `generation`, `consumer`); a participant's claims are not
listed. With `apply`, each runs the dashboard's `release` as the owner, with the checkpoint
`Released by the maintainer from the command line`, audited by `cli`.
`POST /v1/cleanup/rooms` (`room_ids`, `apply`) lists the current members whose session is
expired or retired (`room_id`, `room`, `ordinal`, `label`, `state`); a participant member is
not listed. With `apply`, each is removed as the dashboard's `room-remove`, audited by `cli`.
`POST /v1/rooms/delete` (`room_id`) deletes a room as the dashboard's `room-delete`, audited
by `cli`; an unknown room is `room_not_found`.
`POST /v1/maintenance/sweep` runs the work, liveness and retention sweeps once, never
alongside the scheduled one, and returns the retention `counts` and `marked_for_purge`.

A send to a deleted peer name is `peer_not_found`. Each deletion is a control write (it may use
the storage reserve) in its own transaction: at most 500 messages per transaction, 10,000
messages per sweep for both rules together and 100 sessions per rule and sweep, so a sweep holds the storage boundary no longer
than the work sweep does. Memory entries, work items and audit records keep their own retention.

`GET /v1/status` (and `koinon status`) and dashboard health report `retention`:
`message_retention_days`, `session_retention_days`, `marked_for_purge`, `last_sweep` (Unix
milliseconds), `last` with the counts of the last completed sweep (`messages_by_retention`,
`messages_by_purge`, `sessions_by_retention`, `sessions_by_purge`, and the sessions past their
period that it kept: `held_unacknowledged`, `held_claims`), and a `fault` code with `fault_at`
when the last sweep failed.

### Memory stores

The daemon holds one memory store per Git common directory: the store of a request is the
repository that the daemon recorded for the calling session, so every worktree and
subdirectory of a repository share one store. A session without a repository gets
`repo_unresolved`. Each request names its `caller`, which must be active, and an optional
`consumer` (1–128 characters). A holder defaults to `participant:<address>`; a non-holder
keeps its peer-name cursor. Explicit participant consumers also require their current native
holder; other custom keys remain asserted provenance. Entries record the caller's family and
peer name (`writer_family`, `writer_name`). Participant cursors additionally retain `actor`
(`FAMILY:ID`) for their latest caller mutation, shown with each consumer in `status`.

The operations are `record`, `sync`, `ack`, `recall` and `status`. Entry fields, types, scopes,
limits, supersession and revocation follow contract 4 of
[PARITY-MEMORY-DESIGN.md](docs/PARITY-MEMORY-DESIGN.md). A response is `{"ok": true, "result":
...}` or `{"ok": false, "code": ...}`, and the `code` names the recovery path:
`snapshot_expired` and `stale_page_token` require restarting `sync`; `snapshot_incomplete`
requires paging to the end before acknowledging; `consumer_retired` requires a new consumer
key; `capacity`, `entry_too_large`, `idempotency_conflict`, `retry_deadline_expired`,
`not_issued`, `foreign_snapshot`, `snapshot_open` and `not_bootstrapped` describe a refused
request that changed nothing. A second replacement of the same entry is a successful write whose
result carries `conflicts_with`, naming the replacement it competes with; both stay live.

A `record` carrying `key` must also carry `deadline`, an absolute epoch second fixed before the
first send and repeated on every retry. Within it a repeat returns the original sequence with
`duplicate` true; past it the request is refused with `retry_deadline_expired`, because the
daemon cannot tell whether the first attempt landed. The result echoes `deadline` and reports
`idempotency_horizon`, the longest deadline the daemon accepts.

A `sync` returns either `kind: snapshot` with `snapshot_id`, `entries`, `page_token`, `total` and
`more`, or `kind: delta` with `entries`, `cursor`, `next_cursor`, `head` and `more`, and never
advances a cursor; only `ack` does. Continuing a snapshot requires both `snapshot_id` and
`page_token`. An `ack` carries `snapshot_id` once every page has been issued, or `through` for a
delta. `recall` and `status` return `more` with `next_before` and `next_after`, null when nothing
remains. Pages are bounded by encoded bytes. Sequence numbers come from a durable head that only
advances; reclaiming entries moves the retained-history `floor`, and a consumer below the floor
gets a fresh snapshot instead of a gap. A snapshot holds stored records, not a summary.

Every result is record format 2, and `record_format` is not a request field; unknown fields are refused. Recall is the
complete substring scan (`indexed: false`); there is no full-text index. Idempotency rows carry
the scheme of their fingerprint and are compared only by that scheme, so rows imported from
another runtime keep their own. A committed head change calls one content-free hook with the
repository only; synchronization, acknowledgement and a rolled-back write never call it.

The per-repository socket service of the Python runtime (`hello`, `stop`, owner records,
generations, the subscription socket) has no equivalent: the daemon serves every store. Its
storage bound applies to the daemon's one database instead. The database runs with 4,096-byte
pages, a write-ahead log with exclusive locking (no shared-memory file), cache spill off,
in-memory temporary storage, incremental auto-vacuum and full synchronization; every setting is
read back at start and a mismatch refuses the database. Every write of the daemon first proves
the log empty (a truncating checkpoint reports nothing busy and nothing left, and the log file
is absent or empty), so the log never holds more than one transaction. The database stays below
a page ceiling derived from 1 GiB for the database and its log; ordinary writes (registration,
messages, launches, memory records, consumers and snapshots) stop 2,048 pages earlier, and that
reserve serves progress and withdrawal (renewal, retirement, acknowledgement, delivery state,
page issuance, supersession, revocation and expiry). A write the ceiling refuses rolls back
whole as `capacity`. A failed proof, or a reserved write that the engine still refuses, blocks
writes with `storage_blocked` while status and reads keep working, until `koinon recover`
(`POST /v1/storage/recover`) proves the log empty again. A proof that ends because its request
was canceled or timed out proves nothing and writes nothing: it refuses only that request,
records no block, and the next write proves the log again. An outside read-only reader of the
database, such as a backup tool, does not block or delay writes. `GET /v1/status` reports `storage`:
pages, ceilings, the log size, the work debt and the blocked state.

### Work items

The memory store of a repository also holds its work items, with the contract of
`docs/WORK-ITEMS-V1.md` and the commands of `docs/WORK-ITEMS-COMMANDS.md`. Each wire operation
is a route: `POST /v1/work/work-create`, `work-get`, `work-list`, `work-propose`, `work-edit`,
`work-start`, `work-update`, `work-release`, `work-finish`, `claim-renew`, `work-report`,
`work-accept` and `work-reject`. A request names
its `caller` and the fields of the commands table; unknown fields are refused, and types are
strict (a boolean is not an integer, times are finite numbers). The optional `consumer` (1–128
characters) names a stable key. For legacy claims, a holder defaults to `participant:<address>`; a non-holder
uses its native `FAMILY:ID`. Only the current holder may use a participant consumer, including
an explicit one, for any operation or keyed retry. A successor continues the same participant
claim generation and deadlines; existing native-session claims keep their owners and leases. Results are `{"ok": true, "result": ...}`; a refusal carries
its code and, for `claim_conflict` (holder, generation, expiry, resource) and
`revision_conflict` (current revision), bounded `details`.

Each work event records `actor` (`FAMILY:ID`) next to its consumer, stored in
`work_events.actor` and returned with work events in memory deltas. Historical events and
daemon maintenance without a native caller keep an empty actor.

Schema 16 adds mutually exclusive typed `proposed_role: {family, role}` and consumer
proposals; empty role targets the default participant. Current item/list views report the
proposal and `role_resolution` (`held`, `unheld`, `conflict`, optional address/held peer).
The current native holder accepts a role proposal using the existing lease engine and
exclusive resources. Its bounded `native-work:` consumer is derived from SHA-256 of the
JSON tuple `[family, native ID]`; explicit consumers must match. The native actor digest is
stored on the claim bundle and its ownership replay rows, checked before owner writes/replays
inside participant serialization and the existing transactions, and retained for the entire
generation even if the proposal changes. A different native session starts only after
release/expiry with its own consumer and generation. Claim views label `ownership` as
`native` or `legacy`. Migration defaults old claims/replays to legacy, preserving consumers,
generations, deadlines, inboxes and cursors. See [PDR 004, Decision 1](docs/product/pdr/004-work-results-role-routing.md).
The authenticated dashboard and explicit purge retain their existing maintainer release and
finish controls. Their ownership replay rows keep the claim's native
binding for agent callers. Retention recognizes the same digest derived from recorded native
session keys, including in its deleting transaction; participant claims keep their continuation.

Schema 17 adds reported results and verdicts (PDR 004, Decisions 2 and 3). `work-report`
(`claim_generation`, `if_revision`, `summary` up to 2,048 bytes, one to eight `references`,
`key`, `deadline`) is an owner write in the ordinary write class. In one transaction it
reserves the verdict, releases the claim bundle and its resources, clears the progress
deadline and sets lifecycle `reported`; its `reported` event payload freezes the summary,
the references (as the item's `references`), the scope revision and the claim generation.
The item keeps `report_seq`, `report_consumer` and the reporting native session's digest,
which views do not show. `work-get` adds the frozen `report`; views and list summaries carry
`report_seq`, `report_consumer`, `verdict` and `verdict_seq`. A reported item does not expire
and refuses start, edit, update, release, finish and another report with
`invalid_transition`; `work-propose` keeps it reported. `work-accept` and `work-reject`
(`if_revision`, the current `report_seq`, one to eight `references`, `key`, `deadline`;
reject also `criteria`, `non_goals` and optional `title`) are control writes that spend the
item's verdict credit. Accept finishes the item as `completed`, and its 30-day retention
starts. Reject writes a new scope revision and returns the item open with no claim. A
verdict ends the reported round: it clears the item's `progress`, `checkpoint`,
`next_artifact` and `blocker`, and its evidence replaces the item's `references`, as a finish
does; the report keeps its own in its frozen event. Each writes an `accepted` or `rejected`
event whose payload adds `verdict_evidence` (`report_seq`). A stale `report_seq` refuses with `stale_report`; a verdict on
an item that is not reported with `invalid_transition`. The reporting consumer, and every
consumer of the native session that reported, refuse with `own_report` before a replay and
again in the committing transaction; another native session's consumer may record the
verdict, including a later holder of the same participant.

A report that cannot fund its verdict refuses with `capacity` and keeps its claim: at most 16
pending verdicts per store and 32 across the daemon, a free scope revision on the item, and
the verdict's pages, slots and bytes after every other promise. Each pending verdict holds
1,024 pages of the page debt and one entry, event, replay and scope revision slot and 64 KiB
of logical bytes in the store's ceilings (`docs/WORK-ITEMS-GO-STORAGE.md`). A verdict with
the maximum scope and eight 512-byte references fits its event bound; references whose JSON
encoding grows (escaped characters) can refuse with `record_too_large`, as for a finish.

Schema 18 adds durable work-notice audiences. `work-list` also accepts `created_by_me`,
matching the caller's validated consumer. Creator and assignment queries page the current
inventory independently of a continued memory cursor. Frozen snapshots and deltas retain
their existing read/acknowledgement and retention-floor contract.

The daemon binds the post-commit memory-change hook to work-notice reconciliation, also
running it at startup, after registration or holder changes, and every 30 seconds. Retained
work events reconstruct relevant audience heads: assignment, scope and daemon changes reach
current assignees, assignment removal reaches the previous assignee, reports reach creators, and verdicts reach the
reported worker. A report freezes the reporting native session's `participant_role` when
it has a participant; an older report without that metadata uses its recorded event actor.
Role recipients follow the same store's current holder. Custom consumer recipients use
verified registry/cursor or creator-actor provenance; a claimed consumer is never parsed
as a native ID. Unresolved audiences remain queryable.

A worker's own start, progress, release, finish and report do not advance the assignment
audience, so recording its response to a notice does not create another wake. Routing-history
reads decode only relevant fields outside the memory operation lock; cleanup rechecks the
observed store head in its transaction before removing an unused row.

Each store retains at most 256 `work_audiences` rows, containing the audience, relevant head,
last notice head and one pending message reference. A pending notice coalesces later changes.
Inbox read and acknowledgement remain distinct; after acknowledgement, a later head queues
the next notice. At saturation no extra row/notice is allocated and no pending audience is
evicted. A row is reclaimed only after its retained relevant work and pending notice are gone.
Reconciliation retries omitted audiences after reclamation. `memory_status` exposes
`work_notifications` (audiences, limit, pending, unresolved, missing_audiences, saturated,
observed_at); usage includes audience rows and their logical bytes.

Work notices have sender family `daemon`, sender name `koinon-daemon`, and a body containing
only the repository work-head/query pointer. They reuse provider wake and task-failure retry
handling. Transport acceptance does not establish receiving-model handling. Enqueueing and
advancing a notice is an ordinary transaction after the work event commits. A refusal leaves
the work transition and its funded controls intact for later reconciliation. Audience rows
use ordinary storage and logical ceilings, with no notification allocation in a funded
report/verdict transaction.

`work-list` accepts `assigned_to_me`, `created_by_me` and keyset `after`. Responses retain `truncated`, add
`more` and nullable `next_after`, and keep their 100-item/48-KiB bounds. Matching proposals
are discovered through the current consumer or the actual held family/role in this store;
no unheld/conflicting role is assigned by guessing. Page to the end, then use current queries
plus retained memory catch-up for changes between pages, without resetting a cursor.
Work-change notices are coalesced (Work notices, above); after a notice, reconnect or missed
wake, current queries and memory catch-up recover the changes.

Work IDs are 32 lowercase hexadecimal characters from a per-store counter that never
decreases. Every observable mutation and due transition writes, in one transaction, the item,
its scope history when the scope changes, one stream entry of type `work-event` (empty body,
scope target the work ID, the caller's provenance), the immutable event payload (the item view
at that moment), the advanced head and the replay result, and calls the change hook after the
commit. Renewal writes no event. Deltas carry `event_kind`, `work_id` and `payload`; a snapshot
adds one frozen `work-item` view per retained item, ordered by ID after the notes. Recall and
note snapshots exclude work entries, and a note cannot supersede or revoke one. Replay rows
are kept apart from note idempotency rows, carry their fingerprint scheme, and return the
original result with `duplicate: true` after participant/native actor validation and before
mutable preconditions or due transitions.

At a statically valid request for a known target, the daemon first records at most one due
transition of that target (`lease-expired` wins over `progress-overdue`); malformed requests,
unknown targets and replays never cause one. A maintenance sweep runs at start and 30 seconds
after each sweep ends, never overlapping: per store at most 32 due transitions, then at most one
inactive claim bundle and one finished item past its 30-day retention. Memory status reports
`work_maintenance` (`enabled`, `last_successful_sweep`, `observed_at`, `pending_due`,
`expired_items`, `inactive_bundles`, `fault`, `fault_at`, `skipped_submissions`) and
`work_debt` (`overdue_credits`, `end_credits`, `verdict_credits`).

A create in a store that holds its 128 items first removes the oldest finished item (earliest
expiry, then work ID), with its inactive claim bundle, also before its 30 days (#529). Open,
active, blocked and reported items are never removed; a store without a finished item refuses
the create with `capacity`. A replayed create removes nothing. A finished item thus stays for up
to 30 days, and `work_not_found` answers for it after its removal.

The limits are those of the implementation design per store (128 items, 16 claim bundles, 64
scope revisions per item and 1,024 in all, 2,048 events, 12 MiB of work usage inside the shared
32 MiB, work entries counted in the 5,000 entries) and at most 32 retained claim bundles across
the daemon. Every retained bundle holds an overdue and an end credit until it spends them; the
pages, logical bytes, entry, event and replay slots that those credits reserve
(`docs/WORK-ITEMS-GO-STORAGE.md`) are kept free by every other write of the daemon, so a promised
release, finish or expiry can still commit when ordinary writes refuse. A mutation's item view
must leave 1 KiB of its 16 KiB bound free, so that its later due events and observations always
fit. Replay compares the decoded request, so equivalent JSON spellings are one request. The
daemon refuses a database whose header schema format is not 4, or whose schema objects (tables,
indexes, triggers, views) differ from those it creates for the database's schema version, checked
before and after a migration.

Checkout coordination uses the existing exact-resource lease engine. A read-only local
`koinon work checkout [--directory DIR]` derives `checkout:v1:SHA256`, hashing the JSON pair
of canonical Git common directory and worktree root with inherited Git overrides removed.
The authenticated `POST /v1/work/checkout-status` takes `caller` and nonempty `directory`,
which must resolve inside the caller's recorded repository. Its `result` carries
`repository`, `directory`, `resource: ["exact", KEY]`, `observed_at`, `state` (`held`,
`released`, `expired`, `unclaimed`) and nullable `writer`. A writer carries `work_id`,
`generation`, `consumer`, optional exact native `peer`, work `revision`, `expires_at`,
`lease_valid` and `checkpoint`. Reads create no store or claim and reconcile no expiry.
Inactive bundles are bounded and reclaimable; `unclaimed` does not prove an old writer
stopped editing. Writers explicitly include the resource in `work-start`.

`POST /v1/work/checkout-request` takes the same fields plus optional string `note` (up to
1,024 UTF-8 bytes). It sends an ordinary `checkout_writer_request` JSON message to
the current native writer, including resource, work ID and generation. A participant
consumer resolves only to the active holder of that address in the same repository; an
unheld participant has no peer. The holder is re-read inside the send transaction, and the
current holder's own request is refused with `invalid_request`. Its
result carries `checkout` and `message` outcome. It changes no ownership. An unheld role
refuses with `checkout_unheld`; an unaddressable custom consumer with `writer_unaddressable`.
Request delivery follows the existing content-free wake and acknowledgement protocol.

`work-release` additionally accepts paired `handoff_to` (exact same-repository peer name)
and `checkout_resource` (derived key). It verifies that the live owner/generation holds
that resource, releases the entire bundle and saves its checkpoint, and inserts one
`checkout_writer_handoff` JSON message in the same transaction. The result adds
`role_released: true` and a `message` outcome. Paired key/deadline retries replay that outcome
without a second message. Aliases/foreign peers refuse with `invalid_recipient`; a missing
resource with `checkout_not_held`; inactive recipients and stale claims retain their
existing refusals. This message-adding release uses ordinary admission; a plain release
keeps its funded control allowance. Notification is an offer to explicitly pick up, not a
reservation or ownership transfer. The recipient reads the checkpoint and current status,
then `work-start`s with the same resource; a successful start issues a new token. No new
lease engine, schema, filesystem enforcement or permission grant is introduced.

### Skill and setup catalog

The daemon retains one catalog built from the binary's embedded canonical sources at startup.
It requires no runtime checkout or files beside the installed binary. `catalog_digest`
identifies the complete canonical catalog and matches the same binary's version report;
destination metadata in query results is filtered to the validated caller's family.

`POST /v1/library/list` takes `caller` (an active registered session), optional `after` (the
previous page's catalog ID) and `limit` (1–33, with 0 or omission selecting 16). It returns
`{ok: true, library: {version, catalog_digest, recommended_scope: "machine",
available_features, items, more, next_after?}}`. Each item contains metadata without
`content`: stable ID, kind, name, description, purpose, requiring release, content digest,
available feature requirements, candidate destinations and any repository-fact schema.
Items are ordered by ID; pages also have a 1 MiB metadata bound and can return fewer than
`limit` items. While `more` is true, continue with `next_after`. If an upgrade
changes the digest between pages, start again for the new catalog.

`POST /v1/library/read` takes `caller` and `item_id`. It returns
`{ok: true, library: {version, catalog_digest, item}}`; `item` also contains the exact
canonical UTF-8 `content`, whose bytes match `content_digest`. A well-formed unknown ID
returns `library_item_not_found` (404). Invalid IDs or paging bounds return
`invalid_request` (400); IDs are catalog names such as `skill.pickup`, never paths or URLs.
An inactive caller returns `caller_inactive` (403). Both routes use the existing bearer
authentication, request decoding and response size limits.

Machine-wide skills are the recommended default; project-local adoption is an explicit
alternative. Native destination metadata describes the catalog's verification evidence;
it does not inspect the current machine's roots. Repository-fact schemas are metadata,
with no repository-specific values. List/read change no project/native files, adoption
decisions, memory cursors or acknowledgements. MCP registration/renewal still occurs under
the existing session rules. Catalog calls count as tool activity for succession.
The agent adopts an item with its normal editing tools (PDR 008).

`library_state` runs bounded filesystem reads in the existing native MCP/command client,
using the daemon's trusted catalog and current decisions. It accepts optional `item_ids`
(at most 32), `scope` (`machine`, default, or `project`) and `directory`. Without IDs it
selects skills for machine scope and all catalog items for project scope. Family, effective
native root and caller identity are native metadata, not tool arguments. Project selection
must match the registered Git common directory and a listed worktree; Git lists a
submodule's main worktree by its Git directory, so that entry counts as the work tree that
the submodule's own `core.worktree` names (#753). A refused selection has the code
`directory_unresolved`, `directory_other_repository`, `directory_not_listed` or
`project_context_unavailable`, with a reason and no path. Machine decision
scope hashes the resolved native root; project decision scope hashes the common directory.
Linked worktrees can therefore inspect different bytes while sharing decisions. A request
that names an item in a scope the item does not support is refused with `unsupported_scope`.
`library_state` checks catalog adoption at the catalog's destinations, not the `koinon-NAME`
entries that `koinon install` and the daemon write; `koinon install --plan` checks those (#741).

The response has version, family, catalog digest, scope, item states and explicit limitations.
Each item has typed target IDs/hashes, aggregate and target `present`, `missing`, `outdated`
or `edited` states, reasons, collision state, scoped decision and its revision or memory
sequence. Outdated requires a retained adopted baseline. Edited content wins over update
recommendation; a read failure has no guessed aggregate state. Collections have at most
32 targets and a 64 KiB aggregate read bound. Facts are a separate fixed, bounded project
sidecar with schema digest, validation state (`present-valid`, `no-sidecar-needed`,
`missing-required`, `incomplete`, `invalid`, `unavailable` or `inspection-error`) and a
fixed `reason` when `invalid` or `incomplete` (`empty_facts`, `invalid_utf8`,
`control_characters`, `duplicate_heading`, `unexpected_preamble`, `invalid_version`,
`skill_mismatch`, `missing_sources`, `invalid_source_path`, `undeclared_heading`,
`missing_fact`; a facts file larger than the read bound stops as `inspection-error` with
`item_too_large`); local facts are not canonical catalog bytes.
No response contains adopted file bodies, resolved private home paths or native provenance IDs.
Read-only state records no decision and moves no memory cursor.

Known same-name catalog-derived files in machine/project discovery roots return
`name_conflict` for differing bytes or `duplicate_discovery` for matching bytes, independently
of selected content state. Unavailable roots remain limitations.
Adoption comparison also includes the incoming catalog bytes when another independent
same-name file exists; an absent selected target does not conceal a conflict. Discovery
aliases of one physical file count once. A directory at a declared
discovery-link path reports `directory_conflict` and is not traversed by link inspection;
independently declared regular skill targets stay inspectable. Rooted reads reject symlink
escapes and nonregular targets. Codex's effective CODEX_HOME is the primary adoption root;
its shared HOME/.agents skills and both project discovery roots are collision-only descriptors
verified with Codex 0.162.0 metadata. Unverified families still support catalog reads and
project inspection. Recommendations select only verified missing/outdated skills required
by available features, with no decline, collision or decision-inspection limitation.

Machine `library_decision` accepts item ID, adopted/declined choice, evidence text,
catalog/item digests, typed pre-edit/result target digests and compared revision; an adoption
needs at least one result target digest. The client
fills native family/root metadata and calls `POST /v1/library/decision` internally;
`POST /v1/library/decision/read` returns current state. `POST /v1/library/context` supplies
the registered directory/common-directory context internally and is not a model tool.
Schema 21 adds one ordinary `library_decisions` table and its primary-key index, keyed by
family, root digest and item. It has at most 256 rows, 8,192 bytes per body and 2 MiB bodies
in all, with native writer digest/time retained privately. Existing ordinary page admission
preserves funded work controls. Capacity refuses without eviction. An identical current
canonical outcome is a no-write success, including after a lost reply; a differing compared
revision returns `decision_conflict` with current data. It promises no historical replay.
Adoption updates the adopted baseline; decline keeps it. Records for removed items stay as they are.

Project decisions use existing `memory_record`/`memory_recall`, with their body limit,
fixed retry deadline, replacement/conflict and retention semantics. A repo-scope `decision`
body is strict version-1 JSON marked `library: "koinon-library-decision"`: item/family/scope,
scope/catalog/item digests, kind, choice, evidence text, and typed pre-edit/result/adopted
digests. `repository-facts` kind additionally names the schema digest and fixed target ID
`facts`; it is always project-scoped. Native writer family and repository are checked
independently of body/author fields. A decline superseding a receipt must preserve its adopted
baseline. State pages every relevant live receipt; multiple live receipts or a retained
replacement conflict stay conflicts. Literal `memory_recall` of the library marker also
returns bounded `library_history` absence reasons for revoked/expired receipts, retained floor
and an incomplete flag. This metadata revives nothing and moves no cursor.
The retained floor is library-specific: expiry raises `memory_stores.library_floor` only
for a removed library-marked decision; unrelated memory/work retention does not suppress offers.
This is a scalar in the existing memory store, with no new table or index. Unavailable
history never silently resets a decline. Receipts record reported outcomes.

In the #145 procedure the agent applies the item with normal editing tools, verifies hashes
and then records its outcome. Sidecars and
discovery pointers are separate proposed changes. A failed receipt leaves the files applied
and an explicitly unrecorded outcome. No state/decision interface writes adopted files.

### Rooms

Schema 19 adds dashboard rooms (#217, chunk 01). The maintainer creates a room and changes its
roster in the dashboard. Schema 20 adds room posts (chunk 02, below). A room has an opaque 32-character
`room_id`, a display `name` of 1–128 bytes of UTF-8 (names may repeat) and a roster
`revision`. Members post without an allowance (PDR 005, Decision 2, deprecated by #493). The
`rooms` table keeps its `refill`, `allowance` and `create_refill` columns from schema 19;
nothing reads them.

A member is the participant address that the selected session holds, otherwise that exact
native session. A participant membership follows the participant's verified holder (PDR 001,
Decision 6): a successor reads the roster, and a fenced or replaced former holder does not.
Native expiry does not end a membership; the roster shows `active`, `inactive` (a native
member), `unheld` or `conflicting` (a participant). Removal keeps the membership row with
`current` false, so the former member's `room_list` reports `removed`; a re-add starts a new
membership period and keeps the member's ordinal. Each row records its membership revision
and a membership-start sequence for room posts (0 until chunk 02). The daemon holds at most
64 rooms, 32 active members per room and 128 current and former membership rows per room.
A limit refuses (`room_limit`, `room_member_limit`, `room_history_limit`) and evicts nothing.

An add or remove commits the roster revision, the membership, the audit record and one inbox
message to the member in one ordinary write. The message is from `maintainer` and carries
typed `room` metadata `{room_id, revision, event}` with `event` `added` or `removed`; inbox
reads return it on that message only. Body text never supplies it. A participant member's
message goes to the participant's inbox while a session holds the address; an inactive or
unheld member gets no message and sees the change in its next `room_list`. The wake is the
ordinary content-free wake. At the ordinary storage ceiling the change is refused with
`capacity` and nothing is written. Room rows, their indexes and the message are ordinary pages
under the existing admission; a membership row is less than 1 KiB.

`POST /v1/rooms/list` takes `caller`, optional `after` (the previous page's `room_id`) and
`limit` (1–100; 0 or omission selects 100). It returns `{ok: true, result: {rooms, more,
next_after?}}` with one entry per room in which the caller's exact session or the participant
whose address it holds has a membership: `room_id`, `name`, `revision`, `status` (`member` or
`removed`), `via` (`participant` with its `address`, or `session`) and `membership_revision`.
A current membership is reported in preference to a removed one.

`POST /v1/rooms/members` takes `caller`, `room_id`, optional `after` (the previous page's last
`ordinal`) and `limit` (1–100). Only a current member can read it: the exact native member or
the current holder of a member address. Any other caller, also for an unknown room, gets
`not_room_member` (409). It returns `{ok: true, result: {room_id, name, revision, members,
more, next_after?}}`; each current member has `ordinal`, `member` (`participant` or `session`),
`family`, `address` (a participant) or `peer_name` (the session, or the participant's current
holder), `state`, `current` and `revision`. No route returns a native session ID or wake
target. An inactive or guessed caller gets `caller_inactive` (403), invalid fields
`invalid_request` (400). Both routes use the existing bearer authentication and request and
response bounds; a full page is far below the one-MiB inbox envelope.

#### Room posts

A post has the room's next sequence, its sender (family and the address that the sender holds,
else its peer name), a typed `origin` and its body (1–65,536 bytes of UTF-8). The origin is
`maintainer` only for a post from the dashboard's `room-post` action; every native post has
`member`, and no request field or body text sets it. One ordinary write stores the post,
snapshots the current members, and for each member except the poster's own memberships
stores either an inbox copy with a delivery row (`queued`) or a delivery row `skipped` with
its reason: for a member session the liveness reason that a refused send gives (`retired`,
`ended`, `lapsed` or `no_liveness_evidence`), for a participant `unheld` or `conflicting`.
Nothing that was skipped is delivered later (#695). A participant's copy goes to the
participant's inbox. The write also stores the poster's retry record and, for a dashboard post, the audit record. It commits completely or not at all;
wakes follow through the existing queue and are content-free. A copy is an ordinary inbox
message from the poster with the full body and `room: {room_id, event: "post", seq, origin}`.

A member posts without an allowance and without a maintainer post between rounds (#493).
Koinon does not write replies.

`POST /v1/rooms/post` takes `caller`, `room_id`, `body`, `key` (1–256 bytes) and `deadline`
(Unix seconds, after now and at most 24 hours ahead). The caller must be active and a current
member, checked before its retry record, so an accepted earlier post grants nothing after
removal. The same key with the same room, body and deadline returns the first receipt with
`duplicate: true` and writes nothing; other input is `idempotency_conflict` (409), an
expired deadline `retry_deadline_expired`. It returns `{ok: true, result: {room_id, seq,
queued, skipped, duplicate?}}`; the receipt names no recipient. The daemon
retains at most 10,000 posts and 10,000 retry records (`room_post_limit`,
`room_replay_limit`); a post has at most 32 delivery rows. The request may be up to
6 × 65,536 + 4,096 bytes, as for `send`.

`POST /v1/rooms/read` takes `caller`, `room_id`, optional `after` (a room sequence) and
`limit` (1–100). A current member reads the posts after its membership start, which an add
or re-add sets to the room's post head; expiry, re-registration and a participant holder
change keep it. It returns `{ok: true, result: {room_id, start, floor, head, posts, gaps,
more, next_after?}}`: posts in order with `seq`, `sender_family`, `sender_name`,
`sender_session` (the same send-time value as in the inbox copies), `origin`,
`body` and `created_at`, about one MiB of bodies per page, `gaps` with the `from`–`to`
sequences in the page's range that retention no longer holds, and `floor`, the highest
sequence below the room's oldest retained post (the head when none is retained). Membership,
floor and posts come from one read snapshot. A read moves no inbox read or acknowledgement marker and no memory cursor.

Retention: message culling stays the clock. A post stays while any of its inbox copies is
retained, also after its member was removed or expired. The maintenance sweep then deletes it
with its delivery rows; a post without copies waits the message retention period from its
creation. Expired retry records are deleted too. These are bounded control deletions with no
message or audit record. One post at maximum fan-out (32 copies of a 65,536-byte body) uses
about 540 pages of 4 KiB under the ordinary admission.

### Decision items

`POST /v1/decisions/exec` is a local bearer-authenticated command route used by
`koinon verdict exec`. Its request has `reference`, `directory` (the client's current
directory for Git push), `command` (the argument list), and an optional `reporter` with
`pid` and `start` for audit attribution. The request limit is 8192
bytes. Target checks and command execution share a two-minute deadline. The daemon checks the current
card's maintainer origin and the exact snapshot entry against the supported target-bound
forms in `docs/PERMISSIONS.md`. It checks the target and records an audit start under that
verdict before running the command. A merge-only card uses `OWNER/REPO#PR->BASE@FULLHEAD` and checks
the live PR's state, head and base. The old merge form without a base is refused. A work-branch
push uses `OWNER/REPO:refs/heads/WORK-BRANCH`, with the same ref on both sides of the
approved non-force push. The daemon pins the local branch in the isolated Git directory.
Git checks the live remote ref on the non-force push. A separately approved exact lease uses
`OWNER/REPO:refs/heads/BRANCH@DESTINATION_SHA`. An item card uses
`OWNER/REPO:refs/heads/WORK-BRANCH->BASE` or `OWNER/REPO:refs/heads/WORK-BRANCH#PR->BASE`
for both the non-force push and the merge. The snapshot has literal `sha=REVIEWED_HEAD`
and, for the form without a PR number, `ITEM_PR` in the merge endpoint. The request
supplies the actual SHA and any deferred PR number. The daemon requires that deferred
number to match the unique open PR from the approved branch in the same repository to
the approved base. The open PR and its named work branch in the approved
repository must have that same head and the base must match. The exact SHA must pass the
base branch's required GitHub status checks. The daemon reads active rulesets and classic
protection, excludes the `board-verdict` approval status, and accepts successful commit
statuses and completed check runs with a successful, skipped or neutral conclusion.
With no other required checks, use a merge-only card bound to the reviewed head. The
maintainer merges Koinon promotion PRs to `main` (WDR 004, Decision 8). Success
returns `{"ok":true,"audit_id":N}`. The card's
`runs` contains up to 16 retained audit entries with action `verdict-exec`, newest first.
Paired-computer reads omit `runs`; command run records stay on the local board.
Each start identifies the card, verdict and command index. A work-branch push also records
its resolved source SHA and an item merge records its actual head SHA. The audit target ends
with ` by agent PEER` for a verified live calling session or ` by cli` when the evidence is
absent, ambiguous or cannot be verified. The daemon checks process start times and ancestry
for this attribution. Verdict authorization uses the approved card and target.
A confirmed rejection records
`refused` with a fixed reason, such as `github_http_409`. An unconfirmed result records
`unknown` with `command_unconfirmed`. Startup marks unfinished runs `unknown` with
`daemon_restarted`. If writing the result fails, the run remains in progress until that
startup recovery. Check the live target before retrying.

The route returns these refusal codes:

| Code | Meaning |
| --- | --- |
| `verdict_not_approved` | A command needs a current approval on a card in progress. A closed card returns this code. |
| `verdict_origin_unverified` | The card needs an approval from a verified maintainer. |
| `verdict_no_commands`, `verdict_command_mismatch` | The approval must contain the exact argument list or the matching item merge template. |
| `verdict_target_invalid`, `verdict_target_mismatch` | The approved target has an unsupported form, or the command does not match the approved pull request, live base, source repository or work branch. |
| `verdict_target_unavailable`, `verdict_target_stale` | The live target could not be read, the PR closed, or the approved head or ref changed. |
| `verdict_review_required` | The base has no required review checks, or its required review results are missing or have not passed on the exact head. |
| `verdict_checkout_required`, `verdict_source_unavailable` | A push requires Git 2.32 or later, a readable checkout and the named branch or commit. |
| `verdict_changed` | The approval changed during the live target check. |
| `verdict_run_in_progress`, `verdict_run_completed` | The same verdict and command already runs or completed. A work-branch command may run again at a different source SHA after completion. |
| `verdict_remote_refused`, `verdict_run_unconfirmed` | GitHub refused the merge or the command could not confirm its result. |
| `verdict_result_unrecorded` | The command was attempted and its result could not be recorded. Check the live target. |

Schema 25 adds three ordinary tables (#206, chunk 01): `decision_items`, `decision_recipients`
and `decision_replays`, with the indexes `(state, kind, id)`, `(state, id)` and
`(state, archived_at, id)` on items and `(name, item_id)` on recipients. An item is an
agent-written record on the maintainer's decision board. Agents get decision status only
through these routes, never from the dashboard page; every reply is a JSON record, and a page's
work depends on its limit, not on the number of stored items. There is no limit on the number
of items. Reads move no inbox read or acknowledgement marker and no memory cursor.

- `POST /v1/decisions/create` takes `caller`, `reference` (1–32 characters of `A-Z`, `a-z`,
  `0-9` and `-`, unique), `title` (1–256 bytes), `kind` (`decision`, `task` or `fyi`, #537), optional
  `order` (integer), `where` (256 bytes), `agent_text` (8 KiB), `context` (16 KiB),
  `recommendation` (8 KiB), `changes` (1024 bytes: earlier card references, record decisions,
  or the literal `none`), `review` (`by` at most 256 bytes, `revision`, and `result` at most
  1024 bytes; no control characters), `commands` (at most 8) and
  `recipients` (at most 32 names of at
  most 256 bytes), and `key` (1–256 bytes) with `deadline`. A `decision` or `task` create with
  an empty `context` is `context_required`. An empty `changes` is `changes_required`. An `fyi`
  may leave both empty. A `review` that does not name the reader, the revision and the result
  is stored as not reviewed. A new item is `active` at
  revision 1. A retry with the same key and request before the deadline returns the first
  result with `duplicate: true`, also when the store refuses new writes; the same key with
  another request is `idempotency_conflict`, a passed deadline `retry_deadline_expired`, and a
  deadline beyond the idempotency period `invalid_request`. A used reference is
  `reference_in_use`. The result has `reference`, `revision`, `state` and the recipients'
  resolution, and `form_notes` when the text of a `decision` item does not follow the card form:
  a list of what to correct, from the request, so a retry gets the same notes. A `decision` or
  `task` item whose request leaves `recipients` out and that has none also gets a note about
  the missing recipients, because its verdict reaches only its author; an explicit empty list
  gets none (#805). An `fyi` item that carries non-empty `commands` or a non-blank
  `recommendation` also gets an advisory note warning that `fyi` does not enter the waiting
  decision queue (#1062). A note refuses
  nothing and changes no state. Expired retry records are deleted by the maintenance sweep in bounded control
  deletions.
- `POST /v1/decisions/edit` takes `caller`, `reference`, `if_revision` and at least one
  field to change; a list field replaces the stored list. Another revision is
  `stale_revision` with `current_revision`. An edit of a `returned`, `in_progress` or
  `archived` item reopens it: the item becomes `active`, its current verdict gets `superseded_at`, in the
  same transaction; the verdict's deliveries do not change. An edit that sets only `review` does not:
  the verdict, the state and the revision stay, and an in-progress deep-archive mark is cleared.
  The result is a compact summary (`reference`, `revision`, `state`, `updated_at`, `recipients`, `review`, and `form_notes` for the item's text as on a create; #1041, #1050), at its new revision unless the edit set only `review`, with the recipients
  note when the edit leaves `recipients` out of a `decision` or `task` item that has none, and the `fyi` note when an `fyi` item carries non-empty `commands` or a non-blank `recommendation`.
  Setting `context` or `changes` to empty on a `decision` or `task`, or changing the kind into
  one of those with either field empty, is `context_required` or `changes_required`. An edit
  that does not set those fields can still change a card stored before schema 43. An edit that
  changes `title`, `where`, `agent_text`, `context`, `recommendation`, `changes`, `commands` or `kind`
  clears the stored review. A complete `review` on that edit, or on an edit that sets any other
  field, is `invalid_request`. A review-only edit that is not
  a complete review is `invalid_request` and leaves a stored review in place. An edit that
  changes only `order` or `recipients` and sets an incomplete review leaves a stored review in
  place. A complete `review` is set with
  `decision_edit` by a peer other than the author and changes no other field. A later session
  of the author's participant is that author. `review.by` must be that caller's peer name
  (`invalid_request` otherwise, including a review on create and a review by the author).
  `review.revision` must name the current revision. A review-only edit queues no remote changed notice.
- `POST /v1/decisions/list` takes `caller`, `filter` (`waiting`: active `decision` and
  `task` items; `active`, `returned`, `in_progress`, `archived`; or `mine`: items with a recipient name that is now the
  caller's peer name or the participant address it holds, also when the name did not resolve
  at the write), optional `after` (an item ID) and
  `limit` (1–100, default 100). Items come in item ID order, keyset-paged: a page holds at
  most `limit` summaries and stops before the summary that would take the serialized reply,
  with its envelope and JSON escaping, past 64 KiB; it always holds at least one. It returns
  `items` (`reference`, `title`, `kind`, `state`, `revision`, `order`, `verdict` when
  the item has a current one, and `author_repository` as `decision_get` gives it, when the
  item has one (#612)), `more` and
  `next_after`. An item does not appear twice in a walk; an item that matches during the
  whole walk appears once; an item whose match changes during the walk appears at most once.
  With `repository`, a local state filter matches the exact `author_repository` before
  the page limit (#909). The repository filter applies only to local state lists.
  Combining it with `mine`, `computer` or `pair` returns `invalid_request`.
- `POST /v1/decisions/get`, `list` (with `filter` `mine` only), `pending` and `ack` also take
  `computer` (a paired computer's current name) or `pair` (its pair ID, which wins), and `get`
  takes `reference` as `REFERENCE@COMPUTER`: the call then runs at that computer over the link
  (Decision board over the link) and its result adds `origin` (`computer`, `pair`). An unknown
  computer or pair is `link_computer_unknown`; a reference with `@` and no reference or no
  computer, or with a `computer` that names another computer, is `invalid_request`. Without
  them, the routes answer as below.
- `POST /v1/decisions/get` takes `caller`, `reference`, and optional `summary` (boolean; #1041, #1050).
  When `summary` is `true`, it returns metadata, `commands`, `runs`, `withdrawals`, a `verdict`
  summary with `deliveries`, and `record.instruction` (when decided, omitting `record.entry`),
  without full markdown bodies (`agent_text`, `context`, `recommendation`), `prior` cards, or
  verdict snapshots. Otherwise it returns every field with
  `state`, `revision`, `author_family`, `author_name`, times, the last close (`closed_by`,
  `closed_at`, `outcome_note`), the current `verdict` with its snapshot and deliveries (or
  `null`), `verdicts` (the number of verdicts in its history), `changes`, `review`, `prior`
  (at most 16 approved recommendations of card references in `changes`; references may be
  separated by spaces, commas, semicolons or new lines; the literal `none` is not
  a card), and `runs` (up to 16 retained
  command run records, newest first, when available on the local board). Linked replies
  omit `runs`, `prior`, `changes`, `review`, and the snapshot's `changes` and `review`, so a
  computer on the previous release can read the card. A deep-archived reference is `deep_archived` with `details` `moved_at` and
  `restore`. An unknown reference is `not_found`. Recipients are resolved again on each read:
  `kind` `participant` (an address) or `peer` (a peer name), or `resolved: false` with
  `reason` `unknown_name`. A recipient
  `NAME@COMPUTER` resolves when the item is created or edited, against the computers paired
  then (#746): `kind` `remote` with `pair` (the pair ID) and `notice` (the state of its newest
  notice); it keeps that pair through a rename of the computer and later edits. A name for a
  computer that was not paired is `resolved: false` with `reason` `link_computer_unknown`, or
  `link_state_invalid` while the link file could not be read.

Each request field is checked on every write: valid UTF-8 within its byte limit; no control
character in `title`, `where`, `reference`, `key` or a recipient; in `agent_text`, `context`
and `recommendation` no control character other than newline and tab. A terminal-copy
command is 1–512 bytes of printable ASCII (0x20–0x7E), so a line break, tab, DEL, zero-width,
bidirectional or non-ASCII look-alike character is refused; a stored command that fails this
rule on read is left out of `commands` and counted in `hidden_commands`. Any other field,
such as a verdict, dismissal, audit or agent-row field, is `invalid_request`. Known
credential formats are refused in every text field with `credential_refused`: a
`-----BEGIN ... PRIVATE KEY-----` block, GitHub tokens (`ghp_`, `gho_`, `ghu_`, `ghs_`,
`ghr_`, `github_pat_`), AWS access keys (`AKIA` or `ASIA` and 16 characters), Slack tokens
(`xoxa-`, `xoxb-`, `xoxo-`, `xoxp-`, `xoxr-`, `xoxs-`, `xapp-`) and Anthropic, OpenAI,
xAI and Google API keys, plus JWT-shaped credentials. The daemon and the public preflight
report scanner use the same patterns from `scripts/preflight-credential-formats.tsv`.
The daemon cannot find all credentials or personal data; authors leave them out.

Schema 26 adds verdicts, deliveries and the deep archive (#206, chunk 02): the tables
`decision_verdicts` (index `(item_id, id)`), `decision_deliveries` (index
`(name, outcome, verdict_id)`) and `decision_deep_archive` (keyed by reference), the column
`messages.decision_verdict`, and the item columns `closed_by`, `closed_at`, `outcome_note`,
`mark_revision`, `mark_file`, `mark_offset` and `verdict_count`. `verdict_count` holds the
number of verdicts in the item's history, so `decision_get` reads it and the current verdict
(the latest verdict, unless it is superseded) without a scan of the history.

**Verdicts.** The maintainer gives a verdict on the dashboard (see Dashboard actions) or with a
maintainer token (`decision-verdict`, see Maintainer mode); the agent routes, agent MCP tools
and commands have no verdict. The verdict stores the client that gave it as `via`. A
`decision` item takes `approved`, `declined` or `feedback`; a `task` takes `completed`,
`declined` or `feedback`; an `fyi` item takes `acknowledged` (#537). Another combination is
`invalid_verdict`, an unknown verdict, also `dismissed`, is `invalid_request`, a revision other
than the one the page showed is `stale_revision`, an item that is not `active` is `decided`,
and an item with a hidden command cannot be approved (`hidden_command`); the other verdicts
still apply. A note is Markdown of at most 4 KiB with the credential check; it is optional,
except for `feedback`, whose note is the maintainer's guidance and must not be blank
(`feedback_required`). Feedback approves and declines nothing. One ordinary write stores the
verdict, a snapshot of the item's title, where, context, recommendation, commands and changes
at that revision, and its review when one is stored, the item's new state (`in_progress` after `approved`; `returned` after `feedback`;
`archived` after `declined`, `completed` or `acknowledged`), one delivery per named
recipient, resolved now, for every verdict, and one to the item's author unless a recipient
reaches it: an author whose participant has an address gets it at that address unless a
recipient is the address or the peer name of an active session that holds it now (the
author's own peer name, which can be retired, does not count), and an author without one at
its peer name unless a recipient names it; and the audit record with target
`decision REF revision N VERDICT verdict ID` (no card text); a failure of any part stores
nothing. A delivery to a participant address is `queued` with one message in the
participant inbox, read by its current holder also after a holder change; to an active
peer it is `queued` with one message in that session's inbox. A delivery to a remote
recipient is `queued` with `kind` `remote`, its `pair` and no message here: it waits for the
agent's acknowledgement at this computer, and its `notice` is the state of that verdict's own
notice to it; when its computer is no longer paired it is `skipped` with `reason` `unpaired`.
A local acknowledgement never acknowledges a remote delivery. Otherwise it is `skipped`
with `reason` `unknown_name`, `maintainer` or `recipient_inactive`. The message comes from
`maintainer` with `system_kind` `decision_verdict`, the typed `decision_verdict` ID and a
body that holds the reference, the ID and, for a verdict other than an fyi acknowledgement or
dismissal, the record instruction and the verdict with its card text (see Repository record);
it holds no other card text. The body starts with `Decision REF has a verdict (ID).` and the
instruction to read it with `decision_get`, whose `record` says how to record the decision;
then the next step: for `approved`, `decision_ack`, and the item's author does the work, runs
the command and closes the item with `decision_close`; for `declined`, do not do the action and `decision_ack`; for
`completed`, continue the waiting work and `decision_ack`; for `dismissed`, `decision_ack` (#957); for
`feedback`, with `Item REF has the maintainer's feedback (ID) and is returned to its author.`,
the instruction to edit or withdraw the item, and `Acknowledge it with decision_ack.`; for `acknowledged`, with `Fyi item REF was
acknowledged (ID).` and the note that it holds no decision to record and to acknowledge it with
`decision_ack`. A wake whose range
holds such messages ends its notice with ` Decision verdicts ID, ID.`: at most 8 IDs in
sequence order, then ` +N more`; target selection, coalescing, retries and inbox reads and
acknowledgements do not change.

- `POST /v1/decisions/history` takes `caller`, `reference`, optional `after` (a verdict ID)
  and `limit` (1–16, default 16) and returns `verdicts` (`verdict_id`, `revision`,
  `verdict`, `note`, `at`, `superseded_at`, `snapshot`) in verdict ID order with `more` and
  `next_after`. It never returns `via` (PDR 009, Decision 4). A page stops before the verdict that would take the serialized reply past
  256 KiB and always holds one: the largest verdict, every snapshot and note field at its
  limit in characters with the longest JSON escape, serializes below that.
- `POST /v1/decisions/pending` takes `caller`, optional `after` (a verdict ID) and `limit`
  (1–100), and optional `summary`, and returns the caller's `queued` deliveries (its peer name and the participant
  address it holds) as `deliveries` (`verdict_id`, `reference`, `verdict`, `revision`, `at`,
  `superseded_at`, and `entry` for a recorded verdict, #536) with `more` and `next_after`,
  also after the inbox message failed or aged out. A reopen or a withdrawal does not acknowledge
  a delivery; `superseded_at` shows it. With `summary` true, the deliveries leave out
  `entry`, so a long list stays small; `decision_get` reads a verdict's card text (#909).
- `POST /v1/decisions/ack` takes `caller` and `verdict_ids` (1–32) and sets the caller's
  queued deliveries of those verdicts `acknowledged` with the time; it returns
  `acknowledged`, the IDs it changed. A repeated or late acknowledgement changes nothing. It
  is an ordinary write: at the ordinary storage ceiling it is `capacity` and the deliveries
  stay queued. Delivery and acknowledgement record only that.
- `POST /v1/decisions/close` takes `caller`, `reference`, `if_revision`, optional `note`
  (Markdown, 4 KiB), `key` and `deadline`, and moves an `in_progress` item to `archived` with
  the caller's peer name, the time and the note; another state is `not_in_progress`. It returns
  a compact summary (`reference`, `revision`, `state`, `closed_by`, `closed_at`, `outcome_note`; #1041, #1050). A retry
  with the same key returns the same summary, also after a later edit or
  verdict. Create and close keep separate key spaces; create keys are unchanged from schema
  25, so a create receipt from before the upgrade still answers its retry.
- `POST /v1/decisions/withdraw` (#504) takes `caller`, `reference`, `if_revision`, `reason`
  (one line, 1–512 bytes, not blank, no known key format), `key` and `deadline`. It moves an
  `active` item (a waiting decision item or task, or an open fyi item) or a `returned` item to
  `archived` and records the
  withdrawal with the caller's peer name and family, the revision, the reason and the time; it
  writes no verdict, delivery or audit record, and the item keeps its revision. The caller is
  the item's author, a session of the participant that the item stored for its author at create
  (the same family, repository and role of a launched session or DeepSeek, not a sub-agent;
  a successor after a context cycle qualifies, also after the author's session was deleted, and
  a plain peer has no participant) or a recipient that names the caller's peer name or held
  address; another caller is `not_item_party`. A changed revision is
  `stale_revision` and another state is `not_active`; a verdict and a withdrawal on the same
  revision are serialized writes, so the second is refused. A retry with the same key returns
  the item as this withdrawal returned it; withdraw keys are a key space of their own. An item
  read (`decision_get`, the lookup) carries `withdrawals`, the newest 8 newest first (`id`,
  `revision`, `by`, `family`, `reason`, `at`, `reopened_at`, `reopened_by`), `withdrawal_count` and
  `withdrawn`, set while the latest withdrawal archives the item; a summary carries
  `withdrawn`. `POST /v1/decisions/history` with `withdrawals: true` pages all of an item's
  withdrawals in ID order (`after`, `limit` up to 16, `more`, `next_after`) instead of its
  verdicts, and the board lookup links to them (`withdrawals=ID`). An edit that reopens a
  withdrawn item records the reopen on the withdrawal, as a restore does. The withdrawal of a
  `returned` item supersedes its feedback verdict, which stays in the history (#537).

**Deep archive.** Nothing deletes a decision record. 30 days after an item was archived,
once every delivery is `acknowledged` or `skipped`, the maintenance sweep moves its whole
record (item, recipients, verdicts with snapshots, deliveries) to one JSON line in
`STATE/decisions/YYYY-MM.jsonl` (mode 0600, the month of the move). A pass moves at most 64
items and reads at most 256 candidates from a cursor that passes items still waiting for an
acknowledgement. Only the sweep writes the log. It marks the item with its revision, file
and offset, appends and syncs the line, then in one transaction deletes the rows and writes
the locator (`reference`, `file`, `offset`, `length`, `moved_at`); the delete runs only while
the item still has the marked revision and mark, and an edit or verdict clears the mark. A
file that does not end in a newline gets one before the next line, so a partial line from a
crash is a line that readers skip; no byte of the log is removed. After a crash a marked item
is checked against its line: a complete line finishes the delete, otherwise the line is
written again at the end. The mark and the delete are ordinary writes; at the ceiling the
item waits for a later pass. A moved reference stays reserved: `decision_create` refuses it
with `reference_in_use`.

- `POST /v1/decisions/restore` takes `caller` and `reference`, reads the one line at the
  locator, checks its reference and length, and inserts the record again as `archived` with
  a new 30-day period, removing the locator, in one transaction; the line stays in the log.
  An unknown reference is `not_found`; a line that does not match is `decision_unavailable`.
  The line holds the item's withdrawals too. For an `archived` item whose latest withdrawal is
  not reopened, restore takes `if_revision` (#504) and reopens the item instead: it is
  `active` at the next revision, and the withdrawal records the reopen's time and peer name.
  The caller is a party of the item as for withdraw. Without `if_revision` it is
  `invalid_request`, and a changed revision is `stale_revision`. Restore of any other item
  that is not deep-archived is `not_found`.

- `POST /v1/decisions/export` (#589) takes `caller`, a cursor (`phase` `deep` or `live`, empty
  at the start, with `after_reference` in `deep` and `after_id` in `live`, and `offset`,
  `version` and `digest` inside a record) and `limit` (default and maximum 100). One read
  transaction gives `version`, the board's change version, and `records`: the deep-archived
  items' lines by reference, read at their locators and checked as restore checks them (else
  `decision_unavailable`), then the live items by ID in the same line format (`record`
  `koinon.decision.v1`, `id`, `reference`, `revision`, `item`, `recipients`, `verdicts` with
  their snapshots and notes, `deliveries`, `withdrawals`). A page stops at the limit or before
  the record that would take it past 4 MiB; `more` and `next` give the following cursor, and the
  end of the deep archive gives `next` `{"phase": "live"}`. A record larger than 4 MiB has pages
  of its own, each with no records and a `part`: `offset`, at most 4 MiB of the record's bytes
  from it as base64 `data`, `digest`, the SHA-256 of the whole record in hex, and `final` on the
  last part. The cursor's `offset` counts the bytes of the next record already read: a part's
  `next` is the same position with the larger offset, the page's `version` and the part's
  `digest`, and the final part's `next` follows the record. A cursor with an offset and without
  its version and digest, or whose offset has no next record or is not inside it, is
  `invalid_request`; one whose version or record digest changed since is `export_changed`. A
  move and a restore each change `version` in their own transaction, so pages with one version
  hold each item once. An acknowledgement changes a record without changing `version`, so the
  digest tells the parts of one record. `koinon decision export --as FAMILY:ID PATH` (or `--path PATH`) pages
  from the start and writes each record as a line of a new private file (mode 0600) in PATH's
  directory, with a record's parts joined in offset order (a part out of order, a record without
  its final part, an end inside a record, or bytes that do not match the digest fail the export,
  and a changed digest or `export_changed` starts it again), then links it to PATH, which fails
  when PATH exists (`export_exists`); a directory in a Git work tree, also through a symbolic
  link, is `export_in_worktree`. Pages that read different versions start the export again, up
  to four attempts. The result gives `path`, `records` and `version`.

**Repository record (#536, #623).** Koinon writes no record file. A decided item read
(`decision_get`, the lookup) with a current verdict that is not an fyi acknowledgement or
dismissal carries `record`: `instruction`, the record form, and `entry`, the current verdict
with its card text. A pending page with a delivery that is not an fyi acknowledgement or
dismissal carries `record` with `instruction`, and each such delivery carries `entry`; a page
stops before the delivery that would take the serialized reply past 512 KiB and always holds
one, which the largest entry fits. The verdict message of such a verdict holds the notice, the
instruction, then `Verdict and card text:` with the entry. An entry that would take the message
past 64 KiB, which only stored hidden commands can cause, is left out, and the message says
that `decision_get` and `decision_pending` give it. The entry starts with the verdict word,
the revision and the UTC time, then the title and where, and the context, recommendation and
note (labeled `Feedback` for a feedback verdict) as block quotes, with the commands as an
indented code block; card text keeps its words inside its quotes. The instruction asks the
agent, when the verdict decides how the project works, to record the decision in the
repository that the item was created in, in the pull request that does the work, in the ADR,
PDR, WDR or sprint document that holds the rule, with Decided by (the person's name, not a
role), Date, Context, Decision, Reason and scope, and Review when; a declined decision goes
into Alternatives Considered; the repository record holds the decision itself and is its
source, and neither the card reference nor the verdict ID is cited as the source (#723); an
approved verdict applies only to the card revision the maintainer approved, and editing card
text or commands creates a new revision that requires its own verdict (PDR 005, Decision 3;
#994). An item read carries `author_repository`, the repository of the participant that the item
stored for its author at create; a plain peer's item has none. A snapshot stores the item's
`where` since #536; an older snapshot has none. The `decision_record` tool and `koinon
decision record` are removed (#623). The ship skill no longer declares the `Decision record`
fact: a `.koinon/skills/ship.md` that holds it stays valid, and Koinon ignores its value.

### MCP server

`koinon mcp` is a stdio MCP server: newline-delimited JSON-RPC 2.0 with `initialize` (protocol
versions `2025-06-18`, `2025-03-26` and `2024-11-05`; another requested version gets
`2025-06-18`), `ping`, `tools/list` and `tools/call`. Other methods get error -32601; a message
longer than 1 MiB gets -32700. Its tools are `peer_status` (`peer`), `send` (`to`, `body`, optional `reply_to`), `peers` (optional `same_repository`, `active`), `inbox` (optional `after`,
`participant_after`, `limit`), `ack` (`through`, `participant_through`) and `delivery` (`message_id`), and `memory_status`, `memory_sync`,
`memory_ack`, `memory_record` and `memory_recall` with the fields of the memory routes, and
`work_create`, `work_get`, `work_list`, `work_propose`, `work_edit`, `work_start`, `work_update`,
`work_release`, `work_finish`, `claim_renew`, `work_report`, `work_accept` and `work_reject` with the fields of the work routes, which call
the routes above. `work_checkout` (optional `directory`, default MCP working directory)
and `work_checkout_request` (also optional `note`) call the checkout routes. Relative
directories resolve against the MCP working directory and must share its Git common
directory. `library_list` (`after`, `limit`) and `library_read` (`item_id`) call the catalog
routes, using native caller identity and accepting no target path or family override.
`library_state` (`item_ids`, `scope`, `directory`) and `library_decision` (required `item_id`,
`decision` `adopted` or `declined`, `evidence`, `catalog_digest`, `item_digest` and
`if_revision`; optional `pre_edit` target digests; `result` target digests, required and not
empty for `adopted` and optional for `declined`) combine catalog,
decisions and bounded reads in that same native client.
`room_list` (`after`, `limit`), `room_members` (`room_id`, `after`, `limit`), `room_post`
(`room_id`, `body`, `key`, `deadline`) and `room_read` (`room_id`, `after`, `limit`) call the
room routes.
`decision_create`, `decision_edit`, `decision_list`, `decision_get`, `decision_history`,
`decision_pending`, `decision_ack`, `decision_close`, `decision_withdraw` and `decision_restore` take the fields of the
decision routes, refuse any other argument by name and call those routes.
`context_cycle_status`, `context_cycle_ready`, `context_cycle_pickup` and `context_cycle_orient`
call the cycle routes, `context_show`, `context_set`, `context_enable`, `context_threshold` and
`context_model_threshold` call the context routes (both described above), `monitor`
(`action` of `start`, `stop`, `list` or `reset`, `kind`, optional `repo`, `pr`,
`members`, `kinds`, and `member_kinds`) calls `POST /v1/monitor` ([Push monitors](#push-monitors-892)),
and `fix_loop` (read-only; optional `repository` defaulting to
the calling session's repository and optional `item_key`) calls `POST /v1/fix-loop/status`
([Fix-loop tracking](#fix-loop-tracking-1043)).
They take no model-supplied consumer or caller identity. A tool
error is a result with `isError` and a JSON text `{"ok": false, "code": ...}`: the daemon's code,
`daemon_unavailable`, `identity_unavailable`, `grok_leader_mode`, `invalid_arguments` or `unknown_tool`, with the
`details` of a work refusal. When the daemon or the MCP server states the rule that refused the
call, such as `renew_for is 60 to 3600 seconds` or `missing argument work_id`, the result also
carries it as `error` (at most 1 KiB). The tool schemas state the lease bounds (60 to 3,600
seconds), work/message list limits (1 to 100), catalog list limit (maximum 33) and, for each
`deadline` that goes with a `key`, its form: a Unix time in seconds, at most the 86,400 s
idempotency horizon ahead, sent unchanged on each retry (#534). Every
initialize response offers the catalog and its query paths; this informational offer
performs no query, inspection, registration or adoption. The server
writes only protocol messages to stdout and never logs a secret, session ID or message body.

The `initialize` response declares `capabilities.tools.listChanged` and gives the release as
`serverInfo.version` (`dev` for a build without one); a successful `peers` result adds it as
`server_version`. The server checks the path it was started by, made absolute (through `PATH`
for a bare name), every 5 seconds once `initialize` has been answered, with the daemon's test:
the path resolves to another regular executable file than at the start. It does nothing while
a request is being answered, while its read buffer holds a byte or while standard input has one
to read; a byte that arrives later stays in the pipe for the new program. It then waits for its
renewal and observation loops to finish their current daemon call, resolves the path's links to
a file and runs `<file> version` for at most 10 seconds. Only when that prints
`"mcp_resume": "1"` and the file is still the same file does it execute that file in its own
process with the same arguments and environment and `KOINON_MCP_RESUME`, a JSON object with
`v` 1, the agreed `protocol_version`, the `client` name and `capabilities`, the registered
`sessions` (`family`, `id`, `revision`, `retry_after_ms` left of a `holder_active` wait),
`latest`, `renewal_seconds`, `subagents` and the `claude_host_start` that `initialize` pinned. The new program removes the variable from its
environment, restores that state, renews the latest session at once and sends
`notifications/tools/list_changed` before it reads a request. State that it cannot read, or
that has no protocol version, starts it as a new server with one line on standard error. A
version command that fails or reports another `mcp_resume`, or an exec that fails, keeps the
running program with one line on standard error and its loops running again; that file is not
tried again, and the next change is. `koinon version` reports the state version that a program
reads as `mcp_resume`.

The calling session comes from the agent on every call, never from model-supplied arguments; a
call whose arguments hold `caller`, `family`, `id`, `as`, `session` or `session_id` is refused:

| Family | Identity source |
| --- | --- |
| Codex | `_meta.threadId`, from a client whose name starts with `codex`; each thread is its own session. `x-codex-turn-metadata.thread_source` in the call metadata marks a non-empty value other than `user` as `subagent`; turn metadata may be an object or a JSON string. Missing metadata does not mark a sub-agent. |
| Antigravity | `_meta["antigravity.google/conversation_id"]`. The server checks `$HOME/.gemini/antigravity-cli/conversation_summaries.db` read-only (`parent_conversation_id`/`nesting_depth` in `conversation_summaries`, or `parent_id` in `conversation_parents`) and marks confirmed sub-agent conversations as `subagent` (#934); if the database is missing or lacks both tables/columns, the caller is cached as not a sub-agent, while an unreadable or unowned database or an absent row leaves the caller unmarked and re-checked on later calls. |
| Claude | `CLAUDE_CODE_SESSION_ID` in the server's environment, only when `initialize` names the client `claude-code` and the server's parent process is a Claude Code executable. |
| OpenCode | The `koinon_session` argument that the Koinon plugin sets from the calling session's ID; accepted only from the `opencode` client. The server checks `$XDG_DATA_HOME/opencode/opencode.db` (default `$HOME/.local/share/opencode/opencode.db`) read-only (`session.parent_id`) and marks confirmed child sessions as `subagent` (#935); if the database is missing or lacks `session.parent_id`, the caller is cached as not a sub-agent, while an unreadable or unowned database or an absent row leaves the caller unmarked and re-checked on later calls. |
| Grok | Classic mode: `GROK_SESSION_ID` in the server's environment when `initialize` names the client `grok-shell-koinon` and the server's parent is a Grok terminal process. Unified `agent-host` mode (Grok 2.0.15+, #1002): owner-checked (1 MiB capped) `GROK_HOME`/`$HOME/.grok/active_sessions.json` (or the Grok ancestor's `--session-id` argument only when `active_sessions.json` is absent or no absolute `GROK_HOME`/`HOME` is set), accepted when `initialize` names the client `Cursor`, the server's parent is `xai-grok-agent-host.cjs` (with `--grok-host-server`, `--hosted-mcp-routing`, or `GROK_AGENT_HOST_HOST_APP_NAME=grok-build-tui`), and walking at most four ancestors (bounded against process-table cycles) through optional `grok-agent-host-supervisor` processes (executable basename or argument substring `grok-agent-host-supervisor`) reaches a Grok terminal process. Before `initialize`, `koinon mcp` uses that same verified ancestry to recover `KOINON_STATE_DIR` and `KOINON_DAEMON_ADDRESS` as a pair from the same ancestor (unsetting any stray `KOINON_DAEMON_ADDRESS` when the ancestor sets only `KOINON_STATE_DIR`) so `core.DaemonAddress` keeps state-directory pairing and port following (#549). In unified mode (`Cursor` with verified ancestry), `koinon mcp` pins both the Grok host's and `agent-host` parent's `platform.ProcessStart` at `initialize` (and carries them across binary replacement), ignores `GROK_SESSION_ID` in the environment, refuses `grokSessionID` and `hostEnv` if `ProcessStart` fails or changes, matches `active_sessions.json` rows by `pid` while requiring any non-null `pid_start` to parse as an integer matching the pinned `platform.ProcessStart` (checked on Linux Grok 1.0.106 as `/proc/<pid>/stat` field 22, provisional on Grok 2.0.15 and macOS) and refusing unreadable files, missing PID rows, mismatched/non-integer `pid_start`, or ambiguous multi-ID matches with `identity_unavailable`, and recovers stripped `KOINON_LAUNCH_ID`, `GROK_HOME`, `TMUX`, and `TMUX_PANE` from the `agent-host` or Grok ancestor while proving the tmux pane against the Grok host PID. The Grok process's executable basename must be `grok-native`, `grok`, `grok-linux-x86_64`, `grok-linux-aarch64`, or `grok-VERSION-OS-ARCH` where VERSION is `X.Y.Z` or `X.Y.Z-suffix` and OS-ARCH is `linux` or `macos` with `x86_64` or `aarch64` (#901). Koinon ignores the Linux ` (deleted)` executable suffix. The arguments only distinguish the leader from a terminal session. Koinon returns `grok_leader_mode` for arguments that begin with `agent leader`, including for a versioned name or under unified `agent-host` (PDR 001, Decision 1). Koinon supports Grok's default mode only, because a leader-mode server has the first terminal's directory and pane. A Grok sub-agent's call carries its parent's session identity (via `GROK_SESSION_ID` in classic mode, or the parent's pinned host PID in unified mode) with no per-call marker and acts as the parent session (PDR 001, Decision 2). |

Claude keeps the MCP server's startup `CLAUDE_CODE_SESSION_ID` as the registered caller
through `/clear`. The registry's new transcript epoch proves the cycle while the registration
stays active. Shell `--as claude:ID` uses the same startup ID (PDR 002, Decision 4).

DeepSeek has no MCP identity source yet and uses the `koinon` commands with `--as`. For the
other families, the server registers the native session at its first call, with the working
directory and, inside Git, its repository, and registers it again after the renewal interval,
when the daemon reports it inactive, or at once when a Codex thread, Antigravity conversation,
or OpenCode child session is first marked as a sub-agent. At the renewal interval it renews the session it served last. The interval is the
daemon's renewal setting from the `renewal_seconds` of its last register or renew reply (30
to 1,800), and five minutes before a reply carries one. A renewal that fails because the
daemon is unreachable, its storage is blocked or the call times out is tried again at the next
interval. A refusal that ends the registration (`session_conflict`, `session_not_found`,
`not_launched`, `caller_inactive`, `stale_holder` or `invalid_request`) stops the renewals
until the next tool call registers the session again. A `session_conflict` whose `details.state`
is `expired` and whose `details.fenced` is false, such as after an outage longer than the
session lifetime, instead registers the session again at once, with `tool_call` false: it takes back its participant address only when
no other session holds it, and a retired or fenced session stays dropped. The session stays in
the renewal set until that registration succeeds or is refused for good, so a transient failure
is tried again at the next interval. Registration passes
`KOINON_LAUNCH_ID` as `launch_id` and the server's process ancestors, nearest first, from the
native process table. Claude also passes its parent's `claude_pid`; the daemon binds the
foreground host or background job as described above. A server without a launch ID registers
a plain peer with the same native identity checks. A supplied launch that does not match
returns `{ok: false, code: "not_launched", launcher: "koinon FAMILY", message: ...}`.
`tools/list` remains available. Failed pending background admission retries at the next tool
call. A plain peer's renewal or reconnect can recover an expired registration with the same
peer name. Direct Codex starts have no launcher CLI wake target, and direct OpenCode starts
have no launcher wake endpoint; their inboxes remain available through tool calls. A direct
Grok start has no host record and no pane wake; its inbox remains available through tool calls.

`koinon grok` adds `--session-id` with a new UUID, recorded in the launch, unless its
arguments hold `--session-id`, `--resume`, `-r`, `--continue` or `-c`.

`koinon codex` uses `--no-daemon`, making the launched CLI the host of its MCP servers, and
overrides `mcp_servers.koinon.env_vars` to forward `KOINON_LAUNCH_ID`, `KOINON_STATE_DIR`,
`KOINON_DAEMON_ADDRESS`, `TMUX`, `TMUX_PANE` and `CODEX_HOME`, preserving the configured
server's other fields. The launcher keeps the caller's `CLAUDE_CONFIG_DIR` but removes the
other `CLAUDE_` variables and `CLAUDECODE` of the session that ran it. In a new tmux session, whose environment comes from the
tmux server, it carries the caller's value, or its absence, as the session variable
`KOINON_CLAUDE_CONFIG_DIR`, which the pane's launcher turns back into `CLAUDE_CONFIG_DIR`. `KOINON_STATE_DIR` and `KOINON_DAEMON_ADDRESS`
select the state root and address.

`koinon claude --bg` creates a background launch and passes its environment through
`<state>/launches/<launch ID>.json`, a private mode-0600 settings file containing `env`.
The native `claude --bg` invocation has inherited `KOINON_` variables removed so a service
it starts cannot inherit another job's launch association. Its returned job ID is then
recorded with the launch. Failed startup or unusable job output retires the pending launch
and removes the settings file; successful jobs retain the file. Koinon owns `--bg` and
`--settings` for this path and refuses conflicting native arguments.

### Dashboard and session observations

The daemon serves a dashboard under `/dashboard/` on its loopback listeners and, when configured,
its separate network HTTPS listener. Pages are
rendered on the server and their CSS and script are embedded in the binary; nothing is fetched
from elsewhere. Peer message bodies appear here, escaped, and nowhere else outside the inboxes.

- **Login.** `koinon dashboard [--state-dir DIR] [--address ADDR] [--no-open]` asks
  `POST /v1/dashboard/links` for a link, prints `http://ADDR/dashboard/login?token=TOKEN` and
  opens it when a browser is available (macOS `open`, Linux `xdg-open` with `DISPLAY` or
  `WAYLAND_DISPLAY`; never in an SSH session). A token has 256 random bits, works once within 60
  seconds, and at most 8 are outstanding. Its use starts a session: the cookie
  `koinon_dashboard_PORT`, named after the port in `Host` so that each port keeps its own login
  (#454), is `HttpOnly`, `SameSite=Strict`, `Path=/dashboard/`, has no `Domain` and has
  `Max-Age=604800` (7 days), so it survives a browser restart. A session ends after 24 hours without a request,
  7 days after it started, at logout, when 16 newer sessions exist, or when the daemon restarts
  (#435). The daemon keeps only SHA-256 hashes of tokens and session IDs. Local/API
  records stay in memory; remote browser records are durable under the v2 policy below.
- **Maintainer secret** (PDR 009). `koinon maintainer secret set|generate|clear` sends
  `POST /v1/maintainer/secret` with `{"action": "set"|"generate"|"clear", "secret": TEXT}`;
  `secret` is given only for `set` and is valid UTF-8 of at least 12 characters and at most 1024
  bytes, else `invalid_request`. The reply is `{"ok": true, "action": ..., "logins_ended":
  true}`, and for `generate` also `secret`, 32 random bytes as base64url without padding, which
  nothing else returns. `clear` without a secret is `maintainer_secret_unset`. Schema 29's
  table `maintainer_secret` holds at most one row: `pbkdf2-sha256`, a 16-byte random salt, the
  iteration count (600,000) and the 32-byte PBKDF2-HMAC-SHA256 key. Each accepted change writes
  the audit record `maintainer_secret` with `set by cli`, `generate by cli` or `clear by cli` in
  its transaction, then ends every dashboard session. With a secret set, `GET
  /dashboard/login` without `token` shows a form with one password field `secret`; without
  one, it says how to get a link or set a secret. `POST /dashboard/login` takes that form, at
  most 4,096 bytes, with the request protection below but no CSRF token, since no session
  exists yet. The daemon checks one secret at a time and compares keys in constant time. A
  match writes the audit record `maintainer_login dashboard accepted`, then starts the same
  session and cookie as a link (303 to the requested dashboard view, else `/dashboard/sessions`); a session is started only after
  its record is written. A wrong secret is 401 and writes `maintainer_login dashboard refused
  secret_invalid`; no secret set is 401. The fifth wrong secret in a row starts a wait of 1
  second, and each later wrong secret doubles it, up to 60 seconds; a check during the wait is
  429 with `Retry-After`, computes no key and does not move the wait. A match resets the
  count. The count is in daemon memory, for the whole daemon. The one-time link works during
  the wait. No page, reply, record or log line repeats a presented secret. `GET /v1/status`
  reports `maintainer_secret_set`, `true` when the table holds the row, so that
  `koinon install --plan` can name `koinon maintainer secret set` while the daemon holds the
  store (#551); a daemon of an earlier release leaves the field out.
- **Maintainer mode** (PDR 009, Decisions 3 and 4). `POST /v1/maintainer/session` takes
  `{"secret": TEXT, "client": NAME}` with the bearer secret; `NAME` matches
  `[a-z0-9][a-z0-9-]{0,31}`, else `invalid_request`. It checks the secret as the login form
  does, with the same wait and the audit record `maintainer_login mcp:NAME`, and returns
  `{"ok": true, "token": TOKEN, "client": "mcp:NAME", "idle_seconds": 86400,
  "absolute_seconds": 604800}`. Refusals: `maintainer_secret_unset`, `maintainer_secret_invalid`,
  and during the wait `maintainer_secret_backoff` (429, `Retry-After`, `details:
  {retry_after_seconds, retry_after}`). The token is 64 hex characters; the daemon keeps only
  its SHA-256 hash, in memory with the dashboard sessions and bound to `mcp:NAME`. It has the
  limits of a dashboard session: 24 hours without an authenticated request, 7 days in all, at
  most 16 sessions and tokens together, and it ends when the secret is set, generated or
  cleared and when the daemon restarts. A token is no dashboard cookie, and a cookie is no
  token. Each route `POST /v1/maintainer/ROUTE` takes `token` with its fields, refuses unknown
  fields, and refuses an unknown or ended token with `maintainer_token_expired`; an accepted
  request moves the token's idle limit. A reply is `{"ok": true, "result": ...}`.
  - `board-list` (`filter` `waiting` (default), `active`, `returned`, `in_progress` or
    `archived`; `after`; `limit`): `counts` (`waiting`, `returned`, `in_progress`, `open_fyi`,
    `archived`) and a page
    of summaries as `decision_list` returns it.
  - `decision-get` (`reference`) and `decision-history` (`reference`, `after`, `limit`): as
    the agents' routes, without a caller; each history verdict adds `via`.
  - `decision-verdict` (`reference`, `revision`, `verdict` `approved`, `declined`,
    `feedback`, `completed` or `acknowledged`, `note`, required for `feedback`): the
    dashboard's verdict, with its refusals (`stale_revision` with `current_revision`,
    `not_found`, `decided`, `invalid_verdict`, `feedback_required`, `hidden_command`). The result is the verdict with `via`.
  - `fix-loop-release` (`repository`, `item_key`, optional `reason`): releases an existing fix-loop
    item while retaining its blocked-head history and writing a `fix-loop-release` audit entry;
    returns the updated fix-loop state, with refusals `invalid_request` and `session_not_found`
    (`404` when no row exists; see Fix-loop tracking (#1043)).
  - `inbox` (`after`, `limit` 1–100) reads the maintainer's own inbox as an agent's inbox read
    pages its own; `ack` (`through`) acknowledges it (`ack_beyond_last`).
  - `send` (`to`, `body`): the dashboard's send (`peer_not_found`, `alias_unheld`,
    `recipient_inactive`).
  - `room-list` (each room's `room_id`, `name`, `revision`, `created_at` and `members`);
    `room-read` (`room_id`, `after`, `limit`) of any room; `room-post` (`room_id`, `body`,
    `key`, `deadline`), whose receipt has `room_id`, `seq`, `queued`, `skipped` and
    `recipients`: for each member of the roster at the post except the poster, in roster
    order, its `name` and `state` `sent` (a copy is in its inbox), or `not_sent` with its
    `reason` (#695). A receipt stored before this list existed has no `recipients`;
    `room-create` (`name`, `key`); `room-add` (`room_id`, `peer`); `room-remove` (`room_id`,
    `ordinal`): the dashboard's room actions with their refusals (`room_not_found`,
    `peer_not_found`, `room_member_not_found`, `idempotency_conflict` and the room limits).
  - `peers` lists the agent sessions without the maintainer; `peer-status` (`peer`) reads one
    as `peer_status` does (`peer_not_found`, `alias_unheld`).
  - The link (#670): `link-name` (`name`, `port`, 0 for the saved port or 47672);
    `link-invite`, whose result has `invitation` and `expires_seconds`; `link-join`
    (`invitation`), whose result has the pair's `id`, `name` and `advertised`, and `introduced`
    (the names of the computers of its introduction), `introductions_waiting` and
    `introductions_skipped` (Introductions); `link-unpair` (`pair`, a name or ID);
    `link-leave`, which removes every pair as one write and then tells each other computer as
    `link-unpair` does, with the result `unpaired` (the count) and the target `every pair`;
    `link-cancel` (`pair`, or `invitations` for every open invitation);
    `link-rename` (`pair`, `name`, empty for the advertised name); `link-queue` (`pair`, empty
    for every paired computer), a read whose result lists each computer's `pair`, `computer`,
    the counts `waiting` and `finished`, `truncated` when older finished messages are left out,
    and `messages`: every waiting message, oldest first, then the newest 200 finished ones
    (`link_id`, `recipient`, `sender`, `bytes`, `state`, `reason`, `cancel_requested`,
    `created_at`, `updated_at`, `finished_at`; no body); and
    `link-cancel-message` (`link_id`), whose result is that entry. The refusals are the link's.
    Each writes its accepted or refused record with the action's name and the target `name
    NAME`, `link invitation` or `pair PAIR`; no record holds an invitation. `koinon link`
    exchanges the secret from `--secret-file` or the terminal as client `koinon-link`, and
    `koinon link join` reads the invitation from the terminal or the first line of standard
    input. The dashboard's Settings, Computers section posts the same actions under
    `/dashboard/actions/link-*` with the request protection; `link-invite` answers with a page
    that shows the invitation and an inline SVG QR code, never a redirect. `link-name`,
    `link-invite`, `link-join` and `link-unpair` wait for the other computer, Tailscale or
    Serve under a 34-second operation limit, which is not a limit on the whole request. On both
    surfaces their reply may be written until 39 seconds after the action starts, in place of
    the server's 10-second write deadline, so that a late refusal reaches the caller (#677).
    `koinon link` waits 45 seconds for an answer. The other link actions keep 10 seconds.
  - `changes` (`wait_seconds` 1–30, optional `cursor`) is the long poll of the change notices.
    Its result is `{"cursor": {URI: VERSION}, "changed": [URI]}`: the version of
    `koinon://maintainer/inbox`, `koinon://maintainer/decisions` and each
    `koinon://maintainer/rooms/ROOM_ID`, read in one read transaction, with no content. A
    deleted room has no entry. Without `cursor` it returns at once with `changed` empty. With
    the `cursor` of an earlier result it reads the versions every 500 ms, without holding a
    transaction or the write lock while it waits, and returns as soon as one differs from the
    cursor, with each such URI in `changed`, or after `wait_seconds` with `changed` empty. The
    cursor is compared for equality, entry by entry, never by order, so two changes at the same
    time are both seen. A token that ends during the wait ends the poll with
    `maintainer_token_expired`, and a daemon stop ends the wait. Each poll is an authenticated
    request and moves the idle limit, so a client that polls keeps its token. The server's write
    deadline is 10 seconds; this route's reply gets `wait_seconds` plus 5 seconds, and the
    client waits as long. Ordinary requests keep 10 seconds.

  Each action writes its audit record as the dashboard's does, also when it is refused, with
  the dashboard's action name (`decision-approve`, `decision-decline`, `decision-feedback`,
  `decision-complete`, `decision-acknowledge`, `acknowledge`, `send`, `room-post`, `room-create`, `room-add`, `room-remove`) and a target
  that ends with ` by mcp:NAME`. A read writes no record. `koinon mcp --maintainer --client NAME
  --secret-stdin|--secret-file PATH` reads the secret from the first line of standard input,
  one byte at a time so that the MCP stream after it stays unread, or from a regular file that
  is no symbolic link, belongs to the user and has mode 0600 or 0400; the line has the bounds
  of `koinon maintainer secret set`. It exchanges the secret before any MCP output, and on a
  refusal writes the code to standard error and exits with status 1. It registers no session,
  renews and observes nothing, and is not in `peers`. Its tools are `board_list`,
  `decision_get`, `decision_history`, `decision_verdict`, `inbox`, `ack`, `send`, `room_list`,
  `room_read`, `room_post`, `room_create`, `room_add`, `room_remove`, `peers` and
  `peer_status`, each calling the route of its name with `-` for `_`; each schema has
  `additionalProperties: false`, and an unknown or missing argument is `invalid_arguments`.
  When a call answers `maintainer_token_expired`, the server writes that result and exits with
  status 1, so the client starts a new process. A call while no daemon answers is
  `daemon_unavailable`, and the process stays.

  The maintainer mode's `initialize` gives the capability `resources: {"subscribe": true}`
  (the agent mode has no resources). `resources/list` lists `koinon://maintainer/inbox`,
  `koinon://maintainer/decisions` and `koinon://maintainer/rooms/ROOM_ID` for each room, with
  `mimeType` `application/json`. `resources/read` (`uri`) returns one text content with that
  `mimeType` whose text is the JSON of the tool that reads the resource: `inbox`, `board_list`
  with `filter` `waiting`, or `room_read`. An unknown URI is the JSON-RPC error -32002 with
  `data: {"code": "unknown_resource"}`; an unknown room is -32002 with `room_not_found`; another
  refusal is -32603 with its code, text and details in `data`. `resources/subscribe` (`uri`)
  reads the current versions before it answers, so a change after the answer is noticed, then
  writes one notice for the URI, so a change between the client's last read and the
  subscription is read too; it refuses a room that does not exist with `room_not_found`; `resources/unsubscribe` (`uri`)
  ends one subscription. While at least one resource is subscribed, one goroutine runs
  `changes` with `wait_seconds` 25. A changed version of a subscribed URI writes
  `{"jsonrpc": "2.0", "method": "notifications/resources/updated", "params": {"uri": URI}}`,
  with no title, body or count; a deleted room is a change, and reading it then gives
  `room_not_found`. Notices and replies share one serialized output. The last unsubscribe, the
  end of standard input and a cancelled context end the poll and wait for it, so no poll starts
  and no notice is written after the unsubscribe's reply. When the poll reads
  `maintainer_token_expired`, the server writes the reply of a request in progress, writes the
  code to standard error and exits with status 1, also while standard input is open and idle.
  A poll that no daemon answers is tried again after 1 second, doubling to at most 30 seconds.
- **Signed maintainer actions** (#693; PDR 011, Decision 6; contract
  `docs/sprints/2026-11-14-signed-maintainer/decision.md`). A maintainer client keeps an Ed25519
  key per user and install and signs each action; the computer that runs it checks the signature
  against a key that its own login added.
  - **Keys.** `koinon maintainer key add --statement FILE`, `key list [--all]` and
    `key remove KEY_ID` send `POST /v1/maintainer/keys` with `{"action": "add"|"list"|"remove",
    "statement", "key_id", "all"}` and the bearer secret, as `koinon maintainer secret` does. A
    statement is an envelope (below) with `op` `enroll`, `args` `{"user", "client",
    "public_key"}`, this computer's pin as `target` and no `auth` or `request`; `user` is 1–32 of
    `a-z0-9._-` starting with a letter, `client` 1–32 of `a-z0-9-` starting with a letter or
    digit, `public_key` the standard
    base64 of the raw 32-byte key. `add` refuses (`signature_refused` with `details.reason`) a
    statement for another pin (`target`), one whose `key` is not the key ID of `public_key`
    (`key_unknown`), a bad signature (`signature`) and one not within 10 minutes of this
    computer's clock (`time`); one that this computer added before is `statement_used`, also
    after a removal and a restart. The authorization ID is the hex SHA-256 of the statement's
    signed bytes. A new statement for a key that has a current authorization replaces it.
    `remove` of a key with no current authorization is `key_unknown`. Schema 39 keeps every
    authorization with its removal time; `list` gives `authorization`, `key_id`, `user`,
    `client`, `added_at`, `added_by` (`cli`) and, with `all`, `removed_at`. Adding and removing
    write the audit records `maintainer-key-add` and `maintainer-key-remove` with
    `key KEY_ID for USER (CLIENT) by cli`; a removal is stored before the command returns.
  - **Envelope.** One JSON object with exactly `v` (`koinon-maintainer-1`), `key` (`SHA256:`
    and the unpadded standard base64 of the key's SHA-256), `auth` (the authorization ID),
    `target` (the pin), `op`, `args`, `request` (16–128 of `A-Za-z0-9_-`), `created` (Unix
    seconds) and `sig`: the padded standard base64 Ed25519 signature of `koinon-maintainer-1`, a
    newline and the RFC 8785 bytes of the object without `sig`. Keys are ASCII, values are
    strings, integers within ±(2^53−1), booleans, and only `changes` `versions` is an object (of
    strings); no float, null, array, duplicate key, invalid UTF-8 or unpaired surrogate escape.
    An envelope is at most 512 KiB. The checks run in this order and stop at the first refusal,
    `signature_refused` with `details.reason`: the form (`version`); the target (`target`: a pin
    that is neither this computer's nor a paired computer's, which goes on the link, Other
    computers below); the key's current
    authorization (`key_unknown`, `key_removed`) and `auth` (`authorization_changed`); the
    signature (`signature`). A read then needs `created` within 5 minutes of this computer's
    clock (`time`), and its key is checked again after the read. A write runs in one store
    transaction: the key's authorization again, the receipt of (`auth`, `request`), then the
    5-minute `time` check, the operation and its receipt. A refusal's text is at most 1 KiB.
  - **Operations** on this computer's pin, with the maintainer routes' checks and answers:
    `board_list` (`filter`, `after`, `limit`), `decision_get` (`reference`),
    `decision_history` (`reference`, `after`, `limit`), `inbox` (`after`, `limit`), `room_list`
    (`after`, `limit`; answers `rooms`, `more` and, with more, `next_after`), `room_read`
    (`room`, `after`, `limit`), `peers`, `peer_status` (`peer`); the writes `decision_verdict`
    (`reference`, `revision`, `snapshot`, `verdict`, `note`), `ack` (`through`), `send` (`to`,
    `body`, `reply_to`) and `room_post` (`room`, `body`); and `outcome`, `computers` and
    `changes`. `room_post` answers the `room-post` receipt with its `recipients`; a refused
    `send` (`peer_not_found`, `alias_unheld`, `recipient_inactive` with `details.reason`) keeps
    its code and details in its receipt, so the repeat and `outcome` give them (#695). An unknown argument or one of the wrong type is `invalid_request`.
    `snapshot` is the hex SHA-256 of the RFC 8785 bytes of `{"reference", "revision", "kind",
    "title", "where", "context", "recommendation", "agent_text", "commands"}` as `decision_get`
    shows them (`commands` the shown commands, `[]` when none); another snapshot is
    `snapshot_changed`. An answer is at most 1 MiB as the route writes it: a paged read that
    does not fit reads again with half its items and keeps `more` and `next_after`; one that
    cannot page is `too_large`.
  - **Receipts.** Each write keeps a receipt per (authorization, request) for 7 days with the
    digest of its signed bytes and its whole answer, or the code and details of a refusal of
    the operation's own checks before any change (`stale_revision`, `decided`,
    `snapshot_changed`). The same envelope answers the receipt again, also after a restart and
    while the store refuses new writes; another envelope with that request is
    `request_conflict`. `outcome` (`request`, `created`) answers `{"state": "recorded",
    "result"}`, `{"state": "refused", "code", "details"}` or `{"state": "unknown_request",
    "now"}`, read with the clock in one store transaction that checks the envelope's
    authorization again; after the key is added again, an `outcome` under the old
    authorization is `authorization_changed`.
  - **Computers and changes.** `computers` answers `{"node": {"pin", "name"}, "computers":
    [{"pin", "name", "state" (connected, offline), "reason", "since"}]}` for the paired
    computers. `changes` (`versions`: topic to 20-character version; `wait_seconds` 0–30)
    answers `{"versions", "changed"}` at once without `versions`, else when a topic's version
    differs or the wait ends; the topics are `inbox`, `decisions`, each room ID and
    `computers`, whose version moves when a pair, a name, a state or a reason changes and is
    stored in the settings row `signed.computers`. A removal of the key ends a waiting request.
  - **Other computers** (#693 chunk 2). An envelope whose `target` is a paired computer's pin
    goes on that pair's link unchanged as the operation `maintainer` (`envelope`: the standard
    base64 of its exact bytes); the node does not check its key or signature and keeps no
    receipt. The
    other computer runs it as for its own route, for its own pin only (another pin is
    `signature_refused` with `target`), and never sends it on; it refuses `computers`
    (`invalid_request`), its `changes` has no `computers` topic, and its `peers` and
    `peer_status` give the fields of its link directory entries only (`name`, `address`,
    `family`, `role`, `repository`, `activity`, `activity_at`; PDR 011, Decision 2). It runs a
    write only while the pair and the link generation stand, checked again under the link lock
    just before the write. Its reply `maintainer-ok` has `status` (its route's HTTP status) and
    `answer` (its route's JSON); a paged read fits that frame and keeps `more` and
    `next_after`. The node returns the status and answer unchanged. The node refuses `session`
    and `computers` signed for a paired computer's pin (`invalid_request`; for an unknown pin
    the target refusal comes first), and answers with status 409:
    `computer_offline` (`details`: `target`, `last_seen`, the time of the last connected
    observation of that pair or 0, and `reason`, such as `link_remote_required` when this
    computer's link is closed) when it could not connect and sent nothing, so the action did
    not run; a pair removed while the node connected is `signature_refused` with `target`, and
    nothing is sent; `outcome_unknown` (`target`, `request`) once it has written any byte of
    the frame and no valid answer came back (none, another reply, or an answer that is not an
    object whose `ok` is true with status 200 and a `result`, or false with a refusal status and
    a non-empty string `code`), or the request
    ended, so the action may have run: `outcome` on that computer, or the same envelope again,
    tells. A link refusal that the other computer gives before it runs
    anything (`link_operation_unknown` from a computer without this release,
    `link_pair_not_found`, `link_remote_required`, `invalid_request`, `link_frame_too_large`)
    comes back with its code and `details.target`. The node connects and authenticates within 3 seconds at
    all of the computer's addresses together, so a computer that is off answers
    `computer_offline` at once, also when its Serve port takes the connection; then it waits
    for the answer the `changes` wait (at most 30 seconds) and 15 seconds more. The signed
    route's write deadline is 58 seconds, and `koinon mcp --maintainer --signed` waits 73
    seconds for a call.
  - **Sessions.** `POST /v1/maintainer/signed/session` takes a `session` envelope (`args`
    `{"client"}`) as its body and answers as `/v1/maintainer/session` does, with `client`
    `key:CLIENT` from the authorization; it writes the audit record `maintainer_login` with
    `key:CLIENT by USER (CLIENT) key KEY_ID`. `POST /v1/maintainer/signed` takes one envelope as
    its body and the session's token in `Koinon-Maintainer-Token`, as the loopback API's
    `Authorization` holds the daemon's bearer secret; an unknown or ended token,
    or one whose key's authorization ended, is `maintainer_token_expired` (409) before the body
    is read. A session has at most 128 actions in flight; one more is answered at once, before
    its body is read, with 429 `too_many_calls` (`details.limit`), and another session is not
    held by it. The Remote listener (#693 chunk 3) serves these two routes with the same answers
    and needs no bearer secret: the session route takes the session envelope alone, and the
    action route takes the token as `Authorization: Bearer TOKEN` only; no dashboard cookie,
    secret or secret token opens it, and a signed token opens no dashboard page. Any other
    method of the two paths is 405, and any other `/v1/` path 404. The routes do not need the
    maintainer secret to be set; turning Remote on still does. The login's audit record ends
    with ` via remote`. A signed request on Remote holds the surface only for its admission and
    ends when Remote is turned off, so a turn-off does not wait for a `changes` wait; its answer
    may then not arrive, and a write that had not committed does not run later. A signed
    session has the token's limits, ends with its key's authorization and at
    a daemon restart, not at a change of the secret. A secret token is not a signed token, and
    a signed token is not a secret token. `koinon mcp --maintainer --signed` reads the session
    envelope from the first line of standard input (at most 512 KiB, LF or CRLF) and serves
    one tool, `signed` (`envelope`: the object, or a string of its JSON text), which answers
    the target's answer unchanged; it has no resources. It runs each `tools/call` at once, so a
    `changes` wait holds no other call, and answers each by its own `id`, in any order; at most
    128 calls are in flight (one wait for each target a node can have, and as many actions),
    and a call beyond that is answered at once with `too_many_calls` (`details.limit`) and
    reaches no daemon. `maintainer_token_expired` from any call ends the server after the
    calls in flight have answered; the end of standard input also lets them answer first.
  - **Identity.** A signed write records `via` `key:CLIENT`; a verdict also stores the
    authorization's user, key ID and client, which the answer, the maintainer's history
    (`signer`) and the dashboard (`by USER (CLIENT)`) show, also after the key's removal; an
    agent's history shows neither. The audit record of a signed action ends with
    `by USER (CLIENT) key KEY_ID`.
  - **Version 2 and signed answers** (#696). An envelope with `v` `koinon-maintainer-2` has the
    same fields, values and checks as version 1, and its signature covers `koinon-maintainer-2`, a
    newline and the RFC 8785 bytes. An enrollment statement (`op` `enroll`) stays
    `koinon-maintainer-1`; a version 2 one is `signature_refused` with reason `version`. A
    version 1 envelope keeps its unsigned answers. Version 1
    and version 2 share the receipts: the same `request` in the other version is
    `request_conflict`, and a version 2 `outcome` reads a version 1 receipt. Each answer to a
    version 2 envelope that the computer could parse is one signed object with exactly `v`
    (`koinon-answer-2`), `signer` (`target` or `node`), `pin` (the signer's pin), `public_key`
    (the padded standard base64 of the signer's link key as DER SubjectPublicKeyInfo, whose hex
    SHA-256 is `pin`), `request` (the hex SHA-256 of the envelope's signed bytes), `status` (the
    answer's HTTP status, 200 to 599), `answer` (the exact JSON text of the version 1 answer) and
    `sig`: the padded standard base64 Ed25519 signature, with the link key, of
    `koinon-answer-2`, a newline and the RFC 8785 bytes of the object without `sig`. The computer
    whose pin is the envelope's `target` signs as `target`: reads, writes, refusals of the
    envelope, `outcome`, `changes`, and `session` on the Remote listener, whose `answer` is the
    flat token object. The node signs as `node` only its own claims, each with `ok` false:
    `computer_offline`, `outcome_unknown`, `signature_refused` with reason `target`,
    `invalid_request`, `too_large`, and the other computer's link refusals. The node takes from
    the link, for a version 2 envelope, only the target's signed object with the reply's
    `status`, or the unsigned `signature_refused` with reason `version` of a computer of an
    earlier release, and returns either unchanged. Unsigned stay: the local session route and
    the first line of `koinon mcp --maintainer --signed`; `maintainer_token_expired`,
    `too_many_calls`, and a body that is not an envelope that parses as version 2. The action
    route `POST /v1/maintainer/signed`, on the loopback API and on Remote, and the `session`
    route on Remote answer the signed object as their body with `status` as the HTTP status; the
    `signed` tool answers it as its text, for a refusal too, without `isError`; the link carries
    it in `maintainer-ok`. The 1 MiB answer bound counts the signed object as the link frame
    carries it, escapes included. A client accepts an answer only when the object has this form,
    a `target` answer has the envelope's `target` as `pin`, a `node` answer has the node's pin and
    is one of its claims, `public_key` hashes to `pin`, `request` is its envelope's digest,
    `sig` checks, and the `ok` of `answer` agrees with `status`; it then uses `status` and
    `answer` only (`signed.VerifyAnswer`). The test vectors are in
    `docs/sprints/2026-11-22-signed-answers/contract.md`, section 5.
- **Request protection.** Every loopback dashboard request must name a literal loopback IP with a port in
  `Host` (`127.0.0.1:PORT` or `[::1]:PORT`; `localhost` and other names are refused). PORT may
  differ from the listener's, as through an SSH tunnel from another local port (ADR 001,
  Decision 4). An `Origin`, when present, must be `http://` plus that host. A request other
  than `GET` or `HEAD` needs that `Origin` and the session's CSRF token in `X-Koinon-CSRF` or the
  form field `csrf`.
  The token is HMAC-SHA256 of the session ID under a key made at each daemon start; pages carry it
  in a hidden field, so the cookie stays unreadable to scripts. A wrong host, origin or token is
  403; no session is 401. Every response carries a `default-src 'none'` content security policy
  that allows only the dashboard's own script, style and fetches, and its own and `blob:` images, `frame-ancestors 'none'`,
  `X-Frame-Options: DENY`, `nosniff`, `Referrer-Policy: same-origin` (under `no-referrer` a browser sends
  `Origin: null` with a same-origin `POST`, which the origin check refuses), `Cache-Control: no-store`
  and `Cross-Origin-Opener-Policy: same-origin`. The dashboard cookie never authorizes `/v1/`, and
  the bearer secret never authorizes `/dashboard/`.
  On the optional network listener the authority must be exactly the configured IP:port or
  FQDN:port, and the origin must be `https://` plus that authority. Its cookie also has `Secure`.
  Host case and default port 443 normalize as HTTP specifies, so an omitted default port
  denotes the configured port 443; this adds no other host or port.
  The login form requires the maintainer secret; a one-time link is refused without consuming
  it. Removing the secret immediately refuses network requests. Routes outside `/dashboard/`
  are absent, including `/v1/` and MCP. `koinon dashboard` also prints the network URL,
  certificate SHA-256 fingerprint and any required step; it opens the loopback one-time link.
  On the separate Serve surface the cookie is named `koinon_remote_dashboard_PORT`, after the
  HTTPS port of the remote origin (443 when the origin names none), so that two daemons on one
  tailnet name keep their own logins; it has `Secure`, `HttpOnly`, `SameSite=Strict`, and `Path=/dashboard/`, and has no
  Domain. Its `Max-Age` is the time left until the login's 48-hour deadline. Its durable
  hashed session is bound to the remote origin; a local session ID
  copied into its cookie, or a remote ID copied into a local cookie, authenticates
  neither crossover. Remote sessions start with the maintainer secret or a one-time
  sign-in ticket; a local one-time link is refused. A remote login lasts exactly 48 hours from sign-in, without extension. Routine
  restart retains that deadline. Secret change, remote disable and origin change end
  remote logins and outstanding tickets; restart ends outstanding tickets only. Actions use the same handlers and audit/verdict
  attribution as the local dashboard.
  - `POST /dashboard/remote/ticket` (request protection above) issues a sign-in ticket. Only a
    dashboard session on the host issues one; a remote session, a maintainer token, remote
    access that is off or not ready, or no secret is 409. The reply is a PNG QR of
    `ORIGIN/dashboard/pair#ticket=TOKEN` (TOKEN is 32 random bytes as hex) with
    `Cache-Control: no-store`, `X-Koinon-Ticket-Expires` (RFC 3339) and
    `X-Koinon-Ticket-Lifetime` (`120`, seconds). The daemon keeps only the ticket's hash in
    memory, at most 8 outstanding (the oldest goes), and ends them with their issuing session.
    Each ticket writes the audit record `remote_pair_ticket remote dashboard`.
  - On the remote surface only, `GET /dashboard/pair` shows the sign-in page and consumes
    nothing; `POST /dashboard/pair` with one form field `ticket` consumes the ticket and starts
    one remote session (303 to `/dashboard/attention`), and writes `maintainer_login remote QR`.
    A malformed form is 400, an unknown, used or expired ticket 401. Elsewhere both are 404.
  - `GET /dashboard/remote/status?fragment=1` returns the Settings remote panel as HTML; without
    `fragment=1` it is 303 to `/dashboard/settings?remote_status=1#remote-access`.
    `GET /dashboard/remote/qr` is a PNG QR of the dashboard URL only (`ORIGIN/dashboard/`),
    404 when remote access is off.
- **Views.** `attention` (`GET /dashboard/attention`, below), `teams` (`GET /dashboard/teams`, read-only;
  lists labeled repository cohorts with the counts of active sessions, waiting decisions,
  open work, and repository-scoped active `warn`/`paused` fix loops (`FixLoopCount`), and the latest sprint's name; optional `status=active|inactive|all` defaults to
  `active` (teams with active sessions) and optional `q` (at most 256 bytes) filters by repository
  label or path, latest sprint, and member name, address, role, or family, refusing unknown `status`
  or oversized `q` with 400; `repo=REPOSITORY` opens one registered repository's summary tiles, repository-scoped read-only active `FixLoops` list (each item linking to `/dashboard/attention?fix_loop_repo=...&fix_loop_key=...` for release), horizontal chunk strip, left-to-right 5-column Kanban board, and team roster — **Planned** for unmapped chunks,
  **Ready** for `open` and `reported` (`in review`) work, **In Progress** for `active` work,
  **Blocked / Needs Decision** for waiting decisions and `blocked` work, and **Done** for
  `completed` work or explicitly verified chunks, hiding `withdrawn` work, showing live claim
  **Owner** and **Proposed** assignee, and rendering GitHub PR/issue links resolved from local
  `origin` plus blocking decision-card links on blocked work items referencing waiting decisions —
  and a Git-committed regular-blob `.md` explorer under `docs/sprints/`; live `work_items` attach
  to sprint chunks only when a single unique `<sprint>/<NN>` token appears in `title`; optional
  `ref=BRANCH` selects any local `refs/heads/*` branch or `HEAD`, defaulting `develop` -> `main` ->
  `HEAD` and pinned to one commit SHA per render (registered repositories whose Git directory is
  absent render live team state without Git sprint data and refuse `ref`, `sprint`, or `doc` with
  400); `sprint=DIR` and `doc=RELPATH` select a sprint and UTF-8 `.md` blob up to 64 KiB from
  size-bounded Git listings (1 MiB cap), refusing unregistered repos, invalid refs, unknown sprints
  or docs, symlinks, and untracked files with 400 and failing detail-view Git faults (including
  truncated listings) or explicitly requested non-UTF-8 docs with 500 + `dashboard_view_failed`
  (default doc selection skips non-UTF-8 blobs; a non-UTF-8 unselected `sprint.md` omits the chunk
  table so work items appear as standalone cards, and index sprint previews degrade to `—` on Git error or timeout); #990, #1065, PDR
  012, Decisions 1–4 — the Teams view, repository cohorts, active-only default with filter pills and
  search, searchable Branch/Sprint dropdowns, left-to-right 5-column Kanban board with descriptive
  labels and GitHub/decision links, exact
  `<sprint>/<NN>` correlation, read-only sprint explorer with 64 KiB cap and deferred writes, and
  `sprint.md`-only v1 tracked completion are maintainer-approved; hiding `withdrawn` work, HTTP fault
  mapping (including 400 on unknown `status` or `q` > 256 bytes),
  1 MiB listing bounds, 1024-byte `origin` URL bound, truncation guards, whole-token decision-ref
  matching, and exact passing-word matching are agents' design), `sessions` (100 per page, with the counts of active, expired and retired
  sessions; names, family, repository and working directory, state and times, the
  observations below with their source and time, and the live claims held under the session
  key `FAMILY:ID`; `q=TEXT`, at most 256 bytes, lists only the sessions whose peer name,
  alias, family, repository, directory or state holds TEXT, ignoring ASCII case, with `%` and
  `_` matched literally), `messages` (every inbox, 50 per page and about 1 MiB of bodies,
  `to=NAME` for one recipient, a peer name or a held alias; delivery state and reason,
  acknowledgement; the send form suggests the names and held aliases of at most 1,000 active
  sessions with their family and state, and with `peers=all` of every session, active first,
  never a session ID or directory), `rooms` (every room with its
  revision and current and former members by address or peer name and state, with Remove
  buttons; the add form suggests the peer names of active sessions; `room=ROOM_ID` opens a
  room with its post form and 50 posts in order, the newest by default, with `after=SEQ`
  links, the retained floor and the retention gaps; each post lists its recipients as they
  were at the post, by address or peer name and family: queued with the inbox copy's delivery
  state and acknowledgement, skipped with the reason, or `not retained` with unknown
  acknowledgement once the copy is deleted; the view reads one snapshot and acknowledges
  nothing), `decisions` (the counts of waiting (decision items and tasks), returned,
  in-progress, open fyi and archived items; the agent table; 25 active, returned and
  in-progress cards per page, tasks first, then item order and reference, with `cards=CURSOR` links; 20 archived items per page with
  `archived=ID` links; `ref=REFERENCE` shows one item at full width above the agent table,
  with its verdict history 16 verdicts at a time through `history=ID`: a waiting, returned,
  in-progress or open fyi item as its card with the card's verdict form (a returned card shows
  the feedback and has no form), which the cards below then skip,
  and an archived item read only. The daemon removes the spaces around `ref`. When no item has
  `ref` as its exact reference, the view lists the references of the items and the deep
  archive that contain it, ignoring ASCII case, 20 per page in reference order with
  `found=REFERENCE` links, each with its title, kind and state (#505). A verdict's redirect
  keeps `ref`, so it returns to the lookup or the search with the notice on that item. While
  `ref` is set, a Clear link returns to the view without it.
  Each count links to `status=waiting`,
  `returned`, `in_progress`, `fyi` or `archived`, which lists only the cards of that status, or only the
  archive for `archived`; an `all` link (labelled `open` when an explicit `scope` is set) removes it.
  An inline repository picker (`scope`) selects `"All repositories"` (`all`, selected first when
  `scope` is empty or `all`), a repository (`repo:PATH`), or `"No repository"` (`unassigned`,
  matching items with an empty `author_participant` or an empty repository segment in
  `author_participant`). Empty `scope` and `scope=all` both cover all repositories; the unscoped
  view shows open cards and archive by default, while an explicit `scope` shows open cards by
  default (with archive under `status=archived`). An unknown or malformed `scope` is 400 (#914).
  The counts stay totals under a `status` filter (within the active `scope`), the current
  filter's link carries `aria-current="true"`, and the lookup form, reference and page links and
  a verdict's redirect keep both `status` and `scope`. An unknown `status` is 400), `memory` (per store:
  head, floor, entries and logical bytes against their ceilings, consumers, work debt and
  maintenance, 50 stores per page; with `store=REPOSITORY`, that store's entries, newest first,
  50 per page with `before=SEQ`: sequence, time, type, scope, path, writer, author, body, state
  `live`, `superseded`, `revoked` or `expired`, and the supersession, revocation and conflict
  links; work events are not listed. `q=TEXT` (at most 256 bytes) matches the body or path as a
  substring, ignoring ASCII case; `type=TYPE` filters; without `all=1` only live entries are
  listed), `work` (per store, every unfinished item with its claim,
  resources, lease and progress state computed at read time; stores page by repository, 50 at a
  time, with `after=REPOSITORY`; `lifecycle=open|active|blocked|reported|finished|all` filters, and
  finished items are listed while their retention lasts; `store=REPOSITORY&item=WORK_ID` opens
  one item with its full scope, checkpoint, progress, references, outcome, frozen report and
  verdict (a reported item offers no edit or finish action, and the dashboard records no
  verdict) and its newest 200
  events with their writers), `settings` (the session timing and context values; see Session
  timing settings), `audit` (the audit log, 100 per page) and `health` (start time,
  revision, schema, listeners, session counts, storage and the work maintenance sweep). With
  `fragment=1` a view returns its list alone; the page script fetches it every 5 seconds while the
  page is visible, with the page's own query. The search and recipient filter forms sit outside
  the list, so a refresh never resets them. Content replacement waits while a disclosure in the
  list without a `data-key` or containing a form is open, a form field in it has focus, or a
  field holds unsent input (a text value, select or checkbox that differs from the loaded one,
  with or without focus, #510), so an open confirmation, edit form or verdict note stays. A
  read-only disclosure with a `data-key` (such as a decision card's collapsible `Earlier
  approved recommendations`, `Context`, `Agent text`, `Withdrawals`, `Recipients`, or
  `Verdict history` sections) does not hold replacement and preserves its open or closed state
  across refreshes unless the server-rendered default changes (for example, `Recipients`
  opening when a recipient becomes unresolved). On the decision board it also waits
  while the pointer is over a card (`:hover`, only when the main pointer can hover, so not on a
  touch screen) and while any part of a text selection is in the list, so the list does not
  move under a click (PDR 007, Decision 2). On the Teams view, horizontal `.kanban` scroll
  position is preserved across fragment replacement (PDR 012, Decision 1, agents' design). Connectivity reads can continue
  while replacement is held; they do not make the displayed data fresh. The page shows
  the host, connection state and last successful displayed-data refresh, and labels data
  stale after 15 seconds without one. Foregrounding or reconnecting requests an immediate
  refresh. Drafts stay only in page memory, with no promise after reload or tab discard,
  and private pages are not cached offline.
  Each submitted form disables duplicate submission while running. A lost response shows
  "Result unknown; check the latest state before trying again." No write is replayed on
  timeout, reconnect, or login. The existing revision checks and operation keys retain their
  meaning. Expired login offers a safe relative read-only dashboard return screen after
  sign-in; the prior action is not submitted.
  Views never write. A view query that the daemon refuses as invalid answers 400 with "The
  request was not valid." A view read that fails in the daemon (storage, Git, a stored record
  that cannot be read, such as `decision_unavailable`, or another server error) answers 500
  with "The daemon could not read this view." under the view's title, keeps the navigation and
  the refresh, and logs `dashboard_view_failed` with the view and the error; the page shows no
  internal detail (#507). Its list carries `data-reload`: once the list reads again, the
  refresh loads the whole view, with its actions and filters.
- **Sorting and paging.** Each table header with a sortable value links to `sort=COLUMN&dir=asc`
  or `dir=desc`; the current column carries `aria-sort` and its link reverses the direction.
  Columns: sessions `state` (default, ascending: active, then expired, then retired, each with
  the latest renewal first, so active sessions are on the first page however many expired
  sessions are kept), `name`, `family`, `repository` (then directory), `registered`,
  `renewed`, `expires`; messages `id` (default, descending), `to`, `seq`,
  `from`, `sent`, `delivery`, `acknowledged`; memory `repository` (default), `store`, `head`,
  `entries`, `logical`, `consumers`, `debt`; work `work` (default), `title`, `lifecycle`,
  `proposed`, `owner`, `lease`, `progress`, within each store; audit `id` (default, descending),
  `time`, `action`, `target`, `result`. Observations, bodies, resources and actions do not sort.
  An unknown column gives the default order; a column is only ever a key into a fixed list of SQL
  expressions. Every order ends with a unique tie-breaker (sessions family and ID, messages and
  audit ID, stores repository, work items work ID). Pages follow a keyset: `after` is an opaque
  cursor of the last listed row's sort values, so a page neither repeats nor skips a row when
  rows are added; a malformed cursor is 400. Next-page links keep `sort`, `dir`, `q`, `to` and `peers`.
- **Spoken alert.** `GET /dashboard/waiting[?after=ID]` gives a signed-in browser one page, in
  one read transaction, of the decisions and tasks that wait (state `active`, kind not `fyi`), by
  ID: `{"version": V, "items": [{"reference", "revision", "kind", "repository"}], "next": ID,
  "more": BOOL}`, at most 200 items. `version` is the `decisions` change version, which each
  decision write moves; `repository` is the base name of the author participant's repository,
  empty for a plain peer's item. A bad `after` is 400. The Settings page's switch (#553,
  SPEAK-SCOPE-553 in PDR 007, Decision 1) is browser state: `speak.js` reads page 1, stops when `version`
  equals the stored one, otherwise reads every page and starts again when a page's `version`
  differs. It compares the items' `reference@revision` with the stored set; new ones become
  sentences in the same stored value, which the browser speaks one at a time under the Web Lock
  `koinon-speak`, removing a sentence only at the utterance's end.
- **Actions.** Each action is a `POST` under `/dashboard/actions/` with the request protection
  above, and answers `303` to the view it changed with a fixed `notice` code, so a reload never
  repeats it. Each action has a base limit of URL-encoded input: 4,096 bytes, unless its entry
  below gives another, as for `memory-record` and the decision actions; for `send` and
  the dashboard's `room-post` 3 × 65,536 + 4,096 bytes, with a decoded body of 1–65,536 bytes of
  UTF-8; for `bulk` 100 × 3 × 515 + 4,096 bytes; and for `work-create`, `work-edit` and
  `work-finish` 3 × 3 × 8,192 + 4,096 bytes. Each action form also carries its encoded `back`
  field, so the reader takes up to `len("&back=")` + 3 × 13,824 = 41,478 bytes more than the
  base limit.
  - `remote-enable`, `remote-disable` (no fields): the same lifecycle as `koinon remote`, then
    303 to the remote panel. The notice is `remote_enabled` or `remote_disabled`;
    `remote_secret_required` when no secret is set; `remote_setup_required` for another
    refusal; `remote_audit_unavailable` when the change happened but its audit record failed.
    Audit records `remote-enable` and `remote-disable`, target `remote dashboard`.
  - `participant-holder` (`address`, `family`, `id`, `revision`): chooses the named active
    session as holder of its participant address. A changed session revision returns
    `revision_changed`; an inactive session returns `session_not_active`; a sub-agent or a
    session of another participant returns `not_participant`. Invalid fields return
    `invalid_request`. The choice is a control write, records `maintainer_choice` with the
    former/new holders, and is audited. It retires an active former holder, persistently
    fences it and lifts the chosen session's fence in the same transaction. Participant
    inboxes, cursors and claims retain their state. The success notice is `participant_chosen`.
  - `retire` (`family`, `id`, `revision`): the existing retirement; a changed revision is
    `revision_changed`, a session that is not active `session_not_active`, and the maintainer
    session `maintainer_session`.
  - `purge` (`family`, `id`, `revision`, `confirm`): marks an agent session for purge (see
    Retention). The page shows the consequences behind a Purge disclosure, and its Confirm purge
    button sends `confirm=purge`; without it the action is `confirmation_required`. An active
    session is retired in the same write. A changed revision or an existing mark is
    `revision_changed`; the maintainer session is `maintainer_session`. The sessions view shows
    a marked session with its mark time.
  - `unpurge` (`family`, `id`, `revision`): removes the mark before the sweep; the session stays
    as it is (a session that the mark retired stays retired). A changed revision or a session
    without a mark is `revision_changed`.
  - `bulk` (`action` of `retire`, `purge`, `unpurge` or `clear`, up to 100 `s` values
    `family:id:revision`, and `confirm=purge` for a purge): applies the single action to each
    selected session through its store path, with its own audit record and refusal code
    (`revision_changed`, `maintainer_session`). The notice is `bulk_applied`, or `bulk_partial`
    when any session was refused. A server-signed refusal list lets the dashboard show up to
    20 refused sessions with their reasons and count any remaining refusals. An unknown selection uses the fixed
    label `session`. A missing or invalid signature leaves a generic refusal notice.
    An unknown action or more than 100 selections is
    `invalid_request`, a known action without a selection is `no_selection` (#442), and a
    purge without the confirmation is `confirmation_required` and changes nothing (#388). The sessions view has a box before each agent session's name.
    `context-on` and `context-off` (#718) turn each selected session's managed context Enable on
    or off, as `context-enable` does for one session. For each selected session, the page
    sends `enable:family:id` with the Enable revision and `fence:family:id` with the optional
    session fence. The selected key binds the change. Each session gets its own
    `context-enable` audit record. A changed Enable is `context_enable_changed`, an
    unavailable cycle is `context_cycle_unavailable`, and a successor awaiting carry is
    `cycle_carry_pending` (#926). A missing or malformed Enable revision or malformed fence
    is `invalid_request` for that session only. For `context-on`, a check that does not
    finish within the shared probe budget is `context_probe_timeout` for that session (#1100).
    Session, revision and fence checks still apply before any probe refusal.
  - `release` (`repository`, `work_id`, `revision`, `generation`, `consumer`): the work release
    of the claim's owner, with the checkpoint `Released by the maintainer from the dashboard`;
    the work event names family and name `maintainer`. Stale values get the work refusal codes.
  - `fix-loop-release` (`repository`, `item_key`, `updated_at`, optional `reason`):
    releases an existing active (`warn` or `paused`) fix-loop item targeting exact
    `(repository, item_key)` fenced on the displayed `updated_at` timestamp through
    `Store.ReleaseFixLoop` with atomic `fix-loop-release` audit,
    dashboard maintainer origin in `resolved_by`, and retained `blocked_heads_json` (WDR 003 Decision 6, #1070 PR 2b).
    Submitted from `/dashboard/attention`; redirects 303 to `/dashboard/attention` with notice
    `fix_loop_released`; invalid input returns `invalid_request` and a missing, already-`ok`, or
    stale-`updated_at` row returns `fix_loop_not_found`.
  - `acknowledge` (`family`, `id`, `through`) and `clear` (`family`, `id`): acknowledge any
    existing inbox, also of an expired or retired session, through a sequence or through the
    newest sequence at the request. Both only move forward and share the wake submission
    boundary, so no notice is sent for a sequence they cover. The messages they newly
    acknowledge carry `acknowledged_by: maintainer`. They delete nothing; retention deletes the
    acknowledged messages later.
  - `memory-record` (`repository`, `type`, `scope`, optional `scope_target` and `path`, `body`,
    optional `supersedes`, `key`, `deadline`): records a memory entry in an existing store as
    writer family and name `maintainer` (consumer `maintainer`), through the same path, limits,
    idempotency and capacity refusals as an agent's `record`. With `supersedes` it is an edit: a
    new entry that replaces the old one, which stays readable with its link. An edit of an entry
    that another writer replaced or revoked meanwhile is recorded with `conflicts_with` and
    answers `memory_conflict`. Each form of a rendered page carries its own idempotency key and
    a deadline one minute inside the idempotency horizon, so a resubmitted form is a duplicate.
    A repository without a store is `store_not_found`.
  - `memory-revoke` (`repository`, `seq`, `reason`, `key`, `deadline`): revokes an entry with a
    revocation of the same type and scope whose body is the reason; an empty reason is
    `reason_required`.
    The form is up to 3 × 8,192 + 4,096 bytes for `memory-record`. The audit target names the
    repository, the type or the entry replaced or revoked, and the body size, never the body.
  - `work-create` (`repository`, `title`, `criteria`, `non_goals`, optional `proposed_assignee`,
    `references` one per line, `key`, `deadline`), `work-propose` (`repository`, `work_id`,
    `revision`, `proposed_assignee`, empty to clear, `key`, `deadline`), `work-edit` (the same
    with `title`, `criteria`, `non_goals`) and `work-finish` (the same with `outcome`
    `completed` and `references`, or `withdrawn` and `reason`): the work operations as consumer
    `maintainer`, through the same revision checks, limits, idempotency and refusal codes as an
    agent's request; each work event names family and name `maintainer`. An edit of an item
    with a live claim is refused with `work_claimed`: release the claim first. A finish of a
    live claim runs on behalf of its owner, as `release` does; an unclaimed item is claimed by
    `maintainer` and finished in one transaction, with one audit record, so a refused finish
    changes nothing. The same finish form again repeats its first request under that request's
    consumer, so it replays the first result whatever the item's state is now; a form key is at
    most 250 bytes. A store that does not exist is
    `store_not_found`. Each form of a rendered page carries its own idempotency key.
  - `room-create` (`name`, `key`), `room-add` (`room_id`, `peer`), `room-remove` (`room_id`,
    `ordinal`) and `room-delete` (`room_id`, `confirm=delete`): the room operations (see Rooms). `room-delete` deletes the room with its
    members, posts and delivery records; copies of its posts already in inboxes stay until
    their retention (#388). The create form carries its own key: the same key with the name
    that it first sent returns the room it created, and with another name is
    `idempotency_conflict`. `room-add` resolves the
    peer name inside its write and needs an active session (`peer_not_found`,
    `recipient_inactive`); adding a current member changes nothing. The audit target names the
    room, the peer name and the address or `session`, never a native ID. The notices are
    `room_created`, `room_member_added` and `room_member_removed`.
  - `room-post` (`room_id`, `body`, `key`, `deadline`): a post with origin `maintainer` (see
    Room posts). It reaches every active member. The form takes up to
    3 × 65,536 + 4,096 bytes, as the send form does, and each rendered form has its own key, so
    a resubmitted form repeats the first post. The notice is `room_posted`.
  - `decision-approve` (Approve), `decision-decline` (Decline) and `decision-feedback` (Provide
    feedback) on a `decision` item; `decision-complete` (Completed), `decision-decline`
    (Declined) and `decision-feedback` on a `task`; `decision-acknowledge` (Acknowledge) on an
    `fyi` item (`reference`, `revision`, `review_by`, `review_revision`, `review_result`,
    `note`, required for feedback): the maintainer's
    verdict on the revision and review the page showed (see Decision items, #537). The form takes up to
    3 × 4,096 + 3 × (256 + 1,024) + 4,096 bytes. The verdict is the maintainer's instruction and approval (PDR 005,
    Decision 3). The notices are `decision_approved`, `decision_declined`, `decision_feedback`,
    `decision_completed` and `decision_acknowledged`; refusals are `stale_revision` (another
    revision, or a review that differs from the card),
    `decided`, `invalid_verdict`, `feedback_required` and `hidden_command`. The board's title
    names this computer, by its link name or, without one, its host name; the list refresh
    carries the title, so a changed link name reaches the heading and the tab title as well as
    the forms. Each verdict form shows "Answer REFERENCE, revision N, on COMPUTER" above buttons that name the
    reference, such as "Approve REFERENCE" (PDR 007, Decision 2). The verdict's audit record
    ends with `at HOST`, the Host of the page that posted it.
  - `send` (`to`, `body`): a message from `maintainer`; the recipient's wake works as for any
    message.
  - `launch` (`family` `claude`, `codex`, `agy`, `opencode` or `grok`; `directory`; optional `name`): the daemon runs
    its own executable as the launcher with `--tmux-session`, so the agent starts detached in a
    new tmux session with its configured CLI. The directory must be an existing absolute path; the
    name uses letters, digits, `_` and `-`, and defaults to `FAMILY-FOLDER-XXXX`. No other
    argument is accepted. The action never waits for the agent to register. The launcher's
    `--tmux-session` result adds `nested` and `nested_incomplete` when it found nested
    repositories; the sessions view shows the launch record's list with each session registered with it.
- **Audit log.** A dashboard request that fails the session, host, origin or CSRF check writes no record.
  After those checks, each dashboard action writes one record: time, action, target (which ends with
  ` by dashboard`, PDR 009, Decision 4, followed for a verdict by ` at HOST`, the Host of the
  page that posted it, PDR 007, Decision 2), result (`accepted`,
  `refused`, `started` while a launch runs, or `unknown`) and a fixed reason code. A record never
  holds a message body, a credential or a secret; a send records the peer name of the session
  that received it, the body size, the message ID and, for a send to an alias, `via ALIAS`. An
  accepted change and its record commit in the transaction that makes the change, in its write
  class; maintenance writes that run first in the same request (memory expiry, work
  reconciliation) never carry the record. A record that does not fit refuses the change. A
  refusal is recorded only when storage can hold it. A launch writes its record first and sets
  the result when the launcher returns; when that update cannot be written, the notice says
  `launched_unrecorded` or `launch_refused_unrecorded`, and the maintenance loop writes the
  result later without starting anything again. Approved command runs also use the audit log.
  Their action is `verdict-exec`. Their target starts with `REF verdict N command M`
  and includes the caller attribution on new runs. Their result is `started`, `completed`,
  `refused` or `unknown`. At startup, the daemon marks any launch
  or approved command still `started` as `unknown` with `daemon_restarted`. The maintenance
  sweep keeps 90 days and at most 10,000 records.

Observations are memory-only, allowlisted values: a model ID (at most 128 printable characters),
context limit and used tokens, an activity state (`busy`, `idle` or `waiting`) and a tmux socket,
pane (`%N`) and session name, each with its source and the time the source recorded it. The
daemon keeps the newest report per group for active sessions, with the time it last received a
report that confirms it: a newer report replaces the value, a report of the same content
confirms it and keeps its source time, and an older, different report changes nothing. A
different report with the same source time changes nothing either, except one from the daemon's
own OpenCode and DeepSeek readers, which read their source's newest reading: it replaces the
value, such as a new usage event in the same millisecond (#569); an older one from them, with
the same content or not, ends the stored reading's proof and confirms nothing. A value
that no report confirmed within its window shows `unknown` with `observation_stale`: 2 minutes
for activity and terminal, 30 minutes for model and context. Polled sources are confirmed every
minute while they stay readable; hooks and tool calls confirm only by their next event, so an
agy session's idle state goes stale when no new event comes. A Claude session's status-line
values are confirmed at least every 30 seconds while Koinon's status-line entry has its
`refreshInterval` (Claude Code 2.1.97 or later), and go stale when no new event comes without
it; a Grok session's likewise, while Koinon's `[ui.status_line]` table has its
`refresh_interval` and Grok was started after it was set (#568). In `handoff_cycle` an idle agy
session above its threshold therefore gets its cycle at its next turn, not while it is idle
(AGY-IDLE-568 in PDR 006, Decision 1, [#571](https://github.com/rwcii/koinon/issues/571)): Koinon has no verified
status-line timer for Antigravity CLI 1.4.7 (the inspected binary showed no timer setting, and
idle timer behavior is not live-checked), its hook reports are not retried, and it has no verified native record that
shows the session idle with nothing after the reading. A session that is not active shows `unknown` with `session_expired` or
`session_retired`. A group without a value shows `no_source` when the family has none, else
`not_observed`.

Agents read these same observations without a dashboard login through `peer_status` with
`peer: NAME`, or `koinon peer-status --as FAMILY:ID NAME`. The authenticated
`POST /v1/peers/status` request takes `caller` and `peer` and returns `ok: true` with a `peer`
object: the discovery fields (`name`, held `alias`, `family`, registration `state`,
`repository`), `observed_at` in Unix milliseconds, and `model`, `context`, `activity`.
Each group has `known` and `stale_after_ms`; an unknown group has `reason` and no value fields.
A context report may carry `epoch`, the native transcript or thread it was read from; the
daemon keeps it for the context policy and returns it in no view. A `claude_statusline`
context report may carry `occupied_tokens`, the positive sum of the input, cache creation
and cache read token counts in Claude's `current_usage` object. The context view exposes
this count for the pickup headroom estimate. A `codex_rollout` context
report with an epoch may also carry `end`, its caught-up mark (#564): `rollout` (the file's
device and inode, `DEVICE-INODE`), `size` (where the read ended) and `turn` (the last turn's
ID). The reader sends it only when it read the rollout to its end after a complete record,
within its 4 MiB batch, and the last turn had ended. After a failed read, or a rollout that is
unreadable or names another thread, it sends its last delivered reading without the mark, at
each look until the daemon accepts it. A
report of the same reading with a mark confirms it and replaces the stored mark; one without a
mark clears a stored mark and confirms nothing, and the next report confirms. These reports
keep the daemon's state and the Sessions page current on a best-effort basis; the input does
not depend on them, because the adapter reads the rollout itself before its first key. The
daemon keeps the mark for the context policy and returns it in no view.
A known group carries `source`, source timestamp `at`, last confirmation timestamp
`confirmed_at`, and its allowlisted value fields: model `id`; context `limit_tokens`,
`used_tokens`, `used_percent` (finite percentage in `[0, 100]`, when reported by the source),
`usage_available` when reported; activity `state`. Source time may be old while
confirmations remain fresh. Activity expires after 120,000 ms without confirmation; model
and context after 1,800,000 ms. Reads share the dashboard projection and a two-second budget
for provider reads. No native session ID, terminal target, wake metadata or credentials are
returned. An expired or retired peer name remains readable with unknown observations;
an unheld alias refuses with `alias_unheld`, an unknown name with `peer_not_found`.
After a daemon restart the memory-only reports are unknown until fresh reports or provider
reads arrive. Registration `active` means a current lease; it says nothing about busy/idle
activity. Message delivery and acknowledgement do not establish activity or inbox readership.

| Group | Sources |
| --- | --- |
| Model | `claude_statusline`; `codex_rollout` (the session's own rollout under `CODEX_HOME`) and `codex_mcp_meta` (`x-codex-turn-metadata.model` of a tool call); `agy_hook` (`modelName` of the Stop hook) and `agy_statusline` (`model.id` of the status-line input); `opencode_server` (`providerID/modelID` of the newest finished assistant message, see below); `dsh_projections` (`modelSelection.lastUsed` `provider/model` of a DeepSeek session's harness, see below); `grok_statusline` (`model.id` of the Grok status-line input) |
| Context | `claude_statusline` (`context_window_size`, `total_input_tokens`, and `used_percentage` as `used_percent` when present and valid in `[0, 100]`, which takes precedence for threshold checks while preserving the raw counts (#908); epoch: the transcript `session_id`); `codex_rollout` (`model_context_window`, `last_token_usage.input_tokens`; epoch: the rollout's thread); `agy_statusline` (`context_window.context_window_size`, `context_window.total_input_tokens`; epoch: the `conversation_id`); `opencode_server` (a launched OpenCode session's newest finished assistant message and its model's `limit.context`; epoch: the OpenCode session ID; see below); `dsh_projections` (a DeepSeek session's `contextPressure` and the usage event that it came from; epoch: the harness session ID; see below); `grok_statusline` (`context_window.context_window_size`, `context_window.context_tokens`; epoch: the Grok session ID) |
| Activity | `claude_registry` (the parent Claude process's registry record for this session, `entrypoint: cli`; `shell`, the prompt with a background shell task running, is idle); `codex_rollout` (task started and completed); `agy_hook` (idle at Stop), `agy_statusline` (`agent_state`: `idle`; `working` and `tool_use` are busy) and `mcp_call` (an agy tool call); `opencode_status` (`GET /session/status` on a launched OpenCode server, with its password, cached 5 seconds) |
| Terminal | `tmux_env`: the MCP server's `TMUX` and `TMUX_PANE`, and the pane's session name |
| Naming | `koinon_mcp`: the last terminal naming result and the published name it was computed for; no socket or pane required |

`opencode_server` is read by the daemon, every 15 seconds, from each active OpenCode session
that `koinon opencode` launched, on its own loopback server with the launch password: `GET
/session/{id}/message?limit=4` and `GET /config/providers`, each with a one-second timeout, an
exact 200, no redirect and at most 8 MiB. The reading is the assistant message with the newest
`time.completed` and a non-empty `finish`: `used_tokens` is the sum of its `tokens.input`,
`output`, `reasoning`, `cache.read` and `cache.write`, each a JSON integer from 0 to
2^53-1, and `tokens.total`, when present, must equal that sum. `limit_tokens` is the context
limit of the message's `providerID` and `modelID` in the provider list, and the source time is
`time.completed`. Without a finished assistant message there is no reading. A newest finished
message that cannot be read gives none either, never an older one, and a failed read confirms
nothing. The reading is current (#569) when the message that gave it is the page's newest
message by `time.created` (each message must have a creation time and none may tie it), a
fresh `GET /session/status` then shows that exact session idle (an omitted session counts
only after `GET /session/{id}` confirms it), and a second read of the messages gives the same
reading and newest message. A changed reading or a change of its proof is recorded at once, an
unchanged one once a minute; a failed read, one without a reading, or one that the store does
not take ends the stored proof at once and confirms nothing. Only these counts, IDs and times are decoded; the message parts that the server sends with them are not kept. The
session's own `tokens` are a sum over its turns, so they are not used. A direct `opencode` start
has no launch password, so it has no reading, and no cycle: the cycle adapter acts through the
same server (see "OpenCode cycle adapter").

`dsh_projections` is read by the daemon, every 15 seconds, from each active DeepSeek session
registered with its harness origin and credential file, through the wake's pinned loopback
origin and signed cookie: `POST /api/session/projections` and `POST /api/session/page`, which
start no agent. Each request has a one-second timeout, an exact 200 with an `ok` result that
echoes its `rpcId`, no redirect and at most 8 MiB; one reading reads at most 16 MiB and four
pages in five seconds. The projections give `asOfSeq`, `contextPressure.pressureTokens` (the
newest usage's `inputTokens` plus `cacheReadTokens` and `cacheWriteTokens`), `contextWindow` and
`modelSelection.lastUsed`. The pages, read back from `asOfSeq`, must be contiguous; each page is
checked whole, before any of its events counts, and is then scanned to the newest
`assistant/message` or `assistant/attempt` with a usage sample (the message's `usage`, or else
its stream's last `usage` chunk). That sample's prompt-side count
must equal `pressureTokens`, and no `request/context` or `model/selection` event may follow it,
because the harness keeps the pressure and the window as independent values. Then
`used_tokens` is `pressureTokens`, `limit_tokens` is `contextWindow`, and the source time is the
usage event's `time`, which an unrelated event, such as a title or a prompt, does not change.
`inputTokens` is required; an absent cache count is 0, and every count is a JSON integer from 0
to 2^53-1. Before the first usage there is no reading; any other mismatch or invalid field gives
none either, never an older one, and a failed read confirms nothing. The reading is current
(#569) when the DeepSeek cycle adapter's quiet-point check then passes (`POST
/api/session/list` and the same projections and pages: not running, no queued input, no open
question, the newest turn closed, no compaction running, in one stable read) and the
projections, read again, have the same `asOfSeq`; events after the closed turn that change none
of these, such as a title, do not end it. A changed reading or a change of its proof is recorded
at once, an unchanged one once a minute; a new usage event is a new reading even with the same
counts and time; a failed read, one without a reading, or one that the store does not take ends
the stored proof at once and confirms nothing. Only event types, seqs, times, usage counts and the model and context
fields are decoded; message text and other projections are not kept.
`projectedTokens` is the harness's estimate for its next request, so it is not used. A DeepSeek
session registered without a harness target has `no_source`. The cycle is under "DeepSeek cycle
adapter". The native source was read with DeepSeek Harness 0.2.0-rc.2.

One MCP server can serve several sessions, so its environment proves nothing about a session.
The daemon accepts a terminal only for a session registered with a verified launch ID or a
Claude session, whose server is the child of that Claude process; any other terminal report is
refused with `terminal_unverified`, and the view shows that reason.

For sessions registered with a verified launch record, `koinon mcp` names the terminal after
the session's published name (the participant address while held, else the peer name) after a
registration or renewal when that name changed or the previous result permits a retry.
Claude also requires its MCP server to be a child of its Claude process. `TMUX` and
`TMUX_PANE` only select the tmux server and a candidate
pane. The pane counts as the session's own only when its process is the session's host
process from the wake target (the Claude process, or the launched CLI) or an ancestor of it,
with no Claude Code, Codex, `agy`, OpenCode or Grok process between them (`pane_not_host`,
`nested_agent`). When another pane of the same tmux session holds an agent process, only this
pane is titled (`pane_titled`); otherwise the session is renamed by its ID (`renamed`), unless
it already has the name (`unchanged`) or another session has it (`name_taken`), and the name is
read back (`rename_unconfirmed`). `name_taken`, `rename_unconfirmed` and a tmux or process-table failure (`tmux_unreadable`,
`process_table_unreadable`, `panes_unknown`) changes nothing and is tried again at the next
renewal; the other results wait for the next change of the published name. Outside tmux,
`not_in_tmux` changes nothing. Every tmux call has a one-second timeout, and naming never
delays or fails a tool call.

A Claude background launch uses the pane of its `claude attach SHORT_JOB_ID` client instead
of the background host. The short ID is the first eight characters of its registered job ID.
Naming searches socket entries in `$TMUX_TMPDIR/tmux-<uid>`, else `/tmp/tmux-<uid>`, kept
unresolved, and the process trees of each server's panes. Exactly one matching client applies
the same ancestor and naming rules to its pane. No match reports `attach_pane_not_found`
and retries at the next renewal; multiple matches report `attach_pane_ambiguous`, rename
nothing and wait for a change of published name. Servers outside that directory are not searched.
Only an `attach` command with the job's short ID qualifies; option values and prompts do not.
If a pane's process tree cannot be completely checked within the scan bound, naming reports
`panes_unknown`, renames nothing and retries at the next renewal.

The independent `naming` observation carries `source: koinon_mcp`, `at`, allowlisted `naming`
result and `target` (the published name). It contains no socket or pane, so a session outside
tmux or a background job with no client can report its result. Older servers' `terminal.naming`
is still accepted but no longer displayed. Naming reports do not count as tool-call activity.
The daemon's last confirmation controls freshness (two minutes), and a report for a target
that is no longer the session's published name is unknown with `naming_outdated`.
The dashboard shows the result, target, source time and fixed reason text; `peers` and
`koinon peers` include optional `naming: {result, reason, target, at}` only for a fresh result
of an active session's current published name. An unverified session reports
`terminal_unverified` in the dashboard. Reports remain in memory and become unknown after
a restart. `koinon mcp` checks its
pulled sources every 5 seconds for the 8 sessions it registered last and reports a group when it
changed, or once a minute to confirm it. It reads metadata only: a rollout's first record must
name the session, at most 4 MiB are read per check, records longer than 1 MiB are discarded in
pieces across checks, and no conversation text is kept or sent.

`koinon hook claude-status [--command COMMAND]` is the Claude Code `statusLine` command. It runs
`COMMAND` through `/bin/sh -c` with the whole input, of which the hook itself reads at most
1 MiB, and returns its output and exit status, or
prints the model's display name without one, and reports the model and context of the input's
`session_id`. `koinon setup claude` makes it the `statusLine` entry, keeping the entry's other
fields and wrapping its previous command. The entry gets `"refreshInterval": 30`, so Claude Code
runs it at least every 30 seconds, also while the session is idle (#566,
CLAUDE-IDLE-566 in PDR 006, Decision 1; Claude Code 2.1.97 or later, not checked). A previous interval
that is a number from 1 to 30 stays as it was; no interval, a longer one or one that Claude Code
does not accept (below 1, or not a number) becomes 30. The saved previous entry keeps its own
interval or none. The previous entry is saved once, before the settings
change, in `claude-statusline.json` in the Go state root. `koinon setup claude --remove-status-line`
restores it while the entry is still Koinon's, and keeps an entry the user changed. Setup leaves
a wrapper that the user edited alone (`statusline_changed`), also when it runs an earlier Koinon
binary and after a removal that kept it; only a wrapper spelled as setup writes it, the hook
alone or around one quoted, non-empty `--command`, is set up again then, around that command.
Only the `statusLine` member changes; member order and the file mode are kept; a symbolic link, a
file not owned by the user, a file over 1 MiB or invalid JSON is refused, and a file that changes
while Koinon edits it is a `settings_conflict` that keeps the other change.

`koinon hook agy-status [--command COMMAND]` is the agy `statusLine` command, with the same
command handling; without a command it prints nothing. It reports for the input's
`conversation_id`, never its `session_id`, and an input with an empty `conversation_id`, as
before agy's first turn, gives no report. A report for a conversation that is not registered,
such as the new one after `/clear` before its first Koinon tool call, is refused. Counts that are
absent, null, not integers from 0 to 2^53-1, or a `context_window_size` that is not positive, are
unknown; Koinon makes no reading of its own, so after `/compact` the context is the last reading
until agy's next status-line input. `koinon setup agy` makes it the `statusLine` entry of the
Antigravity CLI settings file (`antigravity-cli/settings.json` beside the `--agy-config` root,
default `~/.gemini/antigravity-cli/settings.json`) with the same rules, saving the previous entry
in `agy-statusline.json` in the Go state root. If the CLI adds only `enabled: true` to the
wrapper, setup leaves the settings entry in place and records the live entry. The Linux
settings for Antigravity CLI 1.6.0 contained this marker alongside `hook agy-status` (#1101).
Without a previous entry setup writes
`"stack_with_default": true`, so agy keeps its own status line. `koinon setup agy
--remove-status-line` and the agy removal restore the previous entry while the wrapper still
matches, including when the CLI has added only `enabled: true`. The Claude and agy status lines
are set up and removed independently. The hook also reports `agent_state` as activity (`idle`; `working` and
`tool_use` as busy; any other state, such as `authenticating`, is unknown) and gives each
conversation to the agy cycle witness (see "agy cycle adapter").

`koinon hook grok-status [--command COMMAND]` is the Grok status-line command (#515), with the
same command handling: the wrapped command runs once with the whole input, and its output, exit
status and signal are returned unchanged; without a command it prints nothing and exits 0.
Koinon's own failures never change that result. The caller is `grok:` and the input's
`session_id`, which is the session's Grok MCP identity: Grok Build 1.0.50 gives `GROK_SESSION_ID`
to its MCP server but not to the status-line command. A `session_id` that is absent, null,
empty, not a string or not a session ID gives no report, and so does one that differs from a
`GROK_SESSION_ID` in the hook's environment. A report for a session that is not registered is
refused, as for the other status lines. Each input whose `session_id` passes these checks is
also given to the Grok cycle witness, with or without counts (see "Grok cycle adapter"). Only an
input of at most 64 KiB is decoded. The model is `model.id`. The context needs both
`context_window.context_tokens` (used) and `context_window.context_window_size` (the limit), as
integers from 0 to 2^53-1 with a positive limit; otherwise there is no context report, and the
last reading stands until it is stale. `used_percentage` and the cumulative `session_*` counts
are not used. The input has no time of its own, so the source time is the hook's. Grok sends
the input when its state changes (at start, during and at the end of a turn, after `/new` and
`/compact`), not while it is idle, unless the table's `refresh_interval` is set, so without it an idle
session's reading becomes stale after 30 minutes. `koinon setup
grok` makes `'BINARY' hook grok-status` the `command` of a `[ui.status_line]` table with
`type = "command"` in Grok's `config.toml` (`--grok-home`, else `$GROK_HOME`, else `~/.grok`).
Setup owns only the table's `type`, `command` and `refresh_interval` (#568,
GROK-IDLE-568 in PDR 006, Decision 1): `refresh_interval = 30` runs the status line every 30 seconds, also
while the session is idle, so the reading stays inside the trigger's clocks; an earlier integer
from 1 to 30 stays, and any other value or none becomes 30. That rule is Koinon's choice: Grok's
documentation gives no range and no first version for the key. Grok reads `config.toml` at
startup, so a running session gets the interval when Grok starts again. Setup edits those lines as text, parses the file
before and after, and refuses an edit whose meaning differs anywhere else; other keys, tables,
comments and the table's other options stay as they were. An owned
line keeps its key spelling, its spacing and its comment; only its value changes. The text
editor supports a plain `[ui.status_line]` table only: invalid TOML is `settings_invalid`, and an
inline table, a dotted key, an owned value that is a multiline string, a `type` or `command`
that is not a string, a `refresh_interval` that is an array or a table, or another shape it cannot
prove is `settings_unusual`; the file is not changed. The previous `type`, `command` and
`refresh_interval` (or their absence), their values as spelled, and whether setup added the
table, are saved
once in `grok-statusline.json` in the Go state root, with the file's path. `koinon setup grok
--remove-status-line` and the Grok removal restore them in that file while it still holds the
exact wrapper, and remove the table only when setup added it and no other key is in it. A
saved spelling is used only when it is a TOML spelling of the saved value; otherwise the value
is written as a basic string, or as a plain integer, float or boolean. A `refresh_interval`
that JSON cannot hold, `nan`, `inf`, `-inf` or a date or time, is not an integer from 1 to 30,
so setup writes 30; the record keeps it as its TOML token, and removal restores it as spelled.
A record saved before
`refresh_interval` was owned has none in its wrapper: setup and removal compare only its `type`
and `command`, and the interval that the file has at that time, as spelled, or its absence,
becomes the one that removal restores. After that, an edit of only the interval is also an
edited wrapper. A
wrapper that the user edited is left alone (`statusline_changed`), also when it runs an earlier
Koinon binary and after a removal that kept it, with the Claude Code rule. Setup
for another `config.toml` while one is set up reports `changed` (`statusline_other_file`). A
missing Grok home is skipped (`grok_config_missing`).

`koinon doctor --json` reports configured Claude, Antigravity and Grok status-line
findings in `status_lines` (#1102, PDR 006 Decision 1). Each entry has `family`, `code`, `path` and `step`.
`statusline_changed` reports a wrapper that differs from the saved entry or a disabled Antigravity
wrapper. `statusline_unverified` reports an active or pending record whose hook cannot be
verified, such as a missing entry, a replacement command, unreadable settings or unfinished
setup. Doctor reads the settings path saved in the record and uses the family's configured path
for an older record without a path. Doctor can read through a settings symlink to a regular file. A missing
file, absent record or declined record is skipped. Antigravity
checks accept an omitted `enabled` field and boolean `true` equally. Legacy Grok records compare
the fields they originally owned. Doctor leaves settings and records unchanged. Any finding sets
`ok` to false and produces a nonzero exit in text and JSON modes. The JSON field is omitted
when there are no findings.

`koinon setup FAMILY` also reports, in `permissions`, the family's recommended permission
rules of docs/PERMISSIONS.md: `family`, `settings_file`, `outcome` and, by outcome, `missing`,
`added`, `different`, `reason` or `note`. `outcome` is `present`, `missing`, `added`,
`different` (the file sets a rule's key to another value and is kept), `unreadable` or
`manual` (DeepSeek). Only a yes at a terminal adds rules, with the same refusals as the
status line. When both Codex files need rules, `additional_settings_file` names the command
rules file alongside `settings_file` for MCP configuration. The prompt names both files.
If the user accepts and both writes succeed, `changed` lists both files.
When only command rules are missing or added, `settings_file` names `rules/koinon.rules`.
An explicit Codex MCP mode keeps `outcome: "different"` and `settings_file` for
`config.toml`. The command rules can still appear independently in `missing` or `added`,
with their file in `additional_settings_file`. If the MCP rule was added and the command
rules write failed, the report is `added` with a `reason` and lists the `config.toml`
change in `changed`.
A Codex command rule file error sets `command_rule_note` to the diagnostic and that
file’s path. It leaves the MCP setting outcome available and offers only the rules that
can be read. Claude, Antigravity, Codex, OpenCode and Grok can report `project_check_source` for the
discovered facts file and `project_check_note` for a lookup, read or validation failure.
Antigravity also uses `project_check_note` when the focused Go check rule is unavailable in
the current worktree. Missing Git, a missing worktree or a missing facts file gives no note.
Status-line removal skips the lookup. For Grok and OpenCode, missing check rules are reported
in `missing` and added in `added` (PDR 003, Decision 4). Non-terminal setup and the corresponding
`agents` entry for `koinon install --agent agy` report proposed rules without adding them. `koinon install`
at a terminal also reports `review`, one entry per family with
`family`, `cli` and `configured` before its questions, `status_line` for a configured Claude,
agy or Grok family (`current`, `needed`, `declined`, `changed` or `skipped`; when it cannot be
read, `status_line_error` says why), `survey` for a configured Claude or agy family
(`opt_out_set` or `opt_out_needed`; when it cannot be read, `survey_error` says why; #1011),
and `permissions` for each family that is set up. A family whose `status_line` is `needed` and
that the install does not set up gets its status line set up, and an `agents` entry with
`status_line` and `changed` (#631); likewise, a configured Claude or agy family whose
official feedback survey opt-out is `opt_out_needed` gets only that opt-out completed without
changing a declined status line (#1011). For a family that got the permission question, its `review` and `agents` entries
report `permissions` after the question, as `koinon setup` does, and a yes also lists the rules
in its `agents` entry's `changed`.

### Import of Python-era state

Schema 8 adds the `imports` table. Each Python-era source that a database imported has one row
there, with these columns:

- `source`: the database path;
- `kind`: `inbox` or `memory`;
- `digest`: the SHA-256 of the mapped rows;
- `cutoff`: the head sequence and counters at capture;
- `counts`;
- `at`: the import time.

`koinon import` and `koinon upgrade --from-python` write the records of each source in the
representation below. They read every source back in that representation before the record
commits. A source with a recorded digest is skipped. A different digest is `source_changed`.
A row that collides with an imported row is `source_conflict`. A read-back mismatch is
`verify_failed`, and a database or memory ceiling is `capacity`. The capture, the staging and
the recovery rules are in [the installation guide](docs/INSTALL.md#import).

**Inbox.** An inbox becomes a session and its messages.

- **The session.** Its family is the Python agent (`codex` or `deepseek`) and its ID is the
  thread or session ID. A legacy single-thread inbox is the Codex thread that its notifier
  checkpoint names. The session imports expired, with no repository, directory or wake target.
  Its times are the newest message time, so a capture of the same source maps to the same rows.
  Its next registration with the same family and ID gets the same inbox.
- **The peer name.** The Python peer name is kept. When two sources hold one name, the first
  source by path keeps it, and the other session gets a new name at registration (`renamed`).
- **The sequences.** `last_seq` is the inbox's AUTOINCREMENT head, and `acked_through` is its
  `ack_through`. A Python acknowledgement deleted the rows it covered, so an imported inbox
  holds only unacknowledged messages. It can have gaps where Python held control frames or
  memory pointers. Each message keeps its `seq`.
- **The body.** The body is `frame.message.content`, unchanged. When the content is a sender
  envelope whose fields rebuild it exactly, the envelope's `from` and `from-name` give the
  sender. Otherwise the sender is the frame's `from`.
- **The sender family.** It is `legacy`: a Python-era sender is identified only by what it
  asserted, and no session has that family.
- **Times.** `created_at` is `received` in milliseconds.
- **The delivery state.** It is `notified` when the delivery ledger recorded a delivered notice,
  or when the notifier checkpoint covers the sequence. It is `uncertain` when the outcome was
  unknown, and `waiting` otherwise. An unacknowledged `waiting` message is woken after its
  session registers again.

**Memory store.** A store becomes the memory and work rows of its repository, keyed by its
Python `store_id`.

- **The store row.** `head`, `floor`, `store_id`, `work_id_counter` and `claim_generation` keep
  their source values in `memory_stores` (`work_counter` and `claim_counter`). They are never
  rebuilt from the kept records.
- **Entries.** Entries keep every column. `writer_family` is `legacy`, and `writer_name` is the
  reported `author`, otherwise the consumer. A missing consumer becomes the empty string.
- **Snapshots.** A pending snapshot's `acked = NULL` becomes `acked = 0`. Its consumer continues
  and acknowledges it as before.
- **Replays.** A note replay key `repository NUL consumer NUL key` is split into its columns. A
  work replay key is a digest of the repository, the consumer and the key, so it is kept with an
  empty consumer. Both get the fingerprint scheme `py1`. They hold their place in the
  idempotency window until their deadline, and no Go request matches them.
- **Work.** Work items, scope revisions, claim bundles, resources and events map column for
  column. Leases and consumer strings are unchanged.

**Not imported.** The report counts these by kind as skipped:

- control frames and memory pointers;
- the notifier journal, migration and health records;
- the delivery ledger's internals;
- memory bindings;
- alias leases, which registration creates again;
- the full-text index;
- supervisor and service records, locks and sockets.

## Claude socket compatibility

The peer transport below was observed in Claude Code 2.1.267 on Linux and 2.1.268 on macOS.
This document summarizes interoperability behavior; it includes no vendor source code, tokens,
session transcripts, or machine identifiers.

The Claude wake adapter uses the same-user socket protocol below. This is a provider
transport, not a second Koinon coordination service. Socket paths remain literal so that
registry key filenames continue to match their unresolved paths.

## Claude socket framing

```json
{
  "msgV": 1,
  "msg_id": "12345678-1234-4123-8123-123456789abc",
  "type": "user",
  "priority": "next",
  "from": "uds:/tmp/cc-socks/12345.sock",
  "message": {"role": "user", "content": "Hello"}
}
```

The content is nonempty text. Priorities are `now`, `next`, and `later`. `msg_id` correlates notices; connection completion alone is not an application acknowledgement. An optional `session_id` refers to the recipient's session, so the wake adapter omits it.

### Sender envelope

A Claude receiver shows a sender name only from an envelope inside `content`, and the sending
session writes that envelope itself; the frame's `from` field is not shown. Observed in Claude
Code 2.1.283, the envelope is:

```text
<cross-session-message from="uds:/tmp/cc-socks/12345.sock" from-name="codex-sample-86">
BODY
</cross-session-message>
```

The Go Claude wake adapter builds an envelope with `from-name="koinon"` around its
content-free notice. `from` names the daemon's private reply listener; it accepts no
commands. The outer frame carries `type: "user"`, `priority: "next"` and a fresh `msg_id`.
Those are Claude protocol fields. The notice identifies only
the native inbox and sequence range. No message body or memory content is transmitted.
The receiving socket's UID/PID is verified against the selected native Claude session.
The adapter wakes only the registry entry of the session's `claude_pid` with entrypoint `cli`.
Its `sessionId` must be the registered session's, or, after `/clear` started a new transcript
in the same process (the Koinon session continues, as the MCP server keeps its first session
ID), the process must still be the session's recorded host: the host record names that PID
and the process has the start time that the daemon read at registration. A reused process
ID, another PID, a session without a host record, or a missing or malformed entry returns
`claude_identity_mismatch` or `claude_target_unavailable`.
Sender-provided envelope labels alone are not authentication or permission. See
`internal/core/wake_providers.go` and its synthetic receiver tests for the maintained wire contract.


### Claude observations after a transcript clear

Claude can keep its MCP process and first environment session ID across `/clear`, while the
native registry and status-line input use a new transcript ID. The MCP activity reader accepts
that changed ID only while the parent retains the process start value pinned at the first
Claude initialization. A reused PID or unreadable changed-ID proof reports no activity.

When a Claude status-line hook's direct observation names an unregistered transcript, it can
retry with `claude_reporter: {pid, start}` from its own live process. Only `claude_statusline`
model/context reports accept that optional evidence. The daemon reads actual process ancestry,
requires one active Claude host with its recorded start value, and stops at a foreign or
unregistered nested agent. An ambiguous host or a known caller from another session is refused
with `observation_host_unverified`. The reporter is rechecked before accepting the report.

This resolves observation values to the existing session only. It creates no registration and
moves no participant, claim or cursor. Reporter evidence is transient and is excluded from
peer status, dashboard values, stored observations and logs. Hook output and the user's status-
line command's exit result are unchanged. These observations remain subject to the existing
source validation and freshness windows.


### Remote control v2 browser contracts

See PDR 010 and ADR 002. Remote cookies authenticate only their configured origin,
for a fixed 48 hours from original authentication, with durable hashed records.
Local/API sessions keep their existing policy. Ordinary listener shutdown preserves
remote credentials; password/origin change, disable and explicit revocation do not.

Authenticated, origin-checked browser routes (all POSTs also require current CSRF):

- `GET /dashboard/session`: JSON `csrf`, nonsecret `session_id`, `expires_at` and
  `server_time` (Unix milliseconds). Loading it refreshes the browser's host-time
  anchor without extending expiry or submitting a form.
- `GET /dashboard/remote/devices`: JSON `devices`, `current`, `csrf`. Each device has
  `id`, `label`, `created_at`, `last_observed`, `expires_at`, `this_browser`.
- `POST /dashboard/remote/devices`: form `action=rename|revoke|revoke-all`, `id`
  for one device and `label` for rename (1 to 80 characters, one line). Success follows
  durable commit. A wrong form answers 400, and an unknown, revoked or expired device ID
  answers 404 `remote_device_not_found`. Storage failure answers 503 with an
  incomplete-revocation error and immediately denies memory access; the daemon retries the
  saved revocation at each status read while it runs, so forget the device again after a
  restart that came before the retry. `revoke-all` also cancels outstanding sign-in
  tickets; one device's revoke keeps them.
- `GET /dashboard/attention`: one source snapshot of waiting decisions, browser
  unread cursors, observed problems, up to 20 active warn/paused fix loops across repositories (when `fix_loop_repo` and `fix_loop_key` query parameters name an active item outside the top 20, that item is placed first within the 20-item cap), and the newest 20 unexpired receipts of this origin. `POST /dashboard/actions/attention-read`
  with `direct` and `room` source heads advances only this browser's read cursors.
- Receipt-supported remote `send`, `room-post` and decision verdict forms accept
  `operation_id` (16–128 alphanumeric/underscore/hyphen characters) and
  `operation_created_at` (original host-time Unix milliseconds). Browser code
  derives it from the rendered host timestamp and monotonic elapsed time, retains
  it unchanged with the ID across retries, and does not use the phone wall clock.
  The host allows up to one minute of future tolerance on this original timestamp;
  this freshness bound prevents a reclaimed ID from acquiring a far-future retry
  window. An absent ID whose original timestamp is seven days old is refused.
  A retained receipt is checked first, so its full window remains available.
  The host stamps receipt creation at first acceptance and retains it for seven
  days from that host time. An expired receipt can remain as an invisible
  tombstone for the future-tolerance remainder, so reclamation cannot make the
  same unchanged ID fresh. Legacy browser pending metadata without the original
  host timestamp stays unknown and requires explicit target inspection/dismissal;
  recovery never silently replaces its ID or timestamp. The host-wide ID namespace
  survives reauthentication; content digest/type/target/origin mismatch conflicts.
  Mutation and accepted receipt, or a supported revision-conflict receipt, commit
  together. Forms without these fields retain ordinary action behavior.
- `GET /dashboard/receipts?id=ID`: authenticated JSON `found`, `authoritative`,
  `server_time`, optional `receipt` or `expired`. Lookup requires the same remote
  origin; another origin's receipt answers 409. Receipt fields include `id`, attribution
  `session_id`, `origin`, `type`, `target`, digest, fixed seven-day
  `created_at`/`expires_at`, `state`, `code`, opaque `result_target` and the optional
  original `result`. Acceptance is distinct from message delivery/acknowledgement.

`X-Koinon-Auth-Reason` on rejected authenticated reads identifies available
`session_expired`, `device_revoked`, `password_changed`, `remote_disabled`,
`origin_changed` or `unknown_credential` evidence; a logout ends the session with
`device_revoked`, and a cleared maintainer secret with `password_changed`. Missing
historical state stays unknown. Public sign-in copy remains generic. Receipts and pending IDs never
authorize a write, bypass CSRF or permit automatic retries. Remote `/v1/` remains
unavailable. Private diagnostics exclude raw credentials and message bodies.

## Push monitors (`#892`)

- `POST /v1/monitor`: authenticated session request `{caller, action, kind, repo?, pr?, members?, kinds?, member_kinds?}`,
  exposed through the `monitor` MCP tool and the `koinon monitor` CLI (`koinon monitor team
  start [--kinds K,...] [--member-kinds MEMBER=K,...] [MEMBER ...] --as FAMILY:ID`, `koinon monitor team stop --as FAMILY:ID`, `koinon monitor pr start [--kinds K,...] OWNER/REPO N --as FAMILY:ID`, `koinon monitor pr stop OWNER/REPO N --as FAMILY:ID`,
  `koinon monitor list --as FAMILY:ID`, `koinon monitor reset --as FAMILY:ID`).
  `action` is `"start"`, `"stop"`, `"list"`, or `"reset"`. `kind` is `"team"` (subscribes the calling
  session to team alerts over proven panes, with Claude hook-first and pane
  fallback; multiple sessions in the same repository may each subscribe) or `"pr"` (subscribes to host-side GitHub PR state, head, and aggregate CI check
  transitions for `OWNER/REPO` and `pr`, excluding GitHub lazy mergeability). `members` is
  accepted only on `team` `start`. Any other use, including `list`, `stop`, `reset`, and
  `pr` start, is an invalid request. Each entry is a peer name or a participant address of
  one active session on this computer (including other repositories, #987), or a known
  participant address that no active session holds (so it follows the next holder after a restart).
  No match is `unknown_member`. More than
  one match is `ambiguous_member`. A repeated name, an empty name, a name longer than 256
  bytes, a C0 control, or DEL is an invalid request. Surrounding whitespace is removed
  before that check. `kinds` is accepted only on `start` (for `team`: `permission_prompt`,
  `limit_or_model_dialog`, `unsent_input`, `unchanged_output`, `member_idle`,
  `context_limit`, `fix_loop_warn`, `pr_fix_loop`; for `pr`: `pr_state`, `pr_checks`, `pr_checks_settled`, `pr_error`); unknown or
  duplicate values are refused as invalid, and omitting `kinds` subscribes to the default alert
  types for that monitor (`pr_state`, `pr_checks`, `pr_error` for `pr`; `pr_checks_settled` is
  opt-in and emits at most one wake per head on the first failing/errored check and one wake when
  all checks settle with at least one check run (including on the first poll if already failing or
  settled, and re-arming the settled wake if additional or re-run check runs appear on the same
  head; #987, #1038, PDR 002 Decision 5). Optional `member_kinds` (accepted only on `team` `start`;
  JSON object mapping each member name/address to a non-empty array of valid team kinds, e.g.
  `{"member": ["permission_prompt"]}`; CLI `--member-kinds MEMBER=K,...`, repeatable) overrides
  `kinds` for specific members in the subscription's resolved roster (unknown, out-of-roster,
  duplicate, or empty-kind entries are refused; #1014). A repeated `start` replaces the stored
  `members`, `kinds`, and `member_kinds` and returns `team_kinds`, `team_member_kinds`, and
  per-PR `kinds` when filtered. On restore after a
  downgrade between releases that understand `kinds`, unknown saved kinds are dropped while
  keeping the subscription (dropping the entry only if all saved kinds were unknown; for
  `member_kinds`, if all saved kinds for a member are unknown, that member is dropped from the
  restored roster rather than silently re-enabling excluded alerts); releases
  from before #987 ignore `kinds` and rewrite the row without it, and releases from #987 up to
  #1014 ignore `member_kinds` and rewrite the row without it. The subscription stores the session that held a peer name at start, as
  `member_keys` (`family/id`) beside `members`. An empty key means the entry is a participant
  address. A later session that receives a stored peer name is not watched; start again for
  that session. A stored participant address follows the session that holds the address.
  A saved row that lists names and has no
  `member_keys` still matches those names until the next start. With no members, the stored list is the active sessions that
  share the caller's launch ID. A session that holds a participant address is stored as that address. A session with no address is stored as its peer name and the session key from start. An empty launch ID stores an empty list. A session in the maintainer family is not a member. Naming it returns `unknown_member`. A saved row with
  no `members` field is an older row: restore fills that subscriber's launch cohort and
  rewrites the row. When that session cannot be read, restore drops that entry and keeps the other
  subscriptions. A cancelled call or a busy database leaves the row for the next restore. Every monitor
  result includes `team_members`, the stored names for that caller. `member_idle`,
  `context_limit`, permission prompts, usage-limit dialogs, unsent input, and unchanged busy output go only to
  subscribers that stored the member and selected that alert kind. An empty stored list sends none of those.
  `fix_loop_warn` (round 2) and `pr_fix_loop` (crossing round 3; round 4+ within the same pause episode does
  not re-alert) are repository-scoped: they go to every active `team` subscriber in the item's repository that
  selected the alert kind (regardless of stored `members`), quote the agent-supplied `item_key` and `source`,
  commit the inbox row and per-subscriber `settings` entry `fix_loop.alerted.v1` (keyed by
  `(subscriber, repository, item_key, kind, first_review_at)`) atomically in one transaction, and retry failed
  deliveries on the 30-second monitor tick without duplicating delivered subscribers across partial failures or
  daemon restarts (#1043, #1070; PDR 002, Decision 5).
  `member_idle` is sent at most once per member for each subscriber in five minutes. The inbox row and that
  bound commit in one transaction, and the bound is restored with the subscription row,
  including after a subscription prune. A failed bound write stores neither. A permission
  prompt goes only to a subscriber that stored the member and selected `permission_prompt` (PDR 002, Decision 5). `reset` takes no kind, repository, PR, members, kinds, or member_kinds. It
  replaces only an unreadable `monitor.subscriptions.v1` row with `{}` and records
  `monitor_subscriptions_reset`. A missing or readable row is refused with
  `monitor_row_not_unreadable` and left unchanged. Start and stop still refuse to replace an
  unreadable row. PR
  subscriptions are capped daemon-wide at 10 distinct `(repository, PR)` targets shared
  across active subscribers and unfinished managed-cycle requesters whose subscriptions are
  retained until pickup or cycle end (one GitHub fetch per active target per tick, with idempotent starts) to protect
  the user's shared GitHub API quota (refused with `pr_monitor_limit` when full). Starting a `"team"` monitor requires a session registered in
  a repository (refused with `no_repository` otherwise). Subscriptions are persisted in
  the daemon store. Restore on daemon start is best effort and does not refuse startup.
  A readable row is reconciled for active sessions and unfinished managed-cycle requesters
  (retained without polling or delivering alerts while retired) even when the prune write
  fails, and that write leaves the row unchanged. An unreadable row leaves memory empty,
  is not replaced by a later subscription write, and does not fail registration or
  session deletion. While a managed context cycle is unfinished, a retired requester's
  matching-token subscriptions are retained (with no alerts polled or delivered to the
  retired session); active `team` (same repository) and `pr` subscriptions and `member_idle`
  bounds carry over to the proven successor during managed `ContextCyclePickup` without
  clobbering subscriptions the successor already started (#1015). Otherwise, including when
  a cycle ends without pickup, subscriptions end when the session expires or retires.
- `POST /v1/monitor/event`: hook/client event `{family, session_id, kind, excerpt, event_id?}`
  for `permission_prompt` or `limit_or_model_dialog`. Native Notification monitor events
  include an optional per-invocation `event_id` (allowing distinct native events to
  distinguish identical Claude prompts between polls) and carry fixed kind text in `excerpt`;
  legacy hook excerpts remain accepted and private. Feeds the same in-memory deduplication
  table as the host-side pane-watcher fallback. After Claude `/clear`, a hook with an
  unregistered session ID can retry with `claude_reporter: {pid, start}`. The daemon verifies
  native process ancestry and routes the alert through the existing host session without
  changing its registration.
- Alert messages are inserted into the subscriber's inbox with `sender_family: "koinon"` and
  `system_kind: "pane_alert"`, reusing the content-free wake pipeline. Usage-limit and composer
  notices carry fixed text identifying the member and pane without pane excerpts or deduplication
  digests in the inbox. `permission_prompt` notices emit once when a prompt opens (digested in
  memory on the normalized dialog text with volatile timer lines stripped), suppress duplicates
  while the same prompt stays open, send at most one reminder every 5 minutes, and carry fixed text
  `"Check the member's live permission prompt."` (no pane excerpts or hook excerpts enter the inbox;
  #1014). PR notices use a PR-specific header
  and fixed aggregate check statuses (check names stay out of inbox notices). Alert kinds:
  `permission_prompt`, `limit_or_model_dialog`, `unsent_input`, `unchanged_output`, `member_idle`,
  `context_limit`, `fix_loop_warn`, `pr_fix_loop`, `pr_state`, `pr_checks`, `pr_checks_settled` (opt-in terminal-only check wakes:
  first failing/errored check per head and each settled check-run set, including on the first poll
  if already failing or settled; #1038), and `pr_error` (one
  deduplicated notice per PR fetch failure streak, re-armed after a successful fetch).

## Fix-loop tracking (#1043)

- `POST /v1/fix-loop/record`, `POST /v1/fix-loop/status`, and maintainer-authenticated
  `POST /v1/maintainer/fix-loop-release` (read-only MCP tool `fix_loop` for `status`, CLI
  `koinon fix-loop record|status`; schema 44: `review_outcomes` and `fix_loop_state`; `#1043`,
  WDR 003 Decision 6): record structured review outcomes (`repository` <= 512 bytes, canonicalized
  to the absolute git-common-dir path when on disk, or derived from the calling session when
  omitted; non-empty single-line `item_key` <= 256 bytes and `source` <= 128 bytes without
  whitespace or control/format characters, 40-hex `head_sha`, `verdict` in
  `pass|reject|pending|infra_error`, optional `severity` in `high|medium|low|unknown`, `summary`
  truncated to 512 bytes, `touched_files` bounded to 32 paths <= 256 bytes and 4096 bytes encoded
  without rejecting oversize lists; `POST /v1/fix-loop/record` rejects `pr_merged` and `pr_closed`
  with `400` so terminal PR clears stay internal to the daemon PR monitor), inspect streak state
  (`ok`, `warn` at round 2, `paused` at round 3+) and recent outcomes (listing at most 50 active
  items when `item_key` is omitted; when `repository` is omitted and a calling session has a
  registered repository, `status` scopes to that repository; sessions without a repository fall
  back to the active list), or explicitly release an existing item via `POST /v1/maintainer/fix-loop-release`
  with a maintainer session token and an optional `reason` <= 512 bytes without control/format
  characters (defaulting to `"maintainer release"` when empty; `409` `maintainer_token_expired` without a valid maintainer token; `404` `session_not_found` when no row exists; `400` on invalid
  input; retains `blocked_heads_json` so same-head reruns do not re-count; records the maintainer
  origin in `resolved_by` and commits an accepted `fix-loop-release` audit entry atomically; the
  dashboard also exposes `POST /dashboard/actions/fix-loop-release` under the standard Origin/CSRF
  and authenticated dashboard session guard, targeting exact `(repository, item_key)` with optional
  `reason`, atomic `fix-loop-release` audit, dashboard maintainer attribution, and retained
  `blocked_heads_json`, paired with compact Fix Loop badges on `/dashboard/attention` (up to 20
  active items across repos) and `/dashboard/teams` (repository-scoped counts and detail lists,
  #1070 PR 2b)). Only a blocking `reject`
  (`high`, `medium`, `unknown`, or unspecified severity) on an unblocked 40-hex head increments
  `streak`; same-head reruns, `low`-only rejects, `pending`, and `infra_error` do not increment
  `streak`. A `pass` clears an active streak (retaining `blocked_heads_json` so same-head reruns do
  not re-count) on an unpaused item (`state != "paused"`, `streak < 3`) via an internal terminal
  `pr_merged` clear or an unblocked-head pass when the source
  matches `last_source`, or has no `:` sub-lens suffix and matches `last_source`'s aggregate family
  prefix or `review_passed` (recording the caller's peer name when a registered session is
  supplied); neither non-terminal passes nor daemon `pr_merged` clears ever lift a `paused` item
  (`streak >= 3`, which requires maintainer-authenticated `POST /v1/maintainer/fix-loop-release` or
  authenticated dashboard `POST /dashboard/actions/fix-loop-release`),
  `pr_closed` is reserved/rejected externally and never emitted by the daemon,
  and sibling `family:lens` passes and unrelated-source passes are recorded without clearing.
  Daemon PR monitor terminal clears trigger only on unpaused items (`streak < 3`) for `pr_merged` into the repository's default
  branch (`base.ref == base.repo.default_branch`) or a GitHub-protected base branch
  (`repos/{OWNER}/{REPO}/branches/{base.ref}` reports `protected: true`, failing closed on lookup
  error; local `origin` and GitHub `protected` are zero-config workflow heuristics for unpaused streaks;
  unmerged `pr_closed` and merges into unprotected non-default branches do not
  auto-clear). They match active unpaused `fix_loop_state` rows only in canonical local
  repositories whose `remote.origin.url` parses to `OWNER/REPO`, matching `pr:OWNER/REPO#N` or
  `#N` for any PR and bare `head.ref` only for same-repo PRs (`head.repo.full_name` equals
  `OWNER/REPO`, never fork or deleted-fork PRs), requiring `merged_at >= first_review_at` (so
  historical merged PRs cannot clear a newer episode) and `last_blocked_head` equal to or an
  ancestor of `head.sha` (keeping the streak when proof is unavailable), revalidating
  `state != "paused"` and `(last_blocked_head, first_review_at)` inside the same write transaction
  as the clear and atomic `fix-loop-terminal-clear` audit entry, and retrying transient clear failures in memory (up to 64 queued entries and 10 retry attempts per entry, evicting the oldest at saturation) on the
  30-second monitor tick (#1070). If a blocking `reject` subsequently arrives for the same
  head that just cleared the streak via a non-terminal `pass`, the streak restores to
  `prior_streak + 1` so parallel lens completion order cannot reset a rotating loop. `review_outcomes` keeps at most the latest
  32 rows per `(repository, item_key)`, `blocked_heads_json` keeps at most 64 heads, and
  `fix_loop_state` keeps at most 256 items globally (evicting oldest `streak=0` cleared items first,
  then oldest unpaused active items at saturation, never evicting `paused` items, and refusing a
  new item with `409` `fix_loop_full` when all 256 slots are `paused`).
