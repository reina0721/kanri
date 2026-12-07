// Package transaction declares the synchronous transaction capability.
package transaction

import (
	"context"
	"errors"
)

// ErrCommitUnconfirmed means the owner could not establish the final commit outcome.
var ErrCommitUnconfirmed = errors.New("transaction commit unconfirmed")

// Transactor invokes the operation with the driver's transaction context.
// Repositories nested inside the operation must use that exact context.
type Transactor interface {
	Within(context.Context, func(context.Context) error) error
}
