package core

import (
	"context"
	"runtime"
	"strconv"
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
	wakeNoticeRangeMarker   = " has waiting sequence range "
	wakeNoticeSuffix        = ". Read your Koinon inbox."
	wakeVerdictSuffixPrefix = " Decision verdicts "
	wakeCycleSuffixPrefix   = " Managed context-cycle request "
	wakeCycleSuffixTail     = ": answer it before other work."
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
// wake notice for the same inbox as notice with any sequence range and optional
// known suffixes, so a leftover draft from before a daemon restart can still be
// cleared and retried (#844, #888).
func agyWakeDraftMatchesNoticePrefix(screen codexScreen, notice string) bool {
	prefix, rest, ok := strings.Cut(notice, wakeNoticeRangeMarker)
	if !ok || !strings.Contains(rest, wakeNoticeSuffix) {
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
	firstStr, lastStr, ok := strings.Cut(rangePart, "-")
	if !ok || !validWakeSequenceRange(firstStr, lastStr) {
		return false
	}
	rem, ok := consumeWrappedLiteral(tailStr[dot:], wakeNoticeSuffix)
	if !ok {
		return false
	}
	if rem == "" {
		return true
	}
	if next, ok := consumeWrappedVerdictSuffix(rem); ok {
		rem = next
	}
	if rem == "" {
		return true
	}
	if next, ok := consumeWrappedCycleSuffix(rem); ok {
		rem = next
	}
	return rem == ""
}

// consumeWrappedLiteral matches literal at the start of s, allowing a single newline
// in s to represent either a mid-word wrap or a single space lost at a line wrap (#888).
func consumeWrappedLiteral(s, literal string) (string, bool) {
	i, j := 0, 0
	for j < len(literal) {
		if i >= len(s) {
			return "", false
		}
		if s[i] == '\n' {
			if i+1 < len(s) && s[i+1] == '\n' {
				return "", false
			}
			i++
			if literal[j] == ' ' {
				j++
			}
			continue
		}
		if s[i] != literal[j] {
			return "", false
		}
		i++
		j++
	}
	return s[i:], true
}

// consumeWrappedPositiveInt reads a canonical positive int64 from the start of s,
// allowing single newlines inside the digits from terminal wrapping (#888).
func consumeWrappedPositiveInt(s string) (string, bool) {
	i := 0
	var digits strings.Builder
	for i < len(s) {
		if s[i] == '\n' {
			if digits.Len() == 0 || i+1 >= len(s) || s[i+1] < '0' || s[i+1] > '9' {
				break
			}
			i++
			continue
		}
		if s[i] < '0' || s[i] > '9' {
			break
		}
		digits.WriteByte(s[i])
		i++
	}
	text := digits.String()
	v, err := strconv.ParseInt(text, 10, 64)
	if err != nil || v < 1 || strconv.FormatInt(v, 10) != text {
		return "", false
	}
	return s[i:], true
}

// consumeWrappedVerdictSuffix matches verdictNoticeSuffix (" Decision verdicts N, ...[ +M more].")
// across wrapped composer rows (#888). "+M more" is emitted only after all decisionNoticeIDs IDs.
func consumeWrappedVerdictSuffix(s string) (string, bool) {
	rem, ok := consumeWrappedLiteral(s, wakeVerdictSuffixPrefix)
	if !ok {
		return "", false
	}
	rem, ok = consumeWrappedPositiveInt(rem)
	if !ok {
		return "", false
	}
	count := 1
	for count < decisionNoticeIDs {
		next, ok := consumeWrappedLiteral(rem, ", ")
		if !ok {
			break
		}
		rem, ok = consumeWrappedPositiveInt(next)
		if !ok {
			return "", false
		}
		count++
	}
	if count == decisionNoticeIDs {
		if next, ok := consumeWrappedLiteral(rem, " +"); ok {
			rem, ok = consumeWrappedPositiveInt(next)
			if !ok {
				return "", false
			}
			rem, ok = consumeWrappedLiteral(rem, " more")
			if !ok {
				return "", false
			}
		}
	}
	return consumeWrappedLiteral(rem, ".")
}

// consumeWrappedCycleSuffix matches cycleNoticeSuffix (" Managed context-cycle request ID: answer it before other work.")
// across wrapped composer rows (#888). newCycleID emits 32 lowercase hex characters.
func consumeWrappedCycleSuffix(s string) (string, bool) {
	rem, ok := consumeWrappedLiteral(s, wakeCycleSuffixPrefix)
	if !ok {
		return "", false
	}
	colon := strings.IndexByte(rem, ':')
	if colon <= 0 {
		return "", false
	}
	id := strings.ReplaceAll(rem[:colon], "\n", "")
	if len(id) != 32 || strings.Contains(rem[:colon], "\n\n") {
		return "", false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", false
		}
	}
	return consumeWrappedLiteral(rem[colon:], wakeCycleSuffixTail)
}

// validWakeSequenceRange checks that firstStr-lastStr is a canonical positive int64
// range with first <= last, matching wakeNotice's "%d-%d" formatting (#844).
func validWakeSequenceRange(firstStr, lastStr string) bool {
	first, err := strconv.ParseInt(firstStr, 10, 64)
	if err != nil || first < 1 || strconv.FormatInt(first, 10) != firstStr {
		return false
	}
	last, err := strconv.ParseInt(lastStr, 10, 64)
	if err != nil || last < first || strconv.FormatInt(last, 10) != lastStr {
		return false
	}
	return true
}

// wakeAgy uses the same pane and foreground proof as the managed cycle. A fresh
// waiting observation defers, while a busy observation still reads the pane so an
// idle screen wins over a stuck status-line busy report (#919).
func (s *Store) wakeAgy(ctx context.Context, session Session, notice string) wakeResult {
	if !agyPaneWakeSupported() {
		return waiting("platform_unverified")
	}
	activity := s.sessionObservations(ctx, session)["activity"].Value
	if activity != nil && activity.State == "waiting" {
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
	// deadline right after typing) leaves its typed notice in the composer. Recognize
	// the current notice, the previous typed notice for this target, or after a restart
	// any canonical notice for the target's direct inbox or its currently held participant
	// inbox when no turn is running (#844).
	directSample := wakeNotice(wakeBatch{Session: Session{Family: session.Family, ID: session.ID}, First: 1, Last: 1})
	var participantSample string
	if session.HoldsAddress && session.Address != "" {
		participantSample = wakeNotice(wakeBatch{Session: Session{Family: session.Family, ID: participantPrefix + session.Address}, First: 1, Last: 1})
	}
	ownDraft := func(screen codexScreen) bool {
		_, left := agyFooter(screen)
		if left == "esc to cancel" {
			return false
		}
		return agyWakeDraftMatches(screen, notice) ||
			(prevNotice != "" && agyWakeDraftMatches(screen, prevNotice)) ||
			agyWakeDraftMatchesNoticePrefix(screen, notice) ||
			agyWakeDraftMatchesNoticePrefix(screen, directSample) ||
			(participantSample != "" && agyWakeDraftMatchesNoticePrefix(screen, participantSample))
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
