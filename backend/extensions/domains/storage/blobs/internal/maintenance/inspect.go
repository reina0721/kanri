package maintenance

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/store"
)

func Inspection(handle datastore.Handle) port.Inspection {
	return port.Inspection{
		ID:      "blobs",
		Version: 1,
		Inspect: func(ctx context.Context) ([]port.Finding, error) {
			return port.InspectSchemas(ctx, handle, "blobs", store.Schemas())
		},
	}
}
