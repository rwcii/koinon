package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/core"
)

func TestVerdictExecCLIUsesLocalBoard(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	d := maintainerMCPDaemon(t, root, "127.0.0.1:0", true)
	address := d.Addresses()[0]
	t.Setenv("KOINON_STATE_DIR", root)
	t.Setenv("KOINON_DAEMON_ADDRESS", address)
	secret, err := core.ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	const sha = "0123456789abcdef0123456789abcdef01234567"
	const where = "owner/repo#12->develop@" + sha
	const command = "gh api --hostname github.com --method PUT repos/owner/repo/pulls/12/merge -f sha=" + sha + " -f merge_method=squash"
	const reference = "CLI-VERDICT"
	bin := t.TempDir()
	const script = `#!/bin/sh
case "$*" in
  'api --hostname github.com repos/owner/repo/pulls/12 --jq .state+" "+.head.sha+" "+.base.ref')
    printf 'open %s develop\n' '` + sha + `';;
  'api --hostname github.com --method PUT repos/owner/repo/pulls/12/merge -f sha=` + sha + ` -f merge_method=squash')
    printf '%s\n' '{"merged":true}';;
  *) exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	caller := core.Key{Family: "deepseek", ID: "synthetic-verdict-cli"}
	if _, err := core.Call(ctx, address, secret, "/v1/sessions/register", core.Registration{Family: caller.Family, ID: caller.ID, Directory: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if _, err := core.Call(ctx, address, secret, "/v1/decisions/create", map[string]any{"caller": caller, "reference": reference,
		"kind": "decision", "title": "Merge the synthetic pull request", "context": "- synthetic fact", "changes": "none", "where": where, "commands": []string{command},
		"key": "synthetic-verdict-cli", "deadline": time.Now().Add(time.Minute).Unix()}); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"verdict", "exec", "--reference", reference, "--"}, strings.Fields(command)...)
	var out bytes.Buffer
	var refusal core.RefusedError
	if err := run(ctx, args, nil, &out); !errors.As(err, &refusal) || refusal.Code != "verdict_not_approved" {
		t.Fatalf("before approval: %v", err)
	}
	mcp := startMaintainerMCP(t, []string{"--maintainer", "--client", "synthetic-approval", "--secret-stdin", "--state-dir", root, "--address", address}, mcpSecret+"\n")
	if reply, isError := mcp.tool("decision_verdict", map[string]any{"reference": reference, "revision": 1, "verdict": "approved"}); isError {
		t.Fatalf("approval: %v", reply)
	}
	if err := run(ctx, args, nil, &out); err != nil {
		t.Fatal(err)
	}
	var reply struct {
		OK      bool  `json:"ok"`
		AuditID int64 `json:"audit_id"`
	}
	if err := json.Unmarshal(out.Bytes(), &reply); err != nil || !reply.OK || reply.AuditID == 0 {
		t.Fatalf("response %q: %v", out.String(), err)
	}
	if err := run(ctx, args, nil, &out); !errors.As(err, &refusal) || refusal.Code != "verdict_run_completed" {
		t.Fatalf("repeat execution: %v", err)
	}
	data, err := core.Call(ctx, address, secret, "/v1/decisions/get", map[string]any{"caller": caller, "reference": reference})
	var card struct{ Result core.DecisionItem }
	if err != nil || json.Unmarshal(data, &card) != nil || len(card.Result.Runs) != 1 || card.Result.Runs[0].ID != reply.AuditID || card.Result.Runs[0].Result != "completed" {
		t.Fatalf("card: %s %v", data, err)
	}
}

// TestVerdictExecFallbackAgainstReleasedDaemon verifies that when a running v0.13.8 daemon
// decodes /v1/decisions/exec with DisallowUnknownFields (no reporter field), verdictCommand
// retries once without reporter and succeeds (#782).
func TestVerdictExecFallbackAgainstReleasedDaemon(t *testing.T) {
	type releasedVerdictExecution struct {
		Reference string   `json:"reference"`
		Directory string   `json:"directory"`
		Command   []string `json:"command"`
	}
	var attempts int
	var accepted releasedVerdictExecution
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/decisions/exec" {
			http.NotFound(w, r)
			return
		}
		attempts++
		var got releasedVerdictExecution
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&got); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"ok":false,"code":"invalid_request","error":"unknown field"}`))
			return
		}
		accepted = got
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"audit_id":42}`))
	}))
	defer srv.Close()

	state := t.TempDir()
	addr := strings.TrimPrefix(srv.URL, "http://")
	if err := os.WriteFile(filepath.Join(state, "secret"), []byte(strings.Repeat("a", 64)), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KOINON_STATE_DIR", state)
	t.Setenv("KOINON_DAEMON_ADDRESS", addr)

	var out bytes.Buffer
	if err := verdictCommand(context.Background(), []string{"exec", "--reference", "CLI-COMPAT", "--", "git", "push", "origin", "HEAD"}, &out); err != nil {
		t.Fatalf("verdictCommand fallback failed: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2 (initial invalid_request + retry without reporter)", attempts)
	}
	if accepted.Reference != "CLI-COMPAT" || len(accepted.Command) != 4 {
		t.Fatalf("accepted verdict execution mismatch: %+v", accepted)
	}

	// A transport error (connection dropped before response) must NEVER trigger a second attempt.
	var dropAttempts atomic.Int64
	dropSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dropAttempts.Add(1)
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				conn.Close()
				return
			}
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer dropSrv.Close()
	t.Setenv("KOINON_DAEMON_ADDRESS", strings.TrimPrefix(dropSrv.URL, "http://"))
	out.Reset()
	if err := verdictCommand(context.Background(), []string{"exec", "--reference", "CLI-COMPAT", "--", "git", "push", "origin", "HEAD"}, &out); err == nil {
		t.Fatal("expected transport error from dropped connection")
	}
	dropSrv.Close()
	if got := dropAttempts.Load(); got != 1 {
		t.Fatalf("transport error retried: attempts = %d, want 1", got)
	}
}
