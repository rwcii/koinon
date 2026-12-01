package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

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
	data, err := core.CallTimeout(ctx, address, secret, "/v1/decisions/exec",
		map[string]any{"reference": args[2], "directory": directory, "command": args[4:]}, core.VerdictExecTimeout+5*time.Second)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(data))
	return err
}
