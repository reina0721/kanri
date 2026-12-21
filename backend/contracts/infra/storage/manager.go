package storage

import (
	"context"
	"net/http"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
)

// DriverFieldSpec describes one configurable parameter of a storage engine driver,
// driving both backend validation/redaction and Admin Console dynamic forms.
type DriverFieldSpec struct {
	Key         string   `json:"key"`
	Type        string   `json:"type"` // "string" | "int" | "bool" | "enum" | "secret" | "multiline"
	Required    bool     `json:"required,omitempty"`
	Sensitive   bool     `json:"sensitive,omitempty"`
	Default     any      `json:"default,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Options     []string `json:"options,omitempty"`
}

// DriverMeta describes one pluggable storage engine registered via "storage.drivers@1".
type DriverMeta struct {
	Driver       string            `json:"driver"`
	SlotID       string            `json:"-"`
	Kind         StoreKind         `json:"kind"`
	DisplayName  string            `json:"displayName"`
	Description  string            `json:"description,omitempty"`
	SecretFields []string          `json:"secretFields,omitempty"`
	Fields       []DriverFieldSpec `json:"fields,omitempty"`
}

// ProbeResult reports live connectivity and capabilities for a candidate store spec.
type ProbeResult struct {
	OK            bool           `json:"ok"`
	Code          string         `json:"code"`
	Message       string         `json:"message"`
	LatencyMs     int64          `json:"latencyMs"`
	EngineVersion string         `json:"engineVersion,omitempty"`
	Details       map[string]any `json:"details,omitempty"`
}

// OpenOptions carries host-provided runtime context when opening a physical store instance.
type OpenOptions struct {
	DataDir       string
	SigningSecret string
	HTTPClient    *http.Client
}

// OpenedStore bundles the typed runtime handle(s) for one opened physical store.
type OpenedStore struct {
	ID            string
	Kind          StoreKind
	Driver        string
	EngineVersion string
	Datastore     datastore.Store
	Cache         cache.RemoteStore
	RateStore     admission.DistributedStore
	Blob          objectstore.Store
	LocalTokens   objectstore.LocalTokenHandler
	PubSub        realtime.Broker
	Ping          func(ctx context.Context) error
	Close         func(ctx context.Context) error
}

// DriverFactory creates and probes physical store instances for one (Kind, Driver) pair.
// Driver extensions contribute implementations to SPI slot "storage.drivers@1".
type DriverFactory interface {
	Meta() DriverMeta
	Probe(ctx context.Context, spec StoreSpec, opts OpenOptions) ProbeResult
	Open(ctx context.Context, id string, spec StoreSpec, opts OpenOptions) (OpenedStore, error)
}

// DriverSink collects passive DriverFactory contributions ("storage.drivers@1").
type DriverSink interface {
	AddDriver(DriverFactory) error
}

// DriverCatalog exposes all compiled storage drivers and stateless connectivity probing
// usable in both Setup Mode and Running Mode ("storage.driver-catalog@1").
type DriverCatalog interface {
	Drivers() []DriverMeta
	Lookup(kind StoreKind, driver string) (DriverFactory, bool)
	Probe(ctx context.Context, spec StoreSpec, opts OpenOptions) ProbeResult
}

// TopologyStore persists and reads <dataDir>/topology.json with secret redaction & preservation.
type TopologyStore interface {
	ConfigPath(ctx context.Context) (string, error)
	DataDir(ctx context.Context) (string, error)
	Exists(ctx context.Context) (bool, error)
	DefaultTopology(ctx context.Context) (TopologyDocument, error)
	Load(ctx context.Context) (*TopologyDocument, error)
	Save(ctx context.Context, doc TopologyDocument) error
	Rollback(ctx context.Context) error
	EnvOverrides(ctx context.Context) []string
}

// TopologySnapshot is returned to the Admin Console to render stores, roles, domains, and health.
type TopologySnapshot struct {
	Version      int                      `json:"version"`
	ConfiguredAt string                   `json:"configuredAt,omitempty"`
	ConfigPath   string                   `json:"configPath"`
	LocalKeys    []string                 `json:"localKeys"`
	EnvOverrides []string                 `json:"envOverrides"`
	Roles        RoleBindings             `json:"roles"`
	RoleLocks    map[Role]bool            `json:"roleLocks"`
	Stores          []RedactedStoreSpec           `json:"stores"`
	BlobGroups      map[string]BlobGroupSpec      `json:"blobGroups,omitempty"`
	DatastoreGroups map[string]DatastoreGroupSpec `json:"datastoreGroups,omitempty"`
	Domains         []ResolvedDomainView          `json:"domains"`
	Drivers      []DriverMeta             `json:"drivers"`
}

// BindingChangeImpact summarizes the dry-run effect of changing a role or domain binding.
type BindingChangeImpact struct {
	OwnerID          string                     `json:"ownerId"`
	Kind             StoreKind                  `json:"kind"`
	FromStoreID      string                     `json:"fromStoreId"`
	ToStoreID        string                     `json:"toStoreId"`
	TargetProbe      ProbeResult                `json:"targetProbe"`
	TargetCollections []datastore.CollectionStat `json:"targetCollections,omitempty"`
	TargetHasData    bool                       `json:"targetHasData"`
	ConsistencyBefore ConsistencyMode           `json:"consistencyBefore,omitempty"`
	ConsistencyAfter  ConsistencyMode           `json:"consistencyAfter,omitempty"`
	SplitPartners    []string                   `json:"splitPartners,omitempty"`
	RequiresRestart  bool                       `json:"requiresRestart"`
	Locked           bool                       `json:"locked"`
	LockReason       string                     `json:"lockReason,omitempty"`
}

// BindingPreviewResult is returned by TopologyManager.PreviewBindings.
type BindingPreviewResult struct {
	Allowed         bool                  `json:"allowed"`
	RequiresRestart bool                  `json:"requiresRestart"`
	BlockedReasons  []string              `json:"blockedReasons,omitempty"`
	Impacts         []BindingChangeImpact `json:"impacts"`
}

// BindingApplyResult is returned by TopologyManager.ApplyBindings.
type BindingApplyResult struct {
	Applied         bool             `json:"applied"`
	HotSwapped      bool             `json:"hotSwapped"`
	RequiresRestart bool             `json:"requiresRestart"`
	SwitchedOwners  []string         `json:"switchedOwners,omitempty"`
	Topology        TopologySnapshot `json:"topology"`
}

// TopologyManager provides live inspection and controlled mutation of the multi-store
// topology for Admin Console APIs ("storage.topology-manager@1").
type TopologyManager interface {
	Snapshot(ctx context.Context) (TopologySnapshot, error)
	Drivers() []DriverMeta
	ProbeStore(ctx context.Context, storeID string, spec StoreSpec) ProbeResult
	UpsertStore(ctx context.Context, storeID string, spec StoreSpec) (RedactedStoreSpec, error)
	DeleteStore(ctx context.Context, storeID string) error
	PreviewBindings(ctx context.Context, roles RoleBindings, bindings map[string]DomainBinding) (BindingPreviewResult, error)
	ApplyBindings(ctx context.Context, roles RoleBindings, bindings map[string]DomainBinding) (BindingApplyResult, error)
}

// BlobGroupManager is an optional extension implemented by TopologyManager to manage
// multi-pool object storage groups (single_active, active_standby, read_fallback).
type BlobGroupManager interface {
	UpsertBlobGroup(ctx context.Context, groupID string, spec BlobGroupSpec) (TopologySnapshot, error)
	DeleteBlobGroup(ctx context.Context, groupID string) (TopologySnapshot, error)
}

// DatastoreGroupManager is an optional extension implemented by TopologyManager to manage
// datastore read-replica and warm standby DR groups.
type DatastoreGroupManager interface {
	UpsertDatastoreGroup(ctx context.Context, groupID string, spec DatastoreGroupSpec) (TopologySnapshot, error)
	DeleteDatastoreGroup(ctx context.Context, groupID string) (TopologySnapshot, error)
	PromoteDatastoreStandby(ctx context.Context, groupID string) (TopologySnapshot, error)
}

// MobilityCoordinator is an optional extension implemented by TopologyManager for
// per-node telemetry inspection, transient opening of idle stores, and lifecycle state
// signaling during background data mobility jobs.
type MobilityCoordinator interface {
	InspectStoreTelemetry(ctx context.Context, storeID string) (StoreTelemetry, error)
	OpenStoreTransient(ctx context.Context, storeID string) (OpenedStore, func(), error)
	SetStoreLifecycle(storeID string, state LifecycleState)
	CurrentRuntimeSettings(ctx context.Context) RuntimeSettings
	TopologyDocumentCopy() TopologyDocument
	Descriptors() []DomainDescriptor
	ReloadFromTopologyStore(ctx context.Context) error
}

// DatastoreChangeEvent records a live write observed on a source datastore during online migration.
type DatastoreChangeEvent struct {
	Collection string
	DocID      any
	Deleted    bool
	FullRescan bool
}

// DatastoreCaptureSession tracks live mutations and coordinates a sub-second write fence
// during online datastore migration cutover.
type DatastoreCaptureSession interface {
	Drain() []DatastoreChangeEvent
	AcquireWriteFence(ctx context.Context, timeout time.Duration) (release func(), err error)
	Close()
}

// DatastoreCaptureCoordinator is an optional extension on TopologyManager enabling
// zero-steady-state-overhead write capture and write fencing during online datastore migrations.
type DatastoreCaptureCoordinator interface {
	BeginDatastoreCapture(storeID string) (DatastoreCaptureSession, error)
}
