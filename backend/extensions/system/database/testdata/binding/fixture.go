// Package binding connects external integration fixtures to their disposable database.
package binding

import (
	"context"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"github.com/reina0721/kanri/backend/extensions/system/database/internal/session"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type Connection = dbconn.Connection
type Adapters = dbconn.Adapters

func ForDatabase(db *mongo.Database) Connection {
	return dbconn.New(func() *mongo.Database { return db })
}
func Within(ctx context.Context, db *mongo.Database, fn func(context.Context) error) error {
	return session.Within(ctx, db, fn)
}
