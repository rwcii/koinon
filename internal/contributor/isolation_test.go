package contributor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain points every user configuration and state root at a temporary directory, so
// that no test can read or write the user's agent configuration or Koinon state, even a
// test that omits an explicit path.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "koinon-isolated-home-")
	if err != nil {
		panic(err)
	}
	// Resolve Go's own locations before HOME moves. An empty variable must keep a
	// `go env -w` value; setting the default path would hide that file.
	gopath := resolvedGoEnv("GOPATH")
	gomodcache := resolvedGoEnv("GOMODCACHE")
	gocache := resolvedGoEnv("GOCACHE")
	if os.Getenv("GOENV") == "" {
		if config, err := os.UserConfigDir(); err == nil {
			os.Setenv("GOENV", filepath.Join(config, "go", "env"))
		}
	}
	if gopath == "" && os.Getenv("GOPATH") == "" {
		if home, err := os.UserHomeDir(); err == nil {
			gopath = filepath.Join(home, "go")
		}
	}
	if gocache == "" && os.Getenv("GOCACHE") == "" {
		if cache, err := os.UserCacheDir(); err == nil {
			gocache = filepath.Join(cache, "go-build")
		}
	}
	setEnvIfEmpty("GOPATH", gopath)
	setEnvIfEmpty("GOMODCACHE", gomodcache)
	setEnvIfEmpty("GOCACHE", gocache)
	for _, name := range []string{"HOME", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "DSH_HOME", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "GROK_HOME"} {
		os.Setenv(name, dir)
	}
	// A test that passes the real environment must not see this terminal or the live daemon.
	os.Unsetenv("TMUX")
	os.Unsetenv("TMUX_PANE")
	for _, name := range []string{"KOINON_STATE_DIR", "KOINON_DAEMON_ADDRESS", "KOINON_LAUNCH_ID"} {
		os.Unsetenv(name)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// resolvedGoEnv returns Go's value for name when the environment does not set it.
// An empty result means the caller should leave the variable alone or use a fallback.
func resolvedGoEnv(name string) string {
	if os.Getenv(name) != "" {
		return ""
	}
	out, err := exec.Command("go", "env", name).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func setEnvIfEmpty(name, value string) {
	if value != "" && os.Getenv(name) == "" {
		os.Setenv(name, value)
	}
}
