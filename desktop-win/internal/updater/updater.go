package updater

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/minio/selfupdate"
	"golang.org/x/mod/semver"
)

// ReleaseManifest mirrors Kanri's signed desktop update feed format.
type ReleaseManifest struct {
	Channel      string        `json:"channel"`
	Version      string        `json:"version"`
	PublishedAt  string        `json:"publishedAt"`
	ReleaseNotes string        `json:"releaseNotes,omitempty"`
	Artifacts    []ArtifactRef `json:"artifacts"`
}

type ArtifactRef struct {
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Kind      string `json:"kind,omitempty"` // "installer" | "binary" | "msi"
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"` // base64 Ed25519 signature over raw binary SHA-256 bytes or binary payload
	SizeBytes int64  `json:"sizeBytes,omitempty"`
}

type CheckResult struct {
	Available      bool        `json:"available"`
	CurrentVersion string      `json:"currentVersion"`
	LatestVersion  string      `json:"latestVersion"`
	Channel        string      `json:"channel"`
	ReleaseNotes   string      `json:"releaseNotes,omitempty"`
	Artifact       *ArtifactRef `json:"artifact,omitempty"`
}

// Updater checks a dynamic Admin-Console-configured feed URL, verifies SHA-256 + optional Ed25519 signature,
// and applies atomic in-place executable replacement using minio/selfupdate.
type Updater struct {
	currentVersion string
	publicKey      ed25519.PublicKey
	http           *http.Client
}

func New(currentVersion string, pubKeyBase64 string) *Updater {
	var pk ed25519.PublicKey
	if raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubKeyBase64)); err == nil && len(raw) == ed25519.PublicKeySize {
		pk = ed25519.PublicKey(raw)
	}
	return &Updater{
		currentVersion: currentVersion,
		publicKey:      pk,
		http:           &http.Client{Timeout: 30 * time.Second},
	}
}

func (u *Updater) Check(ctx context.Context, feedURL, channel string) (CheckResult, error) {
	return u.CheckWithMode(ctx, feedURL, channel, false)
}

func (u *Updater) CheckWithMode(ctx context.Context, feedURL, channel string, preferInstaller bool) (CheckResult, error) {
	res := CheckResult{
		CurrentVersion: u.currentVersion,
		LatestVersion:  u.currentVersion,
		Channel:        channel,
	}
	if strings.EqualFold(channel, "disabled") || strings.TrimSpace(feedURL) == "" {
		return res, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(feedURL), nil)
	if err != nil {
		return res, err
	}
	resp, err := u.http.Do(req)
	if err != nil {
		return res, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return res, fmt.Errorf("updater: feed HTTP %d", resp.StatusCode)
	}
	var manifest ReleaseManifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&manifest); err != nil {
		return res, err
	}
	res.LatestVersion = manifest.Version
	res.ReleaseNotes = manifest.ReleaseNotes

	if !IsNewerVersion(u.currentVersion, manifest.Version) {
		return res, nil
	}
	var fallback *ArtifactRef
	for i := range manifest.Artifacts {
		art := manifest.Artifacts[i]
		if !strings.EqualFold(art.OS, runtime.GOOS) || !strings.EqualFold(art.Arch, runtime.GOARCH) {
			continue
		}
		if fallback == nil {
			cp := art
			fallback = &cp
		}
		isInst := isInstallerArtifact(art)
		if (preferInstaller && isInst) || (!preferInstaller && !isInst && !strings.HasSuffix(strings.ToLower(art.URL), ".zip")) {
			cp := art
			res.Available = true
			res.Artifact = &cp
			return res, nil
		}
	}
	if fallback != nil {
		res.Available = true
		res.Artifact = fallback
	}
	return res, nil
}

func isInstallerArtifact(art ArtifactRef) bool {
	if strings.EqualFold(art.Kind, "installer") || strings.EqualFold(art.Kind, "msi") {
		return true
	}
	lower := strings.ToLower(art.URL)
	return strings.Contains(lower, "setup") && strings.HasSuffix(lower, ".exe") || strings.HasSuffix(lower, ".msi")
}

// Apply downloads the release artifact, verifies SHA-256 and Ed25519 signature (fail-closed when a public key is pinned),
// and either launches the verified installer silently (/S /AUTORESTART) or atomically swaps a portable executable via minio/selfupdate.
func (u *Updater) Apply(ctx context.Context, art ArtifactRef) error {
	if strings.TrimSpace(art.URL) == "" {
		return errors.New("updater: artifact URL is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, art.URL, nil)
	if err != nil {
		return err
	}
	dlClient := &http.Client{Timeout: 5 * time.Minute}
	resp, err := dlClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("updater: download HTTP %d", resp.StatusCode)
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return err
	}
	sum := sha256.Sum256(payload)
	gotHex := hex.EncodeToString(sum[:])
	if art.SHA256 != "" && !strings.EqualFold(gotHex, strings.TrimSpace(art.SHA256)) {
		return fmt.Errorf("updater: sha256 mismatch (want %s, got %s)", art.SHA256, gotHex)
	}
	if len(u.publicKey) == ed25519.PublicKeySize {
		sig, sErr := base64.StdEncoding.DecodeString(strings.TrimSpace(art.Signature))
		if sErr != nil || len(sig) != ed25519.SignatureSize {
			return errors.New("updater: missing or malformed Ed25519 signature")
		}
		if !ed25519.Verify(u.publicKey, sum[:], sig) && !ed25519.Verify(u.publicKey, payload, sig) {
			return errors.New("updater: Ed25519 signature verification failed")
		}
	}

	lowerURL := strings.ToLower(art.URL)
	if isInstallerArtifact(art) {
		ext := ".exe"
		if strings.EqualFold(art.Kind, "msi") || strings.HasSuffix(lowerURL, ".msi") {
			ext = ".msi"
		}
		tmpFile := filepath.Join(os.TempDir(), fmt.Sprintf("KanriDesktop-Update-%s%s", gotHex[:12], ext))
		if err := os.WriteFile(tmpFile, payload, 0o700); err != nil {
			return fmt.Errorf("updater: write installer: %w", err)
		}
		if ext == ".msi" {
			cmd := exec.Command("msiexec", "/i", tmpFile, "/qn")
			return cmd.Start()
		}
		cmd := exec.Command(tmpFile, "/S", "/AUTORESTART")
		return cmd.Start()
	}

	if strings.HasSuffix(lowerURL, ".zip") {
		return errors.New("updater: cannot self-replace executable with a .zip archive; configure an installer or binary artifact")
	}

	opts := selfupdate.Options{
		Checksum: sum[:],
	}
	return selfupdate.Apply(bytes.NewReader(payload), opts)
}

func normalizeSemver(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "v") {
		s = "v" + s
	}
	if semver.IsValid(s) {
		return s
	}
	return ""
}

// CompareSemver compares two semantic versions using golang.org/x/mod/semver (with pre-release support).
func CompareSemver(a, b string) int {
	va := normalizeSemver(a)
	vb := normalizeSemver(b)
	if va == "" && vb == "" {
		return 0
	}
	if va == "" {
		return -1
	}
	if vb == "" {
		return 1
	}
	return semver.Compare(va, vb)
}

// IsNewerVersion returns true if candidate is strictly newer than current (including pre-release ordering).
func IsNewerVersion(current, candidate string) bool {
	return CompareSemver(candidate, current) > 0
}

// IsVersionBelow returns true if current is strictly older than minVersion.
func IsVersionBelow(current, minVersion string) bool {
	if strings.TrimSpace(minVersion) == "" {
		return false
	}
	return CompareSemver(current, minVersion) < 0
}
