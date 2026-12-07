package digest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

type Input interface {
	Next(context.Context) ([]byte, error)
}
type Report interface {
	Record(context.Context, string, bool) error
}
type Verifier struct {
	input  Input
	report Report
}

func Register(input Input, report Report) (*Verifier, error) { return &Verifier{input, report}, nil }

// The small archive has a stored SHA-256 checksum line followed by the payload.
func (v *Verifier) Check(ctx context.Context) error {
	raw, err := v.input.Next(ctx)
	if err != nil {
		return err
	}
	expected, payload, ok := strings.Cut(string(raw), "\n")
	actual := sha256.Sum256([]byte(payload))
	digest := hex.EncodeToString(actual[:])
	valid := ok && expected == digest
	if err := v.report.Record(ctx, digest, valid); err != nil {
		return err
	}
	if !valid {
		return errors.New("archive checksum mismatch")
	}
	return nil
}
