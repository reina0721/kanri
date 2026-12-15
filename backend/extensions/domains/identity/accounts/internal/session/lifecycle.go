package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
)

const (
	DefaultCoolingOffDays       = 14
	MinCoolingOffDays           = 7
	MaxCoolingOffDays           = 30
	JobKindFinalizeDeactivation = "accounts.finalize-deactivation"
	JobKindDeactivationSweep    = "accounts.deactivation-sweep"
)

// DeactivationDedupeKey returns the stable job deduplication key for an account's scheduled anonymization.
func DeactivationDedupeKey(accountID string) string {
	return "accounts:finalize-deactivation:" + accountID
}

type DeactivationStatus uint8

const (
	DeactivationFailed DeactivationStatus = iota
	DeactivationScheduled
	DeactivationInvalidInput
	DeactivationPasswordTooLong
	DeactivationPasswordInvalid
	DeactivationAlreadyActive
	DeactivationMemorialized
	DeactivationLegalHold
)

var (
	ErrCannotDeleteSelf        = errors.New("cannot delete own account")
	ErrLastSuperAdmin          = errors.New("cannot delete last super_admin")
	ErrAccountMemorialized     = errors.New("account is memorialized")
	ErrAlreadySoftDeleted      = errors.New("account is already soft-deleted")
	ErrNotSoftDeleted          = errors.New("account is not soft-deleted")
	ErrHardDeleteDisabled      = errors.New("admin hard delete is disabled")
	ErrSoftDeleteRequired      = errors.New("account must be soft-deleted before hard delete")
	ErrLegalHoldActive         = errors.New("account is protected by an active legal hold")
	ErrConfirmUsernameMismatch = errors.New("confirmation username does not match target account")
	ErrCleanupFailed           = errors.New("account cleanup hooks failed")
)

type DeactivationOutcome struct {
	Status DeactivationStatus
	Record api.DeactivationRecord
	Cause  error
}

type finalizeJobPayload struct {
	AccountID string `json:"accountId"`
}

// RequestDeactivation transitions an active account into a configurable cooling-off freeze,
// immediately revokes all active sessions, and enqueues a delayed anonymization job.
func (s *Accounts) RequestDeactivation(ctx context.Context, principal access.Principal, password string, coolingOffDays int) DeactivationOutcome {
	event := audit.Event{
		Action:  audit.Define("accounts.deactivation.request"),
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("account", principal.AccountID),
		Outcome: audit.Denied,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()

	if password == "" {
		return DeactivationOutcome{Status: DeactivationInvalidInput}
	}
	if len(password) > credentials.MaxPasswordBytes {
		return DeactivationOutcome{Status: DeactivationPasswordTooLong}
	}
	policy := credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	if coolingOffDays == 0 {
		coolingOffDays = policy.DeactivationCoolingOffDefaultDays
	}
	if coolingOffDays < policy.DeactivationCoolingOffMinDays || coolingOffDays > policy.DeactivationCoolingOffMaxDays {
		return DeactivationOutcome{Status: DeactivationInvalidInput}
	}
	record, err := s.Store.ByAccountID(ctx, principal.AccountID)
	if err != nil {
		event.Outcome = audit.Failed
		return DeactivationOutcome{Status: DeactivationFailed, Cause: err}
	}
	if record.IsMemorialized() {
		return DeactivationOutcome{Status: DeactivationMemorialized}
	}
	if record.IsDeactivating() {
		return DeactivationOutcome{Status: DeactivationAlreadyActive}
	}
	if record.IsAnonymized() || record.IsSoftDeleted() {
		return DeactivationOutcome{Status: DeactivationInvalidInput}
	}
	if s.Retention != nil {
		res, rErr := s.Retention.CheckAllowed(ctx, RetentionCheckInput{
			OwnerAccountID: principal.AccountID,
			Operation:      "purge",
			ActorIsAdmin:   false,
		})
		if rErr != nil {
			event.Outcome = audit.Failed
			return DeactivationOutcome{Status: DeactivationFailed, Cause: rErr}
		}
		if !res.Allowed {
			return DeactivationOutcome{Status: DeactivationLegalHold}
		}
	}
	if err := s.Passwords.Compare(ctx, record.Password, password); err != nil {
		if fault.Is(err, credentials.ErrPasswordMismatch) {
			return DeactivationOutcome{Status: DeactivationPasswordInvalid}
		}
		event.Outcome = audit.Failed
		return DeactivationOutcome{Status: DeactivationFailed, Cause: err}
	}
	lmStore, ok := s.Store.(api.LifecycleManagerStore)
	if !ok {
		event.Outcome = audit.Failed
		return DeactivationOutcome{Status: DeactivationFailed, Cause: errors.New("lifecycle store unavailable")}
	}
	now := clock.Now(s.Clock).UnixMilli()
	scheduledDeletionAt := now + int64(coolingOffDays)*int64(24*time.Hour/time.Millisecond)
	event.Outcome = audit.Unconfirmed
	res, err := lmStore.RequestDeactivation(ctx, principal.AccountID, coolingOffDays, now, scheduledDeletionAt)
	if err != nil {
		if api.IsMissing(err) {
			event.Outcome = audit.Denied
			return DeactivationOutcome{Status: DeactivationAlreadyActive}
		}
		event.Outcome = audit.WriteFailure(err)
		return DeactivationOutcome{Status: DeactivationFailed, Cause: err}
	}
	if s.Enqueuer != nil {
		payload, marshalErr := json.Marshal(finalizeJobPayload{AccountID: principal.AccountID})
		if marshalErr == nil {
			_, _ = s.Enqueuer.Enqueue(ctx, jobs.Request{ // best-effort delayed enqueue; recurring 15m sweep guarantees eventual anonymization
				Queue:       jobs.QueueGeneral,
				Kind:        JobKindFinalizeDeactivation,
				DedupeKey:   DeactivationDedupeKey(principal.AccountID),
				Payload:     payload,
				RunAt:       time.UnixMilli(scheduledDeletionAt).UTC(),
				MaxAttempts: 5,
			})
		}
	}
	event.Outcome = audit.Succeeded
	return DeactivationOutcome{Status: DeactivationScheduled, Record: res}
}

// Memorialize marks a user account as permanently protected memorial state and revokes all sessions.
func (s *Accounts) Memorialize(ctx context.Context, actor access.Principal, uid int64, reason, commentPolicy string) (api.MemorialRecord, error) {
	if uid <= 0 || utf8.RuneCountInString(strings.TrimSpace(reason)) > 300 {
		return api.MemorialRecord{}, ErrInvalidPolicyInput
	}
	commentPolicy = strings.ToLower(strings.TrimSpace(commentPolicy))
	if commentPolicy == "" {
		commentPolicy = api.MemorialCommentsClosed
	}
	switch commentPolicy {
	case api.MemorialCommentsOpen, api.MemorialCommentsFollowersOnly, api.MemorialCommentsClosed:
	default:
		return api.MemorialRecord{}, ErrInvalidPolicyInput
	}
	event := audit.Event{
		Action:  audit.Define("accounts.memorialize"),
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.UID(uid),
		Outcome: audit.Unconfirmed,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()
	lmStore, ok := s.Store.(api.LifecycleManagerStore)
	if !ok {
		event.Outcome = audit.Failed
		return api.MemorialRecord{}, errors.New("lifecycle store unavailable")
	}
	res, err := lmStore.SetMemorialized(ctx, uid, reason, commentPolicy, actor.AccountID, clock.Now(s.Clock).UnixMilli())
	if err != nil {
		if api.IsMissing(err) {
			event.Outcome = audit.Denied
		} else {
			event.Outcome = audit.WriteFailure(err)
		}
		return api.MemorialRecord{}, err
	}
	event.Outcome = audit.Succeeded
	return res, nil
}

// Unmemorialize restores a memorialized user account back to active state.
func (s *Accounts) Unmemorialize(ctx context.Context, actor access.Principal, uid int64) (api.MemorialRecord, error) {
	if uid <= 0 {
		return api.MemorialRecord{}, ErrInvalidPolicyInput
	}
	event := audit.Event{
		Action:  audit.Define("accounts.unmemorialize"),
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.UID(uid),
		Outcome: audit.Unconfirmed,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()
	lmStore, ok := s.Store.(api.LifecycleManagerStore)
	if !ok {
		event.Outcome = audit.Failed
		return api.MemorialRecord{}, errors.New("lifecycle store unavailable")
	}
	res, err := lmStore.ClearMemorialized(ctx, uid, actor.AccountID, clock.Now(s.Clock).UnixMilli())
	if err != nil {
		if api.IsMissing(err) {
			event.Outcome = audit.Denied
		} else {
			event.Outcome = audit.WriteFailure(err)
		}
		return api.MemorialRecord{}, err
	}
	event.Outcome = audit.Succeeded
	return res, nil
}

func isSuperAdminRoles(roles []string) bool {
	for _, r := range roles {
		if strings.TrimSpace(r) == "super_admin" {
			return true
		}
	}
	return false
}

// AdminSoftDelete marks an employee account as soft_deleted, revokes all active sessions,
// disconnects live realtime streams, runs reversible-safe OnSoftDelete cleanup hooks, and audits.
func (s *Accounts) AdminSoftDelete(ctx context.Context, actor access.Principal, uid int64, reason string) (api.SoftDeleteRecord, error) {
	trimmedReason := strings.TrimSpace(reason)
	if uid <= 0 || utf8.RuneCountInString(trimmedReason) > 300 {
		return api.SoftDeleteRecord{}, ErrInvalidPolicyInput
	}
	event := audit.Event{
		Action:  audit.Define("accounts.admin_soft_delete"),
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.UID(uid),
		Outcome: audit.Denied,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()

	if actor.UID > 0 && actor.UID == uid {
		return api.SoftDeleteRecord{}, ErrCannotDeleteSelf
	}
	uidLookup, ok := s.Store.(api.UIDAccountLookup)
	lmAdmin, okAdmin := s.Store.(api.LifecycleAdminStore)
	if !ok || !okAdmin {
		event.Outcome = audit.Failed
		return api.SoftDeleteRecord{}, errors.New("lifecycle admin store unavailable")
	}
	target, err := uidLookup.ByUID(ctx, uid)
	if err != nil {
		if !api.IsMissing(err) {
			event.Outcome = audit.Failed
		}
		return api.SoftDeleteRecord{}, err
	}
	if target.UUID == actor.AccountID {
		return api.SoftDeleteRecord{}, ErrCannotDeleteSelf
	}
	event.Object = audit.Ref("account", target.UUID)
	if target.IsAnonymized() {
		return api.SoftDeleteRecord{}, api.MissingError()
	}
	if target.IsMemorialized() {
		return api.SoftDeleteRecord{}, ErrAccountMemorialized
	}
	if target.IsSoftDeleted() {
		return api.SoftDeleteRecord{}, ErrAlreadySoftDeleted
	}
	if isSuperAdminRoles(target.Roles) {
		saCount, cErr := lmAdmin.CountActiveSuperAdmins(ctx)
		if cErr != nil {
			event.Outcome = audit.Failed
			return api.SoftDeleteRecord{}, cErr
		}
		if saCount <= 1 {
			return api.SoftDeleteRecord{}, ErrLastSuperAdmin
		}
	}
	policy := credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	now := clock.Now(s.Clock).UnixMilli()
	var scheduledPurgeAt *int64
	if policy.SoftDeleteRetentionDays > 0 {
		ts := now + int64(policy.SoftDeleteRetentionDays)*int64(24*time.Hour/time.Millisecond)
		scheduledPurgeAt = &ts
	}
	event.Outcome = audit.Unconfirmed
	res, err := lmAdmin.SoftDeleteAccount(ctx, uid, trimmedReason, actor.AccountID, now, scheduledPurgeAt)
	if err != nil {
		if api.IsMissing(err) {
			event.Outcome = audit.Denied
		} else {
			event.Outcome = audit.WriteFailure(err)
		}
		return api.SoftDeleteRecord{}, err
	}
	if s.Enqueuer != nil {
		// Best-effort cancel of any prior self-deactivation job; soft_deleted state already overrides it.
		_ = s.Enqueuer.CancelByDedupe(ctx, DeactivationDedupeKey(res.AccountID))
	}
	if s.LifecycleExec != nil {
		// Best-effort reversible isolation (PAT/sync/locks); sessionguard already blocks soft_deleted principals fail-closed.
		_ = s.LifecycleExec.RunSoftDeleteHooks(ctx, res.AccountID)
	}
	event.Outcome = audit.Succeeded
	return res, nil
}

// AdminRestore restores a soft-deleted account back to active state with its original profile,
// teams, roles, and ACLs intact.
func (s *Accounts) AdminRestore(ctx context.Context, actor access.Principal, uid int64) (api.SoftDeleteRecord, error) {
	if uid <= 0 {
		return api.SoftDeleteRecord{}, ErrInvalidPolicyInput
	}
	event := audit.Event{
		Action:  audit.Define("accounts.admin_restore"),
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.UID(uid),
		Outcome: audit.Denied,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()

	uidLookup, ok := s.Store.(api.UIDAccountLookup)
	lmAdmin, okAdmin := s.Store.(api.LifecycleAdminStore)
	if !ok || !okAdmin {
		event.Outcome = audit.Failed
		return api.SoftDeleteRecord{}, errors.New("lifecycle admin store unavailable")
	}
	target, err := uidLookup.ByUID(ctx, uid)
	if err != nil {
		if !api.IsMissing(err) {
			event.Outcome = audit.Failed
		}
		return api.SoftDeleteRecord{}, err
	}
	event.Object = audit.Ref("account", target.UUID)
	if !target.IsSoftDeleted() {
		return api.SoftDeleteRecord{}, ErrNotSoftDeleted
	}
	event.Outcome = audit.Unconfirmed
	res, err := lmAdmin.RestoreSoftDeletedAccount(ctx, uid, actor.AccountID, clock.Now(s.Clock).UnixMilli())
	if err != nil {
		if api.IsMissing(err) {
			event.Outcome = audit.Denied
			return api.SoftDeleteRecord{}, ErrNotSoftDeleted
		}
		event.Outcome = audit.WriteFailure(err)
		return api.SoftDeleteRecord{}, err
	}
	event.Outcome = audit.Succeeded
	return res, nil
}

// AdminHardDelete irreversibly purges an employee account and all domain-owned private records
// while enforcing dynamic policy gates, Legal Hold protection, self/last-super-admin guards,
// and atomic cleanup-before-delete ordering.
func (s *Accounts) AdminHardDelete(ctx context.Context, actor access.Principal, uid int64, reason, confirmUsername string) (api.HardDeleteResult, error) {
	trimmedReason := strings.TrimSpace(reason)
	if uid <= 0 || utf8.RuneCountInString(trimmedReason) > 300 {
		return api.HardDeleteResult{}, ErrInvalidPolicyInput
	}
	event := audit.Event{
		Action:  audit.Define("accounts.admin_hard_delete"),
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.UID(uid),
		Outcome: audit.Denied,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()

	policy := credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	if !policy.AllowAdminHardDelete {
		return api.HardDeleteResult{}, ErrHardDeleteDisabled
	}
	if actor.UID > 0 && actor.UID == uid {
		return api.HardDeleteResult{}, ErrCannotDeleteSelf
	}
	uidLookup, ok := s.Store.(api.UIDAccountLookup)
	lmAdmin, okAdmin := s.Store.(api.LifecycleAdminStore)
	if !ok || !okAdmin {
		event.Outcome = audit.Failed
		return api.HardDeleteResult{}, errors.New("lifecycle admin store unavailable")
	}
	target, err := uidLookup.ByUID(ctx, uid)
	if err != nil {
		if !api.IsMissing(err) {
			event.Outcome = audit.Failed
		}
		return api.HardDeleteResult{}, err
	}
	if target.UUID == actor.AccountID {
		return api.HardDeleteResult{}, ErrCannotDeleteSelf
	}
	event.Object = audit.Ref("account", target.UUID)
	if target.IsMemorialized() {
		return api.HardDeleteResult{}, ErrAccountMemorialized
	}
	if policy.RequireSoftDeleteBeforeHardDelete && !target.IsSoftDeleted() && !target.IsAnonymized() {
		return api.HardDeleteResult{}, ErrSoftDeleteRequired
	}
	if s.ProfileCards != nil {
		cards, cErr := s.ProfileCards.BatchByAccountIDs(ctx, []string{target.UUID})
		if cErr != nil {
			event.Outcome = audit.Failed
			return api.HardDeleteResult{}, cErr
		}
		if card, exists := cards[target.UUID]; exists && card.Username != "" {
			wantUser := strings.TrimSpace(confirmUsername)
			if wantUser == "" || !strings.EqualFold(card.Username, wantUser) {
				return api.HardDeleteResult{}, ErrConfirmUsernameMismatch
			}
		}
	}
	if !target.IsSoftDeleted() && !target.IsAnonymized() && isSuperAdminRoles(target.Roles) {
		saCount, cErr := lmAdmin.CountActiveSuperAdmins(ctx)
		if cErr != nil {
			event.Outcome = audit.Failed
			return api.HardDeleteResult{}, cErr
		}
		if saCount <= 1 {
			return api.HardDeleteResult{}, ErrLastSuperAdmin
		}
	}
	if s.Retention != nil {
		holdRes, holdErr := s.Retention.CheckAllowed(ctx, RetentionCheckInput{
			OwnerAccountID: target.UUID,
			Operation:      "purge",
			ActorIsAdmin:   true,
		})
		if holdErr != nil {
			event.Outcome = audit.Failed
			return api.HardDeleteResult{}, holdErr
		}
		if !holdRes.Allowed {
			return api.HardDeleteResult{}, ErrLegalHoldActive
		}
	}
	now := clock.Now(s.Clock).UnixMilli()
	if err := s.Store.RevokeAllSessions(ctx, target.UUID, "", now); err != nil {
		event.Outcome = audit.Failed
		return api.HardDeleteResult{}, err
	}
	if s.Enqueuer != nil {
		// Best-effort cancellation of delayed deactivation job before purging.
		_ = s.Enqueuer.CancelByDedupe(ctx, DeactivationDedupeKey(target.UUID))
	}
	if s.LifecycleExec != nil {
		if hookErr := s.LifecycleExec.RunHardDeleteHooks(ctx, target.UUID); hookErr != nil {
			event.Outcome = audit.Failed
			return api.HardDeleteResult{}, errors.Join(ErrCleanupFailed, hookErr)
		}
	}
	event.Outcome = audit.Unconfirmed
	if err := lmAdmin.HardDeleteAccount(ctx, target.UUID, uid); err != nil {
		event.Outcome = audit.WriteFailure(err)
		return api.HardDeleteResult{}, err
	}
	event.Outcome = audit.Succeeded
	return api.HardDeleteResult{
		AccountID: target.UUID,
		UID:       uid,
		Purged:    true,
	}, nil
}

// BulkSoftDelete soft-deletes up to policy.AdminBatchOpMaxUsers accounts with per-UID error reporting.
func (s *Accounts) BulkSoftDelete(ctx context.Context, actor access.Principal, uids []int64, reason string) (api.BulkUserOpResult, error) {
	if len(uids) == 0 || utf8.RuneCountInString(strings.TrimSpace(reason)) > 300 {
		return api.BulkUserOpResult{}, ErrInvalidBulkInput
	}
	policy := credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	seen := make(map[int64]struct{}, len(uids))
	dedup := make([]int64, 0, len(uids))
	for _, uid := range uids {
		if uid <= 0 {
			return api.BulkUserOpResult{}, ErrInvalidBulkInput
		}
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}
		dedup = append(dedup, uid)
	}
	if len(dedup) > policy.AdminBatchOpMaxUsers {
		return api.BulkUserOpResult{}, BatchLimitError{Max: policy.AdminBatchOpMaxUsers}
	}
	res := api.BulkUserOpResult{
		SucceededUIDs: []int64{},
		Failed:        []api.BulkUserFailure{},
	}
	for _, uid := range dedup {
		if _, err := s.AdminSoftDelete(ctx, actor, uid, reason); err != nil {
			code := "accounts.service_unavailable"
			msg := "failed to soft-delete account"
			switch {
			case errors.Is(err, ErrCannotDeleteSelf):
				code, msg = "accounts.cannot_delete_self", "cannot delete your own account"
			case errors.Is(err, ErrLastSuperAdmin):
				code, msg = "accounts.last_super_admin", "cannot delete the last super_admin account"
			case errors.Is(err, ErrAccountMemorialized):
				code, msg = "accounts.account_memorialized", "account is in memorial protection state"
			case errors.Is(err, ErrAlreadySoftDeleted):
				code, msg = "accounts.already_soft_deleted", "account is already soft-deleted"
			case api.IsMissing(err):
				code, msg = "accounts.account_not_found", "account not found"
			}
			res.Failed = append(res.Failed, api.BulkUserFailure{UID: uid, Code: code, Message: msg})
			continue
		}
		res.SucceededUIDs = append(res.SucceededUIDs, uid)
	}
	return res, nil
}
