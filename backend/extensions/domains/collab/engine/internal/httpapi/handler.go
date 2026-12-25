package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/api"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/internal/locales"
)

var (
	auditCollabMilestone = audit.Define("collab.milestone.archive")
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type Handlers struct {
	Engine    api.Engine
	PermCheck PlatformPermCheck
	Guard     Guard
	Responder transport.Responder
	Audit     audit.Recorder
	Admission admission.Policy
	Clock     clock.Source
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/session", Handle: h.Guard.RequireActiveSession(h.createSession)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/archive", Handle: h.Guard.RequireActiveSession(h.archiveMilestone)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/presence", Handle: h.Guard.RequireSession(h.listPresence)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/ws", Streaming: true, Handle: http.HandlerFunc(h.serveWS)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "collab"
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
	var scopes []string
	var allowedSpaces map[string]struct{}
	if p.IsScopedToken() {
		for _, tok := range strings.FieldsFunc(p.ScopeList, func(r rune) bool { return r == ',' || r == ' ' }) {
			if tok != "" {
				scopes = append(scopes, tok)
			}
		}
		if ids := p.AllowedSpaceIDs(); len(ids) > 0 && !slices.Contains(ids, "*") {
			allowedSpaces = make(map[string]struct{}, len(ids))
			for _, id := range ids {
				if trimmed := strings.TrimSpace(id); trimmed != "" {
					allowedSpaces[trimmed] = struct{}{}
				}
			}
		}
	}
	return api.Actor{
		AccountID:    p.AccountID,
		SuperAdmin:   super,
		Scopes:       scopes,
		AllowedSpace: allowedSpaces,
	}
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "collab.invalid_input")
	case errors.Is(err, api.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "collab.not_found")
	case errors.Is(err, api.ErrForbidden):
		h.writeErr(w, r, http.StatusForbidden, "collab.forbidden")
	case errors.Is(err, api.ErrLockConflict):
		h.writeErr(w, r, http.StatusConflict, "collab.lock_conflict")
	case errors.Is(err, api.ErrRetentionBlocked):
		h.writeErr(w, r, http.StatusForbidden, "collab.retention_blocked")
	case errors.Is(err, api.ErrDisabled):
		h.writeErr(w, r, http.StatusForbidden, "collab.disabled")
	case errors.Is(err, api.ErrRoomFull):
		h.writeErr(w, r, http.StatusTooManyRequests, "collab.room_full")
	case errors.Is(err, api.ErrInvalidTicket):
		h.writeErr(w, r, http.StatusUnauthorized, "collab.invalid_ticket")
	case errors.Is(err, api.ErrApprovalRequired):
		h.writeErr(w, r, http.StatusConflict, "collab.approval_required")
	case errors.Is(err, api.ErrVersionConflict):
		h.writeErr(w, r, http.StatusConflict, "collab.version_conflict")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "collab.unavailable")
	}
}

type createSessionRequest struct {
	Modality string `json:"modality,omitempty"`
	// Mode is accepted as a compatibility alias when Modality is omitted.
	Mode string `json:"mode,omitempty"`
}

type archiveMilestoneRequest struct {
	ChangeNote string `json:"changeNote,omitempty"`
}

func (h Handlers) createSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Signing, admission.VerifiedUUID(p.AccountID))
	if !allowed {
		w.Header().Set("Cache-Control", "no-store")
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "collab.rate_limited", nil)
		return
	}
	defer release()

	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	var req createSessionRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	requestedModality := strings.TrimSpace(req.Modality)
	if requestedModality == "" {
		requestedModality = strings.TrimSpace(req.Mode)
	}
	sess, err := h.Engine.CreateSession(r.Context(), spaceID, nodeID, requestedModality, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, map[string]any{
		"spaceId":           sess.SpaceID,
		"nodeId":            sess.NodeID,
		"modality":          sess.Modality,
		"docField":          sess.DocField,
		"ticket":            sess.Ticket,
		"expiresAt":         fmtTime(sess.ExpiresAt),
		"participants":      sess.Participants,
		"readOnly":          sess.ReadOnly,
		"offlineCacheAllow": sess.OfflineCacheAllow,
		"baseVersionNo":     sess.BaseVersionNo,
		"wsPath":            "/api/v1/spaces/" + sess.SpaceID + "/nodes/" + sess.NodeID + "/collab/ws?ticket=" + sess.Ticket,
	})
}

func (h Handlers) archiveMilestone(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	var req archiveMilestoneRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	res, err := h.Engine.ArchiveMilestone(r.Context(), spaceID, nodeID, req.ChangeNote, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	// Audit trail recording is best-effort after the version commit already succeeded.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditCollabMilestone,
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
		"modality":   res.Modality,
	})
}

func (h Handlers) listPresence(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	items, err := h.Engine.ListRoomPresence(r.Context(), spaceID, nodeID, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{"participants": items})
}

func normalizeOrigin(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	if trimmed == "*" {
		return "*", true
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	return scheme + "://" + strings.ToLower(u.Host), true
}

func (h Handlers) validateOrigin(r *http.Request) bool {
	rawOrigin := strings.TrimSpace(r.Header.Get("Origin"))
	if rawOrigin == "" {
		return true
	}
	normOrigin, ok := normalizeOrigin(rawOrigin)
	if !ok || normOrigin == "*" {
		return false
	}
	if allowed := h.Engine.AllowedOrigins(r.Context()); len(allowed) > 0 {
		for _, a := range allowed {
			if a == "*" || a == normOrigin {
				return true
			}
		}
		return false
	}
	if originURL, err := url.Parse(normOrigin); err == nil && strings.EqualFold(originURL.Host, r.Host) {
		return true
	}
	if h.Admission != nil {
		return admission.AllowOrigin(r.Context(), h.Admission, admission.Interaction)
	}
	return false
}

func (h Handlers) serveWS(w http.ResponseWriter, r *http.Request) {
	if !h.validateOrigin(r) {
		if h.Responder != nil {
			h.writeErr(w, r, http.StatusForbidden, "collab.origin_denied")
		} else {
			http.Error(w, "origin not allowed", http.StatusForbidden)
		}
		return
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))

	peer, joinErr := h.Engine.JoinRoom(r.Context(), spaceID, nodeID, ticket)
	switch {
	case errors.Is(joinErr, api.ErrInvalidTicket):
		if h.Responder != nil {
			h.writeErr(w, r, http.StatusUnauthorized, "collab.invalid_ticket")
		} else {
			http.Error(w, "invalid or expired ticket", http.StatusUnauthorized)
		}
		return
	case errors.Is(joinErr, api.ErrForbidden):
		if h.Responder != nil {
			h.writeErr(w, r, http.StatusForbidden, "collab.forbidden")
		} else {
			http.Error(w, "permission denied", http.StatusForbidden)
		}
		return
	case errors.Is(joinErr, api.ErrDisabled):
		if h.Responder != nil {
			h.writeErr(w, r, http.StatusForbidden, "collab.disabled")
		} else {
			http.Error(w, "collaboration disabled", http.StatusForbidden)
		}
		return
	case joinErr != nil && !errors.Is(joinErr, api.ErrRoomFull):
		if h.Responder != nil {
			h.writeErr(w, r, http.StatusServiceUnavailable, "collab.unavailable")
		} else {
			http.Error(w, "collaboration unavailable", http.StatusServiceUnavailable)
		}
		return
	}

	// Origin validation already enforced above; accept WebSocket upgrade.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		if peer != nil {
			peer.Leave()
		}
		return
	}
	if joinErr != nil {
		// Peer was never admitted; closing the rejected WebSocket connection is terminal.
		_ = conn.Close(websocket.StatusTryAgainLater, "room full")
		return
	}
	defer func() {
		// Connection teardown on handler exit; peer.Leave() already releases room membership.
		_ = conn.Close(websocket.StatusNormalClosure, "session closed")
	}()
	defer peer.Leave()

	limit := h.Engine.MaxFrameBytes(r.Context())
	if limit <= 0 {
		limit = 2 << 20
	}
	conn.SetReadLimit(limit)

	type initialSyncSnapshotPeer interface {
		InitialSyncSnapshot() ([][]byte, bool, int64, error)
	}
	var (
		initFrames [][]byte
		canWrite   bool
		syncEpoch  int64
	)
	if snapPeer, ok := peer.(initialSyncSnapshotPeer); ok {
		initFrames, canWrite, syncEpoch, err = snapPeer.InitialSyncSnapshot()
	} else {
		initFrames, err = peer.InitialSyncFrames()
		if err == nil {
			canWrite = peer.CanWrite()
			syncEpoch = peer.ACLEpoch()
		}
	}
	if err != nil {
		if errors.Is(err, api.ErrForbidden) {
			// Peer access was already revoked; closing the socket immediately prevents state leakage.
			_ = conn.Close(websocket.StatusCode(4403), "access revoked")
			return
		}
		// Initial sync failed before entering read loop; closing the socket terminates the session cleanly.
		_ = conn.Close(websocket.StatusInternalError, "initial sync failed")
		return
	}
	for _, f := range initFrames {
		if err := writeBinary(r.Context(), conn, f); err != nil {
			return
		}
	}
	ro := !canWrite
	if err := writeControl(r.Context(), conn, &api.ControlMessage{
		Type:     "synced",
		ReadOnly: &ro,
		ACLEpoch: syncEpoch,
		Modality: peer.Modality(),
	}); err != nil {
		return
	}

	hbSec := h.Engine.HeartbeatSeconds(r.Context())
	if hbSec <= 0 {
		hbSec = 25
	}
	ctx, cancel := context.WithCancel(r.Context())
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		defer cancel()
		ticker := time.NewTicker(time.Duration(hbSec) * time.Second)
		defer ticker.Stop()
		frames := peer.Frames()
		for {
			select {
			case <-ctx.Done():
				return
			case wf, ok := <-frames:
				if !ok {
					return
				}
				if wf.Close > 0 {
					// Peer was evicted or server is draining; closing the socket terminates the write loop.
					_ = conn.Close(websocket.StatusCode(wf.Close), wf.Reason)
					return
				}
				if wf.Control != nil {
					if writeControl(ctx, conn, wf.Control) != nil {
						return
					}
				}
				if len(wf.Binary) > 0 {
					if writeBinary(ctx, conn, wf.Binary) != nil {
						return
					}
				}
			case <-ticker.C:
				pCtx, pCancel := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Ping(pCtx)
				pCancel()
				if err != nil {
					return
				}
			}
		}
	}()
	defer func() {
		cancel()
		<-writerDone
	}()

	for {
		msgType, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		switch msgType {
		case websocket.MessageBinary:
			peer.HandleBinary(ctx, data)
		case websocket.MessageText:
			// Client plaintext snapshot frames are deliberately rejected; only read-safe spotlight
			// viewport presence signals are accepted over text control frames.
			var ctrl struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(data, &ctrl) == nil && ctrl.Type == "spotlight" {
				peer.HandleSpotlight(ctx, data)
			}
		}
	}
}

func writeBinary(ctx context.Context, conn *websocket.Conn, payload []byte) error {
	wCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return conn.Write(wCtx, websocket.MessageBinary, payload)
}

func writeControl(ctx context.Context, conn *websocket.Conn, ctrl *api.ControlMessage) error {
	b, err := json.Marshal(ctrl)
	if err != nil {
		return err
	}
	wCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return conn.Write(wCtx, websocket.MessageText, b)
}
