package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"

	"github.com/rwcii/koinon/internal/setup"
)

// checkRunCommand executes one exact project check listed in .koinon/skills/check.md with no
// shell and no extra flags or trailing arguments (#903).
func checkRunCommand(ctx context.Context, args []string, out io.Writer) error {
	exact, ok := setup.ExactProjectCheckArgs(args)
	if !ok {
		return usageError{
			"invalid_request",
			"koinon check-run accepts only one exact project check (go test ./..., go test -race -timeout DURATION ./..., go vet ./..., or gofmt -l .) with no extra arguments",
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	configured, note := setup.ProjectCheckConfigured(ctx, cwd, exact)
	if !configured {
		msg := fmt.Sprintf("check %q is not listed in Required checks of .koinon/skills/check.md", exact)
		if note != "" {
			msg = note
		}
		return usageError{"check_not_configured", msg}
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = cwd
	cmd.Stdout = out
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
