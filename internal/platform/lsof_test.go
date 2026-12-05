package platform

import (
	"errors"
	"strings"
	"testing"
)

const lsofTarget = "/synthetic/checkout"

func TestLsofQuietExit1CanFailOpen(t *testing.T) {
	inUse, err := lsofDirectoryState(nil, nil, 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err != nil {
		t.Fatalf("quiet exit 1: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofStderrPreventsNotInUse(t *testing.T) {
	stderr := []byte("lsof: WARNING: can't stat() smbfs file system /Volumes/share\n")
	inUse, err := lsofDirectoryState(nil, stderr, 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err != nil {
		t.Fatalf("unrelated warning: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofEnclosingFilesystemWarningIsAnError(t *testing.T) {
	const target = "/Volumes/team/checkouts/review"
	stderr := "lsof: WARNING: can't stat() smbfs file system /Volumes/team\n"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), target)
	if inUse || err == nil || !strings.Contains(err.Error(), "/Volumes/team") {
		t.Fatalf("enclosing filesystem: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofDescendantFilesystemWarningIsAnError(t *testing.T) {
	stderr := "lsof: WARNING: can't stat() smbfs file system " + lsofTarget + "/nested\n"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err == nil || !strings.Contains(err.Error(), lsofTarget+"/nested") {
		t.Fatalf("descendant filesystem: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofUnrecognizedWarningIsAnError(t *testing.T) {
	const stderr = "lsof: WARNING: can't read smbfs file system /Volumes/share"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err == nil || !strings.Contains(err.Error(), stderr) {
		t.Fatalf("unrecognized warning: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofSiblingVolumeWarningIsIgnored(t *testing.T) {
	stderr := []byte("lsof: WARNING: can't stat() smbfs file system /Volumes/team-backup\n")
	inUse, err := lsofDirectoryState(nil, stderr, 1, errors.New("lsof exit 1"), "/Volumes/team/checkouts/review")
	if inUse || err != nil {
		t.Fatalf("sibling volume: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofWarningNamingTargetIsAnError(t *testing.T) {
	stderr := "lsof: WARNING: can't stat() " + lsofTarget
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err == nil || !strings.Contains(err.Error(), stderr) {
		t.Fatalf("warning names target: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofExit0WithStderrIsAnError(t *testing.T) {
	const stderr = "lsof: can't read the file system"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 0, nil, lsofTarget)
	if inUse || err == nil || !strings.Contains(err.Error(), stderr) {
		t.Fatalf("exit 0 with stderr: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofOtherStderrIsAnError(t *testing.T) {
	const stderr = "lsof: ERROR: something broke"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err == nil || !strings.Contains(err.Error(), stderr) {
		t.Fatalf("other stderr: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofOtherExitIsAnError(t *testing.T) {
	inUse, err := lsofDirectoryState(nil, nil, 2, errors.New("lsof exit 2"), lsofTarget)
	if inUse || err == nil {
		t.Fatalf("exit 2: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofProcessLineIsInUse(t *testing.T) {
	inUse, err := lsofDirectoryState([]byte("p123\n"), []byte("warning"), 1, errors.New("lsof exit 1"), lsofTarget)
	if !inUse || err != nil {
		t.Fatalf("process line: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofProcessLineWithUnrelatedWarningIsInUse(t *testing.T) {
	stderr := []byte("lsof: WARNING: can't stat() smbfs file system /Volumes/share\n")
	inUse, err := lsofDirectoryState([]byte("p123\n"), stderr, 1, errors.New("lsof exit 1"), lsofTarget)
	if !inUse || err != nil {
		t.Fatalf("process line with warning: inUse=%v err=%v", inUse, err)
	}
}
