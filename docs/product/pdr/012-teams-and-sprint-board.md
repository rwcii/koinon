---
pdr: "012"
title: "Teams and Sprint Board"
status: accepted
created: "2026-12-11"
updated: "2026-12-11"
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
`docs/sprints/` (#990). The view is read-only, reuses Koinon's existing session, work-item
(PDR 004), and decision-board (PDR 007) state, and replaces manually maintained static HTML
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

- **Status:** In force.
- **Decided by:** Robert Capps (a Teams console view with repository-cohort teams, a 5-column Kanban board, and a read-only Git-tracked sprint explorer); keeping the entire v1 `/dashboard/teams` route read-only (deferring write actions) and the specific refusals, size caps, failure handling, correlation, and fail-closed completion rules below are **agents' design** (no maintainer decision found).
- **Date:** 2026-12-11 (decision board; initial request 2026-12-08 in #990 and terminal priority 2026-12-11).
- **Context:** Question: what should Koinon's v1 Teams console view include to visualize teams, sprints, chunks, and artifacts, and when should it ship? Options were a v1 Teams view combining repository cohorts, live Koinon work/decision state, and a read-only Git-tracked `docs/sprints/` Markdown explorer, or a work-items-only Kanban without reading `docs/sprints/`.
- **Decision:** On 2026-12-11 (decision board), Robert Capps's verdict was `"approved"` (with no note) on the recommendation: *"Approve `#990` on `feat/990-teams-sprint-dashboard` -> `develop` right after `#1014` merges: a `Teams` console view with repository-cohort teams, 5-column Kanban board, and read-only Git-tracked sprint explorer."*
- **Reason and scope:** Replaces manual static HTML sprint boards with a live, auto-refreshing console view inside Koinon. Scope is the `/dashboard/teams` route and its supporting templates and assets.
- **Agents' design (#990):**
  - **Team cohorts and v1 read-only route:** v1 groups teams by registered repository (repositories on record in sessions, memory stores, waiting decisions, or unexpired work items) and keeps the entire `/dashboard/teams` view read-only; multi-team manifests, live GitHub PR/CI status, write actions, and non-Markdown artifacts are deferred.
  - **Committed Git reads:** Each detail render pins one immutable commit from a selectable local branch (`refs/heads/*`, defaulting `develop` -> `main` -> `HEAD`) and serves only committed regular UTF-8 `.md` blobs under `docs/sprints/`, skipping symlinks, submodules, and untracked files. Git runs only against repositories already registered in Koinon's private store; registered repositories whose Git directory is absent render live roster, work, and decision state without Git sprint data and refuse `ref`, `sprint`, or `doc` parameters with HTTP 400. Rendered `.md` blobs and Git metadata listings are size-bounded so a large repository cannot exhaust dashboard memory or response timeouts. Unregistered repositories, invalid refs, missing sprints or docs, symlinks, and untracked files return HTTP 400; detail-view Git faults (including truncated metadata listings) and explicitly requested non-UTF-8 docs fail with HTTP 500 (`dashboard_view_failed`), while default doc selection skips non-UTF-8 blobs, a non-UTF-8 unselected `sprint.md` omits the chunk table (rendering work items as standalone cards), a non-UTF-8 unselected `verification.md` blocks tracked completion, and index sprint previews degrade to `—`.
  - **Kanban correlation and columns:** Live work items attach to a sprint chunk only when a single unique `<sprint>/<NN>` token appears in the work title; bare or ambiguous work stays standalone. Columns place waiting decisions and `blocked` work in **Needs decision**, `active` work in **In progress**, `open` and `reported` (`in review`) work in **Next**, unmapped chunks in **Later**, and `completed` work or explicitly verified chunks in **Done** (`withdrawn` work is hidden). Card **Owner** shows only the current live claim; unowned proposals show under **Proposed**. Horizontal Kanban scroll is preserved across automatic fragment refreshes.
  - **Fail-closed tracked completion:** A chunk without live `completed` work is marked **Done** only when explicit passing evidence appears in untruncated `sprint.md` or `verification.md` and no non-passing status entry or read/truncation fault blocks it. Failure wording (such as `failed`, `failures`, `blocked`, `pending`, `skipped`, `flaky`, `reverted`, `crashed`, `timed out`, or `❌`/`✗`/`✘`) on any `verification.md` line—including headings, tables, prose, and fenced code blocks—blocks the named chunk(s), or the enclosing `Chunk NN` heading's chunk(s), or every chunk in the sprint when outside a chunk heading; unattributed non-passing table rows and unclosed HTML comments also block tracked **Done** for every chunk in the sprint so an unparsed failure cannot be hidden behind a Done pill.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Work-items-only Kanban | Show only SQLite `work_items` without reading `docs/sprints/` | Omits sprint plans, chunk tables, and tracked sprint documents requested in #990 |
| `os.OpenRoot` worktree reads | Read `docs/sprints/` directly from the working tree | Follows in-root symlinks and exposes untracked files; Git blob reads guarantee committed regular files only |

### Rationale

Giving the maintainer a read-only **Teams** view directly in the existing Koinon console (local and remote) eliminates keeping a dedicated agent session running solely to hand-build static HTML sprint boards, while reusing Koinon's existing session, work-item, and decision-board state without adding a new database table or daemon write path.

---

## 3. User Impact

- **Maintainers (local and remote console):** Gain a **Teams** navigation entry (`/dashboard/teams`) showing every registered repository cohort, its live member roster, a 5-column Sprint Kanban board, and a branch-selectable committed sprint document explorer. Existing dashboard views, authentication, and mobile layouts are unchanged.
- **Agents and daemon state:** No new CLI commands, MCP tools, schema tables, or write paths are added.

---

## Conclusion

PDR 012 establishes the read-only **Teams** console view as the built-in surface for team rosters, Sprint Kanban boards, and committed sprint documentation, keeping live Koinon state and Git-tracked sprint files aligned under one immutable commit per render.

---

## Document History

| Version | Date | Author | Changes |
| ------- | ---- | ------ | ------- |
| 1.0 | 2026-12-11 | Robert Capps | Accepted Decision 1 for the read-only Teams console view, Sprint Kanban board, and Git-tracked Sprint Explorer (#990). |
