package main

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/reviewtree"
)

// reviewWorktreeCommand runs the local review-worktree helper without contacting the daemon.
// Argument errors map to usageError("invalid_request") and policy/local failures keep a
// non-daemon refusal code (#853, #890).
func reviewWorktreeCommand(ctx context.Context, args []string, out io.Writer) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return usageError{"review_worktree_failed", err.Error()}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return usageError{"review_worktree_failed", err.Error()}
	}
	err = reviewtree.Run(ctx, home, cwd, args, out)
	if err == nil {
		return nil
	}
	var refusal core.Refusal
	if errors.As(err, &refusal) {
		if refusal.Code == "invalid_request" {
			return usageError{"invalid_request", refusal.Message}
		}
		return refusal
	}
	return usageError{"review_worktree_failed", err.Error()}
}
