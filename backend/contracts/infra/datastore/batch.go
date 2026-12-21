package datastore

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// GroupCountSpec defines a pushdown GROUP BY count/sum/min aggregation over one collection.
type GroupCountSpec struct {
	Collection  string
	Filter      Filter
	GroupFields []string
	SumFields   []string
	MinFields   []string
}

// GroupBucket holds one grouped aggregation result row.
type GroupBucket struct {
	Keys  map[string]string
	Count int64
	Sums  map[string]int64
	Mins  map[string]int64
}

// GroupCounter is an optional Store capability executing GroupCount natively inside
// the database engine (SQL GROUP BY / MongoDB $group) in a single round trip.
type GroupCounter interface {
	GroupCount(ctx context.Context, spec GroupCountSpec) ([]GroupBucket, error)
}

// GroupCount executes a grouped aggregation using native pushdown when supported,
// falling back to a projected scan otherwise.
func GroupCount(ctx context.Context, ds Store, spec GroupCountSpec) ([]GroupBucket, error) {
	if ds == nil {
		return nil, ErrUnavailable
	}
	for _, f := range spec.GroupFields {
		if err := ValidateFieldPath(f); err != nil {
			return nil, err
		}
	}
	for _, f := range spec.SumFields {
		if err := ValidateFieldPath(f); err != nil {
			return nil, err
		}
	}
	for _, f := range spec.MinFields {
		if err := ValidateFieldPath(f); err != nil {
			return nil, err
		}
	}
	if gc, ok := ds.(GroupCounter); ok {
		return gc.GroupCount(ctx, spec)
	}
	return fallbackGroupCount(ctx, ds, spec)
}

func fallbackGroupCount(ctx context.Context, ds Store, spec GroupCountSpec) ([]GroupBucket, error) {
	proj := make([]string, 0, len(spec.GroupFields)+len(spec.SumFields)+len(spec.MinFields))
	proj = append(proj, spec.GroupFields...)
	proj = append(proj, spec.SumFields...)
	proj = append(proj, spec.MinFields...)

	var opts []FindOption
	if len(proj) > 0 {
		opts = append(opts, WithProjection(proj...))
	}
	cur, err := ds.Collection(spec.Collection).Find(ctx, spec.Filter, opts...)
	if err != nil {
		return nil, err
	}
	defer func() {
		// Cursor cleanup after full scan does not affect already-accumulated buckets.
		_ = cur.Close(ctx)
	}()

	type accum struct {
		bucket  GroupBucket
		hasMin  map[string]bool
	}
	byKey := map[string]*accum{}
	order := make([]string, 0)

	for cur.Next(ctx) {
		var doc map[string]any
		if err := cur.Decode(&doc); err != nil {
			return nil, err
		}
		keyParts := make([]string, len(spec.GroupFields))
		keyMap := make(map[string]string, len(spec.GroupFields))
		for i, gf := range spec.GroupFields {
			v, ok := getPath(doc, gf)
			s := ""
			if ok && v != nil {
				s = stringifyGroupValue(v)
			}
			keyParts[i] = strconv.Itoa(len(s)) + ":" + s
			keyMap[gf] = s
		}
		composite := strings.Join(keyParts, "|")
		acc, exists := byKey[composite]
		if !exists {
			acc = &accum{
				bucket: GroupBucket{
					Keys: keyMap,
					Sums: make(map[string]int64, len(spec.SumFields)),
					Mins: make(map[string]int64, len(spec.MinFields)),
				},
				hasMin: make(map[string]bool, len(spec.MinFields)),
			}
			byKey[composite] = acc
			order = append(order, composite)
		}
		acc.bucket.Count++
		for _, sf := range spec.SumFields {
			if v, ok := getPath(doc, sf); ok && v != nil {
				if n, okNum := toInt64Strict(v); okNum {
					acc.bucket.Sums[sf] += n
				}
			}
		}
		for _, mf := range spec.MinFields {
			if v, ok := getPath(doc, mf); ok && v != nil {
				if n, okNum := toInt64Strict(v); okNum {
					if !acc.hasMin[mf] || n < acc.bucket.Mins[mf] {
						acc.bucket.Mins[mf] = n
						acc.hasMin[mf] = true
					}
				}
			}
		}
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	out := make([]GroupBucket, 0, len(order))
	for _, k := range order {
		out = append(out, byKey[k].bucket)
	}
	return out, nil
}

func stringifyGroupValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		if math.Trunc(x) == x {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

func toInt64Strict(v any) (int64, bool) {
	i, isInt, f, err := toNumber(v)
	if err != nil {
		return 0, false
	}
	if isInt {
		return i, true
	}
	return int64(f), true
}

// ReadOpKind identifies one read operation inside a pipelined ReadBatcher call.
type ReadOpKind uint8

const (
	ReadFindOne ReadOpKind = iota + 1
	ReadFindAll
	ReadCount
)

// ReadOp describes a single read operation executed inside ExecuteReadBatch.
type ReadOp struct {
	Kind       ReadOpKind
	Collection string
	Filter     Filter
	Sort       []SortKey
	Skip       int64
	Limit      int64
	Projection []string
	Primary    bool
	// OnRow decodes a matched JSON-encoded document. For ReadFindOne it is called
	// at most once; for ReadFindAll it is called once per returned row.
	OnRow func(raw []byte) error
	// OnCount receives the integer count for ReadCount operations.
	OnCount func(n int64)
}

// ReadBatcher is an optional Store capability executing multiple independent reads
// in a single network round trip (pgx.Batch on PostgreSQL; parallel dispatch on MongoDB).
type ReadBatcher interface {
	ExecuteReadBatch(ctx context.Context, ops []ReadOp) error
}

// ExecuteReadBatch runs ops in a single pipelined round trip when supported by ds,
// falling back to sequential Collection operations otherwise.
func ExecuteReadBatch(ctx context.Context, ds Store, ops []ReadOp) error {
	if len(ops) == 0 {
		return nil
	}
	if ds == nil {
		return ErrUnavailable
	}
	if rb, ok := ds.(ReadBatcher); ok {
		return rb.ExecuteReadBatch(ctx, ops)
	}
	return fallbackExecuteReadBatch(ctx, ds, ops)
}

func fallbackExecuteReadBatch(ctx context.Context, ds Store, ops []ReadOp) error {
	for _, op := range ops {
		col := ds.Collection(op.Collection)
		switch op.Kind {
		case ReadCount:
			n, err := col.Count(ctx, op.Filter)
			if err != nil {
				return err
			}
			if op.OnCount != nil {
				op.OnCount(n)
			}
		case ReadFindOne:
			var fopts []FindOneOption
			if len(op.Sort) > 0 {
				fopts = append(fopts, WithOneSort(op.Sort...))
			}
			if op.Primary {
				fopts = append(fopts, WithOnePrimaryRead())
			}
			if len(op.Projection) > 0 {
				fopts = append(fopts, WithOneProjection(op.Projection...))
			}
			var doc map[string]any
			found, err := col.FindOne(ctx, op.Filter, &doc, fopts...)
			if err != nil {
				return err
			}
			if found && op.OnRow != nil {
				raw, err := MarshalCanonicalJSON(doc)
				if err != nil {
					return err
				}
				if err := op.OnRow(raw); err != nil {
					return err
				}
			}
		case ReadFindAll:
			var fopts []FindOption
			if len(op.Sort) > 0 {
				fopts = append(fopts, WithSort(op.Sort...))
			}
			if op.Skip > 0 {
				fopts = append(fopts, WithSkip(op.Skip))
			}
			if op.Limit > 0 {
				fopts = append(fopts, WithLimit(op.Limit))
			}
			if op.Primary {
				fopts = append(fopts, WithPrimaryRead())
			}
			if len(op.Projection) > 0 {
				fopts = append(fopts, WithProjection(op.Projection...))
			}
			cur, err := col.Find(ctx, op.Filter, fopts...)
			if err != nil {
				return err
			}
			for cur.Next(ctx) {
				var doc map[string]any
				if err := cur.Decode(&doc); err != nil {
					// Best-effort cursor release; primary decode error is returned.
					_ = cur.Close(ctx)
					return err
				}
				if op.OnRow != nil {
					raw, err := MarshalCanonicalJSON(doc)
					if err != nil {
						// Best-effort cursor release; primary marshal error is returned.
						_ = cur.Close(ctx)
						return err
					}
					if err := op.OnRow(raw); err != nil {
						// Best-effort cursor release; primary callback error is returned.
						_ = cur.Close(ctx)
						return err
					}
				}
			}
			if err := cur.Err(); err != nil {
				// Best-effort cursor release; primary cursor error is returned.
				_ = cur.Close(ctx)
				return err
			}
			// Cursor exhausted cleanly; closing frees driver buffers.
			_ = cur.Close(ctx)
		default:
			return fmt.Errorf("%w: unsupported read batch op %d", ErrInvalidQuery, op.Kind)
		}
	}
	return nil
}

// FindOneOp constructs a typed ReadOp for ExecuteReadBatch.
func FindOneOp[T any](collection string, filter Filter, dest *T, found *bool, opts ...FindOneOption) ReadOp {
	if found != nil {
		*found = false
	}
	var o FindOneOptions
	for _, fn := range opts {
		fn(&o)
	}
	return ReadOp{
		Kind:       ReadFindOne,
		Collection: collection,
		Filter:     filter,
		Sort:       o.Sort,
		Primary:    o.PrimaryRead,
		Projection: o.Projection,
		OnRow: func(raw []byte) error {
			if found != nil {
				*found = true
			}
			if dest == nil {
				return nil
			}
			return DecodeJSON(raw, dest)
		},
	}
}

// FindAllOp constructs a typed ReadOp for ExecuteReadBatch.
func FindAllOp[T any](collection string, filter Filter, dest *[]T, opts ...FindOption) ReadOp {
	var o FindOptions
	for _, fn := range opts {
		fn(&o)
	}
	return ReadOp{
		Kind:       ReadFindAll,
		Collection: collection,
		Filter:     filter,
		Sort:       o.Sort,
		Skip:       o.Skip,
		Limit:      o.Limit,
		Primary:    o.PrimaryRead,
		Projection: o.Projection,
		OnRow: func(raw []byte) error {
			if dest == nil {
				return nil
			}
			var item T
			if err := DecodeJSON(raw, &item); err != nil {
				return err
			}
			*dest = append(*dest, item)
			return nil
		},
	}
}

// CountOp constructs a ReadOp that writes a collection count into dest.
func CountOp(collection string, filter Filter, dest *int64) ReadOp {
	return ReadOp{
		Kind:       ReadCount,
		Collection: collection,
		Filter:     filter,
		OnCount: func(n int64) {
			if dest != nil {
				*dest = n
			}
		},
	}
}

// BatchInserter is an optional Store capability inserting multiple documents into a
// collection in a single database round trip.
type BatchInserter interface {
	InsertBatch(ctx context.Context, collection string, docs []any) error
}

// InsertBatch inserts docs in one round trip when supported by ds, falling back to
// sequential Insert calls otherwise.
func InsertBatch(ctx context.Context, ds Store, collection string, docs []any) error {
	if len(docs) == 0 {
		return nil
	}
	if ds == nil {
		return ErrUnavailable
	}
	if bi, ok := ds.(BatchInserter); ok {
		return bi.InsertBatch(ctx, collection, docs)
	}
	col := ds.Collection(collection)
	for _, d := range docs {
		if err := col.Insert(ctx, d); err != nil {
			return err
		}
	}
	return nil
}

// BatchUpserter is an optional Store capability upserting multiple documents by _id
// in a single database round trip (or single transaction on embedded engines).
type BatchUpserter interface {
	UpsertBatch(ctx context.Context, collection string, docs []any) error
}

// UpsertBatch upserts docs by _id in one round trip when supported by ds, falling back
// to InsertBatch or sequential Replace(WithUpsert(true)) calls otherwise.
func UpsertBatch(ctx context.Context, ds Store, collection string, docs []any) error {
	if len(docs) == 0 {
		return nil
	}
	if ds == nil {
		return ErrUnavailable
	}
	if bu, ok := ds.(BatchUpserter); ok {
		return bu.UpsertBatch(ctx, collection, docs)
	}
	col := ds.Collection(collection)
	for _, d := range docs {
		if m, ok := d.(map[string]any); ok {
			if idVal, hasID := m["_id"]; hasID && idVal != nil {
				if _, err := col.Replace(ctx, Eq("_id", idVal), m, WithUpsert(true)); err != nil {
					return err
				}
				continue
			}
		}
		if err := col.Insert(ctx, d); err != nil {
			return err
		}
	}
	return nil
}

// TablesEnsurer is an optional Store capability that creates empty tables/collections
// without building secondary indexes, overwriting schema fingerprints, or modifying TTL specs.
type TablesEnsurer interface {
	EnsureTablesOnly(ctx context.Context, collections []string) error
}

// EnsureTablesOnly creates empty collections/tables without touching indexes or TTL specs.
func EnsureTablesOnly(ctx context.Context, ds Store, collections []string) error {
	if len(collections) == 0 {
		return nil
	}
	if ds == nil {
		return ErrUnavailable
	}
	if te, ok := ds.(TablesEnsurer); ok {
		return te.EnsureTablesOnly(ctx, collections)
	}
	specs := make([]SchemaSpec, 0, len(collections))
	for _, c := range collections {
		if c != "" {
			specs = append(specs, SchemaSpec{Collection: c})
		}
	}
	return EnsureSchemas(ctx, ds, specs)
}

// CollectionCleaner is an optional Store capability that clears existing rows and
// optionally drops secondary/unique indexes on target collections before bulk copy.
type CollectionCleaner interface {
	TruncateCollections(ctx context.Context, collections []string, dropSecondaryIndexes bool) error
}

// TruncateCollections clears target collections and optionally drops non-primary indexes
// when supported by ds. Falls back to DeleteMany(All()) per collection.
func TruncateCollections(ctx context.Context, ds Store, collections []string, dropSecondaryIndexes bool) error {
	if len(collections) == 0 {
		return nil
	}
	if ds == nil {
		return ErrUnavailable
	}
	if cc, ok := ds.(CollectionCleaner); ok {
		return cc.TruncateCollections(ctx, collections, dropSecondaryIndexes)
	}
	for _, c := range collections {
		if c == "" {
			continue
		}
		if _, err := ds.Collection(c).DeleteMany(ctx, All()); err != nil {
			return err
		}
	}
	return nil
}
