// Package api exposes fine-grained space/directory/file ACL evaluation,
// permission presets, and lifecycle synchronization contracts.
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound               = errors.New("acl rule or preset not found")
	ErrPresetKeyTaken         = errors.New("acl preset key already exists")
	ErrBuiltinProtected       = errors.New("built-in preset cannot be deleted")
	ErrInvalidInput           = errors.New("invalid acl input")
	ErrForbidden              = errors.New("acl management permission required")
	ErrDelegationExceedsActor = errors.New("cannot grant acl capabilities not held by actor")
	ErrLastManagerProtected   = errors.New("cannot remove or downgrade the last space manager rule")
	ErrHierarchyProtected     = errors.New("cannot revoke or deny access of space owner or superior")
	ErrTempRuleExceedsMaxDays = errors.New("temporary acl rule expiry exceeds configured limit")
	ErrRolePrincipalsDisabled = errors.New("role-targeted acl rules are disabled by runtime policy")
)

const (
	TargetSpace = "space"
	TargetNode  = "node"

	PrincipalUser     = "user"
	PrincipalTeam     = "team"
	PrincipalRole     = "role"
	PrincipalAllUsers = "all_users"

	TeamRoleScopeAny             = "any"
	TeamRoleScopeManagerAndAbove = "manager_and_above"
	TeamRoleScopeOwnerOnly       = "owner_only"

	EffectAllow = "allow"
	EffectDeny  = "deny"

	CapBrowse         = "browse"
	CapPreview        = "preview"
	CapDownload       = "download"
	CapCreate         = "create"
	CapEdit           = "edit"
	CapRenameMove     = "rename_move"
	CapDelete         = "delete"
	CapHistoryView    = "history_view"
	CapHistoryRestore = "history_restore"
	CapSyncPush       = "sync_push"
	CapShare          = "share"
	CapManageACL      = "manage_acl"

	ProtectedFilterAll               = "all"
	ProtectedFilterStepUp            = "step_up"
	ProtectedFilterApproval          = "approval"
	ProtectedFilterIPRestricted      = "ip_restricted"
	ProtectedFilterBrokenInheritance = "broken_inheritance"
)

// AllCapabilities returns the canonical ordered list of 12 atomic capabilities.
func AllCapabilities() []string {
	return []string{
		CapBrowse,
		CapPreview,
		CapDownload,
		CapCreate,
		CapEdit,
		CapRenameMove,
		CapDelete,
		CapHistoryView,
		CapHistoryRestore,
		CapSyncPush,
		CapShare,
		CapManageACL,
	}
}

// NodeTarget identifies one node (or space root when NodeID == "") and its
// ordered ancestor node IDs (outermost folder to immediate parent).
type NodeTarget = struct {
	NodeID      string
	AncestorIDs []string
}

// Decision is an unnamed struct alias returned across leaves by acl.evaluator@1.
type Decision = struct {
	Capabilities []string
	TraverseOnly bool
}

// EvaluateInput asks for effective capabilities of one account on one space/node.
type EvaluateInput = struct {
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	AccountID   string
	SuperAdmin  bool
}

// RuleMatch records one rule's role during Explain evaluation.
type RuleMatch = struct {
	RuleID            string
	TargetKind        string
	TargetID          string
	PrincipalKind     string
	PrincipalID       string
	IncludeSubteams   bool
	TeamRoleScope     string
	Effect            string
	Capabilities      []string
	PresetKey         string
	InheritToChildren bool
	BlockedByNodeID   string
}

// OrgCeilingHit records capabilities stripped by an organizational SCP ceiling during Explain.
type OrgCeilingHit = struct {
	TeamID       string
	TeamName     string
	Pattern      string
	Capabilities []string
}

// ExplainResult gives administrators full visibility into why capabilities were granted or denied.
type ExplainResult = struct {
	SpaceID                 string
	NodeID                  string
	AccountID               string
	Effective               []string
	TraverseOnly            bool
	InheritParent           bool
	InheritanceBrokenAt     string
	SuperAdminOverride      bool
	OwnerTeamImplicitManage bool
	MatchedAllowRules       []RuleMatch
	MatchedDenyRules        []RuleMatch
	BlockedAncestorRules    []RuleMatch
	BlockedByOrgCeilings    []OrgCeilingHit
}

// Evaluator is exposed as acl.evaluator@1 for library/spaces and sync/desktop.
type Evaluator interface {
	Evaluate(ctx context.Context, in EvaluateInput) (Decision, error)
	EvaluateBatch(ctx context.Context, spaceID, accountID string, superAdmin bool, targets []NodeTarget) (map[string]Decision, error)
	AccessibleSpaceIDs(ctx context.Context, accountID string) ([]string, error)
	SpaceACLEpoch(ctx context.Context, spaceID string) (int64, error)
	Explain(ctx context.Context, in EvaluateInput) (ExplainResult, error)
}

// SpaceLifecycle is exposed as acl.space-lifecycle@1 for library/spaces.
type SpaceLifecycle interface {
	InitSpaceOwner(ctx context.Context, spaceID, ownerAccountID string, now int64) error
	SyncNodeAncestors(ctx context.Context, spaceID string, nodeAncestors map[string][]string, now int64) error
	PurgeNodeRules(ctx context.Context, spaceID string, nodeIDs []string, now int64) error
	PurgeSpaceRules(ctx context.Context, spaceID string) error
}

// EffectiveNodePolicy is an unnamed struct alias returned across leaves by acl.policy-evaluator@1.
type EffectiveNodePolicy = struct {
	InheritParent    bool
	RequireStepUp2FA bool
	ApprovalRequired bool
	AllowedCIDRs     []string
}

// ProtectedNodePolicyFilter is an unnamed struct alias consumed across leaves by acl.policy-evaluator@1.
type ProtectedNodePolicyFilter = struct {
	SpaceID  string
	Filter   string
	Page     int
	PageSize int
}

// PolicyEvaluator is exposed as acl.policy-evaluator@1 for library/spaces, library/locks, and access/dlp.
type PolicyEvaluator interface {
	EffectiveNodePolicy(ctx context.Context, spaceID, nodeID string, ancestorIDs []string) (EffectiveNodePolicy, error)
	ListProtectedNodePolicies(ctx context.Context, filter ProtectedNodePolicyFilter) ([]NodePolicy, int64, error)
}

// GrantUserAccessInput is an unnamed struct alias consumed across leaves by acl.rule-granter@1.
type GrantUserAccessInput = struct {
	SpaceID           string
	TargetKind        string // "space" | "node"
	TargetID          string // spaceID or nodeID
	TargetAncestorIDs []string
	UserAccountID     string
	Capabilities      []string
	PresetKey         string
	InheritToChildren bool
	ExpiresAt         *int64
	Note              string
	ActorAccountID    string
	Now               int64
}

// RuleGranter is exposed as acl.rule-granter@1 for access/accessrequests to atomically
// materialize approved access requests and look up space managers without cross-leaf imports.
type RuleGranter interface {
	GrantUserAccess(ctx context.Context, in GrantUserAccessInput) (ruleID string, err error)
	ListSpaceManagers(ctx context.Context, spaceID string) ([]string, error)
}

type Rule struct {
	RuleID            string
	SpaceID           string
	TargetKind        string
	TargetID          string
	TargetAncestorIDs []string
	PrincipalKind     string
	PrincipalID       string
	IncludeSubteams   bool
	TeamRoleScope     string
	Effect            string
	Capabilities      []string
	PresetKey         string
	InheritToChildren bool
	ExpiresAt         *int64
	Note              string
	CreatedBy         string
	CreatedAt         int64
	UpdatedAt         int64
}

// NodePolicy is an unnamed struct alias returned across leaves by acl.policy-evaluator@1.
type NodePolicy = struct {
	SpaceID          string
	NodeID           string
	InheritParent    bool
	RequireStepUp2FA bool
	ApprovalRequired bool
	AllowedCIDRs     []string
	UpdatedBy        string
	UpdatedAt        int64
}

type UpdateNodePolicyInput struct {
	SpaceID          string
	NodeID           string
	InheritParent    *bool
	RequireStepUp2FA *bool
	ApprovalRequired *bool
	AllowedCIDRs     []string
	HasAllowedCIDRs  bool
	ActorID          string
	Now              int64
}

type Preset struct {
	PresetID          string
	Key               string
	Name              string
	Description       string
	Builtin           bool
	AllowCapabilities []string
	DenyCapabilities  []string
	CreatedAt         int64
	UpdatedAt         int64
}

type CreateRuleInput struct {
	SpaceID           string
	TargetKind        string
	TargetID          string
	TargetAncestorIDs []string
	PrincipalKind     string
	PrincipalID       string
	IncludeSubteams   *bool
	TeamRoleScope     string
	Effect            string
	Capabilities      []string
	PresetKey         string
	InheritToChildren bool
	ExpiresAt         *int64
	Note              string
	ActorID           string
	Now               int64
}

type UpdateRuleInput struct {
	SpaceID           string
	RuleID            string
	IncludeSubteams   *bool
	TeamRoleScope     *string
	Effect            *string
	Capabilities      []string
	HasCapabilities   bool
	InheritToChildren *bool
	ExpiresAt         *int64
	ClearExpiry       bool
	Note              *string
	Now               int64
}

type CreatePresetInput struct {
	Key               string
	Name              string
	Description       string
	AllowCapabilities []string
	DenyCapabilities  []string
	Now               int64
}

type UpdatePresetInput struct {
	PresetID          string
	Name              *string
	Description       *string
	AllowCapabilities []string
	HasAllow          bool
	DenyCapabilities  []string
	HasDeny           bool
	Now               int64
}

type Store interface {
	Evaluator
	SpaceLifecycle
	PolicyEvaluator
	ListPresets(ctx context.Context) ([]Preset, error)
	GetPresetByKey(ctx context.Context, key string) (Preset, error)
	CreatePreset(ctx context.Context, in CreatePresetInput) (Preset, error)
	UpdatePreset(ctx context.Context, in UpdatePresetInput) (Preset, error)
	DeletePreset(ctx context.Context, presetID string) error
	ListTargetRules(ctx context.Context, spaceID, targetKind, targetID string) ([]Rule, bool, error)
	GetRule(ctx context.Context, spaceID, ruleID string) (Rule, error)
	CreateRules(ctx context.Context, inputs []CreateRuleInput) ([]Rule, error)
	UpdateRule(ctx context.Context, in UpdateRuleInput) (Rule, error)
	DeleteRule(ctx context.Context, spaceID, ruleID string, now int64) error
	SetNodeInheritance(ctx context.Context, spaceID, nodeID string, inheritParent bool, actorID string, now int64) (NodePolicy, error)
	GetNodePolicy(ctx context.Context, spaceID, nodeID string) (NodePolicy, error)
	UpdateNodePolicy(ctx context.Context, in UpdateNodePolicyInput) (NodePolicy, error)
	ListDirectRulesForAccount(ctx context.Context, accountID string) ([]Rule, error)
	RevokeDirectRulesForAccount(ctx context.Context, accountID string, now int64) (int64, error)
}

type TeamRuleStore interface {
	CountRulesForTeam(ctx context.Context, teamID string) (int64, error)
	PurgeRulesForTeam(ctx context.Context, teamID string, now int64) (int64, error)
	ListRulesForTeam(ctx context.Context, teamID string) (direct []Rule, inherited []Rule, err error)
}

type RoleRuleStore interface {
	CountRulesForRole(ctx context.Context, roleName string) (int64, error)
	RenameRoleInRules(ctx context.Context, oldName, newName string, now int64) (int64, error)
	PurgeRulesForRole(ctx context.Context, roleName string, now int64) (int64, error)
	ListRulesForRole(ctx context.Context, roleName string) ([]Rule, error)
	PurgeExpiredRules(ctx context.Context, now int64) (int64, error)
}
