package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/platform"
)

// The Claude Code status line (sprint chunk 08), with the rules of claude_statusline.py:
// only the `statusLine` entry of <claude config dir>/settings.json changes, the earlier entry
// is saved once in the Go state directory before the settings change, a removal restores it
// only while the entry is still the one Koinon set up, and a settings file that changes while
// Koinon edits it is a conflict that keeps the other change. Claude Code takes no lock on the
// file, so a change between the last comparison and the replacement cannot be detected. The
// agy status line (#512) follows the same rules in the Antigravity CLI settings file, with its
// own hook and record.

const (
	statusLineRecord = "claude-statusline.json"
	settingsMax      = 1 << 20
	// claudeRefresh runs the Claude status line at least every 30 seconds, also while the
	// session is idle, so that its context reading stays within the trigger's clocks (#566).
	claudeRefresh = 30
)

// SettingsError is a refusal to edit the Claude settings file.
type SettingsError struct {
	Code    string
	Message string
	Path    string
}

func (e SettingsError) Error() string { return e.Code + ": " + e.Message + " (" + e.Path + ")" }

type statusRecord struct {
	State        string          `json:"state"` // enabled, pending or declined
	SettingsFile string          `json:"settings_file"`
	Original     json.RawMessage `json:"original"`
	Wrapper      json.RawMessage `json:"wrapper"`
	// TableAdded records that setup added Grok's [ui.status_line] table (#515).
	TableAdded bool `json:"table_added,omitempty"`
	// RawValues keeps the original TOML value tokens of Grok's owned keys, so removal
	// restores their spelling (#515).
	RawValues map[string]string `json:"raw_values,omitempty"`
}

// StatusLineResult reports one set-up or removal.
type StatusLineResult struct {
	Action       string `json:"action"`
	Outcome      string `json:"outcome"` // set_up, unchanged, changed, skipped, restored, not_set_up
	SettingsFile string `json:"settings_file"`
	Reason       string `json:"reason,omitempty"`
}

type statusLine struct {
	binary, state, settings string
	label                   string // the file's name in refusals; default "Claude settings"
	// hook is the status-line hook, record its file in the state root and missing the skip
	// reason when the settings directory is absent; the defaults are Claude's. defaults are
	// the members that a wrapper adds when no earlier entry exists.
	hook, record, missing string
	defaults              []field
	// refresh is the most seconds between two runs of the status line while the session is
	// idle (Claude Code's refreshInterval, CLAUDE-IDLE-566 in PDR 006, Decision 1), or 0 for none.
	// refreshKey names the member, "refreshInterval" when empty, and refreshInteger keeps only
	// an integer value (Grok's refresh_interval, GROK-IDLE-568 in PDR 006, Decision 1).
	refresh        int
	refreshKey     string
	refreshInteger bool
	// dry reports the outcome that setUp would reach and writes nothing (#631).
	dry bool
}

func (l statusLine) name() string {
	if l.label == "" {
		return "Claude settings"
	}
	return l.label
}

func (l statusLine) hookName() string {
	if l.hook == "" {
		return "claude-status"
	}
	return l.hook
}

func (l statusLine) recordName() string {
	if l.record == "" {
		return statusLineRecord
	}
	return l.record
}

func claudeConfigDir(getenv func(string) string) string {
	if v := getenv("CLAUDE_CONFIG_DIR"); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

// field is one member of a JSON object, kept in its original order and spelling.
type field struct {
	key   string
	value json.RawMessage
}

func objectFields(data []byte) ([]field, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("not an object")
	}
	var fields []field
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := t.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		fields = append(fields, field{key, value})
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return nil, errors.New("not an object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("trailing data")
	}
	return fields, nil
}

func encodeFields(fields []field) []byte {
	var out bytes.Buffer
	out.WriteByte('{')
	for i, f := range fields {
		if i > 0 {
			out.WriteByte(',')
		}
		key, _ := json.Marshal(f.key)
		out.Write(key)
		out.WriteByte(':')
		out.Write(f.value)
	}
	out.WriteByte('}')
	return out.Bytes()
}

// lookup returns the last value of key (JSON keeps the last duplicate), or nil.
func lookup(fields []field, key string) json.RawMessage {
	var found json.RawMessage
	for _, f := range fields {
		if f.key == key {
			found = f.value
		}
	}
	if string(bytes.TrimSpace(found)) == "null" {
		return nil
	}
	return found
}

// replace sets key at its first position, removing other duplicates, or removes it when
// value is nil.
func replace(fields []field, key string, value json.RawMessage) []field {
	result, placed := []field{}, false
	for _, f := range fields {
		if f.key != key {
			result = append(result, f)
		} else if value != nil && !placed {
			result, placed = append(result, field{key, value}), true
		}
	}
	if value != nil && !placed {
		result = append(result, field{key, value})
	}
	return result
}

// equal compares two JSON values as values, as Python compares decoded objects.
func equal(a, b json.RawMessage) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// emptyEntry reports whether entry is an object whose command and type are both absent or
// empty strings, such as Antigravity CLI's {"type": "", "command": "", "enabled": true}.
func emptyEntry(entry json.RawMessage) bool {
	var e map[string]json.RawMessage
	if json.Unmarshal(entry, &e) != nil || e == nil {
		return false
	}
	for _, key := range []string{"type", "command"} {
		if v, set := e[key]; set {
			var s string
			if json.Unmarshal(v, &s) != nil || s != "" {
				return false
			}
		}
	}
	return true
}

func entryCommand(entry json.RawMessage) string {
	var e struct {
		Type    string `json:"type"`
		Command string `json:"command"`
	}
	if entry == nil || json.Unmarshal(entry, &e) != nil || e.Type != "command" {
		return ""
	}
	return e.Command
}

// splitWords splits a command line as a POSIX shell does for quoting: spaces, single
// quotes, double quotes and backslashes. It refuses an unterminated quote.
func splitWords(s string) ([]string, error) {
	var words []string
	var word strings.Builder
	inWord := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n':
			if inWord {
				words, inWord = append(words, word.String()), false
				word.Reset()
			}
		case c == '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return nil, errors.New("unterminated quote")
			}
			word.WriteString(s[i+1 : i+1+end])
			i, inWord = i+1+end, true
		case c == '"':
			i++
			for ; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("$`\"\\\n", s[i+1]) >= 0 {
					i++
				}
				word.WriteByte(s[i])
			}
			if i >= len(s) {
				return nil, errors.New("unterminated quote")
			}
			inWord = true
		case c == '\\' && i+1 < len(s):
			i++
			word.WriteByte(s[i])
			inWord = true
		default:
			word.WriteByte(c)
			inWord = true
		}
	}
	if inWord {
		words = append(words, word.String())
	}
	return words, nil
}

// isWrapper reports whether an entry runs a Koinon status-line hook, of this binary or of an
// earlier one: after an upgrade that moves the binary, an edited wrapper is still Koinon's and
// is left alone, never wrapped again (#530).
func (l statusLine) isWrapper(entry json.RawMessage) bool {
	words, err := splitWords(entryCommand(entry))
	return err == nil && len(words) >= 3 && words[1] == "hook" && words[2] == l.hookName()
}

// wrapperEntry is the entry that runs the hook around the original command, keeping the
// original's other fields.
func (l statusLine) wrapperEntry(original json.RawMessage) json.RawMessage {
	command := quote(l.binary) + " hook " + l.hookName()
	if user := entryCommand(original); user != "" {
		command += " --command " + quote(user)
	}
	var fields []field
	if original != nil {
		if existing, err := objectFields(original); err == nil {
			for _, f := range existing {
				if f.key != "type" && f.key != "command" {
					fields = append(fields, f)
				}
			}
		}
	}
	typ, _ := json.Marshal("command")
	cmd, _ := json.Marshal(command)
	fields = append(fields, field{"type", typ}, field{"command", cmd})
	// An entry without a command and without a type shows nothing of its own, so it takes the
	// defaults as no entry does (#631); a default member that the entry already has is kept.
	if original == nil || emptyEntry(original) {
		for _, d := range l.defaults {
			if lookup(fields, d.key) == nil {
				fields = append(fields, d)
			}
		}
	}
	key := l.refreshKey
	if key == "" {
		key = "refreshInterval"
	}
	if l.refresh > 0 && !validRefresh(lookup(fields, key), l.refresh, l.refreshInteger) {
		interval, _ := json.Marshal(l.refresh)
		fields = replace(fields, key, interval)
	}
	return encodeFields(fields)
}

// validRefresh reports whether an entry's interval is one to keep: a number of at least 1, and
// at most limit seconds; with integer, only an integer, spelled without a fraction or exponent.
// Claude Code takes any other value as unset, which means no refresh.
func validRefresh(value json.RawMessage, limit int, integer bool) bool {
	if integer {
		n, err := strconv.ParseInt(string(bytes.TrimSpace(value)), 10, 64)
		return value != nil && err == nil && n >= 1 && n <= int64(limit)
	}
	var n float64
	return value != nil && json.Unmarshal(value, &n) == nil && n >= 1 && n <= float64(limit)
}

// plainWrapper reports whether a wrapper is spelled exactly as wrapperEntry writes it: the hook
// alone or around one non-empty command, every word quoted as quote quotes it. Any other
// spelling, such as a shell operator after the quoted command or an empty command, is the
// user's edit (#532).
func plainWrapper(entry json.RawMessage) bool {
	command := entryCommand(entry)
	words, err := splitWords(command)
	if err != nil || len(words) < 3 {
		return false
	}
	plain := quote(words[0]) + " hook " + words[2]
	switch {
	case len(words) == 3:
		return command == plain
	case len(words) == 5 && words[3] == "--command" && words[4] != "":
		return command == plain+" --command "+quote(words[4])
	}
	return false
}

// unwrap rebuilds the entry that a wrapper entry runs, or nil when it runs none.
func (l statusLine) unwrap(entry json.RawMessage) json.RawMessage {
	words, err := splitWords(entryCommand(entry))
	if err != nil || len(words) != 5 || words[3] != "--command" {
		return nil
	}
	fields, err := objectFields(entry)
	if err != nil {
		return nil
	}
	cmd, _ := json.Marshal(words[4])
	return encodeFields(replace(fields, "command", cmd))
}

// read returns the raw settings (nil when absent) and their members; it refuses anything
// that is unsafe to replace.
func (l statusLine) read() ([]byte, []field, error) {
	raw, err := l.readRaw()
	if raw == nil || err != nil {
		return nil, nil, err
	}
	fields, err := objectFields(raw)
	if err != nil {
		return nil, nil, SettingsError{"settings_invalid", l.name() + " file is not a valid JSON object; not changed", l.settings}
	}
	return raw, fields, nil
}

// readRaw returns the file's bytes, nil when it is absent, and refuses a file that is unsafe
// to replace.
func (l statusLine) readRaw() ([]byte, error) {
	info, err := os.Lstat(l.settings)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, SettingsError{"settings_symlink", l.name() + " file is a symbolic link; not changed", l.settings}
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || !ok || stat.Uid != uint32(os.Geteuid()) || info.Size() > settingsMax {
		return nil, SettingsError{"settings_unsafe", l.name() + " file is not a regular file owned by this user", l.settings}
	}
	raw, err := os.ReadFile(l.settings)
	if err == nil && raw == nil {
		raw = []byte{}
	}
	return raw, err
}

func current(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return data
}

// write replaces the settings atomically unless they changed since they were read, and
// reports a change made right after the replacement.
func (l statusLine) write(expected []byte, fields []field) error {
	var data bytes.Buffer
	if err := json.Indent(&data, encodeFields(fields), "", "  "); err != nil {
		return err
	}
	data.WriteByte('\n')
	return l.writeRaw(expected, data.Bytes())
}

// writeRaw replaces the file with data, as write does.
func (l statusLine) writeRaw(expected, data []byte) error {
	mode := os.FileMode(0600)
	if expected != nil {
		info, err := os.Stat(l.settings)
		if err != nil {
			return err
		}
		mode = info.Mode().Perm()
	}
	temp := filepath.Join(filepath.Dir(l.settings), "."+filepath.Base(l.settings)+".koinon")
	os.Remove(temp)
	f, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	err = f.Chmod(mode)
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	conflict := SettingsError{"settings_conflict", l.name() + " changed while Koinon was editing them; the other change was kept", l.settings}
	latest, err := l.readRaw()
	if err != nil {
		return err
	}
	if (latest == nil) != (expected == nil) || !bytes.Equal(latest, expected) {
		return conflict
	}
	if err := os.Rename(temp, l.settings); err != nil {
		return err
	}
	if err := platform.SyncDir(filepath.Dir(l.settings)); err != nil {
		return err
	}
	latest, err = l.readRaw()
	if err != nil {
		return err
	}
	if !bytes.Equal(latest, data) {
		conflict.Message = l.name() + " changed right after Koinon wrote them; the other change was kept"
		return conflict
	}
	return nil
}

func (l statusLine) load() (statusRecord, error) {
	var r statusRecord
	f, err := platform.OpenPrivate(filepath.Join(l.state, l.recordName()), os.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4*settingsMax))
	if err == nil {
		err = json.Unmarshal(data, &r)
	}
	if string(r.Original) == "null" {
		r.Original = nil
	}
	if string(r.Wrapper) == "null" {
		r.Wrapper = nil
	}
	return r, err
}

func (l statusLine) save(r statusRecord) error {
	r.SettingsFile = l.settings
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(l.state, "."+strings.TrimSuffix(l.recordName(), ".json")+"-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(l.state, l.recordName())); err != nil {
		return err
	}
	return platform.SyncDir(l.state)
}

func active(r statusRecord) bool { return r.State == "enabled" || r.State == "pending" }

func (l statusLine) sameWrapper(entry, wrapper json.RawMessage) bool {
	if l.hook == "agy-status" {
		return core.AgyStatusLineMatches(entry, wrapper)
	}
	return equal(entry, wrapper)
}

// setUp makes the hook the statusLine command at the user's request, saving the previous
// entry once. An entry the user changed after set-up is wrapped again, except an edited
// wrapper, which is left alone and reported.
func (l statusLine) setUp() (StatusLineResult, error) {
	result := StatusLineResult{Action: "set_up", SettingsFile: l.settings}
	if info, err := os.Stat(filepath.Dir(l.settings)); err != nil || !info.IsDir() {
		result.Outcome, result.Reason = "skipped", l.missing
		if l.missing == "" {
			result.Reason = "claude_config_missing"
		}
		return result, nil
	}
	record, err := l.load()
	if err != nil {
		return result, err
	}
	raw, fields, err := l.read()
	if err != nil {
		return result, err
	}
	now := lookup(fields, "statusLine")
	var original json.RawMessage
	switch {
	case active(record) && l.sameWrapper(now, record.Wrapper):
		original = record.Original
	case record.State == "pending" && equal(now, record.Original):
		original = record.Original
	case active(record):
		if l.isWrapper(now) {
			result.Outcome, result.Reason = "changed", "statusline_changed"
			return result, nil
		}
		original = now
	case l.isWrapper(now):
		if !plainWrapper(now) {
			result.Outcome, result.Reason = "changed", "statusline_changed"
			return result, nil
		}
		original = l.unwrap(now)
	default:
		original = now
	}
	entry := l.wrapperEntry(original)
	if l.sameWrapper(now, entry) {
		result.Outcome = "unchanged"
		if l.dry {
			return result, nil
		}
		return result, l.save(statusRecord{State: "enabled", Original: original, Wrapper: now})
	}
	if l.dry {
		result.Outcome = "set_up"
		return result, nil
	}
	// Save the original before the settings change, so a crash can never lose it.
	if err := l.save(statusRecord{State: "pending", Original: original, Wrapper: entry}); err != nil {
		return result, err
	}
	if err := l.write(raw, replace(fields, "statusLine", entry)); err != nil {
		return result, err
	}
	result.Outcome = "set_up"
	return result, l.save(statusRecord{State: "enabled", Original: original, Wrapper: entry})
}

// remove restores the saved entry while the hook entry is still in place, then records a
// decline; an entry the user changed is kept and reported.
func (l statusLine) remove() (StatusLineResult, error) {
	result := StatusLineResult{Action: "remove", SettingsFile: l.settings}
	record, err := l.load()
	if err != nil {
		return result, err
	}
	if record.SettingsFile != "" {
		l.settings = record.SettingsFile
		result.SettingsFile = l.settings
	}
	declined := statusRecord{State: "declined"}
	if !active(record) {
		result.Outcome = "not_set_up"
		return result, l.save(declined)
	}
	raw, fields, err := l.read()
	if err != nil {
		return result, err
	}
	now := lookup(fields, "statusLine")
	switch {
	case record.State == "pending" && equal(now, record.Original):
		result.Outcome = "restored"
	case !l.sameWrapper(now, record.Wrapper):
		result.Outcome, result.Reason = "changed", "statusline_changed"
	default:
		if err := l.write(raw, replace(fields, "statusLine", record.Original)); err != nil {
			return result, err
		}
		result.Outcome = "restored"
	}
	return result, l.save(declined)
}

// ClaudeStatusLine sets up the status-line hook, or removes it when remove is set.
func ClaudeStatusLine(binary, state, configDir string, remove bool) (StatusLineResult, error) {
	return statusLine{binary: binary, settings: filepath.Join(configDir, "settings.json"), refresh: claudeRefresh}.run(state, remove)
}

// AgyStatusLine sets up or removes the agy status-line hook in the Antigravity CLI settings
// file. Without an earlier entry, the hook stacks with agy's default status line and prints
// nothing of its own.
func AgyStatusLine(binary, state, settings string, remove bool) (StatusLineResult, error) {
	return agyStatusLine(binary, settings).run(state, remove)
}

func agyStatusLine(binary, settings string) statusLine {
	stack, _ := json.Marshal(true)
	return statusLine{binary: binary, settings: settings, label: "Antigravity settings", hook: "agy-status",
		record: "agy-statusline.json", missing: "agy_config_missing", defaults: []field{{"stack_with_default", stack}}}
}

func (l statusLine) run(state string, remove bool) (StatusLineResult, error) {
	root, err := platform.PrivateDir(state)
	if err != nil {
		return StatusLineResult{}, fmt.Errorf("state directory: %w", err)
	}
	l.state = root
	if remove {
		return l.remove()
	}
	return l.setUp()
}
