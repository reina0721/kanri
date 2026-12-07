package store

import (
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

const (
	OwnerID                 = "domains.pats"
	colPersonalAccessTokens = "personal-access-tokens"
)

// Schemas declares all collections and indexes owned by domains.pats.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colPersonalAccessTokens,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "tokenId_unique",
					Keys:   []datastore.IndexKey{{Field: "tokenId"}},
					Unique: true,
				},
				{
					Name:   "tokenHash_unique",
					Keys:   []datastore.IndexKey{{Field: "tokenHash"}},
					Unique: true,
				},
				{
					Name: "account_revoked_created",
					Keys: []datastore.IndexKey{
						{Field: "accountId"},
						{Field: "revokedAt"},
						{Field: "createdAt", Desc: true},
					},
				},
				{
					Name: "expiresAt_idx",
					Keys: []datastore.IndexKey{{Field: "expiresAt"}},
				},
			},
		},
	}
}
