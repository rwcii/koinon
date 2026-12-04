package platform

import (
	"errors"
	"testing"
)

func TestLsofQuietExit1CanFailOpen(t *testing.T) {
	inUse, err := lsofDirectoryState(nil, nil, 1, errors.New("lsof exit 1"))
	if inUse || err != nil {
		t.Fatalf("quiet exit 1: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofStderrPreventsNotInUse(t *testing.T) {
	inUse, err := lsofDirectoryState(nil, []byte("lsof: WARNING: can't stat"), 1, errors.New("lsof exit 1"))
	if inUse || err == nil {
		t.Fatalf("stderr: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofExit0WithStderrIsAnError(t *testing.T) {
	inUse, err := lsofDirectoryState(nil, []byte("lsof: WARNING: can't stat"), 0, nil)
	if inUse || err == nil {
		t.Fatalf("exit 0 with stderr: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofOtherExitIsAnError(t *testing.T) {
	inUse, err := lsofDirectoryState(nil, nil, 2, errors.New("lsof exit 2"))
	if inUse || err == nil {
		t.Fatalf("exit 2: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofProcessLineIsInUse(t *testing.T) {
	inUse, err := lsofDirectoryState([]byte("p123\n"), []byte("warning"), 1, errors.New("lsof exit 1"))
	if !inUse || err != nil {
		t.Fatalf("process line: inUse=%v err=%v", inUse, err)
	}
}
