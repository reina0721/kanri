package gc

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
)

const (
	HandlerIDGCSweep         = "blobs.gc-sweep"
	ScheduleIDGCSweep        = "blobs.gc-schedule"
	HandlerIDInventoryScan   = "blobs.inventory-scan"
	ScheduleIDInventoryScan  = "blobs.inventory-scan-schedule"
	defaultGrace             = 24 * time.Hour
	sweepInterval            = 6 * time.Hour
	defaultInventoryInterval = 12 * time.Hour
)

type UsageScanners struct {
	mu       sync.Mutex
	scanners map[string]objectstore.BlobUsageScanner
}

func NewUsageScanners() *UsageScanners {
	return &UsageScanners{scanners: make(map[string]objectstore.BlobUsageScanner)}
}

func (*UsageScanners) ScannerID(s objectstore.BlobUsageScanner) string {
	return s.ID
}

func (u *UsageScanners) AddBlobUsageScanner(s objectstore.BlobUsageScanner) error {
	id := strings.TrimSpace(s.ID)
	if id == "" || s.ReferencedHashes == nil {
		return errors.New("invalid blob usage scanner")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if _, dup := u.scanners[id]; dup {
		return errors.New("duplicate blob usage scanner: " + id)
	}
	u.scanners[id] = s
	return nil
}

func (u *UsageScanners) List() []objectstore.BlobUsageScanner {
	u.mu.Lock()
	defer u.mu.Unlock()
	keys := slices.Sorted(maps.Keys(u.scanners))
	out := make([]objectstore.BlobUsageScanner, 0, len(keys))
	for _, k := range keys {
		out = append(out, u.scanners[k])
	}
	return out
}

func Register(handlers jobs.HandlerSink, schedules jobs.ScheduleSink, st api.Store, scanners *UsageScanners, clk clock.Source) error {
	return RegisterWithConfig(handlers, schedules, st, scanners, clk, nil)
}

func RegisterWithConfig(handlers jobs.HandlerSink, schedules jobs.ScheduleSink, st api.Store, scanners *UsageScanners, clk clock.Source, cfg runtimecfg.Reader) error {
	return RegisterAll(handlers, schedules, st, nil, nil, nil, scanners, clk, cfg)
}

func loadInventoryScanInterval(ctx context.Context, cfg runtimecfg.Reader) time.Duration {
	if cfg == nil {
		return defaultInventoryInterval
	}
	type wireTelemetry struct {
		InventoryScanIntervalHours int `json:"inventoryScanIntervalHours"`
	}
	loaded, _, err := runtimecfg.Load(ctx, cfg, "storage.telemetry", wireTelemetry{InventoryScanIntervalHours: 12})
	if err != nil || loaded.InventoryScanIntervalHours <= 0 {
		return defaultInventoryInterval
	}
	return time.Duration(loaded.InventoryScanIntervalHours) * time.Hour
}

func RegisterAll(
	handlers jobs.HandlerSink,
	schedules jobs.ScheduleSink,
	st api.Store,
	inv api.InventoryManager,
	blobRouter objectstore.Router,
	topo storage.TopologyManager,
	scanners *UsageScanners,
	clk clock.Source,
	cfg runtimecfg.Reader,
) error {
	if err := handlers.AddHandler(jobs.HandlerSpec{
		ID:    HandlerIDGCSweep,
		Queue: jobs.QueueHeavy,
		Kind:  HandlerIDGCSweep,
		Lease: 10 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			referenced := make(map[string]struct{})
			if scanners != nil {
				for _, sc := range scanners.List() {
					hashes, err := sc.ReferencedHashes(ctx)
					if err != nil {
						return err
					}
					for h := range hashes {
						referenced[h] = struct{}{}
					}
				}
			}
			grace := blobs.LoadQuotaSettings(ctx, cfg, 0).GCGrace()
			if grace <= 0 {
				grace = defaultGrace
			}
			res, err := st.RunGCSweep(ctx, referenced, grace, clock.Now(clk).UnixMilli())
			if err != nil {
				return err
			}
			if job.SetResult != nil {
				// Best-effort job result summary; GC sweep already committed.
				_ = job.SetResult(ctx, map[string]any{
					"markedPending":  res.MarkedPending,
					"restored":       res.Restored,
					"deleted":        res.Deleted,
					"reclaimedBytes": res.ReclaimedBytes,
				})
			}
			return nil
		},
	}); err != nil {
		return err
	}
	if err := schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       ScheduleIDGCSweep,
		Queue:    jobs.QueueHeavy,
		Kind:     HandlerIDGCSweep,
		Interval: sweepInterval,
		IntervalProvider: func(ctx context.Context) time.Duration {
			return blobs.LoadQuotaSettings(ctx, cfg, 0).GCSweepInterval()
		},
	}); err != nil {
		return err
	}
	if err := handlers.AddHandler(jobs.HandlerSpec{
		ID:    HandlerIDInventoryScan,
		Queue: jobs.QueueHeavy,
		Kind:  HandlerIDInventoryScan,
		Lease: 15 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			if inv == nil || blobRouter == nil {
				return nil
			}
			now := clock.Now(clk).UnixMilli()
			var targetStoreIDs []string
			if len(job.Payload) > 0 {
				var p struct {
					StoreID string `json:"storeId"`
				}
				if json.Unmarshal(job.Payload, &p) == nil && strings.TrimSpace(p.StoreID) != "" {
					targetStoreIDs = []string{strings.TrimSpace(p.StoreID)}
				}
			}
			if len(targetStoreIDs) == 0 && topo != nil {
				if snap, err := topo.Snapshot(ctx); err == nil {
					for _, spec := range snap.Stores {
						if spec.Kind == storage.KindBlob && spec.Lifecycle != storage.LifecycleIdle {
							targetStoreIDs = append(targetStoreIDs, spec.ID)
						}
					}
				}
			}
			if len(targetStoreIDs) == 0 {
				if mpr, ok := blobRouter.(objectstore.MultiPoolRouter); ok {
					if pid := strings.TrimSpace(mpr.PrimaryStoreIDFor("domains.blobs")); pid != "" {
						targetStoreIDs = []string{pid}
					}
				}
			}
			scanned := 0
			for _, sid := range targetStoreIDs {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				var objStore objectstore.Store
				var release func()
				if sByID, ok := blobRouter.StoreByID(sid); ok && sByID != nil {
					objStore = sByID
				} else if coord, ok := topo.(storage.MobilityCoordinator); ok {
					if opened, rel, oErr := coord.OpenStoreTransient(ctx, sid); oErr == nil && opened.Blob != nil {
						objStore = opened.Blob
						release = rel
					}
				}
				if objStore == nil {
					continue
				}
				_, scanErr := inv.ScanStoreInventory(ctx, sid, objStore, now)
				if release != nil {
					release()
				}
				if scanErr != nil {
					return scanErr
				}
				scanned++
			}
			if job.SetResult != nil {
				// Best-effort result recording after inventory snapshots persisted.
				_ = job.SetResult(ctx, map[string]any{"scannedStores": scanned})
			}
			return nil
		},
	}); err != nil {
		return err
	}
	return schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       ScheduleIDInventoryScan,
		Queue:    jobs.QueueHeavy,
		Kind:     HandlerIDInventoryScan,
		Interval: defaultInventoryInterval,
		IntervalProvider: func(ctx context.Context) time.Duration {
			return loadInventoryScanInterval(ctx, cfg)
		},
	})
}
