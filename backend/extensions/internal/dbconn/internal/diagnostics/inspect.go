// Package diagnostics inspects only the collections and fields declared by selected owners.
package diagnostics

import (
	"context"
	"errors"
	"slices"
	"sort"

	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

var (
	errDefinition = errors.New("invalid or duplicate index inspection")
	errMetadata   = errors.New("index metadata unavailable")
	errData       = errors.New("index data scan incomplete")
	errDenied     = errors.New("index inspection read not authorized")
)

// Inspect returns no partial report on failure. Server messages may contain
// stored values and index names, so only fixed categories cross this boundary.
func Inspect(ctx context.Context, db *mongo.Database, specs []Index) ([]maintenance.Finding, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if db == nil {
		return nil, errMetadata
	}
	groups := map[string][]Index{}
	seen := map[string]bool{}
	for _, s := range specs {
		if !s.Valid() || seen[s.ID] {
			return nil, errDefinition
		}
		seen[s.ID] = true
		groups[s.Collection] = append(groups[s.Collection], s)
	}
	var collections []string
	for name := range groups {
		collections = append(collections, name)
	}
	slices.Sort(collections)
	out := []maintenance.Finding{}
	for _, name := range collections {
		c := db.Collection(name)
		defs, exists, err := metadata(ctx, c)
		if err != nil {
			return nil, safeError(ctx, err, errMetadata)
		}
		types := map[string]map[string]int64{}
		if exists {
			types, err = distribution(ctx, c, groups[name])
			if err != nil {
				return nil, safeError(ctx, err, errData)
			}
		}
		for _, s := range groups[name] {
			counts, unique := classify(s, defs)
			if !exists {
				counts["collection.missing"] = 1
			}
			if s.Unique && exists && !unique {
				repeated, excess, unknown, err := duplicates(ctx, c, s)
				if err != nil {
					return nil, safeError(ctx, err, errData)
				}
				counts["data.scalar-duplicate-groups"] = repeated
				counts["data.scalar-excess-documents"] = excess
				if unknown > 0 {
					counts["data.non-scalar-documents"] = unknown
				}
				if len(s.Keys) == 1 && types[s.Keys[0].Name]["array"] > 0 {
					multi, extra, unchecked, err := multikeyDuplicates(ctx, c, s.Keys[0].Name)
					if err != nil {
						return nil, safeError(ctx, err, errData)
					}
					counts["data.array-duplicate-groups"] = multi
					counts["data.array-excess-documents"] = extra
					unknown = unchecked
				}
				if unknown > 0 {
					counts["data.multikey-unchecked"] = unknown
				}
			} else if s.Unique && unique {
				counts["data.unique-enforced"] = 1
			}
			fields := append([]string{}, s.Fields...)
			for _, k := range s.Keys {
				fields = append(fields, k.Name)
			}
			counts["data.documents"] = 0
			for _, n := range types[s.Keys[0].Name] {
				counts["data.documents"] += n
			}
			for class, n := range counts {
				out = append(out, maintenance.Finding{ID: s.ID, Class: class, Count: n})
			}
			for _, f := range fields {
				for typ, n := range types[f] {
					out = append(out, maintenance.Finding{ID: s.ID, Class: "data.bson-type", Dimension: f, Representation: typ, Count: n})
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		if a.Class != b.Class {
			return a.Class < b.Class
		}
		if a.Dimension != b.Dimension {
			return a.Dimension < b.Dimension
		}
		return a.Representation < b.Representation
	})
	return out, nil
}

func safeError(ctx context.Context, err, fallback error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var cmd mongo.ServerError
	if errors.As(err, &cmd) && cmd.HasErrorCode(13) {
		return errDenied
	}
	return fallback
}
