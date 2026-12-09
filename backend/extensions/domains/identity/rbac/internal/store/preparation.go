package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/builtin"
)

const SuperAdminRoleName = builtin.SuperAdminName

// PermissionSpec is an unnamed struct alias accepted via passive slot "rbac.permissions@1"
// so domain leaves can register admin permission codes idempotently without cross-leaf imports.
type PermissionSpec = struct {
	Code        string
	Category    string
	Description string
}

// PermissionRegistry collects assembly-time permission specs for bootstrap seeding.
type PermissionRegistry struct {
	mu    sync.RWMutex
	seen  map[string]struct{}
	items []PermissionSpec
}

func NewPermissionRegistry() *PermissionRegistry {
	return &PermissionRegistry{seen: make(map[string]struct{})}
}

func (*PermissionRegistry) PermissionSpecCode(spec PermissionSpec) string {
	return spec.Code
}

func (r *PermissionRegistry) AddPermission(spec PermissionSpec) error {
	code := strings.TrimSpace(spec.Code)
	if code == "" {
		return errors.New("rbac permission code is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.seen[code]; exists {
		return nil
	}
	r.seen[code] = struct{}{}
	cat := strings.TrimSpace(spec.Category)
	if cat == "" {
		cat = "general"
	}
	r.items = append(r.items, PermissionSpec{
		Code:        code,
		Category:    cat,
		Description: strings.TrimSpace(spec.Description),
	})
	return nil
}

func (r *PermissionRegistry) Snapshot() []PermissionSpec {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.items)
}

// Descriptor returns the storage.descriptors@1 declaration for domains.rbac.
func Descriptor() storage.DomainDescriptor {
	return DescriptorWithPermissions(nil)
}

// DescriptorWithPermissions builds the storage descriptor seeding built-in plus contributed permissions.
func DescriptorWithPermissions(registry *PermissionRegistry) storage.DomainDescriptor {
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
			if err := ensureBootstrapRoles(ctx, ds); err != nil {
				return err
			}
			return ensureBootstrapPermissions(ctx, ds, registry)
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

func ensureBootstrapPermissions(ctx context.Context, ds datastore.Store, registry *PermissionRegistry) error {
	builtins := builtin.Permissions()
	all := make([]PermissionSpec, 0, len(builtins))
	seen := make(map[string]struct{}, len(builtins))
	for _, p := range builtins {
		all = append(all, PermissionSpec{Code: p.Code, Category: p.Category})
		seen[p.Code] = struct{}{}
	}
	for _, extra := range registry.Snapshot() {
		if _, dup := seen[extra.Code]; !dup {
			seen[extra.Code] = struct{}{}
			all = append(all, extra)
		}
	}
	col := ds.Collection(rbacPaths)
	now := time.Now().UTC().UnixMilli()
	for _, spec := range all {
		found, err := col.FindOne(ctx, datastore.Eq("apiPath", spec.Code), nil, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if found {
			continue
		}
		doc := permissionDoc{
			PermissionID: builtin.PermissionID(spec.Code),
			Code:         spec.Code,
			Category:     spec.Category,
			Color:        "#6366f1",
			Description:  spec.Description,
			Created:      now,
			Edited:       now,
		}
		if err := col.Insert(ctx, doc); err != nil && !errors.Is(err, datastore.ErrDuplicateKey) {
			return err
		}
	}
	return nil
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
		RoleID:      builtin.SuperAdminID,
		Name:        SuperAdminRoleName,
		Category:    "system",
		Color:       "#4f46e5",
		Permissions: []string{"*"},
		Created:     now,
		Edited:      now,
	}
	if err := col.Insert(ctx, doc); err != nil && !errors.Is(err, datastore.ErrDuplicateKey) {
		return err
	}
	return nil
}
