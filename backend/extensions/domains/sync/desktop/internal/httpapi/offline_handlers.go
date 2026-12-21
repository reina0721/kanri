package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/config"
	"golang.org/x/text/unicode/norm"
)

func normalizeSyncPath(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	s = strings.TrimPrefix(s, "/")
	if s == "" {
		return ""
	}
	return norm.NFC.String(s)
}

func filterManifestSubtree(items []api.SyncManifestItem, rootNodeID, prefix string) []api.SyncManifestItem {
	targetPrefix := strings.TrimSuffix(prefix, "/")
	if rootNodeID != "" && targetPrefix == "" {
		for _, it := range items {
			if it.NodeID == rootNodeID {
				targetPrefix = strings.TrimSuffix(normalizeSyncPath(it.Path), "/")
				break
			}
		}
	}
	if targetPrefix == "" {
		return items
	}
	out := make([]api.SyncManifestItem, 0, len(items))
	for _, it := range items {
		p := normalizeSyncPath(it.Path)
		if p == targetPrefix || strings.HasPrefix(p, targetPrefix+"/") {
			out = append(out, it)
		}
	}
	return out
}

func filterAndNormalizeOps(in []api.SyncPushOp, ignoredPatterns []string) []api.SyncPushOp {
	out := make([]api.SyncPushOp, 0, len(in))
	for _, op := range in {
		op.Path = normalizeSyncPath(op.Path)
		op.OldPath = normalizeSyncPath(op.OldPath)
		if cfgpkg.MatchesIgnored(op.Path, ignoredPatterns) {
			continue
		}
		out = append(out, op)
	}
	return out
}

type offlineSessionDTO struct {
	SessionID      string   `json:"sessionId"`
	ClientID       string   `json:"clientId,omitempty"`
	SpaceID        string   `json:"spaceId"`
	NodeIDs        []string `json:"nodeIds"`
	ACLEpoch       int64    `json:"aclEpoch"`
	KeyFingerprint string   `json:"keyFingerprint,omitempty"`
	CreatedAt      int64    `json:"createdAt"`
	LastHeartbeat  int64    `json:"lastHeartbeat"`
	ExpiresAt      int64    `json:"expiresAt"`
}

func toOfflineDTO(s api.OfflineSession) offlineSessionDTO {
	return offlineSessionDTO{
		SessionID:      s.SessionID,
		ClientID:       s.ClientID,
		SpaceID:        s.SpaceID,
		NodeIDs:        s.NodeIDs,
		ACLEpoch:       s.ACLEpoch,
		KeyFingerprint: s.KeyFingerprint,
		CreatedAt:      s.CreatedAt,
		LastHeartbeat:  s.LastHeartbeat,
		ExpiresAt:      s.ExpiresAt,
	}
}

type createOfflineSessionReq struct {
	ClientID       string   `json:"clientId,omitempty"`
	SpaceID        string   `json:"spaceId"`
	NodeIDs        []string `json:"nodeIds,omitempty"`
	KeyFingerprint string   `json:"keyFingerprint,omitempty"`
}

type offlineNodeDetail = struct {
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

type offlineNodeDetailReader interface {
	GetNodeDetail(ctx context.Context, spaceID, nodeID string) (offlineNodeDetail, error)
}

type offlineNodeSensitivityReader interface {
	GetNodeSensitivityLabelIDs(ctx context.Context, spaceID, nodeID string) ([]string, error)
}

type offlineACLNodeTarget = struct {
	NodeID      string
	AncestorIDs []string
}

type offlineBatchACLEvaluator interface {
	EvaluateBatch(ctx context.Context, spaceID, accountID string, superAdmin bool, targets []offlineACLNodeTarget) (map[string]ACLDecision, error)
}

type offlineSensitivityPolicy = struct {
	LabelID           string
	Key               string
	Name              string
	Color             string
	Rank              int
	ForceWatermark    bool
	ForbidPublicShare bool
	ForbidAnyShare    bool
	RequireStepUp2FA  bool
	DisableDownload   bool
	AllowedCidrs      []string
}

type offlineSensitivityResolver interface {
	ResolveEffectivePolicy(ctx context.Context, labelIDs []string) (offlineSensitivityPolicy, error)
}

func dedupeOfflineNodeIDs(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, id := range raw {
		if trimmed := strings.TrimSpace(id); trimmed != "" && !slices.Contains(out, trimmed) {
			out = append(out, trimmed)
		}
	}
	return out
}

func (h Handlers) createOfflineSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !p.HasScope("sync:pull") {
		h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
		return
	}
	if !h.enforceSyncIP(w, r) {
		return
	}
	cfg := cfgpkg.Load(r.Context(), h.RuntimeCfg)
	if !cfg.AllowMobileOfflineCache {
		h.writeErr(w, r, http.StatusForbidden, "desktop.offline_disabled", nil)
		return
	}
	var req createOfflineSessionReq
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	spaceID := strings.TrimSpace(req.SpaceID)
	if spaceID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
		return
	}
	nodeIDs := dedupeOfflineNodeIDs(req.NodeIDs)
	superAdmin := h.isSuperAdmin(r.Context(), p)
	var aclEpoch int64
	if len(nodeIDs) > 0 {
		detailReader, hasDetail := h.SpaceLookup.(offlineNodeDetailReader)
		if !hasDetail || detailReader == nil {
			h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
			return
		}
		targets := make([]offlineACLNodeTarget, 0, len(nodeIDs))
		for _, nid := range nodeIDs {
			detail, err := detailReader.GetNodeDetail(r.Context(), spaceID, nid)
			if err != nil || !detail.Exists {
				h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
				return
			}
			targets = append(targets, offlineACLNodeTarget{
				NodeID:      detail.NodeID,
				AncestorIDs: detail.AncestorIDs,
			})
		}
		if h.ACL != nil {
			if !superAdmin {
				if batchACL, ok := h.ACL.(offlineBatchACLEvaluator); ok {
					decisions, err := batchACL.EvaluateBatch(r.Context(), spaceID, p.AccountID, false, targets)
					if err != nil {
						h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
						return
					}
					for _, t := range targets {
						if !slices.Contains(decisions[t.NodeID].Capabilities, "download") {
							h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
							return
						}
					}
				} else {
					for _, t := range targets {
						dec, err := h.ACL.Evaluate(r.Context(), ACLEvaluateInput{
							SpaceID:     spaceID,
							NodeID:      t.NodeID,
							AncestorIDs: t.AncestorIDs,
							AccountID:   p.AccountID,
							SuperAdmin:  false,
						})
						if err != nil || !slices.Contains(dec.Capabilities, "download") {
							h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
							return
						}
					}
				}
			}
			if ep, err := h.ACL.SpaceACLEpoch(r.Context(), spaceID); err == nil {
				aclEpoch = ep
			}
		}
		if sensReader, hasLabels := h.SpaceLookup.(offlineNodeSensitivityReader); hasLabels && sensReader != nil {
			if sensRes, hasResolver := h.DLP.(offlineSensitivityResolver); hasResolver && sensRes != nil {
				for _, nid := range nodeIDs {
					labelIDs, lErr := sensReader.GetNodeSensitivityLabelIDs(r.Context(), spaceID, nid)
					if lErr != nil {
						h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
						return
					}
					if len(labelIDs) == 0 {
						continue
					}
					pol, pErr := sensRes.ResolveEffectivePolicy(r.Context(), labelIDs)
					if pErr != nil || pol.DisableDownload {
						h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
						return
					}
				}
			}
		}
	} else if h.ACL != nil {
		if !superAdmin {
			dec, err := h.ACL.Evaluate(r.Context(), ACLEvaluateInput{
				SpaceID:    spaceID,
				AccountID:  p.AccountID,
				SuperAdmin: false,
			})
			if err != nil || !slices.Contains(dec.Capabilities, "download") {
				h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
				return
			}
		}
		if ep, err := h.ACL.SpaceACLEpoch(r.Context(), spaceID); err == nil {
			aclEpoch = ep
		}
	}
	clientID := strings.TrimSpace(req.ClientID)
	if clientID == "" {
		clientID = strings.TrimSpace(r.Header.Get("X-Kanri-Client-ID"))
	}
	sess, err := h.Store.CreateOfflineSession(r.Context(), api.CreateOfflineSessionInput{
		ClientID:       clientID,
		AccountID:      p.AccountID,
		SpaceID:        spaceID,
		NodeIDs:        nodeIDs,
		ACLEpoch:       aclEpoch,
		KeyFingerprint: req.KeyFingerprint,
		MaxSessions:    cfg.MaxOfflineSessionsPerUser,
		TTLDays:        cfg.OfflineSessionTTLDays,
		Now:            h.nowMs(),
	})
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toOfflineDTO(sess))
}

func (h Handlers) listOfflineSessions(w http.ResponseWriter, r *http.Request, p access.Principal) {
	items, err := h.Store.ListOfflineSessions(r.Context(), p.AccountID)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	dtos := make([]offlineSessionDTO, len(items))
	for i, it := range items {
		dtos[i] = toOfflineDTO(it)
	}
	h.Responder.OK(w, r, map[string]any{"sessions": dtos})
}

func (h Handlers) heartbeatOfflineSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
	sessionID := strings.TrimSpace(r.PathValue("sessionId"))
	if sessionID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
		return
	}
	sess, err := h.Store.GetOfflineSession(r.Context(), sessionID, p.AccountID)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	var currentEpoch int64 = sess.ACLEpoch
	if h.ACL != nil {
		if ep, eErr := h.ACL.SpaceACLEpoch(r.Context(), sess.SpaceID); eErr == nil {
			currentEpoch = ep
		}
	}
	res, err := h.Store.HeartbeatOfflineSession(r.Context(), sessionID, p.AccountID, currentEpoch, h.nowMs())
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"sessionId":       res.SessionID,
		"active":          res.Active,
		"wipeRequired":    res.WipeRequired,
		"reason":          res.Reason,
		"currentAclEpoch": res.CurrentACLEpoch,
		"expiresAt":       res.ExpiresAt,
	})
}

func (h Handlers) deleteOfflineSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
	sessionID := strings.TrimSpace(r.PathValue("sessionId"))
	if sessionID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
		return
	}
	if err := h.Store.DeleteOfflineSession(r.Context(), sessionID, p.AccountID); err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) adminRemoteWipeClient(w http.ResponseWriter, r *http.Request, p access.Principal) {
	clientID := strings.TrimSpace(r.PathValue("clientId"))
	if clientID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
		return
	}
	var ownerAccountID string
	if checker, ok := h.Store.(api.ClientStatusChecker); ok {
		if st, err := checker.InspectClientStatus(r.Context(), clientID); err == nil {
			ownerAccountID = st.AccountID
		}
	}
	if err := h.Store.RequestRemoteWipe(r.Context(), clientID, p.AccountID, true, h.nowMs()); err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditClientWipe,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("sync_client", clientID),
		Outcome: audit.Succeeded,
	})
	h.notifyClientRevoked(r.Context(), ownerAccountID, clientID, true)
	h.Responder.OK(w, r, map[string]any{"remoteWipePending": true, "clientId": clientID})
}
