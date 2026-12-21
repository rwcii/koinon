package core

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rwcii/koinon/internal/platform"
)

// The Codex pane wake (#275). After /clear, a Codex host keeps the cleared thread until the
// new thread's first turn, and `codex queue --thread` runs a hidden turn in the cleared thread.
// For a launched participant holder with a proven tmux pane, the notice is typed into the
// pane instead: the visible thread runs it, and after /clear that is the new thread's first
// turn, whose SessionStart hook moves the participant (host_cleared). The evidence is Codex
// CLI 0.162.0 on Linux (#275 T1). It runs on Linux and macOS, where platform.ProcessGroups
// reads the terminal groups; a session without a pane and a session inbox keep the queue.

// codexSubmitPause separates the typed notice from Enter, as in the T1 evidence: Codex submits
// a typed line on Enter, and the composer is read back in between.
const codexSubmitPause = 500 * time.Millisecond

// codexParticipantNotice reports whether a notice names a participant inbox. The daemon
// writes every notice (wakeNotice). A session inbox keeps the queue: after /clear the new
// thread, which a pane wake reaches, cannot read the cleared thread's own inbox.
func codexParticipantNotice(notice string) bool {
	return strings.HasPrefix(notice, `Koinon inbox "codex":"participant:`)
}

// wakeCodexPane wakes a launched Codex session through its pane. ok is false when the session
// has no recorded pane; the caller then uses the queue.
func (s *Store) wakeCodexPane(ctx context.Context, session Session, activity SessionView, notice string) (result wakeResult, ok bool) {
	var pid, start int64
	var socket, pane, executable string
	if s.db.QueryRowContext(ctx, `SELECT host_pid,host_start,tmux_socket,tmux_pane,tmux_path FROM sessions WHERE family='codex' AND id=?`,
		session.ID).Scan(&pid, &start, &socket, &pane, &executable) != nil || socket == "" || pane == "" {
		return wakeResult{}, false
	}
	// Codex shows no busy marker while a reply streams (T1), so only a host observed idle is
	// woken. An unknown activity, such as a new thread's before its first tool call, waits.
	if activity.Value == nil || activity.Value.State != "idle" {
		return waiting("receiver_busy"), true
	}
	// A tmux that cannot run waits as tmux_unavailable, not as an unproven pane (#418).
	h := s.hostTools(executable)
	// A pane proven by its ancestry whose screen shows a running turn or a draft waits without
	// the foreground proof, which reads the whole process table (#758). It sends no key; an
	// error, or an idle screen, takes the full path below, which alone admits keys.
	if _, err := provenPane(ctx, h, pid, start, socket, pane); err == nil {
		if err := checkPaneMode(ctx, h, socket, pane); errors.Is(err, errPaneInMode) {
			return waiting(errPaneInMode.Error()), true
		} else if err == nil {
			if screen, err := h.tmux(ctx, socket, "capture-pane", "-p", "-e", "-J", "-t", pane); err == nil && !codexIdle(screen) {
				return waiting("receiver_busy"), true
			}
		}
	}
	if err := codexForeground(ctx, h, pid, start, socket, pane); err != nil {
		return waiting(tmuxReason(err, "codex_target_unavailable")), true
	}
	if err := checkPaneMode(ctx, h, socket, pane); err != nil {
		if errors.Is(err, errPaneInMode) {
			return waiting(errPaneInMode.Error()), true
		}
		return waiting(tmuxReason(err, "codex_target_unavailable")), true
	}
	before, err := h.tmux(ctx, socket, "capture-pane", "-p", "-e", "-J", "-t", pane)
	if err != nil {
		return waiting(tmuxReason(err, "codex_target_unavailable")), true
	}
	if !codexIdle(before) {
		return waiting("receiver_busy"), true
	}
	if err := checkPaneMode(ctx, h, socket, pane); err != nil {
		if errors.Is(err, errPaneInMode) {
			return waiting(errPaneInMode.Error()), true
		}
		return waiting(tmuxReason(err, "codex_target_unavailable")), true
	}
	// The fixed notice as literal keys, then Enter: nothing else reaches the pane. A failure
	// before Enter has its own reason, so the delivery record shows that no Enter was sent and
	// that typed text can stay in the composer (#827).
	if _, err := h.tmux(ctx, socket, "send-keys", "-t", pane, "-l", notice); err != nil {
		return uncertain("pane_enter_not_sent"), true
	}
	if !pause(ctx, codexSubmitPause) {
		return uncertain("pane_enter_not_sent"), true
	}
	// Enter only when the composer holds exactly the notice and the pane is still proven.
	typed, err := h.tmux(ctx, socket, "capture-pane", "-p", "-e", "-J", "-t", pane)
	if err != nil || squeeze(codexDraft(typed)) != squeeze(notice) || codexForeground(ctx, h, pid, start, socket, pane) != nil || checkPaneMode(ctx, h, socket, pane) != nil {
		return uncertain("pane_enter_not_sent"), true
	}
	if _, err := h.tmux(ctx, socket, "send-keys", "-t", pane, "Enter"); err != nil {
		return uncertain("pane_submission_unconfirmed"), true
	}
	for attempt := 0; attempt < 5; attempt++ {
		if !pause(ctx, 100*time.Millisecond) {
			break
		}
		after, err := h.tmux(ctx, socket, "capture-pane", "-p", "-e", "-J", "-t", pane)
		if err == nil && codexSubmitted(before, after, notice) {
			return accepted(), true
		}
	}
	return uncertain("pane_submission_unconfirmed"), true
}

// rolloutMargin is how much later than an MCP server's start a holder's rollout event must be
// to prove a turn after it: a turn that /clear ends can record its end at about that time.
const rolloutMargin = 2 * time.Second

// startUncertainty bounds the error of a process start time read against the proof: a server
// that started up to this long before the proof, or at the same time, counts as later.
const startUncertainty = time.Second

// codexThreadUnproven reports whether the host of a launched Codex session may show another
// thread, so that `codex queue` would run a turn in a thread the host no longer shows (#275).
// Codex CLI 0.162.0 with --no-daemon, as koinon codex starts it, starts a new koinon mcp server
// under the host at each /clear, before the new thread's first turn, and for a sub-agent. The
// daemon reads those servers itself: one that started after the holder's latest proof (its
// first registration, its last tool call, or its last rollout event less the margin), or
// within startUncertainty before it, may serve a thread that replaced the holder. While the wait lasts, a cleared thread runs no
// turn, so a later rollout event proves the holder. Anything unreadable counts as unproven.
// A managed cycle also blocks the queue after a clear in the same host and pane, including
// for an unheld session. A later timeout does not change the time of the clear evidence.
func (s *Store) codexThreadUnproven(ctx context.Context, session Session) bool {
	var holds bool
	var pid, start, proof, clearEvidenceAt int64
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM names WHERE kind='alias' AND family='codex' AND holder_id=s.id),
		host_pid,host_start,registered_at,
		COALESCE((SELECT MAX(event.at)
			FROM context_cycles cycle JOIN context_cycle_events event ON event.cycle_id=cycle.cycle_id
			WHERE cycle.family=s.family AND cycle.session_id=s.id AND cycle.mode=?
			AND cycle.host_pid=s.host_pid AND cycle.host_start=s.host_start
			AND cycle.tmux_socket=s.tmux_socket AND cycle.tmux_pane=s.tmux_pane
			AND (event.stage IN (?,?) OR (event.stage=? AND NOT EXISTS (
				SELECT 1 FROM context_cycle_events later WHERE later.cycle_id=event.cycle_id
				AND later.ordinal>event.ordinal AND later.stage IN (?,?)
			)))),0)
		FROM sessions s WHERE family='codex' AND id=?`,
		ContextHandoffCycle, cycleClearReceived, cycleResetVerified, cycleClearIntent, cycleReady, cycleWaitingReady, session.ID).
		Scan(&holds, &pid, &start, &proof, &clearEvidenceAt); err != nil {
		return true
	}
	if !holds && clearEvidenceAt == 0 {
		return false
	}
	key := Key{"codex", session.ID}
	s.calls.mu.Lock()
	proof = max(proof, s.calls.at[key])
	s.calls.mu.Unlock()
	s.observed.mu.Lock()
	activity := s.observed.byKey[key]["activity"]
	s.observed.mu.Unlock()
	if activity.Source == "codex_rollout" {
		proof = max(proof, activity.At-rolloutMargin.Milliseconds())
	}
	if clearEvidenceAt != 0 && clearEvidenceAt >= proof {
		return true
	}
	if !holds {
		return false
	}
	if pid <= 0 || s.processParents == nil || s.processCommand == nil || s.processStartTime == nil {
		return true
	}
	if current, err := s.processStart(int(pid)); err != nil || current != start {
		return true
	}
	parents, err := s.processParents()
	if err != nil {
		return true
	}
	for child, parent := range parents {
		if parent != int(pid) {
			continue
		}
		// A child that ended during the scan is no server. A child whose command or start
		// cannot be read may be a new server.
		executable, args, err := s.processCommand(child)
		if err != nil {
			if _, err := s.processStart(child); errors.Is(err, platform.ErrProcessGone) {
				continue
			}
			return true
		}
		if filepath.Base(executable) != "koinon" || len(args) < 2 || args[1] != "mcp" {
			continue
		}
		started, err := s.processStartTime(child)
		if errors.Is(err, platform.ErrProcessGone) {
			continue
		}
		if err != nil || started.UnixMilli() >= proof-startUncertainty.Milliseconds() {
			return true
		}
	}
	return false
}

// pause waits d, or reports false when ctx ends first.
func pause(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// codexForeground proves the pane (provePane) and that its terminal gives input to the host:
// the host shares the pane process's terminal, it is in that terminal's foreground process
// group, and every other process in that group is an ancestor of the host, such as the
// pane's shell that waits for it (T1). A child of the host in the foreground, the 7638dc8
// case, is refused. It returns nil, provenPane's error, or errPaneUnproven.
func codexForeground(ctx context.Context, h hostTools, pid, start int64, socket, pane string) error {
	panePID, err := provenPane(ctx, h, pid, start, socket, pane)
	if err != nil {
		return err
	}
	if h.processGroups == nil {
		return errPaneUnproven
	}
	// One table read gives the groups and the parents of the same records (#758).
	groups, err := h.processGroups()
	if err != nil {
		return errPaneUnproven
	}
	parents := tableParents(groups)
	host, shell := groups[int(pid)], groups[panePID]
	if host.Terminal == 0 || host.Terminal != shell.Terminal || host.Foreground <= 0 || host.Group != host.Foreground {
		return errPaneUnproven
	}
	ancestors := map[int]bool{}
	for current := parents[int(pid)]; current > 1 && len(ancestors) < maxGrokAncestors; current = parents[current] {
		ancestors[current] = true
	}
	for member, g := range groups {
		if g.Group == host.Foreground && member != int(pid) && !ancestors[member] {
			return errPaneUnproven
		}
	}
	return nil
}

// codexScreen is a pane capture with attributes (capture-pane -e): each line raw and without
// its escape sequences.
type codexScreen struct{ raw, plain []string }

func readCodexScreen(screen string) codexScreen {
	raw := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	plain := make([]string, len(raw))
	for i, line := range raw {
		plain[i], _ = sgrText(line)
	}
	return codexScreen{raw, plain}
}

// composer is the index of the input line: the last line that starts with the prompt mark ›.
// Submitted prompts above it start with the same mark.
func (c codexScreen) composer() int {
	for i := len(c.plain) - 1; i >= 0; i-- {
		if strings.HasPrefix(c.plain[i], "›") {
			return i
		}
	}
	return -1
}

// codexRule reports whether line is a flush-left Codex composer border rule.
func codexRule(line string) bool {
	trimmed := strings.TrimRight(line, " \t")
	if len(trimmed) == 0 {
		return false
	}
	count := 0
	for _, r := range trimmed {
		if r != '─' {
			return false
		}
		count++
	}
	return count >= 8
}

func (c codexScreen) framed(i int) bool {
	return i > 0 && codexRule(c.plain[i-1])
}

// footer is the index of the first footer row below the composer at line i.
// Returns -1 when no valid footer is found, so the composer counts as not empty.
func (c codexScreen) footer(i int) int {
	end := len(c.plain) - 1
	for end > i && strings.TrimSpace(c.plain[end]) == "" {
		end--
	}
	framed := c.framed(i)
	isSep := func(line string) bool {
		return strings.TrimSpace(line) == "" || (framed && codexRule(line))
	}
	start := end
	for start-1 > i && !isSep(c.plain[start-1]) {
		start--
	}
	if end <= i || start-1 <= i {
		return -1
	}
	switch rows := end - start + 1; {
	case rows <= 2:
	case rows <= 4 && (strings.Contains(c.plain[end], codexShortcutHint) || codexWarningsMark.MatchString(strings.TrimSpace(c.plain[end]))):
	default:
		return -1
	}
	return start
}

// codexShortcutHint is the text of the footer's last row while the composer is empty.
const codexShortcutHint = "? for shortcuts"

// codexWarningsMark is the footer's last row when Codex has startup warnings and the composer
// holds text: the mark alone, right-aligned, without the hint (Codex CLI 0.172.0, #825).
var codexWarningsMark = regexp.MustCompile(`^⚠\s+[0-9]+ warnings? · f2 to view$`)

// composerText is the composer's text: the rest of the mark's line unless it is only the dim
// placeholder ("Ask Codex to do anything"), and every non-blank row down to the footer, also
// after blank rows. ok is false when the footer is not found.
func (c codexScreen) composerText(i int) (text string, ok bool) {
	footer := c.footer(i)
	if footer < 0 {
		return "", false
	}
	var parts []string
	_, rest, _ := strings.Cut(c.raw[i], "›")
	if first, typed := sgrText(rest); typed {
		parts = append(parts, strings.TrimSpace(first))
	}
	limit := footer
	if c.framed(i) && limit > i+1 && codexRule(c.plain[limit-1]) {
		limit--
	}
	for _, line := range c.plain[i+1 : limit] {
		if line = strings.TrimSpace(line); line != "" {
			parts = append(parts, line)
		}
	}
	return strings.Join(parts, "\n"), true
}

// empty reports whether the composer at line i holds no text.
func (c codexScreen) empty(i int) bool {
	text, ok := c.composerText(i)
	return ok && text == ""
}

// codexIdle reports whether the composer is empty and no running-turn status is above it.
// A streaming reply shows no status, so callers also require idle observed activity.
func codexIdle(screen string) bool {
	c := readCodexScreen(screen)
	i := c.composer()
	if i < 0 || !c.empty(i) {
		return false
	}
	framed := c.framed(i)
	for j := i - 1; j >= 0; j-- {
		raw := c.plain[j]
		line := strings.TrimSpace(raw)
		if line == "" || (framed && codexRule(raw)) {
			continue
		}
		if strings.Contains(line, "Working (") && strings.HasSuffix(line, "esc to interrupt)") {
			return false
		}
		break
	}
	return true
}

// codexDraft is the composer's text, or "" when it shows only the placeholder or cannot be read.
func codexDraft(screen string) string {
	c := readCodexScreen(screen)
	i := c.composer()
	if i < 0 {
		return ""
	}
	text, _ := c.composerText(i)
	return text
}

// block is the text of a submitted prompt that starts at line i with the mark: the rest of
// that line and the indented lines that follow it up to a blank or unindented line.
func (c codexScreen) block(i int) string {
	parts := []string{strings.TrimSpace(strings.TrimPrefix(c.plain[i], "›"))}
	for j := i + 1; j < len(c.plain) && strings.TrimSpace(c.plain[j]) != "" && strings.HasPrefix(c.plain[j], " "); j++ {
		parts = append(parts, strings.TrimSpace(c.plain[j]))
	}
	return strings.Join(parts, "\n")
}

// lastPrompt is the text of the latest submitted prompt above the composer, if any.
func (c codexScreen) lastPrompt() (string, bool) {
	i := c.composer()
	for j := i - 1; j >= 0; j-- {
		if strings.HasPrefix(c.plain[j], "›") {
			return c.block(j), true
		}
	}
	return "", false
}

// codexSubmitted reports whether the notice left the composer as a submitted prompt: the
// composer is empty again and the latest prompt above it is the notice. When the screen
// before typing already ended with the same notice, a new prompt must have been added.
func codexSubmitted(before, after, notice string) bool {
	c := readCodexScreen(after)
	i := c.composer()
	if i < 0 || !c.empty(i) {
		return false
	}
	last, found := c.lastPrompt()
	if !found || squeeze(last) != squeeze(notice) {
		return false
	}
	previous := readCodexScreen(before)
	if earlier, found := previous.lastPrompt(); found && squeeze(earlier) == squeeze(notice) {
		return c.prompts(notice) > previous.prompts(notice)
	}
	return true
}

// prompts counts the submitted prompts above the composer that are the notice.
func (c codexScreen) prompts(notice string) int {
	count := 0
	for j := c.composer() - 1; j >= 0; j-- {
		if strings.HasPrefix(c.plain[j], "›") && squeeze(c.block(j)) == squeeze(notice) {
			count++
		}
	}
	return count
}

// squeeze removes white space, so a line that Codex wraps compares equal to the typed text.
func squeeze(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, text)
}

// sgrText strips the escape sequences of a captured line, and reports whether any visible
// character is drawn without the dim attribute (SGR 2), the attribute of Codex's placeholder.
func sgrText(line string) (text string, undimmed bool) {
	var b strings.Builder
	dim := false
	for i := 0; i < len(line); {
		if line[i] == 0x1b && i+1 < len(line) && line[i+1] == '[' {
			end := i + 2
			for end < len(line) && (line[end] < 0x40 || line[end] > 0x7e) {
				end++
			}
			if end < len(line) && line[end] == 'm' {
				dim = sgrDim(line[i+2:end], dim)
			}
			i = end + 1
			continue
		}
		r, size := rune(line[i]), 1
		if line[i] >= 0x80 {
			r, size = utf8.DecodeRuneInString(line[i:])
		}
		b.WriteString(line[i : i+size])
		if !dim && !unicode.IsSpace(r) {
			undimmed = true
		}
		i += size
	}
	return b.String(), undimmed
}
