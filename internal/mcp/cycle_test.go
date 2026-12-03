package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/core"
)

// The own-cycle tools take no epoch, caller, host or pane from the model: the native client
// attaches the epoch. Claude's epoch is the transcript in the registry record of the pinned
// host; a reused host PID or an unreadable host gives none.
func TestCycleToolsAttachNativeEpoch(t *testing.T) {
	o := newObserveHarness(t, "claude-code", "/opt/agent/bin/claude")
	start := int64(42)
	o.s.c.ProcessStart = func(int) (int64, error) { return start, nil }
	o.s.claudeHostChecked = false
	o.request("initialize", map[string]any{"clientInfo": map[string]any{"name": "claude-code"}})
	config := t.TempDir()
	o.env["CLAUDE_CONFIG_DIR"] = config
	o.env["CLAUDE_CODE_SESSION_ID"] = "synthetic-before-clear"
	os.MkdirAll(filepath.Join(config, "sessions"), 0700)
	data, _ := json.Marshal(map[string]any{"pid": 4242, "sessionId": "synthetic-after-clear",
		"status": "idle", "statusUpdatedAt": time.Now().Add(-time.Second).UnixMilli(), "entrypoint": "cli"})
	if err := os.WriteFile(filepath.Join(config, "sessions", "4242.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range []map[string]any{
		{"cycle_id": "c", "revision": 1, "artifact": "a.md", "epoch": "synthetic-model-epoch"},
		{"cycle_id": "c", "revision": 1, "artifact": "a.md", "session_id": "other"},
		{"cycle_id": "c", "revision": 1, "artifact": "a.md", "outcome": "resumed"},
		{"cycle_id": "c", "revision": 1},
	} {
		if reply, isError := o.tool("context_cycle_ready", args, nil); !isError || reply["code"] != "invalid_arguments" && reply["code"] != "identity_unavailable" {
			t.Fatalf("ready %v: %v", args, reply)
		}
	}
	if reply, isError := o.tool("context_cycle_pickup", map[string]any{"cycle_id": "c", "revision": 1, "artifact": "a.md"}, nil); !isError || reply["code"] != "invalid_arguments" {
		t.Fatalf("pickup without outcome: %v", reply)
	}
	if got := o.s.cycleEpoch(claudeKey("synthetic-before-clear")); got != "synthetic-after-clear" {
		t.Fatalf("claude epoch: %q", got)
	}
	start++
	if got := o.s.cycleEpoch(claudeKey("synthetic-before-clear")); got != "" {
		t.Fatalf("reused host PID gave epoch %q", got)
	}
	if got := o.s.cycleEpoch(codexKey("synthetic-thread")); got != "synthetic-thread" {
		t.Fatalf("codex epoch: %q", got)
	}
	// agy's epoch is the call's own conversation, which /clear replaces (#512).
	if got := o.s.cycleEpoch(agyKey("synthetic")); got != "synthetic" {
		t.Fatalf("agy epoch: %q", got)
	}
	// OpenCode's epoch is the call's own session, which the cycle replaces (#513).
	if got := o.s.cycleEpoch(core.Key{Family: "opencode", ID: "ses_synthetic"}); got != "ses_synthetic" {
		t.Fatalf("opencode epoch: %q", got)
	}
	// Grok's epoch is the call's own session, which /new replaces (#515).
	if got := o.s.cycleEpoch(core.Key{Family: "grok", ID: "synthetic"}); got != "synthetic" {
		t.Fatalf("grok epoch: %q", got)
	}
}

// Claude keeps the registration that the MCP process received at startup. Its pinned
// registry can report a later transcript epoch while the decision command still uses
// the registered caller (#859, PDR 002 Decision 4).
func TestClaudeCommandCallerAfterClear(t *testing.T) {
	h := newHarness(t, "")
	h.parent = "/opt/agent/bin/claude"
	h.s.c.ProcessStart = func(int) (int64, error) { return 42, nil }
	initial := claudeKey("synthetic-before-clear")
	transcript := claudeKey("synthetic-after-clear")
	h.env["CLAUDE_CODE_SESSION_ID"] = initial.ID
	config := t.TempDir()
	h.env["CLAUDE_CONFIG_DIR"] = config
	h.request("initialize", map[string]any{"clientInfo": map[string]any{"name": "claude-code"}})
	const reference = "CLEAR-9"
	if value, failed := h.tool("decision_create", map[string]any{
		"reference": reference, "title": "Synthetic decision", "kind": "fyi",
		"key": "synthetic-key", "deadline": time.Now().Add(time.Minute).Unix(),
	}, nil); failed {
		t.Fatalf("create decision over MCP: %v", value)
	}
	registry := filepath.Join(config, "sessions")
	if err := os.Mkdir(registry, 0700); err != nil {
		t.Fatal(err)
	}
	record, err := json.Marshal(map[string]any{
		"pid": h.s.c.ParentPID, "sessionId": transcript.ID, "status": "idle",
		"statusUpdatedAt": time.Now().UnixMilli(), "entrypoint": "cli",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(registry, "4242.json"), record, 0600); err != nil {
		t.Fatal(err)
	}
	if epoch := h.s.cycleEpoch(initial); epoch != transcript.ID {
		t.Fatalf("after-clear transcript epoch = %q, want %q", epoch, transcript.ID)
	}
	if value, failed := h.tool("decision_get", map[string]any{"reference": reference}, nil); failed {
		t.Fatalf("read decision over MCP after the clear: %v", value)
	}

	secret, err := core.ReadSecret(h.root)
	if err != nil {
		t.Fatal(err)
	}
	// This is the daemon route that koinon decision get uses for its --as argument.
	read := func(caller core.Key) error {
		_, err := core.Call(context.Background(), h.d.Addresses()[0], secret, "/v1/decisions/get",
			map[string]any{"caller": caller, "reference": reference})
		return err
	}
	if err := read(initial); err != nil {
		t.Fatalf("registered caller after clear: %v", err)
	}
	if err := read(transcript); code(err) != "caller_inactive" {
		t.Fatalf("transcript epoch as caller: %v", err)
	}
	peers, failed := h.tool("peers", map[string]any{}, nil)
	if failed {
		t.Fatalf("read own peer name after clear: %v", peers)
	}
	var self string
	for _, item := range peers["peers"].([]any) {
		row := item.(map[string]any)
		if row["self"] == true {
			self, _ = row["name"].(string)
		}
	}
	if self == "" {
		t.Fatalf("own row missing: %v", peers)
	}
	data, err := core.Call(context.Background(), h.d.Addresses()[0], secret, "/v1/cleanup/sessions",
		map[string]any{"action": "list", "state": "active", "family": "claude", "names": []string{self}})
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Sessions []core.CleanupSession `json:"sessions"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Sessions) != 1 || list.Sessions[0].Name != self || list.Sessions[0].ID != initial.ID {
		t.Fatalf("read-only session lookup: %+v", list.Sessions)
	}
}

func claudeKey(id string) core.Key { return core.Key{Family: "claude", ID: id} }
func codexKey(id string) core.Key  { return core.Key{Family: "codex", ID: id} }
func agyKey(id string) core.Key    { return core.Key{Family: "agy", ID: id} }
