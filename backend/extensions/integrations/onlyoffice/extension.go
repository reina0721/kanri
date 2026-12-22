// Package onlyoffice implements the doceditor.provider@1 contract for external
// OnlyOffice Document Server instances with HS256 JWT signing/verification,
// /healthcheck probing, short-TTL singleflight health caching, circuit breaking,
// and SSRF-safe document writeback fetching.
package onlyoffice

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/doceditor"
	"github.com/reina0721/kanri/backend/extensions/integrations/onlyoffice/internal/provider"
)

type Settings struct {
	ServerURL            string
	PublicURL            string
	JWTSecret            string
	JWTHeader            string
	CallbackBaseURL      string
	AllowedInternalCIDRs []string
}

func LoadSettings(_ context.Context, s configport.Section) (Settings, error) {
	out := Settings{}
	if v, ok := s.Lookup("ONLYOFFICE_SERVER_URL"); ok {
		out.ServerURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	if v, ok := s.Lookup("ONLYOFFICE_PUBLIC_URL"); ok {
		out.PublicURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	if v, ok := s.Lookup("ONLYOFFICE_JWT_SECRET"); ok {
		out.JWTSecret = strings.TrimSpace(v)
	}
	if v, ok := s.Lookup("ONLYOFFICE_JWT_HEADER"); ok {
		out.JWTHeader = strings.TrimSpace(v)
	}
	if v, ok := s.Lookup("ONLYOFFICE_CALLBACK_BASE_URL"); ok {
		out.CallbackBaseURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	if v, ok := s.Lookup("ONLYOFFICE_ALLOWED_INTERNAL_CIDRS"); ok {
		for _, part := range strings.FieldsFunc(v, func(r rune) bool {
			return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
		}) {
			if p := strings.TrimSpace(part); p != "" {
				out.AllowedInternalCIDRs = append(out.AllowedInternalCIDRs, p)
			}
		}
	}
	return out, nil
}

type SettingsProviders struct {
	mu        sync.Mutex
	providers map[string]doceditor.SettingsProvider
}

func NewSettingsProviders() *SettingsProviders {
	return &SettingsProviders{providers: make(map[string]doceditor.SettingsProvider)}
}

func (*SettingsProviders) ProviderID(p doceditor.SettingsProvider) string { return p.ID }

func (sp *SettingsProviders) AddSettingsProvider(p doceditor.SettingsProvider) error {
	id := strings.TrimSpace(p.ID)
	if id == "" || p.Load == nil {
		return errors.New("invalid onlyoffice settings provider")
	}
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if _, dup := sp.providers[id]; dup {
		return errors.New("duplicate onlyoffice settings provider: " + id)
	}
	sp.providers[id] = p
	return nil
}

func (sp *SettingsProviders) load(ctx context.Context) doceditor.RuntimeSettings {
	if sp == nil {
		return doceditor.RuntimeSettings{}
	}
	sp.mu.Lock()
	keys := slices.Sorted(maps.Keys(sp.providers))
	list := make([]doceditor.SettingsProvider, 0, len(keys))
	for _, k := range keys {
		list = append(list, sp.providers[k])
	}
	sp.mu.Unlock()
	for _, p := range list {
		if cfg, ok, err := p.Load(ctx); err == nil && ok {
			return cfg
		}
	}
	return doceditor.RuntimeSettings{}
}

type ProviderInputs struct {
	Settings   Settings
	HTTPClient provider.SafeHTTPClient
	Clock      clock.Source
	Providers  *SettingsProviders
}

func BindProvider(in ProviderInputs) (out doceditor.Provider, err error) {
	return provider.New(provider.Deps{
		HTTPClient: in.HTTPClient,
		Clock:      in.Clock,
		Defaults: provider.EnvDefaults{
			ServerURL:            in.Settings.ServerURL,
			PublicURL:            in.Settings.PublicURL,
			JWTSecret:            in.Settings.JWTSecret,
			JWTHeader:            in.Settings.JWTHeader,
			CallbackBaseURL:      in.Settings.CallbackBaseURL,
			AllowedInternalCIDRs: in.Settings.AllowedInternalCIDRs,
		},
		LoadSettings: in.Providers.load,
	}), nil
}
