package store

import (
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
	}.WithSchemas(Schemas(), nil)
}
