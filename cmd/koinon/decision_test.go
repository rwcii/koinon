package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/setup"
)

// The decision commands in the installed DeepSeek guide reach the decision API as written.
func TestDecisionCommandsOfTheDeepSeekGuide(t *testing.T) {
	root := filepath.Join(t.TempDir(), "state")
	d, err := core.Start(core.Config{StateDir: root, Listen: []string{"127.0.0.1:0"}})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	secret, err := core.ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	// The session works in a checkout, so its items name its repository (#536).
	checkout := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", checkout).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	resource, err := core.CheckoutResource(context.Background(), checkout)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.Call(context.Background(), d.Addresses()[0], secret, "/v1/sessions/register", core.Registration{Family: "deepseek", ID: "synthetic-guide",
		Repository: resource.Repository, Directory: resource.Directory}); err != nil {
		t.Fatal(err)
	}
	var guide bytes.Buffer
	if err := setup.GuideSection("deepseek", "family", &guide); err != nil {
		t.Fatal(err)
	}
	deadline := strconv.FormatInt(time.Now().Unix()+600, 10)
	run := func(args []string) (map[string]any, error) {
		var out bytes.Buffer
		args = append([]string{args[0], "--state-dir", root, "--address", d.Addresses()[0]}, args[1:]...)
		if err := decisionCommand(context.Background(), args, &out); err != nil {
			return nil, err
		}
		var reply map[string]any
		return reply, json.Unmarshal(out.Bytes(), &reply)
	}
	lines := map[string]string{}
	for _, line := range strings.Split(guide.String(), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "koinon decision ") {
			lines[strings.Fields(line)[2]] = line
		}
	}
	if len(lines) != 11 || lines["record"] != "" {
		t.Fatalf("guide decision commands: %v", lines)
	}
	// The item is active, so close and restore reach the daemon and are refused there; the
	// author then withdraws it (#504).
	refused := map[string]string{"close": "not_in_progress", "restore": "not_found"}
	export := filepath.Join(t.TempDir(), "board.jsonl")
	for _, op := range []string{"create", "edit", "get", "list", "history", "pending", "ack", "close", "restore", "withdraw", "export"} {
		line := strings.NewReplacer("$DSH_SESSION_ID", "synthetic-guide", "REF", "G-1", "KEY", "synthetic-key", "PATH", export,
			"UNIX_SECONDS", deadline, "REVISION", "2", "'title'", "Synthetic", "'reason'", "done", "VERDICT_ID", "1").Replace(lines[op])
		if op == "edit" {
			line = strings.Replace(line, "--if-revision 2", "--if-revision 1", 1)
		}
		args := strings.Fields(line)[2:]
		reply, err := run(args)
		var refusal core.RefusedError
		if want := refused[op]; want != "" {
			if !errors.As(err, &refusal) || refusal.Code != want {
				t.Fatalf("%s: %v %v", line, reply, err)
			}
			continue
		}
		if err != nil || reply["ok"] != true {
			t.Fatalf("%s: %v %v", line, reply, err)
		}
	}
	filtered, err := run([]string{"list", "--as", "deepseek:synthetic-guide", "--filter", "archived", "--repository", resource.Repository, "--limit", "1"})
	if err != nil || len(filtered["result"].(map[string]any)["items"].([]any)) != 1 {
		t.Fatalf("repository flag: %v %v", filtered, err)
	}
	unrelated, err := run([]string{"list", "--as", "deepseek:synthetic-guide", "--filter", "archived", "--repository", "/synthetic/unrelated.git", "--limit", "1"})
	if err != nil || len(unrelated["result"].(map[string]any)["items"].([]any)) != 0 {
		t.Fatalf("unrelated repository flag: %v %v", unrelated, err)
	}
	// The withdrawn item reopens with restore at its revision.
	reply, err := run([]string{"restore", "--as", "deepseek:synthetic-guide", "--reference", "G-1", "--if-revision", "2"})
	if err != nil || reply["result"].(map[string]any)["state"] != "active" || reply["result"].(map[string]any)["revision"] != float64(3) {
		t.Fatalf("reopen: %v %v", reply, err)
	}
	reply, err = run([]string{"history", "--as", "deepseek:synthetic-guide", "--reference", "G-1", "--withdrawals"})
	if err != nil || len(reply["result"].(map[string]any)["withdrawals"].([]any)) != 1 {
		t.Fatalf("history --withdrawals: %v %v", reply, err)
	}
	if _, err := run([]string{"withdraw", "--as", "deepseek:synthetic-guide", "--reference", "G-1", "--if-revision", "3", "--key", "k3", "--deadline", deadline}); err == nil {
		t.Fatal("withdraw without --reason")
	}
	reply, err = run([]string{"create", "--as", "deepseek:synthetic-guide", "--reference", "G-2", "--title", "Two commands", "--kind", "fyi",
		"--command", "make check", "--command", "go vet ./...", "--recipient", "synthetic-nobody", "--key", "k2", "--deadline", deadline})
	if err != nil || len(reply["result"].(map[string]any)["recipients"].([]any)) != 1 {
		t.Fatalf("repeated flags: %v %v", reply, err)
	}
	reply, err = run([]string{"get", "--as", "deepseek:synthetic-guide", "--reference", "G-2"})
	if err != nil || len(reply["result"].(map[string]any)["commands"].([]any)) != 2 {
		t.Fatalf("get: %v %v", reply, err)
	}
	reply, err = run([]string{"get", "--as", "deepseek:synthetic-guide", "--reference", "G-2", "--summary"})
	if err != nil || reply["result"].(map[string]any)["title"] != "Two commands" {
		t.Fatalf("get --summary: %v %v", reply, err)
	}
	if _, hasContext := reply["result"].(map[string]any)["context"]; hasContext {
		t.Fatalf("get --summary leaked context: %v", reply)
	}
	if _, err := run([]string{"get", "--as", "deepseek:synthetic-guide"}); err == nil || !strings.Contains(err.Error(), "--reference REF") {
		t.Fatalf("get without --reference should explain usage, got: %v", err)
	}
	if _, err := run([]string{"get", "--as", "deepseek:synthetic-guide", "G-2"}); err == nil || !strings.Contains(err.Error(), "--reference REF") {
		t.Fatalf("get with positional arg should explain usage, got: %v", err)
	}
	// A false clear flag changes nothing.
	reply, err = run([]string{"edit", "--as", "deepseek:synthetic-guide", "--reference", "G-2", "--if-revision", "1", "--title", "Kept lists",
		"--no-commands=false", "--no-recipients=false"})
	if err != nil || len(reply["result"].(map[string]any)["recipients"].([]any)) != 1 {
		t.Fatalf("false clear flags: %v %v", reply, err)
	}
	if _, hasContext := reply["result"].(map[string]any)["context"]; hasContext {
		t.Fatalf("edit should return slim payload without context: %v", reply)
	}
	reply, err = run([]string{"get", "--as", "deepseek:synthetic-guide", "--reference", "G-2"})
	if err != nil || len(reply["result"].(map[string]any)["commands"].([]any)) != 2 {
		t.Fatalf("get after false clear flags: %v %v", reply, err)
	}
	if _, err := run([]string{"edit", "--as", "deepseek:synthetic-guide", "--reference", "G-2", "--if-revision", "2", "--command", "ls", "--no-commands=false"}); err != nil {
		t.Fatalf("--command with --no-commands=false: %v", err)
	}
	reply, err = run([]string{"edit", "--as", "deepseek:synthetic-guide", "--reference", "G-2", "--if-revision", "3", "--no-commands", "--no-recipients"})
	if err != nil || len(reply["result"].(map[string]any)["recipients"].([]any)) != 0 {
		t.Fatalf("clear lists: %v %v", reply, err)
	}
	reply, err = run([]string{"get", "--as", "deepseek:synthetic-guide", "--reference", "G-2"})
	if err != nil || len(reply["result"].(map[string]any)["commands"].([]any)) != 0 {
		t.Fatalf("get after clear lists: %v %v", reply, err)
	}
	if _, err := run([]string{"edit", "--as", "deepseek:synthetic-guide", "--reference", "G-2", "--if-revision", "4", "--command", "ls", "--no-commands"}); err == nil {
		t.Fatal("--command with --no-commands")
	}
	if _, err := run([]string{"create", "--as", "deepseek:synthetic-guide", "--reference", "G-3", "--title", "t", "--kind", "fyi"}); err == nil {
		t.Fatal("create without --key and --deadline")
	}
	if _, err := run([]string{"edit", "--as", "deepseek:synthetic-guide", "--reference", "G-2", "--title", "t"}); err == nil {
		t.Fatal("edit without --if-revision")
	}
}

// koinon decision record is removed (#623): Koinon writes no record file, and the command is a
// usage error that names the remaining commands.
func TestDecisionRecordCommandRemoved(t *testing.T) {
	err := decisionCommand(context.Background(), []string{"record", "--as", "deepseek:synthetic", "--reference", "R-1",
		"--state-dir", t.TempDir(), "--address", "127.0.0.1:1"}, &bytes.Buffer{})
	var usage usageError
	if !errors.As(err, &usage) || usage.code != "invalid_request" || strings.Contains(usage.message, "record") || !strings.Contains(usage.message, "export") {
		t.Fatalf("record: %v", err)
	}
}

// The command path gives the same form as the tools (CARD-FORM-AT-WRITE-635).
func TestDecisionUsageGivesTheCardForm(t *testing.T) {
	for _, want := range []string{core.CardTitleForm, core.CardKindForm, core.CardContextForm, core.CardRecommendationForm, core.CardFormReply} {
		if !strings.Contains(usage, want) {
			t.Errorf("usage has no %q", want)
		}
	}
}
