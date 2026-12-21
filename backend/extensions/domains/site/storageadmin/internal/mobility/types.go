// Package mobility implements Kanri's unified, rate-limited, checkpointed Data Mobility
// Engine for Blob pools, vendor-neutral Datastores (SQLite/PostgreSQL/MongoDB), Caches,
// and Pub/Sub brokers.
package mobility

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const (
	OwnerID        = "domains.storageadmin"
	JobsCollection = "storage_mobility_jobs"

	HandlerIDMobilityRun           = "storage.mobility.run"
	HandlerIDBlobReplicaSync       = "storage.mobility.blob-replica-sync"
	HandlerIDBlobBitrotScrub       = "storage.mobility.blob-bitrot-scrub"
	HandlerIDDatastoreStandbySync  = "storage.mobility.datastore-standby-sync"
	ScheduleIDBlobReplicaSync      = "storage.mobility.blob-replica-sync-schedule"
	ScheduleIDBlobBitrotScrub      = "storage.mobility.blob-bitrot-scrub-schedule"
	ScheduleIDDatastoreStandbySync = "storage.mobility.datastore-standby-sync-schedule"
)

type JobKind string

const (
	KindBlobDeltaClone         JobKind = "blob_delta_clone"
	KindBlobOnlineMigrate      JobKind = "blob_online_migrate"
	KindBlobReplicaSync        JobKind = "blob_replica_sync"
	KindBlobBitrotScrub        JobKind = "blob_bitrot_scrub"
	KindBlobTierRebalance      JobKind = "blob_tier_rebalance"
	KindDatastoreSnapshotClone JobKind = "datastore_snapshot_clone"
	KindDatastoreOnlineMigrate JobKind = "datastore_online_migrate"
	KindDatastoreStandbySync   JobKind = "datastore_standby_sync"
	KindCacheSwitch            JobKind = "cache_switch"
	KindPubSubSwitch           JobKind = "pubsub_switch"
)

func (k JobKind) Valid() bool {
	switch k {
	case KindBlobDeltaClone, KindBlobOnlineMigrate, KindBlobReplicaSync, KindBlobBitrotScrub, KindBlobTierRebalance,
		KindDatastoreSnapshotClone, KindDatastoreOnlineMigrate, KindDatastoreStandbySync,
		KindCacheSwitch, KindPubSubSwitch:
		return true
	default:
		return false
	}
}

func (k JobKind) ExpectedStoreKind() storage.StoreKind {
	switch k {
	case KindBlobDeltaClone, KindBlobOnlineMigrate, KindBlobReplicaSync, KindBlobBitrotScrub, KindBlobTierRebalance:
		return storage.KindBlob
	case KindDatastoreSnapshotClone, KindDatastoreOnlineMigrate, KindDatastoreStandbySync:
		return storage.KindDatastore
	case KindCacheSwitch:
		return storage.KindCache
	case KindPubSubSwitch:
		return storage.KindPubSub
	default:
		return ""
	}
}

type JobStatus string

const (
	StatusQueued      JobStatus = "queued"
	StatusPlanning    JobStatus = "planning"
	StatusCopying     JobStatus = "copying"
	StatusCatchingUp  JobStatus = "catching_up"
	StatusVerifying   JobStatus = "verifying"
	StatusCuttingOver JobStatus = "cutting_over"
	StatusDraining    JobStatus = "draining"
	StatusCompleted   JobStatus = "completed"
	StatusPaused      JobStatus = "paused"
	StatusFailed      JobStatus = "failed"
	StatusCancelled   JobStatus = "cancelled"
	StatusRolledBack  JobStatus = "rolled_back"
)

func (s JobStatus) IsTerminal() bool {
	switch s {
	case StatusCompleted, StatusFailed, StatusCancelled, StatusRolledBack:
		return true
	default:
		return false
	}
}

var (
	ErrInvalidJob        = errors.New("mobility: invalid job specification")
	ErrJobNotFound       = errors.New("mobility: job not found")
	ErrInvalidTransition = errors.New("mobility: invalid job state transition")
	ErrConcurrencyLimit  = errors.New("mobility: maximum concurrent mobility jobs reached")
	ErrTxPartnerSplit    = errors.New("mobility: domain slice splits transactional partners without explicit acknowledgement")
	ErrTargetNotEmpty    = errors.New("mobility: target datastore is not empty")
)

// Structural unnamed-struct aliases matching domains/storage/blobs/api.InventoryManager
// ("blobs.inventory@1") without cross-leaf Go imports.
type BlobInfo = struct {
	SHA256    string
	ObjectKey string
	SizeBytes int64
	MIMEType  string
	CreatedAt int64
}

type OrphanCleanupResult = struct {
	DeletedObjects    int64
	ReclaimedBytes    int64
	AbortedMultiparts int64
}

type BlobInventory interface {
	ScanStoreInventory(ctx context.Context, storeID string, st objectstore.Store, now int64) (storage.BlobCompositionStats, error)
	GetStoreInventorySnapshot(ctx context.Context, storeID string) (storage.BlobCompositionStats, int64, bool, error)
	CleanupStoreOrphans(ctx context.Context, storeID string, st objectstore.Store, grace time.Duration, now int64) (OrphanCleanupResult, error)
	ListKnownBlobs(ctx context.Context, afterSHA256 string, limit int) ([]BlobInfo, error)
	ListPlacedHashes(ctx context.Context, storeID string) (map[string]struct{}, error)
	RecordPlacement(ctx context.Context, sha256, storeID string, sizeBytes int64, now int64) error
	DeletePlacement(ctx context.Context, sha256, storeID string) error
	AcquireMobilityLease(ctx context.Context, leaseID, storeID string, ttl time.Duration, now int64) error
	ReleaseMobilityLease(ctx context.Context, leaseID string) error
}

type JobOptions struct {
	Owners               []string
	BindRole             storage.Role
	GroupID              string
	RedactPII            bool
	DeleteSourceAfter    bool
	AllowSplitTxPartners bool
	MaxMBps              int
	MaxIOPS              int
	Concurrency          int
	ColdThresholdDays    int
	AutoCutover          bool
	OverwriteTarget      bool
}

type CreateJobInput struct {
	Kind          JobKind
	SourceStoreID string
	TargetStoreID string
	Options       JobOptions
}

type JobProgress struct {
	TotalItems     int64
	ProcessedItems int64
	SkippedItems   int64
	FailedItems    int64
	TotalBytes     int64
	ProcessedBytes int64
	VerifiedItems  int64
	HealedItems    int64
	CurrentPhase   string
	CurrentItem    string
	LastCursor     string
	SourceHashes   map[string]string
	TargetHashes   map[string]string
	CorruptKeys    []string
	BackoffEvents  int64
}

type JobRecord struct {
	JobID            string
	Kind             JobKind
	Status           JobStatus
	SourceStoreID    string
	TargetStoreID    string
	Options          JobOptions
	Progress         JobProgress
	ActorAccountID   string
	ErrorMessage     string
	RollbackRoles    *storage.RoleBindings
	RollbackBindings map[string]storage.DomainBinding
	CreatedAt        int64
	StartedAt        *int64
	UpdatedAt        int64
	CompletedAt      *int64
}

// JobCapabilities exposes server-computed action eligibility for UI rendering.
type JobCapabilities struct {
	CanPause    bool
	CanResume   bool
	CanCancel   bool
	CanCutover  bool
	CanRollback bool
}

// Capabilities computes which lifecycle control actions are currently valid for r.
func (r JobRecord) Capabilities() JobCapabilities {
	awaitingCutover := r.Status == StatusVerifying && r.Progress.CurrentPhase == "awaiting_cutover"
	isOnlineMigrate := r.Kind == KindDatastoreOnlineMigrate || r.Kind == KindBlobOnlineMigrate
	return JobCapabilities{
		CanPause:    !r.Status.IsTerminal() && r.Status != StatusPaused && !awaitingCutover,
		CanResume:   r.Status == StatusPaused || r.Status == StatusFailed,
		CanCancel:   !r.Status.IsTerminal(),
		CanCutover:  isOnlineMigrate && (awaitingCutover || r.Status == StatusCuttingOver),
		CanRollback: r.Status == StatusCompleted && r.RollbackRoles != nil,
	}
}

type PreviewResult struct {
	Allowed           bool
	BlockedReasons    []string
	Warnings          []string
	TxPartnerWarnings []string
	Collections       []string
	EstimatedItems    int64
	EstimatedBytes    int64
	RecommendedMode   string
	TargetHasData     bool
	TargetDocCount    int64
	TargetCollections []datastore.CollectionStat
}

// Schemas declares the storage_mobility_jobs collection owned by domains.storageadmin.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: JobsCollection,
			Indexes: []datastore.IndexSpec{
				{Name: "jobId_1", Keys: []datastore.IndexKey{{Field: "jobId"}}, Unique: true},
				{Name: "status_1_createdAt_-1", Keys: []datastore.IndexKey{{Field: "status"}, {Field: "createdAt", Desc: true, KeyType: datastore.ValueNumber}}},
				{Name: "kind_1_createdAt_-1", Keys: []datastore.IndexKey{{Field: "kind"}, {Field: "createdAt", Desc: true, KeyType: datastore.ValueNumber}}},
			},
		},
	}
}

// Descriptor returns the storage.descriptors@1 declaration for domains.storageadmin.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "system",
		DefaultRole: storage.RoleJobs,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{JobsCollection},
		Order:       45,
	}.WithSchemas(Schemas(), nil)
}
