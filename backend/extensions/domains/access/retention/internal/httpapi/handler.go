package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/retention/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/retention/internal/locales"
)

type Guard interface {
	RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireBearerOnly(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

// Structural cross-leaf ports (zero cross-leaf Go imports).

type ACLEvaluateInput = struct {
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	AccountID   string
	SuperAdmin  bool
}

type ACLDecision = struct {
	Capabilities []string
	TraverseOnly bool
}

type ACLEvaluator interface {
	Evaluate(ctx context.Context, in ACLEvaluateInput) (ACLDecision, error)
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type Handlers struct {
	Store        api.Store
	Guard        Guard
	Responder    transport.Responder
	Audit        audit.Recorder
	Clock        clock.Source
	Contributors *ComplianceContributors
	ACL          ACLEvaluator
	PermCheck    PlatformPermCheck
}

var (
	actHoldCreate       = audit.Define("retention.legal_hold.create")
	actHoldRelease      = audit.Define("retention.legal_hold.release")
	actWORMCreate       = audit.Define("retention.worm.create")
	actWORMUpdate       = audit.Define("retention.worm.update")
	actWORMDelete       = audit.Define("retention.worm.delete")
	actComplianceExport = audit.Define("retention.compliance_report.export")
)

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/admin/retention/legal-holds", Permission: "admin.retention.read", Handle: h.Guard.RequirePermission("admin.retention.read", h.listLegalHolds)},
		{Method: http.MethodPost, Path: "/api/v1/admin/retention/legal-holds", Permission: "admin.retention.write", Handle: h.Guard.RequireBearerOnly("admin.retention.write", h.createLegalHold)},
		{Method: http.MethodPost, Path: "/api/v1/admin/retention/legal-holds/{holdId}/release", Permission: "admin.retention.write", Handle: h.Guard.RequireBearerOnly("admin.retention.write", h.releaseLegalHold)},
		{Method: http.MethodGet, Path: "/api/v1/admin/retention/worm-policies", Permission: "admin.retention.read", Handle: h.Guard.RequirePermission("admin.retention.read", h.listWORMPolicies)},
		{Method: http.MethodPost, Path: "/api/v1/admin/retention/worm-policies", Permission: "admin.retention.write", Handle: h.Guard.RequireBearerOnly("admin.retention.write", h.createWORMPolicy)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/retention/worm-policies/{policyId}", Permission: "admin.retention.write", Handle: h.Guard.RequireBearerOnly("admin.retention.write", h.updateWORMPolicy)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/retention/worm-policies/{policyId}", Permission: "admin.retention.write", Handle: h.Guard.RequireBearerOnly("admin.retention.write", h.deleteWORMPolicy)},
		{Method: http.MethodGet, Path: "/api/v1/admin/compliance/posture", Permission: "admin.retention.read", Handle: h.Guard.RequirePermission("admin.retention.read", h.getCompliancePosture)},
		{Method: http.MethodPost, Path: "/api/v1/admin/compliance/reports/export", Permission: "admin.retention.read", Handle: h.Guard.RequireBearerOnly("admin.retention.read", h.exportComplianceReport)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/retention/status", Handle: h.Guard.RequireSession(h.spaceStatus)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "retention"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

type legalHoldDTO struct {
	HoldID        string `json:"holdId"`
	CaseNumber    string `json:"caseNumber,omitempty"`
	Name          string `json:"name"`
	Reason        string `json:"reason,omitempty"`
	ScopeType     string `json:"scopeType"`
	SpaceID       string `json:"spaceId,omitempty"`
	TargetID      string `json:"targetId"`
	Status        string `json:"status"`
	CreatedBy     string `json:"createdBy,omitempty"`
	CreatedAt     string `json:"createdAt"`
	ReleasedBy    string `json:"releasedBy,omitempty"`
	ReleasedAt    string `json:"releasedAt,omitempty"`
	ReleaseReason string `json:"releaseReason,omitempty"`
}

type wormPolicyDTO struct {
	PolicyID       string `json:"policyId"`
	Name           string `json:"name"`
	Description    string `json:"description,omitempty"`
	ScopeType      string `json:"scopeType"`
	SpaceID        string `json:"spaceId"`
	TargetID       string `json:"targetId"`
	RetentionDays  int    `json:"retentionDays"`
	Mode           string `json:"mode"`
	ImmutableEdits bool   `json:"immutableEdits"`
	Enabled        bool   `json:"enabled"`
	EffectiveFrom  string `json:"effectiveFrom"`
	CreatedBy      string `json:"createdBy,omitempty"`
	CreatedAt      string `json:"createdAt"`
	UpdatedAt      string `json:"updatedAt"`
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func toHoldDTO(item api.LegalHold) legalHoldDTO {
	return legalHoldDTO{
		HoldID:        item.HoldID,
		CaseNumber:    item.CaseNumber,
		Name:          item.Name,
		Reason:        item.Reason,
		ScopeType:     item.ScopeType,
		SpaceID:       item.SpaceID,
		TargetID:      item.TargetID,
		Status:        item.Status,
		CreatedBy:     item.CreatedBy,
		CreatedAt:     fmtTime(item.CreatedAt),
		ReleasedBy:    item.ReleasedBy,
		ReleasedAt:    fmtTime(item.ReleasedAt),
		ReleaseReason: item.ReleaseReason,
	}
}

func toWORMDTO(item api.WORMPolicy) wormPolicyDTO {
	return wormPolicyDTO{
		PolicyID:       item.PolicyID,
		Name:           item.Name,
		Description:    item.Description,
		ScopeType:      item.ScopeType,
		SpaceID:        item.SpaceID,
		TargetID:       item.TargetID,
		RetentionDays:  item.RetentionDays,
		Mode:           item.Mode,
		ImmutableEdits: item.ImmutableEdits,
		Enabled:        item.Enabled,
		EffectiveFrom:  fmtTime(item.EffectiveFrom),
		CreatedBy:      item.CreatedBy,
		CreatedAt:      fmtTime(item.CreatedAt),
		UpdatedAt:      fmtTime(item.UpdatedAt),
	}
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "retention.invalid_input", nil)
	case errors.Is(err, api.ErrNotFound):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusNotFound, "retention.not_found", nil)
	case errors.Is(err, api.ErrAlreadyReleased):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusConflict, "retention.already_released", nil)
	case errors.Is(err, api.ErrComplianceProtected):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusForbidden, "retention.compliance_protected", nil)
	case errors.Is(err, api.ErrDisabled):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusBadRequest, "retention.disabled", nil)
	default:
		transport.ReportResult(r.Context(), transport.Failure(err))
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "retention.unavailable", nil)
	}
}

func parsePage(r *http.Request) (int, int) {
	page, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("page")))
	if err != nil || page < 1 {
		page = 1
	}
	size, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("pageSize")))
	if err != nil || size < 1 || size > 200 {
		size = 50
	}
	return page, size
}

func (h Handlers) listLegalHolds(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	page, size := parsePage(r)
	q := r.URL.Query()
	items, total, err := h.Store.ListLegalHolds(r.Context(), q.Get("status"), q.Get("scopeType"), q.Get("spaceId"), page, size)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	dtos := make([]legalHoldDTO, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, toHoldDTO(it))
	}
	h.Responder.OK(w, r, map[string]any{"items": dtos, "total": total, "page": page, "pageSize": size})
}

func (h Handlers) createLegalHold(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		CaseNumber string `json:"caseNumber"`
		Name       string `json:"name"`
		Reason     string `json:"reason"`
		ScopeType  string `json:"scopeType"`
		SpaceID    string `json:"spaceId"`
		TargetID   string `json:"targetId"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	item, err := h.Store.CreateLegalHold(r.Context(), api.CreateLegalHoldInput{
		CaseNumber:     req.CaseNumber,
		Name:           req.Name,
		Reason:         req.Reason,
		ScopeType:      req.ScopeType,
		SpaceID:        req.SpaceID,
		TargetID:       req.TargetID,
		ActorAccountID: p.AccountID,
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	// Audit emission is owned by the recorder; legal hold creation was already persisted.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  actHoldCreate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("legal_hold", item.HoldID),
		Outcome: audit.Succeeded,
	})
	h.Responder.Created(w, r, toHoldDTO(item))
}

func (h Handlers) releaseLegalHold(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	holdID := strings.TrimSpace(r.PathValue("holdId"))
	var req struct {
		Reason string `json:"reason"`
	}
	// Body is optional when releasing a legal hold; decode only when present.
	if r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	item, err := h.Store.ReleaseLegalHold(r.Context(), holdID, req.Reason, p.AccountID)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	// Audit emission is owned by the recorder; legal hold release was already persisted.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  actHoldRelease,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("legal_hold", item.HoldID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, toHoldDTO(item))
}

func (h Handlers) listWORMPolicies(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	page, size := parsePage(r)
	items, total, err := h.Store.ListWORMPolicies(r.Context(), r.URL.Query().Get("spaceId"), page, size)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	dtos := make([]wormPolicyDTO, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, toWORMDTO(it))
	}
	h.Responder.OK(w, r, map[string]any{"items": dtos, "total": total, "page": page, "pageSize": size})
}

func (h Handlers) createWORMPolicy(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		Name           string `json:"name"`
		Description    string `json:"description"`
		ScopeType      string `json:"scopeType"`
		SpaceID        string `json:"spaceId"`
		TargetID       string `json:"targetId"`
		RetentionDays  int    `json:"retentionDays"`
		Mode           string `json:"mode"`
		ImmutableEdits bool   `json:"immutableEdits"`
		Enabled        *bool  `json:"enabled"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	item, err := h.Store.CreateWORMPolicy(r.Context(), api.CreateWORMPolicyInput{
		Name:           req.Name,
		Description:    req.Description,
		ScopeType:      req.ScopeType,
		SpaceID:        req.SpaceID,
		TargetID:       req.TargetID,
		RetentionDays:  req.RetentionDays,
		Mode:           req.Mode,
		ImmutableEdits: req.ImmutableEdits,
		Enabled:        req.Enabled,
		ActorAccountID: p.AccountID,
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	// Audit emission is owned by the recorder; WORM policy creation was already persisted.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  actWORMCreate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("worm_policy", item.PolicyID),
		Outcome: audit.Succeeded,
	})
	h.Responder.Created(w, r, toWORMDTO(item))
}

func (h Handlers) updateWORMPolicy(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	policyID := strings.TrimSpace(r.PathValue("policyId"))
	var req struct {
		Name           *string `json:"name"`
		Description    *string `json:"description"`
		RetentionDays  *int    `json:"retentionDays"`
		ImmutableEdits *bool   `json:"immutableEdits"`
		Enabled        *bool   `json:"enabled"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	item, err := h.Store.UpdateWORMPolicy(r.Context(), api.UpdateWORMPolicyInput{
		PolicyID:       policyID,
		Name:           req.Name,
		Description:    req.Description,
		RetentionDays:  req.RetentionDays,
		ImmutableEdits: req.ImmutableEdits,
		Enabled:        req.Enabled,
		ActorAccountID: p.AccountID,
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	// Audit emission is owned by the recorder; WORM policy update was already persisted.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  actWORMUpdate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("worm_policy", item.PolicyID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, toWORMDTO(item))
}

func (h Handlers) deleteWORMPolicy(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	policyID := strings.TrimSpace(r.PathValue("policyId"))
	if err := h.Store.DeleteWORMPolicy(r.Context(), policyID, p.AccountID); err != nil {
		h.writeErr(w, r, err)
		return
	}
	// Audit emission is owned by the recorder; WORM policy deletion was already persisted.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  actWORMDelete,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("worm_policy", policyID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) canReadSpaceRetention(ctx context.Context, p access.Principal, spaceID string) (bool, error) {
	if h.PermCheck != nil && p.AccountID != "" && p.AuthMethod != access.AuthPAT {
		if ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.retention.read"); err == nil && ok {
			return true, nil
		}
		if ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.spaces.override-acl"); err == nil && ok {
			return true, nil
		}
	}
	if h.ACL == nil {
		return true, nil
	}
	dec, err := h.ACL.Evaluate(ctx, ACLEvaluateInput{
		SpaceID:   spaceID,
		AccountID: p.AccountID,
	})
	if err != nil {
		return false, err
	}
	return slices.Contains(dec.Capabilities, "browse") || dec.TraverseOnly, nil
}

func (h Handlers) spaceStatus(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	if spaceID == "" {
		h.writeErr(w, r, api.ErrInvalidInput)
		return
	}
	allowed, err := h.canReadSpaceRetention(r.Context(), p, spaceID)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	if !allowed {
		h.writeErr(w, r, api.ErrNotFound)
		return
	}
	status, err := h.Store.SpaceStatus(r.Context(), spaceID)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	holds := make([]legalHoldDTO, 0, len(status.Holds))
	for _, item := range status.Holds {
		holds = append(holds, toHoldDTO(item))
	}
	worms := make([]wormPolicyDTO, 0, len(status.WORMPolicies))
	for _, item := range status.WORMPolicies {
		worms = append(worms, toWORMDTO(item))
	}
	h.Responder.OK(w, r, map[string]any{
		"spaceId":      status.SpaceID,
		"hasLegalHold": status.HasLegalHold,
		"hasWorm":      status.HasWORM,
		"holds":        holds,
		"wormPolicies": worms,
	})
}
