package secrets

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	// EnvelopePrefix identifies v1 AES-256-GCM envelope-encrypted strings.
	EnvelopePrefix = "enc:v1:"
	// WrappedDEKPrefix identifies v1 AES-256-GCM wrapped 32-byte data encryption keys.
	WrappedDEKPrefix = "dek:v1:"
)

var (
	ErrCipherDisabled   = errors.New("envelope encryption is not configured")
	ErrInvalidEnvelope  = errors.New("invalid encrypted envelope format")
	ErrUnknownKeyID     = errors.New("envelope encryption key id not found in keyring")
	ErrDecryptFailed    = errors.New("envelope decryption authentication failed")
	ErrInvalidMasterKey = errors.New("invalid master encryption key")
)

// KeyringStatus summarizes active envelope encryption posture without exposing key bytes.
type KeyringStatus struct {
	Enabled     bool   `json:"enabled"`
	ActiveKeyID string `json:"activeKeyId,omitempty"`
	KeyCount    int    `json:"keyCount"`
	Source      string `json:"source"`
}

// EnvelopeCipher provides vendor-neutral AES-256-GCM envelope encryption and key rotation
// for persisted credentials and local object storage ("secrets.envelope@1").
type EnvelopeCipher interface {
	Enabled() bool
	ActiveKeyID() string
	KeyringStatus() KeyringStatus
	Encrypt(plaintext, aad []byte) (string, error)
	Decrypt(encoded string, aad []byte) ([]byte, error)
	Rewrap(encoded string, aad []byte) (string, bool, error)
	WrapDEK(dek, aad []byte) (wrapped string, keyID string, err error)
	UnwrapDEK(wrapped string, aad []byte) ([]byte, error)
}

// RotationResult summarizes one domain store's envelope re-wrapping pass.
type RotationResult struct {
	Target  string `json:"target"`
	Scanned int64  `json:"scanned"`
	Rotated int64  `json:"rotated"`
	Failed  int64  `json:"failed"`
	Error   string `json:"error,omitempty"`
}

// EnvelopeRotator is contributed passively to slot "secrets.envelope-rotators@1"
// so admin key rotation re-wraps credentials across domains without coupling cycles.
type EnvelopeRotator struct {
	ID     string
	Rotate func(ctx context.Context) (RotationResult, error)
}

// EnvelopeRotatorSink collects passive envelope rotators during assembly.
type EnvelopeRotatorSink interface {
	AddRotator(EnvelopeRotator) error
}

// KeyEntry represents one named 32-byte Key Encryption Key (KEK).
type KeyEntry struct {
	ID  string
	Key [32]byte
}

// ParseKeyEntry parses either "<keyId>:<rawOrHexOrBase64>" or a bare key string (default ID "k1").
// Hex-encoded 32-byte keys (64 hex chars) or standard/URL base64 32-byte keys are used directly;
// arbitrary passphrases are domain-separated via SHA-256 into a 32-byte AES-256 KEK.
func ParseKeyEntry(raw, defaultID string) (KeyEntry, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return KeyEntry{}, ErrInvalidMasterKey
	}
	id := strings.TrimSpace(defaultID)
	if id == "" {
		id = "k1"
	}
	secretPart := raw
	if left, right, ok := strings.Cut(raw, ":"); ok && isValidKeyID(strings.TrimSpace(left)) && strings.TrimSpace(right) != "" {
		id = strings.TrimSpace(left)
		secretPart = strings.TrimSpace(right)
	}
	if !isValidKeyID(id) {
		return KeyEntry{}, ErrInvalidMasterKey
	}
	var out KeyEntry
	out.ID = id
	if len(secretPart) == 64 {
		if decoded, err := hex.DecodeString(secretPart); err == nil && len(decoded) == 32 {
			copy(out.Key[:], decoded)
			return out, nil
		}
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if decoded, err := enc.DecodeString(secretPart); err == nil && len(decoded) == 32 {
			copy(out.Key[:], decoded)
			return out, nil
		}
	}
	sum := sha256.Sum256([]byte("kanri:kek:v1:" + id + ":" + secretPart))
	out.Key = sum
	return out, nil
}

func isValidKeyID(id string) bool {
	if len(id) == 0 || len(id) > 48 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
		if !ok {
			return false
		}
	}
	return true
}

// KeyringCipher implements EnvelopeCipher backed by an immutable in-memory KEK keyring.
type KeyringCipher struct {
	activeID string
	source   string
	keys     map[string][32]byte
	rand     io.Reader
}

// NewKeyringCipher constructs an EnvelopeCipher. When active is nil, the returned cipher is
// disabled (Enabled() == false) and transparently passes legacy plaintext through Decrypt.
func NewKeyringCipher(active *KeyEntry, previous []KeyEntry, source string, rnd io.Reader) *KeyringCipher {
	if rnd == nil {
		rnd = rand.Reader
	}
	c := &KeyringCipher{
		source: strings.TrimSpace(source),
		keys:   make(map[string][32]byte),
		rand:   rnd,
	}
	if c.source == "" {
		c.source = "none"
	}
	if active != nil {
		c.activeID = active.ID
		c.keys[active.ID] = active.Key
	}
	for _, prev := range previous {
		if prev.ID == "" {
			continue
		}
		if _, exists := c.keys[prev.ID]; !exists {
			c.keys[prev.ID] = prev.Key
		}
	}
	return c
}

func (c *KeyringCipher) Enabled() bool {
	return c != nil && c.activeID != "" && len(c.keys) > 0
}

func (c *KeyringCipher) ActiveKeyID() string {
	if !c.Enabled() {
		return ""
	}
	return c.activeID
}

func (c *KeyringCipher) KeyringStatus() KeyringStatus {
	if !c.Enabled() {
		return KeyringStatus{Enabled: false, KeyCount: 0, Source: "none"}
	}
	return KeyringStatus{
		Enabled:     true,
		ActiveKeyID: c.activeID,
		KeyCount:    len(c.keys),
		Source:      c.source,
	}
}

func (c *KeyringCipher) WrapDEK(dek, aad []byte) (string, string, error) {
	if !c.Enabled() {
		return "", "", ErrCipherDisabled
	}
	if len(dek) != 32 {
		return "", "", ErrInvalidEnvelope
	}
	kek := c.keys[c.activeID]
	sealed, err := sealGCM(kek[:], dek, wrapAAD(c.activeID, aad), c.rand)
	if err != nil {
		return "", "", err
	}
	return WrappedDEKPrefix + c.activeID + ":" + base64.RawURLEncoding.EncodeToString(sealed), c.activeID, nil
}

func (c *KeyringCipher) UnwrapDEK(wrapped string, aad []byte) ([]byte, error) {
	body, ok := strings.CutPrefix(wrapped, WrappedDEKPrefix)
	if !ok {
		return nil, ErrInvalidEnvelope
	}
	keyID, b64, ok := strings.Cut(body, ":")
	if !ok || keyID == "" || b64 == "" {
		return nil, ErrInvalidEnvelope
	}
	if c == nil {
		return nil, ErrCipherDisabled
	}
	kek, found := c.keys[keyID]
	if !found {
		return nil, fmt.Errorf("%w: %s", ErrUnknownKeyID, keyID)
	}
	raw, err := base64.RawURLEncoding.DecodeString(b64)
	if err != nil {
		return nil, ErrInvalidEnvelope
	}
	dek, err := openGCM(kek[:], raw, wrapAAD(keyID, aad))
	if err != nil || len(dek) != 32 {
		return nil, ErrDecryptFailed
	}
	return dek, nil
}

func (c *KeyringCipher) Encrypt(plaintext, aad []byte) (string, error) {
	if !c.Enabled() {
		return "", ErrCipherDisabled
	}
	var dek [32]byte
	if _, err := io.ReadFull(c.rand, dek[:]); err != nil {
		return "", err
	}
	kek := c.keys[c.activeID]
	wrappedDEK, err := sealGCM(kek[:], dek[:], wrapAAD(c.activeID, aad), c.rand)
	if err != nil {
		return "", err
	}
	ct, err := sealGCM(dek[:], plaintext, payloadAAD(c.activeID, aad), c.rand)
	if err != nil {
		return "", err
	}
	return EnvelopePrefix + c.activeID + ":" +
		base64.RawURLEncoding.EncodeToString(wrappedDEK) + ":" +
		base64.RawURLEncoding.EncodeToString(ct), nil
}

func (c *KeyringCipher) Decrypt(encoded string, aad []byte) ([]byte, error) {
	if !strings.HasPrefix(encoded, EnvelopePrefix) {
		// Backward-compatible transparent read of legacy plaintext records.
		return []byte(encoded), nil
	}
	if c == nil || len(c.keys) == 0 {
		return nil, ErrCipherDisabled
	}
	rest := strings.TrimPrefix(encoded, EnvelopePrefix)
	parts := strings.Split(rest, ":")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return nil, ErrInvalidEnvelope
	}
	keyID := parts[0]
	kek, ok := c.keys[keyID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownKeyID, keyID)
	}
	wrappedRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrInvalidEnvelope
	}
	ctRaw, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, ErrInvalidEnvelope
	}
	dek, err := openGCM(kek[:], wrappedRaw, wrapAAD(keyID, aad))
	if err != nil || len(dek) != 32 {
		return nil, ErrDecryptFailed
	}
	plain, err := openGCM(dek, ctRaw, payloadAAD(keyID, aad))
	if err != nil {
		return nil, ErrDecryptFailed
	}
	return plain, nil
}

// Rewrap upgrades either a legacy plaintext value or an older-keyID envelope to the active KEK.
// Returns (newValue, true, nil) when modified, or (encoded, false, nil) when already on ActiveKeyID.
func (c *KeyringCipher) Rewrap(encoded string, aad []byte) (string, bool, error) {
	if !c.Enabled() {
		return encoded, false, ErrCipherDisabled
	}
	if encoded == "" {
		return "", false, nil
	}
	if !strings.HasPrefix(encoded, EnvelopePrefix) {
		enc, err := c.Encrypt([]byte(encoded), aad)
		if err != nil {
			return "", false, err
		}
		return enc, true, nil
	}
	rest := strings.TrimPrefix(encoded, EnvelopePrefix)
	keyID, _, ok := strings.Cut(rest, ":")
	if !ok || keyID == "" {
		return "", false, ErrInvalidEnvelope
	}
	if keyID == c.activeID {
		return encoded, false, nil
	}
	plain, err := c.Decrypt(encoded, aad)
	if err != nil {
		return "", false, err
	}
	enc, err := c.Encrypt(plain, aad)
	if err != nil {
		return "", false, err
	}
	return enc, true, nil
}

// DeriveChunkNonce derives a deterministic 12-byte AES-GCM nonce for chunked at-rest object encryption
// using Go stdlib crypto/hkdf (HKDF-SHA256), guaranteeing unique nonces across chunks.
func DeriveChunkNonce(dek []byte, objectKey string, chunkIndex uint64) ([12]byte, error) {
	var nonce [12]byte
	info := fmt.Sprintf("kanri:chunk:v1:%s:%d", objectKey, chunkIndex)
	derived, err := hkdf.Key(sha256.New, dek, nil, info, len(nonce))
	if err != nil {
		return nonce, err
	}
	copy(nonce[:], derived)
	return nonce, nil
}

func wrapAAD(keyID string, aad []byte) []byte {
	out := make([]byte, 0, len(keyID)+len(aad)+16)
	out = append(out, "kanri:dek:v1:"...)
	out = append(out, keyID...)
	out = append(out, '|')
	out = append(out, aad...)
	return out
}

func payloadAAD(keyID string, aad []byte) []byte {
	out := make([]byte, 0, len(keyID)+len(aad)+16)
	out = append(out, "kanri:env:v1:"...)
	out = append(out, keyID...)
	out = append(out, '|')
	out = append(out, aad...)
	return out
}

func sealGCM(key, plaintext, aad []byte, rnd io.Reader) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rnd, nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plaintext, aad), nil
}

func openGCM(key, sealed, aad []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(sealed) < ns+gcm.Overhead() {
		return nil, ErrInvalidEnvelope
	}
	return gcm.Open(nil, sealed[:ns], sealed[ns:], aad)
}
