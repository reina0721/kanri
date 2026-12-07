package maildelivery

import (
	"context"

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
type Delivery interface {
	Deliver(context.Context, Message) (Receipt, error)
}
type Inputs struct {
	Settings Settings
	Observer telemetry.Observer
	Gates    dependency.Factory
}

func BindChannels(in Inputs) (sender Delivery, err error) {
	gate, err := dependency.Open(in.Gates, dependency.Descriptor{Purpose: "mail.deliver"}, in.Settings.Budget)
	if err != nil {
		return nil, err
	}
	return &senderView{transport: delivery.NewGated(in.Settings, in.Observer, gate)}, nil
}

type senderView struct{ transport *delivery.Mailer }

func (s *senderView) Deliver(ctx context.Context, m Message) (Receipt, error) {
	stage, err := s.transport.SubmitMultipart(ctx, m.Recipient, m.Subject, m.Text, m.HTML)
	return Receipt{Stage: stage}, err
}
