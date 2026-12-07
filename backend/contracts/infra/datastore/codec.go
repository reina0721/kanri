package datastore

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// CanonicalTimeFormat is a fixed-width 30-character UTC RFC3339 format with 9 fractional digits.
// Because its width is constant and always in UTC, lexicographical ordering in SQLite TEXT and
// PostgreSQL JSONB matches chronological ordering identically.
const CanonicalTimeFormat = "2006-01-02T15:04:05.000000000Z"

// FormatCanonicalTime converts t into the canonical fixed-width UTC timestamp string.
func FormatCanonicalTime(t time.Time) string {
	return t.UTC().Format(CanonicalTimeFormat)
}

// ParseCanonicalTime parses either CanonicalTimeFormat or standard RFC3339/RFC3339Nano timestamps.
func ParseCanonicalTime(s string) (time.Time, bool) {
	if len(s) < 20 {
		return time.Time{}, false
	}
	if len(s) == len(CanonicalTimeFormat) && s[10] == 'T' && s[len(s)-1] == 'Z' {
		if t, err := time.Parse(CanonicalTimeFormat, s); err == nil {
			return t.UTC(), true
		}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), true
	}
	return time.Time{}, false
}

var timeType = reflect.TypeOf(time.Time{})

// EncodeDocument converts any Go struct or map into a normalized map[string]any using
// `json` struct tags while preserving exact time.Time and int64 values (no float64 loss).
func EncodeDocument(doc any) (map[string]any, error) {
	if doc == nil {
		return nil, fmt.Errorf("%w: nil document", ErrInvalidQuery)
	}
	v, err := encodeValue(reflect.ValueOf(doc))
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: document must encode to object, got %T", ErrInvalidQuery, v)
	}
	return m, nil
}

// EncodeJSON serializes a Go struct or normalized map[string]any into canonical JSON bytes
// where all time.Time values are encoded with CanonicalTimeFormat.
func EncodeJSON(doc any) ([]byte, error) {
	m, err := EncodeDocument(doc)
	if err != nil {
		return nil, err
	}
	return MarshalCanonicalJSON(m)
}

// MarshalCanonicalJSON marshals any normalized value (including nested time.Time) into JSON
// with fixed-width UTC RFC3339 timestamps.
func MarshalCanonicalJSON(v any) ([]byte, error) {
	return json.Marshal(jsonifyValue(v))
}

func jsonifyValue(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case time.Time:
		return FormatCanonicalTime(x)
	case *time.Time:
		if x == nil {
			return nil
		}
		return FormatCanonicalTime(*x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = jsonifyValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = jsonifyValue(val)
		}
		return out
	default:
		return x
	}
}

func encodeValue(v reflect.Value) (any, error) {
	if !v.IsValid() {
		return nil, nil
	}
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil, nil
		}
		v = v.Elem()
	}
	if v.Type() == timeType {
		return v.Interface().(time.Time).UTC(), nil
	}
	switch v.Kind() {
	case reflect.Bool:
		return v.Bool(), nil
	case reflect.String:
		return v.String(), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int(), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u := v.Uint()
		if u <= math.MaxInt64 {
			return int64(u), nil
		}
		return float64(u), nil
	case reflect.Float32, reflect.Float64:
		return v.Float(), nil
	case reflect.Slice:
		if v.IsNil() {
			return nil, nil
		}
		if v.Type().Elem().Kind() == reflect.Uint8 {
			cp := make([]byte, v.Len())
			copy(cp, v.Bytes())
			return cp, nil
		}
		out := make([]any, v.Len())
		for i := 0; i < v.Len(); i++ {
			elem, err := encodeValue(v.Index(i))
			if err != nil {
				return nil, err
			}
			out[i] = elem
		}
		return out, nil
	case reflect.Array:
		out := make([]any, v.Len())
		for i := 0; i < v.Len(); i++ {
			elem, err := encodeValue(v.Index(i))
			if err != nil {
				return nil, err
			}
			out[i] = elem
		}
		return out, nil
	case reflect.Map:
		if v.IsNil() {
			return nil, nil
		}
		if v.Type().Key().Kind() != reflect.String {
			return nil, fmt.Errorf("%w: unsupported map key kind %s", ErrInvalidQuery, v.Type().Key().Kind())
		}
		out := make(map[string]any, v.Len())
		iter := v.MapRange()
		for iter.Next() {
			val, err := encodeValue(iter.Value())
			if err != nil {
				return nil, err
			}
			out[iter.Key().String()] = val
		}
		return out, nil
	case reflect.Struct:
		// Respect custom json.Marshaler types (except time.Time already handled above).
		if m, ok := v.Interface().(json.Marshaler); ok {
			raw, err := m.MarshalJSON()
			if err != nil {
				return nil, err
			}
			return unmarshalPreservingNumbers(raw)
		}
		out := make(map[string]any)
		if err := encodeStructInto(v, out); err != nil {
			return nil, err
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%w: unsupported kind %s", ErrInvalidQuery, v.Kind())
	}
}

func fieldTag(sf reflect.StructField) string {
	if tag := sf.Tag.Get("ds"); tag != "" {
		return tag
	}
	return sf.Tag.Get("json")
}

func encodeStructInto(v reflect.Value, out map[string]any) error {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		tag := fieldTag(sf)
		if tag == "-" {
			continue
		}
		name, opts := parseJSONTag(tag)
		fv := v.Field(i)
		if sf.Anonymous && name == "" {
			embedded := fv
			for embedded.Kind() == reflect.Pointer {
				if embedded.IsNil() {
					break
				}
				embedded = embedded.Elem()
			}
			if embedded.IsValid() && embedded.Kind() == reflect.Struct && embedded.Type() != timeType {
				if err := encodeStructInto(embedded, out); err != nil {
					return err
				}
				continue
			}
		}
		if name == "" {
			name = sf.Name
		}
		if opts.omitempty && isZeroForOmit(fv) {
			continue
		}
		val, err := encodeValue(fv)
		if err != nil {
			return err
		}
		out[name] = val
	}
	return nil
}

type jsonTagOpts struct {
	omitempty bool
}

func parseJSONTag(tag string) (string, jsonTagOpts) {
	if tag == "" {
		return "", jsonTagOpts{}
	}
	parts := strings.Split(tag, ",")
	var opts jsonTagOpts
	for _, p := range parts[1:] {
		if p == "omitempty" || p == "omitzero" {
			opts.omitempty = true
		}
	}
	return parts[0], opts
}

func isZeroForOmit(v reflect.Value) bool {
	if !v.IsValid() {
		return true
	}
	if v.Type() == timeType {
		return v.Interface().(time.Time).IsZero()
	}
	switch v.Kind() {
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.String:
		return v.Len() == 0
	case reflect.Slice, reflect.Map:
		return v.IsNil() || v.Len() == 0
	case reflect.Pointer, reflect.Interface:
		return v.IsNil()
	default:
		return false
	}
}

func unmarshalPreservingNumbers(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var val any
	if err := dec.Decode(&val); err != nil {
		return nil, err
	}
	return normalizeDecodedJSON(val), nil
}

func normalizeDecodedJSON(v any) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := strconv.ParseInt(string(x), 10, 64); err == nil {
			return i
		}
		if f, err := strconv.ParseFloat(string(x), 64); err == nil {
			return f
		}
		return string(x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = normalizeDecodedJSON(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = normalizeDecodedJSON(val)
		}
		return out
	default:
		return x
	}
}

// DecodeJSON decodes canonical JSON bytes into out (pointer to struct or map).
func DecodeJSON(raw []byte, out any) error {
	if out == nil {
		return fmt.Errorf("%w: nil decode target", ErrInvalidQuery)
	}
	if mPtr, ok := out.(*map[string]any); ok {
		val, err := unmarshalPreservingNumbers(raw)
		if err != nil {
			return err
		}
		if m, ok := val.(map[string]any); ok {
			*mPtr = m
			return nil
		}
		return fmt.Errorf("expected object JSON, got %T", val)
	}
	if usesDSTags(reflect.TypeOf(out)) {
		val, err := unmarshalPreservingNumbers(raw)
		if err != nil {
			return err
		}
		return decodeAnyInto(val, reflect.ValueOf(out))
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(out)
}

// DecodeDocument decodes a normalized map[string]any (which may hold native time.Time or
// int64 values, e.g. from MongoDB BSON) into out (pointer to struct or map).
func DecodeDocument(doc map[string]any, out any) error {
	if out == nil {
		return fmt.Errorf("%w: nil decode target", ErrInvalidQuery)
	}
	if mPtr, ok := out.(*map[string]any); ok {
		*mPtr = doc
		return nil
	}
	if usesDSTags(reflect.TypeOf(out)) {
		return decodeAnyInto(doc, reflect.ValueOf(out))
	}
	raw, err := MarshalCanonicalJSON(doc)
	if err != nil {
		return err
	}
	return DecodeJSON(raw, out)
}

func usesDSTags(t reflect.Type) bool {
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type) bool
	walk = func(cur reflect.Type) bool {
		if cur == nil || seen[cur] {
			return false
		}
		seen[cur] = true
		switch cur.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array:
			return walk(cur.Elem())
		case reflect.Map:
			return walk(cur.Elem())
		case reflect.Struct:
			if cur == timeType {
				return false
			}
			for i := 0; i < cur.NumField(); i++ {
				sf := cur.Field(i)
				if sf.Tag.Get("ds") != "" {
					return true
				}
				if walk(sf.Type) {
					return true
				}
			}
		}
		return false
	}
	return walk(t)
}

var unmarshalerType = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()

func decodeAnyInto(val any, dst reflect.Value) error {
	if !dst.IsValid() {
		return fmt.Errorf("%w: invalid decode destination", ErrInvalidQuery)
	}
	if dst.Kind() != reflect.Pointer || dst.IsNil() {
		return fmt.Errorf("%w: decode destination must be non-nil pointer", ErrInvalidQuery)
	}
	return assignValue(val, dst.Elem())
}

func typeMismatchError(val any, dstType reflect.Type, field string) error {
	return &json.UnmarshalTypeError{
		Value: fmt.Sprintf("%T", val),
		Type:  dstType,
		Field: field,
	}
}

func assignValue(val any, dst reflect.Value) error {
	if val == nil {
		dst.Set(reflect.Zero(dst.Type()))
		return nil
	}
	if dst.Kind() == reflect.Pointer {
		if dst.IsNil() {
			dst.Set(reflect.New(dst.Type().Elem()))
		}
		return assignValue(val, dst.Elem())
	}
	if dst.Type() == timeType {
		switch x := val.(type) {
		case time.Time:
			dst.Set(reflect.ValueOf(x.UTC()))
			return nil
		case *time.Time:
			if x != nil {
				dst.Set(reflect.ValueOf(x.UTC()))
			}
			return nil
		case string:
			if parsed, ok := ParseCanonicalTime(x); ok {
				dst.Set(reflect.ValueOf(parsed))
				return nil
			}
			return fmt.Errorf("cannot parse time %q", x)
		default:
			return typeMismatchError(val, dst.Type(), "")
		}
	}
	if dst.Addr().Type().Implements(unmarshalerType) {
		raw, err := MarshalCanonicalJSON(val)
		if err != nil {
			return err
		}
		return dst.Addr().Interface().(json.Unmarshaler).UnmarshalJSON(raw)
	}
	if dst.Kind() == reflect.Interface {
		dst.Set(reflect.ValueOf(val))
		return nil
	}
	switch dst.Kind() {
	case reflect.Bool:
		if b, ok := val.(bool); ok {
			dst.SetBool(b)
			return nil
		}
		return typeMismatchError(val, dst.Type(), "")
	case reflect.String:
		if s, ok := val.(string); ok {
			dst.SetString(s)
			return nil
		}
		return typeMismatchError(val, dst.Type(), "")
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := toInt64(val)
		if err != nil {
			return typeMismatchError(val, dst.Type(), "")
		}
		dst.SetInt(n)
		return nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := toUint64(val)
		if err != nil {
			return typeMismatchError(val, dst.Type(), "")
		}
		dst.SetUint(n)
		return nil
	case reflect.Float32, reflect.Float64:
		f, err := toFloat64(val)
		if err != nil {
			return typeMismatchError(val, dst.Type(), "")
		}
		dst.SetFloat(f)
		return nil
	case reflect.Slice:
		if dst.Type().Elem().Kind() == reflect.Uint8 {
			switch x := val.(type) {
			case []byte:
				cp := make([]byte, len(x))
				copy(cp, x)
				dst.SetBytes(cp)
				return nil
			case string:
				dec, err := base64.StdEncoding.DecodeString(x)
				if err != nil {
					return err
				}
				dst.SetBytes(dec)
				return nil
			}
		}
		rv := reflect.ValueOf(val)
		if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
			return typeMismatchError(val, dst.Type(), "")
		}
		out := reflect.MakeSlice(dst.Type(), rv.Len(), rv.Len())
		for i := 0; i < rv.Len(); i++ {
			if err := assignValue(rv.Index(i).Interface(), out.Index(i)); err != nil {
				return err
			}
		}
		dst.Set(out)
		return nil
	case reflect.Array:
		rv := reflect.ValueOf(val)
		if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
			return typeMismatchError(val, dst.Type(), "")
		}
		n := rv.Len()
		if n > dst.Len() {
			n = dst.Len()
		}
		for i := 0; i < n; i++ {
			if err := assignValue(rv.Index(i).Interface(), dst.Index(i)); err != nil {
				return err
			}
		}
		return nil
	case reflect.Map:
		m, ok := val.(map[string]any)
		if !ok {
			return typeMismatchError(val, dst.Type(), "")
		}
		if dst.Type().Key().Kind() != reflect.String {
			return fmt.Errorf("unsupported map key %s", dst.Type().Key())
		}
		out := reflect.MakeMapWithSize(dst.Type(), len(m))
		for k, elemVal := range m {
			ev := reflect.New(dst.Type().Elem()).Elem()
			if err := assignValue(elemVal, ev); err != nil {
				return err
			}
			out.SetMapIndex(reflect.ValueOf(k).Convert(dst.Type().Key()), ev)
		}
		dst.Set(out)
		return nil
	case reflect.Struct:
		m, ok := val.(map[string]any)
		if !ok {
			return typeMismatchError(val, dst.Type(), "")
		}
		return decodeMapIntoStruct(m, dst)
	default:
		return typeMismatchError(val, dst.Type(), "")
	}
}

func decodeMapIntoStruct(m map[string]any, dst reflect.Value) error {
	t := dst.Type()
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		tag := fieldTag(sf)
		if tag == "-" {
			continue
		}
		name, _ := parseJSONTag(tag)
		fv := dst.Field(i)
		if sf.Anonymous && name == "" {
			if fv.Kind() == reflect.Pointer {
				if fv.IsNil() {
					fv.Set(reflect.New(fv.Type().Elem()))
				}
				if fv.Elem().Kind() == reflect.Struct && fv.Elem().Type() != timeType {
					if err := decodeMapIntoStruct(m, fv.Elem()); err != nil {
						return err
					}
					continue
				}
			} else if fv.Kind() == reflect.Struct && fv.Type() != timeType {
				if err := decodeMapIntoStruct(m, fv); err != nil {
					return err
				}
				continue
			}
		}
		if name == "" {
			name = sf.Name
		}
		rawVal, ok := m[name]
		if !ok {
			for k, candidate := range m {
				if strings.EqualFold(k, name) {
					rawVal, ok = candidate, true
					break
				}
			}
		}
		if !ok {
			continue
		}
		if err := assignValue(rawVal, fv); err != nil {
			return fmt.Errorf("field %s: %w", name, err)
		}
	}
	return nil
}

func toInt64(v any) (int64, error) {
	switch x := v.(type) {
	case int:
		return int64(x), nil
	case int8:
		return int64(x), nil
	case int16:
		return int64(x), nil
	case int32:
		return int64(x), nil
	case int64:
		return x, nil
	case uint:
		return int64(x), nil
	case uint8:
		return int64(x), nil
	case uint16:
		return int64(x), nil
	case uint32:
		return int64(x), nil
	case uint64:
		return int64(x), nil
	case float32:
		return int64(x), nil
	case float64:
		return int64(x), nil
	case json.Number:
		return x.Int64()
	default:
		return 0, fmt.Errorf("cannot decode %T into int64", v)
	}
}

func toUint64(v any) (uint64, error) {
	n, err := toInt64(v)
	if err != nil {
		return 0, err
	}
	return uint64(n), nil
}

func toFloat64(v any) (float64, error) {
	switch x := v.(type) {
	case float32:
		return float64(x), nil
	case float64:
		return x, nil
	case int:
		return float64(x), nil
	case int32:
		return float64(x), nil
	case int64:
		return float64(x), nil
	case json.Number:
		return x.Float64()
	default:
		return 0, fmt.Errorf("cannot decode %T into float64", v)
	}
}

// ExtractID returns the string "_id" or "id" field from a normalized document if present.
func ExtractID(doc map[string]any) (string, bool) {
	if v, ok := doc["_id"]; ok {
		if s, ok := v.(string); ok && s != "" {
			return s, true
		}
	}
	if v, ok := doc["id"]; ok {
		if s, ok := v.(string); ok && s != "" {
			return s, true
		}
	}
	return "", false
}
