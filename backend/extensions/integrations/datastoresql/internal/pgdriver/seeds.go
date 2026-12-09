package pgdriver

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

func encodeInsert(doc any) (string, []byte, error) {
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return "", nil, err
	}
	id, ok := datastore.ExtractID(m)
	if !ok {
		id = randomID()
	}
	m["_id"] = id
	raw, err := datastore.MarshalCanonicalJSON(m)
	return id, raw, err
}

// EnsureSeeds inserts only missing logical records and preserves operator edits.
func (s *Store) EnsureSeeds(ctx context.Context, collection string, seeds []datastore.SeedRecord) error {
	if len(seeds) == 0 {
		return nil
	}
	tbl, err := s.ensureTable(ctx, collection)
	if err != nil {
		return err
	}
	table := s.qualifiedTable(tbl)
	seeds, err = s.missingSeeds(ctx, table, seeds)
	if err != nil || len(seeds) == 0 {
		return err
	}
	var batch, verify pgx.Batch
	for _, seed := range seeds {
		id, raw, err := encodeInsert(seed.Document)
		if err != nil {
			return err
		}
		args := []any{id, string(raw)}
		predicate, err := translatePGFilter(seed.Filter, &args)
		if err != nil {
			return err
		}
		stmt := fmt.Sprintf(`INSERT INTO %s (id, doc) SELECT $1, $2::jsonb
			WHERE NOT EXISTS (SELECT 1 FROM %s WHERE %s) ON CONFLICT DO NOTHING`, table, table, predicate)
		batch.Queue(stmt, args...).Exec(func(tag pgconn.CommandTag) error {
			if tag.RowsAffected() != 0 {
				return nil
			}
			where, params, err := buildPGFilter(seed.Filter)
			if err != nil {
				return err
			}
			verify.Queue("SELECT EXISTS(SELECT 1 FROM "+table+where+")", params...).QueryRow(func(row pgx.Row) error {
				var present bool
				if err := row.Scan(&present); err != nil {
					return err
				}
				if !present {
					return datastore.ErrDuplicateKey
				}
				return nil
			})
			return nil
		})
	}
	return s.WithinTx(ctx, func(ctx context.Context) error {
		tx, _ := s.activeTx(ctx)
		if err := lockSchema(ctx, tx, s.schema); err != nil {
			return err
		}
		if err := tx.SendBatch(ctx, &batch).Close(); err != nil {
			return mapPGErr(err)
		}
		if verify.Len() > 0 {
			return tx.SendBatch(ctx, &verify).Close()
		}
		return nil
	})
}

// A shared string key lets PostgreSQL check an entire catalog in one read.
func (s *Store) missingSeeds(ctx context.Context, table string, records []datastore.SeedRecord) ([]datastore.SeedRecord, error) {
	field := records[0].Filter.Field
	keys := make([]string, 0, len(records))
	for _, record := range records {
		value, ok := record.Filter.Value.(string)
		if record.Filter.Op != datastore.OpEq || record.Filter.Field != field || !ok {
			return records, nil
		}
		keys = append(keys, value)
	}
	if err := datastore.ValidateFieldPath(field); err != nil {
		return nil, err
	}
	ex, err := s.execer(ctx)
	if err != nil {
		return nil, err
	}
	expr := pgTextPath(field)
	query := fmt.Sprintf("SELECT %s FROM %s WHERE (%s) = ANY($1::text[])", expr, table, expr)
	rows, err := ex.Query(ctx, query, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := make(map[string]bool)
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		found[key] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var missing []datastore.SeedRecord
	for i, key := range keys {
		if !found[key] {
			missing = append(missing, records[i])
		}
	}
	return missing, nil
}
