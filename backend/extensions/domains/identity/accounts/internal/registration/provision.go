package registration

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
)

var errAlreadyBootstrapped = errors.New("instance already bootstrapped")

func (s *Accounts) BootstrapStatus(ctx context.Context) (bool, error) {
	bs, ok := s.Store.(api.AccountBootstrapStore)
	if !ok {
		return false, errors.New("bootstrap store unavailable")
	}
	return bs.HasAnyAccount(ctx)
}

func (s *Accounts) BootstrapAdmin(ctx context.Context, in api.BootstrapInput) api.RegistrationResult {
	event := audit.Event{Action: audit.Define("accounts.bootstrap")}
	fail := func(state api.RegistrationState, cause error) api.RegistrationResult {
		disposition := fault.Rejected
		if cause != nil {
			disposition = fault.Classify(cause)
		}
		if disposition == fault.Rejected {
			event.Outcome = audit.Denied
		} else if event.Outcome == "" {
			event.Outcome = audit.Failed
		}
		audit.Emit(ctx, s.Audit, event)
		return api.RegistrationResult{State: state, Cause: cause, Disposition: disposition}
	}
	name := s.Profiles.NormalizeUsername(in.Username)
	email := strings.TrimSpace(in.Email)
	if !identifier.Email.MatchString(email) || in.Password == "" || name == "" {
		return fail(api.RegistrationInvalid, nil)
	}
	if len(in.Password) > credentials.MaxPasswordBytes {
		return fail(api.RegistrationPasswordTooLong, nil)
	}
	if s.RuntimeCfg != nil && !credentials.ValidatePasswordPolicy(in.Password, credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)) {
		return fail(api.RegistrationPasswordPolicyFailed, nil)
	}
	bs, ok := s.Store.(api.AccountBootstrapStore)
	if !ok {
		return fail(api.RegistrationPersistFailed, errors.New("bootstrap store unavailable"))
	}
	hasAny, err := bs.HasAnyAccount(ctx)
	if err != nil {
		return fail(api.RegistrationEmailCheckFailed, err)
	}
	if hasAny {
		return fail(api.RegistrationAlreadyBootstrapped, nil)
	}
	passwords, releaseHash, err := s.Passwords.ReserveHash(ctx)
	if err != nil {
		return fail(api.HashReservationFailed, err)
	}
	defer releaseHash()
	hash, err := passwords.Hash(ctx, in.Password)
	if err != nil {
		return fail(api.RegistrationHashFailed, err)
	}
	now := clock.Now(s.Clock).UnixMilli()
	accountID, err := identifier.NewAccountID()
	if err != nil {
		return fail(api.AccountIDFailed, err)
	}
	rawToken, err := credentials.NewOpaqueToken()
	if err != nil {
		return fail(api.SessionCredentialsFailed, err)
	}
	expiresAt := now + defaultSessionTTL.Milliseconds()
	record := api.Credentials{
		UUID:            accountID,
		Email:           email,
		EmailLower:      strings.ToLower(email),
		Password:        hash,
		Token:           rawToken,
		Roles:           []string{"super_admin", "user"},
		Factor:          "none",
		Created:         now,
		Edited:          now,
		PasswordUpdated: now,
	}
	event.Object = audit.Ref("account", record.UUID)
	meta := in.SessionMeta
	if meta.UserAgent == "" {
		meta.UserAgent = in.UserAgent
	}
	var uid int64
	var sessionID string

	writeAccount := func(tx context.Context) error {
		existsNow, chkErr := bs.HasAnyAccount(tx)
		if chkErr != nil {
			return chkErr
		}
		if existsNow {
			return errAlreadyBootstrapped
		}
		next, uidErr := s.Store.NextUID(tx)
		if uidErr != nil {
			return uidErr
		}
		uid = next
		record.UID = &uid
		if insErr := s.Store.InsertAccount(tx, record); insErr != nil {
			return insErr
		}
		sid, sessErr := s.createSession(tx, record, uid, meta, expiresAt)
		if sessErr != nil {
			return sessErr
		}
		sessionID = sid
		return nil
	}

	split := true
	if s.Router != nil {
		err = s.Router.WithinCoLocatedTx(ctx, []string{accountsOwnerID, profilesOwnerID}, func(tx context.Context) error {
			if err := writeAccount(tx); err != nil {
				return err
			}
			return s.Profiles.Seed(tx, record.UUID, uid, name, in.Nickname, record.Created)
		})
		if err == nil || !errors.Is(err, datastore.ErrCrossStoreTx) {
			split = false
		}
	}
	if split {
		err = s.withinAccountsTx(ctx, writeAccount)
		if err == nil {
			if seedErr := s.Profiles.Seed(ctx, record.UUID, uid, name, in.Nickname, record.Created); seedErr != nil {
				s.compensateAccount(ctx, record.UUID)
				err = seedErr
			}
		}
	}

	if errors.Is(err, errAlreadyBootstrapped) {
		return fail(api.RegistrationAlreadyBootstrapped, nil)
	}
	if err != nil {
		event.Outcome = writeFailureOutcome(err)
		return fail(api.RegistrationPersistFailed, err)
	}
	event.Outcome = audit.Succeeded
	audit.Emit(ctx, s.Audit, event)
	return api.RegistrationResult{
		State:     api.AccountRegistered,
		UID:       &uid,
		AccountID: record.UUID,
		SessionID: sessionID,
		Token:     rawToken,
		ExpiresAt: expiresAt,
	}
}

func (s *Accounts) AdminCreateUser(ctx context.Context, in api.AdminCreateUserInput) api.AdminCreateUserResult {
	event := audit.Event{
		Action: audit.Define("accounts.admin_create"),
		Actor:  audit.UUID(in.ActorID),
	}
	fail := func(state api.RegistrationState, cause error) api.AdminCreateUserResult {
		disposition := fault.Rejected
		if cause != nil {
			disposition = fault.Classify(cause)
		}
		if disposition == fault.Rejected {
			event.Outcome = audit.Denied
		} else if event.Outcome == "" {
			event.Outcome = audit.Failed
		}
		audit.Emit(ctx, s.Audit, event)
		return api.AdminCreateUserResult{State: state, Cause: cause, Disposition: disposition}
	}
	name := s.Profiles.NormalizeUsername(in.Username)
	email := strings.TrimSpace(in.Email)
	if !identifier.Email.MatchString(email) || in.Password == "" || name == "" {
		return fail(api.RegistrationInvalid, nil)
	}
	if len(in.Password) > credentials.MaxPasswordBytes {
		return fail(api.RegistrationPasswordTooLong, nil)
	}
	if s.RuntimeCfg != nil && !credentials.ValidatePasswordPolicy(in.Password, credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)) {
		return fail(api.RegistrationPasswordPolicyFailed, nil)
	}
	exists, err := s.Store.EmailExists(ctx, email)
	if err != nil {
		return fail(api.RegistrationEmailCheckFailed, err)
	}
	if exists {
		return fail(api.RegistrationEmailTaken, nil)
	}
	roles := make([]string, 0, len(in.Roles)+1)
	for _, r := range in.Roles {
		r = strings.TrimSpace(r)
		if r != "" && !slices.Contains(roles, r) {
			roles = append(roles, r)
		}
	}
	if len(roles) == 0 {
		roles = []string{"user"}
	}
	passwords, releaseHash, err := s.Passwords.ReserveHash(ctx)
	if err != nil {
		return fail(api.HashReservationFailed, err)
	}
	defer releaseHash()
	hash, err := passwords.Hash(ctx, in.Password)
	if err != nil {
		return fail(api.RegistrationHashFailed, err)
	}
	now := clock.Now(s.Clock).UnixMilli()
	accountID, err := identifier.NewAccountID()
	if err != nil {
		return fail(api.AccountIDFailed, err)
	}
	rawToken, err := credentials.NewOpaqueToken()
	if err != nil {
		return fail(api.SessionCredentialsFailed, err)
	}
	record := api.Credentials{
		UUID:            accountID,
		Email:           email,
		EmailLower:      strings.ToLower(email),
		Password:        hash,
		Token:           rawToken,
		Roles:           roles,
		Factor:          "none",
		Created:         now,
		Edited:          now,
		PasswordUpdated: now,
	}
	event.Object = audit.Ref("account", record.UUID)
	var uid int64

	writeAccount := func(tx context.Context) error {
		next, uidErr := s.Store.NextUID(tx)
		if uidErr != nil {
			return uidErr
		}
		uid = next
		record.UID = &uid
		return s.Store.InsertAccount(tx, record)
	}

	split := true
	if s.Router != nil {
		err = s.Router.WithinCoLocatedTx(ctx, []string{accountsOwnerID, profilesOwnerID}, func(tx context.Context) error {
			if err := writeAccount(tx); err != nil {
				return err
			}
			return s.Profiles.Seed(tx, record.UUID, uid, name, in.Nickname, record.Created)
		})
		if err == nil || !errors.Is(err, datastore.ErrCrossStoreTx) {
			split = false
		}
	}
	if split {
		err = s.withinAccountsTx(ctx, writeAccount)
		if err == nil {
			if seedErr := s.Profiles.Seed(ctx, record.UUID, uid, name, in.Nickname, record.Created); seedErr != nil {
				s.compensateAccount(ctx, record.UUID)
				err = seedErr
			}
		}
	}

	if err != nil {
		event.Outcome = writeFailureOutcome(err)
		return fail(api.RegistrationPersistFailed, err)
	}
	event.Outcome = audit.Succeeded
	audit.Emit(ctx, s.Audit, event)
	return api.AdminCreateUserResult{
		State:     api.AccountRegistered,
		AccountID: record.UUID,
		UID:       uid,
		Email:     email,
		Username:  name,
		Roles:     roles,
		CreatedAt: now,
	}
}
