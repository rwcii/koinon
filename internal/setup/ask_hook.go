package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
)

// The PreToolUse hooks for a host's chat question tool (#957, PDR 005, Decision 5). A session
// registered with Koinon puts each question for the maintainer on the decision board, so the
// hook denies the chat question tool for such a session and names the board. For any other
// session, a daemon that does not answer, or input that it cannot read, the call goes on: agy
// gets {}, its no-op result; the other hosts get no output.

const askHookReason = "Put this question on the decision board with decision_create, then continue the work that does not wait."

// askHook is one host's question-tool hook: its family, hook command, PreToolUse matcher and
// the tool names that the matcher selects.
type askHook struct {
	family, command, matcher string
	tools                    []string
}

var (
	// Claude Code's chat question tool.
	claudeAsk = askHook{"claude", " hook claude-ask", "AskUserQuestion", []string{"AskUserQuestion"}}
	// Grok Build's question tool, in a hook file under ~/.grok/hooks/ (Grok 1.0.104 user guide,
	// 10-hooks.md: hook files, matcher syntax, input fields and deny output).
	grokAsk = askHook{"grok", " hook grok-ask", "ask_user_question", []string{"ask_user_question"}}
	// Antigravity CLI's question tool, in Koinon's entry of ~/.gemini/config/hooks.json (agy
	// 1.5.25 built-in hooks documentation: input conversationId and toolCall, deny output
	// {"decision":"deny","reason":...}).
	agyAsk = askHook{"agy", " hook agy-ask", "ask_question", []string{"ask_question"}}
	// Codex's question tools: request_user_input (Plan mode, or Default with its opt-in feature)
	// and request_user_input_async (Codex CLI 0.174.0).
	codexAsk = askHook{"codex", " hook codex-ask", "^(request_user_input|request_user_input_async)$",
		[]string{"request_user_input", "request_user_input_async"}}
)

func (h askHook) group(binary string) json.RawMessage {
	return mustJSON(map[string]any{"matcher": h.matcher, "hooks": []map[string]any{{
		"type": "command", "command": quote(binary) + h.command, "timeout": 10,
	}}})
}

// koinon reports whether a PreToolUse group has exactly the form that setup writes, for any
// absolute koinon binary. A user's group never matches.
func (h askHook) koinon(group json.RawMessage) bool {
	var g struct {
		Hooks []struct {
			Command string `json:"command"`
		} `json:"hooks"`
	}
	if json.Unmarshal(group, &g) != nil || len(g.Hooks) != 1 {
		return false
	}
	binary, found := strings.CutSuffix(g.Hooks[0].Command, h.command)
	if !found || len(binary) < 2 || binary[0] != '\'' || binary[len(binary)-1] != '\'' {
		return false
	}
	path := strings.ReplaceAll(binary[1:len(binary)-1], `'"'"'`, "'")
	return filepath.IsAbs(path) && sameJSON(group, h.group(path))
}

func (h askHook) container() string {
	if h.family == "agy" {
		return serverName
	}
	return "hooks"
}

func questionHookSettings(o Options) (askHook, string, error) {
	switch o.Family {
	case "claude":
		return claudeAsk, claudeSettingsPath(o.ClaudeConfig), nil
	case "codex":
		root, err := codexHome(o)
		return codexAsk, filepath.Join(root, "hooks.json"), err
	case "grok":
		return grokAsk, grokHooksFile(o), nil
	case "agy":
		path, err := agyHooksFile(o)
		return agyAsk, path, err
	default:
		return askHook{}, "", nil
	}
}

// CompleteQuestionHook repairs a configured family's question hook when its status
// line was declined and full setup would enable it again.
func CompleteQuestionHook(ctx context.Context, o Options) (Report, bool, error) {
	report := Report{OK: true, Family: o.Family, Changed: []string{}, Unchanged: []string{}}
	line, supported := familyStatusLine(o, o.StateDir, true)
	if !supported || !filepath.IsAbs(o.Binary) || o.StateDir == "" {
		return report, false, nil
	}
	cli := o.CLI
	if cli == "" {
		cli, _ = exec.LookPath(o.Family)
	}
	if !filepath.IsAbs(cli) {
		return report, false, nil
	}
	if configured, err := serverConfigured(ctx, o, cli); err != nil || !configured {
		return report, false, nil
	}
	record, err := line.load()
	if err != nil || record.State != "declined" {
		return report, false, nil
	}
	report.CLI = cli
	hook, path, err := questionHookSettings(o)
	if err == nil {
		err = hook.install(o.Binary, path, o.Family, &report)
	}
	return report, len(report.Changed) != 0, err
}

// questionHookNeeded checks for the same single managed group that setup writes.
func questionHookNeeded(o Options) (bool, error) {
	h, path, err := questionHookSettings(o)
	if err != nil || path == "" {
		return false, err
	}
	container := h.container()
	settings := statusLine{settings: path, label: "question hook settings"}
	raw, err := settings.readRaw()
	if err != nil || raw == nil {
		return err == nil, err
	}
	members, ok := decodeMembers(raw)
	if !ok {
		return false, errors.New("question hook settings are not a plain JSON object")
	}
	entry, _, found := memberValue(members, container)
	if !found {
		return true, nil
	}
	events, ok := decodeMembers(entry)
	if !ok {
		return false, fmt.Errorf("%q in question hook settings is not an object", container)
	}
	preTool, _, found := memberValue(events, "PreToolUse")
	if !found {
		return true, nil
	}
	var groups []json.RawMessage
	if err := json.Unmarshal(preTool, &groups); err != nil {
		return false, errors.New("PreToolUse in question hook settings is not a list")
	}
	want, managed, current := h.group(o.Binary), 0, 0
	for _, group := range groups {
		if h.koinon(group) {
			managed++
			if sameJSON(group, want) {
				current++
			}
		}
	}
	return managed != 1 || current != 1, nil
}

// install keeps one PreToolUse group of this hook, for binary, in the settings file at path.
func (h askHook) install(binary, path, label string, report *Report) error {
	want := h.group(binary)
	changed, err := editEventHooks(path, h.container(), "PreToolUse", true, func(groups []json.RawMessage) ([]json.RawMessage, bool) {
		result, at, current := []json.RawMessage{}, -1, 0
		for _, g := range groups {
			if !h.koinon(g) {
				result = append(result, g)
				continue
			}
			if sameJSON(g, want) {
				current++
			}
			if at < 0 {
				at = len(result)
				result = append(result, want)
			}
		}
		if at < 0 {
			return append(result, want), true
		}
		return result, len(result) != len(groups) || current != 1
	})
	if err != nil {
		return fmt.Errorf("%s hooks: %w", h.family, err)
	}
	entry := label + " question hook in " + path
	if changed {
		report.Changed = append(report.Changed, entry)
	} else {
		report.Unchanged = append(report.Unchanged, entry)
	}
	return nil
}

// remove deletes this binary's PreToolUse group and keeps every other group.
func (h askHook) remove(binary, path, label string, report *Report) error {
	want := h.group(binary)
	changed, err := editEventHooks(path, h.container(), "PreToolUse", false, func(groups []json.RawMessage) ([]json.RawMessage, bool) {
		result := []json.RawMessage{}
		for _, g := range groups {
			if !sameJSON(g, want) {
				result = append(result, g)
			}
		}
		return result, len(result) != len(groups)
	})
	if err != nil {
		return fmt.Errorf("%s hooks: %w", h.family, err)
	}
	if changed {
		report.Changed = append(report.Changed, label+" question hook in "+path)
	} else {
		report.Unchanged = append(report.Unchanged, label+" question hook in "+path+" (absent, or not the one setup wrote)")
	}
	return nil
}

func (h askHook) run(in io.Reader, out io.Writer, env HookEnv) {
	if !h.deny(in, env) {
		if h.family == "agy" {
			io.WriteString(out, "{}\n")
		}
		return
	}
	if h.family == "agy" {
		json.NewEncoder(out).Encode(map[string]string{"decision": "deny", "reason": askHookReason})
		return
	}
	json.NewEncoder(out).Encode(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName":            "PreToolUse",
		"permissionDecision":       "deny",
		"permissionDecisionReason": askHookReason,
	}})
}

func (h askHook) deny(in io.Reader, env HookEnv) bool {
	data, err := io.ReadAll(io.LimitReader(in, hookInputMax+1))
	if err != nil || len(data) == 0 || len(data) > hookInputMax {
		return false
	}
	var input struct {
		SessionID      string `json:"session_id"`
		ToolName       string `json:"tool_name"`
		SessionIDCamel string `json:"sessionId"`
		ToolNameCamel  string `json:"toolName"`
		ConversationID string `json:"conversationId"`
		ToolCall       struct {
			Name string `json:"name"`
		} `json:"toolCall"`
	}
	if json.Unmarshal(data, &input) != nil {
		return false
	}
	if h.family == "agy" {
		input.SessionID, input.ToolName = input.ConversationID, input.ToolCall.Name
	}
	if input.SessionID == "" {
		input.SessionID = input.SessionIDCamel
	}
	if input.ToolName == "" {
		input.ToolName = input.ToolNameCamel
	}
	if strings.TrimSpace(input.SessionID) == "" {
		return false
	}
	known := false
	for _, tool := range h.tools {
		known = known || input.ToolName == tool
	}
	if !known {
		return false
	}
	id := strings.TrimSpace(input.SessionID)
	if grok := strings.TrimSpace(env.Getenv("GROK_SESSION_ID")); h.family == "grok" && grok != "" && grok != id {
		// Koinon knows a Grok session by its GROK_SESSION_ID; an input that names another
		// session is not this host's, so the call goes on.
		return false
	}
	request := map[string]any{"family": h.family, "session_id": id}
	if h.family == "claude" {
		if reporter := claudeHookReporter(); reporter != nil {
			request["claude_reporter"] = reporter
		}
	}
	reply, err := env.call("/v1/sessions/registered", request)
	if err != nil {
		return false
	}
	var result struct {
		Registered bool `json:"registered"`
	}
	return json.Unmarshal(reply, &result) == nil && result.Registered
}

// ClaudeAsk handles Claude Code's PreToolUse hook for AskUserQuestion.
func ClaudeAsk(in io.Reader, out io.Writer, env HookEnv) { claudeAsk.run(in, out, env) }

// CodexAsk handles Codex's PreToolUse hook for request_user_input and request_user_input_async.
func CodexAsk(in io.Reader, out io.Writer, env HookEnv) { codexAsk.run(in, out, env) }

// GrokAsk handles Grok Build's PreToolUse hook for ask_user_question.
func GrokAsk(in io.Reader, out io.Writer, env HookEnv) { grokAsk.run(in, out, env) }

// grokHooksFile is Koinon's own hook file in Grok's global hook directory.
func grokHooksFile(o Options) string {
	return filepath.Join(filepath.Dir(grokConfigFile(o)), "hooks", "koinon.json")
}

// AgyAsk handles Antigravity CLI's PreToolUse hook for ask_question.
func AgyAsk(in io.Reader, out io.Writer, env HookEnv) { agyAsk.run(in, out, env) }

func agyStopHook(binary string) json.RawMessage {
	return mustJSON(map[string]any{"type": "command", "command": quote(binary) + " hook agy-stop", "timeout": 10})
}

func managedAgyStopHook(hook json.RawMessage) bool {
	var entry struct{ Command string }
	if json.Unmarshal(hook, &entry) != nil {
		return false
	}
	quoted, ok := strings.CutSuffix(entry.Command, " hook agy-stop")
	if !ok || len(quoted) < 2 || quoted[0] != '\'' || quoted[len(quoted)-1] != '\'' {
		return false
	}
	binary := strings.ReplaceAll(quoted[1:len(quoted)-1], `'"'"'`, "'")
	return filepath.IsAbs(binary) && sameJSON(hook, agyStopHook(binary))
}

func agyHookEntry(binary string) json.RawMessage {
	return mustJSON(map[string]any{
		"Stop":       []json.RawMessage{agyStopHook(binary)},
		"PreToolUse": []json.RawMessage{agyAsk.group(binary)},
	})
}

func agyStopOnlyEntry(binary string) json.RawMessage {
	return mustJSON(map[string]any{"Stop": []json.RawMessage{agyStopHook(binary)}})
}
