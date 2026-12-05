package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	koinonBuildInfoPath     = "github.com/rwcii/koinon/cmd/koinon"
	koinonBuildInfoMainPath = "github.com/rwcii/koinon"
	dashboardUpdateNextStep = "koinon install --plan"
	localUpdateCacheTTL     = time.Minute
	maxCandidateBinaryBytes = 128 << 20
)

var pseudoVersionSuffix = regexp.MustCompile(`(?:^|-|\.)\d{14}-[0-9a-f]{12}(?:\+dirty)?$`)

// LocalUpdateNotice reports a recognized local koinon binary whose SHA-256 differs from the
// daemon's own executable recorded at startup (#782). It is derived strictly from read-only
// inspection of known local installation paths with no process execution and no network call.
type LocalUpdateNotice struct {
	Path           string `json:"path"`
	RunningVersion string `json:"running_version"`
	LocalVersion   string `json:"local_version,omitempty"`
	NextStep       string `json:"next_step"`
}

type selfBinaryIdentity struct {
	Path    string
	SHA256  []byte
	Version string
}

type localUpdateCache struct {
	mu         sync.Mutex
	checked    time.Time
	notice     *LocalUpdateNotice
	self       selfBinaryIdentity
	probe      func(context.Context) *LocalUpdateNotice
	candidates func() []string
}

// recordSelfBinaryIdentity captures the running daemon executable's path, SHA-256 digest,
// and compiled version at startup before serving (#782).
func recordSelfBinaryIdentity(version string) selfBinaryIdentity {
	id := selfBinaryIdentity{Version: version}
	exePath, err := os.Executable()
	if err == nil {
		id.Path = strings.TrimSuffix(exePath, " (deleted)")
	}
	readPath := exePath
	if runtime.GOOS == "linux" {
		readPath = "/proc/self/exe"
	}
	if readPath != "" {
		if sum, err := boundedSHA256(readPath); err == nil {
			id.SHA256 = sum
		}
	}
	return id
}

func (d *Daemon) localUpdateNotice(ctx context.Context) *LocalUpdateNotice {
	d.update.mu.Lock()
	defer d.update.mu.Unlock()
	if d.update.probe != nil {
		return d.update.probe(ctx)
	}
	if d.release == "" {
		return nil
	}
	now := d.store.now()
	if !d.update.checked.IsZero() && now.Sub(d.update.checked) < localUpdateCacheTTL {
		return d.update.notice
	}
	self := d.update.self
	if self.Version == "" {
		self.Version = d.release
	}
	var candidates []string
	if d.update.candidates != nil {
		candidates = d.update.candidates()
	} else {
		candidates = localBinaryCandidates(self.Path)
	}
	d.update.notice = detectLocalBinaryUpdate(self, candidates)
	d.update.checked = now
	return d.update.notice
}

// localBinaryCandidates returns known local installation paths for koinon without consulting
// PATH or executing any file (#782).
func localBinaryCandidates(selfPath string) []string {
	var raw []string
	if selfPath != "" {
		raw = append(raw, selfPath)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		raw = append(raw,
			filepath.Join(home, ".local", "share", "koinon", "go", "bin", "koinon"),
			filepath.Join(home, ".local", "bin", "koinon"),
		)
		if runtime.GOOS == "darwin" {
			raw = append(raw, filepath.Join(home, "Library", "Application Support", "koinon", "go", "bin", "koinon"))
		}
	}
	switch runtime.GOOS {
	case "darwin":
		raw = append(raw,
			"/opt/homebrew/opt/koinon/bin/koinon",
			"/opt/homebrew/bin/koinon",
			"/usr/local/opt/koinon/bin/koinon",
			"/usr/local/bin/koinon",
			"/Library/Application Support/koinon/go/bin/koinon",
		)
	case "linux":
		raw = append(raw,
			"/home/linuxbrew/.linuxbrew/opt/koinon/bin/koinon",
			"/home/linuxbrew/.linuxbrew/bin/koinon",
		)
	}
	seen := map[string]bool{}
	var out []string
	for _, p := range raw {
		if p == "" {
			continue
		}
		key := p
		if real, err := filepath.EvalSymlinks(p); err == nil && real != "" {
			key = real
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	return out
}

func detectLocalBinaryUpdate(self selfBinaryIdentity, candidates []string) *LocalUpdateNotice {
	if self.Version == "" || len(self.SHA256) == 0 {
		return nil
	}
	for _, candidate := range candidates {
		version, sum, ok := inspectAndHashKoinonBinary(candidate)
		if !ok || bytes.Equal(sum, self.SHA256) {
			continue
		}
		if !sameInstallPath(self.Path, candidate) && !isStrictlyHigherVersion(version, self.Version) {
			continue
		}
		return &LocalUpdateNotice{
			Path:           candidate,
			RunningVersion: self.Version,
			LocalVersion:   version,
			NextStep:       dashboardUpdateNextStep,
		}
	}
	return nil
}

func sameInstallPath(selfPath, candidate string) bool {
	if selfPath == "" || candidate == "" {
		return false
	}
	if filepath.Clean(selfPath) == filepath.Clean(candidate) {
		return true
	}
	selfReal, err1 := filepath.EvalSymlinks(selfPath)
	candReal, err2 := filepath.EvalSymlinks(candidate)
	return err1 == nil && err2 == nil && selfReal != "" && selfReal == candReal
}

type semver struct {
	core       [3]string
	prerelease []string
}

var releaseSemver = regexp.MustCompile(
	`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)` +
		`(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`,
)

func parseSemver(raw string) (semver, bool) {
	parts := releaseSemver.FindStringSubmatch(strings.TrimSpace(raw))
	if parts == nil {
		return semver{}, false
	}
	v := semver{core: [3]string{parts[1], parts[2], parts[3]}}
	if parts[4] != "" {
		v.prerelease = strings.Split(parts[4], ".")
		for _, id := range v.prerelease {
			if len(id) > 1 && id[0] == '0' && numericVersionIdentifier(id) {
				return semver{}, false
			}
		}
	}
	return v, true
}

func numericVersionIdentifier(id string) bool {
	return strings.Trim(id, "0123456789") == ""
}

// Equal-length decimal strings with no leading zeroes sort numerically as text.
func compareVersionNumbers(a, b string) int {
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

// CompareSemver compares two strict SemVer 2.0.0 version strings without integer overflow (#782, #936).
func CompareSemver(a, b string) (int, bool) {
	va, okA := parseSemver(a)
	vb, okB := parseSemver(b)
	if !okA || !okB {
		return 0, false
	}
	for i, part := range va.core {
		if cmp := compareVersionNumbers(part, vb.core[i]); cmp != 0 {
			return cmp, true
		}
	}
	if len(va.prerelease) == 0 || len(vb.prerelease) == 0 {
		return len(vb.prerelease) - len(va.prerelease), true
	}
	for i := 0; i < min(len(va.prerelease), len(vb.prerelease)); i++ {
		left, right := va.prerelease[i], vb.prerelease[i]
		if left == right {
			continue
		}
		leftNumeric, rightNumeric := numericVersionIdentifier(left), numericVersionIdentifier(right)
		switch {
		case leftNumeric && rightNumeric:
			return compareVersionNumbers(left, right), true
		case leftNumeric:
			return -1, true
		case rightNumeric:
			return 1, true
		default:
			return strings.Compare(left, right), true
		}
	}
	return len(va.prerelease) - len(vb.prerelease), true
}

func isStrictlyHigherVersion(candidate, running string) bool {
	cand := cleanBuildInfoVersion(candidate)
	run := cleanBuildInfoVersion(running)
	if cand == "" || run == "" {
		return false
	}
	cmp, ok := CompareSemver(cand, run)
	return ok && cmp > 0
}

// inspectAndHashKoinonBinary opens binary once with O_NONBLOCK, verifies via fstat that it
// is a regular file within maxCandidateBinaryBytes, and reads both Go build info and SHA-256
// from that single file descriptor so concurrent replacement cannot mix metadata and bytes
// and nonregular files (such as FIFOs) cannot block a dashboard read (#782).
func inspectAndHashKoinonBinary(binary string) (string, []byte, bool) {
	f, size, err := openRegularBounded(binary)
	if err != nil {
		return "", nil, false
	}
	defer f.Close()
	bi, err := buildinfo.Read(io.NewSectionReader(f, 0, size))
	if err != nil {
		return "", nil, false
	}
	if bi.Path != koinonBuildInfoPath || bi.Main.Path != koinonBuildInfoMainPath {
		return "", nil, false
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, size)); err != nil {
		return "", nil, false
	}
	version := cleanBuildInfoVersion(bi.Main.Version)
	for _, s := range bi.Settings {
		if s.Key == "-ldflags" {
			if v := cleanBuildInfoVersion(parseLdflagsVersion(s.Value)); v != "" {
				version = v
				break
			}
		}
	}
	return version, h.Sum(nil), true
}

func cleanBuildInfoVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || v == "(devel)" || strings.HasSuffix(v, "+dirty") || pseudoVersionSuffix.MatchString(v) {
		return ""
	}
	return v
}

func parseLdflagsVersion(ldflags string) string {
	fields := splitShellLike(ldflags)
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		var assign string
		switch {
		case f == "-X" && i+1 < len(fields):
			assign = fields[i+1]
			i++
		case strings.HasPrefix(f, "-X="):
			assign = strings.TrimPrefix(f, "-X=")
		default:
			continue
		}
		for _, prefix := range []string{"main.version=", koinonBuildInfoPath + ".version="} {
			if strings.HasPrefix(assign, prefix) {
				if v := strings.TrimSpace(strings.TrimPrefix(assign, prefix)); v != "" {
					return v
				}
			}
		}
	}
	return ""
}

func splitShellLike(s string) []string {
	var out []string
	var cur strings.Builder
	var quote byte
	inToken := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			} else if quote == '"' && c == '\\' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			inToken = true
		case ' ', '\t', '\n', '\r':
			if inToken {
				out = append(out, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteByte(c)
			inToken = true
		}
	}
	if inToken {
		out = append(out, cur.String())
	}
	return out
}

func boundedSHA256(path string) ([]byte, error) {
	f, size, err := openRegularBounded(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, size)); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

func openRegularBounded(path string) (*os.File, int64, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxCandidateBinaryBytes {
		f.Close()
		if err == nil {
			err = os.ErrInvalid
		}
		return nil, 0, err
	}
	return f, info.Size(), nil
}
