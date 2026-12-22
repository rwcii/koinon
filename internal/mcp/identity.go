package mcp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/platform"
)

var errIdentity = errors.New("identity_unavailable")

// errGrokLeader refuses a Grok session served through Grok's leader process: the server's
// directory and pane are the first terminal's, so its repository and host would be wrong
// (#254 spike fact 1). Gate B covers Grok's default mode only (#254 comment 6118290944).
var errGrokLeader = errors.New("grok_leader_mode")

// grokClient is the clientInfo name that Grok Build sends for a server named koinon
// ("grok-shell-<server>", #254 spike fact 1).
const grokClient = "grok-shell-koinon"

const grokUnifiedClient = "Cursor"

type grokParent int

const (
	grokNone   grokParent = iota // the parent is not a Grok process
	grokTUI                      // a Grok terminal session in the default mode
	grokLeader                   // Grok process with arguments that begin with `agent leader`
)

// grokProcess checks the classic client's parent and intervening wrappers for
// leader mode. The native client name and environment supply the session.
func grokProcess(command func(int) (string, []string, error), parents func() (map[int]int, error), pid int) grokParent {
	if command == nil || pid <= 1 {
		return grokNone
	}
	executable, args, err := command(pid)
	if err != nil || len(args) == 0 {
		return grokNone
	}
	if platform.GrokLeader(args) {
		return grokLeader
	}
	if parents == nil || !classicGrokShellWrapper(executable, args) {
		return grokTUI
	}
	table, err := parents()
	if err != nil {
		return grokTUI
	}
	for ancestor, hops := table[pid], 0; ancestor > 1 && hops < 4; ancestor, hops = table[ancestor], hops+1 {
		executable, args, err := command(ancestor)
		if err != nil {
			break
		}
		if platform.GrokLeader(args) {
			return grokLeader
		}
		if !classicGrokShellWrapper(executable, args) {
			break
		}
	}
	return grokTUI
}

// The classic transport is normally a direct child. Only a shell command or
// script can take this leader check past an intervening process.
func classicGrokShellWrapper(executable string, args []string) bool {
	if len(args) < 2 {
		return false
	}
	switch filepath.Base(executable) {
	case "sh", "dash", "bash", "zsh", "ksh", "fish":
		return true
	default:
		return false
	}
}

type grokAncestry struct {
	kind                   grokParent
	hostPID                int
	hostStart, parentStart int64
	routed                 bool
}

// grokUnifiedAncestor resolves Cursor's Grok host through the local process tree.
// A routing command can name a host in the ancestry. A marker-only process
// can supply its own session, identified by the registry and pinned start.
func grokUnifiedAncestor(parentPID int, parents func() (map[int]int, error), command func(int) (string, []string, error), env func(int, string) (string, error), start func(int) (int64, error), getenv func(string) string) grokAncestry {
	if parentPID <= 1 || command == nil || start == nil {
		return grokAncestry{}
	}
	parentStart, startErr := start(parentPID)
	if startErr != nil {
		parentStart = 0
	}
	_, parentArgs, err := command(parentPID)
	if err != nil {
		return grokAncestry{}
	}
	if !platform.GrokRouting(parentArgs) {
		// An inherited marker can identify only its own live session. It
		// cannot authorize following a parent or recovering the parent's state.
		if env == nil || parentStart <= 0 {
			return grokAncestry{}
		}
		app, err := env(parentPID, "GROK_AGENT_HOST_HOST_APP_NAME")
		if err != nil || app != "grok-build-tui" {
			return grokAncestry{}
		}
		if platform.GrokLeader(parentArgs) {
			return grokAncestry{kind: grokLeader, hostPID: parentPID, hostStart: parentStart, parentStart: parentStart}
		}
		dir := grokIdentityHome(env, getenv, parentPID, parentPID)
		if platform.GrokActiveSession(dir, parentPID, parentStart).HostMatched {
			return grokAncestry{kind: grokTUI, hostPID: parentPID, hostStart: parentStart, parentStart: parentStart}
		}
		return grokAncestry{parentStart: parentStart}
	}
	if parents == nil {
		return grokAncestry{}
	}
	table, err := parents()
	if err != nil {
		return grokAncestry{}
	}
	routedPID := grokRoutedHostPID(parentArgs)
	for pid, hops := parentPID, 0; pid > 1 && hops <= 4; pid, hops = table[pid], hops+1 {
		hostStart := parentStart
		args := parentArgs
		if pid != parentPID {
			hostStart, err = start(pid)
			if err != nil || hostStart <= 0 {
				break
			}
			_, args, err = command(pid)
			if err != nil {
				break
			}
		}
		if platform.GrokLeader(args) {
			return grokAncestry{kind: grokLeader, hostPID: pid, hostStart: hostStart, parentStart: parentStart}
		}
		if parentStart <= 0 || hostStart <= 0 {
			break
		}
		host := grokAncestry{kind: grokTUI, hostPID: pid, hostStart: hostStart, parentStart: parentStart, routed: true}
		match := platform.GrokActiveSession(grokIdentityHome(env, getenv, parentPID, pid), pid, hostStart)
		// Multiple live rows prove the host and leave its session unresolved.
		if match.HostMatched || platform.GrokSessionArg(args) != "" || pid == routedPID {
			if routedPID == 0 || pid == routedPID {
				return host
			}
			break
		}
		// A PID route can traverse anonymous wrappers, but otherwise the first
		// process not proven to be a routing relay could be the unresolved host.
		if routedPID == 0 && pid != parentPID && !platform.GrokRouting(args) {
			break
		}
	}
	return grokAncestry{parentStart: parentStart, routed: true}
}

// Grok can name its terminal directly with a /proc/PID/exe routing argument.
func grokRoutedHostPID(args []string) int {
	for i := 1; i < len(args); i++ {
		name, value, inline := strings.Cut(args[i], "=")
		if name != "--grok-host-server" {
			continue
		}
		if !inline && i+1 < len(args) {
			value = args[i+1]
		}
		path, proc := strings.CutPrefix(value, "/proc/")
		pidText, exe := strings.CutSuffix(path, "/exe")
		if pid, err := strconv.Atoi(pidText); proc && exe && err == nil && pid > 1 {
			return pid
		}
	}
	return 0
}

func grokIdentityHome(env func(int, string) (string, error), getenv func(string) string, parent, host int) string {
	if getenv != nil {
		if dir := getenv("GROK_HOME"); filepath.IsAbs(dir) {
			return dir
		}
	}
	if env != nil {
		if dir, err := env(parent, "GROK_HOME"); err == nil && filepath.IsAbs(dir) {
			return dir
		}
		if host != parent {
			if dir, err := env(host, "GROK_HOME"); err == nil && filepath.IsAbs(dir) {
				return dir
			}
		}
	}
	if getenv != nil {
		if home := getenv("HOME"); filepath.IsAbs(home) {
			return filepath.Join(home, ".grok")
		}
	}
	return ""
}

// GrokUnifiedDaemonEnv returns KOINON_STATE_DIR and KOINON_DAEMON_ADDRESS from a verified Grok unified ancestor.
func GrokUnifiedDaemonEnv(parentPID int, parents func() (map[int]int, error), command func(int) (string, []string, error), env func(int, string) (string, error), start func(int) (int64, error), getenv func(string) string) (stateDir, daemonAddr string) {
	if env == nil {
		return "", ""
	}
	host := grokUnifiedAncestor(parentPID, parents, command, env, start, getenv)
	if host.kind == grokLeader || host.parentStart <= 0 || host.kind == grokNone && !host.routed {
		return "", ""
	}
	if current, err := start(parentPID); err != nil || current != host.parentStart {
		return "", ""
	}
	if state, address := grokProcessDaemonEnv(env, parentPID); state != "" {
		return state, address
	}
	if host.kind == grokTUI && host.hostPID != parentPID {
		if current, err := start(host.hostPID); err != nil || current != host.hostStart {
			return "", ""
		}
		return grokProcessDaemonEnv(env, host.hostPID)
	}
	return "", ""
}

func grokProcessDaemonEnv(env func(int, string) (string, error), pid int) (string, string) {
	state, err := env(pid, "KOINON_STATE_DIR")
	if err != nil || !platform.CleanAbsolutePath(state) {
		return "", ""
	}
	address, _ := env(pid, "KOINON_DAEMON_ADDRESS")
	return state, address
}

func (s *server) grokSessionID() string {
	s.mu.Lock()
	unified, hostPID, pinnedHostStart, pinnedParentStart := s.grokUnified, s.grokHostPID, s.grokHostStart, s.grokParentStart
	s.mu.Unlock()
	if !unified {
		if s.c.Getenv != nil {
			return s.c.Getenv("GROK_SESSION_ID")
		}
		return ""
	}
	hostStart, alive := s.grokHostAlive(hostPID, pinnedHostStart, pinnedParentStart)
	if !alive {
		return ""
	}
	grokDir := grokIdentityHome(s.processEnv, s.c.Getenv, s.c.ParentPID, hostPID)
	if match := platform.GrokActiveSession(grokDir, hostPID, hostStart); match.Present {
		return match.SessionID
	}
	if s.c.Command != nil {
		_, parentArgs, err := s.c.Command(s.c.ParentPID)
		if err != nil || !platform.GrokRouting(parentArgs) {
			return ""
		}
		if _, args, err := s.c.Command(hostPID); err == nil {
			if id := platform.GrokSessionArg(args); id != "" {
				return id
			}
		}
	}
	return ""
}

// openCodeField is the argument that the Koinon OpenCode plugin sets on every Koinon tool
// call from the calling session's ID (spike fact 6); OpenCode gives MCP servers no other
// per-call session source.
const openCodeField = "koinon_session"

// callerFields may never come from tool arguments: a model must not choose its identity.
var callerFields = []string{"caller", "family", "id", "as", "session", "session_id"}

// codexSubagent reports whether a Codex call may come from a thread other than the user's
// own: its turn metadata, an object or a JSON string, names a thread_source other than
// "user" ("subagent", live-checks F2, or a value not yet known). A call without that
// metadata is the user's thread.
func codexSubagent(meta map[string]json.RawMessage) bool {
	raw := meta["x-codex-turn-metadata"]
	var text string
	if json.Unmarshal(raw, &text) == nil {
		raw = json.RawMessage(text)
	}
	var turn struct {
		ThreadSource string `json:"thread_source"`
	}
	return json.Unmarshal(raw, &turn) == nil && turn.ThreadSource != "" && turn.ThreadSource != "user"
}

type subagentStatus uint8

const (
	subagentNoDB subagentStatus = iota
	subagentUnowned
	subagentUnknown
	subagentNo
	subagentYes
)

func checkOwnedDB(path string) (exists bool, ok bool) {
	if _, err := os.Lstat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, false
		}
		return true, false
	}
	f, err := platform.OpenOwned(path)
	if err != nil {
		return true, false
	}
	f.Close()
	return true, true
}

func isMissingSchemaError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "no such table") || strings.Contains(msg, "no such column")
}

func agySubagentStatus(ctx context.Context, home, conversationID string) subagentStatus {
	if !filepath.IsAbs(home) || conversationID == "" {
		return subagentNoDB
	}
	path := filepath.Join(home, ".gemini", "antigravity-cli", "conversation_summaries.db")
	exists, ok := checkOwnedDB(path)
	if !exists {
		return subagentNoDB
	}
	if !ok {
		return subagentUnowned
	}
	u := url.URL{
		Scheme:   "file",
		Path:     filepath.ToSlash(path),
		RawQuery: "mode=ro&_pragma=busy_timeout(2000)",
	}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return subagentUnknown
	}
	defer db.Close()
	qctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var parentID sql.NullString
	var depth sql.NullInt64
	summaryErr := db.QueryRowContext(qctx,
		`SELECT parent_conversation_id, nesting_depth FROM conversation_summaries WHERE conversation_id = ?`,
		conversationID,
	).Scan(&parentID, &depth)
	if summaryErr == nil && ((parentID.Valid && parentID.String != "") || (depth.Valid && depth.Int64 > 0)) {
		return subagentYes
	}
	var linkParent sql.NullString
	parentErr := db.QueryRowContext(qctx,
		`SELECT parent_id FROM conversation_parents WHERE conversation_id = ?`,
		conversationID,
	).Scan(&linkParent)
	if parentErr == nil && linkParent.Valid && linkParent.String != "" {
		return subagentYes
	}
	if summaryErr == nil && (parentErr == nil || errors.Is(parentErr, sql.ErrNoRows) || isMissingSchemaError(parentErr)) {
		return subagentNo
	}
	if isMissingSchemaError(summaryErr) && isMissingSchemaError(parentErr) {
		return subagentNo
	}
	return subagentUnknown
}

func openCodeSubagentStatus(ctx context.Context, xdgDataHome, home, sessionID string) subagentStatus {
	if sessionID == "" {
		return subagentNoDB
	}
	dataRoot := xdgDataHome
	if dataRoot == "" {
		if !filepath.IsAbs(home) {
			return subagentNoDB
		}
		dataRoot = filepath.Join(home, ".local", "share")
	} else if !filepath.IsAbs(dataRoot) {
		return subagentNoDB
	}
	path := filepath.Join(dataRoot, "opencode", "opencode.db")
	exists, ok := checkOwnedDB(path)
	if !exists {
		return subagentNoDB
	}
	if !ok {
		return subagentUnowned
	}
	u := url.URL{
		Scheme:   "file",
		Path:     filepath.ToSlash(path),
		RawQuery: "mode=ro&_pragma=busy_timeout(2000)",
	}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return subagentUnknown
	}
	defer db.Close()
	qctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var parentID sql.NullString
	err = db.QueryRowContext(qctx,
		`SELECT parent_id FROM session WHERE id = ?`,
		sessionID,
	).Scan(&parentID)
	if err != nil {
		if isMissingSchemaError(err) {
			return subagentNo
		}
		return subagentUnknown
	}
	if parentID.Valid && parentID.String != "" {
		return subagentYes
	}
	return subagentNo
}

func (s *server) isSubagent(ctx context.Context, caller core.Key, meta map[string]json.RawMessage) bool {
	switch caller.Family {
	case "codex":
		return codexSubagent(meta)
	case "agy", "opencode":
		s.mu.Lock()
		known, cached := s.subagents[caller]
		s.mu.Unlock()
		if cached {
			return known
		}
		var xdgData, home string
		if s.c.Getenv != nil {
			xdgData = s.c.Getenv("XDG_DATA_HOME")
			home = s.c.Getenv("HOME")
		}
		lookup := func() subagentStatus {
			if caller.Family == "agy" {
				return agySubagentStatus(ctx, home, caller.ID)
			}
			return openCodeSubagentStatus(ctx, xdgData, home, caller.ID)
		}
		status := lookup()
		if status == subagentUnknown && ctx.Err() == nil {
			s.mu.Lock()
			alreadyRetried := s.subagentRetried[caller]
			if !alreadyRetried {
				if s.subagentRetried == nil {
					s.subagentRetried = map[core.Key]bool{}
				}
				s.subagentRetried[caller] = true
			}
			s.mu.Unlock()
			if !alreadyRetried {
				select {
				case <-time.After(50 * time.Millisecond):
					status = lookup()
				case <-ctx.Done():
				}
			}
		}
		if status == subagentNo || status == subagentNoDB {
			s.mu.Lock()
			if s.subagents == nil {
				s.subagents = map[core.Key]bool{}
			}
			if _, exists := s.subagents[caller]; !exists {
				s.subagents[caller] = false
			}
			s.mu.Unlock()
			return false
		}
		// Return true only when the host DB confirms a sub-agent link; leave subagentUnknown
		// uncached so a later call can re-check without blocking a top-level successor.
		return status == subagentYes
	default:
		return false
	}
}

// identity names the calling session from the family's own per-call source, or from the
// trusted Claude environment. It removes the OpenCode plugin field from the arguments.
func (s *server) identity(meta map[string]json.RawMessage, args map[string]json.RawMessage) (core.Key, error) {
	for _, field := range callerFields {
		if _, found := args[field]; found {
			return core.Key{}, errIdentity
		}
	}
	s.mu.Lock()
	if s.client == grokUnifiedClient && s.grok == grokNone {
		s.resolveGrokHost()
	}
	client, claude, grok := s.client, s.claude, s.grok
	s.mu.Unlock()
	text := func(raw json.RawMessage) string {
		var value string
		if json.Unmarshal(raw, &value) != nil {
			return ""
		}
		return value
	}
	session, plugin := args[openCodeField]
	delete(args, openCodeField)
	var key core.Key
	switch {
	case meta["threadId"] != nil:
		if strings.HasPrefix(client, "codex") {
			key = core.Key{Family: "codex", ID: text(meta["threadId"])}
		}
	case meta["antigravity.google/conversation_id"] != nil:
		key = core.Key{Family: "agy", ID: text(meta["antigravity.google/conversation_id"])}
	case client == "claude-code":
		if claude && !plugin {
			key = core.Key{Family: "claude", ID: s.c.Getenv("CLAUDE_CODE_SESSION_ID")}
		}
	case client == "opencode":
		if plugin {
			key = core.Key{Family: "opencode", ID: text(session)}
		}
	case (client == grokClient || (client == grokUnifiedClient && grok != grokNone)) && !plugin:
		// A Grok sub-agent's call arrives with its parent's ID and is the parent's call
		// (PDR 001, Decision 2).
		switch grok {
		case grokLeader:
			return core.Key{}, errGrokLeader
		case grokTUI:
			key = core.Key{Family: "grok", ID: s.grokSessionID()}
		}
	}
	if plugin && key.Family != "opencode" {
		return core.Key{}, errIdentity
	}
	if key.ID == "" || len(key.ID) > 256 || strings.ContainsAny(key.ID, "\x00\r\n") {
		return core.Key{}, errIdentity
	}
	return key, nil
}
