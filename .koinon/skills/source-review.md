# Repository facts — source-review

## Version
1
## Skill
source-review
## Sources
- AGENTS.md
- CONTRIBUTING.md
- docs/engineering/wdr/001-decision-records-govern-constraints.md
- docs/engineering/wdr/003-pairing-and-independent-review.md

## Verdict format
PR comment bound to the full commit, headed "Source review" (or "Refusal review"), with
`kind: refusal-review` in the `koinon-review` block and a `refusal-review` commit status
pointing to that comment while that status context is required; read back state and URL.
Same reviewer as peer-review is allowed.
## Attribution blocks
Enabled (WDR 003, Decision 3): end each verdict comment with the `koinon-review` block (`kind: refusal-review`) for `scripts/pair-quality.sh`.
