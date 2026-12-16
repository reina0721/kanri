package store

import (
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

// Schemas declares all collections and indexes owned by domains.rbac.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: rbacPaths,
			Indexes: []datastore.IndexSpec{
				{Name: "apiPath_unique", Keys: []datastore.IndexKey{{Field: "apiPath"}}, Unique: true},
				{Name: "apiPathUuid_unique", Keys: []datastore.IndexKey{{Field: "apiPathUuid"}}, Unique: true},
			},
		},
		{
			Collection: rbacRoles,
			Indexes: []datastore.IndexSpec{
				{Name: "roleName_unique", Keys: []datastore.IndexKey{{Field: "roleName"}}, Unique: true},
				{Name: "roleUuid_unique", Keys: []datastore.IndexKey{{Field: "roleUuid"}}, Unique: true},
				{Name: "apiPathPermissions_multikey", Keys: []datastore.IndexKey{{Field: "apiPathPermissions"}}, Multikey: true},
			},
		},
		{
			Collection: rbacAssignments,
			Indexes: []datastore.IndexSpec{
				{Name: "account_role_unique", Keys: []datastore.IndexKey{{Field: "accountId"}, {Field: "roleUuid"}}, Unique: true},
				{Name: "accountId_idx", Keys: []datastore.IndexKey{{Field: "accountId"}}},
				{Name: "roleUuid_idx", Keys: []datastore.IndexKey{{Field: "roleUuid"}}},
				{Name: "assignments_expiresAt_idx", Keys: []datastore.IndexKey{{Field: "expiresAt"}}},
			},
		},
		{
			Collection: rbacTeamBindings,
			Indexes: []datastore.IndexSpec{
				{Name: "bindingId_unique", Keys: []datastore.IndexKey{{Field: "bindingId"}}, Unique: true},
				{Name: "team_role_scope_unique", Keys: []datastore.IndexKey{{Field: "teamId"}, {Field: "roleUuid"}, {Field: "scopeTeamId"}}, Unique: true},
				{Name: "teamId_idx", Keys: []datastore.IndexKey{{Field: "teamId"}}},
				{Name: "binding_roleUuid_idx", Keys: []datastore.IndexKey{{Field: "roleUuid"}}},
				{Name: "binding_expiresAt_idx", Keys: []datastore.IndexKey{{Field: "expiresAt"}}},
			},
		},
	}
}
