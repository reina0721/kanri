package pgdriver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

var (
	_ datastore.ReadBatcher   = (*Store)(nil)
	_ datastore.GroupCounter  = (*Store)(nil)
	_ datastore.BatchInserter = (*Store)(nil)
)

// ExecuteReadBatch pipelines all read operations in a single PostgreSQL pgx.Batch round trip.
func (s *Store) ExecuteReadBatch(ctx context.Context, ops []datastore.ReadOp) error {
	if len(ops) == 0 {
		return nil
	}
	s.mu.RLock()
	closed := s.closed
	s.mu.RUnlock()
	if closed {
		return datastore.ErrUnavailable
	}

	tables := make([]string, len(ops))
	for i, op := range ops {
		tbl, err := s.ensureTable(ctx, op.Collection)
		if err != nil {
			return err
		}
		tables[i] = tbl
	}

	var batch pgx.Batch
	for i, op := range ops {
		whereSQL, args, err := buildPGFilter(op.Filter)
		if err != nil {
			return err
		}
		qTbl := s.qualifiedTable(tables[i])
		switch op.Kind {
		case datastore.ReadCount:
			batch.Queue(fmt.Sprintf(`SELECT COUNT(1) FROM %s%s`, qTbl, whereSQL), args...)
		case datastore.ReadFindOne:
			orderSQL, err := buildPGOrder(op.Sort)
			if err != nil {
				return err
			}
			projSQL, err := pgProjectionExpr(op.Projection)
			if err != nil {
				return err
			}
			batch.Queue(fmt.Sprintf(`SELECT %s FROM %s%s%s LIMIT 1`, projSQL, qTbl, whereSQL, orderSQL), args...)
		case datastore.ReadFindAll:
			orderSQL, err := buildPGOrder(op.Sort)
			if err != nil {
				return err
			}
			projSQL, err := pgProjectionExpr(op.Projection)
			if err != nil {
				return err
			}
			limitSQL := ""
			if op.Limit > 0 {
				limitSQL += fmt.Sprintf(" LIMIT %d", op.Limit)
			}
			if op.Skip > 0 {
				limitSQL += fmt.Sprintf(" OFFSET %d", op.Skip)
			}
			batch.Queue(fmt.Sprintf(`SELECT %s FROM %s%s%s%s`, projSQL, qTbl, whereSQL, orderSQL, limitSQL), args...)
		default:
			return fmt.Errorf("%w: unsupported read batch op %d", datastore.ErrInvalidQuery, op.Kind)
		}
	}

	var br pgx.BatchResults
	if tx, ok := s.activeTx(ctx); ok {
		br = tx.SendBatch(ctx, &batch)
	} else {
		br = s.pool.SendBatch(ctx, &batch)
	}
	defer func() {
		// Batch results already consumed or errored; closing releases connection state.
		_ = br.Close()
	}()

	for _, op := range ops {
		switch op.Kind {
		case datastore.ReadCount:
			var n int64
			if err := br.QueryRow().Scan(&n); err != nil {
				return mapPGErr(err)
			}
			if op.OnCount != nil {
				op.OnCount(n)
			}
		case datastore.ReadFindOne:
			var raw []byte
			err := br.QueryRow().Scan(&raw)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return mapPGErr(err)
			}
			if op.OnRow != nil {
				if err := op.OnRow(raw); err != nil {
					return err
				}
			}
		case datastore.ReadFindAll:
			rows, err := br.Query()
			if err != nil {
				return mapPGErr(err)
			}
			for rows.Next() {
				var raw []byte
				if scanErr := rows.Scan(&raw); scanErr != nil {
					rows.Close()
					return scanErr
				}
				if op.OnRow != nil {
					if cbErr := op.OnRow(raw); cbErr != nil {
						rows.Close()
						return cbErr
					}
				}
			}
			rowErr := rows.Err()
			rows.Close()
			if rowErr != nil {
				return mapPGErr(rowErr)
			}
		}
	}
	return br.Close()
}

// GroupCount pushes GROUP BY COUNT/SUM/MIN aggregations down to PostgreSQL in a single RTT.
func (s *Store) GroupCount(ctx context.Context, spec datastore.GroupCountSpec) ([]datastore.GroupBucket, error) {
	tbl, err := s.ensureTable(ctx, spec.Collection)
	if err != nil {
		return nil, err
	}
	whereSQL, args, err := buildPGFilter(spec.Filter)
	if err != nil {
		return nil, err
	}

	selectParts := make([]string, 0, len(spec.GroupFields)+1+len(spec.SumFields)+len(spec.MinFields))
	groupParts := make([]string, 0, len(spec.GroupFields))
	for _, gf := range spec.GroupFields {
		if err := datastore.ValidateFieldPath(gf); err != nil {
			return nil, err
		}
		expr := fmt.Sprintf("COALESCE(%s, '')", pgTextPath(gf))
		selectParts = append(selectParts, expr)
		groupParts = append(groupParts, expr)
	}
	selectParts = append(selectParts, "COUNT(1)::bigint")
	for _, sf := range spec.SumFields {
		if err := datastore.ValidateFieldPath(sf); err != nil {
			return nil, err
		}
		selectParts = append(selectParts,
			fmt.Sprintf("COALESCE(TRUNC(SUM(CASE WHEN jsonb_typeof(%s) = 'number' THEN (%s)::numeric ELSE 0 END)), 0)::bigint",
				pgJSONBPath(sf), pgTextPath(sf)))
	}
	for _, mf := range spec.MinFields {
		if err := datastore.ValidateFieldPath(mf); err != nil {
			return nil, err
		}
		selectParts = append(selectParts,
			fmt.Sprintf("TRUNC(MIN(CASE WHEN jsonb_typeof(%s) = 'number' THEN (%s)::numeric END))::bigint",
				pgJSONBPath(mf), pgTextPath(mf)))
	}

	groupSQL := ""
	if len(groupParts) > 0 {
		groupSQL = " GROUP BY " + strings.Join(groupParts, ", ")
	}
	ex, err := s.execer(ctx)
	if err != nil {
		return nil, err
	}
	q := fmt.Sprintf(`SELECT %s FROM %s%s%s`, strings.Join(selectParts, ", "), s.qualifiedTable(tbl), whereSQL, groupSQL)
	rows, err := ex.Query(ctx, q, args...)
	if err != nil {
		return nil, mapPGErr(err)
	}
	defer rows.Close()

	var buckets []datastore.GroupBucket
	for rows.Next() {
		keyVals := make([]string, len(spec.GroupFields))
		var cnt int64
		sumVals := make([]int64, len(spec.SumFields))
		minVals := make([]*int64, len(spec.MinFields))

		dest := make([]any, 0, len(keyVals)+1+len(sumVals)+len(minVals))
		for i := range keyVals {
			dest = append(dest, &keyVals[i])
		}
		dest = append(dest, &cnt)
		for i := range sumVals {
			dest = append(dest, &sumVals[i])
		}
		for i := range minVals {
			dest = append(dest, &minVals[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		// Omit empty synthetic row produced by ungrouped COUNT(1) when 0 rows matched.
		if len(spec.GroupFields) == 0 && cnt == 0 {
			continue
		}
		b := datastore.GroupBucket{
			Keys:  make(map[string]string, len(spec.GroupFields)),
			Count: cnt,
			Sums:  make(map[string]int64, len(spec.SumFields)),
			Mins:  make(map[string]int64, len(spec.MinFields)),
		}
		for i, gf := range spec.GroupFields {
			b.Keys[gf] = keyVals[i]
		}
		for i, sf := range spec.SumFields {
			b.Sums[sf] = sumVals[i]
		}
		for i, mf := range spec.MinFields {
			if minVals[i] != nil {
				b.Mins[mf] = *minVals[i]
			}
		}
		buckets = append(buckets, b)
	}
	return buckets, rows.Err()
}

// InsertBatch inserts multiple documents into one collection in a single PostgreSQL RTT
// using unnest arrays.
func (s *Store) InsertBatch(ctx context.Context, collection string, docs []any) error {
	if len(docs) == 0 {
		return nil
	}
	tbl, err := s.ensureTable(ctx, collection)
	if err != nil {
		return err
	}
	ids := make([]string, len(docs))
	raws := make([]string, len(docs))
	for i, doc := range docs {
		id, raw, encErr := encodeInsert(doc)
		if encErr != nil {
			return encErr
		}
		ids[i] = id
		raws[i] = string(raw)
	}
	ex, err := s.execer(ctx)
	if err != nil {
		return err
	}
	q := fmt.Sprintf(`INSERT INTO %s (id, doc, updated_at) SELECT id, doc::jsonb, NOW() FROM unnest($1::text[], $2::text[]) AS t(id, doc)`,
		s.qualifiedTable(tbl))
	_, err = ex.Exec(ctx, q, ids, raws)
	return mapPGErr(err)
}
