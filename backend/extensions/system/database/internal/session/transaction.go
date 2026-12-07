// Package session scopes retryable MongoDB transactions to the client that created the session.
package session

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/transaction"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readconcern"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
)

var ErrUnavailable = errors.New("MongoDB database is unavailable")

func Within(ctx context.Context, db *mongo.Database, fn func(context.Context) error) error {
	if db == nil {
		return ErrUnavailable
	}
	if fn == nil {
		return errors.New("missing MongoDB transaction callback")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	run := func(sc context.Context) error {
		s := mongo.SessionFromContext(sc)
		opts := options.Transaction().SetReadConcern(readconcern.Snapshot()).SetReadPreference(readpref.Primary()).SetWriteConcern(writeconcern.Majority())
		_, err := s.WithTransaction(sc, func(tx context.Context) (any, error) { return nil, fn(tx) }, opts)
		return commitResult(err)
	}
	if s := mongo.SessionFromContext(ctx); s != nil {
		if s.Client() != db.Client() {
			return mongo.ErrWrongClient
		}
		if s.TransactionRunning() {
			return fn(ctx)
		}
		return run(ctx)
	}
	return db.Client().UseSession(ctx, run)
}

// Keep the original cause for private retry/error handling. The driver has
// completed its own transaction retry loop by the time this boundary runs.
type unconfirmed struct{ cause error }

func (e unconfirmed) Error() string        { return transaction.ErrCommitUnconfirmed.Error() }
func (e unconfirmed) Unwrap() error        { return e.cause }
func (e unconfirmed) Is(target error) bool { return target == transaction.ErrCommitUnconfirmed }

func commitResult(err error) error {
	if hasUnknownCommit(err) {
		return unconfirmed{err}
	}
	return err
}

// Check all joined causes. A transient error from a different operation does
// not erase a simultaneous unknown commit result.
func hasUnknownCommit(err error) bool {
	for err != nil {
		if labeled, ok := err.(mongo.ServerError); ok && labeled.HasErrorLabel("UnknownTransactionCommitResult") {
			return true
		}
		if group, ok := err.(interface{ Unwrap() []error }); ok {
			for _, cause := range group.Unwrap() {
				if hasUnknownCommit(cause) {
					return true
				}
			}
			return false
		}
		err = errors.Unwrap(err)
	}
	return false
}
