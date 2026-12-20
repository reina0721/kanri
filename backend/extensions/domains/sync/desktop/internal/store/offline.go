package store

import (
	"context"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
)

type offlineSessionDoc struct {
	SessionID      string   `json:"sessionId"`
	ClientID       string   `json:"clientId"`
	AccountID      string   `json:"accountId"`
	SpaceID        string   `json:"spaceId"`
	NodeIDs        []string `json:"nodeIds"`
	ACLEpoch       int64    `json:"aclEpoch"`
	KeyFingerprint string   `json:"keyFingerprint,omitempty"`
	CreatedAt      int64    `json:"createdAt"`
	LastHeartbeat  int64    `json:"lastHeartbeat"`
	ExpiresAt      int64    `json:"expiresAt"`
	RevokedAt      *int64   `json:"revokedAt,omitempty"`
}

func toOfflineSession(d offlineSessionDoc) api.OfflineSession {
	nodes := d.NodeIDs
	if nodes == nil {
		nodes = []string{}
	}
	return api.OfflineSession{
		SessionID:      d.SessionID,
		ClientID:       d.ClientID,
		AccountID:      d.AccountID,
		SpaceID:        d.SpaceID,
		NodeIDs:        nodes,
		ACLEpoch:       d.ACLEpoch,
		KeyFingerprint: d.KeyFingerprint,
		CreatedAt:      d.CreatedAt,
		LastHeartbeat:  d.LastHeartbeat,
		ExpiresAt:      d.ExpiresAt,
		RevokedAt:      d.RevokedAt,
	}
}

func (s *Store) RecordClientLastIP(ctx context.Context, clientID, clientIP string, now int64) {
	ip := strings.TrimSpace(clientIP)
	if strings.TrimSpace(clientID) == "" || ip == "" {
		return
	}
	if !s.shouldFlushSeen(clientID, ip, now) {
		return
	}
	st, err := s.store()
	if err != nil {
		return
	}
	_, _ = st.Collection(ClientsCollection).UpdateOne(
		ctx,
		datastore.Eq("clientId", clientID),
		datastore.NewUpdate().Set("lastIp", ip).Set("lastSeenAt", now),
	)
}

func (s *Store) RequestRemoteWipe(ctx context.Context, clientID, callerAccountID string, allowAny bool, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	filter := datastore.Eq("clientId", clientID)
	if !allowAny {
		filter = datastore.And(filter, datastore.Eq("accountId", callerAccountID))
	}
	matched, err := st.Collection(ClientsCollection).UpdateOne(
		ctx,
		filter,
		datastore.NewUpdate().
			Set("remoteWipePending", true).
			Set("remoteWipeRequestedAt", now).
			Set("revokedAt", now),
	)
	if err != nil {
		return err
	}
	if matched == 0 {
		return api.ErrNotFound
	}
	// Revoke all offline cache leases bound to this wiped device.
	_, _ = st.Collection(OfflineSessionsCollection).UpdateMany(
		ctx,
		datastore.And(datastore.Eq("clientId", clientID), datastore.Exists("revokedAt", false)),
		datastore.NewUpdate().Set("revokedAt", now),
	)
	return nil
}

func (s *Store) CreateOfflineSession(ctx context.Context, in api.CreateOfflineSessionInput) (api.OfflineSession, error) {
	if strings.TrimSpace(in.AccountID) == "" || strings.TrimSpace(in.SpaceID) == "" {
		return api.OfflineSession{}, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return api.OfflineSession{}, err
	}
	if cid := strings.TrimSpace(in.ClientID); cid != "" {
		if err := s.VerifyActiveClient(ctx, cid, in.AccountID, in.Now); err != nil {
			return api.OfflineSession{}, err
		}
	}
	col := st.Collection(OfflineSessionsCollection)
	if in.MaxSessions > 0 {
		cnt, err := col.Count(
			ctx,
			datastore.And(
				datastore.Eq("accountId", in.AccountID),
				datastore.Exists("revokedAt", false),
				datastore.Gt("expiresAt", in.Now),
			),
		)
		if err != nil {
			return api.OfflineSession{}, err
		}
		if int(cnt) >= in.MaxSessions {
			return api.OfflineSession{}, api.ErrLimitReached
		}
	}
	ttlDays := in.TTLDays
	if ttlDays <= 0 {
		ttlDays = 14
	}
	exp := in.Now + int64(ttlDays)*int64(24*time.Hour/time.Millisecond)
	doc := offlineSessionDoc{
		SessionID:      "off_" + newID(in.Now),
		ClientID:       strings.TrimSpace(in.ClientID),
		AccountID:      in.AccountID,
		SpaceID:        strings.TrimSpace(in.SpaceID),
		NodeIDs:        cleanStrings(in.NodeIDs),
		ACLEpoch:       in.ACLEpoch,
		KeyFingerprint: strings.TrimSpace(in.KeyFingerprint),
		CreatedAt:      in.Now,
		LastHeartbeat:  in.Now,
		ExpiresAt:      exp,
	}
	if err := col.Insert(ctx, doc); err != nil {
		return api.OfflineSession{}, err
	}
	return toOfflineSession(doc), nil
}

func (s *Store) ListOfflineSessions(ctx context.Context, accountID string) ([]api.OfflineSession, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[offlineSessionDoc](
		ctx,
		st.Collection(OfflineSessionsCollection),
		datastore.And(datastore.Eq("accountId", accountID), datastore.Exists("revokedAt", false)),
		datastore.WithSort(datastore.Desc("createdAt")),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.OfflineSession, 0, len(docs))
	for _, d := range docs {
		out = append(out, toOfflineSession(d))
	}
	return out, nil
}

func (s *Store) GetOfflineSession(ctx context.Context, sessionID, accountID string) (api.OfflineSession, error) {
	st, err := s.store()
	if err != nil {
		return api.OfflineSession{}, err
	}
	var doc offlineSessionDoc
	found, err := st.Collection(OfflineSessionsCollection).FindOne(
		ctx,
		datastore.Eq("sessionId", sessionID),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.OfflineSession{}, err
	}
	if !found {
		return api.OfflineSession{}, api.ErrNotFound
	}
	if doc.AccountID != accountID {
		return api.OfflineSession{}, api.ErrForbidden
	}
	return toOfflineSession(doc), nil
}

func (s *Store) HeartbeatOfflineSession(ctx context.Context, sessionID, accountID string, currentACLEpoch, now int64) (api.OfflineHeartbeatResult, error) {
	st, err := s.store()
	if err != nil {
		return api.OfflineHeartbeatResult{}, err
	}
	var doc offlineSessionDoc
	found, err := st.Collection(OfflineSessionsCollection).FindOne(
		ctx,
		datastore.Eq("sessionId", sessionID),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.OfflineHeartbeatResult{}, err
	}
	if !found {
		return api.OfflineHeartbeatResult{}, api.ErrNotFound
	}
	if doc.AccountID != accountID {
		return api.OfflineHeartbeatResult{}, api.ErrForbidden
	}

	wipe := false
	reason := ""
	if doc.RevokedAt != nil {
		wipe = true
		reason = "session_revoked"
	} else if doc.ExpiresAt <= now {
		wipe = true
		reason = "session_expired"
	} else if doc.ClientID != "" {
		var cli clientDoc
		if cFound, _ := st.Collection(ClientsCollection).FindOne(ctx, datastore.Eq("clientId", doc.ClientID), &cli, datastore.WithOnePrimaryRead()); cFound {
			if cli.RemoteWipePending || cli.RevokedAt != nil {
				wipe = true
				reason = "client_wiped_or_revoked"
			}
		}
	}
	if !wipe && currentACLEpoch > doc.ACLEpoch {
		wipe = true
		reason = "acl_epoch_changed"
	}

	if wipe {
		if doc.RevokedAt == nil {
			_, _ = st.Collection(OfflineSessionsCollection).UpdateOne(
				ctx,
				datastore.Eq("sessionId", sessionID),
				datastore.NewUpdate().Set("revokedAt", now).Set("lastHeartbeat", now),
			)
		}
		return api.OfflineHeartbeatResult{
			SessionID:       doc.SessionID,
			Active:          false,
			WipeRequired:    true,
			Reason:          reason,
			CurrentACLEpoch: currentACLEpoch,
			ExpiresAt:       doc.ExpiresAt,
		}, nil
	}

	_, _ = st.Collection(OfflineSessionsCollection).UpdateOne(
		ctx,
		datastore.Eq("sessionId", sessionID),
		datastore.NewUpdate().Set("lastHeartbeat", now),
	)
	return api.OfflineHeartbeatResult{
		SessionID:       doc.SessionID,
		Active:          true,
		WipeRequired:    false,
		CurrentACLEpoch: currentACLEpoch,
		ExpiresAt:       doc.ExpiresAt,
	}, nil
}

func (s *Store) DeleteOfflineSession(ctx context.Context, sessionID, accountID string) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	n, err := st.Collection(OfflineSessionsCollection).DeleteOne(
		ctx,
		datastore.And(datastore.Eq("sessionId", sessionID), datastore.Eq("accountId", accountID)),
	)
	if err != nil {
		return err
	}
	if n == 0 {
		return api.ErrNotFound
	}
	return nil
}
