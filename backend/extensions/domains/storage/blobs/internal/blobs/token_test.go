package blobs

import (
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
)

func TestTokenSignerIsolatesPreviewAndDownload(t *testing.T) {
	signer, err := NewTokenSigner("super-secret-signing-key-for-kanri-tests", nil)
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
	}, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if prevGrant.URL != "/api/v1/storage/preview/"+prevGrant.Token {
		t.Fatal("preview did not use the built-in streaming route")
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

func TestShareGrantNamespaceAndExpiry(t *testing.T) {
	signer, err := NewTokenSigner("test-storage-signing-key", nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	in := api.ShareStreamInput{Action: api.StreamActionPreview, SHA256: DigestBytes([]byte("abc")), ShareID: "s", ViewID: "v", NodeID: "n", VersionNo: 1, TTL: time.Second, RequireConversion: true}
	g, err := signer.SignShare(in, now)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := signer.VerifyShare(g.Token, api.StreamActionPreview, now)
	if err != nil || claims.ShareID != in.ShareID || claims.ViewID != in.ViewID || claims.NodeID != in.NodeID || claims.VersionNo != in.VersionNo || !claims.RequireConversion {
		t.Fatal("share stream facts lost")
	}
	for _, tok := range []string{g.Token, strings.TrimPrefix(g.Token, ShareTokenPrefix)} {
		if _, err := signer.Verify(tok, api.StreamActionPreview, now); err == nil {
			t.Fatal("legacy verifier accepted share token")
		}
	}
	if _, err := signer.VerifyShare(g.Token, api.StreamActionDownload, now); err == nil {
		t.Fatal("wrong action accepted")
	}
	if _, err := signer.VerifyShare(g.Token, api.StreamActionPreview, now.Add(time.Second)); err == nil {
		t.Fatal("expired share accepted")
	}
}
