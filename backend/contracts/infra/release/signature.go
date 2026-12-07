package release

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	SignatureFormat    = 1
	SignatureAlgorithm = "ed25519"
	signatureDomain    = "kanri-release-v1\n"
)

// PublicKey represents a pinned Ed25519 verification key and its 16-hex-char SHA-256 prefix ID.
type PublicKey struct {
	ID  string
	Key ed25519.PublicKey
}

// SignatureEntry holds a single detached signature inside a .sig document.
type SignatureEntry struct {
	KeyID string `json:"keyId"`
	Sig   string `json:"sig"`
}

// SignatureSet is the detached .sig JSON envelope accompanying channel and release manifests.
type SignatureSet struct {
	Format     int              `json:"format"`
	Algorithm  string           `json:"algorithm"`
	Signatures []SignatureEntry `json:"signatures"`
}

// KeyID computes the canonical 16-character lowercase hex identifier of an Ed25519 public key.
func KeyID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8])
}

// GenerateSigningKey creates a fresh Ed25519 keypair for offline release signing.
func GenerateSigningKey() (PublicKey, ed25519.PrivateKey, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return PublicKey{}, nil, err
	}
	return PublicKey{ID: KeyID(pub), Key: pub}, priv, nil
}

// FormatPublicKey encodes a public key as "<keyId>:<base64>" for UPDATE_TRUSTED_PUBLIC_KEYS.
func FormatPublicKey(pub ed25519.PublicKey) string {
	return KeyID(pub) + ":" + base64.StdEncoding.EncodeToString(pub)
}

// ParsePrivateKey parses a base64-encoded Ed25519 seed (32 bytes) or private key (64 bytes).
func ParsePrivateKey(encoded string) (ed25519.PrivateKey, error) {
	raw, err := decodeBase64(strings.TrimSpace(encoded))
	if err != nil {
		return nil, fmt.Errorf("invalid base64 private key: %w", err)
	}
	switch len(raw) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(raw), nil
	default:
		return nil, errors.New("ed25519 private key requires 32-byte seed or 64-byte key")
	}
}

// ParseTrustedKeys parses comma- or whitespace-separated Ed25519 public keys ("<keyId>:<base64>" or "<base64>").
func ParseTrustedKeys(spec string) ([]PublicKey, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, nil
	}
	tokens := strings.FieldsFunc(spec, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	})
	seen := make(map[string]bool, len(tokens))
	out := make([]PublicKey, 0, len(tokens))
	for _, tok := range tokens {
		var explicitID string
		encoded := tok
		if idx := strings.IndexByte(tok, ':'); idx > 0 {
			candidate := strings.ToLower(tok[:idx])
			if len(candidate) == 16 && isLowerHex(candidate) {
				explicitID = candidate
				encoded = tok[idx+1:]
			}
		}
		raw, err := decodeBase64(encoded)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			return nil, errors.New("invalid ed25519 public key encoding")
		}
		pub := ed25519.PublicKey(raw)
		derivedID := KeyID(pub)
		if explicitID != "" && explicitID != derivedID {
			return nil, errors.New("ed25519 public key ID prefix does not match key material")
		}
		if !seen[derivedID] {
			seen[derivedID] = true
			out = append(out, PublicKey{ID: derivedID, Key: pub})
		}
	}
	slices.SortFunc(out, func(a, b PublicKey) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// SignPayload produces a domain-separated Ed25519 signature entry over payload.
func SignPayload(priv ed25519.PrivateKey, payload []byte) (SignatureEntry, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return SignatureEntry{}, errors.New("invalid ed25519 private key length")
	}
	pub := priv.Public().(ed25519.PublicKey)
	msg := domainMessage(payload)
	sig := ed25519.Sign(priv, msg)
	return SignatureEntry{
		KeyID: KeyID(pub),
		Sig:   base64.StdEncoding.EncodeToString(sig),
	}, nil
}

// SignPayloadSet wraps one or more private key signatures into a detached SignatureSet JSON document.
func SignPayloadSet(keys []ed25519.PrivateKey, payload []byte) ([]byte, error) {
	if len(keys) == 0 {
		return nil, errors.New("at least one signing key is required")
	}
	entries := make([]SignatureEntry, 0, len(keys))
	seen := make(map[string]bool, len(keys))
	for _, k := range keys {
		entry, err := SignPayload(k, payload)
		if err != nil {
			return nil, err
		}
		if !seen[entry.KeyID] {
			seen[entry.KeyID] = true
			entries = append(entries, entry)
		}
	}
	set := SignatureSet{
		Format:     SignatureFormat,
		Algorithm:  SignatureAlgorithm,
		Signatures: entries,
	}
	data, err := json.MarshalIndent(set, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// VerifyPayload checks that sigSetJSON contains at least one valid Ed25519 signature over payload from trusted.
func VerifyPayload(trusted []PublicKey, payload []byte, sigSetJSON []byte) (string, error) {
	if len(trusted) == 0 {
		return "", NewError(ErrUntrustedSignature, "no trusted release public keys configured")
	}
	dec := json.NewDecoder(bytes.NewReader(sigSetJSON))
	dec.DisallowUnknownFields()
	var set SignatureSet
	if err := dec.Decode(&set); err != nil || dec.More() {
		return "", NewError(ErrUntrustedSignature, "malformed signature set")
	}
	if set.Format != SignatureFormat || set.Algorithm != SignatureAlgorithm || len(set.Signatures) == 0 {
		return "", NewError(ErrUntrustedSignature, "unsupported signature envelope")
	}
	byID := make(map[string]ed25519.PublicKey, len(trusted))
	for _, k := range trusted {
		byID[k.ID] = k.Key
	}
	msg := domainMessage(payload)
	for _, entry := range set.Signatures {
		pub, ok := byID[strings.ToLower(strings.TrimSpace(entry.KeyID))]
		if !ok {
			continue
		}
		sigBytes, err := decodeBase64(strings.TrimSpace(entry.Sig))
		if err != nil || len(sigBytes) != ed25519.SignatureSize {
			continue
		}
		if ed25519.Verify(pub, msg, sigBytes) {
			return strings.ToLower(strings.TrimSpace(entry.KeyID)), nil
		}
	}
	return "", NewError(ErrUntrustedSignature, "no valid signature from a trusted key")
}

func domainMessage(payload []byte) []byte {
	msg := make([]byte, len(signatureDomain)+len(payload))
	copy(msg, signatureDomain)
	copy(msg[len(signatureDomain):], payload)
	return msg
}

func decodeBase64(s string) ([]byte, error) {
	if raw, err := base64.StdEncoding.DecodeString(s); err == nil {
		return raw, nil
	}
	return base64.RawStdEncoding.DecodeString(s)
}

func isLowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}
