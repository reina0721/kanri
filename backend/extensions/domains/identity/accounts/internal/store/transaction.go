package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func (s *Store) requireTransaction(ctx context.Context) error {
	session := mongo.SessionFromContext(ctx)
	if session == nil || !session.TransactionRunning() {
		return errors.New("active account transaction required")
	}
	if session.Client() != dbconn.Database(s.db).Client() {
		return mongo.ErrWrongClient
	}
	return nil
}
