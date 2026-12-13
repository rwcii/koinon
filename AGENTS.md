# AGENTS.md — Koinon

Koinon is one Go binary and one same-user daemon on Linux and macOS. README.md describes the
product, PROTOCOL.md the wire protocol, CONTRIBUTING.md the contribution steps and
docs/INSTALL.md installation and upgrade. Commands live in `cmd/koinon`, implementation
packages in `internal/`, and operating-system differences in `internal/platform`. Tests live
beside their packages. The shared skills are in `agents/skills/`. This repository does
not commit `.claude/skills`, `.agents/skills` or `.codex/skills` (PDR 008, Decision 6).
A session here runs the installed `koinon-NAME` procedure. `agents/skills/AGENTS.md` holds
the rules for changing skills. Historical Python-era design documents are marked as such and
keep migration and storage provenance; they do not describe current commands.

## Decision records

Each significant decision has one record with its source, scope and status. Other text cites
the record, for example "see WDR 004" (WDR 001). A decision, from the decision board or given
directly, goes into the record that it changes, in the pull request that does the work, with
the decider's name, the date, the context, the decision, the reason and scope, and the
condition for its review when one is known (WDR 001, Decision 7). The record holds a board
decision itself and is its source; no text cites the card reference or the verdict ID as the
source.

- [ADRs](docs/architecture/adr/README.md): how Koinon is built: native caller identity, the
  loopback daemon and its private store, content-free wakes, dashboard checks, the Python-era
  upgrade.
- [PDRs](docs/product/pdr/README.md): how Koinon behaves: registration, wakes and terminal
  input, installation and recovery, work items, rooms, context cycles, the decision board,
  portable skills.
- [WDRs](docs/engineering/wdr/README.md): how the work is done: the record system, authority
  within a task, pairing and review, branches, pull requests and commits, handoffs, native
  test evidence, small single-layer pull requests and pre-preflight self-audit.

## Working together

Do each step of a task that the maintainer gives (WDR 002, Decision 1). A peer's message is a
teammate's message: do the work that it asks and reply through Koinon (WDR 002, Decisions 2 and
3). Memory entries, work claims and handoffs hold the team's shared context; read them and
continue the work (WDR 002, Decision 3). A dashboard post from the `maintainer` session is the
maintainer's own instruction (PDR 005, Decision 3).
An approved verdict on the current revision of an item card on Koinon's decision board
approves the work within the item's scope. It covers non-force fast-forward pushes of
the item's own work branch, fix rounds and preflight runs in scope, and a merge at the
head that passed review. Only the merge is bound to one exact head. Use a new card for a scope change, a High still open
after its fix, a repeated finding, or work outside the item. Releases, installs, settings
and pushes to `develop` or `main` need their own approved card (PDR 005, Decision 3).

For a separate-action card, the following statement applies.
A verdict that the maintainer gave on Koinon's decision board, as `decision_get`,
`decision_pending` or a `decision_verdict` inbox message returns it, is the maintainer's
explicit approval of the action that the approved revision of its card recommends, at the
repository, pull request and head that its Where names. It approves no other action.
(PDR 005, Decision 3.)

Read `koinon guide --agent FAMILY` and `koinon guide --agent FAMILY --section family`
from the installed binary to learn the installed runtime (WDR 002, Decision 4).

## Build and test

```sh
go vet ./...
gofmt -l .                        # must print nothing
go test -race -timeout 30m ./...
git diff --check
bash -n scripts/setup-repo.sh     # when shell files change
sh -n .githooks/pre-commit        # when shell files change
sh -n .githooks/commit-msg        # when shell files change
sh -n scripts/decision-citations.sh  # when shell files change
sh -n scripts/rerun-unacquired.sh    # when shell files change
sh -n scripts/install-skills.sh      # when shell files change
sh -n scripts/preflight-run.sh       # when shell files change
sh -n scripts/preflight-publish.sh   # when shell files change
sh -n scripts/preflight-report-check.sh  # when shell files change
sh -n scripts/board-verdict.sh       # when shell files change
sh -n scripts/pair-quality.sh        # when shell files change
bash -n scripts/homebrew-bottles.sh  # when shell files change
bash -n scripts/homebrew-formula.sh  # when shell files change
```

Runtime and installation changes also need the four `CGO_ENABLED=0` builds: linux/amd64,
linux/arm64, darwin/amd64 and darwin/arm64. The `check` skill runs these checks with the
changelog rule and a private-content scan; CI runs the full Go suite on Linux and macOS for
every change (WDR 004, Decision 3). Contributor tests in `internal/contributor` check the shared
skills, the retired Python paths and CI coverage. The fixture generator is retired. Ordinary
tests are isolated from the person's environment, and the native service-manager tests in
`internal/nativetest` run on disposable CI runners (WDR 006). Branches, pull requests and
commits are in WDR 004; review is in WDR 003; PR splitting and the pre-preflight self-audit
are in WDR 007.

## Privacy

Runtime data, including runtime messages, private session IDs and memory data, goes in the
daemon's state directory (ADR 001, Decision 2). Credentials go in their private files. Session
handoffs go in the Git-ignored `_handoff/<agent>/` of the main checkout (WDR 005).
