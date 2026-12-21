// Package httpapi implements desktop folder synchronization HTTP endpoints.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/locales"
)

var (
	auditClientRegister = audit.Define("sync.client.register")
	auditClientRevoke   = audit.Define("sync.client.revoke")
	auditClientWipe     = audit.Define("sync.client.remote_wipe")
	auditSyncCommit     = audit.Define("sync.batch.commit")
	auditSyncRollback   = audit.Define("sync.batch.rollback")
)

type DLPCheckIPResult = struct {
	Allowed bool
	Reason  string
}

type DLPEvaluator interface {
	CheckSyncIP(ctx context.Context, clientIP string) DLPCheckIPResult
}

type ACLDecision = struct {
	Capabilities []string
	TraverseOnly bool
}

type ACLEvaluateInput = struct {
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	AccountID   string
	SuperAdmin  bool
}

type ACLEvaluator interface {
	Evaluate(ctx context.Context, in ACLEvaluateInput) (ACLDecision, error)
	SpaceACLEpoch(ctx context.Context, spaceID string) (int64, error)
}

type Guard interface {
	Optional(func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type Handlers struct {
	Store         api.Store
	Engine        api.SyncEngine
	Blobs         api.BlobUploader
	PATIssuer     api.PATIssuer
	ProfileCards  api.ProfileCards
	SpaceLookup   api.SpaceLookup
	Realtime      realtime.Publisher
	Guard         Guard
	Responder     transport.Responder
	PermCheck     PlatformPermCheck
	Audit         audit.Recorder
	Admission     admission.Policy
	Clock         clock.Source
	Random        io.Reader
	DLP           DLPEvaluator
	ACL           ACLEvaluator
	PeerExtractor geoip.PeerExtractor
	RuntimeCfg    runtimecfg.Reader
	SafeHTTP      HTTPDoer
	Releases      *ReleaseResolver
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodPost, Path: "/api/v1/sync/auth/sessions", Handle: http.HandlerFunc(h.createAuthSession)},
		{Method: http.MethodGet, Path: "/api/v1/sync/auth/sessions/{sessionId}", Handle: h.Guard.RequireSession(h.getAuthSession)},
		{Method: http.MethodPost, Path: "/api/v1/sync/auth/sessions/{sessionId}/approve", Handle: h.Guard.RequireActiveSession(h.approveAuthSession)},
		{Method: http.MethodPost, Path: "/api/v1/sync/auth/sessions/{sessionId}/deny", Handle: h.Guard.RequireActiveSession(h.denyAuthSession)},
		{Method: http.MethodPost, Path: "/api/v1/sync/auth/exchange", Handle: http.HandlerFunc(h.exchangeAuthSession)},
		{Method: http.MethodPost, Path: "/api/v1/sync/clients/register", Handle: h.Guard.RequireActiveSession(h.registerClient)},
		{Method: http.MethodGet, Path: "/api/v1/sync/clients", Handle: h.Guard.RequireSession(h.listMyClients)},
		{Method: http.MethodDelete, Path: "/api/v1/sync/clients/{clientId}", Handle: h.Guard.RequireActiveSession(h.revokeMyClient)},
		{Method: http.MethodPut, Path: "/api/v1/sync/clients/{clientId}/cursor", Handle: h.Guard.RequireActiveSession(h.updateCursor)},
		{Method: http.MethodGet, Path: "/api/v1/admin/sync/clients", Permission: "admin.sync.clients.read", Handle: h.Guard.RequirePermission("admin.sync.clients.read", h.adminListClients)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/sync/clients/{clientId}", Permission: "admin.sync.clients.write", Handle: h.Guard.RequirePermission("admin.sync.clients.write", h.adminRevokeClient)},
		{Method: http.MethodPost, Path: "/api/v1/admin/sync/clients/{clientId}/remote-wipe", Permission: "admin.sync.clients.write", Handle: h.Guard.RequirePermission("admin.sync.clients.write", h.adminRemoteWipeClient)},
		{Method: http.MethodGet, Path: "/api/v1/sync/desktop/update-feed", Handle: http.HandlerFunc(h.getDesktopUpdateFeed)},
		{Method: http.MethodGet, Path: "/api/v1/sync/desktop/releases/{version}/download/{asset}", Streaming: true, Handle: http.HandlerFunc(h.proxyDesktopReleaseDownload)},
		{Method: http.MethodGet, Path: "/api/v1/admin/sync/desktop/releases", Permission: "admin.sync.clients.read", Handle: h.Guard.RequirePermission("admin.sync.clients.read", h.adminListDesktopReleases)},
		{Method: http.MethodPost, Path: "/api/v1/admin/sync/desktop/releases/refresh", Permission: "admin.sync.clients.write", Handle: h.Guard.RequirePermission("admin.sync.clients.write", h.adminRefreshDesktopReleases)},
		{Method: http.MethodPost, Path: "/api/v1/sync/offline-sessions", Handle: h.Guard.RequireActiveSession(h.createOfflineSession)},
		{Method: http.MethodGet, Path: "/api/v1/sync/offline-sessions", Handle: h.Guard.RequireSession(h.listOfflineSessions)},
		{Method: http.MethodPost, Path: "/api/v1/sync/offline-sessions/{sessionId}/heartbeat", Handle: h.Guard.RequireActiveSession(h.heartbeatOfflineSession)},
		{Method: http.MethodDelete, Path: "/api/v1/sync/offline-sessions/{sessionId}", Handle: h.Guard.RequireActiveSession(h.deleteOfflineSession)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/sync/manifest", Handle: h.Guard.RequireSession(h.getManifest)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/sync/changes", Handle: h.Guard.RequireSession(h.getChanges)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/sync/plan", Handle: h.Guard.RequireActiveSession(h.planPush)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/sync/commit", Handle: h.Guard.RequireActiveSession(h.commitPush)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/sync/batches", Handle: h.Guard.RequireSession(h.listBatches)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/sync/batches/{batchId}/rollback", Handle: h.Guard.RequireActiveSession(h.rollbackBatch)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "sync"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h Handlers) nowMs() int64 {
	return clock.Now(h.Clock).UnixMilli()
}

func (h Handlers) isSuperAdmin(ctx context.Context, p access.Principal) bool {
	if h.PermCheck == nil || p.AccountID == "" || p.IsScopedToken() {
		return false
	}
	ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.spaces.override-acl")
	return err == nil && ok
}

func (h Handlers) admitWrite(w http.ResponseWriter, r *http.Request, accountID string) (func(), bool) {
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Interaction, admission.VerifiedUUID(accountID))
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "desktop.rate_limited", nil)
		return nil, false
	}
	return release, true
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string, params map[string]any, fieldErrs ...transport.FieldError) {
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, params, fieldErrs...)
}

func (h Handlers) mapStoreErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "desktop.not_found", nil)
	case errors.Is(err, api.ErrForbidden):
		h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
	case errors.Is(err, api.ErrClientRevoked):
		h.writeClientRevokedErr(w, r, strings.TrimSpace(r.Header.Get("X-Kanri-Client-ID")))
	case errors.Is(err, api.ErrPlanExpired):
		h.writeErr(w, r, http.StatusGone, "desktop.plan_expired", nil)
	case errors.Is(err, api.ErrAlreadyRolled):
		h.writeErr(w, r, http.StatusConflict, "desktop.already_rolled_back", nil)
	case errors.Is(err, api.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
	case errors.Is(err, api.ErrIPDenied):
		h.writeErr(w, r, http.StatusForbidden, "desktop.ip_denied", nil)
	case errors.Is(err, api.ErrOfflineDisabled):
		h.writeErr(w, r, http.StatusForbidden, "desktop.offline_disabled", nil)
	case errors.Is(err, api.ErrLimitReached):
		h.writeErr(w, r, http.StatusConflict, "desktop.limit_reached", nil)
	case errors.Is(err, api.ErrClientRequired):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.client_required", nil)
	case errors.Is(err, api.ErrSyncDisabled):
		h.writeErr(w, r, http.StatusForbidden, "desktop.sync_disabled", nil)
	case errors.Is(err, api.ErrAuthDisabled):
		h.writeErr(w, r, http.StatusForbidden, "desktop.auth_disabled", nil)
	case errors.Is(err, api.ErrAuthSessionExpired):
		h.writeErr(w, r, http.StatusGone, "desktop.auth_session_expired", nil)
	case errors.Is(err, api.ErrAuthCodeInvalid):
		h.writeErr(w, r, http.StatusUnauthorized, "desktop.auth_code_invalid", nil)
	default:
		h.mapEngineErr(w, r, err, nil)
	}
}

func (h Handlers) writeClientRevokedErr(w http.ResponseWriter, r *http.Request, clientID string) {
	cfg := cfgpkg.Load(r.Context(), h.RuntimeCfg)
	remoteWipe := false
	if clientID != "" {
		if checker, ok := h.Store.(api.ClientStatusChecker); ok {
			if st, err := checker.InspectClientStatus(r.Context(), clientID); err == nil {
				remoteWipe = st.RemoteWipePending
			}
		}
	}
	h.writeErr(w, r, http.StatusUnauthorized, "desktop.client_revoked", map[string]any{
		"remoteWipe": remoteWipe,
		"wipePolicy": cfg.RemoteWipePolicy,
	})
}

func (h Handlers) notifyClientRevoked(ctx context.Context, accountID, clientID string, remoteWipe bool) {
	if h.Realtime == nil || strings.TrimSpace(accountID) == "" || strings.TrimSpace(clientID) == "" {
		return
	}
	cfg := cfgpkg.Load(ctx, h.RuntimeCfg)
	payload, err := json.Marshal(map[string]any{
		"clientId":   clientID,
		"remoteWipe": remoteWipe,
		"wipePolicy": cfg.RemoteWipePolicy,
		"revokedAt":  h.nowMs(),
	})
	if err != nil {
		return
	}
	_ = realtime.PublishUser(ctx, h.Realtime, accountID, "sync.client_revoked", payload)
}

func (h Handlers) enforceDesktopSyncEnabled(w http.ResponseWriter, r *http.Request) (cfgpkg.Settings, bool) {
	cfg := cfgpkg.Load(r.Context(), h.RuntimeCfg)
	if !cfg.DesktopSyncEnabled {
		h.writeErr(w, r, http.StatusForbidden, "desktop.sync_disabled", nil)
		return cfg, false
	}
	return cfg, true
}

func normalizeSemverTag(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "v") {
		s = "v" + s
	}
	return s
}

// isVersionBelow reports whether current < minRequired using canonical SemVer (including prereleases).
func isVersionBelow(current, minRequired string) bool {
	minTag := normalizeSemverTag(minRequired)
	if minTag == "" || !semver.IsValid(minTag) {
		return false
	}
	curTag := normalizeSemverTag(current)
	if curTag == "" || !semver.IsValid(curTag) {
		return true
	}
	return semver.Compare(curTag, minTag) < 0
}

func (h Handlers) enforceMinAppVersion(w http.ResponseWriter, r *http.Request, cfg cfgpkg.Settings, candidate string) bool {
	minVer := strings.TrimSpace(cfg.DesktopMinAppVersion)
	if minVer == "" {
		return true
	}
	curVer := strings.TrimSpace(candidate)
	if curVer == "" {
		curVer = strings.TrimSpace(r.Header.Get("X-Kanri-App-Version"))
	}
	if !isVersionBelow(curVer, minVer) {
		return true
	}
	params := map[string]any{
		"minVersion":     minVer,
		"currentVersion": curVer,
	}
	if cfg.DesktopDownloadURL != "" {
		params["downloadUrl"] = cfg.DesktopDownloadURL
	}
	h.writeErr(w, r, http.StatusUpgradeRequired, "desktop.client_outdated", params)
	return false
}

func (h Handlers) mapEngineErr(w http.ResponseWriter, r *http.Request, err error, params map[string]any) {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "not found"):
		h.writeErr(w, r, http.StatusNotFound, "desktop.not_found", params)
	case strings.Contains(msg, "permission denied") || strings.Contains(msg, "forbidden"):
		h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", params)
	case strings.Contains(msg, "content blob does not exist"):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.blob_missing", params)
	case strings.Contains(msg, "conflict"):
		h.writeErr(w, r, http.StatusConflict, "desktop.conflict", params)
	case strings.Contains(msg, "invalid"):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", params)
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "desktop.unavailable", nil)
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

func (h Handlers) enforceSyncIP(w http.ResponseWriter, r *http.Request) bool {
	if h.DLP == nil {
		return true
	}
	res := h.DLP.CheckSyncIP(r.Context(), h.clientIP(r))
	if !res.Allowed {
		h.writeErr(w, r, http.StatusForbidden, "desktop.ip_denied", nil)
		return false
	}
	return true
}

func (h Handlers) verifyOptionalClient(ctx context.Context, r *http.Request, clientID, accountID string) error {
	cid := strings.TrimSpace(clientID)
	cfg := cfgpkg.Load(ctx, h.RuntimeCfg)
	if cid == "" {
		if cfg.RequireRegisteredClientID {
			return api.ErrClientRequired
		}
		return nil
	}
	now := h.nowMs()
	if err := h.Store.VerifyActiveClient(ctx, cid, accountID, now); err != nil {
		return err
	}
	if ip := h.clientIP(r); ip != "" {
		h.Store.RecordClientLastIP(ctx, cid, ip, now)
	}
	return nil
}

// --- DTOs ---

type cursorDTO struct {
	LastRevision int64 `json:"lastRevision"`
	LastACLEpoch int64 `json:"lastAclEpoch"`
	HeadRevision int64 `json:"headRevision,omitempty"`
	UpdatedAt    int64 `json:"updatedAt"`
}

type clientDTO struct {
	ClientID              string               `json:"clientId"`
	AccountID             string               `json:"accountId"`
	AccountName           string               `json:"accountName,omitempty"`
	AccountUsername       string               `json:"accountUsername,omitempty"`
	InstallationID        string               `json:"installationId,omitempty"`
	DeviceName            string               `json:"deviceName"`
	DeviceKind            string               `json:"deviceKind"`
	Platform              string               `json:"platform"`
	OSVersion             string               `json:"osVersion,omitempty"`
	Arch                  string               `json:"arch,omitempty"`
	AppVersion            string               `json:"appVersion"`
	RootPathHint          string               `json:"rootPathHint,omitempty"`
	FSCapabilities        []string             `json:"fsCapabilities"`
	SpaceIDs              []string             `json:"spaceIds"`
	SpaceNames            map[string]string    `json:"spaceNames,omitempty"`
	Cursors               map[string]cursorDTO `json:"cursors"`
	LastIP                string               `json:"lastIp,omitempty"`
	LastSeenAt            int64                `json:"lastSeenAt"`
	CreatedAt             int64                `json:"createdAt"`
	RevokedAt             *int64               `json:"revokedAt,omitempty"`
	RemoteWipePending     bool                 `json:"remoteWipePending"`
	RemoteWipeRequestedAt *int64               `json:"remoteWipeRequestedAt,omitempty"`
}

func toClientDTO(c api.SyncClient) clientDTO {
	cursors := make(map[string]cursorDTO, len(c.Cursors))
	for k, v := range c.Cursors {
		cursors[k] = cursorDTO{
			LastRevision: v.LastRevision,
			LastACLEpoch: v.LastACLEpoch,
			UpdatedAt:    v.UpdatedAt,
		}
	}
	spaceIDs := c.SpaceIDs
	if spaceIDs == nil {
		spaceIDs = []string{}
	}
	fsCaps := c.FSCapabilities
	if fsCaps == nil {
		fsCaps = []string{}
	}
	deviceKind := c.DeviceKind
	if deviceKind == "" {
		deviceKind = "desktop"
	}
	return clientDTO{
		ClientID:              c.ClientID,
		AccountID:             c.AccountID,
		InstallationID:        c.InstallationID,
		DeviceName:            c.DeviceName,
		DeviceKind:            deviceKind,
		Platform:              c.Platform,
		OSVersion:             c.OSVersion,
		Arch:                  c.Arch,
		AppVersion:            c.AppVersion,
		RootPathHint:          c.RootPathHint,
		FSCapabilities:        fsCaps,
		SpaceIDs:              spaceIDs,
		Cursors:               cursors,
		LastIP:                c.LastIP,
		LastSeenAt:            c.LastSeenAt,
		CreatedAt:             c.CreatedAt,
		RevokedAt:             c.RevokedAt,
		RemoteWipePending:     c.RemoteWipePending,
		RemoteWipeRequestedAt: c.RemoteWipeRequestedAt,
	}
}

type spaceBatchNameLookup interface {
	BatchSpaceNames(ctx context.Context, spaceIDs []string) (map[string]string, error)
}

type spaceBatchHeadRevisionLookup interface {
	BatchSpaceHeadRevisions(ctx context.Context, spaceIDs []string) (map[string]int64, error)
}

func (h Handlers) hydrateClientDTOs(ctx context.Context, clients []api.SyncClient) []clientDTO {
	items := make([]clientDTO, len(clients))
	for i, c := range clients {
		items[i] = toClientDTO(c)
	}
	if len(items) == 0 {
		return items
	}
	if h.ProfileCards != nil {
		accIDs := make([]string, 0, len(items))
		seenAcc := make(map[string]struct{}, len(items))
		for _, it := range items {
			if it.AccountID == "" {
				continue
			}
			if _, ok := seenAcc[it.AccountID]; !ok {
				seenAcc[it.AccountID] = struct{}{}
				accIDs = append(accIDs, it.AccountID)
			}
		}
		if len(accIDs) > 0 {
			if cards, err := h.ProfileCards.BatchByAccountIDs(ctx, accIDs); err == nil {
				for i := range items {
					if card, ok := cards[items[i].AccountID]; ok {
						items[i].AccountUsername = strings.TrimSpace(card.Username)
						if n := strings.TrimSpace(card.Nickname); n != "" {
							items[i].AccountName = n
						} else if u := strings.TrimSpace(card.Username); u != "" {
							items[i].AccountName = u
						}
					}
				}
			}
		}
	}
	if h.SpaceLookup != nil {
		spIDs := make([]string, 0)
		seenSp := make(map[string]struct{})
		addSpaceID := func(sid string) {
			if sid == "" {
				return
			}
			if _, exists := seenSp[sid]; !exists {
				seenSp[sid] = struct{}{}
				spIDs = append(spIDs, sid)
			}
		}
		for _, it := range items {
			for _, sid := range it.SpaceIDs {
				addSpaceID(sid)
			}
			for sid := range it.Cursors {
				addSpaceID(sid)
			}
		}
		if len(spIDs) > 0 {
			if batchLookup, ok := h.SpaceLookup.(spaceBatchNameLookup); ok {
				if names, err := batchLookup.BatchSpaceNames(ctx, spIDs); err == nil && len(names) > 0 {
					for i := range items {
						if len(items[i].SpaceIDs) == 0 {
							continue
						}
						m := make(map[string]string, len(items[i].SpaceIDs))
						for _, sid := range items[i].SpaceIDs {
							if name := strings.TrimSpace(names[sid]); name != "" {
								m[sid] = name
							}
						}
						if len(m) > 0 {
							items[i].SpaceNames = m
						}
					}
				}
			}
			if revLookup, ok := h.SpaceLookup.(spaceBatchHeadRevisionLookup); ok {
				if revs, err := revLookup.BatchSpaceHeadRevisions(ctx, spIDs); err == nil && len(revs) > 0 {
					for i := range items {
						for sid, cur := range items[i].Cursors {
							if head, ok := revs[sid]; ok && head > 0 {
								cur.HeadRevision = head
								items[i].Cursors[sid] = cur
							}
						}
					}
				}
			}
		}
	}
	return items
}

type batchDTO struct {
	BatchID            string `json:"batchId"`
	SpaceID            string `json:"spaceId"`
	ClientID           string `json:"clientId,omitempty"`
	AccountID          string `json:"accountId"`
	RevisionNo         int64  `json:"revisionNo"`
	Summary            string `json:"summary"`
	ConflictPolicy     string `json:"conflictPolicy"`
	AddedCount         int    `json:"addedCount"`
	ModifiedCount      int    `json:"modifiedCount"`
	MovedCount         int    `json:"movedCount"`
	DeletedCount       int    `json:"deletedCount"`
	SkippedCount       int    `json:"skippedCount"`
	CreatedAt          int64  `json:"createdAt"`
	RolledBackAt       *int64 `json:"rolledBackAt,omitempty"`
	RollbackRevisionNo *int64 `json:"rollbackRevisionNo,omitempty"`
}

func toBatchDTO(b api.SyncBatchRecord) batchDTO {
	return batchDTO{
		BatchID:            b.BatchID,
		SpaceID:            b.SpaceID,
		ClientID:           b.ClientID,
		AccountID:          b.AccountID,
		RevisionNo:         b.RevisionNo,
		Summary:            b.Summary,
		ConflictPolicy:     b.ConflictPolicy,
		AddedCount:         b.AddedCount,
		ModifiedCount:      b.ModifiedCount,
		MovedCount:         b.MovedCount,
		DeletedCount:       b.DeletedCount,
		SkippedCount:       b.SkippedCount,
		CreatedAt:          b.CreatedAt,
		RolledBackAt:       b.RolledBackAt,
		RollbackRevisionNo: b.RollbackRevisionNo,
	}
}

// --- Client registration & device management ---

type registerClientReq struct {
	ClientID       string   `json:"clientId,omitempty"`
	InstallationID string   `json:"installationId,omitempty"`
	DeviceName     string   `json:"deviceName"`
	DeviceKind     string   `json:"deviceKind,omitempty"`
	Platform       string   `json:"platform,omitempty"`
	OSVersion      string   `json:"osVersion,omitempty"`
	Arch           string   `json:"arch,omitempty"`
	AppVersion     string   `json:"appVersion,omitempty"`
	RootPathHint   string   `json:"rootPathHint,omitempty"`
	FSCapabilities []string `json:"fsCapabilities,omitempty"`
	SpaceIDs       []string `json:"spaceIds,omitempty"`
}

func (h Handlers) registerClient(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !p.HasScope("sync:pull") && !p.HasScope("sync:push") {
		h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
		return
	}
	cfg, syncOK := h.enforceDesktopSyncEnabled(w, r)
	if !syncOK {
		return
	}
	if !h.enforceSyncIP(w, r) {
		return
	}
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req registerClientReq
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if !h.enforceMinAppVersion(w, r, cfg, req.AppVersion) {
		return
	}
	client, err := h.Store.RegisterClient(r.Context(), api.RegisterClientInput{
		ClientID:       req.ClientID,
		AccountID:      p.AccountID,
		InstallationID: req.InstallationID,
		DeviceName:     req.DeviceName,
		DeviceKind:     req.DeviceKind,
		Platform:       req.Platform,
		OSVersion:      req.OSVersion,
		Arch:           req.Arch,
		AppVersion:     req.AppVersion,
		RootPathHint:   req.RootPathHint,
		FSCapabilities: req.FSCapabilities,
		SpaceIDs:       req.SpaceIDs,
		LastIP:         h.clientIP(r),
		Now:            h.nowMs(),
	})
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditClientRegister,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("sync_client", client.ClientID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, toClientDTO(client))
}

func (h Handlers) listMyClients(w http.ResponseWriter, r *http.Request, p access.Principal) {
	includeRevoked := r.URL.Query().Get("includeRevoked") == "true"
	clients, err := h.Store.ListClientsForAccount(r.Context(), p.AccountID, includeRevoked)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	items := h.hydrateClientDTOs(r.Context(), clients)
	h.Responder.OK(w, r, map[string]any{"items": items})
}

func (h Handlers) revokeMyClient(w http.ResponseWriter, r *http.Request, p access.Principal) {
	clientID := strings.TrimSpace(r.PathValue("clientId"))
	if err := h.Store.RevokeClient(r.Context(), clientID, p.AccountID, false, h.nowMs()); err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditClientRevoke,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("sync_client", clientID),
		Outcome: audit.Succeeded,
	})
	h.notifyClientRevoked(r.Context(), p.AccountID, clientID, false)
	h.Responder.OK(w, r, map[string]any{"revoked": true, "clientId": clientID})
}

type updateCursorReq struct {
	SpaceID      string `json:"spaceId"`
	LastRevision int64  `json:"lastRevision"`
	LastACLEpoch int64  `json:"lastAclEpoch"`
}

func (h Handlers) updateCursor(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !p.HasScope("sync:pull") {
		h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
		return
	}
	var req updateCursorReq
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	clientID := strings.TrimSpace(r.PathValue("clientId"))
	client, err := h.Store.UpdateClientCursor(r.Context(), clientID, p.AccountID, req.SpaceID, req.LastRevision, req.LastACLEpoch, h.nowMs())
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toClientDTO(client))
}

func (h Handlers) adminListClients(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	pg, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, []string{"lastSeenAt"}, "lastSeenAt", "desc")
	if len(fieldErrs) > 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil, fieldErrs...)
		return
	}
	accountID := strings.TrimSpace(r.URL.Query().Get("accountId"))
	includeRevoked := r.URL.Query().Get("includeRevoked") == "true"
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	platform := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("platform")))
	deviceKind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("deviceKind")))
	var (
		clients []api.SyncClient
		total   int64
		err     error
	)
	if searcher, ok := h.Store.(api.AdminClientSearcher); ok && (q != "" || platform != "" || deviceKind != "") {
		clients, total, err = searcher.SearchAdminClients(r.Context(), api.AdminClientFilter{
			AccountID:      accountID,
			Query:          q,
			Platform:       platform,
			DeviceKind:     deviceKind,
			IncludeRevoked: includeRevoked,
			Page:           pg.Page,
			PageSize:       pg.PageSize,
		})
	} else {
		clients, total, err = h.Store.AdminListClients(r.Context(), accountID, includeRevoked, pg.Page, pg.PageSize)
	}
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	items := h.hydrateClientDTOs(r.Context(), clients)
	h.Responder.OK(w, r, map[string]any{"items": items}, &transport.Meta{
		Page: &transport.PageMeta{
			Page:     pg.Page,
			PageSize: pg.PageSize,
			Total:    total,
			HasMore:  int64(pg.Page*pg.PageSize) < total,
		},
	})
}

func (h Handlers) adminRevokeClient(w http.ResponseWriter, r *http.Request, p access.Principal) {
	clientID := strings.TrimSpace(r.PathValue("clientId"))
	var ownerAccountID string
	if checker, ok := h.Store.(api.ClientStatusChecker); ok {
		if st, err := checker.InspectClientStatus(r.Context(), clientID); err == nil {
			ownerAccountID = st.AccountID
		}
	}
	if err := h.Store.RevokeClient(r.Context(), clientID, p.AccountID, true, h.nowMs()); err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditClientRevoke,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("sync_client", clientID),
		Outcome: audit.Succeeded,
	})
	h.notifyClientRevoked(r.Context(), ownerAccountID, clientID, false)
	h.Responder.OK(w, r, map[string]any{"revoked": true, "clientId": clientID})
}

// --- Space sync pull & push ---

type manifestItemDTO struct {
	NodeID    string `json:"nodeId"`
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	VersionNo int64  `json:"versionNo"`
	BlobHash  string `json:"blobHash,omitempty"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
	MIMEType  string `json:"mimeType,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
}

func (h Handlers) getManifest(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !p.HasScope("sync:pull") {
		h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
		return
	}
	cfg, ok := h.enforceDesktopSyncEnabled(w, r)
	if !ok {
		return
	}
	if !h.enforceMinAppVersion(w, r, cfg, "") {
		return
	}
	if !h.enforceSyncIP(w, r) {
		return
	}
	if err := h.verifyOptionalClient(r.Context(), r, r.Header.Get("X-Kanri-Client-ID"), p.AccountID); err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	cursor := strings.TrimSpace(r.URL.Query().Get("cursor"))
	prefix := normalizeSyncPath(r.URL.Query().Get("prefix"))
	rootNodeID := strings.TrimSpace(r.URL.Query().Get("rootNodeId"))
	limit := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 500 {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
			return
		}
		limit = n
	}
	var res api.SyncManifestPage
	var err error
	subtreePushedDown := false
	if cfg.AllowSelectiveSubtreePull && rootNodeID != "" {
		if subEng, ok := h.Engine.(interface {
			GetSyncManifestSubtree(ctx context.Context, spaceID, accountID string, superAdmin bool, cursor string, limit int, rootNodeID string) (api.SyncManifestPage, error)
		}); ok {
			res, err = subEng.GetSyncManifestSubtree(r.Context(), spaceID, p.AccountID, h.isSuperAdmin(r.Context(), p), cursor, limit, rootNodeID)
			subtreePushedDown = true
		}
	}
	if !subtreePushedDown {
		res, err = h.Engine.GetSyncManifest(r.Context(), spaceID, p.AccountID, h.isSuperAdmin(r.Context(), p), cursor, limit)
	}
	if err != nil {
		h.mapEngineErr(w, r, err, nil)
		return
	}
	filtered := res.Items
	if cfg.AllowSelectiveSubtreePull && ((!subtreePushedDown && rootNodeID != "") || prefix != "") {
		effRoot := rootNodeID
		if subtreePushedDown {
			effRoot = ""
		}
		filtered = filterManifestSubtree(res.Items, effRoot, prefix)
	}
	items := make([]manifestItemDTO, len(filtered))
	for i, it := range filtered {
		items[i] = manifestItemDTO{
			NodeID:    it.NodeID,
			Path:      normalizeSyncPath(it.Path),
			Kind:      it.Kind,
			VersionNo: it.VersionNo,
			BlobHash:  it.BlobHash,
			SizeBytes: it.SizeBytes,
			MIMEType:  it.MIMEType,
			UpdatedAt: it.UpdatedAt,
		}
	}
	h.Responder.OK(w, r, map[string]any{
		"spaceId":                 res.SpaceID,
		"headRevision":            res.HeadRevision,
		"aclEpoch":                res.ACLEpoch,
		"items":                   items,
		"nextCursor":              res.NextCursor,
		"hasMore":                 res.HasMore,
		"unicodeNormalization":    "NFC",
		"ignoredFilenamePatterns": cfg.IgnoredFilenamePatterns,
	})
}

type changeItemDTO struct {
	RevisionNo int64  `json:"revisionNo"`
	Op         string `json:"op"`
	NodeID     string `json:"nodeId"`
	Kind       string `json:"kind"`
	Path       string `json:"path"`
	OldPath    string `json:"oldPath,omitempty"`
	VersionNo  int64  `json:"versionNo,omitempty"`
	BlobHash   string `json:"blobHash,omitempty"`
	SizeBytes  int64  `json:"sizeBytes,omitempty"`
	MIMEType   string `json:"mimeType,omitempty"`
	UpdatedAt  int64  `json:"updatedAt"`
}

func (h Handlers) getChanges(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !p.HasScope("sync:pull") {
		h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
		return
	}
	cfg, ok := h.enforceDesktopSyncEnabled(w, r)
	if !ok {
		return
	}
	if !h.enforceMinAppVersion(w, r, cfg, "") {
		return
	}
	if !h.enforceSyncIP(w, r) {
		return
	}
	if err := h.verifyOptionalClient(r.Context(), r, r.Header.Get("X-Kanri-Client-ID"), p.AccountID); err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	var sinceRev, aclEpoch int64
	if raw := strings.TrimSpace(r.URL.Query().Get("sinceRevision")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
			return
		}
		sinceRev = v
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("aclEpoch")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
			return
		}
		aclEpoch = v
	}
	limit := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 500 {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
			return
		}
		limit = n
	}
	res, err := h.Engine.GetSyncChanges(r.Context(), spaceID, p.AccountID, h.isSuperAdmin(r.Context(), p), sinceRev, aclEpoch, limit)
	if err != nil {
		h.mapEngineErr(w, r, err, nil)
		return
	}
	changes := make([]changeItemDTO, len(res.Changes))
	for i, c := range res.Changes {
		changes[i] = changeItemDTO{
			RevisionNo: c.RevisionNo,
			Op:         c.Op,
			NodeID:     c.NodeID,
			Kind:       c.Kind,
			Path:       c.Path,
			OldPath:    c.OldPath,
			VersionNo:  c.VersionNo,
			BlobHash:   c.BlobHash,
			SizeBytes:  c.SizeBytes,
			MIMEType:   c.MIMEType,
			UpdatedAt:  c.UpdatedAt,
		}
	}
	h.Responder.OK(w, r, map[string]any{
		"spaceId":            res.SpaceID,
		"fromRevision":       res.FromRevision,
		"headRevision":       res.HeadRevision,
		"aclEpoch":           res.ACLEpoch,
		"aclChanged":         res.ACLChanged,
		"fullResyncRequired": res.FullResyncRequired,
		"changes":            changes,
	})
}

type pushOpDTO struct {
	Op            string `json:"op"`
	Path          string `json:"path"`
	OldPath       string `json:"oldPath,omitempty"`
	NodeID        string `json:"nodeId,omitempty"`
	BaseVersionNo int64  `json:"baseVersionNo,omitempty"`
	BlobHash      string `json:"blobHash,omitempty"`
	SizeBytes     int64  `json:"sizeBytes,omitempty"`
	MIMEType      string `json:"mimeType,omitempty"`
}

func normalizePushOpName(raw string) string {
	switch strings.TrimSpace(raw) {
	case "create_folder", "mkdir":
		return "mkdir"
	case "create_file", "update_file", "upsert_file":
		return "upsert_file"
	case "move":
		return "move"
	case "delete":
		return "delete"
	default:
		return strings.TrimSpace(raw)
	}
}

func toPushOps(in []pushOpDTO) []api.SyncPushOp {
	out := make([]api.SyncPushOp, len(in))
	for i, op := range in {
		out[i] = api.SyncPushOp{
			Op:            normalizePushOpName(op.Op),
			Path:          strings.TrimSpace(op.Path),
			OldPath:       strings.TrimSpace(op.OldPath),
			NodeID:        strings.TrimSpace(op.NodeID),
			BaseVersionNo: op.BaseVersionNo,
			BlobHash:      strings.ToLower(strings.TrimSpace(op.BlobHash)),
			SizeBytes:     op.SizeBytes,
			MIMEType:      strings.TrimSpace(op.MIMEType),
		}
	}
	return out
}

type conflictDTO struct {
	Op                  string `json:"op"`
	Path                string `json:"path"`
	Reason              string `json:"reason"`
	RemoteNodeID        string `json:"remoteNodeId,omitempty"`
	RemoteVersionNo     int64  `json:"remoteVersionNo,omitempty"`
	RemoteBlobHash      string `json:"remoteBlobHash,omitempty"`
	RemoteSizeBytes     int64  `json:"remoteSizeBytes,omitempty"`
	RemoteUpdatedAt     int64  `json:"remoteUpdatedAt,omitempty"`
	RemoteUpdatedBy     string `json:"remoteUpdatedBy,omitempty"`
	RemoteUpdatedByName string `json:"remoteUpdatedByName,omitempty"`
}

type deniedDTO struct {
	Op     string `json:"op"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

func (h Handlers) toConflictDTOs(ctx context.Context, in []api.SyncConflict) []conflictDTO {
	out := make([]conflictDTO, len(in))
	names := map[string]string{}
	if h.ProfileCards != nil && len(in) > 0 {
		ids := make([]string, 0, len(in))
		seen := make(map[string]struct{}, len(in))
		for _, c := range in {
			if c.RemoteUpdatedBy != "" {
				if _, ok := seen[c.RemoteUpdatedBy]; !ok {
					seen[c.RemoteUpdatedBy] = struct{}{}
					ids = append(ids, c.RemoteUpdatedBy)
				}
			}
		}
		if len(ids) > 0 {
			if cards, err := h.ProfileCards.BatchByAccountIDs(ctx, ids); err == nil {
				for aid, card := range cards {
					if n := strings.TrimSpace(card.Nickname); n != "" {
						names[aid] = n
					} else if n := strings.TrimSpace(card.Username); n != "" {
						names[aid] = n
					}
				}
			}
		}
	}
	for i, c := range in {
		out[i] = conflictDTO{
			Op:                  c.Op,
			Path:                c.Path,
			Reason:              c.Reason,
			RemoteNodeID:        c.RemoteNodeID,
			RemoteVersionNo:     c.RemoteVersionNo,
			RemoteBlobHash:      c.RemoteBlobHash,
			RemoteSizeBytes:     c.RemoteSizeBytes,
			RemoteUpdatedAt:     c.RemoteUpdatedAt,
			RemoteUpdatedBy:     c.RemoteUpdatedBy,
			RemoteUpdatedByName: names[c.RemoteUpdatedBy],
		}
	}
	return out
}

func toDeniedDTOs(in []api.SyncDenied) []deniedDTO {
	out := make([]deniedDTO, len(in))
	for i, d := range in {
		out[i] = deniedDTO{Op: d.Op, Path: d.Path, Reason: d.Reason}
	}
	return out
}

type fallbackGrantDTO struct {
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers,omitempty"`
	ExpiresAt int64             `json:"expiresAt"`
}

type uploadGrantDTO struct {
	SHA256        string            `json:"sha256"`
	UploadID      string            `json:"uploadId"`
	Mode          string            `json:"mode"`
	URL           string            `json:"url,omitempty"`
	Method        string            `json:"method,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	ExpiresAt     int64             `json:"expiresAt"`
	FallbackGrant *fallbackGrantDTO `json:"fallbackGrant,omitempty"`
}

type relayFallbackIssuer interface {
	EffectiveUploadTransportMode(ctx context.Context) string
	IssueRelayUploadGrant(ctx context.Context, accountID, uploadID string, partNumber int32, now int64) (api.PresignedGrant, error)
}

func isExternalGrantURL(raw string) bool {
	u := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
}

type planPushReq struct {
	ClientID     string      `json:"clientId,omitempty"`
	BaseRevision int64       `json:"baseRevision,omitempty"`
	Operations   []pushOpDTO `json:"operations"`
}

func (h Handlers) planPush(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !p.HasScope("sync:push") {
		h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
		return
	}
	cfg, syncOK := h.enforceDesktopSyncEnabled(w, r)
	if !syncOK {
		return
	}
	if !h.enforceMinAppVersion(w, r, cfg, "") {
		return
	}
	if !h.enforceSyncIP(w, r) {
		return
	}
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req planPushReq
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if len(req.Operations) == 0 || len(req.Operations) > cfg.MaxOpsPerBatch {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
		return
	}
	clientID := strings.TrimSpace(req.ClientID)
	if clientID == "" {
		clientID = strings.TrimSpace(r.Header.Get("X-Kanri-Client-ID"))
	}
	if err := h.verifyOptionalClient(r.Context(), r, clientID, p.AccountID); err != nil {
		if errors.Is(err, api.ErrClientRevoked) {
			h.writeClientRevokedErr(w, r, clientID)
			return
		}
		h.mapStoreErr(w, r, err)
		return
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	ops := filterAndNormalizeOps(toPushOps(req.Operations), cfg.IgnoredFilenamePatterns)
	if len(ops) == 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
		return
	}
	planRes, err := h.Engine.PlanSyncPush(r.Context(), api.SyncPlanInput{
		SpaceID:      spaceID,
		AccountID:    p.AccountID,
		SuperAdmin:   h.isSuperAdmin(r.Context(), p),
		BaseRevision: req.BaseRevision,
		Operations:   ops,
	})
	if err != nil {
		h.mapEngineErr(w, r, err, nil)
		return
	}

	now := h.nowMs()
	opMetaByHash := make(map[string]api.SyncPushOp, len(ops))
	for _, op := range ops {
		if op.BlobHash != "" {
			opMetaByHash[op.BlobHash] = op
		}
	}
	multipartThresholdBytes := int64(cfg.MultipartThresholdMB) << 20
	grants := make([]uploadGrantDTO, 0, len(planRes.MissingHashes))
	if h.Blobs != nil {
		relayIssuer, hasRelay := h.Blobs.(relayFallbackIssuer)
		for _, hash := range planRes.MissingHashes {
			meta := opMetaByHash[hash]
			if meta.SizeBytes < 0 {
				continue
			}
			multipart := meta.SizeBytes > multipartThresholdBytes
			sess, uErr := h.Blobs.CreateUploadSession(r.Context(), api.CreateUploadInput{
				AccountID:      p.AccountID,
				ExpectedSHA256: hash,
				SizeBytes:      meta.SizeBytes,
				MIMEType:       meta.MIMEType,
				Multipart:      multipart,
				Now:            now,
			})
			if uErr != nil || sess.AlreadyExists {
				continue
			}
			g := uploadGrantDTO{
				SHA256:    hash,
				UploadID:  sess.UploadID,
				Mode:      sess.Mode,
				ExpiresAt: sess.ExpiresAt,
			}
			if sess.UploadGrant != nil {
				g.URL = sess.UploadGrant.URL
				g.Method = sess.UploadGrant.Method
				g.Headers = sess.UploadGrant.Headers
				if hasRelay && isExternalGrantURL(sess.UploadGrant.URL) && relayIssuer.EffectiveUploadTransportMode(r.Context()) == "auto" {
					if fg, fgErr := relayIssuer.IssueRelayUploadGrant(r.Context(), p.AccountID, sess.UploadID, 0, now); fgErr == nil {
						g.FallbackGrant = &fallbackGrantDTO{
							URL:       fg.URL,
							Method:    fg.Method,
							Headers:   fg.Headers,
							ExpiresAt: fg.ExpiresAt,
						}
					}
				}
			}
			grants = append(grants, g)
		}
	}

	saved, err := h.Store.SavePlan(r.Context(), api.SyncPlanRecord{
		SpaceID:      spaceID,
		AccountID:    p.AccountID,
		ClientID:     clientID,
		BaseRevision: req.BaseRevision,
		HeadRevision: planRes.HeadRevision,
		ACLEpoch:     planRes.ACLEpoch,
		Operations:   ops,
		MissingCount: len(planRes.MissingHashes),
		CreatedAt:    now,
		ExpiresAt:    now + int64(time.Duration(cfg.PlanTTLMinutes)*time.Minute/time.Millisecond),
	})
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}

	h.Responder.OK(w, r, map[string]any{
		"planId":        saved.PlanID,
		"spaceId":       planRes.SpaceID,
		"headRevision":  planRes.HeadRevision,
		"aclEpoch":      planRes.ACLEpoch,
		"acceptedCount": len(planRes.AcceptedOps),
		"missingHashes": planRes.MissingHashes,
		"uploadGrants":  grants,
		"conflicts":     h.toConflictDTOs(r.Context(), planRes.Conflicts),
		"deniedOps":     toDeniedDTOs(planRes.DeniedOps),
		"expiresAt":     saved.ExpiresAt,
	})
}

type commitPushReq struct {
	PlanID         string      `json:"planId,omitempty"`
	ClientID       string      `json:"clientId,omitempty"`
	Summary        string      `json:"summary,omitempty"`
	ConflictPolicy string      `json:"conflictPolicy,omitempty"`
	Operations     []pushOpDTO `json:"operations,omitempty"`
}

func (h Handlers) commitPush(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !p.HasScope("sync:push") {
		h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
		return
	}
	cfg, syncOK := h.enforceDesktopSyncEnabled(w, r)
	if !syncOK {
		return
	}
	if !h.enforceMinAppVersion(w, r, cfg, "") {
		return
	}
	if !h.enforceSyncIP(w, r) {
		return
	}
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req commitPushReq
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	now := h.nowMs()
	clientID := strings.TrimSpace(req.ClientID)
	if clientID == "" {
		clientID = strings.TrimSpace(r.Header.Get("X-Kanri-Client-ID"))
	}

	var ops []api.SyncPushOp
	planID := strings.TrimSpace(req.PlanID)
	if planID != "" {
		planRec, err := h.Store.GetPlan(r.Context(), spaceID, planID, p.AccountID, now)
		if err != nil {
			h.mapStoreErr(w, r, err)
			return
		}
		ops = planRec.Operations
		if clientID == "" {
			clientID = planRec.ClientID
		}
	}
	if len(req.Operations) > 0 {
		ops = filterAndNormalizeOps(toPushOps(req.Operations), cfg.IgnoredFilenamePatterns)
	}
	if len(ops) == 0 || len(ops) > cfg.MaxOpsPerBatch {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
		return
	}
	if err := h.verifyOptionalClient(r.Context(), r, clientID, p.AccountID); err != nil {
		if errors.Is(err, api.ErrClientRevoked) {
			h.writeClientRevokedErr(w, r, clientID)
			return
		}
		h.mapStoreErr(w, r, err)
		return
	}
	policy := strings.TrimSpace(req.ConflictPolicy)
	if policy == "" {
		policy = api.ConflictAbort
	}
	switch policy {
	case api.ConflictAbort, api.ConflictSkip, api.ConflictOverwrite, api.ConflictKeepRename:
	default:
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil)
		return
	}

	res, err := h.Engine.CommitSyncPush(r.Context(), api.SyncCommitInput{
		SpaceID:        spaceID,
		AccountID:      p.AccountID,
		SuperAdmin:     h.isSuperAdmin(r.Context(), p),
		ClientID:       clientID,
		Summary:        strings.TrimSpace(req.Summary),
		ConflictPolicy: policy,
		Operations:     ops,
		Now:            now,
	})
	if err != nil {
		params := map[string]any{
			"conflicts": h.toConflictDTOs(r.Context(), res.Conflicts),
			"deniedOps": toDeniedDTOs(res.DeniedOps),
		}
		h.mapEngineErr(w, r, err, params)
		return
	}

	if planID != "" {
		_ = h.Store.MarkPlanCommitted(r.Context(), planID, now)
	}
	summary := strings.TrimSpace(req.Summary)
	if summary == "" {
		summary = "Desktop sync update"
	}
	var batchID string
	if res.AddedCount+res.ModifiedCount+res.MovedCount+res.DeletedCount > 0 {
		rec, bErr := h.Store.RecordBatch(r.Context(), api.SyncBatchRecord{
			SpaceID:        spaceID,
			ClientID:       clientID,
			AccountID:      p.AccountID,
			RevisionNo:     res.RevisionNo,
			Summary:        summary,
			ConflictPolicy: policy,
			AddedCount:     res.AddedCount,
			ModifiedCount:  res.ModifiedCount,
			MovedCount:     res.MovedCount,
			DeletedCount:   res.DeletedCount,
			SkippedCount:   res.SkippedCount,
			CreatedAt:      now,
		})
		if bErr == nil {
			batchID = rec.BatchID
		}
	}
	if clientID != "" {
		_, _ = h.Store.UpdateClientCursor(r.Context(), clientID, p.AccountID, spaceID, res.RevisionNo, res.ACLEpoch, now)
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditSyncCommit,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("space", spaceID),
		Outcome: audit.Succeeded,
	})

	renamed := res.RenamedPaths
	if renamed == nil {
		renamed = map[string]string{}
	}
	h.Responder.OK(w, r, map[string]any{
		"batchId":       batchID,
		"spaceId":       res.SpaceID,
		"revisionNo":    res.RevisionNo,
		"aclEpoch":      res.ACLEpoch,
		"addedCount":    res.AddedCount,
		"modifiedCount": res.ModifiedCount,
		"movedCount":    res.MovedCount,
		"deletedCount":  res.DeletedCount,
		"skippedCount":  res.SkippedCount,
		"renamedPaths":  renamed,
		"conflicts":     h.toConflictDTOs(r.Context(), res.Conflicts),
		"deniedOps":     toDeniedDTOs(res.DeniedOps),
	})
}

func (h Handlers) listBatches(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !p.HasScope("sync:pull") && !p.HasScope("spaces:read") {
		h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
		return
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	if _, err := h.Engine.GetSyncManifest(r.Context(), spaceID, p.AccountID, h.isSuperAdmin(r.Context(), p), "", 1); err != nil {
		h.mapEngineErr(w, r, err, nil)
		return
	}
	pg, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, []string{"createdAt"}, "createdAt", "desc")
	if len(fieldErrs) > 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "desktop.invalid_input", nil, fieldErrs...)
		return
	}
	batches, total, err := h.Store.ListBatches(r.Context(), spaceID, pg.Page, pg.PageSize)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	items := make([]batchDTO, len(batches))
	for i, b := range batches {
		items[i] = toBatchDTO(b)
	}
	h.Responder.OK(w, r, map[string]any{"items": items}, &transport.Meta{
		Page: &transport.PageMeta{
			Page:     pg.Page,
			PageSize: pg.PageSize,
			Total:    total,
			HasMore:  int64(pg.Page*pg.PageSize) < total,
		},
	})
}

func (h Handlers) rollbackBatch(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !p.HasScope("sync:push") || !p.HasScope("history:restore") {
		h.writeErr(w, r, http.StatusForbidden, "desktop.forbidden", nil)
		return
	}
	cfg, syncOK := h.enforceDesktopSyncEnabled(w, r)
	if !syncOK {
		return
	}
	if !h.enforceMinAppVersion(w, r, cfg, "") {
		return
	}
	if !h.enforceSyncIP(w, r) {
		return
	}
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	if clientID := strings.TrimSpace(r.Header.Get("X-Kanri-Client-ID")); clientID != "" {
		if err := h.verifyOptionalClient(r.Context(), r, clientID, p.AccountID); err != nil {
			if errors.Is(err, api.ErrClientRevoked) {
				h.writeClientRevokedErr(w, r, clientID)
				return
			}
			h.mapStoreErr(w, r, err)
			return
		}
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	batchID := strings.TrimSpace(r.PathValue("batchId"))
	batch, err := h.Store.GetBatch(r.Context(), spaceID, batchID)
	if err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	if batch.RolledBackAt != nil {
		h.writeErr(w, r, http.StatusConflict, "desktop.already_rolled_back", nil)
		return
	}
	now := h.nowMs()
	newRevNo, err := h.Engine.RollbackSyncRevision(r.Context(), spaceID, batch.RevisionNo, p.AccountID, h.isSuperAdmin(r.Context(), p), now)
	if err != nil {
		h.mapEngineErr(w, r, err, nil)
		return
	}
	if err := h.Store.MarkBatchRolledBack(r.Context(), spaceID, batchID, newRevNo, now); err != nil {
		h.mapStoreErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditSyncRollback,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("sync_batch", batchID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{
		"batchId":            batchID,
		"spaceId":            spaceID,
		"originalRevisionNo": batch.RevisionNo,
		"rollbackRevisionNo": newRevNo,
	})
}
