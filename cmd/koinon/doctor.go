package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/platform"
	"github.com/rwcii/koinon/internal/setup"
)

// errDoctorNotOK is the non-zero exit when the report's ok field is false.
var errDoctorNotOK = errors.New("doctor reported a failure")

// doctorReport is the JSON output of `koinon doctor --json` (#911).
type doctorReport struct {
	OK                  bool                            `json:"ok"`
	DaemonRunning       bool                            `json:"daemon_running"`
	DaemonError         string                          `json:"daemon_error,omitempty"`
	ClaudeCLIVersion    string                          `json:"claude_cli_version,omitempty"`
	PreviousCLIVersion  string                          `json:"previous_cli_version,omitempty"`
	ClaudeUpdated       bool                            `json:"claude_updated,omitempty"`
	ClaudeCompactWindow setup.ClaudeCompactWindowResult `json:"claude_compact_window"`
	WindowShrinks       []core.WindowShrink             `json:"window_shrinks,omitempty"`
	Surveys             []setup.SurveyFinding           `json:"surveys,omitempty"`
	StatusLines         []setup.StatusLineFinding       `json:"status_lines,omitempty"`
}

type claudeVersionState struct {
	Version string `json:"version"`
}

// claudeVersionReader reads the installed `claude --version` output; tests replace it.
var claudeVersionReader = func(ctx context.Context) string {
	cli, err := exec.LookPath("claude")
	if err != nil {
		return ""
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, cli, "--version").CombinedOutput()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func doctorCommand(ctx context.Context, args []string, out io.Writer) error {
	root, err := platform.DefaultStateDir()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	state := flags.String("state-dir", root, "private Go state directory")
	address := addressFlag(flags)
	claudeConfig := flags.String("claude-config", "", "Claude Code configuration directory")
	asJSON := flags.Bool("json", false, "print the report as JSON")
	if err := flags.Parse(args); err != nil {
		return usageError{"invalid_request", err.Error()}
	}
	if flags.NArg() != 0 {
		return usageError{"invalid_request", "koinon doctor takes no positional arguments"}
	}
	if err := resolveAddress(flags); err != nil {
		return err
	}

	report := doctorReport{
		ClaudeCompactWindow: setup.InspectClaudeCompactWindow(*claudeConfig),
		Surveys:             setup.SurveyFindings(setup.Options{ClaudeConfig: *claudeConfig}),
		StatusLines:         setup.StatusLineFindings(*state, setup.Options{ClaudeConfig: *claudeConfig}),
	}

	// Track Claude Code CLI version updates across runs so an undisclosed effective-window
	// shrink after an update is flagged at once (#911). The state directory and the
	// version file use the private-file helpers, so a symlink is not followed.
	if v := strings.TrimSpace(claudeVersionReader(ctx)); v != "" {
		report.ClaudeCLIVersion = v
		if root, err := platform.PrivateDir(*state); err == nil {
			stateFile := filepath.Join(root, "claude-version.json")
			if prev, ok := readClaudeVersion(stateFile); ok && prev.Version != v {
				report.PreviousCLIVersion = prev.Version
				report.ClaudeUpdated = true
			}
			_ = writeClaudeVersion(stateFile, claudeVersionState{Version: v})
		}
	}

	secret, err := core.ClientSecret(*state, *address)
	if err != nil {
		report.DaemonError = err.Error()
	} else {
		raw, callErr := core.GetStatus(ctx, *address, secret)
		if callErr != nil {
			if errors.Is(callErr, core.ErrUnavailable) {
				report.DaemonError = "daemon unavailable"
			} else {
				report.DaemonError = callErr.Error()
			}
		} else {
			report.DaemonRunning = true
			var status struct {
				WindowShrinks []core.WindowShrink `json:"window_shrinks"`
			}
			if json.Unmarshal(raw, &status) == nil {
				report.WindowShrinks = status.WindowShrinks
			}
		}
	}
	report.OK = report.DaemonRunning && report.ClaudeCompactWindow.State != "error" && len(report.WindowShrinks) == 0 && len(report.StatusLines) == 0

	if *asJSON {
		if err := printJSON(out, report); err != nil {
			return err
		}
		if !report.OK {
			return errDoctorNotOK
		}
		return nil
	}
	if report.DaemonRunning {
		fmt.Fprintln(out, "Daemon: running")
	} else {
		fmt.Fprintf(out, "Daemon: not reachable (%s)\n", report.DaemonError)
	}
	if report.ClaudeCLIVersion != "" {
		if report.ClaudeUpdated {
			fmt.Fprintf(out, "Claude CLI: %s (updated from %s)\n", report.ClaudeCLIVersion, report.PreviousCLIVersion)
		} else {
			fmt.Fprintf(out, "Claude CLI: %s\n", report.ClaudeCLIVersion)
		}
	}
	for _, survey := range report.Surveys {
		label := survey.State
		switch survey.State {
		case setup.SurveyOptOutSet:
			label = "set"
		case setup.SurveyOptOutNeeded:
			label = "not set"
		case setup.SurveyNoOptOut:
			label = "not available"
		case setup.SurveyError:
			label = "error"
		}
		fmt.Fprintf(out, "Feedback survey opt-out: %s %s", survey.Family, label)
		if survey.Path != "" {
			fmt.Fprintf(out, " (%s)", survey.Path)
		}
		if survey.Detail != "" && survey.State != setup.SurveyOptOutSet && survey.State != setup.SurveyOptOutNeeded {
			fmt.Fprintf(out, " - %s", survey.Detail)
		}
		fmt.Fprintln(out)
	}
	for _, finding := range report.StatusLines {
		fmt.Fprintf(out, "Status line: %s %s (%s) - %s\n", finding.Family, finding.Code, finding.Path, finding.Step)
	}
	fmt.Fprintf(out, "Claude autoCompactWindow (%s): %s", report.ClaudeCompactWindow.Path, report.ClaudeCompactWindow.State)
	if report.ClaudeCompactWindow.Current != nil {
		fmt.Fprintf(out, " (%d)", *report.ClaudeCompactWindow.Current)
	}
	fmt.Fprintln(out)
	if len(report.WindowShrinks) == 0 {
		fmt.Fprintln(out, "Effective context window: no shrink detected")
		if !report.OK {
			return errDoctorNotOK
		}
		return nil
	}
	for _, sh := range report.WindowShrinks {
		model := sh.Model
		if model == "" {
			model = sh.Family
		}
		updateNote := ""
		if sh.ChangedAfterUpdate {
			if sh.PreviousCLIVersion != "" && sh.CLIVersion != "" {
				updateNote = fmt.Sprintf(" [changed after Claude Code update %s -> %s, was ~%d tokens]", sh.PreviousCLIVersion, sh.CLIVersion, sh.PreviousEffectiveTokens)
			} else {
				updateNote = " [changed after Claude Code update]"
			}
		}
		fmt.Fprintf(out, "Effective context window shrink: %s (%s) ~%d effective tokens vs %d reported (%.1f%% at %d tokens)%s\n",
			sh.Family, model, sh.EffectiveTokens, sh.ReportedTokens, sh.UsedPercent, sh.OccupiedTokens, updateNote)
	}
	if report.ClaudeCompactWindow.State == "absent" {
		fmt.Fprintf(out, "Action: run `koinon install` to optionally set \"autoCompactWindow\": %d in %s (larger requests, more cost, and higher latency per turn).\n",
			setup.ClaudeAutoCompactWindow, report.ClaudeCompactWindow.Path)
	}
	if !report.OK {
		return errDoctorNotOK
	}
	return nil
}

func readClaudeVersion(path string) (claudeVersionState, bool) {
	f, err := platform.OpenPrivate(path, os.O_RDONLY)
	if err != nil {
		return claudeVersionState{}, false
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return claudeVersionState{}, false
	}
	var prev claudeVersionState
	if json.Unmarshal(raw, &prev) != nil || prev.Version == "" {
		return claudeVersionState{}, false
	}
	return prev, true
}

func writeClaudeVersion(path string, v claudeVersionState) error {
	encoded, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := platform.OpenPrivate(path, os.O_RDWR)
	if errors.Is(err, os.ErrNotExist) {
		f, err = platform.OpenPrivate(path, os.O_RDWR|os.O_CREATE|os.O_EXCL)
	}
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.Write(encoded); err != nil {
		return err
	}
	return f.Sync()
}
