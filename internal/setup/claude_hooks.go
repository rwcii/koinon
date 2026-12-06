package setup

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// The Claude Code Notification hook (#892) pushes permission waits and usage-limit dialogs
// directly to the daemon's monitor event path. Setup keeps one Notification hook group in
// <claude config dir>/settings.json and leaves every other setting and hook alone.

const claudeNotificationHookCommand = " hook claude-notification"

func claudeNotificationHookGroup(binary string) json.RawMessage {
	return hookGroup(binary, claudeNotificationHookCommand)
}

func claudeHook(o Options, report *Report) error {
	root := o.ClaudeConfig
	if root == "" {
		root = claudeConfigDir(os.Getenv)
	}
	path := filepath.Join(root, "settings.json")
	want := claudeNotificationHookGroup(o.Binary)
	changed, err := editEventHooks(path, "Notification", true, func(groups []json.RawMessage) ([]json.RawMessage, bool) {
		result, at, current := []json.RawMessage{}, -1, 0
		for _, g := range groups {
			if !koinonHookGroup(g, claudeNotificationHookCommand) {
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
		return fmt.Errorf("claude hooks: %w", err)
	}
	entry := "Claude Notification hook in " + path
	if changed {
		report.Changed = append(report.Changed, entry)
	} else {
		report.Unchanged = append(report.Unchanged, entry)
	}
	return claudeAskHook(o, path, report)
}

func removeClaudeHook(o Options, report *Report) error {
	root := o.ClaudeConfig
	if root == "" {
		root = claudeConfigDir(os.Getenv)
	}
	path := filepath.Join(root, "settings.json")
	want := claudeNotificationHookGroup(o.Binary)
	changed, err := editEventHooks(path, "Notification", false, func(groups []json.RawMessage) ([]json.RawMessage, bool) {
		result := []json.RawMessage{}
		for _, g := range groups {
			if !sameJSON(g, want) {
				result = append(result, g)
			}
		}
		return result, len(result) != len(groups)
	})
	if err != nil {
		return fmt.Errorf("claude hooks: %w", err)
	}
	if changed {
		report.Changed = append(report.Changed, "Claude Notification hook in "+path)
	} else {
		report.Unchanged = append(report.Unchanged, "Claude Notification hook in "+path+" (absent, or not the one setup wrote)")
	}
	return removeClaudeAskHook(o, path, report)
}

// claudeAskHook keeps one AskUserQuestion PreToolUse group in settings.json (#957).
func claudeAskHook(o Options, path string, report *Report) error {
	want := claudeAskHookGroup(o.Binary)
	changed, err := editEventHooks(path, "PreToolUse", true, func(groups []json.RawMessage) ([]json.RawMessage, bool) {
		result, at, current := []json.RawMessage{}, -1, 0
		for _, g := range groups {
			if !koinonAskHookGroup(g) {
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
		return fmt.Errorf("claude hooks: %w", err)
	}
	entry := "Claude AskUserQuestion hook in " + path
	if changed {
		report.Changed = append(report.Changed, entry)
	} else {
		report.Unchanged = append(report.Unchanged, entry)
	}
	return nil
}

func removeClaudeAskHook(o Options, path string, report *Report) error {
	want := claudeAskHookGroup(o.Binary)
	changed, err := editEventHooks(path, "PreToolUse", false, func(groups []json.RawMessage) ([]json.RawMessage, bool) {
		result := []json.RawMessage{}
		for _, g := range groups {
			if !sameJSON(g, want) {
				result = append(result, g)
			}
		}
		return result, len(result) != len(groups)
	})
	if err != nil {
		return fmt.Errorf("claude hooks: %w", err)
	}
	if changed {
		report.Changed = append(report.Changed, "Claude AskUserQuestion hook in "+path)
	} else {
		report.Unchanged = append(report.Unchanged, "Claude AskUserQuestion hook in "+path+" (absent, or not the one setup wrote)")
	}
	return nil
}
