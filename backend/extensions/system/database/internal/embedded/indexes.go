package embedded

import (
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type indexDef struct {
	Name                    string `bson:"name"`
	Key                     bson.D `bson:"key"`
	Unique                  bool   `bson:"unique,omitempty"`
	Sparse                  bool   `bson:"sparse,omitempty"`
	ExpireAfterSeconds      *int32 `bson:"expireAfterSeconds,omitempty"`
	PartialFilterExpression bson.D `bson:"partialFilterExpression,omitempty"`
}

func defaultIndexName(key bson.D) string {
	parts := make([]string, 0, len(key))
	for _, e := range key {
		parts = append(parts, fmt.Sprintf("%s_%v", e.Key, e.Value))
	}
	return strings.Join(parts, "_")
}

func defaultIDIndex() indexDef {
	return indexDef{
		Name:   "_id_",
		Key:    bson.D{{Key: "_id", Value: int32(1)}},
		Unique: true,
	}
}

func (idx indexDef) toBSON() bson.D {
	d := bson.D{
		{Key: "v", Value: int32(2)},
		{Key: "key", Value: idx.Key},
		{Key: "name", Value: idx.Name},
	}
	if idx.Unique && idx.Name != "_id_" {
		d = append(d, bson.E{Key: "unique", Value: true})
	}
	if idx.Sparse {
		d = append(d, bson.E{Key: "sparse", Value: true})
	}
	if idx.ExpireAfterSeconds != nil {
		d = append(d, bson.E{Key: "expireAfterSeconds", Value: *idx.ExpireAfterSeconds})
	}
	if len(idx.PartialFilterExpression) > 0 {
		d = append(d, bson.E{Key: "partialFilterExpression", Value: idx.PartialFilterExpression})
	}
	return d
}

func indexKeysMatch(a, b bson.D) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Key != b[i].Key || !bsonEqual(a[i].Value, b[i].Value) {
			return false
		}
	}
	return true
}

func checkUniqueConstraints(
	ns string,
	indexes []indexDef,
	existing map[string]bson.D,
	candidate bson.D,
	excludeIDKey string,
	now bson.DateTime,
) error {
	for _, idx := range indexes {
		if !idx.Unique || idx.Name == "_id_" {
			continue
		}
		candTuples, applicable, err := extractIndexTuples(candidate, idx, now)
		if err != nil {
			return err
		}
		if !applicable || len(candTuples) == 0 {
			continue
		}
		for idKey, doc := range existing {
			if idKey == excludeIDKey {
				continue
			}
			otherTuples, otherApp, err := extractIndexTuples(doc, idx, now)
			if err != nil {
				return err
			}
			if !otherApp {
				continue
			}
			for _, ct := range candTuples {
				for _, ot := range otherTuples {
					if tuplesEqual(ct, ot) {
						return &mongoErr{
							Code:     11000,
							CodeName: "DuplicateKey",
							Message:  fmt.Sprintf("E11000 duplicate key error collection: %s index: %s", ns, idx.Name),
						}
					}
				}
			}
		}
	}
	return nil
}

func extractIndexTuples(doc bson.D, idx indexDef, now bson.DateTime) ([][]any, bool, error) {
	if len(idx.PartialFilterExpression) > 0 {
		ok, err := matchFilter(doc, idx.PartialFilterExpression, now)
		if err != nil || !ok {
			return nil, false, err
		}
	}
	perField := make([][]any, len(idx.Key))
	allMissing := true
	for i, k := range idx.Key {
		vals, exists := extractFieldPaths(doc, k.Key)
		if !exists {
			perField[i] = []any{nil}
			continue
		}
		allMissing = false
		var flat []any
		for _, v := range vals {
			if arr, ok := asArray(v); ok {
				if len(arr) == 0 {
					flat = append(flat, nil)
				} else {
					for _, elem := range arr {
						flat = append(flat, elem)
					}
				}
			} else {
				flat = append(flat, v)
			}
		}
		if len(flat) == 0 {
			flat = []any{nil}
		}
		perField[i] = flat
	}
	if idx.Sparse && allMissing {
		return nil, false, nil
	}

	// Build cartesian product across key fields (handles multikey unique indexes).
	tuples := [][]any{{}}
	for _, choices := range perField {
		next := make([][]any, 0, len(tuples)*len(choices))
		for _, prefix := range tuples {
			for _, ch := range choices {
				row := make([]any, len(prefix)+1)
				copy(row, prefix)
				row[len(prefix)] = ch
				next = append(next, row)
			}
		}
		tuples = next
	}
	return tuples, true, nil
}

func tuplesEqual(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !bsonEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}
