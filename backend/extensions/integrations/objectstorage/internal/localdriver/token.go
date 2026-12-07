package localdriver

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
)

const (
	ActionPut  = "put"
	ActionGet  = "get"
	ActionPart = "part"

	maxTokenLength = 4096
)

var (
	ErrInvalidToken = errors.New("invalid local storage token")
	ErrTokenExpired = errors.New("local storage token expired")
	ErrSizeExceeded = errors.New("upload exceeds maximum allowed bytes")
)

// LocalTokenClaims matches the structural contract shared with edge consumers
// without requiring cross-leaf package imports.
type LocalTokenClaims = struct {
	Action      string
	Key         string
	UploadID    string
	ContentType string
	Disposition string
	PartNumber  int32
	MaxBytes    int64
	ExpiresAt   int64
}

type wireTokenClaims struct {
	Action      string `json:"a"`
	Key         string `json:"k"`
	UploadID    string `json:"u,omitempty"`
	ContentType string `json:"ct,omitempty"`
	Disposition string `json:"cd,omitempty"`
	PartNumber  int32  `json:"pn,omitempty"`
	MaxBytes    int64  `json:"mb,omitempty"`
	ExpiresAt   int64  `json:"exp"`
}

func signToken(secret []byte, claims LocalTokenClaims) (string, error) {
	if len(secret) == 0 {
		return "", objectstore.ErrUnavailable
	}
	wire := wireTokenClaims{
		Action:      claims.Action,
		Key:         claims.Key,
		UploadID:    claims.UploadID,
		ContentType: claims.ContentType,
		Disposition: claims.Disposition,
		PartNumber:  claims.PartNumber,
		MaxBytes:    claims.MaxBytes,
		ExpiresAt:   claims.ExpiresAt,
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	mac := computeMAC(secret, payload)
	sig := base64.RawURLEncoding.EncodeToString(mac)
	return payload + "." + sig, nil
}

func verifyTokenWithSecret(secret []byte, token string, now time.Time) (LocalTokenClaims, error) {
	if len(secret) == 0 {
		return LocalTokenClaims{}, objectstore.ErrUnavailable
	}
	if len(token) == 0 || len(token) > maxTokenLength {
		return LocalTokenClaims{}, ErrInvalidToken
	}
	payload, sigB64, ok := strings.Cut(token, ".")
	if !ok || payload == "" || sigB64 == "" || strings.Contains(sigB64, ".") {
		return LocalTokenClaims{}, ErrInvalidToken
	}
	gotSig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil || len(gotSig) != sha256.Size {
		return LocalTokenClaims{}, ErrInvalidToken
	}
	wantSig := computeMAC(secret, payload)
	if !hmac.Equal(gotSig, wantSig) {
		return LocalTokenClaims{}, ErrInvalidToken
	}

	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return LocalTokenClaims{}, ErrInvalidToken
	}
	var wire wireTokenClaims
	if err := json.Unmarshal(raw, &wire); err != nil {
		return LocalTokenClaims{}, ErrInvalidToken
	}

	claims := LocalTokenClaims{
		Action:      wire.Action,
		Key:         wire.Key,
		UploadID:    wire.UploadID,
		ContentType: wire.ContentType,
		Disposition: wire.Disposition,
		PartNumber:  wire.PartNumber,
		MaxBytes:    wire.MaxBytes,
		ExpiresAt:   wire.ExpiresAt,
	}
	if err := validateClaims(claims); err != nil {
		return LocalTokenClaims{}, err
	}
	if claims.ExpiresAt <= 0 || now.UTC().Unix() > claims.ExpiresAt {
		return LocalTokenClaims{}, ErrTokenExpired
	}
	return claims, nil
}

func validateClaims(claims LocalTokenClaims) error {
	if !objectstore.ValidObjectKey(claims.Key) {
		return ErrInvalidToken
	}
	if claims.MaxBytes < 0 {
		return ErrInvalidToken
	}
	switch claims.Action {
	case ActionPut, ActionGet:
		return nil
	case ActionPart:
		if !validUploadID(claims.UploadID) || claims.PartNumber < 1 || claims.PartNumber > maxPartNumber {
			return ErrInvalidToken
		}
		return nil
	default:
		return ErrInvalidToken
	}
}

func computeMAC(secret []byte, payload string) []byte {
	h := hmac.New(sha256.New, secret)
	_, _ = h.Write([]byte(payload)) // hash.Hash.Write never returns an error per Go stdlib contract.
	return h.Sum(nil)
}

// VerifyToken validates an HMAC-signed local upload or download URL token.
func (s *Store) VerifyToken(token string, now time.Time) (LocalTokenClaims, error) {
	if now.IsZero() {
		now = clock.Now(s.clock)
	}
	s.mu.RLock()
	secret := s.signingKey
	open := s.root != nil
	s.mu.RUnlock()
	if !open || len(secret) == 0 {
		return LocalTokenClaims{}, objectstore.ErrUnavailable
	}
	return verifyTokenWithSecret(secret, token, now)
}

// VerifyDownload validates an expiring local download token and returns object metadata hints.
func (s *Store) VerifyDownload(token string) (key, contentType, disposition string, err error) {
	claims, err := s.VerifyToken(token, clock.Now(s.clock))
	if err != nil {
		return "", "", "", err
	}
	if claims.Action != ActionGet {
		return "", "", "", ErrInvalidToken
	}
	return claims.Key, claims.ContentType, claims.Disposition, nil
}
