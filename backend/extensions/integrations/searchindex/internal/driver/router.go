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
		return searchindex.Stats{Driver: r.effectiveConfig(ctx).Driver, Ready: false, HealthMessage: err.Error()}, err
	}
	return b.Stats(ctx)
}

// Probe tests connectivity and authentication for candidate (or active) search backend settings
// without mutating the active router handle.
func (r *Router) Probe(ctx context.Context, candidate searchindex.RuntimeSettings) (searchindex.ProbeResult, error) {
	active := r.effectiveConfig(ctx)
	cfg := active
	driverChanged := false
	endpointChanged := false
	if d := strings.ToLower(strings.TrimSpace(candidate.Driver)); d != "" {
		driverChanged = d != active.Driver
		cfg.Driver = d
	}
	if ep := strings.TrimRight(strings.TrimSpace(candidate.Endpoint), "/"); ep != "" {
		endpointChanged = ep != active.Endpoint
		cfg.Endpoint = ep
	}
	if driverChanged || endpointChanged {
		// Never forward saved secrets to a different candidate driver or endpoint.
		cfg.APIKey = ""
		cfg.Password = ""
	}
	if strings.TrimSpace(candidate.APIKey) != "" {
		cfg.APIKey = strings.TrimSpace(candidate.APIKey)
	}
	if strings.TrimSpace(candidate.Username) != "" {
		cfg.Username = strings.TrimSpace(candidate.Username)
	}
	if strings.TrimSpace(candidate.Password) != "" {
		cfg.Password = strings.TrimSpace(candidate.Password)
	}
	if strings.TrimSpace(candidate.IndexName) != "" {
		cfg.IndexName = strings.TrimSpace(candidate.IndexName)
	}
	if strings.TrimSpace(candidate.DataDir) != "" {
		cfg.DataDir = strings.TrimSpace(candidate.DataDir)
	}
	if strings.TrimSpace(candidate.Analyzer) != "" {
		cfg.Analyzer = strings.ToLower(strings.TrimSpace(candidate.Analyzer))
	}
	if len(candidate.AllowedInternalCIDRs) > 0 {
		cfg.AllowedInternalCIDRs = candidate.AllowedInternalCIDRs
	}

	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	switch cfg.Driver {
	case "embedded", "bleve":
		start := time.Now()
		st, err := r.Stats(probeCtx)
		if err != nil && active.Driver != "embedded" && active.Driver != "bleve" {
			// When currently on an external driver, verify embedded index path is writable/openable.
			b, openErr := openBleve(cfg.DataDir, cfg.IndexName, cfg.Analyzer)
			if openErr != nil {
				return searchindex.ProbeResult{
					Driver:    "embedded",
					Healthy:   false,
					LatencyMs: time.Since(start).Milliseconds(),
					Message:   openErr.Error(),
				}, openErr
			}
			defer func() {
				// Release temporary embedded index handle opened purely for probing.
				_ = b.Close()
			}()
			st, err = b.Stats(probeCtx)
		}
		if err != nil {
			return searchindex.ProbeResult{
				Driver:    "embedded",
				Healthy:   false,
				LatencyMs: time.Since(start).Milliseconds(),
				Message:   err.Error(),
			}, err
		}
		return searchindex.ProbeResult{
			Driver:        "embedded",
			Healthy:       st.Ready,
			IndexExists:   st.IndexExists,
			DocCount:      st.DocCount,
			ServerVersion: st.ServerVersion,
			LatencyMs:     time.Since(start).Milliseconds(),
			Message:       st.HealthMessage,
		}, nil
	case "meilisearch":
		rt := &policyRoundTripper{client: r.httpClient, allowedCIDRs: cfg.AllowedInternalCIDRs}
		hc := &http.Client{Transport: rt, Timeout: 10 * time.Second}
		b, err := newMeiliBackend(cfg, hc)
		if err != nil {
			return searchindex.ProbeResult{Driver: "meilisearch", Healthy: false, Message: err.Error()}, err
		}
		st, err := b.Stats(probeCtx)
		return searchindex.ProbeResult{
			Driver:        "meilisearch",
			Healthy:       st.Ready,
			IndexExists:   st.IndexExists,
			DocCount:      st.DocCount,
			ServerVersion: st.ServerVersion,
			LatencyMs:     st.LatencyMs,
			Message:       st.HealthMessage,
		}, err
	case "opensearch":
		rt := &policyRoundTripper{client: r.httpClient, allowedCIDRs: cfg.AllowedInternalCIDRs}
		b, err := newOpenSearchBackend(cfg, rt)
		if err != nil {
			return searchindex.ProbeResult{Driver: "opensearch", Healthy: false, Message: err.Error()}, err
		}
		st, err := b.Stats(probeCtx)
		return searchindex.ProbeResult{
			Driver:        "opensearch",
			Healthy:       st.Ready,
			IndexExists:   st.IndexExists,
			DocCount:      st.DocCount,
			ServerVersion: st.ServerVersion,
			LatencyMs:     st.LatencyMs,
			Message:       st.HealthMessage,
		}, err
	default:
		err := errors.New("unsupported search driver: " + cfg.Driver)
		return searchindex.ProbeResult{Driver: cfg.Driver, Healthy: false, Message: err.Error()}, err
	}
}
