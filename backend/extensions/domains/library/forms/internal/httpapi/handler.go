package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/forms/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/forms/internal/locales"
)

type Guard interface {
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	Optional(func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type Handlers struct {
	Store     api.Store
	Guard     Guard
	PermCheck PlatformPermCheck
	Responder transport.Responder
	Clock     clock.Source
}

func (h Handlers) Register(r transport.Routes) error {
	routes := []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/form", Handle: h.Guard.RequireActiveSession(h.getForm)},
		{Method: http.MethodPut, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/form", Handle: h.Guard.RequireActiveSession(h.saveForm)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/form/policy", Handle: h.Guard.RequireActiveSession(h.getPolicy)},
		{Method: http.MethodPatch, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/form/policy", Handle: h.Guard.RequireActiveSession(h.updatePolicy)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/form/policy/regenerate-token", Handle: h.Guard.RequireActiveSession(h.regenerateToken)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/form/analytics", Handle: h.Guard.RequireActiveSession(h.getAnalytics)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/form/submissions", Handle: h.Guard.RequireActiveSession(h.listSubmissions)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/form/submissions/export", Handle: h.Guard.RequireActiveSession(h.exportSubmissions)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/form/submissions/{submissionId}", Handle: h.Guard.RequireActiveSession(h.deleteSubmission)},
		{Method: http.MethodGet, Path: "/api/v1/forms/public/{shareToken}", Handle: h.Guard.Optional(h.getPublicForm)},
		{Method: http.MethodPost, Path: "/api/v1/forms/public/{shareToken}", Handle: h.Guard.Optional(h.submitPublicForm)},
		{Method: http.MethodGet, Path: "/api/v1/forms/public/{shareToken}/my-submissions", Handle: h.Guard.RequireActiveSession(h.listMySubmissions)},
		{Method: http.MethodPost, Path: "/api/v1/forms/public/{shareToken}/upload-grant", Handle: h.Guard.Optional(h.issueUploadGrant)},
		{Method: http.MethodGet, Path: "/api/v1/admin/forms", Handle: h.Guard.RequireActiveSession(h.adminListForms)},
		{Method: http.MethodPost, Path: "/api/v1/admin/forms/{formId}/status", Handle: h.Guard.RequireActiveSession(h.adminSetStatus)},
	}
	for _, rt := range routes {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "forms"
		rt.OperationName = rt.ID
		if err := r.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h Handlers) actorFromPrincipal(ctx context.Context, p access.Principal) api.Actor {
	super := false
	if h.PermCheck != nil && p.AccountID != "" && !p.IsScopedToken() {
		if ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.spaces.override-acl"); err == nil && ok {
			super = true
		}
	}
	return api.Actor{
		AccountID:  p.AccountID,
		SuperAdmin: super,
	}
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	code := "forms.internal_error"
	switch {
	case errors.Is(err, api.ErrNotFound):
		status = http.StatusNotFound
		code = "forms.not_found"
	case errors.Is(err, api.ErrForbidden):
		status = http.StatusForbidden
		code = "forms.forbidden"
	case errors.Is(err, api.ErrFormClosed):
		status = http.StatusGone
		code = "forms.closed"
	case errors.Is(err, api.ErrSubmissionLimit):
		status = http.StatusTooManyRequests
		code = "forms.submission_limit_reached"
	case errors.Is(err, api.ErrInvalidPassword):
		status = http.StatusUnauthorized
		code = "forms.invalid_password"
	case errors.Is(err, api.ErrUploadGrantDenied):
		status = http.StatusForbidden
		code = "forms.upload_grant_denied"
	case errors.Is(err, api.ErrInvalidInput):
		status = http.StatusBadRequest
		code = "forms.invalid_input"
	}
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) getForm(w http.ResponseWriter, r *http.Request, p access.Principal) {
	def, err := h.Store.GetForm(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), h.actorFromPrincipal(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, def)
}

func (h Handlers) saveForm(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body api.FormDefinition
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		h.writeErr(w, r, api.ErrInvalidInput)
		return
	}
	saved, err := h.Store.SaveForm(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), body, h.actorFromPrincipal(r.Context(), p), clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, saved)
}

func (h Handlers) getPolicy(w http.ResponseWriter, r *http.Request, p access.Principal) {
	pol, err := h.Store.GetPolicy(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), h.actorFromPrincipal(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, pol)
}

func (h Handlers) updatePolicy(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body api.UpdatePolicyInput
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		h.writeErr(w, r, api.ErrInvalidInput)
		return
	}
	pol, err := h.Store.UpdatePolicy(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), body, h.actorFromPrincipal(r.Context(), p), clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, pol)
}

func (h Handlers) regenerateToken(w http.ResponseWriter, r *http.Request, p access.Principal) {
	pol, err := h.Store.RegenerateShareToken(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), h.actorFromPrincipal(r.Context(), p), clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, pol)
}

func (h Handlers) getAnalytics(w http.ResponseWriter, r *http.Request, p access.Principal) {
	res, err := h.Store.GetAnalytics(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), h.actorFromPrincipal(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, res)
}

func (h Handlers) listSubmissions(w http.ResponseWriter, r *http.Request, p access.Principal) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	items, total, err := h.Store.ListSubmissions(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), h.actorFromPrincipal(r.Context(), p), page, pageSize)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{"items": items, "total": total})
}

func (h Handlers) exportSubmissions(w http.ResponseWriter, r *http.Request, p access.Principal) {
	data, fileName, err := h.Store.ExportSubmissionsCSV(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), h.actorFromPrincipal(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	if cd := mime.FormatMediaType("attachment", map[string]string{"filename": fileName}); cd != "" {
		w.Header().Set("Content-Disposition", cd)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h Handlers) deleteSubmission(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if err := h.Store.DeleteSubmission(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), r.PathValue("submissionId"), h.actorFromPrincipal(r.Context(), p)); err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{"deleted": true})
}

func (h Handlers) getPublicForm(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	var actor *api.Actor
	if p != nil {
		a := h.actorFromPrincipal(r.Context(), *p)
		actor = &a
	}
	password := r.Header.Get("X-Form-Password")
	if password == "" {
		password = r.URL.Query().Get("password")
	}
	view, err := h.Store.GetPublicForm(r.Context(), r.PathValue("shareToken"), password, actor)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, view)
}

func (h Handlers) submitPublicForm(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	var body struct {
		Password        string         `json:"password"`
		GuestTicket     string         `json:"guestTicket"`
		Answers         map[string]any `json:"answers"`
		DurationSeconds int            `json:"durationSeconds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		h.writeErr(w, r, api.ErrInvalidInput)
		return
	}
	var actor *api.Actor
	if p != nil {
		a := h.actorFromPrincipal(r.Context(), *p)
		actor = &a
	}
	sub, err := h.Store.SubmitPublicForm(r.Context(), r.PathValue("shareToken"), body.Password, body.GuestTicket, body.Answers, body.DurationSeconds, actor, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, sub)
}

func (h Handlers) listMySubmissions(w http.ResponseWriter, r *http.Request, p access.Principal) {
	items, err := h.Store.ListMyPublicSubmissions(r.Context(), r.PathValue("shareToken"), h.actorFromPrincipal(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{"items": items})
}

func (h Handlers) issueUploadGrant(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	var body struct {
		QuestionID string `json:"questionId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		h.writeErr(w, r, api.ErrInvalidInput)
		return
	}
	var actor *api.Actor
	if p != nil {
		a := h.actorFromPrincipal(r.Context(), *p)
		actor = &a
	}
	grant, err := h.Store.IssueGuestUploadGrant(r.Context(), r.PathValue("shareToken"), body.QuestionID, actor, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, grant)
}

func (h Handlers) requireAdmin(ctx context.Context, p access.Principal, perm string) bool {
	if h.PermCheck == nil {
		return false
	}
	ok, err := h.PermCheck.AllowedPermission(ctx, p, perm)
	return err == nil && ok
}

func (h Handlers) adminListForms(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.requireAdmin(r.Context(), p, "admin.shares.read") {
		h.writeErr(w, r, api.ErrForbidden)
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	items, total, err := h.Store.AdminListForms(r.Context(), r.URL.Query().Get("status"), r.URL.Query().Get("accessScope"), page, pageSize)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{"items": items, "total": total})
}

func (h Handlers) adminSetStatus(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.requireAdmin(r.Context(), p, "admin.shares.write") {
		h.writeErr(w, r, api.ErrForbidden)
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		h.writeErr(w, r, api.ErrInvalidInput)
		return
	}
	pol, err := h.Store.AdminSetFormStatus(r.Context(), r.PathValue("formId"), body.Status, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, pol)
}
