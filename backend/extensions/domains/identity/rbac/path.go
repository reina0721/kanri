package rbac

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/store"
)

type PermissionInputs struct {
	Router     datastore.Router
	Accounts   store.AccountDirectory
	Teams      store.TeamsMembership
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
	Cache      hotcache.Factory
	Broker     realtime.Broker
	Units      spi.UnitSink
}

type EffectivePathOutputs struct {
	EffectivePaths EffectivePaths
	UserRoles      api.UserRoles
}

func OpenPath(in PermissionInputs) (result EffectivePathOutputs, err error) {
	if in.Router == nil {
		return EffectivePathOutputs{}, errors.New("domains.rbac.effective-paths requires datastore router")
	}
	handle := in.Router.For(store.OwnerID)
	roles, err := store.NewRolesFull(handle, in.Accounts, in.Teams, in.RuntimeCfg, in.Clock, in.Cache, in.Broker)
	if err != nil {
		return EffectivePathOutputs{}, err
	}
	if handle != nil {
		handle.OnSwitch(roles.InvalidateAll)
	}
	if in.Units != nil {
		if err := in.Units.Add(roles.Unit("domains.rbac.effective-paths")); err != nil {
			return EffectivePathOutputs{}, err
		}
	}
	return EffectivePathOutputs{
		EffectivePaths: roles,
		UserRoles:      roles,
	}, nil
}
