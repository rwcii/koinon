package core

import (
	"context"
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
