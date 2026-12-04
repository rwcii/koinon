package mcp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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

// agySubagent reports whether an Antigravity conversation ID belongs to a sub-agent by reading
// Antigravity CLI's local conversation_summaries.db read-only (native evidence, agy 1.5.24:
// sub-agent conversations carry a non-empty parent_conversation_id and nesting_depth > 0, or a
// conversation_parents row, while top-level sessions have empty parent_conversation_id and
// nesting_depth 0; #934).
func agySubagent(ctx context.Context, home, conversationID string) bool {
	if home == "" || conversationID == "" {
		return false
	}
	path := filepath.Join(home, ".gemini", "antigravity-cli", "conversation_summaries.db")
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	u := url.URL{
		Scheme:   "file",
		Path:     filepath.ToSlash(path),
		RawQuery: "mode=ro&_pragma=busy_timeout(1000)",
	}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return false
	}
	defer db.Close()
	qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var parentID string
	var depth int
	if err := db.QueryRowContext(qctx,
		`SELECT parent_conversation_id, nesting_depth FROM conversation_summaries WHERE conversation_id = ?`,
		conversationID,
	).Scan(&parentID, &depth); err == nil && (parentID != "" || depth > 0) {
		return true
	}
	parentID = ""
	if err := db.QueryRowContext(qctx,
		`SELECT parent_id FROM conversation_parents WHERE conversation_id = ?`,
		conversationID,
	).Scan(&parentID); err == nil && parentID != "" {
		return true
	}
	return false
}

// openCodeSubagent reports whether an OpenCode session ID belongs to a child (sub-agent)
// session by reading OpenCode's local opencode.db read-only (native evidence, opencode 1.18.35:
// child sessions carry a non-empty parent_id in the session table, while top-level sessions have
// NULL parent_id; #935).
func openCodeSubagent(ctx context.Context, xdgDataHome, home, sessionID string) bool {
	if sessionID == "" {
		return false
	}
	dataRoot := xdgDataHome
	if dataRoot == "" {
		if home == "" {
			return false
		}
		dataRoot = filepath.Join(home, ".local", "share")
	}
	path := filepath.Join(dataRoot, "opencode", "opencode.db")
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	u := url.URL{
		Scheme:   "file",
		Path:     filepath.ToSlash(path),
		RawQuery: "mode=ro&_pragma=busy_timeout(1000)",
	}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return false
	}
	defer db.Close()
	qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var parentID sql.NullString
	if err := db.QueryRowContext(qctx,
		`SELECT parent_id FROM session WHERE id = ?`,
		sessionID,
	).Scan(&parentID); err == nil && parentID.Valid && parentID.String != "" {
		return true
	}
	return false
}

func (s *server) isSubagent(ctx context.Context, caller core.Key, meta map[string]json.RawMessage) bool {
	switch caller.Family {
	case "codex":
		return codexSubagent(meta)
	case "agy":
		s.mu.Lock()
		known := s.subagents[caller]
		s.mu.Unlock()
		if known {
			return true
		}
		home := ""
		if s.c.Getenv != nil {
			home = s.c.Getenv("HOME")
		}
		return agySubagent(ctx, home, caller.ID)
	case "opencode":
		s.mu.Lock()
		known := s.subagents[caller]
		s.mu.Unlock()
		if known {
			return true
		}
		var xdgData, home string
		if s.c.Getenv != nil {
			xdgData = s.c.Getenv("XDG_DATA_HOME")
			home = s.c.Getenv("HOME")
		}
		return openCodeSubagent(ctx, xdgData, home, caller.ID)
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
	case client == grokClient && !plugin:
		// A Grok sub-agent's call arrives with its parent's ID and is the parent's call
		// (PDR 001, Decision 2).
		switch grok {
		case grokLeader:
			return core.Key{}, errGrokLeader
		case grokTUI:
			key = core.Key{Family: "grok", ID: s.c.Getenv("GROK_SESSION_ID")}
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
