package store

import (
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const (
	OwnerID              = "domains.systemupdate"
	ConfigCollection     = "system-update-config"
	OperationsCollection = "system-update-operations"
)

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: ConfigCollection,
			Indexes: []datastore.IndexSpec{
				{Name: "configKey_unique", Keys: []datastore.IndexKey{{Field: "configKey"}}, Unique: true},
			},
		},
		{
			Collection: OperationsCollection,
			Indexes: []datastore.IndexSpec{
				{Name: "operationId_unique", Keys: []datastore.IndexKey{{Field: "operationId"}}, Unique: true},
				{Name: "system_update_operations_timeline", Keys: []datastore.IndexKey{{Field: "createdAt", Desc: true}, {Field: "operationId", Desc: true}}},
			},
		},
	}
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "control",
		DefaultRole: storage.RoleConfig,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{ConfigCollection, OperationsCollection},
		Order:       160,
	}.WithSchemas(Schemas(), nil)
}
