// Package maintenance inspects indexes owned by domains/sync/desktop.
package maintenance

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/store"
)

func Inspection(handle datastore.Handle) port.Inspection {
	return port.Inspection{
		ID:      "sync",
		Version: 1,
		Inspect: func(ctx context.Context) ([]port.Finding, error) {
			return port.InspectSchemas(ctx, handle, "sync", store.Schemas())
		},
	}
}
