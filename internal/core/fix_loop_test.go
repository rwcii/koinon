package core

import (
	"context"
	"slices"
	"strings"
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
		Repository: "/tmp/repo.git",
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

	// Round 1 blocking reject on head1 -> streak 1, state ok, 0 alerts.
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

	rel, err := s.ReleaseFixLoop(ctx, FixLoopReleaseRequest{
		Caller:     coord,
		Repository: repo,
		ItemKey:    "fix/1043-loop",
		Reason:     "maintainer approved Option 1 scope simplification",
	})
	if err != nil {
		t.Fatalf("release: %v", err)
	}
	if rel.State != FixLoopStateOK || rel.Paused || rel.ResolvedBy != coordSess.Name {
		t.Fatalf("release = %+v, want ok resolved_by=%s", rel, coordSess.Name)
	}

	// Author preflight pass between peer-review rejects must NOT reset the streak.
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head1, Source: "peer-review", Verdict: "reject",
	}); err != nil {
		t.Fatalf("seed pass test: %v", err)
	}
	afterPreflightPass, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head2, Source: "preflight", Verdict: "pass",
	})
	if err != nil || afterPreflightPass.Streak != 1 {
		t.Fatalf("preflight pass must not clear peer-review streak: %+v err=%v", afterPreflightPass, err)
	}
	// Pass on an already-blocked head must NOT clear the streak.
	stillBlocked, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Caller: coord, Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: head1, Source: "peer-review", Verdict: "pass",
	})
	if err != nil || stillBlocked.Streak != 1 {
		t.Fatalf("pass on already-blocked head must not clear streak: %+v err=%v", stillBlocked, err)
	}
	// Anonymous pass on a clearing source while streak > 0 must be refused (ErrInvalid).
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: headPass, Source: "peer-review", Verdict: "pass",
	}); err != ErrInvalid {
		t.Fatalf("anonymous clearing pass: got %v, want ErrInvalid", err)
	}
	// Registered caller recording peer-review pass on an unblocked head clears the streak and records actor.
	cleared, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Caller: coord, Repository: repo, ItemKey: "fix/1043-pass", HeadSHA: headPass, Source: "peer-review", Verdict: "pass",
	})
	if err != nil {
		t.Fatalf("clear on peer-review pass: %v", err)
	}
	if cleared.Streak != 0 || cleared.State != FixLoopStateOK || cleared.ResolvedBy != coordSess.Name {
		t.Fatalf("expected peer-review pass on new head to clear streak and record actor, got %+v", cleared)
	}
}

func TestFixLoopValidation(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)

	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: "/repo/.git", ItemKey: "item", HeadSHA: "not-a-sha", Source: "preflight", Verdict: "reject",
	}); err != ErrInvalid {
		t.Fatalf("bad head sha: got %v, want ErrInvalid", err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: "owner/repo", ItemKey: "item", HeadSHA: strings.Repeat("a", 40), Source: "preflight", Verdict: "reject",
	}); err != ErrInvalid {
		t.Fatalf("non-absolute repository: got %v, want ErrInvalid", err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: "/repo/.git", ItemKey: "item\ninjected", HeadSHA: strings.Repeat("a", 40), Source: "preflight", Verdict: "reject",
	}); err != ErrInvalid {
		t.Fatalf("newline in item_key: got %v, want ErrInvalid", err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: "/repo/.git", ItemKey: "item", HeadSHA: strings.Repeat("a", 40), Source: "preflight;rm", Verdict: "reject",
	}); err != ErrInvalid {
		t.Fatalf("shell metachar in source: got %v, want ErrInvalid", err)
	}
	if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: "/repo/.git", ItemKey: "item", HeadSHA: strings.Repeat("a", 40), Source: "preflight", Verdict: "bogus",
	}); err != ErrInvalid {
		t.Fatalf("bad verdict: got %v, want ErrInvalid", err)
	}
	if _, err := s.ReleaseFixLoop(ctx, FixLoopReleaseRequest{
		Repository: "/repo/.git", ItemKey: "item", Reason: "no caller",
	}); err != ErrInvalid {
		t.Fatalf("anonymous release: got %v, want ErrInvalid", err)
	}
	if _, err := s.ReleaseFixLoop(ctx, FixLoopReleaseRequest{
		Caller: Key{Family: "agy", ID: "unknown-session"}, Repository: "/repo/.git", ItemKey: "item", Reason: "unregistered caller",
	}); err != ErrMissing {
		t.Fatalf("unregistered caller release: got %v, want ErrMissing", err)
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

	h := strings.Repeat("f", 40)
	for i := 0; i < fixLoopMaxOutcomesPerItem+10; i++ {
		if _, err := s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: "/repo/prune/.git", ItemKey: "feat/prune", HeadSHA: h, Source: "preflight", Verdict: "pass",
		}); err != nil {
			t.Fatalf("record %d: %v", i, err)
		}
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM review_outcomes WHERE repository=? AND item_key=?`,
		"/repo/prune/.git", "feat/prune").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != fixLoopMaxOutcomesPerItem {
		t.Fatalf("review_outcomes count = %d, want %d", count, fixLoopMaxOutcomesPerItem)
	}
}
