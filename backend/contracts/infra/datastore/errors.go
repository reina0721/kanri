// Package datastore defines a vendor-neutral structured document-record storage
// contract capable of running identically across SQLite, PostgreSQL, and MongoDB.
package datastore

import "errors"

var (
	// ErrDuplicateKey indicates a unique or partial-unique index constraint violation.
	ErrDuplicateKey = errors.New("datastore: duplicate key")
	// ErrNotFound indicates the target record does not exist.
	ErrNotFound = errors.New("datastore: not found")
	// ErrUnavailable indicates the backing store is not initialized, closed, or unreachable.
	ErrUnavailable = errors.New("datastore: unavailable")
	// ErrCommitUnconfirmed indicates a transaction commit result could not be confirmed.
	ErrCommitUnconfirmed = errors.New("datastore: commit unconfirmed")
	// ErrTxRequired indicates an operation requires an active transaction on the same store.
	ErrTxRequired = errors.New("datastore: active transaction required")
	// ErrCrossStoreTx indicates the requested owners are bound to distinct physical stores
	// and therefore cannot participate in a single native ACID transaction.
	ErrCrossStoreTx = errors.New("datastore: owners are bound to different stores")
	// ErrInvalidQuery indicates a malformed filter, field path, or update specification.
	ErrInvalidQuery = errors.New("datastore: invalid query")
)
