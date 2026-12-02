package platform

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGitHubExecutableChecksServiceFallbacks(t *testing.T) {
	pathBin, first, second := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("PATH", pathBin)
	if _, err := githubExecutable("", first, second); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("missing gh: %v", err)
	}
	for _, dir := range []string{second, first, pathBin} {
		path := filepath.Join(dir, "gh")
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0700); err != nil {
			t.Fatal(err)
		}
		if got, err := githubExecutable("", first, second); err != nil || got != path {
			t.Fatalf("gh = %q, want %q, error %v", got, path, err)
		}
	}
}
