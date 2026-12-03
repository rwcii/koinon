package core

import (
	"context"
	"database/sql"
)

// fixtureSequence supplies rows numbered 1 through the bound limit for bulk fixtures.
const fixtureSequence = `WITH RECURSIVE numbers(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM numbers LIMIT ?) `

// fixtureExec runs one raw fixture statement while it holds the storage boundary, so the
// statement cannot land inside a daemon write's log proof and block storage (#367). It adds
// no other step: the result and error are the statement's own.
func fixtureExec(s *Store, query string, args ...any) (sql.Result, error) {
	return fixtureExecContext(context.Background(), s, query, args...)
}

func fixtureExecContext(ctx context.Context, s *Store, query string, args ...any) (sql.Result, error) {
	s.storage.mu.Lock()
	defer s.storage.mu.Unlock()
	return s.db.ExecContext(ctx, query, args...)
}
