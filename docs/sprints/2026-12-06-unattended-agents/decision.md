# Agents work without a person at the pane — decision

## Problem

On 2026-12-06 agent teams on this computer stopped for hours and waited for a person:

- Agents asked the maintainer questions in chat and stayed idle. They did not use the decision
  board until someone told them to (#957). The rule is only in text that an agent reads one
  time at the start. The text in view at a decision point, at a verdict or with no work names
  no action (#958 review, area B).
- Agents brought cards that reversed earlier decisions of the maintainer and did not say so, or
  that had facts with no source (#955, #956).
- The guide and the installed permission rules disagree, so agents stop at prompts that the
  guide says do not come (#961). Codex refuses actions that the maintainer approved on the
  board (#937).
- A Grok session waited 9 h 9 min at an auto-review prompt for its own handoff. Grok
  auto-review refused a review comment because it read the wake line as the whole request.
  Two of four wakes stayed unsent in the Grok input box. The team monitor raised no alert
  for the Grok dialog (#930, #933, #923, #932, #953, #954).
- An agy or OpenCode sub-agent can take its parent's participant address and fence the
  parent (#934, #935).
- The team monitor alerts on sessions of other teams, with no rate limit. One bad stored row
  stops every monitor change (#952, #946).
- The daemon used 19% of one core over 20 hours, mostly idle. Each session loads about 24k
  tokens of Koinon text. The `internal/core` race tests reach the 30-minute timeout. The
  sessions page reads each row separately (#959, #915, #905, #928, #931).

## Scope decision

- **Decided by:** Robert Capps. **Date:** 2026-12-06, terminal, recorded on the board as an
  fyi card.
- **Context:** after the #958 review, the maintainer asked to "work up the next sprint", then
  "first let's discuss what goes in to it" and "review the open issues". The proposal had five
  groups: agents know the next action (#957, #961, #955, #956); Grok runs alone (#930 with
  #933, #932, #953, #954, #923); addresses are not stolen (#934, #935, #937); monitors are
  correct (#952, #946); cost (#959, #915, #905, #928, #931). #960 comes next with its own
  card, because it changes the CI policy (WDR 004). #917, #904, the small defects and the
  feature issues stay out.
- **Decision:** "yes, this is correct."
- **Reason and scope:** the five groups are the causes of today's waits and cost. The release
  number is the maintainer's decision on the release card.

## Earlier decision in scope

#957 was approved on the decision board on 2026-12-06 at 20:15 UTC (revision 2). Chunk 01
does that work. PDR 005, Decision 5 records it in the chunk's pull request.

## Acceptance

1. At each event (first connect, wake, inbox message, decision point, verdict, refusal, no
   assigned work, context cycle), the text in view of the agent names its next action. A
   question for the maintainer goes on the board. A Claude session registered with Koinon
   cannot open a chat question tool.
2. A card that changes an earlier decision names it in a required field, and the board shows
   the earlier approved text beside it. A card with an empty Context is refused. The guide
   gives the method to prepare a card.
3. Each `koinon` command that the guide or a skill tells an agent to run is in the installed
   rules for that family (except an explicit recorded maintainer exception; PDR 003, Decision 4,
   2026-12-07 follow-up). Grok has read-only default rules and writes its handoff directly
   without a `cp` rule (PDR 003, Decision 4). Codex can run an approved command through
   `koinon verdict exec` without a prompt.
4. A Grok session completes a managed cycle and a wake-started review with no person at the
   pane. A wake that stays unsent is sent again or reported as failed. A Grok permission
   dialog raises a `permission_prompt` alert with the command text.
5. A sub-agent of any family never takes its parent's participant address.
6. The team monitor alerts only on the team's members, at a bounded rate, and a bad
   subscription row has a documented reset.
7. Each cost has a fixed base and head command on this computer, a budget and a test or CI
   guard that keeps it from growing again (see the definition of done, Cost):
   idle daemon CPU, fixed tokens per session, the text that one managed cycle reads, the
   `internal/core` race test time, and the database reads of the sessions page. Each head value
   is lower than the base, except the sessions-page reads, which stay the same for any row count.

## Release cut for Chunks 01–06 (`v0.13.10`)

- **Decided by:** Robert Capps. **Date:** 2026-12-08, 15:21:57 UTC, decision board (revision 1),
  following his 2026-12-08 terminal direction: "yes, ship after that chunk. we need some of
  the fixes. after the release, continue on the remaining issues".
- **Context:** After Chunks 01–06 merged into `develop` (`e63569f8`, schema 43), the options
  were cutting `v0.13.10` (continuing the `v0.13.x` series after `v0.13.9`) or `v0.14.0`
  before continuing on Chunks 07–09 and open follow-up issues.
- **Decision:** Robert's verdict was "Approved" (revision 1) on "Approve `v0.13.10` as the
  release number for promoting `develop` (Chunks 01–06 of the `2026-12-06-unattended-agents`
  sprint, schema 43) to `main`."
- **Reason and scope:** Delivers the unattended-agent fixes in Chunks 01–06 (#930, #932, #933,
  #934, #935, #937, #946, #952, #953, #954, #955, #956, #957, #961, #966) immediately; Chunks
  07–09 and open follow-up issues continue after `v0.13.10` ships. Scope is the `v0.13.10`
  release preparation and promotion from `develop` to `main`.

## Release cut for Chunks 07–08 and Grok/monitor fixes (`v0.13.11`)

- **Decided by:** Robert Capps. **Date:** 2026-12-10, 01:37:02 UTC and 01:43:47 UTC, decision
  board (revision 1 each), following his 2026-12-09 terminal selection of Option 3 for
  `v0.13.11`.
- **Context:** After Chunks 07–08 and `#980`, `#981`, `#986`, `#987`, `#991`, `#1002` merged
  into `develop` (`4e09e90b`, schema 43), `scripts/preflight-run.sh` (`claude -p`) hit
  Claude's weekly limit (`HTTP 429`, resets 2026-12-12 06:00 UTC). The options were cutting
  `v0.13.11` immediately after PR #1003 (temporarily removing `preflight` from the `develop`
  branch policy ruleset for the docs/nativetest release-prep PR while keeping `peer-review`,
  `refusal-review`, `board-verdict`, `decision-citations`, and full Ubuntu/macOS CI), holding
  `v0.13.11` until Claude quota resets, or also shipping `#1000`+`#976`, `#995`+`#994`, and
  `#999` without Claude preflight.
- **Decision:** Cut `v0.13.11` now from `develop` (`4e09e90b`), hold `#1000`+`#976`,
  `#995`+`#994`, and `#999` for `v0.13.12`, and temporarily remove `preflight` from the
  `develop` branch policy ruleset for the `Prepare v0.13.11 release` PR.
- **Reason and scope:** Delivers the eight already-preflighted fixes immediately while keeping
  the `preflight` requirement for feature/fix PRs. Scope is the `v0.13.11` release preparation
  and promotion from `develop` to `main`.
- **Review when:** Claude weekly quota resets on 2026-12-12 06:00 UTC, at which point restore
  `preflight` on the `develop` branch policy ruleset.

## Release cut for Chunk 09 and follow-up fixes (`v0.13.12`)

- **Decided by:** Robert Capps. **Date:** 2026-12-11 04:33:03 UTC (decision board, revision 1,
  approved).
- **Context:** After `#976` (part of `#1000`), `#994`, `#995`, `#999`, Chunk 09 (`#905`,
  completing the sprint), and `#1011` merged into `develop` (`ed9d4cdb`, schema 43), the
  options were cutting `v0.13.12` now from `develop` (`ed9d4cdb`) to `main` or holding
  `v0.13.12` for `#1012` (live Grok wake issue) and `#1014`/`#1015` (monitor improvements).
- **Decision:** Cut `v0.13.12` from `develop` (`ed9d4cdb`) to `main`.
- **Reason and scope:** Delivers Chunk 09 (`#905`), `#1011`, and `#976`/`#994`/`#995`/`#999`
  to installed hosts without delaying for post-sprint follow-ups. Scope is the `v0.13.12`
  release preparation and promotion from `develop` to `main`.

## Release cut for Teams console, monitor improvements, Grok wake fixes, and decision-card UX (`v0.13.13`)

- **Decided by:** Robert Capps. **Date:** 2026-12-12 20:04:46 UTC (terminal direction), with
  the four-file release-prep PR into `develop` approved 2026-12-12 21:08:46 UTC (decision board,
  revision 1, approved).
- **Context:** After `#1015` (PR `#1021`), `#990` (PR `#1032`), `#1014` (PR `#1044`), `#1038`
  (PR `#1046`), `#1045` (PR `#1049`), `#1048` PR 1 (PR `#1051`), `#1047` (PR `#1052`), WDR 007
  (PR `#1053`), and `#1048` PR 2 (PR `#1055`) merged into `develop` (`3cc5c06b`, schema 43
  unchanged), the options were cutting `v0.13.13` right after WDR 007 and `#1048` PR 2 merged
  (recommended) versus holding `v0.13.13` to include `#1050`/`#1041` (slim decision payloads)
  and/or `#1043` (fix-loop detection).
- **Decision:** Robert Capps answered `"yes, then update this machine and nebula"` to the
  recommendation to cut `v0.13.13` from `develop` (`3cc5c06b`, with release prep in PR `#1056`)
  to `main`, leaving `#1050`/`#1041` and `#1043` outside `v0.13.13`.
- **Reason and scope:** Delivers the previously deferred monitor improvements (`#1014`, `#1015`),
  Teams console (`#990`), `pr_checks_settled` (`#1038`), both live Grok wake/dialog fixes (`#1045`,
  `#1047`), both halves of `#1048`, and WDR 007 to installed hosts without delaying for new
  multi-PR work. Scope is the `v0.13.13` release preparation and promotion from `develop` to
  `main`.

## Release cut for fix-loop enforcement, Teams Kanban UX, wake fixes, and slimmed decision payloads (`v0.13.14`)

- **Decided by:** Robert Capps. **Date:** 2026-12-13 20:42 UTC (terminal scope approval),
  2026-12-14 18:45 UTC (terminal deferral of `#1072`–`#1079`), and 2026-12-15 06:36:22 UTC
  (decision board, revision 5, approved).
- **Context:** After `#1062` (PR `#1064`), `#1065` (PRs `#1066`, `#1067`), `#1058` (PR `#1068`),
  `#1041`/`#1050` (PR `#1071`), `#1030` (PR `#1080`), `#1043` PR 1 (PR `#1081`), and `#1070`
  PRs 2a–2c (PRs `#1082`, `#1083`, `#1084`) merged into `develop` (`a3b0541b`, schema 44), the
  options were cutting `v0.13.14` now from `develop` (`a3b0541b`) to `main` (recommended, with
  release prep pinning the native Go upgrade fixture to `v0.13.13` at
  `802d22ad76bf5f3afe6d503afc2d9155300652e1` and requiring exact-candidate Linux/macOS CI
  lifecycle evidence) versus holding `v0.13.14` to include `#1063` or `#1072`–`#1079`.
- **Decision:** Robert Capps answered `"approved"` to the `v0.13.14` scope (2026-12-13), `"yes"`
  and `".15 is fine"` to deferring `#1063` and `#1072`–`#1079` to `v0.13.15` (2026-12-14), and
  approved cutting `v0.13.14` from `develop` (`a3b0541b`) via `release/v0.13.14` -> `develop`
  and `develop` -> `main` (2026-12-15; promotion merge to `main` waits for a separate maintainer
  verdict per WDR 004, Decision 8).
- **Reason and scope:** Ships the completed programmatic fix-loop enforcement (`#1043`, `#1070`,
  schema 44), Teams Kanban UX (`#1065`), Grok and Antigravity wake/composer fixes (`#1030`,
  `#1058`), slimmed decision payloads (`#1041`, `#1050`), and decision-board `kind`/`fyi`
  guardrails (`#1062`) with verified `v0.13.13` -> `v0.13.14` upgrade proof, without delaying
  for `#1063` or `#1072`–`#1079`. Scope is the `v0.13.14` release preparation and promotion from
  `develop` to `main`.

## Prepare the Sessions dashboard and managed handoff release (`v0.13.15`)

- **Decided by:** Robert Capps. **Date:** 2026-12-20 19:18 UTC (terminal direction) and
  23:06:49 UTC (decision board, revision 1, “Approved”).
- **Context:** The release preparation raised a scope question: cut v0.13.15 once the
  Sessions page timeout fix (#1089) reached `develop`, or hold the release for #1063 and
  #1072–#1079, which the v0.13.14 release record had deferred to v0.13.15. The candidate at
  `7e85fc596da576ba0c3d3e8b674514645065cb86` contains #1089, managed context cycles for
  unheld sessions (#1093), and the gate for updating affected runbooks (#1092).
- **Decision:** Robert directed the team to prepare the release after the dashboard fix:
  “Dispatch #1089 next and cut v0.13.15 cleanly.” He then gave the verdict “Approved” on
  revision 1 of the decision board recommendation “Cut v0.13.15 from the completed
  candidate and defer #1063 and #1072–#1079 again”. The recommendation states, “Confirm
  those issues stay outside v0.13.15.”
- **Reason and scope:** The approved recommendation limits the release to the merged
  candidate so it delivers #1089, #1093 and #1092 without expanding the candidate after
  review. The deferred issues remain available for a future release. Verify the upgrade
  from the published v0.13.14 baseline. Both versions use schema 44. Promotion follows
  WDR 004, Decision 8.
- **Status:** In force.

## Prepare the context checks and status-line release (`v0.13.16`)

- **Decided by:** Robert Capps.
- **Date:** 2026-12-21 19:32 UTC (terminal direction) and 22:44:11 UTC
  (decision board, revision 1, “Approved”).
- **Context:** Robert directed the team to “cut the release after #1106 + #1103 land.”
  After those fixes reached `develop` at `a8c990af8bf1e6782fc59c72907430cbbcf67139`,
  the choice was to prepare v0.13.16 with the five merged fixes or wait for more backlog work.
- **Decision:** Robert gave the verdict “Approved” on the recommendation “Confirm v0.13.16
  release scope (#1100, #1101, #1102, #1106, #1103) and authorize local release-prep on
  chore/release-v0.13.16 from develop a8c990af.” The recommendation specified:

  > Have `codex-koinon` + `grok-koinon` prepare `chore/release-v0.13.16` from `a8c990af`
  > (update `CHANGELOG.md` `[0.13.16] - 2026-12-21` and release notes, run cold-check +
  > Option A preflight + exact-head reviews).

  It also specified “Follow with separate cards for merging `chore/release-v0.13.16` into
  `develop` and for promoting `develop -> main`, tagging `v0.13.16`, and upgrading hosts
  (PDR 005 Decision 3).”
- **Reason and scope:** The five fixes cover bounded bulk dashboard probes (#1100),
  Antigravity status-line setup (#1101), status-line checks in `koinon doctor` (#1102),
  bounded `koinon context show` probes (#1106), and public pull request review comment
  privacy (#1103). The scope context states, “Non-release backlog (#1105 acceptance test
  suite, #1088, #1090, #1091, #1095, #1063) stays deferred past v0.13.16.”
- **Preparation evidence:** In this work, Option A refers to the preflight runner's
  security, code, standards, refusal, and wording checks
  ([preflight skill](../../../agents/skills/preflight/SKILL.md)).
  The native Go upgrade fixture starts from published v0.13.15. Both versions use schema 44.
  Promotion follows WDR 004, Decision 8.
- **Status:** In force.

## Prepare the native agent identity release (`v0.13.17`)

- **Decided by:** Robert Capps.
- **Date:** 2026-12-27 22:08 UTC (decision board, “Approved”).
- **Context:** The native identity fix (#1117) reached `develop` at
  `ff8960d176d092769a68bbbcdea6100800d5a03c` after v0.13.16 was promoted.
  The dashboard spoken-alert fix (#1120) still needed independent review.
  The question was when to ship #1117 and which versions to install. The
  choices were to publish v0.13.16 as the baseline and deploy v0.13.17 with
  #1117 only, deploy v0.13.16 and then v0.13.17 in separate rollouts, or wait
  for #1120 and ship both fixes in v0.13.17.
- **Decision:** “Cut v0.13.17 (#1117 only), skip separate v0.13.16 host rollout,
  and install v0.13.17” on the three rollout hosts. Publish v0.13.16 as the
  release and upgrade-test baseline. Move #1120 to v0.13.18. Prepare the
  changelog, run the docs gate and CI audit, and verify the upgrade from
  v0.13.16. Follow with approval of the exact promotion, signed tag, and rollout.
- **Reason and scope:** Ship support for renamed agent executables promptly,
  with one stopped-state backup and daemon restart per host. Both releases
  use schema 44.

## Prepare the Darwin adapter release (`v0.13.18`)

- **Decided by:** Robert Capps.
- **Date:** 2026-12-28 21:19 UTC.
- **Context:** The team could release the macOS adapter fix (#1127) as soon
  as its pull request merged, wait to bundle the reviewed #1128, #1124 and
  #1125 fixes, or include #1129 and #1120 as well.
- **Decision:** Robert approved “Fast-track v0.13.18 with #1127 alone
  immediately after PR #1130 merges into develop.” The approved scope moves
  #1128, #1124, #1125, #1129 and #1120 to v0.13.19. This replaces the
  v0.13.17 decision's target release for #1120.
- **Reason and scope:** Ship the Darwin adapters without waiting for unrelated
  pull request checks. Verify the upgrade from published v0.13.17. Both releases
  use schema 44. Include the failed-CI account in the promotion pull request and
  follow WDR 004, Decision 8 for promotion.
- **Status:** In force for v0.13.18. The target release for #1124, #1125, #1129,
  and #1120 is superseded by the v0.13.19 decision below.

## Prepare the Antigravity cycle fix release (`v0.13.19`)

- **Decided by:** Robert Capps.
- **Date:** 2027-01-01 19:08 UTC (decision board, “Approved”).
- **Context:** The v0.13.18 decision targeted five issues for v0.13.19.
  The candidate at `1241484481ac3da513f0eb134bdc070b8b8009da` contains
  #1128, the Wave A bundle, and the Antigravity CLI 1.6.7 slash-menu fix.
  The four other issues remain open. The choice was to wait for those fixes
  or ship the work already merged into `develop`.
- **Decision:** “Keep v0.13.19 to the approved three-commit scope and defer
  the four open fixes.” Include #1128 from #1139, Wave A from #1157, and
  #1158 from #1159. Defer #1124, #1125, #1129, and #1120 to a later release.
  This supersedes the v0.13.18 decision's target for those four issues.
- **Reason and scope:** Restore managed cycles for Antigravity CLI 1.6.7
  without waiting for the four unmerged fixes. Run the full release checks
  against the published v0.13.18 baseline. Both releases use schema 44.
  Follow WDR 004, Decision 8 for promotion.
- **Status:** In force.
