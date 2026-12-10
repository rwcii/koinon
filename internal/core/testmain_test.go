package core

import (
	"os"
	"path/filepath"

	"github.com/rwcii/koinon/internal/platform"
)

// initTemplateState builds the migrated state database template once in TestMain
// before any test runs, so seedState writes a ready-to-open copy without racing or
// paying schema-0 migration cost inside the first test (#905).
func initTemplateState() error {
	dir, err := os.MkdirTemp("", "koinon-template-state-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	state, err := platform.PrivateDir(filepath.Join(dir, "state"))
	if err != nil {
		return err
	}
	s, err := openStore(state)
	if err != nil {
		return err
	}
	if err := s.db.Close(); err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(state, "state.sqlite3"))
	if err != nil {
		return err
	}
	templateState.data = data
	return nil
}
