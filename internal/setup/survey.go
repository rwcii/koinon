package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/rwcii/koinon/internal/platform"
)

// Official interactive survey opt-outs (#1011). A family with no published opt-out is
// left unchanged. Claude's env value and Antigravity's showFeedbackSurvey come from
// those products' settings docs. Grok's [features] feedback key is the durable form of
// GROK_FEEDBACK_ENABLED in the Grok CLI.

const (
	claudeSurveyEnv = "CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY"
	agySurveyKey    = "showFeedbackSurvey"
	grokSurveyKey   = "feedback"

	SurveyOptOutSet    = "opt_out_set"
	SurveyOptOutNeeded = "opt_out_needed"
	SurveyNoOptOut     = "no_opt_out"
	SurveyError        = "error"
)

// SurveyFinding is one family's survey opt-out, read without a change.
type SurveyFinding struct {
	Family string `json:"family"`
	State  string `json:"state"` // opt_out_set, opt_out_needed, no_opt_out, error
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// surveyRecord tracks whether Koinon setup wrote the family's survey opt-out, so
// uninstall removes only what setup wrote and never deletes a user-set opt-out.
type surveyRecord struct {
	Family       string `json:"family"`
	SettingsFile string `json:"settings_file"`
	Owned        bool   `json:"owned"`
}

// SurveyFindings reports every supported family. Paths come from o; empty roots use
// each family's default.
func SurveyFindings(o Options) []SurveyFinding {
	families := []string{"claude", "codex", "agy", "opencode", "grok", "deepseek"}
	out := make([]SurveyFinding, 0, len(families))
	for _, family := range families {
		one := o
		one.Family = family
		out = append(out, surveyFinding(one))
	}
	return out
}

func surveyFinding(o Options) SurveyFinding {
	finding := SurveyFinding{Family: o.Family, State: SurveyNoOptOut}
	switch o.Family {
	case "claude":
		finding.Path = claudeSettingsPath(o.ClaudeConfig)
		finding.Detail = "opt-out setting: " + claudeSurveyEnv + `="1" in settings.json env`
	case "agy":
		finding.Path = agySettingsFile(o)
		finding.Detail = "opt-out setting: " + agySurveyKey + "=false in settings.json"
	case "grok":
		finding.Path = grokConfigFile(o)
		finding.Detail = "opt-out setting: [features] " + grokSurveyKey + " = false in config.toml"
	case "codex":
		finding.Detail = "no official session-survey opt-out in the Codex config or environment docs"
		return finding
	case "opencode":
		finding.Detail = "no survey or feedback-prompt key in the OpenCode config reference"
		return finding
	case "deepseek":
		finding.Detail = "no published survey opt-out; setup still changes nothing"
		return finding
	default:
		finding.Detail = "unknown family"
		return finding
	}
	state, detail, err := readSurvey(o)
	if err != nil {
		finding.State = SurveyError
		finding.Detail = err.Error()
		return finding
	}
	finding.State = state
	if detail != "" {
		finding.Detail = detail
	}
	return finding
}

// readSurvey reports opt_out_set or opt_out_needed. An unsupported family returns no_opt_out.
func readSurvey(o Options) (string, string, error) {
	switch o.Family {
	case "claude":
		return readClaudeSurvey(claudeSettingsPath(o.ClaudeConfig))
	case "agy":
		return readAgySurvey(agySettingsFile(o))
	case "grok":
		return readGrokSurvey(grokConfigFile(o))
	default:
		return SurveyNoOptOut, "", nil
	}
}

func surveyPath(o Options) string {
	switch o.Family {
	case "claude":
		return claudeSettingsPath(o.ClaudeConfig)
	case "agy":
		return agySettingsFile(o)
	case "grok":
		return grokConfigFile(o)
	default:
		return ""
	}
}

func surveyRecordPath(stateDir, family string) string {
	if stateDir == "" {
		return ""
	}
	return filepath.Join(stateDir, "survey-optout-"+family+".json")
}

func loadSurveyRecord(stateDir, family string) (surveyRecord, error) {
	path := surveyRecordPath(stateDir, family)
	if path == "" {
		return surveyRecord{}, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return surveyRecord{}, nil
	}
	if err != nil {
		return surveyRecord{}, err
	}
	var rec surveyRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return surveyRecord{}, err
	}
	return rec, nil
}

func saveSurveyRecord(stateDir, family, settingsFile string) error {
	if stateDir == "" {
		return nil
	}
	root, err := platform.PrivateDir(stateDir)
	if err != nil {
		return err
	}
	rec := surveyRecord{Family: family, SettingsFile: settingsFile, Owned: true}
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(root, ".survey-optout-"+family+"-")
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
	if err := os.Rename(f.Name(), surveyRecordPath(root, family)); err != nil {
		return err
	}
	return platform.SyncDir(root)
}

func deleteSurveyRecord(stateDir, family string) {
	path := surveyRecordPath(stateDir, family)
	if path == "" {
		return
	}
	_ = os.Remove(path)
}

func appendNote(report *Report, note string) {
	if note == "" {
		return
	}
	if report.Note == "" {
		report.Note = note
	} else {
		report.Note += " " + note
	}
}

// applySurvey writes the family's official feedback survey opt-out during setup.
// Errors are recorded in report.Note so setup and install continue for the rest of the family.
func applySurvey(o Options, report *Report) {
	switch o.Family {
	case "claude", "agy", "grok":
	default:
		return
	}
	label := surveyLabel(o)
	path := surveyPath(o)
	if o.Family == "agy" {
		if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
			report.Unchanged = append(report.Unchanged, label+" (Antigravity config directory absent)")
			return
		}
	}
	changed, err := writeSurvey(o, true)
	if err != nil {
		appendNote(report, fmt.Sprintf("%s was not changed: %v", label, err))
		return
	}
	if changed {
		if err := saveSurveyRecord(o.StateDir, o.Family, path); err != nil {
			appendNote(report, fmt.Sprintf("%s ownership record was not saved: %v", label, err))
		}
		report.Changed = append(report.Changed, label)
		return
	}
	report.Unchanged = append(report.Unchanged, label+" (already set)")
}

// removeSurvey removes a survey opt-out that setup recorded as its own. If no matching
// ownership record exists, the settings file is not read. When the record names a custom
// settings file, removal targets that recorded path (matching status-line removal). Errors
// are reported in report.Note so uninstall can still stop and remove the daemon.
func removeSurvey(o Options, report *Report) {
	switch o.Family {
	case "claude", "agy", "grok":
	default:
		return
	}
	path := surveyPath(o)
	rec, err := loadSurveyRecord(o.StateDir, o.Family)
	if err != nil {
		appendNote(report, fmt.Sprintf("%s ownership record unreadable: %v", surveyLabelPath(o.Family, path), err))
		return
	}
	if !rec.Owned {
		report.Unchanged = append(report.Unchanged, surveyLabelPath(o.Family, path)+" (absent, or not written by setup)")
		return
	}
	if rec.SettingsFile != "" {
		path = rec.SettingsFile
	}
	label := surveyLabelPath(o.Family, path)
	changed, err := writeSurveyPath(o.Family, path, false)
	if err != nil {
		appendNote(report, fmt.Sprintf("%s could not be removed: %v", label, err))
		return
	}
	deleteSurveyRecord(o.StateDir, o.Family)
	if changed {
		report.Changed = append(report.Changed, label)
		return
	}
	report.Unchanged = append(report.Unchanged, label+" (absent, or not the value setup wrote)")
}

// CompleteSurveyOptOut writes the official survey opt-out for a family that an earlier
// setup configured, without changing its status line or other settings (#1011).
func CompleteSurveyOptOut(ctx context.Context, o Options) (Report, bool, error) {
	report := Report{OK: true, Family: o.Family, Changed: []string{}, Unchanged: []string{}}
	if !statusLineFamilies[o.Family] || !filepath.IsAbs(o.Binary) || o.StateDir == "" {
		return report, false, nil
	}
	cli := o.CLI
	if cli == "" {
		cli, _ = exec.LookPath(o.Family)
	}
	if cli == "" || !filepath.IsAbs(cli) {
		return report, false, nil
	}
	if ok, err := serverConfigured(ctx, o, cli); err != nil || !ok {
		return report, false, nil
	}
	path := surveyPath(o)
	if o.Family == "agy" {
		if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
			return report, false, nil
		}
	}
	state, _, err := readSurvey(o)
	if err != nil {
		report.CLI = cli
		return report, true, errors.Join(errors.New("feedback survey opt-out not completed"), err)
	}
	if state != SurveyOptOutNeeded {
		return report, false, nil
	}
	changed, err := writeSurvey(o, true)
	report.CLI = cli
	if err != nil {
		return report, true, errors.Join(errors.New("feedback survey opt-out not completed"), err)
	}
	if !changed {
		return report, false, nil
	}
	if err := saveSurveyRecord(o.StateDir, o.Family, path); err != nil {
		appendNote(&report, fmt.Sprintf("ownership record not saved: %v", err))
	}
	report.Changed = append(report.Changed, surveyLabel(o))
	appendNote(&report, "An earlier setup configured this family without its feedback survey opt-out; only the survey opt-out was changed.")
	return report, true, nil
}

func surveyLabel(o Options) string {
	return surveyLabelPath(o.Family, surveyPath(o))
}

func surveyLabelPath(family, path string) string {
	switch family {
	case "claude":
		return "Claude feedback survey opt-out in " + path
	case "agy":
		return "agy feedback survey opt-out in " + path
	default:
		return "Grok feedback survey opt-out in " + path
	}
}

func writeSurvey(o Options, disable bool) (bool, error) {
	return writeSurveyPath(o.Family, surveyPath(o), disable)
}

func writeSurveyPath(family, path string, disable bool) (bool, error) {
	switch family {
	case "claude":
		return writeClaudeSurvey(path, disable)
	case "agy":
		return writeAgySurvey(path, disable)
	case "grok":
		return writeGrokSurvey(path, disable)
	default:
		return false, nil
	}
}

func surveyFile(path, label string) statusLine {
	return statusLine{settings: path, label: label}
}

func readClaudeSurvey(path string) (string, string, error) {
	raw, err := surveyFile(path, "Claude settings").readRaw()
	if err != nil {
		return "", "", err
	}
	if raw == nil {
		return SurveyOptOutNeeded, "", nil
	}
	members, ok := decodeMembers(raw)
	if !ok {
		return "", "", errors.New("settings.json is not a plain JSON object")
	}
	env, _, found := memberValue(members, "env")
	if !found {
		return SurveyOptOutNeeded, "", nil
	}
	fields, ok := decodeMembers(env)
	if !ok {
		return "", "", errors.New("settings.json env is not a JSON object")
	}
	value, _, found := memberValue(fields, claudeSurveyEnv)
	if !found {
		return SurveyOptOutNeeded, "", nil
	}
	var text string
	if json.Unmarshal(value, &text) == nil && text == "1" {
		return SurveyOptOutSet, "", nil
	}
	return SurveyOptOutNeeded, "", nil
}

func writeClaudeSurvey(path string, disable bool) (bool, error) {
	file := surveyFile(path, "Claude settings")
	raw, err := file.readRaw()
	if err != nil {
		return false, err
	}
	data := raw
	if raw == nil {
		data = []byte("{}\n")
	}
	members, ok := decodeMembers(data)
	if !ok {
		return false, errors.New("settings.json is not a plain JSON object")
	}
	members, changed, err := setClaudeSurvey(members, disable)
	if err != nil || !changed {
		return false, err
	}
	if raw == nil {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return false, err
		}
	}
	body := append(encodeMembers(members, ""), '\n')
	return true, file.writeRaw(raw, body)
}

func setClaudeSurvey(members []member, disable bool) ([]member, bool, error) {
	env, at, found := memberValue(members, "env")
	var fields []member
	if found {
		var ok bool
		if fields, ok = decodeMembers(env); !ok {
			return members, false, errors.New("settings.json env is not a JSON object")
		}
	}
	fields, changed := setStringMember(fields, claudeSurveyEnv, "1", disable)
	if !changed {
		return members, false, nil
	}
	if len(fields) == 0 {
		return append(members[:at:at], members[at+1:]...), true, nil
	}
	encoded := encodeMembers(fields, "")
	if !found {
		return append(members, member{key: "env", value: encoded}), true, nil
	}
	members[at].value = encoded
	return members, true, nil
}

func readAgySurvey(path string) (string, string, error) {
	raw, err := surveyFile(path, "Antigravity settings").readRaw()
	if err != nil {
		return "", "", err
	}
	if raw == nil {
		return SurveyOptOutNeeded, "", nil
	}
	members, ok := decodeMembers(raw)
	if !ok {
		return "", "", errors.New("settings.json is not a plain JSON object")
	}
	value, _, found := memberValue(members, agySurveyKey)
	if !found {
		return SurveyOptOutNeeded, "", nil
	}
	if bytes.Equal(bytes.TrimSpace(value), []byte("false")) {
		return SurveyOptOutSet, "", nil
	}
	return SurveyOptOutNeeded, "", nil
}

func writeAgySurvey(path string, disable bool) (bool, error) {
	file := surveyFile(path, "Antigravity settings")
	raw, err := file.readRaw()
	if err != nil {
		return false, err
	}
	data := raw
	if raw == nil {
		data = []byte("{}\n")
	}
	members, ok := decodeMembers(data)
	if !ok {
		return false, errors.New("settings.json is not a plain JSON object")
	}
	value, at, found := memberValue(members, agySurveyKey)
	if found {
		isFalse := bytes.Equal(bytes.TrimSpace(value), []byte("false"))
		if !disable {
			if !isFalse {
				return false, nil
			}
			members = append(members[:at:at], members[at+1:]...)
		} else if !isFalse {
			members[at].value = json.RawMessage("false")
		} else {
			return false, nil
		}
	} else if !disable {
		return false, nil
	} else {
		members = append(members, member{key: agySurveyKey, value: json.RawMessage("false")})
	}
	if raw == nil {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return false, err
		}
	}
	return true, file.writeRaw(raw, append(encodeMembers(members, ""), '\n'))
}

func grokSurveyUnusual(path string) error {
	return SettingsError{"settings_unusual", "the Grok configuration does not keep features.feedback in a plain [features] table that Koinon can edit; not changed", path}
}

func readGrokSurvey(path string) (string, string, error) {
	raw, err := surveyFile(path, "Grok configuration").readRaw()
	if err != nil {
		return "", "", err
	}
	if raw == nil {
		return SurveyOptOutNeeded, "", nil
	}
	value, err := decodeTOML(raw)
	if err != nil {
		return "", "", SettingsError{"settings_invalid", "the Grok configuration is not valid TOML; not changed", path}
	}
	rawTable, present := value["features"]
	if !present {
		return SurveyOptOutNeeded, "", nil
	}
	table, ok := rawTable.(map[string]any)
	if !ok {
		return "", "", grokSurveyUnusual(path)
	}
	v, set := table[grokSurveyKey]
	if set {
		if on, ok := v.(bool); ok && !on {
			return SurveyOptOutSet, "", nil
		}
	}
	// If [features] exists in decoded TOML without a plain [features] header (inline table,
	// dotted key, subtable-only, or duplicate header), report settings_unusual on read so
	// install --plan emits an advisory note rather than a step setup cannot complete.
	if _, _, start, _, ok := featuresLines(string(raw)); !ok || start < 0 {
		return "", "", grokSurveyUnusual(path)
	}
	return SurveyOptOutNeeded, "", nil
}

func writeGrokSurvey(path string, disable bool) (bool, error) {
	file := surveyFile(path, "Grok configuration")
	raw, err := file.readRaw()
	if err != nil {
		return false, err
	}
	before := map[string]any{}
	if raw != nil {
		before, err = decodeTOML(raw)
		if err != nil {
			return false, SettingsError{"settings_invalid", "the Grok configuration is not valid TOML; not changed", path}
		}
	}
	hasTable := false
	var currentVal any
	hasKey := false
	if rawTable, present := before["features"]; present {
		table, ok := rawTable.(map[string]any)
		if !ok {
			return false, grokSurveyUnusual(path)
		}
		hasTable = true
		currentVal, hasKey = table[grokSurveyKey]
	}
	if disable {
		if b, ok := currentVal.(bool); hasKey && ok && !b {
			return false, nil
		}
	} else {
		if !hasKey {
			return false, nil
		}
		if b, ok := currentVal.(bool); !ok || b {
			return false, nil
		}
	}
	next := editGrokFeatureTOML(string(raw), hasTable, disable)
	if next == nil {
		return false, grokSurveyUnusual(path)
	}
	after, err := decodeTOML(next)
	if err != nil {
		return false, grokSurveyUnusual(path)
	}
	want, err := expectedGrokFeature(raw, disable)
	if err != nil {
		return false, grokSurveyUnusual(path)
	}
	if !disable {
		for _, v := range []map[string]any{after, want} {
			if f, ok := v["features"].(map[string]any); ok && len(f) == 0 {
				delete(v, "features")
			}
		}
	}
	if !tomlEqual(after, want) {
		return false, grokSurveyUnusual(path)
	}
	if raw == nil {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return false, err
		}
	}
	return true, file.writeRaw(raw, next)
}

func featuresLines(text string) (lines []string, kinds []tomlLine, start, end int, ok bool) {
	lines = strings.SplitAfter(text, "\n")
	kinds = tomlLines(text)
	start, end = -1, len(lines)
	for i, k := range kinds {
		if k.header == "" {
			continue
		}
		if start >= 0 && end == len(lines) {
			end = i
		}
		if k.header == "features" {
			if start >= 0 {
				return nil, nil, 0, 0, false
			}
			start = i
		}
	}
	return lines, kinds, start, end, true
}

func editGrokFeatureTOML(text string, hasTable, disable bool) []byte {
	lines, kinds, start, end, ok := featuresLines(text)
	if !ok {
		return nil
	}
	if start < 0 {
		if hasTable || !disable {
			return nil
		}
		var add strings.Builder
		if text != "" && !strings.HasSuffix(text, "\n") {
			add.WriteByte('\n')
		}
		if text != "" {
			add.WriteByte('\n')
		}
		add.WriteString("[features]\nfeedback = false\n")
		return []byte(text + add.String())
	}
	var out []string
	out = append(out, lines[:start+1]...)
	at := len(out)
	placed := false
	rest := false
	for i := start + 1; i < end; i++ {
		k := kinds[i]
		if k.key == grokSurveyKey {
			if disable && !placed {
				line, ok := setValue(lines[i], json.RawMessage("false"), "")
				if !ok {
					return nil
				}
				out = append(out, line)
				placed = true
				at = len(out)
			}
			continue
		}
		trimmed := strings.TrimSpace(lines[i])
		if k.key != "" || strings.HasPrefix(trimmed, "#") {
			rest = true
		}
		out = append(out, lines[i])
		if trimmed != "" {
			at = len(out)
		}
	}
	if disable && !placed {
		if at > len(out) {
			at = len(out)
		}
		if !strings.HasSuffix(out[at-1], "\n") {
			out[at-1] += "\n"
		}
		out = append(out[:at], append([]string{"feedback = false\n"}, out[at:]...)...)
	}
	out = append(out, lines[end:]...)
	if !disable && !rest {
		header := start
		out = append(out[:header], out[header+1:]...)
		if header > 0 && strings.TrimSpace(out[header-1]) == "" {
			out = append(out[:header-1], out[header:]...)
		}
	}
	return []byte(strings.Join(out, ""))
}

func expectedGrokFeature(raw []byte, disable bool) (map[string]any, error) {
	value := map[string]any{}
	if raw != nil {
		var err error
		value, err = decodeTOML(raw)
		if err != nil {
			return nil, err
		}
	}
	table, _ := value["features"].(map[string]any)
	if table == nil {
		table = map[string]any{}
	}
	if disable {
		table[grokSurveyKey] = false
		value["features"] = table
	} else {
		delete(table, grokSurveyKey)
		if len(table) == 0 {
			delete(value, "features")
		} else {
			value["features"] = table
		}
	}
	return value, nil
}

func memberValue(members []member, key string) (json.RawMessage, int, bool) {
	for i, m := range members {
		if m.key == key {
			return m.value, i, true
		}
	}
	return nil, 0, false
}

// setStringMember sets key to value when disable is true, or removes key when its value
// is value and disable is false. A different string or non-string is replaced on disable.
func setStringMember(members []member, key, value string, disable bool) ([]member, bool) {
	raw := json.RawMessage(strconvQuote(value))
	current, at, found := memberValue(members, key)
	if !found {
		if !disable {
			return members, false
		}
		return append(members, member{key: key, value: raw}), true
	}
	var text string
	if json.Unmarshal(current, &text) != nil || text != value {
		if !disable {
			return members, false
		}
		members[at].value = raw
		return members, true
	}
	if disable {
		return members, false
	}
	return append(members[:at:at], members[at+1:]...), true
}

func strconvQuote(value string) string {
	quoted, _ := json.Marshal(value)
	return string(quoted)
}
