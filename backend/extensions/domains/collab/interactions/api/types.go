// Package api exposes Cloud Doc reactions, Track Changes suggestions, and inline poll voting contracts.
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound     = errors.New("interaction resource not found")
	ErrForbidden    = errors.New("permission denied")
	ErrInvalidInput = errors.New("invalid interaction input")
	ErrConflict     = errors.New("interaction state conflict")
	ErrUnavailable  = errors.New("interactions service unavailable")
)

type Actor struct {
	AccountID  string
	SuperAdmin bool
}

type ReactionGroup struct {
	Emoji      string
	Count      int
	AccountIDs []string
	MeReacted  bool
}

type DocSuggestion struct {
	SuggestionID    string
	SpaceID         string
	NodeID          string
	AuthorAccountID string
	Quote           string
	ProposedText    string
	AnchorJSON      string
	Status          string // open | accepted | rejected
	ReviewedBy      string
	ReviewedAt      *int64
	CreatedAt       int64
	UpdatedAt       int64
}

type PollSummary struct {
	PollID     string
	SpaceID    string
	NodeID     string
	Title      string
	Options    []string
	Counts     map[string]int
	TotalVotes int
	MyOption   string
}

type Store interface {
	ListReactions(ctx context.Context, spaceID, nodeID string, actor Actor) ([]ReactionGroup, error)
	ToggleReaction(ctx context.Context, spaceID, nodeID, emoji string, actor Actor) ([]ReactionGroup, error)
	ListSuggestions(ctx context.Context, spaceID, nodeID string, actor Actor) ([]DocSuggestion, error)
	CreateSuggestion(ctx context.Context, spaceID, nodeID, quote, proposedText, anchorJSON string, actor Actor) (DocSuggestion, error)
	DecideSuggestion(ctx context.Context, spaceID, nodeID, suggestionID, status string, actor Actor) (DocSuggestion, error)
	WithdrawSuggestion(ctx context.Context, spaceID, nodeID, suggestionID string, actor Actor) (DocSuggestion, error)
	UpsertPoll(ctx context.Context, spaceID, nodeID, pollID, title string, options []string, actor Actor) (PollSummary, error)
	GetPoll(ctx context.Context, spaceID, nodeID, pollID string, actor Actor) (PollSummary, error)
	VotePoll(ctx context.Context, spaceID, nodeID, pollID, optionKey string, actor Actor) (PollSummary, error)
}
