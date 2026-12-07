package store

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
)

const (
	OwnerID         = "domains.rbac"
	rbacPaths       = "rbac-api-lists"
	rbacRoles       = "rbac-roles"
	rbacAssignments = "rbac_role_assignments"
	accountsOwnerID = "domains.accounts"
)

var (
	ErrRBACAssigned  = api.ErrRBACAssigned
	ErrRBACReference = api.ErrRBACReference
)

type AccountSummary = struct {
	AccountID string
	UID       int64
	Email     string
	Roles     []string
	CreatedAt int64
}

type AccountDirectory interface {
	ByAccountID(ctx context.Context, accountID string) (AccountSummary, bool, error)
	ByUID(ctx context.Context, uid int64) (AccountSummary, bool, error)
	BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]AccountSummary, error)
	BatchByUIDs(ctx context.Context, uids []int64) (map[int64]AccountSummary, error)
}

type RoleWriter interface {
	SetRoles(context.Context, string, []string, int64) error
}

type CacheInvalidator interface {
	InvalidateAccount(accountID string)
	InvalidateAll()
}

type RBAC struct {
	Observer telemetry.Observer
	Router   datastore.Router
	Handle   datastore.Handle
	Grants   RoleWriter
	Accounts AccountDirectory
	Cache    CacheInvalidator
}

func (r *RBAC) store() (datastore.Store, error) {
	if r == nil || r.Handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return r.Handle.Store()
}
