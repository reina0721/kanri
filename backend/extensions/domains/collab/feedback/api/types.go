// Package api exposes the user feedback and issue triage domain contracts.
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound              = errors.New("feedback item not found")
	ErrDisabled              = errors.New("user feedback is disabled")
	ErrForbidden             = errors.New("feedback operation forbidden")
	ErrInvalidInput          = errors.New("invalid feedback input")
	ErrRateLimited           = errors.New("feedback submission rate limit exceeded")
	ErrAttachmentInvalid     = errors.New("invalid feedback attachment")
	ErrAttachmentQuarantined = errors.New("feedback attachment quarantined")
	ErrAttachmentNotFound    = errors.New("feedback attachment not found")
	ErrClosed                = errors.New("feedback item is closed for replies")
	ErrUnavailable           = errors.New("feedback service unavailable")
)

const (
	StatusOpen       = "open"
	StatusTriaging   = "triaging"
	StatusInProgress = "in_progress"
	StatusResolved   = "resolved"
	StatusClosed     = "closed"
	StatusWontFix    = "wont_fix"

	PriorityLow    = "low"
	PriorityMedium = "medium"
	PriorityHigh   = "high"
	PriorityUrgent = "urgent"

	AuthorRoleReporter = "reporter"
	AuthorRoleAdmin    = "admin"
)

// AttachmentRef describes one validated CAS blob attached to a feedback ticket or reply.
type AttachmentRef struct {
	BlobHash  string
	Filename  string
	MIMEType  string
	SizeBytes int64
}

// AttachmentInput carries caller-supplied attachment identifiers verified against CAS blobs.
type AttachmentInput struct {
	BlobHash string
	Filename string
}

// ClientContext stores optional sanitized diagnostic context captured at submission time.
type ClientContext struct {
	App        string
	AppVersion string
	PageURL    string
	SpaceID    string
	NodeID     string
	Locale     string
	Viewport   string
	UserAgent  string
}

// FeedbackItem represents one user-submitted feedback ticket.
type FeedbackItem struct {
	FeedbackID        string
	TicketNo          int64
	TicketCode        string
	ReporterAccountID string
	Category          string
	Priority          string
	Status            string
	Title             string
	Description       string
	Attachments       []AttachmentRef
	Tags              []string
	AssigneeAccountID string
	ResolutionNote    string
	ClientContext     *ClientContext
	ReplyCount        int64
	LastReplyAt       *int64
	ResolvedAt        *int64
	ClosedAt          *int64
	CreatedAt         int64
	UpdatedAt         int64
}

// FeedbackMessage represents one public reply or admin-only internal note on a ticket.
type FeedbackMessage struct {
	ReplyID         string
	FeedbackID      string
	AuthorAccountID string
	AuthorRole      string
	IsInternal      bool
	Body            string
	Attachments     []AttachmentRef
	CreatedAt       int64
	UpdatedAt       int64
}

// FeedbackDetail bundles one ticket with its chronological reply timeline.
type FeedbackDetail struct {
	Item    FeedbackItem
	Replies []FeedbackMessage
}

// FeedbackSummary reports aggregate ticket counts by lifecycle status.
type FeedbackSummary struct {
	Total      int64
	Open       int64
	Triaging   int64
	InProgress int64
	Resolved   int64
	Closed     int64
	WontFix    int64
	Unassigned int64
}

// StreamGrant represents a short-lived HMAC preview or download URL for an attachment.
type StreamGrant struct {
	URL       string
	Method    string
	Headers   map[string]string
	ExpiresAt int64
}

// CreateFeedbackInput submits a new user feedback ticket.
type CreateFeedbackInput struct {
	ReporterAccountID string
	Category          string
	Priority          string
	Title             string
	Description       string
	Attachments       []AttachmentInput
	ClientContext     *ClientContext
}

// AddReplyInput appends a reporter follow-up or admin reply/internal note.
type AddReplyInput struct {
	FeedbackID      string
	AuthorAccountID string
	AuthorRole      string
	IsInternal      bool
	Body            string
	Attachments     []AttachmentInput
}

// AdminUpdateInput applies partial triage updates to a feedback ticket.
type AdminUpdateInput struct {
	FeedbackID        string
	ActorAccountID    string
	Status            *string
	Priority          *string
	Category          *string
	AssigneeAccountID *string
	Tags              *[]string
	ResolutionNote    *string
}

// ListFeedbackFilter filters either user-owned or admin-wide feedback lists.
type ListFeedbackFilter struct {
	ReporterAccountID string
	AssigneeAccountID string
	Status            string
	Category          string
	Priority          string
	Query             string
	SortBy            string // "createdAt" | "updatedAt" | "priority"
	SortOrder         string // "asc" | "desc"
	Page              int
	PageSize          int
}

// BulkFeedbackInput applies one batch mutation across selected feedback IDs.
type BulkFeedbackInput struct {
	ActorAccountID    string
	FeedbackIDs       []string
	Action            string // "update" | "delete"
	Status            *string
	Priority          *string
	AssigneeAccountID *string
}

// BulkFeedbackResult summarizes how many tickets were affected in a bulk mutation.
type BulkFeedbackResult struct {
	Affected int64
}

// RetentionSweepResult reports closed tickets removed during one retention sweep.
type RetentionSweepResult struct {
	DeletedTickets int64
	DeletedReplies int64
}

// SummaryProvider is the narrow dashboard SPI ("feedback.summary-provider@1").
type SummaryProvider interface {
	OpenFeedbackCount(ctx context.Context) (int64, error)
}

// Store is the core feedback domain port ("feedback.store@1").
type Store interface {
	SummaryProvider
	CreateFeedback(ctx context.Context, in CreateFeedbackInput) (FeedbackItem, error)
	ListMine(ctx context.Context, reporterAccountID string, filter ListFeedbackFilter) ([]FeedbackItem, int64, error)
	GetMine(ctx context.Context, reporterAccountID, feedbackID string) (FeedbackDetail, error)
	AddUserReply(ctx context.Context, reporterAccountID string, in AddReplyInput) (FeedbackMessage, error)
	IssueUserAttachmentGrant(ctx context.Context, reporterAccountID, feedbackID, blobHash, action string) (StreamGrant, error)

	AdminList(ctx context.Context, filter ListFeedbackFilter) ([]FeedbackItem, int64, FeedbackSummary, error)
	AdminSummary(ctx context.Context) (FeedbackSummary, error)
	AdminGet(ctx context.Context, feedbackID string) (FeedbackDetail, error)
	AdminUpdate(ctx context.Context, in AdminUpdateInput) (FeedbackItem, error)
	AdminAddReply(ctx context.Context, in AddReplyInput) (FeedbackMessage, error)
	AdminBulk(ctx context.Context, in BulkFeedbackInput) (BulkFeedbackResult, error)
	AdminDelete(ctx context.Context, feedbackID string) error
	IssueAdminAttachmentGrant(ctx context.Context, actorAccountID, feedbackID, blobHash, action string) (StreamGrant, error)

	ReferencedBlobHashes(ctx context.Context) (map[string]struct{}, error)
	CleanupAccount(ctx context.Context, accountID string) error
	RunRetentionSweep(ctx context.Context, now int64) (RetentionSweepResult, error)
}
