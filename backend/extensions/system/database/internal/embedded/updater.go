package embedded

import (
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func seedUpsertDoc(filter bson.D) bson.D {
	doc := bson.D{}
	for _, cond := range filter {
		if strings.HasPrefix(cond.Key, "$") {
			continue
		}
		if ops, ok := isOperatorDoc(cond.Value); ok {
			if eqVal, hasEq := docLookup(ops, "$eq"); hasEq {
				setFieldPath(&doc, cond.Key, eqVal)
			}
			continue
		}
		if _, isRegex := cond.Value.(bson.Regex); isRegex {
			continue
		}
		setFieldPath(&doc, cond.Key, cond.Value)
	}
	return doc
}

func applyUpdate(existing bson.D, update any, isInsert bool, now bson.DateTime) (bson.D, error) {
	// Pipeline update: array of stages like [{$set: ...}, {$unset: ...}]
	if stages, ok := asArray(update); ok {
		doc := cloneDoc(existing)
		for _, rawStage := range stages {
			stage, ok := asDoc(rawStage)
			if !ok || len(stage) == 0 {
				return nil, fmt.Errorf("invalid update pipeline stage")
			}
			switch stage[0].Key {
			case "$set", "$addFields":
				fields, ok := asDoc(stage[0].Value)
				if !ok {
					return nil, fmt.Errorf("$set stage requires document")
				}
				snapshot := cloneDoc(doc)
				for _, f := range fields {
					val, err := evalExpr(snapshot, f.Value, now)
					if err != nil {
						return nil, err
					}
					setFieldPath(&doc, f.Key, val)
				}
			case "$unset":
				switch u := stage[0].Value.(type) {
				case string:
					unsetFieldPath(&doc, u)
				case bson.A:
					for _, item := range u {
						if p, ok := asString(item); ok {
							unsetFieldPath(&doc, p)
						}
					}
				}
			case "$replaceRoot", "$replaceWith":
				val, err := evalExpr(doc, stage[0].Value, now)
				if err != nil {
					return nil, err
				}
				if d, ok := asDoc(val); ok {
					if stage[0].Key == "$replaceRoot" {
						if nr, has := docLookup(d, "newRoot"); has {
							if nd, ok := asDoc(nr); ok {
								d = nd
							}
						}
					}
					doc = cloneDoc(d)
				}
			default:
				return nil, fmt.Errorf("unsupported update pipeline stage %q", stage[0].Key)
			}
		}
		ensureID(&doc, existing)
		return doc, nil
	}

	updDoc, ok := asDoc(update)
	if !ok {
		return nil, fmt.Errorf("update specification must be a document or pipeline")
	}

	// Replacement document (no $ operators).
	if len(updDoc) == 0 || !strings.HasPrefix(updDoc[0].Key, "$") {
		out := cloneDoc(updDoc)
		ensureID(&out, existing)
		return out, nil
	}

	doc := cloneDoc(existing)
	for _, op := range updDoc {
		switch op.Key {
		case "$set":
			fields, ok := asDoc(op.Value)
			if !ok {
				return nil, fmt.Errorf("$set requires document")
			}
			for _, f := range fields {
				setFieldPath(&doc, f.Key, f.Value)
			}
		case "$setOnInsert":
			if !isInsert {
				continue
			}
			fields, ok := asDoc(op.Value)
			if !ok {
				return nil, fmt.Errorf("$setOnInsert requires document")
			}
			for _, f := range fields {
				setFieldPath(&doc, f.Key, f.Value)
			}
		case "$unset":
			fields, ok := asDoc(op.Value)
			if !ok {
				return nil, fmt.Errorf("$unset requires document")
			}
			for _, f := range fields {
				unsetFieldPath(&doc, f.Key)
			}
		case "$inc":
			fields, ok := asDoc(op.Value)
			if !ok {
				return nil, fmt.Errorf("$inc requires document")
			}
			for _, f := range fields {
				cur, exists := extractSingleField(doc, f.Key)
				if !exists || cur == nil {
					setFieldPath(&doc, f.Key, f.Value)
					continue
				}
				next, err := addNumbers(cur, f.Value)
				if err != nil {
					return nil, err
				}
				setFieldPath(&doc, f.Key, next)
			}
		case "$currentDate":
			fields, ok := asDoc(op.Value)
			if !ok {
				return nil, fmt.Errorf("$currentDate requires document")
			}
			for _, f := range fields {
				setFieldPath(&doc, f.Key, now)
			}
		case "$max":
			fields, ok := asDoc(op.Value)
			if !ok {
				return nil, fmt.Errorf("$max requires document")
			}
			for _, f := range fields {
				cur, exists := extractSingleField(doc, f.Key)
				if !exists || cur == nil || compareBSONValues(f.Value, cur) > 0 {
					setFieldPath(&doc, f.Key, f.Value)
				}
			}
		case "$min":
			fields, ok := asDoc(op.Value)
			if !ok {
				return nil, fmt.Errorf("$min requires document")
			}
			for _, f := range fields {
				cur, exists := extractSingleField(doc, f.Key)
				if !exists || cur == nil || compareBSONValues(f.Value, cur) < 0 {
					setFieldPath(&doc, f.Key, f.Value)
				}
			}
		case "$addToSet":
			fields, ok := asDoc(op.Value)
			if !ok {
				return nil, fmt.Errorf("$addToSet requires document")
			}
			for _, f := range fields {
				cur, exists := extractSingleField(doc, f.Key)
				var arr bson.A
				if exists && cur != nil {
					a, ok := asArray(cur)
					if !ok {
						return nil, fmt.Errorf("$addToSet target %q is not an array", f.Key)
					}
					arr = cloneValue(a).(bson.A)
				}
				items := bson.A{f.Value}
				if d, ok := asDoc(f.Value); ok {
					if each, hasEach := docLookup(d, "$each"); hasEach {
						if ea, ok := asArray(each); ok {
							items = ea
						}
					}
				}
				for _, item := range items {
					present := false
					for _, existingItem := range arr {
						if bsonEqual(existingItem, item) {
							present = true
							break
						}
					}
					if !present {
						arr = append(arr, cloneValue(item))
					}
				}
				setFieldPath(&doc, f.Key, arr)
			}
		case "$push":
			fields, ok := asDoc(op.Value)
			if !ok {
				return nil, fmt.Errorf("$push requires document")
			}
			for _, f := range fields {
				cur, exists := extractSingleField(doc, f.Key)
				var arr bson.A
				if exists && cur != nil {
					a, ok := asArray(cur)
					if !ok {
						return nil, fmt.Errorf("$push target %q is not an array", f.Key)
					}
					arr = cloneValue(a).(bson.A)
				}
				items := bson.A{f.Value}
				if d, ok := asDoc(f.Value); ok {
					if each, hasEach := docLookup(d, "$each"); hasEach {
						if ea, ok := asArray(each); ok {
							items = ea
						}
					}
				}
				for _, item := range items {
					arr = append(arr, cloneValue(item))
				}
				setFieldPath(&doc, f.Key, arr)
			}
		case "$pull":
			fields, ok := asDoc(op.Value)
			if !ok {
				return nil, fmt.Errorf("$pull requires document")
			}
			for _, f := range fields {
				cur, exists := extractSingleField(doc, f.Key)
				if !exists || cur == nil {
					continue
				}
				arr, ok := asArray(cur)
				if !ok {
					continue
				}
				kept := make(bson.A, 0, len(arr))
				for _, elem := range arr {
					remove, err := pullMatches(elem, f.Value, now)
					if err != nil {
						return nil, err
					}
					if !remove {
						kept = append(kept, cloneValue(elem))
					}
				}
				setFieldPath(&doc, f.Key, kept)
			}
		case "$rename":
			fields, ok := asDoc(op.Value)
			if !ok {
				return nil, fmt.Errorf("$rename requires document")
			}
			for _, f := range fields {
				dst, ok := asString(f.Value)
				if !ok {
					continue
				}
				if val, exists := extractSingleField(doc, f.Key); exists {
					unsetFieldPath(&doc, f.Key)
					setFieldPath(&doc, dst, val)
				}
			}
		default:
			return nil, fmt.Errorf("unsupported update operator %q", op.Key)
		}
	}
	ensureID(&doc, existing)
	return doc, nil
}

func pullMatches(elem any, cond any, now bson.DateTime) (bool, error) {
	if ops, ok := isOperatorDoc(cond); ok {
		return matchFieldOperators([]any{elem}, true, ops, now)
	}
	if subDoc, ok := asDoc(cond); ok {
		if ed, isDoc := asDoc(elem); isDoc {
			return matchFilter(ed, subDoc, now)
		}
	}
	return bsonEqual(elem, cond), nil
}

func addNumbers(cur, delta any) (any, error) {
	if ci, okC := cur.(int32); okC {
		if di, okD := delta.(int32); okD {
			return ci + di, nil
		}
	}
	if ci, okC := asInt64(cur); okC {
		if di, okD := asInt64(delta); okD {
			return ci + di, nil
		}
	}
	cf, okC := asFloat64(cur)
	df, okD := asFloat64(delta)
	if !okC || !okD {
		return nil, fmt.Errorf("$inc requires numeric operands")
	}
	return cf + df, nil
}

func ensureID(doc *bson.D, existing bson.D) {
	if _, has := docLookup(*doc, "_id"); has {
		return
	}
	if id, has := docLookup(existing, "_id"); has {
		*doc = append(bson.D{{Key: "_id", Value: cloneValue(id)}}, *doc...)
		return
	}
	*doc = append(bson.D{{Key: "_id", Value: bson.NewObjectID()}}, *doc...)
}
