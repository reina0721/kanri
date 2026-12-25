// Package api exposes Model Context Protocol (MCP) audit log contracts.
package api

import "context"

type CallLog struct {
	LogID       string
	AccountID   string
	TokenID     string
	ToolName    string
	SpaceID     string
	NodeID      string
	Status      string // "ok" | "denied" | "error"
	DurationMs  int64
	Summary     string
	CreatedAt   int64
}

type Store interface {
	RecordCall(ctx context.Context, log CallLog) error
	ListMyCalls(ctx context.Context, accountID string, limit int) ([]CallLog, error)
}
