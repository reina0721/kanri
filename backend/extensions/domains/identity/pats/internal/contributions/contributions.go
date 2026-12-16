// Package contributions builds passive dataexport.sources@1 and accounts.cleanup@1
// hooks owned by domains.pats without exposing secret token hashes.
package contributions

import (
	"context"
	"encoding/json"

	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/api"
)

// NewExportSource builds the dataexport.sources@1 contributor for ID "pats".
// Only safe token metadata is exported; token hashes and raw secrets are never included.
func NewExportSource(st api.Store) content.ExportSource {
	return content.ExportSource{
		ID:       "pats",
		Filename: "pats-export.json",
		Export: func(ctx context.Context, accountID string) ([]byte, error) {
			if st == nil {
				return []byte(`{"tokens":[]}`), nil
			}
			records, err := st.ExportAccountData(ctx, accountID)
			if err != nil {
				return nil, err
			}
			items := make([]map[string]any, 0, len(records))
			for _, rec := range records {
				entry := map[string]any{
					"id":          rec.TokenID,
					"name":        rec.Name,
					"tokenPrefix": rec.TokenPrefix,
					"scopes":      rec.Scopes,
					"expiresAt":   rec.ExpiresAt,
					"createdAt":   rec.CreatedAt,
				}
				if rec.LastUsedAt != nil {
					entry["lastUsedAt"] = *rec.LastUsedAt
				}
				if rec.RevokedAt != nil {
					entry["revokedAt"] = *rec.RevokedAt
				}
				items = append(items, entry)
			}
			return json.MarshalIndent(map[string]any{"tokens": items}, "", "  ")
		},
	}
}

// NewCleanupHook builds the accounts.cleanup@1 contributor for ID "pats".
func NewCleanupHook(st api.Store, invalidator api.CacheInvalidator) content.CleanupHook {
	revokeAll := func(ctx context.Context, accountID string) error {
		if st == nil {
			return nil
		}
		hashes, err := st.CleanupAccountData(ctx, accountID)
		if err != nil {
			return err
		}
		if invalidator != nil {
			for _, h := range hashes {
				invalidator.InvalidateHash(h)
			}
		}
		return nil
	}
	inspect := func(ctx context.Context, accountID string) (content.AccountImpact, error) {
		if st == nil || accountID == "" {
			return content.AccountImpact{Domain: "pats", Counts: map[string]int64{"activePats": 0}}, nil
		}
		recs, err := st.ListByAccount(ctx, accountID)
		if err != nil {
			return content.AccountImpact{}, err
		}
		var active int64
		for _, rec := range recs {
			if rec.RevokedAt == nil {
				active++
			}
		}
		return content.AccountImpact{
			Domain: "pats",
			Counts: map[string]int64{"activePats": active},
		}, nil
	}
	return content.CleanupHook{
		ID:               "pats",
		OnSoftDelete:     revokeAll,
		AnonymizeAccount: revokeAll,
		PurgeAccount:     revokeAll,
		InspectImpact:    inspect,
	}
}
