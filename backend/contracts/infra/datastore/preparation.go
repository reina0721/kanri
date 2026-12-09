package datastore

import (
	"context"
	"errors"
)

// SchemaBatcher prepares all declared collections bound to a physical store together.
type SchemaBatcher interface {
	EnsureSchemas(context.Context, []SchemaSpec) error
}

// EnsureSchemas prepares a set of collections with the driver's batch facility
// when available. Specs omitted by a caller remain in place.
func EnsureSchemas(ctx context.Context, ds Store, specs []SchemaSpec) error {
	if ds == nil {
		return ErrUnavailable
	}
	if batch, ok := ds.(SchemaBatcher); ok {
		return batch.EnsureSchemas(ctx, specs)
	}
	for _, spec := range specs {
		if err := ds.EnsureSchema(ctx, spec); err != nil {
			return err
		}
	}
	return nil
}

// SeedRecord identifies a default by its logical key, including records created
// by older releases that may have a different physical ID.
type SeedRecord struct {
	Filter   Filter
	Document any
}

type SeedBatcher interface {
	EnsureSeeds(context.Context, string, []SeedRecord) error
}

// EnsureSeeds inserts missing defaults while preserving existing records.
func EnsureSeeds(ctx context.Context, ds Store, collection string, records []SeedRecord) error {
	if len(records) == 0 {
		return nil
	}
	if ds == nil {
		return ErrUnavailable
	}
	if batch, ok := ds.(SeedBatcher); ok {
		return batch.EnsureSeeds(ctx, collection, records)
	}
	col := ds.Collection(collection)
	for _, record := range records {
		var existing struct{}
		found, err := col.FindOne(ctx, record.Filter, &existing, WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if found {
			continue
		}
		err = col.Insert(ctx, record.Document)
		if errors.Is(err, ErrDuplicateKey) {
			// A concurrent installer may have inserted the same logical key.
			found, readErr := col.FindOne(ctx, record.Filter, &existing, WithOnePrimaryRead())
			if readErr != nil {
				return readErr
			}
			if found {
				continue
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}
