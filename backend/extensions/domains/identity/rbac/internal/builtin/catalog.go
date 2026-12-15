// Package builtin identifies the permissions and role seeded by RBAC.
package builtin

import (
	"crypto/sha256"
	"encoding/hex"
)

const SuperAdminID = "00000000-0000-7000-8000-000000000001"
const SuperAdminName = "super_admin"
const SuperAdminDescription = "rbac.role_super_admin"

const DefaultUserRoleID = "00000000-0000-7000-8000-000000000002"
const DefaultUserRoleName = "user"
const DefaultUserRoleDescription = "rbac.role_user"

type Permission struct {
	Code           string
	Category       string
	DescriptionKey string
}

func Permissions() []Permission {
	return []Permission{
		{"admin.users.read", "identity", "rbac.perm_users_read"},
		{"admin.users.create", "identity", "rbac.perm_users_create"},
		{"admin.users.write", "identity", "rbac.perm_users_write"},
		{"admin.users.delete", "identity", "rbac.perm_users_delete"},
		{"admin.users.purge", "identity", "rbac.perm_users_purge"},
		{"admin.accounts.moderate", "identity", "rbac.perm_accounts_moderate"},
		{"admin.invitations.read", "identity", "rbac.perm_invitations_read"},
		{"admin.invitations.write", "identity", "rbac.perm_invitations_write"},
		{"admin.rbac.read", "identity", "rbac.perm_rbac_read"},
		{"admin.rbac.write", "identity", "rbac.perm_rbac_write"},
		{"admin.rbac.permissions.read", "identity", "rbac.perm_rbac_permissions_read"},
		{"admin.rbac.permissions.write", "identity", "rbac.perm_rbac_permissions_write"},
		{"admin.rbac.roles.read", "identity", "rbac.perm_rbac_roles_read"},
		{"admin.rbac.roles.write", "identity", "rbac.perm_rbac_roles_write"},
		{"admin.rbac.users.read", "identity", "rbac.perm_rbac_users_read"},
		{"admin.rbac.users.write", "identity", "rbac.perm_rbac_users_write"},
		{"admin.teams.read", "org", "rbac.perm_teams_read"},
		{"admin.teams.write", "org", "rbac.perm_teams_write"},
		{"admin.spaces.read", "library", "rbac.perm_spaces_read"},
		{"admin.spaces.write", "library", "rbac.perm_spaces_write"},
		{"admin.spaces.override-acl", "library", "rbac.perm_spaces_override_acl"},
		{"admin.acl.presets.write", "access", "rbac.perm_acl_presets_write"},
		{"admin.dlp.read", "security", "rbac.perm_dlp_read"},
		{"admin.dlp.write", "security", "rbac.perm_dlp_write"},
		{"admin.sync.clients.read", "sync", "rbac.perm_sync_clients_read"},
		{"admin.sync.clients.write", "sync", "rbac.perm_sync_clients_write"},
		{"admin.search.read", "search", "rbac.perm_search_read"},
		{"admin.search.write", "search", "rbac.perm_search_write"},
		{"admin.webhooks.read", "integrations", "rbac.perm_webhooks_read"},
		{"admin.webhooks.write", "integrations", "rbac.perm_webhooks_write"},
		{"admin.storage.read", "storage", "rbac.perm_storage_read"},
		{"admin.storage.write", "storage", "rbac.perm_storage_write"},
		{"admin.runtimeconfig.read", "system", "rbac.perm_runtimeconfig_read"},
		{"admin.runtimeconfig.write", "system", "rbac.perm_runtimeconfig_write"},
		{"admin.featureflags.read", "system", "rbac.perm_featureflags_read"},
		{"admin.featureflags.write", "system", "rbac.perm_featureflags_write"},
		{"admin.audit.read", "system", "rbac.perm_audit_read"},
		{"admin.audit.write", "system", "rbac.perm_audit_write"},
		{"admin.retention.read", "security", "rbac.perm_retention_read"},
		{"admin.retention.write", "security", "rbac.perm_retention_write"},
		{"admin.secrets.read", "system", "rbac.perm_secrets_read"},
		{"admin.secrets.write", "system", "rbac.perm_secrets_write"},
		{"admin.system_update.read", "system", "rbac.perm_system_update_read"},
		{"admin.system_update.manage", "system", "rbac.perm_system_update_manage"},
		{"admin.jobs.read", "system", "rbac.perm_jobs_read"},
		{"admin.jobs.write", "system", "rbac.perm_jobs_write"},
		{"admin.cluster.read", "system", "rbac.perm_cluster_read"},
		{"admin.maintenance.read", "system", "rbac.perm_maintenance_read"},
		{"admin.maintenance.write", "system", "rbac.perm_maintenance_write"},
	}
}

func PermissionID(code string) string {
	sum := sha256.Sum256([]byte("kanri.rbac.perm:" + code))
	hx := hex.EncodeToString(sum[:16])
	return hx[0:8] + "-" + hx[8:12] + "-7" + hx[13:16] + "-8" + hx[17:20] + "-" + hx[20:32]
}
