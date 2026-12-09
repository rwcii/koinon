package main

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
)

func TestMonitorCommandUsage(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "rel")
	ctx := context.Background()
	for _, args := range [][]string{
		{"monitor"},
		{"monitor", "reset", "extra", "--as", "codex:synthetic"},
		{"monitor", "team", "stop", "someone", "--as", "codex:synthetic"},
	} {
		var out bytes.Buffer
		err := run(ctx, args, nil, &out)
		var usage usageError
		if !errors.As(err, &usage) || usage.code != "invalid_request" || out.Len() != 0 {
			t.Errorf("%v: err=%v out=%q", args, err, out.String())
		}
	}
}

func TestMonitorStartForwardsMembers(t *testing.T) {
	named, _, err := parseMonitorCommand([]string{"team", "start", "alice", "bob", "--as", "codex:synthetic"}, t.TempDir())
	if err != nil || named.Action != "start" || named.Kind != "team" || !slices.Equal(named.Members, []string{"alice", "bob"}) {
		t.Fatalf("named start: %+v %v", named, err)
	}
	plain, _, err := parseMonitorCommand([]string{"team", "start", "--as", "codex:synthetic"}, t.TempDir())
	if err != nil || plain.Action != "start" || len(plain.Members) != 0 {
		t.Fatalf("start with no names: %+v %v", plain, err)
	}
	filtered, _, err := parseMonitorCommand([]string{"team", "start", "--kinds", "permission_prompt,limit_or_model_dialog", "alice", "--as", "codex:synthetic"}, t.TempDir())
	if err != nil || !slices.Equal(filtered.Kinds, []string{"permission_prompt", "limit_or_model_dialog"}) || !slices.Equal(filtered.Members, []string{"alice"}) {
		t.Fatalf("filtered team start: %+v %v", filtered, err)
	}
	prFiltered, _, err := parseMonitorCommand([]string{"pr", "start", "--kinds", "pr_state", "owner/repo", "7", "--as", "codex:synthetic"}, t.TempDir())
	if err != nil || !slices.Equal(prFiltered.Kinds, []string{"pr_state"}) || prFiltered.PR != 7 {
		t.Fatalf("filtered pr start: %+v %v", prFiltered, err)
	}
	if _, _, err := parseMonitorCommand([]string{"team", "stop", "--kinds", "permission_prompt", "--as", "codex:synthetic"}, t.TempDir()); err == nil {
		t.Fatal("expected error for --kinds on team stop")
	}
}
