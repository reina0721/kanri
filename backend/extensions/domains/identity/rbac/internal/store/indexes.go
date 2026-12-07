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
			},
		},
	}
}
