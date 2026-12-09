package pgdriver

import (
	"context"
	"fmt"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

func (s *Store) InsertIfPresent(ctx context.Context, target string, doc any, guardCollection string, guard datastore.Filter) (bool, error) {
	targetTable, err := s.ensureTable(ctx, target)
	if err != nil {
		return false, err
	}
	guardTable, err := s.ensureTable(ctx, guardCollection)
	if err != nil {
		return false, err
	}
	id, raw, err := encodeInsert(doc)
	if err != nil {
		return false, err
	}
	args := []any{id, string(raw)}
	predicate, err := translatePGFilter(guard, &args)
	if err != nil {
		return false, err
	}
	ex, err := s.execer(ctx)
	if err != nil {
		return false, err
	}
	stmt := fmt.Sprintf(`INSERT INTO %s (id, doc) SELECT $1, $2::jsonb
		FROM (SELECT 1 FROM %s WHERE %s LIMIT 1 FOR UPDATE) AS locked`,
		s.qualifiedTable(targetTable), s.qualifiedTable(guardTable), predicate)
	result, err := ex.Exec(ctx, stmt, args...)
	return result.RowsAffected() == 1, mapPGErr(err)
}
