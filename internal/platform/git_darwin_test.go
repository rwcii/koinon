package platform

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// On macOS, xcrun finds the developer tools' Git behind /usr/bin/git, and that Git runs (#811).
func TestDeveloperGitBehindShim(t *testing.T) {
	if _, err := exec.LookPath("/usr/bin/xcrun"); err != nil {
		t.Skip("no xcrun on this computer")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	path, err := developerGit(ctx)
	if err != nil {
		t.Skipf("no developer tools are selected: %v", err)
	}
	found := executableGit(path)
	if found == "" {
		t.Fatalf("xcrun named %q, not an executable Git other than the shim", path)
	}
	if out, err := exec.CommandContext(ctx, found, "--version").Output(); err != nil {
		t.Fatalf("%s --version: %q %v", found, out, err)
	}
}
