package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The Claude Code cycle adapter (#196, chunk 03). It acts only through the session's own tmux
// pane, after proving that the pane still holds the pinned host, and reads the host's own
// Claude Code registry record for its version, its idle state and its native epoch. The facts
// it relies on are recorded in the chunk's native evidence (Claude Code 2.1.296 on Linux).

// claudeCycleVersion is the adapter's version, stored with each cycle.
const claudeCycleVersion = "claude-tmux-1"

// claudeEvidencedPlatforms are the operating systems with native evidence
// (docs/sprints/2026-10-12-context-handoff/native-evidence.md).
var claudeEvidencedPlatforms = map[string]bool{"linux": true, "darwin": true}

// claudeRegistryMax bounds a registry record read.
const claudeRegistryMax = 64 << 10

// claudeInputMark starts Claude Code's input line: the prompt mark and a no-break space.
// Transcript lines use an ordinary space.
const claudeInputMark = "❯ "

// claudeKeyWait bounds the read-back after each key.
var claudeKeyWait = 3 * time.Second

// claudeEscapeSettle separates Escape from the next key: an escape byte followed at once by
// another key reaches Claude Code as one Alt combination, and Alt+Enter does not submit (native
// evidence, #196 chunk 03).
var claudeEscapeSettle = 400 * time.Millisecond

// Fixed reasons of an input step that did not complete; the cycle records them.
var (
	errClaudeTyped     = errors.New("typed_not_read_back")
	errClaudeEscape    = errors.New("escape_changed_input")
	errClaudeSubmit    = errors.New("submit_not_read_back")
	errClaudeErase     = errors.New("erase_not_read_back")
	errClaudeUnproven  = errors.New("pane_unproven")
	errClaudeMenuEntry = errors.New("pickup_entry_not_listed")
)

type claudeCycle struct{}

func (claudeCycle) Version() string { return claudeCycleVersion }

// claudeRecord is the part of a Claude Code registry record that the adapter reads.
type claudeRecord struct {
	PID        int    `json:"pid"`
	SessionID  string `json:"sessionId"`
	ProcStart  string `json:"procStart"`
	Version    string `json:"version"`
	Status     string `json:"status"`
	Entrypoint string `json:"entrypoint"`
}

// claudeConfigRoot is the host's Claude Code configuration directory: its CLAUDE_CONFIG_DIR,
// else ~/.claude in its HOME.
func claudeConfigRoot(t CycleTarget) (string, error) {
	if dir, err := t.tools.processEnvironment(int(t.HostPID), "CLAUDE_CONFIG_DIR"); err != nil {
		return "", err
	} else if dir != "" {
		return dir, nil
	}
	home, err := t.tools.processEnvironment(int(t.HostPID), "HOME")
	if err != nil || home == "" {
		return "", errors.New("host home unknown")
	}
	return ClaudeConfigRoot("", home), nil
}

// readClaudeRecord reads the registry record of the pinned host. It must name the host's
// PID, its process start (when the record has one) and the interactive CLI.
func readClaudeRecord(t CycleTarget) (claudeRecord, error) {
	root, err := claudeConfigRoot(t)
	if err != nil {
		return claudeRecord{}, err
	}
	data, err := readBounded(filepath.Join(root, "sessions", strconv.FormatInt(t.HostPID, 10)+".json"), claudeRegistryMax)
	if err != nil {
		return claudeRecord{}, err
	}
	var r claudeRecord
	if err := json.Unmarshal(data, &r); err != nil {
		return claudeRecord{}, err
	}
	if int64(r.PID) != t.HostPID || r.Entrypoint != "cli" || r.ProcStart != "" && !claudeSameStart(runtime.GOOS, r.ProcStart, t.HostStart) {
		return claudeRecord{}, errors.New("registry record of another process")
	}
	return r, nil
}

// claudeSameStart reports whether a registry record's procStart names the process start
// that Koinon read. On Linux both are field 22 of /proc/<pid>/stat. On macOS Claude Code
// writes `LC_ALL=C TZ=UTC ps -o lstart=` (the C locale's %c, whole seconds) and Koinon reads
// p_starttime in microseconds.
func claudeSameStart(goos, recorded string, start int64) bool {
	if goos != "darwin" {
		return recorded == strconv.FormatInt(start, 10)
	}
	at, err := time.Parse("Mon Jan 2 15:04:05 2006", strings.Join(strings.Fields(recorded), " "))
	return err == nil && start >= 0 && at.Unix() == start/1_000_000
}

// readBounded reads a regular file of at most limit bytes. The open does not block, so a
// FIFO in its place is refused by the check that follows.
func readBounded(path string, limit int64) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("not a bounded regular file")
	}
	return io.ReadAll(io.LimitReader(f, limit+1))
}

// Probe decides whether the session's cycle can run. Its pickup entry is the koinon-pickup
// skill under the host's configuration root, which must be the binary's skill byte for byte
// (#406); project skills and other personal skills are not read.
func (claudeCycle) Probe(ctx context.Context, t CycleTarget) CycleProbe {
	if !claudeEvidencedPlatforms[runtime.GOOS] {
		return CycleProbe{Reason: "platform_unverified"}
	}
	// The host must have its own registry record; its version is not checked (PDR 006, Decision 5).
	if _, err := readClaudeRecord(t); err != nil {
		return CycleProbe{Reason: "native_registry_unavailable"}
	}
	if err := provePane(ctx, t.tools, t.HostPID, t.HostStart, t.Socket, t.Pane); err != nil {
		return CycleProbe{Reason: tmuxReason(err, "pane_unproven")}
	}
	root, err := claudeConfigRoot(t)
	if err != nil {
		return CycleProbe{Reason: "pickup_entry_unverified"}
	}
	path := ClaudePickupSkillPath(root)
	if reason := pickupSkillReason(path, t.Pickup.Content); reason != "" {
		return CycleProbe{Reason: reason, Step: pickupSkillStep(path)}
	}
	return CycleProbe{Entry: PickupSkillName}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// claudeScreen is one read of the pane: its plain lines and the input line's state.
type claudeScreen struct {
	lines []string
	// input is the visible, not dim text of the input line; found reports an input line.
	input string
	found bool
	// dialog is the code of a recognized dialog, "native_dialog" for another one, or "".
	dialog string
	// agents reports a running background subagent's row (◯) in the agent panel below the input
	// line. turn reports a turn in progress: the spinner line above the input box, a glyph, a
	// word with an ellipsis and its elapsed time ("✢ Working… (26s · ↓ 427 tokens)"), or the
	// "esc to interrupt" hint below it, which a turn does not always show (Claude Code 2.1.311
	// and 2.1.312, #533). The line of a turn that waits only for background agents ("✻ Waiting
	// for 1 background agent to finish") has no elapsed time.
	agents, turn bool
}

// readClaude captures the pane with attributes. Dim text in the input line is a placeholder
// or a suggestion, never typed input.
func readClaude(ctx context.Context, t CycleTarget) (claudeScreen, error) {
	out, err := t.tools.tmux(ctx, t.Socket, "capture-pane", "-p", "-e", "-t", t.Pane)
	if err != nil {
		return claudeScreen{}, err
	}
	return parseClaudeScreen(out), nil
}

func parseClaudeScreen(out string) claudeScreen {
	var screen claudeScreen
	raw := strings.Split(strings.TrimRight(out, "\n"), "\n")
	for _, line := range raw {
		screen.lines = append(screen.lines, stripSGR(line))
	}
	for i := len(raw) - 1; i >= 0; i-- {
		if idx := strings.Index(raw[i], claudeInputMark); idx >= 0 {
			screen.input, screen.found = strings.TrimSpace(visibleText(raw[i][idx+len(claudeInputMark):])), true
			for _, below := range screen.lines[i+1:] {
				screen.agents = screen.agents || strings.HasPrefix(strings.TrimSpace(below), "◯ ")
				screen.turn = screen.turn || strings.Contains(below, "esc to interrupt")
			}
			// The spinner is among the last text lines above the box's upper rule; a tip line
			// ("⎿  Tip: …") can follow it.
			for j, seen := i-1, 0; j >= 0 && seen < 3; j-- {
				above := strings.TrimSpace(screen.lines[j])
				if above == "" || strings.Trim(above, "─") == "" {
					continue
				}
				seen++
				screen.turn = screen.turn || claudeSpinner.MatchString(above)
			}
			break
		}
	}
	plain := strings.Join(screen.lines, "\n")
	if !screen.found && (strings.Contains(plain, "Enter to confirm") || dialogOf(screen).Digest != "") {
		screen.dialog = "native_dialog"
	}
	return screen
}

// visibleText returns the text of a captured line that is not drawn dim.
func visibleText(line string) string {
	var out strings.Builder
	dim := false
	for i := 0; i < len(line); {
		if line[i] == 0x1b && i+1 < len(line) && line[i+1] == '[' {
			end := strings.IndexByte(line[i:], 'm')
			if end < 0 {
				break
			}
			dim = sgrDim(line[i+2:i+end], dim)
			i += end + 1
			continue
		}
		if !dim {
			out.WriteByte(line[i])
		}
		i++
	}
	return out.String()
}

func stripSGR(line string) string {
	var out strings.Builder
	for i := 0; i < len(line); {
		if line[i] == 0x1b && i+1 < len(line) && line[i+1] == '[' {
			if end := strings.IndexByte(line[i:], 'm'); end >= 0 {
				i += end + 1
				continue
			}
		}
		out.WriteByte(line[i])
		i++
	}
	return out.String()
}

// Inspect reports whether the pane is ready for input: the host is at its prompt in its
// registry record and the input line is empty. A pane in copy mode is returned to its prompt
// first.
func (claudeCycle) Inspect(ctx context.Context, t CycleTarget, fence CycleFence) (PaneState, error) {
	if err := provePane(ctx, t.tools, t.HostPID, t.HostStart, t.Socket, t.Pane); err != nil {
		return PaneState{}, proofError(err, errClaudeUnproven)
	}
	if mode, err := t.tools.tmux(ctx, t.Socket, "display-message", "-p", "-t", t.Pane, "#{pane_in_mode}"); err != nil {
		return PaneState{}, err
	} else if strings.TrimSpace(mode) == "1" {
		if err := fence(ctx); err != nil {
			return PaneState{}, err
		}
		if _, err := t.tools.tmux(ctx, t.Socket, "send-keys", "-t", t.Pane, "-X", "cancel"); err != nil {
			return PaneState{}, err
		}
	}
	screen, err := readClaude(ctx, t)
	if err != nil {
		return PaneState{}, err
	}
	if screen.dialog != "" {
		return PaneState{Prompt: screen.dialog}, nil
	}
	record, err := readClaudeRecord(t)
	if err != nil {
		return PaneState{}, err
	}
	pane := claudePaneState(record.Status, screen)
	if pane.Idle && record.Status == "busy" {
		// Only a background subagent that its records show running keeps a session at its
		// prompt busy (#533).
		switch running, err := claudeRunningSubagents(t, 0); {
		case err != nil:
			return PaneState{Seen: subagentsUnread}, nil
		case running == 0:
			return PaneState{Seen: "status_busy"}, nil
		}
	}
	if pane.Idle && t.ReadyAt > 0 {
		root, err := claudeConfigRoot(t)
		if err != nil {
			return PaneState{}, err
		}
		switch since, err := claudeSubagentsSince(root, record.SessionID, t.ReadyAt); {
		case err != nil:
			return PaneState{Seen: subagentsUnread}, nil
		case since:
			return PaneState{Seen: subagentAfterReady}, nil
		}
		// A conversation turn after the ready report, such as the maintainer's message and
		// its answer, is not in the handoff (#592).
		switch turn, err := claudeTurnSince(root, record.SessionID, t.ReadyAt); {
		case err != nil:
			return PaneState{Seen: transcriptUnread}, nil
		case turn:
			return PaneState{Seen: turnAfterReady}, nil
		}
	}
	return pane, nil
}

// turnAfterReady is the Seen code of a session that had a conversation turn after its ready
// report: a prompt, a delivered message or a task notification, whose exchange the handoff
// does not hold (#592).
const turnAfterReady = "turn_after_ready"

// transcriptUnread is the Seen code of a session whose conversation record could not be read
// back to its ready report: a turn after the report cannot be ruled out, so the pane is not
// ready for the clear (#592).
const transcriptUnread = "transcript_unread"

// errTurnAfterReady refuses the clear before its Enter: the session had a conversation turn
// after its ready report, and nothing of the clear stays in the input line (#592).
var errTurnAfterReady = errors.New(turnAfterReady)

// claudeQuiet reports whether the session has had no conversation turn since its ready
// report, read from its transcript now; an unread transcript is not quiet (#592).
func claudeQuiet(t CycleTarget) bool {
	if t.ReadyAt == 0 {
		return true
	}
	root, err := claudeConfigRoot(t)
	if err != nil {
		return false
	}
	record, err := readClaudeRecord(t)
	if err != nil {
		return false
	}
	turn, err := claudeTurnSince(root, record.SessionID, t.ReadyAt)
	return err == nil && !turn
}

// claudeTurnSince reports whether the session's transcript, projects/PROJECT/SESSION.jsonl in
// the configuration root, holds a user record after at (Unix milliseconds) that is not only
// tool results: a prompt, a delivered message or a task notification (#592). The session's
// own reply and the ready report's tool result do not count. No transcript, or more than one,
// is an error.
func claudeTurnSince(root, session string, at int64) (bool, error) {
	if !claudeTranscriptID.MatchString(session) {
		return false, errors.New("session ID unknown")
	}
	projects, err := boundedEntries(filepath.Join(root, "projects"))
	if err != nil {
		return false, err
	}
	path := ""
	for _, project := range projects {
		if !project.IsDir() {
			continue
		}
		candidate := filepath.Join(root, "projects", project.Name(), session+".jsonl")
		if _, err := os.Lstat(candidate); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return false, err
		}
		if path != "" {
			return false, errors.New("transcript ambiguous")
		}
		path = candidate
	}
	if path == "" {
		return false, errors.New("transcript not found")
	}
	return recordTurnSince(path, at, claudeTurnRecord)
}

// claudeTurnRecord reads one transcript record (#592): its time, whether it has one, whether
// it starts a turn, and whether it could be read. A user record starts a turn unless its
// content is a proven array of tool results only, such as the ready report's own result; a
// string, mixed blocks, or missing or unknown content count. Only the type, the time and the
// block types are read, never the text.
func claudeTurnRecord(line []byte) (when int64, timed, starts, ok bool) {
	var r struct {
		Type      string `json:"type"`
		Timestamp string `json:"timestamp"`
		Message   *struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &r) != nil {
		return 0, false, false, false
	}
	if at, err := time.Parse(time.RFC3339Nano, r.Timestamp); err == nil {
		when, timed = at.UnixMilli(), true
	}
	if r.Type != "user" {
		return when, timed, false, true
	}
	var blocks []struct {
		Type string `json:"type"`
	}
	if r.Message == nil || json.Unmarshal(r.Message.Content, &blocks) != nil || len(blocks) == 0 {
		return when, timed, true, true
	}
	for _, b := range blocks {
		if b.Type != "tool_result" {
			return when, timed, true, true
		}
	}
	return when, timed, false, true
}

// The window of a session record that recordTurnSince reads: it starts at the end and doubles
// until it holds a complete record at or before the ready report.
const (
	recordTailMin = 1 << 20
	recordTailMax = 16 << 20
)

// errRecordWindow is a session record whose end does not reach back to the ready report.
var errRecordWindow = errors.New("session record does not reach the ready report")

// recordTurnSince reads the end of a session record file (JSON lines, appended in order) and
// reports whether a record after the ready report at (Unix milliseconds) starts a turn, as
// turn says (#592). The last complete record whose time is at or before at marks the report;
// each record after it counts by its type, also one without a time. A read from the start of
// the file needs no such mark. The window doubles up to recordTailMax until it holds the mark.
// A file that cannot be read or that keeps changing size during the read, a record that cannot
// be read after the mark, a partial last record, and a window without the mark are errors, so a
// turn is never missed. A file whose size changed during a read with no turn is read again, up
// to recordReads times.
func recordTurnSince(path string, at int64, turn func([]byte) (int64, bool, bool, bool)) (bool, error) {
	return recordTurnReads(path, at, turn, false)
}

// recordOrderedTurnSince is recordTurnSince for a record whose times never go back: a time in
// the window that is earlier than the one before it is an error, so a later record's earlier
// time never hides a turn before it (#593).
func recordOrderedTurnSince(path string, at int64, turn func([]byte) (int64, bool, bool, bool)) (bool, error) {
	return recordTurnReads(path, at, turn, true)
}

func recordTurnReads(path string, at int64, turn func([]byte) (int64, bool, bool, bool), ordered bool) (bool, error) {
	for range recordReads - 1 {
		if found, err := recordTurnRead(path, at, turn, ordered); !errors.Is(err, errRecordChanged) {
			return found, err
		}
	}
	return recordTurnRead(path, at, turn, ordered)
}

// recordReads bounds the reads of a session record that changes during them.
const recordReads = 3

// errRecordChanged is a session record whose size changed during a read that found no turn.
var errRecordChanged = errors.New("session record changed during the read")

// recordTurnRead is one read of recordTurnSince.
func recordTurnRead(path string, at int64, turn func([]byte) (int64, bool, bool, bool), ordered bool) (bool, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, errors.New("session record is not a regular file")
	}
	size := info.Size()
	for window := int64(recordTailMin); ; window *= 2 {
		offset := max(0, size-window)
		data := make([]byte, size-offset)
		if n, err := f.ReadAt(data, offset); n != len(data) {
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			return false, err
		}
		lines := bytes.Split(data, []byte("\n"))
		if offset > 0 {
			lines = lines[1:] // a partial first record
		}
		if last := lines[len(lines)-1]; len(bytes.TrimSpace(last)) > 0 {
			return false, errors.New("the last session record is partial")
		}
		mark, last := -1, int64(-1)
		for i, line := range lines {
			when, timed, _, ok := turn(line)
			if ordered && ok && timed {
				if when < last {
					return false, errors.New("a session record's time goes back")
				}
				last = when
			}
			if ok && timed && when <= at {
				mark = i
			}
		}
		if mark < 0 && offset > 0 {
			if window >= recordTailMax {
				return false, errRecordWindow
			}
			continue
		}
		for _, line := range lines[mark+1:] {
			if len(bytes.TrimSpace(line)) == 0 {
				continue
			}
			_, _, starts, ok := turn(line)
			if !ok {
				return false, errors.New("a session record after the ready report cannot be read")
			}
			if starts {
				return true, nil
			}
		}
		if current, err := f.Stat(); err != nil {
			return false, err
		} else if current.Size() != size {
			return false, errRecordChanged
		}
		return false, nil
	}
}

// subagentAfterReady is the Seen code of a session whose background subagent finished after
// the ready report: its results came to the session after the handoff (#456). A subagent that
// still runs gives its result to the new conversation after the clear (#533).
const subagentAfterReady = "subagent_after_ready"

// subagentsUnread is the Seen code of a session whose subagent transcripts could not all be
// read: the handoff may lack their work, so the pane is not ready for the clear.
const subagentsUnread = "subagents_unread"

// claudeSpinner is the line of a turn in progress: a glyph, a word with an ellipsis and its
// elapsed time in parentheses.
var claudeSpinner = regexp.MustCompile(`^\S \S+… \(\d+(\.\d+)?[smh]`)

// claudeTranscriptID is the form of a Claude Code session ID, a UUID.
var claudeTranscriptID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// maxSubagentEntries bounds the entries that one inspection reads from one directory.
var maxSubagentEntries = 16384

var errSubagentScan = errors.New("subagent transcripts not fully read")

// claudeSubagentsSince reports whether a subagent of the session that is not running changed
// its transcript or meta file after at (Unix milliseconds). Claude Code keeps them at
// projects/PROJECT/SESSION/subagents/ in its configuration root, which is read as a literal
// path. Only file times and the meta file's finished key are read, never transcript content.
// A subagent whose meta file has no "finished": true still runs, and its result goes to the
// conversation after the clear (#533); one that finished after at counts even when its
// transcript is older (#533 review); one without a meta file counts by its transcript time.
// An absent directory proves no subagent work; an unreadable one, or one with more than
// maxSubagentEntries entries, is an error, never a clean result.
func claudeSubagentsSince(root, session string, at int64) (bool, error) {
	if !claudeTranscriptID.MatchString(session) {
		return false, nil
	}
	projects, err := boundedEntries(filepath.Join(root, "projects"))
	if err != nil || projects == nil {
		return false, err
	}
	for _, project := range projects {
		if !project.IsDir() {
			continue
		}
		dir := filepath.Join(root, "projects", project.Name(), session, "subagents")
		entries, err := boundedEntries(dir)
		if err != nil {
			return false, err
		}
		for _, e := range entries {
			if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".jsonl") {
				continue
			}
			info, err := e.Info()
			if errors.Is(err, fs.ErrNotExist) {
				continue
			} else if err != nil {
				return false, err
			}
			metaPath := filepath.Join(dir, strings.TrimSuffix(e.Name(), ".jsonl")+".meta.json")
			changed := info.ModTime().UnixMilli()
			metaInfo, err := os.Lstat(metaPath)
			if errors.Is(err, fs.ErrNotExist) {
				if changed > at {
					return true, nil
				}
				continue
			} else if err != nil {
				return false, err
			}
			changed = max(changed, metaInfo.ModTime().UnixMilli())
			if changed <= at {
				continue
			}
			data, err := readBounded(metaPath, claudeRegistryMax)
			if errors.Is(err, fs.ErrNotExist) {
				return true, nil
			} else if err != nil {
				return false, err
			}
			var meta struct {
				Finished bool `json:"finished"`
			}
			if err := json.Unmarshal(data, &meta); err != nil {
				return false, err
			}
			if meta.Finished {
				return true, nil
			}
		}
	}
	return false, nil
}

// claudeRunningSubagents counts the session's background subagents that are still running and
// whose transcript changed after since: Claude Code 2.1.308 writes "finished": true into a
// subagent's meta file when it ends, and no finished key while it runs (#467). It reads as
// claudeSubagentsSince does, bounded, and an entry it cannot read is an error, never a count.
func claudeRunningSubagents(t CycleTarget, since int64) (int, error) {
	root, err := claudeConfigRoot(t)
	if err != nil {
		return 0, err
	}
	record, err := readClaudeRecord(t)
	if err != nil {
		return 0, err
	}
	if !claudeTranscriptID.MatchString(record.SessionID) {
		return 0, errors.New("session ID unknown")
	}
	projects, err := boundedEntries(filepath.Join(root, "projects"))
	if err != nil {
		return 0, err
	}
	running := 0
	for _, project := range projects {
		if !project.IsDir() {
			continue
		}
		dir := filepath.Join(root, "projects", project.Name(), record.SessionID, "subagents")
		entries, err := boundedEntries(dir)
		if err != nil {
			return 0, err
		}
		for _, e := range entries {
			name, ok := strings.CutSuffix(e.Name(), ".meta.json")
			if !ok || !e.Type().IsRegular() {
				continue
			}
			info, err := os.Lstat(filepath.Join(dir, name+".jsonl"))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			} else if err != nil {
				return 0, err
			}
			if info.ModTime().UnixMilli() <= since {
				continue
			}
			data, err := readBounded(filepath.Join(dir, e.Name()), claudeRegistryMax)
			if err != nil {
				return 0, err
			}
			var meta struct {
				Finished bool `json:"finished"`
			}
			if err := json.Unmarshal(data, &meta); err != nil {
				return 0, err
			}
			if !meta.Finished {
				running++
			}
		}
	}
	return running, nil
}

// boundedEntries reads at most maxSubagentEntries entries of dir: nil for an absent
// directory, errSubagentScan for a longer one.
func boundedEntries(dir string) ([]fs.DirEntry, error) {
	// A directory open does not block: a FIFO or another file in its place fails it (#467).
	f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_DIRECTORY, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(maxSubagentEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > maxSubagentEntries {
		return nil, errSubagentScan
	}
	return entries, nil
}

// claudePaneState reads the host's registry status with its screen. The host is at its prompt
// when the status is idle, or shell: the prompt with a background shell task running, such
// as a monitor of the session's inbox. Claude Code 2.1.303 takes /clear there without a dialog,
// and the task, with its status, stays through the clear (#417). The status is also busy while
// a background subagent runs after the turn ended: the screen then shows the subagent's row and
// no turn. Claude Code 2.1.311 takes /clear there at once, and the subagent runs on and gives its
// result to the new conversation (#533); Inspect also needs a running subagent in its records.
// A turn in progress (busy) or a native wait (waiting) is not at the prompt.
func claudePaneState(status string, screen claudeScreen) PaneState {
	background := status == "busy" && screen.agents && !screen.turn
	switch {
	case (status == "busy" && !background) || status == "waiting":
		return PaneState{Seen: "status_" + status}
	case status != "idle" && status != "shell" && !background:
		return PaneState{Seen: "status_unknown"}
	case !screen.found:
		return PaneState{Seen: "input_line_not_found"}
	case screen.input != "":
		return PaneState{Seen: "input_not_empty"}
	}
	return PaneState{Idle: true}
}

// key proves the pane, calls the fence and sends one key or literal text.
func (claudeCycle) key(ctx context.Context, t CycleTarget, fence CycleFence, args ...string) error {
	if err := provePane(ctx, t.tools, t.HostPID, t.HostStart, t.Socket, t.Pane); err != nil {
		return proofError(err, errClaudeUnproven)
	}
	if err := fence(ctx); err != nil {
		return err
	}
	_, err := t.tools.tmux(ctx, t.Socket, append([]string{"send-keys", "-t", t.Pane}, args...)...)
	return err
}

// keyIf proves the pane, calls the fence, reads the pane again and sends the keys only when
// check holds on that read, so the keys reach the screen that the check saw.
func (claudeCycle) keyIf(ctx context.Context, t CycleTarget, fence CycleFence, check func(claudeScreen) bool, refused error, args ...string) error {
	if err := provePane(ctx, t.tools, t.HostPID, t.HostStart, t.Socket, t.Pane); err != nil {
		return proofError(err, errClaudeUnproven)
	}
	if err := fence(ctx); err != nil {
		return err
	}
	screen, err := readClaude(ctx, t)
	if err != nil {
		return err
	}
	if !check(screen) {
		return refused
	}
	_, err = t.tools.tmux(ctx, t.Socket, append([]string{"send-keys", "-t", t.Pane}, args...)...)
	return err
}

// erase deletes text that the adapter typed into an input line that was empty before it: one
// Backspace per byte and two more, whatever the cursor did, then reads back an empty line. Like
// every key it passes the fence, and it runs only while the input line still holds exactly that
// text: a rejected fence or another draft leaves the input line as it is.
func (a claudeCycle) erase(ctx context.Context, t CycleTarget, fence CycleFence, text string) error {
	keys := []string{}
	for range len(text) + 2 {
		keys = append(keys, "BSpace")
	}
	if err := a.keyIf(ctx, t, fence, func(s claudeScreen) bool { return s.found && s.input == text }, errClaudeErase, keys...); err != nil {
		return err
	}
	if !await(ctx, t, func(s claudeScreen) bool { return s.found && s.input == "" }) {
		return errClaudeErase
	}
	return nil
}

// escape closes an open menu and waits out the escape settle before any next key.
func (a claudeCycle) escape(ctx context.Context, t CycleTarget, fence CycleFence) error {
	if err := a.key(ctx, t, fence, "Escape"); err != nil {
		return err
	}
	time.Sleep(claudeEscapeSettle)
	return nil
}

// await reads the pane until ok holds or the key wait ends.
func await(ctx context.Context, t CycleTarget, ok func(claudeScreen) bool) bool {
	deadline := time.Now().Add(claudeKeyWait)
	for {
		if screen, err := readClaude(ctx, t); err == nil && ok(screen) {
			return true
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// command types a slash command, closes its menu, checks the input line holds exactly the
// command, and submits it with one Enter. check runs on the screen with the menu open, and
// final, when set, after the Enter's proof and fence, right before the key; either one failing
// refuses with refused. Typed text that is not submitted, also after a failed fence, is erased
// again.
func (a claudeCycle) command(ctx context.Context, t CycleTarget, fence CycleFence, text string, check func(claudeScreen) bool, final func() bool, refused error) (bool, error) {
	if err := a.key(ctx, t, fence, "-l", text); err != nil {
		return false, err
	}
	abandon := func(err error) (bool, error) {
		// A refusal that says nothing was entered holds only after the erase (#592).
		if erased := a.erase(ctx, t, fence, text); erased != nil && errors.Is(err, errTurnAfterReady) {
			return false, erased
		}
		return false, err
	}
	if !await(ctx, t, func(s claudeScreen) bool { return s.input == text }) {
		return abandon(errClaudeTyped)
	}
	if check != nil && !await(ctx, t, check) {
		return abandon(refused)
	}
	if err := a.escape(ctx, t, fence); err != nil {
		return abandon(err)
	}
	if !await(ctx, t, func(s claudeScreen) bool { return s.input == text && menuFirst(s, text) == "" }) {
		return abandon(errClaudeEscape)
	}
	quiet := true
	enter := func(s claudeScreen) bool {
		if s.input != text || menuFirst(s, text) != "" {
			return false
		}
		quiet = final == nil || final()
		return quiet
	}
	if err := a.keyIf(ctx, t, fence, enter, errClaudeEscape, "Enter"); err != nil {
		if !quiet {
			err = refused
		}
		return abandon(err)
	}
	if !await(ctx, t, func(s claudeScreen) bool { return s.found && s.input == "" }) {
		return false, errClaudeSubmit
	}
	return true, nil
}

// Clear enters /clear. It reads the transcript again with the menu open and after the Enter's
// fence, right before the key: a turn after the ready report since Inspect erases the command
// and refuses (#592).
func (a claudeCycle) Clear(ctx context.Context, t CycleTarget, fence CycleFence) (bool, error) {
	quiet := func() bool { return claudeQuiet(t) }
	return a.command(ctx, t, fence, "/clear", func(claudeScreen) bool { return quiet() }, quiet, errTurnAfterReady)
}

// claudePickupCommand is the command that runs the koinon-pickup skill.
const claudePickupCommand = "/" + PickupSkillName

// menuFirst is the description of the first entry for command that the open command menu
// lists, the selected row.
func menuFirst(s claudeScreen, command string) string {
	for _, line := range s.lines {
		trimmed := strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(trimmed, "❯ "+command); ok && !strings.HasPrefix(line, claudeInputMark) &&
			(rest == "" || rest[0] == ' ') {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

// claudeMenuScope is the scope that the menu may add after a description, such as (project).
var claudeMenuScope = regexp.MustCompile(`\s*\([a-z]+\)$`)

// describes reports whether a menu description is the start of want's description. The menu
// may add the skill's scope and shortens a long description with an ellipsis.
func describes(menu string, want PickupEntry) bool {
	menu = strings.TrimSpace(claudeMenuScope.ReplaceAllString(menu, ""))
	menu = strings.TrimSpace(strings.TrimSuffix(menu, "…"))
	return menu != "" && want.Description != "" && strings.HasPrefix(want.Description, menu)
}

// Pickup enters /koinon-pickup, only while the menu lists the installed skill's description
// first.
func (a claudeCycle) Pickup(ctx context.Context, t CycleTarget, fence CycleFence) (bool, error) {
	return a.command(ctx, t, fence, claudePickupCommand, func(s claudeScreen) bool {
		return describes(menuFirst(s, claudePickupCommand), t.Pickup)
	}, nil, errClaudeMenuEntry)
}

// Answerable is false: every Claude Code dialog during the cycle waits for the native session
// or the maintainer.
func (claudeCycle) Answerable(string) bool { return false }

func (claudeCycle) Answer(context.Context, CycleTarget, string, CycleFence) (bool, error) {
	return false, nil
}

// NewEpoch reads the host's registry session ID, which /clear replaces in the same process.
func (claudeCycle) NewEpoch(ctx context.Context, t CycleTarget) (string, error) {
	record, err := readClaudeRecord(t)
	if err != nil {
		return "", err
	}
	if record.SessionID == t.Epoch {
		return "", nil
	}
	return record.SessionID, nil
}

// claudeOption is a numbered dialog option, the selected one marked with the prompt mark.
var claudeOption = regexp.MustCompile(`^\s*(?:❯\s*)?([1-9])\.\s+\S`)

// claudeDialogLines bounds the dialog text read above its first option.
const claudeDialogLines = 8

// dialogOf is the dialog that a screen shows: the lines above its options and the options.
// It anchors to the last contiguous numbered option block so earlier numbered lists in
// transcript text are not mistaken for dialog options.
func dialogOf(s claudeScreen) CycleDialog {
	last := -1
	lastNum := 0
	for i := len(s.lines) - 1; i >= 0; i-- {
		if m := claudeOption.FindStringSubmatch(s.lines[i]); m != nil {
			last = i
			lastNum = int(m[1][0] - '0')
			break
		}
	}
	if last < 0 {
		return CycleDialog{}
	}
	first := last
	options := []string{string(rune('0' + lastNum))}
	prevNum := lastNum
	for i := last - 1; i >= 0 && prevNum > 1; i-- {
		trimmed := strings.TrimSpace(s.lines[i])
		if strings.HasPrefix(trimmed, "──") {
			break
		}
		if m := claudeOption.FindStringSubmatch(s.lines[i]); m != nil {
			n := int(m[1][0] - '0')
			if n < prevNum {
				first = i
				options = append([]string{m[1]}, options...)
				prevNum = n
				continue
			}
			break
		}
		// Allow wrapped option text or a blank row only if a lower-numbered option appears just above.
		foundAbove := false
		for j := i - 1; j >= max(0, i-2); j-- {
			if strings.HasPrefix(strings.TrimSpace(s.lines[j]), "──") {
				break
			}
			if m := claudeOption.FindStringSubmatch(s.lines[j]); m != nil && int(m[1][0]-'0') < prevNum {
				foundAbove = true
				break
			}
		}
		if !foundAbove {
			break
		}
	}
	start := max(0, first-claudeDialogLines)
	// If a horizontal dialog border appears inside the pre-option window, start below it
	// so earlier transcript lines are excluded and we know the dialog top was not clipped.
	ruleIdx := -1
	for i := first - 1; i >= start; i-- {
		if strings.HasPrefix(strings.TrimSpace(s.lines[i]), "──") {
			ruleIdx = i
			break
		}
	}
	windowClipped := false
	if ruleIdx >= 0 {
		start = ruleIdx + 1
	} else if start > 0 {
		for i := start - 1; i >= 0; i-- {
			if trimmed := strings.TrimSpace(s.lines[i]); trimmed != "" && !strings.HasPrefix(trimmed, "──") {
				windowClipped = true
				break
			}
		}
	}
	var lines []string
	for _, line := range s.lines[start : last+1] {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "──") {
			lines = append(lines, line)
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return CycleDialog{Lines: lines, Options: options, Digest: hex.EncodeToString(sum[:]), windowClipped: windowClipped}
}

// Dialog reads the dialog the pane shows. It sends nothing.
func (claudeCycle) Dialog(ctx context.Context, t CycleTarget) (CycleDialog, error) {
	if err := provePane(ctx, t.tools, t.HostPID, t.HostStart, t.Socket, t.Pane); err != nil {
		return CycleDialog{}, proofError(err, errClaudeUnproven)
	}
	screen, err := readClaude(ctx, t)
	if err != nil {
		return CycleDialog{}, err
	}
	if screen.dialog == "" {
		return CycleDialog{}, errors.New("no dialog")
	}
	return dialogOf(screen), nil
}

// Choose enters one option number while the pane shows the same dialog, then reads back that
// the dialog is gone.
func (a claudeCycle) Choose(ctx context.Context, t CycleTarget, digest, option string, fence CycleFence) (bool, error) {
	same := func(s claudeScreen) bool {
		dialog := dialogOf(s)
		return s.dialog != "" && dialog.Digest == digest && slices.Contains(dialog.Options, option)
	}
	if err := a.keyIf(ctx, t, fence, same, ErrCycleDialogChanged, "-l", option); err != nil {
		return false, err
	}
	return await(ctx, t, func(s claudeScreen) bool { return s.dialog == "" || dialogOf(s).Digest != digest }), nil
}
