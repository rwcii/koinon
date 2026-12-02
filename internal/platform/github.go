package platform

import (
	"os"
	"os/exec"
	"path/filepath"
)

// GitHubExecutable finds gh even when the service has a minimal PATH.
func GitHubExecutable() (string, error) {
	home, _ := os.UserHomeDir()
	return githubExecutable(home, "/opt/homebrew/bin", "/usr/local/bin")
}

func githubExecutable(home string, fallbackDirs ...string) (string, error) {
	if path, err := exec.LookPath("gh"); err == nil && filepath.IsAbs(path) {
		return path, nil
	}
	if filepath.IsAbs(home) {
		if path, err := exec.LookPath(filepath.Join(home, ".local", "bin", "gh")); err == nil {
			return path, nil
		}
	}
	for _, dir := range fallbackDirs {
		if path, err := exec.LookPath(filepath.Join(dir, "gh")); err == nil {
			return path, nil
		}
	}
	return "", exec.ErrNotFound
}
