// Package pushdelivery implements vendor-neutral Web Push (VAPID) and mobile
// push gateway delivery with SSRF-protected outbound HTTP transport.
package pushdelivery

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/push"
	"github.com/reina0721/kanri/backend/extensions/integrations/pushdelivery/internal/sender"
)

type Settings = push.RuntimeSettings

func LoadSettings(_ context.Context, s configport.Section) (Settings, error) {
	out := Settings{}
	if v, ok := s.Lookup("PUSH_VAPID_PUBLIC_KEY"); ok {
		out.VAPIDPublicKey = strings.TrimSpace(v)
	}
	if v, ok := s.Lookup("PUSH_VAPID_PRIVATE_KEY"); ok {
		out.VAPIDPrivateKey = strings.TrimSpace(v)
	}
	if v, ok := s.Lookup("PUSH_VAPID_SUBJECT"); ok {
		out.VAPIDSubject = strings.TrimSpace(v)
	}
	if v, ok := s.Lookup("PUSH_MOBILE_GATEWAY_URL"); ok {
		out.MobileGatewayURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	if v, ok := s.Lookup("PUSH_MOBILE_GATEWAY_TOKEN"); ok {
		out.MobileGatewayToken = strings.TrimSpace(v)
	}
	return out, nil
}

type SettingsProviders struct {
	mu        sync.Mutex
	providers map[string]push.SettingsProvider
}

func NewSettingsProviders() *SettingsProviders {
	return &SettingsProviders{providers: make(map[string]push.SettingsProvider)}
}

func (*SettingsProviders) ProviderID(p push.SettingsProvider) string { return p.ID }

func (sp *SettingsProviders) AddSettingsProvider(p push.SettingsProvider) error {
	id := strings.TrimSpace(p.ID)
	if id == "" || p.Load == nil {
		return errors.New("invalid push settings provider")
	}
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if _, dup := sp.providers[id]; dup {
		return errors.New("duplicate push settings provider: " + id)
	}
	sp.providers[id] = p
	return nil
}

func (sp *SettingsProviders) load(ctx context.Context) (push.RuntimeSettings, bool) {
	if sp == nil {
		return push.RuntimeSettings{}, false
	}
	sp.mu.Lock()
	keys := slices.Sorted(maps.Keys(sp.providers))
	list := make([]push.SettingsProvider, 0, len(keys))
	for _, k := range keys {
		list = append(list, sp.providers[k])
	}
	sp.mu.Unlock()
	for _, p := range list {
		if cfg, ok, err := p.Load(ctx); err == nil && ok {
			return cfg, true
		}
	}
	return push.RuntimeSettings{}, false
}

type DeliveryInputs struct {
	Settings   Settings
	HTTPClient sender.SafeHTTPClient
	Providers  *SettingsProviders
}

func BindDelivery(in DeliveryInputs) (out push.Delivery, err error) {
	return sender.New(in.Settings, in.HTTPClient, in.Providers.load), nil
}
