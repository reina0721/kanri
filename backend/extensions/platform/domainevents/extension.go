// Package domainevents provides the in-process cross-domain event bus
// ("domainevents.dispatcher@1") backed by passive listener contributions
// ("domainevents.listeners@1").
package domainevents

import (
	"log/slog"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	contract "github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/extensions/platform/domainevents/internal/bus"
)

// Listeners collects passive domain event listener contributions during assembly.
type Listeners = bus.Listeners

// NewListeners creates a new listener collector for slot "domainevents.listeners@1".
func NewListeners() *Listeners {
	return bus.NewListeners()
}

// ListenerID returns the canonical contribution identity for a listener.
func ListenerID(item contract.Listener) string {
	return item.ID
}

type Inputs struct {
	Listeners *Listeners
	Clock     clock.Source
	Logger    *slog.Logger
}

func BindBus(in Inputs) (dispatcher contract.Dispatcher, err error) {
	return bus.New(bus.Options{
		Listeners: in.Listeners,
		Clock:     in.Clock,
		Logger:    in.Logger,
	}), nil
}
