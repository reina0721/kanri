package dbconn

import (
	"context"
	documents "github.com/reina0721/kanri/backend/extensions/internal/dbconn/internal/bson"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn/internal/indexes"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Adapters exposes driver helpers without opening a client.
type Adapters struct{}

// Documents opens a collection whose nested documents decode as JSON objects.
func (Adapters) Documents(db *mongo.Database, name string, opts ...options.Lister[options.CollectionOptions]) *mongo.Collection {
	return documents.Documents(db, name, opts...)
}

func (Adapters) SimpleCollation() *options.AggregateOptionsBuilder {
	return documents.SimpleCollation()
}

func (Adapters) AggregateRows(ctx context.Context, c *mongo.Collection, pipeline bson.A, opts ...options.Lister[options.AggregateOptions]) ([]map[string]any, error) {
	return documents.AggregateRows[map[string]any](ctx, c, pipeline, opts...)
}

func (Adapters) EnsureUniqueFields(ctx context.Context, c *mongo.Collection, fields ...string) error {
	return indexes.EnsureUniqueFields(ctx, c, fields...)
}

func (Adapters) EnsureIndexes(ctx context.Context, c *mongo.Collection, unique bool, keys ...[]string) error {
	return indexes.EnsureIndexes(ctx, c, unique, keys...)
}

// EnsureReadIndex only supplies a performance index. The read path can run without it.
func (Adapters) EnsureReadIndex(ctx context.Context, c *mongo.Collection, fields ...string) error {
	return indexes.EnsureReadIndex(ctx, c, fields...)
}
