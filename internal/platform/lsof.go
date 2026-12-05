package platform

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// lsofDirectoryState classifies process output, a quiet no-match exit, and scan errors.
// A recognized can't-stat warning is ignored only when its path is disjoint from target.
// Any other stderr is an error, and that error includes the remaining text.
func lsofDirectoryState(out, stderr []byte, exitCode int, runErr error, target string) (bool, error) {
	if lsofHasProcess(out) {
		return true, nil
	}
	if text := lsofKeptStderr(stderr, target); text != "" {
		if runErr != nil {
			return false, fmt.Errorf("%w: %s", runErr, text)
		}
		return false, errors.New(text)
	}
	if runErr != nil && exitCode != 1 {
		return false, runErr
	}
	return false, nil
}

func lsofKeptStderr(stderr []byte, target string) string {
	var kept []string
	for line := range strings.SplitSeq(string(stderr), "\n") {
		if line == "" {
			continue
		}
		if lsofIgnorableWarning(line, target) {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func lsofIgnorableWarning(line, target string) bool {
	const prefix = "lsof: WARNING: can't stat()"
	if !strings.HasPrefix(line, prefix) {
		return false
	}
	path, ok := lsofWarningPath(strings.TrimSpace(line[len(prefix):]))
	return ok && lsofPathsDisjoint(path, target)
}

// The recognized forms are "can't stat() <path>" and "can't stat() <type> file system <path>".
func lsofWarningPath(rest string) (string, bool) {
	const marker = " file system "
	if i := strings.LastIndex(rest, marker); i >= 0 {
		rest = strings.TrimSpace(rest[i+len(marker):])
	}
	if rest == "" || strings.ContainsAny(rest, " \t") || !filepath.IsAbs(rest) {
		return "", false
	}
	return filepath.Clean(rest), true
}

func lsofPathsDisjoint(path, target string) bool {
	path = filepath.Clean(path)
	target = filepath.Clean(target)
	if !filepath.IsAbs(path) || !filepath.IsAbs(target) || path == target || path == "/" || target == "/" {
		return false
	}
	sep := string(filepath.Separator)
	if strings.HasPrefix(target, path+sep) || strings.HasPrefix(path, target+sep) {
		return false
	}
	return true
}

func lsofHasProcess(out []byte) bool {
	for line := range strings.SplitSeq(string(out), "\n") {
		if len(line) > 1 && line[0] == 'p' {
			if pid, err := strconv.Atoi(strings.TrimSpace(line[1:])); err == nil && pid > 0 {
				return true
			}
		}
	}
	return false
}
