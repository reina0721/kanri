// Package api exposes the self-service access request workflow contracts for spaces and nodes.
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound         = errors.New("access request or target not found")
	ErrForbidden        = errors.New("permission denied")
	ErrInvalidInput     = errors.New("invalid access request input")
	ErrConflict         = errors.New("an active access request already exists for this target")
	ErrRateLimited      = errors.New("reminder sent too recently")
	ErrAlreadyResolved  = errors.New("access request has already been resolved")
	ErrAlreadyHasAccess = errors.New("requester already holds the requested capabilities")
	ErrUnavailable      = errors.New("access requests service unavailable")
)

const (
	TargetSpace = "space"
	TargetNode  = "node"

	StatusPending   = "pending"
	StatusApproved  = "approved"
	StatusRejected  = "rejected"
	StatusCancelled = "cancelled"

	TierViewer    = "viewer"
	TierCommenter = "commenter"
	TierDownload  = "download"
	TierEditor    = "editor"
	TierManager   = "manager"

	ScopeReview = "review"
	ScopeMine   = "mine"
)

// CapabilitiesForTier returns the canonical atomic ACL capabilities granted by a user-facing tier.
func CapabilitiesForTier(tier string) ([]string, bool) {
	switch tier {
	case TierViewer:
		return []string{"browse", "preview"}, true
	case TierCommenter:
		return []string{"browse", "preview"}, true
	case TierDownload:
		return []string{"browse", "preview", "download"}, true
	case TierEditor:
		return []string{"browse", "preview", "download", "create", "edit", "rename_move", "history_view"}, true
	case TierManager:
		return []string{
			"browse", "preview", "download", "create", "edit", "rename_move",
			"delete", "history_view", "history_restore", "sync_push", "share", "manage_acl",
		}, true
	default:
		return nil, false
	}
}

type AccessRequest struct {
	RequestID          string
	SpaceID            string
	SpaceName          string
	TargetKind         string
	TargetID           string
	TargetName         string
	TargetNodeKind     string
	RequesterAccountID string
	RequestedTier      string
	Reason             string
	Status             string
	ApproverAccountIDs []string
	GrantedTier        string
	GrantedRuleID      string
	GrantedExpiresAt   *int64
	ReviewerAccountID  string
	ReviewNote         string
	ReviewedAt         *int64
	RemindCount        int
	LastRemindedAt     *int64
	CreatedAt          int64
	UpdatedAt          int64
}

type ProbeResult struct {
	SpaceID             string
	SpaceName           string
	TargetKind          string
	TargetID            string
	TargetName          string
	TargetNodeKind      string
	CurrentCapabilities []string
	HasPreviewAccess    bool
	HasEditAccess       bool
	CanRequest          bool
	ApproverCount       int
	PendingRequest      *AccessRequest
}

type CreateRequestInput struct {
	RequesterAccountID string
	SuperAdmin         bool
	SpaceID            string
	NodeID             string
	RequestedTier      string
	Reason             string
}

type ApproveRequestInput struct {
	RequestID         string
	ReviewerAccountID string
	SuperAdmin        bool
	GrantedTier       string
	ExpiresAt         *int64
	InheritToChildren *bool
	ReviewNote        string
}

type RejectRequestInput struct {
	RequestID         string
	ReviewerAccountID string
	SuperAdmin        bool
	ReviewNote        string
}

type ListInboxFilter struct {
	Scope    string // "review" | "mine"
	Status   string // "" | "pending" | "approved" | "rejected"
	SpaceID  string
	Page     int
	PageSize int
}

type ListResult struct {
	Items    []AccessRequest
	Total    int64
	Page     int
	PageSize int
}

type Store interface {
	ProbeTarget(ctx context.Context, actorAccountID string, superAdmin bool, spaceID, nodeID string) (ProbeResult, error)
	CreateRequest(ctx context.Context, in CreateRequestInput) (AccessRequest, error)
	ListInbox(ctx context.Context, actorAccountID string, superAdmin bool, filter ListInboxFilter) (ListResult, error)
	ApproveRequest(ctx context.Context, in ApproveRequestInput) (AccessRequest, error)
	RejectRequest(ctx context.Context, in RejectRequestInput) (AccessRequest, error)
	RemindRequest(ctx context.Context, actorAccountID, requestID string) (AccessRequest, error)
}
