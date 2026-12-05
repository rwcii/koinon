package library

import (
	"fmt"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// FactValues validates inert sidecar text against the canonical declaration. It does not
// read paths, expand commands or execute content. File/target inspection belongs to adoption.
type FactValues struct {
	Sources []string
	Fields  map[string]string
}

// FactParseError carries a fixed reason code for a rejected facts file (#818).
// Message stays free of file contents and paths from the file.
type FactParseError struct {
	Code    string
	Message string
}

func (e FactParseError) Error() string {
	return e.Message
}

// retiredFacts are the headings that a skill no longer declares but that a facts file written
// for an earlier catalog can still hold. Such a heading stays valid, and its value is ignored.
// ship's Decision record chose a record mode for a record file, which Koinon no longer writes
// (#623). coordinate's Watch interval, Watch lines, and Check interval belonged to timed pane
// watches before push monitors replaced them (#892).
var retiredFacts = map[string][]string{
	"ship":       {"Decision record"},
	"coordinate": {"Watch interval", "Watch lines", "Check interval"},
}

func ParseFactValues(data []byte, name string, schema *Facts) (FactValues, error) {
	switch {
	case schema == nil:
		return FactValues{}, FactParseError{Code: "invalid_facts_schema", Message: "missing facts schema"}
	case len(data) == 0:
		return FactValues{}, FactParseError{Code: "empty_facts", Message: "empty fact file"}
	case len(data) > MaxItemBytes:
		return FactValues{}, FactParseError{Code: "facts_too_large", Message: "oversized fact file"}
	case !utf8.Valid(data):
		return FactValues{}, FactParseError{Code: "invalid_utf8", Message: "fact file is not valid UTF-8"}
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return FactValues{}, FactParseError{Code: "control_characters", Message: "fact data contains controls"}
	}
	headings := map[string]string{}
	heading := ""
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "## ") {
			heading = strings.TrimPrefix(line, "## ")
			if _, exists := headings[heading]; exists {
				return FactValues{}, FactParseError{Code: "duplicate_heading", Message: "duplicate fact heading"}
			}
			headings[heading] = ""
			continue
		}
		if heading == "" {
			if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "# ") {
				return FactValues{}, FactParseError{Code: "unexpected_preamble", Message: "unexpected fact preamble"}
			}
			continue
		}
		headings[heading] += line + "\n"
	}
	for k, v := range headings {
		headings[k] = strings.TrimSpace(v)
	}
	if headings["Version"] != "1" {
		return FactValues{}, FactParseError{Code: "invalid_version", Message: "facts require Version 1"}
	}
	if headings["Skill"] != name {
		return FactValues{}, FactParseError{Code: "skill_mismatch", Message: "facts Skill must match the item name"}
	}
	if headings["Sources"] == "" {
		return FactValues{}, FactParseError{Code: "missing_sources", Message: "facts require Sources"}
	}
	values := FactValues{Fields: map[string]string{}, Sources: []string{}}
	for _, line := range strings.Split(headings["Sources"], "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		ref := strings.TrimPrefix(line, "- ")
		if ref == line || ref == "" || strings.ContainsAny(ref, "\\:#`") || path.IsAbs(ref) || path.Clean(ref) != ref || ref == "." || strings.HasPrefix(ref, "../") {
			return FactValues{}, FactParseError{Code: "invalid_source_path", Message: "source must be a repository-relative evidence path"}
		}
		values.Sources = append(values.Sources, ref)
	}
	delete(headings, "Version")
	delete(headings, "Skill")
	delete(headings, "Sources")
	for _, field := range schema.Fields {
		value, present := headings[field.Heading]
		if present && value == "" || !present && field.Required {
			return FactValues{}, FactParseError{Code: "missing_fact", Message: fmt.Sprintf("missing fact: %s", field.Heading)}
		}
		if !present {
			if field.Default != nil {
				value = *field.Default
			}
		}
		values.Fields[field.Heading] = value
		delete(headings, field.Heading)
	}
	for _, heading := range retiredFacts[name] {
		delete(headings, heading)
	}
	if len(headings) != 0 {
		return FactValues{}, FactParseError{Code: "undeclared_heading", Message: "undeclared fact heading"}
	}
	return values, nil
}
