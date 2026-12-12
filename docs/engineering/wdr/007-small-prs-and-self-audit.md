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

1. **Small single-layer pull requests:** split multi-layer deliverables into independent,
   single-layer pull requests that each pass tests and review on their own.
2. **Pre-preflight self-audit:** before running `scripts/preflight-run.sh`, check wiring,
   `PROTOCOL.md`, `CHANGELOG.md`, PDR/WDR attribution, and portable skill opt-in locally so
   preventable cross-file drift is caught before spending a full five-lens preflight run.

---

## Table of Contents

1. Problem Context
2. Decision 1: Split multi-layer deliverables into small single-layer pull requests
3. Decision 2: Run a pre-preflight self-audit before invoking local preflight
4. Document History

---

## 1. Problem Context

During implementation of fix-loop detection (#1043), a single monolithic branch spanned 52 files
across schema migration, store/routes, CLI/MCP, monitor alerts, dashboard templates,
`scripts/preflight-run.sh`, portable skills, and decision records. Four bounded preflight rounds
each cleared earlier findings while uncovering new drift in untouched layers. Stopping the
monolith and splitting the work into small single-layer pull requests avoids cascading fix loops
and keeps each review focused and fast.

---

## 2. Decision 1: Split multi-layer deliverables into small single-layer pull requests

### Decision

Multi-layer deliverables are split into small, single-layer pull requests (for example: core
daemon/API/CLI, then scripts and portable skills, then standalone workflow records) rather than
shipped in one cross-cutting branch. Each pull request must stand on its own with passing tests
and aligned documentation. When a branch reaches round 3 of preflight or review without clearing,
stop and split or escalate rather than entering round 4 on the same monolith.

**Provenance:**
- **Status:** In force.
- **Decided by:** Robert Capps, 2026-12-12, in terminal direction (`"proceed as recommended"` /
  `"approved"`).
- **Context:** Stopping the 52-file `#1043` monolith after bounded round 4 raised the question
  of how to prevent multi-layer fix loops across Koinon pull requests. Options considered were:
  (1) split multi-layer deliverables into small single-layer pull requests and record the rule
  in its own WDR pull request, or (2) continue iterating on multi-layer monolithic pull requests
  with bounded rounds. Robert Capps directed `"proceed as recommended"` / `"approved"`.
- **Decision:** Adopt small single-layer pull requests for multi-layer deliverables, stop at
  round 3 without entering round 4 unless escalated or split, and record this workflow rule in
  its own standalone WDR pull request.
- **Reason and scope:** Small single-layer pull requests keep preflight and peer review fast,
  bounded, and high-signal. Applies to Koinon repository workflow alongside WDR 003 and WDR 004.
  Does not change the 1-open-PR limit to `develop` or the required review gates in WDR 004.

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Keep multi-layer monolithic PRs | Ship schema, routes, CLI/MCP, UI, scripts, and skills together | Causes cascading cross-layer preflight and review rounds (#1043) |

---

## 3. Decision 2: Run a pre-preflight self-audit before invoking local preflight

### Decision

Before running `scripts/preflight-run.sh` on a pull request head, the author performs a short
pre-preflight self-audit against the diff covering five recurring failure classes:

1. **Wiring:** every new route, CLI subcommand, MCP tool, template, or helper is actually wired
   into its caller and covered by a focused test.
2. **`PROTOCOL.md`:** any wire, field, status, or parser behavior change is reflected in
   `PROTOCOL.md` at the same head.
3. **`CHANGELOG.md`:** user-visible changes have an accurate `## Unreleased` entry.
4. **PDR/WDR attribution:** new or amended decision records include all WDR 001 Decision 7 parts
   (status, decider's name, date, context with question and options, decision with accurate quote
   attribution, reason and scope, and alternatives considered), mark superseded earlier records
   visibly, and cite neither local card references nor verdict IDs as sources.
5. **Portable skill opt-in:** changes under `agents/skills/` remain project-neutral and use
   repository facts (PDR 008) rather than hardcoding Koinon-only paths or rules.

**Provenance:**
- **Status:** In force.
- **Decided by:** Robert Capps, 2026-12-12, in terminal direction (`"proceed as recommended"` /
  `"approved"`).
- **Context:** Repeated preflight rejections stemmed from preventable cross-file drift (stale
  `PROTOCOL.md` wording, missing `CHANGELOG.md` entries, incomplete WDR 001 Decision 7 records,
  or un-amended prior records) rather than core logic defects. The question was whether to rely
  solely on five-lens preflight to catch these or require a lightweight author self-audit first.
- **Decision:** Require a pre-preflight self-audit covering wiring, `PROTOCOL.md`, `CHANGELOG.md`,
  PDR/WDR attribution, and portable skill opt-in before running `scripts/preflight-run.sh`.
- **Reason and scope:** Catches mechanical cross-file drift before spending a full five-lens
  preflight run. Applies to authors preparing Koinon pull requests; it does not replace local
  preflight or independent peer/source review (WDR 003, WDR 004).

### Alternatives Considered

| Alternative | Description | Why Rejected |
| ----------- | ----------- | ------------ |
| Rely on preflight lenses alone | Run `scripts/preflight-run.sh` without a prior self-audit | Wastes preflight rounds and wall-clock time on mechanical doc/wiring drift |

---

## 4. Document History

| Date       | Change |
| ---------- | ------ |
| 2026-12-12 | Initial creation: record Robert Capps's 2026-12-12 terminal direction adopting small single-layer pull requests and a pre-preflight self-audit (wiring, `PROTOCOL.md`, `CHANGELOG.md`, PDR/WDR attribution, portable skill opt-in) |
