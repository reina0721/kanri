package pgdriver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

var jsonNULEscape = []byte(`\u0000`)

// stripPGJSONNUL strips JSON-escaped NUL sequences (\u0000) and raw NUL bytes from JSON
// payloads before writing into PostgreSQL JSONB columns (which reject U+0000 with SQLSTATE 22P05),
// while preserving escaped literal backslashes (e.g. \\u0000).
func stripPGJSONNUL(raw []byte) []byte {
	if !bytes.Contains(raw, jsonNULEscape) && bytes.IndexByte(raw, 0) < 0 {
		return raw
	}
	out := make([]byte, 0, len(raw))
	inString := false
	for i := 0; i < len(raw); {
		b := raw[i]
		if !inString {
			if b == '"' {
				inString = true
			}
			if b != 0 {
				out = append(out, b)
			}
			i++
			continue
		}
		if b == '\\' {
			if i+5 < len(raw) &&
				(raw[i+1] == 'u' || raw[i+1] == 'U') &&
				raw[i+2] == '0' && raw[i+3] == '0' && raw[i+4] == '0' && raw[i+5] == '0' {
				i += 6
				continue
			}
			if i+1 < len(raw) {
				out = append(out, b, raw[i+1])
				i += 2
				continue
			}
			out = append(out, b)
			i++
			continue
		}
		if b == '"' {
			inString = false
			out = append(out, b)
			i++
			continue
		}
		if b != 0 {
			out = append(out, b)
		}
		i++
	}
	return out
}

func marshalPGJSON(v any) ([]byte, error) {
	raw, err := datastore.MarshalCanonicalJSON(v)
	if err != nil {
		return nil, err
	}
	return stripPGJSONNUL(raw), nil
}

// pgProjectionExpr returns the SQL SELECT expression for doc when Projection is specified.
// Top-level field names are projected losslessly (preserving explicit JSON null values inside
// nested objects while omitting absent top-level keys) so large unrelated fields are not
// streamed over remote links. Always includes "_id" via the indexed id column.
func pgProjectionExpr(fields []string) (string, error) {
	if len(fields) == 0 {
		return "doc", nil
	}
	seen := make(map[string]bool, len(fields)+1)
	seen["_id"] = true
	clauses := make([]string, 0, len(fields)+1)
	clauses = append(clauses, "jsonb_build_object('_id', to_jsonb(id))")
	for _, raw := range fields {
		if err := datastore.ValidateFieldPath(raw); err != nil {
			return "", err
		}
		// Extract the root segment for nested paths so nested struct decoding stays lossless.
		root := raw
		if dot := strings.IndexByte(raw, '.'); dot >= 0 {
			root = raw[:dot]
		}
		if seen[root] {
			continue
		}
		seen[root] = true
		if len(seen) > 49 {
			return "doc", nil
		}
		clauses = append(clauses, fmt.Sprintf("CASE WHEN doc ? '%[1]s' THEN jsonb_build_object('%[1]s', doc -> '%[1]s') ELSE '{}'::jsonb END", root))
	}
	return "(" + strings.Join(clauses, " || ") + ")", nil
}

// buildPGUpdateExpr compiles top-level Set, Unset, Inc, and SetOnInsert update operations
// into a single native PostgreSQL JSONB SQL expression. Returns ok=false when the update
// uses nested dotted paths, _id mutations, or array ops (AddToSet/Pull), allowing the
// caller to fall back cleanly to the transactional Go evaluator.
func buildPGUpdateExpr(baseDocExpr string, upd datastore.Update, args *[]any) (string, bool, error) {
	if upd.IsEmpty() {
		return baseDocExpr, true, nil
	}
	expr := baseDocExpr
	pendingSet := map[string]any{}
	mutated := map[string]bool{}

	flushSet := func() error {
		if len(pendingSet) == 0 {
			return nil
		}
		raw, err := marshalPGJSON(pendingSet)
		if err != nil {
			return err
		}
		p := nextParam(args, string(raw))
		expr = fmt.Sprintf("(%s || %s::jsonb)", expr, p)
		clear(pendingSet)
		return nil
	}

	for _, op := range upd.Ops {
		if err := datastore.ValidateFieldPath(op.Field); err != nil {
			return "", false, err
		}
		// SetOnInsert only applies on the INSERT seed path (never in UPDATE SQL),
		// so SetOnInsert("_id", ...) must not force fallback to the Go evaluator.
		if op.Op == datastore.UpdSetOnInsert {
			continue
		}
		// Nested paths or _id mutation fall back to Go evaluator for 100% conformance.
		if op.Field == "_id" || strings.ContainsRune(op.Field, '.') {
			return "", false, nil
		}
		switch op.Op {
		case datastore.UpdSet:
			// Encode value via canonical document encoder so time.Time and structs match ApplyUpdate.
			probe := map[string]any{}
			if err := datastore.ApplyUpdate(probe, datastore.NewUpdate().Set(op.Field, op.Value), false); err != nil {
				return "", false, err
			}
			pendingSet[op.Field] = probe[op.Field]
			mutated[op.Field] = true
		case datastore.UpdUnset:
			if err := flushSet(); err != nil {
				return "", false, err
			}
			expr = fmt.Sprintf("(%s - '%s')", expr, op.Field)
			mutated[op.Field] = true
		case datastore.UpdInc:
			if err := flushSet(); err != nil {
				return "", false, err
			}
			deltaStr, isNum := formatNumericDelta(op.Value)
			if !isNum {
				return "", false, nil
			}
			p := nextParam(args, deltaStr)
			// Read from baseDocExpr when this field has not been touched by an earlier op
			// in this Update, preventing O(2^k) exponential SQL expression growth across
			// multi-field increments while guarding non-numeric existing values.
			srcExpr := baseDocExpr
			if mutated[op.Field] {
				srcExpr = expr
			}
			expr = fmt.Sprintf(
				"jsonb_set(%s, '{%s}', to_jsonb(CASE WHEN jsonb_typeof(%s #> '{%s}') = 'number' THEN (%s #>> '{%s}')::numeric ELSE 0 END + %s::numeric), true)",
				expr, op.Field, srcExpr, op.Field, srcExpr, op.Field, p,
			)
			mutated[op.Field] = true
		case datastore.UpdAddToSet, datastore.UpdPull:
			return "", false, nil
		default:
			return "", false, fmt.Errorf("%w: unsupported update op %q", datastore.ErrInvalidQuery, op.Op)
		}
	}
	if err := flushSet(); err != nil {
		return "", false, err
	}
	return expr, true, nil
}

func formatNumericDelta(v any) (string, bool) {
	switch x := v.(type) {
	case int:
		return fmt.Sprintf("%d", x), true
	case int32:
		return fmt.Sprintf("%d", x), true
	case int64:
		return fmt.Sprintf("%d", x), true
	case uint:
		return fmt.Sprintf("%d", x), true
	case uint32:
		return fmt.Sprintf("%d", x), true
	case uint64:
		return fmt.Sprintf("%d", x), true
	case float32:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return "", false
		}
		return fmt.Sprintf("%g", x), true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return "", false
		}
		return fmt.Sprintf("%g", x), true
	default:
		return "", false
	}
}

func allNumericValues(vals []any) ([]float64, bool) {
	if len(vals) == 0 {
		return nil, false
	}
	out := make([]float64, len(vals))
	for i, v := range vals {
		switch x := v.(type) {
		case int:
			out[i] = float64(x)
		case int32:
			out[i] = float64(x)
		case int64:
			out[i] = float64(x)
		case uint:
			out[i] = float64(x)
		case uint32:
			out[i] = float64(x)
		case uint64:
			out[i] = float64(x)
		case float32:
			f := float64(x)
			if math.IsNaN(f) || math.IsInf(f, 0) {
				return nil, false
			}
			out[i] = f
		case float64:
			if math.IsNaN(x) || math.IsInf(x, 0) {
				return nil, false
			}
			out[i] = x
		default:
			return nil, false
		}
	}
	return out, true
}

func allStringOrTimeValues(vals []any) ([]string, bool) {
	if len(vals) == 0 {
		return nil, false
	}
	out := make([]string, len(vals))
	for i, v := range vals {
		switch x := v.(type) {
		case string:
			out[i] = x
		case time.Time:
			out[i] = datastore.FormatCanonicalTime(x)
		default:
			return nil, false
		}
	}
	return out, true
}

func (c *pgCollection) deleteOneFast(ctx context.Context, tbl string, filter datastore.Filter) (int64, error) {
	ex, err := c.store.execer(ctx)
	if err != nil {
		return 0, err
	}
	// Fast direct PK delete when filtering solely by string _id equality.
	if filter.Op == datastore.OpEq && filter.Field == "_id" {
		if idStr, ok := filter.Value.(string); ok {
			tag, err := ex.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE id = $1`, c.store.qualifiedTable(tbl)), idStr)
			if err != nil {
				return 0, mapPGErr(err)
			}
			return tag.RowsAffected(), nil
		}
	}
	whereSQL, args, err := buildPGFilter(filter)
	if err != nil {
		return 0, err
	}
	q := fmt.Sprintf(`DELETE FROM %[1]s WHERE id = (SELECT id FROM %[1]s%[2]s LIMIT 1 FOR UPDATE)`,
		c.store.qualifiedTable(tbl), whereSQL)
	tag, err := ex.Exec(ctx, q, args...)
	if err != nil {
		return 0, mapPGErr(err)
	}
	return tag.RowsAffected(), nil
}

func (c *pgCollection) replaceFast(ctx context.Context, tbl string, filter datastore.Filter, m map[string]any, upsert bool) (int64, error) {
	ex, err := c.store.execer(ctx)
	if err != nil {
		return 0, err
	}
	whereSQL, args, err := buildPGFilter(filter)
	if err != nil {
		return 0, err
	}
	updRaw, err := marshalPGJSON(m)
	if err != nil {
		return 0, err
	}
	updParam := nextParam(&args, string(updRaw))
	qTbl := c.store.qualifiedTable(tbl)

	if !upsert {
		q := fmt.Sprintf(`WITH target AS (SELECT id FROM %[1]s%[2]s LIMIT 1 FOR UPDATE)
UPDATE %[1]s AS t SET doc = %[3]s::jsonb || jsonb_build_object('_id', t.id), updated_at = NOW()
FROM target WHERE t.id = target.id`, qTbl, whereSQL, updParam)
		tag, err := ex.Exec(ctx, q, args...)
		if err != nil {
			return 0, mapPGErr(err)
		}
		return tag.RowsAffected(), nil
	}

	// Build insert payload preserving explicit _id or filter-seeded _id.
	insMap := make(map[string]any, len(m)+1)
	for k, v := range m {
		insMap[k] = v
	}
	id, ok := datastore.ExtractID(insMap)
	if !ok {
		if seed, sErr := datastore.SeedFromFilter(filter); sErr == nil {
			if sid, sok := datastore.ExtractID(seed); sok {
				id = sid
			}
		}
	}
	if id == "" {
		id = randomID()
	}
	insMap["_id"] = id
	insRaw, err := marshalPGJSON(insMap)
	if err != nil {
		return 0, err
	}
	// Race-free native ON CONFLICT upsert for direct string _id equality filters.
	if filter.Op == datastore.OpEq && filter.Field == "_id" {
		if filterID, ok := filter.Value.(string); ok && filterID == id {
			q := fmt.Sprintf(`INSERT INTO %[1]s (id, doc, updated_at)
VALUES ($1, $2::jsonb, NOW())
ON CONFLICT (id) DO UPDATE SET doc = $3::jsonb || jsonb_build_object('_id', %[1]s.id), updated_at = NOW()`,
				qTbl)
			tag, execErr := ex.Exec(ctx, q, id, string(insRaw), string(updRaw))
			if execErr != nil {
				return 0, mapPGErr(execErr)
			}
			return tag.RowsAffected(), nil
		}
	}

	idParam := nextParam(&args, id)
	insParam := nextParam(&args, string(insRaw))

	q := fmt.Sprintf(`WITH target AS (SELECT id FROM %[1]s%[2]s LIMIT 1 FOR UPDATE),
upd AS (
  UPDATE %[1]s AS t SET doc = %[3]s::jsonb || jsonb_build_object('_id', t.id), updated_at = NOW()
  FROM target WHERE t.id = target.id
  RETURNING t.id
),
ins AS (
  INSERT INTO %[1]s (id, doc, updated_at)
  SELECT %[4]s, %[5]s::jsonb, NOW()
  WHERE NOT EXISTS (SELECT 1 FROM upd)
  RETURNING id
)
SELECT (SELECT count(*) FROM upd) + (SELECT count(*) FROM ins)`,
		qTbl, whereSQL, updParam, idParam, insParam)

	var affected int64
	if err := ex.QueryRow(ctx, q, args...).Scan(&affected); err != nil {
		return 0, mapPGErr(err)
	}
	return affected, nil
}

func (c *pgCollection) updateManyFast(ctx context.Context, tbl string, filter datastore.Filter, update datastore.Update) (int64, bool, error) {
	whereSQL, args, err := buildPGFilter(filter)
	if err != nil {
		return 0, true, err
	}
	updExpr, ok, err := buildPGUpdateExpr("doc", update, &args)
	if err != nil {
		return 0, true, err
	}
	if !ok {
		return 0, false, nil
	}
	ex, err := c.store.execer(ctx)
	if err != nil {
		return 0, true, err
	}
	q := fmt.Sprintf(`UPDATE %s SET doc = %s, updated_at = NOW()%s`, c.store.qualifiedTable(tbl), updExpr, whereSQL)
	tag, err := ex.Exec(ctx, q, args...)
	if err != nil {
		return 0, true, mapPGErr(err)
	}
	return tag.RowsAffected(), true, nil
}

func (c *pgCollection) findOneAndUpdateFast(ctx context.Context, tbl string, filter datastore.Filter, update datastore.Update, out any, o datastore.FindAndUpdateOptions) (found bool, handled bool, err error) {
	whereSQL, args, err := buildPGFilter(filter)
	if err != nil {
		return false, true, err
	}
	orderSQL, err := buildPGOrder(o.Sort)
	if err != nil {
		return false, true, err
	}
	updExpr, ok, err := buildPGUpdateExpr("t.doc", update, &args)
	if err != nil {
		return false, true, err
	}
	if !ok {
		return false, false, nil
	}
	ex, err := c.store.execer(ctx)
	if err != nil {
		return false, true, err
	}
	qTbl := c.store.qualifiedTable(tbl)

	if !o.Upsert {
		if out == nil {
			// Skip returning full JSONB payload over the wire when caller only needs matched count.
			q := fmt.Sprintf(`WITH target AS (SELECT id FROM %[1]s%[2]s%[3]s LIMIT 1 FOR UPDATE)
UPDATE %[1]s AS t SET doc = %[4]s, updated_at = NOW()
FROM target WHERE t.id = target.id`, qTbl, whereSQL, orderSQL, updExpr)
			tag, execErr := ex.Exec(ctx, q, args...)
			if execErr != nil {
				return false, true, mapPGErr(execErr)
			}
			return tag.RowsAffected() > 0, true, nil
		}
		retCol := "t.doc"
		if !o.ReturnAfter {
			retCol = "target.before_doc"
		}
		q := fmt.Sprintf(`WITH target AS (SELECT id, doc AS before_doc FROM %[1]s%[2]s%[3]s LIMIT 1 FOR UPDATE)
UPDATE %[1]s AS t SET doc = %[4]s, updated_at = NOW()
FROM target WHERE t.id = target.id
RETURNING %[5]s`, qTbl, whereSQL, orderSQL, updExpr, retCol)
		var raw []byte
		qErr := ex.QueryRow(ctx, q, args...).Scan(&raw)
		if errors.Is(qErr, pgx.ErrNoRows) {
			return false, true, nil
		}
		if qErr != nil {
			return false, true, mapPGErr(qErr)
		}
		if len(raw) > 0 {
			if err := datastore.DecodeJSON(raw, out); err != nil {
				return false, true, err
			}
		}
		return true, true, nil
	}

	// Single-RTT atomic upsert CTE.
	m, err := datastore.SeedFromFilter(filter)
	if err != nil {
		return false, true, err
	}
	if err := datastore.ApplyUpdate(m, update, true); err != nil {
		return false, true, err
	}
	newID, hasID := datastore.ExtractID(m)
	if !hasID {
		newID = randomID()
	}
	m["_id"] = newID
	insRaw, err := marshalPGJSON(m)
	if err != nil {
		return false, true, err
	}
	idParam := nextParam(&args, newID)
	insParam := nextParam(&args, string(insRaw))

	// Race-free native ON CONFLICT upsert when targeting direct string _id equality
	// and caller wants the post-update document (or no return document).
	if filter.Op == datastore.OpEq && filter.Field == "_id" && (out == nil || o.ReturnAfter) {
		if filterID, ok := filter.Value.(string); ok && filterID == newID {
			var ocArgs []any
			ocID := nextParam(&ocArgs, newID)
			ocIns := nextParam(&ocArgs, string(insRaw))
			ocUpdExpr, ocOK, ocErr := buildPGUpdateExpr(qTbl+".doc", update, &ocArgs)
			if ocErr != nil {
				return false, true, ocErr
			}
			if ocOK {
				if out == nil {
					q := fmt.Sprintf(`INSERT INTO %[1]s (id, doc, updated_at)
VALUES (%[2]s, %[3]s::jsonb, NOW())
ON CONFLICT (id) DO UPDATE SET doc = %[4]s, updated_at = NOW()`,
						qTbl, ocID, ocIns, ocUpdExpr)
					tag, execErr := ex.Exec(ctx, q, ocArgs...)
					if execErr != nil {
						return false, true, mapPGErr(execErr)
					}
					return tag.RowsAffected() > 0, true, nil
				}
				q := fmt.Sprintf(`INSERT INTO %[1]s (id, doc, updated_at)
VALUES (%[2]s, %[3]s::jsonb, NOW())
ON CONFLICT (id) DO UPDATE SET doc = %[4]s, updated_at = NOW()
RETURNING doc`,
					qTbl, ocID, ocIns, ocUpdExpr)
				var raw []byte
				if qErr := ex.QueryRow(ctx, q, ocArgs...).Scan(&raw); qErr != nil {
					return false, true, mapPGErr(qErr)
				}
				if len(raw) > 0 {
					if err := datastore.DecodeJSON(raw, out); err != nil {
						return false, true, err
					}
				}
				return true, true, nil
			}
		}
	}

	if out == nil {
		q := fmt.Sprintf(`WITH target AS (SELECT id FROM %[1]s%[2]s%[3]s LIMIT 1 FOR UPDATE),
upd AS (
  UPDATE %[1]s AS t SET doc = %[4]s, updated_at = NOW()
  FROM target WHERE t.id = target.id
  RETURNING t.id
),
ins AS (
  INSERT INTO %[1]s (id, doc, updated_at)
  SELECT %[5]s, %[6]s::jsonb, NOW()
  WHERE NOT EXISTS (SELECT 1 FROM upd)
  RETURNING id
)
SELECT (SELECT count(*) FROM upd) + (SELECT count(*) FROM ins)`,
			qTbl, whereSQL, orderSQL, updExpr, idParam, insParam)
		var cnt int64
		if qErr := ex.QueryRow(ctx, q, args...).Scan(&cnt); qErr != nil {
			return false, true, mapPGErr(qErr)
		}
		return cnt > 0, true, nil
	}

	retExpr := "after_doc"
	if !o.ReturnAfter {
		retExpr = "before_doc"
	}
	q := fmt.Sprintf(`WITH target AS (SELECT id, doc AS before_doc FROM %[1]s%[2]s%[3]s LIMIT 1 FOR UPDATE),
upd AS (
  UPDATE %[1]s AS t SET doc = %[4]s, updated_at = NOW()
  FROM target WHERE t.id = target.id
  RETURNING t.doc AS after_doc, target.before_doc AS before_doc
),
ins AS (
  INSERT INTO %[1]s (id, doc, updated_at)
  SELECT %[5]s, %[6]s::jsonb, NOW()
  WHERE NOT EXISTS (SELECT 1 FROM upd)
  RETURNING doc AS after_doc, NULL::jsonb AS before_doc
)
SELECT %[7]s FROM upd
UNION ALL
SELECT %[7]s FROM ins`,
		qTbl, whereSQL, orderSQL, updExpr, idParam, insParam, retExpr)
	var raw []byte
	qErr := ex.QueryRow(ctx, q, args...).Scan(&raw)
	if errors.Is(qErr, pgx.ErrNoRows) {
		return false, true, nil
	}
	if qErr != nil {
		return false, true, mapPGErr(qErr)
	}
	if len(raw) > 0 {
		if err := datastore.DecodeJSON(raw, out); err != nil {
			return false, true, err
		}
	}
	return true, true, nil
}
