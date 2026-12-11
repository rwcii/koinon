package core

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rwcii/koinon/internal/platform"
	"modernc.org/sqlite"
)

type dashboardCycleQueryConnector struct {
	driver.Connector
	count *atomic.Int64
}

func (c dashboardCycleQueryConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return dashboardCycleQueryConn{Conn: conn, count: c.count}, nil
}

type dashboardCycleQueryConn struct {
	driver.Conn
	count *atomic.Int64
}

func (c dashboardCycleQueryConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
}

func (c dashboardCycleQueryConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if strings.Contains(query, "context_cycle") {
		c.count.Add(1)
	}
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func countDashboardCycleQueries(t *testing.T, s *Store) *atomic.Int64 {
	t.Helper()
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	path := (&url.URL{Scheme: "file", Path: filepath.Join(s.root, "state.sqlite3")}).String()
	connector, err := sqlite.NewConnector(path)
	if err != nil {
		t.Fatal(err)
	}
	count := new(atomic.Int64)
	s.db = sql.OpenDB(dashboardCycleQueryConnector{Connector: connector, count: count})
	s.db.SetMaxOpenConns(1)

	return count
}

func TestDashboardSessionCycleReadsAreBatched(t *testing.T) {
	parallelTest(t)
	s, _ := testStore(t)
	ctx := context.Background()
	const prefix = "synthetic-cycle-page"
	var firstName string
	for i := range dashboardSessionPage {
		id := fmt.Sprintf("%s-%03d", prefix, i)
		session := join(t, s, "codex", id, "")
		if i == 0 {
			firstName = session.Name
		}
		if i%2 == 0 {
			tx, err := s.begin(ctx, ordinary)
			if err != nil {
				t.Fatal(err)
			}
			now := s.now().UnixMilli()
			cycleID := fmt.Sprintf("fixture-cycle-%03d", i)
			err = insertCycle(ctx, tx, cycleRow{
				ID: cycleID, State: cycleComplete, Revision: 2,
				Family: session.Family, SessionID: session.ID, Peer: session.Name,
				Mode: ContextHandoffCycle, CreatedAt: now - 1, FinishedAt: now,
			})
			if err == nil {
				_, err = tx.ExecContext(ctx, `INSERT INTO context_cycle_events(cycle_id,ordinal,at,stage,result,reason)
					VALUES (?,1,?,'complete','observed','')`, cycleID, now)
			}
			if err != nil {
				t.Fatal(tx.fail(err))
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE context_cycles SET successor_id=? WHERE cycle_id='fixture-cycle-000'`,
		prefix+"-001"); err != nil {
		t.Fatal(err)
	}
	tx, err := s.begin(ctx, ordinary)
	if err != nil {
		t.Fatal(err)
	}
	if err := insertCycle(ctx, tx, cycleRow{
		ID: "older-fixture-cycle", State: cycleComplete, Revision: 2,
		Family: "codex", SessionID: prefix + "-001", Mode: ContextHandoffCycle,
		CreatedAt: 1, FinishedAt: 1,
	}); err != nil {
		t.Fatal(tx.fail(err))
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	count := countDashboardCycleQueries(t, s)
	d := &Daemon{store: s}
	read := func(search string, wantRows, wantCycles int) int64 {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "/dashboard/sessions?q="+url.QueryEscape(search), nil)
		if err != nil {
			t.Fatal(err)
		}
		count.Store(0)
		data, err := d.dashboardData(req, "sessions")
		if err != nil {
			t.Fatal(err)
		}
		result := data.(sessionsData)
		gotCycles := 0
		for _, row := range result.Rows {
			if row.Cycle.Managed != nil {
				gotCycles++
				role := "requester"
				if row.Session.ID == prefix+"-001" {
					role = "successor"
					if row.Cycle.Managed.ID != "fixture-cycle-000" {
						t.Fatalf("successor's newer cycle lost to its older request: %+v", row.Cycle.Managed)
					}
				}
				if len(row.Cycle.Managed.Events) != 1 || row.Cycle.Managed.Role != role {
					t.Fatalf("missing event or role for %s: %+v", row.Session.ID, row.Cycle.Managed)
				}
			}
		}
		if len(result.Rows) != wantRows || gotCycles != wantCycles {
			t.Fatalf("query %q returned %d rows and %d cycles, want %d and %d", search, len(result.Rows), gotCycles, wantRows, wantCycles)
		}
		return count.Load()
	}
	small := read(firstName, 1, 1)
	full := read("", dashboardSessionPage, dashboardSessionPage/2+1)
	t.Logf("context-cycle queries: %d for one row, %d for %d rows", small, full, dashboardSessionPage)
	// The mixed full page also looks for carry-pending cycles for rows without a direct match.
	if small == 0 || full > small+1 || full > 5 {
		t.Fatalf("context-cycle read count varies with page size: one row %d, full page %d", small, full)
	}
}

func TestDashboardBatchesCarryPendingCycle(t *testing.T) {
	f := newCycleFixture(t)
	cycle, _, successor := setupWaitingPickupSuccessor(t, f, "synthetic-batched-successor")
	session := f.reload(t, successor)
	for i := range 20 {
		join(t, f.s, "codex", fmt.Sprintf("synthetic-carry-page-%03d", i), "")
	}
	count := countDashboardCycleQueries(t, f.s)
	d := &Daemon{store: f.s}
	read := func(search string) (int64, int) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, "/dashboard/sessions?q="+url.QueryEscape(search), nil)
		if err != nil {
			t.Fatal(err)
		}
		count.Store(0)
		data, err := d.dashboardData(req, "sessions")
		if err != nil {
			t.Fatal(err)
		}
		result := data.(sessionsData)
		for _, row := range result.Rows {
			if row.Session.ID == successor.ID {
				if !row.Cycle.CarryPending || row.Cycle.Managed == nil || row.Cycle.Managed.ID != cycle.ID || row.Cycle.Managed.Role != "successor" {
					t.Fatalf("pending cycle missing on successor: %+v", row.Cycle)
				}
				return count.Load(), len(result.Rows)
			}
		}
		t.Fatal("successor missing from sessions page")
		return 0, 0
	}
	small, one := read(session.Name)
	full, many := read("")
	t.Logf("carry-pending context-cycle queries: %d for %d row, %d for %d rows", small, one, full, many)
	if one != 1 || many <= one || small == 0 || full > small+1 || full > 5 {
		t.Fatalf("carry-pending cycle query counts: %d queries for %d rows, %d queries for %d rows", small, one, full, many)
	}
}

type dashboardAllQueryConnector struct {
	driver.Connector
	count *atomic.Int64
}

func (c dashboardAllQueryConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return dashboardAllQueryConn{Conn: conn, count: c.count}, nil
}

type dashboardAllQueryConn struct {
	driver.Conn
	count *atomic.Int64
}

func (c dashboardAllQueryConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
}

func (c dashboardAllQueryConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.count.Add(1)
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func (c dashboardAllQueryConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.count.Add(1)
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func countAllStoreQueries(t *testing.T, s *Store) *atomic.Int64 {
	t.Helper()
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	path := (&url.URL{Scheme: "file", Path: filepath.Join(s.root, "state.sqlite3")}).String()
	connector, err := sqlite.NewConnector(path)
	if err != nil {
		t.Fatal(err)
	}
	count := new(atomic.Int64)
	s.db = sql.OpenDB(dashboardAllQueryConnector{Connector: connector, count: count})
	s.db.SetMaxOpenConns(1)
	return count
}

func TestDashboardSessionsPageAllReadsBounded(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	measure := func(totalRows int) int64 {
		t.Helper()
		s, _ := testStore(t)
		ctx := context.Background()
		now := s.now().UnixMilli()
		wantWaiting := totalRows / 10
		s.processStart = func(int) (int64, error) { return 50, nil }
		s.processEnvironment = func(int, string) (string, error) { return "", nil }
		s.processGroups = func() (map[int]platform.ProcessGroup, error) { return nil, nil }
		s.processParent = parentIn(nil)
		s.processCommand = func(int) (string, []string, error) {
			return "/opt/agent/bin/codex", []string{"/opt/agent/bin/codex"}, nil
		}
		s.tmux = func(_ context.Context, _, _ string, args ...string) (string, error) {
			if len(args) > 0 && args[0] == "display-message" {
				return "%1 100", nil
			}
			return "Would you like to run this command?\n› 1. Yes\n  2. No\n", nil
		}
		families := []string{"codex", "opencode", "deepseek"}
		for i := range totalRows {
			fam := families[i%len(families)]
			id := fmt.Sprintf("synthetic-page-%03d-%03d", totalRows, i)
			session := join(t, s, fam, id, "")
			if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET host_pid=100,host_start=50,tmux_socket='/tmp/tmux-synth/default',tmux_pane='%1' WHERE family=? AND id=?`,
				session.Family, session.ID); err != nil {
				t.Fatal(err)
			}
			if i < wantWaiting {
				tx, err := s.begin(ctx, ordinary)
				if err != nil {
					t.Fatal(err)
				}
				cycleID := fmt.Sprintf("waiting-prompt-%03d-%03d", totalRows, i)
				err = insertCycle(ctx, tx, cycleRow{
					ID: cycleID, State: cycleWaitingPrompt, Revision: 3,
					Family: session.Family, SessionID: session.ID, Peer: session.Name,
					Mode: ContextHandoffCycle, HostPID: 100, HostStart: 50,
					Socket: "/tmp/tmux-synth/default", Pane: "%1",
					CreatedAt: now - 1000, StageDeadline: now + 60000, CycleDeadline: now + 300000,
				})
				if err == nil {
					_, err = tx.ExecContext(ctx, `INSERT INTO context_cycle_events(cycle_id,ordinal,at,stage,result,reason)
						VALUES (?,1,?,'waiting_prompt','observed','native_dialog')`, cycleID, now)
				}
				if err != nil {
					t.Fatal(tx.fail(err))
				}
				if err := tx.Commit(); err != nil {
					t.Fatal(err)
				}
			}
		}
		count := countAllStoreQueries(t, s)
		d := &Daemon{store: s}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "/dashboard/sessions", nil)
		if err != nil {
			t.Fatal(err)
		}
		count.Store(0)
		data, err := d.dashboardData(req, "sessions")
		if err != nil {
			t.Fatal(err)
		}
		result := data.(sessionsData)
		if len(result.Rows) != totalRows {
			t.Fatalf("got %d rows, want %d", len(result.Rows), totalRows)
		}
		gotWaiting := 0
		for _, row := range result.Rows {
			if row.Cycle.Managed != nil && row.Cycle.Managed.State == cycleWaitingPrompt {
				gotWaiting++
			}
		}
		if gotWaiting != wantWaiting {
			t.Fatalf("got %d waiting_prompt rows, want %d", gotWaiting, wantWaiting)
		}
		return count.Load()
	}

	reads50 := measure(50)
	reads100 := measure(100)
	t.Logf("total sessions-page database reads: %d for 50 rows (5 waiting_prompt), %d for 100 rows (10 waiting_prompt)", reads50, reads100)
	if reads50 != reads100 {
		t.Fatalf("sessions-page database reads vary with page size: 50 rows=%d, 100 rows=%d", reads50, reads100)
	}
	if reads50 > 20 || reads100 > 20 {
		t.Fatalf("sessions-page database reads exceed 20: 50 rows=%d, 100 rows=%d", reads50, reads100)
	}
}
