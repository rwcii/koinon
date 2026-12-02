// Package scripts embeds the scripts that the catalog ships to adopting projects.
package scripts

import (
	_ "embed"
	"strings"
)

// PreflightRunner is scripts/preflight-run.sh, the catalog item setup.preflight-runner (#814).
//
//go:embed preflight-run.sh
var PreflightRunner []byte

//go:embed preflight-report-check.sh
var preflightReportCheck string

// PreflightReportCheck returns the catalog checker with its shared credential data inlined.
func PreflightReportCheck() []byte {
	const readTable = `cat "$(dirname "$0")/preflight-credential-formats.tsv"`
	const delimiter = "KOINON_PREFLIGHT_CREDENTIAL_FORMATS"
	inline := "cat <<'" + delimiter + "'\n" + PreflightCredentialFormats + delimiter
	return []byte(strings.Replace(preflightReportCheck, readTable, inline, 1))
}

// PairQualityReporter is the standalone reporter distributed by setup.pair-quality-reporter (#858).
//
//go:embed pair-quality.sh
var PairQualityReporter []byte

// PreflightCredentialFormats lists the named POSIX ERE and Go-compatible patterns
// used in decision text and public preflight reports (#802).
//
//go:embed preflight-credential-formats.tsv
var PreflightCredentialFormats string
