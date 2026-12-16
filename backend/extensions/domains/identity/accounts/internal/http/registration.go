package http

import (
	stdhttp "net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/session"
)

func (e endpoints) bootstrapStatus() stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		w.Header().Set("Cache-Control", "no-store")
		checker, ok := e.actions.RegistrationAction.(api.BootstrapStatusChecker)
		if !ok {
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
			return
		}
		bootstrapped, err := checker.BootstrapStatus(r.Context())
		if err != nil {
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
			return
		}
		e.responder.OK(w, r, BootstrapStatusData{Bootstrapped: bootstrapped})
	}
}

func (e endpoints) bootstrapAdmin() stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		prov, ok := e.actions.RegistrationAction.(api.EnterpriseProvisioning)
		if !ok {
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
			return
		}
		var in BootstrapRequest
		if !e.responder.Decode(w, r, &in) {
			return
		}
		meta := extractSessionMeta(r, e.actions.PeerExtractor, e.actions.GeoIP, in.DeviceFingerprint)
		res := prov.BootstrapAdmin(r.Context(), api.BootstrapInput{
			Email:       in.Email,
			Username:    in.Username,
			Password:    in.Password,
			Nickname:    in.Nickname,
			UserAgent:   r.UserAgent(),
			SessionMeta: meta,
		})
		switch res.State {
		case api.AccountRegistered:
			w.Header().Set("Cache-Control", "no-store")
			if e.cookies != nil {
				e.cookies.SetSessionForRequest(w, r, res.Token, session.DefaultSessionTTL)
			}
			var uid int64
			if res.UID != nil {
				uid = *res.UID
			}
			e.responder.Created(w, r, AuthSessionData{
				AccountID: res.AccountID,
				UID:       uid,
				SessionID: res.SessionID,
				ExpiresAt: formatRFC3339Millis(res.ExpiresAt),
			})
		case api.RegistrationAlreadyBootstrapped:
			e.writeError(w, r, stdhttp.StatusConflict, "accounts.already_bootstrapped", nil)
		case api.RegistrationInvalid:
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		case api.RegistrationPasswordTooLong:
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.password_too_long", map[string]any{"maxBytes": credentials.MaxPasswordBytes})
		case api.RegistrationPasswordPolicyFailed:
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.password_policy_failed", nil)
		default:
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		}
	}
}

func (e endpoints) adminCreateUser(w stdhttp.ResponseWriter, r *stdhttp.Request, p access.Principal) {
	prov, ok := e.actions.RegistrationAction.(api.EnterpriseProvisioning)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	var in AdminCreateUserRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	var actorIsSuperAdmin bool
	if e.actions.PermCheck != nil {
		if ok, err := e.actions.PermCheck.AllowedPermission(r.Context(), p, "*"); err == nil && ok {
			actorIsSuperAdmin = true
		}
	}
	res := prov.AdminCreateUser(r.Context(), api.AdminCreateUserInput{
		Email:             in.Email,
		Username:          in.Username,
		Password:          in.Password,
		Nickname:          in.Nickname,
		Roles:             in.Roles,
		TeamIDs:           in.TeamIDs,
		TeamRole:          in.TeamRole,
		Department:         in.Department,
		JobTitle:           in.JobTitle,
		MustChangePassword: in.MustChangePassword,
		ActorID:            p.AccountID,
		ActorIsSuperAdmin:  actorIsSuperAdmin,
	})
	switch res.State {
	case api.AccountRegistered:
		w.Header().Set("Cache-Control", "no-store")
		e.responder.Created(w, r, AdminCreatedUserData{
			AccountID: res.AccountID,
			UID:       res.UID,
			Email:     res.Email,
			Username:  res.Username,
			Roles:     res.Roles,
			TeamIDs:   res.TeamIDs,
			CreatedAt: formatRFC3339Millis(res.CreatedAt),
		})
	case api.RegistrationInvalid:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
	case api.RegistrationTeamRequired:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.team_required", nil)
	case api.RegistrationInvalidTeam:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_team", nil)
	case api.RegistrationInvalidRole:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_role", nil)
	case api.RegistrationRoleEscalation:
		e.writeError(w, r, stdhttp.StatusForbidden, "accounts.role_escalation_forbidden", nil)
	case api.RegistrationPasswordTooLong:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.password_too_long", map[string]any{"maxBytes": credentials.MaxPasswordBytes})
	case api.RegistrationPasswordPolicyFailed:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.password_policy_failed", nil)
	case api.RegistrationEmailTaken:
		e.writeError(w, r, stdhttp.StatusConflict, "accounts.email_taken", nil)
	case api.RegistrationUsernameTaken:
		e.writeError(w, r, stdhttp.StatusConflict, "accounts.username_taken", nil)
	default:
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
	}
}

func (e endpoints) register() stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		var in RegisterRequest
		if !e.responder.Decode(w, r, &in) {
			return
		}
		meta := extractSessionMeta(r, e.actions.PeerExtractor, e.actions.GeoIP, in.DeviceFingerprint)
		res := e.actions.Register(r.Context(), api.RegistrationInput{
			Email:            in.Email,
			Username:         in.Username,
			VerificationCode: in.VerificationCode,
			Password:         in.Password,
			InvitationCode:   in.InvitationCode,
			QuizPassToken:    in.QuizPassToken,
			PasswordHint:     in.PasswordHint,
			Nickname:         in.Nickname,
			UserAgent:        r.UserAgent(),
			SessionMeta:      meta,
		})
		switch res.State {
		case api.AccountRegistered:
			w.Header().Set("Cache-Control", "no-store")
			if e.cookies != nil {
				e.cookies.SetSessionForRequest(w, r, res.Token, session.DefaultSessionTTL)
			}
			var uid int64
			if res.UID != nil {
				uid = *res.UID
			}
			e.responder.Created(w, r, AuthSessionData{
				AccountID: res.AccountID,
				UID:       uid,
				SessionID: res.SessionID,
				ExpiresAt: formatRFC3339Millis(res.ExpiresAt),
			})
		case api.RegistrationInvalid:
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		case api.RegistrationPasswordTooLong:
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.password_too_long", map[string]any{"maxBytes": credentials.MaxPasswordBytes})
		case api.RegistrationPasswordPolicyFailed:
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.password_policy_failed", nil)
		case api.RegistrationOriginDenied:
			e.writeError(w, r, stdhttp.StatusForbidden, "accounts.origin_denied", nil)
		case api.RegistrationClosed:
			e.writeError(w, r, stdhttp.StatusForbidden, "accounts.registration_closed", nil)
		case api.RegistrationBusy:
			e.writeRateLimited(w, r, res.RetryAfterSeconds)
		case api.InvitationUnavailable:
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invitation_unavailable", nil)
		case api.QuizPassUnavailable:
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.quiz_pass_unavailable", nil)
		case api.RegistrationEmailTaken:
			e.writeError(w, r, stdhttp.StatusConflict, "accounts.email_taken", nil)
		case api.RegistrationProofFailed:
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.verification_failed", nil)
		default:
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		}
	}
}
