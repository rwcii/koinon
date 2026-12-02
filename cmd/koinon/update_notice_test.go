package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEnrichStatusVersionMismatch(t *testing.T) {
	ctx := context.Background()
	raw := []byte(`{"ok":true,"daemon":"running","version":"v0.13.2"}`)

	t.Run("matching versions emit cli_version with no mismatch", func(t *testing.T) {
		out := enrichStatus(ctx, raw, "v0.13.2", func(context.Context) string {
			t.Fatal("nextStep should not run when versions match")
			return ""
		})
		var got map[string]any
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatal(err)
		}
		if got["cli_version"] != "v0.13.2" {
			t.Fatalf("cli_version = %v, want v0.13.2", got["cli_version"])
		}
		if _, exists := got["version_mismatch"]; exists {
			t.Fatalf("unexpected version_mismatch: %+v", got)
		}
		if _, exists := got["next_step"]; exists {
			t.Fatalf("unexpected next_step: %+v", got)
		}
	})

	for _, tc := range []struct {
		name     string
		nextStep string
	}{
		{"system daemon mismatch", "koinon install --system"},
		{"user daemon mismatch", "koinon install"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := enrichStatus(ctx, raw, "v0.13.3", func(context.Context) string { return tc.nextStep })
			var got map[string]any
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			if got["cli_version"] != "v0.13.3" || got["version_mismatch"] != true || got["next_step"] != tc.nextStep {
				t.Fatalf("mismatch status: %+v", got)
			}
		})
	}
}

func TestVersionCommandCheckFlag(t *testing.T) {
	oldVersion, oldURL := version, releaseCheckURL
	t.Cleanup(func() { version, releaseCheckURL = oldVersion, oldURL })

	called := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v0.14.0"}`))
	}))
	defer server.Close()
	releaseCheckURL = server.URL

	// Plain `koinon version` makes no network request.
	version = "v0.13.3"
	var plain bytes.Buffer
	if err := versionCommand(context.Background(), nil, &plain); err != nil {
		t.Fatal(err)
	}
	if called != 0 {
		t.Fatalf("plain version called release endpoint %d times", called)
	}

	// `koinon version --check` reports update_available=true when newer release exists.
	var checked bytes.Buffer
	if err := versionCommand(context.Background(), []string{"--check"}, &checked); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(checked.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if called != 1 || got["latest_release"] != "v0.14.0" || got["update_available"] != true {
		t.Fatalf("version --check mismatch: called=%d got=%+v", called, got)
	}

	// Matching published release reports update_available=false.
	version = "v0.14.0"
	checked.Reset()
	if err := versionCommand(context.Background(), []string{"--check"}, &checked); err != nil {
		t.Fatal(err)
	}
	got = nil
	if err := json.Unmarshal(checked.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["latest_release"] != "v0.14.0" || got["update_available"] != false {
		t.Fatalf("version --check match: got=%+v", got)
	}
}
