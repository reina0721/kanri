package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
)

func TestIsNewerVersion(t *testing.T) {
	if !IsNewerVersion("0.1.0", "0.2.0") {
		t.Fatal("expected 0.2.0 > 0.1.0")
	}
	if !IsNewerVersion("v1.0.0", "1.0.1") {
		t.Fatal("expected 1.0.1 > v1.0.0")
	}
	if IsNewerVersion("1.2.0", "1.2.0") {
		t.Fatal("equal version should not be newer")
	}
	if IsNewerVersion("2.0.0", "1.9.9") {
		t.Fatal("older version should not be newer")
	}
}

func TestCheckAndVerifySignatureFailureNegativeControl(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("fake binary release content")
	sum := sha256.Sum256(payload)
	sig := ed25519.Sign(priv, sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed.json":
			_ = json.NewEncoder(w).Encode(ReleaseManifest{
				Channel: "stable",
				Version: "0.2.0",
				Artifacts: []ArtifactRef{{
					OS:        runtime.GOOS,
					Arch:      runtime.GOARCH,
					URL:       srv.URL + "/bin",
					SHA256:    hex.EncodeToString(sum[:]),
					Signature: base64.StdEncoding.EncodeToString(sig),
				}},
			})
		case "/bin":
			_, _ = w.Write(payload)
		}
	}))
	defer srv.Close()

	u := New("0.1.0", base64.StdEncoding.EncodeToString(pub))
	check, err := u.Check(context.Background(), srv.URL+"/feed.json", "stable")
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !check.Available || check.Artifact == nil || check.LatestVersion != "0.2.0" {
		t.Fatalf("unexpected check result: %+v", check)
	}

	// Disabled channel must return not available without network call
	disabled, err := u.Check(context.Background(), srv.URL+"/feed.json", "disabled")
	if err != nil || disabled.Available {
		t.Fatalf("expected disabled channel no-op, got %+v err=%v", disabled, err)
	}

	// Negative control: tampered signature must fail closed before selfupdate.Apply!
	badArt := *check.Artifact
	badArt.Signature = base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
	if err := u.Apply(context.Background(), badArt); err == nil {
		t.Fatal("expected Ed25519 verification failure for tampered signature")
	}
}
