// Package searchindex provides a vendor-neutral full-text search client backed by
// embedded Bleve v2, Meilisearch, or OpenSearch with runtime console hot-switching.
package searchindex

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/searchindex"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/integrations/searchindex/internal/driver"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Settings = searchindex.RuntimeSettings

func LoadSettings(_ context.Context, s configport.Section) (Settings, error) {
	out := Settings{
		Driver:    "embedded",
		IndexName: "kanri_nodes",
		DataDir:   "data/search-index",
	}
	if v, ok := s.Lookup("SEARCH_DRIVER"); ok && strings.TrimSpace(v) != "" {
		out.Driver = strings.ToLower(strings.TrimSpace(v))
	}
	if v, ok := s.Lookup("SEARCH_ENDPOINT"); ok {
		out.Endpoint = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	if v, ok := s.Lookup("SEARCH_API_KEY"); ok {
		out.APIKey = strings.TrimSpace(v)
	}
	if v, ok := s.Lookup("SEARCH_USERNAME"); ok {
		out.Username = strings.TrimSpace(v)
	}
	if v, ok := s.Lookup("SEARCH_PASSWORD"); ok {
		out.Password = strings.TrimSpace(v)
	}
	if v, ok := s.Lookup("SEARCH_INDEX_NAME"); ok && strings.TrimSpace(v) != "" {
		out.IndexName = strings.TrimSpace(v)
	}
	if v, ok := s.Lookup("SEARCH_DATA_DIR"); ok && strings.TrimSpace(v) != "" {
		out.DataDir = strings.TrimSpace(v)
	}
	return out, nil
}

type SettingsProviders struct {
	mu        sync.Mutex
	providers map[string]searchindex.SettingsProvider
}

func NewSettingsProviders() *SettingsProviders {
	return &SettingsProviders{providers: make(map[string]searchindex.SettingsProvider)}
}

func (*SettingsProviders) ProviderID(p searchindex.SettingsProvider) string { return p.ID }

func (sp *SettingsProviders) AddSettingsProvider(p searchindex.SettingsProvider) error {
	id := strings.TrimSpace(p.ID)
	if id == "" || p.Load == nil {
		return errors.New("invalid searchindex settings provider")
	}
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if _, dup := sp.providers[id]; dup {
		return errors.New("duplicate searchindex settings provider: " + id)
	}
	sp.providers[id] = p
	return nil
}

func (sp *SettingsProviders) load(ctx context.Context) (searchindex.RuntimeSettings, bool) {
	if sp == nil {
		return searchindex.RuntimeSettings{}, false
	}
	sp.mu.Lock()
	keys := slices.Sorted(maps.Keys(sp.providers))
	list := make([]searchindex.SettingsProvider, 0, len(keys))
	for _, k := range keys {
		list = append(list, sp.providers[k])
	}
	sp.mu.Unlock()
	for _, p := range list {
		if cfg, ok, err := p.Load(ctx); err == nil && ok {
			return cfg, true
		}
	}
	return searchindex.RuntimeSettings{}, false
}

type ClientInputs struct {
	Units      spi.UnitSink
	Settings   Settings
	HTTPClient driver.SafeHTTPClient
	Providers  *SettingsProviders
}

func BindClient(in ClientInputs) (out searchindex.Client, err error) {
	r := driver.NewRouter(in.Settings, in.HTTPClient, in.Providers.load)
	if in.Units != nil {
		if err := in.Units.Add(host.Unit{
			ID: "integrations.searchindex.client",
			Quiesce: func(context.Context) error {
				return r.Close()
			},
		}); err != nil {
			return nil, err
		}
	}
	return r, nil
}
