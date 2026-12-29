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
		if _, err := os.Stat(filepath.Dir(finding.Path)); errors.Is(err, os.ErrNotExist) {
			finding.Path = ""
			finding.Detail = "Antigravity CLI settings directory is absent"
			return finding
		}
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
	switch o.Family {
	case "claude":
		return readClaudeSurvey(claudeSettingsPath(o.ClaudeConfig))
	case "agy":
		return readAgySurvey(agySettingsFile(o))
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
	changed, err := writeSurvey(o.Family, path)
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

// CompleteSurveyOptOut sets the feedback survey opt-out for a configured family.
func CompleteSurveyOptOut(ctx context.Context, o Options) (Report, bool, error) {
	report := Report{OK: true, Family: o.Family, Changed: []string{}, Unchanged: []string{}}
	if !surveyOptOutFamilies[o.Family] || !filepath.IsAbs(o.Binary) {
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
	changed, err := writeSurvey(o.Family, path)
	report.CLI = cli
	if err != nil {
		return report, true, errors.Join(errors.New("feedback survey opt-out not completed"), err)
	}
	if !changed {
		return report, false, nil
	}
	report.Changed = append(report.Changed, surveyLabelPath(o.Family, path))
	appendNote(&report, "The feedback survey opt-out was not set for this family, so install set it.")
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

func writeSurvey(family, path string) (bool, error) {
	switch family {
	case "claude":
		return writeClaudeSurvey(path)
	case "agy":
		return writeAgySurvey(path)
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

func writeClaudeSurvey(path string) (bool, error) {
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
	env, at, envFound := memberValue(members, "env")
	var fields []member
	if envFound {
		if fields, ok = decodeMembers(env); !ok {
			return false, errors.New("settings.json env is not a JSON object")
		}
	}
	current, keyAt, keyFound := memberValue(fields, claudeSurveyEnv)
	if keyFound {
		var text string
		if json.Unmarshal(current, &text) == nil && text == "1" {
			return false, nil
		}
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
	if raw == nil {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return false, err
		}
	}
	return true, file.writeRaw(raw, append(encodeMembers(members, ""), '\n'))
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

func writeAgySurvey(path string) (bool, error) {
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
	if found && bytes.Equal(bytes.TrimSpace(value), []byte("false")) {
		return false, nil
	}
	if found {
		members[at].value = json.RawMessage("false")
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

func memberValue(members []member, key string) (json.RawMessage, int, bool) {
	for i := len(members) - 1; i >= 0; i-- {
		if members[i].key == key {
			return members[i].value, i, true
		}
	}
	return nil, 0, false
}
