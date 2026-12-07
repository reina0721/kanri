package verification

import (
	"context"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	settings "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal"
	storage "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"time"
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
	Connection dbconn.Connection
	Reports    port.RetentionSink
	Settings   RetentionSettings
}

func RegisterRetention(in RetentionInputs) error {
	return in.Reports.AddReport(storage.Retention(in.Connection, in.Settings.general, in.Settings.factor, in.Settings.invalid))
}
