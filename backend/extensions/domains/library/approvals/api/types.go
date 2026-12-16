// Package api exposes optional per-directory document publish approval contracts.
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound        = errors.New("approval request not found")
	ErrForbidden       = errors.New("approval permission denied")
	ErrInvalidInput    = errors.New("invalid approval input")
	ErrAlreadyDecided  = errors.New("approval request is no longer pending")
	ErrSelfApproval    = errors.New("submitter cannot approve their own request")
	ErrConflict        = errors.New("target file changed since draft was submitted")
	ErrDisabled        = errors.New("approval workflow is disabled")
	ErrLimitReached    = errors.New("pending approval limit reached for space")
	ErrContentTooLarge    = errors.New("draft exceeds inline diff size limit")
	ErrBlobMissing        = errors.New("referenced draft blob not found")
	ErrUnavailable        = errors.New("approval service unavailable")
	ErrDelegationDisabled = errors.New("stage delegation is disabled by administrator policy")
	ErrRemindCooldown     = errors.New("approval reminder is still in cooldown")
)

type RemindCooldownError struct {
	RetryAfterSeconds int
}

func (e RemindCooldownError) Error() string { return ErrRemindCooldown.Error() }

func (e RemindCooldownError) Is(target error) bool { return target == ErrRemindCooldown }

const (
	StatusPending    = "pending"
	StatusPublishing = "publishing"
	StatusApproved   = "approved"
	StatusRejected   = "rejected"
	StatusWithdrawn  = "withdrawn"
	StatusExpired    = "expired"

	StagePending   = "pending"
	StageActive    = "active"
	StageApproved  = "approved"
	StageRejected  = "rejected"
	StageEscalated = "escalated"
	StageSkipped   = "skipped"

	MyRolePendingReview = "pending_my_review"
	MyRoleSubmitted     = "submitted"
	MyRoleAll           = "all"

	ApproverModeExplicit        = "explicit"
	ApproverModeDirectManager   = "direct_manager"
	ApproverModeDepartmentOwner = "department_owner"
)

type ApprovalRecord struct {
	AccountID  string
	ReviewNote string
	ApprovedAt int64
}

type DelegationRecord struct {
	FromAccountID string
	ToAccountID   string
	Reason        string
	DelegatedBy   string
	DelegatedAt   int64
}

type StageSpec struct {
	Name                 string
	ApproverMode         string
	ReviewerAccountIDs   []string
	RequiredApprovals    int
	SLAHours             int
	EscalationAccountIDs []string
	EscalateToSuperior   bool
}

type ApprovalStage struct {
	Index                int
	Name                 string
	ApproverMode         string
	Status               string
	ReviewerAccountIDs   []string
	RequiredApprovals    int
	Approvals            []ApprovalRecord
	Delegations          []DelegationRecord
	SLAHours             int
	DueAt                int64
	EscalationAccountIDs []string
	EscalateToSuperior   bool
	EscalatedAt          *int64
	EscalatedTo          []string
	CompletedAt          *int64
}

type Actor struct {
	AccountID  string
	SuperAdmin bool
	HasScope   func(string) bool
}

func (a Actor) ScopeAllowed(scope string) bool {
	if a.HasScope == nil {
		return true
	}
	return a.HasScope(scope)
}

type Request struct {
	RequestID           string
	SpaceID             string
	SpaceName           string
	NodeID              string
	NodeName            string
	ParentID            string
	TargetName          string
	BaseVersionNo       int64
	DraftBlobHash       string
	DraftSizeBytes      int64
	DraftMIMEType       string
	Title               string
	ChangeNote          string
	Status              string
	SubmitterAccountID  string
	ReviewerAccountIDs  []string
	RequiredApprovals   int
	Approvals           []ApprovalRecord
	Stages              []ApprovalStage
	CurrentStageIndex   int
	EscalationCount     int
	LastRemindedAt      int64
	RemindCount         int
	DecidedBy           string
	ReviewNote          string
	PublishedNodeID     string
	PublishedVersionNo  int64
	PublishedRevisionNo int64
	ExpiresAt           int64
	CreatedAt           int64
	UpdatedAt           int64
	DecidedAt           *int64
}

type DiffLine struct {
	Op      string
	Text    string
	OldLine int
	NewLine int
}

type DraftDiff struct {
	RequestID     string
	NodeID        string
	BaseVersionNo int64
	Lines         []DiffLine
}

type SubmitInput struct {
	SpaceID            string
	NodeID             string
	ParentID           string
	TargetName         string
	BaseVersionNo      int64
	DraftBlobHash      string
	InlineText         *string
	MIMEType           string
	Title              string
	ChangeNote         string
	ReviewerAccountIDs []string
	RequiredApprovals  int
	Stages             []StageSpec
	Actor              Actor
	Now                int64
}

type DecisionInput struct {
	SpaceID    string
	RequestID  string
	ReviewNote string
	Actor      Actor
	Now        int64
}

type DelegateInput struct {
	SpaceID       string
	RequestID     string
	FromAccountID string
	ToAccountID   string
	Reason        string
	Actor         Actor
	Now           int64
}

type RemindInput struct {
	SpaceID   string
	RequestID string
	Note      string
	Actor     Actor
	Now       int64
}

type AdminListFilter struct {
	SpaceID            string
	Status             string
	OverdueOnly        bool
	EscalatedOnly      bool
	SubmitterAccountID string
	ReviewerAccountID  string
	Page               int
	PageSize           int
	Now                int64
}

type ApprovalSummary struct {
	PendingCount          int64
	ApprovedCount         int64
	RejectedCount         int64
	WithdrawnCount        int64
	ExpiredCount          int64
	EscalatedPendingCount int64
	OverduePendingCount   int64
	AvgTurnaroundMs       int64
}

type EscalationSweepResult struct {
	ExpiredCount   int64
	EscalatedCount int64
}

type Store interface {
	List(ctx context.Context, spaceID, status, nodeID string, actor Actor, page, pageSize int) ([]Request, int64, error)
	Get(ctx context.Context, spaceID, requestID string, actor Actor) (Request, error)
	Diff(ctx context.Context, spaceID, requestID string, actor Actor) (DraftDiff, error)
	Submit(ctx context.Context, in SubmitInput) (Request, error)
	Approve(ctx context.Context, in DecisionInput) (Request, error)
	Reject(ctx context.Context, in DecisionInput) (Request, error)
	Withdraw(ctx context.Context, in DecisionInput) (Request, error)
	PendingBlobHashes(ctx context.Context) (map[string]struct{}, error)
}

// AdvancedStore exposes multi-stage delegation, reminders, cross-space supervision queues, admin summary, and SLA escalation sweep.
type AdvancedStore interface {
	Delegate(ctx context.Context, in DelegateInput) (Request, error)
	AdminDelegate(ctx context.Context, in DelegateInput) (Request, error)
	Remind(ctx context.Context, in RemindInput) (Request, error)
	AdminRemind(ctx context.Context, in RemindInput) (Request, error)
	ListMyApprovals(ctx context.Context, role, status string, actor Actor, page, pageSize int) ([]Request, int64, error)
	AdminList(ctx context.Context, in AdminListFilter) ([]Request, int64, error)
	AdminDiff(ctx context.Context, requestID string) (DraftDiff, error)
	AdminSummary(ctx context.Context, now int64) (ApprovalSummary, error)
	RunEscalationSweep(ctx context.Context, now int64) (EscalationSweepResult, error)
}
