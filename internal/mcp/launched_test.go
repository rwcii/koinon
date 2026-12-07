package mcp

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/launcher"
	"github.com/rwcii/koinon/internal/platform"
)

// caller is one family's native identity on a synthetic server.
type caller struct {
	family, client, parent string
	env                    map[string]string
	meta, args             map[string]any
}

var callers = []caller{
	{"claude", "claude-code", "/opt/claude/versions/2.1.290", map[string]string{"CLAUDE_CODE_SESSION_ID": "0123abcd-1111-4222-8333-444455556666"}, nil, nil},
	{"codex", "codex-mcp-client", "/opt/agent/bin/codex", nil, map[string]any{"threadId": "synthetic-thread"}, nil},
	{"agy", "antigravity", "/opt/agent/bin/agy", nil, map[string]any{"antigravity.google/conversation_id": "synthetic-conversation"}, nil},
	{"opencode", "opencode", "/opt/agent/bin/opencode", nil, nil, map[string]any{"koinon_session": "ses_synthetic"}},
	{"grok", "grok-shell-koinon", "/opt/xai/grok/bin/grok-native", map[string]string{"GROK_SESSION_ID": "7f3c2a10-0000-4000-8000-00000000c0de"}, nil, nil},
}

func (c caller) harness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, "")
	h.parent = c.parent
	for k, v := range c.env {
		h.env[k] = v
	}
	h.request("initialize", map[string]any{"protocolVersion": "2025-06-18", "clientInfo": map[string]any{"name": c.client}})
	return h
}

func (c caller) peers(h *harness) (map[string]any, bool) {
	args := map[string]any{}
	for k, v := range c.args {
		args[k] = v
	}
	return h.tool("peers", args, c.meta)
}

// A supplied unknown or malformed launch registers nothing; it never falls back to a
// plain peer. A matching launch registers normally.
func TestSuppliedLaunchMustMatch(t *testing.T) {
	for _, c := range callers {
		t.Run(c.family, func(t *testing.T) {
			h := c.harness(t)
			for _, launch := range []string{"invalid", strings.Repeat("c", 64)} {
				h.env["KOINON_LAUNCH_ID"] = launch
				reply, isError := c.peers(h)
				if !isError || reply["code"] != "not_launched" || reply["launcher"] != "koinon "+c.family || len(h.sessions()) != 0 {
					t.Fatalf("launch %q: %v %+v", launch, reply, h.sessions())
				}
			}
			// The tools stay listed, so the agent can read the refusal.
			if tools := h.request("tools/list", map[string]any{}); len(tools["result"].(map[string]any)["tools"].([]any)) == 0 {
				t.Fatal("no tools listed")
			}
			h.launch(c.family)
			if reply, isError := c.peers(h); isError || len(h.sessions()) != 1 {
				t.Fatalf("launched: %v %+v", reply, h.sessions())
			}
		})
	}
}

// A background job's first call can come before the launcher records its job ID; the call
// returns launch_pending, and the next call after the record registers it.
func TestBackgroundJobRegistersAfterItsRecord(t *testing.T) {
	c := callers[0]
	h := c.harness(t)
	secret, err := core.ReadSecret(h.root)
	if err != nil {
		t.Fatal(err)
	}
	address := h.d.Addresses()[0]
	id, err := core.CreateLaunch(context.Background(), address, secret, core.LaunchTarget{Family: "claude", Directory: h.s.c.Directory,
		CLI: "/synthetic/claude", HostPID: 1, Background: true})
	if err != nil {
		t.Fatal(err)
	}
	h.env["KOINON_LAUNCH_ID"] = id
	if reply, isError := c.peers(h); !isError || reply["code"] != "launch_pending" || len(h.sessions()) != 0 {
		t.Fatalf("before the record: %v", reply)
	}
	if _, err := core.Call(context.Background(), address, secret, "/v1/launches/job", map[string]string{"launch_id": id, "job_id": "0123abcd"}); err != nil {
		t.Fatal(err)
	}
	if reply, isError := c.peers(h); isError || len(h.sessions()) != 1 {
		t.Fatalf("after the record: %v", reply)
	}
}

// A Codex sub-agent thread (x-codex-turn-metadata.thread_source "subagent", an object or a
// JSON string) registers with its own peer name and never takes the repository's alias.
func TestCodexSubagentThreads(t *testing.T) {
	h := newHarness(t, "codex-mcp-client")
	if out, err := exec.Command("git", "init", "-q", h.s.c.Directory).CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	h.launch("codex")
	for id, turn := range map[string]any{
		"synthetic-sub-object": map[string]any{"thread_id": "synthetic-sub-object", "thread_source": "subagent"},
		"synthetic-sub-string": `{"thread_id":"synthetic-sub-string","thread_source":"subagent"}`,
		"synthetic-sub-future": map[string]any{"thread_source": "a-future-source"},
	} {
		if reply, isError := h.tool("peers", map[string]any{}, map[string]any{"threadId": id, "x-codex-turn-metadata": turn}); isError {
			t.Fatal(reply)
		}
	}
	h.tool("peers", map[string]any{}, map[string]any{"threadId": "synthetic-user", "x-codex-turn-metadata": map[string]any{"thread_source": "user"}})
	for _, s := range h.sessions() {
		sub := strings.HasPrefix(s.ID, "synthetic-sub-")
		if s.Subagent != sub || sub && s.Alias != "" || !sub && s.Alias == "" {
			t.Fatalf("session %+v", s)
		}
	}
	// The user thread's metadata now says sub-agent: it registers again at once, before the
	// cached registration is due, and gives up the alias.
	h.tool("peers", map[string]any{}, map[string]any{"threadId": "synthetic-user", "x-codex-turn-metadata": map[string]any{"thread_source": "subagent"}})
	for _, s := range h.sessions() {
		if s.ID == "synthetic-user" && (!s.Subagent || s.Alias != "") {
			t.Fatalf("late sub-agent metadata: %+v", s)
		}
	}
}

// An Antigravity sub-agent conversation (recorded with parent_conversation_id / nesting_depth
// or a conversation_parents row in ~/.gemini/antigravity-cli/conversation_summaries.db) registers
// with subagent: true, gets no participant address, and never fences its launched parent (#934).
func TestAgySubagentDoesNotTakeParentAddress(t *testing.T) {
	home := t.TempDir()
	dbDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(dbDir, 0700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dbDir, "conversation_summaries.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	schema := `
CREATE TABLE conversation_summaries (
	conversation_id TEXT PRIMARY KEY,
	agent_name TEXT NOT NULL DEFAULT "",
	parent_conversation_id TEXT DEFAULT "",
	nesting_depth INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE conversation_parents (
	conversation_id TEXT PRIMARY KEY,
	parent_id TEXT NOT NULL
) WITHOUT ROWID;
INSERT INTO conversation_summaries (conversation_id, agent_name, parent_conversation_id, nesting_depth) VALUES
	('synthetic-agy-parent', '', '', 0),
	('synthetic-agy-sub-summary', 'research', 'synthetic-agy-parent', 1),
	('synthetic-agy-sub-nullparent', 'research', NULL, 1);
INSERT INTO conversation_parents (conversation_id, parent_id) VALUES
	('synthetic-agy-sub-parents', 'synthetic-agy-parent'),
	('synthetic-agy-sub-libstate', 'synthetic-agy-parent');
`
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, "antigravity")
	h.parent = "/opt/agent/bin/agy"
	h.env["HOME"] = home
	h.s.c.ParentPID = os.Getpid()
	h.s.c.ProcessStart = platform.ProcessStart
	if out, err := exec.Command("git", "init", "-q", h.s.c.Directory).CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	h.launch("agy")

	parentMeta := map[string]any{"antigravity.google/conversation_id": "synthetic-agy-parent"}
	if reply, isError := h.tool("peers", map[string]any{}, parentMeta); isError {
		t.Fatalf("parent peers: %v", reply)
	}
	for _, sub := range []struct {
		id   string
		tool string
		args map[string]any
	}{
		{"synthetic-agy-sub-summary", "library_read", map[string]any{"item_id": "skill.pickup"}},
		{"synthetic-agy-sub-nullparent", "peers", map[string]any{}},
		{"synthetic-agy-sub-parents", "peers", map[string]any{}},
		{"synthetic-agy-sub-libstate", "library_state", map[string]any{}},
	} {
		subMeta := map[string]any{"antigravity.google/conversation_id": sub.id}
		if reply, isError := h.tool(sub.tool, sub.args, subMeta); isError {
			t.Fatalf("subagent %s %s: %v", sub.id, sub.tool, reply)
		}
	}
	for _, s := range h.sessions() {
		sub := strings.HasPrefix(s.ID, "synthetic-agy-sub-")
		if s.Subagent != sub || (sub && s.Alias != "") || (!sub && s.Alias == "") {
			t.Fatalf("session %+v", s)
		}
		if sub && (s.Succession == nil || s.Succession.Result != "refused" || s.Succession.Reason != "subagent") {
			t.Fatalf("subagent %s succession: %+v", s.ID, s.Succession)
		}
	}
	// The parent keeps its participant address and is not fenced with stale_holder.
	if reply, isError := h.tool("inbox", map[string]any{"participant_after": 0}, parentMeta); isError {
		t.Fatalf("parent inbox fenced after subagent call: %v", reply)
	}
	if reply, isError := h.tool("ack", map[string]any{"participant_through": 0}, parentMeta); isError {
		t.Fatalf("parent ack fenced after subagent call: %v", reply)
	}
}

// Top-level agy successors in the same MCP server — including one whose DB only has
// conversation_summaries (no conversation_parents table) and one whose row has not been
// written yet — register with subagent: false and succeed by same_host. An unknown lookup
// is not cached, so a later DB row marking a caller as a sub-agent still takes effect.
func TestAgyTopLevelSuccessorTakesAddress(t *testing.T) {
	home := t.TempDir()
	dbDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(dbDir, 0700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dbDir, "conversation_summaries.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	schema := `
CREATE TABLE conversation_summaries (
	conversation_id TEXT PRIMARY KEY,
	agent_name TEXT,
	parent_conversation_id TEXT,
	nesting_depth INTEGER NOT NULL DEFAULT 0
);
INSERT INTO conversation_summaries (conversation_id, agent_name, parent_conversation_id, nesting_depth) VALUES
	('synthetic-agy-parent', '', '', 0),
	('synthetic-agy-successor-row', '', '', 0);
`
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, "antigravity")
	h.parent = "/opt/agent/bin/agy"
	h.env["HOME"] = home
	h.s.c.ParentPID = os.Getpid()
	h.s.c.ProcessStart = platform.ProcessStart
	if out, err := exec.Command("git", "init", "-q", h.s.c.Directory).CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	h.launch("agy")

	parentMeta := map[string]any{"antigravity.google/conversation_id": "synthetic-agy-parent"}
	if reply, isError := h.tool("peers", map[string]any{}, parentMeta); isError {
		t.Fatalf("parent peers: %v", reply)
	}
	// Successor 1: top-level row in a DB without conversation_parents.
	succRowMeta := map[string]any{"antigravity.google/conversation_id": "synthetic-agy-successor-row"}
	if reply, isError := h.tool("peers", map[string]any{}, succRowMeta); isError {
		t.Fatalf("successor-row peers: %v", reply)
	}
	// Successor 2: no row yet while predecessors are still cached in s.sessions.
	succMissingMeta := map[string]any{"antigravity.google/conversation_id": "synthetic-agy-successor-missingrow"}
	if reply, isError := h.tool("peers", map[string]any{}, succMissingMeta); isError {
		t.Fatalf("successor-missingrow peers: %v", reply)
	}
	byID := map[string]core.Session{}
	for _, s := range h.sessions() {
		byID[s.ID] = s
	}
	for _, id := range []string{"synthetic-agy-successor-row", "synthetic-agy-successor-missingrow"} {
		s, ok := byID[id]
		if !ok {
			t.Fatalf("missing session %s", id)
		}
		if s.Subagent {
			t.Fatalf("expected top-level successor %s to have Subagent=false, got %+v", id, s)
		}
		// Reaching holder_active proves the caller was not refused as a subagent and entered
		// the same_host succession path (the holder just made a call inside the 30s guard).
		if s.Succession == nil || s.Succession.Result != "refused" || s.Succession.Reason != "holder_active" {
			t.Fatalf("expected %s to reach same_host (holder_active), got %+v", id, s.Succession)
		}
	}

	// Because missingrow was unknown and not cached, writing a sub-agent row for it later
	// causes its next tool call to re-check and mark it as a sub-agent.
	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO conversation_summaries (conversation_id, agent_name, parent_conversation_id, nesting_depth) VALUES ('synthetic-agy-successor-missingrow', 'research', 'synthetic-agy-parent', 1)`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if reply, isError := h.tool("peers", map[string]any{}, succMissingMeta); isError {
		t.Fatalf("late-row recheck peers: %v", reply)
	}
	for _, s := range h.sessions() {
		if s.ID == "synthetic-agy-successor-missingrow" {
			if !s.Subagent || s.Succession == nil || s.Succession.Reason != "subagent" {
				t.Fatalf("expected late sub-agent row to be picked up on re-check: %+v", s)
			}
		}
	}
}

// An OpenCode child session (recorded with non-empty parent_id in opencode.db's session table)
// registers with subagent: true, gets no participant address, and never fences its launched
// parent (#935).
func TestOpenCodeSubagentDoesNotTakeParentAddress(t *testing.T) {
	xdgData := t.TempDir()
	dbDir := filepath.Join(xdgData, "opencode")
	if err := os.MkdirAll(dbDir, 0700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dbDir, "opencode.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	schema := `
CREATE TABLE session (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	parent_id TEXT,
	slug TEXT NOT NULL,
	directory TEXT NOT NULL,
	title TEXT NOT NULL,
	version TEXT NOT NULL,
	agent TEXT,
	time_created INTEGER NOT NULL,
	time_updated INTEGER NOT NULL
);
INSERT INTO session (id, project_id, parent_id, slug, directory, title, version, agent, time_created, time_updated) VALUES
	('ses_synthetic_parent', 'proj1', NULL, 'parent', '/repo', 'Parent', '1.18.35', 'build', 1, 1),
	('ses_synthetic_child', 'proj1', 'ses_synthetic_parent', 'child', '/repo', 'Child', '1.18.35', 'explore', 2, 2),
	('ses_synthetic_child_libstate', 'proj1', 'ses_synthetic_parent', 'child2', '/repo', 'Child2', '1.18.35', 'explore', 3, 3);
`
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, "opencode")
	h.parent = "/opt/agent/bin/opencode"
	h.env["XDG_DATA_HOME"] = xdgData
	h.s.c.ParentPID = os.Getpid()
	h.s.c.ProcessStart = platform.ProcessStart
	if out, err := exec.Command("git", "init", "-q", h.s.c.Directory).CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	h.launch("opencode")

	parentArgs := map[string]any{openCodeField: "ses_synthetic_parent"}
	if reply, isError := h.tool("peers", parentArgs, nil); isError {
		t.Fatalf("parent peers: %v", reply)
	}
	childArgs := map[string]any{openCodeField: "ses_synthetic_child", "item_id": "skill.pickup"}
	if reply, isError := h.tool("library_read", childArgs, nil); isError {
		t.Fatalf("child library_read: %v", reply)
	}
	libStateArgs := map[string]any{openCodeField: "ses_synthetic_child_libstate"}
	if reply, isError := h.tool("library_state", libStateArgs, nil); isError {
		t.Fatalf("child library_state: %v", reply)
	}
	for _, s := range h.sessions() {
		sub := strings.HasPrefix(s.ID, "ses_synthetic_child")
		if s.Subagent != sub || (sub && s.Alias != "") || (!sub && s.Alias == "") {
			t.Fatalf("session %+v", s)
		}
		if sub && (s.Succession == nil || s.Succession.Result != "refused" || s.Succession.Reason != "subagent") {
			t.Fatalf("child %s succession: %+v", s.ID, s.Succession)
		}
	}
	// The parent keeps its participant address and is not fenced with stale_holder.
	inboxArgs := map[string]any{openCodeField: "ses_synthetic_parent", "participant_after": 0}
	if reply, isError := h.tool("inbox", inboxArgs, nil); isError {
		t.Fatalf("parent inbox fenced after child session call: %v", reply)
	}
	ackArgs := map[string]any{openCodeField: "ses_synthetic_parent", "participant_through": 0}
	if reply, isError := h.tool("ack", ackArgs, nil); isError {
		t.Fatalf("parent ack fenced after child session call: %v", reply)
	}

	// Positive control: a second top-level OpenCode session (parent_id NULL) in the same
	// server registers with subagent: false and succeeds by same_host.
	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO session (id, project_id, parent_id, slug, directory, title, version, agent, time_created, time_updated) VALUES ('ses_synthetic_successor', 'proj1', NULL, 'succ', '/repo', 'Successor', '1.18.35', 'build', 4, 4)`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	succArgs := map[string]any{openCodeField: "ses_synthetic_successor"}
	if reply, isError := h.tool("peers", succArgs, nil); isError {
		t.Fatalf("successor peers: %v", reply)
	}
	var found bool
	for _, s := range h.sessions() {
		if s.ID == "ses_synthetic_successor" {
			found = true
			// Reaching holder_active proves the top-level OpenCode successor was not refused
			// as a subagent and entered the same_host succession path.
			if s.Subagent || s.Succession == nil || s.Succession.Result != "refused" || s.Succession.Reason != "holder_active" {
				t.Fatalf("expected OpenCode top-level successor to reach same_host (holder_active): %+v", s)
			}
		}
	}
	if !found {
		t.Fatal("ses_synthetic_successor missing from sessions")
	}
}

// A thread first marked as a sub-agent while the daemon cannot register it keeps no cached
// registration: its next call registers it as a sub-agent before the tool runs.
func TestSubagentRegistersAgainAfterAFailure(t *testing.T) {
	h := newHarness(t, "codex-mcp-client")
	if out, err := exec.Command("git", "init", "-q", h.s.c.Directory).CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	h.launch("codex")
	if reply, isError := h.tool("peers", map[string]any{}, map[string]any{"threadId": "synthetic-thread"}); isError {
		t.Fatal(reply)
	}
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"ok":false,"code":"storage_error"}`))
	}))
	defer failing.Close()
	address := h.s.c.Address
	h.s.c.Address = strings.TrimPrefix(failing.URL, "http://")
	meta := map[string]any{"threadId": "synthetic-thread", "x-codex-turn-metadata": map[string]any{"thread_source": "subagent"}}
	if reply, isError := h.tool("peers", map[string]any{}, meta); !isError {
		t.Fatalf("registration did not fail: %v", reply)
	}
	h.s.c.Address = address
	if reply, isError := h.tool("peers", map[string]any{}, meta); isError {
		t.Fatal(reply)
	}
	if s := h.sessions()[0]; !s.Subagent || s.Alias != "" {
		t.Fatalf("after the failure: %+v", s)
	}
}

// Codex passes an MCP server only the variables that its env_vars lists (#247), so every
// variable that koinon mcp reads is in the launcher's list, except the ones named here.
func TestLauncherPassesEveryMCPVariable(t *testing.T) {
	exempt := map[string]string{
		"CLAUDE_CODE_SESSION_ID": "Claude identity, set by Claude Code",
		"GROK_SESSION_ID":        "Grok identity, set by Grok Build for its MCP servers",
		"CLAUDE_CONFIG_DIR":      "Claude only; Claude passes its environment",
		"XDG_DATA_HOME":          "OpenCode only; OpenCode passes its environment",
		"HOME":                   "Codex passes it to every MCP server",
	}
	read := regexp.MustCompile(`(?:Getenv|s\.home)\("([A-Z_]+)"`)
	files, _ := filepath.Glob("*.go")
	files = append(files, filepath.Join("..", "..", "cmd", "koinon", "main.go"))
	found := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range read.FindAllStringSubmatch(string(data), -1) {
			name := m[1]
			found++
			if file != files[len(files)-1] || strings.HasPrefix(name, "KOINON_") {
				if exempt[name] == "" && !slices.Contains(launcher.MCPVariables, name) {
					t.Errorf("%s reads %s, which the Codex launch does not pass", file, name)
				}
			}
		}
	}
	if found < 8 {
		t.Fatalf("found only %d environment reads", found)
	}
}

// A former holder that MCP registers again after a change of holder is refused, with
// stale_holder, when it reads or acknowledges the participant's inbox; the holder reads
// it (participants chunk 03).
func TestMCPParticipantInboxFencing(t *testing.T) {
	h := newHarness(t, "codex-mcp-client")
	if out, err := exec.Command("git", "init", "-q", h.s.c.Directory).CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	h.launch("codex")
	thread := func(id string) map[string]any { return map[string]any{"threadId": id} }
	h.tool("peers", map[string]any{}, thread("synthetic-a"))
	h.tool("peers", map[string]any{}, thread("synthetic-b"))
	secret, _ := core.ReadSecret(h.root)
	address := h.d.Addresses()[0]
	revision := func(id string) int64 {
		for _, s := range h.sessions() {
			if s.ID == id {
				return s.Revision
			}
		}
		t.Fatalf("no session %s", id)
		return 0
	}
	deadline := float64(time.Now().Unix() + 600)
	created, isError := h.tool("work_create", map[string]any{"title": "synthetic", "criteria": "synthetic", "non_goals": "synthetic", "key": "synthetic-create-retry", "deadline": deadline}, thread("synthetic-a"))
	if isError {
		t.Fatal(created)
	}
	workID := created["result"].(map[string]any)["work_id"]
	if result, isError := h.tool("memory_sync", map[string]any{}, thread("synthetic-a")); isError {
		t.Fatal(result)
	}
	var consumer string
	for _, session := range h.sessions() {
		if session.ID == "synthetic-a" {
			consumer = "participant:" + session.Address
		}
	}
	// A retires; B's renewal makes it the one qualifier, which fences A.
	if _, err := core.Call(context.Background(), address, secret, "/v1/sessions/retire", core.Mutation{Family: "codex", ID: "synthetic-a", IfRevision: revision("synthetic-a")}); err != nil {
		t.Fatal(err)
	}
	if _, err := core.Call(context.Background(), address, secret, "/v1/sessions/renew", core.Mutation{Family: "codex", ID: "synthetic-b", IfRevision: revision("synthetic-b")}); err != nil {
		t.Fatal(err)
	}
	for tool, args := range map[string]map[string]any{"inbox": {"participant_after": 0}, "ack": {"participant_through": 0}} {
		reply, isError := h.tool(tool, args, thread("synthetic-a"))
		if !isError || reply["code"] != "stale_holder" {
			t.Fatalf("%s by the former holder: %v", tool, reply)
		}
	}
	values := map[string]any{"work_id": workID, "if_revision": 1, "claim_generation": 1, "if_claim_revision": 1, "checkpoint": "synthetic", "next_artifact": "synthetic", "progress": "synthetic", "progress_deadline": deadline, "key": "synthetic-create-retry", "deadline": deadline, "title": "synthetic", "criteria": "synthetic", "non_goals": "synthetic", "outcome": "withdrawn", "proposed_assignee": "synthetic"}
	for _, op := range core.WorkOperations() {
		args := map[string]any{"consumer": consumer}
		for _, field := range core.WorkRequired[op] {
			args[field] = values[field]
		}
		result, isError := h.tool(strings.ReplaceAll(op, "-", "_"), args, thread("synthetic-a"))
		if !isError || result["code"] != "stale_holder" {
			t.Fatalf("stale MCP %s: %v", op, result)
		}
	}
	for _, tool := range []string{"memory_sync", "memory_ack", "memory_status", "memory_record"} {
		args := map[string]any{"consumer": consumer}
		if tool == "memory_record" {
			args["type"] = "status"
			args["body"] = "synthetic"
		}
		if result, isError := h.tool(tool, args, thread("synthetic-a")); !isError || result["code"] != "stale_holder" {
			t.Fatalf("stale MCP %s: %v", tool, result)
		}
	}
	reply, isError := h.tool("inbox", map[string]any{}, thread("synthetic-b"))
	participant, _ := reply["inbox"].(map[string]any)["participant"].(map[string]any)
	if isError || participant == nil || participant["address"] == nil {
		t.Fatalf("holder inbox: %v", reply)
	}
}
