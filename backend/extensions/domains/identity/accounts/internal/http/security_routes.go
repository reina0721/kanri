package http

import (
	"context"
	"errors"
	stdhttp "net/http"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/session"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/signin"
)

type SecurityOperations interface {
	GetRegistrationPolicy(context.Context) (api.RegistrationPolicy, error)
	UpdateRegistrationPolicy(context.Context, access.Principal, string) (api.RegistrationPolicy, error)
	GetEntranceQuiz(context.Context) ([]session.PublicQuizQuestion, error)
	SubmitEntranceQuiz(context.Context, map[string]int) (session.QuizSubmitResult, error)
	UpdateEntranceQuiz(context.Context, access.Principal, []api.QuizQuestion) ([]api.QuizQuestion, error)
	LoginWithMagicLink(context.Context, signin.MagicLinkInput) signin.Result
	SetSessionTrusted(context.Context, access.Principal, string, bool) (bool, error)
	RequestDeactivation(context.Context, access.Principal, string, int) session.DeactivationOutcome
	CancelDeactivation(context.Context, signin.CancelDeactivationInput) signin.Result
	Memorialize(context.Context, access.Principal, int64, string, string) (api.MemorialRecord, error)
	Unmemorialize(context.Context, access.Principal, int64) (api.MemorialRecord, error)
}

type SecurityActions struct {
	Operations    SecurityOperations
	PeerExtractor geoip.PeerExtractor
	GeoIP         geoip.Lookup
}

type securityEndpoints struct {
	endpoints
	ops SecurityOperations
}

// RegisterSecurity registers the 12 extended authentication, registration admission,
// session trust, cooling-off deactivation, and memorialization HTTP endpoints.
func RegisterSecurity(routes transport.Routes, acts SecurityActions, guard Guard, cookies CookiePolicy, responder transport.Responder) error {
	e := securityEndpoints{
		endpoints: endpoints{
			actions: Actions{
				PeerExtractor: acts.PeerExtractor,
				GeoIP:         acts.GeoIP,
			},
			guard:     guard,
			cookies:   cookies,
			responder: responder,
		},
		ops: acts.Operations,
	}
	for _, r := range []struct {
		method, path, permission string
		handle                   stdhttp.HandlerFunc
	}{
		{"GET", "/api/v1/auth/registration-policy", "", e.getRegistrationPolicy()},
		{"PUT", "/api/v1/admin/auth/registration-policy", "admin.accounts.moderate", guard.RequirePermission("admin.accounts.moderate", e.updateRegistrationPolicy)},
		{"GET", "/api/v1/auth/entrance-quiz", "", e.getEntranceQuiz()},
		{"POST", "/api/v1/auth/entrance-quiz/submit", "", e.submitEntranceQuiz()},
		{"PUT", "/api/v1/admin/auth/entrance-quiz", "admin.accounts.moderate", guard.RequirePermission("admin.accounts.moderate", e.updateEntranceQuiz)},
		{"POST", "/api/v1/auth/magic-link/verify", "", e.verifyMagicLink()},
		{"PUT", "/api/v1/me/sessions/{sessionId}/trust", "", guard.RequireSession(e.trustSession)},
		{"DELETE", "/api/v1/me/sessions/{sessionId}/trust", "", guard.RequireSession(e.untrustSession)},
		{"POST", "/api/v1/me/deactivation", "", guard.RequireSession(e.requestDeactivation)},
		{"POST", "/api/v1/auth/deactivation/cancel", "", e.cancelDeactivation()},
		{"POST", "/api/v1/admin/users/{uid}/memorialize", "admin.accounts.moderate", guard.RequirePermission("admin.accounts.moderate", e.memorialize)},
		{"DELETE", "/api/v1/admin/users/{uid}/memorialize", "admin.accounts.moderate", guard.RequirePermission("admin.accounts.moderate", e.unmemorialize)},
	} {
		id := r.method + " " + r.path
		if err := routes.AddRoute(transport.Route{
			ID:             id,
			Method:         r.method,
			Path:           r.path,
			Permission:     r.permission,
			OperationOwner: "accounts",
			OperationName:  id,
			Handle:         r.handle,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (e securityEndpoints) getRegistrationPolicy() stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		policy, err := e.ops.GetRegistrationPolicy(r.Context())
		if err != nil {
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
			return
		}
		e.responder.OK(w, r, RegistrationPolicyData{Mode: policy.Mode})
	}
}

func (e securityEndpoints) updateRegistrationPolicy(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	var in UpdateRegistrationPolicyRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	policy, err := e.ops.UpdateRegistrationPolicy(r.Context(), actor, in.Mode)
	if errors.Is(err, session.ErrInvalidPolicyInput) {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	out := RegistrationPolicyData{Mode: policy.Mode}
	if policy.UpdatedAt > 0 {
		out.UpdatedAt = formatRFC3339Millis(policy.UpdatedAt)
	}
	e.responder.OK(w, r, out)
}

func (e securityEndpoints) getEntranceQuiz() stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		questions, err := e.ops.GetEntranceQuiz(r.Context())
		if err != nil {
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
			return
		}
		out := make([]PublicQuizQuestionData, 0, len(questions))
		for _, q := range questions {
			out = append(out, PublicQuizQuestionData{
				QuestionID: q.QuestionID,
				Prompt:     q.Prompt,
				Options:    q.Options,
			})
		}
		e.responder.OK(w, r, EntranceQuizData{Questions: out})
	}
}

func (e securityEndpoints) submitEntranceQuiz() stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var in SubmitEntranceQuizRequest
		if !e.responder.Decode(w, r, &in) {
			return
		}
		if in.Answers == nil {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
			return
		}
		res, err := e.ops.SubmitEntranceQuiz(r.Context(), in.Answers)
		if err != nil {
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
			return
		}
		out := EntranceQuizSubmitData{
			Passed:        res.Passed,
			Score:         res.Score,
			Correct:       res.Correct,
			Total:         res.Total,
			QuizPassToken: res.QuizPassToken,
		}
		if res.ExpiresAt > 0 {
			out.ExpiresAt = formatRFC3339Millis(res.ExpiresAt)
		}
		e.responder.OK(w, r, out)
	}
}

func (e securityEndpoints) updateEntranceQuiz(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	var in UpdateEntranceQuizRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	questions := make([]api.QuizQuestion, 0, len(in.Questions))
	for _, q := range in.Questions {
		questions = append(questions, api.QuizQuestion{
			QuestionID:   q.QuestionID,
			Prompt:       q.Prompt,
			Options:      q.Options,
			CorrectIndex: q.CorrectIndex,
			Active:       q.Active,
		})
	}
	updated, err := e.ops.UpdateEntranceQuiz(r.Context(), actor, questions)
	if errors.Is(err, session.ErrInvalidPolicyInput) {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	out := make([]EntranceQuizQuestionInput, 0, len(updated))
	for _, q := range updated {
		out = append(out, EntranceQuizQuestionInput{
			QuestionID:   q.QuestionID,
			Prompt:       q.Prompt,
			Options:      q.Options,
			CorrectIndex: q.CorrectIndex,
			Active:       q.Active,
		})
	}
	e.responder.OK(w, r, EntranceQuizData{Questions: out})
}

func (e securityEndpoints) verifyMagicLink() stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		var in MagicLinkVerifyRequest
		if !e.responder.Decode(w, r, &in) {
			return
		}
		meta := extractSessionMeta(r, e.actions.PeerExtractor, e.actions.GeoIP, in.DeviceFingerprint)
		res := e.ops.LoginWithMagicLink(r.Context(), signin.MagicLinkInput{
			Token:              in.Token,
			UserAgent:          r.UserAgent(),
			DeviceFingerprint:  in.DeviceFingerprint,
			CancelDeactivation: in.CancelDeactivation,
			Locale:             preferredLocale(r),
			SessionMeta:        meta,
		})
		e.writeSignInResult(w, r, res)
	}
}

func (e securityEndpoints) trustSession(w stdhttp.ResponseWriter, r *stdhttp.Request, principal access.Principal) {
	e.setSessionTrust(w, r, principal, true)
}

func (e securityEndpoints) untrustSession(w stdhttp.ResponseWriter, r *stdhttp.Request, principal access.Principal) {
	e.setSessionTrust(w, r, principal, false)
}

func (e securityEndpoints) setSessionTrust(w stdhttp.ResponseWriter, r *stdhttp.Request, principal access.Principal, trusted bool) {
	w.Header().Set("Cache-Control", "no-store")
	sid := strings.TrimSpace(r.PathValue("sessionId"))
	if sid == "" {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	matched, err := e.ops.SetSessionTrusted(r.Context(), principal, sid, trusted)
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	if !matched {
		e.writeError(w, r, stdhttp.StatusNotFound, "accounts.session_not_found", nil)
		return
	}
	e.responder.OK(w, r, SessionTrustData{SessionID: sid, Trusted: trusted})
}

func (e securityEndpoints) requestDeactivation(w stdhttp.ResponseWriter, r *stdhttp.Request, principal access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	var in RequestDeactivationRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	out := e.ops.RequestDeactivation(r.Context(), principal, in.Password, in.CoolingOffDays)
	switch out.Status {
	case session.DeactivationScheduled:
		if e.cookies != nil {
			e.cookies.ClearSessionForRequest(w, r)
		}
		e.responder.OK(w, r, DeactivationData{
			AccountID:               out.Record.AccountID,
			UID:                     out.Record.UID,
			LifecycleState:          out.Record.LifecycleState,
			DeactivationRequestedAt: formatRFC3339Millis(out.Record.DeactivationRequestedAt),
			CoolingOffDays:          out.Record.CoolingOffDays,
			ScheduledDeletionAt:     formatRFC3339Millis(out.Record.ScheduledDeletionAt),
		})
	case session.DeactivationInvalidInput:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
	case session.DeactivationPasswordTooLong:
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.password_too_long", map[string]any{"maxBytes": credentials.MaxPasswordBytes})
	case session.DeactivationPasswordInvalid:
		e.writeError(w, r, stdhttp.StatusUnauthorized, "accounts.old_password_invalid", nil)
	case session.DeactivationAlreadyActive:
		e.writeError(w, r, stdhttp.StatusConflict, "accounts.already_deactivating", nil)
	case session.DeactivationMemorialized:
		e.writeError(w, r, stdhttp.StatusForbidden, "accounts.account_memorialized", nil)
	default:
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
	}
}

func (e securityEndpoints) cancelDeactivation() stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		var in CancelDeactivationRequest
		if !e.responder.Decode(w, r, &in) {
			return
		}
		meta := extractSessionMeta(r, e.actions.PeerExtractor, e.actions.GeoIP, in.DeviceFingerprint)
		res := e.ops.CancelDeactivation(r.Context(), signin.CancelDeactivationInput{
			Email:             in.Email,
			Identifier:        in.Identifier,
			Password:          in.Password,
			UserAgent:         r.UserAgent(),
			DeviceFingerprint: in.DeviceFingerprint,
			Locale:            preferredLocale(r),
			SessionMeta:       meta,
		})
		e.writeSignInResult(w, r, res)
	}
}

func (e securityEndpoints) memorialize(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	var in MemorializeRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	res, err := e.ops.Memorialize(r.Context(), actor, uid, in.Reason, in.CommentPolicy)
	if errors.Is(err, session.ErrInvalidPolicyInput) {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	if api.IsMissing(err) {
		e.writeError(w, r, stdhttp.StatusNotFound, "accounts.account_not_found", nil)
		return
	}
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	e.responder.OK(w, r, toMemorialData(res))
}

func (e securityEndpoints) unmemorialize(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	res, err := e.ops.Unmemorialize(r.Context(), actor, uid)
	if api.IsMissing(err) {
		e.writeError(w, r, stdhttp.StatusNotFound, "accounts.account_not_found", nil)
		return
	}
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	e.responder.OK(w, r, toMemorialData(res))
}

func toMemorialData(r api.MemorialRecord) MemorialData {
	return MemorialData{
		AccountID:             r.AccountID,
		UID:                   r.UID,
		LifecycleState:        r.LifecycleState,
		MemorializedAt:        formatOptionalMillis(r.MemorializedAt),
		MemorialReason:        r.MemorialReason,
		MemorialCommentPolicy: r.MemorialCommentPolicy,
	}
}
