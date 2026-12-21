package core

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBulkContextOnProbesWithinWriteWindow(t *testing.T) {
	d, root := startTestDaemon(t)
	client := newActionClient(t, d, root)
	form := url.Values{"action": {"context-on"}, "csrf": {client.csrf}}
	sessions := make([]Session, bulkLimit)
	for i := range sessions {
		x := join(t, d.store, "agy", fmt.Sprintf("synthetic-bulk-%d", i), "")
		sessions[i] = x
		revision := x.Revision
		if i == 2 {
			revision++
		}
		form.Add("s", x.Family+":"+x.ID+":"+strconv.FormatInt(revision, 10))
		form.Set("enable:"+x.Family+":"+x.ID, "0")
	}

	// At the selection limit these probes would take 11s in the old serial loop.
	failed := sessions[1].ID
	var active, peak atomic.Int32
	prior := contextCycleProbe
	t.Cleanup(func() { contextCycleProbe = prior })
	contextCycleProbe = func(_ *Store, ctx context.Context, k Key) CycleProbe {
		count := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); count > old && !peak.CompareAndSwap(old, count); old = peak.Load() {
		}
		timer := time.NewTimer(110 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return CycleProbe{}
		case <-timer.C:
		}
		if k.ID == failed {
			return CycleProbe{Reason: "host_unpinned"}
		}
		return CycleProbe{Entry: "koinon-pickup"}
	}

	start := time.Now()
	res := dashboardDo(t, d, "POST", "/dashboard/actions/bulk", client.cookie, client.sameOrigin, form)
	if elapsed := time.Since(start); elapsed >= 8*time.Second {
		t.Fatalf("bulk context-on took %s", elapsed)
	}
	if n := peak.Load(); n < 2 || n > dashboardReadWorkers {
		t.Fatalf("peak probe concurrency = %d", n)
	}
	location, err := url.Parse(res.header.Get("Location"))
	if err != nil || res.status != http.StatusSeeOther || location.Query().Get("notice") != "bulk_partial" {
		t.Fatalf("bulk result: %d %q %v", res.status, res.header.Get("Location"), err)
	}
	refused := location.Query()["refused"]
	want := []string{sessions[1].Name + "=context_cycle_unavailable", sessions[2].Name + "=revision_changed"}
	if !slices.Equal(refused, want) || !d.auth.validRefusal(refused, location.Query().Get("refused_sig")) {
		t.Fatalf("expected the signed refusals %v, got %v", want, refused)
	}

	ctx := context.Background()
	enables, err := d.store.contextEnables(ctx)
	if err != nil {
		t.Fatal(err)
	}
	records, err := d.store.db.QueryContext(ctx, "SELECT target, result, reason FROM audit WHERE action='context-enable' ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer records.Close()
	for i, x := range sessions {
		enabled := i != 1 && i != 2
		if got := enables[Key{x.Family, x.ID}].Enabled; got != enabled {
			t.Fatalf("session %q Enable = %v, want %v", x.ID, got, enabled)
		}
		if !records.Next() {
			t.Fatalf("missing audit row %d: %v", i, records.Err())
		}
		var target, result, reason string
		if err := records.Scan(&target, &result, &reason); err != nil {
			t.Fatal(err)
		}
		if enabled {
			if target != "context enable "+x.Name+" on revision 1 by dashboard" || result != "accepted" || reason != "" {
				t.Fatalf("unexpected audit row %d: %q %q %q", i, target, result, reason)
			}
		} else if target != x.Family+":"+x.ID+" by dashboard" || result != "refused" ||
			reason != strings.SplitN(want[i-1], "=", 2)[1] {
			t.Fatalf("unexpected refusal audit row %d: %q %q %q", i, target, result, reason)
		}
	}
	if records.Next() || records.Err() != nil {
		t.Fatalf("unexpected additional audit rows or error: %v", records.Err())
	}
}

func TestBulkContextOnRefusesProbeAtDeadline(t *testing.T) {
	d, root := startTestDaemon(t)
	client := newActionClient(t, d, root)
	fast := join(t, d.store, "agy", "synthetic-fast", "")
	slow := join(t, d.store, "agy", "synthetic-slow", "")
	stale := join(t, d.store, "agy", "synthetic-stale", "")
	form := url.Values{"action": {"context-on"}, "csrf": {client.csrf}}
	for _, x := range []Session{fast, slow, stale} {
		revision := x.Revision
		if x.ID == stale.ID {
			revision++
		}
		form.Add("s", x.Family+":"+x.ID+":"+strconv.FormatInt(revision, 10))
		form.Set("enable:"+x.Family+":"+x.ID, "0")
	}
	prior := contextCycleProbe
	t.Cleanup(func() { contextCycleProbe = prior })
	contextCycleProbe = func(_ *Store, ctx context.Context, k Key) CycleProbe {
		if k.ID != fast.ID {
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Second):
			}
		}
		return CycleProbe{Entry: "koinon-pickup"}
	}

	start := time.Now()
	res := dashboardDo(t, d, "POST", "/dashboard/actions/bulk", client.cookie, client.sameOrigin, form)
	if elapsed := time.Since(start); elapsed >= 8*time.Second {
		t.Fatalf("bulk context-on took %s", elapsed)
	}
	location, err := url.Parse(res.header.Get("Location"))
	if err != nil || res.status != http.StatusSeeOther || location.Query().Get("notice") != "bulk_partial" {
		t.Fatalf("bulk result: %d %q %v", res.status, res.header.Get("Location"), err)
	}
	refused := location.Query()["refused"]
	if !slices.Equal(refused, []string{slow.Name + "=context_probe_timeout", stale.Name + "=revision_changed"}) ||
		!d.auth.validRefusal(refused, location.Query().Get("refused_sig")) {
		t.Fatalf("deadline refusal: %v", refused)
	}
	page := dashboardDo(t, d, "GET", location.RequestURI(), client.cookie, nil, nil)
	if page.status != http.StatusOK || !strings.Contains(page.body, slow.Name+": its availability check did not finish in time (retry this selection).") {
		t.Fatalf("deadline notice missing, status %d", page.status)
	}
	enables, err := d.store.contextEnables(context.Background())
	if err != nil || !enables[Key{fast.Family, fast.ID}].Enabled ||
		enables[Key{slow.Family, slow.ID}].Enabled || enables[Key{stale.Family, stale.ID}].Enabled {
		t.Fatalf("enables after deadline: %+v %v", enables, err)
	}
	records := auditAll(t, d.store)
	if row := records[1]; row.Action != "context-enable" || row.Result != "refused" || row.Reason != "context_probe_timeout" ||
		row.Target != slow.Family+":"+slow.ID+" by dashboard" {
		t.Fatalf("deadline audit: %+v", row)
	}
}
