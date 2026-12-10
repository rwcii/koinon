package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/setup"
)

func TestSetupAgyReportsProjectCheckRules(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	git := exec.Command("git", "init", "-q")
	git.Env = core.CleanGitEnvironment()
	if output, err := git.CombinedOutput(); err != nil {
		t.Fatalf("initialize worktree: %v %s", err, output)
	}
	facts := filepath.Join(root, ".koinon", "skills", "check.md")
	if err := os.MkdirAll(filepath.Dir(facts), 0700); err != nil {
		t.Fatal(err)
	}
	data := "## Version\n1\n## Skill\ncheck\n## Sources\n- AGENTS.md\n## Base branch\norigin/develop\n## Required checks\n```sh\ngo vet ./...\n```\n"
	if err := os.WriteFile(facts, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("KOINON_FIXTURE_BINARY", binary)
	cli := filepath.Join(root, "agy")
	if err := os.WriteFile(cli, []byte("#!/bin/sh\nprintf 'koinon stdio enabled %s mcp\\n' \"$KOINON_FIXTURE_BINARY\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	args := []string{"setup", "agy", "--cli", cli, "--binary", binary, "--agy-config", filepath.Join(root, "config"), "--state-dir", filepath.Join(root, "state")}
	var out bytes.Buffer
	if err := run(context.Background(), args, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	var report setup.Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if p := report.Permissions; p == nil || p.Outcome != "missing" || p.ProjectCheckSource != facts ||
		!strings.Contains(strings.Join(p.Missing, "\n"), `command(regex:^go\x20vet`) || len(p.Added) != 0 {
		t.Fatalf("setup permission report: %+v", p)
	}

	gitDir := t.TempDir()
	marker := filepath.Join(gitDir, "called")
	t.Setenv("KOINON_TEST_GIT_MARKER", marker)
	if err := os.WriteFile(filepath.Join(gitDir, "git"), []byte("#!/bin/sh\n: > \"$KOINON_TEST_GIT_MARKER\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", gitDir)
	out.Reset()
	if err := run(context.Background(), append(args, "--remove-status-line"), strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("removing status line tried to look up the Git worktree: %v", err)
	}
}

type output struct{ ch chan []byte }

func (o output) Write(p []byte) (int, error) { o.ch <- append([]byte(nil), p...); return len(p), nil }

func TestServeStatusAndShutdown(t *testing.T) {
	root := filepath.Join(t.TempDir(), "state")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan []byte, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"serve", "--state-dir", root, "--listen", "127.0.0.1:0", "--listen-v6", "[::1]:0"}, nil, output{ready})
	}()
	var body []byte
	select {
	case body = <-ready:
	case err := <-done:
		t.Fatalf("startup: %v", err)
	case <-time.After(15 * time.Second):
		t.Fatal("startup deadline")
	}
	var status struct {
		Listeners []string `json:"listeners"`
	}
	if err := json.Unmarshal(body, &status); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"status", "--state-dir", root, "--address", status.Listeners[0]}, nil, &out); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out.Bytes(), []byte(`"total":0`)) {
		t.Fatal(out.String())
	}
	if err := run(context.Background(), []string{"serve", "--state-dir", root, "--listen", "127.0.0.1:0", "--listen-v6", "[::1]:0"}, nil, &out); err == nil {
		t.Fatal("second daemon started")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("shutdown deadline")
	}
	if err := run(context.Background(), []string{"status", "--state-dir", root, "--address", status.Listeners[0]}, nil, &out); err == nil {
		t.Fatal("dead daemon reported running")
	}
	never := filepath.Join(t.TempDir(), "never-started")
	if err := run(context.Background(), []string{"status", "--state-dir", never, "--address", status.Listeners[0]}, nil, &out); err == nil ||
		err.Error() != "no daemon has started with state directory "+never+"; start it with koinon serve --state-dir "+never+
			" --listen "+status.Listeners[0]+" --listen-v6 '[::1]:"+status.Listeners[0][strings.LastIndex(status.Listeners[0], ":")+1:]+"' in a persistent managed session" {
		t.Fatalf("state without a daemon: %v", err)
	}
	secret, _ := os.ReadFile(filepath.Join(root, "secret"))
	if bytes.Contains(body, secret) || bytes.Contains(out.Bytes(), secret) {
		t.Fatal("secret in command output")
	}
}

func TestMessageCommands(t *testing.T) {
	root := filepath.Join(t.TempDir(), "state")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan []byte, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"serve", "--state-dir", root, "--listen", "127.0.0.1:0", "--listen-v6", "[::1]:0"}, nil, output{ready})
	}()
	var status struct {
		Listeners []string `json:"listeners"`
	}
	select {
	case body := <-ready:
		if err := json.Unmarshal(body, &status); err != nil {
			t.Fatal(err)
		}
	case err := <-done:
		t.Fatalf("startup: %v", err)
	case <-time.After(15 * time.Second):
		t.Fatal("startup deadline")
	}
	address := status.Listeners[0]
	secret, err := core.ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	for _, key := range []string{"codex:synthetic-a", "opencode:synthetic-b"} {
		family, id, _ := strings.Cut(key, ":")
		// Each session registers with its own launch, as koinon <family> starts it.
		target := core.LaunchTarget{Family: family, Directory: directory, CLI: "/synthetic/cli", HostPID: 4242}
		if family == "opencode" {
			target.Address, target.Password = "127.0.0.1:9", strings.Repeat("ab", 32)
		}
		launch, err := core.CreateLaunch(context.Background(), address, secret, target)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := core.Call(context.Background(), address, secret, "/v1/sessions/register", core.Registration{Family: family, ID: id, Directory: directory, LaunchID: launch, Ancestors: []int{4242}}); err != nil {
			t.Fatal(err)
		}
	}
	command := func(in string, args ...string) (map[string]any, error) {
		t.Helper()
		var out bytes.Buffer
		args = append(args[:1], append([]string{"--state-dir", root, "--address", address}, args[1:]...)...)
		if err := run(context.Background(), args, strings.NewReader(in), &out); err != nil {
			return nil, err
		}
		var result map[string]any
		if err := json.Unmarshal(out.Bytes(), &result); err != nil {
			t.Fatalf("%s: %v", out.String(), err)
		}
		return result, nil
	}
	peers, err := command("", "peers", "--as", "codex:synthetic-a")
	if err != nil {
		t.Fatal(err)
	}
	var recipient string
	var self []string
	for _, p := range peers["peers"].([]any) {
		if p := p.(map[string]any); p["family"] == "opencode" {
			recipient = p["name"].(string)
		}
		if p := p.(map[string]any); p["self"] == true {
			self = append(self, p["family"].(string))
		}
	}
	// The --as caller's own row is the only one marked (#348).
	if len(self) != 1 || self[0] != "codex" {
		t.Fatalf("self rows: %v", self)
	}
	filtered, err := command("", "peers", "--as", "codex:synthetic-a", "--same-repository", "--active")
	if err != nil {
		t.Fatal(err)
	}
	filteredPeers := filtered["peers"].([]any)
	if len(filteredPeers) != 1 || filteredPeers[0].(map[string]any)["self"] != true {
		t.Fatalf("filtered plain-directory peers: %v", filteredPeers)
	}
	peerStatus, err := command("", "peer-status", "--as", "codex:synthetic-a", recipient)
	if err != nil {
		t.Fatal(err)
	}
	peer := peerStatus["peer"].(map[string]any)
	if peer["name"] != recipient || peer["state"] != "active" || peer["context"].(map[string]any)["reason"] != "not_observed" || peer["activity"].(map[string]any)["known"] != false {
		t.Fatalf("peer-status: %v", peerStatus)
	}
	if _, err := command("", "send", "--as", "codex:synthetic-a", recipient, "first synthetic"); err != nil {
		t.Fatal(err)
	}
	if _, err := command("second synthetic", "send", "--as", "codex:synthetic-a", recipient, "-"); err != nil {
		t.Fatal(err)
	}
	inbox, err := command("", "inbox", "--as", "opencode:synthetic-b", "--after", "1")
	if err != nil {
		t.Fatal(err)
	}
	messages := inbox["inbox"].(map[string]any)["messages"].([]any)
	if len(messages) != 1 || messages[0].(map[string]any)["body"] != "second synthetic" {
		t.Fatalf("inbox: %v", inbox)
	}
	if acked, err := command("", "ack", "--as", "opencode:synthetic-b", "2"); err != nil || acked["acked_through"] != float64(2) {
		t.Fatalf("ack: %v %v", acked, err)
	}
	unread, err := command("", "inbox", "--as", "opencode:synthetic-b", "--limit", "1")
	if err != nil || len(unread["inbox"].(map[string]any)["messages"].([]any)) != 0 {
		t.Fatalf("omitted cursor must start after the acknowledgement: %v %v", unread, err)
	}
	history, err := command("", "inbox", "--as", "opencode:synthetic-b", "--after", "0", "--limit", "1")
	if err != nil {
		t.Fatal(err)
	}
	messages = history["inbox"].(map[string]any)["messages"].([]any)
	if len(messages) != 1 || messages[0].(map[string]any)["body"] != "first synthetic" {
		t.Fatalf("explicit zero must retain historical reads: %v", history)
	}
	var refused core.RefusedError
	if _, err := command("", "ack", "--as", "opencode:synthetic-b", "3"); !errors.As(err, &refused) || refused.Code != "ack_beyond_last" {
		t.Fatalf("ack beyond last: %v", err)
	}
	// delivery takes a message ID or a link ID (#670 chunk 03).
	if outcome, err := command("", "delivery", "--as", "codex:synthetic-a", "1"); err != nil || outcome["message"].(map[string]any)["id"] != float64(1) {
		t.Fatalf("delivery: %v %v", outcome, err)
	}
	if _, err := command("", "delivery", "--as", "codex:synthetic-a", strings.Repeat("0", 32)); !errors.As(err, &refused) || refused.Code != "link_message_not_found" {
		t.Fatalf("delivery by link ID: %v", err)
	}
	if _, err := command("", "send", "--as", "opencode:synthetic-b", "--reply-to", "1", "", "answer"); !errors.As(err, &refused) || refused.Code != "link_reply_local" {
		t.Fatalf("reply to a local message: %v", err)
	}
	for _, args := range [][]string{{"peers"}, {"peers", "--as", "codex"}, {"peer-status", "--as", "codex:synthetic-a"}, {"peer-status", recipient}, {"send", "--as", "codex:synthetic-a", recipient}, {"ack", "--as", "codex:synthetic-a", "two"}} {
		if _, err := command("", args...); err == nil || errors.As(err, &refused) {
			t.Fatalf("invalid command accepted: %v %v", args, err)
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestAgentCommands(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"guide", "--agent", "codex", "--section", "family"}, nil, &out); err != nil || !strings.Contains(out.String(), "## Codex") {
		t.Fatalf("guide: %v %s", err, out.String())
	}
	out.Reset()
	if err := run(context.Background(), []string{"hook", "agy-stop"}, strings.NewReader(`{}`), &out); err != nil || out.String() != "{}\n" {
		t.Fatalf("hook: %v %q", err, out.String())
	}
	out.Reset()
	// The Codex SessionStart hook writes nothing.
	if err := run(context.Background(), []string{"hook", "codex-session-start"}, strings.NewReader(`{"session_id":"synthetic","cwd":"/","source":"clear"}`), &out); err != nil || out.Len() != 0 {
		t.Fatalf("codex hook: %v %q", err, out.String())
	}
	out.Reset()
	if err := run(context.Background(), []string{"setup", "deepseek"}, nil, &out); err != nil || !strings.Contains(out.String(), `"changed":[]`) {
		t.Fatalf("setup: %v %s", err, out.String())
	}
	for _, args := range [][]string{{"guide"}, {"guide", "--agent", "x"}, {"hook", "other"}, {"setup"}, {"setup", "codex", "--cli", "relative"}} {
		if err := run(context.Background(), args, nil, &out); err == nil {
			t.Fatalf("accepted: %v", args)
		}
	}
}

func TestMemoryCommands(t *testing.T) {
	root := filepath.Join(t.TempDir(), "state")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan []byte, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"serve", "--state-dir", root, "--listen", "127.0.0.1:0", "--listen-v6", "[::1]:0"}, nil, output{ready})
	}()
	var status struct {
		Listeners []string `json:"listeners"`
	}
	select {
	case body := <-ready:
		json.Unmarshal(body, &status)
	case err := <-done:
		t.Fatalf("startup: %v", err)
	case <-time.After(15 * time.Second):
		t.Fatal("startup deadline")
	}
	address := status.Listeners[0]
	secret, _ := core.ReadSecret(root)
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if _, err := core.Call(context.Background(), address, secret, "/v1/sessions/register", core.Registration{Family: "deepseek", ID: "synthetic-d", Repository: repo, Directory: repo}); err != nil {
		t.Fatal(err)
	}
	memory := func(args ...string) (map[string]any, error) {
		var out bytes.Buffer
		args = append([]string{"memory", args[0], "--state-dir", root, "--address", address, "--as", "deepseek:synthetic-d"}, args[1:]...)
		if err := run(context.Background(), args, nil, &out); err != nil {
			return nil, err
		}
		var result map[string]any
		json.Unmarshal(out.Bytes(), &result)
		return result["result"].(map[string]any), nil
	}
	if r, err := memory("record", "--type", "gotcha", "--scope", "task", "--scope-target", "t1", "synthetic gotcha"); err != nil || r["seq"] != float64(1) {
		t.Fatalf("record: %v %v", r, err)
	}
	page, err := memory("sync", "--consumer", "cli")
	if err != nil || page["kind"] != "snapshot" {
		t.Fatalf("sync: %v %v", page, err)
	}
	if r, err := memory("ack", "--consumer", "cli", "--snapshot-id", page["snapshot_id"].(string)); err != nil || r["complete"] != true {
		t.Fatalf("ack: %v %v", r, err)
	}
	if r, err := memory("ack", "--consumer", "cli", "--through", "1"); err != nil || r["cursor"] != float64(1) {
		t.Fatalf("numeric ack: %v %v", r, err)
	}
	if r, err := memory("recall", "gotcha"); err != nil || len(r["entries"].([]any)) != 1 {
		t.Fatalf("recall: %v %v", r, err)
	}
	if r, err := memory("status"); err != nil || r["head"] != float64(1) {
		t.Fatalf("status: %v %v", r, err)
	}
	var refused core.RefusedError
	if _, err := memory("ack", "--consumer", "fresh", "--through", "1"); !errors.As(err, &refused) || refused.Code != "not_bootstrapped" {
		t.Fatalf("refusal: %v", err)
	}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"recover", "--state-dir", root, "--address", address}, nil, &out); err != nil || !strings.Contains(out.String(), `"blocked":null`) {
		t.Fatalf("recover: %v %s", err, out.String())
	}
	for _, args := range [][]string{{"memory"}, {"memory", "unknown"}, {"memory", "status"}, {"memory", "record", "--as", "deepseek:synthetic-d"}} {
		if err := run(context.Background(), args, nil, &out); err == nil {
			t.Fatalf("accepted: %v", args)
		}
	}
	cancel()
	<-done
}

func TestWorkCommands(t *testing.T) {
	root := filepath.Join(t.TempDir(), "state")
	// Missing required options are refused before any daemon contact or state creation.
	for args, missing := range map[string]string{
		"work create --as codex:x":                              "--criteria, --deadline, --key, --non-goals, --title",
		"work start --as codex:x":                               "--checkpoint, --deadline, --if-revision, --key, --next-artifact, --progress-deadline, WORK_ID",
		"work update 00000000000000000000000000000001 --as c:x": "--checkpoint, --claim-generation, --if-revision, --next-artifact, --progress, --progress-deadline",
		"work release --if-revision 1 --as c:x":                 "--checkpoint, --claim-generation, WORK_ID",
		"work finish x --as c:x --if-revision 1":                "--claim-generation, --outcome",
		"claim renew x --as c:x":                                "--claim-generation, --if-claim-revision",
	} {
		err := run(context.Background(), append(strings.Fields(args), "--state-dir", root), nil, io.Discard)
		var usage usageError
		if !errors.As(err, &usage) || usage.code != "invalid_request" || !strings.HasSuffix(usage.message, missing) {
			t.Fatalf("%s: %v", args, err)
		}
	}
	for _, args := range []string{"work", "work unknown", "claim release x", "work propose x --as c:x --if-revision 1",
		"work propose x --as c:x --if-revision 1 --proposed-assignee a --clear-assignee", "work get x --as c:x --if-revision 1",
		"work get x y --as c:x"} {
		if err := run(context.Background(), append(strings.Fields(args), "--state-dir", root), nil, io.Discard); err == nil {
			t.Fatalf("accepted: %s", args)
		}
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("refused commands created state")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan []byte, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"serve", "--state-dir", root, "--listen", "127.0.0.1:0", "--listen-v6", "[::1]:0"}, nil, output{ready})
	}()
	var status struct {
		Listeners []string `json:"listeners"`
	}
	select {
	case body := <-ready:
		json.Unmarshal(body, &status)
	case err := <-done:
		t.Fatalf("startup: %v", err)
	case <-time.After(15 * time.Second):
		t.Fatal("startup deadline")
	}
	address := status.Listeners[0]
	secret, _ := core.ReadSecret(root)
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	registration, err := core.Call(context.Background(), address, secret, "/v1/sessions/register", core.Registration{Family: "deepseek", ID: "synthetic-d", Repository: repo, Directory: repo})
	if err != nil {
		t.Fatal(err)
	}
	var registered struct {
		Session core.Session `json:"session"`
	}
	if err := json.Unmarshal(registration, &registered); err != nil {
		t.Fatal(err)
	}
	work := func(args ...string) (map[string]any, error) {
		var out bytes.Buffer
		args = append(append([]string{}, args...), "--state-dir", root, "--address", address, "--as", "deepseek:synthetic-d")
		if err := run(context.Background(), args, nil, &out); err != nil {
			return nil, err
		}
		var result map[string]any
		json.Unmarshal(out.Bytes(), &result)
		return result["result"].(map[string]any), nil
	}
	deadline := fmt.Sprint(time.Now().Unix() + 600)
	if status, err := work("work", "checkout", "status", "--directory", repo); err != nil || status["state"] != "unclaimed" {
		t.Fatalf("checkout status: %v %v", status, err)
	}
	var checkoutRefusal core.RefusedError
	if _, err := work("work", "checkout", "request", "--directory", repo, "--note", "ready to drive"); !errors.As(err, &checkoutRefusal) || checkoutRefusal.Code != "checkout_unheld" {
		t.Fatalf("unheld checkout request: %v", err)
	}
	created, err := work("work", "create", "--title", "t", "--criteria", "c", "--non-goals", "n", "--key", "k", "--deadline", deadline,
		"--proposed-assignee", "codex:x", "--reference", "r1", "--reference", "r2")
	if err != nil {
		t.Fatal(err)
	}
	id := created["work_id"].(string)
	if _, err := work("work", "propose", id, "--if-revision", "1", "--clear-assignee"); err != nil {
		t.Fatal(err)
	}
	if item, err := work("work", "get", id); err != nil || item["proposed_assignee"] != nil || len(item["references"].([]any)) != 2 {
		t.Fatalf("propose clear: %v %v", item, err)
	}
	started, err := work("work", "start", id, "--if-revision", "2", "--checkpoint", "c", "--next-artifact", "a",
		"--progress-deadline", deadline, "--key", "s", "--deadline", deadline, "--path-resource", "docs", "--exact-resource", "db")
	if err != nil {
		t.Fatal(err)
	}
	generation := fmt.Sprint(started["claim"].(map[string]any)["generation"])
	if item, err := work("work", "get", id); err != nil || len(item["current_claim"].(map[string]any)["resources"].([]any)) != 3 ||
		item["current_claim"].(map[string]any)["consumer"] != "participant:"+registered.Session.Address {
		t.Fatalf("resources: %v %v", item, err)
	}
	if r, err := work("claim", "renew", id, "--claim-generation", generation, "--if-claim-revision", "1"); err != nil || r["seq"] != nil {
		t.Fatalf("renew: %v %v", r, err)
	}
	if r, err := work("work", "list", "--lifecycle", "active"); err != nil || len(r["items"].([]any)) != 1 {
		t.Fatalf("list: %v %v", r, err)
	}
	var refused core.RefusedError
	if _, err := work("work", "start", id, "--if-revision", "3", "--checkpoint", "c", "--next-artifact", "a", "--progress-deadline",
		deadline, "--key", "s2", "--deadline", deadline, "--consumer", "other"); !errors.As(err, &refused) || refused.Code != "claim_conflict" || len(refused.Details) == 0 {
		t.Fatalf("conflict: %v", err)
	}
	if _, err := work("work", "finish", id, "--if-revision", "3", "--claim-generation", generation, "--outcome", "completed",
		"--reference", "synthetic-pr"); err != nil {
		t.Fatal(err)
	}
	// DeepSeek's native-session CLI path supports typed default-role proposals too.
	roleCreated, err := work("work", "create", "--title", "role", "--criteria", "c", "--non-goals", "n", "--key", "role-create", "--deadline", deadline,
		"--proposed-role", `{"family":"deepseek","role":""}`)
	if err != nil {
		t.Fatal(err)
	}
	roleID := roleCreated["work_id"].(string)
	if page, err := work("work", "list", "--created-by-me"); err != nil || len(page["items"].([]any)) != 2 {
		t.Fatalf("creator CLI query: %v %v", page, err)
	}
	if page, err := work("work", "list", "--assigned-to-me", "--limit", "1"); err != nil || page["more"] != false || page["items"].([]any)[0].(map[string]any)["work_id"] != roleID {
		t.Fatalf("role assignment query: %v %v", page, err)
	}
	roleStart, err := work("work", "start", roleID, "--if-revision", "1", "--checkpoint", "c", "--next-artifact", "a",
		"--progress-deadline", deadline, "--key", "role-start", "--deadline", deadline)
	if err != nil {
		t.Fatal(err)
	}
	if item, err := work("work", "get", roleID); err != nil || item["current_claim"].(map[string]any)["ownership"] != "native" {
		t.Fatalf("role native ownership: %v %v", item, err)
	}
	if _, err := work("work", "propose", roleID, "--if-revision", "2", "--proposed-role", "null"); err != nil {
		t.Fatal(err)
	}
	if _, err := work("work", "release", roleID, "--if-revision", "3", "--claim-generation", fmt.Sprint(roleStart["claim"].(map[string]any)["generation"]), "--checkpoint", "synthetic release"); err != nil {
		t.Fatal(err)
	}
	cancel()
	<-done
}

func TestRecoverGrokUnifiedDaemonEnv(t *testing.T) {
	t.Run("recovers paired state and address", func(t *testing.T) {
		flags := flag.NewFlagSet("mcp", flag.ContinueOnError)
		state := flags.String("state-dir", "/default", "")
		env := map[string]string{"KOINON_DAEMON_ADDRESS": "127.0.0.1:9999"}
		recoverGrokUnifiedDaemonEnv(flags, false, false,
			func(k string) string { return env[k] },
			func(k, v string) error { env[k] = v; return nil },
			func(k string) error { delete(env, k); return nil },
			func() (string, string) { return "/recovered/state", "127.0.0.1:4242" },
		)
		if *state != "/recovered/state" || env["KOINON_STATE_DIR"] != "/recovered/state" || env["KOINON_DAEMON_ADDRESS"] != "127.0.0.1:4242" {
			t.Fatalf("state=%q env=%v", *state, env)
		}
	})

	t.Run("unsets stray daemon address when ancestor has only state dir", func(t *testing.T) {
		flags := flag.NewFlagSet("mcp", flag.ContinueOnError)
		state := flags.String("state-dir", "/default", "")
		env := map[string]string{"KOINON_DAEMON_ADDRESS": "127.0.0.1:9999"}
		recoverGrokUnifiedDaemonEnv(flags, false, false,
			func(k string) string { return env[k] },
			func(k, v string) error { env[k] = v; return nil },
			func(k string) error { delete(env, k); return nil },
			func() (string, string) { return "/recovered/state", "" },
		)
		if *state != "/recovered/state" || env["KOINON_STATE_DIR"] != "/recovered/state" || env["KOINON_DAEMON_ADDRESS"] != "" {
			t.Fatalf("stray address not cleared: state=%q env=%v", *state, env)
		}
	})

	t.Run("skips when state-dir already given", func(t *testing.T) {
		flags := flag.NewFlagSet("mcp", flag.ContinueOnError)
		state := flags.String("state-dir", "/explicit", "")
		env := map[string]string{"KOINON_DAEMON_ADDRESS": "127.0.0.1:9999"}
		recoverGrokUnifiedDaemonEnv(flags, true, false,
			func(k string) string { return env[k] },
			func(k, v string) error { env[k] = v; return nil },
			func(k string) error { delete(env, k); return nil },
			func() (string, string) { return "/recovered/state", "127.0.0.1:4242" },
		)
		if *state != "/explicit" || env["KOINON_DAEMON_ADDRESS"] != "127.0.0.1:9999" {
			t.Fatalf("unexpected recovery: state=%q env=%v", *state, env)
		}
	})
}
