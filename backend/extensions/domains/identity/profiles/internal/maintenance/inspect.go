package maintenance

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/internal/store"
)

func Inspection(handle datastore.Handle) maintenance.Inspection {
	return maintenance.Inspection{
		ID:      "profiles",
		Version: 1,
		Inspect: func(ctx context.Context) ([]maintenance.Finding, error) {
			return maintenance.InspectSchemas(ctx, handle, "profiles", store.Schemas())
		},
	}
}
