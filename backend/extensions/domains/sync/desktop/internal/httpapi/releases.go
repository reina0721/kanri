// package httpapi resolves desktop client release feeds from GitHub Releases
// with ETag caching, optional mirror rewriting, and SSRF-safe asset proxy allowlisting.
package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/config"
)

var (
	ErrReleasesDisabled    = errors.New("desktop update source disabled")
	ErrReleaseNotFound     = errors.New("no matching desktop release found")
	ErrAssetNotFound       = errors.New("release asset not found in allowlist")
	ErrProxyDisabled       = errors.New("desktop update proxy download is disabled")
	ErrHTTPClientMissing   = errors.New("outbound safe HTTP client unavailable")
)

const (
	defaultCacheTTL        = 5 * time.Minute
	defaultGitHubAPIBase   = "https://api.github.com"
	maxReleasesJSONBytes   = 4 << 20
	maxChecksumFileBytes   = 256 << 10
)

type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type ArtifactRef struct {
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Kind      string `json:"kind,omitempty"` // "installer" | "portable" | "binary" | "msi"
	Name      string `json:"name,omitempty"`
	URL       string `json:"url"`
	SHA256    string `json:"sha256,omitempty"`
	Signature string `json:"signature,omitempty"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
}

type ReleaseManifest struct {
	Channel      string        `json:"channel"`
	Version      string        `json:"version"`
	Tag          string        `json:"tag,omitempty"`
	PublishedAt  string        `json:"publishedAt"`
	ReleaseNotes string        `json:"releaseNotes,omitempty"`
	HTMLURL      string        `json:"htmlUrl,omitempty"`
	Prerelease   bool          `json:"prerelease,omitempty"`
	Source       string        `json:"source,omitempty"`
	Artifacts    []ArtifactRef `json:"artifacts"`
}

type ReleaseSummary struct {
	Tag          string        `json:"tag"`
	Version      string        `json:"version"`
	Name         string        `json:"name"`
	Prerelease   bool          `json:"prerelease"`
	PublishedAt  string        `json:"publishedAt"`
	HTMLURL      string        `json:"htmlUrl"`
	ReleaseNotes string        `json:"releaseNotes,omitempty"`
	Artifacts    []ArtifactRef `json:"artifacts"`
}

type githubRelease struct {
	TagName     string        `json:"tag_name"`
	Name        string        `json:"name"`
	Body        string        `json:"body"`
	Draft       bool          `json:"draft"`
	Prerelease  bool          `json:"prerelease"`
	PublishedAt string        `json:"published_at"`
	HTMLURL     string        `json:"html_url"`
	Assets      []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type cachedRepo struct {
	repo      string
	etag      string
	fetchedAt time.Time
	releases  []ReleaseSummary
	assetURLs map[string]string // "<version>/<assetName>" -> verified upstream download URL
}

type ReleaseResolver struct {
	client     HTTPDoer
	apiBaseURL string
	now        func() time.Time

	mu    sync.RWMutex
	cache map[string]*cachedRepo
}

func NewReleaseResolver(client HTTPDoer) *ReleaseResolver {
	return &ReleaseResolver{
		client:     client,
		apiBaseURL: defaultGitHubAPIBase,
		now:        time.Now,
		cache:      make(map[string]*cachedRepo),
	}
}

func (r *ReleaseResolver) WithAPIBaseURL(baseURL string) *ReleaseResolver {
	if s := strings.TrimRight(strings.TrimSpace(baseURL), "/"); s != "" {
		r.apiBaseURL = s
	}
	return r
}

func (r *ReleaseResolver) ListReleases(ctx context.Context, cfg cfgpkg.Settings, forceRefresh bool) ([]ReleaseSummary, time.Time, error) {
	if cfg.DesktopUpdateSourceMode == cfgpkg.UpdateSourceDisabled {
		return nil, time.Time{}, ErrReleasesDisabled
	}
	if cfg.DesktopUpdateSourceMode != cfgpkg.UpdateSourceGitHub {
		return []ReleaseSummary{}, time.Time{}, nil
	}
	if r.client == nil {
		return nil, time.Time{}, ErrHTTPClientMissing
	}
	repo := cfg.DesktopGithubRepo
	if repo == "" {
		repo = cfgpkg.DefaultDesktopGitHubRepo
	}

	r.mu.RLock()
	existing := r.cache[repo]
	r.mu.RUnlock()

	now := r.now().UTC()
	if !forceRefresh && existing != nil && now.Sub(existing.fetchedAt) < defaultCacheTTL {
		return cloneSummaries(existing.releases), existing.fetchedAt, nil
	}

	apiURL := fmt.Sprintf("%s/repos/%s/releases?per_page=15", r.apiBaseURL, repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, time.Time{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Kanri-Desktop-Update-Feed/1.0")
	if cfg.DesktopGithubToken != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.DesktopGithubToken)
	}
	if !forceRefresh && existing != nil && existing.etag != "" {
		req.Header.Set("If-None-Match", existing.etag)
	}

	resp, err := r.client.Do(req)
	if err != nil {
		if existing != nil {
			return cloneSummaries(existing.releases), existing.fetchedAt, nil
		}
		return nil, time.Time{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified && existing != nil {
		r.mu.Lock()
		existing.fetchedAt = now
		r.mu.Unlock()
		return cloneSummaries(existing.releases), now, nil
	}
	if resp.StatusCode >= 400 {
		if existing != nil {
			return cloneSummaries(existing.releases), existing.fetchedAt, nil
		}
		return nil, time.Time{}, fmt.Errorf("github releases HTTP %d", resp.StatusCode)
	}

	var ghReleases []githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReleasesJSONBytes)).Decode(&ghReleases); err != nil {
		return nil, time.Time{}, err
	}

	summaries := make([]ReleaseSummary, 0, len(ghReleases))
	assetURLs := make(map[string]string)

	for _, rel := range ghReleases {
		if rel.Draft {
			continue
		}
		ver := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
		if ver == "" {
			continue
		}
		checksums := r.fetchChecksums(ctx, rel.Assets, cfg.DesktopGithubToken)
		artifacts := extractDesktopArtifacts(rel.Assets, checksums)
		if len(artifacts) == 0 {
			continue
		}
		for _, art := range artifacts {
			if art.Name != "" && art.URL != "" {
				assetURLs[ver+"/"+art.Name] = art.URL
			}
		}
		summaries = append(summaries, ReleaseSummary{
			Tag:          rel.TagName,
			Version:      ver,
			Name:         rel.Name,
			Prerelease:   rel.Prerelease,
			PublishedAt:  rel.PublishedAt,
			HTMLURL:      rel.HTMLURL,
			ReleaseNotes: rel.Body,
			Artifacts:    artifacts,
		})
	}

	entry := &cachedRepo{
		repo:      repo,
		etag:      strings.TrimSpace(resp.Header.Get("ETag")),
		fetchedAt: now,
		releases:  summaries,
		assetURLs: assetURLs,
	}
	r.mu.Lock()
	r.cache[repo] = entry
	r.mu.Unlock()
	return cloneSummaries(summaries), now, nil
}

func (r *ReleaseResolver) BuildFeed(ctx context.Context, cfg cfgpkg.Settings, requestedChannel string) (ReleaseManifest, error) {
	if cfg.DesktopUpdateSourceMode == cfgpkg.UpdateSourceDisabled || cfg.DesktopUpdateChannel == cfgpkg.UpdateChannelDisabled {
		return ReleaseManifest{}, ErrReleasesDisabled
	}
	channel := strings.ToLower(strings.TrimSpace(requestedChannel))
	if channel != cfgpkg.UpdateChannelStable && channel != cfgpkg.UpdateChannelPreview {
		channel = cfg.DesktopUpdateChannel
	}
	if channel == "" || channel == cfgpkg.UpdateChannelDisabled {
		channel = cfgpkg.UpdateChannelStable
	}

	if cfg.DesktopUpdateSourceMode == cfgpkg.UpdateSourceFeedURL && strings.TrimSpace(cfg.DesktopUpdateFeedURL) != "" {
		return r.proxyCustomFeed(ctx, cfg.DesktopUpdateFeedURL, channel)
	}

	summaries, _, err := r.ListReleases(ctx, cfg, false)
	if err != nil {
		return ReleaseManifest{}, err
	}
	var chosen *ReleaseSummary
	for i := range summaries {
		if channel == cfgpkg.UpdateChannelStable && summaries[i].Prerelease {
			continue
		}
		chosen = &summaries[i]
		break
	}
	if chosen == nil {
		return ReleaseManifest{}, ErrReleaseNotFound
	}

	artifacts := make([]ArtifactRef, 0, len(chosen.Artifacts))
	for _, art := range chosen.Artifacts {
		cp := art
		cp.URL = rewriteArtifactURL(cfg, chosen.Version, art.Name, art.URL)
		artifacts = append(artifacts, cp)
	}

	return ReleaseManifest{
		Channel:      channel,
		Version:      chosen.Version,
		Tag:          chosen.Tag,
		PublishedAt:  chosen.PublishedAt,
		ReleaseNotes: chosen.ReleaseNotes,
		HTMLURL:      chosen.HTMLURL,
		Prerelease:   chosen.Prerelease,
		Source:       "github_releases:" + cfg.DesktopGithubRepo,
		Artifacts:    artifacts,
	}, nil
}

// ResolveAssetDownload returns the allowlisted upstream download URL for a version/asset pair.
func (r *ReleaseResolver) ResolveAssetDownload(ctx context.Context, cfg cfgpkg.Settings, version, assetName string) (string, error) {
	if !cfg.DesktopUpdateProxyDownload {
		return "", ErrProxyDisabled
	}
	ver := strings.TrimPrefix(strings.TrimSpace(version), "v")
	name := path.Base(strings.TrimSpace(assetName))
	if ver == "" || name == "" || name == "." || name == "/" || strings.Contains(name, "..") {
		return "", ErrAssetNotFound
	}
	if _, _, err := r.ListReleases(ctx, cfg, false); err != nil {
		return "", err
	}
	repo := cfg.DesktopGithubRepo
	if repo == "" {
		repo = cfgpkg.DefaultDesktopGitHubRepo
	}
	r.mu.RLock()
	entry := r.cache[repo]
	var rawURL string
	if entry != nil {
		rawURL = entry.assetURLs[ver+"/"+name]
	}
	r.mu.RUnlock()
	if rawURL == "" {
		return "", ErrAssetNotFound
	}
	return applyMirrorPrefix(cfg.DesktopGithubMirrorPrefix, rawURL), nil
}

func (r *ReleaseResolver) proxyCustomFeed(ctx context.Context, feedURL, channel string) (ReleaseManifest, error) {
	if r.client == nil {
		return ReleaseManifest{}, ErrHTTPClientMissing
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(feedURL), nil)
	if err != nil {
		return ReleaseManifest{}, err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return ReleaseManifest{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return ReleaseManifest{}, fmt.Errorf("custom feed HTTP %d", resp.StatusCode)
	}
	var manifest ReleaseManifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReleasesJSONBytes)).Decode(&manifest); err != nil {
		return ReleaseManifest{}, err
	}
	if manifest.Channel == "" {
		manifest.Channel = channel
	}
	manifest.Source = "feed_url"
	return manifest, nil
}

func (r *ReleaseResolver) fetchChecksums(ctx context.Context, assets []githubAsset, token string) map[string]string {
	out := make(map[string]string)
	if r.client == nil {
		return out
	}
	var sumURL string
	for _, a := range assets {
		lower := strings.ToLower(a.Name)
		if lower == "sha256sums.desktop-win" || lower == "sha256sums" {
			sumURL = a.BrowserDownloadURL
			if lower == "sha256sums.desktop-win" {
				break
			}
		}
	}
	if sumURL == "" {
		return out
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sumURL, nil)
	if err != nil {
		return out
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := r.client.Do(req)
	if err != nil || resp.StatusCode >= 400 {
		if resp != nil {
			// Read-only checksum fetch failed; closing body error does not affect fallback empty map.
			_ = resp.Body.Close()
		}
		return out
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(io.LimitReader(resp.Body, maxChecksumFileBytes))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && len(fields[0]) == 64 {
			name := strings.TrimPrefix(fields[1], "*")
			name = path.Base(strings.ReplaceAll(name, "\\", "/"))
			out[name] = strings.ToLower(fields[0])
		}
	}
	return out
}

func extractDesktopArtifacts(assets []githubAsset, checksums map[string]string) []ArtifactRef {
	var out []ArtifactRef
	for _, a := range assets {
		lower := strings.ToLower(a.Name)
		if !strings.Contains(lower, "desktop") && !strings.Contains(lower, "kanridesktop") {
			continue
		}
		var kind string
		switch {
		case strings.HasSuffix(lower, ".exe") && strings.Contains(lower, "setup"):
			kind = "installer"
		case strings.HasSuffix(lower, ".msi"):
			kind = "msi"
		case strings.HasSuffix(lower, ".zip"):
			kind = "portable"
		case strings.HasSuffix(lower, ".exe"):
			kind = "binary"
		default:
			continue
		}
		arch := "amd64"
		if strings.Contains(lower, "arm64") {
			arch = "arm64"
		}
		out = append(out, ArtifactRef{
			OS:        "windows",
			Arch:      arch,
			Kind:      kind,
			Name:      a.Name,
			URL:       a.BrowserDownloadURL,
			SHA256:    checksums[a.Name],
			SizeBytes: a.Size,
		})
	}
	return out
}

func rewriteArtifactURL(cfg cfgpkg.Settings, version, assetName, upstreamURL string) string {
	if cfg.DesktopUpdateProxyDownload && version != "" && assetName != "" {
		return fmt.Sprintf("/api/v1/sync/desktop/releases/%s/download/%s", url.PathEscape(version), url.PathEscape(assetName))
	}
	return applyMirrorPrefix(cfg.DesktopGithubMirrorPrefix, upstreamURL)
}

func applyMirrorPrefix(prefix, rawURL string) string {
	p := strings.TrimSpace(prefix)
	if p == "" || rawURL == "" {
		return rawURL
	}
	if !strings.HasSuffix(p, "/") {
		p += "/"
	}
	return p + rawURL
}

func cloneSummaries(in []ReleaseSummary) []ReleaseSummary {
	out := make([]ReleaseSummary, len(in))
	for i, s := range in {
		cp := s
		cp.Artifacts = append([]ArtifactRef(nil), s.Artifacts...)
		out[i] = cp
	}
	return out
}
