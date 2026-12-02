package core

import (
	"context"
	"runtime"
	"strings"
	"time"
)

// A pane wake needs time for the initial proof, read-back and receipt or cleanup.
const agyWakeTimeout = 12 * time.Second

func agyPaneWakeSupported() bool {
	return agyEvidencedPlatforms[runtime.GOOS]
}

func awaitAgyWake(ctx context.Context, target CycleTarget, check func(codexScreen) bool) bool {
	ctx, cancel := context.WithTimeout(ctx, agyKeyWait)
	defer cancel()
	return awaitAgy(ctx, target, check)
}

const (
	wakeNoticeRangeMarker = " has waiting sequence range "
	wakeNoticeSuffix      = ". Read your Koinon inbox."
)

// The composer trims wrapped row edges. Compare the literal interior of each row
// and account for a single notice space that may have fallen on the wrap.
func agyWakeDraftMatches(screen codexScreen, notice string) bool {
	draft, ok := agyComposer(screen)
	if !ok || len(draft.menu) != 0 || agyDialog(screen).dialog.Digest != "" || draft.text == "" {
		return false
	}
	for row := range strings.SplitSeq(draft.text, "\n") {
		rest, ok := strings.CutPrefix(notice, row)
		if !ok {
			return false
		}
		notice = strings.TrimPrefix(rest, " ")
	}
	return notice == ""
}

// agyWakeDraftMatchesNoticePrefix reports whether screen's composer holds a Koinon
// wake notice for the same inbox as notice with any sequence range, so a leftover
// draft from before a daemon restart can still be cleared and retried (#844).
func agyWakeDraftMatchesNoticePrefix(screen codexScreen, notice string) bool {
	prefix, rest, ok := strings.Cut(notice, wakeNoticeRangeMarker)
	if !ok || !strings.HasSuffix(rest, wakeNoticeSuffix) {
		return false
	}
	draft, ok := agyComposer(screen)
	if !ok || len(draft.menu) != 0 || agyDialog(screen).dialog.Digest != "" || draft.text == "" {
		return false
	}
	wantPrefix := prefix + wakeNoticeRangeMarker
	rows := strings.Split(draft.text, "\n")
	remPrefix := wantPrefix
	var tail strings.Builder
	for i, row := range rows {
		if remPrefix != "" {
			if len(row) <= len(remPrefix) {
				var matched bool
				remPrefix, matched = strings.CutPrefix(remPrefix, row)
				if !matched {
					return false
				}
				remPrefix = strings.TrimPrefix(remPrefix, " ")
				continue
			}
			after, matched := strings.CutPrefix(row, remPrefix)
			if !matched {
				return false
			}
			remPrefix = ""
			tail.WriteString(after)
			if i+1 < len(rows) {
				tail.WriteByte('\n')
			}
			continue
		}
		tail.WriteString(row)
		if i+1 < len(rows) {
			tail.WriteByte('\n')
		}
	}
	if remPrefix != "" {
		return false
	}
	tailStr := tail.String()
	dot := strings.IndexByte(tailStr, '.')
	if dot < 0 {
		return false
	}
	rangePart := strings.ReplaceAll(tailStr[:dot], "\n", "")
	first, last, ok := strings.Cut(rangePart, "-")
	if !ok || !allASCIIDigits(first) || !allASCIIDigits(last) {
		return false
	}
	wantSuffix := wakeNoticeSuffix
	for row := range strings.SplitSeq(tailStr[dot:], "\n") {
		var matched bool
		wantSuffix, matched = strings.CutPrefix(wantSuffix, row)
		if !matched {
			return false
		}
		wantSuffix = strings.TrimPrefix(wantSuffix, " ")
	}
	return wantSuffix == ""
}

func allASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// wakeAgy uses the same pane and foreground proof as the managed cycle. A fresh
// busy observation defers, but the screen can prove an idle pane after it goes stale.
func (s *Store) wakeAgy(ctx context.Context, session Session, notice string) wakeResult {
	if !agyPaneWakeSupported() {
		return waiting("platform_unverified")
	}
	activity := s.sessionObservations(ctx, session)["activity"].Value
	if activity != nil && (activity.State == "busy" || activity.State == "waiting") {
		return waiting("receiver_busy")
	}
	var t CycleTarget
	var executable string
	if err := s.db.QueryRowContext(ctx, `SELECT host_pid,host_start,tmux_socket,tmux_pane,tmux_path FROM sessions WHERE family='agy' AND id=?`,
		session.ID).Scan(&t.HostPID, &t.HostStart, &t.Socket, &t.Pane, &executable); err != nil {
		return waiting("agy_target_unavailable")
	}
	t.tools = s.hostTools(executable)
	checkMode := func() error {
		mode, err := t.tools.tmux(ctx, t.Socket, "display-message", "-p", "-t", t.Pane, "#{pane_in_mode}")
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
	unavailable := func(err error) wakeResult {
		if err == errPaneInMode {
			return waiting(errPaneInMode.Error())
		}
		return waiting(tmuxReason(err, "agy_target_unavailable"))
	}
	targetKey := Key{session.Family, session.ID}
	s.wake.mu.Lock()
	prevNotice := s.wake.lastAgyNotice[targetKey]
	s.wake.mu.Unlock()
	rememberTyped := func(text string) {
		s.wake.mu.Lock()
		if text == "" {
			delete(s.wake.lastAgyNotice, targetKey)
		} else {
			if s.wake.lastAgyNotice == nil {
				s.wake.lastAgyNotice = map[Key]string{}
			}
			s.wake.lastAgyNotice[targetKey] = text
		}
		s.wake.mu.Unlock()
	}
	idle := func(screen codexScreen) bool {
		return agyIdle(screen) && agyDialog(screen).dialog.Digest == ""
	}
	// A previous no-Enter attempt that could not clean up (for example copy mode or a
	// deadline right after typing) leaves its typed notice in the composer. Recognize either
	// the current notice or the previous typed notice for this target when no turn is running
	// so a later pass can erase it and retry even if a new message widened the range (#844).
	ownDraft := func(screen codexScreen) bool {
		_, left := agyFooter(screen)
		if left == "esc to cancel" {
			return false
		}
		return agyWakeDraftMatches(screen, notice) ||
			(prevNotice != "" && agyWakeDraftMatches(screen, prevNotice)) ||
			agyWakeDraftMatchesNoticePrefix(screen, notice)
	}
	// Busy panes need only the cheap pane proof and a capture. Only idle panes (or a
	// leftover own notice) proceed to the foreground proof, which reads the whole process table.
	if err := provePane(ctx, t.tools, t.HostPID, t.HostStart, t.Socket, t.Pane); err != nil {
		return unavailable(err)
	}
	if err := checkMode(); err != nil {
		return unavailable(err)
	}
	before, err := readAgy(ctx, t)
	if err != nil {
		return unavailable(err)
	}
	if !idle(before) && !ownDraft(before) {
		return waiting("receiver_busy")
	}

	// Every key requires a fresh foreground proof, capture and mode check.
	readForKey := func() (codexScreen, error) {
		if err := agyForeground(ctx, t.tools, t.HostPID, t.HostStart, t.Socket, t.Pane); err != nil {
			return codexScreen{}, err
		}
		screen, err := readAgy(ctx, t)
		if err != nil {
			return codexScreen{}, err
		}
		return screen, checkMode()
	}
	send := func(args ...string) error {
		_, err := t.tools.tmux(ctx, t.Socket, append([]string{"send-keys", "-t", t.Pane}, args...)...)
		return err
	}
	before, err = readForKey()
	if err != nil {
		return unavailable(err)
	}
	if ownDraft(before) {
		if send("C-u") != nil || !awaitAgyWake(ctx, t, agyEmpty) {
			return uncertain("pane_enter_not_sent")
		}
		rememberTyped("")
		before, err = readForKey()
		if err != nil {
			return unavailable(err)
		}
	}
	if !idle(before) {
		return waiting("receiver_busy")
	}
	matches := func(screen codexScreen) bool {
		return agyWakeDraftMatches(screen, notice)
	}
	noEnter := func() wakeResult {
		// As in agyCycle.erase, clear the composer only if it still shows our text.
		if screen, err := readForKey(); err == nil && matches(screen) && send("C-u") == nil && awaitAgyWake(ctx, t, agyEmpty) {
			rememberTyped("")
		}
		return uncertain("pane_enter_not_sent")
	}
	rememberTyped(notice)
	if send("-l", notice) != nil || !awaitAgyWake(ctx, t, matches) {
		return noEnter()
	}
	typed, err := readForKey()
	if err != nil || !matches(typed) {
		return noEnter()
	}
	if send("Enter") != nil {
		return uncertain("pane_submission_unconfirmed")
	}
	if awaitAgyWake(ctx, t, func(after codexScreen) bool { return agySubmitted(before, after, notice) }) {
		rememberTyped("")
		return accepted()
	}
	return uncertain("pane_submission_unconfirmed")
}
