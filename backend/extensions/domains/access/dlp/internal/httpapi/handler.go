package httpapi

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/locales"
)

var (
	auditStepUpSend   = audit.Define("dlp.stepup.email_send")
	auditStepUpVerify = audit.Define("dlp.stepup.verify")
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type Handlers struct {
	Store         api.Store
	Guard         Guard
	Responder     transport.Responder
	PeerExtractor geoip.PeerExtractor
	Audit         audit.Recorder
	Admission     admission.Policy
	Clock         clock.Source
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/security/dlp/status", Handle: h.Guard.RequireSession(h.getStatus)},
		{Method: http.MethodPost, Path: "/api/v1/security/step-up/email-code", Handle: h.Guard.RequireActiveSession(h.sendEmailCode)},
		{Method: http.MethodPost, Path: "/api/v1/security/step-up/verify", Handle: h.Guard.RequireActiveSession(h.verifyStepUp)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "dlp"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

type verifyStepUpRequest struct {
	Method   string `json:"method"`
	Code     string `json:"code"`
	Scope    string `json:"scope,omitempty"`
	TargetID string `json:"targetId,omitempty"`
}

func (h Handlers) clientIP(r *http.Request) string {
	if h.PeerExtractor != nil {
		if addr, ok := h.PeerExtractor.ClientIP(r); ok && addr.IsValid() {
			return addr.Unmap().String()
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "dlp.invalid_input")
	case errors.Is(err, api.ErrForbidden):
		h.writeErr(w, r, http.StatusForbidden, "dlp.forbidden")
	case errors.Is(err, api.ErrCodeInvalid):
		h.writeErr(w, r, http.StatusUnauthorized, "dlp.code_invalid")
	case errors.Is(err, api.ErrCodeExpired):
		h.writeErr(w, r, http.StatusUnauthorized, "dlp.code_expired")
	case errors.Is(err, api.ErrTooManyAttempts):
		h.writeErr(w, r, http.StatusTooManyRequests, "dlp.too_many_attempts")
	case errors.Is(err, api.ErrMailUnavailable):
		h.writeErr(w, r, http.StatusServiceUnavailable, "dlp.mail_unavailable")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "dlp.unavailable")
	}
}

func (h Handlers) getStatus(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	status, err := h.Store.GetStatus(r.Context(), p.AccountID, p.SessionID, h.clientIP(r))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	grants := make([]map[string]any, 0, len(status.ActiveGrants))
	for _, g := range status.ActiveGrants {
		grants = append(grants, map[string]any{
			"scope":     g.Scope,
			"targetId":  g.TargetID,
			"method":    g.Method,
			"expiresAt": fmtTime(g.ExpiresAt),
		})
	}
	h.Responder.OK(w, r, map[string]any{
		"clientIp":                         status.ClientIP,
		"downloadIpAllowed":                status.DownloadIPAllowed,
		"syncIpAllowed":                    status.SyncIPAllowed,
		"requireStepUpOnAclChange":         status.RequireStepUpOnACLChange,
		"requireStepUpOnSensitiveDownload": status.RequireStepUpOnSensitiveDownload,
		"stepUpTtlMinutes":                 status.StepUpTTLMinutes,
		"activeGrants":                     grants,
	})
}

func (h Handlers) sendEmailCode(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Mail, admission.VerifiedUUID(p.AccountID))
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "dlp.rate_limited", nil)
		return
	}
	defer release()
	exp, err := h.Store.SendStepUpEmailCode(r.Context(), p.AccountID, p.SessionID, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditStepUpSend, Actor: audit.UUID(p.AccountID), Outcome: audit.Failed})
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditStepUpSend, Actor: audit.UUID(p.AccountID), Outcome: audit.Succeeded})
	h.Responder.OK(w, r, map[string]any{
		"sent":      true,
		"expiresAt": fmtTime(exp),
	})
}

func (h Handlers) verifyStepUp(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Login, admission.VerifiedUUID(p.AccountID))
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "dlp.rate_limited", nil)
		return
	}
	defer release()
	var req verifyStepUpRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	status, err := h.Store.VerifyStepUp(r.Context(), api.VerifyStepUpInput{
		AccountID: p.AccountID,
		SessionID: p.SessionID,
		Method:    req.Method,
		Code:      req.Code,
		Scope:     req.Scope,
		TargetID:  req.TargetID,
		Now:       clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditStepUpVerify, Actor: audit.UUID(p.AccountID), Outcome: audit.Denied})
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditStepUpVerify, Actor: audit.UUID(p.AccountID), Outcome: audit.Succeeded})
	h.Responder.OK(w, r, map[string]any{
		"verified":  status.Verified,
		"method":    status.Method,
		"expiresAt": fmtTime(status.ExpiresAt),
	})
}
