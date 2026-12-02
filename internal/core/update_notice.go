package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// LocalUpdateNotice reports a local koinon binary whose version or content differs from the
// running daemon (#782). It is derived strictly from read-only inspection of known local
// installation paths with no process execution and no network call.
type LocalUpdateNotice struct {
	RunningVersion string `json:"running_version"`
	LocalVersion   string `json:"local_version"`
	NextStep       string `json:"next_step"`
}

type localUpdateCache struct {
	mu            sync.Mutex
	checked       time.Time
	notice        *LocalUpdateNotice
	probe         func(context.Context) *LocalUpdateNotice
	planStep      func(ctx context.Context, candidate, candidateVersion string) string
	candidates    func() []string
	runningBinary string
}

const (
	localUpdateCacheTTL     = time.Minute
	maxCandidateBinaryBytes = 128 << 20
)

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
	running := d.update.runningBinary
	if running == "" {
		if exe, err := os.Executable(); err == nil {
			running = exe
		}
	}
	var candidates []string
	if d.update.candidates != nil {
		candidates = d.update.candidates()
	} else {
		candidates = localBinaryCandidates(running)
	}
	d.update.notice = detectLocalBinaryUpdate(ctx, d.release, running, candidates, d.update.planStep)
	d.update.checked = now
	return d.update.notice
}

// localBinaryCandidates returns known local installation paths for koinon without consulting
// PATH or executing any file (#782).
func localBinaryCandidates(runningBinary string) []string {
	var raw []string
	if runningBinary != "" {
		raw = append(raw, runningBinary)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		raw = append(raw,
			filepath.Join(home, ".local", "share", "koinon", "go", "bin", "koinon"),
			filepath.Join(home, ".local", "bin", "koinon"),
		)
	}
	switch runtime.GOOS {
	case "darwin":
		raw = append(raw,
			"/opt/homebrew/opt/koinon/bin/koinon",
			"/opt/homebrew/bin/koinon",
			"/usr/local/opt/koinon/bin/koinon",
			"/usr/local/bin/koinon",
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

func detectLocalBinaryUpdate(ctx context.Context, runningVersion, runningBinary string, candidates []string, planStep func(ctx context.Context, candidate, candidateVersion string) string) *LocalUpdateNotice {
	if runningVersion == "" {
		return nil
	}
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxCandidateBinaryBytes {
			continue
		}
		if v, ok := readBuildInfoVersion(candidate); ok && v != "" {
			if v != runningVersion {
				return &LocalUpdateNotice{
					RunningVersion: runningVersion,
					LocalVersion:   v,
					NextStep:       resolveUpdateStep(ctx, planStep, candidate, v),
				}
			}
			continue
		}
		if runningBinary == "" {
			continue
		}
		same, err := sameBinaryContent(candidate, runningBinary)
		if err == nil && !same {
			return &LocalUpdateNotice{
				RunningVersion: runningVersion,
				LocalVersion:   "differs",
				NextStep:       resolveUpdateStep(ctx, planStep, candidate, ""),
			}
		}
	}
	return nil
}

func resolveUpdateStep(ctx context.Context, planStep func(ctx context.Context, candidate, candidateVersion string) string, candidate, candidateVersion string) string {
	if planStep != nil {
		if step := strings.TrimSpace(planStep(ctx, candidate, candidateVersion)); step != "" {
			return step
		}
	}
	return "koinon install --plan"
}

// readBuildInfoVersion reads Go build info from binary without executing it, bounded by
// maxCandidateBinaryBytes, and extracts the release version from -ldflags (-X main.version=...)
// or module version metadata.
func readBuildInfoVersion(binary string) (string, bool) {
	f, size, err := openRegularBounded(binary)
	if err != nil {
		return "", false
	}
	defer f.Close()
	bi, err := buildinfo.Read(io.NewSectionReader(f, 0, size))
	if err != nil {
		return "", false
	}
	for _, s := range bi.Settings {
		if s.Key == "-ldflags" {
			if v := parseLdflagsVersion(s.Value); v != "" {
				return v, true
			}
		}
	}
	if bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version, true
	}
	return "", false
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
		for _, prefix := range []string{"main.version=", "github.com/rwcii/koinon/cmd/koinon.version="} {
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

func sameBinaryContent(a, b string) (bool, error) {
	da, err := boundedSHA256(a)
	if err != nil {
		return false, err
	}
	db, err := boundedSHA256(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(da, db), nil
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
	f, err := os.Open(path)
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
