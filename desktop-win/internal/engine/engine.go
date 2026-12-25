package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/desktop-win/internal/api"
	"github.com/reina0721/kanri/desktop-win/internal/auth"
	"github.com/reina0721/kanri/desktop-win/internal/config"
	"github.com/reina0721/kanri/desktop-win/internal/credstore"
	"github.com/reina0721/kanri/desktop-win/internal/ignore"
	"github.com/reina0721/kanri/desktop-win/internal/realtime"
	"github.com/reina0721/kanri/desktop-win/internal/scanner"
	"github.com/reina0721/kanri/desktop-win/internal/state"
	"github.com/reina0721/kanri/desktop-win/internal/transfer"
	"github.com/reina0721/kanri/desktop-win/internal/updater"
	"github.com/reina0721/kanri/desktop-win/internal/watcher"
	"github.com/reina0721/kanri/desktop-win/internal/winint"
	"github.com/reina0721/kanri/desktop-win/internal/winpath"
	"golang.org/x/sync/errgroup"
	"net/url"
)

// AppVersion can be overridden at build time via -ldflags "-X github.com/reina0721/kanri/desktop-win/internal/engine.AppVersion=..."
var AppVersion = "0.1.0-rc.19"

// TrayState drives the 4-state Windows system tray icon and popover badge.
type TrayState string

const (
	TrayStateSignedOut TrayState = "signed_out"
	TrayStateSynced    TrayState = "synced"
	TrayStateSyncing   TrayState = "syncing"
	TrayStatePending   TrayState = "pending"
	TrayStateAttention TrayState = "attention" // conflicts, deniedOps, ACL warnings, or error
)

// SpacePendingSummary summarizes pending changes, conflicts, and denied alerts for one mounted space.
type SpacePendingSummary struct {
	SpaceID      string             `json:"spaceId"`
	Ops          []api.PushOp       `json:"ops"`
	InvalidPaths []winpath.Issue    `json:"invalidPaths"`
	Conflicts    []api.SyncConflict `json:"conflicts"`
	DeniedOps    []api.SyncDenied   `json:"deniedOps"`
	AddedCount   int                `json:"addedCount"`
	ModifiedCount int               `json:"modifiedCount"`
	MovedCount   int                `json:"movedCount"`
	DeletedCount int                `json:"deletedCount"`
	LastPlanID   string             `json:"lastPlanId,omitempty"`
}

// SpaceView combines persisted MountedSpace metadata with live pending/alert counts.
type SpaceView struct {
	state.MountedSpace
	PendingCount  int  `json:"pendingCount"`
	InvalidCount  int  `json:"invalidCount"`
	ConflictCount int  `json:"conflictCount"`
	DeniedCount   int  `json:"deniedCount"`
	Syncing       bool `json:"syncing"`
}

// RemoteWipeNotice is surfaced to the UI when a device is revoked with remote wipe policy "prompt".
type RemoteWipeNotice struct {
	Active       bool     `json:"active"`
	RemoteWipe   bool     `json:"remoteWipe"`
	WipePolicy   string   `json:"wipePolicy"`
	LocalFolders []string `json:"localFolders"`
}

// AuthFlowStatus tracks the live state of an in-flight browser PKCE authorization flow.
type AuthFlowStatus struct {
	State        string `json:"state"` // "idle" | "waiting" | "exchanging" | "failed"
	SessionID    string `json:"sessionId,omitempty"`
	AuthorizeURL string `json:"authorizeUrl,omitempty"`
	ExpiresAt    int64  `json:"expiresAt,omitempty"`
	Error        string `json:"error,omitempty"`
}

// OutdatedClientNotice is surfaced when the server enforces a minimum desktop version newer than AppVersion.
type OutdatedClientNotice struct {
	MinVersion     string `json:"minVersion"`
	CurrentVersion string `json:"currentVersion"`
	DownloadURL    string `json:"downloadUrl,omitempty"`
}

// StatusSnapshot is pushed to the React UI and returned over IPC for instant rendering.
type StatusSnapshot struct {
	TrayState       TrayState                       `json:"trayState"`
	SignedIn        bool                            `json:"signedIn"`
	Account         *state.Account                  `json:"account,omitempty"`
	Policy          config.EffectivePolicy          `json:"policy"`
	Prefs           config.UserPrefs                `json:"prefs"`
	Spaces          []SpaceView                     `json:"spaces"`
	PendingBySpace  map[string]*SpacePendingSummary `json:"pendingBySpace"`
	ActiveTransfers []transfer.ProgressEvent        `json:"activeTransfers"`
	OfflineCount    int                             `json:"offlineCount"`
	RecentEvents    []state.SyncEvent               `json:"recentEvents"`
	RemoteWipe      *RemoteWipeNotice               `json:"remoteWipe,omitempty"`
	AuthFlow        *AuthFlowStatus                 `json:"authFlow,omitempty"`
	OutdatedClient  *OutdatedClientNotice           `json:"outdatedClient,omitempty"`
	OSIntegration   winint.OSIntegrationStatus      `json:"osIntegration"`
	Hello           winint.HelloStatus              `json:"hello"`
	AppVersion      string                          `json:"appVersion"`
}

type MountSpaceRequest struct {
	SpaceID       string `json:"spaceId"`
	SpaceName     string `json:"spaceName"`
	LocalPath     string `json:"localPath"`
	RootNodeID    string `json:"rootNodeId,omitempty"`
	Prefix        string `json:"prefix,omitempty"`
	SyncMode      string `json:"syncMode,omitempty"`
	HydrationMode string `json:"hydrationMode,omitempty"`
}

type CommitPushRequest struct {
	SpaceID        string       `json:"spaceId"`
	PlanID         string       `json:"planId,omitempty"`
	Operations     []api.PushOp `json:"operations,omitempty"`
	Summary        string       `json:"summary,omitempty"`
	ConflictPolicy string       `json:"conflictPolicy,omitempty"`
}

type ShellActionResult struct {
	OK      bool   `json:"ok"`
	Action  string `json:"action"`
	URL     string `json:"url,omitempty"`
	Message string `json:"message"`
}

// EventListener receives real-time status snapshots, notifications, and transfer updates.
type EventListener func(eventName string, payload any)

// Engine is the authoritative Kanri Windows desktop bidirectional sync coordinator.
type Engine struct {
	dataDir    string
	db         *state.DB
	cfg        *config.Manager
	creds      credstore.Store
	apiClient  *api.Client
	transfers  *transfer.Manager
	suppressor *watcher.EchoSuppressor
	realtime    *realtime.Subscriber
	cfapi       winint.SyncRootRegistrar
	helloLocker *winint.HelloLocker

	mu             sync.RWMutex
	running        bool
	runCtx         context.Context
	runCancel      context.CancelFunc
	watchers       map[string]*watcher.SpaceWatcher
	debounceTimers map[string]*time.Timer
	spaceLocks     map[string]*sync.Mutex
	spaceSyncing   map[string]bool
	pendingBySpace map[string]*SpacePendingSummary
	activeXfers    map[string]transfer.ProgressEvent
	pendingAuth    *auth.PendingBrowserFlow
	authFlow       *AuthFlowStatus
	authFlowCancel context.CancelFunc
	outdatedClient *OutdatedClientNotice
	publicBaseURL  string
	remoteWipe     *RemoteWipeNotice
	listeners      []EventListener
	wg             sync.WaitGroup
}

type Options struct {
	DataDir       string
	Creds         credstore.Store
	CFAPI         winint.SyncRootRegistrar
	HelloPrompter winint.HelloPrompter
}

func New(opts Options) (*Engine, error) {
	dataDir := opts.DataDir
	if strings.TrimSpace(dataDir) == "" {
		dataDir = config.DefaultDataDir()
	}
	cfgMgr, err := config.NewManager(dataDir)
	if err != nil {
		return nil, err
	}
	db, err := state.Open(filepath.Join(dataDir, "kanri-sync.db"))
	if err != nil {
		return nil, err
	}
	creds := opts.Creds
	if creds == nil {
		creds = credstore.New()
	}
	cf := opts.CFAPI
	if cf == nil {
		cf = winint.NewCloudFilesRegistrar()
	}

	e := &Engine{
		dataDir:        dataDir,
		db:             db,
		cfg:            cfgMgr,
		creds:          creds,
		apiClient:      api.NewClient("", "", ""),
		suppressor:     watcher.NewEchoSuppressor(),
		cfapi:          cf,
		helloLocker:    winint.NewHelloLocker(opts.HelloPrompter),
		watchers:       make(map[string]*watcher.SpaceWatcher),
		debounceTimers: make(map[string]*time.Timer),
		spaceLocks:     make(map[string]*sync.Mutex),
		spaceSyncing:   make(map[string]bool),
		pendingBySpace: make(map[string]*SpacePendingSummary),
		activeXfers:    make(map[string]transfer.ProgressEvent),
	}

	e.apiClient.SetAppVersion(AppVersion)
	e.transfers = transfer.NewManager(e.apiClient, e.db, e.cfg.Effective, e.handleTransferProgress)
	e.realtime = realtime.NewSubscriber(
		e.apiClient,
		e.handleRealtimeMessage,
		e.handlePollFallbackTick,
		func() time.Duration {
			sec := e.cfg.Effective().PollFallbackSeconds
			if sec < 5 {
				sec = 30
			}
			return time.Duration(sec) * time.Second
		},
	)

	// Hydrate persisted account and credentials if already linked.
	if acc, err := e.db.GetAccount(context.Background()); err == nil && acc.ServerURL != "" {
		if acc.LastPolicyJSON != "" {
			var pol config.ServerPolicy
			if json.Unmarshal([]byte(acc.LastPolicyJSON), &pol) == nil {
				e.cfg.SetServerPolicy(pol)
			}
		}
		if tok, cErr := e.creds.LoadToken(acc.AccountID); cErr == nil && tok != "" {
			e.apiClient.SetCredentials(acc.ServerURL, tok, acc.ClientID)
		} else {
			e.apiClient.SetCredentials(acc.ServerURL, "", acc.ClientID)
		}
	}
	if lang := e.cfg.Prefs().Language; lang != "" {
		e.apiClient.SetLocale(lang)
	} else {
		e.apiClient.SetLocale(winint.DetectSystemLocale())
	}

	return e, nil
}

func (e *Engine) OnEvent(fn EventListener) {
	e.mu.Lock()
	e.listeners = append(e.listeners, fn)
	e.mu.Unlock()
}

func (e *Engine) emit(name string, payload any) {
	e.mu.RLock()
	ls := append([]EventListener(nil), e.listeners...)
	e.mu.RUnlock()
	for _, fn := range ls {
		fn(name, payload)
	}
}

func (e *Engine) emitSnapshot() {
	snap := e.Snapshot(context.Background())
	e.emit("status:updated", snap)
}

func (e *Engine) Start(ctx context.Context) error {
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	e.runCtx = runCtx
	e.runCancel = cancel
	e.running = true
	e.mu.Unlock()

	if e.apiClient.Token() != "" {
		_ = e.RefreshServerPolicy(runCtx)
		e.reconcileAllCFAPIRoots(runCtx)
		e.startMountedWatchers(runCtx)
		e.refreshRealtimeSubscriptions(runCtx)
	}

	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.backgroundLoop(runCtx)
	}()

	return nil
}

// Stop performs a quiescent shutdown: stops watchers, cancels debounce timers, closes realtime,
// drains in-flight background loops, and closes SQLite cleanly.
func (e *Engine) Stop() error {
	e.mu.Lock()
	cancel := e.runCancel
	e.runCancel = nil
	e.running = false
	for k, t := range e.debounceTimers {
		t.Stop()
		delete(e.debounceTimers, k)
	}
	watchers := e.watchers
	e.watchers = make(map[string]*watcher.SpaceWatcher)
	pendingAuth := e.pendingAuth
	e.pendingAuth = nil
	authCancel := e.authFlowCancel
	e.authFlowCancel = nil
	e.mu.Unlock()

	if authCancel != nil {
		authCancel()
	}
	if pendingAuth != nil {
		pendingAuth.Close()
	}
	if cancel != nil {
		cancel()
	}
	for _, w := range watchers {
		_ = w.Close()
	}
	e.disconnectAllCFAPIRoots(context.Background())
	e.realtime.Close()
	e.wg.Wait()
	return e.db.Close()
}

func (e *Engine) spaceMutex(spaceID string) *sync.Mutex {
	e.mu.Lock()
	defer e.mu.Unlock()
	m, ok := e.spaceLocks[spaceID]
	if !ok {
		m = &sync.Mutex{}
		e.spaceLocks[spaceID] = m
	}
	return m
}

func (e *Engine) setSpaceSyncing(spaceID string, syncing bool) {
	e.mu.Lock()
	e.spaceSyncing[spaceID] = syncing
	e.mu.Unlock()
	e.emitSnapshot()
}

func (e *Engine) handleTransferProgress(ev transfer.ProgressEvent) {
	key := ev.Direction + ":" + ev.SpaceID + ":" + ev.RelPath
	e.mu.Lock()
	if ev.Done || ev.Error != "" {
		delete(e.activeXfers, key)
	} else {
		e.activeXfers[key] = ev
	}
	e.mu.Unlock()
	e.emit("transfer:progress", ev)
}

func (e *Engine) backgroundLoop(ctx context.Context) {
	policyTick := time.NewTicker(5 * time.Minute)
	offlineTick := time.NewTicker(20 * time.Second)
	defer policyTick.Stop()
	defer offlineTick.Stop()

	lastFullScan := time.Now()
	scanCheckTick := time.NewTicker(1 * time.Minute)
	defer scanCheckTick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-policyTick.C:
			if e.apiClient.Token() != "" {
				_ = e.RefreshServerPolicy(ctx)
			}
		case <-offlineTick.C:
			if e.apiClient.Token() != "" {
				e.flushOfflineQueue(ctx)
			}
		case <-scanCheckTick.C:
			if e.apiClient.Token() == "" {
				continue
			}
			intervalMin := e.cfg.Effective().FullScanIntervalMinutes
			if intervalMin < 1 {
				intervalMin = 15
			}
			if time.Since(lastFullScan) >= time.Duration(intervalMin)*time.Minute {
				lastFullScan = time.Now()
				e.periodicFullCheck(ctx)
			}
		}
	}
}

func (e *Engine) periodicFullCheck(ctx context.Context) {
	spaces, err := e.db.ListMountedSpaces(ctx)
	if err != nil {
		return
	}
	for _, sp := range spaces {
		if sp.Paused {
			continue
		}
		_, _ = e.PullSpace(ctx, sp.SpaceID)
		_, _ = e.ScanSpacePending(ctx, sp.SpaceID)
	}
}

func (e *Engine) handlePollFallbackTick() {
	e.mu.RLock()
	ctx := e.runCtx
	e.mu.RUnlock()
	if ctx == nil || ctx.Err() != nil {
		return
	}
	spaces, err := e.db.ListMountedSpaces(ctx)
	if err != nil {
		return
	}
	for _, sp := range spaces {
		if sp.Paused {
			continue
		}
		_, _ = e.PullSpace(ctx, sp.SpaceID)
	}
}

func (e *Engine) handleRealtimeMessage(msg realtime.Message) {
	e.mu.RLock()
	ctx := e.runCtx
	e.mu.RUnlock()
	if ctx == nil || ctx.Err() != nil {
		return
	}

	switch msg.Type {
	case "sync.client_revoked":
		var payload realtime.ClientRevokedPayload
		if json.Unmarshal(msg.Payload, &payload) == nil {
			if payload.ClientID == "" || payload.ClientID == e.apiClient.ClientID() {
				e.HandleClientRevoked(ctx, payload.RemoteWipe, payload.WipePolicy)
			}
		}
	case "space.updated", "space.acl_changed":
		spaceID := strings.TrimPrefix(msg.Channel, "space:")
		if spaceID == "" || spaceID == msg.Channel {
			var p struct {
				SpaceID string `json:"spaceId"`
			}
			if json.Unmarshal(msg.Payload, &p) == nil {
				spaceID = p.SpaceID
			}
		}
		if spaceID != "" {
			go func() {
				_, _ = e.PullSpace(ctx, spaceID)
			}()
		}
	}
}

func (e *Engine) refreshRealtimeSubscriptions(ctx context.Context) {
	acc, err := e.db.GetAccount(ctx)
	if err != nil || acc.AccountID == "" || e.apiClient.Token() == "" {
		e.realtime.Close()
		return
	}
	spaces, _ := e.db.ListMountedSpaces(ctx)
	channels := make([]string, 0, 1+len(spaces))
	channels = append(channels, "user:"+acc.AccountID)
	for _, sp := range spaces {
		if !sp.Paused {
			channels = append(channels, "space:"+sp.SpaceID)
		}
	}
	e.realtime.SetChannels(ctx, channels)
}

func (e *Engine) startMountedWatchers(ctx context.Context) {
	spaces, err := e.db.ListMountedSpaces(ctx)
	if err != nil {
		return
	}
	for _, sp := range spaces {
		if !sp.Paused {
			_ = e.ensureSpaceWatcher(ctx, sp)
		}
	}
}

func (e *Engine) ensureSpaceWatcher(ctx context.Context, sp state.MountedSpace) error {
	e.mu.Lock()
	if existing, ok := e.watchers[sp.SpaceID]; ok {
		existing.UpdateMatcher(ignore.LoadForRoot(sp.LocalPath, e.cfg.Effective().IgnoredFilenamePatterns))
		e.mu.Unlock()
		return nil
	}
	e.mu.Unlock()

	matcher := ignore.LoadForRoot(sp.LocalPath, e.cfg.Effective().IgnoredFilenamePatterns)
	sw, err := watcher.NewSpaceWatcher(sp.SpaceID, sp.LocalPath, matcher, e.suppressor, e.onLocalFSEvent)
	if err != nil {
		return err
	}
	sw.Start(ctx)
	e.mu.Lock()
	e.watchers[sp.SpaceID] = sw
	e.mu.Unlock()
	return nil
}

func (e *Engine) stopSpaceWatcher(spaceID string) {
	e.mu.Lock()
	sw := e.watchers[spaceID]
	delete(e.watchers, spaceID)
	if t, ok := e.debounceTimers[spaceID]; ok {
		t.Stop()
		delete(e.debounceTimers, spaceID)
	}
	e.mu.Unlock()
	if sw != nil {
		_ = sw.Close()
	}
}

func (e *Engine) onLocalFSEvent(ev watcher.Event) {
	pol := e.cfg.Effective()
	debounce := time.Duration(max(pol.AutoSyncDebounceMs, 500)) * time.Millisecond

	e.mu.Lock()
	if t, exists := e.debounceTimers[ev.SpaceID]; exists {
		t.Reset(debounce)
		e.mu.Unlock()
		return
	}
	e.debounceTimers[ev.SpaceID] = time.AfterFunc(debounce, func() {
		e.mu.Lock()
		delete(e.debounceTimers, ev.SpaceID)
		ctx := e.runCtx
		e.mu.Unlock()
		if ctx == nil || ctx.Err() != nil {
			return
		}
		e.handleDebouncedLocalChange(ctx, ev.SpaceID)
	})
	e.mu.Unlock()
}

func (e *Engine) handleDebouncedLocalChange(ctx context.Context, spaceID string) {
	sp, err := e.db.GetMountedSpace(ctx, spaceID)
	if err != nil || sp.Paused {
		return
	}
	diff, err := e.ScanSpacePending(ctx, spaceID)
	if err != nil || len(diff.Ops) == 0 {
		return
	}
	eff := e.cfg.Effective()
	mode := sp.SyncMode
	if mode == "" {
		mode = eff.EffectiveSyncMode
	}
	if mode == config.SyncModeAuto && eff.AllowAutoSync {
		// Auto Silent Mode: plan first; if zero conflicts & zero denied ops, upload and commit automatically.
		plan, pErr := e.PlanSpacePush(ctx, spaceID, diff.Ops)
		if pErr != nil {
			if !e.checkRevokedError(ctx, pErr) && isTransientNetworkError(pErr) {
				e.enqueueOfflinePush(ctx, spaceID, diff.Ops, pErr.Error())
			}
			return
		}
		if len(plan.Conflicts) > 0 || len(plan.DeniedOps) > 0 {
			e.emit("notification", map[string]any{
				"level":   "warn",
				"code":    "sync.attention_required",
				"spaceId": spaceID,
			})
			return
		}
		_, cErr := e.CommitSpacePush(ctx, CommitPushRequest{
			SpaceID:        spaceID,
			PlanID:         plan.PlanID,
			Operations:     diff.Ops,
			Summary:        "Auto sync update",
			ConflictPolicy: "abort",
		})
		if cErr != nil && !e.checkRevokedError(ctx, cErr) && isTransientNetworkError(cErr) {
			e.enqueueOfflinePush(ctx, spaceID, diff.Ops, cErr.Error())
		}
	}
}

// --- Server Probe, Policy & Authentication ---

func (e *Engine) ProbeServer(ctx context.Context, serverURL string) (api.SiteConfig, error) {
	probeClient := api.NewClient(serverURL, "", "")
	probeClient.SetLocale(e.effectiveLocale())
	probeClient.SetAppVersion(AppVersion)
	siteCfg, err := probeClient.GetSiteConfig(ctx)
	if err != nil {
		return api.SiteConfig{}, err
	}
	e.mu.Lock()
	if strings.TrimSpace(siteCfg.PublicBaseURL) != "" {
		e.publicBaseURL = api.NormalizeServerURL(siteCfg.PublicBaseURL)
	}
	if siteCfg.Sync != nil && updater.IsVersionBelow(AppVersion, siteCfg.Sync.DesktopMinAppVersion) {
		e.outdatedClient = &OutdatedClientNotice{
			MinVersion:     siteCfg.Sync.DesktopMinAppVersion,
			CurrentVersion: AppVersion,
			DownloadURL:    siteCfg.Sync.DesktopDownloadURL,
		}
	} else {
		e.outdatedClient = nil
	}
	e.mu.Unlock()
	if siteCfg.Sync != nil {
		e.cfg.SetServerPolicy(*siteCfg.Sync)
	}
	return siteCfg, nil
}

func (e *Engine) RefreshServerPolicy(ctx context.Context) error {
	if e.apiClient.BaseURL() == "" {
		return nil
	}
	siteCfg, err := e.apiClient.GetSiteConfig(ctx)
	if err != nil {
		return err
	}
	e.mu.Lock()
	if strings.TrimSpace(siteCfg.PublicBaseURL) != "" {
		e.publicBaseURL = api.NormalizeServerURL(siteCfg.PublicBaseURL)
	}
	if siteCfg.Sync != nil && updater.IsVersionBelow(AppVersion, siteCfg.Sync.DesktopMinAppVersion) {
		e.outdatedClient = &OutdatedClientNotice{
			MinVersion:     siteCfg.Sync.DesktopMinAppVersion,
			CurrentVersion: AppVersion,
			DownloadURL:    siteCfg.Sync.DesktopDownloadURL,
		}
	} else {
		e.outdatedClient = nil
	}
	e.mu.Unlock()
	if siteCfg.Sync != nil {
		e.cfg.SetServerPolicy(*siteCfg.Sync)
		if acc, aErr := e.db.GetAccount(ctx); aErr == nil {
			if raw, mErr := json.Marshal(siteCfg.Sync); mErr == nil {
				acc.LastPolicyJSON = string(raw)
				acc.SiteName = siteCfg.SiteName
				_ = e.db.SaveAccount(ctx, acc)
			}
		}
		// Refresh ignore patterns in active watchers dynamically!
		e.mu.RLock()
		for spID, sw := range e.watchers {
			if sp, sErr := e.db.GetMountedSpace(ctx, spID); sErr == nil {
				sw.UpdateMatcher(ignore.LoadForRoot(sp.LocalPath, siteCfg.Sync.IgnoredFilenamePatterns))
			}
		}
		e.mu.RUnlock()
	}
	e.emitSnapshot()
	return nil
}

func (e *Engine) StartBrowserLogin(ctx context.Context, serverURL, deviceName string) (*auth.PendingBrowserFlow, error) {
	serverURL = api.NormalizeServerURL(serverURL)
	siteCfg, err := e.ProbeServer(ctx, serverURL)
	if err != nil {
		return nil, err
	}
	if siteCfg.Sync != nil {
		if !siteCfg.Sync.DesktopSyncEnabled {
			return nil, errors.New("desktop sync is disabled by administrator")
		}
		if !siteCfg.Sync.AllowBrowserAuth {
			return nil, errors.New("browser authorization is disabled by administrator; use a personal access token")
		}
		if updater.IsVersionBelow(AppVersion, siteCfg.Sync.DesktopMinAppVersion) {
			e.emitSnapshot()
			return nil, fmt.Errorf("desktop client version %s is below minimum required version %s", AppVersion, siteCfg.Sync.DesktopMinAppVersion)
		}
	}
	if strings.TrimSpace(deviceName) == "" {
		deviceName, _ = os.Hostname()
		if deviceName == "" {
			deviceName = "Windows Desktop"
		}
	}
	authClient := api.NewClient(serverURL, "", "")
	authClient.SetLocale(e.effectiveLocale())
	authClient.SetAppVersion(AppVersion)

	authorizeBase := serverURL
	if strings.TrimSpace(siteCfg.PublicBaseURL) != "" {
		authorizeBase = siteCfg.PublicBaseURL
	}
	flow, err := auth.StartBrowserFlow(ctx, authClient, auth.DeviceMeta{
		DeviceName:       deviceName,
		OSVersion:        winint.OSVersionString(),
		Arch:             runtime.GOARCH,
		AppVersion:       AppVersion,
		AuthorizeBaseURL: authorizeBase,
	}, nil)
	if err != nil {
		e.checkOutdatedError(err)
		return nil, err
	}

	ttlSec := e.cfg.Effective().AuthSessionTTLSeconds
	if ttlSec < 60 {
		ttlSec = 300
	}
	waitCtx, cancel := context.WithTimeout(context.Background(), time.Duration(ttlSec)*time.Second)

	e.mu.Lock()
	if e.authFlowCancel != nil {
		e.authFlowCancel()
	}
	if e.pendingAuth != nil {
		e.pendingAuth.Close()
	}
	e.pendingAuth = flow
	e.authFlowCancel = cancel
	e.authFlow = &AuthFlowStatus{
		State:        "waiting",
		SessionID:    flow.SessionID,
		AuthorizeURL: flow.AuthorizeURL,
		ExpiresAt:    flow.ExpiresAt,
	}
	e.mu.Unlock()
	e.emitSnapshot()

	// Wait asynchronously for the loopback/deep-link callback so the UI immediately transitions once user clicks Approve.
	go func() {
		defer cancel()
		exchanged, wErr := flow.WaitAndExchange(waitCtx, authClient)
		if wErr != nil {
			// Ignore if cancelled by user or superseded by manual code / newer flow.
			e.mu.Lock()
			stillSame := e.pendingAuth == flow
			if stillSame {
				e.pendingAuth = nil
				e.authFlowCancel = nil
				if !errors.Is(wErr, context.Canceled) {
					errMsg := wErr.Error()
					if errors.Is(wErr, context.DeadlineExceeded) {
						errMsg = "authorization session timed out; please retry"
					}
					e.authFlow = &AuthFlowStatus{
						State:        "failed",
						SessionID:    flow.SessionID,
						AuthorizeURL: flow.AuthorizeURL,
						ExpiresAt:    flow.ExpiresAt,
						Error:        errMsg,
					}
				} else {
					e.authFlow = nil
				}
			}
			e.mu.Unlock()
			if stillSame && !errors.Is(wErr, context.Canceled) {
				e.checkOutdatedError(wErr)
				_ = e.db.AppendEvent(context.Background(), state.SyncEvent{
					Level:   "error",
					Code:    "auth.failed",
					Message: wErr.Error(),
				})
				e.emit("auth:failed", map[string]any{"error": wErr.Error()})
				e.emitSnapshot()
			}
			return
		}

		e.mu.Lock()
		if e.authFlow != nil && e.authFlow.SessionID == flow.SessionID {
			e.authFlow.State = "exchanging"
		}
		e.mu.Unlock()
		e.emitSnapshot()

		if _, fErr := e.finalizeLogin(context.Background(), serverURL, exchanged.Token, deviceName, siteCfg); fErr != nil {
			e.checkOutdatedError(fErr)
			e.mu.Lock()
			e.pendingAuth = nil
			e.authFlowCancel = nil
			e.authFlow = &AuthFlowStatus{
				State:        "failed",
				SessionID:    flow.SessionID,
				AuthorizeURL: flow.AuthorizeURL,
				ExpiresAt:    flow.ExpiresAt,
				Error:        fErr.Error(),
			}
			e.mu.Unlock()
			_ = e.db.AppendEvent(context.Background(), state.SyncEvent{
				Level:   "error",
				Code:    "auth.failed",
				Message: fErr.Error(),
			})
			e.emit("auth:failed", map[string]any{"error": fErr.Error()})
			e.emitSnapshot()
		}
	}()

	return flow, nil
}

func (e *Engine) CancelBrowserLogin() {
	e.mu.Lock()
	cancel := e.authFlowCancel
	flow := e.pendingAuth
	e.authFlowCancel = nil
	e.pendingAuth = nil
	e.authFlow = nil
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if flow != nil {
		flow.Close()
	}
	e.emitSnapshot()
}

func (e *Engine) AuthFlowStatus() AuthFlowStatus {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.authFlow == nil {
		return AuthFlowStatus{State: "idle"}
	}
	return *e.authFlow
}

// HandleDeepLinkURI dispatches a Windows kanri:// protocol invocation.
func (e *Engine) HandleDeepLinkURI(ctx context.Context, rawURI string) error {
	u, err := url.Parse(strings.TrimSpace(rawURI))
	if err != nil {
		return err
	}
	if !strings.EqualFold(u.Scheme, winint.URIProtocolScheme) {
		return fmt.Errorf("unsupported URI scheme %q", u.Scheme)
	}
	host := strings.ToLower(u.Host)
	path := strings.Trim(u.Path, "/")
	if host == "auth" && (path == "callback" || path == "") {
		q := u.Query()
		e.mu.RLock()
		flow := e.pendingAuth
		e.mu.RUnlock()
		if flow == nil {
			return errors.New("no active authorization session for callback")
		}
		return flow.SubmitCallback(q.Get("code"), q.Get("state"))
	}
	if host == "open" || host == "space" {
		spaceID := strings.TrimSpace(u.Query().Get("space"))
		if spaceID == "" && host == "space" {
			spaceID = path
		}
		if spaceID != "" {
			if sp, sErr := e.db.GetMountedSpace(ctx, spaceID); sErr == nil {
				return winint.OpenFolder(sp.LocalPath)
			}
		}
		if root := winint.DefaultWorkspaceRoot(); root != "" {
			return winint.OpenFolder(root)
		}
	}
	return nil
}

func sanitizePAT(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, "\"'`")
	return strings.TrimSpace(s)
}

func (e *Engine) CompleteManualAuthCode(ctx context.Context, serverURL, manualCode, deviceName string) (state.Account, error) {
	serverURL = api.NormalizeServerURL(serverURL)
	e.mu.Lock()
	flow := e.pendingAuth
	authCancel := e.authFlowCancel
	e.pendingAuth = nil
	e.authFlowCancel = nil
	e.mu.Unlock()
	if authCancel != nil {
		authCancel()
	}
	if flow == nil {
		return state.Account{}, errors.New("no active desktop authorization session")
	}
	authClient := api.NewClient(serverURL, "", "")
	authClient.SetLocale(e.effectiveLocale())
	authClient.SetAppVersion(AppVersion)
	exchanged, err := flow.ExchangeCode(ctx, authClient, manualCode)
	if err != nil {
		e.checkOutdatedError(err)
		return state.Account{}, err
	}
	siteCfg, _ := e.ProbeServer(ctx, serverURL)
	return e.finalizeLogin(ctx, serverURL, exchanged.Token, deviceName, siteCfg)
}

func (e *Engine) LoginWithPAT(ctx context.Context, serverURL, rawPAT, deviceName string) (state.Account, error) {
	e.CancelBrowserLogin()
	serverURL = api.NormalizeServerURL(serverURL)
	siteCfg, err := e.ProbeServer(ctx, serverURL)
	if err != nil {
		return state.Account{}, err
	}
	if siteCfg.Sync != nil {
		if !siteCfg.Sync.DesktopSyncEnabled {
			return state.Account{}, errors.New("desktop sync is disabled by administrator")
		}
		if updater.IsVersionBelow(AppVersion, siteCfg.Sync.DesktopMinAppVersion) {
			e.emitSnapshot()
			return state.Account{}, fmt.Errorf("desktop client version %s is below minimum required version %s", AppVersion, siteCfg.Sync.DesktopMinAppVersion)
		}
	}
	return e.finalizeLogin(ctx, serverURL, sanitizePAT(rawPAT), deviceName, siteCfg)
}

func (e *Engine) finalizeLogin(ctx context.Context, serverURL, rawPAT, deviceName string, siteCfg api.SiteConfig) (state.Account, error) {
	serverURL = api.NormalizeServerURL(serverURL)
	rawPAT = sanitizePAT(rawPAT)
	if rawPAT == "" {
		return state.Account{}, errors.New("access token is required")
	}
	if strings.TrimSpace(deviceName) == "" {
		deviceName, _ = os.Hostname()
		if deviceName == "" {
			deviceName = "Windows Desktop"
		}
	}

	// Use an isolated per-attempt HTTP client so concurrent auth flows can never clobber e.apiClient.
	loginClient := api.NewClient(serverURL, rawPAT, "")
	loginClient.SetLocale(e.effectiveLocale())
	loginClient.SetAppVersion(AppVersion)

	me, err := loginClient.GetMe(ctx)
	if err != nil {
		return state.Account{}, err
	}

	// Only reuse an existing clientId when already actively signed in to the same server & account;
	// fresh logins from signed-out state intentionally pass empty clientId so a previously revoked
	// device row in local SQLite can never poison re-authentication (installationId deduplicates on modern servers).
	var existingClientID string
	if e.apiClient.Token() != "" {
		if prevAcc, pErr := e.db.GetAccount(ctx); pErr == nil &&
			prevAcc.ClientID != "" &&
			prevAcc.AccountID == me.Profile.AccountID &&
			strings.EqualFold(prevAcc.ServerURL, serverURL) {
			existingClientID = prevAcc.ClientID
		}
	}

	reg, err := loginClient.RegisterClient(ctx, api.RegisterClientRequest{
		ClientID:       existingClientID,
		InstallationID: e.cfg.Prefs().InstallationID,
		DeviceName:     deviceName,
		DeviceKind:     "desktop",
		Platform:       runtime.GOOS,
		OSVersion:      winint.OSVersionString(),
		Arch:           runtime.GOARCH,
		AppVersion:     AppVersion,
		FSCapabilities: []string{"longpath", "ntfs_fileindex", "cfapi", "nfc"},
	})
	if err != nil {
		e.checkOutdatedError(err)
		return state.Account{}, err
	}

	if err := e.creds.SaveToken(me.Profile.AccountID, rawPAT); err != nil {
		return state.Account{}, fmt.Errorf("save credential to Windows Credential Manager: %w", err)
	}
	e.apiClient.SetCredentials(serverURL, rawPAT, reg.ClientID)

	polJSON := ""
	if siteCfg.Sync != nil {
		if b, mErr := json.Marshal(siteCfg.Sync); mErr == nil {
			polJSON = string(b)
		}
	}
	acc := state.Account{
		ServerURL:      e.apiClient.BaseURL(),
		ClientID:       reg.ClientID,
		DeviceName:     deviceName,
		AccountID:      me.Profile.AccountID,
		UID:            me.Profile.UID,
		Username:       me.Profile.Username,
		Nickname:       me.Profile.Nickname,
		Email:          me.Profile.Email,
		SiteName:       siteCfg.SiteName,
		LastPolicyJSON: polJSON,
		UpdatedAt:      time.Now().UnixMilli(),
	}
	if err := e.db.SaveAccount(ctx, acc); err != nil {
		return state.Account{}, err
	}
	e.mu.Lock()
	e.remoteWipe = nil
	e.pendingAuth = nil
	e.authFlow = nil
	e.outdatedClient = nil
	authCancel := e.authFlowCancel
	e.authFlowCancel = nil
	runCtx := e.runCtx
	e.mu.Unlock()
	if authCancel != nil {
		authCancel()
	}

	_ = e.db.AppendEvent(ctx, state.SyncEvent{
		Level:   "info",
		Code:    "auth.connected",
		Message: fmt.Sprintf("Connected as %s on %s", acc.Email, acc.ServerURL),
	})
	if runCtx != nil {
		e.refreshRealtimeSubscriptions(runCtx)
	}
	e.emit("auth:connected", acc)
	e.emitSnapshot()
	return acc, nil
}

func (e *Engine) Logout(ctx context.Context, revokeRemote bool) error {
	acc, accErr := e.db.GetAccount(ctx)
	if revokeRemote && accErr == nil && acc.ClientID != "" {
		_ = e.apiClient.RevokeClient(ctx, acc.ClientID)
	}
	spaces, _ := e.db.ListMountedSpaces(ctx)
	for _, sp := range spaces {
		e.stopSpaceWatcher(sp.SpaceID)
		_ = e.cfapi.UnregisterRoot(sp.LocalPath)
	}
	e.realtime.Close()
	if accErr == nil && acc.AccountID != "" {
		_ = e.creds.DeleteToken(acc.AccountID)
	}
	e.apiClient.SetCredentials("", "", "")
	if err := e.db.WipeAllData(ctx); err != nil {
		return err
	}
	e.mu.Lock()
	e.pendingBySpace = make(map[string]*SpacePendingSummary)
	e.activeXfers = make(map[string]transfer.ProgressEvent)
	e.remoteWipe = nil
	e.mu.Unlock()
	e.emitSnapshot()
	return nil
}

// HandleClientRevoked enforces remote device revocation and admin Remote Wipe policy immediately.
func (e *Engine) HandleClientRevoked(ctx context.Context, remoteWipe bool, wipePolicy string) {
	acc, accErr := e.db.GetAccount(ctx)
	spaces, _ := e.db.ListMountedSpaces(ctx)
	localDirs := make([]string, 0, len(spaces))
	for _, sp := range spaces {
		localDirs = append(localDirs, sp.LocalPath)
		e.stopSpaceWatcher(sp.SpaceID)
		_ = e.cfapi.UnregisterRoot(sp.LocalPath)
	}
	e.realtime.Close()

	if accErr == nil && acc.AccountID != "" {
		_ = e.creds.DeleteToken(acc.AccountID)
	}
	e.apiClient.SetCredentials("", "", "")
	_ = e.db.WipeAllData(ctx)

	if wipePolicy == "" {
		wipePolicy = e.cfg.Effective().RemoteWipePolicy
	}
	if remoteWipe && wipePolicy == config.WipePolicyWipeLocalFiles {
		for _, dir := range localDirs {
			_ = os.RemoveAll(winpath.LongPath(dir))
		}
	}

	e.mu.Lock()
	e.pendingBySpace = make(map[string]*SpacePendingSummary)
	e.activeXfers = make(map[string]transfer.ProgressEvent)
	e.remoteWipe = &RemoteWipeNotice{
		Active:       true,
		RemoteWipe:   remoteWipe,
		WipePolicy:   wipePolicy,
		LocalFolders: localDirs,
	}
	e.mu.Unlock()

	_ = e.db.AppendEvent(ctx, state.SyncEvent{
		Level:   "warn",
		Code:    "desktop.client_revoked",
		Message: fmt.Sprintf("Device revoked (remoteWipe=%v, policy=%s)", remoteWipe, wipePolicy),
	})
	e.emit("client:revoked", e.remoteWipe)
	e.emitSnapshot()
}

// ExecutePromptedLocalWipe deletes the local folders queued by a "prompt" remote wipe notice once the user confirms.
func (e *Engine) ExecutePromptedLocalWipe(deleteFiles bool) error {
	e.mu.Lock()
	notice := e.remoteWipe
	e.remoteWipe = nil
	e.mu.Unlock()
	if notice != nil && deleteFiles {
		for _, dir := range notice.LocalFolders {
			if strings.TrimSpace(dir) != "" {
				_ = os.RemoveAll(winpath.LongPath(dir))
			}
		}
	}
	e.emitSnapshot()
	return nil
}

func (e *Engine) checkRevokedError(ctx context.Context, err error) bool {
	e.checkOutdatedError(err)
	if ae, ok := api.AsAPIError(err); ok {
		if revoked, wipe, pol := ae.IsClientRevoked(); revoked {
			e.HandleClientRevoked(ctx, wipe, pol)
			return true
		}
	}
	return false
}

func (e *Engine) checkOutdatedError(err error) bool {
	if ae, ok := api.AsAPIError(err); ok {
		if outdated, minVer, dlURL := ae.IsClientOutdated(); outdated {
			if dlURL == "" {
				dlURL = e.cfg.Effective().DesktopDownloadURL
			}
			e.mu.Lock()
			e.outdatedClient = &OutdatedClientNotice{
				MinVersion:     minVer,
				CurrentVersion: AppVersion,
				DownloadURL:    dlURL,
			}
			e.mu.Unlock()
			e.emitSnapshot()
			return true
		}
	}
	return false
}

// --- Space Listing, Mounting & Controls ---

func (e *Engine) ListAvailableSpaces(ctx context.Context) ([]api.Space, error) {
	spaces, err := e.apiClient.ListSpaces(ctx)
	if err != nil {
		e.checkRevokedError(ctx, err)
		return nil, err
	}
	if spaces == nil {
		spaces = make([]api.Space, 0)
	}
	return spaces, nil
}

func (e *Engine) ListSpaceFolders(ctx context.Context, spaceID, parentID string) ([]api.TreeNode, error) {
	nodes, err := e.apiClient.ListSpaceTree(ctx, spaceID, parentID)
	if err != nil {
		e.checkRevokedError(ctx, err)
		return nil, err
	}
	folders := make([]api.TreeNode, 0, len(nodes))
	for _, n := range nodes {
		if n.Kind == "folder" {
			folders = append(folders, n)
		}
	}
	return folders, nil
}

func (e *Engine) MountSpace(ctx context.Context, req MountSpaceRequest) (state.MountedSpace, error) {
	if strings.TrimSpace(req.SpaceID) == "" || strings.TrimSpace(req.LocalPath) == "" {
		return state.MountedSpace{}, errors.New("spaceId and localPath are required")
	}
	eff := e.cfg.Effective()
	mode := req.SyncMode
	if mode != config.SyncModeManual && mode != config.SyncModeAuto {
		mode = eff.EffectiveSyncMode
	}
	if !eff.AllowAutoSync && mode == config.SyncModeAuto {
		mode = config.SyncModeManual
	}
	if !eff.AllowSelectiveSubtreePull {
		req.RootNodeID = ""
		req.Prefix = ""
	}

	absLocal, err := filepath.Abs(req.LocalPath)
	if err != nil {
		return state.MountedSpace{}, err
	}
	if err := os.MkdirAll(winpath.LongPath(absLocal), 0o755); err != nil {
		return state.MountedSpace{}, err
	}

	hydMode := req.HydrationMode
	if hydMode != config.HydrationModeFull && hydMode != config.HydrationModeOnDemand {
		hydMode = eff.EffectiveHydrationMode
	}
	if !eff.AllowOnDemandHydration {
		hydMode = config.HydrationModeFull
	}

	sp := state.MountedSpace{
		SpaceID:       req.SpaceID,
		SpaceName:     req.SpaceName,
		LocalPath:     absLocal,
		RootNodeID:    strings.TrimSpace(req.RootNodeID),
		Prefix:        winpath.NormalizeRelPath(req.Prefix),
		SyncMode:      mode,
		HydrationMode: hydMode,
	}
	if sp.SpaceName == "" {
		sp.SpaceName = sp.SpaceID
	}
	if err := e.db.UpsertMountedSpace(ctx, sp); err != nil {
		return state.MountedSpace{}, err
	}

	e.registerAndConnectSpaceCFAPI(sp)

	// Register mounted spaceId with server client record (best-effort).
	if acc, aErr := e.db.GetAccount(ctx); aErr == nil && acc.ClientID != "" {
		allSpaces, _ := e.db.ListMountedSpaces(ctx)
		ids := make([]string, 0, len(allSpaces))
		for _, s := range allSpaces {
			ids = append(ids, s.SpaceID)
		}
		_, _ = e.apiClient.RegisterClient(ctx, api.RegisterClientRequest{
			ClientID:       acc.ClientID,
			InstallationID: e.cfg.Prefs().InstallationID,
			DeviceName:     acc.DeviceName,
			DeviceKind:     "desktop",
			Platform:       runtime.GOOS,
			OSVersion:      winint.OSVersionString(),
			Arch:           runtime.GOARCH,
			AppVersion:     AppVersion,
			RootPathHint:   sp.LocalPath,
			SpaceIDs:       ids,
		})
	}

	// Perform initial baseline pull before starting fsnotify so initial downloads don't churn events.
	if _, err := e.PullSpace(ctx, sp.SpaceID); err != nil {
		// Roll back partial mount state so failed mounts never leave orphaned spaces or CFAPI locks.
		if reg, ok := e.onDemandRegistrar(); ok {
			_ = reg.DisconnectSyncRoot(sp.LocalPath)
		}
		_ = e.cfapi.UnregisterRoot(sp.LocalPath)
		_ = e.db.DeleteMountedSpace(ctx, sp.SpaceID)
		e.emitSnapshot()
		return state.MountedSpace{}, err
	}

	e.mu.RLock()
	runCtx := e.runCtx
	e.mu.RUnlock()
	if runCtx != nil {
		_ = e.ensureSpaceWatcher(runCtx, sp)
		e.refreshRealtimeSubscriptions(runCtx)
	}
	e.emitSnapshot()
	return e.db.GetMountedSpace(ctx, sp.SpaceID)
}

func (e *Engine) UnmountSpace(ctx context.Context, spaceID string, deleteLocal bool) error {
	sp, err := e.db.GetMountedSpace(ctx, spaceID)
	if err != nil {
		return err
	}
	e.stopSpaceWatcher(spaceID)
	if reg, ok := e.onDemandRegistrar(); ok {
		_ = reg.DisconnectSyncRoot(sp.LocalPath)
	}
	_ = e.cfapi.UnregisterRoot(sp.LocalPath)
	if err := e.db.DeleteMountedSpace(ctx, spaceID); err != nil {
		return err
	}
	if deleteLocal {
		_ = os.RemoveAll(winpath.LongPath(sp.LocalPath))
	}
	e.mu.Lock()
	delete(e.pendingBySpace, spaceID)
	runCtx := e.runCtx
	e.mu.Unlock()
	if runCtx != nil {
		e.refreshRealtimeSubscriptions(runCtx)
	}
	e.emitSnapshot()
	return nil
}

func (e *Engine) SetSpacePaused(ctx context.Context, spaceID string, paused bool) error {
	if err := e.db.SetSpacePaused(ctx, spaceID, paused); err != nil {
		return err
	}
	if paused {
		e.stopSpaceWatcher(spaceID)
	} else {
		sp, err := e.db.GetMountedSpace(ctx, spaceID)
		if err == nil {
			e.mu.RLock()
			runCtx := e.runCtx
			e.mu.RUnlock()
			if runCtx != nil {
				_ = e.ensureSpaceWatcher(runCtx, sp)
			}
		}
	}
	e.mu.RLock()
	runCtx := e.runCtx
	e.mu.RUnlock()
	if runCtx != nil {
		e.refreshRealtimeSubscriptions(runCtx)
	}
	e.emitSnapshot()
	return nil
}

func (e *Engine) SetSpaceSyncMode(ctx context.Context, spaceID, mode string) error {
	if mode != config.SyncModeManual && mode != config.SyncModeAuto {
		return errors.New("invalid sync mode")
	}
	if mode == config.SyncModeAuto && !e.cfg.Effective().AllowAutoSync {
		return errors.New("automatic sync mode is disabled by administrator policy")
	}
	if err := e.db.SetSpaceMode(ctx, spaceID, mode); err != nil {
		return err
	}
	e.emitSnapshot()
	return nil
}

// --- Pull Engine (Baseline Manifest + Incremental Changes + ACL Full Reconciliation) ---

type PullResult struct {
	SpaceID       string `json:"spaceId"`
	FullReconcile bool   `json:"fullReconcile"`
	ACLChanged    bool   `json:"aclChanged"`
	Downloaded    int    `json:"downloaded"`
	Removed       int    `json:"removed"`
	HeadRevision  int64  `json:"headRevision"`
	ACLEpoch      int64  `json:"aclEpoch"`
}

// SyncSpaceResult summarizes a full bidirectional sync cycle (Pull cloud -> Scan local -> Auto-push if auto mode).
type SyncSpaceResult struct {
	SpaceID      string `json:"spaceId"`
	SyncMode     string `json:"syncMode"`
	Pulled       int    `json:"pulled"`
	Removed      int    `json:"removed"`
	PendingLocal int    `json:"pendingLocal"`
	Pushed       int    `json:"pushed"`
	Conflicts    int    `json:"conflicts"`
	Denied       int    `json:"denied"`
	HeadRevision int64  `json:"headRevision"`
}

// SyncSpace runs an explicit bidirectional sync pass for one mounted space:
// 1) Pull latest cloud changes (clone/update local workspace),
// 2) Scan local filesystem for additions/edits/moves/deletions,
// 3) In auto sync mode (when no conflicts/denied ops), upload and commit local changes automatically;
//    in manual sync mode, surface pending counts so the user can review and push in the Changes tab.
func (e *Engine) SyncSpace(ctx context.Context, spaceID string) (SyncSpaceResult, error) {
	sp, err := e.db.GetMountedSpace(ctx, spaceID)
	if err != nil {
		return SyncSpaceResult{}, err
	}
	eff := e.cfg.Effective()
	mode := sp.SyncMode
	if mode == "" {
		mode = eff.EffectiveSyncMode
	}

	pullRes, err := e.PullSpace(ctx, spaceID)
	if err != nil {
		return SyncSpaceResult{}, err
	}

	out := SyncSpaceResult{
		SpaceID:      spaceID,
		SyncMode:     mode,
		Pulled:       pullRes.Downloaded,
		Removed:      pullRes.Removed,
		HeadRevision: pullRes.HeadRevision,
	}

	diff, err := e.ScanSpacePending(ctx, spaceID)
	if err != nil {
		return out, err
	}
	out.PendingLocal = len(diff.Ops)
	out.Conflicts = len(diff.Conflicts)
	out.Denied = len(diff.DeniedOps)

	if len(diff.Ops) > 0 && mode == config.SyncModeAuto && eff.AllowAutoSync {
		plan, pErr := e.PlanSpacePush(ctx, spaceID, diff.Ops)
		if pErr != nil {
			return out, pErr
		}
		out.Conflicts = len(plan.Conflicts)
		out.Denied = len(plan.DeniedOps)
		if len(plan.Conflicts) == 0 && len(plan.DeniedOps) == 0 {
			commitRes, cErr := e.CommitSpacePush(ctx, CommitPushRequest{
				SpaceID:        spaceID,
				PlanID:         plan.PlanID,
				Operations:     diff.Ops,
				Summary:        "Sync local changes",
				ConflictPolicy: "abort",
			})
			if cErr != nil {
				return out, cErr
			}
			out.Pushed = len(diff.Ops)
			out.PendingLocal = 0
			if commitRes.RevisionNo > 0 {
				out.HeadRevision = commitRes.RevisionNo
			}
		}
	}

	e.emitSnapshot()
	return out, nil
}

func (e *Engine) PullSpace(ctx context.Context, spaceID string) (PullResult, error) {
	mu := e.spaceMutex(spaceID)
	mu.Lock()
	defer mu.Unlock()

	sp, err := e.db.GetMountedSpace(ctx, spaceID)
	if err != nil {
		return PullResult{}, err
	}
	if sp.Paused {
		return PullResult{SpaceID: spaceID, HeadRevision: sp.HeadRevision, ACLEpoch: sp.ACLEpoch}, nil
	}

	e.setSpaceSyncing(spaceID, true)
	defer e.setSpaceSyncing(spaceID, false)

	if sp.HeadRevision == 0 {
		return e.reconcileManifestLocked(ctx, sp, false)
	}

	changes, err := e.apiClient.GetChanges(ctx, spaceID, sp.HeadRevision, sp.ACLEpoch, 500)
	if err != nil {
		if e.checkRevokedError(ctx, err) {
			return PullResult{}, err
		}
		_ = e.db.UpdateSpaceCursor(ctx, spaceID, sp.HeadRevision, sp.ACLEpoch, err.Error())
		return PullResult{}, err
	}

	if changes.ACLChanged || changes.FullResyncRequired {
		res, rErr := e.reconcileManifestLocked(ctx, sp, changes.ACLChanged)
		if rErr != nil {
			return res, rErr
		}
		if changes.ACLChanged {
			_ = e.db.AppendEvent(ctx, state.SyncEvent{
				SpaceID: spaceID,
				Level:   "warn",
				Code:    "space.acl_reconciled",
				Message: fmt.Sprintf("Permissions changed in %s; reconciled local files (%d removed)", sp.SpaceName, res.Removed),
			})
			e.emit("notification", map[string]any{
				"level":   "warn",
				"code":    "space.acl_reconciled",
				"spaceId": spaceID,
				"removed": res.Removed,
			})
		}
		return res, nil
	}

	// Apply incremental changes in order
	res := PullResult{
		SpaceID:      spaceID,
		HeadRevision: changes.HeadRevision,
		ACLEpoch:     changes.ACLEpoch,
	}
	useOnDemandCF := sp.HydrationMode == config.HydrationModeOnDemand && e.cfg.Effective().AllowOnDemandHydration
	ensureLocalFolder := func(nodeID, relPath string, versionNo int64) {
		osPath, pErr := winpath.ToOSPath(sp.LocalPath, relPath)
		if pErr != nil {
			return
		}
		e.suppressor.Suppress(spaceID, relPath, 4*time.Second)
		if mkErr := os.MkdirAll(osPath, 0o755); mkErr == nil {
			id := winint.GetFileIdentity(osPath)
			_ = e.db.UpsertSyncedNode(ctx, state.SyncedNode{
				SpaceID:      spaceID,
				NodeID:       nodeID,
				RelPath:      relPath,
				Kind:         "folder",
				VersionNo:    versionNo,
				VolumeSerial: id.VolumeSerial,
				FileIndexHi:  id.FileIndexHi,
				FileIndexLo:  id.FileIndexLo,
			})
			if useOnDemandCF {
				_ = e.cfapi.SetInSync(osPath, true)
			}
		}
	}
	for _, ch := range changes.Changes {
		relPath, inSubtree := stripSubtreePrefix(ch.Path, sp.Prefix)
		if !inSubtree && ch.Op != "move" {
			continue
		}
		switch ch.Op {
		case "mkdir", "create_folder":
			if !inSubtree || relPath == "" {
				continue
			}
			ensureLocalFolder(ch.NodeID, relPath, ch.VersionNo)
		case "add", "modify", "upsert", "upsert_file", "create_file", "update_file", "restore":
			if !inSubtree || relPath == "" {
				continue
			}
			if ch.Kind == "folder" {
				ensureLocalFolder(ch.NodeID, relPath, ch.VersionNo)
				continue
			}
			if dlErr := e.downloadAndRecordNode(ctx, sp, ch.NodeID, relPath, ch.VersionNo, ch.BlobHash, ch.SizeBytes); dlErr != nil {
				return res, dlErr
			}
			res.Downloaded++
		case "move":
			oldRel, oldIn := stripSubtreePrefix(ch.OldPath, sp.Prefix)
			newRel, newIn := stripSubtreePrefix(ch.Path, sp.Prefix)
			if oldIn && newIn && oldRel != "" && newRel != "" {
				oldOS, e1 := winpath.ToOSPath(sp.LocalPath, oldRel)
				newOS, e2 := winpath.ToOSPath(sp.LocalPath, newRel)
				if e1 == nil && e2 == nil {
					_ = os.MkdirAll(filepath.Dir(newOS), 0o755)
					e.suppressor.Suppress(spaceID, oldRel, 4*time.Second)
					e.suppressor.Suppress(spaceID, newRel, 4*time.Second)
					if os.Rename(oldOS, newOS) == nil {
						prev, _ := e.db.GetSyncedNodeByRelPath(ctx, spaceID, oldRel)
						_ = e.db.DeleteSyncedNode(ctx, spaceID, oldRel)
						id := winint.GetFileIdentity(newOS)
						prev.SpaceID = spaceID
						prev.NodeID = ch.NodeID
						prev.RelPath = newRel
						if ch.Kind != "" {
							prev.Kind = ch.Kind
						}
						if ch.VersionNo > 0 {
							prev.VersionNo = ch.VersionNo
						}
						prev.VolumeSerial = id.VolumeSerial
						prev.FileIndexHi = id.FileIndexHi
						prev.FileIndexLo = id.FileIndexLo
						_ = e.db.UpsertSyncedNode(ctx, prev)
					} else if ch.Kind == "file" {
						_ = e.downloadAndRecordNode(ctx, sp, ch.NodeID, newRel, ch.VersionNo, ch.BlobHash, ch.SizeBytes)
						res.Downloaded++
					}
				}
			} else if oldIn && !newIn && oldRel != "" {
				e.removeLocalPathSafe(ctx, sp, oldRel)
				res.Removed++
			} else if !oldIn && newIn && newRel != "" && ch.Kind == "file" {
				_ = e.downloadAndRecordNode(ctx, sp, ch.NodeID, newRel, ch.VersionNo, ch.BlobHash, ch.SizeBytes)
				res.Downloaded++
			}
		case "delete":
			if !inSubtree || relPath == "" {
				continue
			}
			e.removeLocalPathSafe(ctx, sp, relPath)
			res.Removed++
		}
	}

	_ = e.db.UpdateSpaceCursor(ctx, spaceID, changes.HeadRevision, changes.ACLEpoch, "")
	if cid := e.apiClient.ClientID(); cid != "" {
		_ = e.apiClient.UpdateClientCursor(ctx, cid, spaceID, changes.HeadRevision, changes.ACLEpoch)
	}
	return res, nil
}

func (e *Engine) reconcileManifestLocked(ctx context.Context, sp state.MountedSpace, aclChanged bool) (PullResult, error) {
	allItems := make([]api.ManifestItem, 0)
	var cursor string
	var headRev, aclEpoch int64

	for {
		page, err := e.apiClient.GetManifest(ctx, sp.SpaceID, cursor, sp.RootNodeID, sp.Prefix, 500)
		if err != nil {
			if e.checkRevokedError(ctx, err) {
				return PullResult{}, err
			}
			_ = e.db.UpdateSpaceCursor(ctx, sp.SpaceID, sp.HeadRevision, sp.ACLEpoch, err.Error())
			return PullResult{}, err
		}
		headRev = page.HeadRevision
		aclEpoch = page.ACLEpoch
		allItems = append(allItems, page.Items...)
		if !page.HasMore || page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}

	prevNodes, _ := e.db.ListSyncedNodes(ctx, sp.SpaceID)
	prevByPath := make(map[string]state.SyncedNode, len(prevNodes))
	for _, n := range prevNodes {
		prevByPath[winpath.NormalizeRelPath(n.RelPath)] = n
	}

	remoteSet := make(map[string]api.ManifestItem, len(allItems))
	folders := make([]api.ManifestItem, 0)
	files := make([]api.ManifestItem, 0)
	cloudPointers := make([]api.ManifestItem, 0)
	for _, it := range allItems {
		rel, ok := stripSubtreePrefix(it.Path, sp.Prefix)
		if !ok || rel == "" {
			continue
		}
		if winpath.ValidateRelPath(rel) != nil {
			continue
		}
		it.Path = rel
		if isCloudPointerManifestItem(it) {
			pointerPath := rel
			if !strings.HasSuffix(strings.ToLower(pointerPath), ".kanri.url") {
				pointerPath += ".kanri.url"
			}
			it.Path = pointerPath
			remoteSet[pointerPath] = it
			cloudPointers = append(cloudPointers, it)
			continue
		}
		remoteSet[rel] = it
		if it.Kind == "folder" {
			folders = append(folders, it)
		} else {
			files = append(files, it)
		}
	}

	// 1. Create folders first
	newNodes := make([]state.SyncedNode, 0, len(allItems))
	useOnDemandCF := sp.HydrationMode == config.HydrationModeOnDemand && e.cfg.Effective().AllowOnDemandHydration
	for _, f := range folders {
		osPath, pErr := winpath.ToOSPath(sp.LocalPath, f.Path)
		if pErr != nil {
			continue
		}
		e.suppressor.Suppress(sp.SpaceID, f.Path, 4*time.Second)
		if mkErr := os.MkdirAll(osPath, 0o755); mkErr != nil {
			_ = e.db.UpdateSpaceCursor(ctx, sp.SpaceID, sp.HeadRevision, sp.ACLEpoch, mkErr.Error())
			return PullResult{}, mkErr
		}
		id := winint.GetFileIdentity(osPath)
		if useOnDemandCF {
			_ = e.cfapi.SetInSync(osPath, true)
		}
		newNodes = append(newNodes, state.SyncedNode{
			SpaceID:      sp.SpaceID,
			NodeID:       f.NodeID,
			RelPath:      f.Path,
			Kind:         "folder",
			VersionNo:    f.VersionNo,
			VolumeSerial: id.VolumeSerial,
			FileIndexHi:  id.FileIndexHi,
			FileIndexLo:  id.FileIndexLo,
		})
	}

	// 2. Download missing or changed files with bounded concurrency (dynamic MaxConcurrentDownloads)
	maxDl := max(e.cfg.Effective().MaxConcurrentDownloads, 1)
	var mu sync.Mutex
	downloaded := 0
	eg, egCtx := errgroup.WithContext(ctx)
	eg.SetLimit(maxDl)

	for _, item := range files {
		it := item
		eg.Go(func() error {
			osPath, pErr := winpath.ToOSPath(sp.LocalPath, it.Path)
			if pErr != nil {
				return nil
			}
			needDownload := true
			if prev, existed := prevByPath[it.Path]; existed && prev.BlobHash == it.BlobHash && it.BlobHash != "" {
				if st, stErr := os.Stat(osPath); stErr == nil && !st.IsDir() && st.Size() == it.SizeBytes {
					needDownload = false
				}
			}
			if needDownload {
				e.suppressor.Suppress(sp.SpaceID, it.Path, 5*time.Second)
				createdPlaceholder := false
				if sp.HydrationMode == config.HydrationModeOnDemand && e.cfg.Effective().AllowOnDemandHydration {
					if reg, ok := e.onDemandRegistrar(); ok {
						fileIdentity := it.NodeID + ":" + it.Path
						if pErr := reg.CreatePlaceholder(sp.LocalPath, it.Path, fileIdentity, it.SizeBytes, time.Now().UnixNano()); pErr == nil {
							createdPlaceholder = true
						}
					}
				}
				if !createdPlaceholder {
					if dlErr := e.transfers.DownloadFile(egCtx, sp.SpaceID, it.NodeID, it.Path, osPath, it.BlobHash, it.SizeBytes); dlErr != nil {
						return dlErr
					}
					mu.Lock()
					downloaded++
					mu.Unlock()
				}
			}
			st, _ := os.Stat(osPath)
			var mtimeNs int64
			if st != nil {
				mtimeNs = st.ModTime().UnixNano()
			}
			id := winint.GetFileIdentity(osPath)
			if useOnDemandCF {
				_ = e.cfapi.SetInSync(osPath, true)
			}
			mu.Lock()
			newNodes = append(newNodes, state.SyncedNode{
				SpaceID:      sp.SpaceID,
				NodeID:       it.NodeID,
				RelPath:      it.Path,
				Kind:         "file",
				VersionNo:    it.VersionNo,
				BlobHash:     it.BlobHash,
				SizeBytes:    it.SizeBytes,
				LocalMtimeNs: mtimeNs,
				VolumeSerial: id.VolumeSerial,
				FileIndexHi:  id.FileIndexHi,
				FileIndexLo:  id.FileIndexLo,
			})
			mu.Unlock()
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		if e.checkRevokedError(ctx, err) {
			return PullResult{}, err
		}
		_ = e.db.UpdateSpaceCursor(ctx, sp.SpaceID, sp.HeadRevision, sp.ACLEpoch, err.Error())
		return PullResult{}, err
	}

	// 2b. Materialize read-only .kanri.url cloud pointers for shortcuts and cloud-native docs (.kbase/.ksheet/.kboard)
	serverBase := strings.TrimRight(strings.TrimSpace(e.publicBaseURL), "/")
	if serverBase == "" {
		serverBase = strings.TrimRight(strings.TrimSpace(e.apiClient.BaseURL()), "/")
	}
	for _, ptr := range cloudPointers {
		osPath, pErr := winpath.ToOSPath(sp.LocalPath, ptr.Path)
		if pErr != nil {
			continue
		}
		_ = os.MkdirAll(filepath.Dir(osPath), 0o755)
		e.suppressor.Suppress(sp.SpaceID, ptr.Path, 4*time.Second)
		targetURL := fmt.Sprintf("%s/spaces/%s/node/%s", serverBase, sp.SpaceID, ptr.NodeID)
		content := fmt.Sprintf("[InternetShortcut]\r\nURL=%s\r\n", targetURL)
		_ = os.WriteFile(osPath, []byte(content), 0o444)
		newNodes = append(newNodes, state.SyncedNode{
			SpaceID:   sp.SpaceID,
			NodeID:    ptr.NodeID,
			RelPath:   ptr.Path,
			Kind:      "cloud_pointer",
			VersionNo: ptr.VersionNo,
		})
	}

	// 3. Remove previously synced files/folders that vanished from remote manifest (deleted or ACL revoked / preview-only!)
	removed := 0
	for rel, prev := range prevByPath {
		if _, stillAccessible := remoteSet[rel]; !stillAccessible {
			if osPath, pErr := winpath.ToOSPath(sp.LocalPath, rel); pErr == nil {
				e.suppressor.Suppress(sp.SpaceID, rel, 4*time.Second)
				if prev.Kind == "folder" {
					_ = os.RemoveAll(osPath)
				} else {
					_ = os.Remove(osPath)
				}
				removed++
			}
		}
	}

	if err := e.db.ReplaceSyncedNodes(ctx, sp.SpaceID, newNodes); err != nil {
		return PullResult{}, err
	}
	if err := e.db.UpdateSpaceCursor(ctx, sp.SpaceID, headRev, aclEpoch, ""); err != nil {
		return PullResult{}, err
	}
	if cid := e.apiClient.ClientID(); cid != "" {
		_ = e.apiClient.UpdateClientCursor(ctx, cid, sp.SpaceID, headRev, aclEpoch)
	}

	return PullResult{
		SpaceID:       sp.SpaceID,
		FullReconcile: true,
		ACLChanged:    aclChanged,
		Downloaded:    downloaded,
		Removed:       removed,
		HeadRevision:  headRev,
		ACLEpoch:      aclEpoch,
	}, nil
}

func (e *Engine) downloadAndRecordNode(ctx context.Context, sp state.MountedSpace, nodeID, relPath string, versionNo int64, blobHash string, sizeBytes int64) error {
	osPath, err := winpath.ToOSPath(sp.LocalPath, relPath)
	if err != nil {
		return err
	}
	e.suppressor.Suppress(sp.SpaceID, relPath, 5*time.Second)
	if err := e.transfers.DownloadFile(ctx, sp.SpaceID, nodeID, relPath, osPath, blobHash, sizeBytes); err != nil {
		return err
	}
	st, _ := os.Stat(osPath)
	var mtimeNs int64
	if st != nil {
		mtimeNs = st.ModTime().UnixNano()
		if sizeBytes == 0 {
			sizeBytes = st.Size()
		}
	}
	id := winint.GetFileIdentity(osPath)
	_ = e.cfapi.SetInSync(osPath, true)
	return e.db.UpsertSyncedNode(ctx, state.SyncedNode{
		SpaceID:      sp.SpaceID,
		NodeID:       nodeID,
		RelPath:      relPath,
		Kind:         "file",
		VersionNo:    versionNo,
		BlobHash:     blobHash,
		SizeBytes:    sizeBytes,
		LocalMtimeNs: mtimeNs,
		VolumeSerial: id.VolumeSerial,
		FileIndexHi:  id.FileIndexHi,
		FileIndexLo:  id.FileIndexLo,
	})
}

func (e *Engine) removeLocalPathSafe(ctx context.Context, sp state.MountedSpace, relPath string) {
	if osPath, err := winpath.ToOSPath(sp.LocalPath, relPath); err == nil {
		e.suppressor.Suppress(sp.SpaceID, relPath, 4*time.Second)
		_ = os.RemoveAll(osPath)
	}
	_ = e.db.DeleteSyncedNode(ctx, sp.SpaceID, relPath)
}

// --- Scan, Plan & Commit Push Engine ---

func (e *Engine) ScanSpacePending(ctx context.Context, spaceID string) (SpacePendingSummary, error) {
	sp, err := e.db.GetMountedSpace(ctx, spaceID)
	if err != nil {
		return SpacePendingSummary{}, err
	}
	baseline, err := e.db.ListSyncedNodes(ctx, spaceID)
	if err != nil {
		return SpacePendingSummary{}, err
	}
	matcher := ignore.LoadForRoot(sp.LocalPath, e.cfg.Effective().IgnoredFilenamePatterns)
	diff, err := scanner.ScanAndDiff(ctx, sp.LocalPath, baseline, matcher)
	if err != nil {
		return SpacePendingSummary{}, err
	}

	// Preserve any existing unresolved conflicts/deniedOps for still-present paths.
	e.mu.Lock()
	prev := e.pendingBySpace[spaceID]
	summary := &SpacePendingSummary{
		SpaceID:       spaceID,
		Ops:           diff.Ops,
		InvalidPaths:  diff.InvalidPaths,
		Conflicts:     make([]api.SyncConflict, 0),
		DeniedOps:     make([]api.SyncDenied, 0),
		AddedCount:    diff.AddedCount,
		ModifiedCount: diff.ModifiedCount,
		MovedCount:    diff.MovedCount,
		DeletedCount:  diff.DeletedCount,
	}
	if summary.Ops == nil {
		summary.Ops = make([]api.PushOp, 0)
	}
	if summary.InvalidPaths == nil {
		summary.InvalidPaths = make([]winpath.Issue, 0)
	}
	if prev != nil {
		if prev.Conflicts != nil {
			summary.Conflicts = prev.Conflicts
		}
		if prev.DeniedOps != nil {
			summary.DeniedOps = prev.DeniedOps
		}
		summary.LastPlanID = prev.LastPlanID
	}
	if len(summary.Ops) == 0 && len(summary.InvalidPaths) == 0 && len(summary.Conflicts) == 0 && len(summary.DeniedOps) == 0 {
		delete(e.pendingBySpace, spaceID)
	} else {
		e.pendingBySpace[spaceID] = summary
	}
	e.mu.Unlock()
	e.emitSnapshot()
	return *summary, nil
}

func (e *Engine) PlanSpacePush(ctx context.Context, spaceID string, selectedOps []api.PushOp) (api.PlanPushResponse, error) {
	sp, err := e.db.GetMountedSpace(ctx, spaceID)
	if err != nil {
		return api.PlanPushResponse{}, err
	}
	if len(selectedOps) == 0 {
		diff, dErr := e.ScanSpacePending(ctx, spaceID)
		if dErr != nil {
			return api.PlanPushResponse{}, dErr
		}
		selectedOps = diff.Ops
	}
	if len(selectedOps) == 0 {
		return api.PlanPushResponse{
			SpaceID:       spaceID,
			MissingHashes: make([]string, 0),
			Conflicts:     make([]api.SyncConflict, 0),
			DeniedOps:     make([]api.SyncDenied, 0),
		}, nil
	}

	// Normalize op enums (create_file/update_file -> upsert_file, create_folder -> mkdir) and apply subtree prefix.
	wireOps := toWirePushOps(selectedOps, sp.Prefix)

	plan, err := e.apiClient.PlanPush(ctx, spaceID, api.PlanPushRequest{
		ClientID:     e.apiClient.ClientID(),
		BaseRevision: sp.HeadRevision,
		Operations:   wireOps,
	})
	if err != nil {
		e.checkRevokedError(ctx, err)
		return api.PlanPushResponse{}, err
	}
	if plan.MissingHashes == nil {
		plan.MissingHashes = make([]string, 0)
	}
	if plan.Conflicts == nil {
		plan.Conflicts = make([]api.SyncConflict, 0)
	}
	if plan.DeniedOps == nil {
		plan.DeniedOps = make([]api.SyncDenied, 0)
	}

	e.mu.Lock()
	cur := e.pendingBySpace[spaceID]
	if cur == nil {
		cur = &SpacePendingSummary{SpaceID: spaceID, Ops: selectedOps}
		e.pendingBySpace[spaceID] = cur
	}
	cur.LastPlanID = plan.PlanID
	cur.Conflicts = plan.Conflicts
	cur.DeniedOps = plan.DeniedOps
	e.mu.Unlock()
	e.emitSnapshot()
	return plan, nil
}

func (e *Engine) CommitSpacePush(ctx context.Context, req CommitPushRequest) (api.CommitPushResponse, error) {
	mu := e.spaceMutex(req.SpaceID)
	mu.Lock()
	defer mu.Unlock()

	sp, err := e.db.GetMountedSpace(ctx, req.SpaceID)
	if err != nil {
		return api.CommitPushResponse{}, err
	}
	ops := req.Operations
	if len(ops) == 0 {
		e.mu.RLock()
		if cur := e.pendingBySpace[req.SpaceID]; cur != nil {
			ops = append([]api.PushOp(nil), cur.Ops...)
			if req.PlanID == "" {
				req.PlanID = cur.LastPlanID
			}
		}
		e.mu.RUnlock()
	}
	if len(ops) == 0 {
		return api.CommitPushResponse{SpaceID: req.SpaceID}, nil
	}

	e.setSpaceSyncing(req.SpaceID, true)
	defer e.setSpaceSyncing(req.SpaceID, false)

	// Re-plan if no planId provided so we discover missingHashes & grants cleanly.
	wireOps := toWirePushOps(ops, sp.Prefix)
	plan, err := e.apiClient.PlanPush(ctx, req.SpaceID, api.PlanPushRequest{
		ClientID:     e.apiClient.ClientID(),
		BaseRevision: sp.HeadRevision,
		Operations:   wireOps,
	})
	if err != nil {
		e.checkRevokedError(ctx, err)
		return api.CommitPushResponse{}, err
	}

	policy := strings.TrimSpace(req.ConflictPolicy)
	if policy == "" {
		policy = "abort"
	}
	if policy == "abort" && (len(plan.Conflicts) > 0 || len(plan.DeniedOps) > 0) {
		e.mu.Lock()
		if cur := e.pendingBySpace[req.SpaceID]; cur != nil {
			cur.Conflicts = plan.Conflicts
			cur.DeniedOps = plan.DeniedOps
			cur.LastPlanID = plan.PlanID
		} else {
			e.pendingBySpace[req.SpaceID] = &SpacePendingSummary{
				SpaceID:    req.SpaceID,
				Ops:        ops,
				Conflicts:  plan.Conflicts,
				DeniedOps:  plan.DeniedOps,
				LastPlanID: plan.PlanID,
			}
		}
		e.mu.Unlock()
		e.emitSnapshot()
		if len(plan.Conflicts) > 0 {
			return api.CommitPushResponse{
				SpaceID:   req.SpaceID,
				Conflicts: plan.Conflicts,
				DeniedOps: plan.DeniedOps,
			}, errors.New("sync conflicts require user resolution")
		}
		first := plan.DeniedOps[0]
		return api.CommitPushResponse{
			SpaceID:   req.SpaceID,
			Conflicts: plan.Conflicts,
			DeniedOps: plan.DeniedOps,
		}, fmt.Errorf("sync denied (%s: %s)", first.Path, first.Reason)
	}

	// Upload every missing blob with bounded concurrency & resumable checkpoints.
	grantByHash := make(map[string]*api.PlanUploadGrant, len(plan.UploadGrants))
	for i := range plan.UploadGrants {
		g := plan.UploadGrants[i]
		grantByHash[strings.ToLower(g.SHA256)] = &g
	}
	opByHash := make(map[string]api.PushOp, len(ops))
	for _, op := range ops {
		if op.BlobHash != "" {
			opByHash[strings.ToLower(op.BlobHash)] = op
		}
	}

	maxUp := max(e.cfg.Effective().MaxConcurrentUploads, 1)
	eg, egCtx := errgroup.WithContext(ctx)
	eg.SetLimit(maxUp)
	for _, rawHash := range plan.MissingHashes {
		h := strings.ToLower(strings.TrimSpace(rawHash))
		op, ok := opByHash[h]
		if !ok {
			continue
		}
		grant := grantByHash[h]
		eg.Go(func() error {
			localPath, pErr := winpath.ToOSPath(sp.LocalPath, op.Path)
			if pErr != nil {
				return pErr
			}
			return e.transfers.UploadBlob(egCtx, sp.SpaceID, op.Path, localPath, h, op.MIMEType, op.SizeBytes, grant)
		})
	}
	if err := eg.Wait(); err != nil {
		e.checkRevokedError(ctx, err)
		return api.CommitPushResponse{}, err
	}

	commitRes, err := e.apiClient.CommitPush(ctx, req.SpaceID, api.CommitPushRequest{
		PlanID:         plan.PlanID,
		ClientID:       e.apiClient.ClientID(),
		Summary:        req.Summary,
		ConflictPolicy: policy,
		Operations:     wireOps,
	})
	if err != nil {
		e.checkRevokedError(ctx, err)
		return api.CommitPushResponse{}, err
	}

	// Refresh local SQLite baseline by reconciling from remote revision (also pulls keep_renamed / latest versions cleanly).
	_ = e.db.UpdateSpaceCursor(ctx, sp.SpaceID, sp.HeadRevision, sp.ACLEpoch, "")
	if _, rErr := e.reconcileManifestLocked(ctx, sp, false); rErr != nil {
		// At minimum advance cursor to commit revision.
		_ = e.db.UpdateSpaceCursor(ctx, sp.SpaceID, commitRes.RevisionNo, commitRes.ACLEpoch, "")
	}

	e.mu.Lock()
	if len(commitRes.DeniedOps) > 0 {
		e.pendingBySpace[req.SpaceID] = &SpacePendingSummary{
			SpaceID:   req.SpaceID,
			DeniedOps: commitRes.DeniedOps,
		}
	} else {
		delete(e.pendingBySpace, req.SpaceID)
	}
	e.mu.Unlock()

	_ = e.db.AppendEvent(ctx, state.SyncEvent{
		SpaceID: req.SpaceID,
		Level:   "info",
		Code:    "sync.batch_committed",
		Message: fmt.Sprintf("Committed +%d ~%d →%d -%d (rev #%d)", commitRes.AddedCount, commitRes.ModifiedCount, commitRes.MovedCount, commitRes.DeletedCount, commitRes.RevisionNo),
	})
	e.emitSnapshot()
	return commitRes, nil
}

// RevertLocalNodeToCloud discards an unauthorized/denied local edit by pulling the cloud version back down.
func (e *Engine) RevertLocalNodeToCloud(ctx context.Context, spaceID, relPath string) error {
	mu := e.spaceMutex(spaceID)
	mu.Lock()
	defer mu.Unlock()

	sp, err := e.db.GetMountedSpace(ctx, spaceID)
	if err != nil {
		return err
	}
	normRel := winpath.NormalizeRelPath(relPath)
	node, err := e.db.GetSyncedNodeByRelPath(ctx, spaceID, normRel)
	if err != nil {
		// Node was created locally without cloud permission; remove the unauthorized local copy.
		if osPath, pErr := winpath.ToOSPath(sp.LocalPath, normRel); pErr == nil {
			e.suppressor.Suppress(spaceID, normRel, 4*time.Second)
			_ = os.RemoveAll(osPath)
		}
	} else if node.Kind == "file" {
		if err := e.downloadAndRecordNode(ctx, sp, node.NodeID, normRel, node.VersionNo, node.BlobHash, node.SizeBytes); err != nil {
			return err
		}
	}

	// Clear matching deniedOp alert
	e.mu.Lock()
	if cur := e.pendingBySpace[spaceID]; cur != nil {
		filtered := cur.DeniedOps[:0]
		for _, d := range cur.DeniedOps {
			if winpath.NormalizeRelPath(d.Path) != normRel {
				filtered = append(filtered, d)
			}
		}
		cur.DeniedOps = filtered
		if len(cur.Ops) == 0 && len(cur.Conflicts) == 0 && len(cur.DeniedOps) == 0 && len(cur.InvalidPaths) == 0 {
			delete(e.pendingBySpace, spaceID)
		}
	}
	e.mu.Unlock()
	e.emitSnapshot()
	return nil
}

// --- Batch History & One-Click Rollback ---

func (e *Engine) ListSpaceBatches(ctx context.Context, spaceID string, page, pageSize int) ([]api.SyncBatch, error) {
	res, err := e.apiClient.ListBatches(ctx, spaceID, page, pageSize)
	if err != nil {
		e.checkRevokedError(ctx, err)
		return nil, err
	}
	if res.Items == nil {
		return make([]api.SyncBatch, 0), nil
	}
	return res.Items, nil
}

func (e *Engine) RollbackSpaceBatch(ctx context.Context, spaceID, batchID string) (api.RollbackResult, error) {
	res, err := e.apiClient.RollbackBatch(ctx, spaceID, batchID)
	if err != nil {
		e.checkRevokedError(ctx, err)
		return api.RollbackResult{}, err
	}
	// Immediately pull so the local folder matches the rolled-back cloud revision!
	_, _ = e.PullSpace(ctx, spaceID)
	_ = e.db.AppendEvent(ctx, state.SyncEvent{
		SpaceID: spaceID,
		Level:   "info",
		Code:    "sync.batch_rolled_back",
		Message: fmt.Sprintf("Rolled back batch %s to revision #%d", batchID, res.RollbackRevisionNo),
	})
	e.emitSnapshot()
	return res, nil
}

// --- Offline Queue Auto-Recovery ---

func (e *Engine) enqueueOfflinePush(ctx context.Context, spaceID string, ops []api.PushOp, reason string) {
	raw, err := json.Marshal(ops)
	if err != nil {
		return
	}
	nextRetry := time.Now().Add(15 * time.Second).UnixMilli()
	_, _ = e.db.EnqueueOffline(ctx, spaceID, string(raw), nextRetry)
	_ = e.db.AppendEvent(ctx, state.SyncEvent{
		SpaceID: spaceID,
		Level:   "warn",
		Code:    "sync.offline_queued",
		Message: fmt.Sprintf("Queued %d changes for auto-retry (%s)", len(ops), reason),
	})
	e.emitSnapshot()
}

func (e *Engine) flushOfflineQueue(ctx context.Context) {
	spaces, err := e.db.ListMountedSpaces(ctx)
	if err != nil {
		return
	}
	now := time.Now().UnixMilli()
	for _, sp := range spaces {
		if sp.Paused {
			continue
		}
		items, err := e.db.ListDueOffline(ctx, sp.SpaceID, now, 10)
		if err != nil || len(items) == 0 {
			continue
		}
		for _, it := range items {
			var ops []api.PushOp
			if json.Unmarshal([]byte(it.PayloadJSON), &ops) != nil || len(ops) == 0 {
				_ = e.db.DeleteOffline(ctx, it.ID)
				continue
			}
			_, cErr := e.CommitSpacePush(ctx, CommitPushRequest{
				SpaceID:        sp.SpaceID,
				Operations:     ops,
				Summary:        "Recovered offline changes",
				ConflictPolicy: "abort",
			})
			if cErr == nil {
				_ = e.db.DeleteOffline(ctx, it.ID)
			} else if isTransientNetworkError(cErr) {
				attempts := it.Attempts + 1
				delay := min(time.Duration(1<<min(attempts, 6))*10*time.Second, 15*time.Minute)
				_ = e.db.MarkOfflineRetry(ctx, it.ID, attempts, time.Now().Add(delay).UnixMilli(), cErr.Error())
			} else {
				// Permanent error (conflict/denied/revoked) surfaced via UI alerts; drop queue entry.
				_ = e.db.DeleteOffline(ctx, it.ID)
			}
		}
	}
}

// --- Explorer Context Menu & Path Resolution ---

func (e *Engine) ResolveLocalPath(ctx context.Context, localPath string) (state.MountedSpace, *state.SyncedNode, string, error) {
	absTarget, err := filepath.Abs(winpath.StripLongPrefix(localPath))
	if err != nil {
		return state.MountedSpace{}, nil, "", err
	}
	spaces, err := e.db.ListMountedSpaces(ctx)
	if err != nil {
		return state.MountedSpace{}, nil, "", err
	}
	targetLower := strings.ToLower(filepath.Clean(absTarget))
	for _, sp := range spaces {
		rootClean := filepath.Clean(sp.LocalPath)
		rootLower := strings.ToLower(rootClean)
		if targetLower == rootLower {
			return sp, nil, "", nil
		}
		if strings.HasPrefix(targetLower, rootLower+string(os.PathSeparator)) {
			rel, rErr := filepath.Rel(rootClean, absTarget)
			if rErr != nil {
				continue
			}
			normRel := winpath.NormalizeRelPath(rel)
			node, nErr := e.db.GetSyncedNodeByRelPath(ctx, sp.SpaceID, normRel)
			if nErr == nil {
				return sp, &node, normRel, nil
			}
			return sp, nil, normRel, nil
		}
	}
	return state.MountedSpace{}, nil, "", errors.New("path is not inside a mounted Kanri space")
}

func (e *Engine) HandleShellAction(ctx context.Context, action, localPath string) (ShellActionResult, error) {
	sp, node, _, err := e.ResolveLocalPath(ctx, localPath)
	if err != nil {
		return ShellActionResult{OK: false, Action: action, Message: err.Error()}, err
	}
	baseURL := e.webBaseURL()

	switch action {
	case "open-web":
		targetURL := fmt.Sprintf("%s/s/%s", baseURL, sp.SpaceID)
		if node != nil && node.NodeID != "" {
			targetURL = fmt.Sprintf("%s/s/%s/node/%s", baseURL, sp.SpaceID, node.NodeID)
		}
		_ = winint.OpenURL(targetURL)
		return ShellActionResult{OK: true, Action: action, URL: targetURL, Message: "Opened in browser"}, nil

	case "view-history":
		targetURL := fmt.Sprintf("%s/s/%s", baseURL, sp.SpaceID)
		if node != nil && node.NodeID != "" {
			targetURL = fmt.Sprintf("%s/s/%s/node/%s?drawer=history", baseURL, sp.SpaceID, node.NodeID)
		}
		_ = winint.OpenURL(targetURL)
		return ShellActionResult{OK: true, Action: action, URL: targetURL, Message: "Opened version history"}, nil

	case "copy-share":
		if node == nil || node.NodeID == "" {
			return ShellActionResult{OK: false, Action: action, Message: "File must be synced before sharing"}, errors.New("node not synced yet")
		}
		share, sErr := e.apiClient.CreateShareLink(ctx, sp.SpaceID, api.CreateShareRequest{
			NodeID:      node.NodeID,
			Mode:        "preview_and_download",
			AccessScope: "internal",
		})
		if sErr != nil {
			e.checkRevokedError(ctx, sErr)
			return ShellActionResult{OK: false, Action: action, Message: sErr.Error()}, sErr
		}
		shareURL := share.URL
		if shareURL == "" && share.Token != "" {
			shareURL = fmt.Sprintf("%s/share/%s", baseURL, share.Token)
		}
		_ = winint.CopyToClipboard(shareURL)
		return ShellActionResult{OK: true, Action: action, URL: shareURL, Message: "Share link copied to clipboard"}, nil

	case "sync-now":
		_, pErr := e.PullSpace(ctx, sp.SpaceID)
		if pErr != nil {
			return ShellActionResult{OK: false, Action: action, Message: pErr.Error()}, pErr
		}
		_, _ = e.ScanSpacePending(ctx, sp.SpaceID)
		return ShellActionResult{OK: true, Action: action, Message: "Sync completed"}, nil

	default:
		return ShellActionResult{OK: false, Action: action, Message: "unknown shell action"}, fmt.Errorf("unknown shell action %q", action)
	}
}

// --- Settings & Status Snapshot ---

func (e *Engine) UpdatePreferences(ctx context.Context, next config.UserPrefs) (config.EffectivePolicy, error) {
	if err := e.cfg.UpdatePrefs(func(p *config.UserPrefs) {
		*p = next
	}); err != nil {
		return config.EffectivePolicy{}, err
	}
	if next.Language != "" {
		e.apiClient.SetLocale(next.Language)
	} else {
		e.apiClient.SetLocale(winint.DetectSystemLocale())
	}
	eff := e.cfg.Effective()
	// Apply OS-level hooks dynamically respecting Admin Console policy!
	exePath, _ := os.Executable()
	if exePath != "" {
		_ = winint.SetAutoStart(next.AutoStart, exePath)
		if eff.EffectiveExplorerIntegration {
			_ = winint.InstallExplorerContextMenu(exePath, e.effectiveLocale())
		} else {
			_ = winint.UninstallExplorerContextMenu()
		}
		if eff.EffectiveNavPaneIntegration {
			_ = winint.RegisterExplorerNavPane(exePath, winint.DefaultWorkspaceRoot(), "Kanri")
		} else {
			_ = winint.UnregisterExplorerNavPane()
		}
	}
	e.emitSnapshot()
	return eff, nil
}

func (e *Engine) webBaseURL() string {
	e.mu.RLock()
	pub := e.publicBaseURL
	e.mu.RUnlock()
	if strings.TrimSpace(pub) != "" {
		return pub
	}
	return e.apiClient.BaseURL()
}

// OSIntegrationStatus inspects live Windows registry/Explorer integration bindings.
func (e *Engine) OSIntegrationStatus() winint.OSIntegrationStatus {
	return winint.InspectOSIntegration("")
}

// RepairOSIntegration reconciles Windows URI protocol, App Paths, Explorer menu, Nav Pane, and AutoStart.
func (e *Engine) RepairOSIntegration() (winint.OSIntegrationStatus, error) {
	exePath, err := os.Executable()
	if err != nil {
		return winint.InspectOSIntegration(""), err
	}
	eff := e.cfg.Effective()
	prefs := e.cfg.Prefs()
	cur := winint.InspectOSIntegration(exePath)
	installDir := cur.InstallDir
	if installDir == "" {
		installDir = filepath.Dir(exePath)
	}
	scope := cur.InstallScope
	if scope == "" || scope == "portable" {
		scope = "user"
	}
	if err := winint.PostInstall(winint.PostInstallOptions{
		ExePath:            exePath,
		InstallDir:         installDir,
		Version:            AppVersion,
		InstallScope:       scope,
		Locale:             e.effectiveLocale(),
		WorkspaceRoot:      winint.DefaultWorkspaceRoot(),
		EnableAutoStart:    prefs.AutoStart,
		EnableExplorer:     eff.EffectiveExplorerIntegration,
		EnableNavPane:      eff.EffectiveNavPaneIntegration,
		CreateStartMenu:    cur.Installed,
		CreateDesktopLnk:   false,
		WriteUninstallMeta: cur.Installed,
	}); err != nil {
		return winint.InspectOSIntegration(exePath), err
	}
	st := winint.InspectOSIntegration(exePath)
	e.emitSnapshot()
	return st, nil
}

func (e *Engine) Snapshot(ctx context.Context) StatusSnapshot {
	eff := e.cfg.Effective()
	if eff.IgnoredFilenamePatterns == nil {
		eff.IgnoredFilenamePatterns = make([]string, 0)
	}
	prefs := e.cfg.Prefs()
	snap := StatusSnapshot{
		TrayState:       TrayStateSignedOut,
		Policy:          eff,
		Prefs:           prefs,
		Spaces:          make([]SpaceView, 0),
		PendingBySpace:  make(map[string]*SpacePendingSummary),
		ActiveTransfers: make([]transfer.ProgressEvent, 0),
		RecentEvents:    make([]state.SyncEvent, 0),
		OSIntegration:   winint.InspectOSIntegration(""),
		Hello:           e.HelloStatus(),
		AppVersion:      AppVersion,
	}

	acc, err := e.db.GetAccount(ctx)
	if err == nil && acc.AccountID != "" && e.apiClient.Token() != "" {
		snap.SignedIn = true
		snap.Account = &acc
		snap.TrayState = TrayStateSynced
	}

	spaces, _ := e.db.ListMountedSpaces(ctx)
	e.mu.RLock()
	hasSyncing := false
	hasPending := false
	hasAttention := false
	for _, sp := range spaces {
		sv := SpaceView{
			MountedSpace: sp,
			Syncing:      e.spaceSyncing[sp.SpaceID],
		}
		if sv.Syncing {
			hasSyncing = true
		}
		if sp.LastError != "" {
			hasAttention = true
		}
		if p := e.pendingBySpace[sp.SpaceID]; p != nil {
			cp := *p
			if cp.Ops == nil {
				cp.Ops = make([]api.PushOp, 0)
			}
			if cp.InvalidPaths == nil {
				cp.InvalidPaths = make([]winpath.Issue, 0)
			}
			if cp.Conflicts == nil {
				cp.Conflicts = make([]api.SyncConflict, 0)
			}
			if cp.DeniedOps == nil {
				cp.DeniedOps = make([]api.SyncDenied, 0)
			}
			snap.PendingBySpace[sp.SpaceID] = &cp
			sv.PendingCount = len(p.Ops)
			sv.InvalidCount = len(p.InvalidPaths)
			sv.ConflictCount = len(p.Conflicts)
			sv.DeniedCount = len(p.DeniedOps)
			if sv.PendingCount > 0 {
				hasPending = true
			}
			if sv.ConflictCount > 0 || sv.DeniedCount > 0 || sv.InvalidCount > 0 {
				hasAttention = true
			}
		}
		snap.Spaces = append(snap.Spaces, sv)
	}
	for _, xf := range e.activeXfers {
		snap.ActiveTransfers = append(snap.ActiveTransfers, xf)
		hasSyncing = true
	}
	if e.remoteWipe != nil && e.remoteWipe.Active {
		cp := *e.remoteWipe
		if cp.LocalFolders == nil {
			cp.LocalFolders = make([]string, 0)
		}
		snap.RemoteWipe = &cp
		hasAttention = true
	}
	if e.authFlow != nil {
		cp := *e.authFlow
		snap.AuthFlow = &cp
	}
	if e.outdatedClient != nil {
		cp := *e.outdatedClient
		snap.OutdatedClient = &cp
		hasAttention = true
	}
	e.mu.RUnlock()

	if snap.SignedIn {
		switch {
		case hasAttention:
			snap.TrayState = TrayStateAttention
		case hasSyncing:
			snap.TrayState = TrayStateSyncing
		case hasPending:
			snap.TrayState = TrayStatePending
		default:
			snap.TrayState = TrayStateSynced
		}
	} else if snap.RemoteWipe != nil && snap.RemoteWipe.Active {
		snap.TrayState = TrayStateAttention
	}

	snap.OfflineCount, _ = e.db.CountOffline(ctx)
	if events, evErr := e.db.ListEvents(ctx, 50); evErr == nil && events != nil {
		snap.RecentEvents = events
	}
	return snap
}

func (e *Engine) effectiveLocale() string {
	if lang := e.cfg.Prefs().Language; lang != "" {
		return lang
	}
	return winint.DetectSystemLocale()
}

func (e *Engine) DB() *state.DB              { return e.db }
func (e *Engine) Config() *config.Manager    { return e.cfg }
func (e *Engine) APIClient() *api.Client     { return e.apiClient }
func (e *Engine) DataDir() string            { return e.dataDir }

// --- Path Subtree & Network Helpers ---

func stripSubtreePrefix(spacePath, prefix string) (string, bool) {
	norm := winpath.NormalizeRelPath(spacePath)
	pref := winpath.NormalizeRelPath(prefix)
	if pref == "" {
		return norm, true
	}
	if norm == pref {
		return "", true
	}
	if strings.HasPrefix(norm, pref+"/") {
		return strings.TrimPrefix(norm, pref+"/"), true
	}
	return "", false
}

func normalizeWirePushOp(op string) string {
	switch strings.TrimSpace(op) {
	case "create_folder", "mkdir":
		return "mkdir"
	case "create_file", "update_file", "upsert_file":
		return "upsert_file"
	case "move":
		return "move"
	case "delete":
		return "delete"
	default:
		return strings.TrimSpace(op)
	}
}

func isCloudPointerManifestItem(it api.ManifestItem) bool {
	if strings.EqualFold(it.Kind, "shortcut") || strings.EqualFold(it.MIMEType, "application/vnd.kanri.cloud-pointer") {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(it.Path))
	return strings.HasSuffix(lower, ".kdoc") ||
		strings.HasSuffix(lower, ".kform") ||
		strings.HasSuffix(lower, ".kbase") ||
		strings.HasSuffix(lower, ".ksheet") ||
		strings.HasSuffix(lower, ".kboard") ||
		strings.HasSuffix(lower, ".kmind")
}

func toWirePushOps(ops []api.PushOp, prefix string) []api.PushOp {
	pref := winpath.NormalizeRelPath(prefix)
	out := make([]api.PushOp, len(ops))
	for i, op := range ops {
		op.Op = normalizeWirePushOp(op.Op)
		if pref != "" {
			op.Path = pref + "/" + winpath.NormalizeRelPath(op.Path)
			if op.OldPath != "" {
				op.OldPath = pref + "/" + winpath.NormalizeRelPath(op.OldPath)
			}
		}
		out[i] = op
	}
	return out
}

func isTransientNetworkError(err error) bool {
	if err == nil {
		return false
	}
	if ae, ok := api.AsAPIError(err); ok {
		return ae.Status == 429 || ae.Status >= 500
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, fs.ErrPermission) {
		return false
	}
	return true
}
