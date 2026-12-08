package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const SuperAdminRoleName = "super_admin"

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

func builtinPermissions() []PermissionSpec {
	return []PermissionSpec{
		{Code: "admin.users.read", Category: "identity", Description: "View employee accounts and audit records"},
		{Code: "admin.users.create", Category: "identity", Description: "Provision new employee accounts"},
		{Code: "admin.users.write", Category: "identity", Description: "Create, restrict, unlock, and manage employee accounts"},
		{Code: "admin.accounts.moderate", Category: "identity", Description: "Mute, ban, restore, unlock, and sign out employee sessions"},
		{Code: "admin.invitations.read", Category: "identity", Description: "List and inspect invitation codes"},
		{Code: "admin.invitations.write", Category: "identity", Description: "Create and revoke invitation codes"},
		{Code: "admin.rbac.read", Category: "identity", Description: "View RBAC roles, permissions, and assignments"},
		{Code: "admin.rbac.write", Category: "identity", Description: "Manage RBAC roles, permissions, and assignments"},
		{Code: "admin.rbac.permissions.read", Category: "identity", Description: "List logical RBAC permission codes"},
		{Code: "admin.rbac.permissions.write", Category: "identity", Description: "Create and delete logical RBAC permission codes"},
		{Code: "admin.rbac.roles.read", Category: "identity", Description: "List RBAC roles"},
		{Code: "admin.rbac.roles.write", Category: "identity", Description: "Create, update, delete RBAC roles and role permissions"},
		{Code: "admin.rbac.users.read", Category: "identity", Description: "View roles assigned to employee accounts"},
		{Code: "admin.rbac.users.write", Category: "identity", Description: "Assign or revoke RBAC roles on employee accounts"},
		{Code: "admin.teams.read", Category: "org", Description: "View departments and team trees"},
		{Code: "admin.teams.write", Category: "org", Description: "Create, update, and delete departments and members"},
		{Code: "admin.spaces.read", Category: "library", Description: "Inspect spaces and cross-space ACL audit views"},
		{Code: "admin.spaces.write", Category: "library", Description: "Manage spaces and revoke employee ACL rules"},
		{Code: "admin.spaces.override-acl", Category: "library", Description: "Platform administrator ACL bypass for interactive sessions"},
		{Code: "admin.acl.presets.write", Category: "access", Description: "Create, update, and delete ACL permission presets"},
		{Code: "admin.dlp.read", Category: "security", Description: "View data loss prevention status and policies"},
		{Code: "admin.dlp.write", Category: "security", Description: "Manage data loss prevention policies"},
		{Code: "admin.sync.clients.read", Category: "sync", Description: "View registered desktop and mobile sync devices"},
		{Code: "admin.sync.clients.write", Category: "sync", Description: "Revoke or remotely wipe sync devices"},
		{Code: "admin.search.read", Category: "search", Description: "View full-text search index health and statistics"},
		{Code: "admin.search.write", Category: "search", Description: "Trigger full-text search reindexing"},
		{Code: "admin.webhooks.read", Category: "integrations", Description: "View webhook subscriptions and delivery logs"},
		{Code: "admin.webhooks.write", Category: "integrations", Description: "Manage webhook subscriptions, secrets, and redeliveries"},
		{Code: "admin.storage.read", Category: "storage", Description: "Inspect multi-store topology, drivers, and storage usage"},
		{Code: "admin.storage.write", Category: "storage", Description: "Probe, register, hot-switch stores, and reconcile storage usage"},
		{Code: "admin.runtimeconfig.read", Category: "system", Description: "Inspect dynamic runtime configuration and schemas"},
		{Code: "admin.runtimeconfig.write", Category: "system", Description: "Update runtime configuration, rollback revisions, and test mail delivery"},
		{Code: "admin.featureflags.read", Category: "system", Description: "Inspect runtime feature flags"},
		{Code: "admin.featureflags.write", Category: "system", Description: "Manage feature flags and kill-switches"},
		{Code: "admin.audit.read", Category: "system", Description: "Query and export compliance audit logs"},
		{Code: "admin.secrets.read", Category: "system", Description: "Inspect runtime secret provider status"},
		{Code: "admin.system_update.read", Category: "system", Description: "Inspect system update feeds and operation history"},
		{Code: "admin.system_update.manage", Category: "system", Description: "Configure update feeds and execute upgrades or rollbacks"},
		{Code: "admin.jobs.read", Category: "system", Description: "Inspect background job schedules and execution history"},
		{Code: "admin.jobs.write", Category: "system", Description: "Manually trigger background maintenance jobs"},
		{Code: "admin.cluster.read", Category: "system", Description: "Inspect cluster nodes and subsystem health checks"},
		{Code: "admin.maintenance.read", Category: "system", Description: "Run read-only data maintenance inspections and view diagnostic reports"},
		{Code: "admin.maintenance.write", Category: "system", Description: "Execute data maintenance repairs and retention purges"},
	}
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

func deterministicPermissionID(code string) string {
	sum := sha256.Sum256([]byte("kanri.rbac.perm:" + code))
	hx := hex.EncodeToString(sum[:16])
	return hx[0:8] + "-" + hx[8:12] + "-7" + hx[13:16] + "-8" + hx[17:20] + "-" + hx[20:32]
}

func ensureBootstrapPermissions(ctx context.Context, ds datastore.Store, registry *PermissionRegistry) error {
	all := builtinPermissions()
	seen := make(map[string]struct{}, len(all))
	for _, p := range all {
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
			PermissionID: deterministicPermissionID(spec.Code),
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
