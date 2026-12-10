package mcp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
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

const grokActiveSessionsMaxBytes = 1 << 20

type grokParent int

const (
	grokNone   grokParent = iota // the parent is not a Grok process
	grokTUI                      // a Grok terminal session in the default mode
	grokLeader                   // Grok process with arguments that begin with `agent leader`
)

// grokProcess recognizes the server's parent by executable basename. Arguments that begin
// with `agent leader` distinguish the leader from a terminal session.
func grokProcess(command func(int) (string, []string, error), pid int) grokParent {
	if command == nil || pid <= 1 {
		return grokNone
	}
	executable, args, err := command(pid)
	if err != nil {
		return grokNone
	}
	if !platform.GrokExecutable(executable) {
		return grokNone
	}
	if len(args) >= 3 && args[1] == "agent" && args[2] == "leader" {
		return grokLeader
	}
	return grokTUI
}

func isGrokAgentHost(command func(int) (string, []string, error), env func(int, string) (string, error), pid int) bool {
	if command == nil || pid <= 1 {
		return false
	}
	_, args, err := command(pid)
	if err != nil {
		return false
	}
	hasScript := false
	hasRouting := false
	for _, arg := range args {
		if arg == "xai-grok-agent-host.cjs" || strings.HasSuffix(arg, "/xai-grok-agent-host.cjs") {
			hasScript = true
		}
		if arg == "--grok-host-server" || arg == "--hosted-mcp-routing" {
			hasRouting = true
		}
	}
	if !hasScript {
		return false
	}
	if hasRouting {
		return true
	}
	if env != nil {
		if app, err := env(pid, "GROK_AGENT_HOST_HOST_APP_NAME"); err == nil && app == "grok-build-tui" {
			return true
		}
	}
	return false
}

func isGrokSupervisor(command func(int) (string, []string, error), pid int) bool {
	if command == nil || pid <= 1 {
		return false
	}
	executable, args, err := command(pid)
	if err != nil {
		return false
	}
	if filepath.Base(strings.TrimSuffix(executable, " (deleted)")) == "grok-agent-host-supervisor" {
		return true
	}
	for _, arg := range args {
		if strings.Contains(arg, "grok-agent-host-supervisor") {
			return true
		}
	}
	return false
}

func grokUnifiedAncestor(parentPID int, parents func() (map[int]int, error), command func(int) (string, []string, error), env func(int, string) (string, error)) (grokParent, int) {
	if parentPID <= 1 || parents == nil || command == nil {
		return grokNone, 0
	}
	if !isGrokAgentHost(command, env, parentPID) {
		return grokNone, 0
	}
	table, err := parents()
	if err != nil {
		return grokNone, 0
	}
	pid := table[parentPID]
	for hops := 0; pid > 1 && hops < 4; hops++ {
		if kind := grokProcess(command, pid); kind != grokNone {
			return kind, pid
		}
		if !isGrokSupervisor(command, pid) {
			return grokNone, 0
		}
		pid = table[pid]
	}
	return grokNone, 0
}

// GrokUnifiedDaemonEnv returns KOINON_STATE_DIR and KOINON_DAEMON_ADDRESS from a verified Grok unified ancestor.
func GrokUnifiedDaemonEnv(parentPID int, parents func() (map[int]int, error), command func(int) (string, []string, error), env func(int, string) (string, error)) (stateDir, daemonAddr string) {
	if env == nil {
		return "", ""
	}
	kind, hostPID := grokUnifiedAncestor(parentPID, parents, command, env)
	if kind != grokTUI {
		return "", ""
	}
	for _, pid := range []int{parentPID, hostPID} {
		if pid <= 1 {
			continue
		}
		if v, err := env(pid, "KOINON_STATE_DIR"); err == nil && platform.CleanAbsolutePath(v) {
			addr, _ := env(pid, "KOINON_DAEMON_ADDRESS")
			return v, addr
		}
	}
	return "", ""
}

func grokSessionIDFromArgs(args []string) string {
	for i := 1; i < len(args); i++ {
		if args[i] == "--session-id" && i+1 < len(args) {
			return strings.TrimSpace(args[i+1])
		}
		if v, ok := strings.CutPrefix(args[i], "--session-id="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func grokSessionIDFromActiveSessions(grokDir string, hostPID int, hostStart int64, hasStart bool) (string, bool) {
	if !filepath.IsAbs(grokDir) || hostPID <= 1 {
		return "", false
	}
	path := filepath.Join(grokDir, "active_sessions.json")
	f, err := platform.OpenOwned(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false
		}
		return "", true
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, grokActiveSessionsMaxBytes+1))
	if err != nil || len(data) > grokActiveSessionsMaxBytes {
		return "", true
	}
	type activeSession struct {
		SessionID string          `json:"session_id"`
		PID       int             `json:"pid"`
		PIDStart  json.RawMessage `json:"pid_start"`
	}
	var list []activeSession
	if json.Unmarshal(data, &list) != nil {
		return "", true
	}
	var match string
	for _, entry := range list {
		if entry.PID != hostPID || entry.SessionID == "" {
			continue
		}
		rawStart := strings.TrimSpace(string(entry.PIDStart))
		if rawStart != "" && rawStart != "null" {
			var parsed int64
			if !hasStart || json.Unmarshal(entry.PIDStart, &parsed) != nil || parsed != hostStart {
				continue
			}
		}
		if match != "" && match != entry.SessionID {
			return "", true
		}
		match = entry.SessionID
	}
	return match, true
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
	grokDir := s.hostEnv("GROK_HOME")
	if !filepath.IsAbs(grokDir) {
		grokDir = ""
		if s.c.Getenv != nil {
			if home := s.c.Getenv("HOME"); filepath.IsAbs(home) {
				grokDir = filepath.Join(home, ".grok")
			}
		}
	}
	if id, filePresent := grokSessionIDFromActiveSessions(grokDir, hostPID, hostStart, true); filePresent {
		return id
	}
	if s.c.Command != nil {
		if _, args, err := s.c.Command(hostPID); err == nil {
			if id := grokSessionIDFromArgs(args); id != "" {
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

func claudeProcess(command func(int) (string, []string, error), pid int) bool {
	if command == nil || pid <= 1 {
		return false
	}
	executable, args, err := command(pid)
	return err == nil && platform.ClaudeCommand(executable, args)
}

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
