package store

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
)

const rbacPermCacheTTL = 15 * time.Second

type Roles struct {
	Handle   datastore.Handle
	Accounts AccountDirectory
	Cache    hotcache.Namespace
}

func NewRoles(handle datastore.Handle, accounts AccountDirectory, factory hotcache.Factory) (*Roles, error) {
	r := &Roles{Handle: handle, Accounts: accounts}
	if factory != nil {
		ns, err := factory.Namespace(hotcache.Spec{
			Name:       "rbac-permissions",
			MaxEntries: 4096,
			DefaultTTL: rbacPermCacheTTL,
		})
		if err != nil {
			return nil, err
		}
		r.Cache = ns
	}
	return r, nil
}

func (p *Roles) InvalidateAccount(accountID string) {
	if p != nil && p.Cache != nil && accountID != "" {
		p.Cache.Delete(accountID)
	}
}

func (p *Roles) InvalidateAll() {
	if p != nil && p.Cache != nil {
		p.Cache.Purge()
	}
}

func (p *Roles) LookupPermission(ctx context.Context, principal access.Principal, permission string) (bool, error) {
	if p == nil || p.Accounts == nil || p.Handle == nil || principal.AccountID == "" || permission == "" {
		return false, nil
	}
	if p.Cache == nil {
		return p.LookupPermissionDirect(ctx, principal, permission)
	}
	perms, err := hotcache.GetOrLoad(ctx, p.Cache, principal.AccountID, func(loadCtx context.Context) (map[string]struct{}, error) {
		return p.loadAccountPermissions(loadCtx, principal.AccountID)
	})
	if err != nil {
		return false, err
	}
	if _, wild := perms["*"]; wild {
		return true, nil
	}
	_, ok := perms[permission]
	return ok, nil
}

// LookupPermissionDirect bypasses L1 cache and queries Primary directly (used by RequireBearerOnly).
func (p *Roles) LookupPermissionDirect(ctx context.Context, principal access.Principal, permission string) (bool, error) {
	if p == nil || p.Accounts == nil || p.Handle == nil || principal.AccountID == "" || permission == "" {
		return false, nil
	}
	st, err := p.Handle.Store()
	if err != nil {
		return false, err
	}
	summary, found, err := p.Accounts.ByAccountID(ctx, principal.AccountID)
	if err != nil || !found {
		return false, err
	}
	roleNames, err := resolveEffectiveRoleNames(ctx, st, principal.AccountID, summary.Roles)
	if err != nil || len(roleNames) == 0 {
		return false, err
	}
	return p.rolesHavePermission(ctx, st, roleNames, permission)
}

func (p *Roles) loadAccountPermissions(ctx context.Context, accountID string) (map[string]struct{}, error) {
	st, err := p.Handle.Store()
	if err != nil {
		return nil, err
	}
	summary, found, err := p.Accounts.ByAccountID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	set := make(map[string]struct{})
	if !found {
		return set, nil
	}
	roleNames, err := resolveEffectiveRoleNames(ctx, st, accountID, summary.Roles)
	if err != nil || len(roleNames) == 0 {
		return set, err
	}
	docs, err := datastore.FindAll[roleDoc](
		ctx,
		st.Collection(rbacRoles),
		datastore.In("roleName", roleNames...),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	for _, row := range docs {
		for _, code := range row.Permissions {
			set[code] = struct{}{}
		}
	}
	return set, nil
}

func (p *Roles) rolesHavePermission(ctx context.Context, st datastore.Store, roleNames []string, permission string) (bool, error) {
	filter := datastore.And(
		datastore.In("roleName", roleNames...),
		datastore.ArrayContainsAny("apiPathPermissions", permission, "*"),
	)
	found, err := st.Collection(rbacRoles).FindOne(ctx, filter, nil, datastore.WithOnePrimaryRead())
	return err == nil && found, err
}
