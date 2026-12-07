package store

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

// Descriptor returns the storage.descriptors@1 declaration for domains.verification.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "identity",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{
			ColGeneralEmail,
			ColFactorEmail,
			ColTOTP,
			ColMagicLink,
			ColDeliveryStatements,
		},
		TxPartners: []string{AccountsOwnerID},
		Order:      30,
		Prepare: func(ctx context.Context, ds datastore.Store) error {
			for _, spec := range Schemas() {
				if err := ds.EnsureSchema(ctx, spec); err != nil {
					return err
				}
			}
			return nil
		},
		Inspect: func(ctx context.Context, ds datastore.Store) ([]datastore.SchemaReport, error) {
			out := make([]datastore.SchemaReport, 0, len(Schemas()))
			for _, spec := range Schemas() {
				rep, err := ds.InspectSchema(ctx, spec)
				if err != nil {
					return nil, err
				}
				out = append(out, rep)
			}
			return out, nil
		},
	}
}
