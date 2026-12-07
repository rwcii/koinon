# Repository facts — check

## Version
1
## Skill
check
## Sources
- AGENTS.md
- CONTRIBUTING.md
- .github/workflows/tests.yml
- .github/workflows/native-go-lifecycle.yml
- docs/engineering/wdr/001-decision-records-govern-constraints.md

## Base branch
origin/develop
## Required checks
go vet ./...
gofmt -l .
go test -race -timeout 30m ./...
git diff --check origin/develop...HEAD
git diff --check
`gofmt -l .` prints nothing for a formatted tree. Scan added lines and read the final diff for private content, and inspect
each matching path or address. Confirm visible changes have an Unreleased CHANGELOG.md entry.
## Conditional checks
For shell edits: bash -n scripts/setup-repo.sh, sh -n .githooks/pre-commit, sh -n .githooks/commit-msg,
sh -n scripts/decision-citations.sh, sh -n scripts/rerun-unacquired.sh,
sh -n scripts/install-skills.sh, sh -n scripts/preflight-run.sh,
sh -n scripts/preflight-publish.sh, sh -n scripts/preflight-report-check.sh, sh -n scripts/board-verdict.sh, sh -n scripts/pair-quality.sh,
bash -n scripts/homebrew-bottles.sh and bash -n scripts/homebrew-formula.sh.
Runtime or installation changes: four CGO_ENABLED=0 builds (linux/amd64, linux/arm64,
darwin/amd64, darwin/arm64), plus a local compile and vet of the native-tagged tests. The
service-manager checks run on disposable CI runners.
When adding a decision record or changing its status under docs/architecture/adr,
docs/product/pdr or docs/engineering/wdr, verify the series README.md index has the same
number, title and status (WDR 001).
## Built artifact checks
- Host-native `koinon` binary (`./cmd/koinon`): when the change's checks build it, build it to
  a private temporary path, set `KOINON_BUILT_BINARY` to that exact path, run
  `"$KOINON_BUILT_BINARY" version` as the check user, and record the exit code and version
  output with the tested commit.
## Required CI
Full Linux/macOS Go matrix and required native lifecycle jobs on the exact PR head.
