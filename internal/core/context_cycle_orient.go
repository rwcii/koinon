package core

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/rwcii/koinon/internal/library"
)

// Pickup orientation (#923): return a session's canonical handoff directory, bounded
// progress note, target handoff snapshot, today's handoff count, managed-cycle guide, and
// active cycle summary in one read-only call, so managed pickup needs no compound shell
// commands and always uses family[-role] rather than a peer name or participant address.

const (
	orientProgressMaxBytes = 4096
	orientHandoffMaxBytes  = 6144
)

var orientAgentPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// OrientFile is one bounded file read in a pickup orientation reply (#923).
type OrientFile struct {
	File      string `json:"file,omitempty"`
	Path      string `json:"path,omitempty"`
	Bytes     int64  `json:"bytes"`
	Status    string `json:"status"` // "ok", "missing", "oversized", "unreadable"
	Truncated bool   `json:"truncated,omitempty"`
	Content   string `json:"content,omitempty"`
}

// CycleOrientResult is the read-only pickup orientation reply (#923).
type CycleOrientResult struct {
	AgentDirName      string     `json:"agent_dir_name"`
	HandoffDir        string     `json:"handoff_dir"`
	ProgressNote      OrientFile `json:"progress_note"`
	Handoff           OrientFile `json:"handoff"`
	TodayHandoffCount int        `json:"today_handoff_count"`
	ManagedCycleGuide string     `json:"managed_cycle_guide,omitempty"`
	Cycle             *CycleView `json:"cycle,omitempty"`
	// Rules repeats the board rule and the no-idle rule after each context cycle (#957).
	Rules string `json:"rules"`
}

// orientRules is the text that the pickup output repeats (PDR 005, Decision 5).
const orientRules = "Put each question or request for the maintainer on the decision board with decision_create at once, then continue the work that does not wait. " +
	"With no assigned work, do not wait: read work_list, decision_pending and the open issues, then take the next item or tell your lead."

// ContextCycleOrient returns the caller's pickup orientation without changing any inbox,
// memory, decision, or work cursor (#923). It reuses handoffDirectory() and cycleAgent() so
// the directory always matches the canonical handoff writer.
func (s *Store) ContextCycleOrient(ctx context.Context, caller Key, agentOverride, fileOverride, guideText string) (CycleOrientResult, error) {
	if agentOverride != "" && !orientAgentPattern.MatchString(agentOverride) {
		return CycleOrientResult{}, ErrInvalid
	}
	if fileOverride != "" && !validArtifactName(fileOverride) {
		return CycleOrientResult{}, ErrInvalid
	}
	var repository, directory, role string
	err := s.db.QueryRowContext(ctx, `SELECT repository,directory,role FROM sessions WHERE family=? AND id=? AND retired_at=0 AND expires_at>?`,
		caller.Family, caller.ID, s.now().UnixMilli()).Scan(&repository, &directory, &role)
	if errors.Is(err, sql.ErrNoRows) {
		return CycleOrientResult{}, ErrCallerInactive
	}
	if err != nil {
		return CycleOrientResult{}, err
	}
	agent := cycleAgent(caller.Family, role)
	if agentOverride != "" {
		agent = agentOverride
	}
	main := directory
	if repository != "" {
		checkout, err := mainCheckout(ctx, directory, repository)
		if err != nil {
			return CycleOrientResult{}, Refusal{"handoff_dir_unavailable", "no main checkout for this session's repository"}
		}
		main = checkout
	} else if !filepath.IsAbs(directory) || filepath.Clean(directory) != directory {
		return CycleOrientResult{}, Refusal{"handoff_dir_unavailable", "no absolute registered directory for this session"}
	}
	catalog, err := s.libraryCatalog()
	if err != nil {
		return CycleOrientResult{}, Refusal{"handoff_dir_unavailable", "the catalog is unavailable"}
	}
	facts, err := library.OpenReadRoot(main)
	if err != nil {
		return CycleOrientResult{}, Refusal{"handoff_dir_unavailable", "the checkout directory is not readable"}
	}
	relDir, err := handoffDirectory(facts, catalog, agent)
	facts.Close()
	if err != nil {
		return CycleOrientResult{}, Refusal{"handoff_dir_unavailable", err.Error()}
	}
	root, err := os.OpenRoot(main)
	if err != nil {
		return CycleOrientResult{}, Refusal{"handoff_dir_unavailable", "the checkout directory is not readable"}
	}
	defer root.Close()

	cycle, err := s.ContextCycleStatus(ctx, caller)
	if err != nil && !errors.Is(err, ErrCycleNotFound) {
		return CycleOrientResult{}, err
	}

	fullDir := filepath.Join(main, relDir)
	res := CycleOrientResult{
		AgentDirName:      agent,
		HandoffDir:        fullDir,
		ManagedCycleGuide: guideText,
		Rules:             orientRules,
		Cycle:             cycle,
		ProgressNote:      OrientFile{File: "progress.md", Path: filepath.Join(fullDir, "progress.md"), Status: "missing"},
		Handoff:           OrientFile{Status: "missing"},
	}

	// Verify the handoff directory exists as a real directory inside the root (no symlink escape).
	dirOK := true
	for _, d := range parentDirectories(relDir) {
		info, statErr := root.Lstat(d)
		if statErr != nil || !info.IsDir() {
			dirOK = false
			break
		}
	}
	if !dirOK {
		return res, nil
	}

	// Scan timestamped handoff files for today's count and newest file.
	// The listing uses the opened directory inside the checkout root, so a
	// symlink swapped in after the parent checks cannot name another tree.
	todayPrefix := s.now().UTC().Format("2006-01-02-")
	var handoffs []string
	if entries, err := orientDirEntries(root, relDir); err == nil {
		for _, e := range entries {
			if e.IsDir() || !handoffName.MatchString(e.Name()) {
				continue
			}
			handoffs = append(handoffs, e.Name())
			if strings.HasPrefix(e.Name(), todayPrefix) {
				res.TodayHandoffCount++
			}
		}
		sort.Strings(handoffs)
	}

	// Read progress.md (<= 4096 bytes; larger is reported as oversized).
	res.ProgressNote = readOrientFile(root, fullDir, relDir, "progress.md", orientProgressMaxBytes, false)

	// Select target handoff: explicit override, else active cycle artifact in
	// reset_verified/waiting_pickup, else newest timestamped file.
	target := fileOverride
	if target == "" && cycle != nil && (cycle.State == cycleResetVerified || cycle.State == cycleWaitingPickup) && validArtifactName(cycle.Artifact) {
		target = cycle.Artifact
	}
	if target == "" && len(handoffs) > 0 {
		target = handoffs[len(handoffs)-1]
	}
	if target != "" {
		res.Handoff = readOrientFile(root, fullDir, relDir, target, orientHandoffMaxBytes, true)
	}
	return res, nil
}

func readOrientFile(root *os.Root, fullDir, relDir, name string, maxBytes int64, allowTruncate bool) OrientFile {
	out := OrientFile{File: name, Path: filepath.Join(fullDir, name)}
	rel := filepath.Join(relDir, name)
	info, err := root.Lstat(rel)
	if errors.Is(err, os.ErrNotExist) {
		out.Status = "missing"
		return out
	}
	if err != nil || !info.Mode().IsRegular() {
		out.Status = "unreadable"
		return out
	}
	out.Bytes = info.Size()
	if !allowTruncate && info.Size() > maxBytes {
		out.Status = "oversized"
		return out
	}
	// A nonblocking open refuses a FIFO swapped in after Lstat, and the
	// opened descriptor must still be the same regular file.
	f, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		out.Status = "unreadable"
		return out
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		out.Status = "unreadable"
		return out
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		out.Status = "unreadable"
		return out
	}
	if int64(len(data)) > maxBytes {
		if !allowTruncate {
			out.Status = "oversized"
			return out
		}
		cut := int(maxBytes)
		for cut > 0 && !utf8.RuneStart(data[cut]) {
			cut--
		}
		out.Status = "ok"
		out.Truncated = true
		out.Content = string(data[:cut])
		return out
	}
	out.Status = "ok"
	out.Content = string(data)
	return out
}

// orientDirEntries lists relDir through the checkout root. A nonblocking
// open refuses a FIFO swapped in after the parent checks, and the names
// come from that opened directory rather than a path walked later.
func orientDirEntries(root *os.Root, relDir string) ([]os.DirEntry, error) {
	d, err := root.OpenFile(relDir, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	info, err := d.Stat()
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("handoff path is not a directory")
	}
	return d.ReadDir(-1)
}
