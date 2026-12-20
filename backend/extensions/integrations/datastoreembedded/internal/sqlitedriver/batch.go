package sqlitedriver

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

var (
	_ datastore.GroupCounter    = (*Store)(nil)
	_ datastore.ReadBatcher     = (*Store)(nil)
	_ datastore.BatchInserter   = (*Store)(nil)
	_ datastore.GuardedInserter = (*Store)(nil)
)

// InsertIfPresent atomically verifies the guard filter and inserts document in one SQLite transaction
// (matching pgdriver's single-RTT GuardedInserter contract).
func (s *Store) InsertIfPresent(ctx context.Context, target string, doc any, guardCollection string, guard datastore.Filter) (bool, error) {
	targetTbl, err := s.ensureTable(ctx, target)
	if err != nil {
		return false, err
	}
	guardTbl, err := s.ensureTable(ctx, guardCollection)
	if err != nil {
		return false, err
	}
	guardWhere, guardArgs, err := buildSQLiteFilter(guard)
	if err != nil {
		return false, err
	}
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return false, err
	}
	id, ok := datastore.ExtractID(m)
	if !ok {
		id = randomID()
	}
	m["_id"] = id
	raw, err := datastore.MarshalCanonicalJSON(m)
	if err != nil {
		return false, err
	}
	now := datastore.FormatCanonicalTime(time.Now().UTC())
	ex, err := s.execer(ctx)
	if err != nil {
		return false, err
	}
	args := append([]any{id, string(raw), now}, guardArgs...)
	q := fmt.Sprintf(`INSERT INTO "%s" (id, doc, updated_at) SELECT ?, ?, ? WHERE EXISTS (SELECT 1 FROM "%s"%s)`,
		targetTbl, guardTbl, guardWhere)
	res, err := ex.ExecContext(ctx, q, args...)
	if err != nil {
		return false, mapSQLiteErr(err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// GroupCount executes SQL GROUP BY COUNT/SUM/MIN directly in SQLite.
func (s *Store) GroupCount(ctx context.Context, spec datastore.GroupCountSpec) ([]datastore.GroupBucket, error) {
	tbl, err := s.ensureTable(ctx, spec.Collection)
	if err != nil {
		return nil, err
	}
	whereSQL, args, err := buildSQLiteFilter(spec.Filter)
	if err != nil {
		return nil, err
	}
	selectParts := make([]string, 0, len(spec.GroupFields)+1+len(spec.SumFields)+len(spec.MinFields))
	groupParts := make([]string, 0, len(spec.GroupFields))
	for _, gf := range spec.GroupFields {
		if err := datastore.ValidateFieldPath(gf); err != nil {
			return nil, err
		}
		var expr string
		if gf == "_id" {
			expr = "COALESCE(id, '')"
		} else {
			p := jsonPathExpr(gf)
			expr = fmt.Sprintf("CASE json_type(doc, '%[1]s') WHEN 'true' THEN 'true' WHEN 'false' THEN 'false' ELSE COALESCE(CAST(json_extract(doc, '%[1]s') AS TEXT), '') END", p)
		}
		selectParts = append(selectParts, expr)
		groupParts = append(groupParts, expr)
	}
	selectParts = append(selectParts, "COUNT(1)")
	for _, sf := range spec.SumFields {
		if err := datastore.ValidateFieldPath(sf); err != nil {
			return nil, err
		}
		p := jsonPathExpr(sf)
		selectParts = append(selectParts, fmt.Sprintf("COALESCE(SUM(CASE WHEN json_type(doc, '%[1]s') IN ('integer','real') THEN CAST(json_extract(doc, '%[1]s') AS INTEGER) ELSE 0 END), 0)", p))
	}
	for _, mf := range spec.MinFields {
		if err := datastore.ValidateFieldPath(mf); err != nil {
			return nil, err
		}
		p := jsonPathExpr(mf)
		selectParts = append(selectParts, fmt.Sprintf("MIN(CASE WHEN json_type(doc, '%[1]s') IN ('integer','real') THEN CAST(json_extract(doc, '%[1]s') AS INTEGER) END)", p))
	}
	groupSQL := ""
	if len(groupParts) > 0 {
		groupSQL = " GROUP BY " + strings.Join(groupParts, ", ")
	}
	ex, err := s.readExecer(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := ex.QueryContext(ctx, fmt.Sprintf(`SELECT %s FROM "%s"%s%s`, strings.Join(selectParts, ", "), tbl, whereSQL, groupSQL), args...)
	if err != nil {
		return nil, err
	}
	defer func() {
		// Rows already drained or errored; close error does not alter grouped results.
		_ = rows.Close()
	}()

	var out []datastore.GroupBucket
	for rows.Next() {
		keyVals := make([]string, len(spec.GroupFields))
		var cnt int64
		sumVals := make([]int64, len(spec.SumFields))
		minVals := make([]sql.NullInt64, len(spec.MinFields))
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
			if minVals[i].Valid {
				b.Mins[mf] = minVals[i].Int64
			}
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// ExecuteReadBatch runs all read ops directly against SQLite in one logical batch call.
func (s *Store) ExecuteReadBatch(ctx context.Context, ops []datastore.ReadOp) error {
	for _, op := range ops {
		tbl, err := s.ensureTable(ctx, op.Collection)
		if err != nil {
			return err
		}
		whereSQL, args, err := buildSQLiteFilter(op.Filter)
		if err != nil {
			return err
		}
		ex, err := s.readExecer(ctx)
		if err != nil {
			return err
		}
		switch op.Kind {
		case datastore.ReadCount:
			var cnt int64
			if err := ex.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(1) FROM "%s"%s`, tbl, whereSQL), args...).Scan(&cnt); err != nil {
				return err
			}
			if op.OnCount != nil {
				op.OnCount(cnt)
			}
		case datastore.ReadFindOne:
			orderSQL, err := buildSQLiteOrder(op.Sort)
			if err != nil {
				return err
			}
			var raw string
			err = ex.QueryRowContext(ctx, fmt.Sprintf(`SELECT doc FROM "%s"%s%s LIMIT 1`, tbl, whereSQL, orderSQL), args...).Scan(&raw)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if op.OnRow != nil {
				if err := op.OnRow([]byte(raw)); err != nil {
					return err
				}
			}
		case datastore.ReadFindAll:
			orderSQL, err := buildSQLiteOrder(op.Sort)
			if err != nil {
				return err
			}
			limitSQL := ""
			if op.Limit > 0 {
				limitSQL += fmt.Sprintf(" LIMIT %d", op.Limit)
			} else if op.Skip > 0 {
				limitSQL += " LIMIT -1"
			}
			if op.Skip > 0 {
				limitSQL += fmt.Sprintf(" OFFSET %d", op.Skip)
			}
			rows, err := ex.QueryContext(ctx, fmt.Sprintf(`SELECT doc FROM "%s"%s%s%s`, tbl, whereSQL, orderSQL, limitSQL), args...)
			if err != nil {
				return err
			}
			for rows.Next() {
				var raw string
				if scanErr := rows.Scan(&raw); scanErr != nil {
					// Best-effort rows release; primary scan error is returned.
					_ = rows.Close()
					return scanErr
				}
				if op.OnRow != nil {
					if cbErr := op.OnRow([]byte(raw)); cbErr != nil {
						// Best-effort rows release; primary callback error is returned.
						_ = rows.Close()
						return cbErr
					}
				}
			}
			rowErr := rows.Err()
			// Rows exhausted and rows.Err() captured above; closing frees statement handle.
			_ = rows.Close()
			if rowErr != nil {
				return rowErr
			}
		default:
			return fmt.Errorf("%w: unsupported read batch op %d", datastore.ErrInvalidQuery, op.Kind)
		}
	}
	return nil
}

// InsertBatch inserts all docs inside a single SQLite transaction.
func (s *Store) InsertBatch(ctx context.Context, collection string, docs []any) error {
	if len(docs) == 0 {
		return nil
	}
	tbl, err := s.ensureTable(ctx, collection)
	if err != nil {
		return err
	}
	return s.WithinTx(ctx, func(txCtx context.Context) error {
		ex, err := s.execer(txCtx)
		if err != nil {
			return err
		}
		now := datastore.FormatCanonicalTime(time.Now().UTC())
		q := fmt.Sprintf(`INSERT INTO "%s" (id, doc, updated_at) VALUES (?, ?, ?)`, tbl)
		for _, doc := range docs {
			m, err := datastore.EncodeDocument(doc)
			if err != nil {
				return err
			}
			id, ok := datastore.ExtractID(m)
			if !ok {
				id = randomID()
			}
			m["_id"] = id
			raw, err := datastore.MarshalCanonicalJSON(m)
			if err != nil {
				return err
			}
			if _, err := ex.ExecContext(txCtx, q, id, string(raw), now); err != nil {
				return mapSQLiteErr(err)
			}
		}
		return nil
	})
}
