package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/core"
)

func TestMonitorOmitsEmptyMembers(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]json.RawMessage
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var raw map[string]json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&raw)
		if r.URL.Path == "/v1/monitor" {
			mu.Lock()
			bodies = append(bodies, raw)
			mu.Unlock()
		}
		switch r.URL.Path {
		case "/v1/sessions/register", "/v1/sessions/renew":
			fmt.Fprint(w, `{"ok":true,"session":{"revision":1}}`)
		case "/v1/monitor":
			fmt.Fprint(w, `{"ok":true,"result":{"team_members":[]}}`)
		default:
			fmt.Fprint(w, `{"ok":true}`)
		}
	}))
	t.Cleanup(daemon.Close)
	root := filepath.Join(t.TempDir(), "state")
	started, err := core.Start(core.Config{StateDir: root, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatal(err)
	}
	started.Close()
	h := &harness{t: t, root: root, out: &bytes.Buffer{}, env: map[string]string{"KOINON_LAUNCH_ID": strings.Repeat("a", 64)}, parent: "/opt/agent/bin/codex"}
	h.s = &server{c: Config{StateDir: root, Address: strings.TrimPrefix(daemon.URL, "http://"), Directory: t.TempDir(), ParentPID: 4242,
		Getenv:      func(k string) string { return h.env[k] },
		Command:     func(int) (string, []string, error) { return h.parent, []string{h.parent}, nil },
		Now:         time.Now,
		TmuxSession: func(context.Context, string, string) (string, error) { return "synthetic-work", nil },
		ProcessStart: func(int) (int64, error) {
			return 0, fmt.Errorf("synthetic parent has no process")
		}}, sessions: map[core.Key]registered{}}
	h.s.out = json.NewEncoder(h.out)
	h.request("initialize", map[string]any{"protocolVersion": "2025-06-18", "clientInfo": map[string]any{"name": "codex", "version": "1"}, "capabilities": map[string]any{}})

	calls := []map[string]any{
		{"action": "list"},
		{"action": "stop", "kind": "team"},
		{"action": "start", "kind": "pr", "repo": "owner/repo", "pr": 1},
		{"action": "start", "kind": "team", "members": []string{"alice"}, "kinds": []string{"permission_prompt"}},
	}
	for _, args := range calls {
		got, isErr := h.tool("monitor", args, map[string]any{"threadId": "synthetic-thread"})
		if isErr {
			t.Fatalf("monitor %v: %v", args, got)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != len(calls) {
		t.Fatalf("monitor bodies: %d", len(bodies))
	}
	for i, body := range bodies[:3] {
		if _, ok := body["members"]; ok {
			t.Fatalf("call %d sent members: %s", i, body["members"])
		}
		if _, ok := body["kinds"]; ok {
			t.Fatalf("call %d sent kinds: %s", i, body["kinds"])
		}
	}
	if string(bodies[3]["kinds"]) != `["permission_prompt"]` {
		t.Fatalf("call 3 kinds: %s", bodies[3]["kinds"])
	}
	got := string(bodies[3]["members"])
	if got != `["alice"]` {
		t.Fatalf("named members: %s", got)
	}
}
