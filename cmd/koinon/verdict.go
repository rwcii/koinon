package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/platform"
)

func verdictCommand(ctx context.Context, args []string, out io.Writer) error {
	if len(args) < 5 || args[0] != "exec" || args[1] != "--reference" || args[2] == "" || args[3] != "--" {
		return usageError{"invalid_request", "use koinon verdict exec --reference REF -- COMMAND..."}
	}
	state := os.Getenv("KOINON_STATE_DIR")
	if state == "" {
		var err error
		state, err = platform.DefaultStateDir()
		if err != nil {
			return err
		}
	}
	address, err := core.DaemonAddress(state, os.Getenv)
	if err != nil {
		return err
	}
	secret, err := core.ClientSecret(state, address)
	if err != nil {
		return err
	}
	directory, err := os.Getwd()
	if err != nil {
		return err
	}
	body := map[string]any{"reference": args[2], "directory": directory, "command": args[4:]}
	hasReporter := false
	if pid := os.Getpid(); pid > 1 {
		if start, err := platform.ProcessStart(pid); err == nil && start > 0 {
			body["reporter"] = core.ObservationReporter{PID: pid, Start: start}
			hasReporter = true
		}
	}
	data, err := core.CallTimeout(ctx, address, secret, "/v1/decisions/exec", body, core.VerdictExecClientTimeout)
	var refused core.RefusedError
	if hasReporter && errors.As(err, &refused) && refused.Code == "invalid_request" {
		// An older running daemon (v0.13.8) decodes with DisallowUnknownFields and rejects
		// reporter during the #782 binary-update window; retry once without it.
		delete(body, "reporter")
		data, err = core.CallTimeout(ctx, address, secret, "/v1/decisions/exec", body, core.VerdictExecClientTimeout)
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(data))
	return err
}
