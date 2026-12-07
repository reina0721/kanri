// Package bson establishes the document decoding used by the native repositories.
package bson

import (
	"context"
	"reflect"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// This immutable codec describes BSON conversion and holds no database/client state.
var documentMaps = func() *bson.Registry {
	registry := bson.NewRegistry()
	registry.RegisterTypeMapEntry(bson.TypeEmbeddedDocument, reflect.TypeFor[bson.M]())
	return registry
}()

func Documents(db *mongo.Database, name string, opts ...options.Lister[options.CollectionOptions]) *mongo.Collection {
	builders := []options.Lister[options.CollectionOptions]{options.Collection().SetRegistry(documentMaps)}
	return db.Collection(name, append(builders, opts...)...)
}

func SimpleCollation() *options.AggregateOptionsBuilder {
	return options.Aggregate().SetCollation(&options.Collation{Locale: "simple"})
}

func AggregateRows[T ~map[string]any](ctx context.Context, c *mongo.Collection, pipeline bson.A, opts ...options.Lister[options.AggregateOptions]) ([]T, error) {
	cursor, err := c.Aggregate(ctx, pipeline, opts...)
	if err != nil {
		return nil, err
	}
	rows := []T{}
	err = cursor.All(ctx, &rows)
	return rows, err
}
