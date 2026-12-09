package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
)

type document struct {
	FactorResetPending      bool     `ds:"factorResetPending,omitempty"`
	FactorResetKey          string   `ds:"factorResetKey,omitempty"`
	FactorRevision          int64    `ds:"factorRevision,omitempty"`
	EnrollmentTokenHash     string   `ds:"enrollmentTokenHash,omitempty"`
	EnrollmentExpiresAt     int64    `ds:"enrollmentExpiresAt,omitempty"`
	UUID                    string   `ds:"UUID"`
	UID                     *int64   `ds:"uid,omitempty"`
	Email                   string   `ds:"email"`
	EmailLower              string   `ds:"emailLowerCase"`
	Password                string   `ds:"passwordHashHash"`
	PasswordHint            *string  `ds:"passwordHint,omitempty"`
	Token                   string   `ds:"token"`
	Hint                    string   `ds:"userDataBootstrapHint"`
	Roles                   []string `ds:"roles"`
	Factor                  string   `ds:"authenticatorType"`
	Created                 int64    `ds:"userCreateDateTime"`
	PasswordUpdated         int64    `ds:"passwordUpdateDateTime"`
	Edited                  int64    `ds:"editDateTime"`
	Version                 int      `ds:"__v"`
	RestrictionState        string   `ds:"restrictionState,omitempty"`
	MutedUntil              *int64   `ds:"mutedUntil,omitempty"`
	BannedUntil             *int64   `ds:"bannedUntil,omitempty"`
	RestrictionReason       string   `ds:"restrictionReason,omitempty"`
	RestrictedAt            *int64   `ds:"restrictedAt,omitempty"`
	RestrictedBy            string   `ds:"restrictedBy,omitempty"`
	LifecycleState          string   `ds:"lifecycleState,omitempty"`
	DeactivationRequestedAt *int64   `ds:"deactivationRequestedAt,omitempty"`
	CoolingOffDays          int      `ds:"coolingOffDays,omitempty"`
	ScheduledDeletionAt     *int64   `ds:"scheduledDeletionAt,omitempty"`
	MemorializedAt          *int64   `ds:"memorializedAt,omitempty"`
	MemorialReason          string   `ds:"memorialReason,omitempty"`
	MemorialCommentPolicy   string   `ds:"memorialCommentPolicy,omitempty"`
	FailedLoginCount        int      `ds:"failedLoginCount,omitempty"`
	LockedUntil             *int64   `ds:"lockedUntil,omitempty"`
}

type Store struct {
	handle       datastore.Handle
	jumpPolicy   identifier.IDJumpPolicy
	sessionCache hotcache.Namespace
	clock        clock.Source
}

func New(handle datastore.Handle) *Store {
	return &Store{handle: handle, jumpPolicy: identifier.NewJumpTable()}
}

func NewWithCache(handle datastore.Handle, cache hotcache.Factory, clk clock.Source) (*Store, error) {
	s := New(handle)
	s.clock = clk
	if cache != nil {
		ns, err := cache.Namespace(hotcache.Spec{
			Name:       "accounts-session",
			MaxEntries: 8192,
			DefaultTTL: 15 * time.Second,
		})
		if err != nil {
			return nil, err
		}
		s.sessionCache = ns
	}
	return s, nil
}

func (s *Store) WithJumpPolicy(policy identifier.IDJumpPolicy) *Store {
	if policy != nil {
		s.jumpPolicy = policy
	}
	return s
}

func (s *Store) PurgeCaches() {
	if s != nil && s.sessionCache != nil {
		s.sessionCache.Purge()
	}
}

func (s *Store) nowMillis() int64 {
	return clock.Now(s.clock).UnixMilli()
}

func (s *Store) store() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return s.handle.Store()
}

func (s *Store) col(name string) (datastore.Collection, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	return st.Collection(name), nil
}

func (s *Store) EmailExists(ctx context.Context, email string) (bool, error) {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return false, err
	}
	var row struct {
		UUID string `json:"UUID"`
	}
	return col.FindOne(ctx, datastore.Eq("emailLowerCase", strings.ToLower(email)), &row)
}

func (s *Store) HasAnyAccount(ctx context.Context) (bool, error) {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return false, err
	}
	var row struct {
		UUID string `json:"UUID"`
	}
	return col.FindOne(ctx, datastore.All(), &row)
}

func (s *Store) ByEmail(ctx context.Context, email string) (api.Credentials, error) {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return api.Credentials{}, err
	}
	var account document
	found, err := col.FindOne(ctx, datastore.Eq("emailLowerCase", strings.ToLower(email)), &account)
	if err != nil {
		return api.Credentials{}, normalizeMissing(err)
	}
	if !found {
		return api.Credentials{}, absentAccount{datastore.ErrNotFound}
	}
	return api.Credentials(account), nil
}

func (s *Store) ByUID(ctx context.Context, uid int64) (api.Credentials, error) {
	if uid <= 0 {
		return api.Credentials{}, absentAccount{datastore.ErrNotFound}
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return api.Credentials{}, err
	}
	var account document
	found, err := col.FindOne(ctx, datastore.Eq("uid", uid), &account)
	if err != nil {
		return api.Credentials{}, normalizeMissing(err)
	}
	if !found {
		return api.Credentials{}, absentAccount{datastore.ErrNotFound}
	}
	return api.Credentials(account), nil
}

func (s *Store) BySession(ctx context.Context, uuid, token string) (api.Credentials, error) {
	if uuid == "" || token == "" {
		return api.Credentials{}, absentAccount{datastore.ErrNotFound}
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return api.Credentials{}, err
	}
	var account document
	found, err := col.FindOne(ctx, datastore.And(datastore.Eq("UUID", uuid), datastore.Eq("token", token)), &account)
	if err != nil {
		return api.Credentials{}, normalizeMissing(err)
	}
	if !found {
		return api.Credentials{}, absentAccount{datastore.ErrNotFound}
	}
	return api.Credentials(account), nil
}

func (s *Store) NextUID(ctx context.Context) (int64, error) {
	seqColl, err := s.col(ColSequenceValues)
	if err != nil {
		return 0, err
	}
	var next struct {
		UID int64 `json:"sequenceValue"`
	}
	found, err := seqColl.FindOneAndUpdate(ctx,
		datastore.Eq("_id", "user"),
		datastore.NewUpdate().Inc("sequenceValue", int64(1)),
		&next,
		datastore.WithFAUUpsert(true),
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, datastore.ErrNotFound
	}
	if s.jumpPolicy != nil {
		if jumped := s.jumpPolicy.NextEligible(next.UID); jumped > next.UID {
			// Advance sequence atomically past the reserved interval in O(1) without looping.
			if _, err := seqColl.UpdateOne(ctx,
				datastore.And(datastore.Eq("_id", "user"), datastore.Lt("sequenceValue", jumped)),
				datastore.NewUpdate().Set("sequenceValue", jumped),
			); err != nil {
				return 0, err
			}
			return jumped, nil
		}
	}
	return next.UID, nil
}

// AssignSpecificUID assigns a specific positive public UID to an existing account
// (used for reserved/vanity UID grants, guarded by the unique uid index).
func (s *Store) AssignSpecificUID(ctx context.Context, accountID string, desiredUID int64) error {
	if accountID == "" || desiredUID <= 0 || desiredUID > identifier.MaxUID {
		return errors.New("invalid account ID or desired UID")
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return err
	}
	matched, err := col.UpdateOne(ctx, datastore.Eq("UUID", accountID), datastore.NewUpdate().Set("uid", desiredUID))
	if err != nil {
		return err
	}
	if matched != 1 {
		return absentAccount{datastore.ErrNotFound}
	}
	return nil
}

func (s *Store) InsertAccount(ctx context.Context, a api.Credentials) error {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return err
	}
	return col.Insert(ctx, document(a))
}

// DeleteAccountByUUID removes an unfinalized account and its sessions during
// split-store registration Saga compensation.
func (s *Store) DeleteAccountByUUID(ctx context.Context, accountID string) error {
	if accountID == "" {
		return nil
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	if err := st.WithinTx(ctx, func(txCtx context.Context) error {
		if _, err := st.Collection(ColUserSessions).DeleteMany(txCtx, datastore.Eq("accountId", accountID)); err != nil {
			return err
		}
		if _, err := st.Collection(ColFactorResetReceipts).DeleteMany(txCtx, datastore.Eq("accountId", accountID)); err != nil {
			return err
		}
		if _, err := st.Collection(ColUserAuths).DeleteOne(txCtx, datastore.Eq("UUID", accountID)); err != nil {
			return err
		}
		return nil
	}); err != nil {
		return err
	}
	s.invalidateAccountSessions(ctx, accountID)
	return nil
}
