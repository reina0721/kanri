package store

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const SuperAdminRoleName = "super_admin"

// Descriptor returns the storage.descriptors@1 declaration for domains.rbac.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "identity",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{rbacPaths, rbacRoles, rbacAssignments},
		Order:       10,
		Prepare: func(ctx context.Context, ds datastore.Store) error {
			for _, spec := range Schemas() {
				if err := ds.EnsureSchema(ctx, spec); err != nil {
					return err
				}
			}
			return ensureBootstrapRoles(ctx, ds)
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

func ensureBootstrapRoles(ctx context.Context, ds datastore.Store) error {
	col := ds.Collection(rbacRoles)
	found, err := col.FindOne(ctx, datastore.Eq("roleName", SuperAdminRoleName), nil, datastore.WithOnePrimaryRead())
	if err != nil {
		return err
	}
	if found {
		return nil
	}
	now := time.Now().UTC().UnixMilli()
	doc := roleDoc{
		RoleID:      "00000000-0000-7000-8000-000000000001",
		Name:        SuperAdminRoleName,
		Category:    "system",
		Color:       "#4f46e5",
		Description: "Built-in platform administrator role with full console management permissions.",
		Permissions: []string{"*"},
		Created:     now,
		Edited:      now,
	}
	if err := col.Insert(ctx, doc); err != nil && !errors.Is(err, datastore.ErrDuplicateKey) {
		return err
	}
	return nil
}
