package httpapi

import (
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
	superAdmin := h.isSuperAdmin(r.Context(), p)
	var aclEpoch int64
	if h.ACL != nil {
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
		NodeIDs:        req.NodeIDs,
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
