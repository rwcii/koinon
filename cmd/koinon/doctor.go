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
		OK:                  true,
		ClaudeCompactWindow: setup.InspectClaudeCompactWindow(*claudeConfig),
	}

	// Track Claude Code CLI version updates across runs so an undisclosed effective-window
	// shrink after an update is flagged at once (#911).
	if v := strings.TrimSpace(claudeVersionReader(ctx)); v != "" {
		report.ClaudeCLIVersion = v
		stateFile := filepath.Join(*state, "claude-version.json")
		if raw, err := os.ReadFile(stateFile); err == nil {
			var prev claudeVersionState
			if json.Unmarshal(raw, &prev) == nil && prev.Version != "" && prev.Version != v {
				report.PreviousCLIVersion = prev.Version
				report.ClaudeUpdated = true
			}
		}
		if encoded, err := json.Marshal(claudeVersionState{Version: v}); err == nil {
			_ = os.MkdirAll(*state, 0700)
			_ = os.WriteFile(stateFile, encoded, 0600)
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
				for i := range status.WindowShrinks {
					if report.ClaudeUpdated && status.WindowShrinks[i].Family == "claude" {
						status.WindowShrinks[i].ChangedAfterUpdate = true
						status.WindowShrinks[i].CLIVersion = report.ClaudeCLIVersion
					}
				}
				report.WindowShrinks = status.WindowShrinks
			}
		}
	}

	if *asJSON {
		return printJSON(out, report)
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
	fmt.Fprintf(out, "Claude autoCompactWindow (%s): %s", report.ClaudeCompactWindow.Path, report.ClaudeCompactWindow.State)
	if report.ClaudeCompactWindow.Current != nil {
		fmt.Fprintf(out, " (%d)", *report.ClaudeCompactWindow.Current)
	}
	fmt.Fprintln(out)
	if len(report.WindowShrinks) == 0 {
		fmt.Fprintln(out, "Effective context window: no shrink detected")
		return nil
	}
	for _, sh := range report.WindowShrinks {
		model := sh.Model
		if model == "" {
			model = sh.Family
		}
		updateNote := ""
		if sh.ChangedAfterUpdate {
			updateNote = " [changed after Claude Code update]"
		}
		fmt.Fprintf(out, "Effective context window shrink: %s (%s) ~%d effective tokens vs %d reported (%.1f%% at %d tokens)%s\n",
			sh.Family, model, sh.EffectiveTokens, sh.ReportedTokens, sh.UsedPercent, sh.OccupiedTokens, updateNote)
	}
	if report.ClaudeCompactWindow.State == "absent" {
		fmt.Fprintf(out, "Action: run `koinon install` to optionally set \"autoCompactWindow\": %d in %s (larger requests, more cost, and higher latency per turn).\n",
			setup.ClaudeAutoCompactWindow, report.ClaudeCompactWindow.Path)
	}
	return nil
}
