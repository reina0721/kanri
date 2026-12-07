package proof

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
)

const saltedPrefix = "sha256$"

// HashSaltedCode hashes a high-entropy recovery or backup code with a random 16-byte salt
// using SHA-256 (fast, constant-time, zero bcrypt CPU DoS surface).
func HashSaltedCode(code string) (string, error) {
	var salt [16]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write(salt[:])
	h.Write([]byte(code))
	return saltedPrefix + hex.EncodeToString(salt[:]) + "$" + hex.EncodeToString(h.Sum(nil)), nil
}

// VerifySaltedCode checks code against a sha256$<salt>$<digest> record in constant time.
func VerifySaltedCode(stored, code string) bool {
	rest, ok := strings.CutPrefix(stored, saltedPrefix)
	if !ok {
		return false
	}
	saltHex, digestHex, ok := strings.Cut(rest, "$")
	if !ok {
		return false
	}
	salt, err := hex.DecodeString(saltHex)
	if err != nil || len(salt) == 0 {
		return false
	}
	expected, err := hex.DecodeString(digestHex)
	if err != nil || len(expected) != sha256.Size {
		return false
	}
	h := sha256.New()
	h.Write(salt)
	h.Write([]byte(code))
	actual := h.Sum(nil)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}
