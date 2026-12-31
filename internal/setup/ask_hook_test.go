package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/core"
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

// askServer answers /v1/sessions/registered with registered=true for the IDs in registered,
// and records each request body.
func askServer(t *testing.T, registered ...string) (HookEnv, func() []map[string]any, func(string, string)) {
	t.Helper()
	var mu sync.Mutex
	var bodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		yes := false
		for _, id := range registered {
			yes = yes || body["session_id"] == id
		}
		_, _ = w.Write([]byte(fmt.Sprintf(`{"ok":true,"registered":%t}`, yes)))
	}))
	t.Cleanup(server.Close)
	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(stateDir, "secret"), []byte(strings.Repeat("a", 64)), 0600); err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{"KOINON_STATE_DIR": stateDir, "KOINON_DAEMON_ADDRESS": server.Listener.Addr().String()}
	env := HookEnv{Getenv: func(k string) string { mu.Lock(); defer mu.Unlock(); return vars[k] }, Now: time.Now}
	set := func(k, v string) { mu.Lock(); vars[k] = v; mu.Unlock() }
	seen := func() []map[string]any { mu.Lock(); defer mu.Unlock(); return append([]map[string]any(nil), bodies...) }
	return env, seen, set
}

func TestGrokAskMatchesItsOwnSession(t *testing.T) {
	env, seen, set := askServer(t, "synthetic-grok-session")
	set("GROK_SESSION_ID", "synthetic-grok-session")
	var out bytes.Buffer
	// Grok's input uses camelCase keys (Grok 1.0.104 user guide, 10-hooks.md).
	GrokAsk(strings.NewReader(`{"sessionId":"synthetic-grok-session","toolName":"ask_user_question","hook_event_name":"PreToolUse"}`), &out, env)
	if !strings.Contains(out.String(), `"permissionDecision":"deny"`) {
		t.Fatalf("grok question not denied: %q", out.String())
	}
	if b := seen(); len(b) != 1 || b[0]["family"] != "grok" || b[0]["session_id"] != "synthetic-grok-session" || b[0]["claude_reporter"] != nil {
		t.Fatalf("lookup: %+v", b)
	}
	// An input that names another session than this host's GROK_SESSION_ID goes on, unasked.
	out.Reset()
	GrokAsk(strings.NewReader(`{"sessionId":"synthetic-other-session","toolName":"ask_user_question"}`), &out, env)
	if out.Len() != 0 || len(seen()) != 1 {
		t.Fatalf("mismatched session: out=%q lookups=%d", out.String(), len(seen()))
	}
}

// A Claude process started under a registered Grok session is judged as Claude by its own
// session ID, never as the Grok parent.
func TestClaudeAskIgnoresAGrokParent(t *testing.T) {
	env, seen, set := askServer(t, "synthetic-grok-session")
	set("GROK_SESSION_ID", "synthetic-grok-session")
	var out bytes.Buffer
	ClaudeAsk(strings.NewReader(`{"session_id":"synthetic-claude-child","tool_name":"AskUserQuestion"}`), &out, env)
	if out.Len() != 0 {
		t.Fatalf("unregistered Claude child denied: %q", out.String())
	}
	if b := seen(); len(b) != 1 || b[0]["family"] != "claude" || b[0]["session_id"] != "synthetic-claude-child" {
		t.Fatalf("lookup: %+v", b)
	}
}

func TestGrokAskHookSetupAndRemove(t *testing.T) {
	home := t.TempDir()
	o := Options{Binary: "/opt/koinon/bin/koinon", GrokHome: home}
	path := grokHooksFile(o)
	if path != filepath.Join(home, "hooks", "koinon.json") {
		t.Fatalf("hook file: %s", path)
	}
	// A fresh Grok home: the hooks directory and the file are created.
	report := Report{}
	if err := grokAsk.install(o.Binary, path, "Grok", &report); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var file struct {
		Hooks map[string][]json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(data, &file); err != nil || len(file.Hooks["PreToolUse"]) != 1 || !grokAsk.koinon(file.Hooks["PreToolUse"][0]) {
		t.Fatalf("installed: %s %v", data, err)
	}
	// A user's group in the same file stays through a repeat and a removal.
	user := `{"hooks":{"PreToolUse":[{"matcher":"read_file","hooks":[{"type":"command","command":"bin/guard.sh"}]},` + string(file.Hooks["PreToolUse"][0]) + `]}}`
	os.WriteFile(path, []byte(user), 0600)
	again := Report{}
	if err := grokAsk.install(o.Binary, path, "Grok", &again); err != nil || len(again.Changed) != 0 {
		t.Fatalf("repeat: %+v %v", again, err)
	}
	removed := Report{}
	if err := grokAsk.remove(o.Binary, path, "Grok", &removed); err != nil || len(removed.Changed) != 1 {
		t.Fatalf("remove: %+v %v", removed, err)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "bin/guard.sh") || strings.Contains(string(data), "grok-ask") {
		t.Fatalf("after removal: %s", data)
	}
}

func TestAgyAskDeniesAskQuestion(t *testing.T) {
	env, seen, _ := askServer(t, "synthetic-conversation")
	var out bytes.Buffer
	// agy input: camelCase protojson with conversationId and toolCall (agy 1.5.25 hooks docs).
	AgyAsk(strings.NewReader(`{"conversationId":"synthetic-conversation","hookEventName":"PreToolUse","toolCall":{"id":"1","name":"ask_question","args":{}}}`), &out, env)
	var reply struct{ Decision, Reason string }
	if err := json.Unmarshal(out.Bytes(), &reply); err != nil || reply.Decision != "deny" || !strings.Contains(reply.Reason, "decision_create") {
		t.Fatalf("agy question not denied: %q %v", out.String(), err)
	}
	if b := seen(); len(b) != 1 || b[0]["family"] != "agy" || b[0]["session_id"] != "synthetic-conversation" {
		t.Fatalf("lookup: %+v", b)
	}
	for name, input := range map[string]string{
		"unregistered": `{"conversationId":"synthetic-other","toolCall":{"name":"ask_question"}}`,
		"other tool":   `{"conversationId":"synthetic-conversation","toolCall":{"name":"run_command"}}`,
	} {
		out.Reset()
		AgyAsk(strings.NewReader(input), &out, env)
		if out.String() != "{}\n" {
			t.Errorf("%s: wrote %q, want {}", name, out.String())
		}
	}
}

func TestAgyHookEntryKeepsStopAndRemovesOldForm(t *testing.T) {
	root := t.TempDir()
	o := Options{Binary: "/opt/koinon/bin/koinon", AgyRoot: root}
	path := filepath.Join(root, "hooks.json")
	user := `{"run-command-gate":{"PreToolUse":[{"matcher":"run_command","hooks":[{"type":"command","command":"gate.sh"}]}]}}`
	os.WriteFile(path, []byte(user), 0600)
	report := Report{}
	if err := agyHook(o, &report); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var file map[string]map[string][]json.RawMessage
	if err := json.Unmarshal(data, &file); err != nil || len(file["koinon"]["Stop"]) != 1 || len(file["koinon"]["PreToolUse"]) != 1 ||
		!agyAsk.koinon(file["koinon"]["PreToolUse"][0]) || len(file["run-command-gate"]["PreToolUse"]) != 1 {
		t.Fatalf("setup: %s %v", data, err)
	}
	removed := Report{}
	if err := removeAgyHook(o, &removed); err != nil || len(removed.Changed) != 1 {
		t.Fatalf("remove: %+v %v", removed, err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "koinon") || !strings.Contains(string(data), "gate.sh") {
		t.Fatalf("after removal: %s", data)
	}
	os.WriteFile(path, []byte(`{"koinon":`+string(agyStopOnlyEntry(o.Binary))+`}`), 0600)
	old := Report{}
	if err := removeAgyHook(o, &old); err != nil || len(old.Changed) != 1 {
		t.Fatalf("remove old entry: %+v %v", old, err)
	}
}

func TestAgyQuestionHookSetupAndRemovalPreserveEditedStop(t *testing.T) {
	o := Options{Binary: "/opt/koinon/bin/koinon", AgyRoot: t.TempDir()}
	path := filepath.Join(o.AgyRoot, "hooks.json")
	stop := strings.Replace(string(agyStopOnlyEntry(o.Binary)), `"timeout":10`, `"timeout":30`, 1)
	if !strings.Contains(stop, `"timeout":30`) {
		t.Fatalf("fixture has no edited Stop timeout: %s", stop)
	}
	user := `{"matcher":"run_command","hooks":[{"type":"command","command":"gate.sh"}]}`
	before := strings.TrimSuffix(stop, "}") + `,"PreToolUse":[` + user + `]}`
	if err := os.WriteFile(path, []byte(`{"koinon":`+before+`}`), 0600); err != nil {
		t.Fatal(err)
	}

	report := Report{}
	if err := agyHook(o, &report); err != nil {
		t.Fatalf("repair: %+v %v", report, err)
	}
	after := strings.TrimSuffix(stop, "}") + `,"PreToolUse":[` + user + `,` + string(agyAsk.group(o.Binary)) + `]}`
	data, err := os.ReadFile(path)
	if err != nil || !sameJSON(data, json.RawMessage(`{"koinon":`+after+`}`)) {
		t.Fatalf("after repair: %s, %v", data, err)
	}

	report = Report{}
	if err := removeAgyHook(o, &report); err != nil ||
		!slices.Equal(report.Changed, []string{"agy question hook in " + path}) ||
		!slices.Equal(report.Unchanged, []string{"agy Stop hook in " + path + " (absent, or not the one setup wrote)"}) {
		t.Fatalf("remove: %+v %v", report, err)
	}
	data, err = os.ReadFile(path)
	if err != nil || !sameJSON(data, json.RawMessage(`{"koinon":`+before+`}`)) {
		t.Fatalf("after removal: %s, %v", data, err)
	}
}

func TestCodexSetupNotesTheNewQuestionHook(t *testing.T) {
	root := t.TempDir()
	o := Options{Binary: "/opt/koinon/koinon", CodexHome: root}
	path := filepath.Join(root, "hooks.json")
	if err := os.WriteFile(path, []byte(`{"hooks":{"SessionStart":[`+string(codexHookGroup(o.Binary))+`]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	report := Report{}
	if err := codexHook(o, &report); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.Note, "trust") || !strings.Contains(report.Note, "decision board") {
		t.Fatalf("note: %q (changed %v)", report.Note, report.Changed)
	}
	again := Report{}
	if err := codexHook(o, &again); err != nil || again.Note != "" {
		t.Fatalf("unchanged setup gave a note: %q %v", again.Note, err)
	}
}

func TestOpenCodeQuestionPlugin(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not on PATH")
	}
	secret := strings.Repeat("b", 64)
	var mu sync.Mutex
	var bodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/v1/sessions/registered" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		reg := body["family"] == "opencode" && body["session_id"] == "ses_registered"
		_, _ = w.Write([]byte(`{"ok":true,"registered":` + map[bool]string{true: "true", false: "false"}[reg] + `}`))
	}))
	defer server.Close()

	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(stateDir, "secret"), []byte(secret), 0600); err != nil {
		t.Fatal(err)
	}
	pluginDir := t.TempDir()
	pluginPath := filepath.Join(pluginDir, "koinon-identity.mjs")
	if err := os.WriteFile(pluginPath, []byte(openCodePluginSource), 0600); err != nil {
		t.Fatal(err)
	}
	runner := filepath.Join(pluginDir, "run.mjs")
	script := `
import { pathToFileURL } from "node:url"
const { KoinonIdentity } = await import(pathToFileURL(process.argv[2]).href)
const hook = (await KoinonIdentity())["tool.execute.before"]
const tool = process.argv[3]
const sessionID = process.argv[4]
const output = { args: {} }
try {
  await hook({ tool, sessionID }, output)
  console.log(JSON.stringify({ ok: true, args: output.args }))
} catch (err) {
  console.log(JSON.stringify({ ok: false, message: err && err.message ? err.message : String(err) }))
}
`
	if err := os.WriteFile(runner, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	proxyHits := 0
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		proxyHits++
		mu.Unlock()
		w.WriteHeader(http.StatusForbidden)
	}))
	defer proxy.Close()

	runPlugin := func(tool, sessionID, addr string) (bool, string, map[string]any) {
		t.Helper()
		cmd := exec.Command(node, runner, pluginPath, tool, sessionID)
		cmd.Env = append(os.Environ(),
			"KOINON_STATE_DIR="+stateDir,
			"KOINON_DAEMON_ADDRESS="+addr,
			"HTTP_PROXY="+proxy.URL,
			"http_proxy="+proxy.URL,
			"NO_PROXY=",
			"no_proxy=",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("node %s %s: %v\n%s", tool, sessionID, err, out)
		}
		var res struct {
			OK      bool           `json:"ok"`
			Message string         `json:"message"`
			Args    map[string]any `json:"args"`
		}
		if err := json.Unmarshal(out, &res); err != nil {
			t.Fatalf("parse %q: %v", out, err)
		}
		return res.OK, res.Message, res.Args
	}

	addr := server.Listener.Addr().String()
	// Registered OpenCode session: question tool is denied with the board reason.
	if ok, msg, _ := runPlugin("question", "ses_registered", addr); ok || msg != askHookReason {
		t.Fatalf("registered question: ok=%v msg=%q", ok, msg)
	}
	// Unregistered OpenCode session: question tool is allowed.
	if ok, msg, _ := runPlugin("question", "ses_unregistered", addr); !ok {
		t.Fatalf("unregistered question denied: %q", msg)
	}
	// Koinon tool call: sessionID is injected into output.args.koinon_session.
	if ok, msg, args := runPlugin("koinon_peers", "ses_registered", addr); !ok || args["koinon_session"] != "ses_registered" {
		t.Fatalf("koinon_peers: ok=%v msg=%q args=%v", ok, msg, args)
	}
	// Non-loopback daemon address: refused locally with no request sent.
	if ok, msg, _ := runPlugin("question", "ses_registered", "example.com:47671"); !ok {
		t.Fatalf("non-loopback daemon address denied question: %q", msg)
	}
	// Non-private secret file (group/other readable): refused locally with no request sent.
	badState := t.TempDir()
	badSecret := filepath.Join(badState, "secret")
	if err := os.WriteFile(badSecret, []byte(secret), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(badSecret, 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, runner, pluginPath, "question", "ses_registered")
	cmd.Env = append(os.Environ(), "KOINON_STATE_DIR="+badState, "KOINON_DAEMON_ADDRESS="+addr)
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), `"ok":true`) {
		t.Fatalf("non-private secret file: err=%v out=%s", err, out)
	}
	// Real core.Daemon check: registered OpenCode session is denied without cancelling r.Context().
	realState := filepath.Join(t.TempDir(), "state")
	d, err := core.Start(core.Config{StateDir: realState, Listen: []string{"127.0.0.1:0"}, SecretCost: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	realSecret, err := core.ReadSecret(realState)
	if err != nil {
		t.Fatal(err)
	}
	realAddr := d.Addresses()[0]
	if _, err := core.Call(context.Background(), realAddr, realSecret, "/v1/sessions/register", core.Registration{
		Family: "opencode", ID: "ses_real_registered", Directory: t.TempDir(), TTLSeconds: 900,
	}); err != nil {
		t.Fatal(err)
	}
	realCmd := exec.Command(node, runner, pluginPath, "question", "ses_real_registered")
	realCmd.Env = append(os.Environ(), "KOINON_STATE_DIR="+realState, "KOINON_DAEMON_ADDRESS="+realAddr)
	if out, err := realCmd.CombinedOutput(); err != nil || !strings.Contains(string(out), askHookReason) {
		t.Fatalf("real daemon registered question: err=%v out=%s", err, out)
	}
	// Unreachable daemon: question tool is allowed (fail-open).
	server.Close()
	if ok, msg, _ := runPlugin("question", "ses_registered", addr); !ok {
		t.Fatalf("unreachable daemon denied question: %q", msg)
	}

	mu.Lock()
	defer mu.Unlock()
	if proxyHits != 0 {
		t.Fatalf("HTTP_PROXY received %d requests; plugin must bypass proxies", proxyHits)
	}
	if len(bodies) != 2 {
		t.Fatalf("expected 2 registered checks, got %d: %+v", len(bodies), bodies)
	}
}

func TestRemoveLegacyOpenCodePlugin(t *testing.T) {
	root := t.TempDir()
	pluginPath := filepath.Join(root, "plugins", "koinon-identity.js")
	if err := os.MkdirAll(filepath.Dir(pluginPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pluginPath, []byte(openCodeIdentityOnlyPluginSource), 0600); err != nil {
		t.Fatal(err)
	}
	report, err := Remove(context.Background(), Options{Family: "opencode", Binary: "/opt/koinon", Opencode: root})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(pluginPath); !os.IsNotExist(err) {
		t.Fatalf("legacy plugin still present: %v (report %+v)", err, report)
	}
}
