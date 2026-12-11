// Package domainevents provides the cross-domain event bus and transactional outbox
// ("domainevents.dispatcher@1") backed by passive listener contributions
// ("domainevents.listeners@1") and passive outbox settings ("domainevents.settings-provider@1").
package domainevents

import (
	"errors"
	"log/slog"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	contract "github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/platform/domainevents/internal/bus"
)

// Listeners collects passive domain event listener contributions during assembly.
type Listeners = bus.Listeners

// SettingsProviders collects passive outbox settings provider contributions during assembly.
type SettingsProviders = bus.SettingsProviders

// NewListeners creates a new listener collector for slot "domainevents.listeners@1".
func NewListeners() *Listeners {
	return bus.NewListeners()
}

// ListenerID returns the canonical contribution identity for a listener.
func ListenerID(item contract.Listener) string {
	return item.ID
}

// NewSettingsProviders creates a collector for slot "domainevents.settings-provider@1".
func NewSettingsProviders() *SettingsProviders {
	return bus.NewSettingsProviders()
}

// ProviderID returns the canonical contribution identity for a settings provider.
func ProviderID(item contract.SettingsProvider) string {
	return item.ID
}

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("platform.domainevents.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(bus.Descriptor())
}

type Inputs struct {
	Listeners *Listeners
	Router    datastore.Router
	Broker    realtime.Broker
	Observer  telemetry.Observer
	Clock     clock.Source
	Logger    *slog.Logger
	Units     spi.UnitSink
}

func BindBus(in Inputs) (dispatcher contract.Dispatcher, err error) {
	var handle datastore.Handle
	if in.Router != nil {
		handle = in.Router.For(bus.OwnerID)
	}
	b := bus.New(bus.Options{
		Listeners: in.Listeners,
		Handle:    handle,
		Broker:    in.Broker,
		Observer:  in.Observer,
		Clock:     in.Clock,
		Logger:    in.Logger,
	})
	if in.Units != nil && handle != nil {
		if err := in.Units.Add(b.Unit("platform.domainevents.bus")); err != nil {
			return nil, err
		}
	}
	return b, nil
}

type PolicyInputs struct {
	Dispatcher contract.Dispatcher
	Providers  *SettingsProviders
}

func RegisterPolicy(in PolicyInputs) error {
	b, ok := in.Dispatcher.(*bus.Bus)
	if !ok || b == nil {
		return errors.New("platform.domainevents.policy requires platform.domainevents bus dispatcher")
	}
	b.SetSettingsProviders(in.Providers)
	return nil
}
