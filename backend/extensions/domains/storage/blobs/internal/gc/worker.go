package gc

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
)

const (
	HandlerIDGCSweep  = "blobs.gc-sweep"
	ScheduleIDGCSweep = "blobs.gc-schedule"
	defaultGrace      = 24 * time.Hour
	sweepInterval     = 6 * time.Hour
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
	if err := handlers.AddHandler(jobs.HandlerSpec{
		ID:    HandlerIDGCSweep,
		Queue: jobs.QueueHeavy,
		Kind:  HandlerIDGCSweep,
		Lease: 10 * time.Minute,
		Handle: func(ctx context.Context, _ jobs.JobContext) error {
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
			_, err := st.RunGCSweep(ctx, referenced, defaultGrace, clock.Now(clk).UnixMilli())
			return err
		},
	}); err != nil {
		return err
	}
	return schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       ScheduleIDGCSweep,
		Queue:    jobs.QueueHeavy,
		Kind:     HandlerIDGCSweep,
		Interval: sweepInterval,
	})
}
