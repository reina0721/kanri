package store

import (
	"context"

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
