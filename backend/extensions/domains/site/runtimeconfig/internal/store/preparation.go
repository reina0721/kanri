// Package store implements engine-agnostic persistence, schema declarations, L1 caching,
// cross-node invalidation, and deterministic feature-flag evaluation for domains.runtimeconfig.
package store

import (
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const (
	OwnerID                    = "domains.runtimeconfig"
	SettingsCollection         = "runtime-settings"
	SettingRevisionsCollection = "runtime-setting-revisions"
	FlagsCollection            = "feature-flags"
	FlagRevisionsCollection    = "feature-flag-revisions"
)

// Schemas declares all collections and indexes owned by domains.runtimeconfig.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: SettingsCollection,
			Indexes: []datastore.IndexSpec{
				{Name: "namespace_unique", Keys: []datastore.IndexKey{{Field: "namespace"}}, Unique: true},
			},
		},
		{
			Collection: SettingRevisionsCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "runtime_setting_revisions_ns_version_unique",
					Keys:   []datastore.IndexKey{{Field: "namespace"}, {Field: "version", Desc: true}},
					Unique: true,
				},
			},
		},
		{
			Collection: FlagsCollection,
			Indexes: []datastore.IndexSpec{
				{Name: "key_unique", Keys: []datastore.IndexKey{{Field: "key"}}, Unique: true},
			},
		},
		{
			Collection: FlagRevisionsCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "feature_flag_revisions_key_version_unique",
					Keys:   []datastore.IndexKey{{Field: "key"}, {Field: "version", Desc: true}},
					Unique: true,
				},
			},
		},
	}
}

// Descriptor registers domains.runtimeconfig on the dedicated Control-Plane config role.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "control",
		DefaultRole: storage.RoleConfig,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{
			SettingsCollection,
			SettingRevisionsCollection,
			FlagsCollection,
			FlagRevisionsCollection,
		},
		Order: 165,
	}.WithSchemas(Schemas(), nil)
}
