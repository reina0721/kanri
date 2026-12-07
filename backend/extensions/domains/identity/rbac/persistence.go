package rbac

import (
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/store"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type Connection = dbconn.Connection
type RoleWriter = store.RoleWriter
type AccountDirectory = store.AccountDirectory

type RepositoryInputs struct {
	Database     Connection
	Transactions transaction.Transactor
	RoleWriter   RoleWriter
	Accounts     AccountDirectory
	Observer     telemetry.Observer
	Cache        store.CacheInvalidator
}

func BindRepository(in RepositoryInputs) (result Repository, err error) {
	return store.Management{RBAC: &store.RBAC{
		DB:       in.Database,
		Tx:       in.Transactions,
		Grants:   in.RoleWriter,
		Accounts: in.Accounts,
		Observer: in.Observer,
		Cache:    in.Cache,
	}}, nil
}
