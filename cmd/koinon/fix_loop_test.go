package main

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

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

	// Duplicate paths are deduplicated before capping, and multibyte UTF-8 summaries truncate on a rune boundary.
	dupFiles := strings.Repeat("a.go,", 32) + "b.go"
	utf8Summary := strings.Repeat("x", 511) + "é"
	_, payload, _, err = parseFixLoopCommand([]string{
		"record", "--repo", "/repo/.git", "--item", "fix/1043", "--head", head,
		"--source", "preflight:code", "--verdict", "reject",
		"--files", dupFiles, "--summary", utf8Summary,
	}, "/tmp/state")
	if err != nil {
		t.Fatalf("parse record with duplicates and utf8 summary: %v", err)
	}
	normReq := payload.(core.FixLoopRecordRequest)
	if !slices.Equal(normReq.TouchedFiles, []string{"a.go", "b.go"}) {
		t.Fatalf("touched files = %v, want [a.go b.go]", normReq.TouchedFiles)
	}
	if !utf8.ValidString(normReq.Summary) || len(normReq.Summary) > 512 {
		t.Fatalf("summary not valid UTF-8 or too long: len=%d valid=%v", len(normReq.Summary), utf8.ValidString(normReq.Summary))
	}
}
