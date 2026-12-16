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

type AdminLifecycleOperations interface {
	AdminSoftDelete(context.Context, access.Principal, int64, string) (api.SoftDeleteRecord, error)
	AdminRestore(context.Context, access.Principal, int64) (api.SoftDeleteRecord, error)
	AdminHardDelete(context.Context, access.Principal, int64, string, string) (api.HardDeleteResult, error)
	BulkSoftDelete(context.Context, access.Principal, []int64, string) (api.BulkUserOpResult, error)
	BulkRestore(context.Context, access.Principal, []int64) (api.BulkUserOpResult, error)
	BulkPurge(context.Context, access.Principal, []int64, string, string) (api.BulkUserOpResult, error)
	RecycleBinSummary(context.Context) (api.RecycleBinSummary, error)
	PurgeExpiredRecycleBin(context.Context, access.Principal, string, string) (api.PurgeExpiredResult, error)
	InspectDeleteImpact(context.Context, int64) (api.AccountDeleteImpact, error)
	InspectBulkDeleteImpact(context.Context, []int64) (api.BulkDeleteImpactSummary, error)
}

type AnalyticsGovernanceOperations interface {
	GetActivityAnalytics(context.Context, int) (api.ActivityAnalytics, error)
	GetSecurityPosture(context.Context, int) (api.SecurityPosture, error)
	ListOrgSessions(context.Context, api.OrgSessionFilter) (api.OrgSessionList, error)
	AdminRevokeOrgSession(context.Context, access.Principal, string) (string, error)
	AdminBulkRevokeOrgSessions(context.Context, access.Principal, api.BulkRevokeSessionsInput) (api.BulkRevokeSessionsResult, error)
}

type bearerOnlyGuard interface {
	RequireBearerOnly(string, func(stdhttp.ResponseWriter, *stdhttp.Request, access.Principal)) stdhttp.HandlerFunc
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
	requireBearerOrPerm := func(perm string, fn func(stdhttp.ResponseWriter, *stdhttp.Request, access.Principal)) stdhttp.HandlerFunc {
		if bg, ok := guard.(bearerOnlyGuard); ok {
			return bg.RequireBearerOnly(perm, fn)
		}
		return guard.RequirePermission(perm, fn)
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
		{"DELETE", "/api/v1/admin/users/{uid}", "admin.users.delete", guard.RequirePermission("admin.users.delete", e.softDeleteUser)},
		{"POST", "/api/v1/admin/users/{uid}/restore", "admin.users.delete", guard.RequirePermission("admin.users.delete", e.restoreUser)},
		{"DELETE", "/api/v1/admin/users/{uid}/purge", "admin.users.purge", requireBearerOrPerm("admin.users.purge", e.hardDeleteUser)},
		{"POST", "/api/v1/admin/users/bulk-soft-delete", "admin.users.delete", guard.RequirePermission("admin.users.delete", e.bulkSoftDeleteUsers)},
		{"POST", "/api/v1/admin/users/bulk-restore", "admin.users.delete", guard.RequirePermission("admin.users.delete", e.bulkRestoreUsers)},
		{"POST", "/api/v1/admin/users/bulk-purge", "admin.users.purge", requireBearerOrPerm("admin.users.purge", e.bulkPurgeUsers)},
		{"GET", "/api/v1/admin/users/recycle-bin/summary", "admin.users.read", guard.RequirePermission("admin.users.read", e.recycleBinSummary)},
		{"POST", "/api/v1/admin/users/recycle-bin/purge-expired", "admin.users.purge", requireBearerOrPerm("admin.users.purge", e.purgeExpiredRecycleBin)},
		{"GET", "/api/v1/admin/users/{uid}/delete-impact", "admin.users.read", guard.RequirePermission("admin.users.read", e.deleteImpact)},
		{"POST", "/api/v1/admin/users/delete-impact", "admin.users.read", guard.RequirePermission("admin.users.read", e.bulkDeleteImpact)},
		{"GET", "/api/v1/admin/analytics/activity", "admin.users.read", guard.RequirePermission("admin.users.read", e.adminActivityAnalytics)},
		{"GET", "/api/v1/admin/security/posture", "admin.users.read", guard.RequirePermission("admin.users.read", e.adminSecurityPosture)},
		{"GET", "/api/v1/admin/sessions", "admin.users.read", guard.RequirePermission("admin.users.read", e.adminListOrgSessions)},
		{"DELETE", "/api/v1/admin/sessions/{sessionId}", "admin.accounts.moderate", requireBearerOrPerm("admin.accounts.moderate", e.adminRevokeOrgSession)},
		{"POST", "/api/v1/admin/sessions/revoke-bulk", "admin.accounts.moderate", requireBearerOrPerm("admin.accounts.moderate", e.adminBulkRevokeOrgSessions)},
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
	case session.DeactivationLegalHold:
		e.writeError(w, r, stdhttp.StatusLocked, "accounts.legal_hold_active", nil)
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

func (e securityEndpoints) adminActivityAnalytics(w stdhttp.ResponseWriter, r *stdhttp.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ag, ok := e.ops.(AnalyticsGovernanceOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	days := 30
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 1 && n <= 365 {
			days = n
		}
	}
	res, err := ag.GetActivityAnalytics(r.Context(), days)
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	series := make([]map[string]any, 0, len(res.Series))
	for _, pt := range res.Series {
		series = append(series, map[string]any{
			"date":          pt.Date,
			"dau":           pt.DAU,
			"mauRolling30d": pt.MAURolling30d,
		})
	}
	e.responder.OK(w, r, map[string]any{
		"days":                res.Days,
		"todayDau":            res.TodayDAU,
		"wau7d":               res.WAU7d,
		"mau30d":              res.MAU30d,
		"totalAccounts":       res.TotalAccounts,
		"activeSessionsCount": res.ActiveSessionsCount,
		"series":              series,
	})
}

func (e securityEndpoints) adminSecurityPosture(w stdhttp.ResponseWriter, r *stdhttp.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ag, ok := e.ops.(AnalyticsGovernanceOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	days := 30
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 1 && n <= 365 {
			days = n
		}
	}
	res, err := ag.GetSecurityPosture(r.Context(), days)
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	metrics := make([]map[string]any, 0, len(res.DailyMetrics))
	for _, m := range res.DailyMetrics {
		metrics = append(metrics, map[string]any{
			"date":              m.Date,
			"loginSuccesses":    m.LoginSuccesses,
			"loginFailures":     m.LoginFailures,
			"lockoutsTriggered": m.LockoutsTriggered,
		})
	}
	e.responder.OK(w, r, map[string]any{
		"days":                 res.Days,
		"totalAccounts":        res.TotalAccounts,
		"mfaEnabledCount":      res.MFAEnabledCount,
		"mfaTotpCount":         res.MFATOTPCount,
		"mfaEmailCount":        res.MFAEmailCount,
		"mfaCoveragePercent":   res.MFACoveragePercent,
		"currentlyLockedCount": res.CurrentlyLockedCount,
		"activeSessionsCount":  res.ActiveSessionsCount,
		"dailyMetrics":         metrics,
	})
}

func (e securityEndpoints) adminListOrgSessions(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ag, ok := e.ops.(AnalyticsGovernanceOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	q := r.URL.Query()
	filter := api.OrgSessionFilter{
		AccountID:  strings.TrimSpace(q.Get("accountId")),
		EmailQuery: strings.TrimSpace(q.Get("email")),
		GeoCountry: strings.TrimSpace(q.Get("geoCountry")),
		Page:       1,
		PageSize:   30,
	}
	if raw := strings.TrimSpace(q.Get("uid")); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			filter.UID = n
		}
	}
	if raw := strings.TrimSpace(q.Get("trusted")); raw == "true" || raw == "false" {
		b := raw == "true"
		filter.Trusted = &b
	}
	if raw := strings.TrimSpace(q.Get("page")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			filter.Page = n
		}
	}
	if raw := strings.TrimSpace(q.Get("pageSize")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			filter.PageSize = n
		}
	}
	res, err := ag.ListOrgSessions(r.Context(), filter)
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	items := make([]map[string]any, 0, len(res.Items))
	for _, it := range res.Items {
		items = append(items, map[string]any{
			"sessionId":  it.SessionID,
			"accountId":  it.AccountID,
			"uid":        it.UID,
			"email":      it.Email,
			"userAgent":  it.UserAgent,
			"maskedIp":   it.MaskedIP,
			"geoCountry": it.GeoCountry,
			"geoRegion":  it.GeoRegion,
			"geoCity":    it.GeoCity,
			"trusted":    it.Trusted,
			"trustedAt":  formatOptionalMillis(it.TrustedAt),
			"createdAt":  formatRFC3339Millis(it.CreatedAt),
			"lastSeenAt": formatRFC3339Millis(it.LastSeenAt),
			"expiresAt":  formatRFC3339Millis(it.ExpiresAt),
			"current":    actor.SessionID != "" && it.SessionID == actor.SessionID,
		})
	}
	e.responder.OK(w, r, items, &transport.Meta{
		Page: &transport.PageMeta{
			Page:     filter.Page,
			PageSize: filter.PageSize,
			Total:    res.Total,
			HasMore:  int64(filter.Page*filter.PageSize) < res.Total,
		},
	})
}

func (e securityEndpoints) adminRevokeOrgSession(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ag, ok := e.ops.(AnalyticsGovernanceOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	sid := strings.TrimSpace(r.PathValue("sessionId"))
	targetAcct, err := ag.AdminRevokeOrgSession(r.Context(), actor, sid)
	if errors.Is(err, api.ErrCannotRevokeCurrentSession) {
		e.writeError(w, r, stdhttp.StatusConflict, "accounts.cannot_revoke_current_session", nil)
		return
	}
	if errors.Is(err, api.ErrSessionNotFound) {
		e.writeError(w, r, stdhttp.StatusNotFound, "accounts.session_not_found", nil)
		return
	}
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	e.responder.OK(w, r, map[string]any{"sessionId": sid, "accountId": targetAcct, "revoked": true})
}

func (e securityEndpoints) adminBulkRevokeOrgSessions(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ag, ok := e.ops.(AnalyticsGovernanceOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	var req struct {
		SessionIDs       []string `json:"sessionIds,omitempty"`
		AccountIDs       []string `json:"accountIds,omitempty"`
		InactiveBeforeMs int64    `json:"inactiveBeforeMs,omitempty"`
	}
	if !e.responder.Decode(w, r, &req) {
		return
	}
	if len(req.SessionIDs) == 0 && len(req.AccountIDs) == 0 && req.InactiveBeforeMs <= 0 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	res, err := ag.AdminBulkRevokeOrgSessions(r.Context(), actor, api.BulkRevokeSessionsInput{
		SessionIDs:       req.SessionIDs,
		AccountIDs:       req.AccountIDs,
		InactiveBeforeMs: req.InactiveBeforeMs,
	})
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	e.responder.OK(w, r, map[string]any{"revokedCount": res.RevokedCount})
}

func toSoftDeleteData(r api.SoftDeleteRecord) SoftDeleteData {
	return SoftDeleteData{
		AccountID:        r.AccountID,
		UID:              r.UID,
		LifecycleState:   r.LifecycleState,
		DeletedAt:        formatOptionalMillis(r.DeletedAt),
		DeletedBy:        r.DeletedBy,
		DeleteReason:     r.DeleteReason,
		ScheduledPurgeAt: formatOptionalMillis(r.ScheduledPurgeAt),
	}
}

func (e securityEndpoints) softDeleteUser(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ops, ok := e.ops.(AdminLifecycleOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	var in SoftDeleteUserRequest
	if r.ContentLength != 0 && r.Body != nil {
		if !e.responder.Decode(w, r, &in) {
			return
		}
	}
	res, err := ops.AdminSoftDelete(r.Context(), actor, uid, in.Reason)
	if err != nil {
		switch {
		case errors.Is(err, session.ErrInvalidPolicyInput):
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		case errors.Is(err, session.ErrCannotDeleteSelf):
			e.writeError(w, r, stdhttp.StatusConflict, "accounts.cannot_delete_self", nil)
		case errors.Is(err, session.ErrLastSuperAdmin):
			e.writeError(w, r, stdhttp.StatusConflict, "accounts.last_super_admin", nil)
		case errors.Is(err, session.ErrAccountMemorialized):
			e.writeError(w, r, stdhttp.StatusConflict, "accounts.account_memorialized", nil)
		case errors.Is(err, session.ErrAlreadySoftDeleted):
			e.writeError(w, r, stdhttp.StatusConflict, "accounts.already_soft_deleted", nil)
		case api.IsMissing(err):
			e.writeError(w, r, stdhttp.StatusNotFound, "accounts.account_not_found", nil)
		default:
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		}
		return
	}
	e.responder.OK(w, r, toSoftDeleteData(res))
}

func (e securityEndpoints) restoreUser(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ops, ok := e.ops.(AdminLifecycleOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	res, err := ops.AdminRestore(r.Context(), actor, uid)
	if err != nil {
		switch {
		case errors.Is(err, session.ErrInvalidPolicyInput):
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		case errors.Is(err, session.ErrNotSoftDeleted):
			e.writeError(w, r, stdhttp.StatusConflict, "accounts.not_soft_deleted", nil)
		case api.IsMissing(err):
			e.writeError(w, r, stdhttp.StatusNotFound, "accounts.account_not_found", nil)
		default:
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		}
		return
	}
	e.responder.OK(w, r, toSoftDeleteData(res))
}

func (e securityEndpoints) hardDeleteUser(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ops, ok := e.ops.(AdminLifecycleOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	var in HardDeleteUserRequest
	if r.ContentLength != 0 && r.Body != nil {
		if !e.responder.Decode(w, r, &in) {
			return
		}
	}
	res, err := ops.AdminHardDelete(r.Context(), actor, uid, in.Reason, in.ConfirmUsername)
	if err != nil {
		switch {
		case errors.Is(err, session.ErrInvalidPolicyInput):
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		case errors.Is(err, session.ErrConfirmUsernameMismatch):
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.confirm_username_mismatch", nil)
		case errors.Is(err, session.ErrHardDeleteDisabled):
			e.writeError(w, r, stdhttp.StatusForbidden, "accounts.hard_delete_disabled", nil)
		case errors.Is(err, session.ErrCannotDeleteSelf):
			e.writeError(w, r, stdhttp.StatusConflict, "accounts.cannot_delete_self", nil)
		case errors.Is(err, session.ErrLastSuperAdmin):
			e.writeError(w, r, stdhttp.StatusConflict, "accounts.last_super_admin", nil)
		case errors.Is(err, session.ErrAccountMemorialized):
			e.writeError(w, r, stdhttp.StatusConflict, "accounts.account_memorialized", nil)
		case errors.Is(err, session.ErrSoftDeleteRequired):
			e.writeError(w, r, stdhttp.StatusConflict, "accounts.soft_delete_required", nil)
		case errors.Is(err, session.ErrLegalHoldActive):
			e.writeError(w, r, stdhttp.StatusLocked, "accounts.legal_hold_active", nil)
		case api.IsMissing(err):
			e.writeError(w, r, stdhttp.StatusNotFound, "accounts.account_not_found", nil)
		default:
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		}
		return
	}
	e.responder.OK(w, r, HardDeleteData{
		AccountID: res.AccountID,
		UID:       res.UID,
		Purged:    res.Purged,
	})
}

func (e securityEndpoints) bulkSoftDeleteUsers(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ops, ok := e.ops.(AdminLifecycleOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	var in BulkSoftDeleteRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	res, err := ops.BulkSoftDelete(r.Context(), actor, in.UIDs, in.Reason)
	if err != nil {
		var limitErr session.BatchLimitError
		if errors.As(err, &limitErr) {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.batch_limit_exceeded", map[string]any{"max": limitErr.Max})
			return
		}
		if errors.Is(err, session.ErrInvalidBulkInput) {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
			return
		}
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	e.responder.OK(w, r, toBulkUserOpData(res))
}

func (e securityEndpoints) bulkRestoreUsers(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ops, ok := e.ops.(AdminLifecycleOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	var in BulkRestoreRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	res, err := ops.BulkRestore(r.Context(), actor, in.UIDs)
	if err != nil {
		var limitErr session.BatchLimitError
		if errors.As(err, &limitErr) {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.batch_limit_exceeded", map[string]any{"max": limitErr.Max})
			return
		}
		if errors.Is(err, session.ErrInvalidBulkInput) {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
			return
		}
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	e.responder.OK(w, r, toBulkUserOpData(res))
}

func (e securityEndpoints) bulkPurgeUsers(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ops, ok := e.ops.(AdminLifecycleOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	var in BulkPurgeRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	res, err := ops.BulkPurge(r.Context(), actor, in.UIDs, in.Reason, in.ConfirmPhrase)
	if err != nil {
		var limitErr session.BatchLimitError
		if errors.As(err, &limitErr) {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.batch_limit_exceeded", map[string]any{"max": limitErr.Max})
			return
		}
		switch {
		case errors.Is(err, session.ErrHardDeleteDisabled):
			e.writeError(w, r, stdhttp.StatusForbidden, "accounts.hard_delete_disabled", nil)
		case errors.Is(err, session.ErrConfirmPhraseMismatch):
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.confirm_phrase_mismatch", nil)
		case errors.Is(err, session.ErrInvalidBulkInput):
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		default:
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		}
		return
	}
	e.responder.OK(w, r, toBulkUserOpData(res))
}

func (e securityEndpoints) recycleBinSummary(w stdhttp.ResponseWriter, r *stdhttp.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ops, ok := e.ops.(AdminLifecycleOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	sum, err := ops.RecycleBinSummary(r.Context())
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	e.responder.OK(w, r, RecycleBinSummaryData{
		TotalSoftDeleted:                  sum.TotalSoftDeleted,
		ExpiredReadyToPurge:               sum.ExpiredReadyToPurge,
		ExpiringWithin7Days:               sum.ExpiringWithin7Days,
		RetentionDays:                     sum.RetentionDays,
		AutoPurgeEnabled:                  sum.AutoPurgeEnabled,
		AllowAdminHardDelete:              sum.AllowAdminHardDelete,
		RequireSoftDeleteBeforeHardDelete: sum.RequireSoftDeleteBeforeHardDelete,
		BatchPurgeMaxUsers:                sum.BatchPurgeMaxUsers,
	})
}

func (e securityEndpoints) purgeExpiredRecycleBin(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ops, ok := e.ops.(AdminLifecycleOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	var in PurgeExpiredRecycleBinRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	res, err := ops.PurgeExpiredRecycleBin(r.Context(), actor, in.Reason, in.ConfirmPhrase)
	if err != nil {
		switch {
		case errors.Is(err, session.ErrHardDeleteDisabled):
			e.writeError(w, r, stdhttp.StatusForbidden, "accounts.hard_delete_disabled", nil)
		case errors.Is(err, session.ErrConfirmPhraseMismatch):
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.confirm_phrase_mismatch", nil)
		case errors.Is(err, session.ErrInvalidBulkInput):
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		default:
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		}
		return
	}
	failed := make([]BulkUserFailureData, 0, len(res.Failed))
	for _, f := range res.Failed {
		failed = append(failed, BulkUserFailureData{UID: f.UID, Code: f.Code, Message: f.Message})
	}
	e.responder.OK(w, r, PurgeExpiredRecycleBinData{
		PurgedUIDs:           res.PurgedUIDs,
		SkippedLegalHoldUIDs: res.SkippedLegalHoldUIDs,
		Failed:               failed,
		RemainingExpired:     res.RemainingExpired,
	})
}

func toAccountDeleteImpactData(imp api.AccountDeleteImpact) AccountDeleteImpactData {
	counts := imp.DomainCounts
	if counts == nil {
		counts = map[string]map[string]int64{}
	}
	blocks := imp.Blocks
	if blocks == nil {
		blocks = []string{}
	}
	return AccountDeleteImpactData{
		AccountID:        imp.AccountID,
		UID:              imp.UID,
		Email:            imp.Email,
		Username:         imp.Username,
		LifecycleState:   imp.LifecycleState,
		IsSuperAdmin:     imp.IsSuperAdmin,
		IsLastSuperAdmin: imp.IsLastSuperAdmin,
		LegalHoldActive:  imp.LegalHoldActive,
		LegalHoldReason:  imp.LegalHoldReason,
		ActiveSessions:   imp.ActiveSessions,
		DomainCounts:     counts,
		Blocks:           blocks,
	}
}

func (e securityEndpoints) deleteImpact(w stdhttp.ResponseWriter, r *stdhttp.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ops, ok := e.ops.(AdminLifecycleOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	uid, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("uid")), 10, 64)
	if err != nil || uid <= 0 {
		e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
		return
	}
	imp, err := ops.InspectDeleteImpact(r.Context(), uid)
	if err != nil {
		if api.IsMissing(err) {
			e.writeError(w, r, stdhttp.StatusNotFound, "accounts.account_not_found", nil)
			return
		}
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	e.responder.OK(w, r, toAccountDeleteImpactData(imp))
}

func (e securityEndpoints) bulkDeleteImpact(w stdhttp.ResponseWriter, r *stdhttp.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ops, ok := e.ops.(AdminLifecycleOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	var in BulkDeleteImpactRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	sum, err := ops.InspectBulkDeleteImpact(r.Context(), in.UIDs)
	if err != nil {
		var limitErr session.BatchLimitError
		if errors.As(err, &limitErr) {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.batch_limit_exceeded", map[string]any{"max": limitErr.Max})
			return
		}
		if errors.Is(err, session.ErrInvalidBulkInput) {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
			return
		}
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	items := make([]AccountDeleteImpactData, 0, len(sum.Items))
	for _, it := range sum.Items {
		items = append(items, toAccountDeleteImpactData(it))
	}
	e.responder.OK(w, r, BulkDeleteImpactData{
		TotalAccounts:       sum.TotalAccounts,
		LegalHoldCount:      sum.LegalHoldCount,
		LastSuperAdminCount: sum.LastSuperAdminCount,
		MemorializedCount:   sum.MemorializedCount,
		ActiveSessions:      sum.ActiveSessions,
		OwnedSpaces:         sum.OwnedSpaces,
		OwnedNodes:          sum.OwnedNodes,
		ActiveShares:        sum.ActiveShares,
		TeamMemberships:     sum.TeamMemberships,
		ActivePATs:          sum.ActivePATs,
		SyncClients:         sum.SyncClients,
		ActiveLocks:         sum.ActiveLocks,
		Items:               items,
	})
}
