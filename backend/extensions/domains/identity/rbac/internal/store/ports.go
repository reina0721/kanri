package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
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

// Optional extension implemented by accounts.directory@1 to reconcile bootstrapped/registered
// accounts whose baseline roles live on user_auths before any explicit RBAC assignment write.
type accountRoleHoldersReader interface {
	BatchActiveAccountIDsByRoles(ctx context.Context, roleNames []string) (map[string][]string, error)
	ListActiveByRole(ctx context.Context, roleName string) ([]AccountSummary, error)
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

// RoleLifecycleRegistry collects passive role-lifecycle hooks contributed via slot "rbac.role-hooks@1".
type RoleLifecycleRegistry struct {
	mu    sync.RWMutex
	seen  map[string]struct{}
	hooks []content.RoleLifecycleHook
}

func NewRoleLifecycleRegistry() *RoleLifecycleRegistry {
	return &RoleLifecycleRegistry{seen: make(map[string]struct{})}
}

func (*RoleLifecycleRegistry) RoleLifecycleHookID(h content.RoleLifecycleHook) string {
	return h.ID
}

func (reg *RoleLifecycleRegistry) AddRoleLifecycleHook(h content.RoleLifecycleHook) error {
	id := strings.TrimSpace(h.ID)
	if id == "" {
		return errors.New("rbac role lifecycle hook requires id")
	}
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if _, dup := reg.seen[id]; dup {
		return nil
	}
	reg.seen[id] = struct{}{}
	h.ID = id
	reg.hooks = append(reg.hooks, h)
	return nil
}

func (reg *RoleLifecycleRegistry) Snapshot() []content.RoleLifecycleHook {
	if reg == nil {
		return nil
	}
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	return slices.Clone(reg.hooks)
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
	RoleHooks  *RoleLifecycleRegistry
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
