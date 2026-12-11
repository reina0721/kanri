// Package api exposes optional per-directory document publish approval contracts.
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound         = errors.New("approval request not found")
	ErrForbidden        = errors.New("approval permission denied")
	ErrInvalidInput     = errors.New("invalid approval input")
	ErrAlreadyDecided   = errors.New("approval request is no longer pending")
	ErrSelfApproval     = errors.New("submitter cannot approve their own request")
	ErrConflict         = errors.New("target file changed since draft was submitted")
	ErrDisabled         = errors.New("approval workflow is disabled")
	ErrLimitReached     = errors.New("pending approval limit reached for space")
	ErrContentTooLarge  = errors.New("draft exceeds inline diff size limit")
	ErrBlobMissing      = errors.New("referenced draft blob not found")
	ErrUnavailable      = errors.New("approval service unavailable")
)

const (
	StatusPending    = "pending"
	StatusPublishing = "publishing"
	StatusApproved   = "approved"
	StatusRejected   = "rejected"
	StatusWithdrawn  = "withdrawn"
	StatusExpired    = "expired"
)

type ApprovalRecord struct {
	AccountID  string
	ReviewNote string
	ApprovedAt int64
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
	NodeID              string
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
