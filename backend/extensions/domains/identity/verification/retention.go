package verification

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	settings "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal"
	storage "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
)

type RetentionSettings struct {
	general, factor time.Duration
	invalid         error
}

func LoadRetention(ctx context.Context, section config.Section) (RetentionSettings, error) {
	general, factor, invalid := settings.RetentionTTLs(ctx, section)
	if field, ok := invalid.(*config.FieldError); ok {
		invalid = config.InvalidField(section, field.Field)
	}
	return RetentionSettings{general: general, factor: factor, invalid: invalid}, ctx.Err()
}

type RetentionInputs struct {
	Router   datastore.Router
	Reports  port.RetentionSink
	Settings RetentionSettings
}

func RegisterRetention(in RetentionInputs) error {
	if in.Router == nil {
		return errors.New("domains.verification.retention requires datastore router")
	}
	return in.Reports.AddReport(storage.Retention(in.Router.For(store.OwnerID), in.Settings.general, in.Settings.factor, in.Settings.invalid))
}
