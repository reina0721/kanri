package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/internal/locales"
)

var (
	auditLockAcquire      = audit.Define("locks.acquire")
	auditLockRelease      = audit.Define("locks.release")
	auditAdminForceUnlock = audit.Define("locks.admin.force_unlock")
	auditCollabArchive    = audit.Define("collab.archive")
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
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
	Clock     clock.Source
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/locks", Handle: h.Guard.RequireSession(h.listSpaceLocks)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/lock", Handle: h.Guard.RequireSession(h.getNodeLock)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/lock", Handle: h.Guard.RequireActiveSession(h.acquireLock)},
		{Method: http.MethodPatch, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/lock", Handle: h.Guard.RequireActiveSession(h.renewLock)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/lock", Handle: h.Guard.RequireActiveSession(h.releaseLock)},
		{Method: http.MethodGet, Path: "/api/v1/admin/locks", Permission: "admin.spaces.read", Handle: h.Guard.RequirePermission("admin.spaces.read", h.adminListLocks)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/locks/{spaceId}/{nodeId}", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.adminForceUnlock)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/session", Handle: h.Guard.RequireActiveSession(h.createCollabSession)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/archive", Handle: h.Guard.RequireActiveSession(h.archiveCollab)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/ws", Streaming: true, Handle: http.HandlerFunc(h.serveCollabWS)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "locks"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h Handlers) actorFor(ctx context.Context, p access.Principal) api.Actor {
	super := false
	if h.PermCheck != nil && p.AccountID != "" && p.AuthMethod != access.AuthPAT {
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

type lockDTO struct {
	SpaceID    string `json:"spaceId"`
	SpaceName  string `json:"spaceName,omitempty"`
	NodeID     string `json:"nodeId"`
	NodeName   string `json:"nodeName,omitempty"`
	HolderID   string `json:"holderId"`
	Kind       string `json:"kind"`
	Reason     string `json:"reason,omitempty"`
	AcquiredAt string `json:"acquiredAt"`
	RenewedAt  string `json:"renewedAt"`
	ExpiresAt  string `json:"expiresAt"`
}

func toLockDTO(l api.NodeLock) lockDTO {
	return lockDTO{
		SpaceID:    l.SpaceID,
		SpaceName:  l.SpaceName,
		NodeID:     l.NodeID,
		NodeName:   l.NodeName,
		HolderID:   l.HolderID,
		Kind:       l.Kind,
		Reason:     l.Reason,
		AcquiredAt: fmtTime(l.AcquiredAt),
		RenewedAt:  fmtTime(l.RenewedAt),
		ExpiresAt:  fmtTime(l.ExpiresAt),
	}
}

type acquireLockRequest struct {
	Kind       string `json:"kind,omitempty"`
	Reason     string `json:"reason,omitempty"`
	TTLMinutes int    `json:"ttlMinutes,omitempty"`
}

type renewLockRequest struct {
	TTLMinutes int `json:"ttlMinutes,omitempty"`
}

type forceUnlockRequest struct {
	Reason string `json:"reason,omitempty"`
}

type archiveRequest struct {
	Content    string `json:"content,omitempty"`
	ChangeNote string `json:"changeNote,omitempty"`
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "locks.invalid_input")
	case errors.Is(err, api.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "locks.not_found")
	case errors.Is(err, api.ErrForbidden):
		h.writeErr(w, r, http.StatusForbidden, "locks.forbidden")
	case errors.Is(err, api.ErrLockConflict):
		h.writeErr(w, r, http.StatusConflict, "locks.conflict")
	case errors.Is(err, api.ErrDisabled):
		h.writeErr(w, r, http.StatusForbidden, "locks.disabled")
	case errors.Is(err, api.ErrRoomFull):
		h.writeErr(w, r, http.StatusTooManyRequests, "locks.room_full")
	case errors.Is(err, api.ErrInvalidTicket):
		h.writeErr(w, r, http.StatusUnauthorized, "locks.invalid_ticket")
	case errors.Is(err, api.ErrApprovalRequired):
		h.writeErr(w, r, http.StatusConflict, "locks.approval_required")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "locks.unavailable")
	}
}

func (h Handlers) admit(w http.ResponseWriter, r *http.Request, accountID string) (func(), bool) {
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Signing, admission.VerifiedUUID(accountID))
	if !allowed {
		w.Header().Set("Cache-Control", "no-store")
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "locks.rate_limited", nil)
		return nil, false
	}
	return release, true
}

func (h Handlers) listSpaceLocks(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	items, err := h.Store.ListSpaceLocks(r.Context(), spaceID, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	dtos := make([]lockDTO, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, toLockDTO(it))
	}
	h.Responder.OK(w, r, map[string]any{"locks": dtos})
}

func (h Handlers) getNodeLock(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	item, err := h.Store.GetNodeLock(r.Context(), spaceID, nodeID, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	if item == nil {
		h.Responder.OK(w, r, map[string]any{"locked": false, "lock": nil})
		return
	}
	dto := toLockDTO(*item)
	h.Responder.OK(w, r, map[string]any{"locked": true, "lock": dto})
}

func (h Handlers) acquireLock(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admit(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	var req acquireLockRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	res, err := h.Store.AcquireLock(r.Context(), api.AcquireLockInput{
		SpaceID:    spaceID,
		NodeID:     nodeID,
		Kind:       req.Kind,
		Reason:     req.Reason,
		TTLMinutes: req.TTLMinutes,
		Actor:      h.actorFor(r.Context(), p),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditLockAcquire,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("node", nodeID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, toLockDTO(res))
}

func (h Handlers) renewLock(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	var req renewLockRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	res, err := h.Store.RenewLock(r.Context(), spaceID, nodeID, req.TTLMinutes, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toLockDTO(res))
}

func (h Handlers) releaseLock(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	force := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("force")), "true")
	if err := h.Store.ReleaseLock(r.Context(), spaceID, nodeID, force, h.actorFor(r.Context(), p)); err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditLockRelease,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("node", nodeID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) adminListLocks(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, []string{"acquiredAt", "expiresAt"}, "acquiredAt", "desc")
	if len(fieldErrs) > 0 {
		w.Header().Set("Cache-Control", "no-store")
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "locks.invalid_input", nil, fieldErrs...)
		return
	}
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
	if kind != "" && kind != api.LockKindExclusive && kind != api.LockKindAdvisory {
		w.Header().Set("Cache-Control", "no-store")
		transport.WriteError(
			h.Responder, w, r, locales.Catalog(),
			http.StatusUnprocessableEntity, "locks.invalid_input", nil,
			transport.FieldError{
				Field:   "kind",
				Code:    "validation.invalid_enum",
				Params:  map[string]any{"allowed": []string{api.LockKindExclusive, api.LockKindAdvisory}},
				Message: "kind must be exclusive or advisory",
			},
		)
		return
	}
	items, total, err := h.Store.AdminListLocks(r.Context(), api.AdminListLocksFilter{
		SpaceID:   strings.TrimSpace(r.URL.Query().Get("spaceId")),
		HolderID:  strings.TrimSpace(r.URL.Query().Get("holderId")),
		Kind:      kind,
		Page:      pq.Page,
		PageSize:  pq.PageSize,
		SortBy:    pq.SortBy,
		SortOrder: pq.SortOrder,
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	dtos := make([]lockDTO, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, toLockDTO(it))
	}
	h.Responder.OK(w, r, dtos, &transport.Meta{
		Page: &transport.PageMeta{
			Page:     pq.Page,
			PageSize: pq.PageSize,
			Total:    total,
			HasMore:  int64(pq.Page*pq.PageSize) < total,
		},
	})
}

func (h Handlers) adminForceUnlock(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	if spaceID == "" || nodeID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "locks.invalid_input")
		return
	}
	var req forceUnlockRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = strings.TrimSpace(r.URL.Query().Get("reason"))
	}
	if err := h.Store.AdminForceUnlock(r.Context(), spaceID, nodeID, reason, api.Actor{
		AccountID:  p.AccountID,
		SuperAdmin: true,
	}); err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditAdminForceUnlock,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("node", nodeID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) createCollabSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admit(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	sess, err := h.Store.CreateCollabSession(r.Context(), spaceID, nodeID, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, map[string]any{
		"spaceId":      sess.SpaceID,
		"nodeId":       sess.NodeID,
		"ticket":       sess.Ticket,
		"expiresAt":    fmtTime(sess.ExpiresAt),
		"participants": sess.Participants,
		"readOnly":     sess.ReadOnly,
		"wsPath":       "/api/v1/spaces/" + sess.SpaceID + "/nodes/" + sess.NodeID + "/collab/ws?ticket=" + sess.Ticket,
	})
}

func (h Handlers) archiveCollab(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	var req archiveRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	res, err := h.Store.ArchiveCollabSnapshot(r.Context(), spaceID, nodeID, req.Content, req.ChangeNote, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditCollabArchive,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("node", nodeID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{
		"spaceId":    res.SpaceID,
		"nodeId":     res.NodeID,
		"versionNo":  res.VersionNo,
		"revisionNo": res.RevisionNo,
		"blobHash":   res.BlobHash,
		"sizeBytes":  res.SizeBytes,
	})
}
