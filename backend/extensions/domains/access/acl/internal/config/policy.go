package config

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const (
	Namespace = "access.acl"

	SubteamRolePreserveMemberRole = "preserve_member_role"
	SubteamRoleFlattenToMember    = "flatten_to_member"

	ImplicitRoleOwnerOnly       = "owner_only"
	ImplicitRoleManagerAndAbove = "manager_and_above"

	ImplicitCapsFullManager    = "full_manager"
	ImplicitCapsGovernanceOnly = "governance_only"

	OwnerChangeSyncAddNew     = "add_new"
	OwnerChangeSyncReplaceOld = "replace_old"
	OwnerChangeSyncNone       = "none"
)

// Policy holds runtime-tunable fine-grained ACL governance controls.
type Policy struct {
	EnableRolePrincipals                     bool
	EnableOrgCeilingsOnACL                   bool
	EnforceDelegationSuperset                bool
	ProtectLastSpaceManager                  bool
	EnforceHierarchyGuard                    bool
	OwnerTeamManagerImplicitManage           bool
	OwnerTeamImplicitRoleScope               string
	OwnerTeamImplicitCapabilitiesMode        string
	AutoSyncDepartmentRulesOnOwnerTeamChange string
	TeamRuleDefaultIncludeSubteams           bool
	SubteamRoleInheritanceMode               string
	AutoProvisionDepartmentSpaceRules        bool
	DefaultDepartmentMemberPreset            string
	MaxTemporaryRuleDays                     int
	ExpiredRuleCleanupEnabled                bool
	ExpiredRuleCleanupIntervalMinutes        int
}

type policyJSON struct {
	EnableRolePrincipals                     bool   `json:"enableRolePrincipals"`
	EnableOrgCeilingsOnACL                   bool   `json:"enableOrgCeilingsOnACL"`
	EnforceDelegationSuperset                bool   `json:"enforceDelegationSuperset"`
	ProtectLastSpaceManager                  bool   `json:"protectLastSpaceManager"`
	EnforceHierarchyGuard                    bool   `json:"enforceHierarchyGuard"`
	OwnerTeamManagerImplicitManage           bool   `json:"ownerTeamManagerImplicitManage"`
	OwnerTeamImplicitRoleScope               string `json:"ownerTeamImplicitRoleScope"`
	OwnerTeamImplicitCapabilitiesMode        string `json:"ownerTeamImplicitCapabilitiesMode"`
	AutoSyncDepartmentRulesOnOwnerTeamChange string `json:"autoSyncDepartmentRulesOnOwnerTeamChange"`
	TeamRuleDefaultIncludeSubteams           bool   `json:"teamRuleDefaultIncludeSubteams"`
	SubteamRoleInheritanceMode               string `json:"subteamRoleInheritanceMode"`
	AutoProvisionDepartmentSpaceRules        bool   `json:"autoProvisionDepartmentSpaceRules"`
	DefaultDepartmentMemberPreset            string `json:"defaultDepartmentMemberPreset"`
	MaxTemporaryRuleDays                     int    `json:"maxTemporaryRuleDays"`
	ExpiredRuleCleanupEnabled                bool   `json:"expiredRuleCleanupEnabled"`
	ExpiredRuleCleanupIntervalMinutes        int    `json:"expiredRuleCleanupIntervalMinutes"`
}

func DefaultPolicy() Policy {
	return Policy{
		EnableRolePrincipals:                     true,
		EnableOrgCeilingsOnACL:                   true,
		EnforceDelegationSuperset:                true,
		ProtectLastSpaceManager:                  true,
		EnforceHierarchyGuard:                    true,
		OwnerTeamManagerImplicitManage:           true,
		OwnerTeamImplicitRoleScope:               ImplicitRoleOwnerOnly,
		OwnerTeamImplicitCapabilitiesMode:        ImplicitCapsFullManager,
		AutoSyncDepartmentRulesOnOwnerTeamChange: OwnerChangeSyncAddNew,
		TeamRuleDefaultIncludeSubteams:           true,
		SubteamRoleInheritanceMode:               SubteamRolePreserveMemberRole,
		AutoProvisionDepartmentSpaceRules:        true,
		DefaultDepartmentMemberPreset:            "editor",
		MaxTemporaryRuleDays:                     90,
		ExpiredRuleCleanupEnabled:                true,
		ExpiredRuleCleanupIntervalMinutes:        60,
	}
}

func normalizeImplicitRoleScope(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ImplicitRoleManagerAndAbove:
		return ImplicitRoleManagerAndAbove
	default:
		return ImplicitRoleOwnerOnly
	}
}

func normalizeImplicitCapsMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ImplicitCapsGovernanceOnly:
		return ImplicitCapsGovernanceOnly
	default:
		return ImplicitCapsFullManager
	}
}

func normalizeOwnerChangeSyncMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case OwnerChangeSyncReplaceOld:
		return OwnerChangeSyncReplaceOld
	case OwnerChangeSyncNone:
		return OwnerChangeSyncNone
	default:
		return OwnerChangeSyncAddNew
	}
}

func normalizeSubteamRoleMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case SubteamRoleFlattenToMember:
		return SubteamRoleFlattenToMember
	default:
		return SubteamRolePreserveMemberRole
	}
}

func normalizeDefaultMemberPreset(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "none", "viewer", "reader", "contributor_append", "editor", "sync_editor":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "editor"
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
			{
				Key:            "ownerTeamImplicitRoleScope",
				Type:           runtimecfg.TypeString,
				Default:        def.OwnerTeamImplicitRoleScope,
				Enum:           []string{ImplicitRoleOwnerOnly, ImplicitRoleManagerAndAbove},
				HotReload:      true,
				DescriptionKey: "acl.cfg_owner_team_implicit_role_scope",
			},
			{
				Key:            "ownerTeamImplicitCapabilitiesMode",
				Type:           runtimecfg.TypeString,
				Default:        def.OwnerTeamImplicitCapabilitiesMode,
				Enum:           []string{ImplicitCapsFullManager, ImplicitCapsGovernanceOnly},
				HotReload:      true,
				DescriptionKey: "acl.cfg_owner_team_implicit_capabilities_mode",
			},
			{
				Key:            "autoSyncDepartmentRulesOnOwnerTeamChange",
				Type:           runtimecfg.TypeString,
				Default:        def.AutoSyncDepartmentRulesOnOwnerTeamChange,
				Enum:           []string{OwnerChangeSyncAddNew, OwnerChangeSyncReplaceOld, OwnerChangeSyncNone},
				HotReload:      true,
				DescriptionKey: "acl.cfg_auto_sync_department_rules_on_owner_team_change",
			},
			{Key: "teamRuleDefaultIncludeSubteams", Type: runtimecfg.TypeBool, Default: def.TeamRuleDefaultIncludeSubteams, HotReload: true, DescriptionKey: "acl.cfg_team_rule_default_include_subteams"},
			{
				Key:            "subteamRoleInheritanceMode",
				Type:           runtimecfg.TypeString,
				Default:        def.SubteamRoleInheritanceMode,
				Enum:           []string{SubteamRolePreserveMemberRole, SubteamRoleFlattenToMember},
				HotReload:      true,
				DescriptionKey: "acl.cfg_subteam_role_inheritance_mode",
			},
			{
				Key:            "autoProvisionDepartmentSpaceRules",
				Type:           runtimecfg.TypeBool,
				Default:        def.AutoProvisionDepartmentSpaceRules,
				HotReload:      true,
				DescriptionKey: "acl.cfg_auto_provision_department_space_rules",
			},
			{
				Key:            "defaultDepartmentMemberPreset",
				Type:           runtimecfg.TypeString,
				Default:        def.DefaultDepartmentMemberPreset,
				Enum:           []string{"editor", "sync_editor", "contributor_append", "reader", "viewer", "none"},
				HotReload:      true,
				DescriptionKey: "acl.cfg_default_department_member_preset",
			},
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
		OwnerTeamManagerImplicitManage:           def.OwnerTeamManagerImplicitManage,
		OwnerTeamImplicitRoleScope:               def.OwnerTeamImplicitRoleScope,
		OwnerTeamImplicitCapabilitiesMode:        def.OwnerTeamImplicitCapabilitiesMode,
		AutoSyncDepartmentRulesOnOwnerTeamChange: def.AutoSyncDepartmentRulesOnOwnerTeamChange,
		TeamRuleDefaultIncludeSubteams:           def.TeamRuleDefaultIncludeSubteams,
		SubteamRoleInheritanceMode:               def.SubteamRoleInheritanceMode,
		AutoProvisionDepartmentSpaceRules:        def.AutoProvisionDepartmentSpaceRules,
		DefaultDepartmentMemberPreset:            def.DefaultDepartmentMemberPreset,
		MaxTemporaryRuleDays:                     def.MaxTemporaryRuleDays,
		ExpiredRuleCleanupEnabled:                def.ExpiredRuleCleanupEnabled,
		ExpiredRuleCleanupIntervalMinutes:        def.ExpiredRuleCleanupIntervalMinutes,
	})
	if err != nil {
		return def
	}
	out := Policy{
		EnableRolePrincipals:                     loaded.EnableRolePrincipals,
		EnableOrgCeilingsOnACL:                   loaded.EnableOrgCeilingsOnACL,
		EnforceDelegationSuperset:                loaded.EnforceDelegationSuperset,
		ProtectLastSpaceManager:                  loaded.ProtectLastSpaceManager,
		EnforceHierarchyGuard:                    loaded.EnforceHierarchyGuard,
		OwnerTeamManagerImplicitManage:           loaded.OwnerTeamManagerImplicitManage,
		OwnerTeamImplicitRoleScope:               normalizeImplicitRoleScope(loaded.OwnerTeamImplicitRoleScope),
		OwnerTeamImplicitCapabilitiesMode:        normalizeImplicitCapsMode(loaded.OwnerTeamImplicitCapabilitiesMode),
		AutoSyncDepartmentRulesOnOwnerTeamChange: normalizeOwnerChangeSyncMode(loaded.AutoSyncDepartmentRulesOnOwnerTeamChange),
		TeamRuleDefaultIncludeSubteams:           loaded.TeamRuleDefaultIncludeSubteams,
		SubteamRoleInheritanceMode:        normalizeSubteamRoleMode(loaded.SubteamRoleInheritanceMode),
		AutoProvisionDepartmentSpaceRules: loaded.AutoProvisionDepartmentSpaceRules,
		DefaultDepartmentMemberPreset:     normalizeDefaultMemberPreset(loaded.DefaultDepartmentMemberPreset),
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
