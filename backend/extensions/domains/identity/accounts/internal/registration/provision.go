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
	sessionTTL := defaultSessionTTL
	if s.RuntimeCfg != nil {
		sessionTTL = credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg).SessionTTL()
	}
	expiresAt := now + sessionTTL.Milliseconds()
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
	if s.RoleAssigner != nil {
		_ = s.RoleAssigner.AssignInitialRoles(ctx, record.UUID, record.Roles, now)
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
	loginPolicy := credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	if s.RuntimeCfg != nil && !credentials.ValidatePasswordPolicy(in.Password, loginPolicy) {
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
		roles = append([]string(nil), loginPolicy.DefaultUserRoles...)
	}
	if len(roles) == 0 {
		roles = []string{"user"}
	}
	if s.RoleAssigner != nil {
		resolvedRoles, errCode, roleErr := s.RoleAssigner.ValidateRoles(ctx, roles, in.ActorIsSuperAdmin)
		if roleErr != nil {
			switch errCode {
			case "privilege_escalation":
				return fail(api.RegistrationRoleEscalation, nil)
			case "role_not_found":
				return fail(api.RegistrationInvalidRole, nil)
			default:
				return fail(api.RegistrationPersistFailed, roleErr)
			}
		}
		roles = resolvedRoles
	} else if !in.ActorIsSuperAdmin && slices.Contains(roles, "super_admin") {
		return fail(api.RegistrationRoleEscalation, nil)
	}
	teamIDs := make([]string, 0, len(in.TeamIDs))
	for _, rawTID := range in.TeamIDs {
		tid := strings.TrimSpace(rawTID)
		if tid != "" && !slices.Contains(teamIDs, tid) {
			teamIDs = append(teamIDs, tid)
		}
	}
	if len(teamIDs) == 0 && len(loginPolicy.DefaultTeamIDs) > 0 {
		teamIDs = append(teamIDs, loginPolicy.DefaultTeamIDs...)
	}
	if len(teamIDs) == 0 && loginPolicy.RequireTeamOnAdminCreate {
		return fail(api.RegistrationTeamRequired, nil)
	}
	teamRole := strings.ToLower(strings.TrimSpace(in.TeamRole))
	if teamRole == "" {
		teamRole = "member"
	}
	switch teamRole {
	case "member", "manager", "owner":
	default:
		return fail(api.RegistrationInvalid, nil)
	}
	if len(teamIDs) > 0 {
		if s.TeamAssigner == nil {
			return fail(api.RegistrationInvalidTeam, nil)
		}
		validatedIDs, teamErr := s.TeamAssigner.ValidateTeamsExist(ctx, teamIDs)
		if teamErr != nil {
			if fault.Classify(teamErr) == fault.Rejected || strings.Contains(strings.ToLower(teamErr.Error()), "not found") {
				return fail(api.RegistrationInvalidTeam, nil)
			}
			return fail(api.RegistrationPersistFailed, teamErr)
		}
		teamIDs = validatedIDs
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
	mustChangePassword := loginPolicy.RequirePasswordChangeOnAdminCreate
	if in.MustChangePassword != nil {
		mustChangePassword = *in.MustChangePassword
	}
	record := api.Credentials{
		UUID:               accountID,
		Email:              email,
		EmailLower:         strings.ToLower(email),
		Password:           hash,
		Token:              rawToken,
		Roles:              roles,
		Factor:             "none",
		Created:            now,
		Edited:             now,
		PasswordUpdated:    now,
		MustChangePassword: mustChangePassword,
	}
	event.Object = audit.Ref("account", record.UUID)
	var uid int64
	var errStage string

	writeAccount := func(tx context.Context) error {
		next, uidErr := s.Store.NextUID(tx)
		if uidErr != nil {
			errStage = "account"
			return uidErr
		}
		uid = next
		record.UID = &uid
		if insErr := s.Store.InsertAccount(tx, record); insErr != nil {
			errStage = "account"
			return insErr
		}
		return nil
	}
	seedProfile := func(tx context.Context) error {
		var seedErr error
		if metaSeeder, ok := s.Profiles.(ProfileMetaSeeder); ok && (in.Department != nil || in.JobTitle != nil) {
			seedErr = metaSeeder.SeedWithMeta(tx, record.UUID, uid, name, in.Nickname, in.Department, in.JobTitle, record.Created)
		} else {
			seedErr = s.Profiles.Seed(tx, record.UUID, uid, name, in.Nickname, record.Created)
		}
		if seedErr != nil {
			errStage = "profile"
		}
		return seedErr
	}

	split := true
	if s.Router != nil {
		err = s.Router.WithinCoLocatedTx(ctx, []string{accountsOwnerID, profilesOwnerID}, func(tx context.Context) error {
			if err := writeAccount(tx); err != nil {
				return err
			}
			return seedProfile(tx)
		})
		if err == nil || !errors.Is(err, datastore.ErrCrossStoreTx) {
			split = false
		}
	}
	if split {
		errStage = ""
		err = s.withinAccountsTx(ctx, writeAccount)
		if err == nil {
			if seedErr := seedProfile(ctx); seedErr != nil {
				s.compensateAccount(ctx, record.UUID)
				err = seedErr
			}
		}
	}

	if err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			if errStage == "profile" {
				return fail(api.RegistrationUsernameTaken, nil)
			}
			return fail(api.RegistrationEmailTaken, nil)
		}
		event.Outcome = writeFailureOutcome(err)
		return fail(api.RegistrationPersistFailed, err)
	}
	if s.RoleAssigner != nil {
		if roleErr := s.RoleAssigner.AssignInitialRoles(ctx, record.UUID, roles, now); roleErr != nil {
			s.compensateProvisionedAccount(ctx, record.UUID)
			event.Outcome = writeFailureOutcome(roleErr)
			return fail(api.RegistrationPersistFailed, roleErr)
		}
	}
	if len(teamIDs) > 0 && s.TeamAssigner != nil {
		if teamErr := s.TeamAssigner.AssignAccountTeams(ctx, record.UUID, teamIDs, teamRole, in.ActorID, now); teamErr != nil {
			s.compensateProvisionedAccount(ctx, record.UUID)
			event.Outcome = writeFailureOutcome(teamErr)
			return fail(api.RegistrationPersistFailed, teamErr)
		}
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
		TeamIDs:   teamIDs,
		CreatedAt: now,
	}
}
