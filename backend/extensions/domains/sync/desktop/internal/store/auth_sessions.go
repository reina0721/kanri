package store

import (
	"context"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
)

const AuthSessionsCollection = "sync_auth_sessions"

type authSessionDoc struct {
	SessionID           string    `json:"sessionId"`
	DeviceName          string    `json:"deviceName"`
	Platform            string    `json:"platform"`
	OSVersion           string    `json:"osVersion,omitempty"`
	Arch                string    `json:"arch,omitempty"`
	AppVersion          string    `json:"appVersion,omitempty"`
	RedirectURI         string    `json:"redirectUri"`
	State               string    `json:"state"`
	CodeChallenge       string    `json:"codeChallenge"`
	CodeChallengeMethod string    `json:"codeChallengeMethod"`
	Scopes              []string  `json:"scopes"`
	Status              string    `json:"status"`
	AccountID           string    `json:"accountId,omitempty"`
	UID                 int64     `json:"uid,omitempty"`
	CodeHash            string    `json:"codeHash,omitempty"`
	CreatedAt           int64     `json:"createdAt"`
	ApprovedAt          *int64    `json:"approvedAt,omitempty"`
	ConsumedAt          *int64    `json:"consumedAt,omitempty"`
	ExpiresAt           int64     `json:"expiresAt"`
	ExpireDate          time.Time `json:"expireDate"`
}

func toAuthSession(d authSessionDoc) api.AuthSession {
	scopes := d.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	return api.AuthSession{
		SessionID:           d.SessionID,
		DeviceName:          d.DeviceName,
		Platform:            d.Platform,
		OSVersion:           d.OSVersion,
		Arch:                d.Arch,
		AppVersion:          d.AppVersion,
		RedirectURI:         d.RedirectURI,
		State:               d.State,
		CodeChallenge:       d.CodeChallenge,
		CodeChallengeMethod: d.CodeChallengeMethod,
		Scopes:              scopes,
		Status:              d.Status,
		AccountID:           d.AccountID,
		UID:                 d.UID,
		CodeHash:            d.CodeHash,
		CreatedAt:           d.CreatedAt,
		ApprovedAt:          d.ApprovedAt,
		ConsumedAt:          d.ConsumedAt,
		ExpiresAt:           d.ExpiresAt,
	}
}

func (s *Store) InspectClientStatus(ctx context.Context, clientID string) (api.ClientStatus, error) {
	st, err := s.store()
	if err != nil {
		return api.ClientStatus{}, err
	}
	var d clientDoc
	found, err := st.Collection(ClientsCollection).FindOne(ctx, datastore.Eq("clientId", strings.TrimSpace(clientID)), &d, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.ClientStatus{}, err
	}
	if !found {
		return api.ClientStatus{}, api.ErrNotFound
	}
	return api.ClientStatus{
		AccountID:         d.AccountID,
		Revoked:           d.RevokedAt != nil,
		RemoteWipePending: d.RemoteWipePending,
	}, nil
}

func (s *Store) CreateAuthSession(ctx context.Context, sess api.AuthSession) (api.AuthSession, error) {
	st, err := s.store()
	if err != nil {
		return api.AuthSession{}, err
	}
	if sess.SessionID == "" {
		sess.SessionID = "dau_" + newID(sess.CreatedAt)
	}
	if sess.Status == "" {
		sess.Status = api.AuthSessionPending
	}
	if sess.ExpiresAt <= sess.CreatedAt {
		sess.ExpiresAt = sess.CreatedAt + int64(5*time.Minute/time.Millisecond)
	}
	doc := authSessionDoc{
		SessionID:           sess.SessionID,
		DeviceName:          strings.TrimSpace(sess.DeviceName),
		Platform:            strings.ToLower(strings.TrimSpace(sess.Platform)),
		OSVersion:           strings.TrimSpace(sess.OSVersion),
		Arch:                strings.TrimSpace(sess.Arch),
		AppVersion:          strings.TrimSpace(sess.AppVersion),
		RedirectURI:         strings.TrimSpace(sess.RedirectURI),
		State:               strings.TrimSpace(sess.State),
		CodeChallenge:       strings.TrimSpace(sess.CodeChallenge),
		CodeChallengeMethod: strings.TrimSpace(sess.CodeChallengeMethod),
		Scopes:              cleanStrings(sess.Scopes),
		Status:              sess.Status,
		CreatedAt:           sess.CreatedAt,
		ExpiresAt:           sess.ExpiresAt,
		ExpireDate:          time.UnixMilli(sess.ExpiresAt).UTC(),
	}
	if err := st.Collection(AuthSessionsCollection).Insert(ctx, doc); err != nil {
		return api.AuthSession{}, err
	}
	return toAuthSession(doc), nil
}

func (s *Store) GetAuthSession(ctx context.Context, sessionID string, now int64) (api.AuthSession, error) {
	st, err := s.store()
	if err != nil {
		return api.AuthSession{}, err
	}
	var doc authSessionDoc
	found, err := st.Collection(AuthSessionsCollection).FindOne(
		ctx,
		datastore.Eq("sessionId", strings.TrimSpace(sessionID)),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.AuthSession{}, err
	}
	if !found {
		return api.AuthSession{}, api.ErrNotFound
	}
	if doc.ExpiresAt <= now {
		return api.AuthSession{}, api.ErrAuthSessionExpired
	}
	return toAuthSession(doc), nil
}

func (s *Store) ApproveAuthSession(ctx context.Context, sessionID, accountID string, uid int64, codeHash string, now int64) (api.AuthSession, error) {
	st, err := s.store()
	if err != nil {
		return api.AuthSession{}, err
	}
	var updated authSessionDoc
	matched, err := st.Collection(AuthSessionsCollection).FindOneAndUpdate(
		ctx,
		datastore.And(
			datastore.Eq("sessionId", strings.TrimSpace(sessionID)),
			datastore.Eq("status", api.AuthSessionPending),
			datastore.Gt("expiresAt", now),
		),
		datastore.NewUpdate().
			Set("status", api.AuthSessionApproved).
			Set("accountId", accountID).
			Set("uid", uid).
			Set("codeHash", codeHash).
			Set("approvedAt", now),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.AuthSession{}, err
	}
	if !matched {
		return api.AuthSession{}, api.ErrAuthSessionExpired
	}
	return toAuthSession(updated), nil
}

func (s *Store) DenyAuthSession(ctx context.Context, sessionID, accountID string, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	matched, err := st.Collection(AuthSessionsCollection).UpdateOne(
		ctx,
		datastore.And(
			datastore.Eq("sessionId", strings.TrimSpace(sessionID)),
			datastore.Eq("status", api.AuthSessionPending),
			datastore.Gt("expiresAt", now),
		),
		datastore.NewUpdate().
			Set("status", api.AuthSessionDenied).
			Set("accountId", accountID).
			Set("approvedAt", now),
	)
	if err != nil {
		return err
	}
	if matched == 0 {
		return api.ErrAuthSessionExpired
	}
	return nil
}

func (s *Store) ConsumeAuthSession(ctx context.Context, sessionID, codeHash string, now int64) (api.AuthSession, error) {
	st, err := s.store()
	if err != nil {
		return api.AuthSession{}, err
	}
	var updated authSessionDoc
	matched, err := st.Collection(AuthSessionsCollection).FindOneAndUpdate(
		ctx,
		datastore.And(
			datastore.Eq("sessionId", strings.TrimSpace(sessionID)),
			datastore.Eq("status", api.AuthSessionApproved),
			datastore.Eq("codeHash", codeHash),
			datastore.Exists("consumedAt", false),
			datastore.Gt("expiresAt", now),
		),
		datastore.NewUpdate().
			Set("status", api.AuthSessionConsumed).
			Set("consumedAt", now),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.AuthSession{}, err
	}
	if !matched {
		return api.AuthSession{}, api.ErrAuthCodeInvalid
	}
	return toAuthSession(updated), nil
}
