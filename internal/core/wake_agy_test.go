package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/platform"
)

// attachAgyWakePane gives the wake worker the same synthetic host and screen as the cycle tests.
func attachAgyWakePane(t *testing.T, s *Store, receiver Session) *agyTerminal {
	t.Helper()
	pane := newAgyTerminal(t)
	target := pane.target()
	s.tmux = func(ctx context.Context, _ string, socket string, args ...string) (string, error) {
		i := slices.Index(args, "-t")
		if socket != target.Socket || i < 0 || i+1 >= len(args) || args[i+1] != target.Pane {
			t.Fatalf("tmux targeted %q %q", socket, args)
		}
		return target.tools.tmux(ctx, socket, args...)
	}
	s.processStart = target.tools.processStart
	s.processParent = target.tools.processParent
	s.processCommand = target.tools.processCommand
	s.processEnvironment = target.tools.processEnvironment
	s.processGroups = target.tools.processGroups
	s.wake.send = s.providerWake
	if _, err := fixtureExec(s, `UPDATE sessions SET host_pid=?,host_start=?,tmux_socket=?,tmux_pane=? WHERE family='agy' AND id=?`,
		target.HostPID, target.HostStart, target.Socket, target.Pane, receiver.ID); err != nil {
		t.Fatal(err)
	}
	return pane
}

func observeAgyWake(t *testing.T, s *Store, receiver Session, state string) {
	t.Helper()
	if err := s.Observe(context.Background(), Observation{Caller: Key{receiver.Family, receiver.ID},
		Activity: &ObservedValue{Source: "agy_statusline", At: s.now().UnixMilli(), State: state}}); err != nil {
		t.Fatal(err)
	}
}

func offerAgyWake(t *testing.T, s *Store, receiver Session) string {
	t.Helper()
	s.wake.mu.Lock()
	defer s.wake.mu.Unlock()
	notice, err := s.offerWake(context.Background(), Key{receiver.Family, receiver.ID})
	if err != nil {
		t.Fatal(err)
	}
	return notice
}

func TestAgyWakeIdlePane(t *testing.T) {
	for _, inbox := range []string{"session", "participant"} {
		t.Run(inbox, func(t *testing.T) {
			s, _, sender, receiver, message, clock := wakeFixture(t, "agy")
			ctx := context.Background()
			key := Key{receiver.Family, receiver.ID}
			if inbox == "participant" {
				if receiver.Address == "" {
					t.Fatal("session has no participant")
				}
				if _, err := s.Ack(ctx, key, message.Seq); err != nil {
					t.Fatal(err)
				}
				var err error
				message, err = s.Send(ctx, Key{sender.Family, sender.ID}, receiver.Address, "synthetic participant body")
				if err != nil {
					t.Fatal(err)
				}
				key.ID = participantKey(receiver.Address)
			}
			observeAgyWake(t, s, receiver, "busy")
			later(t, s, clock, observationFreshness["activity"]+time.Second, sender, receiver)
			if view := s.sessionObservations(ctx, receiver)["activity"]; view.Reason != "observation_stale" {
				t.Fatalf("expected stale activity, got %+v", view)
			}
			pane := attachAgyWakePane(t, s, receiver)

			step(t, s)
			notice := wakeNotice(wakeBatch{Session: Session{Family: key.Family, ID: key.ID}, First: message.Seq, Last: message.Seq})
			if !slices.Equal(pane.keys, []string{"-l " + notice, "Enter"}) || !slices.Equal(pane.said, []string{notice}) {
				t.Fatalf("keys %q, submitted %q", pane.keys, pane.said)
			}
			if row := messageRow(t, s, message.ID); row.state != "notified" || row.wake != "accepted" || row.notices != 1 {
				t.Fatalf("wake result: %+v", row)
			}
			if got := offerAgyWake(t, s, receiver); got != "" {
				t.Fatalf("Stop repeated the pane submission during its read wait: %q", got)
			}
		})
	}
}

func TestAgyWakeFreshActivityDefersWithoutBlockingStop(t *testing.T) {
	for _, state := range []string{"busy", "waiting"} {
		t.Run(state, func(t *testing.T) {
			s, _, _, receiver, message, clock := wakeFixture(t, "agy")
			pane := attachAgyWakePane(t, s, receiver)
			if state == "busy" {
				pane.running = true
			}
			observeAgyWake(t, s, receiver, state)
			step(t, s)
			if len(pane.keys) != 0 {
				t.Fatalf("keys %q while activity is %s", pane.keys, state)
			}
			if row := messageRow(t, s, message.ID); row.wake != "receiver_busy" || row.notices != 0 || row.next <= clock.UnixMilli() {
				t.Fatalf("wake did not back off: %+v", row)
			}
			if notice := offerAgyWake(t, s, receiver); notice == "" {
				t.Fatal("Stop offer blocked by pane backoff")
			}
			if row := messageRow(t, s, message.ID); row.wake != "stop_offered" || row.notices != 1 {
				t.Fatalf("Stop did not count once: %+v", row)
			}
		})
	}
}

func TestAgyWakeIdleScreenWinsOverRefreshingBusy(t *testing.T) {
	s, _, sender, receiver, message, clock := wakeFixture(t, "agy")
	pane := attachAgyWakePane(t, s, receiver)
	for range 5 {
		observeAgyWake(t, s, receiver, "busy")
		step(t, s)
		if row := messageRow(t, s, message.ID); row.state == "notified" {
			break
		}
		later(t, s, clock, wakeBusyPoll+time.Second, sender, receiver)
	}
	notice := wakeNotice(wakeBatch{Session: Session{Family: receiver.Family, ID: receiver.ID}, First: message.Seq, Last: message.Seq})
	if !slices.Equal(pane.keys, []string{"-l " + notice, "Enter"}) || !slices.Equal(pane.said, []string{notice}) {
		t.Fatalf("idle pane was not woken while agy_statusline kept refreshing busy: keys %q, submitted %q", pane.keys, pane.said)
	}
	if row := messageRow(t, s, message.ID); row.state != "notified" || row.wake != "accepted" || row.notices != 1 {
		t.Fatalf("wake result: %+v", row)
	}
}

func TestAgyWakeRequiresIdleScreen(t *testing.T) {
	for _, state := range []string{"running", "approval", "draft"} {
		t.Run(state, func(t *testing.T) {
			s, _, _, receiver, message, _ := wakeFixture(t, "agy")
			pane := attachAgyWakePane(t, s, receiver)
			switch state {
			case "running":
				pane.running = true
			case "approval":
				pane.dialog, pane.selected = true, "1"
			case "draft":
				pane.input = "synthetic draft"
			}
			groups := s.processGroups
			groupReads := 0
			s.processGroups = func() (map[int]platform.ProcessGroup, error) {
				groupReads++
				return groups()
			}
			before := pane.screen()
			step(t, s)
			if len(pane.keys) != 0 || pane.screen() != before {
				t.Fatalf("the %s pane was touched: keys %q", state, pane.keys)
			}
			if groupReads != 0 {
				t.Fatalf("the %s pane required %d full process table reads", state, groupReads)
			}
			if row := messageRow(t, s, message.ID); row.wake != "receiver_busy" || row.notices != 0 {
				t.Fatalf("busy pane result: %+v", row)
			}
		})
	}
}

func TestAgyWakeChecksNoticeAndPaneBeforeEnter(t *testing.T) {
	for _, fault := range []string{"read-back mismatch", "changed spacing", "changed pane", "changed draft", "copy mode after typing", "unconfirmed Enter"} {
		t.Run(fault, func(t *testing.T) {
			s, _, _, receiver, message, clock := wakeFixture(t, "agy")
			pane := attachAgyWakePane(t, s, receiver)
			tmux := s.tmux
			capturesAfterKeys := 0
			s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
				if fault == "copy mode after typing" && len(pane.keys) > 0 && args[0] == "display-message" && slices.Contains(args, "#{pane_in_mode}") {
					return "1\n", nil
				}
				out, err := tmux(ctx, executable, socket, args...)
				switch {
				case args[0] == "send-keys" && len(args) > 4 && fault == "read-back mismatch":
					pane.input = "synthetic changed input"
				case args[0] == "send-keys" && len(args) > 4 && fault == "changed spacing":
					pane.input = strings.Replace(pane.input, "Koinon inbox", "Koinon  inbox", 1)
				case args[0] == "send-keys" && len(args) > 4 && fault == "changed pane":
					pane.start++
				case args[0] == "capture-pane" && len(pane.keys) == 1 && fault == "changed draft":
					capturesAfterKeys++
					if capturesAfterKeys == 2 {
						out = strings.ReplaceAll(out, pane.input, "synthetic changed draft")
					}
				case args[0] == "send-keys" && slices.Contains(args, "Enter") && fault == "unconfirmed Enter":
					pane.said = nil
				}
				return out, err
			}

			step(t, s)
			row := messageRow(t, s, message.ID)
			if fault == "unconfirmed Enter" {
				if len(pane.keys) != 2 || pane.keys[1] != "Enter" || row.wake != "pane_submission_unconfirmed" ||
					row.state != "uncertain" || row.notices != 1 || row.next != clock.Add(readWait(1)).UnixMilli() {
					t.Fatalf("keys %q, result %+v", pane.keys, row)
				}
				if notice := offerAgyWake(t, s, receiver); notice != "" {
					t.Fatalf("Stop repeated an unconfirmed Enter: %q", notice)
				}
				return
			}
			wantKeys := 1
			if fault == "changed draft" {
				wantKeys = 2
			}
			if len(pane.keys) != wantKeys || !strings.HasPrefix(pane.keys[0], "-l Koinon inbox") || len(pane.said) != 0 {
				t.Fatalf("keys %q, submitted %q", pane.keys, pane.said)
			}
			if row.wake != "pane_enter_not_sent" || row.state != "uncertain" ||
				row.notices != 0 || row.next != clock.Add(wakeBackoff(1)).UnixMilli() {
				t.Fatalf("no-Enter result: %+v", row)
			}
			if fault == "changed draft" {
				if pane.keys[1] != "C-u" || pane.input != "" {
					t.Fatalf("draft was not erased: keys %q, input %q", pane.keys, pane.input)
				}
				*clock = clock.Add(wakeBackoff(1) + time.Second)
				step(t, s)
				if after := messageRow(t, s, message.ID); after.wake != "accepted" || after.notices != 1 {
					t.Fatalf("retry after cleanup did not submit: keys %q, result %+v", pane.keys, after)
				}
				return
			}
			if notice := offerAgyWake(t, s, receiver); notice == "" {
				t.Fatal("Stop offer blocked after pane_enter_not_sent")
			}
			if after := messageRow(t, s, message.ID); after.wake != "stop_offered" || after.notices != 1 {
				t.Fatalf("Stop did not use the first notice: %+v", after)
			}
		})
	}
}

func TestAgyWakeLeavesCopyModeAlone(t *testing.T) {
	s, _, _, receiver, message, _ := wakeFixture(t, "agy")
	pane := attachAgyWakePane(t, s, receiver)
	tmux := s.tmux
	captures := 0
	s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		if args[0] == "display-message" && slices.Contains(args, "#{pane_in_mode}") {
			return "1\n", nil
		}
		if args[0] == "capture-pane" {
			captures++
		}
		return tmux(ctx, executable, socket, args...)
	}
	step(t, s)
	if row := messageRow(t, s, message.ID); captures != 0 || len(pane.keys) != 0 || row.wake != "pane_in_mode" || row.notices != 0 {
		t.Fatalf("copy mode captures %d, keys %q, result %+v", captures, pane.keys, row)
	}
	if notice := offerAgyWake(t, s, receiver); notice == "" {
		t.Fatal("copy mode blocked the Stop offer")
	}
}

func TestAgyWakeHasTimeForReadBackAndReceipt(t *testing.T) {
	s, _, _, receiver, message, _ := wakeFixture(t, "agy")
	pane := attachAgyWakePane(t, s, receiver)
	tmux := s.tmux
	var proofTime, draftTime, receiptTime time.Duration
	s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		if args[0] == "capture-pane" {
			deadline, _ := ctx.Deadline()
			remaining := time.Until(deadline)
			switch len(pane.keys) {
			case 0:
				proofTime = remaining
			case 1:
				if draftTime == 0 {
					draftTime = remaining
				}
			case 2:
				receiptTime = remaining
			}
		}
		return tmux(ctx, executable, socket, args...)
	}
	step(t, s)
	if proofTime <= 3*time.Second || draftTime <= 0 || draftTime > agyKeyWait ||
		receiptTime <= 0 || receiptTime > agyKeyWait {
		t.Fatalf("wake budgets: proof %s, draft %s, receipt %s", proofTime, draftTime, receiptTime)
	}
	if row := messageRow(t, s, message.ID); row.wake != "accepted" {
		t.Fatalf("wake with separate read budget: %+v", row)
	}
}

func TestAgyWakeUnsupportedPlatformLeavesStopDue(t *testing.T) {
	s, _, sender, receiver, message, _ := wakeFixture(t, "agy")
	pane := attachAgyWakePane(t, s, receiver)
	participant, err := s.Send(context.Background(), Key{sender.Family, sender.ID}, receiver.Address, "synthetic participant body")
	if err != nil {
		t.Fatal(err)
	}
	agyEvidencedPlatforms = nil // The fixture restores the platform map.
	if result := s.providerWake(context.Background(), receiver, "synthetic notice"); result != waiting("platform_unverified") {
		t.Fatalf("platform result: %+v", result)
	}
	beforeSession, beforeParticipant := messageRow(t, s, message.ID), messageRow(t, s, participant.ID)
	step(t, s)
	if len(pane.keys) != 0 || messageRow(t, s, message.ID) != beforeSession || messageRow(t, s, participant.ID) != beforeParticipant {
		t.Fatalf("worker touched Stop-only platform inboxes, keys %q", pane.keys)
	}
	for _, id := range []int64{message.ID, participant.ID} {
		if notice := offerAgyWake(t, s, receiver); notice == "" {
			t.Fatalf("no Stop offer for %d on unsupported platform", id)
		}
	}
}

func TestAgyWakeReadsWrappedNotice(t *testing.T) {
	s, _, _, receiver, message, _ := wakeFixture(t, "agy")
	pane := attachAgyWakePane(t, s, receiver)
	notice := wakeNotice(wakeBatch{Session: receiver, First: message.Seq, Last: message.Seq})
	wrap := notice[:50] + "\n  " + notice[50:]
	tmux := s.tmux
	s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		out, err := tmux(ctx, executable, socket, args...)
		if args[0] == "capture-pane" {
			out = strings.ReplaceAll(out, notice, wrap)
		}
		return out, err
	}
	step(t, s)
	if !slices.Equal(pane.said, []string{notice}) {
		t.Fatalf("submitted %q", pane.said)
	}
	if row := messageRow(t, s, message.ID); row.state != "notified" || row.wake != "accepted" || row.notices != 1 {
		t.Fatalf("wrapped wake result: %+v", row)
	}
}

func TestAgyWakeWorkerLeavesStopOnlyTargetsDue(t *testing.T) {
	s, _, sender, receiver, message, _ := wakeFixture(t, "agy")
	participant, err := s.Send(context.Background(), Key{sender.Family, sender.ID}, receiver.Address, "synthetic participant body")
	if err != nil {
		t.Fatal(err)
	}
	beforeSession, beforeParticipant := messageRow(t, s, message.ID), messageRow(t, s, participant.ID)
	calls := countingWake(s, waiting("agy_target_unavailable"))
	step(t, s)
	if *calls != 0 || messageRow(t, s, message.ID) != beforeSession || messageRow(t, s, participant.ID) != beforeParticipant {
		t.Fatalf("worker touched Stop-only inboxes: %d adapter calls", *calls)
	}
	for _, id := range []int64{message.ID, participant.ID} {
		if notice := offerAgyWake(t, s, receiver); notice == "" {
			t.Fatalf("no Stop offer for %d", id)
		}
		if row := messageRow(t, s, id); row.wake != "stop_offered" || row.notices != 1 {
			t.Fatalf("Stop result for %d: %+v", id, row)
		}
	}
}

// A slow pane wake releases wake.mu during adapter I/O so another session's Stop hook
// (and a Stop call on the same session) return without waiting for the pane wake (#844).
func TestAgyWakeDoesNotHoldWakeLockDuringPaneIO(t *testing.T) {
	s, _, sender, slowReceiver, message, clock := wakeFixture(t, "agy")
	ctx := context.Background()
	attachAgyWakePane(t, s, slowReceiver)
	otherReceiver, err := s.Register(ctx, Registration{Family: "agy", ID: "synthetic-other-agy", Directory: t.TempDir(), TTLSeconds: 3600})
	if err != nil {
		t.Fatal(err)
	}
	otherMsg, err := s.Send(ctx, Key{sender.Family, sender.ID}, otherReceiver.Name, "synthetic stop body")
	if err != nil {
		t.Fatal(err)
	}
	inSend := make(chan struct{})
	release := make(chan struct{})
	s.wake.send = func(ctx context.Context, target Session, notice string) wakeResult {
		if target.ID == slowReceiver.ID {
			close(inSend)
			<-release
			return accepted()
		}
		return waiting("receiver_busy")
	}
	stepDone := make(chan error, 1)
	go func() { stepDone <- s.wakeStep(ctx) }()

	select {
	case <-inSend:
	case <-time.After(2 * time.Second):
		t.Fatal("slow pane wake never entered send")
	}

	stopDone := make(chan string, 1)
	go func() { stopDone <- offerAgyWake(t, s, otherReceiver) }()
	select {
	case notice := <-stopDone:
		if notice == "" {
			t.Fatal("Stop offer for other session returned empty during pane wake")
		}
	case <-time.After(500 * time.Millisecond):
		close(release)
		t.Fatal("Stop offer blocked on wake.mu while pane wake was in flight")
	}

	// Advance past wakeBackoff(1) while the slow send is still in flight: inFlight
	// must still prevent a duplicate Stop offer for the same session.
	*clock = clock.Add(wakeBackoff(1) + time.Millisecond)
	sameStopDone := make(chan string, 1)
	go func() { sameStopDone <- offerAgyWake(t, s, slowReceiver) }()
	select {
	case notice := <-sameStopDone:
		if notice != "" {
			t.Fatalf("Stop offer repeated in-flight pane claim: %q", notice)
		}
	case <-time.After(500 * time.Millisecond):
		close(release)
		t.Fatal("Stop offer for same session blocked on wake.mu while pane wake was in flight")
	}

	close(release)
	if err := <-stepDone; err != nil {
		t.Fatalf("wakeStep: %v", err)
	}
	if row := messageRow(t, s, message.ID); row.state != "notified" || row.wake != "accepted" || row.notices != 1 {
		t.Fatalf("slow receiver result: %+v", row)
	}
	if row := messageRow(t, s, otherMsg.ID); row.wake != "stop_offered" || row.notices != 1 {
		t.Fatalf("other receiver Stop result: %+v", row)
	}
}

// Native Antigravity CLI 1.5.22 Linux captures prove wrapped drafts, bare composer after C-u,
// wrapped submitted prompts, and banner-free scrollback receipts (#844).
func TestAgyWakeNativeCapturedScreens(t *testing.T) {
	readCapture := func(name string) codexScreen {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("testdata", "agy-screens", name))
		if err != nil {
			t.Fatal(err)
		}
		return readCodexScreen(string(data))
	}
	const wrappedNotice = `Koinon inbox "agy":"participant:synthetic-fixture" has waiting sequence range 1-2. Read your Koinon inbox.`

	wrappedDraft := readCapture("wake-wrapped-draft.ansi")
	if !agyWakeDraftMatches(wrappedDraft, wrappedNotice) {
		t.Fatal("native wrapped draft did not match notice")
	}
	if agyIdle(wrappedDraft) {
		t.Fatal("native wrapped draft counted as idle")
	}

	afterCtrlU := readCapture("wake-after-ctrl-u.ansi")
	if !agyEmpty(afterCtrlU) || !agyIdle(afterCtrlU) {
		t.Fatal("native screen after C-u did not count as empty and idle")
	}

	wrappedSubmitted := readCapture("wake-wrapped-submitted.ansi")
	if !agySubmitted(afterCtrlU, wrappedSubmitted, wrappedNotice) {
		t.Fatal("native wrapped submitted prompt was not recognized as receipt")
	}

	noBanner := readCapture("wake-no-banner.ansi")
	if agyBanner(noBanner) != -1 {
		t.Fatalf("expected banner-free scrollback fixture, got banner at line %d", agyBanner(noBanner))
	}
	const noBannerPrompt = "Run this exact single command with no wrapper or chaining: git apply --unsafe-paths --directory=directory /tmp/synthetic-workspace/review.patch"
	if got := agyPrompts(noBanner, noBannerPrompt); got != 1 {
		t.Fatalf("banner-free prompt count = %d, want 1", got)
	}
	if !agySubmitted(afterCtrlU, noBanner, noBannerPrompt) {
		t.Fatal("banner-free submitted prompt was not recognized as receipt")
	}
}

// When copy mode or a deadline leaves the wake's own notice in the composer, a later pass
// recognizes it, erases it with C-u, and delivers the notice instead of staying receiver_busy (#844).
func TestAgyWakeRecoversLeftoverOwnNotice(t *testing.T) {
	s, _, sender, receiver, message, clock := wakeFixture(t, "agy")
	pane := attachAgyWakePane(t, s, receiver)
	tmux := s.tmux
	inCopyMode := false
	s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		if inCopyMode && args[0] == "display-message" && slices.Contains(args, "#{pane_in_mode}") {
			return "1\n", nil
		}
		out, err := tmux(ctx, executable, socket, args...)
		if args[0] == "send-keys" && len(args) > 4 && len(pane.keys) == 1 {
			// Enter copy mode right after the first literal typing so cleanup cannot run.
			inCopyMode = true
		}
		return out, err
	}

	step(t, s)
	if row := messageRow(t, s, message.ID); row.state != "uncertain" || row.wake != "pane_enter_not_sent" || row.notices != 0 {
		t.Fatalf("first pass with copy mode after typing: %+v", row)
	}
	if pane.input == "" || len(pane.said) != 0 {
		t.Fatalf("expected leftover own notice in composer, input=%q said=%q", pane.input, pane.said)
	}

	// A new unread message widens the due range from 1-1 to 1-2 before the retry.
	second, err := s.Send(context.Background(), Key{sender.Family, sender.ID}, receiver.Name, "new synthetic unread message")
	if err != nil {
		t.Fatal(err)
	}
	inCopyMode = false
	*clock = clock.Add(wakeBackoff(1) + time.Millisecond)
	step(t, s)
	if row := messageRow(t, s, message.ID); row.state != "notified" || row.wake != "accepted" || row.notices != 1 {
		t.Fatalf("recovery pass failed for first message: keys=%q result=%+v", pane.keys, row)
	}
	if row := messageRow(t, s, second.ID); row.state != "notified" || row.wake != "accepted" || row.notices != 1 {
		t.Fatalf("recovery pass failed for second message: keys=%q result=%+v", pane.keys, row)
	}
	if !slices.Contains(pane.keys, "C-u") || len(pane.said) != 1 || !strings.Contains(pane.said[0], "1-2") {
		t.Fatalf("expected C-u recovery and one 1-2 submission, keys=%q said=%q", pane.keys, pane.said)
	}
}

// ChooseHolder waits for an in-flight wake targeting the participant or its current holder
// before switching holders, without blocking unrelated sessions (#844).
func TestAgyWakeChooseHolderWaitsForInFlightSend(t *testing.T) {
	s, _, sender, holder, _, _ := wakeFixture(t, "agy")
	ctx := context.Background()
	if holder.Address == "" {
		t.Fatal("fixture holder has no participant address")
	}
	if _, err := s.Ack(ctx, Key{holder.Family, holder.ID}, 1); err != nil {
		t.Fatal(err)
	}
	successor := joinAs(t, s, "agy", "synthetic-successor", holder.Repository, holder.Role)
	attachAgyWakePane(t, s, holder)
	if _, err := s.Send(ctx, Key{sender.Family, sender.ID}, holder.Address, "for participant"); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	s.wake.send = func(context.Context, Session, string) wakeResult {
		close(started)
		<-release
		return accepted()
	}
	wakeDone := make(chan error, 1)
	go func() { wakeDone <- s.wakeStep(ctx) }()
	<-started

	chooseDone := make(chan error, 1)
	go func() {
		chooseDone <- s.ChooseHolder(ctx, holder.Address, Key{successor.Family, successor.ID}, successor.Revision)
	}()
	select {
	case err := <-chooseDone:
		close(release)
		t.Fatalf("ChooseHolder completed while holder wake was in flight: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := <-wakeDone; err != nil {
		t.Fatalf("wakeStep: %v", err)
	}
	if err := <-chooseDone; err != nil {
		t.Fatalf("ChooseHolder: %v", err)
	}
}

// Register waits for an in-flight wake targeting a participant or its current holder before
// same-host succession retires and replaces the holder (#844).
func TestAgyWakeRegisterSameHostSuccessorWaitsForInFlightSend(t *testing.T) {
	enableAgyTestPlatform(t)
	s, h, advance := successionStore(t)
	ctx := context.Background()
	repo := namedRepo(t, "koinon")
	h.set(100, 7)
	sender := joinAs(t, s, "claude", "synthetic-sender", repo, "")
	holder := arrive(t, s, arrival{family: "agy", id: "synthetic-holder-1", repo: repo, pid: 100, pane: "%1", toolCall: true})
	if !holder.HoldsAddress || holder.Address == "" {
		t.Fatalf("holder does not hold participant address: %+v", holder)
	}
	advance(31 * time.Second)
	if _, err := s.Send(ctx, Key{sender.Family, sender.ID}, holder.Address, "for participant"); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	s.wake.send = func(context.Context, Session, string) wakeResult {
		close(started)
		<-release
		return accepted()
	}
	wakeDone := make(chan error, 1)
	go func() { wakeDone <- s.wakeStep(ctx) }()
	select {
	case <-started:
	case err := <-wakeDone:
		t.Fatalf("wakeStep finished without starting delivery: %v", err)
	}

	launch, err := s.CreateLaunch(ctx, LaunchTarget{Family: "agy", Directory: repo, CLI: "/synthetic/cli", HostPID: 100})
	if err != nil {
		close(release)
		t.Fatal(err)
	}
	type regResult struct {
		s   Session
		err error
	}
	regDone := make(chan regResult, 1)
	go func() {
		next, err := s.Register(ctx, Registration{
			Family:     "agy",
			ID:         "synthetic-holder-2",
			Repository: repo,
			Directory:  repo,
			TTLSeconds: 900,
			LaunchID:   launch,
			Ancestors:  []int{100},
			ToolCall:   true,
			Tmux:       &TmuxPane{Socket: "/synthetic/tmux/default", Pane: "%1"},
		})
		regDone <- regResult{next, err}
	}()
	select {
	case got := <-regDone:
		close(release)
		t.Fatalf("Register completed while holder wake was in flight: %+v err=%v", got.s, got.err)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if err := <-wakeDone; err != nil {
		t.Fatalf("wakeStep: %v", err)
	}
	got := <-regDone
	if got.err != nil {
		t.Fatalf("Register: %v", got.err)
	}
	if !got.s.HoldsAddress || got.s.Address != holder.Address {
		t.Fatalf("successor did not take address: %+v", got.s)
	}
	wantSuccession(t, got.s, "succeeded", "same_host", holder.Name)
}

// stepCompaction defers while a Codex pane wake is in flight for the same session so
// /compact and the wake notice never interleave in one pane (#844).
func TestCompactionDefersWhileCodexWakeInFlight(t *testing.T) {
	f := newCompactFixture(t)
	ctx := context.Background()
	sender := joinAs(t, f.s, "claude", "synthetic-sender", f.repo, "")
	target, _, err := f.s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var targetName string
	for _, s := range target {
		if s.Family == f.k.Family && s.ID == f.k.ID {
			targetName = s.Name
		}
	}
	if targetName == "" {
		t.Fatalf("codex fixture session %+v not found", f.k)
	}
	// Enter compact_waiting without immediately compacting.
	f.adapter.pane = PaneState{Seen: "turn_running"}
	f.now(t, 800)
	f.step(t)
	if v := f.status(t, f.k); v == nil || v.State != cycleCompactWaiting {
		t.Fatalf("expected compact_waiting, got %+v", v)
	}
	inspectBefore := f.compactor.count("inspect")

	// Queue a message for the Codex session and hold its wake in flight.
	if _, err := f.s.Send(ctx, Key{sender.Family, sender.ID}, targetName, "synthetic wake during compaction"); err != nil {
		t.Fatal(err)
	}
	inSend, release := make(chan struct{}), make(chan struct{})
	f.s.wake.send = func(context.Context, Session, string) wakeResult {
		close(inSend)
		<-release
		return accepted()
	}
	wakeDone := make(chan error, 1)
	go func() { wakeDone <- f.s.wakeStep(ctx) }()
	select {
	case <-inSend:
	case <-time.After(2 * time.Second):
		t.Fatal("codex wake never entered send")
	}

	// Even with an idle pane, stepCompaction must defer while the wake is in flight.
	f.adapter.pane = PaneState{Idle: true}
	f.step(t)
	if v := f.status(t, f.k); v == nil || v.State != cycleCompactWaiting || f.compactor.count("inspect") != inspectBefore || f.compactor.count("enter") != 0 {
		close(release)
		t.Fatalf("compaction ran during in-flight wake: %+v calls=%v", v, f.compactor.calls)
	}

	close(release)
	if err := <-wakeDone; err != nil {
		t.Fatalf("wakeStep: %v", err)
	}
	// On the next tick after the wake finishes, compaction proceeds normally.
	f.step(t)
	if v := f.status(t, f.k); v == nil || v.State != cycleCompactSent || f.compactor.count("enter") != 1 {
		t.Fatalf("compaction did not proceed after wake finished: %+v calls=%v", v, f.compactor.calls)
	}
}

// markPurge waits for an in-flight wake on the session before retiring it and drops any
// remembered Antigravity draft entry (#844).
func TestMarkPurgeWaitsForInFlightWake(t *testing.T) {
	s, _, _, receiver, _, _ := wakeFixture(t, "agy")
	ctx := context.Background()
	attachAgyWakePane(t, s, receiver)
	key := Key{receiver.Family, receiver.ID}
	s.wake.mu.Lock()
	if s.wake.lastAgyNotice == nil {
		s.wake.lastAgyNotice = map[Key]string{}
	}
	s.wake.lastAgyNotice[key] = "prior-notice"
	s.wake.mu.Unlock()

	started, release := make(chan struct{}), make(chan struct{})
	s.wake.send = func(context.Context, Session, string) wakeResult {
		close(started)
		<-release
		return accepted()
	}
	wakeDone := make(chan error, 1)
	go func() { wakeDone <- s.wakeStep(ctx) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("wake never entered send")
	}

	purgeDone := make(chan error, 1)
	go func() { purgeDone <- s.markPurge(ctx, key, receiver.Revision, true) }()
	select {
	case err := <-purgeDone:
		close(release)
		t.Fatalf("markPurge completed while wake was in flight: %v", err)
	case <-time.After(150 * time.Millisecond):
	}

	close(release)
	if err := <-wakeDone; err != nil {
		t.Fatalf("wakeStep: %v", err)
	}
	if err := <-purgeDone; err != nil {
		t.Fatalf("markPurge: %v", err)
	}
	s.wake.mu.Lock()
	_, leftover := s.wake.lastAgyNotice[key]
	s.wake.mu.Unlock()
	if leftover {
		t.Fatal("markPurge did not drop lastAgyNotice for retired session")
	}
}

// A leftover Antigravity wake draft is recognized by its fixed notice prefix after a daemon
// restart (empty in-memory lastAgyNotice), and retiring a session drops lastAgyNotice (#844).
func TestAgyWakeRecoversLeftoverNoticeAfterRestart(t *testing.T) {
	// Verify native wrapped draft prefix matching across widened ranges, rejecting other text.
	data, err := os.ReadFile(filepath.Join("testdata", "agy-screens", "wake-wrapped-draft.ansi"))
	if err != nil {
		t.Fatal(err)
	}
	wrappedDraft := readCodexScreen(string(data))
	const widenedNotice = `Koinon inbox "agy":"participant:synthetic-fixture" has waiting sequence range 1-9. Read your Koinon inbox.`
	const otherSessionNotice = `Koinon inbox "agy":"participant:other-session" has waiting sequence range 1-2. Read your Koinon inbox.`
	if !agyWakeDraftMatchesNoticePrefix(wrappedDraft, widenedNotice) {
		t.Fatal("native wrapped draft did not match widened notice prefix")
	}
	if agyWakeDraftMatchesNoticePrefix(wrappedDraft, otherSessionNotice) {
		t.Fatal("native wrapped draft matched a different session's notice prefix")
	}

	s, _, sender, receiver, message, clock := wakeFixture(t, "agy")
	ctx := context.Background()
	pane := attachAgyWakePane(t, s, receiver)
	tmux := s.tmux
	inCopyMode := false
	s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		if inCopyMode && args[0] == "display-message" && slices.Contains(args, "#{pane_in_mode}") {
			return "1\n", nil
		}
		out, err := tmux(ctx, executable, socket, args...)
		if args[0] == "send-keys" && len(args) > 4 && len(pane.keys) == 1 {
			inCopyMode = true
		}
		return out, err
	}

	step(t, s)
	if row := messageRow(t, s, message.ID); row.state != "uncertain" || row.wake != "pane_enter_not_sent" || row.notices != 0 {
		t.Fatalf("first pass with copy mode after typing: %+v", row)
	}

	// Simulate daemon restart: drop all in-memory lastAgyNotice state.
	s.wake.mu.Lock()
	s.wake.lastAgyNotice = nil
	s.wake.mu.Unlock()

	second, err := s.Send(ctx, Key{sender.Family, sender.ID}, receiver.Name, "message after restart")
	if err != nil {
		t.Fatal(err)
	}
	inCopyMode = false
	*clock = clock.Add(wakeBackoff(1) + time.Millisecond)
	step(t, s)
	if row := messageRow(t, s, message.ID); row.state != "notified" || row.wake != "accepted" || row.notices != 1 {
		t.Fatalf("post-restart recovery failed for first message: keys=%q result=%+v", pane.keys, row)
	}
	if row := messageRow(t, s, second.ID); row.state != "notified" || row.wake != "accepted" || row.notices != 1 {
		t.Fatalf("post-restart recovery failed for second message: keys=%q result=%+v", pane.keys, row)
	}
	if !slices.Contains(pane.keys, "C-u") || len(pane.said) != 1 || !strings.Contains(pane.said[0], "1-2") {
		t.Fatalf("expected C-u recovery and 1-2 submission after restart, keys=%q said=%q", pane.keys, pane.said)
	}

	// Retiring a session via Mutate also drops lastAgyNotice.
	key := Key{receiver.Family, receiver.ID}
	s.wake.mu.Lock()
	s.wake.lastAgyNotice = map[Key]string{key: "leftover"}
	s.wake.mu.Unlock()
	if _, err := s.Mutate(ctx, Mutation{Family: receiver.Family, ID: receiver.ID, IfRevision: receiver.Revision}, true); err != nil {
		t.Fatalf("Mutate retire: %v", err)
	}
	s.wake.mu.Lock()
	_, leftover := s.wake.lastAgyNotice[key]
	s.wake.mu.Unlock()
	if leftover {
		t.Fatal("Mutate retire did not drop lastAgyNotice for retired session")
	}
}

// A non-canonical or backwards sequence range in the composer is never generated by
// wakeNotice and must not be erased as a leftover wake draft (finding 844-N1, #844).
func TestAgyWakeRejectsInvalidLeftoverRanges(t *testing.T) {
	for _, badRange := range []string{"3-2", "0-1", "01-02", "1-02"} {
		t.Run(badRange, func(t *testing.T) {
			s, _, _, receiver, message, _ := wakeFixture(t, "agy")
			pane := attachAgyWakePane(t, s, receiver)
			pane.input = `Koinon inbox "agy":"` + receiver.ID + `" has waiting sequence range ` + badRange + `. Read your Koinon inbox.`

			step(t, s)
			if row := messageRow(t, s, message.ID); row.state != "waiting" || row.wake != "receiver_busy" || row.notices != 0 {
				t.Fatalf("invalid range %q should defer receiver_busy, got %+v keys=%q", badRange, row, pane.keys)
			}
			if len(pane.keys) != 0 {
				t.Fatalf("invalid range %q erased composer: keys=%q", badRange, pane.keys)
			}
		})
	}
}

// After losing in-memory lastAgyNotice, a leftover direct-inbox notice in the holder's
// pane is cleared before delivering a participant-inbox wake, while a notice for another
// session or an unheld participant is left untouched (finding 844-N2, #844).
func TestAgyWakeClearsDirectLeftoverForParticipantWake(t *testing.T) {
	s, _, sender, receiver, directMsg, _ := wakeFixture(t, "agy")
	ctx := context.Background()
	if !receiver.HoldsAddress || receiver.Address == "" {
		t.Fatalf("fixture receiver does not hold participant address: %+v", receiver)
	}
	pane := attachAgyWakePane(t, s, receiver)
	// Direct message was handled, leaving a genuine direct-inbox draft in the pane and no in-memory map.
	if _, err := s.Ack(ctx, Key{receiver.Family, receiver.ID}, directMsg.Seq); err != nil {
		t.Fatal(err)
	}
	directNotice := wakeNotice(wakeBatch{Session: receiver, First: directMsg.Seq, Last: directMsg.Seq})
	pane.input = directNotice
	s.wake.mu.Lock()
	s.wake.lastAgyNotice = nil
	s.wake.mu.Unlock()

	partMsg, err := s.Send(ctx, Key{sender.Family, sender.ID}, receiver.Address, "synthetic participant message")
	if err != nil {
		t.Fatal(err)
	}
	step(t, s)
	if row := messageRow(t, s, partMsg.ID); row.state != "notified" || row.wake != "accepted" || row.notices != 1 {
		t.Fatalf("participant wake blocked by direct leftover draft: %+v keys=%q", row, pane.keys)
	}
	if !slices.Contains(pane.keys, "C-u") || len(pane.said) != 1 || !strings.Contains(pane.said[0], participantPrefix+receiver.Address) {
		t.Fatalf("expected C-u and participant notice submission, keys=%q said=%q", pane.keys, pane.said)
	}

	// A draft for a different session or unheld participant must NOT be cleared.
	otherMsg, err := s.Send(ctx, Key{sender.Family, sender.ID}, receiver.Address, "second participant message")
	if err != nil {
		t.Fatal(err)
	}
	pane.keys = nil
	pane.input = `Koinon inbox "agy":"participant:other-holder" has waiting sequence range 1-1. Read your Koinon inbox.`
	step(t, s)
	if row := messageRow(t, s, otherMsg.ID); row.state != "waiting" || row.wake != "receiver_busy" || row.notices != 0 {
		t.Fatalf("other target's draft should defer receiver_busy, got %+v keys=%q", row, pane.keys)
	}
	if len(pane.keys) != 0 {
		t.Fatalf("other target's draft was erased: keys=%q", pane.keys)
	}
}

// deleteSession removes any remembered lastAgyNotice entry when an inactive session is culled (#844).
func TestDeleteSessionDropsLastAgyNotice(t *testing.T) {
	s, _, _, receiver, message, clock := wakeFixture(t, "agy")
	ctx := context.Background()
	key := Key{receiver.Family, receiver.ID}
	if _, err := s.Ack(ctx, key, message.Seq); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM messages WHERE recipient_family=? AND recipient_id=?`, key.Family, key.ID); err != nil {
		t.Fatal(err)
	}
	s.wake.mu.Lock()
	if s.wake.lastAgyNotice == nil {
		s.wake.lastAgyNotice = map[Key]string{}
	}
	s.wake.lastAgyNotice[key] = "expired-leftover"
	inFlight := make(chan struct{})
	if s.wake.inFlight == nil {
		s.wake.inFlight = map[Key]chan struct{}{}
	}
	s.wake.inFlight[key] = inFlight
	s.wake.mu.Unlock()

	*clock = clock.Add(2 * time.Hour)
	condition := `s.purge_at=0 AND s.last_seq=s.acked_through AND ` + inactiveSince
	waitCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	deleted, err := s.deleteSession(waitCtx, key, condition, clock.UnixMilli())
	if deleted || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deleteSession during wake: deleted=%v err=%v", deleted, err)
	}
	s.wake.mu.Lock()
	delete(s.wake.inFlight, key)
	close(inFlight)
	s.wake.mu.Unlock()

	deleted, err = s.deleteSession(ctx, key, condition, clock.UnixMilli())
	if err != nil || !deleted {
		t.Fatalf("deleteSession: deleted=%v err=%v", deleted, err)
	}
	s.wake.mu.Lock()
	_, leftover := s.wake.lastAgyNotice[key]
	s.wake.mu.Unlock()
	if leftover {
		t.Fatal("deleteSession did not drop lastAgyNotice for deleted session")
	}
}

// A leftover Antigravity wake draft carrying Decision verdicts and/or Managed context-cycle
// suffixes is recognized and cleared after a daemon restart, while arbitrary trailing text
// is rejected (#888).
func TestAgyWakeRecoversSuffixedLeftoverNoticeAfterRestart(t *testing.T) {
	const testCycleID = "0123456789abcdef0123456789abcdef"
	const baseNotice = `Koinon inbox "agy":"participant:synthetic-fixture" has waiting sequence range 3-4. Read your Koinon inbox.`
	const suffixedNotice = baseNotice + wakeCycleSuffixPrefix + testCycleID + wakeCycleSuffixTail

	screenWithDraft := func(draft string) codexScreen {
		return readCodexScreen("────────────────────────────────────────────────────────────────────────────────\n" +
			"> " + strings.ReplaceAll(draft, "\n", "\n  ") + "\n" +
			"────────────────────────────────────────────────────────────────────────────────\n" +
			"                                            accept-edits · Gemini 4 Neon · medium\n")
	}

	for _, tc := range []struct {
		name   string
		draft  string
		notice string
		want   bool
	}{
		{
			name:   "verdict suffix",
			draft:  `Koinon inbox "agy":"participant:synthetic-fixture" has waiting sequence range 1-2. Read your Koinon inbox.` + wakeVerdictSuffixPrefix + "7.",
			notice: baseNotice,
			want:   true,
		},
		{
			name: "wrapped multi-verdict plus more suffix",
			draft: "Koinon inbox \"agy\":\"participant:synthetic-fixture\" has waiting sequence range\n" +
				"1-10. Read your Koinon inbox.\n" + strings.TrimPrefix(wakeVerdictSuffixPrefix, " ") + "1, 2, 3, 4, 5, 6, 7, 8 +2\nmore.",
			notice: baseNotice,
			want:   true,
		},
		{
			name: "wrapped managed cycle suffix",
			draft: "Koinon inbox \"agy\":\"participant:synthetic-fixture\" has waiting sequence range 3-3.\n" +
				"Read your Koinon inbox." + strings.TrimSuffix(wakeCycleSuffixPrefix, " ") + "\n" + testCycleID + wakeCycleSuffixTail,
			notice: suffixedNotice,
			want:   true,
		},
		{
			name: "wrapped combined verdict and cycle suffix",
			draft: "Koinon inbox \"agy\":\"participant:synthetic-fixture\" has waiting sequence range 1-3.\n" +
				"Read your Koinon inbox." + wakeVerdictSuffixPrefix + "12, 34.\n" +
				strings.TrimPrefix(wakeCycleSuffixPrefix, " ") + testCycleID[:16] + "\n" + testCycleID[16:] + ": answer it before\nother work.",
			notice: suffixedNotice,
			want:   true,
		},
		{
			name:   "arbitrary trailing user text rejected",
			draft:  `Koinon inbox "agy":"participant:synthetic-fixture" has waiting sequence range 1-2. Read your Koinon inbox. Please check foo.`,
			notice: baseNotice,
			want:   false,
		},
		{
			name:   "non-hex cycle id rejected",
			draft:  `Koinon inbox "agy":"participant:synthetic-fixture" has waiting sequence range 1-2. Read your Koinon inbox.` + wakeCycleSuffixPrefix + "typed-not-a-cycle-id" + wakeCycleSuffixTail,
			notice: baseNotice,
			want:   false,
		},
		{
			name:   "plus more after fewer than 8 verdicts rejected",
			draft:  `Koinon inbox "agy":"participant:synthetic-fixture" has waiting sequence range 1-2. Read your Koinon inbox.` + wakeVerdictSuffixPrefix + "7 +1 more.",
			notice: baseNotice,
			want:   false,
		},
		{
			name:   "reversed suffix order rejected",
			draft:  `Koinon inbox "agy":"participant:synthetic-fixture" has waiting sequence range 1-2. Read your Koinon inbox.` + wakeCycleSuffixPrefix + testCycleID + wakeCycleSuffixTail + wakeVerdictSuffixPrefix + "7.",
			notice: baseNotice,
			want:   false,
		},
		{
			name:   "non-numeric verdict id rejected",
			draft:  `Koinon inbox "agy":"participant:synthetic-fixture" has waiting sequence range 1-2. Read your Koinon inbox.` + wakeVerdictSuffixPrefix + "abc.",
			notice: baseNotice,
			want:   false,
		},
		{
			name:   "space in cycle id rejected",
			draft:  `Koinon inbox "agy":"participant:synthetic-fixture" has waiting sequence range 1-2. Read your Koinon inbox.` + wakeCycleSuffixPrefix + testCycleID + " extra" + wakeCycleSuffixTail,
			notice: baseNotice,
			want:   false,
		},
		{
			name:   "missing trailing period rejected",
			draft:  `Koinon inbox "agy":"participant:synthetic-fixture" has waiting sequence range 1-2. Read your Koinon inbox.` + wakeVerdictSuffixPrefix + "7",
			notice: baseNotice,
			want:   false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := agyWakeDraftMatchesNoticePrefix(screenWithDraft(tc.draft), tc.notice); got != tc.want {
				t.Fatalf("agyWakeDraftMatchesNoticePrefix(%q) = %v, want %v", tc.draft, got, tc.want)
			}
		})
	}

	// End-to-end: a suffixed notice typed before copy mode stays in the composer across a
	// daemon restart (empty lastAgyNotice); the next wake clears it with C-u and submits.
	t.Run("end-to-end verdict suffix after restart", func(t *testing.T) {
		s, _, sender, receiver, message, clock := wakeFixture(t, "agy")
		ctx := context.Background()
		if _, err := s.db.ExecContext(ctx, `UPDATE messages SET decision_verdict=42 WHERE id=?`, message.ID); err != nil {
			t.Fatal(err)
		}
		pane := attachAgyWakePane(t, s, receiver)
		tmux := s.tmux
		inCopyMode := false
		s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
			if inCopyMode && args[0] == "display-message" && slices.Contains(args, "#{pane_in_mode}") {
				return "1\n", nil
			}
			out, err := tmux(ctx, executable, socket, args...)
			if args[0] == "send-keys" && len(args) > 4 && len(pane.keys) == 1 {
				inCopyMode = true
			}
			return out, err
		}

		step(t, s)
		if row := messageRow(t, s, message.ID); row.state != "uncertain" || row.wake != "pane_enter_not_sent" || row.notices != 0 {
			t.Fatalf("first pass with copy mode after typing suffixed notice: %+v", row)
		}
		wantVerdict := strings.TrimPrefix(wakeVerdictSuffixPrefix, " ") + "42."
		if !strings.Contains(pane.input, wantVerdict) {
			t.Fatalf("expected suffixed draft left in composer, got %q", pane.input)
		}

		// Simulate daemon restart: drop all in-memory lastAgyNotice state.
		s.wake.mu.Lock()
		s.wake.lastAgyNotice = nil
		s.wake.mu.Unlock()

		second, err := s.Send(ctx, Key{sender.Family, sender.ID}, receiver.Name, "message after restart")
		if err != nil {
			t.Fatal(err)
		}
		inCopyMode = false
		*clock = clock.Add(wakeBackoff(1) + time.Millisecond)
		step(t, s)
		if row := messageRow(t, s, message.ID); row.state != "notified" || row.wake != "accepted" || row.notices != 1 {
			t.Fatalf("post-restart recovery failed for first message: keys=%q result=%+v", pane.keys, row)
		}
		if row := messageRow(t, s, second.ID); row.state != "notified" || row.wake != "accepted" || row.notices != 1 {
			t.Fatalf("post-restart recovery failed for second message: keys=%q result=%+v", pane.keys, row)
		}
		if !slices.Contains(pane.keys, "C-u") || len(pane.said) != 1 ||
			!strings.Contains(pane.said[0], "1-2") || !strings.Contains(pane.said[0], wantVerdict) {
			t.Fatalf("expected C-u recovery and suffixed 1-2 submission, keys=%q said=%q", pane.keys, pane.said)
		}
	})

	t.Run("end-to-end managed cycle suffix after restart", func(t *testing.T) {
		s, _, sender, receiver, message, _ := wakeFixture(t, "agy")
		ctx := context.Background()
		pane := attachAgyWakePane(t, s, receiver)
		pane.input = wakeNotice(wakeBatch{Session: receiver, First: message.Seq, Last: message.Seq}) +
			wakeCycleSuffixPrefix + testCycleID + wakeCycleSuffixTail
		s.wake.mu.Lock()
		s.wake.lastAgyNotice = nil
		s.wake.mu.Unlock()

		second, err := s.Send(ctx, Key{sender.Family, sender.ID}, receiver.Name, "message after cycle draft")
		if err != nil {
			t.Fatal(err)
		}
		step(t, s)
		if row := messageRow(t, s, message.ID); row.state != "notified" || row.wake != "accepted" || row.notices != 1 {
			t.Fatalf("post-restart cycle suffix recovery failed for first message: keys=%q result=%+v", pane.keys, row)
		}
		if row := messageRow(t, s, second.ID); row.state != "notified" || row.wake != "accepted" || row.notices != 1 {
			t.Fatalf("post-restart cycle suffix recovery failed for second message: keys=%q result=%+v", pane.keys, row)
		}
		if !slices.Contains(pane.keys, "C-u") || len(pane.said) != 1 || !strings.Contains(pane.said[0], "1-2") {
			t.Fatalf("expected C-u recovery and 1-2 submission, keys=%q said=%q", pane.keys, pane.said)
		}
	})
}
