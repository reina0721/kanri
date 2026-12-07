package store

import (
	"slices"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/api"
)

type patDoc struct {
	TokenID     string   `bson:"tokenId"`
	AccountID   string   `bson:"accountId"`
	UID         int64    `bson:"uid"`
	Name        string   `bson:"name"`
	TokenPrefix string   `bson:"tokenPrefix"`
	TokenHash   string   `bson:"tokenHash"`
	Scopes      []string `bson:"scopes"`
	ExpiresAt   int64    `bson:"expiresAt"`
	LastUsedAt  *int64   `bson:"lastUsedAt,omitempty"`
	CreatedAt   int64    `bson:"createdAt"`
	RevokedAt   *int64   `bson:"revokedAt,omitempty"`
}

func (d patDoc) toAPI() api.TokenRecord {
	var lastUsed, revoked *int64
	if d.LastUsedAt != nil {
		v := *d.LastUsedAt
		lastUsed = &v
	}
	if d.RevokedAt != nil {
		v := *d.RevokedAt
		revoked = &v
	}
	return api.TokenRecord{
		TokenID:     d.TokenID,
		AccountID:   d.AccountID,
		UID:         d.UID,
		Name:        d.Name,
		TokenPrefix: d.TokenPrefix,
		TokenHash:   d.TokenHash,
		Scopes:      slices.Clone(d.Scopes),
		ExpiresAt:   d.ExpiresAt,
		LastUsedAt:  lastUsed,
		CreatedAt:   d.CreatedAt,
		RevokedAt:   revoked,
	}
}
