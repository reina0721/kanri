package config

import (
	"context"
	"path"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "sync.clients"

const (
	SyncModeManual = "manual"
	SyncModeAuto   = "auto"

	WipePolicyPrompt           = "prompt"
	WipePolicyMetadataOnly     = "wipe_metadata_only"
	WipePolicyWipeLocalFiles   = "wipe_local_files"

	UpdateChannelStable   = "stable"
	UpdateChannelPreview  = "preview"
	UpdateChannelDisabled = "disabled"

	UpdateSourceGitHub   = "github_releases"
	UpdateSourceFeedURL  = "feed_url"
	UpdateSourceDisabled = "disabled"

	DefaultDesktopGitHubRepo = "reina0721/kanri"

	HydrationModeFull     = "full"
	HydrationModeOnDemand = "on_demand"
)

type Settings struct {
	DesktopSyncEnabled        bool
	RequireRegisteredClientID bool
	AllowBrowserAuth          bool
	AuthSessionTTLSeconds     int
	DesktopTokenExpiryDays    int
	DefaultSyncMode           string
	AllowAutoSync             bool
	AutoSyncDebounceMs        int
	FullScanIntervalMinutes   int
	PollFallbackSeconds       int
	IgnoredFilenamePatterns   []string
	MaxOfflineSessionsPerUser int
	OfflineSessionTTLDays     int
	AllowMobileOfflineCache   bool
	AllowSelectiveSubtreePull bool
	MultipartThresholdMB      int
	MultipartChunkSizeMB      int
	MaxConcurrentUploads      int
	MaxConcurrentDownloads    int
	MaxUploadRateKbps         int
	MaxDownloadRateKbps       int
	MaxOpsPerBatch            int
	PlanTTLMinutes            int
	RemoteWipePolicy          string
	DesktopMinAppVersion              string
	DesktopUpdateChannel              string
	DesktopUpdateSourceMode           string
	DesktopGithubRepo                 string
	DesktopGithubMirrorPrefix         string
	DesktopGithubToken                string
	DesktopUpdateProxyDownload        bool
	DesktopUpdateRequireSignature     bool
	DesktopUpdateCheckIntervalMinutes int
	DesktopUpdateFeedURL              string
	DesktopDownloadURL                string
	AllowWindowsServiceMode   bool
	AllowExplorerIntegration  bool
	AllowOnDemandHydration    bool
	DefaultHydrationMode      string
	AllowMultiAccount         bool
	AllowWindowsHelloUnlock   bool
	WindowsHelloCacheMinutes  int
}

type rawSettings struct {
	DesktopSyncEnabled        bool   `json:"desktopSyncEnabled"`
	RequireRegisteredClientID bool   `json:"requireRegisteredClientId"`
	AllowBrowserAuth          bool   `json:"allowBrowserAuth"`
	AuthSessionTTLSeconds     int    `json:"authSessionTtlSeconds"`
	DesktopTokenExpiryDays    int    `json:"desktopTokenExpiryDays"`
	DefaultSyncMode           string `json:"defaultSyncMode"`
	AllowAutoSync             bool   `json:"allowAutoSync"`
	AutoSyncDebounceMs        int    `json:"autoSyncDebounceMs"`
	FullScanIntervalMinutes   int    `json:"fullScanIntervalMinutes"`
	PollFallbackSeconds       int    `json:"pollFallbackSeconds"`
	IgnoredFilenamePatterns   string `json:"ignoredFilenamePatterns"`
	MaxOfflineSessionsPerUser int    `json:"maxOfflineSessionsPerUser"`
	OfflineSessionTTLDays     int    `json:"offlineSessionTtlDays"`
	AllowMobileOfflineCache   bool   `json:"allowMobileOfflineCache"`
	AllowSelectiveSubtreePull bool   `json:"allowSelectiveSubtreePull"`
	MultipartThresholdMB      int    `json:"multipartThresholdMb"`
	MultipartChunkSizeMB      int    `json:"multipartChunkSizeMb"`
	MaxConcurrentUploads      int    `json:"maxConcurrentUploads"`
	MaxConcurrentDownloads    int    `json:"maxConcurrentDownloads"`
	MaxUploadRateKbps         int    `json:"maxUploadRateKbps"`
	MaxDownloadRateKbps       int    `json:"maxDownloadRateKbps"`
	MaxOpsPerBatch            int    `json:"maxOpsPerBatch"`
	PlanTTLMinutes            int    `json:"planTtlMinutes"`
	RemoteWipePolicy          string `json:"remoteWipePolicy"`
	DesktopMinAppVersion              string `json:"desktopMinAppVersion"`
	DesktopUpdateChannel              string `json:"desktopUpdateChannel"`
	DesktopUpdateSourceMode           string `json:"desktopUpdateSourceMode"`
	DesktopGithubRepo                 string `json:"desktopGithubRepo"`
	DesktopGithubMirrorPrefix         string `json:"desktopGithubMirrorPrefix"`
	DesktopGithubToken                string `json:"desktopGithubToken"`
	DesktopUpdateProxyDownload        bool   `json:"desktopUpdateProxyDownload"`
	DesktopUpdateRequireSignature     bool   `json:"desktopUpdateRequireSignature"`
	DesktopUpdateCheckIntervalMinutes int    `json:"desktopUpdateCheckIntervalMinutes"`
	DesktopUpdateFeedURL              string `json:"desktopUpdateFeedUrl"`
	DesktopDownloadURL                string `json:"desktopDownloadUrl"`
	AllowWindowsServiceMode   bool   `json:"allowWindowsServiceMode"`
	AllowExplorerIntegration  bool   `json:"allowExplorerIntegration"`
	AllowOnDemandHydration    bool   `json:"allowOnDemandHydration"`
	DefaultHydrationMode      string `json:"defaultHydrationMode"`
	AllowMultiAccount         bool   `json:"allowMultiAccount"`
	AllowWindowsHelloUnlock   bool   `json:"allowWindowsHelloUnlock"`
	WindowsHelloCacheMinutes  int    `json:"windowsHelloCacheMinutes"`
}

const DefaultIgnoredPatterns = ".DS_Store,Thumbs.db,desktop.ini,._*,~$*,*.tmp"

func Defaults() Settings {
	return Settings{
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
		IgnoredFilenamePatterns:   splitCSV(DefaultIgnoredPatterns),
		MaxOfflineSessionsPerUser: 10,
		OfflineSessionTTLDays:     14,
		AllowMobileOfflineCache:   true,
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
		DesktopMinAppVersion:              "",
		DesktopUpdateChannel:              UpdateChannelStable,
		DesktopUpdateSourceMode:           UpdateSourceGitHub,
		DesktopGithubRepo:                 DefaultDesktopGitHubRepo,
		DesktopGithubMirrorPrefix:         "",
		DesktopGithubToken:                "",
		DesktopUpdateProxyDownload:        false,
		DesktopUpdateRequireSignature:     false,
		DesktopUpdateCheckIntervalMinutes: 360,
		DesktopUpdateFeedURL:              "",
		DesktopDownloadURL:                "",
		AllowWindowsServiceMode:   true,
		AllowExplorerIntegration:  true,
		AllowOnDemandHydration:    true,
		DefaultHydrationMode:      HydrationModeFull,
		AllowMultiAccount:         true,
		AllowWindowsHelloUnlock:   true,
		WindowsHelloCacheMinutes:  15,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		DesktopSyncEnabled:        d.DesktopSyncEnabled,
		RequireRegisteredClientID: d.RequireRegisteredClientID,
		AllowBrowserAuth:          d.AllowBrowserAuth,
		AuthSessionTTLSeconds:     d.AuthSessionTTLSeconds,
		DesktopTokenExpiryDays:    d.DesktopTokenExpiryDays,
		DefaultSyncMode:           d.DefaultSyncMode,
		AllowAutoSync:             d.AllowAutoSync,
		AutoSyncDebounceMs:        d.AutoSyncDebounceMs,
		FullScanIntervalMinutes:   d.FullScanIntervalMinutes,
		PollFallbackSeconds:       d.PollFallbackSeconds,
		IgnoredFilenamePatterns:   DefaultIgnoredPatterns,
		MaxOfflineSessionsPerUser: d.MaxOfflineSessionsPerUser,
		OfflineSessionTTLDays:     d.OfflineSessionTTLDays,
		AllowMobileOfflineCache:   d.AllowMobileOfflineCache,
		AllowSelectiveSubtreePull: d.AllowSelectiveSubtreePull,
		MultipartThresholdMB:      d.MultipartThresholdMB,
		MultipartChunkSizeMB:      d.MultipartChunkSizeMB,
		MaxConcurrentUploads:      d.MaxConcurrentUploads,
		MaxConcurrentDownloads:    d.MaxConcurrentDownloads,
		MaxUploadRateKbps:         d.MaxUploadRateKbps,
		MaxDownloadRateKbps:       d.MaxDownloadRateKbps,
		MaxOpsPerBatch:            d.MaxOpsPerBatch,
		PlanTTLMinutes:            d.PlanTTLMinutes,
		RemoteWipePolicy:          d.RemoteWipePolicy,
		DesktopMinAppVersion:              d.DesktopMinAppVersion,
		DesktopUpdateChannel:              d.DesktopUpdateChannel,
		DesktopUpdateSourceMode:           d.DesktopUpdateSourceMode,
		DesktopGithubRepo:                 d.DesktopGithubRepo,
		DesktopGithubMirrorPrefix:         d.DesktopGithubMirrorPrefix,
		DesktopGithubToken:                d.DesktopGithubToken,
		DesktopUpdateProxyDownload:        d.DesktopUpdateProxyDownload,
		DesktopUpdateRequireSignature:     d.DesktopUpdateRequireSignature,
		DesktopUpdateCheckIntervalMinutes: d.DesktopUpdateCheckIntervalMinutes,
		DesktopUpdateFeedURL:              d.DesktopUpdateFeedURL,
		DesktopDownloadURL:                d.DesktopDownloadURL,
		AllowWindowsServiceMode:   d.AllowWindowsServiceMode,
		AllowExplorerIntegration:  d.AllowExplorerIntegration,
		AllowOnDemandHydration:    d.AllowOnDemandHydration,
		DefaultHydrationMode:      d.DefaultHydrationMode,
		AllowMultiAccount:         d.AllowMultiAccount,
		AllowWindowsHelloUnlock:   d.AllowWindowsHelloUnlock,
		WindowsHelloCacheMinutes:  d.WindowsHelloCacheMinutes,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	out := Settings{
		DesktopSyncEnabled:        loaded.DesktopSyncEnabled,
		RequireRegisteredClientID: loaded.RequireRegisteredClientID,
		AllowBrowserAuth:          loaded.AllowBrowserAuth,
		AuthSessionTTLSeconds:     clampInt(loaded.AuthSessionTTLSeconds, 60, 900, d.AuthSessionTTLSeconds),
		DesktopTokenExpiryDays:    clampInt(loaded.DesktopTokenExpiryDays, 1, 365, d.DesktopTokenExpiryDays),
		DefaultSyncMode:           normalizeEnum(loaded.DefaultSyncMode, d.DefaultSyncMode, SyncModeManual, SyncModeAuto),
		AllowAutoSync:             loaded.AllowAutoSync,
		AutoSyncDebounceMs:        clampInt(loaded.AutoSyncDebounceMs, 500, 60000, d.AutoSyncDebounceMs),
		FullScanIntervalMinutes:   clampInt(loaded.FullScanIntervalMinutes, 1, 1440, d.FullScanIntervalMinutes),
		PollFallbackSeconds:       clampInt(loaded.PollFallbackSeconds, 5, 600, d.PollFallbackSeconds),
		IgnoredFilenamePatterns:   splitCSV(loaded.IgnoredFilenamePatterns),
		MaxOfflineSessionsPerUser: clampInt(loaded.MaxOfflineSessionsPerUser, 1, 100, d.MaxOfflineSessionsPerUser),
		OfflineSessionTTLDays:     clampInt(loaded.OfflineSessionTTLDays, 1, 365, d.OfflineSessionTTLDays),
		AllowMobileOfflineCache:   loaded.AllowMobileOfflineCache,
		AllowSelectiveSubtreePull: loaded.AllowSelectiveSubtreePull,
		MultipartThresholdMB:      clampInt(loaded.MultipartThresholdMB, 5, 512, d.MultipartThresholdMB),
		MultipartChunkSizeMB:      clampInt(loaded.MultipartChunkSizeMB, 5, 128, d.MultipartChunkSizeMB),
		MaxConcurrentUploads:      clampInt(loaded.MaxConcurrentUploads, 1, 16, d.MaxConcurrentUploads),
		MaxConcurrentDownloads:    clampInt(loaded.MaxConcurrentDownloads, 1, 16, d.MaxConcurrentDownloads),
		MaxUploadRateKbps:         clampIntAllowZero(loaded.MaxUploadRateKbps, 1048576, d.MaxUploadRateKbps),
		MaxDownloadRateKbps:       clampIntAllowZero(loaded.MaxDownloadRateKbps, 1048576, d.MaxDownloadRateKbps),
		MaxOpsPerBatch:            clampInt(loaded.MaxOpsPerBatch, 100, 10000, d.MaxOpsPerBatch),
		PlanTTLMinutes:            clampInt(loaded.PlanTTLMinutes, 5, 1440, d.PlanTTLMinutes),
		RemoteWipePolicy:          normalizeEnum(loaded.RemoteWipePolicy, d.RemoteWipePolicy, WipePolicyPrompt, WipePolicyMetadataOnly, WipePolicyWipeLocalFiles),
		DesktopMinAppVersion:              strings.TrimSpace(loaded.DesktopMinAppVersion),
		DesktopUpdateChannel:              normalizeEnum(loaded.DesktopUpdateChannel, d.DesktopUpdateChannel, UpdateChannelStable, UpdateChannelPreview, UpdateChannelDisabled),
		DesktopUpdateSourceMode:           normalizeEnum(loaded.DesktopUpdateSourceMode, d.DesktopUpdateSourceMode, UpdateSourceGitHub, UpdateSourceFeedURL, UpdateSourceDisabled),
		DesktopGithubRepo:                 normalizeGitHubRepo(loaded.DesktopGithubRepo, d.DesktopGithubRepo),
		DesktopGithubMirrorPrefix:         strings.TrimSpace(loaded.DesktopGithubMirrorPrefix),
		DesktopGithubToken:                strings.TrimSpace(loaded.DesktopGithubToken),
		DesktopUpdateProxyDownload:        loaded.DesktopUpdateProxyDownload,
		DesktopUpdateRequireSignature:     loaded.DesktopUpdateRequireSignature,
		DesktopUpdateCheckIntervalMinutes: clampInt(loaded.DesktopUpdateCheckIntervalMinutes, 15, 10080, d.DesktopUpdateCheckIntervalMinutes),
		DesktopUpdateFeedURL:              strings.TrimSpace(loaded.DesktopUpdateFeedURL),
		DesktopDownloadURL:                strings.TrimSpace(loaded.DesktopDownloadURL),
		AllowWindowsServiceMode:   loaded.AllowWindowsServiceMode,
		AllowExplorerIntegration:  loaded.AllowExplorerIntegration,
		AllowOnDemandHydration:    loaded.AllowOnDemandHydration,
		DefaultHydrationMode:      normalizeEnum(loaded.DefaultHydrationMode, d.DefaultHydrationMode, HydrationModeFull, HydrationModeOnDemand),
		AllowMultiAccount:         loaded.AllowMultiAccount,
		AllowWindowsHelloUnlock:   loaded.AllowWindowsHelloUnlock,
		WindowsHelloCacheMinutes:  clampInt(loaded.WindowsHelloCacheMinutes, 1, 240, d.WindowsHelloCacheMinutes),
	}
	return out
}

func Schema() runtimecfg.SchemaSpec {
	f := func(v float64) *float64 { return &v }
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.sync",
		Fields: []runtimecfg.FieldSpec{
			{Key: "desktopSyncEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "requireRegisteredClientId", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "allowBrowserAuth", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "authSessionTtlSeconds", Type: runtimecfg.TypeInt, Default: 300, Min: f(60), Max: f(900), HotReload: true},
			{Key: "desktopTokenExpiryDays", Type: runtimecfg.TypeInt, Default: 90, Min: f(1), Max: f(365), HotReload: true},
			{Key: "defaultSyncMode", Type: runtimecfg.TypeString, Default: SyncModeManual, Enum: []string{SyncModeManual, SyncModeAuto}, HotReload: true},
			{Key: "allowAutoSync", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "autoSyncDebounceMs", Type: runtimecfg.TypeInt, Default: 3000, Min: f(500), Max: f(60000), HotReload: true},
			{Key: "fullScanIntervalMinutes", Type: runtimecfg.TypeInt, Default: 15, Min: f(1), Max: f(1440), HotReload: true},
			{Key: "pollFallbackSeconds", Type: runtimecfg.TypeInt, Default: 30, Min: f(5), Max: f(600), HotReload: true},
			{Key: "ignoredFilenamePatterns", Type: runtimecfg.TypeString, Default: DefaultIgnoredPatterns, HotReload: true},
			{Key: "maxOfflineSessionsPerUser", Type: runtimecfg.TypeInt, Default: 10, Min: f(1), Max: f(100), HotReload: true},
			{Key: "offlineSessionTtlDays", Type: runtimecfg.TypeInt, Default: 14, Min: f(1), Max: f(365), HotReload: true},
			{Key: "allowMobileOfflineCache", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "allowSelectiveSubtreePull", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "multipartThresholdMb", Type: runtimecfg.TypeInt, Default: 16, Min: f(5), Max: f(512), HotReload: true},
			{Key: "multipartChunkSizeMb", Type: runtimecfg.TypeInt, Default: 8, Min: f(5), Max: f(128), HotReload: true},
			{Key: "maxConcurrentUploads", Type: runtimecfg.TypeInt, Default: 4, Min: f(1), Max: f(16), HotReload: true},
			{Key: "maxConcurrentDownloads", Type: runtimecfg.TypeInt, Default: 4, Min: f(1), Max: f(16), HotReload: true},
			{Key: "maxUploadRateKbps", Type: runtimecfg.TypeInt, Default: 0, Min: f(0), Max: f(1048576), HotReload: true},
			{Key: "maxDownloadRateKbps", Type: runtimecfg.TypeInt, Default: 0, Min: f(0), Max: f(1048576), HotReload: true},
			{Key: "maxOpsPerBatch", Type: runtimecfg.TypeInt, Default: 2000, Min: f(100), Max: f(10000), HotReload: true},
			{Key: "planTtlMinutes", Type: runtimecfg.TypeInt, Default: 60, Min: f(5), Max: f(1440), HotReload: true},
			{Key: "remoteWipePolicy", Type: runtimecfg.TypeString, Default: WipePolicyPrompt, Enum: []string{WipePolicyPrompt, WipePolicyMetadataOnly, WipePolicyWipeLocalFiles}, HotReload: true},
			{Key: "desktopMinAppVersion", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "desktopUpdateChannel", Type: runtimecfg.TypeString, Default: UpdateChannelStable, Enum: []string{UpdateChannelStable, UpdateChannelPreview, UpdateChannelDisabled}, HotReload: true},
			{Key: "desktopUpdateSourceMode", Type: runtimecfg.TypeString, Default: UpdateSourceGitHub, Enum: []string{UpdateSourceGitHub, UpdateSourceFeedURL, UpdateSourceDisabled}, HotReload: true},
			{Key: "desktopGithubRepo", Type: runtimecfg.TypeString, Default: DefaultDesktopGitHubRepo, HotReload: true},
			{Key: "desktopGithubMirrorPrefix", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "desktopGithubToken", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true},
			{Key: "desktopUpdateProxyDownload", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "desktopUpdateRequireSignature", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "desktopUpdateCheckIntervalMinutes", Type: runtimecfg.TypeInt, Default: 360, Min: f(15), Max: f(10080), HotReload: true},
			{Key: "desktopUpdateFeedUrl", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "desktopDownloadUrl", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "allowWindowsServiceMode", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "allowExplorerIntegration", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "allowOnDemandHydration", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "defaultHydrationMode", Type: runtimecfg.TypeString, Default: HydrationModeFull, Enum: []string{HydrationModeFull, HydrationModeOnDemand}, HotReload: true},
			{Key: "allowMultiAccount", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "allowWindowsHelloUnlock", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "windowsHelloCacheMinutes", Type: runtimecfg.TypeInt, Default: 15, Min: f(1), Max: f(240), HotReload: true},
		},
	}
}

// MatchesIgnored checks whether any path segment matches one of the configured glob patterns.
func MatchesIgnored(relPath string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	parts := strings.Split(strings.ReplaceAll(relPath, "\\", "/"), "/")
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		for _, pat := range patterns {
			if ok, err := path.Match(pat, seg); err == nil && ok {
				return true
			}
		}
	}
	return false
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func clampInt(v, minV, maxV, fallback int) int {
	if v < minV || v > maxV {
		return fallback
	}
	return v
}

func clampIntAllowZero(v, maxV, fallback int) int {
	if v < 0 || v > maxV {
		return fallback
	}
	return v
}

func normalizeEnum(raw, fallback string, allowed ...string) string {
	val := strings.ToLower(strings.TrimSpace(raw))
	for _, a := range allowed {
		if val == a {
			return val
		}
	}
	return fallback
}

func normalizeGitHubRepo(raw, fallback string) string {
	v := strings.Trim(strings.TrimSpace(raw), "/")
	owner, repo, ok := strings.Cut(v, "/")
	if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") {
		return fallback
	}
	for _, part := range []string{owner, repo} {
		for i := 0; i < len(part); i++ {
			c := part[i]
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.') {
				return fallback
			}
		}
	}
	return owner + "/" + repo
}
