package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// GrokDefaultPermissions are the default Koinon and general read-only development permission
// rules offered for Grok's ~/.grok/config.toml [permission] allow list (#930). Defaults cover
// only general development needs and carry no language or tool prohibitions.
var GrokDefaultPermissions = []string{
	"MCPTool(koinon__*)",
	"Bash(koinon review-worktree *)",
	"Bash(git worktree prune)",
	"Bash(git worktree list*)",
	"Bash(rg *)",
	"Bash(grep *)",
	"Bash(jq *)",
	"Bash(true)",
	"Bash(find *)",
	"Bash(head *)",
	"Bash(echo *)",
	"Bash(git status*)",
	"Bash(git log*)",
	"Bash(git diff*)",
	"Bash(git -C * status*)",
	"Bash(git -C * log*)",
	"Bash(git -C * diff*)",
	"Bash(git -C * worktree list*)",
	"Bash(gh pr view *)",
	"Bash(gh pr list*)",
	"Bash(gh pr checks *)",
	"Bash(gh issue view *)",
	"Bash(gh issue list*)",
}

func grokPermissionsList(checks AgyCheckFacts) []string {
	rules := slices.Clone(GrokDefaultPermissions)
	return append(rules, checks.grokRules()...)
}

// grokPermissions inspects or merges Koinon's recommended [permission] allow rules into
// Grok's config.toml, keeping every existing user allow/deny rule and every other table
// untouched. The file is parsed before and after the edit and refused unchanged if any other
// meaning differs.
func grokPermissions(result *PermissionsResult, path string, checks AgyCheckFacts, add bool) error {
	l := statusLine{settings: path, label: "Grok configuration"}
	result.SettingsFile = path
	raw, err := l.readRaw()
	if err != nil {
		return err
	}
	before := map[string]any{}
	if len(raw) > 0 {
		before, err = decodeTOML(raw)
		if err != nil {
			return SettingsError{"settings_invalid", "the Grok configuration is not valid TOML; not changed", path}
		}
	}
	var existing []string
	var hasPermTable bool
	if permRaw, ok := before["permission"]; ok {
		permTable, ok := permRaw.(map[string]any)
		if !ok {
			return SettingsError{"settings_invalid", "permission in the Grok configuration is not a table; not changed", path}
		}
		hasPermTable = true
		if allowRaw, ok := permTable["allow"]; ok {
			items, ok := allowRaw.([]any)
			if !ok {
				return SettingsError{"settings_invalid", "permission.allow in the Grok configuration is not a list of rules; not changed", path}
			}
			for _, item := range items {
				s, ok := item.(string)
				if !ok {
					return SettingsError{"settings_invalid", "permission.allow in the Grok configuration is not a list of rules; not changed", path}
				}
				existing = append(existing, s)
			}
		}
	}
	for _, rule := range grokPermissionsList(checks) {
		if !slices.Contains(existing, rule) {
			result.Missing = append(result.Missing, rule)
		}
	}
	return conclude(result, add, func() error {
		merged := append(slices.Clone(existing), result.Missing...)
		data, err := editGrokPermissionAllow(raw, before, hasPermTable, merged, path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		return l.writeRaw(raw, data)
	})
}

func formatTOMLStringArray(items []string) string {
	var b strings.Builder
	b.WriteString("allow = [\n")
	for _, item := range items {
		b.WriteString("  ")
		b.WriteString(strconv.Quote(item))
		b.WriteString(",\n")
	}
	b.WriteString("]\n")
	return b.String()
}

func editGrokPermissionAllow(raw []byte, before map[string]any, hasPermTable bool, merged []string, path string) ([]byte, error) {
	unusual := SettingsError{"settings_unusual", "the Grok configuration does not keep permission.allow in a plain [permission] table that Koinon can edit; not changed", path}
	formatted := formatTOMLStringArray(merged)

	var lines []string
	if len(raw) > 0 {
		lines = strings.SplitAfter(string(raw), "\n")
	}
	start, end := -1, len(lines)
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "[") {
			continue
		}
		if start >= 0 && end == len(lines) {
			end = i
		}
		if !strings.HasPrefix(trimmed, "[[") {
			header, _, found := strings.Cut(strings.TrimPrefix(trimmed, "["), "]")
			if found && plainKey(header) == "permission" {
				if start >= 0 {
					return nil, unusual
				}
				start = i
			}
		}
	}

	var data []byte
	if start < 0 {
		if hasPermTable {
			return nil, unusual
		}
		var b strings.Builder
		b.Write(raw)
		if len(raw) > 0 && raw[len(raw)-1] != '\n' {
			b.WriteByte('\n')
		}
		if len(raw) > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("[permission]\n")
		b.WriteString(formatted)
		data = []byte(b.String())
	} else {
		allowStart, allowEnd := findTOMLAllowSpan(lines, start+1, end)
		if allowStart >= 0 {
			if allowEnd < 0 {
				return nil, unusual
			}
			out := append(slices.Clone(lines[:allowStart]), formatted)
			out = append(out, lines[allowEnd:]...)
			data = []byte(strings.Join(out, ""))
		} else {
			at := start + 1
			for i := start + 1; i < end; i++ {
				if trimmed := strings.TrimSpace(lines[i]); trimmed != "" && !strings.HasPrefix(trimmed, "#") {
					at = i + 1
				}
			}
			if !strings.HasSuffix(lines[at-1], "\n") {
				lines[at-1] += "\n"
			}
			out := slices.Insert(slices.Clone(lines), at, formatted)
			data = []byte(strings.Join(out, ""))
		}
	}

	after, err := decodeTOML(data)
	if err != nil {
		return nil, unusual
	}
	afterPerm, ok := after["permission"].(map[string]any)
	if !ok {
		return nil, unusual
	}
	gotAllowRaw, ok := afterPerm["allow"].([]any)
	if !ok || len(gotAllowRaw) != len(merged) {
		return nil, unusual
	}
	for i, v := range gotAllowRaw {
		if s, ok := v.(string); !ok || s != merged[i] {
			return nil, unusual
		}
	}

	// Verify nothing outside permission.allow changed.
	beforeClone := cloneTOMLMap(before)
	afterClone := cloneTOMLMap(after)
	if bp, ok := beforeClone["permission"].(map[string]any); ok {
		delete(bp, "allow")
		if len(bp) == 0 {
			delete(beforeClone, "permission")
		}
	}
	if ap, ok := afterClone["permission"].(map[string]any); ok {
		delete(ap, "allow")
		if len(ap) == 0 {
			delete(afterClone, "permission")
		}
	}
	if !reflect.DeepEqual(afterClone, beforeClone) {
		return nil, unusual
	}
	return data, nil
}

// findTOMLAllowSpan locates the line range [start, end) of `allow = [...]` inside a
// [permission] table. Returns (-1, -1) if absent, or (start, -1) if malformed/unterminated.
func findTOMLAllowSpan(lines []string, from, to int) (int, int) {
	for i := from; i < to; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		lhs, rhs, ok := strings.Cut(trimmed, "=")
		if !ok || plainKey(lhs) != "allow" {
			continue
		}
		depth := 0
		for j := i; j < to; j++ {
			segment := lines[j]
			if j == i {
				_, segment, _ = strings.Cut(segment, "=")
			}
			inStr := byte(0)
			escaped := false
			for k := 0; k < len(segment); k++ {
				c := segment[k]
				if inStr != 0 {
					if inStr == '"' && c == '\\' && !escaped {
						escaped = true
						continue
					}
					if c == inStr && !escaped {
						inStr = 0
					}
					escaped = false
					continue
				}
				switch c {
				case '#':
					k = len(segment)
				case '"', '\'':
					inStr = c
				case '[':
					depth++
				case ']':
					depth--
					if depth == 0 {
						rest := strings.TrimSpace(segment[k+1:])
						if rest != "" && !strings.HasPrefix(rest, "#") {
							return i, -1
						}
						return i, j + 1
					}
				}
			}
		}
		_ = rhs
		return i, -1
	}
	return -1, -1
}

func cloneTOMLMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if sub, ok := v.(map[string]any); ok {
			out[k] = cloneTOMLMap(sub)
		} else {
			out[k] = v
		}
	}
	return out
}

func grokRuleSummary(checks AgyCheckFacts) string {
	return fmt.Sprintf("%d default rule(s) + %d project check rule(s)", len(GrokDefaultPermissions), len(checks.grokRules()))
}
