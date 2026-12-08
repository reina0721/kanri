package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/search/engine/api"
	"github.com/reina0721/kanri/backend/extensions/domains/search/engine/internal/locales"
)

var auditReindex = audit.Define("engine.reindex")

type Guard interface {
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type Handlers struct {
	Service   api.Service
	Guard     Guard
	Responder transport.Responder
	PermCheck PlatformPermCheck
	Audit     audit.Recorder
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/admin/search/status", Handle: h.Guard.RequireActiveSession(h.status)},
		{Method: http.MethodPost, Path: "/api/v1/admin/search/reindex", Handle: h.Guard.RequireActiveSession(h.reindex)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "search"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

type reindexRequest struct {
	SpaceID string `json:"spaceId,omitempty"`
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) requirePerm(w http.ResponseWriter, r *http.Request, p access.Principal, perm string) bool {
	if h.PermCheck == nil || p.AuthMethod == access.AuthPAT {
		h.writeErr(w, r, http.StatusForbidden, "engine.forbidden")
		return false
	}
	ok, err := h.PermCheck.AllowedPermission(r.Context(), p, perm)
	if err != nil || !ok {
		h.writeErr(w, r, http.StatusForbidden, "engine.forbidden")
		return false
	}
	return true
}

func (h Handlers) status(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.requirePerm(w, r, p, "admin.search.read") {
		return
	}
	st, err := h.Service.Status(r.Context())
	if err != nil {
		if errors.Is(err, api.ErrInvalidInput) {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "engine.invalid_input")
			return
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "engine.unavailable")
		return
	}
	lastAt := ""
	if st.LastReindexAt > 0 {
		lastAt = time.UnixMilli(st.LastReindexAt).UTC().Format(time.RFC3339)
	}
	h.Responder.OK(w, r, map[string]any{
		"enabled":         st.Enabled,
		"driver":          st.Driver,
		"ready":           st.Ready,
		"docCount":        st.DocCount,
		"status":          st.Status,
		"lastReindexJob":  st.LastReindexJob,
		"lastReindexAt":   lastAt,
		"lastReindexDocs": st.LastReindexDocs,
	})
}

func (h Handlers) reindex(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.requirePerm(w, r, p, "admin.search.write") {
		return
	}
	var req reindexRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	jobID, indexed, err := h.Service.TriggerReindex(r.Context(), strings.TrimSpace(req.SpaceID))
	if err != nil {
		if errors.Is(err, api.ErrInvalidInput) {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "engine.invalid_input")
			return
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "engine.unavailable")
		return
	}
	if h.Audit != nil {
		_ = audit.Emit(r.Context(), h.Audit, audit.Event{
			Action:  auditReindex,
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("search", strings.TrimSpace(req.SpaceID)),
			Outcome: audit.Succeeded,
		})
	}
	h.Responder.OK(w, r, map[string]any{
		"queued":  jobID != "",
		"jobId":   jobID,
		"indexed": indexed,
	})
}
