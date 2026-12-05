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
// Only the two known continuation sentences that follow that warning are ignored with it.
// A blank line or any other line ends the warning and is an error.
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
	raw := string(stderr)
	if raw == "" {
		return ""
	}
	lines := strings.Split(raw, "\n")
	end := len(lines)
	if strings.HasSuffix(raw, "\n") {
		end--
	}
	var kept []string
	sawBlank := false
	skipContinuation := false
	for _, line := range lines[:end] {
		if line == "" {
			if skipContinuation {
				skipContinuation = false
				sawBlank = true
				kept = append(kept, "")
			}
			continue
		}
		if lsofIgnorableWarning(line, target) {
			skipContinuation = true
			continue
		}
		if skipContinuation && lsofKnownContinuation(line) {
			continue
		}
		skipContinuation = false
		kept = append(kept, line)
	}
	text := strings.Join(kept, "\n")
	if text == "" && sawBlank {
		return "\n"
	}
	return text
}

func lsofKnownContinuation(line string) bool {
	text := strings.TrimSpace(line)
	if text == "Output information may be incomplete." {
		return true
	}
	const prefix = `assuming "dev=`
	const suffix = `" from mount table`
	rest, ok := strings.CutPrefix(text, prefix)
	if !ok || rest == "" {
		return false
	}
	hex, ok := strings.CutSuffix(rest, suffix)
	if !ok || hex == "" {
		return false
	}
	for _, r := range hex {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

func lsofIgnorableWarning(line, target string) bool {
	const prefix = "lsof: WARNING: can't stat()"
	body, ok := strings.CutPrefix(line, prefix)
	if !ok {
		return false
	}
	path, ok := lsofWarningPath(body)
	return ok && lsofPathsDisjoint(path, target)
}

// A typed warning is one filesystem token, the first " file system ", then the path.
// Those path bytes stay as they are. Leading or trailing whitespace, or any control
// or non-printable byte, stays a scan error.
// A bare warning is one absolute path and no blank. Any other text stays a scan error.
func lsofWarningPath(body string) (string, bool) {
	if body == "" || body[0] != ' ' {
		return "", false
	}
	rest := body[1:]
	const marker = " file system "
	if token, after, ok := lsofFirstToken(rest); ok && lsofFSType(token) && strings.HasPrefix(after, marker) {
		path := after[len(marker):]
		if !lsofTypedPath(path) {
			return "", false
		}
		return path, true
	}
	if !lsofBarePath(rest) {
		return "", false
	}
	return rest, true
}

func lsofTypedPath(path string) bool {
	if path == "" || path[0] == ' ' || path[len(path)-1] == ' ' || !filepath.IsAbs(path) {
		return false
	}
	return lsofPrintableASCII(path)
}

func lsofBarePath(path string) bool {
	if path == "" || strings.ContainsAny(path, " \t") || !filepath.IsAbs(path) {
		return false
	}
	return lsofPrintableASCII(path)
}

func lsofPrintableASCII(path string) bool {
	for i := 0; i < len(path); i++ {
		if path[i] < 0x20 || path[i] >= 0x7f {
			return false
		}
	}
	return true
}

func lsofFirstToken(s string) (token, after string, ok bool) {
	i := strings.IndexByte(s, ' ')
	if i <= 0 {
		return "", "", false
	}
	return s[:i], s[i:], true
}

func lsofFSType(token string) bool {
	if token == "" {
		return false
	}
	c := token[0]
	if (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') {
		return false
	}
	for i := 1; i < len(token); i++ {
		c = token[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.' || c == '_' || c == '+' || c == '-':
		default:
			return false
		}
	}
	return true
}

func lsofPathsDisjoint(path, target string) bool {
	if path == "" || target == "" || lsofNonASCII(path) || lsofNonASCII(target) {
		return false
	}
	path = filepath.Clean(path)
	target = filepath.Clean(target)
	if !filepath.IsAbs(path) || !filepath.IsAbs(target) {
		return false
	}
	path = strings.ToLower(path)
	target = strings.ToLower(target)
	if path == target || path == "/" || target == "/" {
		return false
	}
	sep := string(filepath.Separator)
	if strings.HasPrefix(target, path+sep) || strings.HasPrefix(path, target+sep) {
		return false
	}
	return true
}

func lsofNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return true
		}
	}
	return false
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
