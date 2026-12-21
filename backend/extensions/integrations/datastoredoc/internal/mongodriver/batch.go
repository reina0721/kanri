package mongodriver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

var (
	_ datastore.SchemaBatcher     = (*Store)(nil)
	_ datastore.GroupCounter      = (*Store)(nil)
	_ datastore.ReadBatcher       = (*Store)(nil)
	_ datastore.BatchInserter     = (*Store)(nil)
	_ datastore.BatchUpserter     = (*Store)(nil)
	_ datastore.TablesEnsurer     = (*Store)(nil)
	_ datastore.CollectionCleaner = (*Store)(nil)
)

func translateMongoProjection(fields []string) bson.D {
	proj := make(bson.D, 0, len(fields)+1)
	proj = append(proj, bson.E{Key: "_id", Value: int32(1)})
	// Deduplicate and drop child paths whose ancestor is also projected to prevent
	// MongoDB error 31249 (Path collision) while validating every field path.
	valid := make([]string, 0, len(fields))
	seen := map[string]bool{"_id": true}
	for _, f := range fields {
		if f == "" || seen[f] {
			continue
		}
		if err := datastore.ValidateFieldPath(f); err != nil {
			continue
		}
		seen[f] = true
		valid = append(valid, f)
	}
	slices.Sort(valid)
	kept := make([]string, 0, len(valid))
	for _, f := range valid {
		collides := false
		for _, prev := range kept {
			if strings.HasPrefix(f, prev+".") {
				collides = true
				break
			}
		}
		if collides {
			continue
		}
		kept = append(kept, f)
		proj = append(proj, bson.E{Key: f, Value: int32(1)})
	}
	return proj
}

// EnsureSchemas runs index preparation across collections concurrently with bounded parallelism,
// collapsing N serial round trips during startup on remote MongoDB deployments into ~1-2 waves.
func (s *Store) EnsureSchemas(ctx context.Context, specs []datastore.SchemaSpec) error {
	if len(specs) == 0 {
		return nil
	}
	const maxConc = 8
	sem := make(chan struct{}, maxConc)
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	batchCtx, cancel := context.WithCancel(ctx)
	defer cancel()

loop:
	for _, spec := range specs {
		if len(spec.Indexes) == 0 {
			continue
		}
		select {
		case sem <- struct{}{}:
			// Both cases can be ready when cancellation races with a free slot.
			if batchCtx.Err() != nil {
				<-sem
				break loop
			}
		case <-batchCtx.Done():
			break loop
		}
		wg.Add(1)
		go func(sp datastore.SchemaSpec) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := s.EnsureSchema(batchCtx, sp); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
					cancel()
				}
				mu.Unlock()
			}
		}(spec)
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}

// GroupCount executes a native MongoDB $match + $group aggregation pipeline in one round trip.
func (s *Store) GroupCount(ctx context.Context, spec datastore.GroupCountSpec) ([]datastore.GroupBucket, error) {
	mf, err := translateMongoFilter(spec.Filter)
	if err != nil {
		return nil, err
	}
	groupID := bson.D{}
	for i, gf := range spec.GroupFields {
		if err := datastore.ValidateFieldPath(gf); err != nil {
			return nil, err
		}
		// Merge missing/null values into "" to match SQL/fallback GroupCount bucket semantics.
		groupID = append(groupID, bson.E{
			Key:   fmt.Sprintf("g%d", i),
			Value: bson.D{{Key: "$ifNull", Value: bson.A{"$" + gf, ""}}},
		})
	}
	var idExpr any = nil
	if len(groupID) > 0 {
		idExpr = groupID
	}
	groupStage := bson.D{
		{Key: "_id", Value: idExpr},
		{Key: "_cnt", Value: bson.D{{Key: "$sum", Value: int64(1)}}},
	}
	for i, sf := range spec.SumFields {
		if err := datastore.ValidateFieldPath(sf); err != nil {
			return nil, err
		}
		groupStage = append(groupStage, bson.E{
			Key:   fmt.Sprintf("sum_%d", i),
			Value: bson.D{{Key: "$sum", Value: bson.D{{Key: "$ifNull", Value: bson.A{"$" + sf, int64(0)}}}}},
		})
	}
	for i, mfld := range spec.MinFields {
		if err := datastore.ValidateFieldPath(mfld); err != nil {
			return nil, err
		}
		groupStage = append(groupStage, bson.E{
			Key:   fmt.Sprintf("min_%d", i),
			Value: bson.D{{Key: "$min", Value: "$" + mfld}},
		})
	}
	pipeline := mongo.Pipeline{}
	if len(mf) > 0 {
		pipeline = append(pipeline, bson.D{{Key: "$match", Value: mf}})
	}
	pipeline = append(pipeline, bson.D{{Key: "$group", Value: groupStage}})

	cur, err := s.db.Collection(spec.Collection).Aggregate(ctx, pipeline)
	if err != nil {
		return nil, mapMongoErr(err)
	}
	defer func() {
		// Aggregation cursor already drained or errored; cleanup does not alter buckets.
		_ = cur.Close(ctx)
	}()

	var out []datastore.GroupBucket
	for cur.Next(ctx) {
		var row bson.M
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		b := datastore.GroupBucket{
			Keys:  make(map[string]string, len(spec.GroupFields)),
			Count: bsonInt64(row["_cnt"]),
			Sums:  make(map[string]int64, len(spec.SumFields)),
			Mins:  make(map[string]int64, len(spec.MinFields)),
		}
		if idDoc, ok := row["_id"].(bson.M); ok {
			for i, gf := range spec.GroupFields {
				if v, present := idDoc[fmt.Sprintf("g%d", i)]; present && v != nil {
					b.Keys[gf] = fmt.Sprint(bsonToGoVal(v))
				}
			}
		} else if idDoc, ok := row["_id"].(bson.D); ok {
			m := bsonToGoMap(bson.M{"v": idDoc})["v"].(map[string]any)
			for i, gf := range spec.GroupFields {
				if v, present := m[fmt.Sprintf("g%d", i)]; present && v != nil {
					b.Keys[gf] = fmt.Sprint(v)
				}
			}
		}
		for i, sf := range spec.SumFields {
			b.Sums[sf] = bsonInt64(row[fmt.Sprintf("sum_%d", i)])
		}
		for i, mfld := range spec.MinFields {
			if rawMin, ok := row[fmt.Sprintf("min_%d", i)]; ok && rawMin != nil {
				b.Mins[mfld] = bsonInt64(rawMin)
			}
		}
		out = append(out, b)
	}
	return out, cur.Err()
}

func bsonInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int32:
		return int64(x)
	case int:
		return int64(x)
	case float64:
		return int64(x)
	default:
		return 0
	}
}

// ExecuteReadBatch fans out independent read operations concurrently over the MongoDB pool
// when outside a single-session transaction, collapsing serial RTT latency into ~1 wave.
func (s *Store) ExecuteReadBatch(ctx context.Context, ops []datastore.ReadOp) error {
	if len(ops) == 0 {
		return nil
	}
	if len(ops) == 1 || s.InTx(ctx) || mongo.SessionFromContext(ctx) != nil {
		for _, op := range ops {
			if err := s.execReadOp(ctx, op); err != nil {
				return err
			}
		}
		return nil
	}
	type opResult struct {
		rows  [][]byte
		count int64
		err   error
	}
	results := make([]opResult, len(ops))
	var wg sync.WaitGroup
	const maxConc = 8
	sem := make(chan struct{}, maxConc)
	for i, op := range ops {
		wg.Add(1)
		go func(idx int, o datastore.ReadOp) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			var res opResult
			col := s.Collection(o.Collection)
			switch o.Kind {
			case datastore.ReadCount:
				res.count, res.err = col.(*mongoCollection).countWithPref(ctx, o.Filter, o.Primary || s.InTx(ctx))
			case datastore.ReadFindOne:
				var fopts []datastore.FindOneOption
				if len(o.Sort) > 0 {
					fopts = append(fopts, datastore.WithOneSort(o.Sort...))
				}
				if o.Primary {
					fopts = append(fopts, datastore.WithOnePrimaryRead())
				}
				if len(o.Projection) > 0 {
					fopts = append(fopts, datastore.WithOneProjection(o.Projection...))
				}
				var doc map[string]any
				found, err := col.FindOne(ctx, o.Filter, &doc, fopts...)
				if err != nil {
					res.err = err
				} else if found {
					raw, mErr := datastore.MarshalCanonicalJSON(doc)
					if mErr != nil {
						res.err = mErr
					} else {
						res.rows = [][]byte{raw}
					}
				}
			case datastore.ReadFindAll:
				var fopts []datastore.FindOption
				if len(o.Sort) > 0 {
					fopts = append(fopts, datastore.WithSort(o.Sort...))
				}
				if o.Skip > 0 {
					fopts = append(fopts, datastore.WithSkip(o.Skip))
				}
				if o.Limit > 0 {
					fopts = append(fopts, datastore.WithLimit(o.Limit))
				}
				if o.Primary {
					fopts = append(fopts, datastore.WithPrimaryRead())
				}
				if len(o.Projection) > 0 {
					fopts = append(fopts, datastore.WithProjection(o.Projection...))
				}
				cur, err := col.Find(ctx, o.Filter, fopts...)
				if err != nil {
					res.err = err
				} else {
					for cur.Next(ctx) {
						var doc map[string]any
						if dErr := cur.Decode(&doc); dErr != nil {
							res.err = dErr
							break
						}
						raw, mErr := datastore.MarshalCanonicalJSON(doc)
						if mErr != nil {
							res.err = mErr
							break
						}
						res.rows = append(res.rows, raw)
					}
					if res.err == nil {
						res.err = cur.Err()
					}
					// Cursor already drained or errored; cleanup does not alter decoded results.
					_ = cur.Close(ctx)
				}
			default:
				res.err = fmt.Errorf("%w: unsupported read batch op %d", datastore.ErrInvalidQuery, o.Kind)
			}
			results[idx] = res
		}(i, op)
	}
	wg.Wait()
	for i, op := range ops {
		res := results[i]
		if res.err != nil {
			return res.err
		}
		if op.Kind == datastore.ReadCount {
			if op.OnCount != nil {
				op.OnCount(res.count)
			}
			continue
		}
		if op.OnRow != nil {
			for _, raw := range res.rows {
				if err := op.OnRow(raw); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *Store) execReadOp(ctx context.Context, op datastore.ReadOp) error {
	col := s.Collection(op.Collection)
	switch op.Kind {
	case datastore.ReadCount:
		n, err := col.(*mongoCollection).countWithPref(ctx, op.Filter, op.Primary || s.InTx(ctx))
		if err != nil {
			return err
		}
		if op.OnCount != nil {
			op.OnCount(n)
		}
		return nil
	case datastore.ReadFindOne:
		var fopts []datastore.FindOneOption
		if len(op.Sort) > 0 {
			fopts = append(fopts, datastore.WithOneSort(op.Sort...))
		}
		if op.Primary {
			fopts = append(fopts, datastore.WithOnePrimaryRead())
		}
		if len(op.Projection) > 0 {
			fopts = append(fopts, datastore.WithOneProjection(op.Projection...))
		}
		var doc map[string]any
		found, err := col.FindOne(ctx, op.Filter, &doc, fopts...)
		if err != nil || !found || op.OnRow == nil {
			return err
		}
		raw, err := datastore.MarshalCanonicalJSON(doc)
		if err != nil {
			return err
		}
		return op.OnRow(raw)
	case datastore.ReadFindAll:
		var fopts []datastore.FindOption
		if len(op.Sort) > 0 {
			fopts = append(fopts, datastore.WithSort(op.Sort...))
		}
		if op.Skip > 0 {
			fopts = append(fopts, datastore.WithSkip(op.Skip))
		}
		if op.Limit > 0 {
			fopts = append(fopts, datastore.WithLimit(op.Limit))
		}
		if op.Primary {
			fopts = append(fopts, datastore.WithPrimaryRead())
		}
		if len(op.Projection) > 0 {
			fopts = append(fopts, datastore.WithProjection(op.Projection...))
		}
		cur, err := col.Find(ctx, op.Filter, fopts...)
		if err != nil {
			return err
		}
		defer func() {
			// Cursor already drained or errored; cleanup does not alter batch results.
			_ = cur.Close(ctx)
		}()
		for cur.Next(ctx) {
			var doc map[string]any
			if err := cur.Decode(&doc); err != nil {
				return err
			}
			if op.OnRow != nil {
				raw, err := datastore.MarshalCanonicalJSON(doc)
				if err != nil {
					return err
				}
				if err := op.OnRow(raw); err != nil {
					return err
				}
			}
		}
		return cur.Err()
	default:
		return fmt.Errorf("%w: unsupported read batch op %d", datastore.ErrInvalidQuery, op.Kind)
	}
}

// InsertBatch inserts multiple documents in one MongoDB InsertMany round trip.
func (s *Store) InsertBatch(ctx context.Context, collection string, docs []any) error {
	if len(docs) == 0 {
		return nil
	}
	encoded := make([]any, len(docs))
	for i, doc := range docs {
		m, err := datastore.EncodeDocument(doc)
		if err != nil {
			return err
		}
		if id, ok := datastore.ExtractID(m); !ok {
			m["_id"] = randomID()
		} else {
			m["_id"] = id
		}
		encoded[i] = m
	}
	_, err := s.db.Collection(collection).InsertMany(ctx, encoded)
	if err != nil {
		var bwe mongo.BulkWriteException
		if errors.As(err, &bwe) {
			for _, we := range bwe.WriteErrors {
				if we.Code == 11000 {
					return fmt.Errorf("%w: %v", datastore.ErrDuplicateKey, err)
				}
			}
		}
		return mapMongoErr(err)
	}
	return nil
}

// UpsertBatch upserts multiple documents by _id in one MongoDB BulkWrite round trip.
func (s *Store) UpsertBatch(ctx context.Context, collection string, docs []any) error {
	if len(docs) == 0 {
		return nil
	}
	models := make([]mongo.WriteModel, len(docs))
	for i, doc := range docs {
		m, err := datastore.EncodeDocument(doc)
		if err != nil {
			return err
		}
		if id, ok := datastore.ExtractID(m); !ok {
			m["_id"] = randomID()
		} else {
			m["_id"] = id
		}
		models[i] = mongo.NewReplaceOneModel().
			SetFilter(bson.D{{Key: "_id", Value: m["_id"]}}).
			SetReplacement(m).
			SetUpsert(true)
	}
	_, err := s.db.Collection(collection).BulkWrite(ctx, models)
	if err != nil {
		var bwe mongo.BulkWriteException
		if errors.As(err, &bwe) {
			for _, we := range bwe.WriteErrors {
				if we.Code == 11000 {
					return fmt.Errorf("%w: %v", datastore.ErrDuplicateKey, err)
				}
			}
		}
		return mapMongoErr(err)
	}
	return nil
}

// EnsureTablesOnly creates missing collections without creating secondary indexes.
func (s *Store) EnsureTablesOnly(ctx context.Context, collections []string) error {
	if len(collections) == 0 {
		return nil
	}
	existing := make(map[string]bool)
	names, err := s.db.ListCollectionNames(ctx, bson.D{})
	if err != nil {
		return mapMongoErr(err)
	}
	for _, n := range names {
		existing[n] = true
	}
	for _, col := range collections {
		if col == "" || existing[col] {
			continue
		}
		existing[col] = true
		if err := s.db.CreateCollection(ctx, col); err != nil {
			var cmdErr mongo.CommandError
			// NamespaceExists (48) is safe under concurrent startup.
			if errors.As(err, &cmdErr) && cmdErr.Code == 48 {
				continue
			}
			return mapMongoErr(err)
		}
	}
	return nil
}

// TruncateCollections clears target collections and optionally drops all non-_id indexes.
func (s *Store) TruncateCollections(ctx context.Context, collections []string, dropSecondaryIndexes bool) error {
	if len(collections) == 0 {
		return nil
	}
	existing := make(map[string]bool)
	names, err := s.db.ListCollectionNames(ctx, bson.D{})
	if err != nil {
		return mapMongoErr(err)
	}
	for _, n := range names {
		existing[n] = true
	}
	for _, colName := range collections {
		if colName == "" || !existing[colName] {
			continue
		}
		col := s.db.Collection(colName)
		if dropSecondaryIndexes {
			if err := col.Indexes().DropAll(ctx); err != nil {
				return mapMongoErr(err)
			}
		}
		if _, err := col.DeleteMany(ctx, bson.D{}); err != nil {
			return mapMongoErr(err)
		}
	}
	return nil
}
