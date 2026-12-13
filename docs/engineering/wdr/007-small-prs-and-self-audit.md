---
wdr: "007"
title: "Small Single-Layer Pull Requests and Pre-Preflight Self-Audit"
status: accepted
created: "2026-12-12"
updated: "2026-12-12"
authors:
  - "Robert Capps"
reviewers: []
supersedes: ""
superseded_by: ""
related:
  - "001"
  - "003"
  - "004"
tags:
  - workflow
  - pull-requests
  - preflight
  - review
---

# WDR 007: Small Single-Layer Pull Requests and Pre-Preflight Self-Audit

**Date:** 2026-12-12
**Status:** Accepted
**Authors:** Robert Capps

---

## Executive Summary

Large multi-layer pull requests that combine database schema migrations, daemon routes, CLI/MCP
tools, dashboard views, shell scripts, and portable skills in a single branch repeatedly trigger
multi-round preflight and review loops: fixing one layer surfaces new cross-layer findings in
another. This record establishes two workflow rules for Koinon development:

1. **Small single-layer pull requests:** split multi-layer deliverables into small,
   single-layer pull requests rather than shipping cross-cutting monoliths.
2. **Pre-preflight self-audit:** before running `scripts/preflight-run.sh`, check wiring,
   `PROTOCOL.md`, `CHANGELOG.md`, PDR/WDR attribution, and portable skill opt-in locally so
   preventable cross-file drift is caught before spending a full five-lens preflight run.

---

## Table of Contents

1. Problem Context
2. Decision 1: Split multi-layer deliverables into small single-layer pull requests
3. Decision 2: Run a pre-preflight self-audit before invoking local preflight
4. Conclusion
5. Document History

---

## 1. Problem Context

### The Problem

During implementation of fix-loop detection (#1043), a single monolithic branch spanned 52 files
across schema migration, store/routes, CLI/MCP, monitor alerts, dashboard templates,
`scripts/preflight-run.sh`, portable skills, and decision records. Four bounded preflight rounds
each cleared earlier findings while uncovering new drift in untouched layers.

### Requirements

1. Keep each pull request small enough that preflight and independent peer review evaluate one
   cohesive layer at a time.
2. Catch preventable cross-file drift (unwired code, stale protocol/changelog text, incomplete
   decision records, or non-portable skill rules) before running the five-lens preflight suite.
3. Preserve existing branch, preflight, and independent review rules (WDR 003, WDR 004, PDR 008).

### Scope

Applies to Koinon repository pull requests and contributor workflow (`CONTRIBUTING.md`,
`.koinon/skills/preflight.md`, and this WDR). It does not change the 1-open-PR limit to
`develop`, the required merge gates (WDR 004), or review round rules (WDR 003,
`agents/skills/preflight/SKILL.md`).

---

## 2. Decision 1: Split multi-layer deliverables into small single-layer pull requests

### Decision

Multi-layer deliverables are split into small, single-layer pull requests (for example: core
daemon/API/CLI, then scripts and portable skills, then standalone workflow records) rather than
shipped in one cross-cutting branch. Existing test, review, and merge gates (WDR 003, WDR 004)
apply to each pull request as usual.

**Provenance:**
- **Status:** In force.
- **Decided by:** Robert Capps, 2026-12-12, in terminal direction (`"proceed as recommended"`)
  and confirmed on the decision board (`"approved"`, 2026-12-12 19:05:44 UTC).
- **Context:** After stopping the 52-file `#1043` monolith at round 4, the agent presented one
  combined recommendation covering both decisions in this record: (a) split multi-layer
  deliverables into small single-layer pull requests, (b) add a 5-point pre-preflight self-audit
  (wiring, `PROTOCOL.md`, `CHANGELOG.md`, PDR/WDR attribution, portable skill opt-in) before
  `scripts/preflight-run.sh`, and (c) record both rules in a standalone WDR pull request. The
  options on the table were the recommended single-layer PR split plus self-audit versus
  continuing with multi-layer monolithic pull requests and relying on preflight lenses alone.
  Robert Capps answered `"proceed as recommended"` in terminal direction to that combined
  recommendation, and subsequently answered `"approved"` on the decision board for shipping this
  standalone WDR pull request.
- **Decision:** Adopt small single-layer pull requests for multi-layer deliverables and record
  this rule in its own standalone WDR pull request.
- **Reason and scope:** Small single-layer pull requests keep preflight and peer review focused
  and avoid cascading cross-layer rework. Applies to Koinon repository workflow alongside WDR 003
  and WDR 004. Does not change the 1-open-PR limit to `develop`, required merge gates, or
  preflight/review round rules.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Keep multi-layer monolithic PRs | Ship schema, routes, CLI/MCP, UI, scripts, and skills together | Causes cascading cross-layer preflight and review rounds (#1043) |

### Rationale

Reviewing one layer per pull request bounds blast radius, keeps diffs small enough for thorough
cold reads, and prevents a doc or skill finding from blocking or invalidating core runtime work.

---

## 3. Decision 2: Run a pre-preflight self-audit before invoking local preflight

### Decision

Before running `scripts/preflight-run.sh` on a pull request head, the author performs a short
five-point pre-preflight self-audit against the diff: wiring, `PROTOCOL.md`, `CHANGELOG.md`,
PDR/WDR attribution, and portable skill opt-in.

*Explanatory checklist (agents' design; guidance expanding the five maintainer-approved audit
labels above, not separate maintainer-approved refusal criteria):*

1. **Wiring:** verify that new routes, CLI subcommands, MCP tools, templates, or helpers are
   wired into their callers.
2. **`PROTOCOL.md`:** check whether wire, field, status, or parser behavior changes need matching
   updates in `PROTOCOL.md` (WDR 004, Decision 7).
3. **`CHANGELOG.md`:** check that user-visible changes have an `## Unreleased` entry (WDR 004).
4. **PDR/WDR attribution:** check that new or amended decision records include WDR 001 Decision 7's
   required parts (`Decided by`, `Date`, `Context`, `Decision`, `Reason and scope`, and optional
   `Review when`, with declined decisions in `Alternatives Considered`), mark superseded earlier
   records visibly (WDR 001 requirement 4), and cite neither local card references nor verdict
   IDs as sources.
5. **Portable skill opt-in:** check that changes under `agents/skills/` stay project-neutral and
   use repository facts (PDR 008).

**Provenance:**
- **Status:** In force.
- **Decided by:** Robert Capps, 2026-12-12, in terminal direction (`"proceed as recommended"`)
  and confirmed on the decision board (`"approved"`, 2026-12-12 19:05:44 UTC) — the same combined
  approval recorded under Decision 1 above.
- **Context:** Repeated preflight rejections stemmed from preventable cross-file drift (unwired
  code, stale `PROTOCOL.md` wording, missing `CHANGELOG.md` entries, incomplete WDR 001
  Decision 7 records, or non-portable skill text). As part of the combined recommendation
  presented on 2026-12-12, the options were requiring this five-point author self-audit before
  `scripts/preflight-run.sh` (recommended) versus relying on the five preflight lenses alone.
  Robert Capps answered `"proceed as recommended"` in terminal direction to that combined
  recommendation, and subsequently answered `"approved"` on the decision board for shipping this
  standalone WDR pull request.
- **Decision:** Require the five-point pre-preflight self-audit (wiring, `PROTOCOL.md`,
  `CHANGELOG.md`, PDR/WDR attribution, and portable skill opt-in) before running
  `scripts/preflight-run.sh`.
- **Reason and scope:** Catches mechanical cross-file drift locally before spending a full
  five-lens preflight run. Applies to authors preparing Koinon pull requests; it does not
  replace local preflight or independent peer/source review (WDR 003, WDR 004).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Rely on preflight lenses alone | Run `scripts/preflight-run.sh` without a prior self-audit | Wastes preflight rounds and wall-clock time on mechanical doc/wiring drift |

### Rationale

Checking these five recurring failure classes locally takes seconds and prevents avoidable
preflight rejections while leaving the five lenses free to focus on deeper correctness and
security issues.

---

## 4. Conclusion

Splitting multi-layer work into small single-layer pull requests (Decision 1) and running a
five-point pre-preflight self-audit before `scripts/preflight-run.sh` (Decision 2) keeps
Koinon's review loop fast, predictable, and aligned with WDR 001, WDR 003, WDR 004, and PDR 008.

---

## 5. Document History

| Date       | Change |
| ---------- | ------ |
| 2026-12-12 | Initial creation: record Robert Capps's 2026-12-12 terminal direction (`"proceed as recommended"`) and decision-board approval (`"approved"`) adopting small single-layer pull requests and a five-point pre-preflight self-audit (wiring, `PROTOCOL.md`, `CHANGELOG.md`, PDR/WDR attribution, portable skill opt-in) |
