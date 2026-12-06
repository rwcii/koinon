package setup

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestClaudeNotificationPostsPermissionWait(t *testing.T) {
	var mu sync.Mutex
	var gotPath string
	var gotBody map[string]any
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		gotPath = r.URL.Path
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		if gotBody["session_id"] == "claude-after-clear" && gotBody["claude_reporter"] == nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"ok":false,"code":"session_not_found"}`))
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	snapshot := func() (int, string, map[string]any) {
		mu.Lock()
		defer mu.Unlock()
		return calls, gotPath, gotBody
	}

	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(stateDir, "secret"), []byte(strings.Repeat("a", 64)), 0600); err != nil {
		t.Fatal(err)
	}
	env := HookEnv{
		Getenv: func(k string) string {
			switch k {
			case "KOINON_STATE_DIR":
				return stateDir
			case "KOINON_DAEMON_ADDRESS":
				return server.Listener.Addr().String()
			}
			return ""
		},
		Now: time.Now,
	}

	// Permission prompt notification posts to /v1/monitor/event.
	payload := `{"session_id":"claude-123","notification_type":"permission_prompt","title":"Permission needed","message":"Allow Bash(git push)?"}`
	ClaudeNotification(strings.NewReader(payload), env)
	count, path, body := snapshot()
	if count != 1 || path != "/v1/monitor/event" || body["family"] != "claude" || body["session_id"] != "claude-123" || body["kind"] != "permission_prompt" {
		t.Fatalf("unexpected call: calls=%d path=%q body=%+v", count, path, body)
	}
	firstEvent, ok := body["event_id"].(string)
	if !ok || firstEvent == "" || body["excerpt"] != "permission_prompt" {
		t.Fatalf("expected a content-free permission event: %+v", body)
	}

	// Unrelated idle_prompt notification makes no daemon call.
	ClaudeNotification(strings.NewReader(`{"session_id":"claude-123","notification_type":"idle_prompt","message":"Waiting for input"}`), env)
	if count, _, _ := snapshot(); count != 1 {
		t.Fatalf("unrelated notification posted %d calls, want 1", count)
	}

	ClaudeNotification(strings.NewReader(strings.Replace(payload, "claude-123", "claude-after-clear", 1)), env)
	count, _, body = snapshot()
	reporter, ok := body["claude_reporter"].(map[string]any)
	if count != 3 || !ok || reporter["pid"] != float64(os.Getpid()) || body["event_id"] == firstEvent {
		t.Fatalf("post-clear retry: calls=%d body=%+v", count, body)
	}
	if start, ok := reporter["start"].(float64); !ok || start <= 0 {
		t.Fatalf("missing process start evidence: %+v", reporter)
	}
}

func TestClaudeNotificationHookSetupAndRemove(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	initial := `{
  "statusLine": {"type": "command", "command": "/usr/local/bin/status"},
  "hooks": {
    "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "./check.sh"}]}],
    "Notification": [
      {"matcher": "idle_prompt", "hooks": [{"type": "command", "command": "./notify.sh"}]},
      {"hooks": [{"type": "command", "command": "'/old/koinon' hook claude-notification", "timeout": 10}]}
    ]
  }
}
`
	if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Binary: "/opt/koinon/bin/koinon", ClaudeConfig: dir}
	report := Report{OK: true, Family: "claude"}
	if err := claudeHook(o, &report); err != nil {
		t.Fatalf("claudeHook: %v", err)
	}
	if len(report.Changed) != 2 || !strings.Contains(report.Changed[0], "Claude Notification hook") || !strings.Contains(report.Changed[1], "Claude AskUserQuestion hook") {
		t.Fatalf("unexpected changed: %+v", report.Changed)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		StatusLine map[string]any               `json:"statusLine"`
		Hooks      map[string][]json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, data)
	}
	if parsed.StatusLine["command"] != "/usr/local/bin/status" {
		t.Fatalf("statusLine lost: %+v", parsed.StatusLine)
	}
	if pre := parsed.Hooks["PreToolUse"]; len(pre) != 2 || !sameJSON(pre[1], claudeAskHookGroup(o.Binary)) {
		t.Fatalf("PreToolUse: user group lost or ask hook missing: %+v", pre)
	}
	notifs := parsed.Hooks["Notification"]
	if len(notifs) != 2 || !sameJSON(notifs[1], claudeNotificationHookGroup(o.Binary)) {
		t.Fatalf("Notification hooks not upgraded cleanly: %s", data)
	}

	// Second run is idempotent.
	report2 := Report{OK: true, Family: "claude"}
	if err := claudeHook(o, &report2); err != nil {
		t.Fatalf("second claudeHook: %v", err)
	}
	if len(report2.Changed) != 0 || len(report2.Unchanged) != 2 {
		t.Fatalf("second run not idempotent: changed=%+v unchanged=%+v", report2.Changed, report2.Unchanged)
	}

	// Remove deletes only Koinon's group and leaves user hooks and statusLine intact.
	report3 := Report{OK: true, Family: "claude"}
	if err := removeClaudeHook(o, &report3); err != nil {
		t.Fatalf("removeClaudeHook: %v", err)
	}
	if len(report3.Changed) != 2 {
		t.Fatalf("remove did not report change: %+v", report3)
	}
	data, _ = os.ReadFile(path)
	parsed = struct {
		StatusLine map[string]any               `json:"statusLine"`
		Hooks      map[string][]json.RawMessage `json:"hooks"`
	}{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("invalid json after remove: %v", err)
	}
	if parsed.StatusLine["command"] != "/usr/local/bin/status" || len(parsed.Hooks["PreToolUse"]) != 1 || len(parsed.Hooks["Notification"]) != 1 {
		t.Fatalf("unexpected settings after remove: %s", data)
	}
}

func TestClaudeNotificationHookGuardedSettings(t *testing.T) {
	const initial = `{"hooks":{"Notification":[]}}`
	t.Run("symlink on setup and removal", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "settings.json")
		target := filepath.Join(dir, "linked.json")
		if err := os.WriteFile(target, []byte(initial), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		options := Options{ClaudeConfig: dir, Binary: "/opt/koinon/bin/koinon"}
		for _, edit := range []func(Options, *Report) error{claudeHook, removeClaudeHook} {
			var refusal SettingsError
			if err := edit(options, &Report{}); !errors.As(err, &refusal) || refusal.Code != "settings_symlink" {
				t.Fatalf("got %v, want settings_symlink", err)
			}
		}
		if link, err := os.Readlink(path); err != nil || link != target {
			t.Fatalf("settings link = %q, %v", link, err)
		}
	})
	t.Run("concurrent edit", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
			t.Fatal(err)
		}
		const concurrent = `{"userSetting":true}`
		changed, err := editEventHooks(path, "Notification", true, func(groups []json.RawMessage) ([]json.RawMessage, bool) {
			if err := os.WriteFile(path, []byte(concurrent), 0600); err != nil {
				t.Fatal(err)
			}
			return append(groups, claudeNotificationHookGroup("/opt/koinon/bin/koinon")), true
		})
		var refusal SettingsError
		if changed || !errors.As(err, &refusal) || refusal.Code != "settings_conflict" {
			t.Fatalf("edit = %v, %v, want settings_conflict", changed, err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != concurrent {
			t.Fatalf("concurrent edit lost: %q, %v", data, err)
		}
	})
}
