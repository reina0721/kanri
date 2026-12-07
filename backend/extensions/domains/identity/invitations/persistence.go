package invitations

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/store"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type Issuer interface {
	LockIssuer(context.Context, int64, string) (string, int64, func() error, error)
}
type Connection = dbconn.Connection
type RepositoryInputs struct {
	Database     Connection
	Transactions transaction.Transactor
	Issuer       Issuer
}

func BindRepository(in RepositoryInputs) (result api.Repository, err error) {
	return &store.Store{Database: in.Database, Tx: in.Transactions, Issuer: in.Issuer}, nil
}

func BindClaim(db Connection) (claims api.Claims, err error) {
	return &store.Store{Database: db}, nil
}
