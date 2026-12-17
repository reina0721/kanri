package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/google/uuid"
)

const (
	SyncModeManual = "manual"
	SyncModeAuto   = "auto"

	WipePolicyPrompt         = "prompt"
	WipePolicyMetadataOnly   = "wipe_metadata_only"
	WipePolicyWipeLocalFiles = "wipe_local_files"

	UpdateChannelStable   = "stable"
	UpdateChannelPreview  = "preview"
	UpdateChannelDisabled = "disabled"

	HydrationModeFull     = "full"
	HydrationModeOnDemand = "on_demand"
)

// ServerPolicy mirrors GET /api/v1/site/config -> data.sync (projected from Admin Console sync.clients).
type ServerPolicy struct {
	DesktopSyncEnabled        bool     `json:"desktopSyncEnabled"`
	RequireRegisteredClientID bool     `json:"requireRegisteredClientId"`
	AllowBrowserAuth          bool     `json:"allowBrowserAuth"`
	AuthSessionTTLSeconds     int      `json:"authSessionTtlSeconds"`
	DesktopTokenExpiryDays    int      `json:"desktopTokenExpiryDays"`
	DefaultSyncMode           string   `json:"defaultSyncMode"`
	AllowAutoSync             bool     `json:"allowAutoSync"`
	AutoSyncDebounceMs        int      `json:"autoSyncDebounceMs"`
	FullScanIntervalMinutes   int      `json:"fullScanIntervalMinutes"`
	PollFallbackSeconds       int      `json:"pollFallbackSeconds"`
	IgnoredFilenamePatterns   []string `json:"ignoredFilenamePatterns"`
	AllowSelectiveSubtreePull bool     `json:"allowSelectiveSubtreePull"`
	MultipartThresholdMB      int      `json:"multipartThresholdMb"`
	MultipartChunkSizeMB      int      `json:"multipartChunkSizeMb"`
	MaxConcurrentUploads      int      `json:"maxConcurrentUploads"`
	MaxConcurrentDownloads    int      `json:"maxConcurrentDownloads"`
	MaxUploadRateKbps         int      `json:"maxUploadRateKbps"`
	MaxDownloadRateKbps       int      `json:"maxDownloadRateKbps"`
	MaxOpsPerBatch            int      `json:"maxOpsPerBatch"`
	PlanTTLMinutes            int      `json:"planTtlMinutes"`
	RemoteWipePolicy          string   `json:"remoteWipePolicy"`
	DesktopMinAppVersion      string   `json:"desktopMinAppVersion"`
	DesktopUpdateChannel      string   `json:"desktopUpdateChannel"`
	DesktopUpdateFeedURL      string   `json:"desktopUpdateFeedUrl"`
	DesktopDownloadURL        string   `json:"desktopDownloadUrl,omitempty"`
	AllowWindowsServiceMode   bool     `json:"allowWindowsServiceMode"`
	AllowExplorerIntegration  bool     `json:"allowExplorerIntegration"`
	AllowOnDemandHydration    bool     `json:"allowOnDemandHydration"`
	DefaultHydrationMode      string   `json:"defaultHydrationMode"`
	AllowMultiAccount         bool     `json:"allowMultiAccount"`
	AllowWindowsHelloUnlock   bool     `json:"allowWindowsHelloUnlock"`
	WindowsHelloCacheMinutes  int      `json:"windowsHelloCacheMinutes"`
}

// DefaultServerPolicy returns safe bootstrap defaults before the first /api/v1/site/config fetch.
func DefaultServerPolicy() ServerPolicy {
	return ServerPolicy{
		DesktopSyncEnabled:        true,
		RequireRegisteredClientID: false,
		AllowBrowserAuth:          true,
		AuthSessionTTLSeconds:     300,
		DesktopTokenExpiryDays:    90,
		DefaultSyncMode:           SyncModeManual,
		AllowAutoSync:             true,
		AutoSyncDebounceMs:        3000,
		FullScanIntervalMinutes:   15,
		PollFallbackSeconds:       30,
		IgnoredFilenamePatterns:   []string{".DS_Store", "Thumbs.db", "desktop.ini", "._*", "~$*", "*.tmp"},
		AllowSelectiveSubtreePull: true,
		MultipartThresholdMB:      16,
		MultipartChunkSizeMB:      8,
		MaxConcurrentUploads:      4,
		MaxConcurrentDownloads:    4,
		MaxUploadRateKbps:         0,
		MaxDownloadRateKbps:       0,
		MaxOpsPerBatch:            2000,
		PlanTTLMinutes:            60,
		RemoteWipePolicy:          WipePolicyPrompt,
		DesktopMinAppVersion:      "",
		DesktopUpdateChannel:      UpdateChannelStable,
		DesktopUpdateFeedURL:      "",
		AllowWindowsServiceMode:   true,
		AllowExplorerIntegration:  true,
		AllowOnDemandHydration:    true,
		DefaultHydrationMode:      HydrationModeFull,
		AllowMultiAccount:         true,
		AllowWindowsHelloUnlock:   true,
		WindowsHelloCacheMinutes:  15,
	}
}

// UserPrefs stores non-secret local user preferences in %LOCALAPPDATA%\KanriDesktop\preferences.json.
type UserPrefs struct {
	InstallationID      string `json:"installationId,omitempty"`
	Language            string `json:"language"`            // "", "en", "zh-Hans", "zh-Hant", "ja", "ko"
	Theme               string `json:"theme"`               // "system", "light", "dark"
	DefaultSyncMode     string `json:"defaultSyncMode"`     // "", "manual", "auto"
	UploadRateKbps      int    `json:"uploadRateKbps"`      // 0 = unlimited (clamped by server cap)
	DownloadRateKbps    int    `json:"downloadRateKbps"`    // 0 = unlimited (clamped by server cap)
	AutoStart           bool   `json:"autoStart"`
	ExplorerIntegration bool   `json:"explorerIntegration"`
	ExplorerNavPane     bool   `json:"explorerNavPane"`
	Notifications       bool   `json:"notifications"`
	AutoCheckUpdates    bool   `json:"autoCheckUpdates"`
	CustomDataDir       string `json:"customDataDir,omitempty"`
}

func DefaultUserPrefs() UserPrefs {
	return UserPrefs{
		Language:            "",
		Theme:               "system",
		DefaultSyncMode:     "",
		UploadRateKbps:      0,
		DownloadRateKbps:    0,
		AutoStart:           true,
		ExplorerIntegration: true,
		ExplorerNavPane:     true,
		Notifications:       true,
		AutoCheckUpdates:    true,
	}
}

// EffectivePolicy combines local UserPrefs with dynamic Admin Console ServerPolicy.
// Admin Console limits always win over looser local settings.
type EffectivePolicy struct {
	ServerPolicy
	EffectiveSyncMode            string `json:"effectiveSyncMode"`
	EffectiveUploadRateKbps      int    `json:"effectiveUploadRateKbps"`
	EffectiveDownloadRateKbps    int    `json:"effectiveDownloadRateKbps"`
	EffectiveExplorerIntegration bool   `json:"effectiveExplorerIntegration"`
	EffectiveNavPaneIntegration  bool   `json:"effectiveNavPaneIntegration"`
	EffectiveServiceModeAllowed  bool   `json:"effectiveServiceModeAllowed"`
	EffectiveHydrationMode       string `json:"effectiveHydrationMode"`
	EffectiveMultiAccountAllowed bool   `json:"effectiveMultiAccountAllowed"`
	EffectiveWindowsHelloAllowed bool   `json:"effectiveWindowsHelloAllowed"`
	EffectiveHelloCacheMinutes   int    `json:"effectiveHelloCacheMinutes"`
}

func ResolveEffective(prefs UserPrefs, server ServerPolicy) EffectivePolicy {
	def := DefaultServerPolicy()
	if server.AuthSessionTTLSeconds <= 0 {
		server.AuthSessionTTLSeconds = def.AuthSessionTTLSeconds
	}
	if server.DesktopTokenExpiryDays <= 0 {
		server.DesktopTokenExpiryDays = def.DesktopTokenExpiryDays
	}
	if server.AutoSyncDebounceMs <= 0 {
		server.AutoSyncDebounceMs = def.AutoSyncDebounceMs
	}
	if server.FullScanIntervalMinutes <= 0 {
		server.FullScanIntervalMinutes = def.FullScanIntervalMinutes
	}
	if server.PollFallbackSeconds <= 0 {
		server.PollFallbackSeconds = def.PollFallbackSeconds
	}
	if server.MultipartThresholdMB <= 0 {
		server.MultipartThresholdMB = def.MultipartThresholdMB
	}
	if server.MultipartChunkSizeMB <= 0 {
		server.MultipartChunkSizeMB = def.MultipartChunkSizeMB
	}
	if server.MaxConcurrentUploads <= 0 {
		server.MaxConcurrentUploads = def.MaxConcurrentUploads
	}
	if server.MaxConcurrentDownloads <= 0 {
		server.MaxConcurrentDownloads = def.MaxConcurrentDownloads
	}
	if server.MaxOpsPerBatch <= 0 {
		server.MaxOpsPerBatch = def.MaxOpsPerBatch
	}
	if server.PlanTTLMinutes <= 0 {
		server.PlanTTLMinutes = def.PlanTTLMinutes
	}
	if strings.TrimSpace(server.RemoteWipePolicy) == "" {
		server.RemoteWipePolicy = def.RemoteWipePolicy
	}
	if strings.TrimSpace(server.DesktopUpdateChannel) == "" {
		server.DesktopUpdateChannel = def.DesktopUpdateChannel
	}
	if strings.TrimSpace(server.DefaultSyncMode) == "" {
		server.DefaultSyncMode = def.DefaultSyncMode
	}
	if strings.TrimSpace(server.DefaultHydrationMode) == "" {
		server.DefaultHydrationMode = def.DefaultHydrationMode
	}

	mode := prefs.DefaultSyncMode
	if mode != SyncModeManual && mode != SyncModeAuto {
		mode = server.DefaultSyncMode
	}
	if mode != SyncModeManual && mode != SyncModeAuto {
		mode = SyncModeManual
	}
	if !server.AllowAutoSync && mode == SyncModeAuto {
		mode = SyncModeManual
	}
	upRate := clampRate(prefs.UploadRateKbps, server.MaxUploadRateKbps)
	downRate := clampRate(prefs.DownloadRateKbps, server.MaxDownloadRateKbps)

	hydMode := server.DefaultHydrationMode
	if hydMode != HydrationModeFull && hydMode != HydrationModeOnDemand {
		hydMode = HydrationModeFull
	}
	if !server.AllowOnDemandHydration {
		hydMode = HydrationModeFull
	}
	helloCache := server.WindowsHelloCacheMinutes
	if helloCache <= 0 {
		helloCache = 15
	}
	if helloCache > 240 {
		helloCache = 240
	}

	return EffectivePolicy{
		ServerPolicy:                 server,
		EffectiveSyncMode:            mode,
		EffectiveUploadRateKbps:      upRate,
		EffectiveDownloadRateKbps:    downRate,
		EffectiveExplorerIntegration: prefs.ExplorerIntegration && server.AllowExplorerIntegration,
		EffectiveNavPaneIntegration:  prefs.ExplorerNavPane && server.AllowExplorerIntegration,
		EffectiveServiceModeAllowed:  server.AllowWindowsServiceMode,
		EffectiveHydrationMode:       hydMode,
		EffectiveMultiAccountAllowed: server.AllowMultiAccount,
		EffectiveWindowsHelloAllowed: server.AllowWindowsHelloUnlock,
		EffectiveHelloCacheMinutes:   helloCache,
	}
}

func clampRate(localKbps, serverCapKbps int) int {
	if localKbps < 0 {
		localKbps = 0
	}
	if serverCapKbps <= 0 {
		return localKbps
	}
	if localKbps == 0 || localKbps > serverCapKbps {
		return serverCapKbps
	}
	return localKbps
}

// DefaultDataDir returns %LOCALAPPDATA%\KanriDesktop (or XDG/UserConfig fallback).
func DefaultDataDir() string {
	if env := strings.TrimSpace(os.Getenv("KANRI_DESKTOP_DATA_DIR")); env != "" {
		return env
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		return filepath.Join(localAppData, "KanriDesktop")
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, "KanriDesktop")
	}
	return filepath.Join(os.TempDir(), "KanriDesktop")
}

// Manager safely persists and merges preferences and dynamic server policies.
type Manager struct {
	mu       sync.RWMutex
	filePath string
	prefs    UserPrefs
	server   ServerPolicy
}

func NewManager(dataDir string) (*Manager, error) {
	if strings.TrimSpace(dataDir) == "" {
		dataDir = DefaultDataDir()
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	m := &Manager{
		filePath: filepath.Join(dataDir, "preferences.json"),
		prefs:    DefaultUserPrefs(),
		server:   DefaultServerPolicy(),
	}
	if raw, err := os.ReadFile(m.filePath); err == nil {
		_ = json.Unmarshal(raw, &m.prefs)
	}
	if strings.TrimSpace(m.prefs.InstallationID) == "" {
		m.prefs.InstallationID = uuid.NewString()
		_ = m.persistLocked(m.prefs)
	}
	return m, nil
}

func (m *Manager) persistLocked(next UserPrefs) error {
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.filePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, m.filePath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (m *Manager) Prefs() UserPrefs {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.prefs
}

func (m *Manager) UpdatePrefs(fn func(*UserPrefs)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.prefs
	fn(&next)
	if strings.TrimSpace(next.InstallationID) == "" {
		next.InstallationID = m.prefs.InstallationID
	}
	if err := m.persistLocked(next); err != nil {
		return err
	}
	m.prefs = next
	return nil
}

func (m *Manager) SetServerPolicy(p ServerPolicy) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.server = p
}

func (m *Manager) ServerPolicy() ServerPolicy {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.server
}

func (m *Manager) Effective() EffectivePolicy {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return ResolveEffective(m.prefs, m.server)
}
