package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Official interactive survey opt-outs (#1011). A family with no published opt-out is
// left unchanged. Claude's env value and Antigravity's showFeedbackSurvey come from
// those products' settings docs. Grok's [features] feedback key is the durable form of
// GROK_FEEDBACK_ENABLED in the Grok CLI.

const (
	claudeSurveyEnv = "CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY"
	agySurveyKey    = "showFeedbackSurvey"
	grokSurveyKey   = "feedback"
)

// SurveyFinding is one family's survey opt-out, read without a change.
type SurveyFinding struct {
	Family string `json:"family"`
	State  string `json:"state"` // disabled, needed, unsupported, error
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail,omitempty"`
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
	finding := SurveyFinding{Family: o.Family, State: "unsupported"}
	switch o.Family {
	case "claude":
		finding.Path = claudeSettingsPath(o.ClaudeConfig)
		finding.Detail = claudeSurveyEnv + "=1 in settings.json env"
	case "agy":
		finding.Path = agySettingsFile(o)
		finding.Detail = agySurveyKey + "=false in settings.json"
	case "grok":
		finding.Path = grokConfigFile(o)
		finding.Detail = "[features] " + grokSurveyKey + " = false in config.toml"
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
		finding.State = "error"
		finding.Detail = err.Error()
		return finding
	}
	finding.State = state
	if detail != "" {
		finding.Detail = detail
	}
	return finding
}

// readSurvey reports disabled or needed. An unsupported family is not passed here.
func readSurvey(o Options) (string, string, error) {
	switch o.Family {
	case "claude":
		return readClaudeSurvey(claudeSettingsPath(o.ClaudeConfig))
	case "agy":
		return readAgySurvey(agySettingsFile(o))
	case "grok":
		return readGrokSurvey(grokConfigFile(o))
	default:
		return "unsupported", "", nil
	}
}

func applySurvey(o Options, report *Report) error {
	switch o.Family {
	case "claude", "agy", "grok":
	default:
		return nil
	}
	changed, err := writeSurvey(o, true)
	return surveyReport(o, report, changed, err, false)
}

func removeSurvey(o Options, report *Report) error {
	switch o.Family {
	case "claude", "agy", "grok":
	default:
		return nil
	}
	changed, err := writeSurvey(o, false)
	return surveyReport(o, report, changed, err, true)
}

func surveyReport(o Options, report *Report, changed bool, err error, remove bool) error {
	label := surveyLabel(o)
	if err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	if changed {
		report.Changed = append(report.Changed, label)
		return nil
	}
	note := " (already off)"
	if remove {
		note = " (absent, or not the value setup wrote)"
	}
	report.Unchanged = append(report.Unchanged, label+note)
	return nil
}

func surveyLabel(o Options) string {
	switch o.Family {
	case "claude":
		return "Claude feedback survey opt-out in " + claudeSettingsPath(o.ClaudeConfig)
	case "agy":
		return "agy feedback survey opt-out in " + agySettingsFile(o)
	default:
		return "Grok feedback survey opt-out in " + grokConfigFile(o)
	}
}

func writeSurvey(o Options, disable bool) (bool, error) {
	switch o.Family {
	case "claude":
		return writeClaudeSurvey(claudeSettingsPath(o.ClaudeConfig), disable)
	case "agy":
		return writeAgySurvey(agySettingsFile(o), disable)
	case "grok":
		return writeGrokSurvey(grokConfigFile(o), disable)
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
		return "needed", "", nil
	}
	members, ok := decodeMembers(raw)
	if !ok {
		return "", "", errors.New("settings.json is not a plain JSON object")
	}
	env, _, found := memberValue(members, "env")
	if !found {
		return "needed", "", nil
	}
	fields, ok := decodeMembers(env)
	if !ok {
		return "", "", errors.New("settings.json env is not a JSON object")
	}
	value, _, found := memberValue(fields, claudeSurveyEnv)
	if !found {
		return "needed", "", nil
	}
	var text string
	if json.Unmarshal(value, &text) != nil {
		return "", "", errors.New(claudeSurveyEnv + " is not a string")
	}
	if text == "1" {
		return "disabled", "", nil
	}
	return "needed", "", nil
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
		return "needed", "", nil
	}
	members, ok := decodeMembers(raw)
	if !ok {
		return "", "", errors.New("settings.json is not a plain JSON object")
	}
	value, _, found := memberValue(members, agySurveyKey)
	if !found {
		return "needed", "", nil
	}
	var on bool
	if json.Unmarshal(value, &on) != nil {
		return "", "", errors.New(agySurveyKey + " is not a boolean")
	}
	if !on {
		return "disabled", "", nil
	}
	return "needed", "", nil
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
		var on bool
		if json.Unmarshal(value, &on) != nil {
			return false, errors.New(agySurveyKey + " is not a boolean")
		}
		if !disable {
			if on {
				return false, nil
			}
			members = append(members[:at:at], members[at+1:]...)
		} else if on {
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

func readGrokSurvey(path string) (string, string, error) {
	raw, err := surveyFile(path, "Grok configuration").readRaw()
	if err != nil {
		return "", "", err
	}
	if raw == nil {
		return "needed", "", nil
	}
	_, value, found := grokFeature(string(raw))
	if !found {
		return "needed", "", nil
	}
	if strings.EqualFold(value, "false") {
		return "disabled", "", nil
	}
	return "needed", "", nil
}

func writeGrokSurvey(path string, disable bool) (bool, error) {
	file := surveyFile(path, "Grok configuration")
	raw, err := file.readRaw()
	if err != nil {
		return false, err
	}
	text := ""
	if raw != nil {
		text = string(raw)
	}
	next, changed := editGrokFeature(text, disable)
	if !changed {
		return false, nil
	}
	if raw == nil {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return false, err
		}
	}
	return true, file.writeRaw(raw, []byte(next))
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
// is value and disable is false. A different string is replaced on disable.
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

type grokLine struct {
	section string
	key     string
	value   string
	assign  bool
	header  bool
}

func grokFeature(text string) (int, string, bool) {
	if strings.TrimSpace(text) == "" {
		return 0, "", false
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	section := ""
	for i, line := range lines {
		parsed := parseGrokLine(line)
		if parsed.header {
			section = parsed.section
			continue
		}
		if section == "features" && parsed.assign && parsed.key == grokSurveyKey {
			return i, parsed.value, true
		}
	}
	return 0, "", false
}

func editGrokFeature(text string, disable bool) (string, bool) {
	if strings.TrimSpace(text) == "" && !disable {
		return text, false
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if text == "" {
		lines = nil
	}
	index, value, found := grokFeature(text)
	if found {
		if disable && strings.EqualFold(value, "false") {
			return ensureTrailingNewline(text), false
		}
		if !disable && !strings.EqualFold(value, "false") {
			return text, false
		}
		if disable {
			lines[index] = "feedback = false"
			return ensureTrailingNewline(strings.Join(lines, "\n")), true
		}
		lines = append(lines[:index], lines[index+1:]...)
		lines = dropEmptyFeatures(lines)
		if len(lines) == 0 {
			return "", true
		}
		return ensureTrailingNewline(strings.Join(lines, "\n")), true
	}
	if !disable {
		return text, false
	}
	if len(lines) == 0 {
		return "[features]\nfeedback = false\n", true
	}
	section := ""
	var out []string
	inserted := false
	for _, line := range lines {
		parsed := parseGrokLine(line)
		if parsed.header && section == "features" && !inserted {
			out = append(out, "feedback = false")
			inserted = true
		}
		if parsed.header {
			section = parsed.section
		}
		out = append(out, line)
	}
	if section == "features" && !inserted {
		out = append(out, "feedback = false")
		inserted = true
	}
	if !inserted {
		if out[len(out)-1] != "" {
			out = append(out, "")
		}
		out = append(out, "[features]", "feedback = false")
	}
	return ensureTrailingNewline(strings.Join(out, "\n")), true
}

// dropEmptyFeatures removes a [features] header that has no assignments left.
func dropEmptyFeatures(lines []string) []string {
	var out []string
	i := 0
	for i < len(lines) {
		parsed := parseGrokLine(lines[i])
		if !parsed.header || parsed.section != "features" {
			out = append(out, lines[i])
			i++
			continue
		}
		j := i + 1
		keys := 0
		for j < len(lines) {
			next := parseGrokLine(lines[j])
			if next.header {
				break
			}
			if next.assign {
				keys++
			}
			j++
		}
		if keys > 0 {
			out = append(out, lines[i:j]...)
		}
		i = j
	}
	return out
}

func ensureTrailingNewline(text string) string {
	if text == "" || strings.HasSuffix(text, "\n") {
		return text
	}
	return text + "\n"
}

func parseGrokLine(line string) grokLine {
	trim := strings.TrimSpace(line)
	if trim == "" || strings.HasPrefix(trim, "#") {
		return grokLine{}
	}
	if strings.HasPrefix(trim, "[") && strings.HasSuffix(trim, "]") {
		return grokLine{header: true, section: strings.TrimSpace(trim[1 : len(trim)-1])}
	}
	key, value, ok := strings.Cut(trim, "=")
	if !ok {
		return grokLine{}
	}
	return grokLine{assign: true, key: strings.TrimSpace(key), value: strings.TrimSpace(value)}
}
