package maildelivery

import (
	"context"
	"errors"
	"strings"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	settings "github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal"
	"github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal/delivery"
)

type Settings = settings.Settings

func Load(ctx context.Context, s configport.Section) (Settings, error) {
	return settings.Load(ctx, s)
}

type Message = struct{ Recipient, Subject, Text, HTML string }

// Receipt is the observed result of this one attempt. An interrupted confirmation can be unknown.
type Receipt = struct{ Stage string }

// DynamicSettings is an unnamed struct alias accepted via passive slot "mail.settings-provider@1"
// so higher-quadrant configuration domains supply hot-reloaded mail transport settings without
// violating quadrant ordering or introducing cross-leaf imports.
type DynamicSettings = struct {
	Enabled        bool
	Host           string
	Port           int
	TLSMode        string
	Username       string
	Password       string
	FromAddress    string
	FromName       string
	TimeoutSeconds int
}

// SettingsProvider supplies hot-reloaded mail transport settings.
type SettingsProvider = struct {
	ID   string
	Load func(ctx context.Context) (DynamicSettings, bool, error)
}

// SettingsProviders collects an optional dynamic settings provider at assembly time.
type SettingsProviders struct {
	provider *SettingsProvider
}

func NewSettingsProviders() *SettingsProviders {
	return &SettingsProviders{}
}

func (*SettingsProviders) SettingsProviderID(item SettingsProvider) string {
	return item.ID
}

func (p *SettingsProviders) AddSettingsProvider(item SettingsProvider) error {
	if strings.TrimSpace(item.ID) == "" || item.Load == nil {
		return errors.New("mail settings provider requires non-empty id and loader")
	}
	if p.provider != nil {
		return errors.New("duplicate mail settings provider")
	}
	cp := item
	p.provider = &cp
	return nil
}

type Delivery interface {
	Ready(context.Context) (bool, error)
	Deliver(context.Context, Message) (Receipt, error)
}

type Inputs struct {
	Settings        Settings
	Observer        telemetry.Observer
	Gates           dependency.Factory
	DynamicSettings *SettingsProviders
}

func BindChannels(in Inputs) (sender Delivery, err error) {
	gate, err := dependency.Open(in.Gates, dependency.Descriptor{Purpose: "mail.deliver"}, in.Settings.Budget)
	if err != nil {
		return nil, err
	}
	var resolver delivery.DynamicSettingsResolver
	if in.DynamicSettings != nil && in.DynamicSettings.provider != nil {
		loadFn := in.DynamicSettings.provider.Load
		resolver = func(ctx context.Context) (settings.DynamicOverlay, bool, error) {
			d, ok, err := loadFn(ctx)
			if err != nil || !ok {
				return settings.DynamicOverlay{}, ok, err
			}
			return settings.DynamicOverlay{
				Enabled:        d.Enabled,
				Host:           d.Host,
				Port:           d.Port,
				TLSMode:        d.TLSMode,
				Username:       d.Username,
				Password:       d.Password,
				FromAddress:    d.FromAddress,
				FromName:       d.FromName,
				TimeoutSeconds: d.TimeoutSeconds,
			}, true, nil
		}
	}
	mailer := delivery.NewGated(in.Settings, in.Observer, gate)
	mailer.SetDynamicResolver(resolver)
	return &senderView{transport: mailer}, nil
}

type senderView struct{ transport *delivery.Mailer }

func (s *senderView) Ready(ctx context.Context) (bool, error) {
	return s.transport.Ready(ctx)
}

func (s *senderView) Deliver(ctx context.Context, m Message) (Receipt, error) {
	stage, err := s.transport.SubmitMultipart(ctx, m.Recipient, m.Subject, m.Text, m.HTML)
	return Receipt{Stage: stage}, err
}
