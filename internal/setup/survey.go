package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/rwcii/koinon/internal/platform"
)

const (
	claudeSurveyEnv = "CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY"
	agySurveyKey    = "showFeedbackSurvey"

	SurveyOptOutSet    = "opt_out_set"
	SurveyOptOutNeeded = "opt_out_needed"
	SurveyNoOptOut     = "no_opt_out"
	SurveyError        = "error"
)

// SurveyFinding is one family's survey opt-out state.
type SurveyFinding struct {
	Family string `json:"family"`
	State  string `json:"state"`
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type surveyEntry struct {
	SettingsFile string          `json:"settings_file"`
	HadKey       bool            `json:"had_key,omitempty"`
	Original     json.RawMessage `json:"original,omitempty"`
	CreatedEnv   bool            `json:"created_env,omitempty"`
}

type surveyRecord struct {
	Family  string        `json:"family"`
	Entries []surveyEntry `json:"entries,omitempty"`
}

var surveyOptOutFamilies = map[string]bool{"claude": true, "agy": true}

// SurveyFindings reports every supported family without changing files.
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
		finding.Detail = "no dedicated session-survey opt-out; [features] feedback gates manual /feedback and send_feedback"
		return finding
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

func readSurvey(o Options) (string, string, error) {
	return readSurveyPath(o.Family, surveyPath(o))
}

func readSurveyPath(family, path string) (string, string, error) {
	switch family {
	case "claude":
		return readClaudeSurvey(path)
	case "agy":
		return readAgySurvey(path)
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
		return surveyRecord{Family: family}, nil
	}
	f, err := platform.OpenPrivate(path, os.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return surveyRecord{Family: family}, nil
	}
	if err != nil {
		return surveyRecord{}, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 4*settingsMax+1))
	if err != nil {
		return surveyRecord{}, err
	}
	if len(raw) > 4*settingsMax {
		return surveyRecord{}, errors.New("ownership record exceeds size limit")
	}
	var rec surveyRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return surveyRecord{}, err
	}
	if rec.Family != family {
		return surveyRecord{}, fmt.Errorf("record family %q does not match %q", rec.Family, family)
	}
	for _, entry := range rec.Entries {
		if !filepath.IsAbs(entry.SettingsFile) {
			return surveyRecord{}, fmt.Errorf("record settings path %q is not absolute", entry.SettingsFile)
		}
	}
	return rec, nil
}

func saveSurveyRecord(stateDir, family string, rec surveyRecord) error {
	if stateDir == "" {
		return nil
	}
	root, err := platform.PrivateDir(stateDir)
	if err != nil {
		return err
	}
	if len(rec.Entries) == 0 {
		err := os.Remove(surveyRecordPath(root, family))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	rec.Family = family
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if len(data) > 4*settingsMax {
		return errors.New("ownership record exceeds size limit")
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

func upsertSurveyEntry(rec surveyRecord, entry surveyEntry) surveyRecord {
	out := surveyRecord{Family: rec.Family, Entries: make([]surveyEntry, 0, len(rec.Entries)+1)}
	replaced := false
	for _, existing := range rec.Entries {
		if existing.SettingsFile == entry.SettingsFile {
			out.Entries = append(out.Entries, entry)
			replaced = true
			continue
		}
		out.Entries = append(out.Entries, existing)
	}
	if !replaced {
		out.Entries = append(out.Entries, entry)
	}
	return out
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

func applySurvey(o Options, report *Report) {
	if !surveyOptOutFamilies[o.Family] {
		return
	}
	path := surveyPath(o)
	if o.Family == "agy" {
		if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
			return
		}
	}
	changed, err := applySurveyPath(o.StateDir, o.Family, path)
	label := surveyLabelPath(o.Family, path)
	if err != nil {
		appendNote(report, fmt.Sprintf("%s could not be confirmed: %v", label, err))
		return
	}
	if changed {
		report.Changed = append(report.Changed, label)
		return
	}
	report.Unchanged = append(report.Unchanged, label+" (already set)")
}

func applySurveyPath(stateDir, family, path string) (bool, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false, err
	}
	plan, err := planSurveyWrite(family, absPath)
	if err != nil || !plan.changed {
		return false, err
	}
	return commitSurveyPlan(stateDir, family, plan)
}

func commitSurveyPlan(stateDir, family string, plan surveyWritePlan) (bool, error) {
	var prev surveyRecord
	if stateDir != "" {
		var err error
		prev, err = loadSurveyRecord(stateDir, family)
		if err != nil {
			return false, fmt.Errorf("ownership record: %w", err)
		}
		next := upsertSurveyEntry(prev, plan.entry)
		if err := saveSurveyRecord(stateDir, family, next); err != nil {
			return false, fmt.Errorf("ownership record: %w", err)
		}
	}
	replaced, err := plan.commit()
	if err != nil {
		if stateDir != "" && !replaced {
			_ = saveSurveyRecord(stateDir, family, prev)
		}
		return false, err
	}
	return true, nil
}

func removeSurvey(o Options, report *Report) {
	if !surveyOptOutFamilies[o.Family] {
		return
	}
	defaultPath := surveyPath(o)
	rec, err := loadSurveyRecord(o.StateDir, o.Family)
	if err != nil {
		appendNote(report, fmt.Sprintf("%s ownership record unreadable: %v", surveyLabelPath(o.Family, defaultPath), err))
		return
	}
	if len(rec.Entries) == 0 {
		report.Unchanged = append(report.Unchanged, surveyLabelPath(o.Family, defaultPath)+" (absent, or not written by setup)")
		return
	}
	var remaining []surveyEntry
	for _, entry := range rec.Entries {
		label := surveyLabelPath(o.Family, entry.SettingsFile)
		changed, err := restoreSurveyEntry(o.Family, entry)
		if err != nil {
			appendNote(report, fmt.Sprintf("%s could not be removed: %v", label, err))
			remaining = append(remaining, entry)
			continue
		}
		if changed {
			report.Changed = append(report.Changed, label)
		} else {
			report.Unchanged = append(report.Unchanged, label+" (absent, or not the value setup wrote)")
		}
	}
	rec.Entries = remaining
	if err := saveSurveyRecord(o.StateDir, o.Family, rec); err != nil {
		appendNote(report, fmt.Sprintf("%s ownership record update failed: %v", surveyLabelPath(o.Family, defaultPath), err))
	}
}

// CompleteSurveyOptOut sets the feedback survey opt-out for a configured family.
func CompleteSurveyOptOut(ctx context.Context, o Options) (Report, bool, error) {
	report := Report{OK: true, Family: o.Family, Changed: []string{}, Unchanged: []string{}}
	if !surveyOptOutFamilies[o.Family] || !filepath.IsAbs(o.Binary) || o.StateDir == "" {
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
	changed, err := applySurveyPath(o.StateDir, o.Family, path)
	report.CLI = cli
	if err != nil {
		return report, true, errors.Join(errors.New("feedback survey opt-out not completed"), err)
	}
	if !changed {
		return report, false, nil
	}
	report.Changed = append(report.Changed, surveyLabelPath(o.Family, path))
	appendNote(&report, "The feedback survey opt-out was not set for this family, so install set it; any previous value was saved for uninstall to restore.")
	return report, true, nil
}

func surveyLabelPath(family, path string) string {
	switch family {
	case "claude":
		return "Claude feedback survey opt-out in " + path
	default:
		return "agy feedback survey opt-out in " + path
	}
}

func surveyFile(path, label string) statusLine {
	return statusLine{settings: path, label: label}
}

type surveyWritePlan struct {
	changed bool
	entry   surveyEntry
	commit  func() (bool, error)
}

func planSurveyWrite(family, path string) (surveyWritePlan, error) {
	switch family {
	case "claude":
		return planClaudeSurveyWrite(path)
	case "agy":
		return planAgySurveyWrite(path)
	default:
		return surveyWritePlan{}, nil
	}
}

func restoreSurveyEntry(family string, entry surveyEntry) (bool, error) {
	switch family {
	case "claude":
		return restoreClaudeSurvey(entry)
	case "agy":
		return restoreAgySurvey(entry)
	default:
		return false, nil
	}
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

func planClaudeSurveyWrite(path string) (surveyWritePlan, error) {
	file := surveyFile(path, "Claude settings")
	raw, err := file.readRaw()
	if err != nil {
		return surveyWritePlan{}, err
	}
	data := raw
	if raw == nil {
		data = []byte("{}\n")
	}
	members, ok := decodeMembers(data)
	if !ok {
		return surveyWritePlan{}, errors.New("settings.json is not a plain JSON object")
	}
	env, at, envFound := memberValue(members, "env")
	var fields []member
	if envFound {
		if fields, ok = decodeMembers(env); !ok {
			return surveyWritePlan{}, errors.New("settings.json env is not a JSON object")
		}
	}
	current, keyAt, keyFound := memberValue(fields, claudeSurveyEnv)
	if keyFound {
		var text string
		if json.Unmarshal(current, &text) == nil && text == "1" {
			return surveyWritePlan{}, nil
		}
	}
	entry := surveyEntry{
		SettingsFile: path,
		HadKey:       keyFound,
		CreatedEnv:   !envFound,
	}
	if keyFound {
		entry.Original = append(json.RawMessage(nil), bytes.TrimSpace(current)...)
		fields[keyAt].value = json.RawMessage(`"1"`)
	} else {
		fields = append(fields, member{key: claudeSurveyEnv, value: json.RawMessage(`"1"`)})
	}
	encoded := encodeMembers(fields, "")
	if !envFound {
		members = append(members, member{key: "env", value: encoded})
	} else {
		members[at].value = encoded
	}
	body := append(encodeMembers(members, ""), '\n')
	return surveyWritePlan{
		changed: true,
		entry:   entry,
		commit: func() (bool, error) {
			if raw == nil {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					return false, err
				}
			}
			return file.writeRawReplaced(raw, body)
		},
	}, nil
}

func restoreClaudeSurvey(entry surveyEntry) (bool, error) {
	file := surveyFile(entry.SettingsFile, "Claude settings")
	raw, err := file.readRaw()
	if err != nil || raw == nil {
		return false, err
	}
	members, ok := decodeMembers(raw)
	if !ok {
		return false, errors.New("settings.json is not a plain JSON object")
	}
	env, at, envFound := memberValue(members, "env")
	if !envFound {
		return false, nil
	}
	fields, ok := decodeMembers(env)
	if !ok {
		return false, errors.New("settings.json env is not a JSON object")
	}
	current, keyAt, keyFound := memberValue(fields, claudeSurveyEnv)
	if !keyFound {
		return false, nil
	}
	var text string
	if json.Unmarshal(current, &text) != nil || text != "1" {
		return false, nil
	}
	if entry.HadKey && len(entry.Original) > 0 {
		fields[keyAt].value = entry.Original
		members[at].value = encodeMembers(fields, "")
	} else {
		fields = append(fields[:keyAt:keyAt], fields[keyAt+1:]...)
		if len(fields) == 0 && entry.CreatedEnv {
			members = append(members[:at:at], members[at+1:]...)
		} else {
			members[at].value = encodeMembers(fields, "")
		}
	}
	body := append(encodeMembers(members, ""), '\n')
	return true, file.writeRaw(raw, body)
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

func planAgySurveyWrite(path string) (surveyWritePlan, error) {
	file := surveyFile(path, "Antigravity settings")
	raw, err := file.readRaw()
	if err != nil {
		return surveyWritePlan{}, err
	}
	data := raw
	if raw == nil {
		data = []byte("{}\n")
	}
	members, ok := decodeMembers(data)
	if !ok {
		return surveyWritePlan{}, errors.New("settings.json is not a plain JSON object")
	}
	value, at, found := memberValue(members, agySurveyKey)
	if found && bytes.Equal(bytes.TrimSpace(value), []byte("false")) {
		return surveyWritePlan{}, nil
	}
	entry := surveyEntry{
		SettingsFile: path,
		HadKey:       found,
	}
	if found {
		entry.Original = append(json.RawMessage(nil), bytes.TrimSpace(value)...)
		members[at].value = json.RawMessage("false")
	} else {
		members = append(members, member{key: agySurveyKey, value: json.RawMessage("false")})
	}
	body := append(encodeMembers(members, ""), '\n')
	return surveyWritePlan{
		changed: true,
		entry:   entry,
		commit: func() (bool, error) {
			if raw == nil {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					return false, err
				}
			}
			return file.writeRawReplaced(raw, body)
		},
	}, nil
}

func restoreAgySurvey(entry surveyEntry) (bool, error) {
	file := surveyFile(entry.SettingsFile, "Antigravity settings")
	raw, err := file.readRaw()
	if err != nil || raw == nil {
		return false, err
	}
	members, ok := decodeMembers(raw)
	if !ok {
		return false, errors.New("settings.json is not a plain JSON object")
	}
	value, at, found := memberValue(members, agySurveyKey)
	if !found || !bytes.Equal(bytes.TrimSpace(value), []byte("false")) {
		return false, nil
	}
	if entry.HadKey && len(entry.Original) > 0 {
		members[at].value = entry.Original
	} else {
		members = append(members[:at:at], members[at+1:]...)
	}
	body := append(encodeMembers(members, ""), '\n')
	return true, file.writeRaw(raw, body)
}

func memberValue(members []member, key string) (json.RawMessage, int, bool) {
	for i := len(members) - 1; i >= 0; i-- {
		if members[i].key == key {
			return members[i].value, i, true
		}
	}
	return nil, 0, false
}
