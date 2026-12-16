package store

import (
	"context"
	"errors"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

type lifecycleDoc struct {
	UUID                  string `json:"UUID"`
	LifecycleState        string `json:"lifecycleState"`
	MemorializedAt        *int64 `json:"memorializedAt"`
	MemorialCommentPolicy string `json:"memorialCommentPolicy"`
}

func (d lifecycleDoc) toLifecycle() api.AccountLifecycle {
	state := d.LifecycleState
	if state == "" {
		state = access.LifecycleActive
	}
	var memorialAt int64
	if d.MemorializedAt != nil {
		memorialAt = *d.MemorializedAt
	}
	return api.AccountLifecycle{
		State:                 state,
		MemorializedAt:        memorialAt,
		MemorialCommentPolicy: d.MemorialCommentPolicy,
	}
}

type lifecycleView struct{ store *Store }

// Lifecycle returns the narrow read-only accounts.lifecycle@1.0.0 port.
func (s *Store) Lifecycle() api.Lifecycle { return lifecycleView{store: s} }

func (l lifecycleView) GetLifecycle(ctx context.Context, accountID string) (api.AccountLifecycle, bool, error) {
	if accountID == "" {
		return api.AccountLifecycle{}, false, nil
	}
	col, err := l.store.col(ColUserAuths)
	if err != nil {
		return api.AccountLifecycle{}, false, err
	}
	var row lifecycleDoc
	found, err := col.FindOne(ctx, datastore.Eq("UUID", accountID), &row)
	if err != nil || !found {
		return api.AccountLifecycle{}, false, err
	}
	return row.toLifecycle(), true, nil
}

func (l lifecycleView) BatchLifecycle(ctx context.Context, accountIDs []string) (map[string]api.AccountLifecycle, error) {
	out := make(map[string]api.AccountLifecycle, len(accountIDs))
	if len(accountIDs) == 0 {
		return out, nil
	}
	col, err := l.store.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[lifecycleDoc](ctx, col, datastore.In("UUID", accountIDs...))
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.UUID] = row.toLifecycle()
	}
	return out, nil
}

// RequestDeactivation atomically transitions an active account to deactivating, revokes all active
// sessions, and invalidates the L1 session cache.
func (s *Store) RequestDeactivation(ctx context.Context, accountID string, coolingOffDays int, now, scheduledDeletionAt int64) (api.DeactivationRecord, error) {
	if accountID == "" || coolingOffDays < 1 || coolingOffDays > 365 || scheduledDeletionAt <= now {
		return api.DeactivationRecord{}, errors.New("invalid deactivation request")
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return api.DeactivationRecord{}, err
	}
	filter := datastore.And(
		datastore.Eq("UUID", accountID),
		datastore.Or(
			datastore.Eq("lifecycleState", nil),
			datastore.Eq("lifecycleState", ""),
			datastore.Eq("lifecycleState", access.LifecycleActive),
		),
	)
	var updated document
	found, err := col.FindOneAndUpdate(ctx, filter,
		datastore.NewUpdate().
			Set("lifecycleState", access.LifecycleDeactivating).
			Set("deactivationRequestedAt", now).
			Set("coolingOffDays", coolingOffDays).
			Set("scheduledDeletionAt", scheduledDeletionAt).
			Set("editDateTime", now),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.DeactivationRecord{}, err
	}
	if !found {
		return api.DeactivationRecord{}, absentAccount{datastore.ErrNotFound}
	}
	if err := s.RevokeAllSessions(ctx, accountID, "", now); err != nil {
		s.invalidateAccountSessions(ctx, accountID)
		return api.DeactivationRecord{}, err
	}
	var uid int64
	if updated.UID != nil {
		uid = *updated.UID
	}
	return api.DeactivationRecord{
		AccountID:               updated.UUID,
		UID:                     uid,
		LifecycleState:          updated.LifecycleState,
		DeactivationRequestedAt: now,
		CoolingOffDays:          coolingOffDays,
		ScheduledDeletionAt:     scheduledDeletionAt,
	}, nil
}

// CancelDeactivation restores a deactivating account to active if still inside its cooling-off window.
func (s *Store) CancelDeactivation(ctx context.Context, accountID string, now int64) (bool, error) {
	if accountID == "" {
		return false, nil
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return false, err
	}
	matched, err := col.UpdateOne(ctx,
		datastore.And(
			datastore.Eq("UUID", accountID),
			datastore.Eq("lifecycleState", access.LifecycleDeactivating),
			datastore.Gt("scheduledDeletionAt", now),
		),
		datastore.NewUpdate().
			Set("lifecycleState", access.LifecycleActive).
			Set("editDateTime", now).
			Unset("deactivationRequestedAt").
			Unset("coolingOffDays").
			Unset("scheduledDeletionAt"),
	)
	if err != nil {
		return false, err
	}
	if matched != 1 {
		return false, nil
	}
	s.invalidateAccountSessions(ctx, accountID)
	return true, nil
}

// ListDueDeactivations returns account IDs whose cooling-off period has elapsed (scheduledDeletionAt <= now).
func (s *Store) ListDueDeactivations(ctx context.Context, now int64, limit int) ([]string, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[struct {
		UUID string `json:"UUID"`
	}](ctx, col,
		datastore.And(
			datastore.Eq("lifecycleState", access.LifecycleDeactivating),
			datastore.Lte("scheduledDeletionAt", now),
		),
		datastore.WithSort(datastore.Asc("scheduledDeletionAt")),
		datastore.WithLimit(int64(limit)),
	)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.UUID != "" {
			out = append(out, row.UUID)
		}
	}
	return out, nil
}

// FinalizeDeactivation atomically transitions a due deactivating account to anonymized,
// scrubs PII/credentials, and revokes all active sessions.
func (s *Store) FinalizeDeactivation(ctx context.Context, accountID string, now int64) (bool, error) {
	if accountID == "" {
		return false, nil
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return false, err
	}
	anonEmail := "deleted-" + accountID + "@anonymized.invalid"
	var prev struct {
		UID *int64 `json:"uid"`
	}
	found, err := col.FindOneAndUpdate(ctx,
		datastore.And(
			datastore.Eq("UUID", accountID),
			datastore.Eq("lifecycleState", access.LifecycleDeactivating),
			datastore.Lte("scheduledDeletionAt", now),
		),
		datastore.NewUpdate().
			Set("lifecycleState", access.LifecycleAnonymized).
			Set("email", anonEmail).
			Set("emailLowerCase", strings.ToLower(anonEmail)).
			Unset("enrollmentTokenHash").Unset("enrollmentExpiresAt").Set("passwordHashHash", "").
			Set("token", "").
			Set("editDateTime", now).
			Unset("passwordHint").
			Unset("deactivationRequestedAt").
			Unset("coolingOffDays").
			Unset("scheduledDeletionAt"),
		&prev,
		datastore.WithReturnAfter(false),
	)
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	var uid int64
	if prev.UID != nil {
		uid = *prev.UID
	}
	datastore.AfterCommit(ctx, func() {
		s.invalidateDirectoryEntry(accountID, uid)
	})
	if err := s.RevokeAllSessions(ctx, accountID, "", now); err != nil {
		s.invalidateAccountSessions(ctx, accountID)
		return true, err
	}
	return true, nil
}

// SetMemorialized marks a non-anonymized account as permanently protected memorial state
// and immediately revokes all active sessions.
func (s *Store) SetMemorialized(ctx context.Context, uid int64, reason, commentPolicy, _ string, now int64) (api.MemorialRecord, error) {
	if uid <= 0 {
		return api.MemorialRecord{}, errors.New("invalid uid")
	}
	switch commentPolicy {
	case api.MemorialCommentsOpen, api.MemorialCommentsFollowersOnly, api.MemorialCommentsClosed:
	default:
		return api.MemorialRecord{}, errors.New("invalid memorial comment policy")
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return api.MemorialRecord{}, err
	}
	var updated document
	found, err := col.FindOneAndUpdate(ctx,
		datastore.And(
			datastore.Eq("uid", uid),
			datastore.Or(
				datastore.Eq("lifecycleState", nil),
				datastore.Nin("lifecycleState", access.LifecycleAnonymized, access.LifecycleSoftDeleted),
			),
		),
		datastore.NewUpdate().
			Set("lifecycleState", access.LifecycleMemorialized).
			Set("memorializedAt", now).
			Set("memorialReason", strings.TrimSpace(reason)).
			Set("memorialCommentPolicy", commentPolicy).
			Set("editDateTime", now).
			Unset("deactivationRequestedAt").
			Unset("coolingOffDays").
			Unset("scheduledDeletionAt"),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.MemorialRecord{}, err
	}
	if !found {
		return api.MemorialRecord{}, absentAccount{datastore.ErrNotFound}
	}
	if err := s.RevokeAllSessions(ctx, updated.UUID, "", now); err != nil {
		s.invalidateAccountSessions(ctx, updated.UUID)
		return api.MemorialRecord{}, err
	}
	return toMemorialRecord(updated), nil
}

// ClearMemorialized restores a memorialized account back to active and invalidates session cache.
func (s *Store) ClearMemorialized(ctx context.Context, uid int64, _ string, now int64) (api.MemorialRecord, error) {
	if uid <= 0 {
		return api.MemorialRecord{}, errors.New("invalid uid")
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return api.MemorialRecord{}, err
	}
	var updated document
	found, err := col.FindOneAndUpdate(ctx,
		datastore.And(
			datastore.Eq("uid", uid),
			datastore.Eq("lifecycleState", access.LifecycleMemorialized),
		),
		datastore.NewUpdate().
			Set("lifecycleState", access.LifecycleActive).
			Set("editDateTime", now).
			Unset("memorializedAt").
			Unset("memorialReason").
			Unset("memorialCommentPolicy"),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.MemorialRecord{}, err
	}
	if !found {
		return api.MemorialRecord{}, absentAccount{datastore.ErrNotFound}
	}
	s.invalidateAccountSessions(ctx, updated.UUID)
	return toMemorialRecord(updated), nil
}

func toMemorialRecord(d document) api.MemorialRecord {
	var uid int64
	if d.UID != nil {
		uid = *d.UID
	}
	state := d.LifecycleState
	if state == "" {
		state = access.LifecycleActive
	}
	return api.MemorialRecord{
		AccountID:             d.UUID,
		UID:                   uid,
		LifecycleState:        state,
		MemorializedAt:        d.MemorializedAt,
		MemorialReason:        d.MemorialReason,
		MemorialCommentPolicy: d.MemorialCommentPolicy,
	}
}

func toSoftDeleteRecord(d document) api.SoftDeleteRecord {
	var uid int64
	if d.UID != nil {
		uid = *d.UID
	}
	state := d.LifecycleState
	if state == "" {
		state = access.LifecycleActive
	}
	return api.SoftDeleteRecord{
		AccountID:        d.UUID,
		UID:              uid,
		LifecycleState:   state,
		DeletedAt:        d.DeletedAt,
		DeletedBy:        d.DeletedBy,
		DeleteReason:     d.DeleteReason,
		ScheduledPurgeAt: d.ScheduledPurgeAt,
	}
}

// SoftDeleteAccount transitions a non-memorialized, non-anonymized, non-soft-deleted account
// into lifecycleState="soft_deleted", revokes all active sessions, and broadcasts disconnect.
func (s *Store) SoftDeleteAccount(ctx context.Context, uid int64, reason, actorID string, now int64, scheduledPurgeAt *int64) (api.SoftDeleteRecord, error) {
	if uid <= 0 {
		return api.SoftDeleteRecord{}, errors.New("invalid uid")
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return api.SoftDeleteRecord{}, err
	}
	upd := datastore.NewUpdate().
		Set("lifecycleState", access.LifecycleSoftDeleted).
		Set("deletedAt", now).
		Set("deletedBy", strings.TrimSpace(actorID)).
		Set("deleteReason", strings.TrimSpace(reason)).
		Set("editDateTime", now).
		Unset("deactivationRequestedAt").
		Unset("coolingOffDays").
		Unset("scheduledDeletionAt")
	if scheduledPurgeAt != nil && *scheduledPurgeAt > 0 {
		upd = upd.Set("scheduledPurgeAt", *scheduledPurgeAt)
	} else {
		upd = upd.Unset("scheduledPurgeAt")
	}
	var updated document
	found, err := col.FindOneAndUpdate(ctx,
		datastore.And(
			datastore.Eq("uid", uid),
			datastore.Or(
				datastore.Eq("lifecycleState", nil),
				datastore.Nin("lifecycleState", access.LifecycleSoftDeleted, access.LifecycleAnonymized, access.LifecycleMemorialized),
			),
		),
		upd,
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.SoftDeleteRecord{}, err
	}
	if !found {
		return api.SoftDeleteRecord{}, absentAccount{datastore.ErrNotFound}
	}
	datastore.AfterCommit(ctx, func() {
		s.invalidateDirectoryEntry(updated.UUID, uid)
	})
	if err := s.RevokeAllSessions(ctx, updated.UUID, "", now); err != nil {
		s.invalidateAccountSessions(ctx, updated.UUID)
		return api.SoftDeleteRecord{}, err
	}
	return toSoftDeleteRecord(updated), nil
}

// RestoreSoftDeletedAccount restores a soft-deleted account back to active state and evicts caches.
func (s *Store) RestoreSoftDeletedAccount(ctx context.Context, uid int64, _ string, now int64) (api.SoftDeleteRecord, error) {
	if uid <= 0 {
		return api.SoftDeleteRecord{}, errors.New("invalid uid")
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return api.SoftDeleteRecord{}, err
	}
	var updated document
	found, err := col.FindOneAndUpdate(ctx,
		datastore.And(
			datastore.Eq("uid", uid),
			datastore.Eq("lifecycleState", access.LifecycleSoftDeleted),
		),
		datastore.NewUpdate().
			Set("lifecycleState", access.LifecycleActive).
			Set("editDateTime", now).
			Unset("deletedAt").
			Unset("deletedBy").
			Unset("deleteReason").
			Unset("scheduledPurgeAt"),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.SoftDeleteRecord{}, err
	}
	if !found {
		return api.SoftDeleteRecord{}, absentAccount{datastore.ErrNotFound}
	}
	datastore.AfterCommit(ctx, func() {
		s.invalidateDirectoryEntry(updated.UUID, uid)
	})
	s.invalidateAccountSessions(ctx, updated.UUID)
	return toSoftDeleteRecord(updated), nil
}

// HardDeleteAccount physically removes user-auths and all account-owned authentication/activity
// records after cross-domain cleanup hooks have completed.
func (s *Store) HardDeleteAccount(ctx context.Context, accountID string, uid int64) error {
	if strings.TrimSpace(accountID) == "" {
		return errors.New("invalid account id")
	}
	return s.DeleteAccountByUUID(ctx, accountID)
}

// ListDueSoftDeletePurges returns soft-deleted accounts whose scheduledPurgeAt has elapsed.
func (s *Store) ListDueSoftDeletePurges(ctx context.Context, now int64, limit int) ([]api.Credentials, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[document](ctx, col,
		datastore.And(
			datastore.Eq("lifecycleState", access.LifecycleSoftDeleted),
			datastore.Gt("scheduledPurgeAt", int64(0)),
			datastore.Lte("scheduledPurgeAt", now),
		),
		datastore.WithSort(datastore.Asc("scheduledPurgeAt")),
		datastore.WithLimit(int64(limit)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.Credentials, 0, len(rows))
	for _, r := range rows {
		out = append(out, api.Credentials(r))
	}
	return out, nil
}

// MarkCleanupCompleted records that all accounts.cleanup@1 hooks succeeded for an anonymized account.
func (s *Store) MarkCleanupCompleted(ctx context.Context, accountID string, now int64) error {
	if strings.TrimSpace(accountID) == "" {
		return nil
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return err
	}
	_, err = col.UpdateOne(ctx, datastore.Eq("UUID", accountID), datastore.NewUpdate().Set("cleanupCompletedAt", now))
	return err
}

// ListPendingAnonymizationCleanup returns anonymized accounts whose cleanup hooks failed on a prior attempt.
func (s *Store) ListPendingAnonymizationCleanup(ctx context.Context, limit int) ([]string, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[struct {
		UUID string `json:"UUID"`
	}](ctx, col,
		datastore.And(
			datastore.Eq("lifecycleState", access.LifecycleAnonymized),
			datastore.Or(
				datastore.Eq("cleanupCompletedAt", nil),
				datastore.Lte("cleanupCompletedAt", int64(0)),
			),
		),
		datastore.WithLimit(int64(limit)),
		datastore.WithProjection("UUID"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.UUID != "" {
			out = append(out, r.UUID)
		}
	}
	return out, nil
}

// CountActiveSuperAdmins returns the number of non-deleted, non-anonymized accounts holding super_admin.
func (s *Store) CountActiveSuperAdmins(ctx context.Context) (int64, error) {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return 0, err
	}
	return col.Count(ctx,
		datastore.And(
			datastore.ArrayContains("roles", "super_admin"),
			datastore.Nin("lifecycleState", access.LifecycleSoftDeleted, access.LifecycleAnonymized),
		),
	)
}

// RecycleBinCounts computes total soft-deleted, expired (scheduledPurgeAt <= now), and expiring-soon counts.
func (s *Store) RecycleBinCounts(ctx context.Context, now, expiringBefore int64) (total, expired, expiringSoon int64, err error) {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return 0, 0, 0, err
	}
	total, err = col.Count(ctx, datastore.Eq("lifecycleState", access.LifecycleSoftDeleted))
	if err != nil {
		return 0, 0, 0, err
	}
	expired, err = col.Count(ctx, datastore.And(
		datastore.Eq("lifecycleState", access.LifecycleSoftDeleted),
		datastore.Gt("scheduledPurgeAt", int64(0)),
		datastore.Lte("scheduledPurgeAt", now),
	))
	if err != nil {
		return 0, 0, 0, err
	}
	expiringSoon, err = col.Count(ctx, datastore.And(
		datastore.Eq("lifecycleState", access.LifecycleSoftDeleted),
		datastore.Gt("scheduledPurgeAt", now),
		datastore.Lte("scheduledPurgeAt", expiringBefore),
	))
	if err != nil {
		return 0, 0, 0, err
	}
	return total, expired, expiringSoon, nil
}

// CountActiveSessions returns the number of non-revoked, unexpired sessions for an account.
func (s *Store) CountActiveSessions(ctx context.Context, accountID string, now int64) (int64, error) {
	if strings.TrimSpace(accountID) == "" {
		return 0, nil
	}
	col, err := s.col(ColUserSessions)
	if err != nil {
		return 0, err
	}
	return col.Count(ctx, datastore.And(
		datastore.Eq("accountId", accountID),
		datastore.Eq("revokedAt", nil),
		datastore.Gt("expiresAt", now),
	))
}
