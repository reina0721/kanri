package store

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const (
	ValidationModeCoherent      = "coherent"
	ValidationModeStrictPrimary = "strict_primary"

	sessionRevokedChannel   = realtime.ChannelSessionRevoked
	directoryInvalidChannel = "accounts:directory-invalidated"
	directoryCacheTTL       = 120 * time.Second
)

type sessionInvalidationMsg struct {
	TokenHashes        []string `json:"tokenHashes,omitempty"`
	AccountID          string   `json:"accountId,omitempty"`
	RevokedAt          int64    `json:"revokedAt,omitempty"`
	PurgeAll           bool     `json:"purgeAll,omitempty"`
	DisconnectRealtime bool     `json:"disconnectRealtime,omitempty"`
}

type directoryInvalidationMsg struct {
	AccountID   string `json:"accountId,omitempty"`
	UID         int64  `json:"uid,omitempty"`
	PurgeAll    bool   `json:"purgeAll,omitempty"`
	ResetHasAny bool   `json:"resetHasAny,omitempty"`
}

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
	DeletedAt               *int64   `ds:"deletedAt,omitempty"`
	DeletedBy               string   `ds:"deletedBy,omitempty"`
	DeleteReason            string   `ds:"deleteReason,omitempty"`
	ScheduledPurgeAt        *int64   `ds:"scheduledPurgeAt,omitempty"`
	CleanupCompletedAt      *int64   `ds:"cleanupCompletedAt,omitempty"`
	FailedLoginCount        int      `ds:"failedLoginCount,omitempty"`
	LockedUntil             *int64   `ds:"lockedUntil,omitempty"`
	MustChangePassword      bool     `ds:"mustChangePassword,omitempty"`
	PasswordChangeTokenHash string   `ds:"passwordChangeTokenHash,omitempty"`
	PasswordChangeExpiresAt *int64   `ds:"passwordChangeExpiresAt,omitempty"`
}

type Store struct {
	handle         datastore.Handle
	jumpPolicy     identifier.IDJumpPolicy
	sessionCache   hotcache.Namespace
	directoryCache hotcache.Namespace
	clock          clock.Source
	broker         realtime.Broker
	validationMode string

	lastSeenMu         sync.Mutex
	pendingLastSeen    map[string]int64
	pendingDailyActive map[string]int64
	flusherMu          sync.Mutex
	stopFlusher     chan struct{}
	flusherDone     chan struct{}
	revokedMu       sync.RWMutex
	revokedAfter    map[string]int64
	hasAnyAccount   atomic.Bool
}

func New(handle datastore.Handle) *Store {
	return &Store{
		handle:          handle,
		jumpPolicy:      identifier.NewJumpTable(),
		validationMode:     ValidationModeCoherent,
		pendingLastSeen:    map[string]int64{},
		pendingDailyActive: map[string]int64{},
		revokedAfter:       map[string]int64{},
	}
}

func NewWithCache(handle datastore.Handle, cache hotcache.Factory, clk clock.Source) (*Store, error) {
	return NewWithOptions(handle, cache, clk, nil, ValidationModeCoherent)
}

func NewWithOptions(handle datastore.Handle, cache hotcache.Factory, clk clock.Source, broker realtime.Broker, validationMode string) (*Store, error) {
	s := New(handle)
	s.clock = clk
	s.broker = broker
	if strings.EqualFold(strings.TrimSpace(validationMode), ValidationModeStrictPrimary) {
		s.validationMode = ValidationModeStrictPrimary
	} else {
		s.validationMode = ValidationModeCoherent
	}
	if cache != nil {
		ns, err := cache.Namespace(hotcache.Spec{
			Name:       "accounts-session",
			MaxEntries: 8192,
			DefaultTTL: sessionCacheTTL,
		})
		if err != nil {
			return nil, err
		}
		dirNS, err := cache.Namespace(hotcache.Spec{
			Name:       "accounts-directory",
			MaxEntries: 8192,
			DefaultTTL: directoryCacheTTL,
		})
		if err != nil {
			return nil, err
		}
		s.sessionCache = ns
		s.directoryCache = dirNS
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
	if s == nil {
		return
	}
	if s.sessionCache != nil {
		s.sessionCache.Purge()
	}
	if s.directoryCache != nil && s.directoryCache != s.sessionCache {
		s.directoryCache.Purge()
	}
	s.lastSeenMu.Lock()
	clear(s.pendingLastSeen)
	clear(s.pendingDailyActive)
	s.lastSeenMu.Unlock()
	s.revokedMu.Lock()
	clear(s.revokedAfter)
	s.revokedMu.Unlock()
	s.hasAnyAccount.Store(false)
}

func (s *Store) markAccountRevoked(accountID string, at int64) {
	if s == nil || accountID == "" {
		return
	}
	if at <= 0 {
		at = s.nowMillis()
	}
	s.revokedMu.Lock()
	if s.revokedAfter == nil {
		s.revokedAfter = map[string]int64{}
	}
	if prev := s.revokedAfter[accountID]; at > prev {
		s.revokedAfter[accountID] = at
	}
	// Prune expired revocation watermarks once map grows beyond 4096 entries.
	if len(s.revokedAfter) > 4096 {
		cutoff := s.nowMillis() - sessionCacheTTL.Milliseconds() - 5000
		for k, ts := range s.revokedAfter {
			if ts < cutoff {
				delete(s.revokedAfter, k)
			}
		}
	}
	s.revokedMu.Unlock()
}

func (s *Store) isSessionRevoked(accountID string, loadedAt int64) bool {
	if s == nil || accountID == "" {
		return false
	}
	s.revokedMu.RLock()
	revokedAt := s.revokedAfter[accountID]
	s.revokedMu.RUnlock()
	return revokedAt > 0 && loadedAt <= revokedAt
}

// Unit supervises cross-node session/directory cache invalidation subscriptions
// and the coalesced async lastSeenAt flusher with clean Quiesce draining.
func (s *Store) Unit(id string) host.Unit {
	return host.Unit{
		ID: id,
		Start: func(ctx context.Context, res host.ResourceScope, tasks host.TaskScope) error {
			if s.broker != nil {
				unsubSess, err := s.broker.Subscribe(ctx, sessionRevokedChannel, func(_ context.Context, payload []byte) {
					s.applySessionInvalidation(payload)
				})
				if err != nil {
					return err
				}
				unsubDir, err := s.broker.Subscribe(ctx, directoryInvalidChannel, func(_ context.Context, payload []byte) {
					s.applyDirectoryInvalidation(payload)
				})
				if err != nil {
					unsubSess()
					return err
				}
				if err := res.Defer("accounts-cache-invalidation-unsub", func(context.Context) error {
					unsubDir()
					unsubSess()
					return nil
				}); err != nil {
					unsubDir()
					unsubSess()
					return err
				}
			}
			stopCh := make(chan struct{})
			doneCh := make(chan struct{})
			s.flusherMu.Lock()
			s.stopFlusher = stopCh
			s.flusherDone = doneCh
			s.flusherMu.Unlock()
			return tasks.Go("accounts-last-seen-flusher", false, func(taskCtx context.Context) error {
				defer close(doneCh)
				return s.runLastSeenFlusher(taskCtx, stopCh)
			})
		},
		Quiesce: func(ctx context.Context) error {
			s.flusherMu.Lock()
			stopCh := s.stopFlusher
			doneCh := s.flusherDone
			s.stopFlusher = nil
			s.flusherMu.Unlock()
			if stopCh != nil {
				close(stopCh)
			}
			if doneCh != nil {
				select {
				case <-doneCh:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			s.flushPendingLastSeen(ctx)
			return nil
		},
	}
}

func (s *Store) applySessionInvalidation(payload []byte) {
	var msg sessionInvalidationMsg
	if err := json.Unmarshal(payload, &msg); err != nil || msg.PurgeAll {
		if s.sessionCache != nil {
			s.sessionCache.Purge()
		}
		return
	}
	if msg.AccountID != "" {
		revAt := msg.RevokedAt
		if now := s.nowMillis(); now > revAt {
			revAt = now
		}
		s.markAccountRevoked(msg.AccountID, revAt)
	}
	if s.sessionCache == nil {
		return
	}
	for _, h := range msg.TokenHashes {
		if h != "" {
			s.sessionCache.Delete(h)
		}
	}
}

func (s *Store) applyDirectoryInvalidation(payload []byte) {
	var msg directoryInvalidationMsg
	if err := json.Unmarshal(payload, &msg); err != nil || msg.PurgeAll {
		if s.directoryCache != nil {
			s.directoryCache.Purge()
		}
		s.hasAnyAccount.Store(false)
		return
	}
	if msg.ResetHasAny {
		s.hasAnyAccount.Store(false)
	}
	if s.directoryCache == nil {
		return
	}
	if msg.AccountID != "" {
		s.directoryCache.Delete("id:" + msg.AccountID)
	}
	if msg.UID > 0 {
		s.directoryCache.Delete(uidCacheKey(msg.UID))
	}
	if msg.AccountID == "" && msg.UID <= 0 && !msg.ResetHasAny {
		s.directoryCache.Purge()
	}
}

func (s *Store) broadcastSessionInvalidation(msg sessionInvalidationMsg) {
	if s.broker == nil {
		return
	}
	if raw, err := json.Marshal(msg); err == nil {
		pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		// Best-effort cross-node revocation broadcast; local L1 cache is already evicted.
		_ = s.broker.Publish(pubCtx, sessionRevokedChannel, raw)
		cancel()
	}
}

func (s *Store) invalidateDirectoryEntry(accountID string, uid int64) {
	s.invalidateDirectoryEntryOpts(accountID, uid, false)
}

func (s *Store) invalidateDirectoryEntryOpts(accountID string, uid int64, resetHasAny bool) {
	if resetHasAny {
		s.hasAnyAccount.Store(false)
	}
	if s.directoryCache != nil {
		if accountID != "" {
			s.directoryCache.Delete("id:" + accountID)
		}
		if uid > 0 {
			s.directoryCache.Delete(uidCacheKey(uid))
		}
		if accountID == "" && uid <= 0 && !resetHasAny {
			s.directoryCache.Purge()
		}
	}
	if s.broker != nil {
		msg := directoryInvalidationMsg{
			AccountID:   accountID,
			UID:         uid,
			PurgeAll:    accountID == "" && uid <= 0 && !resetHasAny,
			ResetHasAny: resetHasAny,
		}
		if raw, err := json.Marshal(msg); err == nil {
			pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			// Best-effort cross-node directory invalidation; local L1 cache is already evicted.
			_ = s.broker.Publish(pubCtx, directoryInvalidChannel, raw)
			cancel()
		}
	}
}

func (s *Store) queueLastSeen(sessionID string, now int64) {
	if sessionID == "" {
		return
	}
	s.lastSeenMu.Lock()
	if s.pendingLastSeen == nil {
		s.pendingLastSeen = map[string]int64{}
	}
	// Bound memory even under massive session churn.
	if len(s.pendingLastSeen) < 4096 || s.pendingLastSeen[sessionID] != 0 {
		if prev := s.pendingLastSeen[sessionID]; now > prev {
			s.pendingLastSeen[sessionID] = now
		}
	}
	s.lastSeenMu.Unlock()
}

func (s *Store) runLastSeenFlusher(ctx context.Context, stopCh <-chan struct{}) error {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-stopCh:
			return nil
		case <-ticker.C:
			flushCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			s.flushPendingLastSeen(flushCtx)
			cancel()
		}
	}
}

func (s *Store) flushPendingLastSeen(ctx context.Context) {
	s.flushPendingDailyActive(ctx)
	s.lastSeenMu.Lock()
	if len(s.pendingLastSeen) == 0 {
		s.lastSeenMu.Unlock()
		return
	}
	batch := s.pendingLastSeen
	s.pendingLastSeen = map[string]int64{}
	s.lastSeenMu.Unlock()

	col, err := s.col(ColUserSessions)
	if err != nil {
		return
	}
	// Group by coarse timestamp bucket so multiple active sessions flush in one UpdateMany RTT.
	ids := make([]string, 0, len(batch))
	var maxTS int64
	for sid, ts := range batch {
		ids = append(ids, sid)
		if ts > maxTS {
			maxTS = ts
		}
	}
	// Chunk updates to stay well below SQLite's bind-parameter ceiling (999) and avoid silent drop.
	const maxChunk = 500
	for start := 0; start < len(ids); start += maxChunk {
		end := start + maxChunk
		if end > len(ids) {
			end = len(ids)
		}
		// rtt-guard:bounded chunks pending last-seen flush into fixed 500-ID batches to stay under bind parameter limits
		if _, err := col.UpdateMany(ctx,
			datastore.And(datastore.In("sessionId", ids[start:end]...), datastore.Eq("revokedAt", nil)),
			datastore.NewUpdate().Set("lastSeenAt", maxTS),
		); err != nil {
			// Best-effort telemetry; log warning instead of silent discard.
			slog.Default().Warn("session last-seen flush failed", "count", end-start, "error", err.Error())
		}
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
	if s.hasAnyAccount.Load() {
		return true, nil
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return false, err
	}
	var row struct {
		UUID string `json:"UUID"`
	}
	found, err := col.FindOne(ctx, datastore.All(), &row, datastore.WithOneProjection("UUID"))
	if err != nil {
		return false, err
	}
	if found {
		s.hasAnyAccount.Store(true)
	}
	return found, nil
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
	var prev struct {
		UID *int64 `json:"uid"`
	}
	found, err := col.FindOneAndUpdate(ctx, datastore.Eq("UUID", accountID), datastore.NewUpdate().Set("uid", desiredUID), &prev, datastore.WithReturnAfter(false))
	if err != nil {
		return err
	}
	if !found {
		return absentAccount{datastore.ErrNotFound}
	}
	oldUID := int64(0)
	if prev.UID != nil {
		oldUID = *prev.UID
	}
	datastore.AfterCommit(ctx, func() {
		if oldUID > 0 {
			s.invalidateDirectoryEntry(accountID, oldUID)
		}
		s.invalidateDirectoryEntry(accountID, desiredUID)
		s.invalidateAccountSessionsNow(context.Background(), accountID)
	})
	return nil
}

func (s *Store) InsertAccount(ctx context.Context, a api.Credentials) error {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return err
	}
	if err := col.Insert(ctx, document(a)); err != nil {
		return err
	}
	var uid int64
	if a.UID != nil {
		uid = *a.UID
	}
	datastore.AfterCommit(ctx, func() {
		s.invalidateDirectoryEntry(a.UUID, uid)
	})
	return nil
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
	var (
		hashes   []string
		purgeAll bool
		oldUID   int64
	)
	if err := st.WithinTx(ctx, func(txCtx context.Context) error {
		if s.sessionCache != nil || s.broker != nil {
			hashes, purgeAll = s.collectTokenHashes(txCtx, datastore.Eq("accountId", accountID))
		}
		var acct struct {
			UID *int64 `json:"uid"`
		}
		if found, qErr := st.Collection(ColUserAuths).FindOne(txCtx, datastore.Eq("UUID", accountID), &acct, datastore.WithOnePrimaryRead(), datastore.WithOneProjection("uid")); qErr == nil && found && acct.UID != nil {
			oldUID = *acct.UID
		}
		if _, err := st.Collection(ColUserSessions).DeleteMany(txCtx, datastore.Eq("accountId", accountID)); err != nil {
			return err
		}
		if _, err := st.Collection(ColFactorResetReceipts).DeleteMany(txCtx, datastore.Eq("accountId", accountID)); err != nil {
			return err
		}
		if _, err := st.Collection(ColUserDailyActivity).DeleteMany(txCtx, datastore.Eq("accountId", accountID)); err != nil {
			return err
		}
		if _, err := st.Collection(ColUserAuths).DeleteOne(txCtx, datastore.Eq("UUID", accountID)); err != nil {
			return err
		}
		datastore.AfterCommit(txCtx, func() {
			s.invalidateDirectoryEntryOpts(accountID, oldUID, true)
			s.evictAndBroadcastSessionsWithDisconnect(accountID, hashes, purgeAll, true)
		})
		return nil
	}); err != nil {
		return err
	}
	return nil
}
