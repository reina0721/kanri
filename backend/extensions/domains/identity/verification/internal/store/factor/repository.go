// Package factor adapts the native proof and challenge stores to the domain's operations.
package factor

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/challenge"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/devices"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/statement"
)

var errMalformedID = errors.New("malformed verification record identifier")

type Repository struct {
	accounts   store.AccountReader
	challenges *challenge.Challenges
	devices    *devices.Devices
}

func New(router datastore.Router, accounts store.Accounts) *Repository {
	var handle datastore.Handle
	if router != nil {
		handle = router.For(store.OwnerID)
	}
	ch := &challenge.Challenges{Handle: handle}
	return &Repository{
		accounts:   store.AccountReader{Accounts: accounts},
		challenges: ch,
		devices:    &devices.Devices{Router: router, Handle: handle, Accounts: accounts, Challenges: ch},
	}
}

type missing struct{ cause error }

func (e missing) Error() string          { return "factor state absent" }
func (e missing) Unwrap() error          { return e.cause }
func (e missing) BusinessRejected() bool { return true }

type timeout struct{ cause error }

func (e timeout) Error() string        { return "verification storage timed out" }
func (e timeout) Unwrap() error        { return e.cause }
func (e timeout) Is(target error) bool { return target == context.DeadlineExceeded }

func OperationError(err error) (classified error) {
	// External account providers may implement a malformed error method. Keep the original technical failure.
	classified = err
	defer func() { _ = recover() }()
	if err == nil {
		return nil
	}
	if fault.Is(err, datastore.ErrNotFound) {
		return missing{err}
	}
	if absent, ok := fault.As[interface {
		error
		AccountAbsent() bool
	}](err); ok && absent.AccountAbsent() {
		return missing{err}
	}
	if store.MatchError(err, func(e error) bool { return errors.Is(e, context.DeadlineExceeded) }) {
		return timeout{err}
	}
	return err
}

func (r *Repository) ValidEmail(email string) bool { return r.accounts.ValidEmail(email) }
func (r *Repository) Session(ctx context.Context, uuid, token string) (api.FactorAccount, error) {
	a, err := r.accounts.Session(ctx, uuid, token)
	return api.FactorAccount(a), OperationError(err)
}
func (r *Repository) AccountByEmail(ctx context.Context, email string) (api.FactorAccount, error) {
	a, err := r.accounts.AccountByEmail(ctx, email)
	return api.FactorAccount(a), OperationError(err)
}

func device(v store.TOTPDevice) api.TOTPDevice {
	return api.TOTPDevice{Revision: v.Revision, ID: v.ID, UUID: v.UUID, Enabled: v.Enabled, Secret: v.Secret, OTPAuth: v.OTPAuth, Backups: v.Backups, Recovery: v.Recovery, Created: v.Created}
}

func nativeDevice(v api.TOTPDevice) (store.TOTPDevice, error) {
	if !store.ValidHexID(v.ID) {
		return store.TOTPDevice{}, errMalformedID
	}
	return store.TOTPDevice{Revision: v.Revision, ID: v.ID, UUID: v.UUID, Enabled: v.Enabled, Secret: v.Secret, OTPAuth: v.OTPAuth, Backups: v.Backups, Recovery: v.Recovery, Created: v.Created}, nil
}

func challengeFact(v store.EmailChallenge) api.EmailChallenge {
	return api.EmailChallenge{DeliveryID: v.DeliveryID, AccountID: v.AccountID, Revision: v.Revision, Recipient: v.Recipient, ID: v.ID, Code: v.Code, Created: v.Created, LastAttempt: v.LastAttempt, Sends: v.Sends, Attempts: v.Attempts, Used: v.Used}
}

func nativeChallenge(v api.EmailChallenge) (store.EmailChallenge, error) {
	if !store.ValidHexID(v.ID) {
		return store.EmailChallenge{}, errMalformedID
	}
	return store.EmailChallenge{DeliveryID: v.DeliveryID, AccountID: v.AccountID, Revision: v.Revision, Recipient: v.Recipient, ID: v.ID, Code: v.Code, Created: v.Created, LastAttempt: v.LastAttempt, Sends: v.Sends, Attempts: v.Attempts, Used: v.Used}, nil
}

func nativeProof(p api.VerifiedTOTP) (store.VerifiedTOTP, error) {
	d, err := nativeDevice(p.Device)
	return store.VerifiedTOTP{Device: d, BackupHash: p.BackupHash, Recovery: p.Recovery}, err
}

func (r *Repository) ClaimEmail(ctx context.Context, bound bool, owner, purpose string, now time.Time, max int, ttl time.Duration) (api.EmailChallenge, error) {
	row, err := r.challenges.ClaimEmail(ctx, bound, owner, purpose, now, max, ttl)
	return challengeFact(row), OperationError(err)
}
func (r *Repository) ConsumeEmail(ctx context.Context, bound bool, row api.EmailChallenge) error {
	v, err := nativeChallenge(row)
	if err != nil {
		return err
	}
	return OperationError(r.challenges.ConsumeEmail(ctx, bound, v))
}
func (r *Repository) ClaimTOTP(ctx context.Context, uuid, uri string, now time.Time, max int, lock time.Duration) (api.TOTPDevice, error) {
	v, err := r.devices.ClaimTOTP(ctx, uuid, uri, now, max, lock)
	return device(v), OperationError(err)
}
func (r *Repository) EnabledTOTP(ctx context.Context, uuid string) (api.TOTPDevice, error) {
	v, err := r.devices.EnabledTOTP(ctx, uuid)
	return device(v), OperationError(err)
}
func (r *Repository) HasEnabledTOTP(ctx context.Context, uuid string) (bool, error) {
	v, err := r.devices.HasEnabledTOTP(ctx, uuid)
	return v, OperationError(err)
}
func (r *Repository) SavePendingTOTP(ctx context.Context, uuid, secret, uri string, revision, now int64) error {
	return OperationError(r.devices.SavePendingTOTP(ctx, uuid, secret, uri, revision, now))
}
func (r *Repository) ResetEmployee(ctx context.Context, uid int64, key string, now int64) error {
	return OperationError(r.devices.ResetEmployee(ctx, uid, key, now))
}
func (r *Repository) ConfirmEmail(ctx context.Context, a api.FactorAccount, token string, proof api.EmailChallenge, now int64) error {
	ch, err := nativeChallenge(proof)
	if err != nil {
		return err
	}
	return OperationError(r.devices.ConfirmEmail(ctx, store.FactorAccount(a), token, ch, now))
}
func (r *Repository) ConfirmTOTP(ctx context.Context, uuid, token string, d api.TOTPDevice, hashes []string, recovery string, now int64) error {
	v, err := nativeDevice(d)
	if err != nil {
		return err
	}
	return OperationError(r.devices.ConfirmTOTP(ctx, uuid, token, v, hashes, recovery, now))
}
func (r *Repository) ResetTOTP(ctx context.Context, p api.VerifiedTOTP, now int64) error {
	v, err := nativeProof(p)
	if err != nil {
		return err
	}
	return OperationError(r.devices.ResetTOTP(ctx, v, now))
}
func (r *Repository) CompleteTOTPLogin(ctx context.Context, a api.FactorAccount, token string, p api.VerifiedTOTP, now func() time.Time) error {
	v, err := nativeProof(p)
	if err != nil {
		return err
	}
	return OperationError(r.devices.CompleteTOTPLogin(ctx, store.FactorAccount(a), token, v, now))
}
func (r *Repository) DisableTOTP(ctx context.Context, a api.FactorAccount, token string, p api.VerifiedTOTP, now func() time.Time) error {
	v, err := nativeProof(p)
	if err != nil {
		return err
	}
	return OperationError(r.devices.DisableTOTP(ctx, store.FactorAccount(a), token, v, now))
}
func (r *Repository) DisableEmail(ctx context.Context, a api.FactorAccount, token string, p api.EmailChallenge, now func() time.Time) error {
	v, err := nativeChallenge(p)
	if err != nil {
		return err
	}
	return OperationError(r.devices.DisableEmail(ctx, store.FactorAccount(a), token, v, now))
}

func adaptCounts(f func(api.EmailChallenge, time.Time) (int, int, bool)) func(store.EmailChallenge, time.Time) (int, int, bool) {
	return func(c store.EmailChallenge, now time.Time) (int, int, bool) { return f(challengeFact(c), now) }
}

func (r *Repository) ReserveEmail(ctx context.Context, in api.EmailReservationInput, now func() time.Time, counts func(api.EmailChallenge, time.Time) (int, int, bool)) (func(context.Context) error, error) {
	return r.challenges.ReserveEmail(ctx, store.EmailReservationInput(in), now, adaptCounts(counts))
}

// WithDelivery fixes the statement ledger and retry clock before the first reservation.
func (r *Repository) WithDelivery(waiter clock.Waiter, ledger *statement.Ledger) *Repository {
	ch := *r.challenges
	ch.Waiter = waiter
	ch.Statements = ledger
	cp := *r
	cp.challenges = &ch
	return &cp
}

func (r *Repository) Prepare(ctx context.Context) error { return r.challenges.Statements.Prepare(ctx) }

func (r *Repository) ReserveCommitted(ctx context.Context, in api.EmailReservationInput, now func() time.Time, counts func(api.EmailChallenge, time.Time) (int, int, bool)) (*api.DeliveryReservation, error) {
	v, err := r.challenges.ReserveDelivery(ctx, store.EmailReservationInput(in), now, adaptCounts(counts))
	if err != nil || v == nil {
		return nil, err
	}
	result := api.DeliveryReservation(*v)
	return &result, nil
}
