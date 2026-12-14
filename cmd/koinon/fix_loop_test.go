package main

import (
	"strings"
	"testing"

	"github.com/rwcii/koinon/internal/core"
)

func TestParseFixLoopCommand(t *testing.T) {
	head := strings.Repeat("a", 40)

	path, payload, _, err := parseFixLoopCommand([]string{
		"record", "--repo", "/repo/.git", "--item", "fix/1043", "--head", head,
		"--source", "preflight:code", "--verdict", "reject", "--severity", "medium",
		"--files", "a.go,b.go", "--as", "agy:sess-1",
	}, "/tmp/state")
	if err != nil {
		t.Fatalf("parse record: %v", err)
	}
	if path != "/v1/fix-loop/record" {
		t.Fatalf("path = %q, want /v1/fix-loop/record", path)
	}
	req := payload.(core.FixLoopRecordRequest)
	if req.Caller.Family != "agy" || req.Caller.ID != "sess-1" || len(req.TouchedFiles) != 2 {
		t.Fatalf("unexpected record payload: %+v", req)
	}

	path, _, _, err = parseFixLoopCommand([]string{"record", "--as", "agy:sess-1", "--item", "fix/1043", "--head", head, "--source", "preflight", "--verdict", "pass"}, "/tmp/state")
	if err != nil || path != "/v1/fix-loop/record" {
		t.Fatalf("parse record with --as and no --repo: path=%q err=%v", path, err)
	}

	path, _, _, err = parseFixLoopCommand([]string{"status", "--repo", "/repo/.git", "--item", "fix/1043"}, "/tmp/state")
	if err != nil || path != "/v1/fix-loop/status" {
		t.Fatalf("parse status: path=%q err=%v", path, err)
	}

	path, _, _, err = parseFixLoopCommand([]string{"status", "--as", "agy:sess-1", "--item", "fix/1043"}, "/tmp/state")
	if err != nil || path != "/v1/fix-loop/status" {
		t.Fatalf("parse status --item with --as: path=%q err=%v", path, err)
	}

	path, _, _, err = parseFixLoopCommand([]string{"release", "--repo", "/repo/.git", "--item", "fix/1043", "--reason", "approved"}, "/tmp/state")
	if err != nil || path != "/v1/fix-loop/release" {
		t.Fatalf("parse release with --repo only: path=%q err=%v", path, err)
	}

	path, _, _, err = parseFixLoopCommand([]string{"release", "--as", "agy:sess-1", "--item", "fix/1043", "--reason", "approved"}, "/tmp/state")
	if err != nil || path != "/v1/fix-loop/release" {
		t.Fatalf("parse release with --as only: path=%q err=%v", path, err)
	}

	if _, _, _, err := parseFixLoopCommand([]string{"status", "--item", "fix/1043"}, "/tmp/state"); err == nil {
		t.Fatal("expected error when status --item omits both --repo and --as")
	}
	if _, _, _, err := parseFixLoopCommand([]string{"release", "--repo", "/repo/.git", "--item", "fix/1043", "--as", "agy:sess-1"}, "/tmp/state"); err == nil {
		t.Fatal("expected error when release omits --reason")
	}
	if _, _, _, err := parseFixLoopCommand([]string{"release", "--item", "fix/1043", "--reason", "approved"}, "/tmp/state"); err == nil {
		t.Fatal("expected error when release omits both --repo and --as")
	}
}
