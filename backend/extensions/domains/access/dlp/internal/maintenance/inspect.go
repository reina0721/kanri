package maintenance

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/store"
)

func Inspection(handle datastore.Handle) port.Inspection {
	return port.Inspection{
		ID:      "dlp",
		Version: 1,
		Inspect: func(ctx context.Context) ([]port.Finding, error) {
			return port.InspectSchemas(ctx, handle, "dlp", store.Schemas())
		},
	}
}
