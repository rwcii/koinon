package setup

import (
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
)

// The Claude Code PreToolUse hook for AskUserQuestion (#957, PDR 005, Decision 5). A session
// registered with Koinon puts each question for the maintainer on the decision board, so
// the hook denies the chat question tool for such a session and names the board. For any
// other session, a daemon that does not answer, or input that it cannot read, it writes
// nothing and the call goes on.

const (
	claudeAskHookCommand = " hook claude-ask"
	claudeAskMatcher     = "AskUserQuestion"
	claudeAskReason      = "Put this question on the decision board with decision_create, then continue the work that does not wait."
)

func claudeAskHookGroup(binary string) json.RawMessage {
	return mustJSON(map[string]any{"matcher": claudeAskMatcher, "hooks": []map[string]any{{
		"type": "command", "command": quote(binary) + claudeAskHookCommand, "timeout": 10,
	}}})
}

// koinonAskHookGroup reports whether a PreToolUse group has exactly the form that setup
// writes, for any absolute koinon binary. A user's group never matches.
func koinonAskHookGroup(group json.RawMessage) bool {
	var g struct {
		Hooks []struct {
			Command string `json:"command"`
		} `json:"hooks"`
	}
	if json.Unmarshal(group, &g) != nil || len(g.Hooks) != 1 {
		return false
	}
	binary, found := strings.CutSuffix(g.Hooks[0].Command, claudeAskHookCommand)
	if !found || len(binary) < 2 || binary[0] != '\'' || binary[len(binary)-1] != '\'' {
		return false
	}
	path := strings.ReplaceAll(binary[1:len(binary)-1], `'"'"'`, "'")
	return filepath.IsAbs(path) && sameJSON(group, claudeAskHookGroup(path))
}

// ClaudeAsk handles Claude Code's PreToolUse hook for AskUserQuestion.
func ClaudeAsk(in io.Reader, out io.Writer, env HookEnv) {
	data, err := io.ReadAll(io.LimitReader(in, hookInputMax+1))
	if err != nil || len(data) == 0 || len(data) > hookInputMax {
		return
	}
	var input struct {
		SessionID string `json:"session_id"`
		ToolName  string `json:"tool_name"`
	}
	if json.Unmarshal(data, &input) != nil || input.ToolName != claudeAskMatcher || strings.TrimSpace(input.SessionID) == "" {
		return
	}
	request := map[string]any{"family": "claude", "session_id": strings.TrimSpace(input.SessionID)}
	if reporter := claudeHookReporter(); reporter != nil {
		request["claude_reporter"] = reporter
	}
	reply, err := env.call("/v1/sessions/registered", request)
	if err != nil {
		return
	}
	var result struct {
		Registered bool `json:"registered"`
	}
	if json.Unmarshal(reply, &result) != nil || !result.Registered {
		return
	}
	json.NewEncoder(out).Encode(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName":            "PreToolUse",
		"permissionDecision":       "deny",
		"permissionDecisionReason": claudeAskReason,
	}})
}
