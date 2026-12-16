package config

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "access.acl"

// Policy holds runtime-tunable fine-grained ACL governance controls.
type Policy struct {
	EnableRolePrincipals              bool
	EnableOrgCeilingsOnACL            bool
	EnforceDelegationSuperset         bool
	ProtectLastSpaceManager           bool
	EnforceHierarchyGuard             bool
	OwnerTeamManagerImplicitManage    bool
	TeamRuleDefaultIncludeSubteams    bool
	MaxTemporaryRuleDays              int
	ExpiredRuleCleanupEnabled         bool
	ExpiredRuleCleanupIntervalMinutes int
}

type policyJSON struct {
	EnableRolePrincipals              bool `json:"enableRolePrincipals"`
	EnableOrgCeilingsOnACL            bool `json:"enableOrgCeilingsOnACL"`
	EnforceDelegationSuperset         bool `json:"enforceDelegationSuperset"`
	ProtectLastSpaceManager           bool `json:"protectLastSpaceManager"`
	EnforceHierarchyGuard             bool `json:"enforceHierarchyGuard"`
	OwnerTeamManagerImplicitManage    bool `json:"ownerTeamManagerImplicitManage"`
	TeamRuleDefaultIncludeSubteams    bool `json:"teamRuleDefaultIncludeSubteams"`
	MaxTemporaryRuleDays              int  `json:"maxTemporaryRuleDays"`
	ExpiredRuleCleanupEnabled         bool `json:"expiredRuleCleanupEnabled"`
	ExpiredRuleCleanupIntervalMinutes int  `json:"expiredRuleCleanupIntervalMinutes"`
}

func DefaultPolicy() Policy {
	return Policy{
		EnableRolePrincipals:              true,
		EnableOrgCeilingsOnACL:            true,
		EnforceDelegationSuperset:         true,
		ProtectLastSpaceManager:           true,
		EnforceHierarchyGuard:             true,
		OwnerTeamManagerImplicitManage:    true,
		TeamRuleDefaultIncludeSubteams:    true,
		MaxTemporaryRuleDays:              90,
		ExpiredRuleCleanupEnabled:         true,
		ExpiredRuleCleanupIntervalMinutes: 60,
	}
}

func Schema() runtimecfg.SchemaSpec {
	def := DefaultPolicy()
	minDays, maxDays := 0.0, 3650.0
	minInt, maxInt := 5.0, 1440.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.acl",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enableRolePrincipals", Type: runtimecfg.TypeBool, Default: def.EnableRolePrincipals, HotReload: true, DescriptionKey: "acl.cfg_enable_role_principals"},
			{Key: "enableOrgCeilingsOnACL", Type: runtimecfg.TypeBool, Default: def.EnableOrgCeilingsOnACL, HotReload: true, DescriptionKey: "acl.cfg_enable_org_ceilings_on_acl"},
			{Key: "enforceDelegationSuperset", Type: runtimecfg.TypeBool, Default: def.EnforceDelegationSuperset, HotReload: true, DescriptionKey: "acl.cfg_enforce_delegation_superset"},
			{Key: "protectLastSpaceManager", Type: runtimecfg.TypeBool, Default: def.ProtectLastSpaceManager, HotReload: true, DescriptionKey: "acl.cfg_protect_last_space_manager"},
			{Key: "enforceHierarchyGuard", Type: runtimecfg.TypeBool, Default: def.EnforceHierarchyGuard, HotReload: true, DescriptionKey: "acl.cfg_enforce_hierarchy_guard"},
			{Key: "ownerTeamManagerImplicitManage", Type: runtimecfg.TypeBool, Default: def.OwnerTeamManagerImplicitManage, HotReload: true, DescriptionKey: "acl.cfg_owner_team_manager_implicit_manage"},
			{Key: "teamRuleDefaultIncludeSubteams", Type: runtimecfg.TypeBool, Default: def.TeamRuleDefaultIncludeSubteams, HotReload: true, DescriptionKey: "acl.cfg_team_rule_default_include_subteams"},
			{Key: "maxTemporaryRuleDays", Type: runtimecfg.TypeInt, Default: def.MaxTemporaryRuleDays, Min: &minDays, Max: &maxDays, HotReload: true, DescriptionKey: "acl.cfg_max_temporary_rule_days"},
			{Key: "expiredRuleCleanupEnabled", Type: runtimecfg.TypeBool, Default: def.ExpiredRuleCleanupEnabled, HotReload: true, DescriptionKey: "acl.cfg_expired_rule_cleanup_enabled"},
			{Key: "expiredRuleCleanupIntervalMinutes", Type: runtimecfg.TypeInt, Default: def.ExpiredRuleCleanupIntervalMinutes, Min: &minInt, Max: &maxInt, HotReload: true, DescriptionKey: "acl.cfg_expired_rule_cleanup_interval_minutes"},
		},
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Policy {
	def := DefaultPolicy()
	if reader == nil {
		return def
	}
	loaded, _, err := runtimecfg.Load(ctx, reader, Namespace, policyJSON{
		EnableRolePrincipals:              def.EnableRolePrincipals,
		EnableOrgCeilingsOnACL:            def.EnableOrgCeilingsOnACL,
		EnforceDelegationSuperset:         def.EnforceDelegationSuperset,
		ProtectLastSpaceManager:           def.ProtectLastSpaceManager,
		EnforceHierarchyGuard:             def.EnforceHierarchyGuard,
		OwnerTeamManagerImplicitManage:    def.OwnerTeamManagerImplicitManage,
		TeamRuleDefaultIncludeSubteams:    def.TeamRuleDefaultIncludeSubteams,
		MaxTemporaryRuleDays:              def.MaxTemporaryRuleDays,
		ExpiredRuleCleanupEnabled:         def.ExpiredRuleCleanupEnabled,
		ExpiredRuleCleanupIntervalMinutes: def.ExpiredRuleCleanupIntervalMinutes,
	})
	if err != nil {
		return def
	}
	out := Policy{
		EnableRolePrincipals:              loaded.EnableRolePrincipals,
		EnableOrgCeilingsOnACL:            loaded.EnableOrgCeilingsOnACL,
		EnforceDelegationSuperset:         loaded.EnforceDelegationSuperset,
		ProtectLastSpaceManager:           loaded.ProtectLastSpaceManager,
		EnforceHierarchyGuard:             loaded.EnforceHierarchyGuard,
		OwnerTeamManagerImplicitManage:    loaded.OwnerTeamManagerImplicitManage,
		TeamRuleDefaultIncludeSubteams:    loaded.TeamRuleDefaultIncludeSubteams,
		MaxTemporaryRuleDays:              loaded.MaxTemporaryRuleDays,
		ExpiredRuleCleanupEnabled:         loaded.ExpiredRuleCleanupEnabled,
		ExpiredRuleCleanupIntervalMinutes: loaded.ExpiredRuleCleanupIntervalMinutes,
	}
	if out.MaxTemporaryRuleDays < 0 || out.MaxTemporaryRuleDays > 3650 {
		out.MaxTemporaryRuleDays = def.MaxTemporaryRuleDays
	}
	if out.ExpiredRuleCleanupIntervalMinutes < 5 || out.ExpiredRuleCleanupIntervalMinutes > 1440 {
		out.ExpiredRuleCleanupIntervalMinutes = def.ExpiredRuleCleanupIntervalMinutes
	}
	return out
}
