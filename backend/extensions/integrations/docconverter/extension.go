// Package docconverter implements pure-Go document preview conversion, PDF watermarking,
// thumbnail generation, and text extraction, with optional external conversion fallback.
package docconverter

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/extensions/integrations/docconverter/internal/engine"
)

type Settings struct {
	ExternalServiceURL   string
	ExternalServiceToken string
	CJKFontPath          string
}

func LoadSettings(_ context.Context, s configport.Section) (Settings, error) {
	out := Settings{}
	if v, ok := s.Lookup("DOCCONVERTER_EXTERNAL_URL"); ok {
		out.ExternalServiceURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	if v, ok := s.Lookup("DOCCONVERTER_EXTERNAL_TOKEN"); ok {
		out.ExternalServiceToken = strings.TrimSpace(v)
	}
	if v, ok := s.Lookup("DOCCONVERTER_CJK_FONT_PATH"); ok {
		out.CJKFontPath = strings.TrimSpace(v)
	}
	return out, nil
}

type SettingsProviders struct {
	mu        sync.Mutex
	providers map[string]docpreview.SettingsProvider
}

func NewSettingsProviders() *SettingsProviders {
	return &SettingsProviders{providers: make(map[string]docpreview.SettingsProvider)}
}

func (*SettingsProviders) ProviderID(p docpreview.SettingsProvider) string { return p.ID }

func (sp *SettingsProviders) AddSettingsProvider(p docpreview.SettingsProvider) error {
	id := strings.TrimSpace(p.ID)
	if id == "" || p.Load == nil {
		return errors.New("invalid docconverter settings provider")
	}
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if _, dup := sp.providers[id]; dup {
		return errors.New("duplicate docconverter settings provider: " + id)
	}
	sp.providers[id] = p
	return nil
}

func (sp *SettingsProviders) load(ctx context.Context) docpreview.RuntimeSettings {
	if sp == nil {
		return docpreview.RuntimeSettings{}
	}
	sp.mu.Lock()
	keys := slices.Sorted(maps.Keys(sp.providers))
	list := make([]docpreview.SettingsProvider, 0, len(keys))
	for _, k := range keys {
		list = append(list, sp.providers[k])
	}
	sp.mu.Unlock()
	for _, p := range list {
		if cfg, ok, err := p.Load(ctx); err == nil && ok {
			return cfg
		}
	}
	return docpreview.RuntimeSettings{}
}

type EngineInputs struct {
	Settings   Settings
	HTTPClient engine.SafeHTTPClient
	Providers  *SettingsProviders
}

func BindEngine(in EngineInputs) (out docpreview.Engine, err error) {
	eng := engine.New(in.HTTPClient, in.Settings.ExternalServiceURL, in.Settings.ExternalServiceToken, in.Providers.load)
	eng.SetDefaultCJKFontPath(in.Settings.CJKFontPath)
	return eng, nil
}
