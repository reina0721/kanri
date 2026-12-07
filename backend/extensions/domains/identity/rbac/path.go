package rbac

import (
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/store"
)

type PermissionInputs struct {
	Database Connection
	Accounts store.AccountDirectory
	Cache    hotcache.Factory
}

func OpenPath(in PermissionInputs) (result EffectivePaths, err error) {
	return store.NewRoles(in.Database, in.Accounts, in.Cache)
}
