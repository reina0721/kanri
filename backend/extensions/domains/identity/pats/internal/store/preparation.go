package store

import (
	"context"

	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

// Preparation returns the database.setup@1 preparation for domains.pats.
func Preparation() dbconn.Preparation {
	return dbconn.Preparation{
		ID:       "pats",
		Order:    20,
		Suborder: 18,
		Ensure: func(ctx context.Context, connection dbconn.Connection) error {
			return EnsureIndexes(ctx, dbconn.Database(connection))
		},
	}
}
