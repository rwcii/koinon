package core

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain points every user configuration and state root at a temporary directory, so
// that no test can read or write the user's agent configuration or Koinon state, even a
// test that omits an explicit path.
func TestMain(m *testing.M) {
	if path := os.Getenv("KOINON_TEST_OUTSIDE_READER"); path != "" {
		os.Exit(outsideReader(path))
	}
	dir, err := os.MkdirTemp("", "koinon-isolated-home-")
	if err != nil {
		panic(err)
	}
	// Keep the Go caches, which tests that build the binary use, at their real places.
	if cache, err := os.UserCacheDir(); err == nil && os.Getenv("GOCACHE") == "" {
		os.Setenv("GOCACHE", filepath.Join(cache, "go-build"))
	}
	if home, err := os.UserHomeDir(); err == nil && os.Getenv("GOPATH") == "" {
		os.Setenv("GOPATH", filepath.Join(home, "go"))
	}
	for _, name := range []string{"HOME", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "DSH_HOME", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "GROK_HOME"} {
		os.Setenv(name, dir)
	}
	// A test that passes the real environment must not see this terminal.
	os.Unsetenv("TMUX")
	os.Unsetenv("TMUX_PANE")
	if os.Getenv("KOINON_CRASH_STATE") == "" && os.Getenv("KOINON_WAKE_CRASH_STATE") == "" {
		if err := initTemplateState(); err != nil {
			os.RemoveAll(dir)
			panic(err)
		}
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
