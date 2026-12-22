package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/doceditor"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/officeedit/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/officeedit/internal/locales"
)

const (
	PermEditorRead  = "admin.runtimeconfig.read"
	PermEditorWrite = "admin.runtimeconfig.write"

	maxCallbackBodyBytes = 2 << 20
)

type Guard interface {
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type Handlers struct {
	Service   api.Service
	Guard     Guard
	Responder transport.Responder
	PermCheck PlatformPermCheck
}

type createSessionRequestDTO struct {
	Locale string `json:"locale,omitempty"`
}

type sessionOutcomeDTO struct {
	Mode            string         `json:"mode"`
	FallbackReason  string         `json:"fallbackReason,omitempty"`
	FallbackMessage string         `json:"fallbackMessage,omitempty"`
	Retryable       bool           `json:"retryable,omitempty"`
	SessionID       string         `json:"sessionId,omitempty"`
	ProviderID      string         `json:"providerId,omitempty"`
	ScriptURL       string         `json:"scriptUrl,omitempty"`
	DocumentKey     string         `json:"documentKey,omitempty"`
	EditorConfig    map[string]any `json:"editorConfig,omitempty"`
	LockAcquired    bool           `json:"lockAcquired,omitempty"`
	LockKind        string         `json:"lockKind,omitempty"`
	LockedBy        string         `json:"lockedBy,omitempty"`
	BaseVersionNo   int64          `json:"baseVersionNo,omitempty"`
	ExpiresAt       int64          `json:"expiresAt,omitempty"`
}

type healthSnapshotDTO struct {
	ProviderID    string `json:"providerId"`
	Configured    bool   `json:"configured"`
	Healthy       bool   `json:"healthy"`
	CircuitState  string `json:"circuitState"`
	LatencyMS     int64  `json:"latencyMs,omitempty"`
	LastError     string `json:"lastError,omitempty"`
	CheckedAtUnix int64  `json:"checkedAtUnix,omitempty"`
}

type adminStatusDTO struct {
	Enabled         bool              `json:"enabled"`
	Provider        string            `json:"provider"`
	EditableFormats []string          `json:"editableFormats"`
	MaxFileSizeMB   int               `json:"maxFileSizeMb"`
	AutoLockMode    string            `json:"autoLockMode"`
	ConflictPolicy  string            `json:"conflictPolicy"`
	ActiveSessions  int64             `json:"activeSessions"`
	Health          healthSnapshotDTO `json:"health"`
}

type probeRequestDTO struct {
	Force bool `json:"force,omitempty"`
}

type probeResultDTO struct {
	ProviderID   string `json:"providerId"`
	Configured   bool   `json:"configured"`
	Reachable    bool   `json:"reachable"`
	CircuitState string `json:"circuitState"`
	LatencyMS    int64  `json:"latencyMs"`
	StatusCode   int    `json:"statusCode,omitempty"`
	Message      string `json:"message,omitempty"`
}

func (h Handlers) isSuperAdmin(ctx context.Context, p access.Principal) bool {
	if h.PermCheck == nil || p.AccountID == "" || p.IsScopedToken() {
		return false
	}
	ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.spaces.override-acl")
	return err == nil && ok
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/office-edit/session", Handle: h.Guard.RequireActiveSession(h.createSession)},
		{Method: http.MethodPost, Path: "/api/v1/office-editor/callback/{providerId}/{sessionToken}", Handle: http.HandlerFunc(h.handleCallback)},
		{Method: http.MethodGet, Path: "/api/v1/admin/office-editor/status", Permission: PermEditorRead, Handle: h.Guard.RequirePermission(PermEditorRead, h.adminStatus)},
		{Method: http.MethodPost, Path: "/api/v1/admin/office-editor/probe", Permission: PermEditorWrite, Handle: h.Guard.RequirePermission(PermEditorWrite, h.adminProbe)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "officeedit"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h Handlers) createSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := r.PathValue("spaceId")
	nodeID := r.PathValue("nodeId")
	origin := inferRequestOrigin(r)

	var body createSessionRequestDTO
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &body) {
			return
		}
	}
	locale := strings.TrimSpace(body.Locale)
	if locale == "" {
		locale = strings.TrimSpace(r.Header.Get("Accept-Language"))
		if idx := strings.IndexAny(locale, ",;"); idx > 0 {
			locale = strings.TrimSpace(locale[:idx])
		}
	}

	res, err := h.Service.CreateSession(r.Context(), spaceID, nodeID, origin, api.Actor{
		AccountID:   p.AccountID,
		DisplayName: p.AccountID,
		Locale:      locale,
		SuperAdmin:  h.isSuperAdmin(r.Context(), p),
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Responder.OK(w, r, sessionOutcomeDTO{
		Mode:            res.Mode,
		FallbackReason:  res.FallbackReason,
		FallbackMessage: res.FallbackDetail,
		Retryable:       res.Retryable,
		SessionID:       res.SessionID,
		ProviderID:      res.ProviderID,
		ScriptURL:       res.ScriptURL,
		DocumentKey:     res.DocumentKey,
		EditorConfig:    res.EditorConfig,
		LockAcquired:    res.LockAcquired,
		LockKind:        res.LockKind,
		LockedBy:        res.LockedBy,
		BaseVersionNo:   res.BaseVersionNo,
		ExpiresAt:       res.ExpiresAt,
	})
}

func (h Handlers) handleCallback(w http.ResponseWriter, r *http.Request) {
	providerID := r.PathValue("providerId")
	sessionToken := r.PathValue("sessionToken")

	body, err := io.ReadAll(io.LimitReader(r.Body, maxCallbackBodyBytes+1))
	if err != nil || len(body) > maxCallbackBodyBytes {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"error":1}`))
		return
	}

	headers := make(map[string]string, len(r.Header))
	for k, vals := range r.Header {
		if len(vals) > 0 {
			headers[k] = vals[0]
		}
	}

	outcome := h.Service.HandleCallback(r.Context(), providerID, sessionToken, doceditor.CallbackHTTPRequest{
		Headers: headers,
		Body:    body,
	})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if outcome.Accepted {
		_, _ = w.Write([]byte(`{"error":0}`))
		return
	}
	_, _ = w.Write([]byte(`{"error":1}`))
}

func (h Handlers) adminStatus(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	status, err := h.Service.AdminStatus(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Responder.OK(w, r, adminStatusDTO{
		Enabled:         status.Enabled,
		Provider:        status.Provider,
		EditableFormats: status.EditableFormats,
		MaxFileSizeMB:   status.MaxFileSizeMB,
		AutoLockMode:    status.AutoLockMode,
		ConflictPolicy:  status.ConflictPolicy,
		ActiveSessions:  status.ActiveSessions,
		Health: healthSnapshotDTO{
			ProviderID:    status.Health.ProviderID,
			Configured:    status.Health.Configured,
			Healthy:       status.Health.Healthy,
			CircuitState:  string(status.Health.CircuitState),
			LatencyMS:     status.Health.LatencyMS,
			LastError:     status.Health.LastError,
			CheckedAtUnix: status.Health.CheckedAtUnix,
		},
	})
}

func (h Handlers) adminProbe(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	var body probeRequestDTO
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &body) {
			return
		}
	}
	result, err := h.Service.AdminProbe(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Responder.OK(w, r, probeResultDTO{
		ProviderID:   result.ProviderID,
		Configured:   result.Configured,
		Reachable:    result.Reachable,
		CircuitState: string(result.CircuitState),
		LatencyMS:    result.LatencyMS,
		StatusCode:   result.StatusCode,
		Message:      result.Message,
	})
}

func (h Handlers) writeError(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusBadRequest, "officeedit.invalid_input", nil)
	case errors.Is(err, api.ErrForbidden):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusForbidden, "officeedit.forbidden", nil)
	case errors.Is(err, api.ErrNotFound):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusNotFound, "officeedit.not_found", nil)
	default:
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "officeedit.failed", nil)
	}
}

func inferRequestOrigin(r *http.Request) string {
	scheme := "http"
	if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
		scheme = strings.ToLower(strings.Split(proto, ",")[0])
	} else if r.TLS != nil {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = strings.TrimSpace(r.Host)
	}
	if host == "" {
		return ""
	}
	return scheme + "://" + host
}
