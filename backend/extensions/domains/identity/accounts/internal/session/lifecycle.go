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
)

type DeactivationOutcome struct {
	Status DeactivationStatus
	Record api.DeactivationRecord
	Cause  error
}

type finalizeJobPayload struct {
	AccountID string `json:"accountId"`
}

// RequestDeactivation transitions an active account into a 7-30 day cooling-off freeze,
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
	if coolingOffDays == 0 {
		coolingOffDays = DefaultCoolingOffDays
	}
	if coolingOffDays < MinCoolingOffDays || coolingOffDays > MaxCoolingOffDays {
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
	if record.IsAnonymized() {
		return DeactivationOutcome{Status: DeactivationInvalidInput}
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
