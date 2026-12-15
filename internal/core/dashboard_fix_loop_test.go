package core

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestDashboardFixLoopBadgesAndRelease(t *testing.T) {
	parallelTest(t)
	d, root := startTestDaemon(t)
	client := newActionClient(t, d, root)
	ctx := context.Background()

	repoADir := testRepo(t)
	repoBDir := testRepo(t)
	sessA := join(t, d.store, "claude", "fl-dash-a", repoADir)
	sessB := join(t, d.store, "codex", "fl-dash-b", repoBDir)
	repoA := sessA.Repository
	repoB := sessB.Repository

	h1 := strings.Repeat("1", 40)
	h2 := strings.Repeat("2", 40)
	h3 := strings.Repeat("3", 40)

	for _, h := range []string{h1, h2, h3} {
		if _, err := d.store.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository:   repoA,
			ItemKey:      "feat/shared-key",
			HeadSHA:      h,
			Source:       "preflight:code",
			Verdict:      "reject",
			Severity:     "high",
			TouchedFiles: []string{"internal/core/fix_loop.go"},
		}); err != nil {
			t.Fatalf("seed repoA shared-key %s: %v", h[:8], err)
		}
		if _, err := d.store.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository:   repoB,
			ItemKey:      "feat/shared-key",
			HeadSHA:      h,
			Source:       "preflight:security",
			Verdict:      "reject",
			Severity:     "high",
			TouchedFiles: []string{"internal/core/monitor.go"},
		}); err != nil {
			t.Fatalf("seed repoB shared-key %s: %v", h[:8], err)
		}
	}
	for _, h := range []string{h1, h2} {
		if _, err := d.store.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Repository: repoA,
			ItemKey:    "feat/warn-a",
			HeadSHA:    h,
			Source:     "preflight:standards",
			Verdict:    "reject",
			Severity:   "medium",
		}); err != nil {
			t.Fatalf("seed repoA warn-a %s: %v", h[:8], err)
		}
	}

	att := dashboardDo(t, d, "GET", "/dashboard/attention", client.cookie, nil, nil)
	if att.status != http.StatusOK {
		t.Fatalf("GET /dashboard/attention status = %d, want 200", att.status)
	}
	for _, want := range []string{
		"Fix loops (3)",
		"paused · round 3",
		"warn · round 2",
		"feat/shared-key",
		"feat/warn-a",
		"preflight:code",
		"preflight:security",
		"internal/core/fix_loop.go",
		"/dashboard/actions/fix-loop-release",
	} {
		if !strings.Contains(att.body, want) {
			t.Fatalf("GET /dashboard/attention missing %q", want)
		}
	}

	teams := dashboardDo(t, d, "GET", "/dashboard/teams", client.cookie, nil, nil)
	if teams.status != http.StatusOK {
		t.Fatalf("GET /dashboard/teams status = %d, want 200", teams.status)
	}
	if !strings.Contains(teams.body, "2 fix loops") || !strings.Contains(teams.body, "1 fix loop") {
		t.Fatalf("GET /dashboard/teams missing per-repo fix loop counts")
	}

	detailA := dashboardDo(t, d, "GET", "/dashboard/teams?"+url.Values{"repo": {repoA}}.Encode(), client.cookie, nil, nil)
	if detailA.status != http.StatusOK {
		t.Fatalf("GET /dashboard/teams repoA status = %d, want 200", detailA.status)
	}
	if !strings.Contains(detailA.body, "Fix loops (2)") || !strings.Contains(detailA.body, "feat/warn-a") || strings.Contains(detailA.body, "preflight:security") || strings.Contains(detailA.body, "/dashboard/actions/fix-loop-release") {
		t.Fatalf("GET /dashboard/teams repoA did not scope read-only fix loops to repoA")
	}

	detailB := dashboardDo(t, d, "GET", "/dashboard/teams?"+url.Values{"repo": {repoB}}.Encode(), client.cookie, nil, nil)
	if detailB.status != http.StatusOK {
		t.Fatalf("GET /dashboard/teams repoB status = %d, want 200", detailB.status)
	}
	if !strings.Contains(detailB.body, "Fix loops (1)") || !strings.Contains(detailB.body, "preflight:security") || strings.Contains(detailB.body, "feat/warn-a") {
		t.Fatalf("GET /dashboard/teams repoB did not scope fix loops to repoB")
	}

	beforeA, err := d.store.FixLoopStatus(ctx, FixLoopStatusRequest{Repository: repoA, ItemKey: "feat/shared-key"})
	if err != nil || beforeA.Item == nil || beforeA.Item.UpdatedAt <= 0 {
		t.Fatalf("beforeA status = %+v err=%v", beforeA, err)
	}
	updatedAtStr := strconv.FormatInt(beforeA.Item.UpdatedAt, 10)

	unauth := dashboardDo(t, d, "POST", "/dashboard/actions/fix-loop-release", "", client.sameOrigin, url.Values{
		"csrf":       {client.csrf},
		"repository": {repoA},
		"item_key":   {"feat/shared-key"},
		"updated_at": {updatedAtStr},
	})
	if unauth.status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST status = %d, want 401", unauth.status)
	}

	badOrigin := dashboardDo(t, d, "POST", "/dashboard/actions/fix-loop-release", client.cookie, func(r *http.Request) {
		r.Header.Set("Origin", "http://evil.example")
	}, url.Values{
		"csrf":       {client.csrf},
		"repository": {repoA},
		"item_key":   {"feat/shared-key"},
		"updated_at": {updatedAtStr},
	})
	if badOrigin.status != http.StatusForbidden {
		t.Fatalf("cross-origin POST status = %d, want 403", badOrigin.status)
	}

	badCSRF := dashboardDo(t, d, "POST", "/dashboard/actions/fix-loop-release", client.cookie, client.sameOrigin, url.Values{
		"csrf":       {"wrong-token"},
		"repository": {repoA},
		"item_key":   {"feat/shared-key"},
		"updated_at": {updatedAtStr},
	})
	if badCSRF.status != http.StatusForbidden {
		t.Fatalf("bad CSRF POST status = %d, want 403", badCSRF.status)
	}

	if code := client.do("fix-loop-release", url.Values{
		"repository": {repoA + "\nforged"},
		"item_key":   {"feat/shared-key"},
		"updated_at": {updatedAtStr},
	}); code != "invalid_request" {
		t.Fatalf("invalid repository notice = %q, want invalid_request", code)
	}

	if code := client.do("fix-loop-release", url.Values{
		"repository": {repoA},
		"item_key":   {"feat/shared-key"},
		"updated_at": {strconv.FormatInt(beforeA.Item.UpdatedAt-1, 10)},
	}); code != "fix_loop_not_found" {
		t.Fatalf("stale updated_at notice = %q, want fix_loop_not_found", code)
	}

	form := url.Values{
		"csrf":       {client.csrf},
		"repository": {repoA},
		"item_key":   {"feat/shared-key"},
		"updated_at": {updatedAtStr},
		"reason":     {"maintainer cleared repoA"},
	}
	res := dashboardDo(t, d, "POST", "/dashboard/actions/fix-loop-release", client.cookie, client.sameOrigin, form)
	loc, err := url.Parse(res.header.Get("Location"))
	if res.status != http.StatusSeeOther || err != nil {
		t.Fatalf("release POST = %d loc=%q err=%v", res.status, res.header.Get("Location"), err)
	}
	if loc.Path != "/dashboard/attention" || loc.Query().Get("notice") != "fix_loop_released" {
		t.Fatalf("release redirect = %q, want /dashboard/attention?notice=fix_loop_released", res.header.Get("Location"))
	}

	stA, err := d.store.FixLoopStatus(ctx, FixLoopStatusRequest{Repository: repoA, ItemKey: "feat/shared-key"})
	if err != nil || stA.Item == nil {
		t.Fatalf("status repoA: %+v err=%v", stA, err)
	}
	if stA.Item.State != FixLoopStateOK || stA.Item.Streak != 0 || stA.Item.Paused {
		t.Fatalf("repoA after release = %+v, want ok streak=0", stA.Item)
	}
	if stA.Item.ResolvedBy == "" || stA.Item.ResolvedReason != "maintainer cleared repoA" {
		t.Fatalf("repoA attribution = by:%q reason:%q, want non-empty dashboard origin and reason", stA.Item.ResolvedBy, stA.Item.ResolvedReason)
	}
	if len(stA.Item.BlockedHeads) != 3 {
		t.Fatalf("repoA blocked_heads after release = %v, want 3 retained heads", stA.Item.BlockedHeads)
	}

	stB, err := d.store.FixLoopStatus(ctx, FixLoopStatusRequest{Repository: repoB, ItemKey: "feat/shared-key"})
	if err != nil || stB.Item == nil || stB.Item.State != FixLoopStatePaused || stB.Item.Streak != 3 {
		t.Fatalf("repoB after repoA release = %+v err=%v, want still paused streak=3", stB.Item, err)
	}

	recheck, err := d.store.RecordReviewOutcome(ctx, FixLoopRecordRequest{
		Repository: repoA, ItemKey: "feat/shared-key", HeadSHA: h3, Source: "preflight:code", Verdict: "reject", Severity: "high",
	})
	if err != nil || recheck.Streak != 0 || recheck.State != FixLoopStateOK {
		t.Fatalf("retained head rerun after dashboard release = %+v err=%v, want ok streak=0", recheck, err)
	}

	var auditTarget string
	if err := d.store.db.QueryRowContext(ctx,
		`SELECT target FROM audit WHERE action='fix-loop-release' AND result='accepted'`).Scan(&auditTarget); err != nil {
		t.Fatalf("expected accepted fix-loop-release audit row: %v", err)
	}
	if !strings.Contains(auditTarget, repoA+" feat/shared-key") {
		t.Fatalf("accepted fix-loop-release audit target = %q, want substring %q", auditTarget, repoA+" feat/shared-key")
	}

	if code := client.do("fix-loop-release", url.Values{
		"repository": {repoA},
		"item_key":   {"feat/shared-key"},
		"updated_at": {strconv.FormatInt(stA.Item.UpdatedAt, 10)},
		"reason":     {"second release on ok row"},
	}); code != "fix_loop_not_found" {
		t.Fatalf("re-release ok row notice = %q, want fix_loop_not_found", code)
	}
	afterReRelease, err := d.store.FixLoopStatus(ctx, FixLoopStatusRequest{Repository: repoA, ItemKey: "feat/shared-key"})
	if err != nil || afterReRelease.Item == nil || afterReRelease.Item.ResolvedReason != "maintainer cleared repoA" {
		t.Fatalf("re-release overwrote resolved_reason: %+v err=%v", afterReRelease.Item, err)
	}
	var acceptedCount int
	if err := d.store.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM audit WHERE action='fix-loop-release' AND result='accepted'`).Scan(&acceptedCount); err != nil {
		t.Fatal(err)
	}
	if acceptedCount != 1 {
		t.Fatalf("accepted fix-loop-release audit count after refused ok re-release = %d, want 1", acceptedCount)
	}
}
