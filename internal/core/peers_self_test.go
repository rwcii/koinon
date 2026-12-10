package core

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// peers marks the calling session's own row (#348): by its resolved family and ID, never the
// maintainer row, and for two sessions of one family in one repository each sees only its own.
func TestPeersMarkTheCaller(t *testing.T) {
	parallelTest(t)
	s, _ := testStore(t)
	repo := namedRepo(t, "peers-self")
	a := join(t, s, "claude", "synthetic-same", repo)
	b := join(t, s, "claude", "synthetic-other", repo)
	c := join(t, s, "codex", "synthetic-same", repo)
	for _, caller := range []Session{a, b, c} {
		peers, _, err := s.Peers(context.Background(), Key{caller.Family, caller.ID}, PeersFilter{})
		if err != nil {
			t.Fatal(err)
		}
		var marked []string
		for _, p := range peers {
			if p.Self {
				marked = append(marked, p.Name)
			}
			if p.Family == "maintainer" && p.Self {
				t.Fatal("the maintainer row is marked")
			}
		}
		if len(marked) != 1 || marked[0] != caller.Name {
			t.Fatalf("%s/%s marked %v, want %s", caller.Family, caller.ID, marked, caller.Name)
		}
	}
	// Two sessions of one family in one repository: one holds the address, both are marked
	// only on their own rows, and the participant fields are unchanged.
	peers, _, _ := s.Peers(context.Background(), Key{b.Family, b.ID}, PeersFilter{})
	for _, p := range peers {
		if p.Name == a.Name && (p.Self || p.Address != a.Address) || p.Name == b.Name && (!p.Self || p.Address != b.Address) {
			t.Fatalf("row %+v", p)
		}
	}
}

// The route returns the marker as a JSON field on the caller's row only.
func TestPeersRouteMarksTheCaller(t *testing.T) {
	parallelTest(t)
	d, root := startTestDaemon(t)
	a := join(t, d.store, "claude", "synthetic-route", namedRepo(t, "peers-route"))
	join(t, d.store, "claude", "synthetic-route-other", "")
	secret, err := ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	status, reply := post(t, d.Addresses()[0], secret, "/v1/peers", map[string]any{"caller": map[string]any{"family": "claude", "id": a.ID}})
	data, _ := json.Marshal(reply)
	if status != 200 || strings.Count(string(data), `"self":true`) != 1 || !strings.Contains(string(data), `"name":"`+a.Name+`"`) {
		t.Fatalf("peers route: %d %s", status, data)
	}
}

// A truncated list keeps its first rows in order; the caller's row follows them, before the
// maintainer row, which stays last, and it is the same row, with its liveness evidence, as in
// the untruncated list.
func TestPeersTruncatedListKeepsTheCaller(t *testing.T) {
	parallelTest(t)
	s, _ := testStore(t)
	template := join(t, s, "agy", "synthetic-template", "")
	caller := join(t, s, "codex", "synthetic-caller", namedRepo(t, "peers-truncated"))
	if _, err := fixtureExec(s, `UPDATE sessions SET host_pid=4242,host_start=77 WHERE family=? AND id=?`, caller.Family, caller.ID); err != nil {
		t.Fatal(err)
	}
	s.alive.set(Key{caller.Family, caller.ID}, s.now().UnixMilli())
	ownRow := func() Peer {
		t.Helper()
		peers, _, err := s.Peers(context.Background(), Key{caller.Family, caller.ID}, PeersFilter{})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range peers {
			if p.Self {
				return p
			}
		}
		t.Fatal("no own row")
		return Peer{}
	}
	before := ownRow()
	if before.Liveness != "host" || before.HostVerifiedAt == 0 {
		t.Fatalf("setup: %+v", before)
	}
	var columns []string
	rows, err := s.db.Query(`SELECT name FROM pragma_table_info('sessions')`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		rows.Scan(&name)
		columns = append(columns, name)
	}
	rows.Close()
	selected := strings.Replace(strings.Join(columns, ","), "id,", "?,", 1)
	for i := range 1001 {
		if _, err := fixtureExec(s, `INSERT INTO sessions(`+strings.Join(columns, ",")+`) SELECT `+selected+` FROM sessions WHERE family='agy' AND id=?`,
			fmt.Sprintf("synthetic-%04d", i), template.ID); err != nil {
			t.Fatal(err)
		}
	}
	listed, truncated, err := s.List(context.Background())
	if err != nil || !truncated {
		t.Fatalf("list: %v %v", truncated, err)
	}
	peers, truncated, err := s.Peers(context.Background(), Key{caller.Family, caller.ID}, PeersFilter{})
	if err != nil || !truncated || len(peers) != len(listed)+2 {
		t.Fatalf("peers: %d rows, truncated %v, %v", len(peers), truncated, err)
	}
	for i, item := range listed {
		if peers[i].Family != item.Family || peers[i].Self {
			t.Fatalf("row %d: %+v", i, peers[i])
		}
	}
	if own, last := peers[len(peers)-2], peers[len(peers)-1]; !reflect.DeepEqual(own, before) || last.Family != "maintainer" || last.Self {
		t.Fatalf("tail: %+v (untruncated %+v) %+v", own, before, last)
	}
}

// #909: same_repository keeps the caller's own repository and leaves out the other
// repositories, the maintainer row and other computers; active leaves out the retired and
// expired rows. The caller's own row always stays.
func TestPeersRouteFilters(t *testing.T) {
	parallelTest(t)
	d, root := startTestDaemon(t)
	repo := namedRepo(t, "peers-filter")
	a := join(t, d.store, "claude", "synthetic-filter-a", repo)
	b := join(t, d.store, "codex", "synthetic-filter-b", repo)
	gone := join(t, d.store, "agy", "synthetic-filter-gone", repo)
	other := join(t, d.store, "grok", "synthetic-filter-other", namedRepo(t, "peers-filter-other"))
	if _, err := fixtureExec(d.store, `UPDATE sessions SET retired_at=1 WHERE family=? AND id=?`, gone.Family, gone.ID); err != nil {
		t.Fatal(err)
	}
	secret, err := ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	names := func(args map[string]any) []string {
		t.Helper()
		args["caller"] = map[string]any{"family": "claude", "id": a.ID}
		status, reply := post(t, d.Addresses()[0], secret, "/v1/peers", args)
		if status != 200 {
			t.Fatalf("peers %v: %d %v", args, status, reply)
		}
		var out []string
		for _, row := range reply["peers"].([]any) {
			out = append(out, row.(map[string]any)["name"].(string))
		}
		return out
	}
	has := func(list []string, name string) bool {
		for _, n := range list {
			if n == name {
				return true
			}
		}
		return false
	}
	all := names(map[string]any{})
	if !has(all, other.Name) || !has(all, gone.Name) || !has(all, "maintainer") {
		t.Fatalf("unfiltered: %v", all)
	}
	same := names(map[string]any{"same_repository": true})
	if !has(same, a.Name) || !has(same, b.Name) || !has(same, gone.Name) || has(same, other.Name) || has(same, "maintainer") {
		t.Fatalf("same_repository: %v", same)
	}
	team := names(map[string]any{"same_repository": true, "active": true})
	if len(team) != 2 || !has(team, a.Name) || !has(team, b.Name) {
		t.Fatalf("same_repository and active: %v", team)
	}
	if active := names(map[string]any{"active": true}); has(active, gone.Name) || !has(active, other.Name) {
		t.Fatalf("active: %v", active)
	}
}

// A caller outside a repository has no repository team: same_repository keeps only its own
// row, not the maintainer row or other sessions outside a repository (#909 review Low).
func TestFilterPeersOutsideRepository(t *testing.T) {
	parallelTest(t)
	items := []Peer{
		{Name: "self", Family: "claude", State: "active", Self: true},
		{Name: "maintainer", Family: maintainerKey.Family, State: "active"},
		{Name: "plain", Family: "codex", State: "active"},
		{Name: "repo", Family: "agy", State: "active", Repository: "/synthetic/repo/.git"},
	}
	got := filterPeers(items, true, false)
	if len(got) != 1 || got[0].Name != "self" {
		t.Fatalf("outside a repository: %+v", got)
	}
	items[0].Repository = "/synthetic/repo/.git"
	items[1].Repository = "/synthetic/repo/.git"
	got = filterPeers(items, true, true)
	if len(got) != 2 || got[0].Name != "self" || got[1].Name != "repo" {
		t.Fatalf("in a repository: %+v", got)
	}
}

// #913: same_repository and active filters apply in SQL before the 1,000-session cap so an
// active teammate past the unfiltered cap is not missed, while >1,000 matching sessions still
// respect the cap and report truncated: true.
func TestPeersFiltersApplyBeforeCap(t *testing.T) {
	parallelTest(t)
	d, root := startTestDaemon(t)
	repo := namedRepo(t, "peers-precap")
	otherRepo := namedRepo(t, "peers-precap-other")
	template := join(t, d.store, "agy", "synthetic-precap-tpl", otherRepo)
	caller := join(t, d.store, "codex", "synthetic-precap-caller", repo)
	teammate := join(t, d.store, "grok", "synthetic-precap-teammate", repo)
	outside := join(t, d.store, "grok", "synthetic-precap-outside", "")

	// Insert 1,005 retired other-repo sessions under family "agy" so they sort ahead of
	// "codex" and "grok" in ORDER BY s.family, s.id, pushing caller and teammate past 1,000.
	var columns []string
	rows, err := d.store.db.Query(`SELECT name FROM pragma_table_info('sessions')`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		columns = append(columns, name)
	}
	rows.Close()
	if _, err := fixtureExec(d.store, `UPDATE sessions SET retired_at=1 WHERE family='agy' AND id=?`, template.ID); err != nil {
		t.Fatal(err)
	}
	selected := strings.Replace(strings.Join(columns, ","), "id,", "?,", 1)
	for i := range 1005 {
		if _, err := fixtureExec(d.store, `INSERT INTO sessions(`+strings.Join(columns, ",")+`) SELECT `+selected+` FROM sessions WHERE family='agy' AND id=?`,
			fmt.Sprintf("synthetic-retired-%04d", i), template.ID); err != nil {
			t.Fatal(err)
		}
	}

	secret, err := ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	query := func(c Session, args map[string]any) ([]string, bool) {
		t.Helper()
		args["caller"] = map[string]any{"family": c.Family, "id": c.ID}
		status, reply := post(t, d.Addresses()[0], secret, "/v1/peers", args)
		if status != 200 {
			t.Fatalf("peers %v: %d %v", args, status, reply)
		}
		var out []string
		for _, row := range reply["peers"].([]any) {
			out = append(out, row.(map[string]any)["name"].(string))
		}
		trunc, _ := reply["truncated"].(bool)
		return out, trunc
	}
	has := func(list []string, name string) bool {
		for _, n := range list {
			if n == name {
				return true
			}
		}
		return false
	}

	// Unfiltered still truncates at 1,000 and misses teammate (caller is appended).
	unfiltered, trunc := query(caller, map[string]any{})
	if !trunc || has(unfiltered, teammate.Name) || !has(unfiltered, caller.Name) {
		t.Fatalf("unfiltered: truncated=%v len=%d hasTeammate=%v hasCaller=%v", trunc, len(unfiltered), has(unfiltered, teammate.Name), has(unfiltered, caller.Name))
	}

	// same_repository + active finds teammate past the unfiltered cap, untruncated.
	team, trunc := query(caller, map[string]any{"same_repository": true, "active": true})
	if trunc || len(team) != 2 || !has(team, caller.Name) || !has(team, teammate.Name) {
		t.Fatalf("same_repository+active: truncated=%v peers=%v", trunc, team)
	}

	// same_repository alone also finds teammate past the unfiltered cap, untruncated.
	same, trunc := query(caller, map[string]any{"same_repository": true})
	if trunc || len(same) != 2 || !has(same, caller.Name) || !has(same, teammate.Name) {
		t.Fatalf("same_repository: truncated=%v peers=%v", trunc, same)
	}

	// active alone finds active sessions past the unfiltered cap, untruncated.
	act, trunc := query(caller, map[string]any{"active": true})
	if trunc || !has(act, caller.Name) || !has(act, teammate.Name) || !has(act, outside.Name) || !has(act, "maintainer") {
		t.Fatalf("active: truncated=%v peers=%v", trunc, act)
	}

	// Outside-repository caller with same_repository returns only its own row, untruncated.
	ownOnly, trunc := query(outside, map[string]any{"same_repository": true})
	if trunc || len(ownOnly) != 1 || ownOnly[0] != outside.Name {
		t.Fatalf("outside same_repository: truncated=%v peers=%v", trunc, ownOnly)
	}

	// Now add 1,001 active sessions in caller's repository sorting before caller ("agy") so the
	// filtered query itself exceeds 1,000 rows: cap still bounds the reply and truncated is true.
	activeTpl := join(t, d.store, "agy", "synthetic-active-tpl", repo)
	for i := range 1001 {
		if _, err := fixtureExec(d.store, `INSERT INTO sessions(`+strings.Join(columns, ",")+`) SELECT `+selected+` FROM sessions WHERE family='agy' AND id=?`,
			fmt.Sprintf("synthetic-active-%04d", i), activeTpl.ID); err != nil {
			t.Fatal(err)
		}
	}
	capped, trunc := query(caller, map[string]any{"same_repository": true, "active": true})
	// 1,000 capped matching rows + caller's appended own row = 1,001 (no maintainer on same_repository).
	if !trunc || len(capped) != 1001 || capped[len(capped)-1] != caller.Name {
		t.Fatalf("capped filtered: truncated=%v len=%d last=%q", trunc, len(capped), capped[len(capped)-1])
	}
}
