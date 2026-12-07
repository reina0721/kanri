package embedded

import (
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func runAggregate(
	docs []bson.D,
	pipeline bson.A,
	lookupFn func(coll string) ([]bson.D, error),
	now bson.DateTime,
) ([]bson.D, error) {
	current := make([]bson.D, len(docs))
	for i, d := range docs {
		current[i] = cloneDoc(d)
	}

	for _, rawStage := range pipeline {
		stage, ok := asDoc(rawStage)
		if !ok || len(stage) == 0 {
			return nil, fmt.Errorf("aggregation stage must be a document")
		}
		op := stage[0].Key
		arg := stage[0].Value
		switch op {
		case "$match":
			filter, ok := asDoc(arg)
			if !ok {
				return nil, fmt.Errorf("$match requires a document")
			}
			next := make([]bson.D, 0, len(current))
			for _, d := range current {
				m, err := matchFilter(d, filter, now)
				if err != nil {
					return nil, err
				}
				if m {
					next = append(next, d)
				}
			}
			current = next

		case "$sort":
			spec, ok := asDoc(arg)
			if !ok {
				return nil, fmt.Errorf("$sort requires a document")
			}
			sortDocs(current, spec)

		case "$skip":
			n, ok := asInt64(arg)
			if !ok || n < 0 {
				return nil, fmt.Errorf("$skip requires non-negative integer")
			}
			if int(n) >= len(current) {
				current = nil
			} else {
				current = current[n:]
			}

		case "$limit":
			n, ok := asInt64(arg)
			if !ok || n < 0 {
				return nil, fmt.Errorf("$limit requires non-negative integer")
			}
			if int(n) < len(current) {
				current = current[:n]
			}

		case "$set", "$addFields":
			fields, ok := asDoc(arg)
			if !ok {
				return nil, fmt.Errorf("%s requires a document", op)
			}
			for i := range current {
				snap := cloneDoc(current[i])
				for _, f := range fields {
					val, err := evalExpr(snap, f.Value, now)
					if err != nil {
						return nil, err
					}
					setFieldPath(&current[i], f.Key, val)
				}
			}

		case "$unset":
			var paths []string
			switch u := arg.(type) {
			case string:
				paths = []string{u}
			case bson.A:
				for _, item := range u {
					if s, ok := asString(item); ok {
						paths = append(paths, s)
					}
				}
			}
			for i := range current {
				for _, p := range paths {
					unsetFieldPath(&current[i], p)
				}
			}

		case "$project":
			spec, ok := asDoc(arg)
			if !ok {
				return nil, fmt.Errorf("$project requires a document")
			}
			next := make([]bson.D, 0, len(current))
			for _, d := range current {
				out, err := applyAggregateProject(d, spec, now)
				if err != nil {
					return nil, err
				}
				next = append(next, out)
			}
			current = next

		case "$unwind":
			var path string
			var preserve bool
			switch u := arg.(type) {
			case string:
				path = strings.TrimPrefix(u, "$")
			case bson.D:
				if p, ok := docLookup(u, "path"); ok {
					if s, ok := asString(p); ok {
						path = strings.TrimPrefix(s, "$")
					}
				}
				if pr, ok := docLookup(u, "preserveNullAndEmptyArrays"); ok {
					preserve = isTruthy(pr)
				}
			case bson.M:
				ud, _ := asDoc(u)
				if p, ok := docLookup(ud, "path"); ok {
					if s, ok := asString(p); ok {
						path = strings.TrimPrefix(s, "$")
					}
				}
				if pr, ok := docLookup(ud, "preserveNullAndEmptyArrays"); ok {
					preserve = isTruthy(pr)
				}
			default:
				return nil, fmt.Errorf("invalid $unwind specification")
			}
			next := make([]bson.D, 0, len(current))
			for _, d := range current {
				val, exists := extractSingleField(d, path)
				if !exists || val == nil {
					if preserve {
						next = append(next, cloneDoc(d))
					}
					continue
				}
				arr, isArr := asArray(val)
				if !isArr {
					next = append(next, cloneDoc(d))
					continue
				}
				if len(arr) == 0 {
					if preserve {
						c := cloneDoc(d)
						unsetFieldPath(&c, path)
						next = append(next, c)
					}
					continue
				}
				for _, elem := range arr {
					c := cloneDoc(d)
					setFieldPath(&c, path, elem)
					next = append(next, c)
				}
			}
			current = next

		case "$lookup":
			spec, ok := asDoc(arg)
			if !ok {
				return nil, fmt.Errorf("$lookup requires a document")
			}
			fromRaw, _ := docLookup(spec, "from")
			localRaw, _ := docLookup(spec, "localField")
			foreignRaw, _ := docLookup(spec, "foreignField")
			asRaw, _ := docLookup(spec, "as")
			from, _ := asString(fromRaw)
			localField, _ := asString(localRaw)
			foreignField, _ := asString(foreignRaw)
			asField, _ := asString(asRaw)
			foreignDocs, err := lookupFn(from)
			if err != nil {
				return nil, err
			}
			for i := range current {
				localVals := flattenFieldValues(current[i], localField)
				matched := bson.A{}
				for _, fd := range foreignDocs {
					foreignVals := flattenFieldValues(fd, foreignField)
					if valuesIntersect(localVals, foreignVals) {
						matched = append(matched, cloneDoc(fd))
					}
				}
				setFieldPath(&current[i], asField, matched)
			}

		case "$group":
			spec, ok := asDoc(arg)
			if !ok {
				return nil, fmt.Errorf("$group requires a document")
			}
			grouped, err := runGroupStage(current, spec, now)
			if err != nil {
				return nil, err
			}
			current = grouped

		case "$facet":
			spec, ok := asDoc(arg)
			if !ok {
				return nil, fmt.Errorf("$facet requires a document")
			}
			out := bson.D{}
			for _, f := range spec {
				subPipe, ok := asArray(f.Value)
				if !ok {
					return nil, fmt.Errorf("$facet pipeline for %q must be array", f.Key)
				}
				res, err := runAggregate(current, subPipe, lookupFn, now)
				if err != nil {
					return nil, err
				}
				arr := make(bson.A, len(res))
				for i, d := range res {
					arr[i] = d
				}
				out = append(out, bson.E{Key: f.Key, Value: arr})
			}
			current = []bson.D{out}

		case "$count":
			field, ok := asString(arg)
			if !ok || field == "" {
				return nil, fmt.Errorf("$count requires field name")
			}
			if len(current) == 0 {
				current = nil
			} else {
				current = []bson.D{{{Key: field, Value: int32(len(current))}}}
			}

		default:
			return nil, fmt.Errorf("unsupported aggregation stage %q", op)
		}
	}

	return current, nil
}

func flattenFieldValues(doc bson.D, path string) []any {
	raw, exists := extractFieldPaths(doc, path)
	if !exists {
		return []any{nil}
	}
	var out []any
	for _, v := range raw {
		if arr, ok := asArray(v); ok {
			for _, elem := range arr {
				out = append(out, elem)
			}
		} else {
			out = append(out, v)
		}
	}
	return out
}

func valuesIntersect(a, b []any) bool {
	for _, va := range a {
		for _, vb := range b {
			if bsonEqual(va, vb) {
				return true
			}
		}
	}
	return false
}

func applyAggregateProject(doc bson.D, spec bson.D, now bson.DateTime) (bson.D, error) {
	isPureExclusion := true
	includeID := true
	idExplicit := false
	for _, e := range spec {
		if e.Key == "_id" {
			idExplicit = true
			if n, ok := asInt64(e.Value); ok && n == 0 {
				includeID = false
			} else if b, ok := asBool(e.Value); ok && !b {
				includeID = false
			}
			continue
		}
		if n, ok := asInt64(e.Value); ok && n == 0 {
			continue
		}
		if b, ok := asBool(e.Value); ok && !b {
			continue
		}
		isPureExclusion = false
	}
	if isPureExclusion {
		out := cloneDoc(doc)
		if idExplicit && !includeID {
			docDeleteTop(&out, "_id")
		}
		for _, e := range spec {
			if e.Key == "_id" {
				continue
			}
			unsetFieldPath(&out, e.Key)
		}
		return out, nil
	}

	out := bson.D{}
	if includeID {
		if idVal, has := docLookup(doc, "_id"); has {
			out = append(out, bson.E{Key: "_id", Value: cloneValue(idVal)})
		}
	}
	for _, e := range spec {
		if e.Key == "_id" {
			continue
		}
		if n, ok := asInt64(e.Value); ok {
			if n != 0 {
				if val, exists := extractSingleField(doc, e.Key); exists {
					setFieldPath(&out, e.Key, val)
				}
			}
			continue
		}
		if b, ok := asBool(e.Value); ok {
			if b {
				if val, exists := extractSingleField(doc, e.Key); exists {
					setFieldPath(&out, e.Key, val)
				}
			}
			continue
		}
		val, err := evalExpr(doc, e.Value, now)
		if err != nil {
			return nil, err
		}
		setFieldPath(&out, e.Key, val)
	}
	return out, nil
}

type groupBucket struct {
	id   any
	docs []bson.D
}

func runGroupStage(docs []bson.D, spec bson.D, now bson.DateTime) ([]bson.D, error) {
	idExpr, _ := docLookup(spec, "_id")
	var buckets []*groupBucket
	indexByKey := make(map[string]int)

	for _, d := range docs {
		idVal, err := evalExpr(d, idExpr, now)
		if err != nil {
			return nil, err
		}
		kBytes, err := canonicalIDKey(idVal)
		if err != nil {
			return nil, err
		}
		k := string(kBytes)
		idx, ok := indexByKey[k]
		if !ok {
			idx = len(buckets)
			indexByKey[k] = idx
			buckets = append(buckets, &groupBucket{id: idVal})
		}
		buckets[idx].docs = append(buckets[idx].docs, d)
	}

	out := make([]bson.D, 0, len(buckets))
	for _, b := range buckets {
		res := bson.D{{Key: "_id", Value: cloneValue(b.id)}}
		for _, acc := range spec {
			if acc.Key == "_id" {
				continue
			}
			accDoc, ok := asDoc(acc.Value)
			if !ok || len(accDoc) == 0 {
				return nil, fmt.Errorf("$group accumulator for %q must be object", acc.Key)
			}
			val, err := evalAccumulator(accDoc[0].Key, accDoc[0].Value, b.docs, now)
			if err != nil {
				return nil, err
			}
			res = append(res, bson.E{Key: acc.Key, Value: val})
		}
		out = append(out, res)
	}
	return out, nil
}

func evalAccumulator(op string, expr any, docs []bson.D, now bson.DateTime) (any, error) {
	switch op {
	case "$sum":
		var intSum int64
		var floatSum float64
		isFloat := false
		for _, d := range docs {
			v, err := evalExpr(d, expr, now)
			if err != nil {
				return nil, err
			}
			if v == nil {
				continue
			}
			if iv, ok := asInt64(v); ok && !isFloat {
				intSum += iv
				continue
			}
			if fv, ok := asFloat64(v); ok {
				if !isFloat {
					floatSum = float64(intSum)
					isFloat = true
				}
				floatSum += fv
			}
		}
		if isFloat {
			return floatSum, nil
		}
		return intSum, nil
	case "$first":
		if len(docs) == 0 {
			return nil, nil
		}
		return evalExpr(docs[0], expr, now)
	case "$last":
		if len(docs) == 0 {
			return nil, nil
		}
		return evalExpr(docs[len(docs)-1], expr, now)
	case "$max":
		var best any
		hasBest := false
		for _, d := range docs {
			v, err := evalExpr(d, expr, now)
			if err != nil {
				return nil, err
			}
			if v == nil {
				continue
			}
			if !hasBest || compareBSONValues(v, best) > 0 {
				best = v
				hasBest = true
			}
		}
		return best, nil
	case "$min":
		var best any
		hasBest := false
		for _, d := range docs {
			v, err := evalExpr(d, expr, now)
			if err != nil {
				return nil, err
			}
			if v == nil {
				continue
			}
			if !hasBest || compareBSONValues(v, best) < 0 {
				best = v
				hasBest = true
			}
		}
		return best, nil
	case "$push":
		arr := make(bson.A, 0, len(docs))
		for _, d := range docs {
			v, err := evalExpr(d, expr, now)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		return arr, nil
	case "$addToSet":
		arr := bson.A{}
		for _, d := range docs {
			v, err := evalExpr(d, expr, now)
			if err != nil {
				return nil, err
			}
			present := false
			for _, e := range arr {
				if bsonEqual(e, v) {
					present = true
					break
				}
			}
			if !present {
				arr = append(arr, v)
			}
		}
		return arr, nil
	default:
		return nil, fmt.Errorf("unsupported $group accumulator %q", op)
	}
}
