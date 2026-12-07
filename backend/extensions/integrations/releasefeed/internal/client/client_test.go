package client

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/release"
)

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

func TestReleaseFeedEndToEndAndNegativeControls(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	pub, priv, err := release.GenerateSigningKey()
	if err != nil {
		t.Fatal(err)
	}

	bundleBytes := []byte("fake-tar-gz-bundle-payload-v1.3.0")
	bundleSum := sha256.Sum256(bundleBytes)
	bundleSHA := hex.EncodeToString(bundleSum[:])

	rm := release.ReleaseManifest{
		Format:             1,
		Product:            "kanri",
		Version:            "1.3.0",
		Channel:            "stable",
		PublishedAt:        now,
		MinRollbackVersion: "1.2.0",
		Target:             release.TargetPlatform{OS: "linux", Arch: "amd64"},
		Archive: release.ArchiveSpec{
			Path:   "bundle-linux-amd64.tar.gz",
			Format: "tar.gz",
			SHA256: bundleSHA,
			Bytes:  int64(len(bundleBytes)),
		},
		Binaries: []release.BinarySpec{
			{Command: "server", Profile: "serverfull", File: "kanri-linux-amd64", Role: "daemon", SHA256: bundleSHA, Bytes: int64(len(bundleBytes)), GoVersion: "go1.27.4"},
		},
	}
	rmJSON, _ := json.Marshal(rm)
	rmSig, _ := release.SignPayloadSet([]ed25519.PrivateKey{priv}, rmJSON)
	rmSum := sha256.Sum256(rmJSON)

	chIdx := release.ChannelIndex{
		SchemaVersion: 1,
		Product:       "kanri",
		Channel:       "stable",
		Sequence:      7,
		GeneratedAt:   now,
		ExpiresAt:     now.Add(24 * time.Hour),
		LatestVersion: "1.3.0",
		Releases: []release.ChannelRelease{
			{
				Version:            "1.3.0",
				PublishedAt:        now,
				MinRollbackVersion: "1.2.0",
				Targets: map[string]release.TargetRef{
					"linux-amd64": {
						ManifestPath: "../releases/v1.3.0/release-linux-amd64.json",
						SHA256:       hex.EncodeToString(rmSum[:]),
						Bytes:        int64(len(rmJSON)),
					},
				},
			},
		},
	}
	chJSON, _ := json.Marshal(chIdx)
	chSig, _ := release.SignPayloadSet([]ed25519.PrivateKey{priv}, chJSON)

	mux := http.NewServeMux()
	mux.HandleFunc("/mirror/kanri/channels/stable.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(chJSON)
	})
	mux.HandleFunc("/mirror/kanri/channels/stable.json.sig", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(chSig)
	})
	mux.HandleFunc("/mirror/kanri/releases/v1.3.0/release-linux-amd64.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(rmJSON)
	})
	mux.HandleFunc("/mirror/kanri/releases/v1.3.0/release-linux-amd64.json.sig", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(rmSig)
	})
	mux.HandleFunc("/mirror/kanri/releases/v1.3.0/bundle-linux-amd64.tar.gz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(bundleBytes)
	})
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()

	// 1. SSRF Negative Control: without loopback CIDR allowlist, 127.0.0.1 is blocked before hitting srv.
	strictClient := New(Settings{TrustedKeys: []release.PublicKey{pub}}, srv.Client(), fixedClock{now}, nil)
	_, err = strictClient.FetchChannel(t.Context(), release.Endpoint{
		BaseURL: srv.URL + "/mirror/kanri",
		Channel: "stable",
	})
	if kind, _ := release.ClassifyError(err); kind != release.ErrBlockedAddress {
		t.Fatalf("expected SSRF block (ErrBlockedAddress), got %v (%v)", kind, err)
	}
	if _, err := strictClient.FetchChannel(t.Context(), release.Endpoint{
		BaseURL: "https://169.254.169.254/latest/meta-data",
		Channel: "stable",
	}); err == nil {
		t.Fatal("cloud metadata IP was not blocked")
	}

	// 2. Allow loopback explicitly for local test mirror and verify full fetch + stream verification.
	loopbackCIDRs := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	c := New(Settings{
		TrustedKeys:  []release.PublicKey{pub},
		AllowedCIDRs: loopbackCIDRs,
	}, srv.Client(), fixedClock{now}, nil)

	// Also verify operator pasting full .../channels/stable.json URL works seamlessly.
	ep := release.Endpoint{
		BaseURL: srv.URL + "/mirror/kanri/channels/stable.json",
		Channel: "stable",
	}
	verifiedCh, err := c.FetchChannel(t.Context(), ep)
	if err != nil {
		t.Fatalf("FetchChannel: %v", err)
	}
	if verifiedCh.MatchedKeyID != pub.ID || verifiedCh.Index.LatestVersion != "1.3.0" {
		t.Fatalf("unexpected verified channel: %+v", verifiedCh)
	}

	ref := verifiedCh.Index.Releases[0].Targets["linux-amd64"]
	verifiedRM, err := c.FetchManifest(t.Context(), ep, verifiedCh.ChannelURL, ref, "1.3.0", release.TargetPlatform{OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatalf("FetchManifest: %v", err)
	}

	var buf bytes.Buffer
	if err := c.DownloadBundle(t.Context(), ep, verifiedRM.ManifestURL, verifiedRM.Manifest.Archive, &buf); err != nil {
		t.Fatalf("DownloadBundle: %v", err)
	}
	if !bytes.Equal(buf.Bytes(), bundleBytes) {
		t.Fatal("downloaded bundle bytes mismatch")
	}

	// 3. Path escape outside feed root must fail.
	escapeRef := ref
	escapeRef.ManifestPath = "../../../etc/passwd"
	if _, err := c.FetchManifest(t.Context(), ep, verifiedCh.ChannelURL, escapeRef, "1.3.0", release.TargetPlatform{OS: "linux", Arch: "amd64"}); err == nil {
		t.Fatal("path escape outside feed root accepted")
	}
}

func TestPrivateMirrorBearerPinsOriginAgainstCrossDomainRedirect(t *testing.T) {
	attackerHit := false
	attacker := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			attackerHit = true
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer attacker.Close()

	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-mirror-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, attacker.URL+"/channels/stable.json", http.StatusFound)
	}))
	defer origin.Close()

	pub, _, _ := release.GenerateSigningKey()
	c := New(Settings{
		TrustedKeys:  []release.PublicKey{pub},
		AllowedCIDRs: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")},
	}, origin.Client(), nil, nil)

	_, err := c.FetchChannel(t.Context(), release.Endpoint{
		BaseURL:     origin.URL + "/kanri",
		Channel:     "stable",
		Auth:        release.AuthBearer,
		BearerToken: "secret-mirror-token",
	})
	if err == nil || attackerHit {
		t.Fatalf("cross-origin redirect on private bearer mirror was not blocked (err=%v, attackerHit=%v)", err, attackerHit)
	}
}
