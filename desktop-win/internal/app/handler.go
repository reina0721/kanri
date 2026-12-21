package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/reina0721/kanri/desktop-win/internal/api"
	"github.com/reina0721/kanri/desktop-win/internal/config"
	"github.com/reina0721/kanri/desktop-win/internal/engine"
	"github.com/reina0721/kanri/desktop-win/internal/profiles"
	"github.com/reina0721/kanri/desktop-win/internal/updater"
	"github.com/reina0721/kanri/desktop-win/internal/winint"
)

// APIHandler serves /api/desktop/* JSON actions and /api/desktop/events SSE stream for the React 19 UI.
type APIHandler struct {
	eng          *engine.Engine
	profiles     *profiles.Manager
	updater      *updater.Updater
	pickFolderFn func() (string, error)
	onBroadcast  func(snap engine.StatusSnapshot)
	mux          *http.ServeMux

	subMu sync.Mutex
	subs  map[chan []byte]struct{}
}

func (h *APIHandler) SetBroadcastHook(fn func(snap engine.StatusSnapshot)) {
	h.onBroadcast = fn
}

func (h *APIHandler) activeEngine() *engine.Engine {
	if h.profiles != nil {
		return h.profiles.ActiveEngine()
	}
	return h.eng
}

func NewAPIHandler(eng *engine.Engine, upd *updater.Updater, pickFolderFn func() (string, error)) *APIHandler {
	h := &APIHandler{
		eng:          eng,
		updater:      upd,
		pickFolderFn: pickFolderFn,
		mux:          http.NewServeMux(),
		subs:         make(map[chan []byte]struct{}),
	}
	eng.OnEvent(func(name string, payload any) {
		if name == "status:updated" {
			if raw, err := json.Marshal(payload); err == nil {
				h.broadcastStatus(raw)
			}
		}
	})
	h.registerRoutes()
	return h
}

func NewMultiProfileAPIHandler(mgr *profiles.Manager, upd *updater.Updater, pickFolderFn func() (string, error)) *APIHandler {
	h := &APIHandler{
		profiles:     mgr,
		updater:      upd,
		pickFolderFn: pickFolderFn,
		mux:          http.NewServeMux(),
		subs:         make(map[chan []byte]struct{}),
	}
	mgr.OnEvent(func(profileID, name string, payload any) {
		if name == "status:updated" && profileID == mgr.ActiveProfileID() {
			if raw, err := json.Marshal(payload); err == nil {
				h.broadcastStatus(raw)
			}
		}
	})
	h.registerRoutes()
	return h
}

func (h *APIHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *APIHandler) broadcastStatus(data []byte) {
	h.subMu.Lock()
	defer h.subMu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- data:
		default:
		}
	}
}

func (h *APIHandler) registerRoutes() {
	h.mux.HandleFunc("/api/desktop/events", h.handleSSE)
	h.mux.HandleFunc("/api/desktop/snapshot", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})
	h.mux.HandleFunc("/api/desktop/system-locale", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"locale": winint.DetectSystemLocale()})
	})
	h.mux.HandleFunc("/api/desktop/probe-server", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ServerURL string `json:"serverUrl"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		info, err := h.activeEngine().ProbeServer(r.Context(), req.ServerURL)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, info)
	})
	h.mux.HandleFunc("/api/desktop/auth/browser/start", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ServerURL  string `json:"serverUrl"`
			DeviceName string `json:"deviceName"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		flow, err := h.activeEngine().StartBrowserLogin(r.Context(), req.ServerURL, req.DeviceName)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, flow)
	})
	h.mux.HandleFunc("/api/desktop/auth/browser/status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, h.activeEngine().AuthFlowStatus())
	})
	h.mux.HandleFunc("/api/desktop/auth/browser/cancel", func(w http.ResponseWriter, r *http.Request) {
		h.activeEngine().CancelBrowserLogin()
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})
	h.mux.HandleFunc("/api/desktop/auth/browser/manual", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ServerURL  string `json:"serverUrl"`
			Code       string `json:"code"`
			DeviceName string `json:"deviceName"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if _, err := h.activeEngine().CompleteManualAuthCode(r.Context(), req.ServerURL, req.Code, req.DeviceName); err != nil {
			writeErr(w, http.StatusUnauthorized, err)
			return
		}
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})
	h.mux.HandleFunc("/api/desktop/auth/pat", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ServerURL  string `json:"serverUrl"`
			Token      string `json:"token"`
			DeviceName string `json:"deviceName"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if _, err := h.activeEngine().LoginWithPAT(r.Context(), req.ServerURL, req.Token, req.DeviceName); err != nil {
			writeErr(w, http.StatusUnauthorized, err)
			return
		}
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})
	h.mux.HandleFunc("/api/desktop/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			RevokeRemote bool `json:"revokeRemote"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req)
		if err := h.activeEngine().Logout(r.Context(), req.RevokeRemote); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})
	h.mux.HandleFunc("/api/desktop/auth/wipe-confirm", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			DeleteFiles bool `json:"deleteFiles"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		_ = h.activeEngine().ExecutePromptedLocalWipe(req.DeleteFiles)
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})

	h.mux.HandleFunc("/api/desktop/spaces/available", func(w http.ResponseWriter, r *http.Request) {
		list, err := h.activeEngine().ListAvailableSpaces(r.Context())
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, list)
	})
	h.mux.HandleFunc("/api/desktop/spaces/folders", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SpaceID  string `json:"spaceId"`
			ParentID string `json:"parentId"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		list, err := h.activeEngine().ListSpaceFolders(r.Context(), req.SpaceID, req.ParentID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, list)
	})
	h.mux.HandleFunc("/api/desktop/pick-folder", func(w http.ResponseWriter, _ *http.Request) {
		if h.pickFolderFn == nil {
			writeJSON(w, http.StatusOK, map[string]string{"path": ""})
			return
		}
		p, err := h.pickFolderFn()
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"path": p})
	})
	h.mux.HandleFunc("/api/desktop/spaces/mount", func(w http.ResponseWriter, r *http.Request) {
		var req engine.MountSpaceRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		if _, err := h.activeEngine().MountSpace(r.Context(), req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})
	h.mux.HandleFunc("/api/desktop/spaces/unmount", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SpaceID     string `json:"spaceId"`
			DeleteLocal bool   `json:"deleteLocal"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if err := h.activeEngine().UnmountSpace(r.Context(), req.SpaceID, req.DeleteLocal); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})
	h.mux.HandleFunc("/api/desktop/spaces/pause", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SpaceID string `json:"spaceId"`
			Paused  bool   `json:"paused"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if err := h.activeEngine().SetSpacePaused(r.Context(), req.SpaceID, req.Paused); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})
	h.mux.HandleFunc("/api/desktop/spaces/mode", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SpaceID  string `json:"spaceId"`
			SyncMode string `json:"syncMode"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if err := h.activeEngine().SetSpaceSyncMode(r.Context(), req.SpaceID, req.SyncMode); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})
	h.mux.HandleFunc("/api/desktop/spaces/hydration-mode", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SpaceID       string `json:"spaceId"`
			HydrationMode string `json:"hydrationMode"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if err := h.activeEngine().SetSpaceHydrationMode(r.Context(), req.SpaceID, req.HydrationMode); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})
	h.mux.HandleFunc("/api/desktop/spaces/hydrate", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SpaceID string `json:"spaceId"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		res, err := h.activeEngine().HydrateSpace(r.Context(), req.SpaceID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	h.mux.HandleFunc("/api/desktop/spaces/dehydrate", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SpaceID string `json:"spaceId"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		res, err := h.activeEngine().DehydrateSpace(r.Context(), req.SpaceID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	h.mux.HandleFunc("/api/desktop/spaces/pull", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SpaceID string `json:"spaceId"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if _, err := h.activeEngine().PullSpace(r.Context(), req.SpaceID); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})
	h.mux.HandleFunc("/api/desktop/spaces/sync", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SpaceID string `json:"spaceId"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		res, err := h.activeEngine().SyncSpace(r.Context(), req.SpaceID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"result":   res,
			"snapshot": h.activeEngine().Snapshot(r.Context()),
		})
	})
	h.mux.HandleFunc("/api/desktop/spaces/scan", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SpaceID string `json:"spaceId"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		summary, err := h.activeEngine().ScanSpacePending(r.Context(), req.SpaceID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, summary)
	})
	h.mux.HandleFunc("/api/desktop/spaces/plan", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SpaceID    string       `json:"spaceId"`
			Operations []api.PushOp `json:"operations"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		plan, err := h.activeEngine().PlanSpacePush(r.Context(), req.SpaceID, req.Operations)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, plan)
	})
	h.mux.HandleFunc("/api/desktop/spaces/commit", func(w http.ResponseWriter, r *http.Request) {
		var req engine.CommitPushRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		if _, err := h.activeEngine().CommitSpacePush(r.Context(), req); err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})
	h.mux.HandleFunc("/api/desktop/spaces/revert-local", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SpaceID string `json:"spaceId"`
			RelPath string `json:"relPath"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if err := h.activeEngine().RevertLocalNodeToCloud(r.Context(), req.SpaceID, req.RelPath); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})
	h.mux.HandleFunc("/api/desktop/spaces/batches", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SpaceID  string `json:"spaceId"`
			Page     int    `json:"page"`
			PageSize int    `json:"pageSize"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		items, err := h.activeEngine().ListSpaceBatches(r.Context(), req.SpaceID, req.Page, req.PageSize)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, items)
	})
	h.mux.HandleFunc("/api/desktop/spaces/rollback", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SpaceID string `json:"spaceId"`
			BatchID string `json:"batchId"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if _, err := h.activeEngine().RollbackSpaceBatch(r.Context(), req.SpaceID, req.BatchID); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, h.activeEngine().Snapshot(r.Context()))
	})

	h.mux.HandleFunc("/api/desktop/shell/open-folder", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			LocalPath string `json:"localPath"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if err := winint.OpenFolder(req.LocalPath); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	h.mux.HandleFunc("/api/desktop/shell/open-url", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			URL string `json:"url"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if err := winint.OpenURL(req.URL); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	h.mux.HandleFunc("/api/desktop/shell/open-workspace", func(w http.ResponseWriter, r *http.Request) {
		root := winint.DefaultWorkspaceRoot()
		if spaces, err := h.activeEngine().DB().ListMountedSpaces(r.Context()); err == nil && len(spaces) > 0 {
			if root == "" {
				root = filepath.Dir(spaces[0].LocalPath)
			}
		}
		if root != "" {
			_ = os.MkdirAll(root, 0o755)
			if err := winint.OpenFolder(root); err != nil {
				writeErr(w, http.StatusBadRequest, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": root})
	})
	h.mux.HandleFunc("/api/desktop/os-integration/status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, h.activeEngine().OSIntegrationStatus())
	})
	h.mux.HandleFunc("/api/desktop/os-integration/repair", func(w http.ResponseWriter, _ *http.Request) {
		st, err := h.activeEngine().RepairOSIntegration()
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
	})

	h.mux.HandleFunc("/api/desktop/prefs/update", func(w http.ResponseWriter, r *http.Request) {
		var req config.UserPrefs
		if !decodeJSON(w, r, &req) {
			return
		}
		eff, err := h.activeEngine().UpdatePreferences(r.Context(), req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, eff)
	})

	// Windows Hello Biometric Step-Up Unlock
	h.mux.HandleFunc("/api/desktop/security/hello/status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, h.activeEngine().HelloStatus())
	})
	h.mux.HandleFunc("/api/desktop/security/hello/unlock", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Title   string `json:"title"`
			Message string `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req)
		st, err := h.activeEngine().UnlockWithHello(req.Title, req.Message)
		if err != nil {
			writeErr(w, http.StatusForbidden, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
	})
	h.mux.HandleFunc("/api/desktop/security/hello/lock", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, h.activeEngine().LockHello())
	})

	// Multi-Account Concurrent Profiles
	h.mux.HandleFunc("/api/desktop/profiles", func(w http.ResponseWriter, r *http.Request) {
		if h.profiles == nil {
			snap := h.activeEngine().Snapshot(r.Context())
			var email, nickname, serverURL, siteName string
			if snap.Account != nil {
				email = snap.Account.Email
				nickname = snap.Account.Nickname
				serverURL = snap.Account.ServerURL
				siteName = snap.Account.SiteName
			}
			writeJSON(w, http.StatusOK, []profiles.ProfileSummary{
				{
					ID:        profiles.DefaultProfileID,
					Label:     "Default",
					Active:    true,
					SignedIn:  snap.SignedIn,
					ServerURL: serverURL,
					SiteName:  siteName,
					Email:     email,
					Nickname:  nickname,
					TrayState: snap.TrayState,
				},
			})
			return
		}
		writeJSON(w, http.StatusOK, h.profiles.ListProfiles(r.Context()))
	})
	h.mux.HandleFunc("/api/desktop/profiles/create", func(w http.ResponseWriter, r *http.Request) {
		if h.profiles == nil {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("profile manager unavailable"))
			return
		}
		var req struct {
			Label string `json:"label"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req)
		created, err := h.profiles.CreateProfile(r.Context(), req.Label)
		if err != nil {
			writeErr(w, http.StatusForbidden, err)
			return
		}
		snap := h.activeEngine().Snapshot(r.Context())
		if raw, mErr := json.Marshal(snap); mErr == nil {
			h.broadcastStatus(raw)
		}
		if h.onBroadcast != nil {
			h.onBroadcast(snap)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"profile":  created,
			"profiles": h.profiles.ListProfiles(r.Context()),
			"snapshot": snap,
		})
	})
	h.mux.HandleFunc("/api/desktop/profiles/switch", func(w http.ResponseWriter, r *http.Request) {
		if h.profiles == nil {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("profile manager unavailable"))
			return
		}
		var req struct {
			ProfileID string `json:"profileId"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if _, err := h.profiles.SwitchProfile(req.ProfileID); err != nil {
			writeErr(w, http.StatusNotFound, err)
			return
		}
		snap := h.activeEngine().Snapshot(r.Context())
		if raw, mErr := json.Marshal(snap); mErr == nil {
			h.broadcastStatus(raw)
		}
		if h.onBroadcast != nil {
			h.onBroadcast(snap)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"profiles": h.profiles.ListProfiles(r.Context()),
			"snapshot": snap,
		})
	})
	h.mux.HandleFunc("/api/desktop/profiles/delete", func(w http.ResponseWriter, r *http.Request) {
		if h.profiles == nil {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("profile manager unavailable"))
			return
		}
		var req struct {
			ProfileID string `json:"profileId"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if err := h.profiles.DeleteProfile(r.Context(), req.ProfileID); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		snap := h.activeEngine().Snapshot(r.Context())
		if raw, mErr := json.Marshal(snap); mErr == nil {
			h.broadcastStatus(raw)
		}
		if h.onBroadcast != nil {
			h.onBroadcast(snap)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"profiles": h.profiles.ListProfiles(r.Context()),
			"snapshot": snap,
		})
	})

	h.mux.HandleFunc("/api/desktop/service/status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, winint.QueryServiceStatus())
	})
	h.mux.HandleFunc("/api/desktop/service/control", func(w http.ResponseWriter, r *http.Request) {
		if !h.activeEngine().Config().Effective().EffectiveServiceModeAllowed {
			writeErr(w, http.StatusForbidden, fmt.Errorf("Windows service mode is disabled by administrator policy"))
			return
		}
		var req struct {
			Action string `json:"action"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		exePath, _ := os.Executable()
		daemonPath := filepath.Join(filepath.Dir(exePath), "kanri-syncd.exe")
		var err error
		switch req.Action {
		case "install":
			err = winint.InstallService(daemonPath, h.activeEngine().DataDir())
		case "uninstall":
			err = winint.UninstallService()
		case "start":
			err = winint.StartService()
		case "stop":
			err = winint.StopService()
		default:
			err = fmt.Errorf("unknown service action %q", req.Action)
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, winint.QueryServiceStatus())
	})

	h.mux.HandleFunc("/api/desktop/updater/check", func(w http.ResponseWriter, r *http.Request) {
		eng := h.activeEngine()
		pol := eng.Config().Effective()
		var serverURL string
		if snap := eng.Snapshot(r.Context()); snap.Account != nil {
			serverURL = snap.Account.ServerURL
		}
		preferInst := eng.OSIntegrationStatus().Installed
		res, _ := h.updater.CheckWithOptions(r.Context(), updater.CheckOptions{
			ServerURL:       serverURL,
			FeedURL:         pol.DesktopUpdateFeedURL,
			Channel:         pol.DesktopUpdateChannel,
			PreferInstaller: preferInst,
		})
		writeJSON(w, http.StatusOK, res)
	})
	h.mux.HandleFunc("/api/desktop/updater/apply", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Artifact updater.ArtifactRef `json:"artifact"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		var serverURL string
		if snap := h.activeEngine().Snapshot(r.Context()); snap.Account != nil {
			serverURL = snap.Account.ServerURL
		}
		if err := h.updater.ApplyWithServer(r.Context(), serverURL, req.Artifact); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

func (h *APIHandler) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan []byte, 16)
	h.subMu.Lock()
	h.subs[ch] = struct{}{}
	h.subMu.Unlock()
	defer func() {
		h.subMu.Lock()
		delete(h.subs, ch)
		h.subMu.Unlock()
	}()

	// Send initial snapshot immediately
	if raw, err := json.Marshal(h.activeEngine().Snapshot(r.Context())); err == nil {
		_, _ = fmt.Fprintf(w, "event: status:updated\ndata: %s\n\n", raw)
		flusher.Flush()
	}

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case payload := <-ch:
			_, _ = fmt.Fprintf(w, "event: status:updated\ndata: %s\n\n", payload)
			flusher.Flush()
		}
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(dst); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	msg := "request failed"
	if err != nil {
		msg = err.Error()
	}
	writeJSON(w, status, map[string]string{"error": msg})
}

// Unused import safeguard for context when extended
var _ context.Context
