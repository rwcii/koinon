package core

import (
	"os"
	"path/filepath"

	"github.com/rwcii/koinon/internal/platform"
)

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
