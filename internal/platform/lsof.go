package platform

import (
	"errors"
	"strconv"
	"strings"
)

// lsofDirectoryState reads `lsof -F p` output. A process line means the directory is in use.
// Exit 1 with empty stderr is lsof's "nothing found" result. A failed lsof that exits 1
// with empty stderr is indistinguishable from that result and can still fail open.
// Any stderr with no process line is an error, whatever the exit. Any other exit is
// returned so the caller does not treat the directory as free.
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
