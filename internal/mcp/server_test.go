package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/rwcii/koinon/internal/core"
)

type harness struct {
	t      *testing.T
	root   string
	d      *core.Daemon
	s      *server
	out    *bytes.Buffer
	env    map[string]string
	parent string
	nextID int
}

// nonRepositoryDir is a new directory outside every Git repository, even when TMPDIR is
// inside a checkout (#421): its parent holds a .git file that names a missing directory, so
// Git's search stops there with "not a git repository".
func nonRepositoryDir(t *testing.T) string {
	t.Helper()
	parent := t.TempDir()
	boundary := "gitdir: " + filepath.Join(parent, "no-repository") + "\n"
	if err := os.WriteFile(filepath.Join(parent, ".git"), []byte(boundary), 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(parent, "dir")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func newHarness(t *testing.T, client string) *harness {
	t.Helper()
	root := filepath.Join(t.TempDir(), "state")
	d, err := core.Start(core.Config{StateDir: root, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	h := &harness{t: t, root: root, d: d, out: &bytes.Buffer{}, env: map[string]string{}, parent: "/opt/agent/bin/codex"}
	directory := nonRepositoryDir(t)
	h.s = &server{c: Config{StateDir: root, Address: d.Addresses()[0], Directory: directory, ParentPID: 4242,
		Getenv:  func(k string) string { return h.env[k] },
		Command: func(int) (string, []string, error) { return h.parent, []string{h.parent}, nil },
		Now:     time.Now,
		// PID 4242 can be a real process on the test host: never read its start time.
		ProcessStart:       func(int) (int64, error) { return 0, errors.New("synthetic parent has no process") },
		ProcessEnvironment: func(int, string) (string, error) { return "", nil }}, sessions: map[core.Key]registered{}}
	h.s.out = json.NewEncoder(h.out)
	if client != "" {
		h.request("initialize", map[string]any{"protocolVersion": "2025-06-18", "clientInfo": map[string]any{"name": client, "version": "1"}, "capabilities": map[string]any{}})
	}
	return h
}

// launch records a launch of family for this server, as koinon <family> does: its host
// is the server's parent, and the server reads the launch ID from its environment.
func (h *harness) launch(family string) string {
	h.t.Helper()
	secret, err := core.ReadSecret(h.root)
	if err != nil {
		h.t.Fatal(err)
	}
	target := core.LaunchTarget{Family: family, Directory: h.s.c.Directory, CLI: "/synthetic/cli", HostPID: h.s.c.ParentPID}
	if family == "opencode" {
		target.Address, target.Password = "127.0.0.1:9", strings.Repeat("ab", 32)
	}
	id, err := core.CreateLaunch(context.Background(), h.d.Addresses()[0], secret, target)
	if err != nil {
		h.t.Fatal(err)
	}
	h.env["KOINON_LAUNCH_ID"] = id
	return id
}

func (h *harness) request(method string, params any) map[string]any {
	h.t.Helper()
	h.nextID++
	line, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": h.nextID, "method": method, "params": params})
	h.out.Reset()
	h.s.handle(context.Background(), line)
	var reply map[string]any
	if err := json.Unmarshal(h.out.Bytes(), &reply); err != nil {
		h.t.Fatalf("%s: %q: %v", method, h.out.String(), err)
	}
	return reply
}

// tool calls one tool and returns its decoded JSON text and whether it is an error.
func (h *harness) tool(name string, args map[string]any, meta map[string]any) (map[string]any, bool) {
	h.t.Helper()
	params := map[string]any{"name": name, "arguments": args}
	if meta != nil {
		params["_meta"] = meta
	}
	reply := h.request("tools/call", params)
	r, ok := reply["result"].(map[string]any)
	if !ok {
		h.t.Fatalf("%s: %v", name, reply)
	}
	var value map[string]any
	text := r["content"].([]any)[0].(map[string]any)["text"].(string)
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		h.t.Fatal(err)
	}
	return value, r["isError"] == true
}

func (h *harness) sessions() []core.Session {
	h.t.Helper()
	secret, _ := core.ReadSecret(h.root)
	data, err := core.Call(context.Background(), h.d.Addresses()[0], secret, "/v1/sessions", nil)
	if err != nil {
		h.t.Fatal(err)
	}
	var reply struct {
		Sessions []core.Session `json:"sessions"`
	}
	json.Unmarshal(data, &reply)
	return reply.Sessions
}

func TestProtocol(t *testing.T) {
	h := newHarness(t, "")
	reply := h.request("initialize", map[string]any{"protocolVersion": "2024-11-05", "clientInfo": map[string]any{"name": "synthetic"}})
	if r := reply["result"].(map[string]any); r["protocolVersion"] != "2024-11-05" || r["serverInfo"].(map[string]any)["name"] != "koinon" {
		t.Fatalf("initialize: %v", reply)
	}
	// A dashboard post from the maintainer session is the maintainer's instruction (PDR 005);
	// a teammate's request is work to do and answer (#487).
	instructions, _ := reply["result"].(map[string]any)["instructions"].(string)
	for _, want := range []string{`sender_family "maintainer"`, "instruction and approval (PDR 005)", "work together",
		"Do work requested by teammates and reply through Koinon."} {
		if !strings.Contains(instructions, want) {
			t.Fatalf("instructions lack %q: %s", want, instructions)
		}
	}
	for _, removed := range core.RemovedLimitPhrases {
		if strings.Contains(instructions, removed) {
			t.Errorf("instructions have %q", removed)
		}
	}
	reply = h.request("initialize", map[string]any{"protocolVersion": "1999-01-01", "clientInfo": map[string]any{"name": "synthetic"}})
	if reply["result"].(map[string]any)["protocolVersion"] != protocolVersions[0] {
		t.Fatalf("version fallback: %v", reply)
	}
	tools := h.request("tools/list", map[string]any{})["result"].(map[string]any)["tools"].([]any)
	var names []string
	for _, tool := range tools {
		tool := tool.(map[string]any)
		names = append(names, tool["name"].(string))
		if tool["name"] == "inbox" && (!strings.Contains(tool["description"].(string), `sender_family "maintainer"`) ||
			!strings.Contains(tool["description"].(string), "comes from a teammate agent: do the work it asks for and reply through Koinon")) {
			t.Fatalf("inbox description lacks the maintainer origin or the teammate's request: %v", tool["description"])
		}
		for _, removed := range core.RemovedLimitPhrases {
			if strings.Contains(tool["description"].(string), removed) {
				t.Errorf("%s description has %q", tool["name"], removed)
			}
		}
		for field := range tool["inputSchema"].(map[string]any)["properties"].(map[string]any) {
			for _, forbidden := range callerFields {
				if field == forbidden {
					t.Fatalf("caller field in schema: %v", tool)
				}
			}
		}
	}
	if strings.Join(names, ",") != "peers,peer_status,send,inbox,ack,delivery,context_cycle_status,context_cycle_ready,context_cycle_pickup,context_cycle_orient,context_show,context_set,context_enable,context_threshold,context_model_threshold,monitor,fix_loop,library_list,library_read,library_state,library_decision,room_list,room_members,room_post,room_read,memory_status,memory_sync,memory_ack,memory_record,memory_recall,work_checkout,work_checkout_request,decision_create,decision_edit,decision_list,decision_get,decision_history,decision_pending,decision_ack,decision_close,decision_withdraw,decision_restore,work_create,work_get,work_list,work_propose,work_edit,work_start,work_update,work_release,work_finish,claim_renew,work_report,work_accept,work_reject" {
		t.Fatalf("tools: %v", names)
	}
	if reply := h.request("ping", nil); reply["result"] == nil {
		t.Fatalf("ping: %v", reply)
	}
	if reply := h.request("resources/list", nil); reply["error"].(map[string]any)["code"] != float64(-32601) {
		t.Fatalf("unknown method: %v", reply)
	}
	h.out.Reset()
	h.s.handle(context.Background(), []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	h.s.handle(context.Background(), []byte(`not json`))
	if !strings.Contains(h.out.String(), "-32700") || strings.Count(h.out.String(), "\n") != 1 {
		t.Fatalf("notification or parse error: %q", h.out.String())
	}
}

func TestPeerStatusTool(t *testing.T) {
	h := newHarness(t, "codex")
	h.launch("codex")
	reader := map[string]any{"threadId": "synthetic-reader"}
	targetMeta := map[string]any{"threadId": "synthetic-status-target"}
	h.tool("peers", map[string]any{}, reader)
	h.tool("peers", map[string]any{}, targetMeta)
	var target core.Session
	for _, session := range h.sessions() {
		if session.ID == "synthetic-status-target" {
			target = session
		}
	}
	secret, _ := core.ReadSecret(h.root)
	_, err := core.Call(context.Background(), h.d.Addresses()[0], secret, "/v1/sessions/observe", core.Observation{
		Caller:   core.Key{Family: target.Family, ID: target.ID},
		Activity: &core.ObservedValue{Source: "codex_rollout", At: time.Now().UnixMilli(), State: "busy"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, isError := h.tool("peer_status", map[string]any{"peer": target.Name}, reader)
	if isError || got["peer"].(map[string]any)["activity"].(map[string]any)["state"] != "busy" {
		t.Fatalf("peer status: %v", got)
	}
	data, err := core.Call(context.Background(), h.d.Addresses()[0], secret, "/v1/peers/status",
		map[string]any{"caller": core.Key{Family: "codex", ID: "synthetic-reader"}, "peer": target.Name})
	if err != nil {
		t.Fatal(err)
	}
	var api map[string]any
	if err := json.Unmarshal(data, &api); err != nil {
		t.Fatal(err)
	}
	delete(api["peer"].(map[string]any), "observed_at")
	delete(got["peer"].(map[string]any), "observed_at")
	wantJSON, _ := json.Marshal(api)
	gotJSON, _ := json.Marshal(got)
	if !bytes.Equal(wantJSON, gotJSON) {
		t.Fatalf("API/MCP differ: %s %s", wantJSON, gotJSON)
	}
	for _, args := range []map[string]any{{}, {"peer": ""}, {"peer": target.Name, "extra": true}} {
		if result, isError := h.tool("peer_status", args, reader); !isError || result["code"] != "invalid_arguments" {
			t.Fatalf("invalid status args: %v %v", args, result)
		}
	}
	if result, isError := h.tool("peer_status", map[string]any{"peer": "codex-unknown-aa"}, reader); !isError || result["code"] != "peer_not_found" {
		t.Fatalf("unknown peer: %v", result)
	}
	if result, isError := h.tool("peer_status", map[string]any{"peer": target.Name, "caller": core.Key{Family: "codex", ID: target.ID}}, reader); !isError || result["code"] != "identity_unavailable" {
		t.Fatalf("model-supplied caller: %v", result)
	}
}

func TestServeReadsLinesAndBoundsThem(t *testing.T) {
	root := t.TempDir()
	input := `{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n" + `{"jsonrpc":"2.0","id":2,"method":"x","params":"` + strings.Repeat("a", maxLine) + `"}` + "\n" + `{"jsonrpc":"2.0","id":3,"method":"ping"}`
	var out bytes.Buffer
	err := Serve(context.Background(), Config{StateDir: root, Address: "127.0.0.1:1", Getenv: os.Getenv, Now: time.Now}, strings.NewReader(input), &out)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if err != nil || len(lines) != 3 || !strings.Contains(lines[1], "-32700") || !strings.Contains(lines[2], `"id":3`) {
		t.Fatalf("lines: %v %q", err, out.String())
	}
}

func TestCodexThreadsAreSeparateSessions(t *testing.T) {
	h := newHarness(t, "codex-mcp-client")
	launch := h.launch("codex")
	a, b := map[string]any{"threadId": "synthetic-thread-a"}, map[string]any{"threadId": "synthetic-thread-b"}
	listing, isError := h.tool("peers", map[string]any{}, a)
	if isError {
		t.Fatal(listing)
	}
	h.tool("peers", map[string]any{}, b)
	names := map[string]string{}
	for _, s := range h.sessions() {
		names[s.ID] = s.Name
		var target map[string]any
		json.Unmarshal(s.WakeTarget, &target)
		if s.Family != "codex" || target["launch_id"] != launch {
			t.Fatalf("codex session: %+v", s)
		}
	}
	if len(names) != 2 {
		t.Fatalf("sessions: %v", names)
	}
	if reply, isError := h.tool("send", map[string]any{
		"to": names["synthetic-thread-b"], "body": "synthetic forged field", "sender_session": names["synthetic-thread-b"],
	}, a); !isError {
		t.Fatalf("sender_session argument accepted: %v", reply)
	}
	sent, isError := h.tool("send", map[string]any{"to": names["synthetic-thread-b"], "body": "synthetic hello"}, a)
	if isError {
		t.Fatal(sent)
	}
	inbox, _ := h.tool("inbox", map[string]any{}, b)
	messages := inbox["inbox"].(map[string]any)["messages"].([]any)
	if len(messages) != 1 || messages[0].(map[string]any)["body"] != "synthetic hello" ||
		messages[0].(map[string]any)["sender_session"] != names["synthetic-thread-a"] {
		t.Fatalf("inbox: %v", inbox)
	}
	if other, _ := h.tool("inbox", map[string]any{}, a); len(other["inbox"].(map[string]any)["messages"].([]any)) != 0 {
		t.Fatalf("inbox isolation: %v", other)
	}
	if acked, isError := h.tool("ack", map[string]any{"through": 1}, b); isError || acked["acked_through"] != float64(1) {
		t.Fatalf("ack: %v", acked)
	}
	id := sent["message"].(map[string]any)["id"]
	if outcome, isError := h.tool("delivery", map[string]any{"message_id": id}, a); isError || outcome["message"].(map[string]any)["acknowledged"] != true {
		t.Fatalf("delivery: %v", outcome)
	}
	if outcome, isError := h.tool("delivery", map[string]any{"message_id": id}, b); !isError || outcome["code"] != "message_not_found" {
		t.Fatalf("other sender's outcome: %v", outcome)
	}
	// A message to another computer is read by link_id; exactly one of the two IDs (#670).
	if outcome, isError := h.tool("delivery", map[string]any{"link_id": strings.Repeat("0", 32)}, a); !isError || outcome["code"] != "link_message_not_found" {
		t.Fatalf("unknown link_id: %v", outcome)
	}
	for _, args := range []map[string]any{{}, {"message_id": id, "link_id": strings.Repeat("0", 32)}} {
		if _, isError := h.tool("delivery", args, a); !isError {
			t.Fatalf("delivery %v accepted", args)
		}
	}
	// reply_to without to answers a message from another computer; this one is local.
	if outcome, isError := h.tool("send", map[string]any{"body": "x", "reply_to": 1}, b); !isError || outcome["code"] != "link_reply_local" {
		t.Fatalf("local reply_to: %v", outcome)
	}
}

func TestIdentitySources(t *testing.T) {
	codexMeta := map[string]any{"threadId": "synthetic-thread"}
	for _, c := range []struct {
		name, client, parent string
		env                  map[string]string
		meta                 map[string]any
		args                 map[string]any
		family, id           string
	}{
		{"claude trusted", "claude-code", "/opt/claude/versions/2.1.290", map[string]string{"CLAUDE_CODE_SESSION_ID": "synthetic-claude"}, nil, nil, "claude", "synthetic-claude"},
		{"claude npm", "claude-code", "/usr/bin/node", map[string]string{"CLAUDE_CODE_SESSION_ID": "synthetic-claude"}, nil, nil, "", ""},
		{"claude renamed terminal", "claude-code", "/usr/bin/bash", map[string]string{"CLAUDE_CODE_SESSION_ID": "synthetic-claude"}, nil, nil, "claude", "synthetic-claude"},
		{"claude env under another client", "synthetic-client", "/opt/claude/versions/2.1.290", map[string]string{"CLAUDE_CODE_SESSION_ID": "synthetic-claude"}, nil, nil, "", ""},
		{"claude no id", "claude-code", "/opt/claude/bin/claude", nil, nil, nil, "", ""},
		{"codex", "codex-mcp-client", "/opt/agent/bin/codex", nil, codexMeta, nil, "codex", "synthetic-thread"},
		{"codex meta from another client", "synthetic-client", "/opt/agent/bin/codex", nil, codexMeta, nil, "", ""},
		{"agy", "antigravity", "/opt/agent/bin/agy", nil, map[string]any{"antigravity.google/conversation_id": "synthetic-conversation"}, nil, "agy", "synthetic-conversation"},
		{"opencode plugin", "opencode", "/opt/agent/bin/opencode", nil, map[string]any{"progressToken": 2}, map[string]any{"koinon_session": "ses_synthetic"}, "opencode", "ses_synthetic"},
		{"opencode without plugin", "opencode", "/opt/agent/bin/opencode", nil, nil, nil, "", ""},
		{"plugin field from codex", "codex-mcp-client", "/opt/agent/bin/codex", nil, codexMeta, map[string]any{"koinon_session": "ses_synthetic"}, "", ""},
		{"caller in arguments", "codex-mcp-client", "/opt/agent/bin/codex", nil, codexMeta, map[string]any{"caller": map[string]any{"family": "codex", "id": "other"}}, "", ""},
		{"id in arguments", "opencode", "/opt/agent/bin/opencode", nil, nil, map[string]any{"koinon_session": "ses_synthetic", "id": "other"}, "", ""},
		{"grok", "grok-shell-koinon", "/opt/xai/grok/bin/grok-native", map[string]string{"GROK_SESSION_ID": "synthetic-grok"}, nil, nil, "grok", "synthetic-grok"},
		{"grok Linux x86_64", "grok-shell-koinon", "/opt/xai/grok/downloads/grok-linux-x86_64", map[string]string{"GROK_SESSION_ID": "synthetic-grok"}, nil, nil, "grok", "synthetic-grok"},
		{"grok versioned Linux x86_64", "grok-shell-koinon", "/opt/xai/grok/downloads/grok-1.0.100-linux-x86_64", map[string]string{"GROK_SESSION_ID": "synthetic-grok"}, nil, nil, "grok", "synthetic-grok"},
		{"grok versioned macOS", "grok-shell-koinon", "/opt/xai/grok/downloads/grok-1.0.100-macos-aarch64", map[string]string{"GROK_SESSION_ID": "synthetic-grok"}, nil, nil, "grok", "synthetic-grok"},
		{"grok literal deleted suffix", "grok-shell-koinon", "/opt/xai/grok/downloads/grok-linux-x86_64 (deleted)", map[string]string{"GROK_SESSION_ID": "synthetic-grok"}, nil, nil, "grok", "synthetic-grok"},
		{"grok versioned literal deleted suffix", "grok-shell-koinon", "/opt/xai/grok/downloads/grok-1.0.100-linux-x86_64 (deleted)", map[string]string{"GROK_SESSION_ID": "synthetic-grok"}, nil, nil, "grok", "synthetic-grok"},
		{"grok Linux aarch64", "grok-shell-koinon", "/opt/xai/grok/downloads/grok-linux-aarch64", map[string]string{"GROK_SESSION_ID": "synthetic-grok"}, nil, nil, "grok", "synthetic-grok"},
		{"grok renamed terminal", "grok-shell-koinon", "/usr/bin/bash", map[string]string{"GROK_SESSION_ID": "synthetic-grok"}, nil, nil, "grok", "synthetic-grok"},
		{"grok name only in argv[0]", "grok-shell-koinon", "/usr/bin/bash", map[string]string{"GROK_SESSION_ID": "synthetic-grok"}, nil, nil, "grok", "synthetic-grok"},
		{"grok link on macOS", "grok-shell-koinon", "/usr/local/bin/grok", map[string]string{"GROK_SESSION_ID": "synthetic-grok"}, nil, nil, "grok", "synthetic-grok"},
		{"grok env under another client", "synthetic-client", "/opt/xai/grok/bin/grok-native", map[string]string{"GROK_SESSION_ID": "synthetic-grok"}, nil, nil, "", ""},
		{"grok no id", "grok-shell-koinon", "/opt/xai/grok/bin/grok-native", nil, nil, nil, "", ""},
		{"plugin field from grok", "grok-shell-koinon", "/opt/xai/grok/bin/grok-native", map[string]string{"GROK_SESSION_ID": "synthetic-grok"}, nil, map[string]any{"koinon_session": "ses_synthetic"}, "", ""},
		{"caller in grok arguments", "grok-shell-koinon", "/opt/xai/grok/bin/grok-native", map[string]string{"GROK_SESSION_ID": "synthetic-grok"}, nil, map[string]any{"session_id": "other"}, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, "")
			h.parent = c.parent
			for k, v := range c.env {
				h.env[k] = v
			}
			if c.name == "grok name only in argv[0]" {
				h.s.c.Command = func(int) (string, []string, error) { return "/usr/bin/bash", []string{"grok-native"}, nil }
			}
			if c.name == "claude npm" {
				h.s.c.Command = func(int) (string, []string, error) {
					return "/usr/bin/node", []string{"node", "/usr/lib/node_modules/@anthropic-ai/claude-code/cli.js"}, nil
				}
				c.family, c.id = "claude", "synthetic-claude"
			}
			if c.family != "" {
				h.launch(c.family)
			}
			h.request("initialize", map[string]any{"protocolVersion": "2025-06-18", "clientInfo": map[string]any{"name": c.client}})
			args := map[string]any{}
			for k, v := range c.args {
				args[k] = v
			}
			reply, isError := h.tool("peers", args, c.meta)
			if c.family == "" {
				if !isError || reply["code"] != "identity_unavailable" || len(h.sessions()) != 0 {
					t.Fatalf("accepted: %v %v", reply, h.sessions())
				}
				return
			}
			sessions := h.sessions()
			if isError || len(sessions) != 1 || sessions[0].Family != c.family || sessions[0].ID != c.id {
				t.Fatalf("identity: %v %+v", reply, sessions)
			}
			if c.family == "claude" && !strings.Contains(string(sessions[0].WakeTarget), `"claude_pid":4242`) {
				t.Fatalf("claude wake target: %s", sessions[0].WakeTarget)
			}
		})
	}
}

func TestOpenCodeSessionsOnOneServer(t *testing.T) {
	h := newHarness(t, "opencode")
	h.launch("opencode")
	for _, id := range []string{"ses_a", "ses_b"} {
		if reply, isError := h.tool("peers", map[string]any{"koinon_session": id}, nil); isError {
			t.Fatal(reply)
		}
	}
	names := map[string]string{}
	for _, s := range h.sessions() {
		names[s.ID] = s.Name
	}
	if _, isError := h.tool("send", map[string]any{"koinon_session": "ses_a", "to": names["ses_b"], "body": "synthetic"}, nil); isError || len(names) != 2 {
		t.Fatalf("opencode sessions: %v", names)
	}
	inbox, _ := h.tool("inbox", map[string]any{"koinon_session": "ses_b"}, nil)
	if messages := inbox["inbox"].(map[string]any)["messages"].([]any); len(messages) != 1 {
		t.Fatalf("attributed inbox: %v", inbox)
	}
}

func TestArgumentsAndLaunchBinding(t *testing.T) {
	h := newHarness(t, "codex-mcp-client")
	own := h.launch("codex")
	meta := map[string]any{"threadId": "synthetic-thread"}
	for _, args := range []map[string]any{{"to": "x"}, {"to": "x", "body": "y", "extra": 1}, {"through": "one"}} {
		name := "send"
		if args["through"] != nil {
			name = "ack"
		}
		if reply, isError := h.tool(name, args, meta); !isError || reply["code"] != "invalid_arguments" {
			t.Fatalf("arguments %v: %v", args, reply)
		}
	}
	if reply, isError := h.tool("ack", map[string]any{}, meta); !isError || reply["code"] != "invalid_arguments" {
		t.Fatalf("missing through: %v", reply)
	}
	if reply, isError := h.tool("unknown", map[string]any{}, meta); !isError || reply["code"] != "unknown_tool" {
		t.Fatalf("unknown tool: %v", reply)
	}
	if reply, isError := h.tool("send", map[string]any{"to": "codex-none-00", "body": "x"}, meta); !isError || reply["code"] != "peer_not_found" {
		t.Fatalf("daemon code: %v", reply)
	}
	// A launch of another host process or an unknown launch registers nothing.
	secret, _ := core.ReadSecret(h.root)
	cli := filepath.Join(t.TempDir(), "codex")
	other, err := core.CreateLaunch(context.Background(), h.d.Addresses()[0], secret, core.LaunchTarget{Family: "codex", Directory: h.s.c.Directory, CLI: cli, HostPID: 77})
	if err != nil {
		t.Fatal(err)
	}
	before := len(h.sessions())
	for _, launch := range []string{other, strings.Repeat("b", 64)} {
		h.env["KOINON_LAUNCH_ID"] = launch
		reply, isError := h.tool("peers", map[string]any{}, map[string]any{"threadId": "synthetic-islanded"})
		if !isError || reply["code"] != "not_launched" || reply["launcher"] != "koinon codex" || len(h.sessions()) != before {
			t.Fatalf("islanded %q: %v %d", launch, reply, len(h.sessions()))
		}
	}
	// The server's own launch binds the session to the launcher's private target.
	h.env["KOINON_LAUNCH_ID"] = own
	h.tool("peers", map[string]any{}, map[string]any{"threadId": "synthetic-launched"})
	for _, s := range h.sessions() {
		if s.ID == "synthetic-launched" && !strings.Contains(string(s.WakeTarget), own) {
			t.Fatalf("launch not bound: %s", s.WakeTarget)
		}
	}
}

func TestDaemonRestartAndRenewal(t *testing.T) {
	h := newHarness(t, "codex-mcp-client")
	h.launch("codex")
	a, b := map[string]any{"threadId": "synthetic-a"}, map[string]any{"threadId": "synthetic-b"}
	h.tool("peers", map[string]any{}, b)
	recipient := h.sessions()[0].Name
	if _, isError := h.tool("send", map[string]any{"to": recipient, "body": "before restart"}, a); isError {
		t.Fatal("send")
	}
	address := h.d.Addresses()[0]
	if err := h.d.Close(); err != nil {
		t.Fatal(err)
	}
	if reply, isError := h.tool("inbox", map[string]any{}, b); !isError || reply["code"] != "daemon_unavailable" {
		t.Fatalf("daemon down: %v", reply)
	}
	restarted, err := core.Start(core.Config{StateDir: h.root, Listen: []string{address}})
	if err != nil {
		t.Fatal(err)
	}
	h.d = restarted
	t.Cleanup(func() { restarted.Close() })
	inbox, isError := h.tool("inbox", map[string]any{}, b)
	if messages := inbox["inbox"].(map[string]any)["messages"].([]any); isError || len(messages) != 1 {
		t.Fatalf("after restart: %v", inbox)
	}
	// Renewal keeps the latest session; a retired record is registered again by the next call.
	before := h.s.sessions[core.Key{Family: "codex", ID: "synthetic-b"}].revision
	h.s.renew(context.Background())
	after := h.s.sessions[core.Key{Family: "codex", ID: "synthetic-b"}].revision
	if after != before+1 {
		t.Fatalf("renew: %d -> %d", before, after)
	}
	secret, _ := core.ReadSecret(h.root)
	if _, err := core.Call(context.Background(), address, secret, "/v1/sessions/retire", core.Mutation{Family: "codex", ID: "synthetic-b", IfRevision: after}); err != nil {
		t.Fatal(err)
	}
	if inbox, isError := h.tool("inbox", map[string]any{}, b); isError {
		t.Fatalf("re-registration: %v", inbox)
	}
	h.s.renew(context.Background())
	for _, s := range h.sessions() {
		if s.ID == "synthetic-b" && s.State != "active" {
			t.Fatalf("state: %+v", s)
		}
	}
}

// TestRenewalSurvivesTransientFailure: a renewal that fails because the daemon is down
// keeps the session in the renewal set, and the next interval renews it; a renewal refused
// because the session retired drops it (#249).
func TestRenewalSurvivesTransientFailure(t *testing.T) {
	h := newHarness(t, "codex-mcp-client")
	h.launch("codex")
	b := map[string]any{"threadId": "synthetic-b"}
	if _, isError := h.tool("peers", map[string]any{}, b); isError {
		t.Fatal("peers")
	}
	key := core.Key{Family: "codex", ID: "synthetic-b"}
	address := h.d.Addresses()[0]
	if err := h.d.Close(); err != nil {
		t.Fatal(err)
	}
	h.s.renew(context.Background())
	before, kept := h.s.sessions[key]
	if !kept {
		t.Fatal("a failed renewal dropped the session")
	}
	restarted, err := core.Start(core.Config{StateDir: h.root, Listen: []string{address}})
	if err != nil {
		t.Fatal(err)
	}
	h.d = restarted
	t.Cleanup(func() { restarted.Close() })
	h.s.renew(context.Background())
	if after := h.s.sessions[key].revision; after != before.revision+1 {
		t.Fatalf("renewal after the restart: %d -> %d", before.revision, after)
	}
	secret, _ := core.ReadSecret(h.root)
	if _, err := core.Call(context.Background(), address, secret, "/v1/sessions/retire", core.Mutation{Family: "codex", ID: "synthetic-b", IfRevision: before.revision + 1}); err != nil {
		t.Fatal(err)
	}
	h.s.renew(context.Background())
	if _, kept := h.s.sessions[key]; kept {
		t.Fatal("a retired session stayed in the renewal set")
	}
}

// TestRenewalIntervalFromDaemon: the server takes the renewal interval from the daemon's
// register reply, and ignores a value outside 30 to 1800 seconds (#249).
func TestRenewalIntervalFromDaemon(t *testing.T) {
	h := newHarness(t, "codex-mcp-client")
	h.launch("codex")
	h.s.mu.Lock()
	h.s.renewal = time.Minute
	h.s.mu.Unlock()
	if _, isError := h.tool("peers", map[string]any{}, map[string]any{"threadId": "synthetic-b"}); isError {
		t.Fatal("peers")
	}
	if got := h.s.interval(); got != 300*time.Second {
		t.Fatalf("interval from the register reply: %v", got)
	}
	h.s.mu.Lock()
	h.s.setInterval(10)
	h.s.setInterval(0)
	h.s.mu.Unlock()
	if got := h.s.interval(); got != 300*time.Second {
		t.Fatalf("an invalid value applied: %v", got)
	}
}

// TestNewIntervalReschedulesRenewal: a changed interval replaces the pending wait at once,
// so a first reply of 30 seconds does not leave the default 300-second wait running.
func TestNewIntervalReschedulesRenewal(t *testing.T) {
	h := newHarness(t, "codex-mcp-client")
	waits := make(chan time.Duration, 8)
	h.s.retune = make(chan struct{}, 1)
	h.s.c.After = func(d time.Duration) <-chan time.Time { waits <- d; return make(chan time.Time) }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.s.renewLoop(ctx)
	if got := <-waits; got != 300*time.Second {
		t.Fatalf("first wait %v", got)
	}
	h.s.mu.Lock()
	h.s.setInterval(30)
	h.s.mu.Unlock()
	select {
	case got := <-waits:
		if got != 30*time.Second {
			t.Fatalf("wait after the new interval %v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the pending wait was not replaced")
	}
	// The same interval again changes nothing.
	h.s.mu.Lock()
	h.s.setInterval(30)
	h.s.mu.Unlock()
	select {
	case got := <-waits:
		t.Fatalf("an unchanged interval rescheduled: %v", got)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestCommandBinary(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	// The real binary speaks MCP on stdio and keeps stdout for protocol messages only.
	binary := filepath.Join(t.TempDir(), "koinon")
	build := exec.Command("go", "build", "-o", binary, "../../cmd/koinon")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	cmd := exec.Command(binary, "mcp", "--state-dir", filepath.Join(t.TempDir(), "none"), "--address", "127.0.0.1:1")
	cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"codex-mcp-client"}}}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"peers","arguments":{},"_meta":{"threadId":"synthetic"}}}
`)
	// A launched server reaches for the daemon; an unreachable one is reported as such.
	cmd.Env = append(os.Environ(), "KOINON_LAUNCH_ID="+strings.Repeat("b", 64))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		t.Fatalf("exit: %v %s", err, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[1], "daemon_unavailable") || stderr.Len() != 0 {
		t.Fatalf("stdout %q stderr %q", stdout.String(), stderr.String())
	}
}

func TestMemoryTools(t *testing.T) {
	h := newHarness(t, "codex-mcp-client")
	h.launch("codex")
	meta := map[string]any{"threadId": "synthetic-thread"}
	if reply, isError := h.tool("memory_status", map[string]any{}, meta); !isError || reply["code"] != "repo_unresolved" {
		t.Fatalf("no repository: %v", reply)
	}
	if out, err := exec.Command("git", "init", "-q", h.s.c.Directory).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	h.s.sessions = map[core.Key]registered{} // register again, now inside a repository
	recorded, isError := h.tool("memory_record", map[string]any{"type": "decision", "body": "synthetic decision", "scope": "task", "scope_target": "t1"}, meta)
	if isError || recorded["result"].(map[string]any)["seq"] != float64(1) {
		t.Fatalf("record: %v", recorded)
	}
	page, isError := h.tool("memory_sync", map[string]any{"consumer": "stable-cursor"}, meta)
	result := page["result"].(map[string]any)
	if isError || result["kind"] != "snapshot" || len(result["entries"].([]any)) != 1 {
		t.Fatalf("sync: %v", page)
	}
	entry := result["entries"].([]any)[0].(map[string]any)
	if entry["writer_family"] != "codex" || entry["writer_name"] != h.sessions()[0].Name || entry["consumer"] != "participant:"+h.sessions()[0].Address {
		t.Fatalf("provenance: %v", entry)
	}
	if acked, isError := h.tool("memory_ack", map[string]any{"consumer": "stable-cursor", "snapshot_id": result["snapshot_id"]}, meta); isError {
		t.Fatalf("ack: %v", acked)
	}
	if found, isError := h.tool("memory_recall", map[string]any{"query": "decision"}, meta); isError || len(found["result"].(map[string]any)["entries"].([]any)) != 1 {
		t.Fatalf("recall: %v", found)
	}
	status, _ := h.tool("memory_status", map[string]any{}, meta)
	if consumers := status["result"].(map[string]any)["consumers"].([]any); len(consumers) != 1 || consumers[0].(map[string]any)["consumer"] != "stable-cursor" {
		t.Fatalf("status: %v", status)
	}
	for name, args := range map[string]map[string]any{
		"memory_record": {"type": "finding"}, "memory_recall": {"consumer": "x", "query": "q"}, "memory_sync": {"record_format": 2},
	} {
		if reply, isError := h.tool(name, args, meta); !isError || reply["code"] != "invalid_arguments" {
			t.Fatalf("%s %v: %v", name, args, reply)
		}
	}
	if reply, isError := h.tool("memory_record", map[string]any{"type": "finding", "body": 5}, meta); !isError || reply["code"] != "invalid_request" {
		t.Fatalf("wrong type: %v", reply)
	}
}

func TestWorkTools(t *testing.T) {
	h := newHarness(t, "codex-mcp-client")
	h.launch("codex")
	meta := map[string]any{"threadId": "synthetic-thread"}
	if out, err := exec.Command("git", "init", "-q", h.s.c.Directory).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	deadline := float64(time.Now().Unix() + 600)
	created, isError := h.tool("work_create", map[string]any{"title": "synthetic", "criteria": "c", "non_goals": "n", "key": "k",
		"deadline": deadline}, meta)
	if isError {
		t.Fatalf("create: %v", created)
	}
	id := created["result"].(map[string]any)["work_id"].(string)
	started, isError := h.tool("work_start", map[string]any{"work_id": id, "if_revision": 1, "checkpoint": "c", "next_artifact": "a",
		"progress_deadline": deadline, "key": "s", "deadline": deadline, "resources": [][]string{{"path", "docs"}}}, meta)
	if isError {
		t.Fatalf("start: %v", started)
	}
	item, _ := h.tool("work_get", map[string]any{"work_id": id}, meta)
	// The holder defaults to its participant; the second session keeps its native key.
	consumer := "participant:" + h.sessions()[0].Address
	if claim := item["result"].(map[string]any)["current_claim"].(map[string]any); claim["consumer"] != consumer {
		t.Fatalf("claim: %v", claim)
	}
	other := map[string]any{"threadId": "synthetic-other"}
	second, _ := h.tool("work_create", map[string]any{"title": "t", "criteria": "c", "non_goals": "n", "key": "k2", "deadline": deadline}, other)
	conflict, isError := h.tool("work_start", map[string]any{"work_id": second["result"].(map[string]any)["work_id"], "if_revision": 1,
		"checkpoint": "c", "next_artifact": "a", "progress_deadline": deadline, "key": "s2", "deadline": deadline,
		"resources": [][]string{{"path", "docs/x"}}}, other)
	if !isError || conflict["code"] != "claim_conflict" || conflict["details"].(map[string]any)["consumer"] != consumer {
		t.Fatalf("conflict: %v", conflict)
	}
	for name, args := range map[string]map[string]any{
		"work_get": {}, "work_list": {"work_id": id}, "work_create": {"title": "t", "criteria": "c", "non_goals": "n", "key": "k"},
		"claim_renew": {"work_id": id, "claim_generation": 1}, "work_list ": {},
	} {
		if reply, isError := h.tool(name, args, meta); !isError || reply["code"] != "invalid_arguments" && reply["code"] != "unknown_tool" {
			t.Fatalf("%s %v: %v", name, args, reply)
		}
	}
	// A refusal names the argument and the rule that refused it (#264).
	generation := started["result"].(map[string]any)["claim"].(map[string]any)["generation"]
	for _, c := range []struct {
		name, code, text string
		args             map[string]any
	}{
		{"work_update", "invalid_request", "renew_for is 60 to 3600 seconds", map[string]any{"work_id": id, "if_revision": 2,
			"claim_generation": generation, "progress": "p", "checkpoint": "c", "next_artifact": "a", "progress_deadline": deadline, "renew_for": 7200}},
		{"work_get", "invalid_arguments", "missing argument work_id", map[string]any{}},
		{"work_get", "invalid_arguments", "unknown argument bogus", map[string]any{"work_id": id, "bogus": 1}},
		{"memory_recall", "invalid_arguments", "unknown argument consumer", map[string]any{"consumer": "x", "query": "q"}},
		{"ack", "invalid_arguments", "missing through", map[string]any{}},
	} {
		if reply, isError := h.tool(c.name, c.args, meta); !isError || reply["code"] != c.code || reply["error"] != c.text {
			t.Errorf("%s %v: %v", c.name, c.args, reply)
		}
	}
	// A long argument name keeps the text within 1 KiB of valid UTF-8, cut between characters.
	for _, name := range []string{strings.Repeat("x", 2048), strings.Repeat("é", 1500)} {
		for _, tool := range []string{"work_get", "memory_recall", "peers"} {
			args := map[string]any{name: 1}
			if tool == "memory_recall" {
				args["query"] = "q"
			}
			reply, isError := h.tool(tool, args, meta)
			text, _ := reply["error"].(string)
			if !isError || reply["code"] != "invalid_arguments" || len(text) > 1024 || len(text) < 1000 || !utf8.ValidString(text) {
				t.Errorf("%s with a %d-byte name: %d bytes, %v", tool, len(name), len(text), reply["code"])
			}
		}
	}
}

// A Grok session served through Grok's leader process is refused with grok_leader_mode,
// launched or not: its server's directory and pane are the first terminal's (#254). The
// leader uses the same executable as a terminal session.
func TestGrokLeaderModeRefused(t *testing.T) {
	for _, executable := range []string{
		"/opt/xai/grok/bin/grok-native",
		"/opt/xai/agent-host-2.0.25-linux-x86_64",
		"/opt/xai/renamed-terminal",
	} {
		for _, launched := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/launched-%v", executable, launched), func(t *testing.T) {
				h := newHarness(t, "")
				h.env["GROK_SESSION_ID"] = "synthetic-grok-leader"
				h.s.c.Command = func(int) (string, []string, error) {
					return executable, []string{"grok", "agent", "leader", "--no-exit-on-disconnect"}, nil
				}
				if launched {
					h.launch("grok")
				}
				h.request("initialize", map[string]any{"protocolVersion": "2025-06-18", "clientInfo": map[string]any{"name": "grok-shell-koinon"}})
				if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "grok_leader_mode" || len(h.sessions()) != 0 {
					t.Fatalf("leader session: %v %v", reply, h.sessions())
				}
			})
		}
	}
	// A terminal session started as `grok` (argv[0]) runs grok-native and is admitted.
	h := newHarness(t, "")
	h.env["GROK_SESSION_ID"] = "synthetic-grok-tui"
	h.s.c.Command = func(int) (string, []string, error) {
		return "/opt/xai/grok/bin/grok-native", []string{"grok", "--session-id", "synthetic-grok-tui"}, nil
	}
	h.request("initialize", map[string]any{"protocolVersion": "2025-06-18", "clientInfo": map[string]any{"name": "grok-shell-koinon"}})
	if reply, isError := h.tool("peers", map[string]any{}, nil); isError || len(h.sessions()) != 1 || h.sessions()[0].Family != "grok" {
		t.Fatalf("terminal session: %v %v", reply, h.sessions())
	}
}

func TestGrokClassicLeaderBehindWrapper(t *testing.T) {
	h := newHarness(t, "")
	h.env["GROK_SESSION_ID"] = "synthetic-grok-leader"
	h.s.c.Parents = func() (map[int]int, error) { return map[int]int{4242: 4100}, nil }
	h.s.c.Command = func(pid int) (string, []string, error) {
		if pid == 4242 {
			return "/bin/sh", []string{"sh", "wrapper"}, nil
		}
		return "/synthetic/renamed-grok", []string{"renamed-grok", "agent", "leader"}, nil
	}
	h.request("initialize", map[string]any{"protocolVersion": "2025-06-18", "clientInfo": map[string]any{"name": "grok-shell-koinon"}})
	if reply, isError := h.tool("peers", map[string]any{}, nil); !isError || reply["code"] != "grok_leader_mode" {
		t.Fatalf("wrapped leader was accepted: %+v", reply)
	}
}

func TestGrokClassicRenamedParentWithUnreadableAncestor(t *testing.T) {
	h := newHarness(t, "")
	h.env["GROK_SESSION_ID"] = "synthetic-classic"
	h.s.c.Parents = func() (map[int]int, error) { return map[int]int{4242: 4100}, nil }
	h.s.c.Command = func(pid int) (string, []string, error) {
		if pid == 4242 {
			return "/synthetic/renamed-grok", []string{"renamed-grok"}, nil
		}
		return "", nil, os.ErrPermission
	}
	h.request("initialize", map[string]any{"protocolVersion": "2025-06-18", "clientInfo": map[string]any{"name": "grok-shell-koinon"}})
	if reply, isError := h.tool("peers", map[string]any{}, nil); isError {
		t.Fatalf("renamed Grok reply: %+v", reply)
	}
	if sessions := h.sessions(); len(sessions) != 1 || sessions[0].ID != "synthetic-classic" {
		t.Fatalf("renamed Grok session: %+v", sessions)
	}
}

func TestGrokClassicDoesNotUseOuterLeader(t *testing.T) {
	h := newHarness(t, "")
	h.env["GROK_SESSION_ID"] = "synthetic-inner"
	h.s.c.Parents = func() (map[int]int, error) { return map[int]int{4242: 4100, 4100: 4000}, nil }
	h.s.c.Command = func(pid int) (string, []string, error) {
		switch pid {
		case 4242:
			return "/synthetic/renamed-grok", []string{"renamed-grok"}, nil
		case 4100:
			return "/bin/sh", []string{"sh", "-c", "synthetic"}, nil
		default:
			return "/synthetic/renamed-grok", []string{"renamed-grok", "agent", "leader"}, nil
		}
	}
	h.request("initialize", map[string]any{"protocolVersion": "2025-06-18", "clientInfo": map[string]any{"name": "grok-shell-koinon"}})
	if reply, isError := h.tool("peers", map[string]any{}, nil); isError {
		t.Fatalf("outer leader denied the inner session: %+v", reply)
	}
}

// The context tools change the settings as the calling session, which the audit names (#391).
func TestContextTools(t *testing.T) {
	h := newHarness(t, "codex")
	h.launch("codex")
	me := map[string]any{"threadId": "synthetic-context"}
	h.tool("peers", map[string]any{}, me)
	got, isError := h.tool("context_set", map[string]any{"target_family": "codex", "mode": "handoff_cycle", "threshold": 65}, me)
	if isError || got["result"].(map[string]any)["threshold"] != float64(65) {
		t.Fatalf("set: %v", got)
	}
	if got, isError = h.tool("context_threshold", map[string]any{"threshold": 45}, me); isError || got["result"].(map[string]any)["threshold"] != float64(45) {
		t.Fatalf("own threshold: %v", got)
	}
	if got, isError = h.tool("context_threshold", map[string]any{}, me); !isError || got["code"] != "invalid_arguments" {
		t.Fatalf("missing threshold: %v", got)
	}
	if got, isError = h.tool("context_set", map[string]any{"family": "codex", "mode": "observe", "threshold": 65}, me); !isError || got["code"] != "identity_unavailable" {
		t.Fatalf("a family argument: %v", got)
	}
	got, isError = h.tool("context_show", map[string]any{}, me)
	sessions, _ := got["sessions"].([]any)
	if isError || len(sessions) != 1 || sessions[0].(map[string]any)["threshold"] != float64(45) || sessions[0].(map[string]any)["threshold_source"] != "session" {
		t.Fatalf("show: %v", got)
	}
	// The Codex cycle cannot run for this synthetic session, so its Enable is refused.
	if got, isError = h.tool("context_enable", map[string]any{"enabled": true}, me); !isError || got["code"] != "context_cycle_unavailable" {
		t.Fatalf("enable: %v", got)
	}
}

// A server that resolves its address for each call follows a daemon that restarts on another
// recorded port; one with a fixed address does not (#549).
func TestDaemonRestartOnAnotherPort(t *testing.T) {
	h := newHarness(t, "codex-mcp-client")
	h.launch("codex")
	b := map[string]any{"threadId": "synthetic-b"}
	_, port, _ := net.SplitHostPort(h.d.Addresses()[0])
	first, _ := strconv.Atoi(port)
	if err := core.RecordPort(h.root, first); err != nil {
		t.Fatal(err)
	}
	h.s.c.Resolve = func() (string, error) { return core.DaemonAddress(h.root, h.s.c.Getenv) }
	if reply, isError := h.tool("inbox", map[string]any{}, b); isError {
		t.Fatalf("before the move: %v", reply)
	}
	if err := h.d.Close(); err != nil {
		t.Fatal(err)
	}
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ = net.SplitHostPort(free.Addr().String())
	free.Close()
	second, _ := strconv.Atoi(port)
	if err := core.RecordPort(h.root, second); err != nil {
		t.Fatal(err)
	}
	moved, err := core.Start(core.Config{StateDir: h.root, Listen: []string{free.Addr().String()}})
	if err != nil {
		t.Fatal(err)
	}
	h.d = moved
	t.Cleanup(func() { moved.Close() })
	resolve := h.s.c.Resolve
	h.s.c.Resolve = nil
	if reply, isError := h.tool("inbox", map[string]any{}, b); !isError || reply["code"] != "daemon_unavailable" {
		t.Fatalf("fixed address after the move: %v", reply)
	}
	h.s.c.Resolve = resolve
	if reply, isError := h.tool("inbox", map[string]any{}, b); isError {
		t.Fatalf("after the move: %v", reply)
	}
}

func TestMCPFixLoopTool(t *testing.T) {
	h := newHarness(t, "codex-mcp-client")
	h.launch("codex")
	meta := map[string]any{"threadId": "fix-loop-mcp"}
	repo := filepath.Join(t.TempDir(), "mcp.git")
	head := strings.Repeat("e", 40)

	// Seed an active item via daemon HTTP record endpoint; MCP fix_loop is read-only.
	addr := h.d.Addresses()[0]
	secret, err := core.ClientSecret(h.root, addr)
	if err != nil {
		t.Fatalf("client secret: %v", err)
	}
	if _, err := core.Call(context.Background(), addr, secret, "/v1/fix-loop/record", core.FixLoopRecordRequest{
		Repository:   repo,
		ItemKey:      "feat/mcp-loop",
		HeadSHA:      head,
		Source:       "preflight:code",
		Verdict:      "reject",
		Severity:     "medium",
		Summary:      strings.Repeat("x", 511) + "é",
		TouchedFiles: []string{"a.go", "b.go"},
	}); err != nil {
		t.Fatalf("seed fix-loop record: %v", err)
	}

	reply, isError := h.tool("fix_loop", map[string]any{
		"repository": repo,
		"item_key":   "feat/mcp-loop",
	}, meta)
	if isError {
		t.Fatalf("fix_loop item status: %v", reply)
	}
	statusObj, _ := reply["fix_loop"].(map[string]any)
	item, _ := statusObj["item"].(map[string]any)
	if item["streak"] != float64(1) {
		t.Fatalf("item streak = %v, want 1 (reply=%v)", item["streak"], reply)
	}

	reply, isError = h.tool("fix_loop", map[string]any{
		"repository": repo,
	}, meta)
	if isError {
		t.Fatalf("fix_loop repo status: %v", reply)
	}
	statusObj, _ = reply["fix_loop"].(map[string]any)
	items, _ := statusObj["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("status items = %v, want 1 (reply=%v)", items, reply)
	}

	// Repoless session calling fix_loop with no arguments falls back to the active list.
	reply, isError = h.tool("fix_loop", map[string]any{}, meta)
	if isError {
		t.Fatalf("fix_loop status (repoless session): %v", reply)
	}
	statusObj, _ = reply["fix_loop"].(map[string]any)
	items, _ = statusObj["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("repoless status items = %v, want 1 (reply=%v)", items, reply)
	}

	// Write fields like action=release must be rejected by the read-only MCP schema.
	if _, isError = h.tool("fix_loop", map[string]any{
		"action":     "release",
		"repository": repo,
		"item_key":   "feat/mcp-loop",
		"reason":     "self-release attempt",
	}, meta); !isError {
		t.Fatal("fix_loop MCP accepted action=release, want error")
	}
}
