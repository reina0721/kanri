package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/locales"
)

var (
	auditRuleCreate        = audit.Define("acl.rule.create")
	auditRuleUpdate        = audit.Define("acl.rule.update")
	auditRuleDelete        = audit.Define("acl.rule.delete")
	auditInheritanceChange = audit.Define("acl.inheritance.set")
	auditPolicyChange      = audit.Define("acl.policy.set")
	auditPresetWrite       = audit.Define("acl.preset.write")
	auditUserRevokeAll     = audit.Define("acl.user.revoke_all")
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

// NodeMeta is the unnamed struct alias matching spaces.node-lookup@1.
type NodeMeta = struct {
	Exists      bool
	SpaceID     string
	NodeID      string
	Kind        string
	AncestorIDs []string
}

type NodeLookup interface {
	LookupSpace(ctx context.Context, spaceID string) (exists bool, err error)
	LookupNode(ctx context.Context, spaceID, nodeID string) (NodeMeta, error)
}

// PlatformPermCheck structurally matches rbac.path@1.
type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

// DLPStepUpStatus structurally matches dlp.evaluator@1 StepUpStatus.
type DLPStepUpStatus = struct {
	Verified  bool
	Method    string
	ExpiresAt int64
}

type DLPEvaluator interface {
	CheckStepUp(ctx context.Context, accountID, sessionID, scope, targetID string) (DLPStepUpStatus, error)
	RequireStepUpOnACLChange(ctx context.Context) bool
}

type Handlers struct {
	Store      api.Store
	Evaluator  api.Evaluator
	NodeLookup NodeLookup
	PermCheck  PlatformPermCheck
	Guard      Guard
	Responder  transport.Responder
	Audit      audit.Recorder
	Admission  admission.Policy
	Clock      clock.Source
	DLP        DLPEvaluator
	Events     domainevents.Dispatcher
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/acl/capabilities", Handle: h.Guard.RequireSession(h.listCapabilities)},
		{Method: http.MethodGet, Path: "/api/v1/acl/presets", Handle: h.Guard.RequireSession(h.listPresets)},
		{Method: http.MethodPost, Path: "/api/v1/admin/acl/presets", Permission: "admin.acl.presets.write", Handle: h.Guard.RequirePermission("admin.acl.presets.write", h.createPreset)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/acl/presets/{presetId}", Permission: "admin.acl.presets.write", Handle: h.Guard.RequirePermission("admin.acl.presets.write", h.updatePreset)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/acl/presets/{presetId}", Permission: "admin.acl.presets.write", Handle: h.Guard.RequirePermission("admin.acl.presets.write", h.deletePreset)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/acl", Handle: h.Guard.RequireSession(h.getSpaceACL)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/acl/rules", Handle: h.Guard.RequireActiveSession(h.createSpaceRule)},
		{Method: http.MethodPatch, Path: "/api/v1/spaces/{spaceId}/acl/rules/{ruleId}", Handle: h.Guard.RequireActiveSession(h.updateRule)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/acl/rules/{ruleId}", Handle: h.Guard.RequireActiveSession(h.deleteRule)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/acl", Handle: h.Guard.RequireSession(h.getNodeACL)},
		{Method: http.MethodPut, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/acl/inheritance", Handle: h.Guard.RequireActiveSession(h.setNodeInheritance)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/acl/policy", Handle: h.Guard.RequireSession(h.getNodePolicy)},
		{Method: http.MethodPut, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/acl/policy", Handle: h.Guard.RequireActiveSession(h.updateNodePolicy)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/acl/rules", Handle: h.Guard.RequireActiveSession(h.createNodeRule)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/acl/effective", Handle: h.Guard.RequireSession(h.explainSpaceACL)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/acl/effective", Handle: h.Guard.RequireSession(h.explainNodeACL)},
		{Method: http.MethodGet, Path: "/api/v1/admin/users/{accountId}/acl-audit", Permission: "admin.spaces.read", Handle: h.Guard.RequirePermission("admin.spaces.read", h.adminAuditUserACL)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/users/{accountId}/acl-audit", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.adminRevokeUserACL)},
		{Method: http.MethodGet, Path: "/api/v1/admin/teams/{teamId}/acl-summary", Permission: "admin.spaces.read", Handle: h.Guard.RequirePermission("admin.spaces.read", h.adminTeamACLSummary)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "acl"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

type ruleDTO struct {
	RuleID            string   `json:"ruleId"`
	SpaceID           string   `json:"spaceId"`
	TargetKind        string   `json:"targetKind"`
	TargetID          string   `json:"targetId"`
	PrincipalKind     string   `json:"principalKind"`
	PrincipalID       string   `json:"principalId,omitempty"`
	Effect            string   `json:"effect"`
	Capabilities      []string `json:"capabilities"`
	PresetKey         string   `json:"presetKey,omitempty"`
	InheritToChildren bool     `json:"inheritToChildren"`
	ExpiresAt         *string  `json:"expiresAt,omitempty"`
	Note              string   `json:"note,omitempty"`
	CreatedBy         string   `json:"createdBy,omitempty"`
	CreatedAt         string   `json:"createdAt"`
	UpdatedAt         string   `json:"updatedAt"`
}

type presetDTO struct {
	PresetID          string   `json:"presetId"`
	Key               string   `json:"key"`
	Name              string   `json:"name"`
	Description       string   `json:"description,omitempty"`
	Builtin           bool     `json:"builtin"`
	AllowCapabilities []string `json:"allowCapabilities"`
	DenyCapabilities  []string `json:"denyCapabilities"`
	CreatedAt         string   `json:"createdAt"`
	UpdatedAt         string   `json:"updatedAt"`
}

type createRuleRequest struct {
	PrincipalKind     string   `json:"principalKind"`
	PrincipalID       string   `json:"principalId,omitempty"`
	PresetKey         string   `json:"presetKey,omitempty"`
	Effect            string   `json:"effect,omitempty"`
	Capabilities      []string `json:"capabilities,omitempty"`
	InheritToChildren *bool    `json:"inheritToChildren,omitempty"`
	ExpiresAt         *string  `json:"expiresAt,omitempty"`
	Note              string   `json:"note,omitempty"`
}

type updateRuleRequest struct {
	Effect            *string                    `json:"effect,omitempty"`
	Capabilities      []string                   `json:"capabilities,omitempty"`
	InheritToChildren *bool                      `json:"inheritToChildren,omitempty"`
	ExpiresAt         transport.Optional[string] `json:"expiresAt,omitempty"`
	Note              *string                    `json:"note,omitempty"`
}

type setInheritanceRequest struct {
	InheritParent bool `json:"inheritParent"`
}

type updateNodePolicyRequest struct {
	InheritParent    *bool    `json:"inheritParent,omitempty"`
	RequireStepUp2FA *bool    `json:"requireStepUp2FA,omitempty"`
	ApprovalRequired *bool    `json:"approvalRequired,omitempty"`
	AllowedCIDRs     []string `json:"allowedCidrs,omitempty"`
}

type createPresetRequest struct {
	Key               string   `json:"key"`
	Name              string   `json:"name"`
	Description       string   `json:"description,omitempty"`
	AllowCapabilities []string `json:"allowCapabilities,omitempty"`
	DenyCapabilities  []string `json:"denyCapabilities,omitempty"`
}

type updatePresetRequest struct {
	Name              *string  `json:"name,omitempty"`
	Description       *string  `json:"description,omitempty"`
	AllowCapabilities []string `json:"allowCapabilities,omitempty"`
	DenyCapabilities  []string `json:"denyCapabilities,omitempty"`
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func parseRFC3339(raw string) (int64, bool) {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(raw))
	if err != nil {
		return 0, false
	}
	return t.UTC().UnixMilli(), true
}

func toRuleDTO(r api.Rule) ruleDTO {
	var exp *string
	if r.ExpiresAt != nil && *r.ExpiresAt > 0 {
		s := fmtTime(*r.ExpiresAt)
		exp = &s
	}
	return ruleDTO{
		RuleID:            r.RuleID,
		SpaceID:           r.SpaceID,
		TargetKind:        r.TargetKind,
		TargetID:          r.TargetID,
		PrincipalKind:     r.PrincipalKind,
		PrincipalID:       r.PrincipalID,
		Effect:            r.Effect,
		Capabilities:      r.Capabilities,
		PresetKey:         r.PresetKey,
		InheritToChildren: r.InheritToChildren,
		ExpiresAt:         exp,
		Note:              r.Note,
		CreatedBy:         r.CreatedBy,
		CreatedAt:         fmtTime(r.CreatedAt),
		UpdatedAt:         fmtTime(r.UpdatedAt),
	}
}

func toPresetDTO(p api.Preset) presetDTO {
	return presetDTO{
		PresetID:          p.PresetID,
		Key:               p.Key,
		Name:              p.Name,
		Description:       p.Description,
		Builtin:           p.Builtin,
		AllowCapabilities: p.AllowCapabilities,
		DenyCapabilities:  p.DenyCapabilities,
		CreatedAt:         fmtTime(p.CreatedAt),
		UpdatedAt:         fmtTime(p.UpdatedAt),
	}
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "acl.invalid_input")
	case errors.Is(err, api.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "acl.not_found")
	case errors.Is(err, api.ErrPresetKeyTaken):
		h.writeErr(w, r, http.StatusConflict, "acl.preset_key_taken")
	case errors.Is(err, api.ErrBuiltinProtected):
		h.writeErr(w, r, http.StatusConflict, "acl.builtin_protected")
	case errors.Is(err, api.ErrForbidden):
		h.writeErr(w, r, http.StatusForbidden, "acl.forbidden")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "acl.unavailable")
	}
}

func (h Handlers) admitWrite(w http.ResponseWriter, r *http.Request, accountID string) (func(), bool) {
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Interaction, admission.VerifiedUUID(accountID))
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "acl.rate_limited", nil)
		return nil, false
	}
	return release, true
}

func (h Handlers) isPlatformAdmin(ctx context.Context, p access.Principal) bool {
	if h.PermCheck == nil || p.AccountID == "" || p.AuthMethod == access.AuthPAT {
		return false
	}
	ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.spaces.override-acl")
	return err == nil && ok
}

func (h Handlers) requireManageACL(w http.ResponseWriter, r *http.Request, p access.Principal, spaceID, nodeID string) ([]string, bool) {
	if !p.HasScope("acl:manage") {
		h.writeErr(w, r, http.StatusForbidden, "acl.forbidden")
		return nil, false
	}
	var ancestors []string
	if h.NodeLookup != nil {
		if nodeID == "" {
			exists, err := h.NodeLookup.LookupSpace(r.Context(), spaceID)
			if err != nil {
				h.writeErr(w, r, http.StatusServiceUnavailable, "acl.unavailable")
				return nil, false
			}
			if !exists {
				h.writeErr(w, r, http.StatusNotFound, "acl.not_found")
				return nil, false
			}
		} else {
			meta, err := h.NodeLookup.LookupNode(r.Context(), spaceID, nodeID)
			if err != nil {
				h.writeErr(w, r, http.StatusServiceUnavailable, "acl.unavailable")
				return nil, false
			}
			if !meta.Exists {
				h.writeErr(w, r, http.StatusNotFound, "acl.not_found")
				return nil, false
			}
			ancestors = meta.AncestorIDs
		}
	}
	dec, err := h.Evaluator.Evaluate(r.Context(), api.EvaluateInput{
		SpaceID:     spaceID,
		NodeID:      nodeID,
		AncestorIDs: ancestors,
		AccountID:   p.AccountID,
		SuperAdmin:  h.isPlatformAdmin(r.Context(), p),
	})
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "acl.unavailable")
		return nil, false
	}
	if !slices.Contains(dec.Capabilities, api.CapManageACL) {
		if !slices.Contains(dec.Capabilities, api.CapBrowse) && !dec.TraverseOnly {
			h.writeErr(w, r, http.StatusNotFound, "acl.not_found")
		} else {
			h.writeErr(w, r, http.StatusForbidden, "acl.forbidden")
		}
		return nil, false
	}
	return ancestors, true
}

func (h Handlers) requireStepUp(w http.ResponseWriter, r *http.Request, p access.Principal, targetID string) bool {
	if h.DLP == nil || !h.DLP.RequireStepUpOnACLChange(r.Context()) {
		return true
	}
	st, err := h.DLP.CheckStepUp(r.Context(), p.AccountID, p.SessionID, "acl_change", targetID)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "acl.unavailable")
		return false
	}
	if !st.Verified {
		h.writeErr(w, r, http.StatusForbidden, "acl.step_up_required")
		return false
	}
	return true
}

func (h Handlers) emitACLChanged(ctx context.Context, spaceID, nodeID, actorID, action string) {
	if h.Events == nil {
		return
	}
	_ = domainevents.Publish(ctx, h.Events, domainevents.Event{
		Type:           "space.acl_changed",
		SpaceID:        spaceID,
		NodeID:         nodeID,
		ActorAccountID: actorID,
		OccurredAt:     clock.Now(h.Clock).UnixMilli(),
		Payload:        map[string]any{"action": action},
	})
}

func capLocaleKey(cap string) string {
	switch cap {
	case api.CapBrowse:
		return "acl.cap_browse"
	case api.CapPreview:
		return "acl.cap_preview"
	case api.CapDownload:
		return "acl.cap_download"
	case api.CapCreate:
		return "acl.cap_create"
	case api.CapEdit:
		return "acl.cap_edit"
	case api.CapRenameMove:
		return "acl.cap_rename_move"
	case api.CapDelete:
		return "acl.cap_delete"
	case api.CapHistoryView:
		return "acl.cap_history_view"
	case api.CapHistoryRestore:
		return "acl.cap_history_restore"
	case api.CapSyncPush:
		return "acl.cap_sync_push"
	case api.CapShare:
		return "acl.cap_share"
	case api.CapManageACL:
		return "acl.cap_manage_acl"
	default:
		return "acl.cap_browse"
	}
}

func (h Handlers) listCapabilities(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	accepted := transport.AcceptedLocales(r.Context())
	caps := api.AllCapabilities()
	out := make([]map[string]string, 0, len(caps))
	for _, c := range caps {
		_, desc := locales.Catalog().Render(accepted, capLocaleKey(c), nil)
		out = append(out, map[string]string{"capability": c, "description": desc})
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) listPresets(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	list, err := h.Store.ListPresets(r.Context())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]presetDTO, 0, len(list))
	for _, p := range list {
		out = append(out, toPresetDTO(p))
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) createPreset(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req createPresetRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	created, err := h.Store.CreatePreset(r.Context(), api.CreatePresetInput{
		Key:               req.Key,
		Name:              req.Name,
		Description:       req.Description,
		AllowCapabilities: req.AllowCapabilities,
		DenyCapabilities:  req.DenyCapabilities,
		Now:               clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditPresetWrite,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("acl_preset", created.PresetID),
		Outcome: audit.Succeeded,
	})
	h.Responder.Created(w, r, toPresetDTO(created))
}

func (h Handlers) updatePreset(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	presetID := strings.TrimSpace(r.PathValue("presetId"))
	var req updatePresetRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	updated, err := h.Store.UpdatePreset(r.Context(), api.UpdatePresetInput{
		PresetID:          presetID,
		Name:              req.Name,
		Description:       req.Description,
		AllowCapabilities: req.AllowCapabilities,
		HasAllow:          req.AllowCapabilities != nil,
		DenyCapabilities:  req.DenyCapabilities,
		HasDeny:           req.DenyCapabilities != nil,
		Now:               clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditPresetWrite,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("acl_preset", updated.PresetID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, toPresetDTO(updated))
}

func (h Handlers) deletePreset(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	presetID := strings.TrimSpace(r.PathValue("presetId"))
	if err := h.Store.DeletePreset(r.Context(), presetID); err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditPresetWrite,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("acl_preset", presetID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) getSpaceACL(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	if _, ok := h.requireManageACL(w, r, p, spaceID, ""); !ok {
		return
	}
	rules, _, err := h.Store.ListTargetRules(r.Context(), spaceID, api.TargetSpace, spaceID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	epoch, _ := h.Evaluator.SpaceACLEpoch(r.Context(), spaceID)
	out := make([]ruleDTO, 0, len(rules))
	for _, ru := range rules {
		out = append(out, toRuleDTO(ru))
	}
	h.Responder.OK(w, r, map[string]any{
		"spaceId":  spaceID,
		"aclEpoch": epoch,
		"rules":    out,
	})
}

func (h Handlers) getNodeACL(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	if _, ok := h.requireManageACL(w, r, p, spaceID, nodeID); !ok {
		return
	}
	rules, inheritParent, err := h.Store.ListTargetRules(r.Context(), spaceID, api.TargetNode, nodeID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]ruleDTO, 0, len(rules))
	for _, ru := range rules {
		out = append(out, toRuleDTO(ru))
	}
	h.Responder.OK(w, r, map[string]any{
		"spaceId":       spaceID,
		"nodeId":        nodeID,
		"inheritParent": inheritParent,
		"rules":         out,
	})
}

func (h Handlers) buildRuleInputs(ctx context.Context, spaceID, targetKind, targetID string, ancestors []string, req createRuleRequest, actorID string) ([]api.CreateRuleInput, error) {
	inherit := true
	if req.InheritToChildren != nil {
		inherit = *req.InheritToChildren
	}
	var expPtr *int64
	if req.ExpiresAt != nil && strings.TrimSpace(*req.ExpiresAt) != "" {
		ms, ok := parseRFC3339(*req.ExpiresAt)
		if !ok {
			return nil, api.ErrInvalidInput
		}
		expPtr = &ms
	}
	now := clock.Now(h.Clock).UnixMilli()
	if pk := strings.TrimSpace(req.PresetKey); pk != "" {
		preset, err := h.Store.GetPresetByKey(ctx, pk)
		if err != nil {
			return nil, err
		}
		var inputs []api.CreateRuleInput
		if len(preset.AllowCapabilities) > 0 {
			inputs = append(inputs, api.CreateRuleInput{
				SpaceID:           spaceID,
				TargetKind:        targetKind,
				TargetID:          targetID,
				TargetAncestorIDs: ancestors,
				PrincipalKind:     req.PrincipalKind,
				PrincipalID:       req.PrincipalID,
				Effect:            api.EffectAllow,
				Capabilities:      preset.AllowCapabilities,
				PresetKey:         preset.Key,
				InheritToChildren: inherit,
				ExpiresAt:         expPtr,
				Note:              req.Note,
				ActorID:           actorID,
				Now:               now,
			})
		}
		if len(preset.DenyCapabilities) > 0 {
			inputs = append(inputs, api.CreateRuleInput{
				SpaceID:           spaceID,
				TargetKind:        targetKind,
				TargetID:          targetID,
				TargetAncestorIDs: ancestors,
				PrincipalKind:     req.PrincipalKind,
				PrincipalID:       req.PrincipalID,
				Effect:            api.EffectDeny,
				Capabilities:      preset.DenyCapabilities,
				PresetKey:         preset.Key,
				InheritToChildren: inherit,
				ExpiresAt:         expPtr,
				Note:              req.Note,
				ActorID:           actorID,
				Now:               now,
			})
		}
		return inputs, nil
	}
	eff := req.Effect
	if eff == "" {
		eff = api.EffectAllow
	}
	return []api.CreateRuleInput{{
		SpaceID:           spaceID,
		TargetKind:        targetKind,
		TargetID:          targetID,
		TargetAncestorIDs: ancestors,
		PrincipalKind:     req.PrincipalKind,
		PrincipalID:       req.PrincipalID,
		Effect:            eff,
		Capabilities:      req.Capabilities,
		InheritToChildren: inherit,
		ExpiresAt:         expPtr,
		Note:              req.Note,
		ActorID:           actorID,
		Now:               now,
	}}, nil
}

func (h Handlers) createSpaceRule(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	if _, ok := h.requireManageACL(w, r, p, spaceID, ""); !ok {
		return
	}
	if !h.requireStepUp(w, r, p, spaceID) {
		return
	}
	var req createRuleRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	inputs, err := h.buildRuleInputs(r.Context(), spaceID, api.TargetSpace, spaceID, nil, req, p.AccountID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	created, err := h.Store.CreateRules(r.Context(), inputs)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditRuleCreate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("space", spaceID),
		Outcome: audit.Succeeded,
	})
	h.emitACLChanged(r.Context(), spaceID, "", p.AccountID, "rule.create")
	out := make([]ruleDTO, 0, len(created))
	for _, ru := range created {
		out = append(out, toRuleDTO(ru))
	}
	h.Responder.Created(w, r, map[string]any{"rules": out})
}

func (h Handlers) createNodeRule(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	ancestors, ok := h.requireManageACL(w, r, p, spaceID, nodeID)
	if !ok {
		return
	}
	if !h.requireStepUp(w, r, p, nodeID) {
		return
	}
	var req createRuleRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	inputs, err := h.buildRuleInputs(r.Context(), spaceID, api.TargetNode, nodeID, ancestors, req, p.AccountID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	created, err := h.Store.CreateRules(r.Context(), inputs)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditRuleCreate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("node", nodeID),
		Outcome: audit.Succeeded,
	})
	h.emitACLChanged(r.Context(), spaceID, nodeID, p.AccountID, "rule.create")
	out := make([]ruleDTO, 0, len(created))
	for _, ru := range created {
		out = append(out, toRuleDTO(ru))
	}
	h.Responder.Created(w, r, map[string]any{"rules": out})
}

func (h Handlers) updateRule(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	ruleID := strings.TrimSpace(r.PathValue("ruleId"))
	existing, err := h.Store.GetRule(r.Context(), spaceID, ruleID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	targetNode := ""
	if existing.TargetKind == api.TargetNode {
		targetNode = existing.TargetID
	}
	if _, ok := h.requireManageACL(w, r, p, spaceID, targetNode); !ok {
		return
	}
	stepTarget := spaceID
	if targetNode != "" {
		stepTarget = targetNode
	}
	if !h.requireStepUp(w, r, p, stepTarget) {
		return
	}
	var req updateRuleRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	in := api.UpdateRuleInput{
		SpaceID:           spaceID,
		RuleID:            ruleID,
		Effect:            req.Effect,
		Capabilities:      req.Capabilities,
		HasCapabilities:   req.Capabilities != nil,
		InheritToChildren: req.InheritToChildren,
		Note:              req.Note,
		Now:               clock.Now(h.Clock).UnixMilli(),
	}
	if req.ExpiresAt.Set {
		if req.ExpiresAt.Null || strings.TrimSpace(req.ExpiresAt.Value) == "" {
			in.ClearExpiry = true
		} else {
			ms, valid := parseRFC3339(req.ExpiresAt.Value)
			if !valid {
				h.writeErr(w, r, http.StatusUnprocessableEntity, "acl.invalid_input")
				return
			}
			in.ExpiresAt = &ms
		}
	}
	updated, err := h.Store.UpdateRule(r.Context(), in)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditRuleUpdate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("acl_rule", updated.RuleID),
		Outcome: audit.Succeeded,
	})
	h.emitACLChanged(r.Context(), spaceID, targetNode, p.AccountID, "rule.update")
	h.Responder.OK(w, r, toRuleDTO(updated))
}

func (h Handlers) deleteRule(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	ruleID := strings.TrimSpace(r.PathValue("ruleId"))
	existing, err := h.Store.GetRule(r.Context(), spaceID, ruleID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	targetNode := ""
	if existing.TargetKind == api.TargetNode {
		targetNode = existing.TargetID
	}
	if _, ok := h.requireManageACL(w, r, p, spaceID, targetNode); !ok {
		return
	}
	stepTarget := spaceID
	if targetNode != "" {
		stepTarget = targetNode
	}
	if !h.requireStepUp(w, r, p, stepTarget) {
		return
	}
	if err := h.Store.DeleteRule(r.Context(), spaceID, ruleID, clock.Now(h.Clock).UnixMilli()); err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditRuleDelete,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("acl_rule", ruleID),
		Outcome: audit.Succeeded,
	})
	h.emitACLChanged(r.Context(), spaceID, targetNode, p.AccountID, "rule.delete")
	h.Responder.NoContent(w, r)
}

func (h Handlers) setNodeInheritance(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	if _, ok := h.requireManageACL(w, r, p, spaceID, nodeID); !ok {
		return
	}
	if !h.requireStepUp(w, r, p, nodeID) {
		return
	}
	var req setInheritanceRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	pol, err := h.Store.SetNodeInheritance(r.Context(), spaceID, nodeID, req.InheritParent, p.AccountID, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditInheritanceChange,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("node", nodeID),
		Outcome: audit.Succeeded,
	})
	h.emitACLChanged(r.Context(), spaceID, nodeID, p.AccountID, "inheritance.set")
	h.Responder.OK(w, r, map[string]any{
		"spaceId":          pol.SpaceID,
		"nodeId":           pol.NodeID,
		"inheritParent":    pol.InheritParent,
		"requireStepUp2FA": pol.RequireStepUp2FA,
		"approvalRequired": pol.ApprovalRequired,
		"allowedCidrs":     pol.AllowedCIDRs,
		"updatedAt":        fmtTime(pol.UpdatedAt),
	})
}

func (h Handlers) getNodePolicy(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	ancestors, ok := h.requireManageACL(w, r, p, spaceID, nodeID)
	if !ok {
		return
	}
	direct, err := h.Store.GetNodePolicy(r.Context(), spaceID, nodeID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	effective, err := h.Store.EffectiveNodePolicy(r.Context(), spaceID, nodeID, ancestors)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"spaceId":          direct.SpaceID,
		"nodeId":           direct.NodeID,
		"inheritParent":    direct.InheritParent,
		"requireStepUp2FA": direct.RequireStepUp2FA,
		"approvalRequired": direct.ApprovalRequired,
		"allowedCidrs":     direct.AllowedCIDRs,
		"updatedAt":        fmtTime(direct.UpdatedAt),
		"effective": map[string]any{
			"inheritParent":    effective.InheritParent,
			"requireStepUp2FA": effective.RequireStepUp2FA,
			"approvalRequired": effective.ApprovalRequired,
			"allowedCidrs":     effective.AllowedCIDRs,
		},
	})
}

func (h Handlers) updateNodePolicy(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	ancestors, ok := h.requireManageACL(w, r, p, spaceID, nodeID)
	if !ok {
		return
	}
	if !h.requireStepUp(w, r, p, nodeID) {
		return
	}
	var req updateNodePolicyRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	pol, err := h.Store.UpdateNodePolicy(r.Context(), api.UpdateNodePolicyInput{
		SpaceID:          spaceID,
		NodeID:           nodeID,
		InheritParent:    req.InheritParent,
		RequireStepUp2FA: req.RequireStepUp2FA,
		ApprovalRequired: req.ApprovalRequired,
		AllowedCIDRs:     req.AllowedCIDRs,
		HasAllowedCIDRs:  req.AllowedCIDRs != nil,
		ActorID:          p.AccountID,
		Now:              clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	effective, _ := h.Store.EffectiveNodePolicy(r.Context(), spaceID, nodeID, ancestors)
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditPolicyChange,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("node", nodeID),
		Outcome: audit.Succeeded,
	})
	h.emitACLChanged(r.Context(), spaceID, nodeID, p.AccountID, "policy.set")
	h.Responder.OK(w, r, map[string]any{
		"spaceId":          pol.SpaceID,
		"nodeId":           pol.NodeID,
		"inheritParent":    pol.InheritParent,
		"requireStepUp2FA": pol.RequireStepUp2FA,
		"approvalRequired": pol.ApprovalRequired,
		"allowedCidrs":     pol.AllowedCIDRs,
		"updatedAt":        fmtTime(pol.UpdatedAt),
		"effective": map[string]any{
			"inheritParent":    effective.InheritParent,
			"requireStepUp2FA": effective.RequireStepUp2FA,
			"approvalRequired": effective.ApprovalRequired,
			"allowedCidrs":     effective.AllowedCIDRs,
		},
	})
}

func (h Handlers) explainTarget(w http.ResponseWriter, r *http.Request, p access.Principal, spaceID, nodeID string) {
	subjectID := strings.TrimSpace(r.URL.Query().Get("accountId"))
	var ancestors []string
	if subjectID != "" && subjectID != p.AccountID {
		// Inspecting another employee's effective permissions requires manage_acl.
		var ok bool
		ancestors, ok = h.requireManageACL(w, r, p, spaceID, nodeID)
		if !ok {
			return
		}
	} else {
		subjectID = p.AccountID
		if h.NodeLookup != nil && nodeID != "" {
			meta, err := h.NodeLookup.LookupNode(r.Context(), spaceID, nodeID)
			if err != nil {
				h.writeErr(w, r, http.StatusServiceUnavailable, "acl.unavailable")
				return
			}
			if !meta.Exists {
				h.writeErr(w, r, http.StatusNotFound, "acl.not_found")
				return
			}
			ancestors = meta.AncestorIDs
		}
	}
	res, err := h.Evaluator.Explain(r.Context(), api.EvaluateInput{
		SpaceID:     spaceID,
		NodeID:      nodeID,
		AncestorIDs: ancestors,
		AccountID:   subjectID,
		SuperAdmin:  subjectID == p.AccountID && h.isPlatformAdmin(r.Context(), p),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	if subjectID == p.AccountID && !slices.Contains(res.Effective, api.CapBrowse) && !res.TraverseOnly {
		h.writeErr(w, r, http.StatusNotFound, "acl.not_found")
		return
	}
	effective := res.Effective
	if effective == nil {
		effective = []string{}
	}
	h.Responder.OK(w, r, map[string]any{
		"spaceId":              res.SpaceID,
		"nodeId":               res.NodeID,
		"accountId":            res.AccountID,
		"effective":            effective,
		"traverseOnly":         res.TraverseOnly,
		"inheritParent":        res.InheritParent,
		"inheritanceBrokenAt":  res.InheritanceBrokenAt,
		"matchedAllowRules":    toRuleMatchDTOs(res.MatchedAllowRules),
		"matchedDenyRules":     toRuleMatchDTOs(res.MatchedDenyRules),
		"blockedAncestorRules": toRuleMatchDTOs(res.BlockedAncestorRules),
	})
}

type ruleMatchDTO struct {
	RuleID            string   `json:"ruleId"`
	TargetKind        string   `json:"targetKind"`
	TargetID          string   `json:"targetId"`
	PrincipalKind     string   `json:"principalKind"`
	PrincipalID       string   `json:"principalId,omitempty"`
	Effect            string   `json:"effect"`
	Capabilities      []string `json:"capabilities"`
	PresetKey         string   `json:"presetKey,omitempty"`
	InheritToChildren bool     `json:"inheritToChildren"`
	BlockedByNodeID   string   `json:"blockedByNodeId,omitempty"`
}

func toRuleMatchDTOs(matches []api.RuleMatch) []ruleMatchDTO {
	out := make([]ruleMatchDTO, 0, len(matches))
	for _, m := range matches {
		caps := m.Capabilities
		if caps == nil {
			caps = []string{}
		}
		out = append(out, ruleMatchDTO{
			RuleID:            m.RuleID,
			TargetKind:        m.TargetKind,
			TargetID:          m.TargetID,
			PrincipalKind:     m.PrincipalKind,
			PrincipalID:       m.PrincipalID,
			Effect:            m.Effect,
			Capabilities:      caps,
			PresetKey:         m.PresetKey,
			InheritToChildren: m.InheritToChildren,
			BlockedByNodeID:   m.BlockedByNodeID,
		})
	}
	return out
}

func (h Handlers) explainSpaceACL(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.explainTarget(w, r, p, strings.TrimSpace(r.PathValue("spaceId")), "")
}

func (h Handlers) explainNodeACL(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.explainTarget(w, r, p, strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("nodeId")))
}

func (h Handlers) adminAuditUserACL(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	rules, err := h.Store.ListDirectRulesForAccount(r.Context(), accountID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	spaces, err := h.Evaluator.AccessibleSpaceIDs(r.Context(), accountID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]ruleDTO, 0, len(rules))
	for _, ru := range rules {
		out = append(out, toRuleDTO(ru))
	}
	h.Responder.OK(w, r, map[string]any{
		"accountId":          accountID,
		"accessibleSpaceIds": spaces,
		"directRules":        out,
	})
}

func (h Handlers) adminRevokeUserACL(w http.ResponseWriter, r *http.Request, p access.Principal) {
	accountID := strings.TrimSpace(r.PathValue("accountId"))
	deleted, err := h.Store.RevokeDirectRulesForAccount(r.Context(), accountID, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditUserRevokeAll,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("account", accountID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{
		"accountId":    accountID,
		"revokedCount": deleted,
	})
}

func (h Handlers) adminTeamACLSummary(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	teamID := strings.TrimSpace(r.PathValue("teamId"))
	if teamID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "acl.invalid_input")
		return
	}
	ts, ok := h.Store.(api.TeamRuleStore)
	if !ok {
		h.Responder.OK(w, r, map[string]any{
			"teamId":         teamID,
			"directRules":    []ruleDTO{},
			"inheritedRules": []ruleDTO{},
			"spaceIds":       []string{},
		})
		return
	}
	direct, inherited, err := ts.ListRulesForTeam(r.Context(), teamID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	spaceSet := make(map[string]struct{})
	directDTOs := make([]ruleDTO, 0, len(direct))
	for _, ru := range direct {
		directDTOs = append(directDTOs, toRuleDTO(ru))
		if ru.SpaceID != "" {
			spaceSet[ru.SpaceID] = struct{}{}
		}
	}
	inheritedDTOs := make([]ruleDTO, 0, len(inherited))
	for _, ru := range inherited {
		inheritedDTOs = append(inheritedDTOs, toRuleDTO(ru))
		if ru.SpaceID != "" {
			spaceSet[ru.SpaceID] = struct{}{}
		}
	}
	spaceIDs := make([]string, 0, len(spaceSet))
	for id := range spaceSet {
		spaceIDs = append(spaceIDs, id)
	}
	slices.Sort(spaceIDs)
	h.Responder.OK(w, r, map[string]any{
		"teamId":         teamID,
		"directRules":    directDTOs,
		"inheritedRules": inheritedDTOs,
		"spaceIds":       spaceIDs,
	})
}
