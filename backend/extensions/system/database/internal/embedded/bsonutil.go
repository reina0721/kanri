package embedded

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func cloneDoc(doc bson.D) bson.D {
	if doc == nil {
		return nil
	}
	out := make(bson.D, len(doc))
	for i, e := range doc {
		out[i] = bson.E{Key: e.Key, Value: cloneValue(e.Value)}
	}
	return out
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case bson.D:
		return cloneDoc(x)
	case bson.A:
		out := make(bson.A, len(x))
		for i, item := range x {
			out[i] = cloneValue(item)
		}
		return out
	case bson.Binary:
		return bson.Binary{Subtype: x.Subtype, Data: bytes.Clone(x.Data)}
	case []byte:
		return bytes.Clone(x)
	case bson.M:
		out := make(bson.D, 0, len(x))
		for k, val := range x {
			out = append(out, bson.E{Key: k, Value: cloneValue(val)})
		}
		return out
	default:
		return v
	}
}

func docLookup(doc bson.D, key string) (any, bool) {
	for _, e := range doc {
		if e.Key == key {
			return e.Value, true
		}
	}
	return nil, false
}

func docSetTop(doc *bson.D, key string, val any) {
	for i := range *doc {
		if (*doc)[i].Key == key {
			(*doc)[i].Value = val
			return
		}
	}
	*doc = append(*doc, bson.E{Key: key, Value: val})
}

func docDeleteTop(doc *bson.D, key string) {
	for i := range *doc {
		if (*doc)[i].Key == key {
			*doc = slices.Delete(*doc, i, i+1)
			return
		}
	}
}

func asDoc(v any) (bson.D, bool) {
	switch x := v.(type) {
	case bson.D:
		return x, true
	case bson.M:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		out := make(bson.D, 0, len(x))
		for _, k := range keys {
			out = append(out, bson.E{Key: k, Value: x[k]})
		}
		return out, true
	default:
		return nil, false
	}
}

func asArray(v any) (bson.A, bool) {
	switch x := v.(type) {
	case bson.A:
		return x, true
	case []any:
		return bson.A(x), true
	default:
		return nil, false
	}
}

func asString(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

func asInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case float64:
		if !math.IsNaN(x) && !math.IsInf(x, 0) && math.Trunc(x) == x && x >= math.MinInt64 && x <= math.MaxInt64 {
			return int64(x), true
		}
		return 0, false
	default:
		return 0, false
	}
}

func asFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case float64:
		return x, true
	default:
		return 0, false
	}
}

func asBool(v any) (bool, bool) {
	b, ok := v.(bool)
	return b, ok
}

func asDateTime(v any) (bson.DateTime, bool) {
	switch x := v.(type) {
	case bson.DateTime:
		return x, true
	case time.Time:
		return bson.NewDateTimeFromTime(x), true
	default:
		return 0, false
	}
}

func isTruthy(v any) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case int:
		return x != 0
	case int32:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0 && !math.IsNaN(x)
	case bson.Undefined:
		return false
	default:
		return true
	}
}

// canonicalIDKey produces a deterministic byte key for _id values so
// identical values (including cross-type int32/int64/float64 integers) map
// to the same bbolt key while distinct types never collide.
func canonicalIDKey(v any) ([]byte, error) {
	switch x := v.(type) {
	case nil:
		return []byte{0x01}, nil
	case int, int32, int64, float64:
		f, _ := asFloat64(x)
		if i, ok := asInt64(x); ok {
			buf := make([]byte, 9)
			buf[0] = 0x02
			binary.BigEndian.PutUint64(buf[1:], uint64(i)^(1<<63))
			return buf, nil
		}
		buf := make([]byte, 9)
		buf[0] = 0x03
		binary.BigEndian.PutUint64(buf[1:], math.Float64bits(f))
		return buf, nil
	case string:
		buf := make([]byte, 1+len(x))
		buf[0] = 0x04
		copy(buf[1:], x)
		return buf, nil
	case bson.ObjectID:
		buf := make([]byte, 1+len(x))
		buf[0] = 0x05
		copy(buf[1:], x[:])
		return buf, nil
	case bson.Binary:
		buf := make([]byte, 2+len(x.Data))
		buf[0] = 0x06
		buf[1] = x.Subtype
		copy(buf[2:], x.Data)
		return buf, nil
	case bool:
		if x {
			return []byte{0x07, 1}, nil
		}
		return []byte{0x07, 0}, nil
	case bson.DateTime:
		buf := make([]byte, 9)
		buf[0] = 0x08
		binary.BigEndian.PutUint64(buf[1:], uint64(x)^(1<<63))
		return buf, nil
	default:
		raw, err := bson.Marshal(bson.D{{Key: "v", Value: v}})
		if err != nil {
			return nil, fmt.Errorf("encode _id key: %w", err)
		}
		buf := make([]byte, 1+len(raw))
		buf[0] = 0x0f
		copy(buf[1:], raw)
		return buf, nil
	}
}

// extractFieldPaths resolves a MongoDB dot-separated path against a document,
// traversing arrays as MongoDB does. Returns all resolved values and whether
// at least one path segment existed.
func extractFieldPaths(doc bson.D, path string) ([]any, bool) {
	parts := strings.Split(path, ".")
	var results []any
	found := false
	var walk func(curr any, idx int)
	walk = func(curr any, idx int) {
		if idx == len(parts) {
			results = append(results, curr)
			found = true
			return
		}
		part := parts[idx]
		if d, ok := asDoc(curr); ok {
			if val, exists := docLookup(d, part); exists {
				walk(val, idx+1)
			}
			return
		}
		if arr, ok := asArray(curr); ok {
			// Check numeric array index first if part is non-negative integer.
			if n, err := parseArrayIndex(part); err == nil && n >= 0 && n < len(arr) {
				walk(arr[n], idx+1)
			}
			// Also traverse document elements in the array (MongoDB multikey traversal).
			for _, elem := range arr {
				if d, ok := asDoc(elem); ok {
					if val, exists := docLookup(d, part); exists {
						walk(val, idx+1)
					}
				}
			}
		}
	}
	walk(doc, 0)
	return results, found
}

// extractSingleField returns the first value at path without expanding arrays
// at the final segment (used by expressions and sorting).
func extractSingleField(doc bson.D, path string) (any, bool) {
	parts := strings.Split(path, ".")
	var curr any = doc
	for _, part := range parts {
		if d, ok := asDoc(curr); ok {
			val, exists := docLookup(d, part)
			if !exists {
				return nil, false
			}
			curr = val
			continue
		}
		if arr, ok := asArray(curr); ok {
			if n, err := parseArrayIndex(part); err == nil && n >= 0 && n < len(arr) {
				curr = arr[n]
				continue
			}
			// Collect field across array of documents for expression evaluation.
			var collected bson.A
			anyHit := false
			for _, elem := range arr {
				if d, ok := asDoc(elem); ok {
					if val, exists := docLookup(d, part); exists {
						collected = append(collected, val)
						anyHit = true
					}
				}
			}
			if !anyHit {
				return nil, false
			}
			curr = collected
			continue
		}
		return nil, false
	}
	return curr, true
}

func parseArrayIndex(s string) (int, error) {
	if s == "" {
		return -1, fmt.Errorf("empty")
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return -1, fmt.Errorf("non-digit")
		}
		n = n*10 + int(s[i]-'0')
	}
	return n, nil
}

func setFieldPath(doc *bson.D, path string, val any) {
	parts := strings.Split(path, ".")
	if len(parts) == 1 {
		docSetTop(doc, parts[0], cloneValue(val))
		return
	}
	setNested(doc, parts, cloneValue(val))
}

func setNested(doc *bson.D, parts []string, val any) {
	key := parts[0]
	if len(parts) == 1 {
		docSetTop(doc, key, val)
		return
	}
	existing, ok := docLookup(*doc, key)
	if !ok {
		child := bson.D{}
		setNested(&child, parts[1:], val)
		docSetTop(doc, key, child)
		return
	}
	if child, ok := asDoc(existing); ok {
		setNested(&child, parts[1:], val)
		docSetTop(doc, key, child)
		return
	}
	if arr, ok := asArray(existing); ok {
		if idx, err := parseArrayIndex(parts[1]); err == nil && idx >= 0 {
			for len(arr) <= idx {
				arr = append(arr, nil)
			}
			if len(parts) == 2 {
				arr[idx] = val
			} else {
				child, _ := asDoc(arr[idx])
				setNested(&child, parts[2:], val)
				arr[idx] = child
			}
			docSetTop(doc, key, arr)
			return
		}
	}
	child := bson.D{}
	setNested(&child, parts[1:], val)
	docSetTop(doc, key, child)
}

func unsetFieldPath(doc *bson.D, path string) {
	parts := strings.Split(path, ".")
	if len(parts) == 1 {
		docDeleteTop(doc, parts[0])
		return
	}
	unsetNested(doc, parts)
}

func unsetNested(doc *bson.D, parts []string) {
	key := parts[0]
	if len(parts) == 1 {
		docDeleteTop(doc, key)
		return
	}
	existing, ok := docLookup(*doc, key)
	if !ok {
		return
	}
	if child, ok := asDoc(existing); ok {
		unsetNested(&child, parts[1:])
		docSetTop(doc, key, child)
	}
}

// bsonTypeOrder returns MongoDB's BSON type comparison rank.
func bsonTypeOrder(v any) int {
	if v == nil {
		return 2
	}
	switch v.(type) {
	case bson.MinKey:
		return 1
	case bson.Undefined:
		return 2
	case int, int32, int64, float64:
		return 3
	case string:
		return 4
	case bson.D, bson.M:
		return 5
	case bson.A, []any:
		return 6
	case bson.Binary, []byte:
		return 7
	case bson.ObjectID:
		return 8
	case bool:
		return 9
	case bson.DateTime, time.Time:
		return 10
	case bson.Timestamp:
		return 11
	case bson.Regex:
		return 12
	case bson.MaxKey:
		return 99
	default:
		return 50
	}
}

func bsonEqual(a, b any) bool {
	return compareBSONValues(a, b) == 0 && bsonSameEqualityClass(a, b)
}

func bsonSameEqualityClass(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return bsonTypeOrder(a) == bsonTypeOrder(b)
}

// compareBSONValues implements MongoDB BSON value comparison ordering.
func compareBSONValues(a, b any) int {
	oa, ob := bsonTypeOrder(a), bsonTypeOrder(b)
	if oa != ob {
		if oa < ob {
			return -1
		}
		return 1
	}
	if a == nil && b == nil {
		return 0
	}
	switch oa {
	case 3: // numbers
		ia, aInt := asInt64(a)
		ib, bInt := asInt64(b)
		if aInt && bInt {
			if ia < ib {
				return -1
			}
			if ia > ib {
				return 1
			}
			return 0
		}
		fa, _ := asFloat64(a)
		fb, _ := asFloat64(b)
		if math.IsNaN(fa) && math.IsNaN(fb) {
			return 0
		}
		if math.IsNaN(fa) {
			return -1
		}
		if math.IsNaN(fb) {
			return 1
		}
		if fa < fb {
			return -1
		}
		if fa > fb {
			return 1
		}
		return 0
	case 4: // string
		sa, _ := a.(string)
		sb, _ := b.(string)
		return strings.Compare(sa, sb)
	case 5: // document
		da, _ := asDoc(a)
		db, _ := asDoc(b)
		n := min(len(da), len(db))
		for i := 0; i < n; i++ {
			if c := strings.Compare(da[i].Key, db[i].Key); c != 0 {
				return c
			}
			if c := compareBSONValues(da[i].Value, db[i].Value); c != 0 {
				return c
			}
		}
		if len(da) < len(db) {
			return -1
		}
		if len(da) > len(db) {
			return 1
		}
		return 0
	case 6: // array
		aa, _ := asArray(a)
		ab, _ := asArray(b)
		n := min(len(aa), len(ab))
		for i := 0; i < n; i++ {
			if c := compareBSONValues(aa[i], ab[i]); c != 0 {
				return c
			}
		}
		if len(aa) < len(ab) {
			return -1
		}
		if len(aa) > len(ab) {
			return 1
		}
		return 0
	case 7: // binary
		ba := binaryBytes(a)
		bb := binaryBytes(b)
		if len(ba) != len(bb) {
			if len(ba) < len(bb) {
				return -1
			}
			return 1
		}
		return bytes.Compare(ba, bb)
	case 8: // objectID
		ida := a.(bson.ObjectID)
		idb := b.(bson.ObjectID)
		return bytes.Compare(ida[:], idb[:])
	case 9: // bool
		ba, _ := a.(bool)
		bb, _ := b.(bool)
		if ba == bb {
			return 0
		}
		if !ba && bb {
			return -1
		}
		return 1
	case 10: // datetime
		ta, _ := asDateTime(a)
		tb, _ := asDateTime(b)
		if ta < tb {
			return -1
		}
		if ta > tb {
			return 1
		}
		return 0
	case 12: // regex
		ra := a.(bson.Regex)
		rb := b.(bson.Regex)
		if c := strings.Compare(ra.Pattern, rb.Pattern); c != 0 {
			return c
		}
		return strings.Compare(ra.Options, rb.Options)
	default:
		if reflect.DeepEqual(a, b) {
			return 0
		}
		return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
	}
}

func binaryBytes(v any) []byte {
	switch x := v.(type) {
	case bson.Binary:
		return x.Data
	case []byte:
		return x
	default:
		return nil
	}
}

func matchesBSONType(v any, target any) bool {
	if arr, ok := asArray(target); ok {
		for _, item := range arr {
			if matchesBSONType(v, item) {
				return true
			}
		}
		return false
	}
	name, code := bsonTypeInfo(v)
	switch t := target.(type) {
	case string:
		if t == "number" {
			return code == 1 || code == 16 || code == 18 || code == 19
		}
		return name == t
	case int, int32, int64, float64:
		n, ok := asInt64(t)
		return ok && int(n) == code
	default:
		return false
	}
}

func bsonTypeInfo(v any) (string, int) {
	if v == nil {
		return "null", 10
	}
	switch v.(type) {
	case float64:
		return "double", 1
	case string:
		return "string", 2
	case bson.D, bson.M:
		return "object", 3
	case bson.A, []any:
		return "array", 4
	case bson.Binary, []byte:
		return "binData", 5
	case bson.Undefined:
		return "undefined", 6
	case bson.ObjectID:
		return "objectId", 7
	case bool:
		return "bool", 8
	case bson.DateTime, time.Time:
		return "date", 9
	case bson.Regex:
		return "regex", 11
	case int32:
		return "int", 16
	case int:
		return "long", 18
	case int64:
		return "long", 18
	case bson.Timestamp:
		return "timestamp", 17
	case bson.Decimal128:
		return "decimal", 19
	default:
		return "object", 3
	}
}

func sortDocs(docs []bson.D, sortSpec bson.D) {
	if len(sortSpec) == 0 || len(docs) <= 1 {
		return
	}
	slices.SortStableFunc(docs, func(a, b bson.D) int {
		for _, spec := range sortSpec {
			dir := int64(1)
			if n, ok := asInt64(spec.Value); ok && n < 0 {
				dir = -1
			}
			va, _ := extractSingleField(a, spec.Key)
			vb, _ := extractSingleField(b, spec.Key)
			va = sortComparable(va, dir)
			vb = sortComparable(vb, dir)
			if c := compareBSONValues(va, vb); c != 0 {
				if dir < 0 {
					return -c
				}
				return c
			}
		}
		return 0
	})
}

func sortComparable(v any, dir int64) any {
	arr, ok := asArray(v)
	if !ok || len(arr) == 0 {
		return v
	}
	chosen := arr[0]
	for _, elem := range arr[1:] {
		c := compareBSONValues(elem, chosen)
		if (dir >= 0 && c < 0) || (dir < 0 && c > 0) {
			chosen = elem
		}
	}
	return chosen
}

func applyProjection(doc bson.D, proj bson.D) bson.D {
	if len(proj) == 0 {
		return cloneDoc(doc)
	}
	hasInclusion := false
	hasExclusion := false
	includeID := true
	idExplicit := false
	for _, e := range proj {
		truthy := isTruthy(e.Value)
		if e.Key == "_id" {
			includeID = truthy
			idExplicit = true
			continue
		}
		if truthy {
			hasInclusion = true
		} else {
			hasExclusion = true
		}
	}
	if !hasInclusion && !hasExclusion {
		out := cloneDoc(doc)
		if idExplicit && !includeID {
			docDeleteTop(&out, "_id")
		}
		return out
	}
	if hasInclusion {
		out := bson.D{}
		if includeID {
			if id, ok := docLookup(doc, "_id"); ok {
				out = append(out, bson.E{Key: "_id", Value: cloneValue(id)})
			}
		}
		for _, e := range proj {
			if e.Key == "_id" || !isTruthy(e.Value) {
				continue
			}
			if val, ok := extractSingleField(doc, e.Key); ok {
				setFieldPath(&out, e.Key, val)
			}
		}
		return out
	}
	out := cloneDoc(doc)
	if idExplicit && !includeID {
		docDeleteTop(&out, "_id")
	}
	for _, e := range proj {
		if e.Key == "_id" || isTruthy(e.Value) {
			continue
		}
		unsetFieldPath(&out, e.Key)
	}
	return out
}
