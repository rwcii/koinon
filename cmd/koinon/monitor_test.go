package main

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestMonitorCommandUsage(t *testing.T) {
	ctx := context.Background()
	for _, args := range [][]string{
		{"monitor"},
		{"monitor", "reset", "extra", "--as", "codex:synthetic"},
		{"monitor", "team", "stop", "someone", "--as", "codex:synthetic"},
	} {
		var out bytes.Buffer
		err := run(ctx, args, nil, &out)
		var usage usageError
		if !errors.As(err, &usage) || usage.code != "invalid_request" || out.Len() != 0 {
			t.Errorf("%v: err=%v out=%q", args, err, out.String())
		}
	}
}
