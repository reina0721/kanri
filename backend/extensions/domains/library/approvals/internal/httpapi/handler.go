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
	"github.com/reina0721/kanri/backend/extensions/domains/library/approvals/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/approvals/internal/locales"
)

var (
	auditSubmit        = audit.Define("approvals.submit")
	auditApprove       = audit.Define("approvals.approve")
	auditReject        = audit.Define("approvals.reject")
	auditWithdraw      = audit.Define("approvals.withdraw")
	auditDelegate      = audit.Define("approvals.delegate")
	auditAdminDelegate = audit.Define("approvals.admin_delegate")
	auditRemind        = audit.Define("approvals.remind")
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
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/approvals", Handle: h.Guard.RequireSession(h.list)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/approvals", Handle: h.Guard.RequireActiveSession(h.submit)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/approvals/{requestId}", Handle: h.Guard.RequireSession(h.get)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/approvals/{requestId}/diff", Handle: h.Guard.RequireSession(h.diff)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/approvals/{requestId}/approve", Handle: h.Guard.RequireActiveSession(h.approve)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/approvals/{requestId}/reject", Handle: h.Guard.RequireActiveSession(h.reject)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/approvals/{requestId}/withdraw", Handle: h.Guard.RequireActiveSession(h.withdraw)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/approvals/{requestId}/delegate", Handle: h.Guard.RequireActiveSession(h.delegate)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/approvals/{requestId}/remind", Handle: h.Guard.RequireActiveSession(h.remind)},
		{Method: http.MethodGet, Path: "/api/v1/me/approvals", Handle: h.Guard.RequireSession(h.listMyApprovals)},
		{Method: http.MethodGet, Path: "/api/v1/admin/approvals", Permission: "admin.spaces.read", Handle: h.Guard.RequirePermission("admin.spaces.read", h.adminList)},
		{Method: http.MethodGet, Path: "/api/v1/admin/approvals/summary", Permission: "admin.spaces.read", Handle: h.Guard.RequirePermission("admin.spaces.read", h.adminSummary)},
		{Method: http.MethodGet, Path: "/api/v1/admin/approvals/{requestId}/diff", Permission: "admin.spaces.read", Handle: h.Guard.RequirePermission("admin.spaces.read", h.adminDiff)},
		{Method: http.MethodPost, Path: "/api/v1/admin/approvals/{requestId}/delegate", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.adminDelegate)},
		{Method: http.MethodPost, Path: "/api/v1/admin/approvals/{requestId}/remind", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.adminRemind)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "approvals"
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
	return api.Actor{AccountID: p.AccountID, SuperAdmin: super, HasScope: p.HasScope}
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

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "approvals.invalid_input")
	case errors.Is(err, api.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "approvals.not_found")
	case errors.Is(err, api.ErrForbidden):
		h.writeErr(w, r, http.StatusForbidden, "approvals.forbidden")
	case errors.Is(err, api.ErrAlreadyDecided):
		h.writeErr(w, r, http.StatusConflict, "approvals.already_decided")
	case errors.Is(err, api.ErrSelfApproval):
		h.writeErr(w, r, http.StatusForbidden, "approvals.self_approval_denied")
	case errors.Is(err, api.ErrConflict):
		h.writeErr(w, r, http.StatusConflict, "approvals.conflict")
	case errors.Is(err, api.ErrDisabled):
		h.writeErr(w, r, http.StatusForbidden, "approvals.disabled")
	case errors.Is(err, api.ErrDelegationDisabled):
		h.writeErr(w, r, http.StatusForbidden, "approvals.delegation_disabled")
	case errors.Is(err, api.ErrRemindCooldown):
		retrySec := 60
		var cooldownErr api.RemindCooldownError
		if errors.As(err, &cooldownErr) && cooldownErr.RetryAfterSeconds > 0 {
			retrySec = cooldownErr.RetryAfterSeconds
		}
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "approvals.remind_cooldown", map[string]any{"retryAfterSeconds": retrySec})
	case errors.Is(err, api.ErrLimitReached):
		h.writeErr(w, r, http.StatusTooManyRequests, "approvals.limit_reached")
	case errors.Is(err, api.ErrContentTooLarge):
		h.writeErr(w, r, http.StatusRequestEntityTooLarge, "approvals.content_too_large")
	case errors.Is(err, api.ErrBlobMissing):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "approvals.blob_missing")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "approvals.unavailable")
	}
}

func (h Handlers) admitWrite(w http.ResponseWriter, r *http.Request, accountID string) (func(), bool) {
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Interaction, admission.VerifiedUUID(accountID))
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "approvals.rate_limited", nil)
		return nil, false
	}
	return release, true
}

func toDTO(req api.Request) map[string]any {
	votes := make([]map[string]any, 0, len(req.Approvals))
	for _, v := range req.Approvals {
		votes = append(votes, map[string]any{
			"accountId":  v.AccountID,
			"reviewNote": v.ReviewNote,
			"approvedAt": fmtTime(v.ApprovedAt),
		})
	}
	stages := make([]map[string]any, 0, len(req.Stages))
	for _, st := range req.Stages {
		stVotes := make([]map[string]any, 0, len(st.Approvals))
		for _, v := range st.Approvals {
			stVotes = append(stVotes, map[string]any{
				"accountId":  v.AccountID,
				"reviewNote": v.ReviewNote,
				"approvedAt": fmtTime(v.ApprovedAt),
			})
		}
		stDels := make([]map[string]any, 0, len(st.Delegations))
		for _, dl := range st.Delegations {
			stDels = append(stDels, map[string]any{
				"fromAccountId": dl.FromAccountID,
				"toAccountId":   dl.ToAccountID,
				"reason":        dl.Reason,
				"delegatedBy":   dl.DelegatedBy,
				"delegatedAt":   fmtTime(dl.DelegatedAt),
			})
		}
		stages = append(stages, map[string]any{
			"index":                st.Index,
			"name":                 st.Name,
			"approverMode":         st.ApproverMode,
			"status":               st.Status,
			"reviewerAccountIds":   st.ReviewerAccountIDs,
			"requiredApprovals":    st.RequiredApprovals,
			"approvals":            stVotes,
			"delegations":          stDels,
			"slaHours":             st.SLAHours,
			"dueAt":                fmtTime(st.DueAt),
			"escalationAccountIds": st.EscalationAccountIDs,
			"escalateToSuperior":   st.EscalateToSuperior,
			"escalatedAt":          fmtOptTime(st.EscalatedAt),
			"escalatedTo":          st.EscalatedTo,
			"completedAt":          fmtOptTime(st.CompletedAt),
		})
	}
	var lastRemindedAt *string
	if req.LastRemindedAt > 0 {
		s := fmtTime(req.LastRemindedAt)
		lastRemindedAt = &s
	}
	dto := map[string]any{
		"requestId":           req.RequestID,
		"spaceId":             req.SpaceID,
		"nodeId":              req.NodeID,
		"parentId":            req.ParentID,
		"targetName":          req.TargetName,
		"baseVersionNo":       req.BaseVersionNo,
		"draftBlobHash":       req.DraftBlobHash,
		"draftSizeBytes":      req.DraftSizeBytes,
		"draftMimeType":       req.DraftMIMEType,
		"title":               req.Title,
		"changeNote":          req.ChangeNote,
		"status":              req.Status,
		"submitterAccountId":  req.SubmitterAccountID,
		"reviewerAccountIds":  req.ReviewerAccountIDs,
		"requiredApprovals":   req.RequiredApprovals,
		"approvals":           votes,
		"stages":              stages,
		"currentStageIndex":   req.CurrentStageIndex,
		"escalationCount":     req.EscalationCount,
		"lastRemindedAt":      lastRemindedAt,
		"remindCount":         req.RemindCount,
		"decidedBy":           req.DecidedBy,
		"reviewNote":          req.ReviewNote,
		"publishedNodeId":     req.PublishedNodeID,
		"publishedVersionNo":  req.PublishedVersionNo,
		"publishedRevisionNo": req.PublishedRevisionNo,
		"expiresAt":           fmtTime(req.ExpiresAt),
		"createdAt":           fmtTime(req.CreatedAt),
		"updatedAt":           fmtTime(req.UpdatedAt),
		"decidedAt":           fmtOptTime(req.DecidedAt),
	}
	if req.SpaceName != "" {
		dto["spaceName"] = req.SpaceName
	}
	if req.NodeName != "" {
		dto["nodeName"] = req.NodeName
	}
	return dto
}

func toSummaryDTO(summary api.ApprovalSummary) map[string]any {
	return map[string]any{
		"pendingCount":          summary.PendingCount,
		"approvedCount":         summary.ApprovedCount,
		"rejectedCount":         summary.RejectedCount,
		"withdrawnCount":        summary.WithdrawnCount,
		"expiredCount":          summary.ExpiredCount,
		"escalatedPendingCount": summary.EscalatedPendingCount,
		"overduePendingCount":   summary.OverduePendingCount,
		"avgTurnaroundMs":       summary.AvgTurnaroundMs,
	}
}

func parseBoolQuery(raw string) (bool, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false, true
	}
	switch strings.ToLower(s) {
	case "true", "1":
		return true, true
	case "false", "0":
		return false, true
	default:
		return false, false
	}
}

type stageRequest struct {
	Name                 string   `json:"name,omitempty"`
	ApproverMode         string   `json:"approverMode,omitempty"`
	ReviewerAccountIDs   []string `json:"reviewerAccountIds,omitempty"`
	RequiredApprovals    int      `json:"requiredApprovals,omitempty"`
	SLAHours             int      `json:"slaHours,omitempty"`
	EscalationAccountIDs []string `json:"escalationAccountIds,omitempty"`
	EscalateToSuperior   bool     `json:"escalateToSuperior,omitempty"`
}

type submitRequest struct {
	NodeID             string         `json:"nodeId,omitempty"`
	ParentID           string         `json:"parentId,omitempty"`
	TargetName         string         `json:"targetName,omitempty"`
	BaseVersionNo      int64          `json:"baseVersionNo,omitempty"`
	DraftBlobHash      string         `json:"draftBlobHash,omitempty"`
	Content            *string        `json:"content,omitempty"`
	MIMEType           string         `json:"mimeType,omitempty"`
	Title              string         `json:"title,omitempty"`
	ChangeNote         string         `json:"changeNote,omitempty"`
	ReviewerAccountIDs []string       `json:"reviewerAccountIds,omitempty"`
	RequiredApprovals  int            `json:"requiredApprovals,omitempty"`
	Stages             []stageRequest `json:"stages,omitempty"`
}

type decisionRequest struct {
	ReviewNote string `json:"reviewNote,omitempty"`
}

type delegateRequest struct {
	FromAccountID string `json:"fromAccountId,omitempty"`
	ToAccountID   string `json:"toAccountId"`
	Reason        string `json:"reason,omitempty"`
}

type remindRequest struct {
	Note string `json:"note,omitempty"`
}

func (h Handlers) list(w http.ResponseWriter, r *http.Request, p access.Principal) {
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 30, 100, []string{"createdAt"}, "createdAt", "desc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "approvals.invalid_input", nil, fieldErrs...)
		return
	}
	items, total, err := h.Store.List(
		r.Context(),
		strings.TrimSpace(r.PathValue("spaceId")),
		strings.TrimSpace(r.URL.Query().Get("status")),
		strings.TrimSpace(r.URL.Query().Get("nodeId")),
		h.actorFor(r.Context(), p),
		pq.Page,
		pq.PageSize,
	)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, toDTO(it))
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) submit(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req submitRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	stages := make([]api.StageSpec, 0, len(req.Stages))
	for _, st := range req.Stages {
		stages = append(stages, api.StageSpec{
			Name:                 st.Name,
			ApproverMode:         st.ApproverMode,
			ReviewerAccountIDs:   st.ReviewerAccountIDs,
			RequiredApprovals:    st.RequiredApprovals,
			SLAHours:             st.SLAHours,
			EscalationAccountIDs: st.EscalationAccountIDs,
			EscalateToSuperior:   st.EscalateToSuperior,
		})
	}
	created, err := h.Store.Submit(r.Context(), api.SubmitInput{
		SpaceID:            strings.TrimSpace(r.PathValue("spaceId")),
		NodeID:             req.NodeID,
		ParentID:           req.ParentID,
		TargetName:         req.TargetName,
		BaseVersionNo:      req.BaseVersionNo,
		DraftBlobHash:      req.DraftBlobHash,
		InlineText:         req.Content,
		MIMEType:           req.MIMEType,
		Title:              req.Title,
		ChangeNote:         req.ChangeNote,
		ReviewerAccountIDs: req.ReviewerAccountIDs,
		RequiredApprovals:  req.RequiredApprovals,
		Stages:             stages,
		Actor:              h.actorFor(r.Context(), p),
		Now:                clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditSubmit, Actor: audit.UUID(p.AccountID), Object: audit.Ref("approval", created.RequestID), Outcome: audit.Succeeded})
	h.Responder.Created(w, r, toDTO(created))
}

func (h Handlers) get(w http.ResponseWriter, r *http.Request, p access.Principal) {
	item, err := h.Store.Get(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("requestId")), h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toDTO(item))
}

func (h Handlers) writeDiff(w http.ResponseWriter, r *http.Request, diff api.DraftDiff) {
	lines := make([]map[string]any, 0, len(diff.Lines))
	for _, l := range diff.Lines {
		lines = append(lines, map[string]any{"op": l.Op, "text": l.Text, "oldLine": l.OldLine, "newLine": l.NewLine})
	}
	h.Responder.OK(w, r, map[string]any{
		"requestId":     diff.RequestID,
		"nodeId":        diff.NodeID,
		"baseVersionNo": diff.BaseVersionNo,
		"lines":         lines,
	})
}

func (h Handlers) diff(w http.ResponseWriter, r *http.Request, p access.Principal) {
	diff, err := h.Store.Diff(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("requestId")), h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.writeDiff(w, r, diff)
}

func (h Handlers) decide(w http.ResponseWriter, r *http.Request, p access.Principal, action audit.Action, fn func(context.Context, api.DecisionInput) (api.Request, error)) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req decisionRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	updated, err := fn(r.Context(), api.DecisionInput{
		SpaceID:    strings.TrimSpace(r.PathValue("spaceId")),
		RequestID:  strings.TrimSpace(r.PathValue("requestId")),
		ReviewNote: req.ReviewNote,
		Actor:      h.actorFor(r.Context(), p),
		Now:        clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: action, Actor: audit.UUID(p.AccountID), Object: audit.Ref("approval", updated.RequestID), Outcome: audit.Succeeded})
	h.Responder.OK(w, r, toDTO(updated))
}

func (h Handlers) approve(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.decide(w, r, p, auditApprove, h.Store.Approve)
}

func (h Handlers) reject(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.decide(w, r, p, auditReject, h.Store.Reject)
}

func (h Handlers) withdraw(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.decide(w, r, p, auditWithdraw, h.Store.Withdraw)
}

func (h Handlers) delegate(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	adv, ok := h.Store.(api.AdvancedStore)
	if !ok || adv == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "approvals.unavailable")
		return
	}
	var req delegateRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	updated, err := adv.Delegate(r.Context(), api.DelegateInput{
		SpaceID:       strings.TrimSpace(r.PathValue("spaceId")),
		RequestID:     strings.TrimSpace(r.PathValue("requestId")),
		FromAccountID: req.FromAccountID,
		ToAccountID:   req.ToAccountID,
		Reason:        req.Reason,
		Actor:         h.actorFor(r.Context(), p),
		Now:           clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	// Audit recording failure must not roll back an already persisted stage delegation.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditDelegate, Actor: audit.UUID(p.AccountID), Object: audit.Ref("approval", updated.RequestID), Outcome: audit.Succeeded})
	h.Responder.OK(w, r, toDTO(updated))
}

func (h Handlers) remind(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	adv, ok := h.Store.(api.AdvancedStore)
	if !ok || adv == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "approvals.unavailable")
		return
	}
	var req remindRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	updated, err := adv.Remind(r.Context(), api.RemindInput{
		SpaceID:   strings.TrimSpace(r.PathValue("spaceId")),
		RequestID: strings.TrimSpace(r.PathValue("requestId")),
		Note:      req.Note,
		Actor:     h.actorFor(r.Context(), p),
		Now:       clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	// Audit recording failure must not roll back an already persisted reminder update.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditRemind, Actor: audit.UUID(p.AccountID), Object: audit.Ref("approval", updated.RequestID), Outcome: audit.Succeeded})
	h.Responder.OK(w, r, toDTO(updated))
}

func (h Handlers) listMyApprovals(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.Store.(api.AdvancedStore)
	if !ok || adv == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "approvals.unavailable")
		return
	}
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 30, 100, []string{"createdAt"}, "createdAt", "desc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "approvals.invalid_input", nil, fieldErrs...)
		return
	}
	items, total, err := adv.ListMyApprovals(
		r.Context(),
		strings.TrimSpace(r.URL.Query().Get("role")),
		strings.TrimSpace(r.URL.Query().Get("status")),
		h.actorFor(r.Context(), p),
		pq.Page,
		pq.PageSize,
	)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, toDTO(it))
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) adminList(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	adv, ok := h.Store.(api.AdvancedStore)
	if !ok || adv == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "approvals.unavailable")
		return
	}
	q := r.URL.Query()
	pq, fieldErrs := transport.ParseOffsetPage(q, 30, 100, []string{"createdAt"}, "createdAt", "desc")
	overdueOnly, okOverdue := parseBoolQuery(q.Get("overdueOnly"))
	if !okOverdue {
		fieldErrs = append(fieldErrs, transport.FieldError{Field: "overdueOnly", Code: "validation.invalid_boolean", Message: "overdueOnly must be true or false"})
	}
	escalatedOnly, okEsc := parseBoolQuery(q.Get("escalatedOnly"))
	if !okEsc {
		fieldErrs = append(fieldErrs, transport.FieldError{Field: "escalatedOnly", Code: "validation.invalid_boolean", Message: "escalatedOnly must be true or false"})
	}
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "approvals.invalid_input", nil, fieldErrs...)
		return
	}
	now := clock.Now(h.Clock).UnixMilli()
	items, total, err := adv.AdminList(r.Context(), api.AdminListFilter{
		SpaceID:            strings.TrimSpace(q.Get("spaceId")),
		Status:             strings.TrimSpace(q.Get("status")),
		OverdueOnly:        overdueOnly,
		EscalatedOnly:      escalatedOnly,
		SubmitterAccountID: strings.TrimSpace(q.Get("submitterAccountId")),
		ReviewerAccountID:  strings.TrimSpace(q.Get("reviewerAccountId")),
		Page:               pq.Page,
		PageSize:           pq.PageSize,
		Now:                now,
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	summary, err := adv.AdminSummary(r.Context(), now)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, toDTO(it))
	}
	h.Responder.OK(w, r, map[string]any{
		"items":   out,
		"summary": toSummaryDTO(summary),
	}, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) adminSummary(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	adv, ok := h.Store.(api.AdvancedStore)
	if !ok || adv == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "approvals.unavailable")
		return
	}
	summary, err := adv.AdminSummary(r.Context(), clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toSummaryDTO(summary))
}

func (h Handlers) adminDiff(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	adv, ok := h.Store.(api.AdvancedStore)
	if !ok || adv == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "approvals.unavailable")
		return
	}
	diff, err := adv.AdminDiff(r.Context(), strings.TrimSpace(r.PathValue("requestId")))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.writeDiff(w, r, diff)
}

func (h Handlers) adminDelegate(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	adv, ok := h.Store.(api.AdvancedStore)
	if !ok || adv == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "approvals.unavailable")
		return
	}
	var req delegateRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	updated, err := adv.AdminDelegate(r.Context(), api.DelegateInput{
		RequestID:     strings.TrimSpace(r.PathValue("requestId")),
		FromAccountID: req.FromAccountID,
		ToAccountID:   req.ToAccountID,
		Reason:        req.Reason,
		Actor:         h.actorFor(r.Context(), p),
		Now:           clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	// Audit recording failure must not roll back an already persisted admin delegation.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditAdminDelegate, Actor: audit.UUID(p.AccountID), Object: audit.Ref("approval", updated.RequestID), Outcome: audit.Succeeded})
	h.Responder.OK(w, r, toDTO(updated))
}

func (h Handlers) adminRemind(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	adv, ok := h.Store.(api.AdvancedStore)
	if !ok || adv == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "approvals.unavailable")
		return
	}
	var req remindRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	updated, err := adv.AdminRemind(r.Context(), api.RemindInput{
		RequestID: strings.TrimSpace(r.PathValue("requestId")),
		Note:      req.Note,
		Actor:     h.actorFor(r.Context(), p),
		Now:       clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	// Audit recording failure must not roll back an already persisted admin reminder.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditRemind, Actor: audit.UUID(p.AccountID), Object: audit.Ref("approval", updated.RequestID), Outcome: audit.Succeeded})
	h.Responder.OK(w, r, toDTO(updated))
}
