package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rwcii/koinon/internal/core"
)

func TestDecisionInventoryWalk(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
		var request struct {
			Filter, Repository string
			After              int64
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		page := core.DecisionPage{Items: []core.DecisionSummary{{Reference: "INV-2", Revision: 9, State: "in_progress", AuthorRepository: "/synthetic/.git"}}}
		if call == 1 {
			next := int64(3)
			page.Items[0].Reference, page.More, page.NextAfter = "INV-1", true, &next
		}
		if r.URL.Path != "/v1/decisions/list" || request.Filter != "in_progress" || request.Repository != "/synthetic/.git" ||
			call == 1 && request.After != 0 || call == 2 && request.After != 3 || call > 2 {
			t.Errorf("unexpected request %q %+v (call %d)", r.URL.Path, request, call)
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": page})
	}))
	defer server.Close()
	var out bytes.Buffer
	query := map[string]any{"repository": "/synthetic/.git", "caller": core.Key{Family: "codex", ID: "synthetic-inventory"}}
	if err := decisionInventory(context.Background(), &out, strings.TrimPrefix(server.URL, "http://"), "synthetic", query); err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(&out)
	for _, name := range []string{"INV-1", "INV-2"} {
		var item core.DecisionSummary
		if err := decoder.Decode(&item); err != nil || item.Reference != name || item.Revision != 9 {
			t.Fatalf("wanted %s at revision 9: %+v %v", name, item, err)
		}
	}
	if err := decoder.Decode(new(core.DecisionSummary)); err != io.EOF || calls.Load() != 2 {
		t.Fatalf("unexpected inventory length after %d requests: %v", calls.Load(), err)
	}
}
