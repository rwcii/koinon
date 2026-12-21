package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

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
	raw, err := readStatusLineSettings(l.settings)
	if errors.Is(err, os.ErrNotExist) {
		return StatusLineFinding{}, false
	}
	if recordErr != nil || !l.isWrapper(record.Wrapper) {
		finding.Step = fmt.Sprintf("restore %q from a working Koinon status-line backup, then rerun koinon doctor", recordPath)
		return finding, true
	}
	if err != nil {
		finding.Step = fmt.Sprintf("check that %q points to a readable regular settings file within the size limit, then rerun koinon doctor", l.settings)
		return finding, true
	}

	var entry json.RawMessage
	var matches, original bool
	if family == "grok" {
		config, err := (grokStatusFile{l}).parse(raw)
		if err != nil {
			var settingsErr SettingsError
			if errors.As(err, &settingsErr) && settingsErr.Code == "settings_unusual" {
				finding.Step = fmt.Sprintf("put the status-line settings in a plain [ui.status_line] table in %q with string type and command fields, then rerun koinon doctor", l.settings)
			} else {
				finding.Step = fmt.Sprintf("correct the TOML in %q, then rerun koinon doctor", l.settings)
			}
			return finding, true
		}
		entry = config.entry
		compare := entry
		if grokLegacy(record) {
			compare = withField(entry, grokRefreshKey, nil)
		}
		matches = grokEqual(compare, record.Wrapper)
		original = grokEqual(compare, record.Original)
	} else {
		fields, err := objectFields(raw)
		if err != nil {
			finding.Step = fmt.Sprintf("correct the JSON in %q, then rerun koinon doctor", l.settings)
			return finding, true
		}
		entry = lookup(fields, "statusLine")
		matches = l.sameWrapper(entry, record.Wrapper)
		original = equal(entry, record.Original)
	}
	setupStep := fmt.Sprintf("run koinon setup %s using the same state directory and settings", family)
	if info, err := os.Lstat(l.settings); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if record.State == "pending" {
			setupStep = fmt.Sprintf("finish the pending setup with koinon setup %s when the settings manager makes %q writable by setup", family, l.settings)
		} else {
			setupStep = fmt.Sprintf("restore the status-line wrapper from %q in the source that provides %q, then rerun koinon doctor", recordPath, l.settings)
		}
	}
	switch {
	case !l.isWrapper(entry) || (record.State == "pending" && original):
		finding.Step = setupStep
	case family == "agy" && !core.AgyStatusLineMatches(record.Wrapper, record.Wrapper):
		finding.Code = "statusline_changed"
		finding.Step = fmt.Sprintf("restore the wrapper from %q if edited, run koinon setup agy --remove-status-line, set the restored statusLine.enabled to true, then run koinon setup agy using the same state directory and settings", recordPath)
	case !matches:
		finding.Code = "statusline_changed"
		finding.Step = fmt.Sprintf("restore the status-line wrapper from %q in %q, then run koinon setup %s using the same state directory and settings", recordPath, l.settings, family)
	case record.State == "pending":
		finding.Step = setupStep
	default:
		return StatusLineFinding{}, false
	}
	return finding, true
}

// readStatusLineSettings reads a bounded regular file through the CLI's settings path.
func readStatusLineSettings(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > settingsMax {
		return nil, errors.New("settings file is not regular or exceeds the size limit")
	}
	data, err := io.ReadAll(io.LimitReader(f, settingsMax+1))
	if err == nil && len(data) > settingsMax {
		return nil, errors.New("settings file exceeds the size limit")
	}
	return data, err
}
