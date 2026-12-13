package winint

// FetchDataCallback streams requested byte ranges from Kanri cloud storage into a Windows Cloud Files placeholder.
type FetchDataCallback func(fileIdentity string, offset, length int64) ([]byte, error)

// SyncRootRegistrar registers Windows Cloud Files API sync roots, manages On-Demand placeholders,
// and updates Explorer sync status badges.
type SyncRootRegistrar interface {
	Available() bool
	RegisterRoot(syncRootID, displayName, localPath string) error
	UnregisterRoot(localPath string) error
	SetInSync(localPath string, inSync bool) error
}

// OnDemandRegistrar extends SyncRootRegistrar with Windows Files On-Demand (cldapi.dll) operations.
type OnDemandRegistrar interface {
	SyncRootRegistrar
	SupportsOnDemand() bool
	RegisterRootWithHydration(syncRootID, displayName, localPath string, onDemand bool) error
	ConnectSyncRoot(localPath string, fetch FetchDataCallback) error
	DisconnectSyncRoot(localPath string) error
	CreatePlaceholder(localRoot, relPath, fileIdentity string, sizeBytes int64, mtimeNs int64) error
	HydrateFile(localPath string) error
	DehydrateFile(localPath string) error
}

// HelloStatus describes Windows Hello biometric unlock availability and cached state.
type HelloStatus struct {
	Available     bool  `json:"available"`
	Allowed       bool  `json:"allowed"`
	Unlocked      bool  `json:"unlocked"`
	UnlockedUntil int64 `json:"unlockedUntil,omitempty"`
	CacheMinutes  int   `json:"cacheMinutes"`
}

// ServiceStatus describes the current state of the KanriSyncDaemon Windows Service.
type ServiceStatus struct {
	Supported bool   `json:"supported"`
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	State     string `json:"state"`
}

const WindowsServiceName = "KanriSyncDaemon"
const WindowsServiceDisplayName = "Kanri Desktop Sync Service"
const WindowsServiceDescription = "Background bidirectional file synchronization service for Kanri Knowledge Base"
