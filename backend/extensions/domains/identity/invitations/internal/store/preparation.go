package store

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

// Schemas declares all collections and indexes owned by domains.invitations.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: invitations,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "invitationCode_unique",
					Keys:   []datastore.IndexKey{{Field: "invitationCode"}},
					Unique: true,
				},
				{
					Name: "invitations_creator_generated",
					Keys: []datastore.IndexKey{
						{Field: "creatorUid"},
						{Field: "generationDateTime", Desc: true},
					},
				},
			},
		},
	}
}

// Descriptor returns the storage.descriptors@1 declaration for domains.invitations.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "identity",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{invitations},
		TxPartners:  []string{accountsOwnerID},
		Order:       22,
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
