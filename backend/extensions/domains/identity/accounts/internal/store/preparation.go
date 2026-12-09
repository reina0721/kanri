package store

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

// Descriptor returns the storage.descriptors@1 declaration for domains.accounts.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "identity",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{
			ColUserAuths,
			ColUserSessions,
			ColFactorResetReceipts,
			ColSequenceValues,
			ColRegistrationPolicies,
			ColEntranceQuizBank,
			ColEntranceQuizPasses,
		},
		TxPartners: []string{
			"domains.profiles",
			"domains.invitations",
			"domains.verification",
		},
		Order: 20,
		Prepare: func(ctx context.Context, ds datastore.Store) error {
			return Ensure(ctx, ds)
		},
		Inspect: func(ctx context.Context, ds datastore.Store) ([]datastore.SchemaReport, error) {
			specs := Schemas()
			out := make([]datastore.SchemaReport, 0, len(specs))
			for _, spec := range specs {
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
