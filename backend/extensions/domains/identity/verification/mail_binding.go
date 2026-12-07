package verification

import (
	"context"
	"errors"
	"log/slog"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type MailInputs struct {
	Units     spi.UnitSink
	Runtime   *Runtime
	Templates *Templates
	Mailer    api.Delivery
	Logger    *slog.Logger
	Storage   api.DeliveryStorage
}

func BindMailSender(in MailInputs) (result *Sender, err error) {
	if in.Storage == nil {
		return nil, errors.New("verification delivery storage unavailable")
	}
	return bindMail(in.Units, in.Runtime, in.Templates, in.Mailer, nil, in.Storage)
}

func BindMail(out spi.UnitSink, p *Runtime, t *Templates, m api.Mailer, _ *slog.Logger) (*Sender, error) {
	return bindMail(out, p, t, legacyDelivery(m, false), nil, nil)
}

func bindMail(out spi.UnitSink, p *Runtime, t *Templates, m api.Delivery, challenges api.EmailRepository, delivery api.DeliveryStorage) (*Sender, error) {
	sender := newSender(p, t, m)
	if challenges != nil {
		sender.sender.Challenges = challenges
	}
	sender.sender.Deliveries = delivery
	unit := host.Unit{ID: "domains.verification.mail"}
	unit.Init = func(ctx context.Context, _ host.ResourceScope, _ host.TaskScope) error {
		if delivery != nil {
			return delivery.Prepare(ctx)
		}
		return nil
	}
	if err := out.Add(unit); err != nil {
		return nil, err
	}
	return sender, nil
}
