package httpapi

import "github.com/reina0721/kanri/backend/extensions/domains/identity/pats/api"

type createTokenRequest struct {
	Name            string   `json:"name"`
	Scopes          []string `json:"scopes"`
	AllowedSpaceIDs []string `json:"allowedSpaceIds,omitempty"`
	ExpiresInDays   *int     `json:"expiresInDays,omitempty"`
	ExpiresAt       *int64   `json:"expiresAt,omitempty"`
}

type tokenItemDTO struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	TokenPrefix     string   `json:"tokenPrefix"`
	Scopes          []string `json:"scopes"`
	AllowedSpaceIDs []string `json:"allowedSpaceIds,omitempty"`
	ExpiresAt       int64    `json:"expiresAt"`
	LastUsedAt  *int64   `json:"lastUsedAt,omitempty"`
	CreatedAt   int64    `json:"createdAt"`
	RevokedAt   *int64   `json:"revokedAt,omitempty"`
	Status      string   `json:"status"`
}

type createTokenResponse struct {
	TokenItem tokenItemDTO `json:"item"`
	Token     string       `json:"token"`
}

type tokenListResponse struct {
	Items []tokenItemDTO `json:"items"`
}

type scopeItemDTO struct {
	Scope       string `json:"scope"`
	Description string `json:"description"`
}

type scopeListResponse struct {
	Scopes []scopeItemDTO `json:"scopes"`
}

func toTokenItemDTO(rec api.TokenRecord, nowMillis int64) tokenItemDTO {
	status := "active"
	if rec.RevokedAt != nil {
		status = "revoked"
	} else if rec.ExpiresAt > 0 && nowMillis >= rec.ExpiresAt {
		status = "expired"
	}
	scopes := rec.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	return tokenItemDTO{
		ID:          rec.TokenID,
		Name:        rec.Name,
		TokenPrefix:     rec.TokenPrefix,
		Scopes:          scopes,
		AllowedSpaceIDs: rec.AllowedSpaceIDs,
		ExpiresAt:       rec.ExpiresAt,
		LastUsedAt:  rec.LastUsedAt,
		CreatedAt:   rec.CreatedAt,
		RevokedAt:   rec.RevokedAt,
		Status:      status,
	}
}
