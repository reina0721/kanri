package store

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

type EffectiveNodePolicy = struct {
	InheritParent    bool
	RequireStepUp2FA bool
	ApprovalRequired bool
	AllowedCIDRs     []string
}

type ACLPolicyEvaluator interface {
	EffectiveNodePolicy(ctx context.Context, spaceID, nodeID string, ancestorIDs []string) (EffectiveNodePolicy, error)
}

type DLPCheckIPResult = struct {
	Allowed bool
	Reason  string
}

type DLPStepUpStatus = struct {
	Verified  bool
	Method    string
	ExpiresAt int64
}

type DLPEvaluator interface {
	CheckDownloadIP(ctx context.Context, clientIP string, nodeAllowedCIDRs []string) DLPCheckIPResult
	CheckStepUp(ctx context.Context, accountID, sessionID, scope, targetID string) (DLPStepUpStatus, error)
	RequireStepUpOnSensitiveDownload(ctx context.Context) bool
}

type TeamSummary = struct {
	TeamID          string
	Slug            string
	Name            string
	Kind            string
	ParentTeamID    string
	AncestorTeamIDs []string
	MemberCount     int64
}

type TeamsMembership interface {
	BatchTeamSummaries(ctx context.Context, teamIDs []string) (map[string]TeamSummary, error)
}

type LockCheckResult = struct {
	Allowed       bool
	LockedBy      string
	LockKind      string
	LockExpiresAt int64
}

type LocksChecker interface {
	CheckWriteAllowed(ctx context.Context, spaceID, nodeID, accountID string) (LockCheckResult, error)
}

type FulltextHit = struct {
	SpaceID string
	NodeID  string
	Score   float64
	Snippet string
}

type FulltextSearchResult = struct {
	Hits  []FulltextHit
	Total int64
}

type FulltextSearchProvider interface {
	Search(ctx context.Context, query string, spaceIDs []string, kind string, accountID string, superAdmin bool, page, pageSize int) (FulltextSearchResult, error)
}

type BlobGlobalPhysicalStats = struct {
	UniquePhysicalBytes int64
	BlobCount           int64
}

type blobPhysicalStatsProvider interface {
	GlobalPhysicalStats(ctx context.Context) (BlobGlobalPhysicalStats, error)
}

type blobGrantsWithCIDRs interface {
	IssueDownloadGrantWithCIDRs(ctx context.Context, in StreamGrantInput, allowedCIDRs []string) (PresignedGrant, error)
}

type Extensions struct {
	SharePolicy      SharePolicyReader
	ShareGrants      ShareGrants
	ShareAccounts    ShareAccounts
	SharePermissions SharePermissions
	PolicyEval       ACLPolicyEvaluator
	DLP              DLPEvaluator
	Teams            TeamsMembership
	RuntimeCfg       runtimecfg.Reader
	Events           domainevents.Dispatcher
	Locks            LocksChecker
	Search           FulltextSearchProvider
}

func (s *Store) SetExtensions(ext Extensions) {
	if s == nil {
		return
	}
	s.sharePolicy = ext.SharePolicy
	s.shareGrants = ext.ShareGrants
	s.shareAccounts = ext.ShareAccounts
	s.sharePermissions = ext.SharePermissions
	s.policyEval = ext.PolicyEval
	s.dlp = ext.DLP
	s.teams = ext.Teams
	s.runtimeCfg = ext.RuntimeCfg
	s.events = ext.Events
	s.locks = ext.Locks
	s.search = ext.Search
}
