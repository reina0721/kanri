package datastore

import (
	"fmt"
	"reflect"
	"strings"
)

// ApplyUpdate mutates doc in-place according to upd. When isInsert is true, UpdSetOnInsert
// operations are also applied.
func ApplyUpdate(doc map[string]any, upd Update, isInsert bool) error {
	if doc == nil {
		return fmt.Errorf("%w: nil target document", ErrInvalidQuery)
	}
	for _, op := range upd.Ops {
		if err := ValidateFieldPath(op.Field); err != nil {
			return err
		}
		switch op.Op {
		case UpdSet:
			val, err := encodeUpdateValue(op.Value)
			if err != nil {
				return err
			}
			setPath(doc, op.Field, val)
		case UpdSetOnInsert:
			if !isInsert {
				continue
			}
			val, err := encodeUpdateValue(op.Value)
			if err != nil {
				return err
			}
			setPath(doc, op.Field, val)
		case UpdUnset:
			unsetPath(doc, op.Field)
		case UpdInc:
			if err := incPath(doc, op.Field, op.Value); err != nil {
				return err
			}
		case UpdAddToSet:
			val, err := encodeUpdateValue(op.Value)
			if err != nil {
				return err
			}
			addToSetPath(doc, op.Field, val)
		case UpdPull:
			val, err := encodeUpdateValue(op.Value)
			if err != nil {
				return err
			}
			pullPath(doc, op.Field, val)
		default:
			return fmt.Errorf("%w: unknown update op %q", ErrInvalidQuery, op.Op)
		}
	}
	return nil
}

// SeedFromFilter populates equality terms from a filter into a new upsert base document.
func SeedFromFilter(filter Filter) (map[string]any, error) {
	doc := make(map[string]any)
	var walk func(f Filter) error
	walk = func(f Filter) error {
		switch f.Op {
		case OpEq:
			if err := ValidateFieldPath(f.Field); err != nil {
				return err
			}
			val, err := encodeUpdateValue(f.Value)
			if err != nil {
				return err
			}
			setPath(doc, f.Field, val)
		case OpAnd:
			for _, c := range f.Children {
				if err := walk(c); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(filter); err != nil {
		return nil, err
	}
	return doc, nil
}

func encodeUpdateValue(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	return encodeValue(reflect.ValueOf(v))
}

func setPath(doc map[string]any, path string, val any) {
	parts := strings.Split(path, ".")
	cur := doc
	for i := 0; i < len(parts)-1; i++ {
		next, ok := cur[parts[i]].(map[string]any)
		if !ok || next == nil {
			next = make(map[string]any)
			cur[parts[i]] = next
		}
		cur = next
	}
	cur[parts[len(parts)-1]] = val
}

func unsetPath(doc map[string]any, path string) {
	parts := strings.Split(path, ".")
	cur := doc
	for i := 0; i < len(parts)-1; i++ {
		next, ok := cur[parts[i]].(map[string]any)
		if !ok || next == nil {
			return
		}
		cur = next
	}
	delete(cur, parts[len(parts)-1])
}

func getPath(doc map[string]any, path string) (any, bool) {
	parts := strings.Split(path, ".")
	cur := doc
	for i := 0; i < len(parts)-1; i++ {
		next, ok := cur[parts[i]].(map[string]any)
		if !ok || next == nil {
			return nil, false
		}
		cur = next
	}
	v, ok := cur[parts[len(parts)-1]]
	return v, ok
}

func incPath(doc map[string]any, path string, delta any) error {
	existing, ok := getPath(doc, path)
	di, dIsInt, df, dErr := toNumber(delta)
	if dErr != nil {
		return fmt.Errorf("%w: inc delta %v: %v", ErrInvalidQuery, delta, dErr)
	}
	if !ok || existing == nil {
		if dIsInt {
			setPath(doc, path, di)
		} else {
			setPath(doc, path, df)
		}
		return nil
	}
	ei, eIsInt, ef, eErr := toNumber(existing)
	if eErr != nil {
		return fmt.Errorf("%w: cannot increment non-numeric field %q (%T)", ErrInvalidQuery, path, existing)
	}
	if eIsInt && dIsInt {
		setPath(doc, path, ei+di)
		return nil
	}
	setPath(doc, path, ef+df)
	return nil
}

func toNumber(v any) (int64, bool, float64, error) {
	switch x := v.(type) {
	case int:
		return int64(x), true, float64(x), nil
	case int32:
		return int64(x), true, float64(x), nil
	case int64:
		return x, true, float64(x), nil
	case uint:
		return int64(x), true, float64(x), nil
	case uint32:
		return int64(x), true, float64(x), nil
	case uint64:
		return int64(x), true, float64(x), nil
	case float32:
		return 0, false, float64(x), nil
	case float64:
		return 0, false, x, nil
	default:
		return 0, false, 0, fmt.Errorf("not a number: %T", v)
	}
}

func addToSetPath(doc map[string]any, path string, val any) {
	cur, _ := getPath(doc, path)
	slice, _ := cur.([]any)
	for _, existing := range slice {
		if reflect.DeepEqual(existing, val) {
			return
		}
	}
	slice = append(slice, val)
	setPath(doc, path, slice)
}

func pullPath(doc map[string]any, path string, val any) {
	cur, ok := getPath(doc, path)
	if !ok {
		return
	}
	slice, ok := cur.([]any)
	if !ok {
		return
	}
	out := make([]any, 0, len(slice))
	for _, existing := range slice {
		if !reflect.DeepEqual(existing, val) {
			out = append(out, existing)
		}
	}
	setPath(doc, path, out)
}
