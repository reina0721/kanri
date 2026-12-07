// Package dbconn connects extension-private stores to the selected database pool.
// Registrations carry Connection and Preparation without exposing driver operations.
package dbconn

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

// Connection is a reference to the pool's current publication. Embedding this
// interface in an unrelated type does not grant access to that publication.
type Connection interface{ connection() }
type connection struct{ read func() *mongo.Database }

func (*connection) connection() {}

// New captures the owner's publication function without reading it during binding.
func New(read func() *mongo.Database) Connection { return &connection{read: read} }

// Database reads the current publication. Store implementations call it when
// executing an operation, so a failed start or released pool stays unavailable.
func Database(conn Connection) *mongo.Database {
	c, ok := conn.(*connection)
	if !ok || c == nil || c.read == nil {
		return nil
	}
	return c.read()
}

type Preparation = struct {
	ID       string
	Order    int
	Suborder int
	Ensure   func(context.Context, Connection) error
}

type Preparations interface{ AddSetup(Preparation) error }
