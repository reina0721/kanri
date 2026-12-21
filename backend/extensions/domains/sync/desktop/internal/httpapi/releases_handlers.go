package httpapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/config"
)

func (h Handlers) getDesktopUpdateFeed(w http.ResponseWriter, r *http.Request) {
	cfg := cfgpkg.Load(r.Context(), h.RuntimeCfg)
	if h.Releases == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "sync.unavailable", nil)
		return
	}
	channel := strings.TrimSpace(r.URL.Query().Get("channel"))
	manifest, err := h.Releases.BuildFeed(r.Context(), cfg, channel)
	if err != nil {
		switch {
		case errors.Is(err, ErrReleasesDisabled):
			h.writeErr(w, r, http.StatusNotFound, "sync.not_found", nil)
		case errors.Is(err, ErrReleaseNotFound):
			h.writeErr(w, r, http.StatusNotFound, "sync.not_found", nil)
		default:
			h.writeErr(w, r, http.StatusBadGateway, "sync.unavailable", nil)
		}
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=120")
	h.Responder.OK(w, r, manifest)
}

func (h Handlers) proxyDesktopReleaseDownload(w http.ResponseWriter, r *http.Request) {
	cfg := cfgpkg.Load(r.Context(), h.RuntimeCfg)
	if h.Releases == nil || h.SafeHTTP == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "sync.unavailable", nil)
		return
	}
	version := strings.TrimSpace(r.PathValue("version"))
	asset := strings.TrimSpace(r.PathValue("asset"))
	upstreamURL, err := h.Releases.ResolveAssetDownload(r.Context(), cfg, version, asset)
	if err != nil {
		switch {
		case errors.Is(err, ErrProxyDisabled):
			h.writeErr(w, r, http.StatusForbidden, "sync.forbidden", nil)
		case errors.Is(err, ErrAssetNotFound):
			h.writeErr(w, r, http.StatusNotFound, "sync.not_found", nil)
		default:
			h.writeErr(w, r, http.StatusBadGateway, "sync.unavailable", nil)
		}
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, upstreamURL, nil)
	if err != nil {
		h.writeErr(w, r, http.StatusBadGateway, "sync.unavailable", nil)
		return
	}
	if cfg.DesktopGithubToken != "" && strings.Contains(upstreamURL, "github.com") {
		req.Header.Set("Authorization", "Bearer "+cfg.DesktopGithubToken)
	}
	resp, err := h.SafeHTTP.Do(req)
	if err != nil {
		h.writeErr(w, r, http.StatusBadGateway, "sync.unavailable", nil)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		h.writeErr(w, r, http.StatusBadGateway, "sync.unavailable", nil)
		return
	}
	safeName := path.Base(asset)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	w.WriteHeader(http.StatusOK)
	// Client disconnect mid-stream is normal HTTP streaming behavior after headers are committed.
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 512<<20))
}

func (h Handlers) adminListDesktopReleases(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	h.serveAdminDesktopReleases(w, r, false)
}

func (h Handlers) adminRefreshDesktopReleases(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	h.serveAdminDesktopReleases(w, r, true)
}

func (h Handlers) serveAdminDesktopReleases(w http.ResponseWriter, r *http.Request, forceRefresh bool) {
	cfg := cfgpkg.Load(r.Context(), h.RuntimeCfg)
	var (
		items     []ReleaseSummary
		fetchedAt string
		syncErr   string
	)
	if h.Releases != nil && cfg.DesktopUpdateSourceMode == cfgpkg.UpdateSourceGitHub {
		list, ts, err := h.Releases.ListReleases(r.Context(), cfg, forceRefresh)
		if err != nil {
			syncErr = err.Error()
		} else {
			items = list
			if !ts.IsZero() {
				fetchedAt = ts.UTC().Format("2006-01-02T15:04:05Z")
			}
		}
	}
	if items == nil {
		items = []ReleaseSummary{}
	}
	effectiveFeed := cfg.DesktopUpdateFeedURL
	if effectiveFeed == "" && cfg.DesktopUpdateSourceMode == cfgpkg.UpdateSourceGitHub {
		effectiveFeed = "/api/v1/sync/desktop/update-feed"
	}
	h.Responder.OK(w, r, map[string]any{
		"sourceMode":            cfg.DesktopUpdateSourceMode,
		"channel":               cfg.DesktopUpdateChannel,
		"githubRepo":            cfg.DesktopGithubRepo,
		"mirrorPrefix":          cfg.DesktopGithubMirrorPrefix,
		"proxyDownload":         cfg.DesktopUpdateProxyDownload,
		"requireSignature":      cfg.DesktopUpdateRequireSignature,
		"checkIntervalMinutes":  cfg.DesktopUpdateCheckIntervalMinutes,
		"effectiveFeedUrl":      effectiveFeed,
		"fetchedAt":             fetchedAt,
		"syncError":             syncErr,
		"items":                 items,
	})
}
