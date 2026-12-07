package rbac

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/store"
)

type PermissionInputs struct {
	Router   datastore.Router
	Accounts store.AccountDirectory
	Cache    hotcache.Factory
}

func OpenPath(in PermissionInputs) (result EffectivePaths, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.rbac.effective-paths requires datastore router")
	}
	handle := in.Router.For(store.OwnerID)
	roles, err := store.NewRoles(handle, in.Accounts, in.Cache)
	if err != nil {
		return nil, err
	}
	if handle != nil {
		handle.OnSwitch(roles.InvalidateAll)
	}
	return roles, nil
}
