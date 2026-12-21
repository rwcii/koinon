package setup

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/rwcii/koinon/internal/core"
)

// StatusLineFinding reports a configured status line that doctor could not verify.
type StatusLineFinding struct {
	Family string `json:"family"`
	Code   string `json:"code"`
	Path   string `json:"path"`
	Step   string `json:"step"`
}

// StatusLineFindings compares saved status-line wrappers with the live settings without writing.
func StatusLineFindings(state string, o Options) []StatusLineFinding {
	var findings []StatusLineFinding
	agy := agyStatusLine("", agySettingsFile(o))
	agy.state = state
	for _, item := range []struct {
		family string
		line   statusLine
	}{
		{"claude", statusLine{state: state, settings: claudeSettingsPath(o.ClaudeConfig)}},
		{"agy", agy},
		{"grok", newGrokStatusFile("", state, grokConfigFile(o)).statusLine},
	} {
		if finding, ok := item.line.doctorFinding(item.family); ok {
			findings = append(findings, finding)
		}
	}
	return findings
}

func (l statusLine) doctorFinding(family string) (StatusLineFinding, bool) {
	record, recordErr := l.load()
	if recordErr == nil && !active(record) {
		return StatusLineFinding{}, false
	}
	if record.SettingsFile != "" {
		l.settings = record.SettingsFile
	}
	recordPath := filepath.Join(l.state, l.recordName())
	finding := StatusLineFinding{Family: family, Path: l.settings, Code: "statusline_unverified"}
	var entry json.RawMessage
	var matches, original, present bool
	var err error
	if family == "grok" {
		var config grokConfig
		config, err = (grokStatusFile{l}).read()
		entry, present = config.entry, config.raw != nil
		compare := entry
		if grokLegacy(record) {
			compare = withField(entry, grokRefreshKey, nil)
		}
		matches = grokEqual(compare, record.Wrapper)
		original = grokEqual(compare, record.Original)
	} else {
		var raw []byte
		var fields []field
		raw, fields, err = l.read()
		entry, present = lookup(fields, "statusLine"), raw != nil
		matches = l.sameWrapper(entry, record.Wrapper)
		original = equal(entry, record.Original)
	}
	switch {
	case err == nil && !present:
		return StatusLineFinding{}, false
	case recordErr != nil:
		finding.Step = fmt.Sprintf("restore %q from a working Koinon status-line backup, then rerun koinon doctor", recordPath)
	case err != nil:
		finding.Step = fmt.Sprintf("make %q a readable, valid regular settings file owned by this user, then rerun koinon doctor", l.settings)
	case !l.isWrapper(record.Wrapper):
		finding.Step = fmt.Sprintf("restore %q from a working Koinon status-line backup, then rerun koinon doctor", recordPath)
	case family == "agy" && !core.AgyStatusLineMatches(record.Wrapper, record.Wrapper):
		finding.Code = "statusline_changed"
		finding.Step = fmt.Sprintf("restore the wrapper from %q if edited, run koinon setup agy --remove-status-line, set the restored statusLine.enabled to true, then run koinon setup agy using the same state directory and settings", recordPath)
	case entry == nil || string(entry) == "null" || emptyEntry(entry) || (record.State == "pending" && original):
		finding.Step = fmt.Sprintf("run koinon setup %s using the same state directory and settings", family)
	case !matches:
		finding.Code = "statusline_changed"
		finding.Step = fmt.Sprintf("restore the status-line wrapper from %q in %q, then run koinon setup %s using the same state directory and settings", recordPath, l.settings, family)
	case record.State == "pending":
		finding.Step = fmt.Sprintf("run koinon setup %s using the same state directory and settings", family)
	default:
		return StatusLineFinding{}, false
	}
	return finding, true
}
