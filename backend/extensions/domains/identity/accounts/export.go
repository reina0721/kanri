package accounts

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/export"
)

type ExportInputs struct {
	Credentials api.CredentialStore
	Clock       clock.Source
	Sources     content.ExportSink
}

func RegisterExport(in ExportInputs) error {
	if in.Credentials == nil || in.Sources == nil {
		return errors.New("domains.accounts.export requires credentials store and export source sink")
	}
	return in.Sources.AddExportSource(content.ExportSource{
		ID:       "accounts",
		Filename: "accounts" + ".json",
		Export: func(ctx context.Context, accountID string) ([]byte, error) {
			return export.ExportAccountData(ctx, in.Credentials, accountID, clock.Now(in.Clock).UnixMilli())
		},
	})
}
