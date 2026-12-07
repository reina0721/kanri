package datastore

import (
	"fmt"
	"strings"
)

// ValueType identifies logical JSON/BSON value types for partial indexes and filters.
type ValueType string

const (
	ValueString ValueType = "string"
	ValueNumber ValueType = "number"
	ValueBool   ValueType = "bool"
	ValueArray  ValueType = "array"
	ValueObject ValueType = "object"
	ValueNull   ValueType = "null"
)

// FilterOp identifies one filter AST node kind.
type FilterOp string

const (
	OpAll             FilterOp = "all"
	OpEq              FilterOp = "eq"
	OpNe              FilterOp = "ne"
	OpGt              FilterOp = "gt"
	OpGte             FilterOp = "gte"
	OpLt              FilterOp = "lt"
	OpLte             FilterOp = "lte"
	OpIn              FilterOp = "in"
	OpNin             FilterOp = "nin"
	OpExists          FilterOp = "exists"
	OpType            FilterOp = "type"
	OpContainsFold    FilterOp = "contains_fold"
	OpPrefixFold      FilterOp = "prefix_fold"
	OpArrayContains   FilterOp = "array_contains"
	OpArrayContainsAny FilterOp = "array_contains_any"
	OpAnd             FilterOp = "and"
	OpOr              FilterOp = "or"
	OpNot             FilterOp = "not"
)

// Filter is a closed, injection-safe predicate AST translated by each engine driver.
type Filter struct {
	Op       FilterOp
	Field    string
	Value    any
	Values   []any
	Children []Filter
}

// IsEmpty reports whether f matches every document.
func (f Filter) IsEmpty() bool {
	return f.Op == "" || f.Op == OpAll
}

// ValidateFieldPath ensures field paths contain only safe identifier segments separated by '.'.
func ValidateFieldPath(path string) error {
	if path == "" {
		return fmt.Errorf("%w: empty field path", ErrInvalidQuery)
	}
	for _, seg := range strings.Split(path, ".") {
		if seg == "" {
			return fmt.Errorf("%w: empty segment in field path %q", ErrInvalidQuery, path)
		}
		for i := 0; i < len(seg); i++ {
			c := seg[i]
			ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
			if !ok {
				return fmt.Errorf("%w: invalid character %q in field path %q", ErrInvalidQuery, c, path)
			}
		}
	}
	return nil
}

func All() Filter { return Filter{Op: OpAll} }

func Eq(field string, value any) Filter  { return Filter{Op: OpEq, Field: field, Value: value} }
func Ne(field string, value any) Filter  { return Filter{Op: OpNe, Field: field, Value: value} }
func Gt(field string, value any) Filter  { return Filter{Op: OpGt, Field: field, Value: value} }
func Gte(field string, value any) Filter { return Filter{Op: OpGte, Field: field, Value: value} }
func Lt(field string, value any) Filter  { return Filter{Op: OpLt, Field: field, Value: value} }
func Lte(field string, value any) Filter { return Filter{Op: OpLte, Field: field, Value: value} }

func In[T any](field string, values ...T) Filter {
	raw := make([]any, len(values))
	for i, v := range values {
		raw[i] = v
	}
	return Filter{Op: OpIn, Field: field, Values: raw}
}

func Nin[T any](field string, values ...T) Filter {
	raw := make([]any, len(values))
	for i, v := range values {
		raw[i] = v
	}
	return Filter{Op: OpNin, Field: field, Values: raw}
}

func Exists(field string, exists bool) Filter {
	return Filter{Op: OpExists, Field: field, Value: exists}
}

func IsType(field string, typ ValueType) Filter {
	return Filter{Op: OpType, Field: field, Value: typ}
}

func ContainsFold(field, substr string) Filter {
	return Filter{Op: OpContainsFold, Field: field, Value: substr}
}

func PrefixFold(field, prefix string) Filter {
	return Filter{Op: OpPrefixFold, Field: field, Value: prefix}
}

func ArrayContains(field string, value any) Filter {
	return Filter{Op: OpArrayContains, Field: field, Value: value}
}

func ArrayContainsAny[T any](field string, values ...T) Filter {
	raw := make([]any, len(values))
	for i, v := range values {
		raw[i] = v
	}
	return Filter{Op: OpArrayContainsAny, Field: field, Values: raw}
}

func And(filters ...Filter) Filter {
	var clean []Filter
	for _, f := range filters {
		if f.IsEmpty() {
			continue
		}
		if f.Op == OpAnd {
			clean = append(clean, f.Children...)
			continue
		}
		clean = append(clean, f)
	}
	switch len(clean) {
	case 0:
		return All()
	case 1:
		return clean[0]
	default:
		return Filter{Op: OpAnd, Children: clean}
	}
}

func Or(filters ...Filter) Filter {
	var clean []Filter
	for _, f := range filters {
		if f.IsEmpty() {
			continue
		}
		if f.Op == OpOr {
			clean = append(clean, f.Children...)
			continue
		}
		clean = append(clean, f)
	}
	switch len(clean) {
	case 0:
		return All()
	case 1:
		return clean[0]
	default:
		return Filter{Op: OpOr, Children: clean}
	}
}

func Not(f Filter) Filter {
	if f.IsEmpty() {
		return f
	}
	return Filter{Op: OpNot, Children: []Filter{f}}
}

// UpdateOp identifies an atomic field mutation.
type UpdateOp string

const (
	UpdSet         UpdateOp = "set"
	UpdUnset       UpdateOp = "unset"
	UpdInc         UpdateOp = "inc"
	UpdSetOnInsert UpdateOp = "set_on_insert"
	UpdAddToSet    UpdateOp = "add_to_set"
	UpdPull        UpdateOp = "pull"
)

// UpdateField is one mutation step inside an Update.
type UpdateField struct {
	Op    UpdateOp
	Field string
	Value any
}

// Update is an ordered list of atomic document field mutations.
type Update struct {
	Ops []UpdateField
}

func NewUpdate() Update { return Update{} }

func (u Update) Set(field string, value any) Update {
	u.Ops = append(u.Ops, UpdateField{Op: UpdSet, Field: field, Value: value})
	return u
}

func (u Update) Unset(field string) Update {
	u.Ops = append(u.Ops, UpdateField{Op: UpdUnset, Field: field})
	return u
}

func (u Update) Inc(field string, delta any) Update {
	u.Ops = append(u.Ops, UpdateField{Op: UpdInc, Field: field, Value: delta})
	return u
}

func (u Update) SetOnInsert(field string, value any) Update {
	u.Ops = append(u.Ops, UpdateField{Op: UpdSetOnInsert, Field: field, Value: value})
	return u
}

func (u Update) AddToSet(field string, value any) Update {
	u.Ops = append(u.Ops, UpdateField{Op: UpdAddToSet, Field: field, Value: value})
	return u
}

func (u Update) Pull(field string, value any) Update {
	u.Ops = append(u.Ops, UpdateField{Op: UpdPull, Field: field, Value: value})
	return u
}

func (u Update) IsEmpty() bool { return len(u.Ops) == 0 }

// SortKey defines one field ordering term.
type SortKey struct {
	Field string
	Desc  bool
}

func Asc(field string) SortKey  { return SortKey{Field: field, Desc: false} }
func Desc(field string) SortKey { return SortKey{Field: field, Desc: true} }
