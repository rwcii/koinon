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
	"unicode"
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
	screen, err := h.tmux(ctx, socket, "capture-pane", "-p", "-e", "-J", "-t", pane)
	if err != nil {
		return waiting(tmuxReason(err, "grok_target_unavailable"))
	}
	if !grokIdle(screen) {
		return waiting("receiver_busy")
	}
	beforeMatches := grokTranscriptNoticeCount(screen, notice)
	beforeTranscript := grokTranscriptAboveBox(screen)
	if err := checkPaneMode(ctx, h, socket, pane); err != nil {
		if errors.Is(err, errPaneInMode) {
			return waiting(errPaneInMode.Error())
		}
		return waiting(tmuxReason(err, "grok_target_unavailable"))
	}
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
			screen, err = h.tmux(ctx, socket, "capture-pane", "-p", "-e", "-J", "-t", pane)
			if err == nil && grokSubmittedAfter(screen, notice, beforeMatches, beforeTranscript) {
				return accepted()
			}
		}
		if try == maxSubmitTries {
			break
		}
		fresh, freshErr := h.tmux(ctx, socket, "capture-pane", "-p", "-e", "-J", "-t", pane)
		if freshErr != nil {
			continue
		}
		screen = fresh
		if grokSubmittedAfter(fresh, notice, beforeMatches, beforeTranscript) {
			return accepted()
		}
		if grokHasDialogOrRunningTurn(fresh) {
			return uncertain("pane_submission_unconfirmed")
		}
		text, _, found := grokComposer(fresh)
		if !found || normalizeGrokComposerText(text) != wantNotice {
			continue
		}
		if err := checkPaneMode(ctx, h, socket, pane); err != nil {
			return uncertain("pane_submission_unconfirmed")
		}
		if _, err := h.tmux(ctx, socket, "send-keys", "-t", pane, "Enter"); err != nil {
			return uncertain("pane_submission_unconfirmed")
		}
	}
	if err == nil {
		if text, _, found := grokComposer(screen); found && normalizeGrokComposerText(text) == wantNotice && !grokHasDialogOrRunningTurn(screen) {
			if checkPaneMode(ctx, h, socket, pane) == nil {
				_, _ = h.tmux(ctx, socket, "send-keys", "-t", pane, "C-u")
			}
			s.emitGrokUnsentWakeAlert(ctx, session, notice)
			return wakeResult{State: "failed", Reason: "pane_wake_unsent"}
		}
	}
	return uncertain("pane_submission_unconfirmed")
}

func grokHasDialogOrRunningTurn(screen string) bool {
	if grokDialog(readCodexScreen(screen)).dialog.Digest != "" {
		return true
	}
	for _, line := range strings.Split(screen, "\n") {
		plain, _ := sgrText(line)
		if grokRunning(plain) {
			return true
		}
	}
	return false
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

func grokHasSubmitBar(below []string) bool {
	for _, line := range below {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "enter:send") || strings.Contains(lower, "enter:queue") {
			return true
		}
	}
	return false
}

func grokGhostSuggestion(below []string) bool {
	if grokHasSubmitBar(below) {
		return false
	}
	for _, line := range below {
		if strings.Contains(strings.ToLower(line), "accept suggestion") {
			return true
		}
	}
	return false
}

func grokIdlePlaceholder(joined string, below []string, nonDim, nonGhostStyled bool) bool {
	if grokHasSubmitBar(below) {
		return false
	}
	if grokGhostSuggestion(below) {
		return !nonGhostStyled
	}
	return joined == "Build anything" && !nonDim
}

func normalizeGrokComposerText(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

type grokSGRState struct {
	dim       bool
	italic    bool
	gray244   bool
	mutedGray bool
}

func (st grokSGRState) placeholderStyled() bool {
	return st.dim || (st.italic && st.gray244)
}

func (st grokSGRState) buildPlaceholderStyled() bool {
	return st.dim || st.mutedGray
}

func grokTruecolorMutedGray(rStr, gStr, bStr string) bool {
	r, err1 := strconv.Atoi(rStr)
	g, err2 := strconv.Atoi(gStr)
	b, err3 := strconv.Atoi(bStr)
	if err1 != nil || err2 != nil || err3 != nil {
		return false
	}
	return r >= 0 && r <= 128 && r == g && g == b
}

func grokSGRUpdate(params string, st grokSGRState) grokSGRState {
	fields := strings.Split(params, ";")
	for i := 0; i < len(fields); i++ {
		switch fields[i] {
		case "", "0":
			st = grokSGRState{}
		case "2":
			st.dim = true
		case "22":
			st.dim = false
		case "3":
			st.italic = true
		case "23":
			st.italic = false
		case "39", "30", "31", "32", "33", "34", "35", "36", "37", "90", "91", "92", "93", "94", "95", "96", "97":
			st.gray244 = false
			st.mutedGray = false
		case "38":
			st.gray244 = false
			st.mutedGray = false
			if i+1 < len(fields) {
				switch fields[i+1] {
				case "5":
					if i+2 < len(fields) && fields[i+2] == "244" {
						st.gray244 = true
					}
					i += 2
				case "2":
					if i+4 < len(fields) && grokTruecolorMutedGray(fields[i+2], fields[i+3], fields[i+4]) {
						st.mutedGray = true
					}
					i += 4
				}
			}
		case "48", "58":
			if i+1 < len(fields) {
				switch fields[i+1] {
				case "5":
					i += 2
				case "2":
					i += 4
				}
			}
		}
	}
	return st
}

func grokSgrText(line string) (text string, nonDim, nonGhostStyled bool) {
	var b strings.Builder
	var st grokSGRState
	for i := 0; i < len(line); {
		if line[i] == 0x1b && i+1 < len(line) && line[i+1] == '[' {
			end := i + 2
			for end < len(line) && (line[end] < 0x40 || line[end] > 0x7e) {
				end++
			}
			if end < len(line) && line[end] == 'm' {
				st = grokSGRUpdate(line[i+2:end], st)
			}
			i = end + 1
			continue
		}
		r, size := rune(line[i]), 1
		if line[i] >= 0x80 {
			r, size = utf8.DecodeRuneInString(line[i:])
		}
		b.WriteString(line[i : i+size])
		if !unicode.IsSpace(r) {
			if !st.buildPlaceholderStyled() {
				nonDim = true
			}
			if !st.placeholderStyled() {
				nonGhostStyled = true
			}
		}
		i += size
	}
	return b.String(), nonDim, nonGhostStyled
}

func grokComposerRaw(screen string) (text string, below []string, nonDim, nonGhostStyled, found bool) {
	lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		plainLine, _ := sgrText(lines[i])
		if !strings.HasPrefix(strings.TrimSpace(plainLine), "│ ❯") {
			continue
		}
		afterMark := lines[i]
		if idx := strings.Index(afterMark, "❯"); idx >= 0 {
			afterMark = afterMark[idx+len("❯"):]
		}
		if idx := strings.LastIndex(afterMark, "│"); idx >= 0 {
			afterMark = afterMark[:idx]
		}
		firstText, firstNonDim, firstNonGhost := grokSgrText(afterMark)
		parts := []string{strings.TrimSpace(firstText)}
		anyNonDim := firstNonDim
		anyNonGhost := firstNonGhost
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
			contText, contNonDim, contNonGhost := grokSgrText(contRaw)
			parts = append(parts, strings.TrimSpace(contText))
			if contNonDim {
				anyNonDim = true
			}
			if contNonGhost {
				anyNonGhost = true
			}
		}
		var plainBelow []string
		for _, b := range lines[j:] {
			pb, _ := sgrText(b)
			plainBelow = append(plainBelow, pb)
		}
		return strings.TrimSpace(strings.Join(parts, "\n")), plainBelow, anyNonDim, anyNonGhost, true
	}
	return "", nil, false, false, false
}

func grokComposer(screen string) (text string, below []string, found bool) {
	joined, belowLines, nonDim, nonGhostStyled, ok := grokComposerRaw(screen)
	if !ok {
		return "", nil, false
	}
	if grokIdlePlaceholder(joined, belowLines, nonDim, nonGhostStyled) {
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
	return grokSubmittedAfter(screen, notice, 0, "")
}

func grokSubmittedAfter(screen, notice string, beforeMatches int, beforeTranscript string) bool {
	text, _, found := grokComposer(screen)
	if !found || text != "" {
		return false
	}
	afterMatches := grokTranscriptNoticeCount(screen, notice)
	if afterMatches > beforeMatches {
		return true
	}
	return afterMatches > 0 && beforeTranscript != "" && grokTranscriptAboveBox(screen) != beforeTranscript
}

func grokTranscriptAboveBox(screen string) string {
	lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	cut := len(lines)
	for i := len(lines) - 1; i >= 0; i-- {
		plain, _ := sgrText(lines[i])
		trimmed := strings.TrimSpace(plain)
		if strings.HasPrefix(trimmed, "│") && strings.Contains(trimmed, "❯") {
			cut = i
			if i > 0 {
				prevPlain, _ := sgrText(lines[i-1])
				if strings.HasPrefix(strings.TrimSpace(prevPlain), "╭") {
					cut = i - 1
				}
			}
			break
		}
	}
	plain := make([]string, 0, cut)
	for _, line := range lines[:cut] {
		p, _ := sgrText(line)
		plain = append(plain, strings.TrimRight(p, " \t"))
	}
	return strings.Join(plain, "\n")
}

func grokTranscriptNoticeCount(screen, notice string) int {
	want := normalizeGrokComposerText(notice)
	lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	matches := 0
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
			matches++
		}
	}
	return matches
}
