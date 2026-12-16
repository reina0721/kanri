package config

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "org.teams"

// Policy holds console-editable organization tree, managerial governance, and reporting-line limits.
type Policy struct {
	MaxHierarchyDepth                int
	MaxReportingDepth                int
	MaxBatchMembers                  int
	AllowTeamManagerSelfService      bool
	InheritManagementToSubteams      bool
	AncestorManagerCanManageSubteams bool
	ProtectLastTeamOwner                  bool
	DefaultMemberRole                     string
	ClearLeadAndPromoteReportsOnRemoveAll bool
}

type policyJSON struct {
	MaxHierarchyDepth                     int    `json:"maxHierarchyDepth"`
	MaxReportingDepth                     int    `json:"maxReportingDepth"`
	MaxBatchMembers                       int    `json:"maxBatchMembers"`
	AllowTeamManagerSelfService           bool   `json:"allowTeamManagerSelfService"`
	InheritManagementToSubteams           bool   `json:"inheritManagementToSubteams"`
	AncestorManagerCanManageSubteams      bool   `json:"ancestorManagerCanManageSubteams"`
	ProtectLastTeamOwner                  bool   `json:"protectLastTeamOwner"`
	DefaultMemberRole                     string `json:"defaultMemberRole"`
	ClearLeadAndPromoteReportsOnRemoveAll bool   `json:"clearLeadAndPromoteReportsOnRemoveAll"`
}

func DefaultPolicy() Policy {
	return Policy{
		MaxHierarchyDepth:                     10,
		MaxReportingDepth:                     12,
		MaxBatchMembers:                       200,
		AllowTeamManagerSelfService:           true,
		InheritManagementToSubteams:           true,
		AncestorManagerCanManageSubteams:      false,
		ProtectLastTeamOwner:                  true,
		DefaultMemberRole:                     "member",
		ClearLeadAndPromoteReportsOnRemoveAll: true,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Policy {
	def := DefaultPolicy()
	if reader == nil {
		return def
	}
	loaded, _, err := runtimecfg.Load(ctx, reader, Namespace, policyJSON{
		MaxHierarchyDepth:                def.MaxHierarchyDepth,
		MaxReportingDepth:                def.MaxReportingDepth,
		MaxBatchMembers:                  def.MaxBatchMembers,
		AllowTeamManagerSelfService:      def.AllowTeamManagerSelfService,
		InheritManagementToSubteams:      def.InheritManagementToSubteams,
		AncestorManagerCanManageSubteams: def.AncestorManagerCanManageSubteams,
		ProtectLastTeamOwner:                  def.ProtectLastTeamOwner,
		DefaultMemberRole:                     def.DefaultMemberRole,
		ClearLeadAndPromoteReportsOnRemoveAll: def.ClearLeadAndPromoteReportsOnRemoveAll,
	})
	if err != nil {
		return def
	}
	out := Policy{
		MaxHierarchyDepth:                     loaded.MaxHierarchyDepth,
		MaxReportingDepth:                     loaded.MaxReportingDepth,
		MaxBatchMembers:                       loaded.MaxBatchMembers,
		AllowTeamManagerSelfService:           loaded.AllowTeamManagerSelfService,
		InheritManagementToSubteams:           loaded.InheritManagementToSubteams,
		AncestorManagerCanManageSubteams:      loaded.AncestorManagerCanManageSubteams,
		ProtectLastTeamOwner:                  loaded.ProtectLastTeamOwner,
		DefaultMemberRole:                     strings.ToLower(strings.TrimSpace(loaded.DefaultMemberRole)),
		ClearLeadAndPromoteReportsOnRemoveAll: loaded.ClearLeadAndPromoteReportsOnRemoveAll,
	}
	if out.MaxHierarchyDepth < 2 || out.MaxHierarchyDepth > 32 {
		out.MaxHierarchyDepth = def.MaxHierarchyDepth
	}
	if out.MaxReportingDepth < 2 || out.MaxReportingDepth > 32 {
		out.MaxReportingDepth = def.MaxReportingDepth
	}
	if out.MaxBatchMembers < 10 || out.MaxBatchMembers > 1000 {
		out.MaxBatchMembers = def.MaxBatchMembers
	}
	switch out.DefaultMemberRole {
	case "member", "manager", "owner":
	default:
		out.DefaultMemberRole = def.DefaultMemberRole
	}
	return out
}

func Schema() runtimecfg.SchemaSpec {
	def := DefaultPolicy()
	minDepth, maxDepth := 2.0, 32.0
	minBatch, maxBatch := 10.0, 1000.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.teams",
		Fields: []runtimecfg.FieldSpec{
			{Key: "maxHierarchyDepth", Type: runtimecfg.TypeInt, Default: def.MaxHierarchyDepth, Min: &minDepth, Max: &maxDepth, HotReload: true, DescriptionKey: "teams.cfg_max_hierarchy_depth"},
			{Key: "maxReportingDepth", Type: runtimecfg.TypeInt, Default: def.MaxReportingDepth, Min: &minDepth, Max: &maxDepth, HotReload: true, DescriptionKey: "teams.cfg_max_reporting_depth"},
			{Key: "maxBatchMembers", Type: runtimecfg.TypeInt, Default: def.MaxBatchMembers, Min: &minBatch, Max: &maxBatch, HotReload: true, DescriptionKey: "teams.cfg_max_batch_members"},
			{Key: "allowTeamManagerSelfService", Type: runtimecfg.TypeBool, Default: def.AllowTeamManagerSelfService, HotReload: true, DescriptionKey: "teams.cfg_allow_team_manager_self_service"},
			{Key: "inheritManagementToSubteams", Type: runtimecfg.TypeBool, Default: def.InheritManagementToSubteams, HotReload: true, DescriptionKey: "teams.cfg_inherit_management_to_subteams"},
			{Key: "ancestorManagerCanManageSubteams", Type: runtimecfg.TypeBool, Default: def.AncestorManagerCanManageSubteams, HotReload: true, DescriptionKey: "teams.cfg_ancestor_manager_can_manage_subteams"},
			{Key: "protectLastTeamOwner", Type: runtimecfg.TypeBool, Default: def.ProtectLastTeamOwner, HotReload: true, DescriptionKey: "teams.cfg_protect_last_team_owner"},
			{Key: "defaultMemberRole", Type: runtimecfg.TypeString, Default: def.DefaultMemberRole, Enum: []string{"member", "manager", "owner"}, HotReload: true, DescriptionKey: "teams.cfg_default_member_role"},
			{Key: "clearLeadAndPromoteReportsOnRemoveAll", Type: runtimecfg.TypeBool, Default: def.ClearLeadAndPromoteReportsOnRemoveAll, HotReload: true, DescriptionKey: "teams.cfg_clear_lead_and_promote_reports_on_remove_all"},
		},
	}
}
