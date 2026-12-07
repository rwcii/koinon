package core

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rwcii/koinon/internal/platform"
)

// The Grok wake (#254 chunk 03). Grok's default mode has no interface that reaches a running
// session from outside (spike fact 6), so the notice is typed into the session's own tmux
// pane: the pane that koinon mcp proved at registration to hold the session's host. Before
// each wake the pane is proved again, and input is sent only while Grok is idle.

const (
	grokTmuxTimeout = time.Second
	// maxGrokAncestors bounds the walk from the host process up to the pane's process.
	maxGrokAncestors = 256
)

// errTmuxUnavailable is the fixed reason of a tmux that could not run: its recorded executable
// failed the check (platform.TrustedExecutable), no tmux was found, or the command did not
// start (#418). It differs from a pane that tmux ran for but did not prove.
var errTmuxUnavailable = errors.New("tmux_unavailable")

// tmuxUnavailableError is errTmuxUnavailable with its cause. Its text is only the fixed
// reason, so no path or system text reaches a recorded reason.
type tmuxUnavailableError struct{ cause error }

func (e tmuxUnavailableError) Error() string        { return errTmuxUnavailable.Error() }
func (e tmuxUnavailableError) Unwrap() error        { return e.cause }
func (e tmuxUnavailableError) Is(target error) bool { return target == errTmuxUnavailable }

// errPaneUnproven is a pane that tmux answered for but that does not hold the session's host.
var errPaneUnproven = errors.New("pane_unproven")

func checkPaneMode(ctx context.Context, h hostTools, socket, pane string) error {
	mode, err := h.tmux(ctx, socket, "display-message", "-p", "-t", pane, "#{pane_in_mode}")
	if err != nil {
		return err
	}
	switch strings.TrimSpace(mode) {
	case "0":
		return nil
	case "1":
		return errPaneInMode
	default:
		return errPaneUnproven
	}
}

// runTmux runs one tmux command on the server at socket, and never reads the user's
// configuration for a new server. executable is the absolute tmux that the session's own
// terminal runs, as koinon mcp reported it; it runs only after platform.TrustedExecutable
// accepts it. Without one, tmux is looked up on the daemon's PATH (#418).
func runTmux(ctx context.Context, executable, socket string, args ...string) (string, error) {
	path := "tmux"
	if executable != "" {
		resolved, err := platform.TrustedExecutable(executable)
		if err != nil {
			return "", tmuxUnavailableError{err}
		}
		path = resolved
	}
	ctx, cancel := context.WithTimeout(ctx, grokTmuxTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, append([]string{"-S", socket}, args...)...).Output()
	if tmuxNotStarted(err) {
		return string(out), tmuxUnavailableError{err}
	}
	return string(out), err
}

// tmuxNotStarted reports whether a tmux command failed before tmux ran: tmux was not found
// or could not be started. A tmux that ran and failed exits with an *exec.ExitError.
func tmuxNotStarted(err error) bool {
	var pathErr *os.PathError
	var execErr *exec.Error
	return errors.Is(err, exec.ErrNotFound) || errors.As(err, &pathErr) || errors.As(err, &execErr)
}

// tmuxReason is the fixed reason of a failed pane proof or tmux read: tmux_unavailable when
// tmux could not run, else other.
func tmuxReason(err error, other string) string {
	if errors.Is(err, errTmuxUnavailable) {
		return errTmuxUnavailable.Error()
	}
	return other
}

func (s *Store) wakeGrok(ctx context.Context, session Session, notice string) wakeResult {
	var pid, start int64
	var socket, pane, executable string
	if s.db.QueryRowContext(ctx, `SELECT host_pid,host_start,tmux_socket,tmux_pane,tmux_path FROM sessions WHERE family=? AND id=?`,
		session.Family, session.ID).Scan(&pid, &start, &socket, &pane, &executable) != nil {
		return waiting("grok_target_unavailable")
	}
	h := s.hostTools(executable)
	if err := provePane(ctx, h, pid, start, socket, pane); err != nil {
		return waiting(tmuxReason(err, "grok_target_unavailable"))
	}
	if err := checkPaneMode(ctx, h, socket, pane); err != nil {
		if errors.Is(err, errPaneInMode) {
			return waiting(errPaneInMode.Error())
		}
		return waiting(tmuxReason(err, "grok_target_unavailable"))
	}
	screen, err := h.tmux(ctx, socket, "capture-pane", "-p", "-e", "-t", pane)
	if err != nil {
		return waiting(tmuxReason(err, "grok_target_unavailable"))
	}
	if !grokIdle(screen) {
		return waiting("receiver_busy")
	}
	if err := checkPaneMode(ctx, h, socket, pane); err != nil {
		if errors.Is(err, errPaneInMode) {
			return waiting(errPaneInMode.Error())
		}
		return waiting(tmuxReason(err, "grok_target_unavailable"))
	}
	// The fixed notice as literal keys, then Enter: nothing else reaches the pane. A failure
	// before Enter has its own reason, so the delivery record shows that no Enter was sent and
	// that typed text can stay in the input box (#842).
	if _, err := h.tmux(ctx, socket, "send-keys", "-t", pane, "-l", notice); err != nil {
		return uncertain("pane_enter_not_sent")
	}
	if err := checkPaneMode(ctx, h, socket, pane); err != nil {
		return uncertain("pane_enter_not_sent")
	}
	if _, err := h.tmux(ctx, socket, "send-keys", "-t", pane, "Enter"); err != nil {
		return uncertain("pane_submission_unconfirmed")
	}
	const maxSubmitTries = 3
	wantNotice := normalizeGrokComposerText(notice)
	for try := 1; try <= maxSubmitTries; try++ {
		for attempt := 0; attempt < 5; attempt++ {
			time.Sleep(100 * time.Millisecond)
			screen, err = h.tmux(ctx, socket, "capture-pane", "-p", "-J", "-t", pane)
			if err == nil && grokSubmitted(screen, notice) {
				return accepted()
			}
		}
		if try == maxSubmitTries {
			break
		}
		if err != nil {
			continue
		}
		raw, below, _, found := grokComposerRaw(screen)
		if !found || normalizeGrokComposerText(raw) != wantNotice {
			continue
		}
		if err := checkPaneMode(ctx, h, socket, pane); err != nil {
			return uncertain("pane_submission_unconfirmed")
		}
		if grokHasAcceptSuggestion(below) {
			if _, err := h.tmux(ctx, socket, "send-keys", "-t", pane, "Tab"); err != nil {
				return uncertain("pane_submission_unconfirmed")
			}
			// Wait for two consecutive captures 100 ms apart to settle after Tab so a slow
			// TUI redraw cannot slip a model suggestion past the check before Enter.
			var prevRaw string
			var afterTab string
			settled := false
			for i := 0; i < 3; i++ {
				time.Sleep(100 * time.Millisecond)
				capScreen, tabErr := h.tmux(ctx, socket, "capture-pane", "-p", "-J", "-t", pane)
				if tabErr != nil {
					return uncertain("pane_submission_unconfirmed")
				}
				if grokSubmitted(capScreen, notice) {
					return accepted()
				}
				afterTab = capScreen
				curRaw, _, _, curFound := grokComposerRaw(capScreen)
				if !curFound {
					return uncertain("pane_submission_unconfirmed")
				}
				normCur := normalizeGrokComposerText(curRaw)
				if normCur == "" {
					return uncertain("pane_submission_unconfirmed")
				}
				if normCur != wantNotice {
					// Clear the Tab-altered box before reporting failure so the unwanted
					// suggestion text does not leave later wakes stuck on receiver_busy.
					if checkPaneMode(ctx, h, socket, pane) == nil {
						_, _ = h.tmux(ctx, socket, "send-keys", "-t", pane, "C-u")
					}
					s.emitGrokUnsentWakeAlert(ctx, session, notice)
					return wakeResult{State: "failed", Reason: "pane_wake_unsent"}
				}
				if i > 0 && normCur == prevRaw {
					settled = true
					break
				}
				prevRaw = normCur
			}
			if !settled {
				return uncertain("pane_submission_unconfirmed")
			}
			screen = afterTab
		}
		if _, err := h.tmux(ctx, socket, "send-keys", "-t", pane, "Enter"); err != nil {
			return uncertain("pane_submission_unconfirmed")
		}
	}
	if err == nil {
		if raw, _, _, found := grokComposerRaw(screen); found && normalizeGrokComposerText(raw) == wantNotice {
			s.emitGrokUnsentWakeAlert(ctx, session, notice)
			return wakeResult{State: "failed", Reason: "pane_wake_unsent"}
		}
	}
	return uncertain("pane_submission_unconfirmed")
}

func (s *Store) emitGrokUnsentWakeAlert(ctx context.Context, session Session, notice string) {
	if session.Repository == "" {
		return
	}
	member := watchedMember{
		key:        Key{Family: session.Family, ID: session.ID},
		peer:       session.Name,
		address:    session.Address,
		holdsAddr:  session.HoldsAddress,
		repository: session.Repository,
	}
	var targets []Key
	for _, r := range s.paneAlertRecipients(ctx, session.Repository) {
		if !isPaneAlertRecipient(member, r) {
			targets = append(targets, r)
		}
	}
	recipients := s.paneRosterRecipients(targets, member)
	if len(recipients) == 0 {
		return
	}
	now := s.now()
	digest := paneDigest(notice)
	summary := "Grok wake notice stayed unsent in the input box after 3 tries."
	for _, recipient := range recipients {
		_ = s.deliverPaneAlert(ctx, now, recipient, member, paneAlertUnsentInput, digest, summary, false, "")
	}
}

// hostTools are the store's process and tmux readers, for pane proof and cycle adapters. Its
// tmux runs executable, the session's recorded tmux, or tmux on PATH for "" (#418).
func (s *Store) hostTools(executable string) hostTools {
	tmux := s.tmux
	return hostTools{tmux: func(ctx context.Context, socket string, args ...string) (string, error) {
		return tmux(ctx, executable, socket, args...)
	}, processStart: s.processStart, processParent: s.processParent,
		processCommand: s.processCommand, processEnvironment: s.processEnvironment, processGroups: s.processGroups}
}

// hostTools reach the host process and its tmux pane; tests replace each one.
type hostTools struct {
	tmux               func(ctx context.Context, socket string, args ...string) (string, error)
	processStart       func(int) (int64, error)
	processParent      func(int) (int, error)
	processCommand     func(int) (string, []string, error)
	processEnvironment func(pid int, name string) (string, error)
	processGroups      func() (map[int]platform.ProcessGroup, error)
}

// parentOf reads one process's parent with read. A process that is gone has parent 0, as a
// process that a table does not hold: the walk ends there. Another error is returned.
func parentOf(read func(int) (int, error), pid int) (int, error) {
	if read == nil {
		return 0, errors.New("process parent unreadable")
	}
	parent, err := read(pid)
	if errors.Is(err, platform.ErrProcessGone) {
		return 0, nil
	}
	return parent, err
}

// tableParents is the parent of each process in a table that ProcessGroups read.
func tableParents(groups map[int]platform.ProcessGroup) map[int]int {
	parents := make(map[int]int, len(groups))
	for pid, g := range groups {
		parents[pid] = g.Parent
	}
	return parents
}

// provePane proves that pane still holds the session's host: the host process has its
// recorded start value, and the pane's process is the host or an ancestor of it with no
// other agent process between them, the rule of terminal naming (#156). It returns nil for a
// proven pane, an errTmuxUnavailable error when tmux could not run, else errPaneUnproven.
func provePane(ctx context.Context, h hostTools, pid, start int64, socket, pane string) error {
	_, err := provenPane(ctx, h, pid, start, socket, pane)
	return err
}

// provenPane is provePane that also returns the pane's process. It walks the host's ancestry
// one process at a time, so it reads only the processes between the host and the pane (#758).
func provenPane(ctx context.Context, h hostTools, pid, start int64, socket, pane string) (int, error) {
	if pid <= 1 || start == 0 || !(&TmuxPane{Socket: socket, Pane: pane}).valid() || socket == "" {
		return 0, errPaneUnproven
	}
	if current, err := h.processStart(int(pid)); err != nil || current != start {
		return 0, errPaneUnproven
	}
	// A space separates the fields: tmux before 3.4 prints a tab in a format as "_".
	out, err := h.tmux(ctx, socket, "display-message", "-p", "-t", pane, "#{pane_id} #{pane_pid}")
	if errors.Is(err, errTmuxUnavailable) {
		return 0, err
	}
	fields := strings.Fields(out)
	if err != nil || len(fields) != 2 || fields[0] != pane {
		return 0, errPaneUnproven
	}
	panePID, err := strconv.Atoi(fields[1])
	if err != nil || panePID <= 1 {
		return 0, errPaneUnproven
	}
	agent := func(pid int) bool {
		executable, args, err := h.processCommand(pid)
		return err != nil || platform.AgentCommand(executable, args)
	}
	for current, steps := int(pid), 0; current != panePID; steps++ {
		if current != int(pid) && agent(current) {
			return 0, errPaneUnproven
		}
		parent, err := parentOf(h.processParent, current)
		if err != nil || parent <= 1 || steps >= maxGrokAncestors {
			return 0, errPaneUnproven
		}
		current = parent
	}
	if panePID != int(pid) && agent(panePID) {
		return 0, errPaneUnproven
	}
	return panePID, nil
}

func grokHasAcceptSuggestion(below []string) bool {
	for _, line := range below {
		if strings.Contains(strings.ToLower(line), "accept suggestion") {
			return true
		}
	}
	return false
}

func grokGhostSuggestion(below []string) bool {
	hasSuggestion := false
	for _, line := range below {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "enter:send") || strings.Contains(lower, "enter:queue") {
			return false
		}
		if strings.Contains(lower, "accept suggestion") {
			hasSuggestion = true
		}
	}
	return hasSuggestion
}

func normalizeGrokComposerText(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func isKoinonWakeNoticeText(s string) bool {
	return strings.HasPrefix(normalizeGrokComposerText(s), "Koinon inbox ")
}

func grokComposerRaw(screen string) (text string, below []string, undimmed bool, found bool) {
	lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		plainLine, _ := sgrText(lines[i])
		if !strings.HasPrefix(strings.TrimSpace(plainLine), "│ ❯") {
			continue
		}
		// Strip the border and prompt mark from the raw line to inspect SGR dim attributes on
		// the composer text itself (matching wake_codex.go's sgrText placeholder check).
		afterMark := lines[i]
		if idx := strings.Index(afterMark, "❯"); idx >= 0 {
			afterMark = afterMark[idx+len("❯"):]
		}
		if idx := strings.LastIndex(afterMark, "│"); idx >= 0 {
			afterMark = afterMark[:idx]
		}
		firstText, firstUndimmed := sgrText(afterMark)
		parts := []string{strings.TrimSpace(firstText)}
		anyUndimmed := firstUndimmed
		j := i + 1
		for ; j < len(lines); j++ {
			pLine, _ := sgrText(lines[j])
			if !strings.HasPrefix(strings.TrimSpace(pLine), "│") {
				break
			}
			contRaw := lines[j]
			if idx := strings.Index(contRaw, "│"); idx >= 0 {
				contRaw = contRaw[idx+len("│"):]
			}
			if idx := strings.LastIndex(contRaw, "│"); idx >= 0 {
				contRaw = contRaw[:idx]
			}
			contText, contUndimmed := sgrText(contRaw)
			parts = append(parts, strings.TrimSpace(contText))
			if contUndimmed {
				anyUndimmed = true
			}
		}
		var plainBelow []string
		for _, b := range lines[j:] {
			pb, _ := sgrText(b)
			plainBelow = append(plainBelow, pb)
		}
		return strings.TrimSpace(strings.Join(parts, "\n")), plainBelow, anyUndimmed, true
	}
	return "", nil, false, false
}

func grokComposer(screen string) (text string, below []string, found bool) {
	joined, belowLines, undimmed, ok := grokComposerRaw(screen)
	if !ok {
		return "", nil, false
	}
	if !undimmed && grokGhostSuggestion(belowLines) && !isKoinonWakeNoticeText(joined) {
		return "", belowLines, true
	}
	return joined, belowLines, true
}

// grokRunning reports whether a line is Grok's running-turn status: a spinner glyph (a
// Braille pattern) at its start and the [stop] control at its end. Conversation text that
// merely mentions [stop] is not the status.
func grokRunning(line string) bool {
	line = strings.TrimSpace(line)
	first, _ := utf8.DecodeRuneInString(line)
	return first >= 0x2800 && first <= 0x28ff && strings.HasSuffix(line, "[stop]")
}

// grokIdle reports whether a Grok screen shows an empty input box and no running turn
// (Grok Build 1.0.50, recorded on #254): a running turn shows its status line, a spinner
// ending in [stop], and a shortcut bar below the box with Ctrl+c:cancel, while the box
// itself stays empty. Every line of the box must be empty; a multi-line draft is not idle.
// A screen without the box, such as a sub-agent's full-screen view, is not idle.
func grokIdle(screen string) bool {
	text, below, found := grokComposer(screen)
	if !found || text != "" {
		return false
	}
	for _, line := range strings.Split(screen, "\n") {
		plain, _ := sgrText(line)
		if grokRunning(plain) {
			return false
		}
	}
	for _, line := range below {
		if strings.Contains(strings.ToLower(line), "cancel") {
			return false
		}
	}
	return true
}

var grokTrailingClock = regexp.MustCompile(`\s{2,}\d{1,2}:\d{2}(?:\s*[AP]M)?\s*$`)

// grokSubmitted reports whether the notice left the input box as a submitted prompt: the
// box is empty and a transcript block above it (single-line or wrapped by Grok's TUI)
// shows the prompt mark and the notice.
func grokSubmitted(screen, notice string) bool {
	text, _, found := grokComposer(screen)
	if !found || text != "" {
		return false
	}
	want := normalizeGrokComposerText(notice)
	lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		plain, _ := sgrText(lines[i])
		trimmed := strings.TrimSpace(plain)
		if strings.HasPrefix(trimmed, "│") || !strings.HasPrefix(trimmed, "❯ ") {
			continue
		}
		first := grokTrailingClock.ReplaceAllString(strings.TrimPrefix(trimmed, "❯ "), "")
		parts := []string{strings.TrimSpace(first)}
		for j := i + 1; j < len(lines); j++ {
			nextPlain, _ := sgrText(lines[j])
			nextTrim := strings.TrimSpace(nextPlain)
			if nextTrim == "" {
				break
			}
			if strings.HasPrefix(nextTrim, "❯ ") || strings.HasPrefix(nextTrim, "╭") ||
				strings.HasPrefix(nextTrim, "│") || strings.HasPrefix(nextTrim, "╰") ||
				strings.HasPrefix(nextTrim, "◈") || strings.HasPrefix(nextTrim, "◆") ||
				strings.HasPrefix(nextTrim, "┃") {
				break
			}
			parts = append(parts, nextTrim)
		}
		if strings.HasPrefix(normalizeGrokComposerText(strings.Join(parts, " ")), want) {
			return true
		}
	}
	return false
}
