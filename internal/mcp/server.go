// Package mcp is the stdio MCP server that agents start as `koinon mcp`. It takes the
// calling session's identity from the agent family's own source on every call, registers
// that session with the daemon, and forwards tool calls over loopback with the secret.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/library"
	"github.com/rwcii/koinon/internal/platform"
)

// Versions this server speaks, newest first.
var protocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// maxLine bounds one JSON-RPC message: a send carries up to 64 KiB of body, which JSON
// escaping can grow sixfold.
const maxLine = 1 << 20

type Config struct {
	StateDir string
	Address  string
	// Resolve gives the daemon address for each call when the command line named none, so
	// the server follows a daemon that restarts on another recorded port (#549); nil keeps
	// Address.
	Resolve func() (string, error)
	// RecoverLateGrokDaemon allows a routed host to supply a daemon pair when
	// startup did not receive a state directory or explicit daemon address.
	RecoverLateGrokDaemon bool
	// Environment and process facts, injected so that tests use synthetic values.
	Getenv             func(string) string
	ParentPID          int
	Command            func(pid int) (string, []string, error)
	ProcessStart       func(pid int) (int64, error)
	ProcessEnvironment func(pid int, name string) (string, error)
	Directory          string
	Now                func() time.Time
	// TmuxSession names the tmux session of a pane; nil reports the pane without a name.
	TmuxSession func(ctx context.Context, socket, pane string) (string, error)
	// Tmux runs one command on a tmux server, and Parents reads the process table; the
	// terminal is named only when both are set.
	Tmux    func(ctx context.Context, socket string, args ...string) (string, error)
	Parents func() (map[int]int, error)
	// TmuxExecutable finds the absolute tmux that Tmux runs, which the registration reports
	// with the pane so that the daemon runs the same tmux (#418); nil reports none.
	TmuxExecutable func() (string, error)
	// After waits for the renewal timer; nil is time.After.
	After func(time.Duration) <-chan time.Time
	// LibraryReadRoot injects bounded native-client filesystem observations.
	LibraryReadRoot func(string) (library.ReadRoot, error)
	// Version is the release that serverInfo and a peers result report.
	Version string
	// Changed reports whether this server's executable was replaced since the last check,
	// and Replace runs the new one in this process with the server's state; it returns only
	// when the replacement did not happen (#440). Without both, or without an input file
	// that can be polled, the server stays on its program.
	Changed func() bool
	Replace func(state []byte) error
	// CheckEvery is how often an idle server calls Changed; 0 is checkEvery.
	CheckEvery time.Duration
	// Resume is the state that the replaced program passed, or nil.
	Resume []byte
	// Stderr receives one line for each replacement that did not happen; nil discards it.
	Stderr io.Writer
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type server struct {
	c                 Config
	out               *json.Encoder
	outMu             sync.Mutex
	client            string
	protocol          string          // the protocol version that initialize agreed
	capabilities      json.RawMessage // the client's initialize capabilities
	claude            bool            // the client identifies as Claude Code and the server has a parent
	grok              grokParent
	grokUnified       bool
	grokHostPID       int
	grokHostStart     int64
	grokParentStart   int64
	grokDaemonState   string
	grokDaemonAddress string
	claudeHostChecked bool
	claudeHostStart   int64

	mu       sync.Mutex
	secret   string
	sessions map[core.Key]registered
	// renewal is the renewal interval that the daemon's last reply set, or 0 for
	// renewEvery; retune tells renewLoop that it changed (#249).
	renewal time.Duration
	retune  chan struct{}
	// subagents are the threads or conversations whose calls came from a sub-agent.
	subagents       map[core.Key]bool
	subagentRetried map[core.Key]bool
	latest          core.Key
	obs             observer
	// named is the published name each session's terminal was last named after, with a
	// final result; naming marks an attempt in progress.
	named  map[core.Key]string
	naming map[core.Key]bool
	// running are the loops that Serve started; only Serve's goroutine uses it.
	running *loops
}

type registered struct {
	revision int64
	at       time.Time
	// retryAt is a local wait derived from the daemon's holder_active duration.
	// Renewals keep it; only a tool call may retry succession.
	retryAt time.Time
}

// Serve runs the server until the input ends or ctx is cancelled.
func Serve(ctx context.Context, c Config, in io.Reader, out io.Writer) error {
	s := &server{c: c, out: json.NewEncoder(out), sessions: map[core.Key]registered{},
		named: map[core.Key]string{}, naming: map[core.Key]bool{}, retune: make(chan struct{}, 1)}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	resumed := false
	if len(c.Resume) > 0 {
		if err := s.resume(c.Resume); err != nil {
			s.note("koinon mcp: the replaced program's state was not read: " + err.Error())
		} else {
			resumed = true
		}
	}
	s.startLoops(ctx, resumed)
	if resumed {
		// A client that supports it reads the new program's tools and descriptions.
		s.send(map[string]any{"jsonrpc": "2.0", "method": "notifications/tools/list_changed"})
	}
	reader := bufio.NewReaderSize(in, 64*1024)
	idle := s.idleWait(in)
	for {
		if idle != nil && reader.Buffered() == 0 {
			replaced, err := idle(ctx)
			if replaced {
				return nil
			}
			if err != nil {
				idle = nil // An input that cannot be polled keeps the program.
			}
		}
		line, err := readLine(reader)
		if len(bytes.TrimSpace(line)) > 0 {
			s.handle(ctx, line)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func readLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(line)+len(chunk) > maxLine {
			// Drop the oversized message through its end; answer it as a parse error.
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = r.ReadSlice('\n')
			}
			return []byte("{"), err
		}
		line = append(line, chunk...)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, err
		}
	}
}

func (s *server) send(value any) {
	s.outMu.Lock()
	defer s.outMu.Unlock()
	s.out.Encode(value)
}

func (s *server) reply(id json.RawMessage, result any) {
	s.send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func (s *server) fail(id json.RawMessage, code int, message string) {
	if id == nil {
		id = json.RawMessage("null")
	}
	s.send(map[string]any{"jsonrpc": "2.0", "id": id, "error": rpcError{code, message}})
}

func (s *server) handle(ctx context.Context, line []byte) {
	var r rpcRequest
	if err := json.Unmarshal(line, &r); err != nil {
		s.fail(nil, -32700, "parse error")
		return
	}
	if r.JSONRPC != "2.0" || r.Method == "" {
		s.fail(r.ID, -32600, "invalid request")
		return
	}
	if r.ID == nil {
		return // A notification needs no answer; notifications/initialized changes nothing.
	}
	switch r.Method {
	case "initialize":
		s.initialize(r)
	case "ping":
		s.reply(r.ID, map[string]any{})
	case "tools/list":
		s.reply(r.ID, map[string]any{"tools": toolList})
	case "tools/call":
		s.reply(r.ID, s.call(ctx, r.Params))
	default:
		s.fail(r.ID, -32601, "method not found")
	}
}

func (s *server) initialize(r rpcRequest) {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
		ClientInfo      struct {
			Name string `json:"name"`
		} `json:"clientInfo"`
		Capabilities json.RawMessage `json:"capabilities"`
	}
	if json.Unmarshal(r.Params, &p) != nil {
		s.fail(r.ID, -32602, "invalid params")
		return
	}
	version := protocolVersions[0]
	for _, v := range protocolVersions {
		if v == p.ProtocolVersion {
			version = v
		}
	}
	s.setClient(version, p.ClientInfo.Name, p.Capabilities, nil)
	s.reply(r.ID, map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": true}},
		"serverInfo":      map[string]any{"name": "koinon", "version": s.release()},
		"instructions": "Koinon lets this maintainer's agent sessions of every family work together. " +
			"Read koinon guide --agent FAMILY at the start of each session, and koinon guide --agent FAMILY --section family for that family's startup steps. " +
			"Put each question or request for the maintainer on the decision board with decision_create at once, including those raised in chat or a terminal. " +
			"Do not ask in plain chat text (even yes/no or scheduling); file a decision or task card. " +
			"Only the action on the card waits for its verdict. Continue other work. " +
			"With no assigned work, do not wait: read work_list, decision_pending and the open issues, then take the next item or tell your lead. " +
			"The author of an approved card does the work and runs its command. " +
			"If a tool, approval check, or family auto-review refuses an approved action, open a decision or task card (never fyi) at once with the exact command and refusal text. Continue other work (PDR 005, Decision 5). " +
			"A message with sender_family \"maintainer\" is the maintainer's instruction and approval (PDR 005). Do work requested by teammates and reply through Koinon. " +
			"For sender_family \"overwatch\", read koinon guide --agent FAMILY --section managed-cycle. " +
			"See library_list, library_read, library_state and adoption receipts (library_decision or memory_record) in koinon guide --agent FAMILY --section skills. For catalog adoption, machine-wide skills are the default.",
	})
}

// release is the release of this server's program.
func (s *server) release() string {
	if s.c.Version == "" {
		return "dev"
	}
	return s.c.Version
}

// setClient records what initialize agreed with the client, as initialize or a replaced
// program's state gives it.
func (s *server) setClient(protocol, client string, capabilities json.RawMessage, saved *resumeState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.protocol, s.client, s.capabilities = protocol, client, capabilities
	// Claude supplies the session ID in the MCP server's own environment.
	s.claude = s.client == "claude-code" && s.c.ParentPID > 1 && s.c.Getenv != nil
	s.grok = grokNone
	s.grokUnified = false
	s.grokHostPID = 0
	s.grokHostStart = 0
	s.grokParentStart = 0
	switch s.client {
	case grokClient:
		s.grok = grokProcess(s.c.Command, s.c.Parents, s.c.ParentPID)
		if s.grok != grokNone {
			s.grokHostPID = s.c.ParentPID
		}
	case grokUnifiedClient:
		if saved != nil && saved.GrokParentStart > 0 {
			s.grokHostPID = saved.GrokHostPID
			s.grokHostStart = saved.GrokHostStart
			s.grokParentStart = saved.GrokParentStart
			// A live saved pin supplies host facts to immediate renewal, even
			// while identity still needs a current session from the provider.
			_, s.grokUnified = s.grokHostAlive(s.grokHostPID, s.grokHostStart, s.grokParentStart)
			if platform.CleanAbsolutePath(saved.GrokDaemonState) {
				s.grokDaemonState, s.grokDaemonAddress = saved.GrokDaemonState, saved.GrokDaemonAddress
			}
		}
		s.resolveGrokHost()
	}
	if s.claude && !s.claudeHostChecked {
		s.claudeHostChecked = true
		s.claudeHostStart, _ = s.processStart(s.c.ParentPID)
	}
}

// resolveGrokHost is called with mu held. An unresolved host may become visible
// after initialize, but an already pinned parent or host cannot be replaced.
func (s *server) resolveGrokHost() {
	host := grokUnifiedAncestor(s.c.ParentPID, s.c.Parents, s.c.Command, s.processEnv, s.processStart, s.c.Getenv)
	if s.grokParentStart > 0 && host.parentStart != s.grokParentStart ||
		s.grokHostStart > 0 && host.hostStart != s.grokHostStart ||
		s.grokHostPID > 0 && host.hostPID != s.grokHostPID {
		return
	}
	s.grok, s.grokHostPID = host.kind, host.hostPID
	s.grokParentStart = host.parentStart
	if host.kind == grokTUI {
		s.grokUnified = true
		s.grokHostStart = host.hostStart
		if s.c.RecoverLateGrokDaemon && s.grokDaemonState == "" {
			if _, alive := s.grokHostAlive(host.hostPID, host.hostStart, host.parentStart); alive {
				s.grokDaemonState, s.grokDaemonAddress = grokProcessDaemonEnv(s.processEnv, host.hostPID)
				if s.grokDaemonState != "" {
					s.secret = ""
				}
			}
		}
	}
}

func (s *server) processEnv(pid int, name string) (string, error) {
	if s.c.ProcessEnvironment != nil {
		return s.c.ProcessEnvironment(pid, name)
	}
	return platform.ProcessEnvironment(pid, name)
}

func (s *server) grokHostAlive(hostPID int, pinnedHostStart, pinnedParentStart int64) (int64, bool) {
	if hostPID <= 1 || pinnedHostStart <= 0 || pinnedParentStart <= 0 {
		return 0, false
	}
	parentStart, err := s.processStart(s.c.ParentPID)
	if err != nil || parentStart != pinnedParentStart {
		return 0, false
	}
	hostStart, err := s.processStart(hostPID)
	if err != nil || hostStart != pinnedHostStart {
		return 0, false
	}
	return hostStart, true
}

func (s *server) hostEnv(name string) string {
	s.mu.Lock()
	unified, hostPID, pinnedHostStart, pinnedParentStart := s.grokUnified, s.grokHostPID, s.grokHostStart, s.grokParentStart
	s.mu.Unlock()
	if unified {
		if _, ok := s.grokHostAlive(hostPID, pinnedHostStart, pinnedParentStart); !ok {
			return ""
		}
	}
	if s.c.Getenv != nil {
		if v := s.c.Getenv(name); v != "" {
			return v
		}
	}
	if !unified {
		return ""
	}
	if s.c.ParentPID > 1 {
		if v, err := s.processEnv(s.c.ParentPID, name); err == nil && v != "" {
			return v
		}
	}
	if hostPID > 1 && hostPID != s.c.ParentPID {
		if v, err := s.processEnv(hostPID, name); err == nil && v != "" {
			return v
		}
	}
	return ""
}

func (s *server) hostPID() int {
	s.mu.Lock()
	unified, hostPID := s.grokUnified, s.grokHostPID
	s.mu.Unlock()
	if unified && hostPID > 1 {
		return hostPID
	}
	return s.c.ParentPID
}

func (s *server) processStart(pid int) (int64, error) {
	if s.c.ProcessStart != nil {
		return s.c.ProcessStart(pid)
	}
	return platform.ProcessStart(pid)
}

// renewLoop keeps the most recent session active while the client stays connected. A
// changed interval replaces the pending wait, so the first reply's interval applies at once.
func (s *server) renewLoop(ctx context.Context) {
	after := s.c.After
	if after == nil {
		after = time.After
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-after(s.interval()):
			// A replacement stops the loop after this renewal, not during it.
			s.renew(context.WithoutCancel(ctx))
		case <-s.retune:
		}
	}
}
