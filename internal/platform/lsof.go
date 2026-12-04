package platform

import (
	"errors"
	"strconv"
	"strings"
)

// lsofDirectoryState classifies process output, a quiet no-match exit, and scan errors.
func lsofDirectoryState(out, stderr []byte, exitCode int, runErr error) (bool, error) {
	if lsofHasProcess(out) {
		return true, nil
	}
	if len(stderr) > 0 {
		if runErr != nil {
			return false, runErr
		}
		return false, errors.New("lsof wrote to stderr")
	}
	if runErr != nil && exitCode != 1 {
		return false, runErr
	}
	return false, nil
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
