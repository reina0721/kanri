// Package api exposes document comments, inline/version annotations, and
// ACL-gated @mention contracts.
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound              = errors.New("comment or target document not found")
	ErrForbidden             = errors.New("permission denied")
	ErrInvalidInput          = errors.New("invalid comment input")
	ErrDisabled              = errors.New("document comments are disabled")
	ErrUnavailable           = errors.New("comments service unavailable")
	ErrAttachmentInvalid     = errors.New("invalid comment attachment")
	ErrAttachmentQuarantined = errors.New("comment attachment quarantined")
	ErrAttachmentNotFound    = errors.New("comment attachment not found")
)

const (
	StatusOpen     = "open"
	StatusResolved = "resolved"
)

type Actor struct {
	AccountID  string
	SuperAdmin bool
}

type AttachmentRef struct {
	BlobHash  string
	Filename  string
	MIMEType  string
	SizeBytes int64
}

type AttachmentInput struct {
	BlobHash string
	Filename string
}

type StreamGrant struct {
	URL       string
	Method    string
	Headers   map[string]string
	ExpiresAt int64
}

type Comment struct {
	CommentID       string
	SpaceID         string
	NodeID          string
	VersionNo       int64
	ParentCommentID string
	AnchorType      string
	AnchorRef       string
	AnchorRelStart  string
	AnchorRelEnd    string
	Body            string
	Attachments     []AttachmentRef
	Mentions        []string
	Status          string
	AuthorAccountID string
	ResolvedBy      string
	ResolvedAt      *int64
	CreatedAt       int64
	UpdatedAt       int64
}

type CreateInput struct {
	SpaceID         string
	NodeID          string
	VersionNo       int64
	ParentCommentID string
	AnchorType      string
	AnchorRef       string
	AnchorRelStart  string
	AnchorRelEnd    string
	Body            string
	Attachments     []AttachmentInput
	Actor           Actor
}

type ListFilter struct {
	VersionNo *int64
	Status    string
	Page      int
	PageSize  int
}

type Store interface {
	List(ctx context.Context, spaceID, nodeID string, filter ListFilter, actor Actor) ([]Comment, int64, error)
	Create(ctx context.Context, in CreateInput) (Comment, error)
	Update(ctx context.Context, spaceID, nodeID, commentID, body string, actor Actor) (Comment, error)
	Delete(ctx context.Context, spaceID, nodeID, commentID string, actor Actor) error
	Resolve(ctx context.Context, spaceID, nodeID, commentID string, actor Actor) (Comment, error)
	Reopen(ctx context.Context, spaceID, nodeID, commentID string, actor Actor) (Comment, error)
	AttachmentStore
}

// AttachmentStore is implemented by Store to mint ACL-gated comment attachment grants and scan CAS refs.
type AttachmentStore interface {
	IssueAttachmentGrant(ctx context.Context, spaceID, nodeID, commentID, blobHash, action string, actor Actor) (StreamGrant, error)
	ReferencedBlobHashes(ctx context.Context) (map[string]struct{}, error)
}
