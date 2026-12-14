// Package docconverter implements pure-Go document preview conversion, PDF watermarking,
// thumbnail generation, text extraction, and optional OCR integration with external fallback.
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
	AllowedInternalCIDRs []string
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
	if v, ok := s.Lookup("DOCCONVERTER_ALLOWED_INTERNAL_CIDRS"); ok {
		for _, part := range strings.FieldsFunc(v, func(r rune) bool {
			return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
		}) {
			if p := strings.TrimSpace(part); p != "" {
				out.AllowedInternalCIDRs = append(out.AllowedInternalCIDRs, p)
			}
		}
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

type OCRSettingsProviders struct {
	mu        sync.Mutex
	providers map[string]docpreview.OCRSettingsProvider
}

func NewOCRSettingsProviders() *OCRSettingsProviders {
	return &OCRSettingsProviders{providers: make(map[string]docpreview.OCRSettingsProvider)}
}

func (*OCRSettingsProviders) OCRSettingsProviderID(p docpreview.OCRSettingsProvider) string {
	return p.ID
}

func (sp *OCRSettingsProviders) AddOCRSettingsProvider(p docpreview.OCRSettingsProvider) error {
	id := strings.TrimSpace(p.ID)
	if id == "" || p.Load == nil {
		return errors.New("invalid docconverter ocr settings provider")
	}
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if _, dup := sp.providers[id]; dup {
		return errors.New("duplicate docconverter ocr settings provider: " + id)
	}
	sp.providers[id] = p
	return nil
}

func (sp *OCRSettingsProviders) load(ctx context.Context) docpreview.OCRRuntimeSettings {
	if sp == nil {
		return docpreview.OCRRuntimeSettings{}
	}
	sp.mu.Lock()
	keys := slices.Sorted(maps.Keys(sp.providers))
	list := make([]docpreview.OCRSettingsProvider, 0, len(keys))
	for _, k := range keys {
		list = append(list, sp.providers[k])
	}
	sp.mu.Unlock()
	for _, p := range list {
		if cfg, ok, err := p.Load(ctx); err == nil && ok {
			return cfg
		}
	}
	return docpreview.OCRRuntimeSettings{}
}

type OCRProviders struct {
	mu        sync.Mutex
	providers map[string]docpreview.OCRProvider
}

func NewOCRProviders() *OCRProviders {
	return &OCRProviders{providers: make(map[string]docpreview.OCRProvider)}
}

func (*OCRProviders) OCRProviderID(p docpreview.OCRProvider) string { return p.ID }

func (op *OCRProviders) AddOCRProvider(p docpreview.OCRProvider) error {
	id := strings.TrimSpace(p.ID)
	if id == "" || p.Engine == nil {
		return errors.New("invalid docconverter ocr provider")
	}
	op.mu.Lock()
	defer op.mu.Unlock()
	if _, dup := op.providers[id]; dup {
		return errors.New("duplicate docconverter ocr provider: " + id)
	}
	op.providers[id] = p
	return nil
}

func (op *OCRProviders) snapshot() []docpreview.OCRProvider {
	if op == nil {
		return nil
	}
	op.mu.Lock()
	defer op.mu.Unlock()
	keys := slices.Sorted(maps.Keys(op.providers))
	out := make([]docpreview.OCRProvider, 0, len(keys))
	for _, k := range keys {
		out = append(out, op.providers[k])
	}
	return out
}

type EngineInputs struct {
	Settings    Settings
	HTTPClient  engine.SafeHTTPClient
	Providers   *SettingsProviders
	OCRSettings *OCRSettingsProviders
	OCR         *OCRProviders
}

func BindEngine(in EngineInputs) (out docpreview.Engine, err error) {
	eng := engine.New(in.HTTPClient, in.Settings.ExternalServiceURL, in.Settings.ExternalServiceToken, in.Providers.load)
	eng.SetDefaultAllowedInternalCIDRs(in.Settings.AllowedInternalCIDRs)
	eng.SetDefaultCJKFontPath(in.Settings.CJKFontPath)
	eng.SetOCR(in.OCRSettings.load, in.OCR.snapshot())
	return eng, nil
}
