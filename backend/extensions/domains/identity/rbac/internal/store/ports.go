package store

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/config"
)

const (
	OwnerID          = "domains.rbac"
	rbacPaths        = "rbac-api-lists"
	rbacRoles        = "rbac-roles"
	rbacAssignments  = "rbac_role_assignments"
	rbacTeamBindings = "rbac_team_role_bindings"
	accountsOwnerID  = "domains.accounts"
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

// Structural cross-leaf ports matching teams.membership@1 (zero cross-leaf Go imports).

type TeamSummary = struct {
	TeamID          string
	Slug            string
	Name            string
	Kind            string
	ParentTeamID    string
	AncestorTeamIDs []string
	MemberCount     int64
}

type TeamMembershipEntry = struct {
	TeamID          string
	TeamName        string
	Role            string
	AncestorTeamIDs []string
}

type OrgCeilingEntry = struct {
	TeamID            string
	TeamName          string
	DeniedPermissions []string
}

type AccountOrgContext = struct {
	DirectTeams      []TeamMembershipEntry
	EffectiveTeamIDs []string
	ManagedTeamIDs   []string
	OrgCeilings      []OrgCeilingEntry
	ManagerAccountID string
	AncestorManagers []string
	PrimaryTeamID    string
	SubordinateIDs   []string
}

type TeamsMembership interface {
	ResolveAccountTeams(ctx context.Context, accountID string) (direct []string, effective []string, err error)
	BatchTeamSummaries(ctx context.Context, teamIDs []string) (map[string]TeamSummary, error)
	MembershipEpoch(ctx context.Context) (int64, error)
}

type teamsOrgContextReader interface {
	ResolveAccountOrgContext(ctx context.Context, accountID string) (AccountOrgContext, error)
	ResolveDescendantTeamIDs(ctx context.Context, rootTeamIDs []string) ([]string, error)
	ListTeamMemberAccountIDsByRoles(ctx context.Context, teamID string, includeDescendants bool, memberRoles []string) ([]string, error)
	ListSubordinateAccountIDs(ctx context.Context, managerAccountID string, directOnly bool) ([]string, error)
}

type RoleWriter interface {
	SetRoles(context.Context, string, []string, int64) error
}

type CacheInvalidator interface {
	InvalidateAccount(accountID string)
	InvalidateAll()
}

type RBAC struct {
	Observer   telemetry.Observer
	Router     datastore.Router
	Handle     datastore.Handle
	Grants     RoleWriter
	Accounts   AccountDirectory
	Teams      TeamsMembership
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
	Cache      CacheInvalidator
}

func (r *RBAC) store() (datastore.Store, error) {
	if r == nil || r.Handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return r.Handle.Store()
}

func (r *RBAC) policy(ctx context.Context) cfgpkg.Policy {
	return cfgpkg.Load(ctx, r.RuntimeCfg)
}

func (r *RBAC) nowMillis() int64 {
	return clock.Now(r.Clock).UnixMilli()
}
