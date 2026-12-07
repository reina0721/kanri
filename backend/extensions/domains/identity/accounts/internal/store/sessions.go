package store

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const (
	sessionCacheTTL        = 15 * time.Second
	lastSeenThrottleMillis = int64(5 * time.Minute / time.Millisecond)
)

type sessionDoc struct {
	SessionID         string    `bson:"sessionId"`
	AccountID         string    `bson:"accountId"`
	UID               int64     `bson:"uid"`
	TokenHash         string    `bson:"tokenHash"`
	UserAgent         string    `bson:"userAgent,omitempty"`
	MaskedIP          string    `bson:"maskedIp,omitempty"`
	IPHash            string    `bson:"ipHash,omitempty"`
	GeoCountry        string    `bson:"geoCountry,omitempty"`
	GeoRegion         string    `bson:"geoRegion,omitempty"`
	GeoCity           string    `bson:"geoCity,omitempty"`
	DeviceFingerprint string    `bson:"deviceFingerprint,omitempty"`
	Trusted           bool      `bson:"trusted,omitempty"`
	TrustedAt         *int64    `bson:"trustedAt,omitempty"`
	CreatedAt         int64     `bson:"createdAt"`
	LastSeenAt        int64     `bson:"lastSeenAt"`
	ExpiresAt         int64     `bson:"expiresAt"`
	ExpiresAtDate     time.Time `bson:"expiresAtDate,omitempty"`
	RevokedAt         *int64    `bson:"revokedAt,omitempty"`
}

type cachedSession struct {
	found     bool
	principal access.Principal
	expiresAt int64
}

func (s *Store) sessions() *mongo.Collection {
	return dbconn.Database(s.db).Collection("user_sessions", options.Collection().SetReadPreference(readpref.Primary()))
}

// CreateSession stores a hashed multi-device session row and returns its UUIDv7 sessionId.
func (s *Store) CreateSession(ctx context.Context, accountID string, uid int64, rawToken, userAgent string, now, expiresAt int64) (string, error) {
	return s.CreateSessionWithMeta(ctx, accountID, uid, rawToken, api.SessionMeta{UserAgent: userAgent}, now, expiresAt)
}

// CreateSessionWithMeta stores a hashed multi-device session row with masked IP, offline GeoIP,
// and device fingerprint metadata, returning its UUIDv7 sessionId.
func (s *Store) CreateSessionWithMeta(ctx context.Context, accountID string, uid int64, rawToken string, meta api.SessionMeta, now, expiresAt int64) (string, error) {
	sessionID, err := identifier.NewAccountID()
	if err != nil {
		return "", err
	}
	doc := sessionDoc{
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
	}
	if _, err := s.sessions().InsertOne(ctx, doc); err != nil {
		return "", err
	}
	return sessionID, nil
}

// ResolveSession verifies a raw opaque session token using bounded short-TTL L1 caching
// (15s) when hotcache is wired, while still checking expiry and ban/mute state on every hit.
func (s *Store) ResolveSession(ctx context.Context, rawToken string) (access.Principal, bool, error) {
	if rawToken == "" {
		return access.Principal{}, false, nil
	}
	if s.sessionCache == nil {
		return s.ResolveSessionDirect(ctx, rawToken)
	}
	tokenHash := credentials.HashSessionToken(rawToken)
	now := s.nowMillis()
	snap, err := hotcache.GetOrLoadWithTTL(ctx, s.sessionCache, tokenHash, func(loadCtx context.Context) (cachedSession, time.Duration, error) {
		p, exp, found, err := s.loadSessionPrimary(loadCtx, tokenHash, s.nowMillis())
		if err != nil {
			return cachedSession{}, -1, err
		}
		if !found {
			return cachedSession{found: false}, -1, nil
		}
		ttl := sessionCacheTTL
		if rem := time.Duration(exp-s.nowMillis()) * time.Millisecond; rem < ttl {
			ttl = rem
		}
		if ttl <= 0 {
			return cachedSession{found: false}, -1, nil
		}
		return cachedSession{found: true, principal: p, expiresAt: exp}, ttl, nil
	})
	if err != nil {
		return access.Principal{}, false, err
	}
	if !snap.found || snap.expiresAt <= now {
		return access.Principal{}, false, nil
	}
	return snap.principal, true, nil
}

// ResolveSessionDirect verifies a raw opaque session token directly against primary storage,
// bypassing L1 cache (explicitly wired to sessionguard RequireBearerOnly).
func (s *Store) ResolveSessionDirect(ctx context.Context, rawToken string) (access.Principal, bool, error) {
	if rawToken == "" {
		return access.Principal{}, false, nil
	}
	tokenHash := credentials.HashSessionToken(rawToken)
	p, _, found, err := s.loadSessionPrimary(ctx, tokenHash, s.nowMillis())
	return p, found, err
}

func (s *Store) loadSessionPrimary(ctx context.Context, tokenHash string, now int64) (access.Principal, int64, bool, error) {
	var doc sessionDoc
	err := s.sessions().FindOne(ctx, bson.M{
		"tokenHash": tokenHash,
		"revokedAt": nil,
		"expiresAt": bson.M{"$gt": now},
	}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return access.Principal{}, 0, false, nil
	}
	if err != nil {
		return access.Principal{}, 0, false, err
	}

	// Hydrate current UID, restriction state (mutedUntil / bannedUntil), and lifecycle state from user-auths.
	var acct struct {
		UID              *int64 `bson:"uid"`
		RestrictionState string `bson:"restrictionState"`
		MutedUntil       *int64 `bson:"mutedUntil"`
		BannedUntil      *int64 `bson:"bannedUntil"`
		LifecycleState   string `bson:"lifecycleState"`
	}
	acctErr := s.accounts().FindOne(ctx,
		bson.M{"UUID": doc.AccountID},
		options.FindOne().SetProjection(bson.M{"_id": 0, "uid": 1, "restrictionState": 1, "mutedUntil": 1, "bannedUntil": 1, "lifecycleState": 1}),
	).Decode(&acct)
	if errors.Is(acctErr, mongo.ErrNoDocuments) {
		return access.Principal{}, 0, false, nil
	}
	if acctErr != nil {
		return access.Principal{}, 0, false, acctErr
	}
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
		_, _ = s.sessions().UpdateOne(ctx, bson.M{"sessionId": doc.SessionID, "revokedAt": nil}, bson.M{"$set": bson.M{"lastSeenAt": now}}) // best-effort activity timestamp does not affect authentication validity
	}

	return access.Principal{
		AccountID:      doc.AccountID,
		UID:            effectiveUID,
		SessionID:      doc.SessionID,
		MutedUntil:     mutedUntil,
		BannedUntil:    bannedUntil,
		LifecycleState: acct.LifecycleState,
	}, doc.ExpiresAt, true, nil
}

// ListActiveSessions lists all non-revoked, non-expired sessions for accountID (newest first).
func (s *Store) ListActiveSessions(ctx context.Context, accountID string, now int64) ([]api.SessionInfo, error) {
	if accountID == "" {
		return []api.SessionInfo{}, nil
	}
	cur, err := s.sessions().Find(ctx,
		bson.M{"accountId": accountID, "revokedAt": nil, "expiresAt": bson.M{"$gt": now}},
		options.Find().SetSort(bson.D{{Key: "lastSeenAt", Value: -1}, {Key: "createdAt", Value: -1}}).SetLimit(100),
	)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []api.SessionInfo{}
	for cur.Next(ctx) {
		var doc sessionDoc
		if err := cur.Decode(&doc); err != nil {
			return nil, err
		}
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
	return out, cur.Err()
}

// ListRecentSessionSignals returns prior login device and GeoIP signals for anomaly detection.
func (s *Store) ListRecentSessionSignals(ctx context.Context, accountID string, limit int) ([]api.SessionSignal, error) {
	if accountID == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	cur, err := s.sessions().Find(ctx,
		bson.M{"accountId": accountID},
		options.Find().
			SetProjection(bson.M{"_id": 0, "deviceFingerprint": 1, "geoCountry": 1, "geoRegion": 1, "trusted": 1}).
			SetSort(bson.D{{Key: "createdAt", Value: -1}}).
			SetLimit(int64(limit)),
	)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]api.SessionSignal, 0, 8)
	for cur.Next(ctx) {
		var row sessionDoc
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		out = append(out, api.SessionSignal{
			DeviceFingerprint: row.DeviceFingerprint,
			GeoCountry:        row.GeoCountry,
			GeoRegion:         row.GeoRegion,
			Trusted:           row.Trusted,
		})
	}
	return out, cur.Err()
}

// SetSessionTrusted marks or unmarks an active owned device session as trusted.
func (s *Store) SetSessionTrusted(ctx context.Context, accountID, sessionID string, trusted bool, now int64) (bool, error) {
	if accountID == "" || sessionID == "" {
		return false, nil
	}
	var update bson.M
	if trusted {
		update = bson.M{"$set": bson.M{"trusted": true, "trustedAt": now}}
	} else {
		update = bson.M{"$set": bson.M{"trusted": false}, "$unset": bson.M{"trustedAt": ""}}
	}
	res, err := s.sessions().UpdateOne(ctx,
		bson.M{"accountId": accountID, "sessionId": sessionID, "revokedAt": nil, "expiresAt": bson.M{"$gt": now}},
		update,
	)
	if err != nil {
		return false, err
	}
	return res.MatchedCount == 1, nil
}

// RevokeSession marks one device session revoked and invalidates its L1 cache entry.
func (s *Store) RevokeSession(ctx context.Context, sessionID string, now int64) error {
	if sessionID == "" {
		return nil
	}
	var prev sessionDoc
	err := s.sessions().FindOneAndUpdate(ctx,
		bson.M{"sessionId": sessionID, "revokedAt": nil},
		bson.M{"$set": bson.M{"revokedAt": now}},
		options.FindOneAndUpdate().SetReturnDocument(options.Before).SetProjection(bson.M{"tokenHash": 1}),
	).Decode(&prev)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil
	}
	if err != nil {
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
	var prev sessionDoc
	err := s.sessions().FindOneAndUpdate(ctx,
		bson.M{"accountId": accountID, "sessionId": sessionID, "revokedAt": nil},
		bson.M{"$set": bson.M{"revokedAt": now}},
		options.FindOneAndUpdate().SetReturnDocument(options.Before).SetProjection(bson.M{"tokenHash": 1}),
	).Decode(&prev)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil
	}
	if err != nil {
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
	filter := bson.M{"accountId": accountID, "revokedAt": nil}
	if exceptSessionID != "" {
		filter["sessionId"] = bson.M{"$ne": exceptSessionID}
	}
	var hashes []string
	var purgeAll bool
	if s.sessionCache != nil {
		hashes, purgeAll = s.collectTokenHashes(ctx, filter)
	}
	if _, err := s.sessions().UpdateMany(ctx, filter, bson.M{"$set": bson.M{"revokedAt": now}}); err != nil {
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
	hashes, purgeAll := s.collectTokenHashes(ctx, bson.M{"accountId": accountID, "revokedAt": nil})
	if purgeAll {
		s.sessionCache.Purge()
		return
	}
	for _, h := range hashes {
		s.sessionCache.Delete(h)
	}
}

func (s *Store) collectTokenHashes(ctx context.Context, filter bson.M) ([]string, bool) {
	const maxExact = 64
	cur, err := s.sessions().Find(ctx, filter, options.Find().SetProjection(bson.M{"_id": 0, "tokenHash": 1}).SetLimit(maxExact+1))
	if err != nil {
		return nil, true
	}
	defer cur.Close(ctx)
	hashes := make([]string, 0, 8)
	for cur.Next(ctx) {
		var row struct {
			TokenHash string `bson:"tokenHash"`
		}
		if err := cur.Decode(&row); err != nil {
			return nil, true
		}
		if row.TokenHash != "" {
			hashes = append(hashes, row.TokenHash)
		}
		if len(hashes) > maxExact {
			return nil, true
		}
	}
	if cur.Err() != nil {
		return nil, true
	}
	return hashes, false
}
