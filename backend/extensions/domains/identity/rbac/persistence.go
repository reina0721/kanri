package rbac

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/store"
)

type RoleWriter = store.RoleWriter
type AccountDirectory = store.AccountDirectory

type RepositoryInputs struct {
	Router     datastore.Router
	RoleWriter RoleWriter
	Accounts   AccountDirectory
	Observer   telemetry.Observer
	Cache      store.CacheInvalidator
}

func BindRepository(in RepositoryInputs) (result Repository, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.rbac.repository requires datastore router")
	}
	return store.Management{RBAC: &store.RBAC{
		Router:   in.Router,
		Handle:   in.Router.For(store.OwnerID),
		Grants:   in.RoleWriter,
		Accounts: in.Accounts,
		Observer: in.Observer,
		Cache:    in.Cache,
	}}, nil
}
