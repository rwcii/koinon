package core

import (
	"context"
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

// The Grok wake (#254 chunk 03) on a private tmux server, with a synthetic program that
// draws Grok Build 1.0.50's input box and records every line it receives.

// grokScreen draws the recorded screen states. Idle: an empty input box and the idle
// shortcut bar. Busy: a running turn's spinner and cancel bar, with the box still empty.
// Draft: a box that already holds text. After each line it reads, the program draws the
// line as a submitted prompt above an empty box, as Grok does.
const grokScreen = `#!/bin/sh
state=$1 received=$2
box() {
	printf '  ╭────────────────────────────────╮\n  │ ❯ %s\n  ╰────────────────────────────────╯\n' "$1"
	if [ "$state" = busy ]; then printf '  Shift+Tab:mode  │  Ctrl+c:cancel\n'; else printf '  Shift+Tab:mode  │  Ctrl+x:shortcuts\n'; fi
	printf '\033[3A\r\033[6C'
}
printf '\033[2J\033[H'
[ "$state" = busy ] && printf '    ⠧ Waiting for response… 0.9s  [stop]\n'
draft=
[ "$state" = draft ] && draft="synthetic draft"
box "$draft"
# A deaf program never reads: typed keys stay in the box.
[ "$state" = deaf ] && exec sleep 300
while IFS= read -r line; do
	printf '%s\n' "$line" >> "$received"
	printf '\033[2J\033[H     ❯ %s\n' "$line"
	box ""
done
`

type grokFixture struct {
	t              *testing.T
	s              *Store
	dir, socket    string
	program        string
	tmuxPath       string // the absolute tmux of the test's own PATH
	agents         map[int]bool
	sessionCounter int
}

func newGrokFixture(t *testing.T) *grokFixture {
	t.Helper()
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("tmux required in CI")
		}
		t.Skip("tmux not installed")
	}
	// The socket directory is under /tmp, not TMPDIR: a long TMPDIR would exceed the
	// AF_UNIX path bound (104 bytes on macOS) (#426).
	dir, err := os.MkdirTemp("/tmp", "kg-tmux-")
	if err != nil {
		t.Fatal(err)
	}
	f := &grokFixture{t: t, dir: dir, socket: filepath.Join(dir, "s"), program: filepath.Join(dir, "grok-screen"), tmuxPath: tmux, agents: map[int]bool{}}
	t.Cleanup(func() { exec.Command(tmux, "-S", f.socket, "kill-server").Run(); os.RemoveAll(dir) })
	if err := os.WriteFile(f.program, []byte(grokScreen), 0700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(tmux, "-S", f.socket, "-f", "/dev/null", "new-session", "-d", "-s", "keeper", "-x", "80", "-y", "20", "sleep 300").CombinedOutput(); err != nil {
		t.Fatalf("private tmux: %v %s", err, out)
	}
	f.s, _ = testStore(t)
	// Every tmux command must reach the private server.
	f.s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		if socket != f.socket {
			t.Errorf("a wake reached the tmux server at %s", socket)
			return "", errors.New("not the private server")
		}
		return runTmux(ctx, executable, socket, args...)
	}
	real := f.s.processCommand
	f.s.processCommand = func(pid int) (string, []string, error) {
		if f.agents[pid] {
			return "/synthetic/grok", []string{"grok"}, nil
		}
		return real(pid)
	}
	return f
}

// run runs the fixture's own tmux command by its absolute path, so a test may change PATH.
func (f *grokFixture) run(args ...string) string {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, f.tmuxPath, append([]string{"-S", f.socket}, args...)...).Output()
	if err != nil {
		f.t.Fatalf("tmux %v: %v", args, err)
	}
	return strings.TrimRight(string(out), "\n")
}

// grokPaneUnderTest is a pane with the synthetic program: shell is the pane's process, host
// the program's process (the shell itself unless deep), received the program's record.
type grokPaneUnderTest struct {
	id          string
	shell, host int
	received    string
	middle      int
}

func (f *grokFixture) pane(state string, depth int) grokPaneUnderTest {
	f.t.Helper()
	f.sessionCounter++
	received := filepath.Join(f.dir, "received-"+strconv.Itoa(f.sessionCounter))
	command := "sh " + f.program + " " + state + " " + received
	// A foreground child keeps the terminal; the trailing command stops each shell from
	// replacing itself with its child.
	switch depth {
	case 1:
		command = "sh -c '" + command + "; exit'"
	case 2:
		command = `sh -c 'sh -c "` + command + `; exit"; exit'`
	}
	fields := strings.Fields(f.run("new-window", "-d", "-P", "-F", "#{pane_id} #{pane_pid}", command))
	shell, _ := strconv.Atoi(fields[1])
	p := grokPaneUnderTest{id: fields[0], shell: shell, host: shell, received: received}
	// Walk down to the program: each level is the only child of the one above.
	for level := 0; level < depth; level++ {
		parent, child := p.host, 0
		deadline := time.Now().Add(5 * time.Second)
		for child == 0 && time.Now().Before(deadline) {
			parents, err := platform.ProcessParents()
			if err != nil {
				f.t.Fatal(err)
			}
			for pid, value := range parents {
				if value == parent {
					child = pid
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		if child == 0 {
			f.t.Fatal("the deep pane's program did not start")
		}
		p.middle, p.host = parent, child
	}
	// Wait until the program has drawn its box.
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(f.run("capture-pane", "-p", "-t", p.id), "│ ❯") {
		if time.Now().After(deadline) {
			f.t.Fatal("the synthetic Grok screen did not draw")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return p
}

// session registers a plain Grok peer and records host as its host in pane, as a launched
// session's registration does.
func (f *grokFixture) session(host int, pane string) Session {
	f.t.Helper()
	f.sessionCounter++
	id := fmt.Sprintf("00000000-0000-4000-8000-%012d", f.sessionCounter)
	session, err := f.s.Register(context.Background(), Registration{Family: "grok", ID: id, Directory: f.dir, TTLSeconds: 60})
	if err != nil {
		f.t.Fatal(err)
	}
	start, err := platform.ProcessStart(host)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.s.db.Exec(`UPDATE sessions SET host_pid=?,host_start=?,tmux_socket=?,tmux_pane=? WHERE family='grok' AND id=?`,
		host, start, f.socket, pane, id); err != nil {
		f.t.Fatal(err)
	}
	return session
}

func (f *grokFixture) received(p grokPaneUnderTest) string {
	data, err := os.ReadFile(p.received)
	if err != nil && !os.IsNotExist(err) {
		f.t.Fatal(err)
	}
	return string(data)
}

const grokTestNotice = `Koinon inbox "grok":"synthetic" has waiting sequence range 1-2. Read your Koinon inbox.`

func TestGrokWakeTypesTheNoticeIntoTheProvenIdlePane(t *testing.T) {
	f := newGrokFixture(t)
	p := f.pane("idle", 0)
	other := f.pane("idle", 0)
	session := f.session(p.host, p.id)
	if got := f.s.providerWake(context.Background(), session, grokTestNotice); got != accepted() {
		t.Fatalf("wake: %v", got)
	}
	if got := f.received(p); got != grokTestNotice+"\n" {
		t.Fatalf("received %q", got)
	}
	if got := f.received(other); got != "" {
		t.Fatalf("another pane received %q", got)
	}
}

func TestGrokWakeSendsNothingWithoutProofOrIdle(t *testing.T) {
	f := newGrokFixture(t)
	for name, c := range map[string]func() (Session, grokPaneUnderTest, string){
		"busy turn": func() (Session, grokPaneUnderTest, string) {
			p := f.pane("busy", 0)
			return f.session(p.host, p.id), p, "receiver_busy"
		},
		"draft in the box": func() (Session, grokPaneUnderTest, string) {
			p := f.pane("draft", 0)
			return f.session(p.host, p.id), p, "receiver_busy"
		},
		"foreign pane": func() (Session, grokPaneUnderTest, string) {
			p, foreign := f.pane("idle", 0), f.pane("idle", 0)
			// The recorded pane does not hold the host.
			return f.session(p.host, foreign.id), foreign, "grok_target_unavailable"
		},
		"reused host": func() (Session, grokPaneUnderTest, string) {
			p := f.pane("idle", 0)
			session := f.session(p.host, p.id)
			f.s.db.Exec(`UPDATE sessions SET host_start=host_start+1 WHERE family='grok' AND id=?`, session.ID)
			return session, p, "grok_target_unavailable"
		},
		"agent in the pane": func() (Session, grokPaneUnderTest, string) {
			p := f.pane("idle", 1)
			f.agents[p.middle] = true
			return f.session(p.host, p.id), p, "grok_target_unavailable"
		},
		"agent between the pane and the host": func() (Session, grokPaneUnderTest, string) {
			p := f.pane("idle", 2)
			f.agents[p.middle] = true
			return f.session(p.host, p.id), p, "grok_target_unavailable"
		},
		"recorded tmux missing": func() (Session, grokPaneUnderTest, string) {
			p := f.pane("idle", 0)
			session := f.session(p.host, p.id)
			f.s.db.Exec(`UPDATE sessions SET tmux_path=? WHERE family='grok' AND id=?`, filepath.Join(f.dir, "missing", "tmux"), session.ID)
			return session, p, "tmux_unavailable"
		},
		"recorded tmux writable by others": func() (Session, grokPaneUnderTest, string) {
			p := f.pane("idle", 0)
			session := f.session(p.host, p.id)
			f.s.db.Exec(`UPDATE sessions SET tmux_path=? WHERE family='grok' AND id=?`, unsafeTmux(t, f.dir, f.tmuxPath), session.ID)
			return session, p, "tmux_unavailable"
		},
		"no host record": func() (Session, grokPaneUnderTest, string) {
			p := f.pane("idle", 0)
			session := f.session(p.host, p.id)
			f.s.db.Exec(`UPDATE sessions SET host_pid=0,host_start=0,tmux_socket='',tmux_pane='' WHERE family='grok' AND id=?`, session.ID)
			return session, p, "grok_target_unavailable"
		},
	} {
		t.Run(name, func(t *testing.T) {
			session, p, reason := c()
			if got := f.s.providerWake(context.Background(), session, grokTestNotice); got != waiting(reason) {
				t.Fatalf("wake: %v, want waiting %s", got, reason)
			}
			time.Sleep(200 * time.Millisecond)
			if got := f.received(p); got != "" {
				t.Fatalf("received %q", got)
			}
			if screen := f.run("capture-pane", "-p", "-t", p.id); strings.Contains(screen, "Koinon inbox") {
				t.Fatalf("the notice reached the pane:\n%s", screen)
			}
		})
	}
	// Intervening processes that are not agents are allowed.
	p := f.pane("idle", 2)
	if got := f.s.providerWake(context.Background(), f.session(p.host, p.id), grokTestNotice); got != accepted() {
		t.Fatalf("wake through plain shells: %v", got)
	}
	// tmux must answer for the recorded pane itself.
	p = f.pane("idle", 0)
	session := f.session(p.host, p.id)
	real := f.s.tmux
	f.s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		out, err := real(ctx, executable, socket, args...)
		if len(args) > 0 && args[0] == "display-message" {
			out = strings.Replace(out, p.id, "%999", 1)
		}
		return out, err
	}
	if got := f.s.providerWake(context.Background(), session, grokTestNotice); got != waiting("grok_target_unavailable") {
		t.Fatalf("wake when tmux names another pane: %v", got)
	}
	// tmux before 3.4 prints a tab in a format as "_": an answer joined that way is refused.
	f.s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		out, err := real(ctx, executable, socket, args...)
		if len(args) > 0 && args[0] == "display-message" {
			out = strings.ReplaceAll(out, " ", "_")
		}
		return out, err
	}
	if got := f.s.providerWake(context.Background(), session, grokTestNotice); got != waiting("grok_target_unavailable") {
		t.Fatalf("wake with an underscore-joined answer: %v", got)
	}
	f.s.tmux = real
	if got := f.received(p); got != "" {
		t.Fatalf("received %q", got)
	}
}

// A multi-line draft keeps its text: nothing is typed when any line of the box holds text.
func TestGrokWakeLeavesAMultiLineDraft(t *testing.T) {
	f := newGrokFixture(t)
	program := strings.Replace(grokScreen, "  │ ❯ %s\\n", "  │ ❯ %s\\n  │   synthetic continuation draft\\n", 1)
	if err := os.WriteFile(f.program, []byte(program), 0700); err != nil {
		t.Fatal(err)
	}
	p := f.pane("idle", 0)
	if got := f.s.providerWake(context.Background(), f.session(p.host, p.id), grokTestNotice); got != waiting("receiver_busy") || f.received(p) != "" {
		t.Fatalf("wake into a multi-line draft: %v, input %q", got, f.received(p))
	}
}

// An idle session whose conversation mentions [stop] is still woken.
func TestGrokWakeIgnoresStopInTheConversation(t *testing.T) {
	f := newGrokFixture(t)
	program := strings.Replace(grokScreen, `box "$draft"`, "printf '     ❯ Explain the [stop] marker\\n'\nbox \"$draft\"", 1)
	if err := os.WriteFile(f.program, []byte(program), 0700); err != nil {
		t.Fatal(err)
	}
	p := f.pane("idle", 0)
	if got := f.s.providerWake(context.Background(), f.session(p.host, p.id), grokTestNotice); got != accepted() {
		t.Fatalf("wake with [stop] in the conversation: %v", got)
	}
}

// A notice that does not leave the input box as a submitted prompt is not recorded as delivered.
func TestGrokWakeUnconfirmedSubmission(t *testing.T) {
	f := newGrokFixture(t)
	p := f.pane("deaf", 0)
	if got := f.s.providerWake(context.Background(), f.session(p.host, p.id), grokTestNotice); got != uncertain("pane_submission_unconfirmed") {
		t.Fatalf("wake: %v", got)
	}
}

// The recorded Grok screens: the box stays empty during a turn, so the spinner and the
// cancel bar decide.
func TestGrokIdleScreens(t *testing.T) {
	box := "  ╭────╮\n  │ ❯ %s│\n  ╰────╯\n"
	for screen, idle := range map[string]bool{
		strings.Replace(box, "%s", "    ", 1) + "  Shift+Tab:mode  │  Ctrl+x:shortcuts\n":                                      true,
		strings.Replace(box, "%s", "    ", 1) + "                       [stable]\n":                                            true,
		"    ⠧ Waiting for response… 0.9s  [stop]\n" + strings.Replace(box, "%s", "    ", 1):                                   false,
		strings.Replace(box, "%s", "    ", 1) + "  Shift+Tab:mode  │  Ctrl+c:cancel  │  Ctrl+x:shortcuts\n":                    false,
		strings.Replace(box, "%s", "text", 1) + "  Enter:send  │  Alt+Enter:newline  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n": false,
		"  a sub-agent view without a box\n": false,
		// A multi-line draft whose first line is empty is not an empty box.
		"  ╭────╮\n  │ ❯     │\n  │   continued draft │\n  ╰────╯\n  Shift+Tab:mode  │  Ctrl+x:shortcuts\n": false,
		// Conversation text that mentions [stop] is not the running-turn status.
		"     ❯ Explain the [stop] marker\n" + strings.Replace(box, "%s", "    ", 1) + "  Shift+Tab:mode  │  Ctrl+x:shortcuts\n": true,
		// Dimmed ghost prompt suggestion in an idle box (Grok Build 1.0.100, #932): SGR dim + Tab/→:accept suggestion with no Enter:send.
		strings.Replace(box, "%s", "\x1b[2mrun go test ./...\x1b[0m", 1) + "  Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n":               true,
		strings.Replace(box, "%s", "\x1b[3m\x1b[38;5;244mrun go test ./...\x1b[0m", 1) + "  Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n": true,
		strings.Replace(box, "%s", "\x1b[3;38;5;244mrun go test ./...\x1b[0m", 1) + "  Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n":      true,
		strings.Replace(box, "%s", "\x1b[3;38;5;244mBuild anything\x1b[0m", 1) + "  Ctrl+e:expand thinking  │  Space:prompt  │  Ctrl+x:shortcuts\n":            false,
		strings.Replace(box, "%s", "\x1b[3mitalic only\x1b[0m", 1) + "  Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n":                     false,
		strings.Replace(box, "%s", "\x1b[38;5;244mgray only\x1b[0m", 1) + "  Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n":                false,
		// Dimmed/italic-gray history suggestion of an earlier Koinon wake notice without Enter:send is empty (#1030).
		strings.Replace(box, "%s", "\x1b[3m\x1b[38;5;244m"+grokTestNotice+"\x1b[0m", 1) + "  Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n": true,
		strings.Replace(box, "%s", "\x1b[2m"+grokTestNotice+"\x1b[0m", 1) + "  Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n":               true,
		strings.Replace(box, "%s", "\x1b[2m"+grokTestNotice+"\x1b[0m", 1) + "  Enter:send  │  Tab/→:accept suggestion  │  Shift+Tab:mode\n":                     false,
		strings.Replace(box, "%s", "\x1b[3m\x1b[38;5;244mrun\x1b[23m draft\x1b[0m", 1) + "  Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n":  false,
		strings.Replace(box, "%s", "\x1b[3m\x1b[38;5;244mrun\x1b[39m draft\x1b[0m", 1) + "  Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n":  false,
		strings.Replace(box, "%s", "\x1b[3m\x1b[38;5;244mrun go test\x1b[0m", 1) + "  Enter:send  │  Tab/→:accept suggestion  │  Shift+Tab:mode\n":              false,
		// Undimmed real user draft or unsent wake notice under Tab/→:accept suggestion (even without Enter:send) is never treated as empty (#932, #1030).
		strings.Replace(box, "%s", "rm the old fixtures and", 1) + "  Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n":                 false,
		"  ╭────╮\n  │ ❯ Koinon inbox │\n  │   Read your Koinon inbox. │\n  ╰────╯\n  Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n": false,
		// A real user draft with an inline suggestion still shows Enter:send and is not idle.
		strings.Replace(box, "%s", "draft", 1) + "  Enter:send  │  Tab/→:accept suggestion  │  Shift+Tab:mode\n": false,
	} {
		if got := grokIdle(screen); got != idle {
			t.Errorf("idle %v, want %v:\n%s", got, idle, screen)
		}
	}
	submitted := "     ❯ " + grokTestNotice + "   8:35 PM\n" + strings.Replace(box, "%s", "    ", 1)
	if !grokSubmitted(submitted, grokTestNotice) || grokSubmitted(strings.Replace(box, "%s", grokTestNotice, 1), grokTestNotice) {
		t.Fatal("submission check")
	}
	longNotice := `Koinon inbox "grok":"participant:grok-repo" has waiting sequence range 1-1. Read your Koinon inbox and do the work that its messages ask for.`
	wrappedSubmitted := "     ❯ Koinon inbox \"grok\":\"participant:grok-repo\" has waiting       6:29 PM\n" +
		"       sequence range 1-1. Read your Koinon inbox and do the work\n" +
		"       that its messages ask for.\n" +
		strings.Replace(box, "%s", "    ", 1)
	if !grokSubmitted(wrappedSubmitted, longNotice) {
		t.Fatal("wrapped multi-line Grok #953 submission not confirmed")
	}
}

func TestGrokWakeCopyMode(t *testing.T) {
	ctx := context.Background()
	s, _ := testStore(t)
	clock := time.Now().UTC().Truncate(time.Second)
	s.now = func() time.Time { return clock }
	s.wake.send = s.providerWake

	const (
		sock    = "/tmp/synthetic-grok.sock"
		pane    = "%9"
		hostPID = 300
		start   = int64(54321)
	)
	mode := "1"
	var sendKeys, captures, modeChecks int
	var modeOnCapture string
	box := "  ╭────╮\n  │ ❯     │\n  ╰────╯\n  Shift+Tab:mode  │  Ctrl+x:shortcuts\n"
	var sentNotice string

	sender := join(t, s, "claude", "synthetic-sender", "")
	repo := namedRepo(t, "synthetic")
	reg := joinAs(t, s, "grok", "synthetic-grok-session", repo, "")
	if _, err := s.db.Exec(`UPDATE sessions SET host_pid=?,host_start=?,tmux_socket=?,tmux_pane=? WHERE family='grok' AND id=?`,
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
	s.processCommand = func(pid int) (string, []string, error) { return "/usr/bin/grok", []string{"grok"}, nil }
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
				return mode + "\n", nil
			}
		case "capture-pane":
			captures++
			if modeOnCapture != "" {
				mode = modeOnCapture
				modeOnCapture = ""
			}
			if sentNotice != "" {
				return "     ❯ " + sentNotice + "   6:00 PM\n" + box, nil
			}
			return box, nil
		case "send-keys":
			sendKeys++
			if len(args) >= 2 && args[len(args)-2] == "-l" {
				sentNotice = args[len(args)-1]
			}
			return "", nil
		}
		return "", fmt.Errorf("unexpected tmux args: %v", args)
	}
	sent, err := s.Send(ctx, Key{sender.Family, sender.ID}, reg.Name, "hello")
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
	if sendKeys != 0 || captures != 0 || modeChecks != 1 {
		t.Fatalf("copy mode touched pane: sendKeys=%d captures=%d modeChecks=%d", sendKeys, captures, modeChecks)
	}
	clock = clock.Add(500 * time.Millisecond)
	if err := s.wakeStep(ctx); err != nil {
		t.Fatal(err)
	}
	if modeChecks != 1 {
		t.Fatalf("retried before backoff elapsed: modeChecks=%d", modeChecks)
	}
	clock = clock.Add(500 * time.Millisecond)
	if err := s.wakeStep(ctx); err != nil {
		t.Fatal(err)
	}
	if modeChecks != 2 || sendKeys != 0 {
		t.Fatalf("expected backoff retry without typing: modeChecks=%d sendKeys=%d", modeChecks, sendKeys)
	}

	// Unexpected pane_in_mode output fails closed as grok_target_unavailable without typing.
	mode = "2"
	clock = clock.Add(wakeBackoff(2))
	if err := s.wakeStep(ctx); err != nil {
		t.Fatal(err)
	}
	d, err = s.MessageOutcome(ctx, Key{sender.Family, sender.ID}, sent.ID)
	if err != nil || d.DeliveryState != "waiting" || d.WakeReason != "grok_target_unavailable" || sendKeys != 0 {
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

	// Leaving copy mode allows the next backoff retry to submit cleanly.
	mode = "0"
	clock = clock.Add(wakeBackoff(4))
	if err := s.wakeStep(ctx); err != nil {
		t.Fatal(err)
	}
	d, err = s.MessageOutcome(ctx, Key{sender.Family, sender.ID}, sent.ID)
	if err != nil || d.DeliveryState != "notified" || sendKeys != 2 {
		t.Fatalf("after leaving copy mode: %+v sendKeys=%d err=%v", d, sendKeys, err)
	}
}

// #842: a Grok pane wake that fails before Enter records pane_enter_not_sent and sends no
// Enter, while an Enter failure keeps pane_submission_unconfirmed.
func TestGrokWakePreEnterFailureRecordsEnterNotSent(t *testing.T) {
	const idleScreen = "╭───╮\n│ ❯ │\n╰───╯\n"
	setup := func(t *testing.T, failMode string) (wakeResult, int) {
		t.Helper()
		s, _ := testStore(t)
		sess := join(t, s, "grok", "synthetic-grok-842", "")
		if _, err := fixtureExec(s, `UPDATE sessions SET host_pid=4242,host_start=77,tmux_socket='/tmp/synthetic.sock',tmux_pane='%9' WHERE family='grok' AND id=?`, sess.ID); err != nil {
			t.Fatal(err)
		}
		s.processStart = func(pid int) (int64, error) { return 77, nil }
		s.processParent = func(pid int) (int, error) { return 4242, nil }
		s.processCommand = func(pid int) (string, []string, error) { return "grok", nil, nil }
		typed := false
		enters := 0
		s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
			switch args[0] {
			case "display-message":
				if args[len(args)-1] == "#{pane_in_mode}" {
					if typed && failMode == "mode_after_type" {
						return "1\n", nil
					}
					return "0\n", nil
				}
				return "%9 4242\n", nil
			case "capture-pane":
				return idleScreen, nil
			case "send-keys":
				if len(args) >= 4 && args[3] == "-l" {
					typed = true
					if failMode == "type_error" {
						return "", errors.New("send-keys -l failed")
					}
					return "", nil
				}
				enters++
				if failMode == "enter_error" {
					return "", errors.New("send-keys Enter failed")
				}
				return "", nil
			default:
				return "", nil
			}
		}
		return s.wakeGrok(context.Background(), sess, grokTestNotice), enters
	}

	for _, tc := range []struct {
		mode       string
		wantReason string
		wantEnters int
	}{
		{"type_error", "pane_enter_not_sent", 0},
		{"mode_after_type", "pane_enter_not_sent", 0},
		{"enter_error", "pane_submission_unconfirmed", 1},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			got, enters := setup(t, tc.mode)
			if got != uncertain(tc.wantReason) || enters != tc.wantEnters {
				t.Fatalf("got %+v enters=%d, want uncertain(%s) enters=%d", got, enters, tc.wantReason, tc.wantEnters)
			}
		})
	}
}

// #842: through the scheduler, a pre-Enter failure records uncertain/pane_enter_not_sent,
// uses no notice, retries with normal backoff, and waits as receiver_busy when typed text
// remains in Grok's input box.
func TestGrokWakePreEnterFailureThroughTheScheduler(t *testing.T) {
	ctx := context.Background()
	s, _ := testStore(t)
	clock := s.now()
	s.now = func() time.Time { return clock }
	s.wake.send = s.providerWake
	sender := join(t, s, "claude", "synthetic-sender-842", "")
	receiver := join(t, s, "grok", "synthetic-receiver-842", "")
	if _, err := fixtureExec(s, `UPDATE sessions SET host_pid=4242,host_start=77,tmux_socket='/tmp/synthetic.sock',tmux_pane='%9' WHERE family='grok' AND id=?`, receiver.ID); err != nil {
		t.Fatal(err)
	}
	s.processStart = func(pid int) (int64, error) { return 77, nil }
	s.processParent = func(pid int) (int, error) { return 4242, nil }
	s.processCommand = func(pid int) (string, []string, error) { return "grok", nil, nil }

	screen := "╭───╮\n│ ❯ │\n╰───╯\n"
	enters := 0
	s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		switch args[0] {
		case "display-message":
			if args[len(args)-1] == "#{pane_in_mode}" {
				return "0\n", nil
			}
			return "%9 4242\n", nil
		case "capture-pane":
			return screen, nil
		case "send-keys":
			if len(args) >= 4 && args[3] == "-l" {
				// Partial text stays in the input box after typing fails.
				screen = "╭───╮\n│ ❯ Koinon inbox │\n╰───╯\n"
				return "", errors.New("send-keys -l failed")
			}
			enters++
			return "", nil
		default:
			return "", nil
		}
	}

	sent, err := s.Send(ctx, Key{sender.Family, sender.ID}, receiver.Name, "hello grok")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.wakeStep(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := s.MessageOutcome(ctx, Key{sender.Family, sender.ID}, sent.ID)
	if err != nil || d.DeliveryState != "uncertain" || d.WakeReason != "pane_enter_not_sent" || d.Notices != 0 || enters != 0 {
		t.Fatalf("after typing failure: %+v enters=%d err=%v", d, enters, err)
	}

	// Next backoff retry sees the retained text in the input box and waits as receiver_busy.
	clock = clock.Add(wakeBackoff(1))
	if err := s.wakeStep(ctx); err != nil {
		t.Fatal(err)
	}
	d, err = s.MessageOutcome(ctx, Key{sender.Family, sender.ID}, sent.ID)
	if err != nil || d.DeliveryState != "waiting" || d.WakeReason != "receiver_busy" || d.Notices != 0 || enters != 0 {
		t.Fatalf("after retry with retained draft: %+v enters=%d err=%v", d, enters, err)
	}
}

func TestGrokWakeIgnoresGhostSuggestion(t *testing.T) {
	f := newGrokFixture(t)
	program := strings.Replace(grokScreen,
		`if [ "$state" = busy ]; then printf '  Shift+Tab:mode  │  Ctrl+c:cancel\n'; else printf '  Shift+Tab:mode  │  Ctrl+x:shortcuts\n'; fi`,
		`if [ "$state" = busy ]; then printf '  Shift+Tab:mode  │  Ctrl+c:cancel\n'; elif [ "$state" = suggestion ]; then printf '  Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n'; else printf '  Shift+Tab:mode  │  Ctrl+x:shortcuts\n'; fi`, 1)
	program = strings.Replace(program,
		`[ "$state" = draft ] && draft="synthetic draft"`,
		`[ "$state" = draft ] && draft="synthetic draft"; [ "$state" = suggestion ] && draft="$(printf '\033[2msummarize recent commits\033[0m')"`, 1)
	if err := os.WriteFile(f.program, []byte(program), 0700); err != nil {
		t.Fatal(err)
	}
	p := f.pane("suggestion", 0)
	if got := f.s.providerWake(context.Background(), f.session(p.host, p.id), grokTestNotice); got != accepted() {
		t.Fatalf("wake with ghost suggestion: got %v, want accepted", got)
	}
	if got := f.received(p); got != grokTestNotice+"\n" {
		t.Fatalf("received %q, want %q", got, grokTestNotice+"\n")
	}
	// Koinon's own unsent notice in the input box with an accept-suggestion footer is NOT idle.
	unsentScreen := "╭───────╮\n│ ❯ " + grokTestNotice + " │\n╰───────╯\n  Tab/→:accept suggestion  │  Shift+Tab:mode\n"
	if grokIdle(unsentScreen) {
		t.Fatal("grokIdle treated Koinon's own unsent notice as an empty box")
	}

	placeholderScreen := "╭───────╮\n│ ❯ \033[2mBuild anything\033[0m │\n╰───────╯\n  Ctrl+e:expand thinking  │  Space:prompt  │  Ctrl+l:add to chat  │  Ctrl+x:shortcuts\n"
	if !grokIdle(placeholderScreen) {
		t.Fatal("grokIdle treated dimmed 'Build anything' placeholder as busy")
	}
	plainPlaceholderScreen := "╭───────╮\n│ ❯ Build anything │\n╰───────╯\n  Ctrl+e:expand thinking  │  Space:prompt  │  Ctrl+l:add to chat  │  Ctrl+x:shortcuts\n"
	if grokIdle(plainPlaceholderScreen) {
		t.Fatal("grokIdle treated undimmed 'Build anything' as empty")
	}
	typedPlaceholderScreen := "╭───────╮\n│ ❯ \033[2mBuild anything\033[0m │\n╰───────╯\n  Enter:send  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n"
	if grokIdle(typedPlaceholderScreen) {
		t.Fatal("grokIdle treated 'Build anything' with Enter:send as empty")
	}
	// Live Grok Build 1.0.50 capture (#1047): 24-bit truecolor dark gray 38;2;78;78;78m.
	truecolorPlaceholderScreen := "  \033[38;2;50;50;55m╭──────────────╮\033[39m  \n" +
		"  \033[38;2;50;50;55m│\033[38;2;155;155;155m \033[38;2;65;65;65m❯ \033[38;2;78;78;78mBuild anything\033[38;2;155;155;155m   \033[38;2;50;50;55m│\033[39m  \n" +
		"  \033[38;2;50;50;55m╰──────────────╯\033[39m  \n" +
		"  \033[1m\033[38;2;200;200;200mCtrl+e\033[0m\033[38;2;108;108;108m:expand thinking  │  Space:prompt  │  Ctrl+x:shortcuts\033[39m\n"
	if !grokIdle(truecolorPlaceholderScreen) {
		t.Fatal("grokIdle treated truecolor dark-gray 'Build anything' placeholder as busy")
	}
	brightTruecolorScreen := "╭───────╮\n│ ❯ \033[38;2;155;155;155mBuild anything\033[0m │\n╰───────╯\n  Ctrl+e:expand thinking  │  Space:prompt  │  Ctrl+x:shortcuts\n"
	if grokIdle(brightTruecolorScreen) {
		t.Fatal("grokIdle treated bright truecolor 'Build anything' as empty")
	}
	tintedTruecolorScreen := "╭───────╮\n│ ❯ \033[38;2;78;90;78mBuild anything\033[0m │\n╰───────╯\n  Ctrl+e:expand thinking  │  Space:prompt  │  Ctrl+x:shortcuts\n"
	if grokIdle(tintedTruecolorScreen) {
		t.Fatal("grokIdle treated non-neutral truecolor 'Build anything' as empty")
	}
	truecolorWithSubmitScreen := "╭───────╮\n│ ❯ \033[38;2;78;78;78mBuild anything\033[0m │\n╰───────╯\n  Enter:send  │  Shift+Tab:mode  │  Ctrl+x:shortcuts\n"
	if grokIdle(truecolorWithSubmitScreen) {
		t.Fatal("grokIdle treated truecolor 'Build anything' with Enter:send as empty")
	}
	truecolorOtherTextScreen := "╭───────╮\n│ ❯ \033[38;2;78;78;78mexplain this file\033[0m │\n╰───────╯\n  Ctrl+e:expand thinking  │  Space:prompt  │  Ctrl+x:shortcuts\n"
	if grokIdle(truecolorOtherTextScreen) {
		t.Fatal("grokIdle treated truecolor non-placeholder text as empty")
	}
}

func TestGrokWakeConfirmsDimmedPlaceholderAfterEnter(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	repo := namedRepo(t, "koinon")
	s.processStart = func(int) (int64, error) { return 77, nil }
	s.processParent = func(int) (int, error) { return 1, nil }
	s.processCommand = func(int) (string, []string, error) { return "/opt/xai/grok/bin/grok-native", []string{"grok"}, nil }

	launchID, err := s.CreateLaunch(ctx, LaunchTarget{Family: "grok", Directory: repo, CLI: "/opt/xai/grok/bin/grok-native", HostPID: 100})
	if err != nil {
		t.Fatal(err)
	}
	target, err := s.Register(ctx, Registration{
		Family: "grok", ID: "grok-dim-confirm", Repository: repo, Directory: repo, TTLSeconds: 900, LaunchID: launchID,
		Ancestors: []int{100}, Tmux: &TmuxPane{Socket: "/synthetic/tmux", Pane: "%1"},
	})
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name           string
		idleScreen     string
		submittedPlain string
	}{
		{
			name:           "build anything placeholder",
			idleScreen:     "╭───────╮\n│ ❯ \033[2mBuild anything\033[0m │\n╰───────╯\n  Ctrl+e:expand thinking  │  Space:prompt  │  Ctrl+l:add to chat  │  Ctrl+x:shortcuts\n",
			submittedPlain: "  ❯ " + grokTestNotice + "   12:00 PM\n\n╭───────╮\n│ ❯ Build anything │\n╰───────╯\n  Ctrl+e:expand thinking  │  Space:prompt  │  Ctrl+l:add to chat  │  Ctrl+x:shortcuts\n",
		},
		{
			name:           "truecolor gray build anything placeholder",
			idleScreen:     "╭───────╮\n│ ❯ \033[38;2;78;78;78mBuild anything\033[0m │\n╰───────╯\n  Ctrl+e:expand thinking  │  Space:prompt  │  Ctrl+l:add to chat  │  Ctrl+x:shortcuts\n",
			submittedPlain: "  ❯ " + grokTestNotice + "   12:00 PM\n\n╭───────╮\n│ ❯ Build anything │\n╰───────╯\n  Ctrl+e:expand thinking  │  Space:prompt  │  Ctrl+l:add to chat  │  Ctrl+x:shortcuts\n",
		},
		{
			name:           "ghost suggestion",
			idleScreen:     "╭───────╮\n│ ❯ \033[2mexplain this file\033[0m │\n╰───────╯\n  Tab/→:accept suggestion\n",
			submittedPlain: "  ❯ " + grokTestNotice + "   12:00 PM\n\n╭───────╮\n│ ❯ explain this file │\n╰───────╯\n  Tab/→:accept suggestion\n",
		},
		{
			name:           "italic gray ghost suggestion",
			idleScreen:     "╭───────╮\n│ ❯ \033[3m\033[38;5;244mexplain this file\033[0m │\n╰───────╯\n  Tab/→:accept suggestion\n",
			submittedPlain: "  ❯ " + grokTestNotice + "   12:00 PM\n\n╭───────╮\n│ ❯ explain this file │\n╰───────╯\n  Tab/→:accept suggestion\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			submittedWithDim := "  ❯ " + grokTestNotice + "   12:00 PM\n\n" + tc.idleScreen
			sentEnter := false
			s.tmux = func(_ context.Context, _, _ string, args ...string) (string, error) {
				if len(args) == 0 {
					return "", nil
				}
				switch args[0] {
				case "display-message":
					if args[len(args)-1] == "#{pane_in_mode}" {
						return "0", nil
					}
					return "%1 100", nil
				case "send-keys":
					for _, a := range args {
						if a == "Enter" {
							sentEnter = true
						}
					}
					return "", nil
				case "capture-pane":
					hasE := false
					for _, a := range args {
						if a == "-e" {
							hasE = true
						}
					}
					if !sentEnter {
						if hasE {
							return tc.idleScreen, nil
						}
						return tc.submittedPlain, nil
					}
					if hasE {
						return submittedWithDim, nil
					}
					return tc.submittedPlain, nil
				}
				return "", nil
			}

			if got := s.providerWake(ctx, target, grokTestNotice); got != accepted() {
				t.Fatalf("providerWake with dimmed %s after Enter: got %+v, want accepted", tc.name, got)
			}
		})
	}
}

func TestGrokWakeRetriesEnterAndAlertsOnUnsentNotice(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	repo := namedRepo(t, "koinon")
	s.processStart = func(pid int) (int64, error) { return 77, nil }
	s.processParent = func(pid int) (int, error) { return 1, nil }
	s.processCommand = func(pid int) (string, []string, error) { return "/opt/xai/grok/bin/grok-native", []string{"grok"}, nil }

	coord, err := s.Register(ctx, Registration{Family: "agy", ID: "coord-1", Repository: repo, Directory: repo, TTLSeconds: 900})
	if err != nil {
		t.Fatal(err)
	}
	launchID, err := s.CreateLaunch(ctx, LaunchTarget{Family: "grok", Directory: repo, CLI: "/opt/xai/grok/bin/grok-native", HostPID: 100})
	if err != nil {
		t.Fatal(err)
	}
	member, err := s.Register(ctx, Registration{
		Family: "grok", ID: "grok-1", Repository: repo, Directory: repo, TTLSeconds: 900, LaunchID: launchID,
		Ancestors: []int{100}, Tmux: &TmuxPane{Socket: "/synthetic/tmux", Pane: "%1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.MonitorManage(ctx, MonitorRequest{
		Caller: Key{coord.Family, coord.ID}, Action: "start", Kind: "team", Members: []string{member.Name},
	}); err != nil {
		t.Fatal(err)
	}

	notice := wakeNotice(wakeBatch{Session: member, Target: member, First: 1, Last: 1})
	if !strings.Contains(notice, "do the work that its messages ask for") {
		t.Fatalf("grok wakeNotice: %q", notice)
	}
	idleScreen := "╭───────╮\n│ ❯ │\n╰───────╯\n  Shift+Tab:mode  │  Ctrl+x:shortcuts\n"
	unsentScreen := "╭───────╮\n│ ❯ " + notice + " │\n╰───────╯\n  Tab/→:accept suggestion  │  Shift+Tab:mode\n"

	var keys []string
	typed := false
	s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		switch args[0] {
		case "display-message":
			if args[len(args)-1] == "#{pane_in_mode}" {
				return "0\n", nil
			}
			return "%1 100\n", nil
		case "capture-pane":
			if !typed {
				return idleScreen, nil
			}
			return unsentScreen, nil
		case "send-keys":
			if len(args) >= 4 && args[3] == "-l" {
				typed = true
				keys = append(keys, "LITERAL")
				return "", nil
			}
			keys = append(keys, args[len(args)-1])
			return "", nil
		default:
			return "", nil
		}
	}

	got := s.wakeGrok(ctx, member, notice)
	if got.State != "failed" || got.Reason != "pane_wake_unsent" {
		t.Fatalf("wakeGrok unsent result: %+v, want failed/pane_wake_unsent", got)
	}
	// Expect literal notice, 3 Enter attempts, then C-u to clear the unsent box (no Tab).
	wantKeys := "LITERAL,Enter,Enter,Enter,C-u"
	if strings.Join(keys, ",") != wantKeys {
		t.Fatalf("keys sent = %q, want %q", strings.Join(keys, ","), wantKeys)
	}
	inbox, err := s.ReadInbox(ctx, Key{coord.Family, coord.ID}, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox.Messages) != 1 || inbox.Messages[0].SystemKind != paneAlertKind || !strings.Contains(inbox.Messages[0].Body, "["+paneAlertUnsentInput+"]") {
		t.Fatalf("expected unsent_input pane_alert for team lead, got %+v", inbox.Messages)
	}

	// If an approval dialog appears before retry Enter, wakeGrok must not send Enter and must
	// return uncertain/pane_submission_unconfirmed.
	keys = nil
	typed = false
	dialogScreen := "  ┃  ›  Run command\n  ┃  Auto-review blocked this action.\n  ┃  2 (●) Yes, proceed\n  ┃  3 (○) No, reject\n  ┃    (○) Yes, and don't ask again\n\n  2/3:select  │  Tab:next option  │  Ctrl+c:cancel\n"
	s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		switch args[0] {
		case "display-message":
			if args[len(args)-1] == "#{pane_in_mode}" {
				return "0\n", nil
			}
			return "%1 100\n", nil
		case "capture-pane":
			if !typed {
				return idleScreen, nil
			}
			return dialogScreen, nil
		case "send-keys":
			if len(args) >= 4 && args[3] == "-l" {
				typed = true
				keys = append(keys, "LITERAL")
				return "", nil
			}
			keys = append(keys, args[len(args)-1])
			return "", nil
		default:
			return "", nil
		}
	}
	got = s.wakeGrok(ctx, member, notice)
	if got.State != "uncertain" || got.Reason != "pane_submission_unconfirmed" {
		t.Fatalf("wakeGrok when dialog appears before retry: %+v, want uncertain/pane_submission_unconfirmed", got)
	}
	if strings.Join(keys, ",") != "LITERAL,Enter" {
		t.Fatalf("keys sent when dialog appeared = %q, want LITERAL,Enter", strings.Join(keys, ","))
	}

	// Verify recordWake persists failed/pane_wake_unsent, clears wake_next_at, and notifies the maintainer.
	msg, err := s.Send(ctx, Key{coord.Family, coord.ID}, member.Name, "check unsent failed")
	if err != nil {
		t.Fatal(err)
	}
	b := wakeBatch{Session: member, Target: member, First: msg.Seq, Last: msg.Seq}
	if err := s.recordWake(ctx, b, wakeResult{"uncertain", "attempt_in_progress"}, 1, false); err != nil {
		t.Fatal(err)
	}
	if err := s.recordWake(ctx, b, wakeResult{State: "failed", Reason: "pane_wake_unsent"}, 1, false); err != nil {
		t.Fatal(err)
	}
	outcome, err := s.MessageOutcome(ctx, Key{coord.Family, coord.ID}, msg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.DeliveryState != "failed" || outcome.DeliveryReason != "pane_wake_unsent" {
		t.Fatalf("outcome = %+v, want failed/pane_wake_unsent", outcome)
	}
	var maintBody string
	if err := s.db.QueryRowContext(ctx, `SELECT body FROM messages WHERE recipient_family=? AND recipient_id=? ORDER BY seq DESC LIMIT 1`, maintainerKey.Family, maintainerKey.ID).Scan(&maintBody); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(maintBody, "pane_wake_unsent") {
		t.Fatalf("expected maintainer notice for pane_wake_unsent, got %q", maintBody)
	}
}

func TestGrokWakeOldTranscriptWithDimmedSuggestion(t *testing.T) {
	parallelTest(t)
	s, _ := testStore(t)
	ctx := context.Background()
	repo := namedRepo(t, "grok-old")
	s.processStart = func(pid int) (int64, error) { return 42, nil }
	s.processParent = func(pid int) (int, error) { return 1, nil }
	s.processCommand = func(pid int) (string, []string, error) { return "/opt/xai/grok/bin/grok-native", []string{"grok"}, nil }

	launchID, err := s.CreateLaunch(ctx, LaunchTarget{Family: "grok", Directory: repo, CLI: "/opt/xai/grok/bin/grok-native", HostPID: 100})
	if err != nil {
		t.Fatal(err)
	}
	member, err := s.Register(ctx, Registration{
		Family: "grok", ID: "grok-old", Repository: repo, Directory: repo, TTLSeconds: 900, LaunchID: launchID,
		Ancestors: []int{100}, Tmux: &TmuxPane{Socket: "/synthetic/tmux", Pane: "%1"},
	})
	if err != nil {
		t.Fatal(err)
	}

	notice := wakeNotice(wakeBatch{Session: member, Target: member, First: 1, Last: 1})
	oldTranscriptAndGhost := "  ❯ " + notice + "   8:35 PM\n" +
		"╭───────╮\n│ ❯ \x1b[2m" + notice + "\x1b[0m │\n╰───────╯\n" +
		"  Tab/→:accept suggestion  │  Shift+Tab:mode\n"
	newTranscript := "  ❯ " + notice + "   8:35 PM\n" +
		"  ❯ " + notice + "   8:40 PM\n" +
		"╭───────╮\n│ ❯   │\n╰───────╯\n" +
		"  Shift+Tab:mode\n"
	scrolledTranscript := "  ❯ " + notice + "   8:40 PM\n" +
		"╭───────╮\n│ ❯   │\n╰───────╯\n" +
		"  Shift+Tab:mode\n"

	var keys []string
	var captureHasJ []bool
	s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		switch args[0] {
		case "display-message":
			if args[len(args)-1] == "#{pane_in_mode}" {
				return "0\n", nil
			}
			return "%1 100\n", nil
		case "capture-pane":
			hasJ := false
			for _, a := range args {
				if a == "-J" {
					hasJ = true
				}
			}
			captureHasJ = append(captureHasJ, hasJ)
			return oldTranscriptAndGhost, nil
		case "send-keys":
			if len(args) >= 4 && args[3] == "-l" {
				keys = append(keys, "LITERAL")
				return "", nil
			}
			keys = append(keys, args[len(args)-1])
			return "", nil
		default:
			return "", nil
		}
	}
	got := s.wakeGrok(ctx, member, notice)
	if got.State != "uncertain" || got.Reason != "pane_submission_unconfirmed" {
		t.Fatalf("stale transcript + dimmed suggestion = %+v, want uncertain/pane_submission_unconfirmed", got)
	}
	if strings.Join(keys, ",") != "LITERAL,Enter" {
		t.Fatalf("keys sent on dimmed suggestion = %q, want LITERAL,Enter", strings.Join(keys, ","))
	}
	if len(captureHasJ) < 2 || !captureHasJ[0] || !captureHasJ[1] {
		t.Fatalf("expected -J on both pre-send and post-send captures, got %v", captureHasJ)
	}

	sent := false
	s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		switch args[0] {
		case "display-message":
			if args[len(args)-1] == "#{pane_in_mode}" {
				return "0\n", nil
			}
			return "%1 100\n", nil
		case "capture-pane":
			if !sent {
				return oldTranscriptAndGhost, nil
			}
			return newTranscript, nil
		case "send-keys":
			if len(args) >= 4 && args[3] == "Enter" {
				sent = true
			}
			return "", nil
		default:
			return "", nil
		}
	}
	got = s.wakeGrok(ctx, member, notice)
	if got != accepted() {
		t.Fatalf("second matching transcript row = %+v, want %+v", got, accepted())
	}

	sent = false
	s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		switch args[0] {
		case "display-message":
			if args[len(args)-1] == "#{pane_in_mode}" {
				return "0\n", nil
			}
			return "%1 100\n", nil
		case "capture-pane":
			if !sent {
				return oldTranscriptAndGhost, nil
			}
			return scrolledTranscript, nil
		case "send-keys":
			if len(args) >= 4 && args[3] == "Enter" {
				sent = true
			}
			return "", nil
		default:
			return "", nil
		}
	}
	got = s.wakeGrok(ctx, member, notice)
	if got != accepted() {
		t.Fatalf("scrolled viewport with new timestamped transcript row = %+v, want %+v", got, accepted())
	}

	bgBefore := "  ❯ " + notice + "   8:35 PM\n" +
		"  Background task running\n" +
		"╭───────╮\n│ ❯ \x1b[2m" + notice + "\x1b[0m │\n╰───────╯\n" +
		"  Tab/→:accept suggestion  │  Shift+Tab:mode\n"
	bgAfter := "  ❯ " + notice + "   8:35 PM\n" +
		"  Background task done\n" +
		"╭───────╮\n│ ❯ \x1b[2m" + notice + "\x1b[0m │\n╰───────╯\n" +
		"  Tab/→:accept suggestion  │  Shift+Tab:mode\n"
	sent = false
	s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		switch args[0] {
		case "display-message":
			if args[len(args)-1] == "#{pane_in_mode}" {
				return "0\n", nil
			}
			return "%1 100\n", nil
		case "capture-pane":
			if !sent {
				return bgBefore, nil
			}
			return bgAfter, nil
		case "send-keys":
			if len(args) >= 4 && args[3] == "Enter" {
				sent = true
			}
			return "", nil
		default:
			return "", nil
		}
	}
	got = s.wakeGrok(ctx, member, notice)
	if got.State != "uncertain" || got.Reason != "pane_submission_unconfirmed" {
		t.Fatalf("unrelated background line change with stale prompt = %+v, want uncertain/pane_submission_unconfirmed", got)
	}

	twoOldBefore := "  ❯ " + notice + "   8:35 PM\n" +
		"  ❯ " + notice + "   8:38 PM\n" +
		"╭───────╮\n│ ❯ \x1b[2m" + notice + "\x1b[0m │\n╰───────╯\n" +
		"  Tab/→:accept suggestion  │  Shift+Tab:mode\n"
	oneScrolledOffAfter := "  ❯ " + notice + "   8:38 PM\n" +
		"  Background task done\n" +
		"╭───────╮\n│ ❯ \x1b[2m" + notice + "\x1b[0m │\n╰───────╯\n" +
		"  Tab/→:accept suggestion  │  Shift+Tab:mode\n"
	sent = false
	s.tmux = func(ctx context.Context, executable, socket string, args ...string) (string, error) {
		switch args[0] {
		case "display-message":
			if args[len(args)-1] == "#{pane_in_mode}" {
				return "0\n", nil
			}
			return "%1 100\n", nil
		case "capture-pane":
			if !sent {
				return twoOldBefore, nil
			}
			return oneScrolledOffAfter, nil
		case "send-keys":
			if len(args) >= 4 && args[3] == "Enter" {
				sent = true
			}
			return "", nil
		default:
			return "", nil
		}
	}
	got = s.wakeGrok(ctx, member, notice)
	if got.State != "uncertain" || got.Reason != "pane_submission_unconfirmed" {
		t.Fatalf("two old rows with one scrolled off = %+v, want uncertain/pane_submission_unconfirmed", got)
	}
}
