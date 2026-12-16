package rbac

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/store"
)

type RoleWriter = store.RoleWriter
type AccountDirectory = store.AccountDirectory
type RoleLifecycleRegistry = store.RoleLifecycleRegistry

func NewRoleLifecycleRegistry() *RoleLifecycleRegistry {
	return store.NewRoleLifecycleRegistry()
}

type RepositoryInputs struct {
	Router     datastore.Router
	RoleWriter RoleWriter
	Accounts   AccountDirectory
	Teams      store.TeamsMembership
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
	Observer   telemetry.Observer
	Cache      store.CacheInvalidator
	RoleHooks  *RoleLifecycleRegistry
}

type RepositoryOutputs struct {
	Repository        Repository
	RoleAssigner      api.RoleAssigner
	PermissionHolders api.PermissionHolders
	TeamGuard         api.TeamGuard
}

func BindRepository(in RepositoryInputs) (result RepositoryOutputs, err error) {
	if in.Router == nil {
		return RepositoryOutputs{}, errors.New("domains.rbac.repository requires datastore router")
	}
	mgmt := store.Management{RBAC: &store.RBAC{
		Router:     in.Router,
		Handle:     in.Router.For(store.OwnerID),
		Grants:     in.RoleWriter,
		Accounts:   in.Accounts,
		Teams:      in.Teams,
		RuntimeCfg: in.RuntimeCfg,
		Clock:      in.Clock,
		Observer:   in.Observer,
		Cache:      in.Cache,
		RoleHooks:  in.RoleHooks,
	}}
	return RepositoryOutputs{
		Repository:        mgmt,
		RoleAssigner:      mgmt,
		PermissionHolders: mgmt,
		TeamGuard:         mgmt,
	}, nil
}

type CleanupInputs struct {
	Router datastore.Router
	Cache  store.CacheInvalidator
	Out    content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.rbac.cleanup requires datastore router and cleanup sink")
	}
	rb := &store.RBAC{
		Router: in.Router,
		Handle: in.Router.For(store.OwnerID),
		Cache:  in.Cache,
	}
	cleanup := func(ctx context.Context, accountID string) error {
		return rb.CleanupAccount(ctx, accountID)
	}
	return in.Out.AddCleanupHook(content.CleanupHook{
		ID:               "rbac",
		AnonymizeAccount: cleanup,
		PurgeAccount:     cleanup,
	})
}
