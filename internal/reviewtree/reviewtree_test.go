package reviewtree

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rwcii/koinon/internal/core"
)

func TestReviewCheckoutLifecycle(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	repo := t.TempDir()
	fixtureGit(t, repo, "init", "-q")
	writeFixture(t, repo, ".gitignore", "ignored.txt\n")
	writeFixture(t, repo, "directory/file.txt", "original\n")
	writeFixture(t, repo, ".gitattributes", "directory/file.txt filter=review-fixture\n")
	fixtureGit(t, repo, "add", ".")
	fixtureGit(t, repo, "commit", "-qm", "original")
	head := fixtureGit(t, repo, "rev-parse", "HEAD")
	globalConfig := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", globalConfig)
	writeFixture(t, globalConfig, "git/attributes", "directory/file.txt text eol=crlf\n")
	if got := fixtureGit(t, repo, "check-attr", "eol", "--", "directory/file.txt"); !strings.HasSuffix(got, ": crlf") {
		t.Fatalf("Git did not load the global-attributes fixture: %s", got)
	}
	marker := filepath.Join(repo, "hook-ran")
	hook := "#!/bin/sh\nprintf fixture > '" + marker + "'\n"
	if err := os.WriteFile(filepath.Join(repo, ".git", "hooks", "post-checkout"), []byte(hook), 0700); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, repo, "config", "filter.review-fixture.smudge", "exit 71")
	fixtureGit(t, repo, "config", "filter.review-fixture.required", "true")

	for _, args := range [][]string{{"add", "HEAD"}, {"add", head, filepath.Join(home, "outside")}, {"remove"}} {
		if err := Run(ctx, home, repo, args, io.Discard); err == nil {
			t.Fatalf("accepted %q", args)
		}
	}
	var out bytes.Buffer
	if err := Run(ctx, home, repo, []string{"add", head}, &out); err != nil {
		t.Fatal(err)
	}
	id, checkout, found := strings.Cut(strings.TrimSuffix(out.String(), "\n"), "\t")
	if !found || !reviewID.MatchString(id) || id != filepath.Base(filepath.Dir(checkout)) {
		t.Fatalf("unexpected review ID and path: %q", out.String())
	}
	reviewRoot, err := reviewRoot(home, false)
	if err != nil || filepath.Dir(filepath.Dir(checkout)) != reviewRoot {
		t.Fatalf("unexpected checkout %q in %q: %v", checkout, reviewRoot, err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("post-checkout hook marker: %v", err)
	}
	if got := fixtureGit(t, checkout, "rev-parse", "HEAD"); got != head {
		t.Fatalf("HEAD = %q, want %q", got, head)
	}
	requireContents(t, filepath.Join(checkout, "directory", "file.txt"), "original\n")

	patch := "diff --git a/directory/file.txt b/directory/file.txt\n--- a/directory/file.txt\n+++ b/directory/file.txt\n@@ -1 +1 @@\n-original\n+changed\n"
	writeFixture(t, checkout, "review.patch", patch)
	if err := os.Symlink(filepath.Join(checkout, "review.patch"), filepath.Join(checkout, "symlink.patch")); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"apply", id, "--unsafe-paths", "review.patch"}, {"apply", id, "../review.patch"}, {"apply", id, "symlink.patch"},
		{"checkout", id, head, "."}, {"checkout", id, head, ".. "}, {"checkout", id, head, "directory/"}, {"checkout", id, head, "directory"},
		{"checkout", id, head, ".git"}, {"remove", id, "--force"}, {"remove", "../" + id},
	} {
		if err := Run(ctx, home, repo, args, io.Discard); err == nil {
			t.Fatalf("accepted %q", args)
		}
	}
	if err := Run(ctx, home, repo, []string{"apply", id, "review.patch"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join("directory", "file.txt")
	requireContents(t, filepath.Join(checkout, file), "changed\n")
	requireContents(t, filepath.Join(repo, file), "original\n")
	if err := Run(ctx, home, repo, []string{"remove", id}, io.Discard); err == nil {
		t.Fatal("removed a modified review checkout")
	}
	if err := Run(ctx, home, repo, []string{"checkout", id, head, file}, io.Discard); err != nil {
		t.Fatal(err)
	}
	requireContents(t, filepath.Join(checkout, file), "original\n")
	for _, path := range []string{"review.patch", "symlink.patch"} {
		if err := os.Remove(filepath.Join(checkout, path)); err != nil {
			t.Fatal(err)
		}
	}
	writeFixture(t, checkout, "ignored.txt", "retain\n")
	if err := Run(ctx, home, repo, []string{"remove", id}, io.Discard); err == nil {
		t.Fatal("removed a review checkout with an ignored file")
	}
	requireContents(t, filepath.Join(checkout, "ignored.txt"), "retain\n")
	if err := os.Remove(filepath.Join(checkout, "ignored.txt")); err != nil {
		t.Fatal(err)
	}
	foreign := t.TempDir()
	fixtureGit(t, foreign, "init", "-q")
	if err := Run(ctx, home, foreign, []string{"remove", id}, io.Discard); err == nil {
		t.Fatal("a different repository removed the review checkout")
	}
	alias := "review.99999999999"
	if err := os.Symlink(filepath.Dir(checkout), filepath.Join(reviewRoot, alias)); err != nil {
		t.Fatal(err)
	}
	if err := Run(ctx, home, repo, []string{"remove", alias}, io.Discard); err == nil {
		t.Fatal("a symlinked ID removed the review checkout")
	}
	if err := Run(ctx, home, repo, []string{"remove", id}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(checkout)); !os.IsNotExist(err) {
		t.Fatalf("removed checkout still has a reservation: %v", err)
	}
	if got := fixtureGit(t, repo, "worktree", "list", "--porcelain"); strings.Contains(got, checkout) {
		t.Fatalf("stale Git worktree entry: %s", got)
	}
}

func TestReviewRootDoesNotFollowSymlink(t *testing.T) {
	home, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(home, ".cache")); err != nil {
		t.Fatal(err)
	}
	if _, err := reviewRoot(home, true); err == nil {
		t.Fatal("accepted a symlink in the review root")
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 0 {
		t.Fatalf("outside directory was changed: %v, %v", entries, err)
	}
}

func TestRemoveFromInsideCheckoutNamesSourceWorkspace(t *testing.T) {
	ctx := context.Background()
	home, repo := t.TempDir(), t.TempDir()
	fixtureGit(t, repo, "init", "-q")
	writeFixture(t, repo, "tracked.txt", "before\n")
	fixtureGit(t, repo, "add", "tracked.txt")
	fixtureGit(t, repo, "commit", "-q", "-m", "init")
	head := fixtureGit(t, repo, "rev-parse", "HEAD")

	var out bytes.Buffer
	if err := Run(ctx, home, repo, []string{"add", head}, &out); err != nil {
		t.Fatal(err)
	}
	id, checkout, ok := strings.Cut(strings.TrimSpace(out.String()), "\t")
	if !ok {
		t.Fatalf("add output %q", out.String())
	}
	err := Run(ctx, home, checkout, []string{"remove", id}, io.Discard)
	var refused core.Refusal
	if !errors.As(err, &refused) || !strings.Contains(refused.Message, "source workspace") {
		t.Fatalf("expected source-workspace refusal, got: %v", err)
	}
	if _, err := os.Stat(checkout); err != nil {
		t.Fatalf("checkout was removed: %v", err)
	}
}

func TestDeleteBranchOnlyDeletesLiteralMergedLocalBranch(t *testing.T) {
	ctx := context.Background()
	home, repo := t.TempDir(), t.TempDir()
	fixtureGit(t, repo, "init", "-q", "-b", "main")
	fixtureGit(t, repo, "commit", "-q", "--allow-empty", "-m", "base")
	head := fixtureGit(t, repo, "rev-parse", "HEAD")
	fixtureGit(t, repo, "branch", "fix/merged-v1.2")
	fixtureGit(t, repo, "checkout", "-q", "-b", "unmerged")
	fixtureGit(t, repo, "commit", "-q", "--allow-empty", "-m", "unmerged")
	fixtureGit(t, repo, "checkout", "-q", "main")
	fixtureGit(t, repo, "checkout", "-q", "fix/merged-v1.2")
	fixtureGit(t, repo, "checkout", "-q", "main")
	fixtureGit(t, repo, "update-ref", "refs/remotes/origin/main", head)
	unmerged := fixtureGit(t, repo, "rev-parse", "unmerged")
	fixtureGit(t, repo, "branch", "pushed-unmerged", unmerged)
	fixtureGit(t, repo, "remote", "add", "origin", filepath.Join(repo, "unused-remote"))
	fixtureGit(t, repo, "update-ref", "refs/remotes/origin/pushed-unmerged", unmerged)
	fixtureGit(t, repo, "branch", "--set-upstream-to=origin/pushed-unmerged", "pushed-unmerged")
	checkedOut := filepath.Join(t.TempDir(), "checked-out")
	fixtureGit(t, repo, "worktree", "add", "-q", "-b", "checked-out", checkedOut)

	var out bytes.Buffer
	if err := Run(ctx, home, repo, []string{"add", head}, &out); err != nil {
		t.Fatal(err)
	}
	id, review, ok := strings.Cut(strings.TrimSpace(out.String()), "\t")
	if !ok {
		t.Fatalf("add output %q", out.String())
	}
	t.Cleanup(func() {
		if err := Run(ctx, home, repo, []string{"remove", id}, io.Discard); err != nil {
			t.Error(err)
		}
	})
	for _, args := range [][]string{
		{"delete-branch"},
		{"delete-branch", "--force"},
		{"delete-branch", "fix/merged-v1.2", "--force"},
		{"delete-branch", "@{-1}"},
		{"delete-branch", "bad..name"},
		{"delete-branch", "unmerged"},
		{"delete-branch", "main"},
		{"delete-branch", "checked-out"},
		{"delete-branch", "origin/main"},
	} {
		if err := Run(ctx, home, repo, args, io.Discard); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	if err := Run(ctx, home, repo, []string{"delete-branch", "pushed-unmerged"}, io.Discard); err == nil || !strings.Contains(err.Error(), "not merged into the source workspace HEAD") {
		t.Fatalf("delete an unmerged branch whose upstream has its tip: %v", err)
	}
	for _, ref := range []string{"refs/heads/main", "refs/heads/unmerged", "refs/heads/pushed-unmerged", "refs/heads/checked-out", "refs/remotes/origin/main"} {
		fixtureGit(t, repo, "show-ref", "--verify", ref)
	}
	args := []string{"delete-branch", "fix/merged-v1.2"}
	if err := Run(ctx, home, review, args, io.Discard); err == nil || !strings.Contains(err.Error(), "source workspace") {
		t.Fatalf("delete from review checkout: %v", err)
	}
	fixtureGit(t, repo, "show-ref", "--verify", "refs/heads/fix/merged-v1.2")
	if err := Run(ctx, home, repo, args, io.Discard); err != nil {
		t.Fatal(err)
	}
	if refs := fixtureGit(t, repo, "branch", "--list", "fix/merged-v1.2"); refs != "" {
		t.Fatalf("merged local branch remains: %q", refs)
	}
}

func TestRemoveRefusesActiveCheckout(t *testing.T) {
	ctx := context.Background()
	home, repo := t.TempDir(), t.TempDir()
	fixtureGit(t, repo, "init", "-q")
	writeFixture(t, repo, "tracked.txt", "before\n")
	fixtureGit(t, repo, "add", "tracked.txt")
	fixtureGit(t, repo, "commit", "-q", "-m", "init")
	head := fixtureGit(t, repo, "rev-parse", "HEAD")

	var out bytes.Buffer
	if err := Run(ctx, home, repo, []string{"add", head}, &out); err != nil {
		t.Fatal(err)
	}
	id, checkout, ok := strings.Cut(strings.TrimSpace(out.String()), "\t")
	if !ok {
		t.Fatalf("add output %q", out.String())
	}

	// Start a live child process with cwd in the clean review checkout (#836).
	holder := exec.Command("sh", "-c", "printf ready; exec sleep 30")
	holder.Dir = checkout
	stdout, err := holder.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if holder.Process != nil {
			_ = holder.Process.Kill()
			_ = holder.Wait()
		}
	})
	ready := make([]byte, 5)
	if _, err := io.ReadFull(stdout, ready); err != nil {
		t.Fatalf("wait for child cwd: %v", err)
	}

	err = Run(ctx, home, repo, []string{"remove", id}, io.Discard)
	var refused core.Refusal
	if !errors.As(err, &refused) || !strings.Contains(refused.Message, "in use") {
		t.Fatalf("expected active-checkout refusal, got: %v", err)
	}
	if _, err := os.Stat(checkout); err != nil {
		t.Fatalf("in-use checkout was removed: %v", err)
	}

	_ = holder.Process.Kill()
	_ = holder.Wait()
	if err := Run(ctx, home, repo, []string{"remove", id}, io.Discard); err != nil {
		t.Fatalf("remove after child exited: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(checkout)); !os.IsNotExist(err) {
		t.Fatalf("checkout reservation remains: %v", err)
	}
}

func TestCleanEnforcesContainment(t *testing.T) {
	ctx := context.Background()
	home, repo, outside := t.TempDir(), t.TempDir(), t.TempDir()
	fixtureGit(t, repo, "init", "-q")
	writeFixture(t, repo, ".gitignore", "ignored.txt\n")
	writeFixture(t, repo, "tracked.txt", "keep\n")
	writeFixture(t, repo, "nested/deep/tracked.txt", "keep-nested\n")
	writeFixture(t, repo, "missing-tracked/deleted.txt", "gone-later\n")
	fixtureGit(t, repo, "add", ".gitignore", "tracked.txt", "nested/deep/tracked.txt", "missing-tracked/deleted.txt")
	fixtureGit(t, repo, "commit", "-q", "-m", "init")
	baseHead := fixtureGit(t, repo, "rev-parse", "HEAD")
	// Record a tracked directory (gitlink/submodule entry) in the index (#836).
	fixtureGit(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+baseHead+",submod")
	fixtureGit(t, repo, "commit", "-q", "-m", "add gitlink")
	head := fixtureGit(t, repo, "rev-parse", "HEAD")

	var out bytes.Buffer
	if err := Run(ctx, home, repo, []string{"add", head}, &out); err != nil {
		t.Fatal(err)
	}
	id, checkout, ok := strings.Cut(strings.TrimSpace(out.String()), "\t")
	if !ok {
		t.Fatalf("add output %q", out.String())
	}

	writeFixture(t, outside, "keep.txt", "outside\n")
	writeFixture(t, checkout, "ignored.txt", "scratch\n")
	writeFixture(t, checkout, "scratch/sub/file.txt", "nested\n")
	writeFixture(t, checkout, "nested/other.txt", "untracked-sibling\n")
	// Delete the tracked file on disk while keeping its parent directory, and place
	// scratch inside the tracked gitlink directory (#836).
	if err := os.Remove(filepath.Join(checkout, "missing-tracked/deleted.txt")); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, checkout, "missing-tracked/sibling.txt", "untracked-under-missing\n")
	writeFixture(t, checkout, "submod/scratch.txt", "inside-gitlink\n")
	// Hard-link alias proves os.SameFile identity protection without a case-insensitive volume.
	if err := os.Link(filepath.Join(checkout, "tracked.txt"), filepath.Join(checkout, "tracked-hardlink.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(checkout, "link-out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "keep.txt"), filepath.Join(checkout, "file-link")); err != nil {
		t.Fatal(err)
	}

	denied := []string{
		".",
		".git",
		"../source",
		"scratch/../../source",
		filepath.Join(outside, "keep.txt"),
		"tracked.txt",
		"TRACKED.TXT",
		"tracked-hardlink.txt",
		"nested",
		"nested/deep",
		"Nested",
		"Nested/Deep",
		"Nested/Deep/Tracked.TXT",
		"missing-tracked",
		"submod",
		"submod/scratch.txt",
		"link-out",
		"link-out/keep.txt",
		"file-link",
		"missing.txt",
	}
	for _, target := range denied {
		if err := Run(ctx, home, repo, []string{"clean", id, target}, io.Discard); err == nil {
			t.Fatalf("clean allowed denied target %q", target)
		}
	}
	requireContents(t, filepath.Join(outside, "keep.txt"), "outside\n")
	requireContents(t, filepath.Join(checkout, "tracked.txt"), "keep\n")
	requireContents(t, filepath.Join(checkout, "nested/deep/tracked.txt"), "keep-nested\n")
	requireContents(t, filepath.Join(checkout, "submod/scratch.txt"), "inside-gitlink\n")
	if _, err := os.Stat(filepath.Join(checkout, "missing-tracked")); err != nil {
		t.Fatalf("missing-tracked directory was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(checkout), "source")); err != nil {
		t.Fatalf("source marker disturbed: %v", err)
	}

	// Untracked siblings in shared parent directories remain cleanable (#836).
	if err := Run(ctx, home, repo, []string{"clean", id, "nested/other.txt"}, io.Discard); err != nil {
		t.Fatalf("clean untracked sibling under tracked dir: %v", err)
	}
	if err := Run(ctx, home, repo, []string{"clean", id, "missing-tracked/sibling.txt"}, io.Discard); err != nil {
		t.Fatalf("clean untracked sibling under missing-tracked dir: %v", err)
	}
	if err := Run(ctx, home, repo, []string{"clean", id, "ignored.txt"}, io.Discard); err != nil {
		t.Fatalf("clean ignored file: %v", err)
	}
	if err := Run(ctx, home, repo, []string{"clean", id, "scratch"}, io.Discard); err != nil {
		t.Fatalf("clean scratch dir: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(checkout, "nested")); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, checkout, "nested", "replacement for a tracked parent directory\n")
	writeFixture(t, checkout, "unrelated-scratch.txt", "discard\n")
	if err := Run(ctx, home, repo, []string{"clean", id, "unrelated-scratch.txt"}, io.Discard); err != nil {
		t.Fatalf("clean unrelated scratch after a tracked directory became a file: %v", err)
	}
	if err := Run(ctx, home, repo, []string{"clean", id, "nested"}, io.Discard); err == nil {
		t.Fatal("clean removed a file covering a tracked directory")
	}
	// Restore the deleted tracked files and remove test-only fixtures so remove succeeds.
	if err := os.Remove(filepath.Join(checkout, "nested")); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, checkout, "checkout", "--", "missing-tracked/deleted.txt", "nested/deep/tracked.txt")
	for _, extra := range []string{"link-out", "file-link", "tracked-hardlink.txt", "submod/scratch.txt"} {
		if err := os.Remove(filepath.Join(checkout, extra)); err != nil {
			t.Fatal(err)
		}
	}
	if err := Run(ctx, home, repo, []string{"remove", id}, io.Discard); err != nil {
		t.Fatalf("remove after clean: %v", err)
	}
}

func TestReviewFilterOverridesPreserveEqualSigns(t *testing.T) {
	repo := t.TempDir()
	fixtureGit(t, repo, "init", "-q")
	fixtureGit(t, repo, "config", "filter.a=b.smudge", "fixture-value")
	fixtureGit(t, repo, "config", "filter.a=b.required", "true")
	env := append(core.CleanGitEnvironment(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	env = append(env, filterOverrides("filter.a=b.smudge\x00filter.a=b.required\x00")...)
	for _, tc := range []struct{ key, want string }{
		{"filter.a=b.smudge", "\n"},
		{"filter.a=b.required", "false\n"},
	} {
		cmd := exec.Command("git", "config", "--get", tc.key)
		cmd.Dir, cmd.Env = repo, env
		out, err := cmd.CombinedOutput()
		if err != nil || string(out) != tc.want {
			t.Fatalf("override %s: got %q, %v; want %q", tc.key, out, err, tc.want)
		}
	}
}

func fixtureGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	options := []string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false"}
	cmd := exec.Command("git", append(options, args...)...)
	cmd.Dir = dir
	cmd.Env = append(core.CleanGitEnvironment(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", args[0], err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFixture(t *testing.T, root, path, content string) {
	t.Helper()
	name := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func requireContents(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("%s = %q, want %q: %v", path, got, want, err)
	}
}
