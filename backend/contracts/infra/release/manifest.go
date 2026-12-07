package release

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

const (
	FeedSchemaVersion    = 1
	BundleManifestFormat = 1
	ProductName          = "kanri"
)

// TargetPlatform identifies an operating system and CPU architecture pair.
type TargetPlatform struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

func (t TargetPlatform) Name() string {
	return t.OS + "-" + t.Arch
}

// TargetRef points from a channel index entry to a platform-specific release manifest.
type TargetRef struct {
	ManifestPath string `json:"manifestPath"`
	SHA256       string `json:"sha256"`
	Bytes        int64  `json:"bytes"`
}

// ChannelRelease summarizes one version published in a channel index.
type ChannelRelease struct {
	Version            string               `json:"version"`
	PublishedAt        time.Time            `json:"publishedAt"`
	MinUpgradeFrom     string               `json:"minUpgradeFrom,omitempty"`
	MinRollbackVersion string               `json:"minRollbackVersion,omitempty"`
	MigrationNotice    string               `json:"migrationNotice,omitempty"`
	Notes              map[string]string    `json:"notes,omitempty"`
	Targets            map[string]TargetRef `json:"targets"`
}

// ChannelIndex is the top-level Update Feed v1 document hosted at channels/<channel>.json.
type ChannelIndex struct {
	SchemaVersion int              `json:"schemaVersion"`
	Product       string           `json:"product"`
	Channel       string           `json:"channel"`
	Sequence      uint64           `json:"sequence"`
	GeneratedAt   time.Time        `json:"generatedAt"`
	ExpiresAt     time.Time        `json:"expiresAt"`
	LatestVersion string           `json:"latestVersion"`
	Releases      []ChannelRelease `json:"releases"`
}

// ArchiveSpec describes the compressed bundle containing all release binaries for a platform.
type ArchiveSpec struct {
	Path   string `json:"path"`
	Format string `json:"format"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// BinarySpec describes a single compiled executable inside a release bundle.
type BinarySpec struct {
	Command   string `json:"command"`
	Profile   string `json:"profile"`
	File      string `json:"file"`
	Role      string `json:"role"`
	SHA256    string `json:"sha256"`
	Bytes     int64  `json:"bytes"`
	GoVersion string `json:"goVersion"`
}

// AssetSpec reserves optional static asset bundles alongside executables.
type AssetSpec struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// ReleaseManifest is the platform-specific manifest hosted at releases/v<ver>/release-<os>-<arch>.json.
type ReleaseManifest struct {
	Format             int            `json:"format"`
	Product            string         `json:"product"`
	Version            string         `json:"version"`
	Channel            string         `json:"channel"`
	PublishedAt        time.Time      `json:"publishedAt"`
	MinUpgradeFrom     string         `json:"minUpgradeFrom,omitempty"`
	MinRollbackVersion string         `json:"minRollbackVersion,omitempty"`
	Target             TargetPlatform `json:"target"`
	SourceRevision     string         `json:"sourceRevision,omitempty"`
	Archive            ArchiveSpec    `json:"archive"`
	Binaries           []BinarySpec   `json:"binaries"`
	Assets             []AssetSpec    `json:"assets,omitempty"`
}

// ParseAndValidateChannelIndex decodes and validates a ChannelIndex document.
func ParseAndValidateChannelIndex(raw []byte, expectedChannel string, now time.Time, minSequence uint64) (ChannelIndex, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var idx ChannelIndex
	if err := dec.Decode(&idx); err != nil || dec.More() {
		return ChannelIndex{}, NewError(ErrInvalidContract, "malformed channel index JSON")
	}
	if err := ValidateChannelIndex(idx, expectedChannel, now, minSequence); err != nil {
		return ChannelIndex{}, err
	}
	return idx, nil
}

// ValidateChannelIndex enforces schema, freshness, anti-replay sequence, and SemVer invariants.
func ValidateChannelIndex(idx ChannelIndex, expectedChannel string, now time.Time, minSequence uint64) error {
	if idx.SchemaVersion != FeedSchemaVersion || idx.Product != ProductName {
		return NewError(ErrInvalidContract, "unsupported channel schema or product")
	}
	if !ValidChannelName(idx.Channel) || (expectedChannel != "" && idx.Channel != expectedChannel) {
		return NewError(ErrInvalidContract, "channel mismatch")
	}
	if idx.Sequence == 0 {
		return NewError(ErrInvalidContract, "channel sequence must be positive")
	}
	if idx.Sequence < minSequence {
		return NewError(ErrReplaySequence, "channel sequence regressed below recorded watermark")
	}
	if idx.ExpiresAt.IsZero() || (!now.IsZero() && now.After(idx.ExpiresAt)) {
		return NewError(ErrExpiredFeed, "channel index has expired")
	}
	if _, err := ParseSemVer(idx.LatestVersion); err != nil {
		return NewError(ErrInvalidContract, "invalid latestVersion")
	}
	if len(idx.Releases) == 0 {
		return NewError(ErrInvalidContract, "channel index contains no releases")
	}
	foundLatest := false
	seenVersions := make(map[string]bool, len(idx.Releases))
	for _, r := range idx.Releases {
		sv, err := ParseSemVer(r.Version)
		if err != nil {
			return NewError(ErrInvalidContract, "invalid release version in channel index")
		}
		canon := sv.CoreString()
		if seenVersions[canon] {
			return NewError(ErrInvalidContract, "duplicate release version in channel index")
		}
		seenVersions[canon] = true
		if canon == strings.TrimPrefix(idx.LatestVersion, "v") {
			foundLatest = true
		}
		if r.MinUpgradeFrom != "" {
			if _, err := ParseSemVer(r.MinUpgradeFrom); err != nil {
				return NewError(ErrInvalidContract, "invalid minUpgradeFrom")
			}
		}
		if r.MinRollbackVersion != "" {
			if _, err := ParseSemVer(r.MinRollbackVersion); err != nil {
				return NewError(ErrInvalidContract, "invalid minRollbackVersion")
			}
		}
		if len(r.Targets) == 0 {
			return NewError(ErrInvalidContract, "release entry has no platform targets")
		}
		for targetKey, ref := range r.Targets {
			if targetKey == "" || ref.ManifestPath == "" || !ValidSHA256Hex(ref.SHA256) || ref.Bytes <= 0 {
				return NewError(ErrInvalidContract, "invalid target reference in channel index")
			}
		}
	}
	if !foundLatest {
		return NewError(ErrInvalidContract, "latestVersion absent from releases list")
	}
	return nil
}

// ParseAndValidateReleaseManifest decodes and validates a platform ReleaseManifest document.
func ParseAndValidateReleaseManifest(raw []byte, expectedVersion string, expectedTarget TargetPlatform) (ReleaseManifest, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var m ReleaseManifest
	if err := dec.Decode(&m); err != nil || dec.More() {
		return ReleaseManifest{}, NewError(ErrInvalidContract, "malformed release manifest JSON")
	}
	if err := ValidateReleaseManifest(m, expectedVersion, expectedTarget); err != nil {
		return ReleaseManifest{}, err
	}
	return m, nil
}

// ValidateReleaseManifest checks target platform, archive metadata, and per-binary safety invariants.
func ValidateReleaseManifest(m ReleaseManifest, expectedVersion string, expectedTarget TargetPlatform) error {
	if m.Format != BundleManifestFormat || m.Product != ProductName {
		return NewError(ErrInvalidContract, "unsupported release manifest format or product")
	}
	sv, err := ParseSemVer(m.Version)
	if err != nil {
		return NewError(ErrInvalidContract, "invalid version in release manifest")
	}
	if expectedVersion != "" {
		wantSV, err := ParseSemVer(expectedVersion)
		if err != nil || CompareSemVer(sv, wantSV) != 0 {
			return NewError(ErrInvalidContract, "release manifest version mismatch")
		}
	}
	if expectedTarget.OS != "" && (m.Target.OS != expectedTarget.OS || m.Target.Arch != expectedTarget.Arch) {
		return NewError(ErrInvalidContract, "release manifest target mismatch")
	}
	if m.MinUpgradeFrom != "" {
		if _, err := ParseSemVer(m.MinUpgradeFrom); err != nil {
			return NewError(ErrInvalidContract, "invalid minUpgradeFrom in release manifest")
		}
	}
	if m.MinRollbackVersion != "" {
		if _, err := ParseSemVer(m.MinRollbackVersion); err != nil {
			return NewError(ErrInvalidContract, "invalid minRollbackVersion in release manifest")
		}
	}
	if !SafeRelativeAssetName(m.Archive.Path) || (m.Archive.Format != "tar.gz" && m.Archive.Format != "zip") || !ValidSHA256Hex(m.Archive.SHA256) || m.Archive.Bytes <= 0 {
		return NewError(ErrInvalidContract, "invalid archive specification")
	}
	if len(m.Binaries) == 0 {
		return NewError(ErrInvalidContract, "release manifest lists no binaries")
	}
	hasServer := false
	seenFiles := make(map[string]bool, len(m.Binaries))
	for _, b := range m.Binaries {
		if b.Command == "" || !SafeFlatFilename(b.File) || !ValidSHA256Hex(b.SHA256) || b.Bytes <= 0 {
			return NewError(ErrInvalidContract, "invalid binary entry in release manifest")
		}
		if seenFiles[b.File] {
			return NewError(ErrInvalidContract, "duplicate binary filename in release manifest")
		}
		seenFiles[b.File] = true
		if b.Command == "server" {
			hasServer = true
		}
	}
	if !hasServer {
		return NewError(ErrInvalidContract, "release manifest missing server binary")
	}
	return nil
}

// ActionKind classifies a version transition direction.
type ActionKind string

const (
	ActionSameVersion ActionKind = "none"
	ActionUpgrade     ActionKind = "upgrade"
	ActionRollback    ActionKind = "rollback"
)

// CompatibilityIssue describes why a version transition is disallowed.
type CompatibilityIssue uint8

const (
	CompatOK CompatibilityIssue = iota
	CompatSameVersion
	CompatInvalidVersion
	CompatUpgradeBaseTooOld
	CompatRollbackBlockedBySchema
)

// EvaluateTransition checks whether transitioning from currentVersion to candidate is safe.
func EvaluateTransition(currentVersion string, currentMinRollback string, candidateVersion string, candidateMinUpgradeFrom string) (ActionKind, CompatibilityIssue) {
	cur, err := ParseSemVer(currentVersion)
	if err != nil {
		return ActionSameVersion, CompatInvalidVersion
	}
	cand, err := ParseSemVer(candidateVersion)
	if err != nil {
		return ActionSameVersion, CompatInvalidVersion
	}
	// A development build (0.0.0-dev) can upgrade to any formal release.
	isDevBootstrap := cur.Major == 0 && cur.Minor == 0 && cur.Patch == 0 && cur.PreRelease == "dev"
	cmp := CompareSemVer(cand, cur)
	switch {
	case cmp == 0:
		return ActionSameVersion, CompatSameVersion
	case cmp > 0:
		if !isDevBootstrap && candidateMinUpgradeFrom != "" {
			minFrom, err := ParseSemVer(candidateMinUpgradeFrom)
			if err != nil || CompareSemVer(cur, minFrom) < 0 {
				return ActionUpgrade, CompatUpgradeBaseTooOld
			}
		}
		return ActionUpgrade, CompatOK
	default:
		if currentMinRollback != "" {
			minRb, err := ParseSemVer(currentMinRollback)
			if err != nil || CompareSemVer(cand, minRb) < 0 {
				return ActionRollback, CompatRollbackBlockedBySchema
			}
		}
		return ActionRollback, CompatOK
	}
}

// ValidChannelName checks whether channel uses safe lowercase identifier characters.
func ValidChannelName(channel string) bool {
	if len(channel) == 0 || len(channel) > 32 {
		return false
	}
	for i := 0; i < len(channel); i++ {
		c := channel[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isDigit && !(c == '-' && i > 0 && i < len(channel)-1) {
			return false
		}
	}
	return true
}

// ValidSHA256Hex reports whether s is a 64-character lowercase hexadecimal SHA-256 digest.
func ValidSHA256Hex(s string) bool {
	return len(s) == 64 && isLowerHex(s)
}

// SafeFlatFilename ensures file is a plain single-segment filename without path separators or traversal.
func SafeFlatFilename(file string) bool {
	if file == "" || file == "." || file == ".." || len(file) > 128 {
		return false
	}
	return !strings.ContainsAny(file, `/\:`)
}

// SafeRelativeAssetName ensures p is a clean relative path without parent traversal or leading slash.
func SafeRelativeAssetName(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, `\`) || strings.Contains(p, ":") {
		return false
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}
