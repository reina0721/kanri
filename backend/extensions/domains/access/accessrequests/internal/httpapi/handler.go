package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/accessrequests/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/accessrequests/internal/locales"
)

var (
	auditRequestCreate  = audit.Define("access.request.create")
	auditRequestApprove = audit.Define("access.request.approve")
	auditRequestReject  = audit.Define("access.request.reject")
	auditRequestRemind  = audit.Define("access.request.remind")
)

type Guard interface {
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type ProfileCard = struct {
	AccountID  string
	UID        int64
	Username   string
	Nickname   string
	Avatar     string
	JobTitle   string
	Department string
	Signature  string
}

type ProfileCards interface {
	BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]ProfileCard, error)
}

type Handlers struct {
	Store        api.Store
	Guard        Guard
	PermCheck    PlatformPermCheck
	Responder    transport.Responder
	Audit        audit.Recorder
	ProfileCards ProfileCards
}

func (h Handlers) isSuperAdmin(ctx context.Context, p access.Principal) bool {
	if h.PermCheck == nil {
		return false
	}
	ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.acl.write")
	return err == nil && ok
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/access-requests/probe", Handle: h.Guard.RequireActiveSession(h.probe)},
		{Method: http.MethodPost, Path: "/api/v1/access-requests", Handle: h.Guard.RequireActiveSession(h.create)},
		{Method: http.MethodGet, Path: "/api/v1/access-requests/inbox", Handle: h.Guard.RequireActiveSession(h.inbox)},
		{Method: http.MethodPost, Path: "/api/v1/access-requests/{requestId}/approve", Handle: h.Guard.RequireActiveSession(h.approve)},
		{Method: http.MethodPost, Path: "/api/v1/access-requests/{requestId}/reject", Handle: h.Guard.RequireActiveSession(h.reject)},
		{Method: http.MethodPost, Path: "/api/v1/access-requests/{requestId}/remind", Handle: h.Guard.RequireActiveSession(h.remind)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "accessrequests"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

type actorSummaryDTO struct {
	AccountID  string `json:"accountId"`
	UID        int64  `json:"uid,omitempty"`
	Username   string `json:"username,omitempty"`
	Nickname   string `json:"nickname,omitempty"`
	Avatar     string `json:"avatar,omitempty"`
	Department string `json:"department,omitempty"`
}

type accessRequestDTO struct {
	RequestID          string           `json:"requestId"`
	SpaceID            string           `json:"spaceId"`
	SpaceName          string           `json:"spaceName,omitempty"`
	TargetKind         string           `json:"targetKind"`
	TargetID           string           `json:"targetId"`
	TargetName         string           `json:"targetName,omitempty"`
	TargetNodeKind     string           `json:"targetNodeKind,omitempty"`
	RequesterAccountID string           `json:"requesterAccountId"`
	Requester          *actorSummaryDTO `json:"requester,omitempty"`
	RequestedTier      string           `json:"requestedTier"`
	Reason             string           `json:"reason,omitempty"`
	Status             string           `json:"status"`
	ApproverAccountIDs []string         `json:"approverAccountIds"`
	GrantedTier        string           `json:"grantedTier,omitempty"`
	GrantedRuleID      string           `json:"grantedRuleId,omitempty"`
	GrantedExpiresAt   string           `json:"grantedExpiresAt,omitempty"`
	ReviewerAccountID  string           `json:"reviewerAccountId,omitempty"`
	Reviewer           *actorSummaryDTO `json:"reviewer,omitempty"`
	ReviewNote         string           `json:"reviewNote,omitempty"`
	ReviewedAt         string           `json:"reviewedAt,omitempty"`
	RemindCount        int              `json:"remindCount"`
	LastRemindedAt     string           `json:"lastRemindedAt,omitempty"`
	CreatedAt          string           `json:"createdAt"`
	UpdatedAt          string           `json:"updatedAt"`
}

type probeResponseDTO struct {
	SpaceID             string            `json:"spaceId"`
	SpaceName           string            `json:"spaceName,omitempty"`
	TargetKind          string            `json:"targetKind"`
	TargetID            string            `json:"targetId"`
	TargetName          string            `json:"targetName,omitempty"`
	TargetNodeKind      string            `json:"targetNodeKind,omitempty"`
	CurrentCapabilities []string          `json:"currentCapabilities"`
	HasPreviewAccess    bool              `json:"hasPreviewAccess"`
	HasEditAccess       bool              `json:"hasEditAccess"`
	CanRequest          bool              `json:"canRequest"`
	ApproverCount       int               `json:"approverCount"`
	PendingRequest      *accessRequestDTO `json:"pendingRequest,omitempty"`
}

type inboxResponseDTO struct {
	Items    []accessRequestDTO `json:"items"`
	Total    int64              `json:"total"`
	Page     int                `json:"page"`
	PageSize int                `json:"pageSize"`
}

type createRequestBody struct {
	SpaceID       string `json:"spaceId"`
	NodeID        string `json:"nodeId,omitempty"`
	RequestedTier string `json:"requestedTier"`
	Reason        string `json:"reason,omitempty"`
}

type approveRequestBody struct {
	GrantedTier       string `json:"grantedTier,omitempty"`
	ExpiresAt         string `json:"expiresAt,omitempty"`
	InheritToChildren *bool  `json:"inheritToChildren,omitempty"`
	ReviewNote        string `json:"reviewNote,omitempty"`
}

type rejectRequestBody struct {
	ReviewNote string `json:"reviewNote,omitempty"`
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func fmtOptTime(ms *int64) string {
	if ms == nil || *ms <= 0 {
		return ""
	}
	return fmtTime(*ms)
}

func (h Handlers) resolveActors(ctx context.Context, ids ...string) map[string]actorSummaryDTO {
	if h.ProfileCards == nil {
		return nil
	}
	seen := make(map[string]struct{}, len(ids))
	unique := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return nil
	}
	cards, err := h.ProfileCards.BatchByAccountIDs(ctx, unique)
	if err != nil {
		return nil
	}
	out := make(map[string]actorSummaryDTO, len(cards))
	for id, c := range cards {
		out[id] = actorSummaryDTO{
			AccountID:  c.AccountID,
			UID:        c.UID,
			Username:   c.Username,
			Nickname:   c.Nickname,
			Avatar:     c.Avatar,
			Department: c.Department,
		}
	}
	return out
}

func lookupActor(actors map[string]actorSummaryDTO, accountID string) *actorSummaryDTO {
	if accountID == "" || actors == nil {
		return nil
	}
	if a, ok := actors[accountID]; ok {
		cp := a
		return &cp
	}
	return nil
}

func toDTO(m api.AccessRequest, actors map[string]actorSummaryDTO) accessRequestDTO {
	approvers := m.ApproverAccountIDs
	if approvers == nil {
		approvers = []string{}
	}
	return accessRequestDTO{
		RequestID:          m.RequestID,
		SpaceID:            m.SpaceID,
		SpaceName:          m.SpaceName,
		TargetKind:         m.TargetKind,
		TargetID:           m.TargetID,
		TargetName:         m.TargetName,
		TargetNodeKind:     m.TargetNodeKind,
		RequesterAccountID: m.RequesterAccountID,
		Requester:          lookupActor(actors, m.RequesterAccountID),
		RequestedTier:      m.RequestedTier,
		Reason:             m.Reason,
		Status:             m.Status,
		ApproverAccountIDs: approvers,
		GrantedTier:        m.GrantedTier,
		GrantedRuleID:      m.GrantedRuleID,
		GrantedExpiresAt:   fmtOptTime(m.GrantedExpiresAt),
		ReviewerAccountID:  m.ReviewerAccountID,
		Reviewer:           lookupActor(actors, m.ReviewerAccountID),
		ReviewNote:         m.ReviewNote,
		ReviewedAt:         fmtOptTime(m.ReviewedAt),
		RemindCount:        m.RemindCount,
		LastRemindedAt:     fmtOptTime(m.LastRemindedAt),
		CreatedAt:          fmtTime(m.CreatedAt),
		UpdatedAt:          fmtTime(m.UpdatedAt),
	}
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	code := "accessrequests.internal_error"
	switch {
	case errors.Is(err, api.ErrNotFound):
		status = http.StatusNotFound
		code = "accessrequests.not_found"
	case errors.Is(err, api.ErrForbidden):
		status = http.StatusForbidden
		code = "accessrequests.forbidden"
	case errors.Is(err, api.ErrInvalidInput):
		status = http.StatusUnprocessableEntity
		code = "accessrequests.invalid_input"
	case errors.Is(err, api.ErrConflict):
		status = http.StatusConflict
		code = "accessrequests.conflict"
	case errors.Is(err, api.ErrAlreadyResolved):
		status = http.StatusConflict
		code = "accessrequests.already_resolved"
	case errors.Is(err, api.ErrAlreadyHasAccess):
		status = http.StatusConflict
		code = "accessrequests.already_has_access"
	case errors.Is(err, api.ErrRateLimited):
		status = http.StatusTooManyRequests
		code = "accessrequests.rate_limited"
	case errors.Is(err, api.ErrUnavailable):
		status = http.StatusServiceUnavailable
		code = "accessrequests.unavailable"
	}
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) probe(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.URL.Query().Get("spaceId"))
	nodeID := strings.TrimSpace(r.URL.Query().Get("nodeId"))
	res, err := h.Store.ProbeTarget(r.Context(), p.AccountID, h.isSuperAdmin(r.Context(), p), spaceID, nodeID)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	var pendingDTO *accessRequestDTO
	if res.PendingRequest != nil {
		actors := h.resolveActors(r.Context(), res.PendingRequest.RequesterAccountID, res.PendingRequest.ReviewerAccountID)
		dto := toDTO(*res.PendingRequest, actors)
		pendingDTO = &dto
	}
	caps := res.CurrentCapabilities
	if caps == nil {
		caps = []string{}
	}
	h.Responder.OK(w, r, probeResponseDTO{
		SpaceID:             res.SpaceID,
		SpaceName:           res.SpaceName,
		TargetKind:          res.TargetKind,
		TargetID:            res.TargetID,
		TargetName:          res.TargetName,
		TargetNodeKind:      res.TargetNodeKind,
		CurrentCapabilities: caps,
		HasPreviewAccess:    res.HasPreviewAccess,
		HasEditAccess:       res.HasEditAccess,
		CanRequest:          res.CanRequest,
		ApproverCount:       res.ApproverCount,
		PendingRequest:      pendingDTO,
	})
}

func (h Handlers) create(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body createRequestBody
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	created, err := h.Store.CreateRequest(r.Context(), api.CreateRequestInput{
		RequesterAccountID: p.AccountID,
		SuperAdmin:         h.isSuperAdmin(r.Context(), p),
		SpaceID:            body.SpaceID,
		NodeID:             body.NodeID,
		RequestedTier:      body.RequestedTier,
		Reason:             body.Reason,
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	// Best-effort audit emission: access request persistence succeeded and remains authoritative.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditRequestCreate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("access_request", created.RequestID),
		Outcome: audit.Succeeded,
	})
	actors := h.resolveActors(r.Context(), created.RequesterAccountID)
	h.Responder.Created(w, r, toDTO(created, actors))
}

func (h Handlers) inbox(w http.ResponseWriter, r *http.Request, p access.Principal) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	res, err := h.Store.ListInbox(r.Context(), p.AccountID, h.isSuperAdmin(r.Context(), p), api.ListInboxFilter{
		Scope:    q.Get("scope"),
		Status:   q.Get("status"),
		SpaceID:  q.Get("spaceId"),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	ids := make([]string, 0, len(res.Items)*2)
	for _, it := range res.Items {
		ids = append(ids, it.RequesterAccountID, it.ReviewerAccountID)
	}
	actors := h.resolveActors(r.Context(), ids...)
	items := make([]accessRequestDTO, 0, len(res.Items))
	for _, it := range res.Items {
		items = append(items, toDTO(it, actors))
	}
	h.Responder.OK(w, r, inboxResponseDTO{
		Items:    items,
		Total:    res.Total,
		Page:     res.Page,
		PageSize: res.PageSize,
	})
}

func (h Handlers) approve(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body approveRequestBody
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	var expiresAt *int64
	if rawExp := strings.TrimSpace(body.ExpiresAt); rawExp != "" {
		ts, parseErr := time.Parse(time.RFC3339, rawExp)
		if parseErr != nil {
			h.writeErr(w, r, api.ErrInvalidInput)
			return
		}
		ms := ts.UTC().UnixMilli()
		expiresAt = &ms
	}
	updated, err := h.Store.ApproveRequest(r.Context(), api.ApproveRequestInput{
		RequestID:         r.PathValue("requestId"),
		ReviewerAccountID: p.AccountID,
		SuperAdmin:        h.isSuperAdmin(r.Context(), p),
		GrantedTier:       body.GrantedTier,
		ExpiresAt:         expiresAt,
		InheritToChildren: body.InheritToChildren,
		ReviewNote:        body.ReviewNote,
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	// Best-effort audit emission: approval and ACL rule grant succeeded and remain authoritative.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditRequestApprove,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("access_request", updated.RequestID),
		Outcome: audit.Succeeded,
	})
	actors := h.resolveActors(r.Context(), updated.RequesterAccountID, updated.ReviewerAccountID)
	h.Responder.OK(w, r, toDTO(updated, actors))
}

func (h Handlers) reject(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body rejectRequestBody
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	updated, err := h.Store.RejectRequest(r.Context(), api.RejectRequestInput{
		RequestID:         r.PathValue("requestId"),
		ReviewerAccountID: p.AccountID,
		SuperAdmin:        h.isSuperAdmin(r.Context(), p),
		ReviewNote:        body.ReviewNote,
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	// Best-effort audit emission: rejection persisted and remains authoritative.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditRequestReject,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("access_request", updated.RequestID),
		Outcome: audit.Succeeded,
	})
	actors := h.resolveActors(r.Context(), updated.RequesterAccountID, updated.ReviewerAccountID)
	h.Responder.OK(w, r, toDTO(updated, actors))
}

func (h Handlers) remind(w http.ResponseWriter, r *http.Request, p access.Principal) {
	updated, err := h.Store.RemindRequest(r.Context(), p.AccountID, r.PathValue("requestId"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	// Best-effort audit emission: reminder timestamp persisted and remains authoritative.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditRequestRemind,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("access_request", updated.RequestID),
		Outcome: audit.Succeeded,
	})
	actors := h.resolveActors(r.Context(), updated.RequesterAccountID)
	h.Responder.OK(w, r, toDTO(updated, actors))
}
