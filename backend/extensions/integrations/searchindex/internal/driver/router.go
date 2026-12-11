package driver

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/searchindex"
)

// SafeHTTPClient structurally matches outboundhttp.SafeHTTPClient with zero cross-leaf imports.
type SafeHTTPClient interface {
	DoWithPolicy(req *http.Request, allowedCIDRs []string, allowHTTPForAllowed bool) (*http.Response, error)
}

type policyRoundTripper struct {
	client       SafeHTTPClient
	allowedCIDRs []string
}

func (p *policyRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if p.client == nil {
		return nil, errors.New("outbound safe http client unavailable")
	}
	return p.client.DoWithPolicy(req, p.allowedCIDRs, true)
}

type backend interface {
	searchindex.Client
	Close() error
}

type Router struct {
	defaults     searchindex.RuntimeSettings
	httpClient   SafeHTTPClient
	loadSettings func(ctx context.Context) (searchindex.RuntimeSettings, bool)

	mu          sync.Mutex
	activeFP    string
	active      backend
}

func NewRouter(defaults searchindex.RuntimeSettings, httpClient SafeHTTPClient, loadSettings func(ctx context.Context) (searchindex.RuntimeSettings, bool)) *Router {
	return &Router{
		defaults:     defaults,
		httpClient:   httpClient,
		loadSettings: loadSettings,
	}
}

func (r *Router) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active == nil {
		return nil
	}
	err := r.active.Close()
	r.active = nil
	r.activeFP = ""
	return err
}

func (r *Router) effectiveConfig(ctx context.Context) searchindex.RuntimeSettings {
	out := r.defaults
	if r.loadSettings != nil {
		if loaded, ok := r.loadSettings(ctx); ok {
			if strings.TrimSpace(loaded.Driver) != "" {
				out.Driver = strings.ToLower(strings.TrimSpace(loaded.Driver))
			}
			if strings.TrimSpace(loaded.Endpoint) != "" {
				out.Endpoint = strings.TrimRight(strings.TrimSpace(loaded.Endpoint), "/")
			}
			if strings.TrimSpace(loaded.APIKey) != "" {
				out.APIKey = strings.TrimSpace(loaded.APIKey)
			}
			if strings.TrimSpace(loaded.Username) != "" {
				out.Username = strings.TrimSpace(loaded.Username)
			}
			if strings.TrimSpace(loaded.Password) != "" {
				out.Password = strings.TrimSpace(loaded.Password)
			}
			if strings.TrimSpace(loaded.IndexName) != "" {
				out.IndexName = strings.TrimSpace(loaded.IndexName)
			}
			if strings.TrimSpace(loaded.DataDir) != "" {
				out.DataDir = strings.TrimSpace(loaded.DataDir)
			}
			if strings.TrimSpace(loaded.Analyzer) != "" {
				out.Analyzer = strings.ToLower(strings.TrimSpace(loaded.Analyzer))
			}
			if len(loaded.AllowedInternalCIDRs) > 0 {
				out.AllowedInternalCIDRs = loaded.AllowedInternalCIDRs
			}
		}
	}
	if out.Driver == "" {
		out.Driver = "embedded"
	}
	if out.IndexName == "" {
		out.IndexName = "kanri_nodes"
	}
	return out
}

func fingerprint(c searchindex.RuntimeSettings) string {
	return strings.Join([]string{
		c.Driver,
		c.Endpoint,
		c.APIKey,
		c.Username,
		c.Password,
		c.IndexName,
		c.DataDir,
		c.Analyzer,
		strings.Join(c.AllowedInternalCIDRs, ","),
	}, "\x00")
}

func (r *Router) resolve(ctx context.Context) (backend, error) {
	cfg := r.effectiveConfig(ctx)
	fp := fingerprint(cfg)

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != nil && r.activeFP == fp {
		return r.active, nil
	}

	var next backend
	var err error
	switch cfg.Driver {
	case "embedded", "bleve":
		next, err = openBleve(cfg.DataDir, cfg.IndexName, cfg.Analyzer)
	case "meilisearch":
		rt := &policyRoundTripper{client: r.httpClient, allowedCIDRs: cfg.AllowedInternalCIDRs}
		hc := &http.Client{Transport: rt, Timeout: 30 * time.Second}
		next, err = newMeiliBackend(cfg, hc)
	case "opensearch":
		rt := &policyRoundTripper{client: r.httpClient, allowedCIDRs: cfg.AllowedInternalCIDRs}
		next, err = newOpenSearchBackend(cfg, rt)
	default:
		return nil, errors.New("unsupported search driver: " + cfg.Driver)
	}
	if err != nil {
		return nil, err
	}
	if r.active != nil {
		// Close previous search driver handle after successfully opening replacement driver.
		_ = r.active.Close()
	}
	r.active = next
	r.activeFP = fp
	return next, nil
}

func (r *Router) Index(ctx context.Context, doc searchindex.Document) error {
	b, err := r.resolve(ctx)
	if err != nil {
		return err
	}
	return b.Index(ctx, doc)
}

func (r *Router) IndexBatch(ctx context.Context, docs []searchindex.Document) error {
	b, err := r.resolve(ctx)
	if err != nil {
		return err
	}
	return b.IndexBatch(ctx, docs)
}

func (r *Router) Delete(ctx context.Context, id string) error {
	b, err := r.resolve(ctx)
	if err != nil {
		return err
	}
	return b.Delete(ctx, id)
}

func (r *Router) DeleteBySpace(ctx context.Context, spaceID string) error {
	b, err := r.resolve(ctx)
	if err != nil {
		return err
	}
	return b.DeleteBySpace(ctx, spaceID)
}

func (r *Router) Search(ctx context.Context, q searchindex.Query) (searchindex.SearchResult, error) {
	b, err := r.resolve(ctx)
	if err != nil {
		return searchindex.SearchResult{}, err
	}
	return b.Search(ctx, q)
}

func (r *Router) Stats(ctx context.Context) (searchindex.Stats, error) {
	b, err := r.resolve(ctx)
	if err != nil {
		return searchindex.Stats{Driver: r.effectiveConfig(ctx).Driver, Ready: false}, err
	}
	return b.Stats(ctx)
}
