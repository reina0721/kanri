package store

import (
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
	}.WithSchemas(Schemas(), nil)
}
