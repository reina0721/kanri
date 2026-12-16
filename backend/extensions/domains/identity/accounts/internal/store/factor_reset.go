package store

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

type factorResetReceipt struct {
	AccountID  string `ds:"accountId"`
	RequestKey string `ds:"requestKey"`
	Revision   int64  `ds:"factorRevision"`
}

// BeginFactorReset fences enrollment and revokes sessions in the same account transaction.
// Each request has a durable receipt, including requests joining an unfinished reset.
func (s *Store) BeginFactorReset(ctx context.Context, uid int64, key string, now int64) (accountID string, revision int64, pending bool, err error) {
	st, err := s.store()
	if err != nil {
		return "", 0, false, err
	}
	apply := func(tx context.Context) error {
		col := st.Collection(ColUserAuths)
		where := datastore.And(datastore.Eq("uid", uid), datastore.Nin("lifecycleState", "memorialized", "anonymized", "deactivating", "soft_deleted"))
		if err := col.LockForUpdate(tx, datastore.Eq("uid", uid)); err != nil {
			return err
		}
		var a document
		found, err := col.FindOne(tx, where, &a, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			return absentAccount{datastore.ErrNotFound}
		}
		accountID, revision, pending = a.UUID, a.FactorRevision, a.FactorResetPending
		receipts := st.Collection(ColFactorResetReceipts)
		var receipt factorResetReceipt
		seen, err := receipts.FindOne(tx, datastore.And(datastore.Eq("accountId", a.UUID), datastore.Eq("requestKey", key)), &receipt, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if seen {
			pending = pending && receipt.Revision == a.FactorRevision
			revision = receipt.Revision
			return nil
		}
		if !pending {
			revision++
		}
		if err = receipts.Insert(tx, factorResetReceipt{AccountID: a.UUID, RequestKey: key, Revision: revision}); err != nil {
			return err
		}
		if pending {
			return nil
		}
		pending = true
		if err := s.updateFactor(tx, datastore.And(where, revisionFilter(a.FactorRevision)), datastore.NewUpdate().
			Set("factorResetPending", true).Set("factorResetKey", key).Set("factorRevision", revision).Set("editDateTime", now).
			Unset("enrollmentTokenHash").Unset("enrollmentExpiresAt")); err != nil {
			return err
		}
		return s.RevokeAllSessions(tx, a.UUID, "", now)
	}
	if st.InTx(ctx) {
		err = apply(ctx)
	} else {
		err = st.WithinTx(ctx, apply)
	}
	return
}

func (s *Store) FinishFactorReset(ctx context.Context, uuid string, revision, now int64) error {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return err
	}
	_, err = col.UpdateOne(ctx, datastore.And(datastore.Eq("UUID", uuid), revisionFilter(revision), datastore.Eq("factorResetPending", true)),
		datastore.NewUpdate().Set("factorResetPending", false).Set("authenticatorType", "none").Set("editDateTime", now))
	return err
}

// CreateVerifiedSession serializes session creation with emergency resets.
// A login which verified its password or factor before a reset cannot recreate a revoked session.
func (s *Store) CreateVerifiedSession(ctx context.Context, account api.Credentials, token string, meta api.SessionMeta, now, expiresAt int64) (string, error) {
	return s.createVerifiedSession(ctx, account, "", token, meta, now, expiresAt)
}

func (s *Store) CreateElevatedSession(ctx context.Context, account api.Credentials, parentSessionID, token string, meta api.SessionMeta, now, expiresAt int64) (string, error) {
	if parentSessionID == "" {
		return "", staleFactor{}
	}
	return s.createVerifiedSession(ctx, account, parentSessionID, token, meta, now, expiresAt)
}

func (s *Store) createVerifiedSession(ctx context.Context, account api.Credentials, parentSessionID, token string, meta api.SessionMeta, now, expiresAt int64) (id string, err error) {
	st, err := s.store()
	if err != nil {
		return "", err
	}
	if account.UID == nil {
		return "", staleFactor{}
	}
	if guarded, ok := st.(datastore.GuardedInserter); ok && parentSessionID == "" {
		doc, err := newSessionDocument(account.UUID, *account.UID, token, meta, now, expiresAt)
		if err != nil {
			return "", err
		}
		inserted, err := guarded.InsertIfPresent(ctx, ColUserSessions, doc, ColUserAuths, verifiedAccountFilter(account))
		if err != nil {
			return "", err
		}
		if !inserted {
			return "", staleFactor{}
		}
		return doc.SessionID, nil
	}
	err = st.WithinTx(ctx, func(tx context.Context) error {
		col := st.Collection(ColUserAuths)
		if err := col.LockForUpdate(tx, datastore.Eq("uid", *account.UID)); err != nil {
			return err
		}
		var current struct{}
		found, err := col.FindOne(tx, verifiedAccountFilter(account), &current, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			return staleFactor{}
		}
		if parentSessionID != "" {
			sessions := st.Collection(ColUserSessions)
			parent := datastore.And(datastore.Eq("sessionId", parentSessionID), datastore.Eq("accountId", account.UUID))
			if err := sessions.LockForUpdate(tx, parent); err != nil {
				return err
			}
			active, err := datastore.FindAll[struct {
				ID string `ds:"sessionId"`
			}](tx, sessions, activeSession(parent, s.nowMillis()), datastore.WithLimit(1), datastore.WithProjection("sessionId"), datastore.WithPrimaryRead())
			if err != nil {
				return err
			}
			if len(active) == 0 {
				return staleFactor{}
			}
		}
		id, err = s.CreateSessionWithMeta(tx, account.UUID, *account.UID, token, meta, now, expiresAt)
		return err
	})
	return id, err
}

func verifiedAccountFilter(account api.Credentials) datastore.Filter {
	resetKey := datastore.Eq("factorResetKey", account.FactorResetKey)
	if account.FactorResetKey == "" {
		resetKey = datastore.Or(datastore.Eq("factorResetKey", nil), resetKey)
	}
	// A recovery code may disable a factor. A factor that is still active
	// must match the enrollment revision verified by the caller.
	factor := datastore.Or(datastore.Eq("authenticatorType", nil), datastore.Nin("authenticatorType", "totp", "email"), revisionFilter(account.FactorRevision))
	return datastore.And(
		datastore.Eq("uid", *account.UID), datastore.Eq("UUID", account.UUID),
		datastore.Eq("passwordHashHash", account.Password), resetKey, factor,
		datastore.Or(datastore.Eq("factorResetPending", nil), datastore.Eq("factorResetPending", false)),
	)
}
