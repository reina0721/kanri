package store

import (
	"slices"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/api"
)

type patDoc struct {
	TokenID     string   `json:"tokenId"`
	AccountID   string   `json:"accountId"`
	UID         int64    `json:"uid"`
	Name        string   `json:"name"`
	TokenPrefix string   `json:"tokenPrefix"`
	TokenHash       string   `json:"tokenHash"`
	Scopes          []string `json:"scopes"`
	AllowedSpaceIDs []string `json:"allowedSpaceIds,omitempty"`
	ExpiresAt       int64    `json:"expiresAt"`
	LastUsedAt  *int64   `json:"lastUsedAt,omitempty"`
	CreatedAt   int64    `json:"createdAt"`
	RevokedAt   *int64   `json:"revokedAt,omitempty"`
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
		TokenHash:       d.TokenHash,
		Scopes:          slices.Clone(d.Scopes),
		AllowedSpaceIDs: slices.Clone(d.AllowedSpaceIDs),
		ExpiresAt:       d.ExpiresAt,
		LastUsedAt:  lastUsed,
		CreatedAt:   d.CreatedAt,
		RevokedAt:   revoked,
	}
}
