// Package entropy declares the narrow generation port. The caller owns the
// alphabet, length, uniqueness constraints and presentation of failure.
// A release may share one Generator or io.Reader across concurrent requests
// and multiple consumers. Its provider must support concurrent calls.
package entropy

import (
	"crypto/rand"
	"fmt"
	"io"
)

type Generator interface {
	Generate(string, int) (string, error)
}
type GenerateFunc func(string, int) (string, error)

func (f GenerateFunc) Generate(alphabet string, size int) (string, error) {
	return f(alphabet, size)
}

// Reader supplies cryptographic random bytes when a caller embeds a leaf
// without explicit bindings.
func Reader(source io.Reader) io.Reader {
	if source != nil {
		return source
	}
	return rand.Reader
}

// UUIDv4 encodes 16 bytes from the bound reader as an RFC 9562 version 4 UUID.
func UUIDv4(source io.Reader) (string, error) {
	var id [16]byte
	if _, err := io.ReadFull(Reader(source), id[:]); err != nil {
		return "", err
	}
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:]), nil
}
