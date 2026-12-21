package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultChainStream is the canonical hash-chain stream identifier.
	DefaultChainStream = "primary"
	// CurrentHashVersion identifies the v1 SHA-256 canonical serialization format.
	CurrentHashVersion = 1
	// EnrichedHashVersion identifies the v2 SHA-256 canonical serialization format including attribution metadata.
	EnrichedHashVersion = 2
	// GenesisHash is the 64-hex-zero PrevHash anchor for sequence 1.
	GenesisHash = "0000000000000000000000000000000000000000000000000000000000000000"
)

// ComputeEntryHash returns the canonical SHA-256 hex digest binding a Fact to its
// monotonic sequence position and predecessor hash.
func ComputeEntryHash(f Fact) string {
	stream := f.ChainStream
	if stream == "" {
		stream = DefaultChainStream
	}
	prev := f.PrevHash
	if prev == "" {
		prev = GenesisHash
	}
	ver := f.HashVersion
	if ver <= 0 {
		ver = CurrentHashVersion
	}
	var b strings.Builder
	b.Grow(256)
	b.WriteByte('v')
	b.WriteString(strconv.Itoa(ver))
	b.WriteByte('|')
	b.WriteString(stream)
	b.WriteByte('|')
	b.WriteString(strconv.FormatInt(f.ChainSeq, 10))
	b.WriteByte('|')
	b.WriteString(prev)
	b.WriteByte('|')
	b.WriteString(f.ID)
	b.WriteByte('|')
	b.WriteString(f.CorrelationID)
	b.WriteByte('|')
	b.WriteString(f.Action)
	b.WriteByte('|')
	b.WriteString(f.Actor)
	b.WriteByte('|')
	b.WriteString(f.Object)
	b.WriteByte('|')
	b.WriteString(f.Outcome)
	b.WriteByte('|')
	b.WriteString(f.OccurredAt.UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano))
	if ver >= EnrichedHashVersion {
		b.WriteByte('|')
		b.WriteString(f.Category)
		b.WriteByte('|')
		b.WriteString(f.ActorDisplay)
		b.WriteByte('|')
		b.WriteString(f.ObjectDisplay)
		b.WriteByte('|')
		b.WriteString(f.ClientIP)
		b.WriteByte('|')
		b.WriteString(f.UserAgent)
		b.WriteByte('|')
		b.WriteString(f.SessionID)
		b.WriteByte('|')
		b.WriteString(f.Summary)
		b.WriteByte('|')
		b.WriteString(f.Details)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// VerifyOptions bounds a tamper-detection chain verification scan.
type VerifyOptions struct {
	Stream   string
	FromSeq  int64
	ToSeq    int64
	From     *time.Time
	To       *time.Time
	MaxItems int
}

// ChainAnomaly describes one cryptographic integrity failure detected during verification.
type ChainAnomaly struct {
	Seq      int64
	FactID   string
	Kind     string // hash_mismatch | prev_hash_mismatch | sequence_gap | missing_anchor
	Expected string
	Actual   string
	Message  string
}

// VerifyResult reports the cryptographic integrity status of an audit hash chain range.
type VerifyResult struct {
	Stream       string
	Valid        bool
	CheckedCount int64
	FirstSeq     int64
	LastSeq      int64
	LastHash     string
	AnchorSeq    int64
	AnchorHash   string
	Anomalies    []ChainAnomaly
}

// ChainVerifier verifies cryptographic hash-chain integrity and seals pending staged rows.
// Implementations of audit.Reader may optionally implement ChainVerifier.
type ChainVerifier interface {
	VerifyChain(ctx context.Context, opts VerifyOptions) (VerifyResult, error)
	SealPending(ctx context.Context, maxBatch int) (int64, error)
	WriteCheckpoint(ctx context.Context, stream string) (int64, string, error)
}

// ChainTailer yields strictly ordered sealed audit facts for downstream SIEM delivery.
// Implementations of audit.Reader may optionally implement ChainTailer.
type ChainTailer interface {
	TailAfterSeq(ctx context.Context, stream string, afterSeq int64, limit int) ([]Fact, error)
}
