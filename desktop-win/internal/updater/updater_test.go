package updater

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func TestCheckWithOptionsStatusesAndEnvelope(t *testing.T) {
	u := New("0.1.0", "")

	// Disabled channel
	res, err := u.CheckWithOptions(t.Context(), CheckOptions{Channel: "disabled"})
	if err != nil || res.Status != StatusDisabled {
		t.Fatalf("expected disabled status, got %+v err=%v", res, err)
	}

	// Unconfigured (no feed URL and no server URL)
	res, err = u.CheckWithOptions(t.Context(), CheckOptions{Channel: "stable"})
	if err != nil || res.Status != StatusUnconfigured {
		t.Fatalf("expected unconfigured status, got %+v err=%v", res, err)
	}

	// Kanri envelope + relative feed URL resolved against bound ServerURL
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/sync/desktop/update-feed" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"channel":"stable","version":"0.2.0","source":"github_releases:reina0721/kanri","releaseNotes":"Fixed updater","artifacts":[{"os":"` + runtime.GOOS + `","arch":"` + runtime.GOARCH + `","kind":"installer","url":"/api/v1/sync/desktop/releases/0.2.0/download/setup.exe","sha256":"abcd"}]}}`))
	}))
	defer srv.Close()

	res, err = u.CheckWithOptions(t.Context(), CheckOptions{
		ServerURL:       srv.URL,
		FeedURL:         "/api/v1/sync/desktop/update-feed",
		Channel:         "stable",
		PreferInstaller: true,
	})
	if err != nil || res.Status != StatusAvailable || !res.Available || res.Artifact == nil {
		t.Fatalf("expected available update, got %+v err=%v", res, err)
	}
	if res.Artifact.URL != srv.URL+"/api/v1/sync/desktop/releases/0.2.0/download/setup.exe" {
		t.Fatalf("expected resolved artifact URL, got %q", res.Artifact.URL)
	}
}

func TestTransportHTTPSAndZipSlipProtection(t *testing.T) {
	if err := validateTransportURL("http://evil.example.com/update.exe", "https://kanri.example.com"); err == nil {
		t.Fatalf("expected plain HTTP external URL to be rejected")
	}
	if err := validateTransportURL("https://github.com/reina0721/kanri/releases/download/v1/app.exe", ""); err != nil {
		t.Fatalf("expected HTTPS URL to pass, got %v", err)
	}

	// Build a malicious Zip-Slip archive
	var badBuf bytes.Buffer
	zw := zip.NewWriter(&badBuf)
	w, _ := zw.Create("../evil.exe")
	_, _ = w.Write([]byte("boom"))
	_ = zw.Close()
	if _, err := extractPortableExecutableFromZip(badBuf.Bytes()); err == nil || !strings.Contains(err.Error(), "unsafe zip entry") {
		t.Fatalf("expected zip-slip rejection, got %v", err)
	}

	// Build a valid portable zip archive
	var okBuf bytes.Buffer
	zw2 := zip.NewWriter(&okBuf)
	w2, _ := zw2.Create("kanri-desktop.exe")
	_, _ = w2.Write([]byte("MZ-binary"))
	_ = zw2.Close()
	got, err := extractPortableExecutableFromZip(okBuf.Bytes())
	if err != nil || string(got) != "MZ-binary" {
		t.Fatalf("expected extracted binary, got %q err=%v", string(got), err)
	}
}

func TestApplyRejectsBadSHA256AndBadSignature(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("fake-binary-bytes")
	sum := sha256.Sum256(payload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	u := New("0.1.0", base64.StdEncoding.EncodeToString(pub))
	// Wrong SHA256
	if err := u.ApplyWithServer(t.Context(), srv.URL, ArtifactRef{URL: srv.URL + "/a.exe", SHA256: strings.Repeat("0", 64)}); err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("expected sha256 mismatch error, got %v", err)
	}
	// Missing signature when public key pinned
	if err := u.ApplyWithServer(t.Context(), srv.URL, ArtifactRef{URL: srv.URL + "/a.exe", SHA256: hex.EncodeToString(sum[:])}); err == nil || !strings.Contains(err.Error(), "Ed25519") {
		t.Fatalf("expected Ed25519 failure, got %v", err)
	}
}
