package embedded

import (
	"fmt"
	"regexp"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func matchFilter(doc bson.D, filter bson.D, now bson.DateTime) (bool, error) {
	for _, cond := range filter {
		switch cond.Key {
		case "$and":
			arr, ok := asArray(cond.Value)
			if !ok {
				return false, fmt.Errorf("$and must be an array")
			}
			for _, item := range arr {
				sub, ok := asDoc(item)
				if !ok {
					return false, fmt.Errorf("$and element must be a document")
				}
				m, err := matchFilter(doc, sub, now)
				if err != nil || !m {
					return false, err
				}
			}
		case "$or":
			arr, ok := asArray(cond.Value)
			if !ok {
				return false, fmt.Errorf("$or must be an array")
			}
			matched := false
			for _, item := range arr {
				sub, ok := asDoc(item)
				if !ok {
					return false, fmt.Errorf("$or element must be a document")
				}
				m, err := matchFilter(doc, sub, now)
				if err != nil {
					return false, err
				}
				if m {
					matched = true
					break
				}
			}
			if !matched {
				return false, nil
			}
		case "$nor":
			arr, ok := asArray(cond.Value)
			if !ok {
				return false, fmt.Errorf("$nor must be an array")
			}
			for _, item := range arr {
				sub, ok := asDoc(item)
				if !ok {
					return false, fmt.Errorf("$nor element must be a document")
				}
				m, err := matchFilter(doc, sub, now)
				if err != nil {
					return false, err
				}
				if m {
					return false, nil
				}
			}
		case "$expr":
			val, err := evalExpr(doc, cond.Value, now)
			if err != nil {
				return false, err
			}
			if !isTruthy(val) {
				return false, nil
			}
		case "$comment":
			continue
		default:
			ok, err := matchField(doc, cond.Key, cond.Value, now)
			if err != nil || !ok {
				return false, err
			}
		}
	}
	return true, nil
}

func isOperatorDoc(v any) (bson.D, bool) {
	d, ok := asDoc(v)
	if !ok || len(d) == 0 {
		return nil, false
	}
	for _, e := range d {
		if strings.HasPrefix(e.Key, "$") {
			return d, true
		}
	}
	return nil, false
}

func matchField(doc bson.D, field string, expected any, now bson.DateTime) (bool, error) {
	values, exists := extractFieldPaths(doc, field)

	if ops, ok := isOperatorDoc(expected); ok {
		return matchFieldOperators(values, exists, ops, now)
	}
	return matchFieldValue(values, exists, expected)
}

func matchFieldValue(values []any, exists bool, expected any) (bool, error) {
	if rx, ok := expected.(bson.Regex); ok {
		re, err := compileMongoRegex(rx.Pattern, rx.Options)
		if err != nil {
			return false, err
		}
		if !exists {
			return false, nil
		}
		for _, v := range values {
			if matchRegexAgainstValue(re, v) {
				return true, nil
			}
		}
		return false, nil
	}
	if expected == nil {
		if !exists {
			return true, nil
		}
		for _, v := range values {
			if v == nil {
				return true, nil
			}
			if arr, ok := asArray(v); ok {
				for _, elem := range arr {
					if elem == nil {
						return true, nil
					}
				}
			}
		}
		return false, nil
	}
	if !exists {
		return false, nil
	}
	for _, v := range values {
		if bsonEqual(v, expected) {
			return true, nil
		}
		if arr, ok := asArray(v); ok {
			for _, elem := range arr {
				if bsonEqual(elem, expected) {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

func matchFieldOperators(values []any, exists bool, ops bson.D, now bson.DateTime) (bool, error) {
	var regexPattern string
	var regexOptions string
	hasRegex := false

	for _, op := range ops {
		switch op.Key {
		case "$options":
			if s, ok := asString(op.Value); ok {
				regexOptions = s
			}
		case "$regex":
			hasRegex = true
			switch rv := op.Value.(type) {
			case string:
				regexPattern = rv
			case bson.Regex:
				regexPattern = rv.Pattern
				if regexOptions == "" {
					regexOptions = rv.Options
				}
			default:
				return false, fmt.Errorf("$regex must be string or regex")
			}
		}
	}

	for _, op := range ops {
		switch op.Key {
		case "$options":
			continue
		case "$regex":
			re, err := compileMongoRegex(regexPattern, regexOptions)
			if err != nil {
				return false, err
			}
			if !exists {
				return false, nil
			}
			matched := false
			for _, v := range values {
				if matchRegexAgainstValue(re, v) {
					matched = true
					break
				}
			}
			if !matched {
				return false, nil
			}
		case "$exists":
			want := isTruthy(op.Value)
			if exists != want {
				return false, nil
			}
		case "$eq":
			ok, err := matchFieldValue(values, exists, op.Value)
			if err != nil || !ok {
				return false, err
			}
		case "$ne":
			ok, err := matchFieldValue(values, exists, op.Value)
			if err != nil {
				return false, err
			}
			if ok {
				return false, nil
			}
		case "$gt":
			if !matchCompareAny(values, exists, op.Value, func(c int) bool { return c > 0 }) {
				return false, nil
			}
		case "$gte":
			if !matchCompareAny(values, exists, op.Value, func(c int) bool { return c >= 0 }) {
				return false, nil
			}
		case "$lt":
			if !matchCompareAny(values, exists, op.Value, func(c int) bool { return c < 0 }) {
				return false, nil
			}
		case "$lte":
			if !matchCompareAny(values, exists, op.Value, func(c int) bool { return c <= 0 }) {
				return false, nil
			}
		case "$in":
			arr, ok := asArray(op.Value)
			if !ok {
				return false, fmt.Errorf("$in requires an array")
			}
			matched := false
			for _, cand := range arr {
				ok, err := matchFieldValue(values, exists, cand)
				if err != nil {
					return false, err
				}
				if ok {
					matched = true
					break
				}
			}
			if !matched {
				return false, nil
			}
		case "$nin":
			arr, ok := asArray(op.Value)
			if !ok {
				return false, fmt.Errorf("$nin requires an array")
			}
			for _, cand := range arr {
				ok, err := matchFieldValue(values, exists, cand)
				if err != nil {
					return false, err
				}
				if ok {
					return false, nil
				}
			}
		case "$type":
			if !exists {
				return false, nil
			}
			matched := false
			for _, v := range values {
				if matchesBSONType(v, op.Value) {
					matched = true
					break
				}
				if arr, ok := asArray(v); ok {
					for _, elem := range arr {
						if matchesBSONType(elem, op.Value) {
							matched = true
							break
						}
					}
				}
				if matched {
					break
				}
			}
			if !matched {
				return false, nil
			}
		case "$size":
			want, ok := asInt64(op.Value)
			if !ok || !exists {
				return false, nil
			}
			matched := false
			for _, v := range values {
				if arr, ok := asArray(v); ok && int64(len(arr)) == want {
					matched = true
					break
				}
			}
			if !matched {
				return false, nil
			}
		case "$all":
			arr, ok := asArray(op.Value)
			if !ok || !exists {
				return false, nil
			}
			for _, cand := range arr {
				ok, err := matchFieldValue(values, exists, cand)
				if err != nil || !ok {
					return false, err
				}
			}
		case "$elemMatch":
			sub, ok := asDoc(op.Value)
			if !ok || !exists {
				return false, nil
			}
			matched := false
			for _, v := range values {
				arr, isArr := asArray(v)
				if !isArr {
					continue
				}
				for _, elem := range arr {
					if ed, ok := asDoc(elem); ok {
						m, err := matchFilter(ed, sub, now)
						if err != nil {
							return false, err
						}
						if m {
							matched = true
							break
						}
					} else {
						m, err := matchFieldOperators([]any{elem}, true, sub, now)
						if err != nil {
							return false, err
						}
						if m {
							matched = true
							break
						}
					}
				}
				if matched {
					break
				}
			}
			if !matched {
				return false, nil
			}
		case "$not":
			switch nv := op.Value.(type) {
			case bson.Regex:
				ok, err := matchFieldValue(values, exists, nv)
				if err != nil {
					return false, err
				}
				if ok {
					return false, nil
				}
			default:
				subOps, ok := asDoc(op.Value)
				if !ok {
					return false, fmt.Errorf("$not requires operator document or regex")
				}
				m, err := matchFieldOperators(values, exists, subOps, now)
				if err != nil {
					return false, err
				}
				if m {
					return false, nil
				}
			}
		default:
			_ = hasRegex
			return false, fmt.Errorf("unsupported query operator %q", op.Key)
		}
	}
	return true, nil
}

func matchCompareAny(values []any, exists bool, target any, pred func(int) bool) bool {
	if !exists || target == nil {
		return false
	}
	targetOrder := bsonTypeOrder(target)
	check := func(v any) bool {
		if v == nil || bsonTypeOrder(v) != targetOrder {
			return false
		}
		return pred(compareBSONValues(v, target))
	}
	for _, v := range values {
		if check(v) {
			return true
		}
		if arr, ok := asArray(v); ok {
			for _, elem := range arr {
				if check(elem) {
					return true
				}
			}
		}
	}
	return false
}

func compileMongoRegex(pattern, opts string) (*regexp.Regexp, error) {
	var flags strings.Builder
	for _, r := range opts {
		switch r {
		case 'i', 'm', 's':
			flags.WriteRune(r)
		}
	}
	expr := pattern
	if flags.Len() > 0 {
		expr = "(?" + flags.String() + ")" + pattern
	}
	return regexp.Compile(expr)
}

func matchRegexAgainstValue(re *regexp.Regexp, v any) bool {
	if s, ok := asString(v); ok {
		return re.MatchString(s)
	}
	if arr, ok := asArray(v); ok {
		for _, elem := range arr {
			if s, ok := asString(elem); ok && re.MatchString(s) {
				return true
			}
		}
	}
	return false
}

// evalExpr evaluates MongoDB aggregation / $expr / update-pipeline expressions.
func evalExpr(doc bson.D, expr any, now bson.DateTime) (any, error) {
	switch e := expr.(type) {
	case string:
		if e == "$$NOW" {
			return now, nil
		}
		if strings.HasPrefix(e, "$$") {
			return nil, fmt.Errorf("unsupported system variable %q", e)
		}
		if strings.HasPrefix(e, "$") {
			val, ok := extractSingleField(doc, strings.TrimPrefix(e, "$"))
			if !ok {
				return nil, nil
			}
			return val, nil
		}
		return e, nil
	case bson.A:
		out := make(bson.A, len(e))
		for i, item := range e {
			v, err := evalExpr(doc, item, now)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	case bson.D:
		if len(e) == 1 && strings.HasPrefix(e[0].Key, "$") {
			return evalOperatorExpr(doc, e[0].Key, e[0].Value, now)
		}
		out := make(bson.D, len(e))
		for i, item := range e {
			v, err := evalExpr(doc, item.Value, now)
			if err != nil {
				return nil, err
			}
			out[i] = bson.E{Key: item.Key, Value: v}
		}
		return out, nil
	case bson.M:
		d, _ := asDoc(e)
		return evalExpr(doc, d, now)
	default:
		return expr, nil
	}
}

func evalOperatorExpr(doc bson.D, op string, arg any, now bson.DateTime) (any, error) {
	switch op {
	case "$literal":
		return cloneValue(arg), nil
	case "$eq", "$ne", "$gt", "$gte", "$lt", "$lte":
		args, ok := asArray(arg)
		if !ok || len(args) != 2 {
			return nil, fmt.Errorf("%s requires 2 arguments", op)
		}
		lhs, err := evalExpr(doc, args[0], now)
		if err != nil {
			return nil, err
		}
		rhs, err := evalExpr(doc, args[1], now)
		if err != nil {
			return nil, err
		}
		c := compareBSONValues(lhs, rhs)
		switch op {
		case "$eq":
			return bsonEqual(lhs, rhs), nil
		case "$ne":
			return !bsonEqual(lhs, rhs), nil
		case "$gt":
			return c > 0, nil
		case "$gte":
			return c >= 0, nil
		case "$lt":
			return c < 0, nil
		case "$lte":
			return c <= 0, nil
		default:
			return false, nil
		}
	case "$and":
		args, ok := asArray(arg)
		if !ok {
			return nil, fmt.Errorf("$and requires array")
		}
		for _, item := range args {
			v, err := evalExpr(doc, item, now)
			if err != nil {
				return nil, err
			}
			if !isTruthy(v) {
				return false, nil
			}
		}
		return true, nil
	case "$or":
		args, ok := asArray(arg)
		if !ok {
			return nil, fmt.Errorf("$or requires array")
		}
		for _, item := range args {
			v, err := evalExpr(doc, item, now)
			if err != nil {
				return nil, err
			}
			if isTruthy(v) {
				return true, nil
			}
		}
		return false, nil
	case "$not":
		if arr, ok := asArray(arg); ok && len(arr) == 1 {
			arg = arr[0]
		}
		v, err := evalExpr(doc, arg, now)
		if err != nil {
			return nil, err
		}
		return !isTruthy(v), nil
	case "$ifNull":
		args, ok := asArray(arg)
		if !ok || len(args) < 2 {
			return nil, fmt.Errorf("$ifNull requires >=2 arguments")
		}
		for i := 0; i < len(args)-1; i++ {
			v, err := evalExpr(doc, args[i], now)
			if err != nil {
				return nil, err
			}
			if v != nil {
				return v, nil
			}
		}
		return evalExpr(doc, args[len(args)-1], now)
	case "$cond":
		var ifExpr, thenExpr, elseExpr any
		if arr, ok := asArray(arg); ok && len(arr) == 3 {
			ifExpr, thenExpr, elseExpr = arr[0], arr[1], arr[2]
		} else if d, ok := asDoc(arg); ok {
			ifExpr, _ = docLookup(d, "if")
			thenExpr, _ = docLookup(d, "then")
			elseExpr, _ = docLookup(d, "else")
		} else {
			return nil, fmt.Errorf("$cond requires [if, then, else] or {if, then, else}")
		}
		condVal, err := evalExpr(doc, ifExpr, now)
		if err != nil {
			return nil, err
		}
		if isTruthy(condVal) {
			return evalExpr(doc, thenExpr, now)
		}
		return evalExpr(doc, elseExpr, now)
	case "$switch":
		d, ok := asDoc(arg)
		if !ok {
			return nil, fmt.Errorf("$switch requires object")
		}
		branchesRaw, _ := docLookup(d, "branches")
		branches, _ := asArray(branchesRaw)
		for _, b := range branches {
			bd, ok := asDoc(b)
			if !ok {
				continue
			}
			caseExpr, _ := docLookup(bd, "case")
			thenExpr, _ := docLookup(bd, "then")
			cv, err := evalExpr(doc, caseExpr, now)
			if err != nil {
				return nil, err
			}
			if isTruthy(cv) {
				return evalExpr(doc, thenExpr, now)
			}
		}
		if defExpr, hasDef := docLookup(d, "default"); hasDef {
			return evalExpr(doc, defExpr, now)
		}
		return nil, nil
	case "$add":
		args, ok := asArray(arg)
		if !ok {
			return nil, fmt.Errorf("$add requires array")
		}
		var hasDate bool
		var dateVal int64
		var intSum int64
		var floatSum float64
		isFloat := false
		for _, item := range args {
			v, err := evalExpr(doc, item, now)
			if err != nil {
				return nil, err
			}
			if v == nil {
				return nil, nil
			}
			if dt, ok := asDateTime(v); ok {
				hasDate = true
				dateVal += int64(dt)
				continue
			}
			if iv, ok := asInt64(v); ok && !isFloat {
				intSum += iv
				continue
			}
			fv, ok := asFloat64(v)
			if !ok {
				return nil, fmt.Errorf("$add operand must be numeric or date")
			}
			if !isFloat {
				floatSum = float64(intSum)
				isFloat = true
			}
			floatSum += fv
		}
		if hasDate {
			if isFloat {
				return bson.DateTime(dateVal + int64(floatSum)), nil
			}
			return bson.DateTime(dateVal + intSum), nil
		}
		if isFloat {
			return floatSum, nil
		}
		return intSum, nil
	case "$subtract":
		args, ok := asArray(arg)
		if !ok || len(args) != 2 {
			return nil, fmt.Errorf("$subtract requires 2 arguments")
		}
		lhs, err := evalExpr(doc, args[0], now)
		if err != nil {
			return nil, err
		}
		rhs, err := evalExpr(doc, args[1], now)
		if err != nil {
			return nil, err
		}
		if lhs == nil || rhs == nil {
			return nil, nil
		}
		if dtL, ok := asDateTime(lhs); ok {
			if dtR, ok := asDateTime(rhs); ok {
				return int64(dtL) - int64(dtR), nil
			}
			if iv, ok := asInt64(rhs); ok {
				return bson.DateTime(int64(dtL) - iv), nil
			}
			if fv, ok := asFloat64(rhs); ok {
				return bson.DateTime(int64(dtL) - int64(fv)), nil
			}
		}
		if il, ok := asInt64(lhs); ok {
			if ir, ok := asInt64(rhs); ok {
				return il - ir, nil
			}
		}
		fl, okL := asFloat64(lhs)
		fr, okR := asFloat64(rhs)
		if !okL || !okR {
			return nil, fmt.Errorf("$subtract operands must be numeric or date")
		}
		return fl - fr, nil
	case "$size":
		v, err := evalExpr(doc, arg, now)
		if err != nil {
			return nil, err
		}
		arr, ok := asArray(v)
		if !ok {
			return int32(0), nil
		}
		return int32(len(arr)), nil
	case "$type":
		v, err := evalExpr(doc, arg, now)
		if err != nil {
			return nil, err
		}
		if v == nil {
			return "missing", nil
		}
		name, _ := bsonTypeInfo(v)
		return name, nil
	case "$isArray":
		v, err := evalExpr(doc, arg, now)
		if err != nil {
			return nil, err
		}
		_, ok := asArray(v)
		return ok, nil
	case "$in":
		args, ok := asArray(arg)
		if !ok || len(args) != 2 {
			return nil, fmt.Errorf("$in expression requires 2 arguments")
		}
		needle, err := evalExpr(doc, args[0], now)
		if err != nil {
			return nil, err
		}
		haystackRaw, err := evalExpr(doc, args[1], now)
		if err != nil {
			return nil, err
		}
		haystack, ok := asArray(haystackRaw)
		if !ok {
			return false, nil
		}
		for _, item := range haystack {
			if bsonEqual(needle, item) {
				return true, nil
			}
		}
		return false, nil
	case "$max":
		args, ok := asArray(arg)
		if !ok {
			return evalExpr(doc, arg, now)
		}
		var best any
		hasBest := false
		for _, item := range args {
			v, err := evalExpr(doc, item, now)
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
		args, ok := asArray(arg)
		if !ok {
			return evalExpr(doc, arg, now)
		}
		var best any
		hasBest := false
		for _, item := range args {
			v, err := evalExpr(doc, item, now)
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
	case "$concat":
		args, ok := asArray(arg)
		if !ok {
			return nil, fmt.Errorf("$concat requires array")
		}
		var sb strings.Builder
		for _, item := range args {
			v, err := evalExpr(doc, item, now)
			if err != nil {
				return nil, err
			}
			if v == nil {
				return nil, nil
			}
			s, ok := asString(v)
			if !ok {
				return nil, fmt.Errorf("$concat requires strings")
			}
			sb.WriteString(s)
		}
		return sb.String(), nil
	default:
		return nil, fmt.Errorf("unsupported expression operator %q", op)
	}
}
