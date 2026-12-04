package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rwcii/koinon/internal/core"
)

// koinon review-worktree never contacts the daemon: argument errors return invalid_request
// (usageError) and check refusals return a refusal code through run and errorReport (#890).
func TestReviewWorktreeErrorCodes(t *testing.T) {
	ctx := context.Background()
	for _, args := range [][]string{
		{"review-worktree"},
		{"review-worktree", "add", "HEAD"},
		{"review-worktree", "remove", "not-an-id"},
		{"review-worktree", "apply", "review.1", "../escape.patch"},
		{"review-worktree", "checkout", "review.1", "HEAD", "file.txt"},
		{"review-worktree", "delete-branch"},
		{"review-worktree", "delete-branch", "merged", "--force"},
	} {
		var out bytes.Buffer
		err := run(ctx, args, nil, &out)
		var usage usageError
		if !errors.As(err, &usage) || usage.code != "invalid_request" || out.Len() != 0 {
			t.Errorf("%v: err=%v out=%q, want usageError invalid_request", args, err, out.String())
			continue
		}
		report := errorReport(err)
		if report["code"] != "invalid_request" || report["ok"] != false {
			t.Errorf("%v: errorReport=%v, want code=invalid_request", args, report)
		}
	}

	home := t.TempDir()
	repo := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(core.CleanGitEnvironment(),
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
			"GIT_AUTHOR_NAME=Synthetic", "GIT_AUTHOR_EMAIL=synthetic@example.invalid",
			"GIT_COMMITTER_NAME=Synthetic", "GIT_COMMITTER_EMAIL=synthetic@example.invalid",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "file.txt"), []byte("hello\n"), 0644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "file.txt")
	runGit("commit", "-q", "-m", "initial")
	head := runGit("rev-parse", "HEAD")

	t.Setenv("HOME", home)
	t.Chdir(repo)

	// Unknown local commit hash returns a refusal code, never daemon_error.
	var out bytes.Buffer
	missingSHA := strings.Repeat("0", len(head))
	err := run(ctx, []string{"review-worktree", "add", missingSHA}, nil, &out)
	var local core.Refusal
	if !errors.As(err, &local) || local.Code != "review_worktree_refused" {
		t.Fatalf("add missing commit: err=%v, want core.Refusal review_worktree_refused", err)
	}
	if report := errorReport(err); report["code"] != "review_worktree_refused" {
		t.Fatalf("add missing commit errorReport=%v", report)
	}

	// Unknown review ID returns a refusal code.
	out.Reset()
	err = run(ctx, []string{"review-worktree", "remove", "review.999999"}, nil, &out)
	if !errors.As(err, &local) || local.Code != "review_worktree_refused" {
		t.Fatalf("remove unknown ID: err=%v, want core.Refusal review_worktree_refused", err)
	}
	if report := errorReport(err); report["code"] != "review_worktree_refused" {
		t.Fatalf("remove unknown ID errorReport=%v", report)
	}

	// Add a real review checkout, dirty it, verify remove refuses with review_worktree_refused, then clean and remove.
	out.Reset()
	if err := run(ctx, []string{"review-worktree", "add", head}, nil, &out); err != nil {
		t.Fatalf("add %s: %v", head, err)
	}
	id, checkout, ok := strings.Cut(strings.TrimSpace(out.String()), "\t")
	if !ok || id == "" || checkout == "" {
		t.Fatalf("unexpected add output: %q", out.String())
	}
	dirty := filepath.Join(checkout, "untracked.txt")
	if err := os.WriteFile(dirty, []byte("notes\n"), 0644); err != nil {
		t.Fatal(err)
	}
	err = run(ctx, []string{"review-worktree", "remove", id}, nil, &out)
	if !errors.As(err, &local) || local.Code != "review_worktree_refused" {
		t.Fatalf("remove dirty checkout: err=%v, want core.Refusal review_worktree_refused", err)
	}
	if report := errorReport(err); report["code"] != "review_worktree_refused" {
		t.Fatalf("remove dirty errorReport=%v", report)
	}
	if err := os.Remove(dirty); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, []string{"review-worktree", "remove", id}, nil, &out); err != nil {
		t.Fatalf("remove clean checkout: %v", err)
	}
	runGit("branch", "merged-topic")
	if err := run(ctx, []string{"review-worktree", "delete-branch", "merged-topic"}, nil, &out); err != nil {
		t.Fatalf("delete merged branch: %v", err)
	}
	if got := runGit("branch", "--list", "merged-topic"); got != "" {
		t.Fatalf("merged branch remains: %q", got)
	}
}
