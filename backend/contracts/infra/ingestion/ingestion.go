// Package ingestion defines the vendor-neutral content inspection and antivirus gate
// contract evaluated by storage/blobs before promoting uploaded bytes to CAS storage.
package ingestion

import (
	"context"
	"io"
)

// Action specifies how storage/blobs handles a blob after gate inspection.
type Action string

const (
	ActionAllow      Action = "allow"
	ActionAlert      Action = "alert"
	ActionBlock      Action = "block"
	ActionQuarantine Action = "quarantine"
)

// Finding describes a single DLP or antivirus match discovered inside an uploaded blob.
type Finding struct {
	RuleID   string `json:"ruleId"`
	Category string `json:"category"` // e.g. "cn_id_card", "bank_card", "secret_key", "custom_regex", "malware"
	Severity string `json:"severity"` // "low" | "medium" | "high" | "critical"
	Summary  string `json:"summary"`
	Count    int    `json:"count,omitempty"`
}

// Input provides bounded blob metadata and raw bytes (or sample) to an ingestion gate.
type Input struct {
	AccountID string
	SHA256    string
	SizeBytes int64
	MIMEType  string
	Filename  string
	Data      []byte
	Truncated bool
	Open      func() (io.ReadCloser, error)
}

// Verdict communicates the gate's policy decision back to storage/blobs.
type Verdict struct {
	Action   Action
	GateName string
	Reason   string
	Findings []Finding
}

// Gate inspects uploaded content prior to CAS promotion.
type Gate interface {
	Name() string
	Inspect(ctx context.Context, in Input) (Verdict, error)
}

// GateSink accepts passive ingestion gate contributions on blobs.ingestion-gates@1.
type GateSink interface {
	AddIngestionGate(Gate) error
}
