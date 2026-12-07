// Package maintenance contains this owner's native read-only maintenance plans.
package maintenance

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
)

func Inspection(handle datastore.Handle) port.Inspection {
	return port.Inspection{
		ID:      "verification",
		Version: 1,
		Inspect: func(ctx context.Context) ([]port.Finding, error) {
			return port.InspectSchemas(ctx, handle, "verification", store.Schemas())
		},
	}
}
