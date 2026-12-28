package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/forms/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/forms/internal/locales"
)

type submitRateLimiter struct {
	mu      sync.Mutex
	buckets map[string][]int64
}

func newSubmitRateLimiter() *submitRateLimiter {
	return &submitRateLimiter{buckets: make(map[string][]int64)}
}

func (rl *submitRateLimiter) allow(key string, limit int, nowMs int64) bool {
	if rl == nil || limit <= 0 {
		return true
	}
	const windowMs = int64(60_000)
	cutoff := nowMs - windowMs
	rl.mu.Lock()
	defer rl.mu.Unlock()
	ts := rl.buckets[key]
	kept := ts[:0]
	for _, t := range ts {
		if t > cutoff {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		rl.buckets[key] = kept
		return false
	}
	rl.buckets[key] = append(kept, nowMs)
	return true
}

func extractClientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if idx := strings.IndexByte(xff, ','); idx >= 0 {
			xff = xff[:idx]
		}
		if ip := strings.TrimSpace(xff); ip != "" {
			return ip
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-Ip")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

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
	limiter   *submitRateLimiter
}

func (h Handlers) Register(r transport.Routes) error {
	if h.limiter == nil {
		h.limiter = newSubmitRateLimiter()
	}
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
		{Method: http.MethodPost, Path: "/api/v1/forms/public/{shareToken}/attachments", Handle: h.Guard.Optional(h.uploadAttachment)},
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
	var vce api.VersionConflictError
	if errors.As(err, &vce) {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusConflict, "forms.version_conflict", map[string]any{
			"expectedSchemaVersion": vce.ExpectedSchemaVersion,
			"currentSchemaVersion":  vce.CurrentSchemaVersion,
			"currentDefinition":     vce.CurrentDefinition,
		})
		return
	}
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
	case errors.Is(err, api.ErrRateLimited):
		status = http.StatusTooManyRequests
		code = "forms.rate_limited"
	case errors.Is(err, api.ErrInvalidPassword):
		status = http.StatusUnauthorized
		code = "forms.invalid_password"
	case errors.Is(err, api.ErrUploadGrantDenied):
		status = http.StatusForbidden
		code = "forms.upload_grant_denied"
	case errors.Is(err, api.ErrConflict):
		status = http.StatusConflict
		code = "forms.conflict"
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
	previewParam := strings.TrimSpace(r.URL.Query().Get("preview"))
	preview := previewParam == "1" || strings.EqualFold(previewParam, "true")
	view, err := h.Store.GetPublicForm(r.Context(), r.PathValue("shareToken"), password, preview, actor)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, view)
}

func (h Handlers) submitPublicForm(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	shareToken := r.PathValue("shareToken")
	nowMs := clock.Now(h.Clock).UnixMilli()
	if h.limiter != nil {
		limit := h.Store.PublicRateLimitPerMinute(r.Context())
		if limit > 0 {
			rateKey := shareToken + "|" + extractClientIP(r)
			if !h.limiter.allow(rateKey, limit, nowMs) {
				h.writeErr(w, r, api.ErrRateLimited)
				return
			}
		}
	}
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
	if body.Password == "" {
		body.Password = r.Header.Get("X-Form-Password")
	}
	var actor *api.Actor
	if p != nil {
		a := h.actorFromPrincipal(r.Context(), *p)
		actor = &a
	}
	sub, err := h.Store.SubmitPublicForm(r.Context(), shareToken, body.Password, body.GuestTicket, body.Answers, body.DurationSeconds, actor, nowMs)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, sub)
}

func (h Handlers) listMySubmissions(w http.ResponseWriter, r *http.Request, p access.Principal) {
	password := r.Header.Get("X-Form-Password")
	if password == "" {
		password = r.URL.Query().Get("password")
	}
	items, err := h.Store.ListMyPublicSubmissions(r.Context(), r.PathValue("shareToken"), password, h.actorFromPrincipal(r.Context(), p))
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
	password := r.Header.Get("X-Form-Password")
	if password == "" {
		password = r.URL.Query().Get("password")
	}
	var actor *api.Actor
	if p != nil {
		a := h.actorFromPrincipal(r.Context(), *p)
		actor = &a
	}
	grant, err := h.Store.IssueGuestUploadGrant(r.Context(), r.PathValue("shareToken"), password, body.QuestionID, actor, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, grant)
}

func (h Handlers) uploadAttachment(w http.ResponseWriter, r *http.Request, _ *access.Principal) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		h.writeErr(w, r, api.ErrInvalidInput)
		return
	}
	grantToken := strings.TrimSpace(r.Header.Get("X-Form-Upload-Grant"))
	if grantToken == "" {
		grantToken = strings.TrimSpace(r.Header.Get("X-Upload-Grant"))
	}
	if grantToken == "" {
		grantToken = strings.TrimSpace(r.FormValue("grantToken"))
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		h.writeErr(w, r, api.ErrInvalidInput)
		return
	}
	defer func() { _ = file.Close() }()
	mimeType := ""
	if header != nil && header.Header != nil {
		mimeType = header.Header.Get("Content-Type")
	}
	fileName := ""
	var fileSize int64
	if header != nil {
		fileName = header.Filename
		fileSize = header.Size
	}
	res, err := h.Store.UploadGuestAttachment(
		r.Context(),
		r.PathValue("shareToken"),
		grantToken,
		fileName,
		mimeType,
		file,
		fileSize,
		clock.Now(h.Clock).UnixMilli(),
	)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, res)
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
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	res, err := h.Store.AdminListForms(r.Context(), api.AdminListFormsFilter{
		SpaceID:     q.Get("spaceId"),
		Query:       q.Get("q"),
		Status:      q.Get("status"),
		AccessScope: q.Get("accessScope"),
		Page:        page,
		PageSize:    pageSize,
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	meta := &transport.Meta{
		Page: &transport.PageMeta{
			Page:     res.Page,
			PageSize: res.PageSize,
			Total:    res.Total,
			HasMore:  int64(res.Page*res.PageSize) < res.Total,
		},
	}
	h.Responder.OK(w, r, res, meta)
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
