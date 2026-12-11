package store

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const (
	rbacPermCacheTTL        = 120 * time.Second
	rbacInvalidationChannel = "rbac:invalidate"
)

type rbacInvalidationMsg struct {
	AccountID string `json:"accountId,omitempty"`
}

type Roles struct {
	Handle   datastore.Handle
	Accounts AccountDirectory
	Cache    hotcache.Namespace
	Broker   realtime.Broker
}

func NewRoles(handle datastore.Handle, accounts AccountDirectory, factory hotcache.Factory) (*Roles, error) {
	return NewRolesWithBroker(handle, accounts, factory, nil)
}

func NewRolesWithBroker(handle datastore.Handle, accounts AccountDirectory, factory hotcache.Factory, broker realtime.Broker) (*Roles, error) {
	r := &Roles{Handle: handle, Accounts: accounts, Broker: broker}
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

// Unit attaches cross-node RBAC cache invalidation subscription to the host lifecycle.
func (p *Roles) Unit(id string) host.Unit {
	return host.Unit{
		ID: id,
		Start: func(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
			if p.Broker == nil {
				return nil
			}
			unsub, err := p.Broker.Subscribe(ctx, rbacInvalidationChannel, func(_ context.Context, payload []byte) {
				if p.Cache == nil {
					return
				}
				var msg rbacInvalidationMsg
				if err := json.Unmarshal(payload, &msg); err != nil || msg.AccountID == "" {
					p.Cache.Purge()
					return
				}
				p.Cache.Delete(msg.AccountID)
			})
			if err != nil {
				return err
			}
			return res.Defer("rbac-cache-invalidation-unsub", func(context.Context) error {
				unsub()
				return nil
			})
		},
	}
}

func (p *Roles) InvalidateAccount(accountID string) {
	if p == nil || accountID == "" {
		return
	}
	if p.Cache != nil {
		p.Cache.Delete(accountID)
	}
	if p.Broker != nil {
		if raw, err := json.Marshal(rbacInvalidationMsg{AccountID: accountID}); err == nil {
			// Best-effort cross-replica invalidation; short L1 TTL bounds worst-case staleness.
			_ = p.Broker.Publish(context.Background(), rbacInvalidationChannel, raw)
		}
	}
}

func (p *Roles) InvalidateAll() {
	if p == nil {
		return
	}
	if p.Cache != nil {
		p.Cache.Purge()
	}
	if p.Broker != nil {
		if raw, err := json.Marshal(rbacInvalidationMsg{}); err == nil {
			// Best-effort cross-replica invalidation; short L1 TTL bounds worst-case staleness.
			_ = p.Broker.Publish(context.Background(), rbacInvalidationChannel, raw)
		}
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
	freshCtx := hotcache.WithFreshReads(ctx)
	st, err := p.Handle.Store()
	if err != nil {
		return false, err
	}
	summary, found, err := p.Accounts.ByAccountID(freshCtx, principal.AccountID)
	if err != nil || !found {
		return false, err
	}
	roleNames, err := resolveEffectiveRoleNames(freshCtx, st, principal.AccountID, summary.Roles)
	if err != nil || len(roleNames) == 0 {
		return false, err
	}
	return p.rolesHavePermission(freshCtx, st, roleNames, permission)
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

// IsBuiltinSuperAdmin resolves current role assignments from primary storage.
func (p *Roles) IsBuiltinSuperAdmin(ctx context.Context, accountID string) (bool, error) {
	names, err := p.RoleNamesByAccount(ctx, accountID)
	if err != nil {
		return false, err
	}
	return slices.Contains(names, SuperAdminRoleName), nil
}

// RoleNamesByAccount resolves effective RBAC role names for an account from primary storage
// (with fallback to account summary roles for newly bootstrapped/registered accounts).
func (p *Roles) RoleNamesByAccount(ctx context.Context, accountID string) ([]string, error) {
	accountID = strings.TrimSpace(accountID)
	if p == nil || p.Accounts == nil || p.Handle == nil || accountID == "" {
		return nil, nil
	}
	st, err := p.Handle.Store()
	if err != nil {
		return nil, err
	}
	freshCtx := hotcache.WithFreshReads(ctx)
	summary, found, err := p.Accounts.ByAccountID(freshCtx, accountID)
	if err != nil || !found {
		return nil, err
	}
	return resolveEffectiveRoleNames(freshCtx, st, summary.AccountID, summary.Roles)
}
