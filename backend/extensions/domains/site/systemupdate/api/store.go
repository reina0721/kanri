// Package api declares neutral persistence contracts for system update configuration and operations.
package api

import (
	"context"
	"time"
)

type SourceRecord struct {
	Mode               string
	CustomFeedURL      string
	Channel            string
	AuthMode           string
	BearerToken        string `json:"-"`
	SecretResource     string
	LastSequence       uint64
	UpdatedByAccountID string
	UpdatedAt          time.Time
}

type OperationRecord struct {
	OperationID    string
	Action         string
	FromVersion    string
	TargetVersion  string
	Status         string
	FailureReason  string
	ActorAccountID string
	CreatedAt      time.Time
	CompletedAt    *time.Time
}

type Store interface {
	LoadConfig(ctx context.Context) (SourceRecord, bool, error)
	SaveConfig(ctx context.Context, rec SourceRecord) error
	AdvanceSequenceWatermark(ctx context.Context, seq uint64) error
	CreateOperation(ctx context.Context, op OperationRecord) error
	ReconcilePendingOperations(ctx context.Context, activeVersion, rolledBackFrom, failureReason string, transitionAt time.Time) error
	ListOperations(ctx context.Context, page, pageSize int) ([]OperationRecord, int64, error)
}
