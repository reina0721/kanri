package diagnostics

import (
	"context"
	"slices"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func scanOptions() *options.AggregateOptionsBuilder {
	return options.Aggregate().SetAllowDiskUse(false).SetCollation(&options.Collation{Locale: "simple"})
}

// One distribution query per collection. Neither stored field values nor the
// client's document IDs are projected into the output cursor.
func distribution(ctx context.Context, c *mongo.Collection, specs []Index) (map[string]map[string]int64, error) {
	var names []string
	for _, s := range specs {
		names = append(names, s.Fields...)
		for _, k := range s.Keys {
			names = append(names, k.Name)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	pairs := make(bson.A, 0, len(names))
	for _, name := range names {
		pairs = append(pairs, bson.D{{Key: "field", Value: bson.M{"$literal": name}}, {Key: "type", Value: bson.M{"$type": "$" + name}}})
	}
	pipeline := bson.A{
		bson.M{"$project": bson.M{"_id": 0, "types": pairs}},
		bson.M{"$unwind": "$types"},
		bson.M{"$group": bson.M{"_id": "$types", "n": bson.M{"$sum": 1}}},
	}
	cur, err := c.Aggregate(ctx, pipeline, scanOptions())
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Key struct{ Field, Type string } `bson:"_id"`
		N   int64
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := map[string]map[string]int64{}
	for _, r := range rows {
		if out[r.Key.Field] == nil {
			out[r.Key.Field] = map[string]int64{}
		}
		out[r.Key.Field][r.Key.Type] = r.N
	}
	return out, nil
}

// Mongo's ordinary unique keys collapse missing scalar fields and null. Array
// expansion and deprecated BSON undefined have different index semantics;
// report their document count separately instead of certifying uniqueness.
func duplicates(ctx context.Context, c *mongo.Collection, s Index) (groups, extra, unchecked int64, err error) {
	key := make(bson.A, 0, len(s.Keys))
	tests := make(bson.A, 0, len(s.Keys))
	for _, k := range s.Keys {
		ref := "$" + k.Name
		key = append(key, bson.M{"$ifNull": bson.A{ref, nil}})
		tests = append(tests, bson.M{"$in": bson.A{bson.M{"$type": ref}, bson.A{"array", "undefined"}}})
	}
	pipeline := bson.A{
		bson.M{"$project": bson.M{"_id": 0, "key": key, "unchecked": bson.M{"$or": tests}}},
		bson.M{"$facet": bson.M{
			"duplicates": bson.A{
				bson.M{"$match": bson.M{"unchecked": false}},
				bson.M{"$group": bson.M{"_id": "$key", "n": bson.M{"$sum": 1}}},
				bson.M{"$match": bson.M{"n": bson.M{"$gt": 1}}},
				bson.M{"$group": bson.M{"_id": nil, "groups": bson.M{"$sum": 1}, "extra": bson.M{"$sum": bson.M{"$subtract": bson.A{"$n", 1}}}}},
			},
			"unchecked": bson.A{bson.M{"$match": bson.M{"unchecked": true}}, bson.M{"$count": "n"}},
		}},
	}
	cur, err := c.Aggregate(ctx, pipeline, scanOptions())
	if err != nil {
		return 0, 0, 0, err
	}
	var rows []struct {
		Duplicates []struct{ Groups, Extra int64 }
		Unchecked  []struct{ N int64 }
	}
	if err = cur.All(ctx, &rows); err != nil {
		return 0, 0, 0, err
	}
	if len(rows) > 0 {
		if len(rows[0].Duplicates) > 0 {
			groups = rows[0].Duplicates[0].Groups
			extra = rows[0].Duplicates[0].Extra
		}
		if len(rows[0].Unchecked) > 0 {
			unchecked = rows[0].Unchecked[0].N
		}
	}
	return groups, extra, unchecked, nil
}

// A unique multikey index permits the same key several times within one
// document. Count only collisions across different documents and only groups
// containing an array-derived value. Scalar-only groups were counted already.
func multikeyDuplicates(ctx context.Context, c *mongo.Collection, key string) (int64, int64, int64, error) {
	parts := strings.Split(key, ".")
	stages := bson.A{bson.M{"$project": bson.M{
		"root": "$" + parts[0], "sourceType": bson.M{"$type": "$" + key},
	}}}
	path := "root"
	for i, part := range parts {
		if i > 0 {
			path += "." + part
		}
		stages = append(stages, bson.M{"$unwind": bson.M{"path": "$" + path, "preserveNullAndEmptyArrays": true}})
	}
	// Missing/empty, undefined, or a residual nested array cannot be equated
	// with a scalar key. Leave these historical shapes explicitly unverified.
	supported := bson.A{"string", "int", "long", "decimal", "double", "bool", "date", "objectId"}
	stages = append(stages, bson.M{"$project": bson.M{"value": "$" + path,
		"array":     bson.M{"$eq": bson.A{"$sourceType", "array"}},
		"nonScalar": bson.M{"$in": bson.A{"$sourceType", bson.A{"array", "undefined"}}},
		"supported": bson.M{"$in": bson.A{bson.M{"$type": "$" + path}, supported}},
	}}, bson.M{"$facet": bson.M{
		"repeated": bson.A{
			bson.M{"$match": bson.M{"supported": true}},
			bson.M{"$group": bson.M{"_id": bson.M{"key": "$value", "document": "$_id"}, "array": bson.M{"$max": "$array"}}},
			bson.M{"$group": bson.M{"_id": "$_id.key", "documents": bson.M{"$sum": 1}, "array": bson.M{"$max": "$array"}}},
			bson.M{"$match": bson.M{"array": true, "documents": bson.M{"$gt": 1}}},
			bson.M{"$group": bson.M{"_id": nil, "n": bson.M{"$sum": 1}, "excess": bson.M{"$sum": bson.M{"$subtract": bson.A{"$documents", 1}}}}},
		},
		"unverified": bson.A{
			bson.M{"$match": bson.M{"supported": false, "nonScalar": true}},
			bson.M{"$group": bson.M{"_id": "$_id"}},
			bson.M{"$count": "n"},
		},
	}})
	cur, err := c.Aggregate(ctx, stages, scanOptions())
	if err != nil {
		return 0, 0, 0, err
	}
	var rows []struct {
		Repeated   []struct{ N, Excess int64 }
		Unverified []struct{ N int64 }
	}
	if err := cur.All(ctx, &rows); err != nil {
		return 0, 0, 0, err
	}
	var groups, excess, unknown int64
	if len(rows) > 0 && len(rows[0].Repeated) > 0 {
		groups, excess = rows[0].Repeated[0].N, rows[0].Repeated[0].Excess
	}
	if len(rows) > 0 && len(rows[0].Unverified) > 0 {
		unknown = rows[0].Unverified[0].N
	}
	return groups, excess, unknown, nil
}
