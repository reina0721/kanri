package store

import (
	"context"

	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

func Preparation() dbconn.Preparation {
	return dbconn.Preparation{ID: "accounts", Order: 20, Suborder: 0, Ensure: func(ctx context.Context, connection dbconn.Connection) error {
		db := dbconn.Database(connection)
		indexes := dbconn.Adapters{}
		return Ensure(ctx, db, indexes)
	}}
}
