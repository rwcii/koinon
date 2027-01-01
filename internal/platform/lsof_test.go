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

const (
	lsofIncomplete = "      Output information may be incomplete."
	lsofAssuming   = "      assuming \"dev=31000004\" from mount table"
)

func TestLsofIgnoredWarningDropsRealContinuationLines(t *testing.T) {
	stderr := "lsof: WARNING: can't stat() smbfs file system /Volumes/share\n" +
		lsofIncomplete + "\n" +
		lsofAssuming + "\n"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err != nil {
		t.Fatalf("ignored multiline warning: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofTabContinuationOfIgnoredWarningIsDropped(t *testing.T) {
	stderr := "lsof: WARNING: can't stat() smbfs file system /Volumes/share\n" +
		"\tassuming \"dev=1\" from mount table\n"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err != nil {
		t.Fatalf("tab continuation: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofUnknownIndentedLineAfterIgnoredWarningIsKept(t *testing.T) {
	const unknown = "      assuming \"dev=nope\" from mount table"
	stderr := "lsof: WARNING: can't stat() smbfs file system /Volumes/share\n" + unknown + "\n"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err == nil || !strings.Contains(err.Error(), "dev=nope") {
		t.Fatalf("unknown indented diagnostic: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofBlankLineThenKnownContinuationIsKept(t *testing.T) {
	stderr := "lsof: WARNING: can't stat() smbfs file system /Volumes/share\n\n" + lsofIncomplete + "\n"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("continuation after blank: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofBlankLineAfterIgnoredWarningIsAnError(t *testing.T) {
	stderr := "lsof: WARNING: can't stat() smbfs file system /Volumes/share\n\n"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err == nil {
		t.Fatalf("blank line after warning: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofInexactContinuationIsKept(t *testing.T) {
	stderr := "lsof: WARNING: can't stat() smbfs file system /Volumes/share\n" +
		"      Output information may be incomplete\n"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("inexact continuation: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofKeptWarningKeepsContinuationLines(t *testing.T) {
	stderr := "lsof: WARNING: can't stat() smbfs file system " + lsofTarget + "/nested\n" +
		lsofIncomplete + "\n" +
		lsofAssuming + "\n"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err == nil ||
		!strings.Contains(err.Error(), lsofTarget+"/nested") ||
		!strings.Contains(err.Error(), "incomplete") ||
		!strings.Contains(err.Error(), "dev=31000004") {
		t.Fatalf("kept multiline warning: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofContinuationWithoutWarningIsAnError(t *testing.T) {
	stderr := lsofIncomplete + "\n" + lsofAssuming + "\n"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err == nil ||
		!strings.Contains(err.Error(), "incomplete") ||
		!strings.Contains(err.Error(), "dev=31000004") {
		t.Fatalf("bare continuation: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofIndentedLineAfterOtherErrorIsKept(t *testing.T) {
	stderr := "lsof: ERROR: something broke\n" + lsofIncomplete + "\n"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err == nil ||
		!strings.Contains(err.Error(), "something broke") ||
		!strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("indented line after other error: inUse=%v err=%v", inUse, err)
	}
}

func TestLsofMixedIgnoredAndKeptWarnings(t *testing.T) {
	stderr := "lsof: WARNING: can't stat() smbfs file system /Volumes/share\n" +
		lsofIncomplete + "\n" +
		lsofAssuming + "\n" +
		"lsof: WARNING: can't stat() smbfs file system " + lsofTarget + "\n" +
		lsofIncomplete + "\n"
	inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, errors.New("lsof exit 1"), lsofTarget)
	if inUse || err == nil {
		t.Fatalf("mixed: inUse=%v err=%v", inUse, err)
	}
	if strings.Contains(err.Error(), "/Volumes/share") || strings.Contains(err.Error(), "dev=31000004") {
		t.Fatalf("ignored warning leaked: %v", err)
	}
	if !strings.Contains(err.Error(), lsofTarget) || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("kept warning missing: %v", err)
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

func TestLsofWhitespaceEdgedPathsStayErrors(t *testing.T) {
	cases := []struct {
		name   string
		stderr string
		target string
		ignore bool
		kept   string
	}{
		{
			name:   "trailing space on the mount name",
			stderr: "lsof: WARNING: can't stat() smbfs file system /Volumes/team \n",
			target: "/Volumes/team /checkouts/review",
			kept:   "/Volumes/team ",
		},
		{
			name:   "leading space on the path",
			stderr: "lsof: WARNING: can't stat() smbfs file system  /Volumes/share\n",
			target: lsofTarget,
			kept:   "file system  /Volumes/share",
		},
		{
			name:   "trailing tab on the path",
			stderr: "lsof: WARNING: can't stat() smbfs file system /Volumes/share\t\n",
			target: lsofTarget,
			kept:   "/Volumes/share\t",
		},
		{
			name:   "sibling volume still ignored",
			stderr: "lsof: WARNING: can't stat() smbfs file system /Volumes/team-backup\n",
			target: "/Volumes/team/checkouts/review",
			ignore: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inUse, err := lsofDirectoryState(nil, []byte(tc.stderr), 1, errors.New("lsof exit 1"), tc.target)
			if inUse {
				t.Fatalf("inUse=%v err=%v", inUse, err)
			}
			if tc.ignore {
				if err != nil {
					t.Fatalf("err=%v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.kept) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestLsofAmbiguousPathsAndCaseVariants(t *testing.T) {
	const typed = "lsof: WARNING: can't stat() smbfs file system /Volumes/team file system /archive"
	const checkout = "/Volumes/team file system /archive/checkouts/review"
	cases := []struct {
		name   string
		stderr string
		target string
		ignore bool
		kept   string
	}{
		{
			name:   "embedded marker stays the mount path",
			stderr: typed,
			target: checkout,
			kept:   "/Volumes/team file system /archive",
		},
		{
			name:   "bare path containing the marker",
			stderr: "lsof: WARNING: can't stat() /Volumes/team file system /archive",
			target: checkout,
			kept:   "/Volumes/team file system /archive",
		},
		{
			name:   "absolute token is not a filesystem type",
			stderr: "lsof: WARNING: can't stat() /Volumes/share file system /secret",
			target: "/tmp/unrelated",
			kept:   "/Volumes/share file system /secret",
		},
		{
			name:   "marker not immediately after one token",
			stderr: "lsof: WARNING: can't stat() smbfs  file system /Volumes/share",
			target: lsofTarget,
			kept:   "smbfs  file system /Volumes/share",
		},
		{
			name:   "case-variant ancestor",
			stderr: "lsof: WARNING: can't stat() smbfs file system /Volumes/Team",
			target: "/Volumes/team/checkouts/review",
			kept:   "/Volumes/Team",
		},
		{
			name:   "case-variant same path",
			stderr: "lsof: WARNING: can't stat() smbfs file system /Volumes/Team/Checkouts/Review",
			target: "/volumes/team/checkouts/review",
			kept:   "/Volumes/Team/Checkouts/Review",
		},
		{
			name:   "case-variant descendant",
			stderr: "lsof: WARNING: can't stat() smbfs file system /Volumes/Team/Checkouts/Review/nested",
			target: "/volumes/team/checkouts/review",
			kept:   "/Volumes/Team/Checkouts/Review/nested",
		},
		{
			name:   "non-ascii warning path",
			stderr: "lsof: WARNING: can't stat() smbfs file system /Volumes/caf\u00e9",
			target: lsofTarget,
			kept:   "/Volumes/caf\u00e9",
		},
		{
			name:   "non-ascii checkout",
			stderr: "lsof: WARNING: can't stat() smbfs file system /Volumes/share",
			target: "/tmp/caf\u00e9",
			kept:   "/Volumes/share",
		},
		{
			name:   "relative path",
			stderr: "lsof: WARNING: can't stat() smbfs file system Volumes/share",
			target: lsofTarget,
			kept:   "Volumes/share",
		},
		{
			name:   "dotdot still names the ancestor",
			stderr: "lsof: WARNING: can't stat() smbfs file system /Volumes/team/nested/..",
			target: "/Volumes/team/checkouts/review",
			kept:   "/Volumes/team/nested/..",
		},
		{
			name:   "root warning",
			stderr: "lsof: WARNING: can't stat() /",
			target: lsofTarget,
			kept:   "can't stat() /",
		},
		{
			name:   "case-variant disjoint sibling",
			stderr: "lsof: WARNING: can't stat() smbfs file system /VOLUMES/SHARE",
			target: "/Volumes/team/checkouts/review",
			ignore: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inUse, err := lsofDirectoryState(nil, []byte(tc.stderr), 1, errors.New("lsof exit 1"), tc.target)
			if inUse {
				t.Fatalf("inUse=%v err=%v", inUse, err)
			}
			if tc.ignore {
				if err != nil {
					t.Fatalf("err=%v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.kept) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestLsofBlankStderrIsScanError(t *testing.T) {
	for _, stderr := range []string{"\n", "\n\n"} {
		runErr := errors.New("lsof exit 1")
		inUse, err := lsofDirectoryState(nil, []byte(stderr), 1, runErr, lsofTarget)
		if inUse || !errors.Is(err, runErr) {
			t.Errorf("stderr %q: inUse=%v err=%v", stderr, inUse, err)
		}
	}
}
