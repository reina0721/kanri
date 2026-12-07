package credentials

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"

	"github.com/matoous/go-nanoid/v2"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
)

const (
	// MaxPasswordBytes rejects absurd payloads cleanly instead of silently truncating at 72 bytes (Decision D3).
	MaxPasswordBytes = 1024
	accountAlphabet  = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
)

type rejectedError string

func (e rejectedError) Error() string          { return string(e) }
func (e rejectedError) BusinessRejected() bool { return true }

var (
	ErrPasswordMismatch error = rejectedError("password mismatch")
	ErrPasswordTooLong  error = rejectedError("password exceeds maximum allowed length")
	ErrPasswordEmpty    error = rejectedError("password is empty")
)

// HashSessionToken returns the SHA-256 hex digest of an opaque raw session token.
// Raw tokens are never stored in MongoDB.
func HashSessionToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// NewOpaqueToken generates a cryptographically random URL-safe opaque token (32 random bytes -> 43 chars).
func NewOpaqueToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// NewID generates a random alphanumeric identifier.
func NewID(random entropy.Generator, size int) (string, error) {
	if random == nil {
		random = entropy.GenerateFunc(gonanoid.Generate)
	}
	return random.Generate(accountAlphabet, size)
}

// NewSession generates a fresh opaque session token.
func NewSession(random entropy.Generator) (string, string, error) {
	token, err := NewOpaqueToken()
	if err != nil {
		return "", "", err
	}
	return token, "", nil
}
