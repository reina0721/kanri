package config

import (
	"context"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "security.rbac"

// Policy holds console-editable RBAC security guardrails, cache TTL, inheritance limits, and SoD rules.
type Policy struct {
	CacheTTLSeconds                       int
	MaxBulkRoleUsers                      int
	MaxRoleInheritanceDepth               int
	MaxTeamBindingsPerTeam                int
	AllowSuperAdminTeamBinding            bool
	BlockTeamManagerOnRoleBoundTeams      bool
	EnforceDelegationSuperset             bool
	RequireElevatedBearerForRBACMutations bool
	RevokeSessionsOnRoleDemotion          bool
	ExpiredGrantCleanupIntervalHours      int
	SoDEnforcementMode                    string // "off" | "warn" | "block"
	MutuallyExclusiveRolePairs            []string
}

type policyJSON struct {
	CacheTTLSeconds                       int      `json:"cacheTtlSeconds"`
	MaxBulkRoleUsers                      int      `json:"maxBulkRoleUsers"`
	MaxRoleInheritanceDepth               int      `json:"maxRoleInheritanceDepth"`
	MaxTeamBindingsPerTeam                int      `json:"maxTeamBindingsPerTeam"`
	AllowSuperAdminTeamBinding            bool     `json:"allowSuperAdminTeamBinding"`
	BlockTeamManagerOnRoleBoundTeams      bool     `json:"blockTeamManagerOnRoleBoundTeams"`
	EnforceDelegationSuperset             bool     `json:"enforceDelegationSuperset"`
	RequireElevatedBearerForRBACMutations bool     `json:"requireElevatedBearerForRbacMutations"`
	RevokeSessionsOnRoleDemotion          bool     `json:"revokeSessionsOnRoleDemotion"`
	ExpiredGrantCleanupIntervalHours      int      `json:"expiredGrantCleanupIntervalHours"`
	SoDEnforcementMode                    string   `json:"sodEnforcementMode"`
	MutuallyExclusiveRolePairs            []string `json:"mutuallyExclusiveRolePairs"`
}

func DefaultPolicy() Policy {
	return Policy{
		CacheTTLSeconds:                       120,
		MaxBulkRoleUsers:                      100,
		MaxRoleInheritanceDepth:               5,
		MaxTeamBindingsPerTeam:                20,
		AllowSuperAdminTeamBinding:            false,
		BlockTeamManagerOnRoleBoundTeams:      true,
		EnforceDelegationSuperset:             true,
		RequireElevatedBearerForRBACMutations: false,
		RevokeSessionsOnRoleDemotion:          true,
		ExpiredGrantCleanupIntervalHours:      6,
		SoDEnforcementMode:                    "warn",
		MutuallyExclusiveRolePairs:            []string{},
	}
}

func normalizePairs(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		s := strings.TrimSpace(entry)
		if s == "" || !strings.Contains(s, ":") {
			continue
		}
		parts := strings.SplitN(s, ":", 2)
		a, b := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		if a == "" || b == "" || a == b {
			continue
		}
		if a > b {
			a, b = b, a
		}
		norm := a + ":" + b
		if !slices.Contains(out, norm) {
			out = append(out, norm)
		}
	}
	return out
}

func Load(ctx context.Context, reader runtimecfg.Reader) Policy {
	def := DefaultPolicy()
	if reader == nil {
		return def
	}
	loaded, _, err := runtimecfg.Load(ctx, reader, Namespace, policyJSON{
		CacheTTLSeconds:                       def.CacheTTLSeconds,
		MaxBulkRoleUsers:                      def.MaxBulkRoleUsers,
		MaxRoleInheritanceDepth:               def.MaxRoleInheritanceDepth,
		MaxTeamBindingsPerTeam:                def.MaxTeamBindingsPerTeam,
		AllowSuperAdminTeamBinding:            def.AllowSuperAdminTeamBinding,
		BlockTeamManagerOnRoleBoundTeams:      def.BlockTeamManagerOnRoleBoundTeams,
		EnforceDelegationSuperset:             def.EnforceDelegationSuperset,
		RequireElevatedBearerForRBACMutations: def.RequireElevatedBearerForRBACMutations,
		RevokeSessionsOnRoleDemotion:          def.RevokeSessionsOnRoleDemotion,
		ExpiredGrantCleanupIntervalHours:      def.ExpiredGrantCleanupIntervalHours,
		SoDEnforcementMode:                    def.SoDEnforcementMode,
		MutuallyExclusiveRolePairs:            slices.Clone(def.MutuallyExclusiveRolePairs),
	})
	if err != nil {
		return def
	}
	out := Policy{
		CacheTTLSeconds:                       loaded.CacheTTLSeconds,
		MaxBulkRoleUsers:                      loaded.MaxBulkRoleUsers,
		MaxRoleInheritanceDepth:               loaded.MaxRoleInheritanceDepth,
		MaxTeamBindingsPerTeam:                loaded.MaxTeamBindingsPerTeam,
		AllowSuperAdminTeamBinding:            loaded.AllowSuperAdminTeamBinding,
		BlockTeamManagerOnRoleBoundTeams:      loaded.BlockTeamManagerOnRoleBoundTeams,
		EnforceDelegationSuperset:             loaded.EnforceDelegationSuperset,
		RequireElevatedBearerForRBACMutations: loaded.RequireElevatedBearerForRBACMutations,
		RevokeSessionsOnRoleDemotion:          loaded.RevokeSessionsOnRoleDemotion,
		ExpiredGrantCleanupIntervalHours:      loaded.ExpiredGrantCleanupIntervalHours,
		SoDEnforcementMode:                    strings.ToLower(strings.TrimSpace(loaded.SoDEnforcementMode)),
		MutuallyExclusiveRolePairs:            normalizePairs(loaded.MutuallyExclusiveRolePairs),
	}
	if out.CacheTTLSeconds < 5 || out.CacheTTLSeconds > 600 {
		out.CacheTTLSeconds = def.CacheTTLSeconds
	}
	if out.MaxBulkRoleUsers < 10 || out.MaxBulkRoleUsers > 500 {
		out.MaxBulkRoleUsers = def.MaxBulkRoleUsers
	}
	if out.MaxRoleInheritanceDepth < 1 || out.MaxRoleInheritanceDepth > 10 {
		out.MaxRoleInheritanceDepth = def.MaxRoleInheritanceDepth
	}
	if out.MaxTeamBindingsPerTeam < 1 || out.MaxTeamBindingsPerTeam > 100 {
		out.MaxTeamBindingsPerTeam = def.MaxTeamBindingsPerTeam
	}
	if out.ExpiredGrantCleanupIntervalHours < 1 || out.ExpiredGrantCleanupIntervalHours > 168 {
		out.ExpiredGrantCleanupIntervalHours = def.ExpiredGrantCleanupIntervalHours
	}
	switch out.SoDEnforcementMode {
	case "off", "warn", "block":
	default:
		out.SoDEnforcementMode = def.SoDEnforcementMode
	}
	return out
}

func Schema() runtimecfg.SchemaSpec {
	def := DefaultPolicy()
	minTTL, maxTTL := 5.0, 600.0
	minBulk, maxBulk := 10.0, 500.0
	minDepth, maxDepth := 1.0, 10.0
	minBind, maxBind := 1.0, 100.0
	minSweep, maxSweep := 1.0, 168.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.rbac",
		Fields: []runtimecfg.FieldSpec{
			{Key: "cacheTtlSeconds", Type: runtimecfg.TypeInt, Default: def.CacheTTLSeconds, Min: &minTTL, Max: &maxTTL, HotReload: true, DescriptionKey: "rbac.cfg_cache_ttl_seconds"},
			{Key: "maxBulkRoleUsers", Type: runtimecfg.TypeInt, Default: def.MaxBulkRoleUsers, Min: &minBulk, Max: &maxBulk, HotReload: true, DescriptionKey: "rbac.cfg_max_bulk_role_users"},
			{Key: "maxRoleInheritanceDepth", Type: runtimecfg.TypeInt, Default: def.MaxRoleInheritanceDepth, Min: &minDepth, Max: &maxDepth, HotReload: true, DescriptionKey: "rbac.cfg_max_role_inheritance_depth"},
			{Key: "maxTeamBindingsPerTeam", Type: runtimecfg.TypeInt, Default: def.MaxTeamBindingsPerTeam, Min: &minBind, Max: &maxBind, HotReload: true, DescriptionKey: "rbac.cfg_max_team_bindings_per_team"},
			{Key: "allowSuperAdminTeamBinding", Type: runtimecfg.TypeBool, Default: def.AllowSuperAdminTeamBinding, HotReload: true, DescriptionKey: "rbac.cfg_allow_super_admin_team_binding"},
			{Key: "blockTeamManagerOnRoleBoundTeams", Type: runtimecfg.TypeBool, Default: def.BlockTeamManagerOnRoleBoundTeams, HotReload: true, DescriptionKey: "rbac.cfg_block_team_manager_on_role_bound_teams"},
			{Key: "enforceDelegationSuperset", Type: runtimecfg.TypeBool, Default: def.EnforceDelegationSuperset, HotReload: true, DescriptionKey: "rbac.cfg_enforce_delegation_superset"},
			{Key: "requireElevatedBearerForRbacMutations", Type: runtimecfg.TypeBool, Default: def.RequireElevatedBearerForRBACMutations, HotReload: true, DescriptionKey: "rbac.cfg_require_elevated_bearer"},
			{Key: "revokeSessionsOnRoleDemotion", Type: runtimecfg.TypeBool, Default: def.RevokeSessionsOnRoleDemotion, HotReload: true, DescriptionKey: "rbac.cfg_revoke_sessions_on_demotion"},
			{Key: "expiredGrantCleanupIntervalHours", Type: runtimecfg.TypeInt, Default: def.ExpiredGrantCleanupIntervalHours, Min: &minSweep, Max: &maxSweep, HotReload: true, DescriptionKey: "rbac.cfg_expired_grant_cleanup_interval"},
			{Key: "sodEnforcementMode", Type: runtimecfg.TypeString, Default: def.SoDEnforcementMode, Enum: []string{"off", "warn", "block"}, HotReload: true, DescriptionKey: "rbac.cfg_sod_enforcement_mode"},
			{Key: "mutuallyExclusiveRolePairs", Type: runtimecfg.TypeStringList, Default: def.MutuallyExclusiveRolePairs, HotReload: true, DescriptionKey: "rbac.cfg_mutually_exclusive_role_pairs"},
		},
	}
}
