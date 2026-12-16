package internal

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
)

type Lookup interface {
	LookupPermission(context.Context, access.Principal, string) (bool, error)
	LookupPermissionDirect(context.Context, access.Principal, string) (bool, error)
}

type scopeLookup interface {
	ResolvePermissionScope(context.Context, access.Principal, string) (api.PermissionScope, error)
}

type accountPermLookup interface {
	AllowedAccountPermission(context.Context, string, string) (bool, error)
}

type Decision struct{ Roles Lookup }

func (d Decision) AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error) {
	if d.Roles == nil || permission == "" || principal.AccountID == "" {
		return false, nil
	}
	return d.Roles.LookupPermission(ctx, principal, permission)
}

func (d Decision) AllowedAccountPermission(ctx context.Context, accountID, permission string) (bool, error) {
	if d.Roles == nil || permission == "" || accountID == "" {
		return false, nil
	}
	if al, ok := d.Roles.(accountPermLookup); ok {
		return al.AllowedAccountPermission(ctx, accountID, permission)
	}
	return d.Roles.LookupPermission(ctx, access.Principal{AccountID: accountID}, permission)
}

func (d Decision) AllowedPermissionDirect(ctx context.Context, principal access.Principal, permission string) (bool, error) {
	if d.Roles == nil || permission == "" || principal.AccountID == "" {
		return false, nil
	}
	return d.Roles.LookupPermissionDirect(ctx, principal, permission)
}

func (d Decision) ResolvePermissionScope(ctx context.Context, principal access.Principal, permission string) (api.PermissionScope, error) {
	if d.Roles == nil || permission == "" || principal.AccountID == "" {
		return api.PermissionScope{}, nil
	}
	if sr, ok := d.Roles.(scopeLookup); ok {
		return sr.ResolvePermissionScope(ctx, principal, permission)
	}
	allowed, err := d.Roles.LookupPermission(ctx, principal, permission)
	if err != nil {
		return api.PermissionScope{}, err
	}
	return api.PermissionScope{Global: allowed}, nil
}
