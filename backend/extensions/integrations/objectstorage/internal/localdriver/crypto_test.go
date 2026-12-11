package localdriver

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

func TestLocalDriverChunkedAESGCMEncryptionRangeSeekAndTamperRejection(t *testing.T) {
	k1, err := secrets.ParseKeyEntry("k1:00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff", "k1")
	if err != nil {
		t.Fatal(err)
	}
	cipher := secrets.NewKeyringCipher(&k1, nil, "env", nil)
	dir := t.TempDir()

	st := New(Options{
		RootDir:       dir,
		SigningSecret: "local-enc-test",
		EncryptAtRest: true,
		Cipher:        cipher,
	})
	if err := st.Open(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// Create payload spanning > 2.5 chunks (170 KiB) so multi-chunk Range seeking is exercised.
	payload := make([]byte, 170*1024+13)
	for i := range payload {
		payload[i] = byte((i*31 + 7) % 251)
	}

	info, err := st.PutObject(t.Context(), objectstore.PutInput{
		Key:         "blobs/aa/bb/encrypted.bin",
		Body:        bytes.NewReader(payload),
		Size:        int64(len(payload)),
		ContentType: "application/octet-stream",
	})
	if err != nil || info.Size != int64(len(payload)) {
		t.Fatalf("PutObject encrypted = (%+v, %v)", info, err)
	}

	// Verify raw bytes on disk are ciphertext (NOT plaintext!) and larger by chunk tags.
	diskPath := filepath.Join(dir, "objects", "blobs", "aa", "bb", "encrypted.bin")
	diskBytes, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(diskBytes, payload[:128]) {
		t.Fatal("encrypted local object leaked plaintext on disk")
	}
	if len(diskBytes) <= len(payload) {
		t.Fatalf("ciphertext size %d should exceed plaintext size %d due to GCM tags", len(diskBytes), len(payload))
	}

	// HeadObject must report plaintext size, not ciphertext disk size.
	head, err := st.HeadObject(t.Context(), "blobs/aa/bb/encrypted.bin")
	if err != nil || head.Size != int64(len(payload)) {
		t.Fatalf("HeadObject encrypted = (%+v, %v)", head, err)
	}

	// Full GetObject roundtrip.
	out, err := st.GetObject(t.Context(), objectstore.GetInput{Key: "blobs/aa/bb/encrypted.bin"})
	if err != nil || out.ContentLength != int64(len(payload)) {
		t.Fatalf("GetObject full = (%+v, %v)", out, err)
	}
	gotFull, err := io.ReadAll(out.Body)
	_ = out.Body.Close() // Close decrypted stream after reading full payload.
	if err != nil || !bytes.Equal(gotFull, payload) {
		t.Fatalf("decrypted full payload mismatch: err=%v len=%d", err, len(gotFull))
	}

	// Range GetObject crossing chunk 1 -> chunk 2 boundary (64 KiB boundary).
	start, end := int64(64*1024-100), int64(128*1024+50)
	rngOut, err := st.GetObject(t.Context(), objectstore.GetInput{
		Key:   "blobs/aa/bb/encrypted.bin",
		Start: &start,
		End:   &end,
	})
	if err != nil || rngOut.ContentLength != (end-start+1) {
		t.Fatalf("GetObject range = (%+v, %v)", rngOut, err)
	}
	gotRng, err := io.ReadAll(rngOut.Body)
	_ = rngOut.Body.Close() // Close decrypted range stream after reading slice.
	if err != nil || !bytes.Equal(gotRng, payload[start:end+1]) {
		t.Fatalf("decrypted range payload mismatch: err=%v len=%d", err, len(gotRng))
	}

	// CopyObject on encrypted store must decrypt & re-encrypt cleanly under destination key AAD.
	cpInfo, err := st.CopyObject(t.Context(), "blobs/aa/bb/encrypted.bin", "blobs/cc/dd/copied.bin", "")
	if err != nil || cpInfo.Size != int64(len(payload)) {
		t.Fatalf("CopyObject encrypted = (%+v, %v)", cpInfo, err)
	}
	cpOut, err := st.GetObject(t.Context(), objectstore.GetInput{Key: "blobs/cc/dd/copied.bin"})
	if err != nil {
		t.Fatal(err)
	}
	gotCp, err := io.ReadAll(cpOut.Body)
	_ = cpOut.Body.Close() // Close copied object stream after verification.
	if err != nil || !bytes.Equal(gotCp, payload) {
		t.Fatalf("copied encrypted object mismatch: err=%v", err)
	}

	// Negative control: flipping 1 byte of ciphertext on disk must fail closed with ErrDecryptFailed.
	diskBytes[100] ^= 0xff
	if err := os.WriteFile(diskPath, diskBytes, 0o640); err != nil {
		t.Fatal(err)
	}
	tampered, err := st.GetObject(t.Context(), objectstore.GetInput{Key: "blobs/aa/bb/encrypted.bin"})
	if err != nil {
		t.Fatal(err)
	}
	_, readErr := io.ReadAll(tampered.Body)
	_ = tampered.Body.Close() // Close tampered object stream after verifying fail-closed rejection.
	if !errors.Is(readErr, secrets.ErrDecryptFailed) {
		t.Fatalf("tampered ciphertext read err = %v, want ErrDecryptFailed", readErr)
	}
}
