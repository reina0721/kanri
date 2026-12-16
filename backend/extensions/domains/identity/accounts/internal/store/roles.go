package store

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

// SetRoles updates an account's RBAC roles atomically.
// Always invalidates session cache; force-revokes all active sessions whenever any
// previously granted role is removed (demotion / role revocation).
func (s *Store) SetRoles(ctx context.Context, accountID string, roles []string, now int64) error {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return absentAccount{datastore.ErrNotFound}
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	var (
		revoked bool
		prevUID int64
	)
	write := func(opCtx context.Context) error {
		col := st.Collection(ColUserAuths)
		var prev struct {
			Roles []string `json:"roles"`
			UID   *int64   `json:"uid"`
		}
		found, err := col.FindOneAndUpdate(opCtx,
			datastore.Eq("UUID", accountID),
			datastore.NewUpdate().Set("roles", roles).Set("editDateTime", now),
			&prev,
			datastore.WithReturnAfter(false),
		)
		if err != nil {
			return err
		}
		if !found {
			return absentAccount{datastore.ErrNotFound}
		}
		if prev.UID != nil {
			prevUID = *prev.UID
		}
		revoked = roleRevoked(prev.Roles, roles)
		// Always evict directory cache (id + uid) after commit so demoted roles cannot survive in L1.
		datastore.AfterCommit(opCtx, func() {
			s.invalidateDirectoryEntry(accountID, prevUID)
		})
		if revoked {
			return s.RevokeAllSessions(opCtx, accountID, "", now)
		}
		s.invalidateAccountSessions(opCtx, accountID)
		return nil
	}
	if st.InTx(ctx) {
		if err := write(ctx); err != nil {
			return err
		}
	} else {
		if err := st.WithinTx(ctx, write); err != nil {
			return err
		}
	}
	return nil
}

func roleRevoked(oldRoles, newRoles []string) bool {
	for _, oldRole := range oldRoles {
		if !slices.Contains(newRoles, oldRole) {
			return true
		}
	}
	return false
}

// SetRestriction applies a timed or permanent mute/ban to an account by UID.
// Banned accounts have all active sessions immediately revoked; muted accounts
// have their session cache invalidated so active tokens observe mutedUntil immediately.
func (s *Store) SetRestriction(ctx context.Context, uid int64, state string, until *int64, reason, actorID string, now int64) (api.RestrictedAccount, error) {
	if uid <= 0 || (state != "muted" && state != "banned") {
		return api.RestrictedAccount{}, errors.New("invalid restriction input")
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return api.RestrictedAccount{}, err
	}
	upd := datastore.NewUpdate().
		Set("restrictionState", state).
		Set("restrictionReason", strings.TrimSpace(reason)).
		Set("restrictedAt", now).
		Set("restrictedBy", actorID).
		Set("editDateTime", now)
	if state == "banned" {
		if until != nil && *until > 0 {
			upd = upd.Set("bannedUntil", *until)
		} else {
			upd = upd.Set("bannedUntil", int64(0))
		}
		upd = upd.Unset("mutedUntil")
	} else {
		if until != nil && *until > 0 {
			upd = upd.Set("mutedUntil", *until)
		} else {
			upd = upd.Set("mutedUntil", int64(0))
		}
		upd = upd.Unset("bannedUntil")
	}
	var updated document
	found, err := col.FindOneAndUpdate(ctx,
		datastore.Eq("uid", uid),
		upd,
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.RestrictedAccount{}, err
	}
	if !found {
		return api.RestrictedAccount{}, absentAccount{datastore.ErrNotFound}
	}
	s.invalidateDirectoryEntry(updated.UUID, uid)
	if state == "banned" {
		if err := s.RevokeAllSessions(ctx, updated.UUID, "", now); err != nil {
			// Account is already banned in DB; still evict local & remote session caches fail-closed.
			s.invalidateAccountSessions(ctx, updated.UUID)
			return api.RestrictedAccount{}, err
		}
	} else {
		s.invalidateAccountSessions(ctx, updated.UUID)
	}
	return toRestrictedAccount(updated), nil
}

// ClearRestriction lifts any active mute/ban on an account by UID and invalidates its session cache.
func (s *Store) ClearRestriction(ctx context.Context, uid int64, actorID string, now int64) (api.RestrictedAccount, error) {
	if uid <= 0 {
		return api.RestrictedAccount{}, errors.New("invalid uid")
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return api.RestrictedAccount{}, err
	}
	var updated document
	found, err := col.FindOneAndUpdate(ctx,
		datastore.Eq("uid", uid),
		datastore.NewUpdate().
			Set("restrictionState", "active").
			Set("restrictedBy", actorID).
			Set("editDateTime", now).
			Unset("mutedUntil").
			Unset("bannedUntil").
			Unset("restrictionReason").
			Unset("restrictedAt"),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.RestrictedAccount{}, err
	}
	if !found {
		return api.RestrictedAccount{}, absentAccount{datastore.ErrNotFound}
	}
	s.invalidateDirectoryEntry(updated.UUID, uid)
	s.invalidateAccountSessions(ctx, updated.UUID)
	return toRestrictedAccount(updated), nil
}

// ListRestricted lists currently active muted/banned accounts (excluding expired restrictions).
func (s *Store) ListRestricted(ctx context.Context, state string, page, pageSize int, now int64) ([]api.RestrictedAccount, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return nil, 0, err
	}
	activeBan := datastore.And(
		datastore.Eq("restrictionState", "banned"),
		datastore.Or(
			datastore.Eq("bannedUntil", nil),
			datastore.Lte("bannedUntil", int64(0)),
			datastore.Gt("bannedUntil", now),
		),
	)
	activeMute := datastore.And(
		datastore.Eq("restrictionState", "muted"),
		datastore.Or(
			datastore.Eq("mutedUntil", nil),
			datastore.Lte("mutedUntil", int64(0)),
			datastore.Gt("mutedUntil", now),
		),
	)
	var filter datastore.Filter
	switch state {
	case "banned":
		filter = activeBan
	case "muted":
		filter = activeMute
	default:
		filter = datastore.Or(activeBan, activeMute)
	}
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []api.RestrictedAccount{}, 0, nil
	}
	rows, err := datastore.FindAll[document](ctx, col, filter,
		datastore.WithSort(datastore.Desc("restrictedAt"), datastore.Asc("uid")),
		datastore.WithSkip(int64(page-1)*int64(pageSize)),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.RestrictedAccount, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRestrictedAccount(row))
	}
	return out, total, nil
}

// GetRestriction returns restriction metadata for a single account (consumed by pats hydration).
func (s *Store) GetRestriction(ctx context.Context, accountID string) (api.RestrictedAccount, bool, error) {
	if accountID == "" {
		return api.RestrictedAccount{}, false, nil
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return api.RestrictedAccount{}, false, err
	}
	var doc document
	found, err := col.FindOne(ctx, datastore.Eq("UUID", accountID), &doc)
	if err != nil || !found {
		return api.RestrictedAccount{}, false, err
	}
	return toRestrictedAccount(doc), true, nil
}

// RecordFailedLogin increments the failed login counter and locks the account when maxAttempts is reached.
func (s *Store) RecordFailedLogin(ctx context.Context, accountID string, maxAttempts int, lockDurationMs, now int64) (int, *int64, error) {
	if accountID == "" || maxAttempts <= 0 {
		return 0, nil, nil
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return 0, nil, err
	}
	var updated document
	found, err := col.FindOneAndUpdate(
		ctx,
		datastore.Eq("UUID", accountID),
		datastore.NewUpdate().Inc("failedLoginCount", int64(1)).Set("editDateTime", now),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil || !found {
		return 0, nil, err
	}
	if updated.FailedLoginCount >= maxAttempts {
		until := now + lockDurationMs
		if _, err := col.UpdateOne(ctx,
			datastore.Eq("UUID", accountID),
			datastore.NewUpdate().Set("lockedUntil", until).Set("editDateTime", now),
		); err != nil {
			return updated.FailedLoginCount, nil, err
		}
		s.invalidateAccountSessions(ctx, accountID)
		return updated.FailedLoginCount, &until, nil
	}
	return updated.FailedLoginCount, updated.LockedUntil, nil
}

// ResetFailedLogins clears failed login counters and temporary lockouts after successful authentication.
func (s *Store) ResetFailedLogins(ctx context.Context, accountID string, now int64) error {
	if accountID == "" {
		return nil
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return err
	}
	_, err = col.UpdateOne(ctx,
		datastore.Eq("UUID", accountID),
		datastore.NewUpdate().Set("failedLoginCount", 0).Unset("lockedUntil").Set("editDateTime", now),
	)
	return err
}

// UnlockAccountByUID clears temporary failed-login lockout for an employee account.
func (s *Store) UnlockAccountByUID(ctx context.Context, uid int64, now int64) (string, error) {
	if uid <= 0 {
		return "", absentAccount{datastore.ErrNotFound}
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return "", err
	}
	var updated document
	found, err := col.FindOneAndUpdate(ctx,
		datastore.Eq("uid", uid),
		datastore.NewUpdate().Set("failedLoginCount", 0).Unset("lockedUntil").Set("editDateTime", now),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return "", err
	}
	if !found {
		return "", absentAccount{datastore.ErrNotFound}
	}
	return updated.UUID, nil
}

func toRestrictedAccount(d document) api.RestrictedAccount {
	var uid int64
	if d.UID != nil {
		uid = *d.UID
	}
	return api.RestrictedAccount{
		AccountID:         d.UUID,
		UID:               uid,
		Email:             d.Email,
		Roles:             d.Roles,
		RestrictionState:  d.RestrictionState,
		MutedUntil:        d.MutedUntil,
		BannedUntil:       d.BannedUntil,
		RestrictionReason: d.RestrictionReason,
		RestrictedAt:      d.RestrictedAt,
	}
}
