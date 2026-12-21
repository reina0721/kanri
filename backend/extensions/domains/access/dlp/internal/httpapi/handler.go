package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/policy"
)

const (
	permDLPRead  = "admin.dlp.read"
	permDLPWrite = "admin.dlp.write"
)

var (
	auditStepUpSend   = audit.Define("dlp.stepup.email_send")
	auditStepUpVerify = audit.Define("dlp.stepup.verify")
	auditLabelCreate  = audit.Define("dlp.sensitivity_label.create")
	auditLabelUpdate  = audit.Define("dlp.sensitivity_label.update")
	auditLabelDelete  = audit.Define("dlp.sensitivity_label.delete")
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

// Structural cross-leaf ports (zero cross-leaf Go imports).

type ProtectedNodePolicyFilter = struct {
	SpaceID  string
	Filter   string
	Page     int
	PageSize int
}

type ProtectedNodePolicy = struct {
	SpaceID          string
	NodeID           string
	InheritParent    bool
	RequireStepUp2FA bool
	ApprovalRequired bool
	AllowedCIDRs     []string
	UpdatedBy        string
	UpdatedAt        int64
}

type ACLPolicyEvaluator interface {
	ListProtectedNodePolicies(ctx context.Context, filter ProtectedNodePolicyFilter) ([]ProtectedNodePolicy, int64, error)
}

type SpaceNodeDetail = struct {
	Exists           bool
	SpaceID          string
	NodeID           string
	ParentID         string
	AncestorIDs      []string
	Name             string
	Kind             string
	CurrentVersionNo int64
	BlobHash         string
	SizeBytes        int64
	MIMEType         string
	PreviewKind      string
	Tags             []string
	UpdatedAt        int64
}

type SpaceBrief = struct {
	Exists            bool
	SpaceID           string
	Name              string
	WatermarkEnabled  bool
	WatermarkTemplate string
}

type SpacesMetadataReader interface {
	GetNodeDetail(ctx context.Context, spaceID, nodeID string) (SpaceNodeDetail, error)
	GetSpaceBrief(ctx context.Context, spaceID string) (SpaceBrief, error)
}

type Handlers struct {
	Store         api.Store
	Quarantine    api.BlobQuarantineManager
	RuntimeCfg    runtimecfg.Reader
	Guard         Guard
	Responder     transport.Responder
	PeerExtractor geoip.PeerExtractor
	Audit         audit.Recorder
	Admission     admission.Policy
	Clock         clock.Source
	ACLPolicy     ACLPolicyEvaluator
	SpacesMeta    SpacesMetadataReader
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/security/dlp/status", Handle: h.Guard.RequireSession(h.getStatus)},
		{Method: http.MethodGet, Path: "/api/v1/security/dlp/sensitivity-labels", Handle: h.Guard.RequireSession(h.listPublicSensitivityLabels)},
		{Method: http.MethodPost, Path: "/api/v1/security/step-up/email-code", Handle: h.Guard.RequireActiveSession(h.sendEmailCode)},
		{Method: http.MethodPost, Path: "/api/v1/security/step-up/verify", Handle: h.Guard.RequireActiveSession(h.verifyStepUp)},
		{Method: http.MethodPost, Path: "/api/v1/admin/dlp/ip-test", Permission: permDLPRead, Handle: h.Guard.RequirePermission(permDLPRead, h.testIP)},
		{Method: http.MethodGet, Path: "/api/v1/admin/dlp/protected-nodes", Permission: permDLPRead, Handle: h.Guard.RequirePermission(permDLPRead, h.listProtectedNodes)},
		{Method: http.MethodGet, Path: "/api/v1/admin/dlp/sensitivity-labels", Permission: permDLPRead, Handle: h.Guard.RequirePermission(permDLPRead, h.listAdminSensitivityLabels)},
		{Method: http.MethodPost, Path: "/api/v1/admin/dlp/sensitivity-labels", Permission: permDLPWrite, Handle: h.Guard.RequirePermission(permDLPWrite, h.createSensitivityLabel)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/dlp/sensitivity-labels/{labelId}", Permission: permDLPWrite, Handle: h.Guard.RequirePermission(permDLPWrite, h.updateSensitivityLabel)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/dlp/sensitivity-labels/{labelId}", Permission: permDLPWrite, Handle: h.Guard.RequirePermission(permDLPWrite, h.deleteSensitivityLabel)},
		{Method: http.MethodGet, Path: "/api/v1/admin/dlp/scans", Permission: permDLPRead, Handle: h.Guard.RequirePermission(permDLPRead, h.listScanEvents)},
		{Method: http.MethodPost, Path: "/api/v1/admin/dlp/av/probe", Permission: permDLPWrite, Handle: h.Guard.RequirePermission(permDLPWrite, h.probeAntivirus)},
		{Method: http.MethodGet, Path: "/api/v1/admin/dlp/quarantine", Permission: permDLPRead, Handle: h.Guard.RequirePermission(permDLPRead, h.listQuarantine)},
		{Method: http.MethodPost, Path: "/api/v1/admin/dlp/quarantine/{sha256}/release", Permission: permDLPWrite, Handle: h.Guard.RequirePermission(permDLPWrite, h.releaseQuarantinedBlob)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/dlp/quarantine/{sha256}", Permission: permDLPWrite, Handle: h.Guard.RequirePermission(permDLPWrite, h.purgeQuarantinedBlob)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "dlp"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

type verifyStepUpRequest struct {
	Method   string `json:"method"`
	Code     string `json:"code"`
	Scope    string `json:"scope,omitempty"`
	TargetID string `json:"targetId,omitempty"`
}

// cidrListInput accepts either a JSON string array or a delimited string.
type cidrListInput []string

func (c *cidrListInput) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*c = []string{}
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*c = policy.ParseCIDRList(s)
		return nil
	}
	var list []string
	if err := json.Unmarshal(trimmed, &list); err != nil {
		return err
	}
	out := make([]string, 0, len(list))
	for _, entry := range list {
		out = append(out, policy.ParseCIDRList(entry)...)
	}
	*c = out
	return nil
}

type ipTestRequest struct {
	ClientIP             string         `json:"clientIp"`
	IP                   string         `json:"ip"`
	Scope                string         `json:"scope"`
	NodeAllowedCIDRs     cidrListInput  `json:"nodeAllowedCidrs"`
	AllowedCIDRs         *cidrListInput `json:"allowedCidrs"`
	DeniedCIDRs          *cidrListInput `json:"deniedCidrs"`
	TrustedInternalCIDRs *cidrListInput `json:"trustedInternalCidrs"`
	DownloadAllowedCIDRs *cidrListInput `json:"downloadAllowedCidrs"`
	DownloadDeniedCIDRs  *cidrListInput `json:"downloadDeniedCidrs"`
	SyncAllowedCIDRs     *cidrListInput `json:"syncAllowedCidrs"`
	SyncDeniedCIDRs      *cidrListInput `json:"syncDeniedCidrs"`
}

type sensitivityLabelDTO struct {
	LabelID           string   `json:"labelId"`
	Key               string   `json:"key"`
	Name              string   `json:"name"`
	Description       string   `json:"description,omitempty"`
	Color             string   `json:"color"`
	Rank              int      `json:"rank"`
	Enabled           bool     `json:"enabled"`
	ForceWatermark     bool     `json:"forceWatermark"`
	ForceRasterPreview bool     `json:"forceRasterPreview"`
	ForbidPublicShare  bool     `json:"forbidPublicShare"`
	ForbidAnyShare    bool     `json:"forbidAnyShare"`
	RequireStepUp2FA  bool     `json:"requireStepUp2FA"`
	DisableDownload   bool     `json:"disableDownload"`
	AllowedCIDRs      []string `json:"allowedCidrs"`
	CreatedBy         string   `json:"createdBy,omitempty"`
	CreatedAt         string   `json:"createdAt"`
	UpdatedAt         string   `json:"updatedAt"`
}

type createLabelRequest struct {
	Key               string   `json:"key"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	Color             string   `json:"color"`
	Rank              int      `json:"rank"`
	Enabled           *bool    `json:"enabled"`
	ForceWatermark     bool     `json:"forceWatermark"`
	ForceRasterPreview bool     `json:"forceRasterPreview"`
	ForbidPublicShare  bool     `json:"forbidPublicShare"`
	ForbidAnyShare    bool     `json:"forbidAnyShare"`
	RequireStepUp2FA  bool     `json:"requireStepUp2FA"`
	DisableDownload   bool     `json:"disableDownload"`
	AllowedCIDRs      []string `json:"allowedCidrs"`
}

type updateLabelRequest struct {
	Name              *string  `json:"name"`
	Description       *string  `json:"description"`
	Color             *string  `json:"color"`
	Rank              *int     `json:"rank"`
	Enabled           *bool    `json:"enabled"`
	ForceWatermark     *bool    `json:"forceWatermark"`
	ForceRasterPreview *bool    `json:"forceRasterPreview"`
	ForbidPublicShare  *bool    `json:"forbidPublicShare"`
	ForbidAnyShare    *bool    `json:"forbidAnyShare"`
	RequireStepUp2FA  *bool    `json:"requireStepUp2FA"`
	DisableDownload   *bool    `json:"disableDownload"`
	AllowedCIDRs      []string `json:"allowedCidrs"`
}

type protectedNodeDTO struct {
	SpaceID          string   `json:"spaceId"`
	SpaceName        string   `json:"spaceName,omitempty"`
	NodeID           string   `json:"nodeId"`
	NodeName         string   `json:"nodeName,omitempty"`
	NodeKind         string   `json:"nodeKind,omitempty"`
	InheritParent    bool     `json:"inheritParent"`
	RequireStepUp2FA bool     `json:"requireStepUp2FA"`
	ApprovalRequired bool     `json:"approvalRequired"`
	AllowedCIDRs     []string `json:"allowedCidrs"`
	UpdatedBy        string   `json:"updatedBy,omitempty"`
	UpdatedAt        string   `json:"updatedAt,omitempty"`
}

func toLabelDTO(l api.SensitivityLabel) sensitivityLabelDTO {
	cidrs := l.AllowedCIDRs
	if cidrs == nil {
		cidrs = []string{}
	}
	return sensitivityLabelDTO{
		LabelID:           l.LabelID,
		Key:               l.Key,
		Name:              l.Name,
		Description:       l.Description,
		Color:             l.Color,
		Rank:              l.Rank,
		Enabled:           l.Enabled,
		ForceWatermark:     l.ForceWatermark,
		ForceRasterPreview: l.ForceRasterPreview,
		ForbidPublicShare:  l.ForbidPublicShare,
		ForbidAnyShare:    l.ForbidAnyShare,
		RequireStepUp2FA:  l.RequireStepUp2FA,
		DisableDownload:   l.DisableDownload,
		AllowedCIDRs:      cidrs,
		CreatedBy:         l.CreatedBy,
		CreatedAt:         fmtTime(l.CreatedAt),
		UpdatedAt:         fmtTime(l.UpdatedAt),
	}
}

func (h Handlers) clientIP(r *http.Request) string {
	if h.PeerExtractor != nil {
		if addr, ok := h.PeerExtractor.ClientIP(r); ok && addr.IsValid() {
			return addr.Unmap().String()
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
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

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "dlp.invalid_input")
	case errors.Is(err, api.ErrForbidden):
		h.writeErr(w, r, http.StatusForbidden, "dlp.forbidden")
	case errors.Is(err, api.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "dlp.not_found")
	case errors.Is(err, api.ErrLabelKeyTaken):
		h.writeErr(w, r, http.StatusConflict, "dlp.label_key_taken")
	case errors.Is(err, api.ErrCodeInvalid):
		h.writeErr(w, r, http.StatusUnauthorized, "dlp.code_invalid")
	case errors.Is(err, api.ErrCodeExpired):
		h.writeErr(w, r, http.StatusUnauthorized, "dlp.code_expired")
	case errors.Is(err, api.ErrTooManyAttempts):
		h.writeErr(w, r, http.StatusTooManyRequests, "dlp.too_many_attempts")
	case errors.Is(err, api.ErrRateLimited):
		h.writeErr(w, r, http.StatusTooManyRequests, "dlp.rate_limited")
	case errors.Is(err, api.ErrMailUnavailable):
		h.writeErr(w, r, http.StatusServiceUnavailable, "dlp.mail_unavailable")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "dlp.unavailable")
	}
}

func (h Handlers) getStatus(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	status, err := h.Store.GetStatus(r.Context(), p.AccountID, p.SessionID, h.clientIP(r))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	grants := make([]map[string]any, 0, len(status.ActiveGrants))
	for _, g := range status.ActiveGrants {
		grants = append(grants, map[string]any{
			"scope":     g.Scope,
			"targetId":  g.TargetID,
			"method":    g.Method,
			"expiresAt": fmtTime(g.ExpiresAt),
		})
	}
	h.Responder.OK(w, r, map[string]any{
		"clientIp":                         status.ClientIP,
		"downloadIpAllowed":                status.DownloadIPAllowed,
		"syncIpAllowed":                    status.SyncIPAllowed,
		"requireStepUpOnAclChange":         status.RequireStepUpOnACLChange,
		"requireStepUpOnSensitiveDownload": status.RequireStepUpOnSensitiveDownload,
		"stepUpTtlMinutes":                 status.StepUpTTLMinutes,
		"activeGrants":                     grants,
	})
}

func (h Handlers) sendEmailCode(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Mail, admission.VerifiedUUID(p.AccountID))
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "dlp.rate_limited", nil)
		return
	}
	defer release()
	exp, err := h.Store.SendStepUpEmailCode(r.Context(), p.AccountID, p.SessionID, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		// Audit emission is owned by the recorder; primary failure response takes precedence.
		_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditStepUpSend, Actor: audit.UUID(p.AccountID), Outcome: audit.Failed})
		h.mapErr(w, r, err)
		return
	}
	// Audit emission is owned by the recorder; verification code was already dispatched.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditStepUpSend, Actor: audit.UUID(p.AccountID), Outcome: audit.Succeeded})
	h.Responder.OK(w, r, map[string]any{
		"sent":      true,
		"expiresAt": fmtTime(exp),
	})
}

func (h Handlers) verifyStepUp(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Login, admission.VerifiedUUID(p.AccountID))
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "dlp.rate_limited", nil)
		return
	}
	defer release()
	var req verifyStepUpRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	status, err := h.Store.VerifyStepUp(r.Context(), api.VerifyStepUpInput{
		AccountID: p.AccountID,
		SessionID: p.SessionID,
		Method:    req.Method,
		Code:      req.Code,
		Scope:     req.Scope,
		TargetID:  req.TargetID,
		Now:       clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		// Audit emission is owned by the recorder; denial response takes precedence.
		_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditStepUpVerify, Actor: audit.UUID(p.AccountID), Outcome: audit.Denied})
		h.mapErr(w, r, err)
		return
	}
	// Audit emission is owned by the recorder; step-up grant was already persisted.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditStepUpVerify, Actor: audit.UUID(p.AccountID), Outcome: audit.Succeeded})
	h.Responder.OK(w, r, map[string]any{
		"verified":  status.Verified,
		"method":    status.Method,
		"expiresAt": fmtTime(status.ExpiresAt),
	})
}

func (h Handlers) testIP(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	var req ipTestRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if scope == "" {
		scope = api.IPScopeDownload
	}
	if scope != api.IPScopeDownload && scope != api.IPScopeSync {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "dlp.invalid_input")
		return
	}
	clientIP := strings.TrimSpace(req.ClientIP)
	if clientIP == "" {
		clientIP = strings.TrimSpace(req.IP)
	}
	in := api.IPTestInput{
		ClientIP:         clientIP,
		Scope:            scope,
		NodeAllowedCIDRs: []string(req.NodeAllowedCIDRs),
	}
	if req.AllowedCIDRs != nil {
		in.HasOverrideAllowed = true
		in.OverrideAllowedCIDRs = []string(*req.AllowedCIDRs)
	} else if scope == api.IPScopeDownload && req.DownloadAllowedCIDRs != nil {
		in.HasOverrideAllowed = true
		in.OverrideAllowedCIDRs = []string(*req.DownloadAllowedCIDRs)
	} else if scope == api.IPScopeSync && req.SyncAllowedCIDRs != nil {
		in.HasOverrideAllowed = true
		in.OverrideAllowedCIDRs = []string(*req.SyncAllowedCIDRs)
	}
	if req.DeniedCIDRs != nil {
		in.HasOverrideDenied = true
		in.OverrideDeniedCIDRs = []string(*req.DeniedCIDRs)
	} else if scope == api.IPScopeDownload && req.DownloadDeniedCIDRs != nil {
		in.HasOverrideDenied = true
		in.OverrideDeniedCIDRs = []string(*req.DownloadDeniedCIDRs)
	} else if scope == api.IPScopeSync && req.SyncDeniedCIDRs != nil {
		in.HasOverrideDenied = true
		in.OverrideDeniedCIDRs = []string(*req.SyncDeniedCIDRs)
	}
	if req.TrustedInternalCIDRs != nil {
		in.HasOverrideTrusted = true
		in.OverrideTrustedInternalCIDRs = []string(*req.TrustedInternalCIDRs)
	}

	res, err := h.Store.EvaluateIP(r.Context(), in)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"clientIp":    clientIP,
		"scope":       scope,
		"allowed":     res.Allowed,
		"matchedRule": res.MatchedRule,
		"matchKind":   res.MatchKind,
		"reason":      res.Reason,
	})
}

func (h Handlers) listProtectedNodes(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	q := r.URL.Query()
	spaceID := strings.TrimSpace(q.Get("spaceId"))
	filter := strings.ToLower(strings.TrimSpace(q.Get("filter")))
	if filter == "" {
		filter = "all"
	}
	switch filter {
	case "all", "step_up", "approval", "ip_restricted", "broken_inheritance":
	default:
		h.writeErr(w, r, http.StatusUnprocessableEntity, "dlp.invalid_input")
		return
	}
	page, pageSize := parsePage(r)
	if h.ACLPolicy == nil {
		h.Responder.OK(w, r, map[string]any{
			"items":    []protectedNodeDTO{},
			"total":    int64(0),
			"page":     page,
			"pageSize": pageSize,
		})
		return
	}
	policies, total, err := h.ACLPolicy.ListProtectedNodePolicies(r.Context(), ProtectedNodePolicyFilter{
		SpaceID:  spaceID,
		Filter:   filter,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}

	spaceNames := make(map[string]string, len(policies))
	items := make([]protectedNodeDTO, 0, len(policies))
	for _, pol := range policies {
		var spaceName, nodeName, nodeKind string
		if h.SpacesMeta != nil {
			if cached, ok := spaceNames[pol.SpaceID]; ok {
				spaceName = cached
			} else {
				if brief, bErr := h.SpacesMeta.GetSpaceBrief(r.Context(), pol.SpaceID); bErr == nil && brief.Exists {
					spaceName = brief.Name
				}
				spaceNames[pol.SpaceID] = spaceName
			}
			if detail, nErr := h.SpacesMeta.GetNodeDetail(r.Context(), pol.SpaceID, pol.NodeID); nErr == nil && detail.Exists {
				nodeName = detail.Name
				nodeKind = detail.Kind
			}
		}
		cidrs := pol.AllowedCIDRs
		if cidrs == nil {
			cidrs = []string{}
		}
		items = append(items, protectedNodeDTO{
			SpaceID:          pol.SpaceID,
			SpaceName:        spaceName,
			NodeID:           pol.NodeID,
			NodeName:         nodeName,
			NodeKind:         nodeKind,
			InheritParent:    pol.InheritParent,
			RequireStepUp2FA: pol.RequireStepUp2FA,
			ApprovalRequired: pol.ApprovalRequired,
			AllowedCIDRs:     cidrs,
			UpdatedBy:        pol.UpdatedBy,
			UpdatedAt:        fmtTime(pol.UpdatedAt),
		})
	}
	h.Responder.OK(w, r, map[string]any{
		"items":    items,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
	})
}

func (h Handlers) listAdminSensitivityLabels(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	labels, err := h.Store.ListSensitivityLabels(r.Context(), false)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]sensitivityLabelDTO, 0, len(labels))
	for _, l := range labels {
		out = append(out, toLabelDTO(l))
	}
	h.Responder.OK(w, r, map[string]any{
		"enabled": h.Store.SensitivityLabelsEnabled(r.Context()),
		"items":   out,
	})
}

func (h Handlers) listPublicSensitivityLabels(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	enabled := h.Store.SensitivityLabelsEnabled(r.Context())
	if !enabled {
		h.Responder.OK(w, r, map[string]any{
			"enabled": false,
			"items":   []sensitivityLabelDTO{},
		})
		return
	}
	labels, err := h.Store.ListSensitivityLabels(r.Context(), true)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]sensitivityLabelDTO, 0, len(labels))
	for _, l := range labels {
		out = append(out, toLabelDTO(l))
	}
	h.Responder.OK(w, r, map[string]any{
		"enabled": true,
		"items":   out,
	})
}

func (h Handlers) createSensitivityLabel(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	var req createLabelRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	created, err := h.Store.CreateSensitivityLabel(r.Context(), api.CreateSensitivityLabelInput{
		Key:               req.Key,
		Name:              req.Name,
		Description:       req.Description,
		Color:             req.Color,
		Rank:              req.Rank,
		Enabled:           req.Enabled,
		ForceWatermark:     req.ForceWatermark,
		ForceRasterPreview: req.ForceRasterPreview,
		ForbidPublicShare:  req.ForbidPublicShare,
		ForbidAnyShare:    req.ForbidAnyShare,
		RequireStepUp2FA:  req.RequireStepUp2FA,
		DisableDownload:   req.DisableDownload,
		AllowedCIDRs:      req.AllowedCIDRs,
		ActorAccountID:    p.AccountID,
		Now:               clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	// Audit emission is owned by the recorder; label creation was already persisted.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditLabelCreate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("sensitivity_label", created.LabelID),
		Outcome: audit.Succeeded,
	})
	h.Responder.Created(w, r, toLabelDTO(created))
}

func (h Handlers) updateSensitivityLabel(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	labelID := strings.TrimSpace(r.PathValue("labelId"))
	var req updateLabelRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	updated, err := h.Store.UpdateSensitivityLabel(r.Context(), api.UpdateSensitivityLabelInput{
		LabelID:           labelID,
		Name:              req.Name,
		Description:       req.Description,
		Color:             req.Color,
		Rank:              req.Rank,
		Enabled:           req.Enabled,
		ForceWatermark:     req.ForceWatermark,
		ForceRasterPreview: req.ForceRasterPreview,
		ForbidPublicShare:  req.ForbidPublicShare,
		ForbidAnyShare:    req.ForbidAnyShare,
		RequireStepUp2FA:  req.RequireStepUp2FA,
		DisableDownload:   req.DisableDownload,
		AllowedCIDRs:      req.AllowedCIDRs,
		HasAllowedCIDRs:   req.AllowedCIDRs != nil,
		Now:               clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	// Audit emission is owned by the recorder; label update was already persisted.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditLabelUpdate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("sensitivity_label", updated.LabelID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, toLabelDTO(updated))
}

func (h Handlers) deleteSensitivityLabel(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	labelID := strings.TrimSpace(r.PathValue("labelId"))
	if err := h.Store.DeleteSensitivityLabel(r.Context(), labelID); err != nil {
		h.mapErr(w, r, err)
		return
	}
	// Audit emission is owned by the recorder; label deletion was already persisted.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditLabelDelete,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("sensitivity_label", labelID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}
