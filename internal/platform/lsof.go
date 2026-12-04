package platform

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// lsofDirectoryState classifies process output, a quiet no-match exit, and scan errors.
// A line that starts with "lsof: WARNING:" and does not name target is ignored.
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
		if strings.HasPrefix(line, "lsof: WARNING:") && !strings.Contains(line, target) {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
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
