package telemetry

import (
	"context"
	"time"
)

// LogEntry is a sanitized, bounded runtime log record captured for admin diagnostics and SSE tailing.
type LogEntry struct {
	Seq           uint64         `json:"seq"`
	Time          time.Time      `json:"time"`
	Level         string         `json:"level"`
	Category      string         `json:"category"`
	Message       string         `json:"message"`
	Owner         string         `json:"owner,omitempty"`
	Operation     string         `json:"operation,omitempty"`
	CorrelationID string         `json:"correlationId,omitempty"`
	TraceID       string         `json:"traceId,omitempty"`
	Attrs         map[string]any `json:"attrs,omitempty"`
}

// LogQueryFilter narrows captured runtime log entries for query or live SSE streaming.
type LogQueryFilter struct {
	MinLevel      string
	Query         string
	Category      string
	Operation     string
	CorrelationID string
	TraceID       string
	SinceSeq      uint64
	Limit         int
}

// LogBufferStats summarizes in-memory log buffer health and active level override state.
type LogBufferStats struct {
	Capacity          int        `json:"capacity"`
	Buffered          int        `json:"buffered"`
	TotalCaptured     uint64     `json:"totalCaptured"`
	DroppedEvents     uint64     `json:"droppedEvents"`
	ActiveSubscribers int        `json:"activeSubscribers"`
	CurrentLevel      string     `json:"currentLevel"`
	BaseLevel         string     `json:"baseLevel"`
	OverrideExpiresAt *time.Time `json:"overrideExpiresAt,omitempty"`
}

// LogInspector provides read-only inspection, bounded live streaming, and TTL-scoped
// log level actuation over the process's structured logger ("telemetry.log-inspector@1").
type LogInspector interface {
	Query(filter LogQueryFilter) (entries []LogEntry, latestSeq uint64)
	Subscribe(ctx context.Context, filter LogQueryFilter) (<-chan LogEntry, func())
	Stats() LogBufferStats
	SetCapacity(capacity int)
	SetLevelWithTTL(level string, ttl time.Duration) (LogBufferStats, error)
	ResetLevel() LogBufferStats
}
