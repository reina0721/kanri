package store

import (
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
			ColUserDailyActivity,
			ColSecurityDailyMetrics,
		},
		TxPartners: []string{
			"domains.profiles",
			"domains.invitations",
			"domains.verification",
		},
		Order: 20,
	}.WithSchemas(Schemas(), nil)
}
