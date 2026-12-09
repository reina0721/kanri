package store

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
)

const (
	sessionCacheTTL        = 15 * time.Second
	lastSeenThrottleMillis = int64(5 * time.Minute / time.Millisecond)
)

type sessionDoc struct {
	SessionID         string    `ds:"sessionId"`
	AccountID         string    `ds:"accountId"`
	UID               int64     `ds:"uid"`
	TokenHash         string    `ds:"tokenHash"`
	UserAgent         string    `ds:"userAgent,omitempty"`
	MaskedIP          string    `ds:"maskedIp,omitempty"`
	IPHash            string    `ds:"ipHash,omitempty"`
	GeoCountry        string    `ds:"geoCountry,omitempty"`
	GeoRegion         string    `ds:"geoRegion,omitempty"`
	GeoCity           string    `ds:"geoCity,omitempty"`
	DeviceFingerprint string    `ds:"deviceFingerprint,omitempty"`
	Trusted           bool      `ds:"trusted,omitempty"`
	TrustedAt         *int64    `ds:"trustedAt,omitempty"`
	CreatedAt         int64     `ds:"createdAt"`
	LastSeenAt        int64     `ds:"lastSeenAt"`
	ExpiresAt         int64     `ds:"expiresAt"`
	ExpiresAtDate     time.Time `ds:"expiresAtDate,omitempty"`
	RevokedAt         *int64    `ds:"revokedAt,omitempty"`
}

type cachedSession struct {
	found     bool
	principal access.Principal
}

// CreateSession stores a hashed multi-device session row and returns its UUIDv7 sessionId.
func (s *Store) CreateSession(ctx context.Context, accountID string, uid int64, rawToken, userAgent string, now, expiresAt int64) (string, error) {
	return s.CreateSessionWithMeta(ctx, accountID, uid, rawToken, api.SessionMeta{UserAgent: userAgent}, now, expiresAt)
}

// CreateSessionWithMeta stores a hashed multi-device session row with masked IP, offline GeoIP,
// and device fingerprint metadata, returning its UUIDv7 sessionId.
func (s *Store) CreateSessionWithMeta(ctx context.Context, accountID string, uid int64, rawToken string, meta api.SessionMeta, now, expiresAt int64) (string, error) {
	col, err := s.col(ColUserSessions)
	if err != nil {
		return "", err
	}
	doc, err := newSessionDocument(accountID, uid, rawToken, meta, now, expiresAt)
	if err != nil {
		return "", err
	}
	if err := col.Insert(ctx, doc); err != nil {
		return "", err
	}
	return doc.SessionID, nil
}

func newSessionDocument(accountID string, uid int64, rawToken string, meta api.SessionMeta, now, expiresAt int64) (sessionDoc, error) {
	sessionID, err := identifier.NewAccountID()
	if err != nil {
		return sessionDoc{}, err
	}
	return sessionDoc{
		SessionID:         sessionID,
		AccountID:         accountID,
		UID:               uid,
		TokenHash:         credentials.HashSessionToken(rawToken),
		UserAgent:         meta.UserAgent,
		MaskedIP:          meta.MaskedIP,
		IPHash:            meta.IPHash,
		GeoCountry:        meta.GeoCountry,
		GeoRegion:         meta.GeoRegion,
		GeoCity:           meta.GeoCity,
		DeviceFingerprint: meta.DeviceFingerprint,
		CreatedAt:         now,
		LastSeenAt:        now,
		ExpiresAt:         expiresAt,
		ExpiresAtDate:     time.UnixMilli(expiresAt).UTC(),
	}, nil
}

// ResolveSession checks the current session on primary storage and caches its principal.
func (s *Store) ResolveSession(ctx context.Context, rawToken string) (access.Principal, bool, error) {
	return s.resolveSession(ctx, rawToken, s.sessionCache)
}

// ResolveSessionDirect also hydrates account restrictions from primary storage.
func (s *Store) ResolveSessionDirect(ctx context.Context, rawToken string) (access.Principal, bool, error) {
	return s.resolveSession(ctx, rawToken, nil)
}

func activeSession(where datastore.Filter, now int64) datastore.Filter {
	return datastore.And(where, datastore.Eq("revokedAt", nil), datastore.Gt("expiresAt", now))
}

func (s *Store) resolveSession(ctx context.Context, rawToken string, cache hotcache.Namespace) (access.Principal, bool, error) {
	if rawToken == "" {
		return access.Principal{}, false, nil
	}
	st, err := s.store()
	if err != nil {
		return access.Principal{}, false, err
	}
	tokenHash := credentials.HashSessionToken(rawToken)
	now := s.nowMillis()
	rows, err := datastore.FindAll[sessionDoc](ctx, st.Collection(ColUserSessions),
		activeSession(datastore.Eq("tokenHash", tokenHash), now),
		datastore.WithPrimaryRead(), datastore.WithLimit(1),
		datastore.WithProjection("sessionId", "accountId", "uid", "lastSeenAt", "expiresAt"))
	if err != nil || len(rows) == 0 {
		return access.Principal{}, false, err
	}
	doc := rows[0]
	if cache == nil {
		return s.loadPrincipal(ctx, st, doc, now)
	}
	snap, err := hotcache.GetOrLoadWithTTL(ctx, cache, tokenHash, func(loadCtx context.Context) (cachedSession, time.Duration, error) {
		p, found, err := s.loadPrincipal(loadCtx, st, doc, now)
		if err != nil || !found {
			return cachedSession{}, -1, err
		}
		ttl := min(sessionCacheTTL, time.Duration(doc.ExpiresAt-s.nowMillis())*time.Millisecond)
		if ttl <= 0 {
			return cachedSession{}, -1, nil
		}
		return cachedSession{found: true, principal: p}, ttl, nil
	})
	if err != nil || !snap.found || snap.principal.SessionID != doc.SessionID || snap.principal.AccountID != doc.AccountID || doc.ExpiresAt <= s.nowMillis() {
		return access.Principal{}, false, err
	}
	return snap.principal, true, nil
}

func (s *Store) loadPrincipal(ctx context.Context, st datastore.Store, doc sessionDoc, now int64) (access.Principal, bool, error) {
	// Hydrate current UID, restriction state (mutedUntil / bannedUntil), and lifecycle state from user-auths.
	type accountState struct {
		UID              *int64 `json:"uid"`
		RestrictionState string `json:"restrictionState"`
		MutedUntil       *int64 `json:"mutedUntil"`
		BannedUntil      *int64 `json:"bannedUntil"`
		LifecycleState   string `json:"lifecycleState"`
	}
	accounts, err := datastore.FindAll[accountState](ctx, st.Collection(ColUserAuths), datastore.Eq("UUID", doc.AccountID),
		datastore.WithPrimaryRead(), datastore.WithLimit(1),
		datastore.WithProjection("uid", "restrictionState", "mutedUntil", "bannedUntil", "lifecycleState"))
	if err != nil || len(accounts) == 0 {
		return access.Principal{}, false, err
	}
	acct := accounts[0]
	effectiveUID := doc.UID
	if acct.UID != nil && *acct.UID > 0 {
		effectiveUID = *acct.UID
	}

	var mutedUntil, bannedUntil *int64
	if acct.RestrictionState == "muted" || acct.MutedUntil != nil {
		if acct.MutedUntil != nil {
			v := *acct.MutedUntil
			mutedUntil = &v
		} else {
			zero := int64(0)
			mutedUntil = &zero
		}
	}
	if acct.RestrictionState == "banned" || acct.BannedUntil != nil {
		if acct.BannedUntil != nil {
			v := *acct.BannedUntil
			bannedUntil = &v
		} else {
			zero := int64(0)
			bannedUntil = &zero
		}
	}

	// Throttled best-effort lastSeenAt touch (at most once per 5 minutes per session).
	if now-doc.LastSeenAt >= lastSeenThrottleMillis {
		_, _ = st.Collection(ColUserSessions).UpdateOne(ctx,
			datastore.And(datastore.Eq("sessionId", doc.SessionID), datastore.Eq("revokedAt", nil)),
			datastore.NewUpdate().Set("lastSeenAt", now),
		) // best-effort activity timestamp does not affect authentication validity
	}

	return access.Principal{
		AccountID:      doc.AccountID,
		UID:            effectiveUID,
		SessionID:      doc.SessionID,
		MutedUntil:     mutedUntil,
		BannedUntil:    bannedUntil,
		LifecycleState: acct.LifecycleState,
	}, true, nil
}

// ListActiveSessions lists all non-revoked, non-expired sessions for accountID (newest first).
func (s *Store) ListActiveSessions(ctx context.Context, accountID string, now int64) ([]api.SessionInfo, error) {
	if accountID == "" {
		return []api.SessionInfo{}, nil
	}
	col, err := s.col(ColUserSessions)
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[sessionDoc](ctx, col,
		datastore.And(
			datastore.Eq("accountId", accountID),
			datastore.Eq("revokedAt", nil),
			datastore.Gt("expiresAt", now),
		),
		datastore.WithSort(datastore.Desc("lastSeenAt"), datastore.Desc("createdAt")),
		datastore.WithLimit(100),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.SessionInfo, 0, len(docs))
	for _, doc := range docs {
		out = append(out, api.SessionInfo{
			SessionID:         doc.SessionID,
			UserAgent:         doc.UserAgent,
			MaskedIP:          doc.MaskedIP,
			GeoCountry:        doc.GeoCountry,
			GeoRegion:         doc.GeoRegion,
			GeoCity:           doc.GeoCity,
			DeviceFingerprint: doc.DeviceFingerprint,
			Trusted:           doc.Trusted,
			TrustedAt:         doc.TrustedAt,
			CreatedAt:         doc.CreatedAt,
			LastSeenAt:        doc.LastSeenAt,
			ExpiresAt:         doc.ExpiresAt,
		})
	}
	return out, nil
}

// ListRecentSessionSignals returns prior login device and GeoIP signals for anomaly detection.
func (s *Store) ListRecentSessionSignals(ctx context.Context, accountID string, limit int) ([]api.SessionSignal, error) {
	if accountID == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	col, err := s.col(ColUserSessions)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[sessionDoc](ctx, col,
		datastore.Eq("accountId", accountID),
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithLimit(int64(limit)),
		datastore.WithProjection("deviceFingerprint", "geoCountry", "geoRegion", "trusted"),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.SessionSignal, 0, len(rows))
	for _, row := range rows {
		out = append(out, api.SessionSignal{
			DeviceFingerprint: row.DeviceFingerprint,
			GeoCountry:        row.GeoCountry,
			GeoRegion:         row.GeoRegion,
			Trusted:           row.Trusted,
		})
	}
	return out, nil
}

// SetSessionTrusted marks or unmarks an active owned device session as trusted.
func (s *Store) SetSessionTrusted(ctx context.Context, accountID, sessionID string, trusted bool, now int64) (bool, error) {
	if accountID == "" || sessionID == "" {
		return false, nil
	}
	col, err := s.col(ColUserSessions)
	if err != nil {
		return false, err
	}
	var upd datastore.Update
	if trusted {
		upd = datastore.NewUpdate().Set("trusted", true).Set("trustedAt", now)
	} else {
		upd = datastore.NewUpdate().Set("trusted", false).Unset("trustedAt")
	}
	matched, err := col.UpdateOne(ctx,
		datastore.And(
			datastore.Eq("accountId", accountID),
			datastore.Eq("sessionId", sessionID),
			datastore.Eq("revokedAt", nil),
			datastore.Gt("expiresAt", now),
		),
		upd,
	)
	if err != nil {
		return false, err
	}
	return matched == 1, nil
}

// RevokeSession marks one device session revoked and invalidates its L1 cache entry.
func (s *Store) RevokeSession(ctx context.Context, sessionID string, now int64) error {
	if sessionID == "" {
		return nil
	}
	col, err := s.col(ColUserSessions)
	if err != nil {
		return err
	}
	var prev sessionDoc
	found, err := col.FindOneAndUpdate(ctx,
		datastore.And(datastore.Eq("sessionId", sessionID), datastore.Eq("revokedAt", nil)),
		datastore.NewUpdate().Set("revokedAt", now),
		&prev,
		datastore.WithReturnAfter(false),
	)
	if err != nil || !found {
		return err
	}
	if s.sessionCache != nil && prev.TokenHash != "" {
		s.sessionCache.Delete(prev.TokenHash)
	}
	return nil
}

// RevokeOwnedSession revokes a specific session belonging to accountID and reports whether it matched.
func (s *Store) RevokeOwnedSession(ctx context.Context, accountID, sessionID string, now int64) (bool, error) {
	if accountID == "" || sessionID == "" {
		return false, nil
	}
	col, err := s.col(ColUserSessions)
	if err != nil {
		return false, err
	}
	var prev sessionDoc
	found, err := col.FindOneAndUpdate(ctx,
		datastore.And(
			datastore.Eq("accountId", accountID),
			datastore.Eq("sessionId", sessionID),
			datastore.Eq("revokedAt", nil),
		),
		datastore.NewUpdate().Set("revokedAt", now),
		&prev,
		datastore.WithReturnAfter(false),
	)
	if err != nil || !found {
		return false, err
	}
	if s.sessionCache != nil && prev.TokenHash != "" {
		s.sessionCache.Delete(prev.TokenHash)
	}
	return true, nil
}

// RevokeAllSessions revokes every active session for accountID except optional exceptSessionID,
// and immediately invalidates all affected session cache entries.
func (s *Store) RevokeAllSessions(ctx context.Context, accountID, exceptSessionID string, now int64) error {
	if accountID == "" {
		return nil
	}
	col, err := s.col(ColUserSessions)
	if err != nil {
		return err
	}
	filters := []datastore.Filter{
		datastore.Eq("accountId", accountID),
		datastore.Eq("revokedAt", nil),
	}
	if exceptSessionID != "" {
		filters = append(filters, datastore.Ne("sessionId", exceptSessionID))
	}
	filter := datastore.And(filters...)
	var hashes []string
	var purgeAll bool
	if s.sessionCache != nil {
		hashes, purgeAll = s.collectTokenHashes(ctx, filter)
	}
	if _, err := col.UpdateMany(ctx, filter, datastore.NewUpdate().Set("revokedAt", now)); err != nil {
		return err
	}
	if s.sessionCache != nil {
		if purgeAll {
			s.sessionCache.Purge()
		} else {
			for _, h := range hashes {
				s.sessionCache.Delete(h)
			}
		}
	}
	return nil
}

func (s *Store) invalidateAccountSessions(ctx context.Context, accountID string) {
	if s.sessionCache == nil || accountID == "" {
		return
	}
	hashes, purgeAll := s.collectTokenHashes(ctx, datastore.And(
		datastore.Eq("accountId", accountID),
		datastore.Eq("revokedAt", nil),
	))
	if purgeAll {
		s.sessionCache.Purge()
		return
	}
	for _, h := range hashes {
		s.sessionCache.Delete(h)
	}
}

func (s *Store) collectTokenHashes(ctx context.Context, filter datastore.Filter) ([]string, bool) {
	const maxExact = 64
	col, err := s.col(ColUserSessions)
	if err != nil {
		return nil, true
	}
	rows, err := datastore.FindAll[struct {
		TokenHash string `json:"tokenHash"`
	}](ctx, col, filter, datastore.WithLimit(maxExact+1))
	if err != nil {
		return nil, true
	}
	if len(rows) > maxExact {
		return nil, true
	}
	hashes := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.TokenHash != "" {
			hashes = append(hashes, row.TokenHash)
		}
	}
	return hashes, false
}
