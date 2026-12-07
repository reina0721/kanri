package export

import (
	"context"
	"encoding/json"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

type exportedSession struct {
	SessionID  string `json:"sessionId"`
	UserAgent  string `json:"userAgent,omitempty"`
	MaskedIP   string `json:"maskedIp,omitempty"`
	GeoCountry string `json:"geoCountry,omitempty"`
	GeoRegion  string `json:"geoRegion,omitempty"`
	GeoCity    string `json:"geoCity,omitempty"`
	Trusted    bool   `json:"trusted"`
	TrustedAt  string `json:"trustedAt,omitempty"`
	CreatedAt  string `json:"createdAt"`
	LastSeenAt string `json:"lastSeenAt"`
	ExpiresAt  string `json:"expiresAt"`
}

type exportedAccount struct {
	AccountID      string            `json:"accountId"`
	UID            int64             `json:"uid"`
	Email          string            `json:"email"`
	Roles          []string          `json:"roles"`
	LifecycleState string            `json:"lifecycleState"`
	CreatedAt      string            `json:"createdAt"`
	ActiveSessions []exportedSession `json:"activeSessions"`
}

// ExportAccountData produces a non-secret JSON export of an account's identity summary
// and active session metadata. Never includes password hashes, raw tokens, token hashes,
// or IP hashes.
func ExportAccountData(ctx context.Context, creds api.CredentialStore, accountID string, nowMillis int64) ([]byte, error) {
	acct, err := creds.ByAccountID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	sessions, err := creds.ListActiveSessions(ctx, accountID, nowMillis)
	if err != nil {
		return nil, err
	}
	var uid int64
	if acct.UID != nil {
		uid = *acct.UID
	}
	roles := append([]string(nil), acct.Roles...)
	if roles == nil {
		roles = []string{}
	}
	sessOut := make([]exportedSession, 0, len(sessions))
	for _, s := range sessions {
		row := exportedSession{
			SessionID:  s.SessionID,
			UserAgent:  s.UserAgent,
			MaskedIP:   s.MaskedIP,
			GeoCountry: s.GeoCountry,
			GeoRegion:  s.GeoRegion,
			GeoCity:    s.GeoCity,
			Trusted:    s.Trusted,
			CreatedAt:  time.UnixMilli(s.CreatedAt).UTC().Format(time.RFC3339),
			LastSeenAt: time.UnixMilli(s.LastSeenAt).UTC().Format(time.RFC3339),
			ExpiresAt:  time.UnixMilli(s.ExpiresAt).UTC().Format(time.RFC3339),
		}
		if s.TrustedAt != nil && *s.TrustedAt > 0 {
			row.TrustedAt = time.UnixMilli(*s.TrustedAt).UTC().Format(time.RFC3339)
		}
		sessOut = append(sessOut, row)
	}
	payload := exportedAccount{
		AccountID:      acct.UUID,
		UID:            uid,
		Email:          acct.Email,
		Roles:          roles,
		LifecycleState: acct.EffectiveLifecycleState(),
		CreatedAt:      time.UnixMilli(acct.Created).UTC().Format(time.RFC3339),
		ActiveSessions: sessOut,
	}
	return json.MarshalIndent(payload, "", "  ")
}
