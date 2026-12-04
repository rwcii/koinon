package core

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func setupWaitingPickupSuccessor(t *testing.T, f *cycleFixture, successorID string) (*CycleView, string, Key) {
	t.Helper()
	f.observe(t, f.k, 800, "synthetic-epoch-1")
	v := f.status(t, f.k)
	if v == nil || v.State != cycleWaitingReady {
		t.Fatalf("admit: %+v", v)
	}
	name := f.handoff(t, "claude", "2026-12-04-095500.md", "synthetic handoff")
	if _, err := f.s.ContextCycleReady(context.Background(), f.k, "synthetic-epoch-1", v.ID, v.Revision, name); err != nil {
		t.Fatalf("ready: %v", err)
	}
	f.step(t) // clear
	f.step(t) // reset_verified
	f.step(t) // waiting_pickup
	v = f.status(t, f.k)
	if v == nil || v.State != cycleWaitingPickup {
		t.Fatalf("waiting_pickup: %+v", v)
	}
	// Register the successor session in the requester's pinned host, pane, and participant address.
	successor := resetSuccessor(t, f)
	return v, name, successor
}

func TestContextCarryPendingDisplayAndGuard(t *testing.T) {
	f := newCycleFixture(t)
	v, name, successor := setupWaitingPickupSuccessor(t, f, "synthetic-carry-successor")

	now := f.s.now().UnixMilli()
	enables, err := f.s.contextEnables(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	succSession := f.reload(t, successor)

	// 1. During waiting_pickup, successor shows CarryPending=true with Managed.Role=="successor"
	//    and context_enables untouched.
	row := f.s.contextRowOf(succSession, enables[successor], now)
	if !row.CarryPending || row.Enable.Enabled || row.Managed == nil || row.Managed.ID != v.ID || row.Managed.Role != "successor" {
		t.Fatalf("pending successor row: %+v", row)
	}

	// 2. Dashboard Sessions page renders "carry pending" and omits the Enable button for that row.
	var pageBuf strings.Builder
	req := httptest.NewRequest("GET", "/dashboard/sessions", nil)
	data, err := (&Daemon{store: f.s, started: f.clock}).dashboardData(req, "sessions")
	if err != nil {
		t.Fatalf("dashboardData sessions: %v", err)
	}
	pages, err := dashboardTemplates()
	if err != nil {
		t.Fatalf("dashboardTemplates: %v", err)
	}
	if err := pages["sessions"].ExecuteTemplate(&pageBuf, "page", dashboardPage{View: "sessions", Title: "Sessions", Views: dashboardViews, Now: f.clock, CSRF: "test-csrf", Data: data}); err != nil {
		t.Fatalf("render sessions: %v", err)
	}
	body := pageBuf.String()
	if !strings.Contains(body, "carry pending (waiting for pickup completion)") {
		t.Fatalf("sessions page missing carry pending:\n%s", body)
	}
	// Find the successor's <tr> block and verify no Enable handoff button appears in it.
	idx := strings.Index(body, succSession.Name)
	if idx < 0 {
		t.Fatalf("successor %s not found on sessions page", succSession.Name)
	}
	trEnd := strings.Index(body[idx:], "</tr>")
	if trEnd < 0 || strings.Contains(body[idx:idx+trEnd], "Enable handoff") {
		t.Fatalf("pending successor row must not render Enable handoff button:\n%s", body[idx:idx+trEnd])
	}

	// 3. Attempting to enable the pending successor refuses with cycle_carry_pending.
	if _, err := f.s.SetContextEnableNow(roomCtx("context-enable"), succSession.Name, true); !errors.Is(err, ErrCycleCarryPending) {
		t.Fatalf("SetContextEnableNow on pending successor: got %v, want ErrCycleCarryPending", err)
	}
	if _, err := f.s.SetContextEnable(roomCtx("context-enable"), succSession.Name, succSession.Revision, 0, true); !errors.Is(err, ErrCycleCarryPending) {
		t.Fatalf("SetContextEnable on pending successor: got %v, want ErrCycleCarryPending", err)
	}

	// 4. Completing pickup carries Enable to the successor and clears CarryPending.
	if _, err := f.s.ContextCyclePickup(context.Background(), successor, "synthetic-epoch-2", v.ID, v.Revision, name, "resumed_next_turn", "restored"); err != nil {
		t.Fatalf("ContextCyclePickup: %v", err)
	}
	enables, err = f.s.contextEnables(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	row = f.s.contextRowOf(f.reload(t, successor), enables[successor], f.s.now().UnixMilli())
	if row.CarryPending || !row.Enable.Enabled {
		t.Fatalf("after pickup completion: %+v", row)
	}
}

func TestContextCarryPendingClearsOnPickupTimeout(t *testing.T) {
	f := newCycleFixture(t)
	v, _, successor := setupWaitingPickupSuccessor(t, f, "synthetic-timeout-successor")

	// Expire waiting_pickup -> cycle fails with waiting_pickup_timeout (PDR 006 Decision 2).
	f.clock = f.clock.Add(cyclePickupWait + time.Second)
	if _, err := fixtureExec(f.s, `UPDATE sessions SET expires_at=? WHERE family='claude' AND id=? AND retired_at=0`, f.clock.Add(time.Hour).UnixMilli(), successor.ID); err != nil {
		t.Fatal(err)
	}
	f.step(t)

	enables, err := f.s.contextEnables(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	succSession := f.reload(t, successor)
	row := f.s.contextRowOf(succSession, enables[successor], f.s.now().UnixMilli())
	if row.CarryPending || row.Enable.Enabled {
		t.Fatalf("after waiting_pickup_timeout: CarryPending=%v Enabled=%v (cycle %s)", row.CarryPending, row.Enable.Enabled, v.ID)
	}
	// Maintainer can now enable the successor normally.
	if got, err := f.s.SetContextEnableNow(roomCtx("context-enable"), succSession.Name, true); err != nil || !got.Enabled {
		t.Fatalf("re-enable after timeout: %+v %v", got, err)
	}
}
