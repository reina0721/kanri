package diagnostics

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type definition struct {
	Name                   string
	Key                    bson.D
	Unique, Sparse, Hidden bool
	Partial                bson.Raw `bson:"partialFilterExpression"`
	Collation              struct{ Locale string }
}

func metadata(ctx context.Context, c *mongo.Collection) ([]definition, bool, error) {
	cur, err := c.Indexes().List(ctx)
	if err != nil {
		var command mongo.CommandError
		if errors.As(err, &command) && command.Code == 26 {
			return nil, false, nil
		}
		return nil, false, err
	}
	var items []definition
	if err := cur.All(ctx, &items); err != nil {
		return nil, false, err
	}
	return items, len(items) > 0, nil
}

func direction(v any) int {
	switch n := v.(type) {
	case int32:
		if n == 1 || n == -1 {
			return int(n)
		}
	case int64:
		if n == 1 || n == -1 {
			return int(n)
		}
	case float64:
		if n == 1 || n == -1 {
			return int(n)
		}
	}
	return 0
}

// A complete unique constraint can remain enforced by a hidden index. A read
// candidate must also be visible and place its sort keys after equality keys.
func classify(s Index, defs []definition) (map[string]int64, bool) {
	counts := map[string]int64{}
	full, readable, declared := false, false, false
	names := make([]string, len(s.Keys))
	equal := 0
	for i, k := range s.Keys {
		names[i] = k.Name
		if k.Sort == 0 {
			equal++
		}
	}
	for _, d := range defs {
		stored := make([]string, len(d.Key))
		for i, part := range d.Key {
			stored[i] = part.Key
		}
		if len(stored) < len(names) {
			if len(stored) > 0 && slices.Equal(stored, names[:len(stored)]) {
				counts["index.short-prefix"]++
			}
			continue
		}
		prefix := stored[:len(names)]
		sortedWant, sortedGot := slices.Clone(names), slices.Clone(prefix)
		slices.Sort(sortedWant)
		slices.Sort(sortedGot)
		if !slices.Equal(sortedWant, sortedGot) {
			if len(prefix) != 0 && prefix[0] == names[0] {
				counts["index.short-prefix"]++
			}
			continue
		}
		exact := len(stored) == len(names)
		if exact {
			counts["index.same-fields"]++
		} else {
			counts["index.wider"]++
		}
		if !slices.Equal(names, prefix) {
			counts["index.reordered"]++
		}
		if d.Sparse {
			counts["index.sparse"]++
		}
		if len(d.Partial) > 0 {
			counts["index.partial"]++
		}
		if d.Hidden {
			counts["index.hidden"]++
		}
		if d.Collation.Locale != "" && d.Collation.Locale != "simple" {
			counts["index.non-simple-collation"]++
		}
		complete := !d.Sparse && len(d.Partial) == 0 && (d.Collation.Locale == "" || d.Collation.Locale == "simple")
		var parts []string
		directions := map[string]int{}
		regular := true
		for _, k := range d.Key {
			v := direction(k.Value)
			if v == 0 {
				regular = false
				break
			}
			directions[k.Key] = v
			parts = append(parts, k.Key+"_"+strconv.Itoa(v))
		}
		if !regular {
			counts["index.special-key"]++
			continue
		}
		if strings.Join(parts, "_") != d.Name {
			counts["index.custom-name"]++
		}
		var up, down bool
		for _, dir := range directions {
			up = up || dir == 1
			down = down || dir == -1
		}
		if down {
			counts["index.descending"]++
			if up {
				counts["index.mixed-directions"]++
			}
		}
		if exact && (!s.Unique || d.Unique) {
			declared = true
		}
		if exact && d.Unique && complete {
			full = true
		}
		if s.Unique && exact && !d.Unique {
			counts["index.non-unique"]++
		}
		// Equality-prefix order is immaterial. The sorted suffix must match in
		// field order with either all signs equal or all signs inverted.
		orderOK := slices.Equal(names[equal:], prefix[equal:])
		sign := 0
		for _, k := range s.Keys[equal:] {
			relative := directions[k.Name] * k.Sort
			if sign != 0 && sign != relative {
				orderOK = false
			}
			sign = relative
		}
		if !orderOK {
			counts["query.sort-mismatch"]++
			continue
		}
		if complete && !d.Hidden {
			readable = true
			if sign < 0 {
				counts["query.reverse-scan"]++
			}
		}
	}
	if s.Legacy {
		if declared {
			counts["legacy.present"] = 1
		} else {
			counts["legacy.absent"] = 1
		}
	}
	if !declared && !s.Legacy {
		counts["index.missing-definition"] = 1
	}
	if s.Unique {
		if full {
			counts["constraint.full-unique"] = 1
		} else if !s.Legacy || declared {
			counts["constraint.no-full-unique"] = 1
		}
	}
	if readable {
		counts["query.candidate"] = 1
	} else if !s.Legacy || declared {
		counts["query.no-full-candidate"] = 1
	}
	return counts, full
}
