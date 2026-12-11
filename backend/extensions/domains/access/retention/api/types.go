// Package api exposes Legal Hold and WORM retention governance contracts.
package api

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
)

var (
	ErrNotFound            = errors.New("retention hold or policy not found")
	ErrInvalidInput        = errors.New("invalid retention input")
	ErrAlreadyReleased     = errors.New("legal hold is already released")
	ErrComplianceProtected = errors.New("compliance-mode WORM policy cannot be shortened or deleted while active")
	ErrDisabled            = errors.New("retention governance is disabled")
	ErrUnavailable         = errors.New("retention service unavailable")
)

const (
	ScopeSpace   = "space"
	ScopeFolder  = "folder"
	ScopeNode    = "node"
	ScopeAccount = "account"

	HoldStatusActive   = "active"
	HoldStatusReleased = "released"

	WORMModeGovernance = "governance"
	WORMModeCompliance = "compliance"

	OpDelete      = "delete"
	OpPurge       = "purge"
	OpOverwrite   = "overwrite"
	OpMove        = "move"
	OpRestore     = "restore"
	OpTrashPolicy = "trash_policy"
)

// CheckInput is an unnamed struct alias enabling zero-import cross-leaf retention enforcement.
type CheckInput = struct {
	SpaceID        string
	NodeID         string
	AncestorIDs    []string
	OwnerAccountID string
	NodeCreatedAt  int64
	Operation      string
	NewTrashDays   int
	ActorIsAdmin   bool
}

// CheckResult is an unnamed struct alias reporting whether a mutation or purge is permitted.
type CheckResult = struct {
	Allowed       bool
	BlockedBy     string
	HoldID        string
	PolicyID      string
	CaseNumber    string
	RetainUntilAt int64
	Reason        string
}

// Guard is the zero-cycle enforcement port ("retention.guard@1") consumed by domains/library/spaces.
type Guard interface {
	CheckAllowed(ctx context.Context, in CheckInput) (CheckResult, error)
	PinBlob(ctx context.Context, blobHash, sourceType, sourceID, spaceID, nodeID string, retainUntil int64) error
}

// LegalHold represents an active or released preservation order.
type LegalHold struct {
	HoldID          string
	CaseNumber      string
	Name            string
	Reason          string
	ScopeType       string
	SpaceID         string
	TargetID        string
	Status          string
	CreatedBy       string
	CreatedAt       int64
	ReleasedBy      string
	ReleasedAt      int64
	ReleaseReason   string
}

// CreateLegalHoldInput creates a new Legal Hold preservation order.
type CreateLegalHoldInput struct {
	CaseNumber     string
	Name           string
	Reason         string
	ScopeType      string
	SpaceID        string
	TargetID       string
	ActorAccountID string
}

// WORMPolicy represents an immutable retention policy on a space or folder.
type WORMPolicy struct {
	PolicyID       string
	Name           string
	Description    string
	ScopeType      string
	SpaceID        string
	TargetID       string
	RetentionDays  int
	Mode           string
	ImmutableEdits bool
	Enabled        bool
	EffectiveFrom  int64
	CreatedBy      string
	CreatedAt      int64
	UpdatedBy      string
	UpdatedAt      int64
}

// CreateWORMPolicyInput creates a new WORM retention policy.
type CreateWORMPolicyInput struct {
	Name           string
	Description    string
	ScopeType      string
	SpaceID        string
	TargetID       string
	RetentionDays  int
	Mode           string
	ImmutableEdits bool
	Enabled        *bool
	ActorAccountID string
}

// UpdateWORMPolicyInput updates a WORM retention policy (compliance-mode rules strictly enforced).
type UpdateWORMPolicyInput struct {
	PolicyID       string
	Name           *string
	Description    *string
	RetentionDays  *int
	ImmutableEdits *bool
	Enabled        *bool
	ActorAccountID string
}

// SpaceRetentionStatus summarizes active holds and WORM policies applying to a space for Web UI badges.
type SpaceRetentionStatus struct {
	SpaceID      string
	HasLegalHold bool
	HasWORM      bool
	Holds        []LegalHold
	WORMPolicies []WORMPolicy
}

// Store is the administrative management port ("retention.store@1").
type Store interface {
	ListLegalHolds(ctx context.Context, status, scopeType, spaceID string, page, pageSize int) ([]LegalHold, int64, error)
	CreateLegalHold(ctx context.Context, in CreateLegalHoldInput) (LegalHold, error)
	ReleaseLegalHold(ctx context.Context, holdID, reason, actorAccountID string) (LegalHold, error)
	ListWORMPolicies(ctx context.Context, spaceID string, page, pageSize int) ([]WORMPolicy, int64, error)
	CreateWORMPolicy(ctx context.Context, in CreateWORMPolicyInput) (WORMPolicy, error)
	UpdateWORMPolicy(ctx context.Context, in UpdateWORMPolicyInput) (WORMPolicy, error)
	DeleteWORMPolicy(ctx context.Context, policyID, actorAccountID string) error
	SpaceStatus(ctx context.Context, spaceID string) (SpaceRetentionStatus, error)
	PinnedBlobHashes(ctx context.Context) (map[string]struct{}, error)
	ComplianceSnapshot(ctx context.Context, filter compliance.Filter) (compliance.SectionSnapshot, error)
}
