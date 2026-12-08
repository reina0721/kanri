package invitations

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/store"
)

type Issuer interface {
	LockIssuer(context.Context, int64, string) (string, int64, func() error, error)
}

type RepositoryInputs struct {
	Router     datastore.Router
	Issuer     Issuer
	RuntimeCfg runtimecfg.Reader
}

func BindRepository(in RepositoryInputs) (result api.Repository, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.invitations.repository requires datastore router")
	}
	return &store.Store{
		Router:     in.Router,
		Handle:     in.Router.For(store.OwnerID),
		Issuer:     in.Issuer,
		RuntimeCfg: in.RuntimeCfg,
	}, nil
}

func BindClaim(router datastore.Router) (claims api.Claims, err error) {
	var handle datastore.Handle
	if router != nil {
		handle = router.For(store.OwnerID)
	}
	return &store.Store{
		Router: router,
		Handle: handle,
	}, nil
}
