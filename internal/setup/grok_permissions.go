package setup

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// GrokDefaultPermissions are the default Koinon and general read-only development allow
// rules offered for Grok's ~/.grok/config.toml [permission] allow list (#930, #933). Defaults
// cover only general development needs and carry no language or tool prohibitions.
var GrokDefaultPermissions = []string{
	"MCPTool(koinon__*)",
	"WebSearch",
	"WebFetch",
	"Bash(koinon review-worktree *)",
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

// GrokDefaultDenyPermissions bound the mutable and command-execution flags of the allowed
// search tools (rg --pre and find -exec/-execdir/-ok/-okdir/-delete/-fls/-fprint*) so the
// installed defaults remain read-only in effect (#930). These are tool-flag bounds, not
// language or tool prohibitions.
var GrokDefaultDenyPermissions = []string{
	"Bash(rg *--pre*)",
	"Bash(find *-exec*)",
	"Bash(find *-ok*)",
	"Bash(find *-delete*)",
	"Bash(find *-fls*)",
	"Bash(find *-fprint*)",
}

func grokPermissionsList(checks AgyCheckFacts) []string {
	rules := slices.Clone(GrokDefaultPermissions)
	return append(rules, checks.grokRules()...)
}

// grokPermissions inspects or merges Koinon's recommended [permission] allow and deny rules
// into Grok's config.toml, keeping every existing user allow/deny rule, inline comments, and
// every other table untouched. The file is parsed before and after the edit and refused
// unchanged if any other meaning differs.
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
	var existingAllow, existingDeny []string
	var hasPermTable bool
	if permRaw, ok := before["permission"]; ok {
		permTable, ok := permRaw.(map[string]any)
		if !ok {
			return SettingsError{"settings_invalid", "permission in the Grok configuration is not a table; not changed", path}
		}
		hasPermTable = true
		if existingAllow, err = readTOMLStringList(permTable, "allow", "permission.allow", path); err != nil {
			return err
		}
		if existingDeny, err = readTOMLStringList(permTable, "deny", "permission.deny", path); err != nil {
			return err
		}
	}
	var missingAllow, missingDeny []string
	for _, rule := range grokPermissionsList(checks) {
		if !slices.Contains(existingAllow, rule) {
			missingAllow = append(missingAllow, rule)
			result.Missing = append(result.Missing, rule)
		}
	}
	for _, rule := range GrokDefaultDenyPermissions {
		if !slices.Contains(existingDeny, rule) {
			missingDeny = append(missingDeny, rule)
			result.Missing = append(result.Missing, "deny: "+rule)
		}
	}
	return conclude(result, add, func() error {
		mergedAllow := append(slices.Clone(existingAllow), missingAllow...)
		mergedDeny := append(slices.Clone(existingDeny), missingDeny...)
		data, err := editGrokPermissionLists(raw, before, hasPermTable, missingAllow, mergedAllow, missingDeny, mergedDeny, path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		return l.writeRaw(raw, data)
	})
}

func readTOMLStringList(table map[string]any, key, label, path string) ([]string, error) {
	rawVal, ok := table[key]
	if !ok {
		return nil, nil
	}
	items, ok := rawVal.([]any)
	if !ok {
		return nil, SettingsError{"settings_invalid", label + " in the Grok configuration is not a list of rules; not changed", path}
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil, SettingsError{"settings_invalid", label + " in the Grok configuration is not a list of rules; not changed", path}
		}
		out = append(out, s)
	}
	return out, nil
}

func formatTOMLStringArray(key string, items []string) string {
	var b strings.Builder
	b.WriteString(key)
	b.WriteString(" = [\n")
	for _, item := range items {
		b.WriteString("  ")
		b.WriteString(strconv.Quote(item))
		b.WriteString(",\n")
	}
	b.WriteString("]\n")
	return b.String()
}

func editGrokPermissionLists(raw []byte, before map[string]any, hasPermTable bool,
	missingAllow, mergedAllow, missingDeny, mergedDeny []string, path string) ([]byte, error) {
	unusual := SettingsError{"settings_unusual", "the Grok configuration does not keep permission rules in a plain [permission] table that Koinon can edit; not changed", path}

	data := slices.Clone(raw)
	if len(missingAllow) > 0 {
		var err error
		data, err = appendGrokPermissionKey(data, hasPermTable, "allow", missingAllow, unusual)
		if err != nil {
			return nil, err
		}
		hasPermTable = true
	}
	if len(missingDeny) > 0 {
		var err error
		data, err = appendGrokPermissionKey(data, hasPermTable, "deny", missingDeny, unusual)
		if err != nil {
			return nil, err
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
	if len(missingAllow) > 0 && !tomlStringListEquals(afterPerm["allow"], mergedAllow) {
		return nil, unusual
	}
	if len(missingDeny) > 0 && !tomlStringListEquals(afterPerm["deny"], mergedDeny) {
		return nil, unusual
	}

	// Verify nothing outside permission.allow and permission.deny changed.
	beforeClone := cloneTOMLMap(before)
	afterClone := cloneTOMLMap(after)
	for _, m := range []map[string]any{beforeClone, afterClone} {
		if p, ok := m["permission"].(map[string]any); ok {
			if len(missingAllow) > 0 {
				delete(p, "allow")
			}
			if len(missingDeny) > 0 {
				delete(p, "deny")
			}
			if len(p) == 0 {
				delete(m, "permission")
			}
		}
	}
	if !reflect.DeepEqual(afterClone, beforeClone) {
		return nil, unusual
	}
	return data, nil
}

func tomlStringListEquals(raw any, want []string) bool {
	items, ok := raw.([]any)
	if !ok || len(items) != len(want) {
		return false
	}
	for i, v := range items {
		if s, ok := v.(string); !ok || s != want[i] {
			return false
		}
	}
	return true
}

func appendGrokPermissionKey(raw []byte, hasPermTable bool, key string, toAdd []string, unusual error) ([]byte, error) {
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
		b.WriteString(formatTOMLStringArray(key, toAdd))
		return []byte(b.String()), nil
	}

	keyStart, closeLine, closeCol, ok := findTOMLArrayClose(lines, start+1, end, key)
	if !ok {
		return nil, unusual
	}
	if keyStart < 0 {
		// Key does not exist in [permission] yet; insert at end of table.
		at := start + 1
		for i := start + 1; i < end; i++ {
			if trimmed := strings.TrimSpace(lines[i]); trimmed != "" && !strings.HasPrefix(trimmed, "#") {
				at = i + 1
			}
		}
		out := slices.Clone(lines)
		if !strings.HasSuffix(out[at-1], "\n") {
			out[at-1] += "\n"
		}
		out = slices.Insert(out, at, formatTOMLStringArray(key, toAdd))
		return []byte(strings.Join(out, "")), nil
	}

	// Preserve all existing array lines and comments; insert missing rules right before ']'.
	out := slices.Clone(lines)
	if keyStart == closeLine {
		// Single-line array: insert before closing ']' while preserving any trailing comment.
		line := out[closeLine]
		beforeClose := line[:closeCol]
		afterClose := line[closeCol:]
		openIdx := strings.IndexByte(beforeClose, '[')
		if openIdx < 0 {
			return nil, unusual
		}
		inner := strings.TrimSpace(beforeClose[openIdx+1:])
		var addBuf strings.Builder
		for i, item := range toAdd {
			if i > 0 || (inner != "" && !strings.HasSuffix(inner, ",")) {
				addBuf.WriteString(", ")
			} else if inner != "" && !strings.HasSuffix(beforeClose, " ") {
				addBuf.WriteByte(' ')
			}
			addBuf.WriteString(strconv.Quote(item))
		}
		out[closeLine] = beforeClose + addBuf.String() + afterClose
		return []byte(strings.Join(out, "")), nil
	}

	// Multi-line array: ensure the last existing element before ']' has a trailing comma,
	// then insert new element lines before the closing ']' line (preserving any comment on
	// that line and all comments inside the array).
	if err := ensureTrailingCommaBefore(out, keyStart, closeLine, closeCol); err != nil {
		return nil, unusual
	}
	var insert strings.Builder
	for _, item := range toAdd {
		insert.WriteString("  ")
		insert.WriteString(strconv.Quote(item))
		insert.WriteString(",\n")
	}
	closingPrefix := out[closeLine][:closeCol]
	if strings.TrimSpace(closingPrefix) == "" {
		out = slices.Insert(out, closeLine, insert.String())
	} else {
		// An element sits on the same line before ']'; split before ']'.
		if !strings.HasSuffix(strings.TrimRight(closingPrefix, " \t"), ",") {
			closingPrefix = strings.TrimRight(closingPrefix, " \t") + ","
		}
		out[closeLine] = closingPrefix + "\n" + insert.String() + out[closeLine][closeCol:]
	}
	return []byte(strings.Join(out, "")), nil
}

// ensureTrailingCommaBefore ensures the last non-comment token inside a multi-line TOML array
// before (closeLine, closeCol) ends with ',' unless the array is empty.
func ensureTrailingCommaBefore(lines []string, keyStart, closeLine, closeCol int) error {
	for i := closeLine; i >= keyStart; i-- {
		seg := lines[i]
		if i == closeLine {
			seg = seg[:closeCol]
		}
		if i == keyStart {
			if eq := strings.IndexByte(seg, '='); eq >= 0 {
				seg = seg[eq+1:]
			}
		}
		codeEnd := stripTOMLCommentEnd(seg)
		trimmed := strings.TrimRight(seg[:codeEnd], " \t\r\n")
		if trimmed == "" || trimmed == "[" {
			if strings.HasSuffix(trimmed, "[") {
				return nil // empty array
			}
			continue
		}
		if strings.HasSuffix(trimmed, ",") {
			return nil
		}
		// Insert ',' right after the last non-whitespace code byte on line i.
		offset := 0
		if i == keyStart {
			if eq := strings.IndexByte(lines[i], '='); eq >= 0 {
				offset = eq + 1
			}
		}
		pos := offset + len(trimmed)
		lines[i] = lines[i][:pos] + "," + lines[i][pos:]
		return nil
	}
	return nil
}

// stripTOMLCommentEnd returns the index where a '#' comment begins outside string literals,
// or len(s) if none.
func stripTOMLCommentEnd(s string) int {
	inStr := byte(0)
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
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
			return i
		case '"', '\'':
			inStr = c
		}
	}
	return len(s)
}

// findTOMLArrayClose locates `key = [...]` inside lines[from:to] and returns
// (keyStart, closeLine, closeCol, ok). If key is absent, returns (-1, -1, -1, true).
func findTOMLArrayClose(lines []string, from, to int, key string) (int, int, int, bool) {
	for i := from; i < to; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		lhs, _, ok := strings.Cut(trimmed, "=")
		if !ok || plainKey(lhs) != key {
			continue
		}
		depth := 0
		for j := i; j < to; j++ {
			line := lines[j]
			startCol := 0
			if j == i {
				eq := strings.IndexByte(line, '=')
				if eq < 0 {
					return i, -1, -1, false
				}
				startCol = eq + 1
			}
			inStr := byte(0)
			escaped := false
			for k := startCol; k < len(line); k++ {
				c := line[k]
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
					k = len(line)
				case '"', '\'':
					inStr = c
				case '[':
					depth++
				case ']':
					depth--
					if depth == 0 {
						rest := strings.TrimSpace(line[k+1:])
						if rest != "" && !strings.HasPrefix(rest, "#") {
							return i, -1, -1, false
						}
						return i, j, k, true
					}
				}
			}
		}
		return i, -1, -1, false
	}
	return -1, -1, -1, true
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
