package blobs

import (
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
)

func TestTokenSignerIsolatesPreviewAndDownload(t *testing.T) {
	signer, err := NewTokenSigner("super-secret-signing-key-for-kanri-tests", "https://kanri.example", nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	hash := DigestBytes([]byte("confidential handbook"))

	prevGrant, err := signer.Sign(api.StreamActionPreview, api.StreamGrantInput{
		SHA256:        hash,
		Filename:      "员工手册.pdf",
		MIMEType:      "application/pdf",
		AccountID:     "acct-1",
		WatermarkText: "alice@kanri.test",
		TTL:           5 * time.Minute,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := signer.Verify(prevGrant.Token, api.StreamActionPreview, now.Add(time.Minute))
	if err != nil || claims.SHA256 != hash || claims.WatermarkText != "alice@kanri.test" {
		t.Fatalf("unexpected verify preview: claims=%+v err=%v", claims, err)
	}

	// Preview token MUST NOT validate as download token!
	if _, err := signer.Verify(prevGrant.Token, api.StreamActionDownload, now.Add(time.Minute)); err == nil {
		t.Fatal("preview token was accepted by download verifier")
	}

	// Expired token MUST fail!
	if _, err := signer.Verify(prevGrant.Token, api.StreamActionPreview, now.Add(6*time.Minute)); err == nil {
		t.Fatal("expired token was accepted")
	}
}
