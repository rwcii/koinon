// Package reviewtree manages disposable detached checkouts for local reviews.
package reviewtree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/platform"
)

const (
	CommitPattern = `([0-9a-f]{40}|[0-9a-f]{64})`
	IDPattern     = `review\.[0-9]+`
)

var commit = regexp.MustCompile(`^` + CommitPattern + `$`)
var reviewID = regexp.MustCompile(`^` + IDPattern + `$`)

// Run accepts an operation in cwd. Add and delete-branch operate in the source
// workspace. The other operations verify a managed checkout by ID.
func Run(ctx context.Context, home, cwd string, args []string, out io.Writer) error {
	if len(args) == 2 && args[0] == "add" && commit.MatchString(args[1]) {
		return add(ctx, home, cwd, args[1], out)
	}
	if len(args) == 2 && args[0] == "delete-branch" {
		return deleteBranch(ctx, home, cwd, args[1])
	}
	if len(args) >= 2 && reviewID.MatchString(args[1]) {
		id := args[1]
		switch args[0] {
		case "remove":
			if len(args) == 2 {
				return remove(ctx, home, cwd, id)
			}
		case "clean":
			if len(args) == 3 && validPath(args[2]) {
				return clean(ctx, home, cwd, id, args[2])
			}
		case "apply":
			if len(args) == 3 && validPath(args[2]) {
				return apply(ctx, home, cwd, id, args[2])
			}
		case "checkout":
			if len(args) == 4 && commit.MatchString(args[2]) && validPath(args[3]) {
				return checkoutFile(ctx, home, cwd, id, args[2], args[3])
			}
		}
	}
	return core.Refusal{
		Code:    "invalid_request",
		Message: "use koinon review-worktree add COMMIT, clean ID PATH, remove ID, apply ID PATCH, checkout ID COMMIT PATH, or delete-branch NAME",
	}
}

func refused(message string) error {
	return core.Refusal{Code: "review_worktree_refused", Message: message}
}

func add(ctx context.Context, home, cwd, head string, out io.Writer) error {
	source, err := repository(ctx, cwd, "--show-toplevel")
	if err != nil {
		return err
	}
	if err := withinCheckout(source, cwd); err != nil {
		return err
	}
	if err := verifyCommit(ctx, source, head); err != nil {
		return err
	}
	root, err := reviewRoot(home, true)
	if err != nil {
		return err
	}
	entry, err := os.MkdirTemp(root, "review.")
	if err != nil {
		return err
	}
	marker := filepath.Join(entry, "source")
	if err := os.WriteFile(marker, []byte(source), 0600); err != nil {
		return errors.Join(err, os.Remove(entry))
	}
	checkout := filepath.Join(entry, "checkout")
	if _, err := git(ctx, source, nil, "worktree", "add", "--detach", "--", checkout, head); err != nil {
		// Git owns its checkout rollback. Keep a nonempty reservation visible
		// if Git reports a failure after writing anything there.
		return errors.Join(err, os.Remove(marker), os.Remove(entry))
	}
	_, err = fmt.Fprintf(out, "%s\t%s\n", filepath.Base(entry), checkout)
	return err
}

func remove(ctx context.Context, home, cwd, id string) error {
	checkout, source, unlock, err := managed(ctx, home, cwd, id)
	if err != nil {
		return err
	}
	defer unlock()
	caller, err := repository(ctx, cwd, "--show-toplevel")
	if err != nil {
		return err
	}
	if caller == checkout {
		return refused("run koinon review-worktree remove from the source workspace")
	}
	status, err := git(ctx, checkout, nil, "status", "--ignored", "--short", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return err
	}
	if len(status) != 0 {
		return refused("review checkout has changes, untracked files, or ignored files")
	}
	inUse, err := platform.DirectoryInUse(ctx, checkout)
	if err != nil {
		return fmt.Errorf("check whether review checkout is in use: %w", err)
	}
	if inUse {
		return refused("review checkout is in use by a running process")
	}
	if _, err := git(ctx, source, nil, "worktree", "remove", "--", checkout); err != nil {
		return err
	}
	entry := filepath.Dir(checkout)
	return errors.Join(os.Remove(filepath.Join(entry, "source")), os.Remove(entry))
}

func deleteBranch(ctx context.Context, home, cwd, name string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return refused("delete-branch requires one literal local branch name")
	}
	source, err := repository(ctx, cwd, "--show-toplevel")
	if err != nil {
		return err
	}
	if err := withinCheckout(source, cwd); err != nil {
		return err
	}
	if !filepath.IsAbs(home) {
		return refused("home directory must be absolute")
	}
	physicalHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		return err
	}
	managedRoot := filepath.Join(physicalHome, ".cache", "koinon", "review-worktrees")
	if rel, err := filepath.Rel(managedRoot, source); err == nil && filepath.IsLocal(rel) {
		return refused("run koinon review-worktree delete-branch from the source workspace")
	}
	resolved, err := git(ctx, source, nil, "check-ref-format", "--branch", name)
	if err != nil || strings.TrimSuffix(string(resolved), "\n") != name {
		return refused("delete-branch requires one literal local branch name")
	}
	// Check HEAD because Git's -d can check the configured upstream instead.
	if _, err := git(ctx, source, nil, "merge-base", "--is-ancestor", "refs/heads/"+name, "HEAD"); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return refused("the local branch is not merged into the source workspace HEAD")
		}
		return err
	}
	_, err = git(ctx, source, nil, "branch", "-d", "--", name)
	return err
}

func clean(ctx context.Context, home, cwd, id, path string) error {
	checkout, _, unlock, err := managed(ctx, home, cwd, id)
	if err != nil {
		return err
	}
	defer unlock()
	root, err := os.OpenRoot(checkout)
	if err != nil {
		return err
	}
	defer root.Close()
	var targetAncestors []fs.FileInfo
	for parent := filepath.Dir(path); parent != "."; parent = filepath.Dir(parent) {
		info, err := root.Lstat(parent)
		if err != nil || !info.IsDir() {
			return refused("the scratch path must use real directories inside the review checkout")
		}
		targetAncestors = append(targetAncestors, info)
	}
	info, err := root.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return refused("the scratch path does not exist inside the review checkout")
	}
	if err != nil {
		return refused("the scratch path must stay inside the review checkout")
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return refused("the scratch path must not be a symlink")
	}
	tracked, err := git(ctx, checkout, nil, "ls-files", "-z")
	if err != nil {
		return err
	}
	for entry := range strings.SplitSeq(strings.TrimSuffix(string(tracked), "\x00"), "\x00") {
		if entry == "" {
			continue
		}
		entryInfo, err := root.Lstat(entry)
		if err == nil {
			if os.SameFile(info, entryInfo) {
				return refused("the scratch path contains tracked files")
			}
			if entryInfo.IsDir() {
				for _, anc := range targetAncestors {
					if os.SameFile(anc, entryInfo) {
						return refused("the scratch path contains tracked files")
					}
				}
			}
		} else if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return err
		}
		for parent := filepath.Dir(entry); parent != "."; parent = filepath.Dir(parent) {
			ancInfo, err := root.Lstat(parent)
			if err == nil {
				if os.SameFile(info, ancInfo) {
					return refused("the scratch path contains tracked files")
				}
			} else if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
				return err
			}
		}
	}
	return root.RemoveAll(path)
}

func apply(ctx context.Context, home, cwd, id, path string) error {
	checkout, _, unlock, err := managed(ctx, home, cwd, id)
	if err != nil {
		return err
	}
	defer unlock()
	root, err := os.OpenRoot(checkout)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return refused("the patch must be a regular file inside the review checkout")
	}
	patch, err := root.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer patch.Close()
	opened, err := patch.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return refused("the patch changed while opening it")
	}
	_, err = git(ctx, checkout, patch, "apply", "--whitespace=nowarn", "--", "-")
	return err
}

func checkoutFile(ctx context.Context, home, cwd, id, head, path string) error {
	checkout, _, unlock, err := managed(ctx, home, cwd, id)
	if err != nil {
		return err
	}
	defer unlock()
	if err := verifyCommit(ctx, checkout, head); err != nil {
		return err
	}
	entry, err := git(ctx, checkout, nil, "ls-tree", "-z", "--full-tree", head, "--", path)
	if err != nil {
		return err
	}
	metadata, found, ok := bytes.Cut(entry, []byte{'\t'})
	if !ok || string(found) != path+"\x00" || (!bytes.HasPrefix(metadata, []byte("100644 blob ")) && !bytes.HasPrefix(metadata, []byte("100755 blob "))) {
		return refused("the commit must contain the requested regular file")
	}
	root, err := os.OpenRoot(checkout)
	if err != nil {
		return err
	}
	defer root.Close()
	for parent := filepath.Dir(path); parent != "."; parent = filepath.Dir(parent) {
		info, err := root.Lstat(parent)
		if err == nil && !info.IsDir() || err != nil && !errors.Is(err, fs.ErrNotExist) {
			return refused("the checkout path must use real directories")
		}
	}
	info, err := root.Lstat(path)
	if err == nil && !info.Mode().IsRegular() || err != nil && !errors.Is(err, fs.ErrNotExist) {
		return refused("the checkout target must be a regular file or absent")
	}
	_, err = git(ctx, checkout, nil, "checkout", head, "--", path)
	return err
}

func validPath(path string) bool {
	if path == "." || !fs.ValidPath(path) || strings.ContainsAny(path, "\\\r\n\x00") {
		return false
	}
	for part := range strings.SplitSeq(path, "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

func verifyCommit(ctx context.Context, directory, head string) error {
	resolved, err := git(ctx, directory, nil, "rev-parse", "--verify", head+"^{commit}")
	if err != nil || strings.TrimSpace(string(resolved)) != head {
		return refused("the review commit must name an exact local commit")
	}
	return nil
}

func managed(ctx context.Context, home, cwd, id string) (checkout, source string, unlock func(), err error) {
	root, err := reviewRoot(home, false)
	if err != nil {
		return "", "", nil, err
	}
	entry := filepath.Join(root, id)
	checkout = filepath.Join(entry, "checkout")
	physical, err := filepath.EvalSymlinks(checkout)
	if err != nil || physical != checkout {
		return "", "", nil, refused("the review ID does not name a managed checkout path")
	}
	caller, err := repository(ctx, cwd, "--show-toplevel")
	if err != nil {
		return "", "", nil, err
	}
	if err := withinCheckout(caller, cwd); err != nil {
		return "", "", nil, err
	}
	marker, err := platform.OpenPrivate(filepath.Join(entry, "source"), syscall.O_RDWR)
	if err != nil {
		return "", "", nil, fmt.Errorf("open review checkout marker: %w", err)
	}
	if err := syscall.Flock(int(marker.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		marker.Close()
		return "", "", nil, fmt.Errorf("lock review checkout: %w", err)
	}
	unlock = func() { _ = platform.Unlock(marker) }
	sourceBytes, err := io.ReadAll(io.LimitReader(marker, 65536))
	if err != nil || !filepath.IsAbs(string(sourceBytes)) {
		unlock()
		return "", "", nil, refused("review checkout has no recorded source")
	}
	source = string(sourceBytes)
	if caller != source && caller != checkout {
		unlock()
		return "", "", nil, refused("the review ID belongs to a different workspace")
	}
	checkoutGit, err := repository(ctx, checkout, "--git-common-dir")
	if err != nil {
		unlock()
		return "", "", nil, err
	}
	sourceGit, err := repository(ctx, source, "--git-common-dir")
	if err != nil || sourceGit != checkoutGit {
		unlock()
		return "", "", nil, refused("review checkout no longer belongs to its recorded source")
	}
	return checkout, source, unlock, nil
}

func reviewRoot(home string, create bool) (string, error) {
	if !filepath.IsAbs(home) {
		return "", refused("home directory must be absolute")
	}
	root, err := filepath.EvalSymlinks(home)
	if err != nil {
		return "", err
	}
	for _, part := range []string{".cache", "koinon", "review-worktrees"} {
		root = filepath.Join(root, part)
		if create {
			if err := os.Mkdir(root, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return "", err
			}
		}
		info, err := os.Lstat(root)
		if err != nil {
			if !create && errors.Is(err, fs.ErrNotExist) {
				return "", refused("no managed review checkouts exist")
			}
			return "", err
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !info.IsDir() || !ok || stat.Uid != uint32(os.Geteuid()) {
			return "", refused("review root must use real directories owned by the current user")
		}
		if info.Mode().Perm()&0022 != 0 {
			return "", refused(fmt.Sprintf("review root directory %s must not be group- or other-writable", root))
		}
	}
	return root, nil
}

func repository(ctx context.Context, cwd, flag string) (string, error) {
	result, err := git(ctx, cwd, nil, "rev-parse", "--path-format=absolute", flag)
	if err != nil {
		return "", err
	}
	path := strings.TrimSuffix(string(result), "\n")
	if !filepath.IsAbs(path) {
		return "", refused("Git did not return an absolute repository path")
	}
	return filepath.EvalSymlinks(path)
}

func withinCheckout(root, cwd string) error {
	physical, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, physical)
	if err != nil || !filepath.IsLocal(rel) {
		return refused("the working directory is outside the Git checkout")
	}
	return nil
}

func git(ctx context.Context, cwd string, input io.Reader, args ...string) ([]byte, error) {
	options := []string{"--literal-pathspecs", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false",
		"-c", "core.attributesFile=" + os.DevNull, "-c", "protocol.allow=never", "-c", "submodule.recurse=false"}
	env := append(core.CleanGitEnvironment(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_ATTR_NOSYSTEM=1", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1")
	if args[0] != "rev-parse" && args[0] != "config" {
		filters, err := git(ctx, cwd, nil, "config", "--null", "--name-only", "--get-regexp", `^filter\..*\.(process|smudge|clean|required)$`)
		var exit *exec.ExitError
		if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
			return nil, err
		}
		env = append(env, filterOverrides(string(filters))...)
	}
	cmd := exec.CommandContext(ctx, platform.GitExecutable(), append(options, args...)...)
	cmd.Dir = cwd
	cmd.Env = env
	cmd.Stdin = input
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	result, err := cmd.Output()
	if err != nil {
		return result, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return result, nil
}

// filterOverrides passes each full key separately from its value. Git's -c
// KEY=VALUE syntax cannot represent a driver name that contains '='.
func filterOverrides(keys string) []string {
	var env []string
	for key := range strings.SplitSeq(strings.TrimSuffix(keys, "\x00"), "\x00") {
		if key == "" {
			continue
		}
		index := len(env) / 2
		value := ""
		if strings.HasSuffix(key, ".required") {
			value = "false"
		}
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", index, key), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", index, value))
	}
	if len(env) != 0 {
		env = append(env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(env)/2))
	}
	return env
}
