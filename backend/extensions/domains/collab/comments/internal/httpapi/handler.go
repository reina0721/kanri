package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/comments/api"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/comments/internal/locales"
)

var (
	auditCommentCreate  = audit.Define("comments.create")
	auditCommentDelete  = audit.Define("comments.delete")
	auditCommentResolve = audit.Define("comments.resolve")
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type Handlers struct {
	Store     api.Store
	PermCheck PlatformPermCheck
	Guard     Guard
	Responder transport.Responder
	Audit     audit.Recorder
	Admission admission.Policy
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/comments", Handle: h.Guard.RequireSession(h.list)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/comments", Handle: h.Guard.RequireActiveSession(h.create)},
		{Method: http.MethodPatch, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/comments/{commentId}", Handle: h.Guard.RequireActiveSession(h.update)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/comments/{commentId}", Handle: h.Guard.RequireActiveSession(h.delete)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/comments/{commentId}/resolve", Handle: h.Guard.RequireActiveSession(h.resolve)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/comments/{commentId}/reopen", Handle: h.Guard.RequireActiveSession(h.reopen)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/comments/{commentId}/attachments/{blobHash}/preview-session", Handle: h.Guard.RequireSession(h.previewAttachmentSession)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/comments/{commentId}/attachments/{blobHash}/download-session", Handle: h.Guard.RequireSession(h.downloadAttachmentSession)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "comments"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h Handlers) actorFor(ctx context.Context, p access.Principal) api.Actor {
	super := false
	if h.PermCheck != nil && p.AccountID != "" && !p.IsScopedToken() {
		if ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.spaces.override-acl"); err == nil && ok {
			super = true
		}
	}
	return api.Actor{AccountID: p.AccountID, SuperAdmin: super}
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func fmtOptTime(ms *int64) *string {
	if ms == nil || *ms <= 0 {
		return nil
	}
	s := fmtTime(*ms)
	return &s
}

type attachmentDTO struct {
	BlobHash  string `json:"blobHash"`
	Filename  string `json:"filename"`
	MIMEType  string `json:"mimeType"`
	SizeBytes int64  `json:"sizeBytes"`
}

type attachmentInputDTO struct {
	BlobHash string `json:"blobHash"`
	Filename string `json:"filename"`
}

type streamGrantDTO struct {
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers,omitempty"`
	ExpiresAt string            `json:"expiresAt"`
}

type commentDTO struct {
	CommentID       string          `json:"commentId"`
	SpaceID         string          `json:"spaceId"`
	NodeID          string          `json:"nodeId"`
	VersionNo       int64           `json:"versionNo,omitempty"`
	ParentCommentID string          `json:"parentCommentId,omitempty"`
	AnchorType      string          `json:"anchorType,omitempty"`
	AnchorRef       string          `json:"anchorRef,omitempty"`
	AnchorRelStart  string          `json:"anchorRelStart,omitempty"`
	AnchorRelEnd    string          `json:"anchorRelEnd,omitempty"`
	Body            string          `json:"body"`
	Attachments     []attachmentDTO `json:"attachments"`
	Mentions        []string        `json:"mentions"`
	Status          string          `json:"status"`
	AuthorAccountID string          `json:"authorAccountId"`
	ResolvedBy      string          `json:"resolvedBy,omitempty"`
	ResolvedAt      *string         `json:"resolvedAt,omitempty"`
	CreatedAt       string          `json:"createdAt"`
	UpdatedAt       string          `json:"updatedAt"`
}

func toAttachmentDTOs(items []api.AttachmentRef) []attachmentDTO {
	if len(items) == 0 {
		return []attachmentDTO{}
	}
	out := make([]attachmentDTO, 0, len(items))
	for _, a := range items {
		out = append(out, attachmentDTO{
			BlobHash:  a.BlobHash,
			Filename:  a.Filename,
			MIMEType:  a.MIMEType,
			SizeBytes: a.SizeBytes,
		})
	}
	return out
}

func toDTO(c api.Comment) commentDTO {
	return commentDTO{
		CommentID:       c.CommentID,
		SpaceID:         c.SpaceID,
		NodeID:          c.NodeID,
		VersionNo:       c.VersionNo,
		ParentCommentID: c.ParentCommentID,
		AnchorType:      c.AnchorType,
		AnchorRef:       c.AnchorRef,
		AnchorRelStart:  c.AnchorRelStart,
		AnchorRelEnd:    c.AnchorRelEnd,
		Body:            c.Body,
		Attachments:     toAttachmentDTOs(c.Attachments),
		Mentions:        c.Mentions,
		Status:          c.Status,
		AuthorAccountID: c.AuthorAccountID,
		ResolvedBy:      c.ResolvedBy,
		ResolvedAt:      fmtOptTime(c.ResolvedAt),
		CreatedAt:       fmtTime(c.CreatedAt),
		UpdatedAt:       fmtTime(c.UpdatedAt),
	}
}

type createRequest struct {
	VersionNo       int64                `json:"versionNo,omitempty"`
	ParentCommentID string               `json:"parentCommentId,omitempty"`
	AnchorType      string               `json:"anchorType,omitempty"`
	AnchorRef       string               `json:"anchorRef,omitempty"`
	AnchorRelStart  string               `json:"anchorRelStart,omitempty"`
	AnchorRelEnd    string               `json:"anchorRelEnd,omitempty"`
	Body            string               `json:"body"`
	Attachments     []attachmentInputDTO `json:"attachments,omitempty"`
}

type updateRequest struct {
	Body string `json:"body"`
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "comments.invalid_input")
	case errors.Is(err, api.ErrAttachmentInvalid):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "comments.attachment_invalid")
	case errors.Is(err, api.ErrAttachmentQuarantined):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "comments.attachment_quarantined")
	case errors.Is(err, api.ErrAttachmentNotFound):
		h.writeErr(w, r, http.StatusNotFound, "comments.attachment_not_found")
	case errors.Is(err, api.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "comments.not_found")
	case errors.Is(err, api.ErrForbidden):
		h.writeErr(w, r, http.StatusForbidden, "comments.forbidden")
	case errors.Is(err, api.ErrDisabled):
		h.writeErr(w, r, http.StatusForbidden, "comments.disabled")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "comments.unavailable")
	}
}

func (h Handlers) admit(w http.ResponseWriter, r *http.Request, accountID string) (func(), bool) {
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Signing, admission.VerifiedUUID(accountID))
	if !allowed {
		w.Header().Set("Cache-Control", "no-store")
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "comments.rate_limited", nil)
		return nil, false
	}
	return release, true
}

func (h Handlers) enforcePAT(w http.ResponseWriter, r *http.Request, p access.Principal, spaceID string, write bool) bool {
	if !p.IsScopedToken() {
		return true
	}
	if spaceID != "" && !p.SpaceAllowed(spaceID) {
		h.writeErr(w, r, http.StatusForbidden, "comments.forbidden")
		return false
	}
	if write {
		if !p.HasScope("comments:write") && !p.HasScope("nodes:write") {
			h.writeErr(w, r, http.StatusForbidden, "comments.forbidden")
			return false
		}
		return true
	}
	if !p.HasScope("comments:read") && !p.HasScope("comments:write") && !p.HasScope("nodes:read") && !p.HasScope("nodes:write") {
		h.writeErr(w, r, http.StatusForbidden, "comments.forbidden")
		return false
	}
	return true
}

func (h Handlers) list(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	if !h.enforcePAT(w, r, p, spaceID, false) {
		return
	}
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	filter := api.ListFilter{
		Status: strings.TrimSpace(r.URL.Query().Get("status")),
	}
	if v := strings.TrimSpace(r.URL.Query().Get("versionNo")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			filter.VersionNo = &n
		}
	}
	filter.Page, _ = strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("page")))
	filter.PageSize, _ = strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("pageSize")))

	items, total, err := h.Store.List(r.Context(), spaceID, nodeID, filter, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	dtos := make([]commentDTO, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, toDTO(it))
	}
	h.Responder.OK(w, r, map[string]any{"items": dtos, "total": total})
}

func (h Handlers) create(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admit(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	if !h.enforcePAT(w, r, p, spaceID, true) {
		return
	}
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	var req createRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	atts := make([]api.AttachmentInput, 0, len(req.Attachments))
	for _, a := range req.Attachments {
		atts = append(atts, api.AttachmentInput{BlobHash: a.BlobHash, Filename: a.Filename})
	}
	created, err := h.Store.Create(r.Context(), api.CreateInput{
		SpaceID:         spaceID,
		NodeID:          nodeID,
		VersionNo:       req.VersionNo,
		ParentCommentID: req.ParentCommentID,
		AnchorType:      req.AnchorType,
		AnchorRef:       req.AnchorRef,
		AnchorRelStart:  req.AnchorRelStart,
		AnchorRelEnd:    req.AnchorRelEnd,
		Body:            req.Body,
		Attachments:     atts,
		Actor:           h.actorFor(r.Context(), p),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditCommentCreate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("comment", created.CommentID),
		Outcome: audit.Succeeded,
	})
	h.Responder.Created(w, r, toDTO(created))
}

func (h Handlers) update(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	commentID := strings.TrimSpace(r.PathValue("commentId"))
	var req updateRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	updated, err := h.Store.Update(r.Context(), spaceID, nodeID, commentID, req.Body, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toDTO(updated))
}

func (h Handlers) delete(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	commentID := strings.TrimSpace(r.PathValue("commentId"))
	if err := h.Store.Delete(r.Context(), spaceID, nodeID, commentID, h.actorFor(r.Context(), p)); err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditCommentDelete,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("comment", commentID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) resolve(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	commentID := strings.TrimSpace(r.PathValue("commentId"))
	updated, err := h.Store.Resolve(r.Context(), spaceID, nodeID, commentID, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditCommentResolve,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("comment", commentID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, toDTO(updated))
}

func (h Handlers) reopen(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	commentID := strings.TrimSpace(r.PathValue("commentId"))
	updated, err := h.Store.Reopen(r.Context(), spaceID, nodeID, commentID, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toDTO(updated))
}

func (h Handlers) previewAttachmentSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.issueAttachmentSession(w, r, p, "preview")
}

func (h Handlers) downloadAttachmentSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.issueAttachmentSession(w, r, p, "download")
}

func (h Handlers) issueAttachmentSession(w http.ResponseWriter, r *http.Request, p access.Principal, action string) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	commentID := strings.TrimSpace(r.PathValue("commentId"))
	blobHash := strings.TrimSpace(r.PathValue("blobHash"))
	grant, err := h.Store.IssueAttachmentGrant(r.Context(), spaceID, nodeID, commentID, blobHash, action, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.Responder.OK(w, r, streamGrantDTO{
		URL:       grant.URL,
		Method:    grant.Method,
		Headers:   grant.Headers,
		ExpiresAt: fmtTime(grant.ExpiresAt),
	})
}
