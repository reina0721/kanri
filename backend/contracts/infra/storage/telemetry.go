package storage

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
)

// LiveTrafficStats captures lightweight in-process atomic traffic counters for a storage node.
type LiveTrafficStats struct {
	IngressBytesTotal int64  `json:"ingressBytesTotal"`
	EgressBytesTotal  int64  `json:"egressBytesTotal"`
	ReadOpsTotal      int64  `json:"readOpsTotal"`
	WriteOpsTotal     int64  `json:"writeOpsTotal"`
	DeleteOpsTotal    int64  `json:"deleteOpsTotal"`
	ErrorTotal        int64  `json:"errorTotal"`
	EWMALatencyMs     int64  `json:"ewmaLatencyMs"`
	CircuitState      string `json:"circuitState,omitempty"` // "closed" | "open"
}

// BlobCompositionStats summarizes physical vs logical object breakdown on one object storage pool.
type BlobCompositionStats struct {
	CASBytes             int64    `json:"casBytes"`
	CASCount             int64    `json:"casCount"`
	StagingBytes         int64    `json:"stagingBytes"`
	StagingCount         int64    `json:"stagingCount"`
	AvatarBytes          int64    `json:"avatarBytes"`
	AvatarCount          int64    `json:"avatarCount"`
	PreviewBytes         int64    `json:"previewBytes"`
	PreviewCount         int64    `json:"previewCount"`
	OrphanBytes          int64    `json:"orphanBytes"`
	OrphanCount          int64    `json:"orphanCount"`
	IncompleteMultiparts int64    `json:"incompleteMultiparts"`
	OrphanSampleKeys     []string `json:"orphanSampleKeys,omitempty"`
}

// StoreTelemetry aggregates live health, lifecycle, physical capacity, engine usage,
// composition drift, and real-time I/O telemetry for any physical storage node.
type StoreTelemetry struct {
	StoreID        string                  `json:"storeId"`
	Kind           StoreKind               `json:"kind"`
	Driver         string                  `json:"driver"`
	Lifecycle      LifecycleState          `json:"lifecycle"`
	Health         StoreHealth             `json:"health"`
	BudgetBytes    int64                   `json:"budgetBytes,omitempty"`
	UsedBytes      int64                   `json:"usedBytes"`
	UtilizationPct float64                 `json:"utilizationPct,omitempty"`
	WarnThreshold  int                     `json:"warnThresholdPct,omitempty"`
	CritThreshold  int                     `json:"critThresholdPct,omitempty"`
	Volume         *objectstore.VolumeStats `json:"volume,omitempty"`
	Engine         *datastore.EngineStats  `json:"engine,omitempty"`
	CacheStats     *cache.EngineStats      `json:"cacheStats,omitempty"`
	BrokerStats    *realtime.BrokerStats   `json:"brokerStats,omitempty"`
	Composition    *BlobCompositionStats   `json:"composition,omitempty"`
	Traffic        LiveTrafficStats        `json:"traffic"`
	LastScannedAt  string                  `json:"lastScannedAt,omitempty"`
	CollectedAt    string                  `json:"collectedAt"`
}

// TelemetrySettings holds Console-editable dynamic thresholds for namespace "storage.telemetry".
type TelemetrySettings struct {
	DefaultSoftBudgetBytes     int64
	WarnThresholdPct           int
	CritThresholdPct           int
	InventoryScanIntervalHours int
	OrphanGraceHours           int
	LiveWindowSeconds          int
}

// MobilitySettings holds Console-editable dynamic budgets for namespace "storage.mobility".
type MobilitySettings struct {
	DefaultMaxMBps          int
	DefaultMaxIOPS          int
	DefaultConcurrency      int
	SourceDBRTTBackoffMs    int
	CacheDrainGraceSeconds  int
	PubSubBridgeSeconds     int
	BitrotScrubIntervalDays int
	MaxConcurrentJobs       int
}

// RuntimeSettings combines storage.telemetry and storage.mobility dynamic policies.
type RuntimeSettings struct {
	Telemetry TelemetrySettings
	Mobility  MobilitySettings
}

// DefaultRuntimeSettings returns safe zero-overhead production defaults.
func DefaultRuntimeSettings() RuntimeSettings {
	return RuntimeSettings{
		Telemetry: TelemetrySettings{
			DefaultSoftBudgetBytes:     0,
			WarnThresholdPct:           80,
			CritThresholdPct:           92,
			InventoryScanIntervalHours: 12,
			OrphanGraceHours:           24,
			LiveWindowSeconds:          60,
		},
		Mobility: MobilitySettings{
			DefaultMaxMBps:          20,
			DefaultMaxIOPS:          200,
			DefaultConcurrency:      4,
			SourceDBRTTBackoffMs:    80,
			CacheDrainGraceSeconds:  60,
			PubSubBridgeSeconds:     30,
			BitrotScrubIntervalDays: 7,
			MaxConcurrentJobs:       2,
		},
	}
}

// SettingsProvider is contributed passively to slot "storage.settings-provider@1"
// by domains/site/runtimeconfig (via system.storage.policy) so storage policies
// stay dynamically editable from Admin Console without quadrant cycles.
type SettingsProvider struct {
	ID   string
	Load func(ctx context.Context) (RuntimeSettings, bool, error)
}

// SettingsProviderSink collects passive storage settings providers during assembly.
type SettingsProviderSink interface {
	AddSettingsProvider(SettingsProvider) error
}
