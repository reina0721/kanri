package datastore

import "context"

// GuardedInserter holds a write lock on a matching guard document through
// insertion into another collection of the same store. A false result means
// that the guard did not match and no document was inserted.
type GuardedInserter interface {
	InsertIfPresent(ctx context.Context, target string, document any, guardCollection string, guard Filter) (bool, error)
}
