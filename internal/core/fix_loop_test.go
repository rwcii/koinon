package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFixLoopSchema43Migration(t *testing.T) {
	parallelTest(t)
	s, dir := testStore(t)
	if _, err := fixtureExec(s, undoSchemaFortyFour+`PRAGMA user_version=43`); err != nil {
		t.Fatalf("downgrade to schema 43: %v", err)
	}
	if err := checkCatalog(s.db, 43); err != nil {
		t.Fatalf("check schema 43 catalog: %v", err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatalf("close before upgrade: %v", err)
	}
	upgraded, err := openStore(dir)
	if err != nil {
		t.Fatalf("reopen to upgrade schema 43->44: %v", err)
	}
	defer upgraded.db.Close()

	var version int
	if err := upgraded.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if version != schemaVersion {
		t.Fatalf("schema version = %d, want %d", version, schemaVersion)
	}
	item, err := upgraded.RecordReviewOutcome(context.Background(), FixLoopRecordRequest{
		Repository: filepath.Join(t.TempDir(), "repo.git"),
		ItemKey:    "feat/test",
		HeadSHA:    strings.Repeat("a", 40),
		Source:     "preflight:code",
		Verdict:    "reject",
		Severity:   "medium",
	})
	if err != nil {
		t.Fatalf("record after schema 44 upgrade: %v", err)
	}
	if item.Streak != 1 || item.State != FixLoopStateOK {
		t.Fatalf("got streak=%d state=%s, want 1/ok", item.Streak, item.State)
	}
}

func TestFixLoopCountingAndRelease(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 12, 6, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	repoDir := testRepo(t)
	coordSess := registerLaunchCohort(t, s, "agy", "fl-coord", 1, repoDir)[0]
	repo := coordSess.Repository
	coord := Key{Family: coordSess.Family, ID: coordSess.ID}

	head1 := strings.Repeat("1", 40)
	head2 := strings.Repeat("2", 40)
	head3 := strings.Repeat("3", 40)
	headLow := strings.Repeat("4", 40)
	headPending := strings.Repeat("5", 40)
	headInfra := strings.Repeat("6", 40)
	headPass := strings.Repeat("7", 40)

	// A non-blocking pending outcome before the first reject must NOT start first_review_at / age_seconds.
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-loop", HeadSHA: headPending, Source: "ci", Verdict: "pending",
	}); err != nil {
		t.Fatalf("pre-streak pending: %v", err)
	}
	now = now.Add(10 * time.Minute)

	// Round 1 blocking reject on head1 -> streak 1, state ok.
	it, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository:   repo,
		ItemKey:      "fix/1043-loop",
		HeadSHA:      head1,
		Source:       "preflight:security",
		Verdict:      "reject",
		Severity:     "high",
		Summary:      "round 1 reject",
		TouchedFiles: []string{"internal/core/pane_watch.go", "PROTOCOL.md"},
	})
	if err != nil {
		t.Fatalf("round 1: %v", err)
	}
	if it.Streak != 1 || it.State != FixLoopStateOK || it.Paused {
		t.Fatalf("round 1 = %+v, want streak=1 state=ok", it)
	}

	// Same-head rerun, Low-only reject, pending, and infra_error must NOT increment streak.
	for _, req := range []FixLoopRecordRequest{
		{Repository: repo, ItemKey: "fix/1043-loop", HeadSHA: head1, Source: "preflight:code", Verdict: "reject", Severity: "medium"},
		{Repository: repo, ItemKey: "fix/1043-loop", HeadSHA: headLow, Source: "preflight:wording", Verdict: "reject", Severity: "low"},
		{Repository: repo, ItemKey: "fix/1043-loop", HeadSHA: headPending, Source: "ci", Verdict: "pending"},
		{Repository: repo, ItemKey: "fix/1043-loop", HeadSHA: headInfra, Source: "preflight", Verdict: "infra_error"},
	} {
		it, err = s.RecordReviewOutcome(ctx, req)
		if err != nil {
			t.Fatalf("non-counting outcome %+v: %v", req, err)
		}
		if it.Streak != 1 || it.State != FixLoopStateOK {
			t.Fatalf("non-counting outcome changed streak/state: %+v", it)
		}
	}

	// Advance clock and record Round 2 blocking reject on head2 -> warn + repeated_files + 1 fix_loop_warn alert.
	now = now.Add(2 * time.Minute)
	it, err = s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository:   repo,
		ItemKey:      "fix/1043-loop",
		HeadSHA:      head2,
		Source:       "peer-review",
		Verdict:      "reject",
		Severity:     "medium",
		Summary:      "round 2 reject",
		TouchedFiles: []string{"internal/core/pane_watch.go", "docs/USAGE.md"},
	})
	if err != nil {
		t.Fatalf("round 2: %v", err)
	}
	if it.Streak != 2 || it.State != FixLoopStateWarn || it.Paused {
		t.Fatalf("round 2 = %+v, want streak=2 state=warn", it)
	}
	if !slices.Equal(it.RepeatedFiles, []string{"internal/core/pane_watch.go"}) {
		t.Fatalf("repeated_files = %v, want [internal/core/pane_watch.go]", it.RepeatedFiles)
	}
	if it.AgeSeconds != 120 {
		t.Fatalf("age_seconds = %d, want 120", it.AgeSeconds)
	}

	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo,
		ItemKey:    "fix/1043-loop",
		HeadSHA:    head2,
		Source:     "preflight:code",
		Verdict:    "reject",
		Severity:   "medium",
	}); err != nil {
		t.Fatalf("round 2 rerun: %v", err)
	}

	now = now.Add(2 * time.Minute)
	it, err = s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository:   repo,
		ItemKey:      "fix/1043-loop",
		HeadSHA:      head3,
		Source:       "preflight:security,code",
		Verdict:      "reject",
		Severity:     "high",
		Summary:      "round 3 reject",
		TouchedFiles: []string{"internal/core/pane_watch.go"},
	})
	if err != nil {
		t.Fatalf("round 3: %v", err)
	}
	if it.Streak != 3 || it.State != FixLoopStatePaused || !it.Paused {
		t.Fatalf("round 3 = %+v, want streak=3 state=paused", it)
	}
	forgedPassHead := strings.Repeat("f", 40)
	for _, src := range []string{"review_passed", "preflight", "preflight:code"} {
		stillPaused, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: repo, ItemKey: "fix/1043-loop", HeadSHA: forgedPassHead, Source: src, Verdict: "pass",
		})
		if err != nil {
			t.Fatalf("pass %s on paused item: %v", src, err)
		}
		if stillPaused.Streak != 3 || stillPaused.State != FixLoopStatePaused || !stillPaused.Paused {
			t.Fatalf("non-terminal pass %s cleared paused item: %+v, want streak=3 paused", src, stillPaused)
		}
	}

	rel, err := s.ReleaseFixLoop(ctx, FixLoopReleaseRequest{
		Caller:     coord,
		Repository: repo,
		ItemKey:    "fix/1043-loop",
		Reason:     "maintainer approved Option 1 scope simplification",
	})
	if err != nil {
		t.Fatalf("release: %v", err)
	}
	if rel.State != FixLoopStateOK || rel.Paused || rel.ResolvedBy != coordSess.Name || !slices.Contains(rel.BlockedHeads, head3) {
		t.Fatalf("release = %+v, want ok resolved_by=%s retaining blocked head %s", rel, coordSess.Name, head3)
	}
	// Release keeps the released head blocked so a same-head rerun does not count as round 1.
	rerunAfterRel, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-loop", HeadSHA: head3, Source: "preflight:code", Verdict: "reject", Severity: "high",
	})
	if err != nil || rerunAfterRel.Streak != 0 || rerunAfterRel.State != FixLoopStateOK {
		t.Fatalf("same-head rerun after release should not re-count: %+v err=%v", rerunAfterRel, err)
	}

	// Pass on an already-blocked head must NOT clear the streak.
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head1, Source: "peer-review", Verdict: "reject",
	}); err != nil {
		t.Fatalf("seed pass test: %v", err)
	}
	stillBlocked, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Caller: coord, Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head1, Source: "peer-review", Verdict: "pass",
	})
	if err != nil || stillBlocked.Streak != 1 {
		t.Fatalf("pass on already-blocked head must not clear streak: %+v err=%v", stillBlocked, err)
	}
	// Sub-lens pass (preflight:security) or unrelated-source pass (observer) on a new head must NOT clear a peer-review streak.
	subPass, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head2, Source: "preflight:security", Verdict: "pass",
	})
	if err != nil || subPass.Streak != 1 {
		t.Fatalf("sub-lens pass must not clear streak before sibling lens runs: %+v err=%v", subPass, err)
	}
	otherPass, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head2, Source: "observer", Verdict: "pass",
	})
	if err != nil || otherPass.Streak != 1 {
		t.Fatalf("unrelated-source pass must not clear peer-review streak: %+v err=%v", otherPass, err)
	}
	// Same-source pass (peer-review, without a caller) on an unblocked head clears the streak.
	afterSameSourcePass, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head2, Source: "peer-review", Verdict: "pass",
	})
	if err != nil || afterSameSourcePass.Streak != 0 || afterSameSourcePass.State != FixLoopStateOK || afterSameSourcePass.ResolvedBy != "" {
		t.Fatalf("same-source pass on unblocked head should clear streak with empty actor: %+v err=%v", afterSameSourcePass, err)
	}
	// Unknown severity counts as blocking; a same-source pass (preflight:code) on an unblocked head clears the streak.
	unk, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head3, Source: "preflight:code", Verdict: "reject", Severity: "unknown",
	})
	if err != nil || unk.Streak != 1 {
		t.Fatalf("unknown severity reject should count as blocking: %+v err=%v", unk, err)
	}
	sameSourcePass, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: headPass, Source: "preflight:code", Verdict: "pass",
	})
	if err != nil || sameSourcePass.Streak != 0 || sameSourcePass.State != FixLoopStateOK {
		t.Fatalf("same-source pass on unblocked head should clear streak: %+v err=%v", sameSourcePass, err)
	}
	// Aggregate family pass (preflight, no ':') on an unblocked head clears a preflight:code streak.
	head4 := strings.Repeat("8", 40)
	head5 := strings.Repeat("9", 40)
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head4, Source: "preflight:code", Verdict: "reject",
	}); err != nil {
		t.Fatalf("seed aggregate pass test: %v", err)
	}
	aggClear, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head5, Source: "preflight", Verdict: "pass",
	})
	if err != nil || aggClear.Streak != 0 || aggClear.State != FixLoopStateOK {
		t.Fatalf("aggregate preflight pass should clear preflight:code streak: %+v err=%v", aggClear, err)
	}
	// Terminal pr_merged pass clears even on a blocked head and retains blocked_heads so late reruns do not re-count.
	head6 := strings.Repeat("a", 40)
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head6, Source: "preflight:code", Verdict: "reject",
	}); err != nil {
		t.Fatalf("seed pr_merged test: %v", err)
	}
	mergedClear, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head6, Source: "pr_merged", Verdict: "pass",
	})
	if err != nil || mergedClear.Streak != 0 || mergedClear.State != FixLoopStateOK {
		t.Fatalf("pr_merged pass should clear even a blocked head: %+v err=%v", mergedClear, err)
	}
	lateRerun, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head6, Source: "refusal-review", Verdict: "reject",
	})
	if err != nil || lateRerun.Streak != 0 || lateRerun.State != FixLoopStateOK {
		t.Fatalf("late rerun on cleared blocked head should not re-count: %+v err=%v", lateRerun, err)
	}
	// Registered caller recording a pass on an unblocked head clears the streak and records actor.
	head7 := strings.Repeat("b", 40)
	head8 := strings.Repeat("c", 40)
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head7, Source: "peer-review", Verdict: "reject",
	}); err != nil {
		t.Fatalf("re-seed pass test: %v", err)
	}
	cleared, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Caller: coord, Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head8, Source: "peer-review", Verdict: "pass",
	})
	if err != nil {
		t.Fatalf("clear on peer-review pass: %v", err)
	}
	if cleared.Streak != 0 || cleared.State != FixLoopStateOK || cleared.ResolvedBy != coordSess.Name {
		t.Fatalf("expected peer-review pass on new head to clear streak and record actor, got %+v", cleared)
	}
	// Anonymous release clears an existing row with empty resolved_by.
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-anon-rel", HeadSHA: head1, Source: "preflight", Verdict: "reject",
	}); err != nil {
		t.Fatalf("seed anon release: %v", err)
	}
	anonRel, err := s.ReleaseFixLoop(ctx, FixLoopReleaseRequest{
		Repository: repo, ItemKey: "fix/1043-anon-rel",
	})
	if err != nil || anonRel.State != FixLoopStateOK || anonRel.ResolvedBy != "" || anonRel.ResolvedReason != "maintainer release" {
		t.Fatalf("anonymous release with default reason = %+v err=%v, want ok with default reason", anonRel, err)
	}

	// Parallel rotating lenses: a same-source pass on head B followed by a sibling-lens reject
	// on the same head B restores the streak to 2 (and on head C to 3 / paused), independent of arrival order.
	rotA := strings.Repeat("1", 39) + "a"
	rotB := strings.Repeat("2", 39) + "b"
	rotC := strings.Repeat("3", 39) + "c"
	rotD := strings.Repeat("4", 39) + "d"
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-rotate", HeadSHA: rotA, Source: "preflight:code", Verdict: "reject", Severity: "medium",
		TouchedFiles: []string{"common.go"},
	}); err != nil {
		t.Fatalf("rotate A: %v", err)
	}
	now = now.Add(5 * time.Minute)
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-rotate", HeadSHA: rotB, Source: "preflight:code", Verdict: "pass",
		TouchedFiles: []string{"current.go"},
	}); err != nil {
		t.Fatalf("rotate B code pass: %v", err)
	}
	rot2, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-rotate", HeadSHA: rotB, Source: "preflight:docs", Verdict: "reject", Severity: "medium",
		TouchedFiles: []string{"common.go", "current.go"},
	})
	if err != nil || rot2.Streak != 2 || rot2.State != FixLoopStateWarn || rot2.AgeSeconds != 300 || !slices.Equal(rot2.RepeatedFiles, []string{"common.go"}) {
		t.Fatalf("rotate B docs reject = %+v err=%v, want streak=2 warn age=300 repeated=[common.go]", rot2, err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-rotate", HeadSHA: rotC, Source: "preflight:docs", Verdict: "pass",
	}); err != nil {
		t.Fatalf("rotate C docs pass: %v", err)
	}
	rot3, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-rotate", HeadSHA: rotC, Source: "preflight:code", Verdict: "reject", Severity: "medium",
	})
	if err != nil || rot3.Streak != 3 || rot3.State != FixLoopStatePaused || !rot3.Paused {
		t.Fatalf("rotate C code reject = %+v err=%v, want streak=3 paused", rot3, err)
	}

	// Advancing to a newer head D closes the restore window on C so a late reject on C does not restore streak 3.
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-stale-restore", HeadSHA: rotA, Source: "preflight:code", Verdict: "reject", Severity: "high",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-stale-restore", HeadSHA: rotB, Source: "preflight:code", Verdict: "reject", Severity: "medium",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-stale-restore", HeadSHA: rotC, Source: "preflight:code", Verdict: "pass",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-stale-restore", HeadSHA: rotD, Source: "preflight:code", Verdict: "pass",
	}); err != nil {
		t.Fatal(err)
	}
	lateC, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-stale-restore", HeadSHA: rotC, Source: "preflight:docs", Verdict: "reject", Severity: "medium",
	})
	if err != nil || lateC.Streak != 1 || lateC.Paused {
		t.Fatalf("late reject on superseded head C = %+v err=%v, want streak=1 not paused", lateC, err)
	}

	// Non-counting outcomes and late results on an already-blocked head must NOT close the restore window.
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-late-older-head", HeadSHA: rotA, Source: "preflight:code", Verdict: "reject", Severity: "medium",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-late-older-head", HeadSHA: rotB, Source: "preflight:code", Verdict: "pass",
	}); err != nil {
		t.Fatal(err)
	}
	for _, nonAdvancing := range []FixLoopRecordRequest{
		{Repository: repo, ItemKey: "fix/1043-late-older-head", HeadSHA: rotA, Source: "preflight:docs", Verdict: "reject", Severity: "medium"},
		{Repository: repo, ItemKey: "fix/1043-late-older-head", HeadSHA: rotA, Source: "ci", Verdict: "pending"},
		{Repository: repo, ItemKey: "fix/1043-late-older-head", HeadSHA: rotC, Source: "ci", Verdict: "infra_error"},
		{Repository: repo, ItemKey: "fix/1043-late-older-head", HeadSHA: rotC, Source: "preflight:wording", Verdict: "reject", Severity: "low"},
	} {
		if _, err := s.RecordReviewOutcome(ctx, nonAdvancing); err != nil {
			t.Fatalf("non-advancing %+v: %v", nonAdvancing, err)
		}
	}
	restoredB, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-late-older-head", HeadSHA: rotB, Source: "preflight:docs", Verdict: "reject", Severity: "medium",
	})
	if err != nil || restoredB.Streak != 2 || restoredB.State != FixLoopStateWarn {
		t.Fatalf("sibling reject on B after late older-head outcomes = %+v err=%v, want streak=2 warn", restoredB, err)
	}
}

func TestFixLoopValidation(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	repo := filepath.Join(t.TempDir(), "repo.git")

	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "item", HeadSHA: "not-a-sha", Source: "preflight", Verdict: "reject",
	}); err != ErrInvalid {
		t.Fatalf("bad head sha: got %v, want ErrInvalid", err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: "owner/repo", ItemKey: "item", HeadSHA: strings.Repeat("a", 40), Source: "preflight", Verdict: "reject",
	}); err != ErrInvalid {
		t.Fatalf("non-absolute repository: got %v, want ErrInvalid", err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "item\ninjected", HeadSHA: strings.Repeat("a", 40), Source: "preflight", Verdict: "reject",
	}); err != ErrInvalid {
		t.Fatalf("newline in item_key: got %v, want ErrInvalid", err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "item", HeadSHA: strings.Repeat("a", 40), Source: "preflight bad", Verdict: "reject",
	}); err != ErrInvalid {
		t.Fatalf("whitespace in source: got %v, want ErrInvalid", err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "item", HeadSHA: strings.Repeat("a", 40), Source: "preflight", Verdict: "bogus",
	}); err != ErrInvalid {
		t.Fatalf("bad verdict: got %v, want ErrInvalid", err)
	}
	if _, err := s.ReleaseFixLoop(ctx, FixLoopReleaseRequest{
		Repository: repo, ItemKey: "missing-item", Reason: "no row",
	}); err != ErrMissing {
		t.Fatalf("release missing row: got %v, want ErrMissing", err)
	}
}

func TestFixLoopRepoCanonicalizationAndMissingRelease(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 12, 8, 30, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	repoRoot := testRepo(t)
	team := registerLaunchCohort(t, s, "agy", "coord-canon", 1, repoRoot)
	coordKey := Key{Family: team[0].Family, ID: team[0].ID}
	canonRepo, err := repository(ctx, repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	// Release on absent row returns ErrMissing instead of upserting a bogus ok row.
	if _, err := s.ReleaseFixLoop(ctx, FixLoopReleaseRequest{
		Caller: coordKey, Repository: repoRoot, ItemKey: "nonexistent", Reason: "test",
	}); err != ErrMissing {
		t.Fatalf("release absent row: got %v, want ErrMissing", err)
	}

	// Record using trailing-slash worktree root; status using .git/ and omitted repo with caller must all hit the same canonical row.
	h1 := strings.Repeat("a", 40)
	rec, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repoRoot + "/", ItemKey: "feat/canon", HeadSHA: h1, Source: "preflight:code", Verdict: "reject", Severity: "medium",
	})
	if err != nil {
		t.Fatalf("record via root/: %v", err)
	}
	if rec.Repository != canonRepo || rec.Streak != 1 {
		t.Fatalf("recorded repo=%q streak=%d, want %q streak=1", rec.Repository, rec.Streak, canonRepo)
	}

	st, err := s.FixLoopStatus(ctx, FixLoopStatusRequest{
		Caller: coordKey, ItemKey: "feat/canon",
	})
	if err != nil {
		t.Fatalf("status with omitted repo: %v", err)
	}
	if st.Item == nil || st.Item.Repository != canonRepo || st.Item.Streak != 1 {
		t.Fatalf("status mismatch: %+v", st.Item)
	}

	// Release with omitted repo clears the canonical row.
	rel, err := s.ReleaseFixLoop(ctx, FixLoopReleaseRequest{
		Caller: coordKey, ItemKey: "feat/canon", Reason: "approved",
	})
	if err != nil {
		t.Fatalf("release via session repo: %v", err)
	}
	if rel.Repository != canonRepo || rel.State != FixLoopStateOK || rel.ResolvedBy == "" {
		t.Fatalf("unexpected release result: %+v", rel)
	}
}

func TestFixLoopOutcomesPrunedToBound(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 12, 8, 40, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := filepath.Join(t.TempDir(), "prune.git")

	h := strings.Repeat("f", 40)
	for i := 0; i < fixLoopMaxOutcomesPerItem+10; i++ {
		if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: repo, ItemKey: "feat/prune", HeadSHA: h, Source: "preflight", Verdict: "pass",
		}); err != nil {
			t.Fatalf("record %d: %v", i, err)
		}
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM review_outcomes WHERE repository=? AND item_key=?`,
		repo, "feat/prune").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != fixLoopMaxOutcomesPerItem {
		t.Fatalf("review_outcomes count = %d, want %d", count, fixLoopMaxOutcomesPerItem)
	}
}

func TestFixLoopStorageBounds(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repo := filepath.Join(t.TempDir(), "bounds.git")

	// 1. Blocked heads per item is bounded to fixLoopMaxBlockedHeads while streak stays monotonic.
	var last FixLoopItem
	for i := 0; i < fixLoopMaxBlockedHeads+5; i++ {
		head := fmt.Sprintf("%040x", i+1)
		var err error
		last, err = s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: repo, ItemKey: "feat/many-heads", HeadSHA: head, Source: "preflight", Verdict: "reject",
		})
		if err != nil {
			t.Fatalf("blocked head %d: %v", i, err)
		}
	}
	if last.Streak != fixLoopMaxBlockedHeads+5 {
		t.Fatalf("streak = %d, want %d", last.Streak, fixLoopMaxBlockedHeads+5)
	}
	if len(last.BlockedHeads) != fixLoopMaxBlockedHeads {
		t.Fatalf("blocked_heads len = %d, want %d", len(last.BlockedHeads), fixLoopMaxBlockedHeads)
	}

	// 2. Oversize summary and file lists are truncated/dropped rather than rejected.
	bigFiles := make([]string, 0, fixLoopMaxFiles+10)
	bigFiles = append(bigFiles, strings.Repeat("x", fixLoopMaxFileBytes+20))
	for i := 0; i < fixLoopMaxFiles+8; i++ {
		bigFiles = append(bigFiles, fmt.Sprintf("dir/file-%03d.go", i))
	}
	trunc, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository:   repo,
		ItemKey:      "feat/round1-live",
		HeadSHA:      strings.Repeat("a", 40),
		Source:       "preflight:code",
		Verdict:      "reject",
		Summary:      strings.Repeat("s", fixLoopMaxSummaryBytes+100),
		TouchedFiles: bigFiles,
	})
	if err != nil || trunc.Streak != 1 || len(trunc.LastSummary) > fixLoopMaxSummaryBytes || len(trunc.LastTouched) > fixLoopMaxFiles {
		t.Fatalf("oversize summary/files should truncate cleanly: %+v err=%v", trunc, err)
	}

	// 3. Global fix_loop_state rows are bounded to fixLoopMaxItems, evicting streak=0 ok items first
	// along with their review_outcomes rows, while preserving both paused and streak=1 active items.
	head := strings.Repeat("b", 40)
	for i := 0; i < fixLoopMaxItems+10; i++ {
		now = now.Add(time.Second)
		if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: repo, ItemKey: fmt.Sprintf("item-%d", i), HeadSHA: head, Source: "preflight", Verdict: "pass",
		}); err != nil {
			t.Fatalf("item %d: %v", i, err)
		}
	}
	var stateCount int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM fix_loop_state`).Scan(&stateCount); err != nil {
		t.Fatal(err)
	}
	if stateCount != fixLoopMaxItems {
		t.Fatalf("fix_loop_state count = %d, want %d", stateCount, fixLoopMaxItems)
	}
	var orphaned int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM review_outcomes WHERE item_key='item-0'`).Scan(&orphaned); err != nil {
		t.Fatal(err)
	}
	if orphaned != 0 {
		t.Fatalf("evicted item-0 still has %d review_outcomes rows", orphaned)
	}
	// Active paused item feat/many-heads and streak=1 item feat/round1-live must survive streak=0 eviction.
	st, err := s.FixLoopStatus(ctx, FixLoopStatusRequest{Repository: repo, ItemKey: "feat/many-heads"})
	if err != nil || st.Item == nil || !st.Item.Paused {
		t.Fatalf("active paused item should survive ok-item eviction: %+v err=%v", st.Item, err)
	}
	st1, err := s.FixLoopStatus(ctx, FixLoopStatusRequest{Repository: repo, ItemKey: "feat/round1-live"})
	if err != nil || st1.Item == nil || st1.Item.Streak != 1 {
		t.Fatalf("active streak=1 item should survive streak=0 eviction: %+v err=%v", st1.Item, err)
	}

	for i := 0; i < fixLoopMaxItems+5; i++ {
		now = now.Add(time.Second)
		if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: repo, ItemKey: fmt.Sprintf("flood-reject-%d", i), HeadSHA: head, Source: "preflight:code", Verdict: "reject", Severity: "high",
		}); err != nil {
			t.Fatalf("flood reject %d: %v", i, err)
		}
	}
	stAfterFlood, err := s.FixLoopStatus(ctx, FixLoopStatusRequest{Repository: repo, ItemKey: "feat/many-heads"})
	if err != nil || stAfterFlood.Item == nil || !stAfterFlood.Item.Paused || stAfterFlood.Item.Streak != fixLoopMaxBlockedHeads+5 {
		t.Fatalf("paused item evicted by blocking-reject flood: %+v err=%v", stAfterFlood.Item, err)
	}

	sActive, _ := testStore(t)
	activeNow := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	sActive.now = func() time.Time { return activeNow }
	activeRepo := filepath.Join(t.TempDir(), "active.git")
	for i := 0; i < fixLoopMaxItems; i++ {
		activeNow = activeNow.Add(time.Second)
		if _, err := sActive.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: activeRepo,
			ItemKey:    fmt.Sprintf("active-%03d", i),
			HeadSHA:    fmt.Sprintf("%040x", i+1),
			Source:     "preflight:code",
			Verdict:    "reject",
			Severity:   "medium",
		}); err != nil {
			t.Fatalf("seed active %d: %v", i, err)
		}
	}
	activeNow = activeNow.Add(time.Second)
	if _, err := sActive.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: activeRepo,
		ItemKey:    "pending-zero",
		HeadSHA:    strings.Repeat("e", 40),
		Source:     "ci",
		Verdict:    "pending",
	}); err != nil {
		t.Fatalf("pending on 256 active store: %v", err)
	}
	var activeCount int
	if err := sActive.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM fix_loop_state WHERE streak=1`).Scan(&activeCount); err != nil {
		t.Fatal(err)
	}
	if activeCount != fixLoopMaxItems {
		t.Fatalf("active streak=1 count after pending = %d, want %d", activeCount, fixLoopMaxItems)
	}

	sFull, _ := testStore(t)
	fullNow := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	sFull.now = func() time.Time { return fullNow }
	fullRepo := filepath.Join(t.TempDir(), "full.git")
	for i := 0; i < fixLoopMaxItems; i++ {
		key := fmt.Sprintf("paused-%03d", i)
		for round := 0; round < 3; round++ {
			fullNow = fullNow.Add(time.Second)
			if _, err := sFull.RecordReviewOutcome(ctx, FixLoopRecordRequest{
				Repository: fullRepo,
				ItemKey:    key,
				HeadSHA:    fmt.Sprintf("%040x", i*10+round+1),
				Source:     "preflight:code",
				Verdict:    "reject",
				Severity:   "high",
			}); err != nil {
				t.Fatalf("seed paused %s round %d: %v", key, round, err)
			}
		}
	}
	fullNow = fullNow.Add(time.Second)
	if _, err := sFull.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: fullRepo,
		ItemKey:    "pending-new",
		HeadSHA:    strings.Repeat("f", 40),
		Source:     "ci",
		Verdict:    "pending",
	}); !errors.Is(err, ErrFixLoopFull) {
		t.Fatalf("new item on all-paused store: got %v, want ErrFixLoopFull", err)
	}
	oldestPaused, err := sFull.FixLoopStatus(ctx, FixLoopStatusRequest{Repository: fullRepo, ItemKey: "paused-000"})
	if err != nil || oldestPaused.Item == nil || !oldestPaused.Item.Paused || oldestPaused.Item.Streak != 3 {
		t.Fatalf("oldest paused item evicted by new item on saturated store: %+v err=%v", oldestPaused.Item, err)
	}
	var fullCount int
	if err := sFull.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM fix_loop_state`).Scan(&fullCount); err != nil {
		t.Fatal(err)
	}
	if fullCount != fixLoopMaxItems {
		t.Fatalf("saturated fix_loop_state count = %d, want %d", fullCount, fixLoopMaxItems)
	}
}

func TestFixLoopStatusScopesToCallerRepo(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	repoA := testRepo(t)
	repoB := filepath.Join(t.TempDir(), "other.git")
	sessA := registerLaunchCohort(t, s, "agy", "scope-a", 1, repoA)[0]
	callerA := Key{Family: sessA.Family, ID: sessA.ID}
	head := strings.Repeat("c", 40)

	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: sessA.Repository, ItemKey: "feat/a", HeadSHA: head, Source: "preflight", Verdict: "reject",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repoB, ItemKey: "feat/b", HeadSHA: head, Source: "preflight", Verdict: "reject",
	}); err != nil {
		t.Fatal(err)
	}
	st, err := s.FixLoopStatus(ctx, FixLoopStatusRequest{Caller: callerA})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Items) != 1 || st.Items[0].ItemKey != "feat/a" {
		t.Fatalf("status with caller and no repo = %+v, want only feat/a", st.Items)
	}
}

func TestFixLoopHTTPRoutes(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	d, err := Start(Config{StateDir: root, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	addr := d.Addresses()[0]
	secret, err := ClientSecret(root, addr)
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "http.git")
	head := strings.Repeat("d", 40)

	raw, err := Call(ctx, addr, secret, "/v1/fix-loop/record", FixLoopRecordRequest{
		Repository: repo, ItemKey: "feat/http", HeadSHA: head, Source: "preflight", Verdict: "reject", Severity: "high",
	})
	if err != nil {
		t.Fatalf("POST /v1/fix-loop/record: %v", err)
	}
	var recResp struct {
		OK      bool        `json:"ok"`
		FixLoop FixLoopItem `json:"fix_loop"`
	}
	if err := json.Unmarshal(raw, &recResp); err != nil || !recResp.OK || recResp.FixLoop.Streak != 1 {
		t.Fatalf("record response = %s err=%v", raw, err)
	}

	raw, err = Call(ctx, addr, secret, "/v1/fix-loop/status", FixLoopStatusRequest{
		Repository: repo, ItemKey: "feat/http",
	})
	if err != nil {
		t.Fatalf("POST /v1/fix-loop/status: %v", err)
	}
	var stResp struct {
		OK      bool                `json:"ok"`
		FixLoop FixLoopStatusResult `json:"fix_loop"`
	}
	if err := json.Unmarshal(raw, &stResp); err != nil || !stResp.OK || stResp.FixLoop.Item == nil || stResp.FixLoop.Item.Streak != 1 {
		t.Fatalf("status response = %s err=%v", raw, err)
	}

	// External /v1/fix-loop/record must reject terminal PR clear sources (pr_merged, pr_closed).
	for _, termSrc := range []string{"pr_merged", "pr_closed"} {
		if _, err := Call(ctx, addr, secret, "/v1/fix-loop/record", FixLoopRecordRequest{
			Repository: repo, ItemKey: "feat/http", HeadSHA: head, Source: termSrc, Verdict: "pass",
		}); err == nil {
			t.Fatalf("POST /v1/fix-loop/record accepted terminal source %q, want error", termSrc)
		}
	}

	// Agent /v1/fix-loop/release route must not exist.
	if _, err := Call(ctx, addr, secret, "/v1/fix-loop/release", FixLoopReleaseRequest{
		Repository: repo, ItemKey: "feat/http", Reason: "agent release",
	}); err == nil {
		t.Fatal("POST /v1/fix-loop/release unexpectedly succeeded, want error")
	}

	// Maintainer-authenticated /v1/maintainer/fix-loop-release requires a valid maintainer token
	// and commits an accepted audit record atomically with the release.
	if _, err := d.changeSecret(ctx, "set", testSecret); err != nil {
		t.Fatal(err)
	}
	if status, reply := post(t, addr, secret, "/v1/maintainer/fix-loop-release", map[string]any{
		"repository": repo, "item_key": "feat/http", "reason": "no token",
	}); status != 409 || reply["code"] != "maintainer_token_expired" {
		t.Fatalf("maintainer release without token: status=%d reply=%v, want 409 maintainer_token_expired", status, reply)
	}
	sessStatus, sessReply := post(t, addr, secret, "/v1/maintainer/session", map[string]any{
		"secret": testSecret, "client": "fix-loop-test",
	})
	tok, _ := sessReply["token"].(string)
	if sessStatus != 200 || tok == "" {
		t.Fatalf("maintainer session login: %d %v", sessStatus, sessReply)
	}
	relStatus, relReply := maintainerCall(t, d, secret, tok, "fix-loop-release", map[string]any{
		"repository": repo, "item_key": "feat/http", "reason": "maintainer release",
	})
	if relStatus != 200 || relReply["ok"] != true {
		t.Fatalf("POST /v1/maintainer/fix-loop-release: %d %v", relStatus, relReply)
	}
	resMap, _ := relReply["result"].(map[string]any)
	if resMap["state"] != FixLoopStateOK || resMap["resolved_by"] != "mcp:fix-loop-test" {
		t.Fatalf("maintainer release result = %v, want ok with resolved_by=mcp:fix-loop-test", resMap)
	}
	var auditCount int
	if err := d.store.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM audit WHERE action='fix-loop-release' AND result='accepted' AND target LIKE '%mcp:fix-loop-test%'`).
		Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("audit accepted fix-loop-release count = %d, want 1", auditCount)
	}
}

func TestFixLoopPushAlertsDedupAndRetry(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 14, 22, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	repoDir := testRepo(t)
	otherRepoDir := testRepo(t)

	coordASess := registerLaunchCohort(t, s, "agy", "coord-a", 1, repoDir)[0]
	coordBSess := registerLaunchCohort(t, s, "codex", "coord-b", 1, repoDir)[0]
	coordFilteredSess := registerLaunchCohort(t, s, "claude", "coord-filtered", 1, repoDir)[0]
	coordOtherSess := registerLaunchCohort(t, s, "grok", "coord-other", 1, otherRepoDir)[0]

	repo := coordASess.Repository
	coordA := Key{Family: coordASess.Family, ID: coordASess.ID}
	coordB := Key{Family: coordBSess.Family, ID: coordBSess.ID}
	coordFiltered := Key{Family: coordFilteredSess.Family, ID: coordFilteredSess.ID}
	coordOther := Key{Family: coordOtherSess.Family, ID: coordOtherSess.ID}

	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coordA, Action: "start", Kind: "team"}); err != nil {
		t.Fatalf("start coordA monitor: %v", err)
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coordB, Action: "start", Kind: "team", Kinds: []string{paneAlertFixLoopWarn, paneAlertPRFixLoop}}); err != nil {
		t.Fatalf("start coordB monitor: %v", err)
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coordFiltered, Action: "start", Kind: "team", Kinds: []string{paneAlertPermission}}); err != nil {
		t.Fatalf("start coordFiltered monitor: %v", err)
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coordOther, Action: "start", Kind: "team"}); err != nil {
		t.Fatalf("start coordOther monitor: %v", err)
	}

	var mu sync.Mutex
	failCoordB := true
	delivered := map[Key][]string{}
	s.monitor.mu.Lock()
	s.monitor.sendFixLoopAlert = func(_ context.Context, _ time.Time, recipient Key, body string) error {
		mu.Lock()
		defer mu.Unlock()
		if recipient == coordB && failCoordB {
			return errors.New("transient delivery failure")
		}
		delivered[recipient] = append(delivered[recipient], body)
		return nil
	}
	s.monitor.mu.Unlock()

	h1 := strings.Repeat("1", 40)
	h2 := strings.Repeat("2", 40)
	h3 := strings.Repeat("3", 40)
	h4 := strings.Repeat("4", 40)
	h5 := strings.Repeat("5", 40)

	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "feat/alerts", HeadSHA: h1, Source: "preflight:code", Verdict: "reject", Severity: "medium",
	}); err != nil {
		t.Fatalf("round 1: %v", err)
	}
	mu.Lock()
	if len(delivered) != 0 {
		t.Fatalf("round 1 emitted alerts: %+v", delivered)
	}
	mu.Unlock()

	// Round 2 (warn): coordA succeeds, coordB fails -> DB warn_alerted_streak stays 0.
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "feat/alerts", HeadSHA: h2, Source: "preflight:code", Verdict: "reject", Severity: "medium",
	}); err != nil {
		t.Fatalf("round 2: %v", err)
	}
	mu.Lock()
	if len(delivered[coordA]) != 1 || !strings.Contains(delivered[coordA][0], "[fix_loop_warn]") {
		t.Fatalf("coordA alerts after round 2 = %v, want 1 fix_loop_warn", delivered[coordA])
	}
	if len(delivered[coordB]) != 0 || len(delivered[coordFiltered]) != 0 || len(delivered[coordOther]) != 0 {
		t.Fatalf("unexpected alerts after round 2: %+v", delivered)
	}
	mu.Unlock()

	var warnStreak int
	if err := s.db.QueryRowContext(ctx, `SELECT warn_alerted_streak FROM fix_loop_state WHERE repository=? AND item_key=?`, repo, "feat/alerts").Scan(&warnStreak); err != nil {
		t.Fatal(err)
	}
	if warnStreak != 0 {
		t.Fatalf("warn_alerted_streak = %d while coordB delivery failed, want 0", warnStreak)
	}

	// Simulate a daemon restart before retry (clear in-memory cache), then clear coordB failure
	// and run monitor tick: coordB retries, coordA is NOT duplicated because fix_loop.alerted.v1 persisted.
	s.monitor.mu.Lock()
	s.monitor.fixLoopAlerted = nil
	s.monitor.fixLoopAlertedLoaded = false
	s.monitor.mu.Unlock()
	mu.Lock()
	failCoordB = false
	mu.Unlock()
	s.githubMonitorStep(ctx)

	mu.Lock()
	if len(delivered[coordA]) != 1 || len(delivered[coordB]) != 1 || !strings.Contains(delivered[coordB][0], "[fix_loop_warn]") {
		t.Fatalf("alerts after retry tick = A:%v B:%v, want 1 each", delivered[coordA], delivered[coordB])
	}
	mu.Unlock()
	if err := s.db.QueryRowContext(ctx, `SELECT warn_alerted_streak FROM fix_loop_state WHERE repository=? AND item_key=?`, repo, "feat/alerts").Scan(&warnStreak); err != nil {
		t.Fatal(err)
	}
	if warnStreak != 2 {
		t.Fatalf("warn_alerted_streak = %d after retry succeeded, want 2", warnStreak)
	}

	// Another tick and same-head rerun must not duplicate alerts.
	s.githubMonitorStep(ctx)
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "feat/alerts", HeadSHA: h2, Source: "preflight:code", Verdict: "reject", Severity: "medium",
	}); err != nil {
		t.Fatalf("same-head rerun: %v", err)
	}
	mu.Lock()
	if len(delivered[coordA]) != 1 || len(delivered[coordB]) != 1 {
		t.Fatalf("duplicate alerts after rerun/tick: A=%d B=%d", len(delivered[coordA]), len(delivered[coordB]))
	}
	mu.Unlock()

	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "feat/alerts", HeadSHA: h3, Source: "preflight:code", Verdict: "reject", Severity: "high",
	}); err != nil {
		t.Fatalf("round 3: %v", err)
	}
	mu.Lock()
	if len(delivered[coordA]) != 2 || !strings.Contains(delivered[coordA][1], "[pr_fix_loop]") ||
		len(delivered[coordB]) != 2 || !strings.Contains(delivered[coordB][1], "[pr_fix_loop]") {
		t.Fatalf("alerts after round 3 = A:%v B:%v", delivered[coordA], delivered[coordB])
	}
	mu.Unlock()

	h3b := strings.Repeat("6", 40)
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "feat/alerts", HeadSHA: h3b, Source: "preflight:code", Verdict: "reject", Severity: "high",
	}); err != nil {
		t.Fatalf("round 4: %v", err)
	}
	mu.Lock()
	if len(delivered[coordA]) != 2 || len(delivered[coordB]) != 2 {
		t.Fatalf("round 4 re-alerted within same pause episode: A=%d B=%d", len(delivered[coordA]), len(delivered[coordB]))
	}
	mu.Unlock()

	// Release and start a new episode: warn alert fires again for the new episode.
	if _, err := s.ReleaseFixLoop(ctx, FixLoopReleaseRequest{Repository: repo, ItemKey: "feat/alerts", Reason: "reset"}); err != nil {
		t.Fatalf("release: %v", err)
	}
	now = now.Add(time.Minute)
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "feat/alerts", HeadSHA: h4, Source: "preflight:code", Verdict: "reject", Severity: "medium",
	}); err != nil {
		t.Fatalf("new episode round 1: %v", err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "feat/alerts", HeadSHA: h5, Source: "preflight:code", Verdict: "reject", Severity: "medium",
	}); err != nil {
		t.Fatalf("new episode round 2: %v", err)
	}
	mu.Lock()
	if len(delivered[coordA]) != 3 || !strings.Contains(delivered[coordA][2], "[fix_loop_warn]") ||
		len(delivered[coordB]) != 3 || !strings.Contains(delivered[coordB][2], "[fix_loop_warn]") {
		t.Fatalf("alerts after new episode = A:%v B:%v", delivered[coordA], delivered[coordB])
	}
	if len(delivered[coordFiltered]) != 0 || len(delivered[coordOther]) != 0 {
		t.Fatalf("filtered or other-repo subscribers received alerts: %+v", delivered)
	}
	mu.Unlock()

	// Real atomic inbox + settings persistence path (no sendFixLoopAlert hook).
	s.monitor.mu.Lock()
	s.monitor.sendFixLoopAlert = nil
	s.monitor.mu.Unlock()
	h6 := strings.Repeat("7", 40)
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "feat/alerts", HeadSHA: h6, Source: "preflight:code", Verdict: "reject", Severity: "high",
	}); err != nil {
		t.Fatalf("real atomic pause alert: %v", err)
	}
	inboxRes, err := s.ReadInbox(ctx, coordA, 0, 10)
	if err != nil {
		t.Fatalf("inbox coordA: %v", err)
	}
	foundPause := false
	for _, m := range inboxRes.Messages {
		if strings.Contains(m.Body, "[pr_fix_loop]") && strings.Contains(m.Body, `item "feat/alerts"`) && strings.Contains(m.Body, `source "preflight:code"`) {
			foundPause = true
			break
		}
	}
	if !foundPause {
		t.Fatalf("coordA inbox missing atomic pr_fix_loop alert: %+v", inboxRes.Messages)
	}
}

func TestFixLoopPRMonitorTerminalClearGuards(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()

	// Verify readGitHubPR parses head.repo.full_name, base.ref, base.repo.full_name, base.repo.default_branch,
	// branch protection for non-default merged targets (e.g. develop when default_branch is main), and null head.repo.
	headSHA := strings.Repeat("a", 40)
	snapFork, err := readGitHubPR("rwcii/koinon", 42, func(args ...string) ([]byte, error) {
		if len(args) >= 2 && strings.Contains(args[1], "/branches/develop") {
			return []byte(`{"name":"develop","protected":true}`), nil
		}
		return []byte(`{"state":"closed","merged":true,"merged_at":"2026-12-14T22:15:00Z","head":{"sha":"` + headSHA + `","ref":"feat/same-branch","repo":{"full_name":"forkuser/koinon"}},"base":{"ref":"develop","repo":{"full_name":"rwcii/koinon","default_branch":"main"}}}`), nil
	})
	wantMergedAt := time.Date(2026, 12, 14, 22, 15, 0, 0, time.UTC).UnixMilli()
	if err != nil || snapFork.HeadRepo != "forkuser/koinon" || snapFork.BaseRepo != "rwcii/koinon" || snapFork.BaseRef != "develop" || snapFork.DefaultBranch != "main" || !snapFork.BaseProtected || snapFork.MergedAt != wantMergedAt || snapFork.HeadRef != "feat/same-branch" {
		t.Fatalf("readGitHubPR fork = %+v err=%v", snapFork, err)
	}
	snapDeletedFork, err := readGitHubPR("rwcii/koinon", 42, func(args ...string) ([]byte, error) {
		return []byte(`{"state":"closed","merged":false,"head":{"sha":"` + headSHA + `","ref":"feat/same-branch","repo":null},"base":{"ref":"develop","repo":{"full_name":"rwcii/koinon","default_branch":"main"}}}`), nil
	})
	if err != nil || snapDeletedFork.HeadRepo != "" || snapDeletedFork.BaseRepo != "rwcii/koinon" || snapDeletedFork.DefaultBranch != "main" || snapDeletedFork.BaseProtected {
		t.Fatalf("readGitHubPR deleted fork = %+v err=%v", snapDeletedFork, err)
	}

	s, _ := testStore(t)
	now := time.Date(2026, 12, 14, 22, 10, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	repoMatchDir := testRepo(t)
	repoOtherDir := testRepo(t)
	coordSess := registerLaunchCohort(t, s, "agy", "coord-pr", 1, repoMatchDir)[0]
	otherSess := registerLaunchCohort(t, s, "codex", "coord-other-pr", 1, repoOtherDir)[0]
	repoMatch := coordSess.Repository
	repoOther := otherSess.Repository
	coord := Key{Family: coordSess.Family, ID: coordSess.ID}

	h1 := strings.Repeat("1", 40)
	h2 := strings.Repeat("2", 40)
	h3 := strings.Repeat("3", 40)
	hOld := strings.Repeat("4", 40)
	hNew := strings.Repeat("5", 40)

	s.monitor.mu.Lock()
	s.monitor.originGitHubRepo = func(_ context.Context, gitDir string) string {
		switch gitDir {
		case repoMatch:
			return "rwcii/koinon"
		case repoOther:
			return "rwcii/other"
		default:
			return ""
		}
	}
	s.monitor.isGitAncestor = func(_ context.Context, gitDir, ancestor, descendant string) bool {
		return gitDir == repoMatch && ancestor == h2 && descendant == h3
	}
	s.monitor.mu.Unlock()

	seedWarn := func(repo, itemKey, first, second string) {
		t.Helper()
		for _, h := range []string{first, second} {
			if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
				Repository: repo, ItemKey: itemKey, HeadSHA: h, Source: "preflight:code", Verdict: "reject", Severity: "medium",
			}); err != nil {
				t.Fatalf("seed %s %s: %v", repo, itemKey, err)
			}
		}
	}

	seedWarn(repoMatch, "feat/same-branch", h1, h2)
	seedWarn(repoMatch, "pr:rwcii/koinon#42", h1, h2)
	seedWarn(repoMatch, "#42", h1, h2)
	seedWarn(repoMatch, "feat/reused-branch", h1, hNew)
	seedWarn(repoOther, "feat/same-branch", h1, h2)
	seedWarn(repoOther, "#42", h1, h2)

	mergedAfter := now.Add(time.Minute).UnixMilli()
	mergedBefore := now.Add(-time.Hour).UnixMilli()

	// 1. Fork PR merged into default branch at h2: clears pr:rwcii/koinon#42 and #42 in repoMatch, NOT bare branch feat/same-branch and NOT repoOther.
	s.clearFixLoopsForPRTerminal(ctx, coord, "rwcii/koinon", 42, prSnapshot{
		State: "closed", Merged: true, MergedAt: mergedAfter, HeadSHA: h2, HeadRef: "feat/same-branch",
		HeadRepo: "forkuser/koinon", BaseRef: "develop", BaseRepo: "rwcii/koinon", DefaultBranch: "develop",
	})
	checkState := func(repo, itemKey, wantState string) {
		t.Helper()
		res, err := s.FixLoopStatus(ctx, FixLoopStatusRequest{Repository: repo, ItemKey: itemKey})
		if err != nil || res.Item == nil {
			t.Fatalf("status %s %s: %+v err=%v", repo, itemKey, res, err)
		}
		if res.Item.State != wantState {
			t.Fatalf("status %s %s = %s (streak=%d), want %s", repo, itemKey, res.Item.State, res.Item.Streak, wantState)
		}
	}
	checkState(repoMatch, "pr:rwcii/koinon#42", FixLoopStateOK)
	checkState(repoMatch, "#42", FixLoopStateOK)
	checkState(repoMatch, "feat/same-branch", FixLoopStateWarn)
	checkState(repoOther, "feat/same-branch", FixLoopStateWarn)
	checkState(repoOther, "#42", FixLoopStateWarn)

	// 2. Late terminal snapshot on reused branch name (hNew is NOT an ancestor of hOld): must NOT clear.
	s.clearFixLoopsForPRTerminal(ctx, coord, "rwcii/koinon", 43, prSnapshot{
		State: "closed", Merged: true, MergedAt: mergedAfter, HeadSHA: hOld, HeadRef: "feat/reused-branch",
		HeadRepo: "rwcii/koinon", BaseRef: "develop", BaseRepo: "rwcii/koinon", DefaultBranch: "develop",
	})
	checkState(repoMatch, "feat/reused-branch", FixLoopStateWarn)

	// 2b. Unmerged close at round 2 (warn) must NOT clear (prevents close/reopen cycle bypass).
	s.clearFixLoopsForPRTerminal(ctx, coord, "rwcii/koinon", 43, prSnapshot{
		State: "closed", Merged: false, HeadSHA: hNew, HeadRef: "feat/reused-branch",
		HeadRepo: "rwcii/koinon", BaseRef: "develop", BaseRepo: "rwcii/koinon", DefaultBranch: "develop",
	})
	checkState(repoMatch, "feat/reused-branch", FixLoopStateWarn)

	// 3. Same-repo PR merged into default branch on descendant head h3 (h2 is ancestor of h3) via deliverPRUpdates: clears feat/same-branch in repoMatch only.
	if _, err := s.MonitorManage(ctx, MonitorRequest{Caller: coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 44}); err != nil {
		t.Fatalf("start PR monitor: %v", err)
	}
	pk := prMonitorKey{subscriber: coord, repo: "rwcii/koinon", pr: 44}
	s.monitor.mu.Lock()
	sub := s.monitor.prSubs[pk]
	s.monitor.mu.Unlock()
	s.deliverPRUpdates(ctx, now, pk, sub, prSnapshot{
		State: "closed", Merged: true, MergedAt: mergedAfter, HeadSHA: h3, HeadRef: "feat/same-branch",
		HeadRepo: "rwcii/koinon", BaseRef: "develop", BaseRepo: "rwcii/koinon", DefaultBranch: "develop",
	})
	checkState(repoMatch, "feat/same-branch", FixLoopStateOK)
	checkState(repoOther, "feat/same-branch", FixLoopStateWarn)

	// 4. In-transaction revalidation: stale ExpectedLastBlockedHead or stale ExpectedFirstReviewAt
	// (replacement-episode protection) must not clear the active episode.
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Caller:                  coord,
		Repository:              repoMatch,
		ItemKey:                 "feat/reused-branch",
		HeadSHA:                 hOld,
		Source:                  "pr_merged",
		Verdict:                 "pass",
		ExpectedLastBlockedHead: h2, // stale; current last_blocked_head is hNew
	}); err != nil {
		t.Fatalf("stale expected head clear: %v", err)
	}
	checkState(repoMatch, "feat/reused-branch", FixLoopStateWarn)
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Caller:                  coord,
		Repository:              repoMatch,
		ItemKey:                 "feat/reused-branch",
		HeadSHA:                 hNew,
		Source:                  "pr_merged",
		Verdict:                 "pass",
		ExpectedLastBlockedHead: hNew,
		ExpectedFirstReviewAt:   1, // stale episode timestamp; replacement-episode protection
	}); err != nil {
		t.Fatalf("stale expected episode clear: %v", err)
	}
	checkState(repoMatch, "feat/reused-branch", FixLoopStateWarn)

	// 5. Security: daemon pr_merged auto-clears apply only to unpaused streaks (streak < 3);
	// paused items (streak >= 3) must NOT be lifted by pr_closed or pr_merged (even into a
	// protected base branch or via a concurrent in-tx pr_merged call), and must write 0 accepted
	// fix-loop-terminal-clear audit entries.
	hPause1 := strings.Repeat("b", 40)
	hPause2 := strings.Repeat("c", 40)
	hPause3 := strings.Repeat("d", 40)
	var pausedItem FixLoopItem
	for _, h := range []string{hPause1, hPause2, hPause3} {
		var err error
		pausedItem, err = s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: repoMatch, ItemKey: "pr:rwcii/koinon#55", HeadSHA: h, Source: "preflight:code", Verdict: "reject", Severity: "high",
		})
		if err != nil {
			t.Fatalf("seed paused #55: %v", err)
		}
	}
	checkState(repoMatch, "pr:rwcii/koinon#55", FixLoopStatePaused)
	s.clearFixLoopsForPRTerminal(ctx, coord, "rwcii/koinon", 55, prSnapshot{
		State: "closed", Merged: false, HeadSHA: hPause3, HeadRef: "feat/paused-55",
		HeadRepo: "rwcii/koinon", BaseRef: "develop", BaseRepo: "rwcii/koinon", DefaultBranch: "main", BaseProtected: true,
	})
	checkState(repoMatch, "pr:rwcii/koinon#55", FixLoopStatePaused)
	s.clearFixLoopsForPRTerminal(ctx, coord, "rwcii/koinon", 55, prSnapshot{
		State: "closed", Merged: true, MergedAt: mergedAfter, HeadSHA: hPause3, HeadRef: "feat/paused-55",
		HeadRepo: "rwcii/koinon", BaseRef: "develop", BaseRepo: "rwcii/koinon", DefaultBranch: "main", BaseProtected: true,
	})
	checkState(repoMatch, "pr:rwcii/koinon#55", FixLoopStatePaused)
	// Transactional race guard: even a direct in-tx pr_merged pass with matching expected fields must not lift paused.
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Caller:                  coord,
		Repository:              repoMatch,
		ItemKey:                 "pr:rwcii/koinon#55",
		HeadSHA:                 hPause3,
		Source:                  "pr_merged",
		Verdict:                 "pass",
		Summary:                 "pr_merged rwcii/koinon#55 -> develop",
		ExpectedLastBlockedHead: hPause3,
		ExpectedFirstReviewAt:   pausedItem.FirstReviewAt,
	}); err != nil {
		t.Fatalf("direct pr_merged on paused #55: %v", err)
	}
	checkState(repoMatch, "pr:rwcii/koinon#55", FixLoopStatePaused)
	var pausedAuditCount int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM audit WHERE action='fix-loop-terminal-clear' AND result='accepted' AND target LIKE '%pr:rwcii/koinon#55%'`).
		Scan(&pausedAuditCount); err != nil {
		t.Fatal(err)
	}
	if pausedAuditCount != 0 {
		t.Fatalf("fix-loop-terminal-clear audit count for paused #55 = %d, want 0", pausedAuditCount)
	}

	// 6. Unpaused warn item (streak=2): unmerged pr_closed, unprotected non-default base, and
	// historical merged_at < first_review_at must NOT clear; pr_merged into a protected base
	// branch with merged_at >= first_review_at DOES clear and writes 1 accepted audit entry.
	for _, h := range []string{hPause1, hPause2} {
		if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: repoMatch, ItemKey: "pr:rwcii/koinon#56", HeadSHA: h, Source: "preflight:code", Verdict: "reject", Severity: "high",
		}); err != nil {
			t.Fatalf("seed warn #56: %v", err)
		}
	}
	checkState(repoMatch, "pr:rwcii/koinon#56", FixLoopStateWarn)
	s.clearFixLoopsForPRTerminal(ctx, coord, "rwcii/koinon", 56, prSnapshot{
		State: "closed", Merged: false, HeadSHA: hPause2, HeadRef: "feat/warn-56",
		HeadRepo: "rwcii/koinon", BaseRef: "develop", BaseRepo: "rwcii/koinon", DefaultBranch: "main", BaseProtected: true,
	})
	checkState(repoMatch, "pr:rwcii/koinon#56", FixLoopStateWarn)
	s.clearFixLoopsForPRTerminal(ctx, coord, "rwcii/koinon", 56, prSnapshot{
		State: "closed", Merged: true, MergedAt: mergedAfter, HeadSHA: hPause2, HeadRef: "feat/warn-56",
		HeadRepo: "rwcii/koinon", BaseRef: "scratch-base", BaseRepo: "rwcii/koinon", DefaultBranch: "main", BaseProtected: false,
	})
	checkState(repoMatch, "pr:rwcii/koinon#56", FixLoopStateWarn)
	s.clearFixLoopsForPRTerminal(ctx, coord, "rwcii/koinon", 56, prSnapshot{
		State: "closed", Merged: true, MergedAt: mergedBefore, HeadSHA: hPause2, HeadRef: "feat/warn-56",
		HeadRepo: "rwcii/koinon", BaseRef: "develop", BaseRepo: "rwcii/koinon", DefaultBranch: "main", BaseProtected: true,
	})
	checkState(repoMatch, "pr:rwcii/koinon#56", FixLoopStateWarn)
	s.clearFixLoopsForPRTerminal(ctx, coord, "rwcii/koinon", 56, prSnapshot{
		State: "closed", Merged: true, MergedAt: mergedAfter, HeadSHA: hPause2, HeadRef: "feat/warn-56",
		HeadRepo: "rwcii/koinon", BaseRef: "develop", BaseRepo: "rwcii/koinon", DefaultBranch: "main", BaseProtected: true,
	})
	checkState(repoMatch, "pr:rwcii/koinon#56", FixLoopStateOK)
	var termAuditCount int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM audit WHERE action='fix-loop-terminal-clear' AND result='accepted' AND target LIKE '%pr:rwcii/koinon#56%'`).
		Scan(&termAuditCount); err != nil {
		t.Fatal(err)
	}
	if termAuditCount != 1 {
		t.Fatalf("fix-loop-terminal-clear audit count = %d, want 1", termAuditCount)
	}
}

func TestFixLoopPendingWarnRetriedAfterPause(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repoDir := testRepo(t)
	coordASess := registerLaunchCohort(t, s, "claude", "coord-warn-a", 1, repoDir)[0]
	coordBSess := registerLaunchCohort(t, s, "codex", "coord-warn-b", 1, repoDir)[0]
	repo := coordASess.Repository
	coordA := Key{Family: coordASess.Family, ID: coordASess.ID}
	coordB := Key{Family: coordBSess.Family, ID: coordBSess.ID}
	for _, c := range []Key{coordA, coordB} {
		if _, err := s.MonitorManage(ctx, MonitorRequest{
			Caller: c, Action: "start", Kind: "team",
			Kinds: []string{paneAlertFixLoopWarn, paneAlertPRFixLoop},
		}); err != nil {
			t.Fatalf("monitor start %v: %v", c, err)
		}
	}

	var mu sync.Mutex
	failCoordB := true
	delivered := map[Key][]string{}
	s.monitor.mu.Lock()
	s.monitor.sendFixLoopAlert = func(_ context.Context, _ time.Time, subscriber Key, body string) error {
		mu.Lock()
		defer mu.Unlock()
		if subscriber == coordB && failCoordB {
			return errors.New("simulated coordB outage")
		}
		delivered[subscriber] = append(delivered[subscriber], body)
		return nil
	}
	s.monitor.mu.Unlock()

	h1 := strings.Repeat("1", 40)
	h2 := strings.Repeat("2", 40)
	h3 := strings.Repeat("3", 40)
	for _, h := range []string{h1, h2, h3} {
		if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: repo, ItemKey: "feat/warn-then-pause", HeadSHA: h, Source: "preflight:code", Verdict: "reject", Severity: "high",
		}); err != nil {
			t.Fatalf("record %s: %v", h[:8], err)
		}
	}

	mu.Lock()
	failCoordB = false
	mu.Unlock()
	s.githubMonitorStep(ctx)

	mu.Lock()
	aAlerts := append([]string(nil), delivered[coordA]...)
	bAlerts := append([]string(nil), delivered[coordB]...)
	mu.Unlock()

	countKind := func(msgs []string, kind string) int {
		n := 0
		for _, m := range msgs {
			if strings.Contains(m, "["+kind+"]") {
				n++
			}
		}
		return n
	}
	if countKind(aAlerts, paneAlertFixLoopWarn) != 1 || countKind(aAlerts, paneAlertPRFixLoop) != 1 {
		t.Fatalf("coordA alerts = %v, want 1 warn and 1 pause", aAlerts)
	}
	if countKind(bAlerts, paneAlertFixLoopWarn) != 1 || countKind(bAlerts, paneAlertPRFixLoop) != 1 {
		t.Fatalf("coordB alerts = %v, want 1 warn and 1 pause after recovery", bAlerts)
	}
	var warnStreak, pauseStreak int
	if err := s.db.QueryRowContext(ctx, `SELECT warn_alerted_streak, pause_alerted_streak FROM fix_loop_state WHERE repository=? AND item_key=?`, repo, "feat/warn-then-pause").Scan(&warnStreak, &pauseStreak); err != nil {
		t.Fatal(err)
	}
	if warnStreak == 0 || pauseStreak == 0 {
		t.Fatalf("alerted streaks = warn:%d pause:%d, want both non-zero", warnStreak, pauseStreak)
	}
}

func TestFixLoopPRTerminalClearRetriesUnknownBranchProtection(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repoDir := testRepo(t)
	coordSess := registerLaunchCohort(t, s, "claude", "coord-branch-prot", 1, repoDir)[0]
	coord2Sess := registerLaunchCohort(t, s, "codex", "coord-branch-prot-2", 1, repoDir)[0]
	repo := coordSess.Repository
	coord := Key{Family: coordSess.Family, ID: coordSess.ID}
	coord2 := Key{Family: coord2Sess.Family, ID: coord2Sess.ID}

	h1 := strings.Repeat("1", 40)
	h2 := strings.Repeat("2", 40)
	for _, key := range []string{"pr:rwcii/koinon#77", "pr:rwcii/koinon#78"} {
		for _, h := range []string{h1, h2} {
			if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
				Repository: repo, ItemKey: key, HeadSHA: h, Source: "preflight:code", Verdict: "reject", Severity: "high",
			}); err != nil {
				t.Fatalf("seed %s: %v", key, err)
			}
		}
	}

	if _, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 77,
	}); err != nil {
		t.Fatalf("monitor start #77: %v", err)
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coord2, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 77,
	}); err != nil {
		t.Fatalf("monitor start #77 coord2: %v", err)
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 78,
	}); err != nil {
		t.Fatalf("monitor start #78: %v", err)
	}

	mergedAtRFC := s.now().Add(time.Minute).UTC().Format(time.RFC3339)
	var mu sync.Mutex
	branchAttempts := 0
	s.monitor.mu.Lock()
	s.monitor.originGitHubRepo = func(_ context.Context, _ string) string { return "rwcii/koinon" }
	s.monitor.isGitAncestor = func(_ context.Context, _, _, _ string) bool { return true }
	s.monitor.fetchPR = func(_ context.Context, ghRepo string, pr int) (prSnapshot, error) {
		return readGitHubPR(ghRepo, pr, func(args ...string) ([]byte, error) {
			if len(args) >= 2 && strings.Contains(args[1], "/pulls/") {
				baseRef := "develop"
				if pr == 78 {
					baseRef = "scratch"
				}
				return []byte(fmt.Sprintf(`{"state":"closed","merged":true,"merged_at":%q,"head":{"sha":%q,"ref":"feat/x","repo":{"full_name":"rwcii/koinon"}},"base":{"ref":%q,"repo":{"full_name":"rwcii/koinon","default_branch":"main"}}}`, mergedAtRFC, h2, baseRef)), nil
			}
			if len(args) >= 2 && strings.HasSuffix(args[1], "/branches/develop") {
				mu.Lock()
				branchAttempts++
				attempt := branchAttempts
				mu.Unlock()
				if attempt == 1 {
					return nil, errors.New("simulated 503 on branch lookup")
				}
				return []byte(`{"protected":true}`), nil
			}
			if len(args) >= 2 && strings.HasSuffix(args[1], "/branches/scratch") {
				return []byte(`{"protected":false}`), nil
			}
			return nil, errors.New("unexpected gh call")
		})
	}
	s.monitor.mu.Unlock()

	// First tick: #77 branch lookup fails -> stays warn and queues retry; #78 verified unprotected -> stays warn, no retry.
	s.githubMonitorStep(ctx)

	st77, err := s.FixLoopStatus(ctx, FixLoopStatusRequest{Repository: repo, ItemKey: "pr:rwcii/koinon#77"})
	if err != nil || st77.Item == nil || st77.Item.State != FixLoopStateWarn {
		t.Fatalf("after failed lookup #77 = %+v err=%v, want warn", st77.Item, err)
	}
	st78, err := s.FixLoopStatus(ctx, FixLoopStatusRequest{Repository: repo, ItemKey: "pr:rwcii/koinon#78"})
	if err != nil || st78.Item == nil || st78.Item.State != FixLoopStateWarn {
		t.Fatalf("after verified unprotected #78 = %+v err=%v, want warn", st78.Item, err)
	}
	s.monitor.mu.Lock()
	pendingAfterTick1 := len(s.monitor.pendingPRClears)
	s.monitor.mu.Unlock()
	if pendingAfterTick1 != 1 {
		t.Fatalf("pendingPRClears after tick 1 = %d, want 1 (#77 only)", pendingAfterTick1)
	}

	// Second tick: #77 lookup recovers -> clears to ok; pending queue drains.
	s.githubMonitorStep(ctx)

	st77, err = s.FixLoopStatus(ctx, FixLoopStatusRequest{Repository: repo, ItemKey: "pr:rwcii/koinon#77"})
	if err != nil || st77.Item == nil || st77.Item.State != FixLoopStateOK {
		t.Fatalf("after lookup recovery #77 = %+v err=%v, want ok", st77.Item, err)
	}
	st78, err = s.FixLoopStatus(ctx, FixLoopStatusRequest{Repository: repo, ItemKey: "pr:rwcii/koinon#78"})
	if err != nil || st78.Item == nil || st78.Item.State != FixLoopStateWarn {
		t.Fatalf("after tick 2 #78 = %+v err=%v, want warn", st78.Item, err)
	}
	s.monitor.mu.Lock()
	pendingAfterTick2 := len(s.monitor.pendingPRClears)
	s.monitor.mu.Unlock()
	if pendingAfterTick2 != 0 {
		t.Fatalf("pendingPRClears after tick 2 = %d, want 0", pendingAfterTick2)
	}
	mu.Lock()
	totalBranchAttempts := branchAttempts
	mu.Unlock()
	if totalBranchAttempts != 2 {
		t.Fatalf("branch protection lookups across 2 ticks with 2 subscribers = %d, want 2 (coalesced per PR)", totalBranchAttempts)
	}
}

func TestFixLoopPRTerminalClearBoundsPermanentBranchErrorAndSkipsUnmatched(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repoDir := testRepo(t)
	coordSess := registerLaunchCohort(t, s, "claude", "coord-perm-err", 1, repoDir)[0]
	repo := coordSess.Repository
	coord := Key{Family: coordSess.Family, ID: coordSess.ID}

	h1 := strings.Repeat("1", 40)
	h2 := strings.Repeat("2", 40)
	for _, h := range []string{h1, h2} {
		if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: repo, ItemKey: "pr:rwcii/koinon#80", HeadSHA: h, Source: "preflight:code", Verdict: "reject", Severity: "high",
		}); err != nil {
			t.Fatalf("seed #80: %v", err)
		}
	}

	if _, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 79,
	}); err != nil {
		t.Fatalf("monitor start #79: %v", err)
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coord, Action: "start", Kind: "pr", Repo: "rwcii/koinon", PR: 80,
	}); err != nil {
		t.Fatalf("monitor start #80: %v", err)
	}

	mergedAtRFC := s.now().Add(time.Minute).UTC().Format(time.RFC3339)
	s.monitor.mu.Lock()
	s.monitor.originGitHubRepo = func(_ context.Context, _ string) string { return "rwcii/koinon" }
	s.monitor.isGitAncestor = func(_ context.Context, _, _, _ string) bool { return true }
	s.monitor.fetchPR = func(_ context.Context, ghRepo string, pr int) (prSnapshot, error) {
		return readGitHubPR(ghRepo, pr, func(args ...string) ([]byte, error) {
			if len(args) >= 2 && strings.Contains(args[1], "/pulls/") {
				return []byte(fmt.Sprintf(`{"state":"closed","merged":true,"merged_at":%q,"head":{"sha":%q,"ref":"feat/stacked","repo":{"full_name":"rwcii/koinon"}},"base":{"ref":"feat/deleted-parent","repo":{"full_name":"rwcii/koinon","default_branch":"main"}}}`, mergedAtRFC, h2)), nil
			}
			return nil, errors.New("404 branch deleted")
		})
	}
	s.monitor.mu.Unlock()

	s.githubMonitorStep(ctx)
	s.monitor.mu.Lock()
	if len(s.monitor.pendingPRClears) != 1 || s.monitor.pendingPRClears[0].pr != 80 {
		t.Fatalf("pendingPRClears after initial tick = %+v, want only #80 (skip unmatched #79)", s.monitor.pendingPRClears)
	}
	s.monitor.mu.Unlock()

	for i := 0; i < 10; i++ {
		s.githubMonitorStep(ctx)
	}
	s.monitor.mu.Lock()
	remaining := len(s.monitor.pendingPRClears)
	s.monitor.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("pendingPRClears after 10 retry ticks = %d, want 0 (bounded retry cap)", remaining)
	}
}

func TestFixLoopParallelRestoreDoesNotDuplicateWarnAlert(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repoDir := testRepo(t)
	coordSess := registerLaunchCohort(t, s, "claude", "coord-restore-dedup", 1, repoDir)[0]
	repo := coordSess.Repository
	coord := Key{Family: coordSess.Family, ID: coordSess.ID}
	if _, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coord, Action: "start", Kind: "team",
		Kinds: []string{paneAlertFixLoopWarn, paneAlertPRFixLoop},
	}); err != nil {
		t.Fatalf("monitor start: %v", err)
	}

	var mu sync.Mutex
	var alerts []string
	s.monitor.mu.Lock()
	s.monitor.sendFixLoopAlert = func(_ context.Context, _ time.Time, _ Key, body string) error {
		mu.Lock()
		alerts = append(alerts, body)
		mu.Unlock()
		return nil
	}
	s.monitor.mu.Unlock()

	h1 := strings.Repeat("a", 40)
	h2 := strings.Repeat("b", 40)
	h3 := strings.Repeat("c", 40)
	for _, h := range []string{h1, h2} {
		if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: repo, ItemKey: "feat/restore-alert", HeadSHA: h, Source: "preflight:code", Verdict: "reject", Severity: "high",
		}); err != nil {
			t.Fatalf("reject %s: %v", h[:8], err)
		}
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "feat/restore-alert", HeadSHA: h3, Source: "preflight", Verdict: "pass",
	}); err != nil {
		t.Fatalf("aggregate pass H3: %v", err)
	}
	it, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "feat/restore-alert", HeadSHA: h3, Source: "preflight:code", Verdict: "reject", Severity: "high",
	})
	if err != nil || it.State != FixLoopStatePaused || it.Streak != 3 {
		t.Fatalf("restore H3 = %+v err=%v, want streak=3 paused", it, err)
	}

	mu.Lock()
	warnCount, pauseCount := 0, 0
	for _, a := range alerts {
		if strings.Contains(a, "[fix_loop_warn]") {
			warnCount++
		}
		if strings.Contains(a, "[pr_fix_loop]") {
			pauseCount++
		}
	}
	mu.Unlock()
	if warnCount != 1 || pauseCount != 1 {
		t.Fatalf("alerts after restore = warn:%d pause:%d (%v), want 1 warn and 1 pause", warnCount, pauseCount, alerts)
	}
}

func TestFixLoopEvictionPrunesAlertedSetting(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	now := time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	repoDir := testRepo(t)
	coordSess := registerLaunchCohort(t, s, "claude", "coord-evict-alert", 1, repoDir)[0]
	repo := coordSess.Repository
	coord := Key{Family: coordSess.Family, ID: coordSess.ID}
	if _, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: coord, Action: "start", Kind: "team",
		Kinds: []string{paneAlertFixLoopWarn},
	}); err != nil {
		t.Fatalf("monitor start: %v", err)
	}
	s.monitor.mu.Lock()
	s.monitor.sendFixLoopAlert = func(_ context.Context, _ time.Time, _ Key, _ string) error { return nil }
	s.monitor.mu.Unlock()

	h1 := strings.Repeat("1", 40)
	h2 := strings.Repeat("2", 40)
	for _, h := range []string{h1, h2} {
		if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: repo, ItemKey: "feat/evict-me", HeadSHA: h, Source: "preflight:code", Verdict: "reject", Severity: "high",
		}); err != nil {
			t.Fatalf("seed evicted warn item: %v", err)
		}
	}
	ak := fixLoopAlertKey{subscriber: coord, repo: repo, itemKey: "feat/evict-me", kind: paneAlertFixLoopWarn}
	s.monitor.mu.Lock()
	_, existsBefore := s.monitor.fixLoopAlerted[ak]
	s.monitor.mu.Unlock()
	if !existsBefore {
		t.Fatalf("expected alert dedup entry before eviction")
	}

	for i := 0; i < fixLoopMaxItems; i++ {
		now = now.Add(time.Second)
		if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: repo, ItemKey: fmt.Sprintf("feat/filler-%03d", i), HeadSHA: h1, Source: "preflight:code", Verdict: "reject", Severity: "high",
		}); err != nil {
			t.Fatalf("seed filler %d: %v", i, err)
		}
	}

	s.monitor.mu.Lock()
	_, existsAfter := s.monitor.fixLoopAlerted[ak]
	s.monitor.mu.Unlock()
	if existsAfter {
		t.Fatalf("alert dedup entry leaked after item eviction")
	}
}
