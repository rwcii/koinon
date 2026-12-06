package setup

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestClaudeAskDeniesOnlyForRegisteredSessions(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		if r.URL.Path != "/v1/sessions/registered" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"registered":` + map[bool]string{true: "true", false: "false"}[body["session_id"] == "claude-registered"] + `}`))
	}))
	defer server.Close()
	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(stateDir, "secret"), []byte(strings.Repeat("a", 64)), 0600); err != nil {
		t.Fatal(err)
	}
	address := server.Listener.Addr().String()
	env := HookEnv{Getenv: func(k string) string {
		switch k {
		case "KOINON_STATE_DIR":
			return stateDir
		case "KOINON_DAEMON_ADDRESS":
			return address
		}
		return ""
	}, Now: time.Now}
	run := func(input string, e HookEnv) string {
		var out bytes.Buffer
		ClaudeAsk(strings.NewReader(input), &out, e)
		return out.String()
	}

	got := run(`{"session_id":"claude-registered","hook_event_name":"PreToolUse","tool_name":"AskUserQuestion","tool_input":{}}`, env)
	var decision struct {
		HookSpecificOutput struct {
			HookEventName            string `json:"hookEventName"`
			PermissionDecision       string `json:"permissionDecision"`
			PermissionDecisionReason string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(got), &decision); err != nil {
		t.Fatalf("registered session: no decision: %q", got)
	}
	if h := decision.HookSpecificOutput; h.HookEventName != "PreToolUse" || h.PermissionDecision != "deny" ||
		!strings.Contains(h.PermissionDecisionReason, "decision_create") {
		t.Fatalf("registered session: %+v", h)
	}
	mu.Lock()
	first := bodies[0]
	mu.Unlock()
	if first["family"] != "claude" || first["claude_reporter"] == nil {
		t.Fatalf("lookup body: %+v", first)
	}

	for name, input := range map[string]string{
		"unregistered": `{"session_id":"claude-other","tool_name":"AskUserQuestion"}`,
		"other tool":   `{"session_id":"claude-registered","tool_name":"Bash"}`,
		"no session":   `{"tool_name":"AskUserQuestion"}`,
		"bad input":    `not json`,
		"empty":        ``,
	} {
		if got := run(input, env); got != "" {
			t.Errorf("%s: wrote %q, want nothing", name, got)
		}
	}
	server.Close()
	if got := run(`{"session_id":"claude-registered","tool_name":"AskUserQuestion"}`, env); got != "" {
		t.Errorf("daemon down: wrote %q, want nothing", got)
	}
}

func TestClaudeAskHookGroupForm(t *testing.T) {
	group := claudeAsk.group("/opt/koinon/bin/koinon")
	if !claudeAsk.koinon(group) {
		t.Fatalf("setup's own group not recognized: %s", group)
	}
	for _, user := range []string{
		`{"matcher":"AskUserQuestion","hooks":[{"type":"command","command":"./mine.sh"}]}`,
		`{"matcher":"Bash","hooks":[{"type":"command","command":"'/opt/koinon/bin/koinon' hook claude-ask","timeout":10}]}`,
		`{"hooks":[{"type":"command","command":"'/opt/koinon/bin/koinon' hook claude-ask","timeout":10}]}`,
	} {
		if claudeAsk.koinon(json.RawMessage(user)) {
			t.Errorf("user group recognized as Koinon's: %s", user)
		}
	}
}

func TestCodexAskDeniesQuestionTools(t *testing.T) {
	var bodies []map[string]any
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true,"registered":true}`))
	}))
	defer server.Close()
	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(stateDir, "secret"), []byte(strings.Repeat("a", 64)), 0600); err != nil {
		t.Fatal(err)
	}
	env := HookEnv{Getenv: func(k string) string {
		switch k {
		case "KOINON_STATE_DIR":
			return stateDir
		case "KOINON_DAEMON_ADDRESS":
			return server.Listener.Addr().String()
		}
		return ""
	}, Now: time.Now}
	for _, tool := range []string{"request_user_input", "request_user_input_async"} {
		var out bytes.Buffer
		CodexAsk(strings.NewReader(`{"session_id":"synthetic-thread","tool_name":"`+tool+`"}`), &out, env)
		if !strings.Contains(out.String(), `"permissionDecision":"deny"`) || !strings.Contains(out.String(), "decision_create") {
			t.Errorf("%s: %q", tool, out.String())
		}
	}
	var out bytes.Buffer
	CodexAsk(strings.NewReader(`{"session_id":"synthetic-thread","tool_name":"shell"}`), &out, env)
	if out.Len() != 0 {
		t.Errorf("other tool: %q", out.String())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 || bodies[0]["family"] != "codex" || bodies[0]["claude_reporter"] != nil {
		t.Fatalf("lookups: %+v", bodies)
	}
}

// Grok runs the ~/.claude/settings.json group and gives its hooks GROK_SESSION_ID; the
// lookup then names the Grok session.
func TestClaudeAskUnderGrokNamesTheGrokSession(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"ok":true,"registered":true}`))
	}))
	defer server.Close()
	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(stateDir, "secret"), []byte(strings.Repeat("a", 64)), 0600); err != nil {
		t.Fatal(err)
	}
	env := HookEnv{Getenv: func(k string) string {
		switch k {
		case "KOINON_STATE_DIR":
			return stateDir
		case "KOINON_DAEMON_ADDRESS":
			return server.Listener.Addr().String()
		case "GROK_SESSION_ID":
			return "synthetic-grok-session"
		}
		return ""
	}, Now: time.Now}
	var out bytes.Buffer
	ClaudeAsk(strings.NewReader(`{"session_id":"synthetic-grok-session","tool_name":"ask_user_question"}`), &out, env)
	if !strings.Contains(out.String(), `"permissionDecision":"deny"`) {
		t.Fatalf("grok question not denied: %q", out.String())
	}
	if body["family"] != "grok" || body["session_id"] != "synthetic-grok-session" || body["claude_reporter"] != nil {
		t.Fatalf("lookup: %+v", body)
	}
}
