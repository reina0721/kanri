package updater

import (
	"archive/zip"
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
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/minio/selfupdate"
	"golang.org/x/mod/semver"
)

const (
	StatusUpToDate     = "up_to_date"
	StatusAvailable    = "available"
	StatusUnconfigured = "unconfigured"
	StatusDisabled     = "disabled"
	StatusError        = "error"
)

// ReleaseManifest mirrors Kanri's desktop update feed format.
type ReleaseManifest struct {
	Channel      string        `json:"channel"`
	Version      string        `json:"version"`
	Tag          string        `json:"tag,omitempty"`
	PublishedAt  string        `json:"publishedAt"`
	ReleaseNotes string        `json:"releaseNotes,omitempty"`
	HTMLURL      string        `json:"htmlUrl,omitempty"`
	Source       string        `json:"source,omitempty"`
	Artifacts    []ArtifactRef `json:"artifacts"`
}

type ArtifactRef struct {
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Kind      string `json:"kind,omitempty"` // "installer" | "portable" | "binary" | "msi"
	Name      string `json:"name,omitempty"`
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"` // base64 Ed25519 signature over raw binary SHA-256 bytes or binary payload
	SizeBytes int64  `json:"sizeBytes,omitempty"`
}

type CheckResult struct {
	Status         string       `json:"status"`
	Available      bool         `json:"available"`
	CurrentVersion string       `json:"currentVersion"`
	LatestVersion  string       `json:"latestVersion"`
	Channel        string       `json:"channel"`
	Source         string       `json:"source,omitempty"`
	ReleaseNotes   string       `json:"releaseNotes,omitempty"`
	Error          string       `json:"error,omitempty"`
	Artifact       *ArtifactRef `json:"artifact,omitempty"`
}

type CheckOptions struct {
	ServerURL       string
	FeedURL         string
	Channel         string
	PreferInstaller bool
}

// Updater checks a dynamic Admin-Console-configured feed URL (or Kanri's built-in GitHub Releases feed),
// verifies SHA-256 + optional Ed25519 signature, and applies installer or atomic portable replacement.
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
	return u.CheckWithOptions(ctx, CheckOptions{
		FeedURL:         feedURL,
		Channel:         channel,
		PreferInstaller: preferInstaller,
	})
}

func (u *Updater) CheckWithOptions(ctx context.Context, opts CheckOptions) (CheckResult, error) {
	channel := strings.TrimSpace(opts.Channel)
	if channel == "" {
		channel = "stable"
	}
	res := CheckResult{
		Status:         StatusUpToDate,
		CurrentVersion: u.currentVersion,
		LatestVersion:  u.currentVersion,
		Channel:        channel,
	}
	if strings.EqualFold(channel, "disabled") {
		res.Status = StatusDisabled
		return res, nil
	}

	rawFeed := strings.TrimSpace(opts.FeedURL)
	if rawFeed == "" {
		if strings.TrimSpace(opts.ServerURL) != "" {
			rawFeed = "/api/v1/sync/desktop/update-feed"
		} else {
			res.Status = StatusUnconfigured
			return res, nil
		}
	}

	resolvedFeed, err := resolveFeedOrArtifactURL(opts.ServerURL, rawFeed)
	if err != nil {
		res.Status = StatusError
		res.Error = err.Error()
		return res, err
	}
	if err := validateTransportURL(resolvedFeed, opts.ServerURL); err != nil {
		res.Status = StatusError
		res.Error = err.Error()
		return res, err
	}
	if parsed, pErr := url.Parse(resolvedFeed); pErr == nil && strings.Contains(parsed.Path, "/api/v1/sync/desktop/update-feed") {
		q := parsed.Query()
		if q.Get("channel") == "" {
			q.Set("channel", channel)
			parsed.RawQuery = q.Encode()
			resolvedFeed = parsed.String()
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resolvedFeed, nil)
	if err != nil {
		res.Status = StatusError
		res.Error = err.Error()
		return res, err
	}
	resp, err := u.http.Do(req)
	if err != nil {
		res.Status = StatusError
		res.Error = err.Error()
		return res, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		err = fmt.Errorf("updater: feed HTTP %d", resp.StatusCode)
		res.Status = StatusError
		res.Error = err.Error()
		return res, err
	}

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		res.Status = StatusError
		res.Error = err.Error()
		return res, err
	}
	manifest, err := decodeReleaseManifest(rawBody)
	if err != nil {
		res.Status = StatusError
		res.Error = err.Error()
		return res, err
	}
	res.LatestVersion = manifest.Version
	res.ReleaseNotes = manifest.ReleaseNotes
	res.Source = manifest.Source

	if !IsNewerVersion(u.currentVersion, manifest.Version) {
		res.Status = StatusUpToDate
		return res, nil
	}

	var fallback *ArtifactRef
	for i := range manifest.Artifacts {
		art := manifest.Artifacts[i]
		if !strings.EqualFold(art.OS, runtime.GOOS) || !strings.EqualFold(art.Arch, runtime.GOARCH) {
			continue
		}
		if resolvedArtURL, rErr := resolveFeedOrArtifactURL(opts.ServerURL, art.URL); rErr == nil {
			art.URL = resolvedArtURL
		}
		if fallback == nil {
			cp := art
			fallback = &cp
		}
		isInst := isInstallerArtifact(art)
		if (opts.PreferInstaller && isInst) || (!opts.PreferInstaller && !isInst) {
			cp := art
			res.Status = StatusAvailable
			res.Available = true
			res.Artifact = &cp
			return res, nil
		}
	}
	if fallback != nil {
		res.Status = StatusAvailable
		res.Available = true
		res.Artifact = fallback
	}
	return res, nil
}

func decodeReleaseManifest(raw []byte) (ReleaseManifest, error) {
	// Support Kanri's standard {"data": {...}} envelope as well as raw ReleaseManifest JSON.
	var env struct {
		Data *ReleaseManifest `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err == nil && env.Data != nil && (env.Data.Version != "" || len(env.Data.Artifacts) > 0) {
		return *env.Data, nil
	}
	var manifest ReleaseManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return ReleaseManifest{}, err
	}
	if manifest.Version == "" && len(manifest.Artifacts) == 0 {
		return ReleaseManifest{}, errors.New("updater: empty release manifest")
	}
	return manifest, nil
}

func resolveFeedOrArtifactURL(serverURL, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("updater: empty URL")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", err
	}
	if u.IsAbs() {
		return u.String(), nil
	}
	baseStr := strings.TrimSpace(serverURL)
	if baseStr == "" {
		return "", fmt.Errorf("updater: relative URL %q requires bound server URL", trimmed)
	}
	base, err := url.Parse(baseStr)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(u).String(), nil
}

func validateTransportURL(targetURL, allowedServerURL string) error {
	u, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil {
		return err
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return nil
	case "http":
		host := strings.ToLower(u.Hostname())
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return nil
		}
		if base, bErr := url.Parse(strings.TrimSpace(allowedServerURL)); bErr == nil &&
			strings.EqualFold(base.Scheme, "http") &&
			strings.EqualFold(base.Host, u.Host) {
			return nil
		}
		return fmt.Errorf("updater: insecure HTTP URL %q rejected (HTTPS required)", targetURL)
	default:
		return fmt.Errorf("updater: unsupported URL scheme %q", u.Scheme)
	}
}

func isInstallerArtifact(art ArtifactRef) bool {
	if strings.EqualFold(art.Kind, "installer") || strings.EqualFold(art.Kind, "msi") {
		return true
	}
	lower := strings.ToLower(art.URL)
	return (strings.Contains(lower, "setup") && strings.HasSuffix(lower, ".exe")) || strings.HasSuffix(lower, ".msi")
}

// Apply downloads the release artifact, verifies SHA-256 and Ed25519 signature (fail-closed when a public key is pinned),
// and either launches the verified installer silently (/S /AUTORESTART) or atomically swaps a portable executable via minio/selfupdate.
func (u *Updater) Apply(ctx context.Context, art ArtifactRef) error {
	return u.ApplyWithServer(ctx, "", art)
}

func (u *Updater) ApplyWithServer(ctx context.Context, serverURL string, art ArtifactRef) error {
	if strings.TrimSpace(art.URL) == "" {
		return errors.New("updater: artifact URL is empty")
	}
	resolvedURL, err := resolveFeedOrArtifactURL(serverURL, art.URL)
	if err != nil {
		return err
	}
	if err := validateTransportURL(resolvedURL, serverURL); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resolvedURL, nil)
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

	lowerURL := strings.ToLower(resolvedURL)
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

	if strings.HasSuffix(lowerURL, ".zip") || strings.EqualFold(art.Kind, "portable") {
		exeBytes, zErr := extractPortableExecutableFromZip(payload)
		if zErr != nil {
			return zErr
		}
		exeSum := sha256.Sum256(exeBytes)
		return selfupdate.Apply(bytes.NewReader(exeBytes), selfupdate.Options{Checksum: exeSum[:]})
	}

	return selfupdate.Apply(bytes.NewReader(payload), selfupdate.Options{Checksum: sum[:]})
}

// extractPortableExecutableFromZip safely extracts kanri-desktop.exe from a portable zip archive
// with strict Zip-Slip path traversal and size bounds checks.
func extractPortableExecutableFromZip(archiveBytes []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		return nil, fmt.Errorf("updater: invalid zip archive: %w", err)
	}
	var candidate *zip.File
	for _, f := range zr.File {
		clean := path.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "..") || strings.Contains(clean, "/../") {
			return nil, fmt.Errorf("updater: unsafe zip entry path %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		base := strings.ToLower(path.Base(clean))
		if base == "kanri-desktop.exe" {
			candidate = f
			break
		}
		if candidate == nil && strings.HasSuffix(base, ".exe") && !strings.Contains(base, "syncd") {
			candidate = f
		}
	}
	if candidate == nil {
		return nil, errors.New("updater: no desktop executable found inside portable zip")
	}
	rc, err := candidate.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, 256<<20))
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
