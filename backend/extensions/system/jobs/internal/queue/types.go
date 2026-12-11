// Package queue defines vendor-neutral job lease types shared within system.jobs.
package queue

import (
	"encoding/json"
	"time"
)

// ClaimedJob represents one active leased attempt owned by a worker.
type ClaimedJob struct {
	JobID       string
	Queue       string
	Kind        string
	DedupeKey   string
	Payload     []byte
	Checkpoint  json.RawMessage
	Attempt     int
	MaxAttempts int
	LeaseToken  string
	LeaseUntil  time.Time
}
