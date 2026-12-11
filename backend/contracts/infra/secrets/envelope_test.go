package secrets

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestKeyringCipherEncryptDecryptRewrapAndNegativeControls(t *testing.T) {
	k1, err := ParseKeyEntry("k1:000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f", "k1")
	if err != nil {
		t.Fatal(err)
	}
	k2, err := ParseKeyEntry("k2:f0e1d2c3b4a5968778695a4b3c2d1e0ff0e1d2c3b4a5968778695a4b3c2d1e0f", "k2")
	if err != nil {
		t.Fatal(err)
	}

	// Disabled cipher passes legacy plaintext cleanly and rejects encrypted envelopes.
	disabled := NewKeyringCipher(nil, nil, "", nil)
	if disabled.Enabled() {
		t.Fatal("expected disabled cipher")
	}
	if plain, err := disabled.Decrypt("legacy-plaintext", []byte("aad")); err != nil || string(plain) != "legacy-plaintext" {
		t.Fatalf("legacy plaintext passthrough failed: %q %v", plain, err)
	}

	c1 := NewKeyringCipher(&k1, nil, "env", nil)
	if !c1.Enabled() || c1.ActiveKeyID() != "k1" {
		t.Fatalf("unexpected c1 status: %+v", c1.KeyringStatus())
	}
	aad := []byte("runtimeconfig:mail.delivery:password")
	enc, err := c1.Encrypt([]byte("s3cr3t-pass"), aad)
	if err != nil || !strings.HasPrefix(enc, EnvelopePrefix+"k1:") {
		t.Fatalf("Encrypt = (%q, %v)", enc, err)
	}
	got, err := c1.Decrypt(enc, aad)
	if err != nil || string(got) != "s3cr3t-pass" {
		t.Fatalf("Decrypt = (%q, %v)", got, err)
	}

	// Negative control: wrong AAD must fail closed.
	if _, err := c1.Decrypt(enc, []byte("different-aad")); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("wrong AAD = %v, want ErrDecryptFailed", err)
	}
	// Negative control: disabled cipher rejects enc:v1: ciphertext.
	if _, err := disabled.Decrypt(enc, aad); !errors.Is(err, ErrCipherDisabled) {
		t.Fatalf("disabled decrypt = %v, want ErrCipherDisabled", err)
	}

	// Rotate to k2 with k1 in previous keys: decrypts k1 and rewraps to k2.
	c2 := NewKeyringCipher(&k2, []KeyEntry{k1}, "env", nil)
	if plain, err := c2.Decrypt(enc, aad); err != nil || string(plain) != "s3cr3t-pass" {
		t.Fatalf("c2 decrypt old k1 = (%q, %v)", plain, err)
	}
	rewrapped, changed, err := c2.Rewrap(enc, aad)
	if err != nil || !changed || !strings.HasPrefix(rewrapped, EnvelopePrefix+"k2:") {
		t.Fatalf("Rewrap = (%q, %v, %v)", rewrapped, changed, err)
	}
	if _, changed2, err := c2.Rewrap(rewrapped, aad); err != nil || changed2 {
		t.Fatalf("second Rewrap must be no-op, got changed=%v err=%v", changed2, err)
	}
	// Legacy plaintext gets encrypted on Rewrap.
	upgraded, changed3, err := c2.Rewrap("legacy-secret", aad)
	if err != nil || !changed3 || !strings.HasPrefix(upgraded, EnvelopePrefix+"k2:") {
		t.Fatalf("legacy Rewrap = (%q, %v, %v)", upgraded, changed3, err)
	}
	if plain, err := c2.Decrypt(upgraded, aad); err != nil || string(plain) != "legacy-secret" {
		t.Fatalf("Decrypt upgraded legacy = (%q, %v)", plain, err)
	}

	// DEK wrap/unwrap roundtrip + chunk nonce uniqueness.
	dek := bytes.Repeat([]byte{0x42}, 32)
	wrapped, keyID, err := c2.WrapDEK(dek, []byte("blobs/ab/cd"))
	if err != nil || keyID != "k2" {
		t.Fatalf("WrapDEK = (%q, %q, %v)", wrapped, keyID, err)
	}
	unwrapped, err := c2.UnwrapDEK(wrapped, []byte("blobs/ab/cd"))
	if err != nil || !bytes.Equal(unwrapped, dek) {
		t.Fatalf("UnwrapDEK mismatch: %v", err)
	}
	n0, _ := DeriveChunkNonce(dek, "blobs/ab/cd", 0)
	n1, _ := DeriveChunkNonce(dek, "blobs/ab/cd", 1)
	if n0 == n1 {
		t.Fatal("chunk nonces must differ across chunk indices")
	}
}
