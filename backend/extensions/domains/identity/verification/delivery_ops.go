package verification

import (
	"context"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"os"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/deliveryops"
)

type DeliveryOpsSettings = deliveryops.Settings

func LoadDeliveryOps(ctx context.Context, section config.Section) (DeliveryOpsSettings, error) {
	return deliveryops.Load(ctx, section)
}

type DeliveryOpsInputs struct {
	Units      spi.UnitSink
	Settings   DeliveryOpsSettings
	Statements api.ReceiptReview
	Clock      clock.Source
}

func BindDeliveryOps(in DeliveryOpsInputs) error {
	if in.Statements == nil {
		return os.ErrInvalid
	}
	job, err := deliveryops.Job(in.Settings, in.Statements, in.Clock, os.Stdout)
	if err != nil {
		return err
	}
	return in.Units.Add(job)
}
