package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/platform"
)

// The Codex pane wake (#275) on a private tmux server, with a synthetic program that draws
// Codex CLI 0.162.0's composer as the T1 captures show it, and records every line it reads.

// codexScreen draws the composer: the bold mark, the dim placeholder or a draft, a blank line,
// the status footer and, only while the composer is empty, the shortcut hint. The cursor
// returns to the composer after the mark, where the terminal echoes typed keys. After each
// line it reads, the program draws it as a submitted prompt above an empty composer.
const codexScreenProgram = `#!/bin/sh
state=$1 received=$2
# A narrow pane wraps the status line onto a second row (#761). With startup warnings, Codex
# CLI 0.172.0 keeps a warnings mark alone on the last footer row while the composer holds text
# (#825). The program cannot redraw on each key, so in that state it draws that footer from
# the start, also under the empty composer.
tail= up=0 hint='  \033[1m?\033[0m for shortcuts'
[ "$state" = narrow ] && tail='  69%% left\n' up=1
[ "$state" = warnings ] && tail='  69%% left\n' up=1 hint='                                  \342\232\240  2 warnings \302\267 f2 to view'
composer() {
	if [ -n "$1" ]; then
		printf '\033[1m›\033[0m %s\n\n  synthetic-model · /tmp/synthetic/repo · Context 0%% used\n'"$tail" "$1"
		printf '\033[%dA\r\033[2C' $((3 + up))
	else
		printf '\033[1m›\033[0m \033[2mAsk Codex to do anything\033[0m\n\n  synthetic-model · /tmp/synthetic/repo · Context 0%% used\n'"$tail$hint"'\n'
		printf '\033[%dA\r\033[2C' $((4 + up))
	fi
}
# Without echo the typed notice never shows in the composer. stty runs before the screen
# draws, so the program is the only foreground process when the composer shows (#704).
[ "$state" = noecho ] && stty -echo
printf '\033[2J\033[H'
[ "$state" = working ] && printf '\033[2m•\033[0m \033[2mWorking\033[0m \033[2m(1s • \033[0;1mesc\033[0;2m to interrupt)\033[0m\n\n\n'
draft=
[ "$state" = draft ] && draft="synthetic draft"
composer "$draft"
# A truecolor terminal draws the composer on a 24-bit background (#371), and typed keys echo
# on it.
[ "$state" = truecolor ] && printf '\033[48;2;30;68;78m'
# A deaf program never reads: typed keys stay in the composer.
[ "$state" = deaf ] && exec sleep 300
while IFS= read -r line; do
	printf '%s\n' "$line" >> "$received"
	printf '\033[2J\033[H\033[1;2m›\033[0m %s\n\n' "$line"
	composer ""
done
`

const codexTestNotice = `Koinon inbox "codex":"participant:codex-synthetic" has waiting sequence range 1-2. Read your Koinon inbox.`

type codexFixture struct {
	*grokFixture
}

func newCodexFixture(t *testing.T) *codexFixture {
	t.Helper()
	f := &codexFixture{newGrokFixture(t)}
	if err := os.WriteFile(f.program, []byte(codexScreenProgram), 0700); err != nil {
		t.Fatal(err)
	}
	// Wide windows, as in the T1 capture, so the typed notice fits on the composer line.
	f.run("set-option", "-t", "keeper", "default-size", "200x50")
	f.s.codexPane = true
	return f
}

// pane starts the synthetic program in a new window. With wrapper, the pane's process is a
// shell that runs the program as its child, as `koinon codex` runs under a pane's shell.
func (f *codexFixture) pane(state string, command string) grokPaneUnderTest {
	f.t.Helper()
	f.sessionCounter++
	received := filepath.Join(f.dir, "received-"+strconv.Itoa(f.sessionCounter))
	program := "sh " + f.program + " " + state + " " + received
	if command == "" {
		command = program
	} else {
		command = strings.ReplaceAll(command, "PROGRAM", program)
	}
	fields := strings.Fields(f.run("new-window", "-d", "-P", "-F", "#{pane_id} #{pane_pid}", command))
	shell, _ := strconv.Atoi(fields[1])
	p := grokPaneUnderTest{id: fields[0], shell: shell, host: shell, received: received}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(f.run("capture-pane", "-p", "-t", p.id), "›") {
		if time.Now().After(deadline) {
			f.t.Fatal("the synthetic Codex screen did not draw")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return p
}

// child is the only child process of pid.
func (f *codexFixture) child(pid int) int {
	f.t.Helper()
	parents, err := platform.ProcessParents()
	if err != nil {
		f.t.Fatal(err)
	}
	for child, parent := range parents {
		if parent == pid {
			return child
		}
	}
	f.t.Fatalf("no child of %d", pid)
	return 0
}

// session registers a launched Codex session with host in pane, observed with activity.
func (f *codexFixture) session(host int, pane, activity string) Session {
	f.t.Helper()
	f.sessionCounter++
	id := fmt.Sprintf("00000000-0000-4000-8000-%012d", f.sessionCounter)
	session, err := f.s.Register(context.Background(), Registration{Family: "codex", ID: id, Directory: f.dir, TTLSeconds: 60})
	if err != nil {
		f.t.Fatal(err)
	}
	start, err := platform.ProcessStart(host)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.s.db.Exec(`UPDATE sessions SET host_pid=?,host_start=?,tmux_socket=?,tmux_pane=? WHERE family='codex' AND id=?`,
		host, start, f.socket, pane, id); err != nil {
		f.t.Fatal(err)
	}
	session.WakeTarget = json.RawMessage(`{"launch_id":"synthetic-launch","family":"codex","cli":"/synthetic/codex"}`)
	if activity != "" {
		at := time.Now().UnixMilli()
		if err := f.s.Observe(context.Background(), Observation{Caller: Key{"codex", session.ID},
			Activity: &ObservedValue{Source: "codex_rollout", At: at, State: activity}}); err != nil {
			f.t.Fatal(err)
		}
	}
	return session
}

func (f *codexFixture) untouched(p grokPaneUnderTest) {
	f.t.Helper()
	time.Sleep(200 * time.Millisecond)
	if got := f.received(p); got != "" {
		f.t.Fatalf("received %q", got)
	}
	if screen := f.run("capture-pane", "-p", "-t", p.id); strings.Contains(screen, "Koinon inbox") {
		f.t.Fatalf("the notice reached the pane:\n%s", screen)
	}
}

func TestCodexWakeTypesTheNoticeIntoTheProvenIdlePane(t *testing.T) {
	parallelTest(t)
	f := newCodexFixture(t)
	other := f.pane("idle", "")
	// The pane's shell waits for the host, which shares its foreground group (T1).
	p := f.pane("idle", "sh -c 'PROGRAM; exit'")
	host := f.child(p.shell)
	session := f.session(host, p.id, "idle")
	if got := f.s.providerWake(context.Background(), session, codexTestNotice); got != accepted() {
		t.Fatalf("wake: %v\n%s", got, f.run("capture-pane", "-p", "-t", p.id))
	}
	if got := f.received(p); got != codexTestNotice+"\n" {
		t.Fatalf("received %q", got)
	}
	if got := f.received(other); got != "" {
		t.Fatalf("another pane received %q", got)
	}
}

// A notice typed on a truecolor composer reads back as the draft, so Enter is sent (#371).
func TestCodexWakeTruecolorComposer(t *testing.T) {
	parallelTest(t)
	f := newCodexFixture(t)
	p := f.pane("truecolor", "sh -c 'PROGRAM; exit'")
	session := f.session(f.child(p.shell), p.id, "idle")
	if got := f.s.providerWake(context.Background(), session, codexTestNotice); got != accepted() {
		t.Fatalf("wake: %v\n%s", got, f.run("capture-pane", "-p", "-e", "-t", p.id))
	}
	if got := f.received(p); got != codexTestNotice+"\n" {
		t.Fatalf("received %q", got)
	}
}

func TestCodexWakeSendsNothingWithoutProofOrIdle(t *testing.T) {
	parallelTest(t)
	f := newCodexFixture(t)
	for name, c := range map[string]func() (Session, grokPaneUnderTest, wakeResult){
		"activity unknown": func() (Session, grokPaneUnderTest, wakeResult) {
			p := f.pane("idle", "")
			return f.session(p.host, p.id, ""), p, waiting("receiver_busy")
		},
		"activity busy": func() (Session, grokPaneUnderTest, wakeResult) {
			p := f.pane("idle", "")
			return f.session(p.host, p.id, "busy"), p, waiting("receiver_busy")
		},
		"working status": func() (Session, grokPaneUnderTest, wakeResult) {
			p := f.pane("working", "")
			return f.session(p.host, p.id, "idle"), p, waiting("receiver_busy")
		},
		"draft in the composer": func() (Session, grokPaneUnderTest, wakeResult) {
			p := f.pane("draft", "")
			return f.session(p.host, p.id, "idle"), p, waiting("receiver_busy")
		},
		"foreign pane": func() (Session, grokPaneUnderTest, wakeResult) {
			p, foreign := f.pane("idle", ""), f.pane("idle", "")
			return f.session(p.host, foreign.id, "idle"), foreign, waiting("codex_target_unavailable")
		},
		"reused host": func() (Session, grokPaneUnderTest, wakeResult) {
			p := f.pane("idle", "")
			session := f.session(p.host, p.id, "idle")
			f.s.db.Exec(`UPDATE sessions SET host_start=host_start+1 WHERE family='codex' AND id=?`, session.ID)
			return session, p, waiting("codex_target_unavailable")
		},
		// A recorded tmux that cannot run is not an unproven pane (#418).
		"recorded tmux missing": func() (Session, grokPaneUnderTest, wakeResult) {
			p := f.pane("idle", "")
			session := f.session(p.host, p.id, "idle")
			f.s.db.Exec(`UPDATE sessions SET tmux_path=? WHERE family='codex' AND id=?`, filepath.Join(f.dir, "missing", "tmux"), session.ID)
			return session, p, waiting("tmux_unavailable")
		},
		// The 7638dc8 case: the recorded host is proven in the pane, but its child has its
		// own process group and holds the terminal's foreground, so it would read the keys.
		"child of the host in the foreground": func() (Session, grokPaneUnderTest, wakeResult) {
			p := f.pane("idle", "sh -c 'set -m; PROGRAM; exit'")
			return f.session(p.shell, p.id, "idle"), p, waiting("codex_target_unavailable")
		},
	} {
		t.Run(name, func(t *testing.T) {
			session, p, want := c()
			if got := f.s.providerWake(context.Background(), session, codexTestNotice); got != want {
				t.Fatalf("wake: %v, want %v", got, want)
			}
			f.untouched(p)
		})
	}
}

// A multi-line draft whose first rows are blank still holds text: nothing is typed.
func TestCodexWakeLeavesADraftBelowBlankRows(t *testing.T) {
	parallelTest(t)
	f := newCodexFixture(t)
	program := strings.Replace(codexScreenProgram, `composer "$draft"`, `if [ "$state" = blankdraft ]; then
	printf '\033[1m›\033[0m \n\n  synthetic draft\n\n  synthetic-model · /tmp/synthetic/repo · Context 0%% used\n'
	printf '\033[5A\r\033[2C'
else
	composer "$draft"
fi`, 1)
	if err := os.WriteFile(f.program, []byte(program), 0700); err != nil {
		t.Fatal(err)
	}
	p := f.pane("blankdraft", "")
	if !strings.Contains(f.run("capture-pane", "-p", "-t", p.id), "synthetic draft") {
		t.Fatal("the synthetic draft did not draw")
	}
	if got := f.s.providerWake(context.Background(), f.session(p.host, p.id, "idle"), codexTestNotice); got != waiting("receiver_busy") {
		t.Fatalf("wake: %v", got)
	}
	f.untouched(p)
}

// The scheduler records whether the pane wake failed before or after attempting Enter.
func TestCodexWakeAttemptsThroughTheScheduler(t *testing.T) {
	parallelTest(t)
	t.Run("read-back fails before Enter", func(t *testing.T) {
		testCodexWakeThroughScheduler(t, true, false, 0, "pane_enter_not_sent")
	})
	t.Run("read-back fails after an earlier notice", func(t *testing.T) {
		testCodexWakeThroughScheduler(t, true, true, 0, "pane_enter_not_sent")
	})
	t.Run("submission remains unconfirmed", func(t *testing.T) {
		testCodexWakeThroughScheduler(t, false, false, 1, "pane_submission_unconfirmed")
	})
}

func testCodexWakeThroughScheduler(t *testing.T, failReadback, priorNotice bool, firstEnters int, reason string) {
	t.Helper()
	f := newCodexFixture(t)
	ctx := context.Background()
	p := f.pane("idle", "")
	if out, err := exec.Command("git", "init", "-q", f.dir).CombinedOutput(); err != nil {
		t.Fatalf("repository: %v %s", err, out)
	}
	clock := time.Now()
	f.s.now = func() time.Time { return clock }
	launch, err := f.s.CreateLaunch(ctx, LaunchTarget{Family: "codex", Directory: f.dir, CLI: "/synthetic/codex", HostPID: p.host})
	if err != nil {
		t.Fatal(err)
	}
	receiver, err := f.s.Register(ctx, Registration{Family: "codex", ID: "00000000-0000-4000-8000-000000000001",
		Repository: f.dir, Directory: f.dir, TTLSeconds: 3600, LaunchID: launch, Ancestors: []int{p.host},
		Tmux: &TmuxPane{Socket: f.socket, Pane: p.id}})
	if err != nil || !receiver.HoldsAddress {
		t.Fatalf("launched receiver: %v %+v", err, receiver)
	}
	sender, err := f.s.Register(ctx, Registration{Family: "deepseek", ID: "synthetic-sender", Directory: f.dir, TTLSeconds: 3600})
	if err != nil {
		t.Fatal(err)
	}
	idle := func() {
		t.Helper()
		if err := f.s.Observe(ctx, Observation{Caller: Key{"codex", receiver.ID},
			Activity: &ObservedValue{Source: "codex_rollout", At: clock.UnixMilli(), State: "idle"}}); err != nil {
			t.Fatal(err)
		}
	}
	idle()
	message, err := f.s.Send(ctx, Key{sender.Family, sender.ID}, receiver.Address, "synthetic payload")
	if err != nil {
		t.Fatal(err)
	}
	attempt, notices := int64(1), int64(0)
	deliveryReason := ""
	if priorNotice {
		// Record an earlier offer through the real scheduler without typing in the fixture pane.
		calls := countingWake(f.s, accepted())
		step(t, f.s)
		row := messageRow(t, f.s, message.ID)
		if *calls != 1 || row.notices != 1 || row.next != clock.Add(readWait(1)).UnixMilli() {
			t.Fatalf("earlier notice: calls %d, %+v", *calls, row)
		}
		clock = time.UnixMilli(row.next)
		idle()
		attempt, notices = 2, 1
		deliveryReason = "not_read"
	}
	real := f.s.tmux
	captures, typed, enters := 0, 0, 0
	f.s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		switch {
		case args[0] == "capture-pane":
			captures++
			// The busy check and the read before typing come before read-back (#758).
			if failReadback && captures == 3 {
				return "", errors.New("synthetic read-back failure")
			}
			if !failReadback && captures >= 4 && captures <= 8 {
				return "", errors.New("synthetic post-Enter capture failure")
			}
		case args[0] == "send-keys" && len(args) > 3 && args[3] == "-l":
			typed++
		case args[0] == "send-keys" && args[len(args)-1] == "Enter":
			enters++
		}
		return real(ctx, executable, socket, args...)
	}
	f.s.wake.send = f.s.providerWake
	step(t, f.s)
	delay := wakeBackoff(attempt)
	if !failReadback {
		notices++
		delay = readWait(notices)
	}
	next := clock.Add(delay).UnixMilli()
	if row := messageRow(t, f.s, message.ID); typed != 1 || enters != firstEnters || row.state != "uncertain" || row.wake != reason ||
		row.reason != deliveryReason || row.notices != notices || row.next != next {
		t.Fatalf("pane attempt: typed %d, enters %d, %+v, want %d notices and next %d", typed, enters, row, notices, next)
	}
	// A failure before Enter waits for transport backoff. A possibly submitted notice
	// keeps its read wait (#849, PDR 002 Decision 1).
	clock = time.UnixMilli(next - 1)
	idle()
	step(t, f.s)
	if typed != 1 {
		t.Fatalf("typed again before the deadline: %d", typed)
	}
	clock = time.UnixMilli(next)
	idle()
	step(t, f.s)
	if failReadback {
		// The retained draft keeps the pane busy on the next attempt.
		if row := messageRow(t, f.s, message.ID); captures <= 3 || typed != 1 || enters != 0 || row.state != "waiting" || row.wake != "receiver_busy" {
			t.Fatalf("after a failed read-back: captures %d, typed %d, enters %d, %+v", captures, typed, enters, row)
		}
		return
	}
	if typed != 2 || enters != 2 {
		t.Fatalf("at the read deadline: typed %d, enters %d", typed, enters)
	}
}

// Enter is sent only after the composer shows exactly the notice. A failed read-back has its
// own reason, so the record shows that no Enter was sent (#827).
func TestCodexWakeReadsTheComposerBackBeforeEnter(t *testing.T) {
	parallelTest(t)
	f := newCodexFixture(t)
	p := f.pane("noecho", "")
	if got := f.s.providerWake(context.Background(), f.session(p.host, p.id, "idle"), codexTestNotice); got != uncertain("pane_enter_not_sent") {
		t.Fatalf("wake: %v", got)
	}
	time.Sleep(200 * time.Millisecond)
	if got := f.received(p); got != "" {
		t.Fatalf("Enter was sent without a read-back: received %q", got)
	}
}

// Failures before Enter keep the same reason even after the notice reached the composer.
func TestCodexWakePreEnterFailures(t *testing.T) {
	parallelTest(t)
	for _, phase := range []string{"typing", "pause", "foreground proof"} {
		t.Run(phase, func(t *testing.T) {
			f := newCodexFixture(t)
			p := f.pane("idle", "")
			session := f.session(p.host, p.id, "idle")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			realTmux, realGroups := f.s.tmux, f.s.processGroups
			typed, readBack, checkedForeground := false, false, false
			enters := 0
			f.s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
				switch {
				case args[0] == "send-keys" && len(args) > 3 && args[3] == "-l":
					if phase == "typing" {
						return "", errors.New("synthetic typing failure")
					}
					out, err := realTmux(ctx, executable, socket, args...)
					typed = err == nil
					if typed && phase == "pause" {
						cancel()
					}
					return out, err
				case args[0] == "capture-pane" && typed:
					readBack = true
				case args[0] == "send-keys" && args[len(args)-1] == "Enter":
					enters++
				}
				return realTmux(ctx, executable, socket, args...)
			}
			f.s.processGroups = func() (map[int]platform.ProcessGroup, error) {
				groups, err := realGroups()
				if typed && phase == "foreground proof" && err == nil {
					checkedForeground = true
					host := groups[p.host]
					host.Foreground = 0
					groups[p.host] = host
				}
				return groups, err
			}
			got := f.s.providerWake(ctx, session, codexTestNotice)
			if got != uncertain("pane_enter_not_sent") || enters != 0 ||
				typed != (phase != "typing") || readBack != (phase == "foreground proof") || readBack != checkedForeground {
				t.Fatalf("wake: %v, typed %t, read-back %t, rechecked foreground %t, enters %d",
					got, typed, readBack, checkedForeground, enters)
			}
		})
	}
}

// A notice that does not leave the composer is not recorded as delivered.
func TestCodexWakeUnconfirmedSubmission(t *testing.T) {
	parallelTest(t)
	f := newCodexFixture(t)
	p := f.pane("deaf", "")
	if got := f.s.providerWake(context.Background(), f.session(p.host, p.id, "idle"), codexTestNotice); got != uncertain("pane_submission_unconfirmed") {
		t.Fatalf("wake: %v", got)
	}
}

// The queue stays for a session inbox, a session without a pane, and a platform without the
// pane evidence. The synthetic launch has no CLI, so the queue path waits without input.
func TestCodexWakeKeepsTheQueue(t *testing.T) {
	parallelTest(t)
	f := newCodexFixture(t)
	sessionNotice := `Koinon inbox "codex":"00000000-0000-4000-8000-000000000001" has waiting sequence range 1-1. Read your Koinon inbox.`
	for name, c := range map[string]func() (Session, grokPaneUnderTest, string){
		"session inbox": func() (Session, grokPaneUnderTest, string) {
			p := f.pane("idle", "")
			return f.session(p.host, p.id, "idle"), p, sessionNotice
		},
		"no pane": func() (Session, grokPaneUnderTest, string) {
			p := f.pane("idle", "")
			session := f.session(p.host, p.id, "idle")
			f.s.db.Exec(`UPDATE sessions SET tmux_socket='',tmux_pane='' WHERE family='codex' AND id=?`, session.ID)
			return session, p, codexTestNotice
		},
		"direct start": func() (Session, grokPaneUnderTest, string) {
			p := f.pane("idle", "")
			session := f.session(p.host, p.id, "idle")
			session.WakeTarget = json.RawMessage(`{"family":"codex","cli":"/synthetic/codex"}`)
			return session, p, codexTestNotice
		},
	} {
		t.Run(name, func(t *testing.T) {
			session, p, notice := c()
			if got := f.s.providerWake(context.Background(), session, notice); got != waiting("launch_unavailable") && got != waiting("cli_unavailable") {
				t.Fatalf("wake: %v, want the queue path", got)
			}
			f.untouched(p)
		})
	}
	f.s.codexPane = false
	p := f.pane("idle", "")
	if got := f.s.providerWake(context.Background(), f.session(p.host, p.id, "idle"), codexTestNotice); got != waiting("launch_unavailable") {
		t.Fatalf("wake without the pane evidence: %v", got)
	}
	f.untouched(p)
}

func readCodexFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "codex-screens", name+".ansi"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// The Codex CLI 0.162.0 captures from the T1 evidence (capture-pane -e).
func TestCodexIdleScreens(t *testing.T) {
	parallelTest(t)
	for name, idle := range map[string]bool{
		"idle":               true,
		"draft":              false,
		"multiline-draft":    false,
		"escape-enter-draft": false,
		"working":            false,
		"slash-popup":        false,
		"notice-typed":       false,
		"notice-submitted":   false,
		"notice-turn-done":   true,
		// A streaming reply shows no busy marker: the screen looks idle, and only the
		// observed activity tells it apart.
		"streaming": true,
	} {
		if got := codexIdle(readCodexFixture(t, name)); got != idle {
			t.Errorf("%s: idle %v, want %v", name, got, idle)
		}
	}
	notice := `Koinon inbox "codex":"participant:codex-repo" has waiting sequence range 1-1. Read your Koinon inbox.`
	if got := codexDraft(readCodexFixture(t, "notice-typed")); got != notice {
		t.Errorf("typed draft %q", got)
	}
	if got := codexDraft(readCodexFixture(t, "idle")); got != "" {
		t.Errorf("placeholder read as draft %q", got)
	}
	if got := codexDraft(readCodexFixture(t, "multiline-draft")); squeeze(got) != "lineonelinetwo" {
		t.Errorf("multi-line draft %q", got)
	}
	idle, typed := readCodexFixture(t, "idle"), readCodexFixture(t, "notice-typed")
	for _, after := range []string{"notice-submitted", "notice-turn-done"} {
		if !codexSubmitted(idle, readCodexFixture(t, after), notice) {
			t.Errorf("%s: submission not read back", after)
		}
	}
	if codexSubmitted(idle, typed, notice) || codexSubmitted(idle, idle, notice) {
		t.Error("an unsubmitted notice read back as submitted")
	}
	// The same notice already on the screen needs a new prompt.
	done := readCodexFixture(t, "notice-turn-done")
	if codexSubmitted(done, done, notice) {
		t.Error("an earlier identical notice read back as a new submission")
	}
	empty := "\x1b[1m›\x1b[0m \x1b[2mAsk Codex to do anything\x1b[0m\n\n  footer\n"
	earlier := "\x1b[1;2m›\x1b[0m " + notice + "\n\n\x1b[2m•\x1b[0m ok\n\n"
	again := earlier + "\x1b[1;2m›\x1b[0m " + notice + "\n\n"
	if !codexSubmitted(earlier+empty, again+empty, notice) {
		t.Error("a repeated notice that was submitted again not read back")
	}
}

func TestCodexWakeCopyMode(t *testing.T) {
	parallelTest(t)
	ctx := context.Background()
	s, _ := testStore(t)
	clock := time.Now().UTC().Truncate(time.Second)
	s.now = func() time.Time { return clock }
	s.codexPane = true
	s.wake.send = s.providerWake

	const (
		sock    = "/tmp/synthetic-codex.sock"
		pane    = "%7"
		hostPID = 200
		start   = int64(12345)
	)
	mode := "1"
	var sendKeys, captures, modeChecks int
	var modeOnCapture, modeAfterSend string
	idleScreen := readCodexFixture(t, "idle")
	typedScreen := readCodexFixture(t, "notice-typed")

	sender := join(t, s, "claude", "synthetic-sender", "")
	repo := namedRepo(t, "synthetic")
	reg := joinAs(t, s, "codex", "synthetic-codex-holder", repo, "")
	if reg.Address == "" {
		t.Fatalf("expected participant address for %+v", reg)
	}
	if _, err := s.db.Exec(`UPDATE sessions SET host_pid=?,host_start=?,tmux_socket=?,tmux_pane=? WHERE family='codex' AND id=?`,
		hostPID, start, sock, pane, reg.ID); err != nil {
		t.Fatal(err)
	}
	s.processStart = func(pid int) (int64, error) {
		if pid == hostPID {
			return start, nil
		}
		return 0, platform.ErrProcessGone
	}
	s.processParent = func(pid int) (int, error) { return 1, nil }
	s.processCommand = func(pid int) (string, []string, error) { return "/usr/bin/codex", []string{"codex"}, nil }
	s.processGroups = func() (map[int]platform.ProcessGroup, error) {
		return map[int]platform.ProcessGroup{
			hostPID: {Parent: 1, Terminal: 10, Group: hostPID, Foreground: hostPID},
		}, nil
	}
	s.tmux = func(_ context.Context, _ string, gotSock string, args ...string) (string, error) {
		if gotSock != sock {
			t.Errorf("tmux socket = %q, want %q", gotSock, sock)
		}
		if len(args) == 0 {
			return "", errors.New("no args")
		}
		switch args[0] {
		case "display-message":
			last := args[len(args)-1]
			if last == "#{pane_id} #{pane_pid}" {
				return fmt.Sprintf("%s %d\n", pane, hostPID), nil
			}
			if last == "#{pane_in_mode}" {
				modeChecks++
				if modeAfterSend != "" && sendKeys > 0 {
					return modeAfterSend + "\n", nil
				}
				return mode + "\n", nil
			}
		case "capture-pane":
			captures++
			if modeOnCapture != "" {
				mode = modeOnCapture
				modeOnCapture = ""
			}
			if sendKeys > 0 {
				return typedScreen, nil
			}
			return idleScreen, nil
		case "send-keys":
			sendKeys++
			if len(args) > 0 && args[len(args)-1] == "Enter" {
				t.Errorf("unexpected Enter sent: %v", args)
			}
			return "", nil
		}
		return "", fmt.Errorf("unexpected tmux args: %v", args)
	}
	if err := s.Observe(ctx, Observation{
		Caller:   Key{reg.Family, reg.ID},
		Activity: &ObservedValue{Source: "codex_rollout", At: clock.UnixMilli(), State: "idle"},
	}); err != nil {
		t.Fatal(err)
	}
	sent, err := s.Send(ctx, Key{sender.Family, sender.ID}, reg.Address, "hello")
	if err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(10 * time.Second)

	// Copy mode: reports pane_in_mode, sends no keys, captures nothing, uses normal backoff.
	if err := s.wakeStep(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := s.MessageOutcome(ctx, Key{sender.Family, sender.ID}, sent.ID)
	if err != nil || d.DeliveryState != "waiting" || d.WakeReason != "pane_in_mode" || d.Notices != 0 {
		t.Fatalf("delivery after copy mode: %+v %v (sendKeys=%d captures=%d modeChecks=%d)", d, err, sendKeys, captures, modeChecks)
	}
	if sendKeys != 0 || captures != 0 || modeChecks == 0 {
		t.Fatalf("copy mode touched pane: sendKeys=%d captures=%d modeChecks=%d", sendKeys, captures, modeChecks)
	}
	// Retries follow wakeBackoff (1s after attempt 1): no retry before 1s, retries at 1s.
	beforeChecks := modeChecks
	clock = clock.Add(500 * time.Millisecond)
	if err := s.wakeStep(ctx); err != nil {
		t.Fatal(err)
	}
	if modeChecks != beforeChecks {
		t.Fatalf("retried before backoff elapsed: %d -> %d", beforeChecks, modeChecks)
	}
	clock = clock.Add(500 * time.Millisecond)
	if err := s.wakeStep(ctx); err != nil {
		t.Fatal(err)
	}
	if modeChecks == beforeChecks || sendKeys != 0 {
		t.Fatalf("expected backoff retry without typing: checks=%d->%d sendKeys=%d", beforeChecks, modeChecks, sendKeys)
	}

	// Unexpected pane_in_mode output fails closed as codex_target_unavailable without typing.
	mode = "2"
	clock = clock.Add(wakeBackoff(2))
	if err := s.wakeStep(ctx); err != nil {
		t.Fatal(err)
	}
	d, err = s.MessageOutcome(ctx, Key{sender.Family, sender.ID}, sent.ID)
	if err != nil || d.DeliveryState != "waiting" || d.WakeReason != "codex_target_unavailable" || sendKeys != 0 {
		t.Fatalf("unexpected mode output: %+v sendKeys=%d err=%v", d, sendKeys, err)
	}

	// Copy mode entered during capture prevents typing and consumes no notice.
	mode = "0"
	modeOnCapture = "1"
	clock = clock.Add(wakeBackoff(3))
	if err := s.wakeStep(ctx); err != nil {
		t.Fatal(err)
	}
	d, err = s.MessageOutcome(ctx, Key{sender.Family, sender.ID}, sent.ID)
	if err != nil || d.DeliveryState != "waiting" || d.WakeReason != "pane_in_mode" || d.Notices != 0 || sendKeys != 0 {
		t.Fatalf("copy mode during capture: %+v sendKeys=%d err=%v", d, sendKeys, err)
	}

	// Copy mode entered after typing prevents Enter and reports pane_enter_not_sent.
	mode = "0"
	modeAfterSend = "1"
	typedScreen = strings.Replace(typedScreen,
		`Koinon inbox "codex":"participant:codex-repo" has waiting sequence range 1-1. Read your Koinon inbox.`,
		`Koinon inbox "codex":"participant:`+reg.Address+`" has waiting sequence range 1-1. Read your Koinon inbox.`, 1)
	clock = clock.Add(wakeBackoff(4))
	if err := s.wakeStep(ctx); err != nil {
		t.Fatal(err)
	}
	d, err = s.MessageOutcome(ctx, Key{sender.Family, sender.ID}, sent.ID)
	if err != nil || d.DeliveryState != "uncertain" || d.WakeReason != "pane_enter_not_sent" || d.Notices != 0 || sendKeys != 1 {
		t.Fatalf("copy mode before Enter: %+v sendKeys=%d err=%v", d, sendKeys, err)
	}
}
