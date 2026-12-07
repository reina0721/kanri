// Package operation carries immutable execution identity independently of a host.
package operation

import (
	"crypto/rand"
	"encoding/hex"
)

type Info struct {
	Owner, Name              string
	CorrelationID, TraceLink string
}

// NewCorrelationID generates a server-owned, 128-bit execution identifier.
func NewCorrelationID() string {
	var id [16]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}
