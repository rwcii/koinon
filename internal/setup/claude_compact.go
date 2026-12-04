package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// ClaudeAutoCompactWindow is the opt-in Claude Code autoCompactWindow value offered at
// install (#911) to restore a 1M automatic compact window when desired.
const ClaudeAutoCompactWindow int64 = 1_000_000

// ClaudeCompactWindowResult describes the state of autoCompactWindow in Claude Code's
// settings.json (#911).
type ClaudeCompactWindowResult struct {
	Path    string `json:"path"`
	State   string `json:"state"` // "present", "absent", "different", "added", "error"
	Current *int64 `json:"current,omitempty"`
	Target  int64  `json:"target"`
	Error   string `json:"error,omitempty"`
}

func claudeSettingsPath(claudeConfig string) string {
	if claudeConfig == "" {
		claudeConfig = claudeConfigDir(os.Getenv)
	}
	return filepath.Join(claudeConfig, "settings.json")
}

// InspectClaudeCompactWindow inspects <claudeConfig>/settings.json for autoCompactWindow
// without changing the file (#911).
func InspectClaudeCompactWindow(claudeConfig string) ClaudeCompactWindowResult {
	path := claudeSettingsPath(claudeConfig)
	res := ClaudeCompactWindowResult{Path: path, Target: ClaudeAutoCompactWindow}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		res.State = "absent"
		return res
	}
	if err != nil {
		res.State = "error"
		res.Error = err.Error()
		return res
	}
	members, ok := decodeMembers(data)
	if !ok {
		res.State = "error"
		res.Error = "settings.json is not a plain JSON object"
		return res
	}
	for _, m := range members {
		if m.key != "autoCompactWindow" {
			continue
		}
		var n int64
		if err := json.Unmarshal(m.value, &n); err != nil {
			res.State = "different"
			return res
		}
		res.Current = &n
		if n == ClaudeAutoCompactWindow {
			res.State = "present"
		} else {
			res.State = "different"
		}
		return res
	}
	res.State = "absent"
	return res
}

// SetClaudeCompactWindow writes "autoCompactWindow": target into <claudeConfig>/settings.json
// only when the key is currently absent, preserving all other keys and order (#911). A
// different existing value is left untouched (State "different"); invalid JSON is refused.
func SetClaudeCompactWindow(claudeConfig string, target int64) (ClaudeCompactWindowResult, error) {
	if target <= 0 {
		target = ClaudeAutoCompactWindow
	}
	path := claudeSettingsPath(claudeConfig)
	res := ClaudeCompactWindowResult{Path: path, Target: target}
	// The same guarded read and replace used for hook edits: refuse a symlink
	// or a file this user does not own, and keep a concurrent edit.
	settings := statusLine{settings: path, label: "Claude settings"}
	raw, err := settings.readRaw()
	if err != nil {
		res.State = "error"
		res.Error = err.Error()
		return res, err
	}
	data := raw
	if raw == nil {
		data = []byte("{}")
	}
	members, ok := decodeMembers(data)
	if !ok {
		err := errors.New("settings.json is not a plain JSON object; left unchanged")
		res.State = "error"
		res.Error = err.Error()
		return res, err
	}
	for _, m := range members {
		if m.key != "autoCompactWindow" {
			continue
		}
		var n int64
		if json.Unmarshal(m.value, &n) == nil {
			res.Current = &n
			if n == target {
				res.State = "present"
				return res, nil
			}
		}
		res.State = "different"
		return res, nil
	}
	members = append(members, member{key: "autoCompactWindow", value: json.RawMessage(strconv.FormatInt(target, 10))})
	if raw == nil {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			res.State = "error"
			res.Error = err.Error()
			return res, err
		}
	}
	if err := settings.writeRaw(raw, append(encodeMembers(members, ""), '\n')); err != nil {
		res.State = "error"
		res.Error = err.Error()
		return res, fmt.Errorf("write claude settings: %w", err)
	}
	res.State = "added"
	res.Current = &target
	return res, nil
}
