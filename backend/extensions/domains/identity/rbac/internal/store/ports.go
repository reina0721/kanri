package store

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

const (
	rbacPaths = "rbac-api-lists"
	rbacRoles = "rbac-roles"
)

var (
	ErrRBACAssigned  = api.ErrRBACAssigned
	ErrRBACReference = api.ErrRBACReference
)

type Database = dbconn.Connection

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

type Indexes interface {
	EnsureUniqueFields(context.Context, *mongo.Collection, ...string) error
}

type CacheInvalidator interface {
	InvalidateAccount(accountID string)
	InvalidateAll()
}

type RBAC struct {
	Observer telemetry.Observer
	DB       Database
	Tx       transaction.Transactor
	Grants   RoleWriter
	Accounts AccountDirectory
	Cache    CacheInvalidator
}
