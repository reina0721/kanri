package registration

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
)

const defaultSessionTTL = 30 * 24 * time.Hour

type Invitations interface {
	Available(context.Context, string) (bool, error)
	Claim(context.Context, string, int64, string, int64) (bool, error)
}
type Profiles interface {
	NormalizeUsername(string) string
	Seed(context.Context, string, int64, string, *string, int64) error
}
type ProfileMetaSeeder interface {
	SeedWithMeta(ctx context.Context, uuid string, uid int64, username string, nickname, department, jobTitle *string, created int64) error
}
type TeamAssigner interface {
	ValidateTeamsExist(ctx context.Context, teamIDs []string) ([]string, error)
	AssignAccountTeams(ctx context.Context, accountID string, teamIDs []string, role, actorID string, now int64) error
}
type RoleAssigner interface {
	ValidateRoles(ctx context.Context, roleNames []string, allowSuperAdmin bool) (resolved []string, errCode string, err error)
	AssignInitialRoles(ctx context.Context, accountID string, roleNames []string, now int64) error
}
type Proof interface {
	VerifyEmail(context.Context, string, string, string) error
}
type Accounts struct {
	Clock        clock.Source
	Random       entropy.Generator
	Admission    admission.Policy
	Passwords    *credentials.Passwords
	Audit        audit.Recorder
	Store        api.CredentialStore
	Invitations  Invitations
	Profiles     Profiles
	Proofs       Proof
	Router        datastore.Router
	RuntimeCfg    runtimecfg.Reader
	TeamAssigner  TeamAssigner
	RoleAssigner  RoleAssigner
	LifecycleExec api.LifecycleExecutor
}

func writeFailureOutcome(err error) audit.Outcome {
	if errors.Is(err, datastore.ErrCommitUnconfirmed) {
		return audit.Unconfirmed
	}
	return audit.WriteFailure(err)
}

// GetRegistrationMode returns the active public registration mode for accounts.registration-policy@1.
func (s *Accounts) GetRegistrationMode(ctx context.Context) (string, error) {
	ps, ok := s.Store.(api.RegistrationPolicyStore)
	if !ok {
		return api.RegistrationModeInviteOnly, nil
	}
	policy, err := ps.GetRegistrationPolicy(ctx)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(policy.Mode) == "" {
		return api.RegistrationModeInviteOnly, nil
	}
	return policy.Mode, nil
}

func (s *Accounts) Register(ctx context.Context, in api.RegistrationInput) api.RegistrationResult {
	event := audit.Event{Action: audit.Define("accounts.register")}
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
	if !identifier.Email.MatchString(in.Email) || in.Password == "" || in.VerificationCode == "" || name == "" {
		return fail(api.RegistrationInvalid, nil)
	}
	if len(in.Password) > credentials.MaxPasswordBytes {
		return fail(api.RegistrationPasswordTooLong, nil)
	}
	if s.RuntimeCfg != nil && !credentials.ValidatePasswordPolicy(in.Password, credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)) {
		return fail(api.RegistrationPasswordPolicyFailed, nil)
	}
	if !admission.AllowOrigin(ctx, s.Admission, admission.Register) {
		return fail(api.RegistrationOriginDenied, nil)
	}
	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Register, admission.Subject{})
	if !allowed {
		res := fail(api.RegistrationBusy, nil)
		res.RetryAfterSeconds = retryAfter
		return res
	}
	defer release()
	mode := api.RegistrationModeInviteOnly
	var policyStore api.RegistrationPolicyStore
	if ps, ok := s.Store.(api.RegistrationPolicyStore); ok {
		policyStore = ps
		policy, policyErr := ps.GetRegistrationPolicy(ctx)
		if policyErr != nil {
			return fail(api.InvitationCheckFailed, policyErr)
		}
		if policy.Mode != "" {
			mode = policy.Mode
		}
	}
	var quizPassHash string
	switch mode {
	case api.RegistrationModeClosed:
		return fail(api.RegistrationClosed, nil)
	case api.RegistrationModeOpen:
		// Open registration requires neither an invitation code nor a quiz pass.
	case api.RegistrationModeQuizPass:
		rawPass := strings.TrimSpace(in.QuizPassToken)
		if rawPass == "" || policyStore == nil {
			return fail(api.QuizPassUnavailable, nil)
		}
		quizPassHash = credentials.HashSessionToken(rawPass)
		valid, checkErr := policyStore.CheckQuizPass(ctx, quizPassHash, clock.Now(s.Clock).UnixMilli())
		if checkErr != nil {
			return fail(api.InvitationCheckFailed, checkErr)
		}
		if !valid {
			return fail(api.QuizPassUnavailable, nil)
		}
	default:
		available, checkErr := s.Invitations.Available(ctx, in.InvitationCode)
		if checkErr != nil {
			return fail(api.InvitationCheckFailed, checkErr)
		}
		if !available {
			return fail(api.InvitationUnavailable, nil)
		}
	}
	exists, err := s.Store.EmailExists(ctx, in.Email)
	if exists {
		return fail(api.RegistrationEmailTaken, nil)
	}
	if err != nil {
		return fail(api.RegistrationEmailCheckFailed, err)
	}
	passwords, releaseHash, err := s.Passwords.ReserveHash(ctx)
	if err != nil {
		return fail(api.HashReservationFailed, err)
	}
	defer releaseHash()
	if err = s.Proofs.VerifyEmail(ctx, strings.ToLower(in.Email), in.VerificationCode, "registration"); err != nil {
		return fail(api.RegistrationProofFailed, err)
	}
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
	loginPolicy := credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	defaultRoles := loginPolicy.DefaultUserRoles
	if len(defaultRoles) == 0 {
		defaultRoles = []string{"user"}
	}
	expiresAt := now + loginPolicy.SessionTTL().Milliseconds()
	record := api.Credentials{
		UUID:            accountID,
		Email:           in.Email,
		EmailLower:      strings.ToLower(in.Email),
		Password:        hash,
		PasswordHint:    in.PasswordHint,
		Token:           rawToken,
		Roles:           append([]string(nil), defaultRoles...),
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
	uid, sessionID, err := s.persistWithPolicy(ctx, record, name, in.Nickname, mode, in.InvitationCode, quizPassHash, meta, expiresAt)
	if fault.Is(err, ErrInvitationUnavailable) {
		return fail(api.InvitationUnavailable, nil)
	}
	if fault.Is(err, ErrQuizPassUnavailable) {
		return fail(api.QuizPassUnavailable, nil)
	}
	if err != nil {
		event.Outcome = writeFailureOutcome(err)
		return fail(api.RegistrationPersistFailed, err)
	}
	if s.RoleAssigner != nil {
		// Best-effort initial RBAC assignment sync; fallback reads user-auths.roles if absent.
		_ = s.RoleAssigner.AssignInitialRoles(ctx, record.UUID, record.Roles, now)
	}
	if len(loginPolicy.DefaultTeamIDs) > 0 && s.TeamAssigner != nil {
		// Best-effort default organization/department assignment configured via security.login.defaultTeamIds.
		_ = s.TeamAssigner.AssignAccountTeams(ctx, record.UUID, loginPolicy.DefaultTeamIDs, "member", record.UUID, now)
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
