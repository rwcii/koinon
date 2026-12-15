---
pdr: "012"
title: "Teams and Sprint Board"
status: accepted
created: "2026-12-11"
updated: "2026-12-14"
authors:
  - "Robert Capps"
reviewers: []
supersedes: ""
superseded_by: ""
related_adrs:
  - "001"
  - "002"
related_pdrs:
  - "004"
  - "007"
tags:
  - ux
  - dashboard
---

# PDR 012: Teams and Sprint Board

**Date:** 2026-12-11

**Status:** Accepted

**Authors:** Robert Capps

## Executive Summary

This record decides how Koinon's console UI visualizes repository teams, their live member
rosters, a 5-column Sprint Kanban board, and committed Markdown sprint documents under
`docs/sprints/` (#990). The Sprint Explorer is read-only; the view reuses Koinon's existing session, work-item
(PDR 004), decision-board (PDR 007), and fix-loop (WDR 003 Decision 6) state, and replaces manually maintained static HTML
sprint boards.

---

## 1. Problem Context

### The Problem

On 2026-12-08 (#990), Robert Capps requested: *"I'd like to be able to visualize the teams and sprints in the Koinon console UI, i.e., sprint plans, chunks, artifacts, and then have a kanban type board that shows the chunks planned, in progress, done, etc."* and clarified navigation: *"so we'd have a team section, in teams we can look at individual teams defined, and then be able to see what each team is working on, and its status."* On 2026-12-11 (terminal), Robert Capps prioritized shipping it next: *"let's get it in right after this. A Claude session has been manually creating one for a project and it's awful. I want to be able to shut that session down, but it remains for this purpose only."*

Without a built-in console view, visualizing sprint plans, chunks, and active team status required keeping a dedicated agent session running to hand-build static HTML boards.

---

## 2. Decision 1: Teams console view, Sprint Kanban board, and read-only Git-tracked Sprint Explorer (#990)

### Decision

The Koinon console UI includes a **Teams** view (`/dashboard/teams`) that lists teams
as labeled repository cohorts, drills into an individual team's live roster and 5-column Sprint
Kanban board (**Needs decision**, **In progress**, **Next**, **Later**, **Done**), and provides a
read-only Git-tracked sprint explorer for committed Markdown sprint documents from the
repository's `docs/sprints/` tree.

- **Status:** Partly superseded by Decision 4 (column order and column labels); see WDR 003 Decision 6 (`#1070` PR 2b) for repository-scoped Fix Loop badges on `/dashboard/teams` (approved) and placing authenticated `POST /dashboard/actions/fix-loop-release` forms beside them (agents' design).
- **Decided by:** Robert Capps (a Teams console view with repository-cohort teams, a 5-column Kanban board, exact `<sprint>/<NN>` work-item correlation, a read-only Git-tracked sprint explorer with committed regular blobs and a 64 KiB document cap, and deferred write actions, multi-team manifests, PR/CI status, and non-Markdown artifacts); the specific implementation mechanics below (HTTP 400/500 fault mapping, 1 MiB Git listing cap, 6-second deadline, Owner/Proposed display, horizontal Kanban scroll preservation, and exact passing-word matching) are **agents' design** (no maintainer decision found).
- **Date:** 2026-12-11 (decision board; initial request 2026-12-08 in #990 and terminal priority 2026-12-11).
- **Context:** Question: what should Koinon's v1 Teams console view include to visualize teams, sprints, chunks, and artifacts, and when should it ship? Options were a v1 Teams view combining repository cohorts, live Koinon work/decision state, and a read-only Git-tracked `docs/sprints/` Markdown explorer, or a work-items-only Kanban without reading `docs/sprints/`.
- **Decision:** On 2026-12-11 (decision board), Robert Capps's verdict was `"approved"` (with no note) on the recommendation: *"Approve `#990` on `feat/990-teams-sprint-dashboard` -> `develop` right after `#1014` merges: a `Teams` console view with repository-cohort teams, 5-column Kanban board, and read-only Git-tracked sprint explorer."* The approved recommendation text also stated: *"In v1, each team is a labeled repository cohort (active sessions/participants in one registered repo; multi-team manifests deferred to v2)."*; *"Live `work_items` match a chunk only by sprint-qualified `<sprint>/<NN>`; bare/ambiguous or unmatched work stays standalone. Mapping: `active` -> In progress, `blocked` -> Needs decision, `open`/`reported` -> Next (`in review` pill), `finished` -> Done (`withdrawn` never Done)."*; *"Selectable local branch refs (`refs/heads/*`, defaulting `develop` -> `main` -> `HEAD`). Read only committed regular blobs (`100644`/`100755`, skipping symlinks `120000` and untracked files) under `docs/sprints/<sprint>/` via `git ls-tree`/`git cat-file` (64 KiB cap, read-only, UTF-8 `.md` via `renderMarkdown` + `html/template` escaping; no clickable links/images or external CDN/fonts)."*; and *"Complete v1. Defers multi-team manifests, PR/CI status, write actions, and non-Markdown artifacts."*
- **Reason and scope:** Replaces manual static HTML sprint boards with a live, auto-refreshing console view inside Koinon. Scope is the `/dashboard/teams` route and its supporting templates and assets.
- **Agents' design (#990):**
  - **Repository discovery:** v1 derives registered repositories from sessions, memory stores, waiting decisions, or unexpired work items.
  - **Git fault handling and listing bounds:** Git runs only against repositories already registered in Koinon's private store; registered repositories whose Git directory is absent render live roster, work, and decision state without Git sprint data and refuse `ref`, `sprint`, or `doc` parameters with HTTP 400. Git metadata listings are capped at 1 MiB and share a 6-second deadline so a large repository cannot exhaust dashboard memory or response timeouts. Unregistered repositories, invalid refs, missing sprints or docs, symlinks, and untracked files return HTTP 400; detail-view Git faults (including truncated metadata listings) and explicitly requested non-UTF-8 docs fail with HTTP 500 (`dashboard_view_failed`), while default doc selection skips non-UTF-8 blobs, a non-UTF-8 unselected `sprint.md` omits the chunk table (rendering work items as standalone cards), and index sprint previews degrade to `—`.
  - **Card presentation and refresh:** `withdrawn` work items are hidden from the board rather than placed in **Later** (now **Planned** under Decision 4); card **Owner** shows only the current live claim, unowned proposals show under **Proposed**, and horizontal Kanban scroll is preserved across automatic fragment refreshes.
  - **Strict status-word matching:** Tracked completion (Decision 2) matches only an exact passing word (`passed`, `pass`, `verified`, `merged`, `done`, `complete`, `completed`, or `shipped`, with optional trailing `.` or `!`) in untruncated `sprint.md`'s `Status` column; any other, qualified, or blank status—or a truncated `sprint.md`—keeps the chunk in **Later** (`unmapped`, now **Planned** under Decision 4).

---

## 3. Decision 2: Strict `sprint.md` Status-Only Tracked Completion in v1 (#990)

### Decision

In v1, tracked **Done** completion for chunks without live `completed` work reads only `sprint.md`'s explicit `Status` column (truncation handling and exact passing-word matching are agents' design, see Decision 1); heuristic parsing of free-form `verification.md` prose is excluded from v1, while `verification.md` remains browsable in the Sprint Explorer.

- **Status:** In force (narrows Decision 1's tracked-completion source for v1).
- **Decided by:** Robert Capps.
- **Date:** 2026-12-12 (direct terminal instruction).
- **Context:** Question: after seven consecutive preflight code-lens rejections on heuristic `verification.md` Markdown parsing, should v1 patch the latest prose-parsing edge case (Option 1) or simplify v1 tracked **Done** to read only `sprint.md`'s explicit `Status` column while keeping `verification.md` browsable in the Sprint Explorer (Option 2)?
- **Decision:** On 2026-12-12 (terminal), Robert Capps directed: *"stop the fix loop"* and *"we do not allow agents to get into fix loops. Option 2, break it for good."*
- **Reason and scope:** Eliminates an open-ended heuristic Markdown fix loop. Scope is v1 tracked **Done** completion on `/dashboard/teams`.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Work-items-only Kanban | Show only SQLite `work_items` without reading `docs/sprints/` | Omits sprint plans, chunk tables, and tracked sprint documents requested in #990 |
| `os.OpenRoot` worktree reads | Read `docs/sprints/` directly from the working tree | Follows in-root symlinks and exposes untracked files; Git blob reads guarantee committed regular files only |
| Heuristic `verification.md` prose parser | Regex-parse free-form `verification.md` headings, tables, and prose for tracked **Done** | Caused a seven-round preflight fix loop on free-form Markdown edge cases; rejected in Decision 2 |

### Rationale

Giving the maintainer a read-only **Teams** view directly in the existing Koinon console (local and remote) eliminates keeping a dedicated agent session running solely to hand-build static HTML sprint boards, while reusing Koinon's existing session, work-item, and decision-board state without adding a new database table or daemon write path.

---

## 4. Decision 3: Active-only Teams index filtering, worktree deduplication, and searchable Branch/Sprint dropdowns (#1065)

- **Status:** In force.
- **Decided by:** Robert Capps.
- **Date:** 2026-12-13 18:57:04 UTC (terminal feedback at 17:43 UTC + decision board revision 2, `"approved"`, with no note).
- **Context:** On 2026-12-13, Robert Capps reported in terminal: *"the list shows a bunch of duplicate teams that seem to be inactive worktrees. we could filter by active and inactive state, ie, only active teams show up on the board by default, and inactive teams need to be selected for showing. we could use the sessions filtering technique, ie, buttons to apply filters, and apply a search box. on the actual selected team page, branch needs to be a drop down. ... make this a drop down, consider a search box to select from the dropdown. same for the sprint buttons, these should be dropdown and search."* Question: keep rendering every historical repository cohort and inline branch/sprint link list, or default the Teams index to active teams with Sessions-style filter pills/search, collapse linked worktrees, and switch Branch/Sprint to searchable dropdowns?
- **Decision:** The recommendation that Robert approved (revision 2) says:
  > Build and merge PR 1 of #1065 on `feat/1065-teams-filters-and-dropdowns` -> `develop`:
  > 1. Add Sessions-style status filter pills (`Active` default, `Inactive`, `All` with counts) and a search box (`q`) to `/dashboard/teams`, and collapse linked `.git/worktrees/<name>` paths to their common `.git` repo (`internal/core/dashboard_teams.go`, `web/teams.html`, `dashboard.go`).
  > 2. Replace the Branch and Sprint button lists on the selected team page with searchable `<select>` dropdowns + live filter inputs (`web/teams.html`, `web/static/app.js`, `web/static/app.css`), keeping full no-JS form submission support.
  > 3. Update `internal/core/dashboard_teams_test.go`, `docs/product/pdr/012-teams-and-sprint-board.md`, `docs/USAGE.md`, and `CHANGELOG.md`.
- **Agents' design (#1065, no separate maintainer decision):** Returning HTTP 400 (`ErrInvalid`) for unknown `status` values or `q` longer than 256 bytes (matching the Sessions `dashboardSearchMax` precedent), and matching `q` against repository label, repository path, latest sprint, and member name, address, role, and family. Note: `store.go` already stores every session's repository as `git rev-parse --git-common-dir`, so linked worktrees are already grouped under their common `.git` repository without additional path rewriting; the `Active` default filter hides inactive historical cohorts by default.
- **Reason and scope:** Keeps `/dashboard/teams` focused on active repository teams by default and replaces unbounded branch/sprint link lists with compact searchable dropdowns while preserving no-JS form submission.

---

## 5. Decision 4: Left-to-right Kanban flow, descriptive labels, and GitHub + blocking decision links (#1065)

- **Status:** In force (supersedes Decision 1's column order and column labels).
- **Decided by:** Robert Capps.
- **Date:** 2026-12-14 01:56:35 UTC (terminal reply 2026-12-13 + decision board revision 3, `"approved"`, with no note).
- **Context:** On 2026-12-13 (terminal, #1065), in reply to a proposal to reorder the Teams Kanban board left-to-right and add GitHub PR/issue and blocking decision-card links, Robert Capps answered: *"yes. let's also label the cards more descriptively (later should be planned, etc)."* Question: keep Decision 1's column order (`Needs decision`, `In progress`, `Next`, `Later`, `Done`) and single-link cards, or adopt left-to-right progression with descriptive labels and structured GitHub + blocking decision links?
- **Decision:** The recommendation that Robert Capps approved on the decision board (revision 3) says:
  > Build and merge PR 2 of #1065 on `feat/1065-teams-kanban-and-links` -> `develop`:
  > 1. Reorder Kanban columns left-to-right in `internal/core/dashboard_teams.go` and `internal/core/web/teams.html`: `Planned` -> `Ready` -> `In Progress` -> `Blocked / Needs Decision` -> `Done`. Update summary tiles and step badges to match.
  > 2. Add GitHub PR/issue links (`#NNN` / GitHub URLs resolved from `origin`) and blocking decision-card links (`/dashboard/decisions?ref=...` on blocked work items) to `teamKanbanCard` and `internal/core/web/teams.html`.
  > 3. Update `dashboard_teams_test.go`, `docs/product/pdr/012-teams-and-sprint-board.md`, `docs/USAGE.md`, and `CHANGELOG.md`.
  >
  > **Fast or complete:** Complete for PR 2 (closes #1065 once PR #1066 lands). Uses only local git remote metadata and stored text (no daemon GitHub API calls).
- **Agents' design (#1065, no separate maintainer decision):** Reading `remote.origin.url` via bounded local git (`1024`-byte cap; truncated, missing, or non-GitHub remotes degrade silently to no `#NNN` links); parsing `github.com` over HTTPS, SSH (`git@github.com:owner/repo`), or `ssh://`; upgrading duplicate `#NNN` + `PR #NNN` mentions on the same card to `/pull/NNN`; matching blocking decision references only as whole tokens against the repository's waiting decision cards on blocked work items so arbitrary uppercase words never become broken links; and rendering external GitHub links with `target="_blank" rel="noopener noreferrer"`.
- **Reason and scope:** Aligns the sprint board with left-to-right workflow progression, replaces terse column labels, and lets the maintainer jump directly from a card to its GitHub PR/issue or blocking decision card without adding daemon network calls. Scope is `/dashboard/teams`.

---

## 6. User Impact

- **Maintainers (local and remote console):** Gain a **Teams** navigation entry (`/dashboard/teams`) showing active registered repository cohorts by default (with **Inactive** and **All** filter pills and search), each team's live member roster, a left-to-right 5-column Sprint Kanban board (**Planned** -> **Ready** -> **In Progress** -> **Blocked / Needs Decision** -> **Done**) with GitHub PR/issue and blocking decision-card links, and a read-only committed sprint document explorer with searchable **Branch** and **Sprint** dropdowns. Existing dashboard views, authentication, and mobile layouts are unchanged.
- **Agents and daemon state:** No new CLI commands, MCP tools, schema tables, or write paths are added.

---

## Conclusion

PDR 012 establishes the **Teams** console view as the built-in surface for team rosters, Sprint Kanban boards, repository-scoped Fix Loop badges and release actions (WDR 003 Decision 6, `#1070` PR 2b), and read-only committed sprint documentation, keeping live Koinon state and Git-tracked sprint files aligned under one immutable commit per render.

---

## Document History

| Version | Date | Author | Changes |
| ------- | ---- | ------ | ------- |
| 1.0 | 2026-12-11 | Robert Capps | Accepted Decision 1 for the read-only Teams console view, Sprint Kanban board, and Git-tracked Sprint Explorer (#990). |
| 1.1 | 2026-12-12 | Robert Capps | Recorded Decision 2 restricting v1 tracked Done completion to `sprint.md`'s explicit `Status` column (#990). |
| 1.2 | 2026-12-13 | Robert Capps | Recorded Decision 3 defaulting `/dashboard/teams` to active teams with Sessions-style filter pills and search, and replacing branch/sprint button lists with searchable dropdowns (#1065). |
| 1.3 | 2026-12-14 | Robert Capps | Recorded Decision 4 reordering Kanban columns left-to-right with descriptive labels (`Planned` -> `Ready` -> `In Progress` -> `Blocked / Needs Decision` -> `Done`) and adding GitHub PR/issue and blocking decision links (#1065). |
| 1.4 | 2026-12-15 | Agents | Noted WDR 003 Decision 6 (`#1070` PR 2b) adds approved repository-scoped Fix Loop badges on `/dashboard/teams` and places authenticated `POST /dashboard/actions/fix-loop-release` forms beside them (agents' design). |
