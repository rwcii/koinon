package setup

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/core"
)

// TestHookObserveFallbackAgainstReleasedDaemon verifies that when a running v0.13.8 daemon
// decodes /v1/sessions/observe with DisallowUnknownFields (no cli_version field), HookEnv.report
// retries once without cli_version and delivers the observation (#782, #911).
func TestHookObserveFallbackAgainstReleasedDaemon(t *testing.T) {
	// Released v0.13.8 ObservedValue / Observation shape (no cli_version).
	type releasedObservedValue struct {
		Source         string   `json:"source"`
		At             int64    `json:"at"`
		ID             string   `json:"id,omitempty"`
		State          string   `json:"state,omitempty"`
		UsedTokens     *int64   `json:"used_tokens,omitempty"`
		LimitTokens    *int64   `json:"limit_tokens,omitempty"`
		OccupiedTokens *int64   `json:"occupied_tokens,omitempty"`
		UsedPercent    *float64 `json:"used_percent,omitempty"`
		UsageAvailable *bool    `json:"usage_available,omitempty"`
		Epoch          string   `json:"epoch,omitempty"`
	}
	type releasedObservation struct {
		Caller         core.Key                  `json:"caller"`
		Model          *releasedObservedValue    `json:"model,omitempty"`
		Context        *releasedObservedValue    `json:"context,omitempty"`
		Activity       *releasedObservedValue    `json:"activity,omitempty"`
		ClaudeReporter *core.ObservationReporter `json:"claude_reporter,omitempty"`
	}

	var attempts int
	var accepted releasedObservation
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/sessions/observe" {
			http.NotFound(w, r)
			return
		}
		attempts++
		var got releasedObservation
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&got); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"ok":false,"code":"invalid_request","error":"unknown field"}`))
			return
		}
		accepted = got
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	state := t.TempDir()
	addr := strings.TrimPrefix(srv.URL, "http://")
	if err := os.WriteFile(filepath.Join(state, "secret"), []byte(strings.Repeat("a", 64)), 0600); err != nil {
		t.Fatal(err)
	}
	env := HookEnv{
		Getenv: func(k string) string {
			switch k {
			case "KOINON_STATE_DIR":
				return state
			case "KOINON_DAEMON_ADDRESS":
				return addr
			default:
				return ""
			}
		},
		Now: func() time.Time { return time.Unix(1796420000, 0) },
	}
	pct := 32.5
	avail := true
	o := core.Observation{
		Caller: core.Key{Family: "claude", ID: "synthetic-claude-1"},
		Model:  &core.ObservedValue{Source: "claude_statusline", At: 1796420000000, ID: "claude-opus-4"},
		Context: &core.ObservedValue{
			Source:         "claude_statusline",
			At:             1796420000000,
			UsedPercent:    &pct,
			UsageAvailable: &avail,
			Epoch:          "synthetic-claude-1",
			CLIVersion:     "2.1.336",
		},
	}
	// First confirm the full payload with cli_version is rejected by the released shape.
	raw, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	var check releasedObservation
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&check); err == nil {
		t.Fatal("expected v0.13.8 Observation shape to reject cli_version")
	}

	env.report(o)
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2 (initial invalid_request + retry without cli_version)", attempts)
	}
	if accepted.Caller.ID != "synthetic-claude-1" || accepted.Context == nil || accepted.Context.UsedPercent == nil || *accepted.Context.UsedPercent != 32.5 {
		t.Fatalf("accepted observation mismatch: %+v", accepted)
	}

	// Verify the session_not_found retry path with ClaudeReporter against a v0.13.8 daemon:
	// attempt 1 rejects cli_version (invalid_request), attempt 2 without cli_version returns
	// session_not_found, attempt 3 attaches claude_reporter (still without cli_version) and succeeds.
	var clearAttempts int
	var clearAccepted releasedObservation
	clearSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/sessions/observe" {
			http.NotFound(w, r)
			return
		}
		clearAttempts++
		var got releasedObservation
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&got); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"ok":false,"code":"invalid_request","error":"unknown field"}`))
			return
		}
		if got.ClaudeReporter == nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"ok":false,"code":"session_not_found","error":"not found"}`))
			return
		}
		clearAccepted = got
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer clearSrv.Close()

	clearAddr := strings.TrimPrefix(clearSrv.URL, "http://")
	clearEnv := HookEnv{
		Getenv: func(k string) string {
			switch k {
			case "KOINON_STATE_DIR":
				return state
			case "KOINON_DAEMON_ADDRESS":
				return clearAddr
			default:
				return ""
			}
		},
		Now: func() time.Time { return time.Unix(1796420000, 0) },
	}
	clearEnv.report(o)
	if clearAttempts != 3 {
		t.Fatalf("session_not_found fallback attempts = %d, want 3", clearAttempts)
	}
	if clearAccepted.ClaudeReporter == nil || clearAccepted.ClaudeReporter.PID <= 0 ||
		clearAccepted.Model == nil || clearAccepted.Model.ID != "claude-opus-4" ||
		clearAccepted.Context == nil || clearAccepted.Context.UsedPercent == nil || *clearAccepted.Context.UsedPercent != 32.5 {
		t.Fatalf("session_not_found fallback accepted observation mismatch: %+v", clearAccepted)
	}
}
