package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/config"
)

func TestGitHubReleasesResolverChannelsMirrorAndProxy(t *testing.T) {
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/reina0721/kanri/releases":
			w.Header().Set("ETag", `"v1-etag"`)
			_, _ = w.Write([]byte(`[
				{
					"tag_name": "v0.2.0-rc.1",
					"name": "v0.2.0-rc.1 Preview",
					"body": "Preview release notes",
					"prerelease": true,
					"published_at": "2026-12-21T10:00:00Z",
					"html_url": "https://github.com/reina0721/kanri/releases/tag/v0.2.0-rc.1",
					"assets": [
						{"name": "KanriDesktop-Setup-0.2.0-rc.1-amd64.exe", "size": 12345, "browser_download_url": "https://github.com/reina0721/kanri/releases/download/v0.2.0-rc.1/KanriDesktop-Setup-0.2.0-rc.1-amd64.exe"}
					]
				},
				{
					"tag_name": "v0.1.9",
					"name": "v0.1.9 Stable",
					"body": "Stable release notes",
					"prerelease": false,
					"published_at": "2026-12-20T10:00:00Z",
					"html_url": "https://github.com/reina0721/kanri/releases/tag/v0.1.9",
					"assets": [
						{"name": "KanriDesktop-Setup-0.1.9-amd64.exe", "size": 22222, "browser_download_url": "https://github.com/reina0721/kanri/releases/download/v0.1.9/KanriDesktop-Setup-0.1.9-amd64.exe"},
						{"name": "KanriDesktop-Portable-0.1.9-amd64.zip", "size": 33333, "browser_download_url": "https://github.com/reina0721/kanri/releases/download/v0.1.9/KanriDesktop-Portable-0.1.9-amd64.zip"},
						{"name": "SHA256SUMS.desktop-win", "size": 200, "browser_download_url": "` + srvURL + `/sums"}
					]
				}
			]`))
		case "/sums":
			_, _ = w.Write([]byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa  KanriDesktop-Setup-0.1.9-amd64.exe\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	resolver := NewReleaseResolver(srv.Client()).WithAPIBaseURL(srv.URL)
	cfg := cfgpkg.Defaults()
	cfg.DesktopGithubMirrorPrefix = "https://gh-mirror.example.com/"

	// Stable channel skips prerelease and applies mirror prefix + SHA256SUMS
	stable, err := resolver.BuildFeed(t.Context(), cfg, "stable")
	if err != nil {
		t.Fatalf("BuildFeed stable failed: %v", err)
	}
	if stable.Version != "0.1.9" || len(stable.Artifacts) != 2 {
		t.Fatalf("unexpected stable feed: %+v", stable)
	}
	if stable.Artifacts[0].SHA256 != strings.Repeat("a", 64) {
		t.Fatalf("expected checksum hydrated, got %q", stable.Artifacts[0].SHA256)
	}
	if !strings.HasPrefix(stable.Artifacts[0].URL, "https://gh-mirror.example.com/https://github.com/") {
		t.Fatalf("expected mirror-rewritten URL, got %q", stable.Artifacts[0].URL)
	}

	// Preview channel picks prerelease
	preview, err := resolver.BuildFeed(t.Context(), cfg, "preview")
	if err != nil || preview.Version != "0.2.0-rc.1" {
		t.Fatalf("expected preview 0.2.0-rc.1, got %+v err=%v", preview, err)
	}

	// Proxy download mode rewrites to relative server proxy and enforces strict allowlist
	cfg.DesktopUpdateProxyDownload = true
	proxied, err := resolver.BuildFeed(t.Context(), cfg, "stable")
	if err != nil || !strings.HasPrefix(proxied.Artifacts[0].URL, "/api/v1/sync/desktop/releases/0.1.9/download/") {
		t.Fatalf("expected proxy download URL, got %+v err=%v", proxied, err)
	}
	upURL, err := resolver.ResolveAssetDownload(t.Context(), cfg, "0.1.9", "KanriDesktop-Setup-0.1.9-amd64.exe")
	if err != nil || !strings.Contains(upURL, "KanriDesktop-Setup-0.1.9-amd64.exe") {
		t.Fatalf("ResolveAssetDownload failed: %q err=%v", upURL, err)
	}
	if _, err := resolver.ResolveAssetDownload(t.Context(), cfg, "0.1.9", "../evil.exe"); err != ErrAssetNotFound {
		t.Fatalf("expected ErrAssetNotFound for path traversal, got %v", err)
	}
}
