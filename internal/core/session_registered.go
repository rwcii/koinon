package core

import (
	"context"
	"database/sql"
	"errors"
)

// SessionRegistered reports whether key names an active, unretired agent session (#957). The
// Claude AskUserQuestion hook reads it to act only for sessions that use Koinon.
func (s *Store) SessionRegistered(ctx context.Context, key Key) (bool, error) {
	if !validKey(key.Family, key.ID) || key.Family == "maintainer" {
		return false, ErrInvalid
	}
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM sessions s
		WHERE s.family=? AND s.id=? AND `+notParticipantRow+` AND s.retired_at=0 AND s.expires_at>?`,
		key.Family, key.ID, s.now().UnixMilli()).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
