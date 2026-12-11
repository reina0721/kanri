package mobility

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
)

// RegisterWorker registers heavy background job handlers and dynamic schedules for the
// Data Mobility Engine (job execution, periodic active_standby blob replica sync, and periodic bit-rot scrub).
func RegisterWorker(handlers jobs.HandlerSink, schedules jobs.ScheduleSink, eng *Engine) error {
	if err := handlers.AddHandler(jobs.HandlerSpec{
		ID:    HandlerIDMobilityRun,
		Queue: jobs.QueueHeavy,
		Kind:  HandlerIDMobilityRun,
		Lease: 30 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			if eng == nil {
				return nil
			}
			var payload struct {
				JobID string `json:"jobId"`
			}
			if err := json.Unmarshal(job.Payload, &payload); err != nil || strings.TrimSpace(payload.JobID) == "" {
				return ErrInvalidJob
			}
			return eng.ExecuteJob(ctx, strings.TrimSpace(payload.JobID), job)
		},
	}); err != nil {
		return err
	}

	if err := handlers.AddHandler(jobs.HandlerSpec{
		ID:    HandlerIDBlobReplicaSync,
		Queue: jobs.QueueHeavy,
		Kind:  HandlerIDBlobReplicaSync,
		Lease: 20 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			if eng == nil || eng.coord == nil {
				return nil
			}
			doc := eng.coord.TopologyDocumentCopy()
			syncedGroups := 0
			for gid, grp := range doc.BlobGroups {
				if grp.Mode != "active_standby" || len(grp.ReplicaStoreIDs) == 0 {
					continue
				}
				rec, err := eng.CreateJob(ctx, CreateJobInput{
					Kind:          KindBlobReplicaSync,
					SourceStoreID: grp.PrimaryStoreID,
					Options:       JobOptions{GroupID: gid},
				}, "system")
				if err == nil && rec.JobID != "" {
					syncedGroups++
				}
			}
			if job.SetResult != nil {
				// Best-effort schedule summary after enqueuing replica sync jobs.
				_ = job.SetResult(ctx, map[string]any{"enqueuedGroups": syncedGroups})
			}
			return nil
		},
	}); err != nil {
		return err
	}

	if err := handlers.AddHandler(jobs.HandlerSpec{
		ID:    HandlerIDBlobBitrotScrub,
		Queue: jobs.QueueHeavy,
		Kind:  HandlerIDBlobBitrotScrub,
		Lease: 30 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			if eng == nil || eng.coord == nil {
				return nil
			}
			doc := eng.coord.TopologyDocumentCopy()
			primaryID := doc.ResolvePrimaryBlobStoreID(doc.Roles.Blob)
			if primaryID == "" {
				return nil
			}
			_, err := eng.CreateJob(ctx, CreateJobInput{
				Kind:          KindBlobBitrotScrub,
				SourceStoreID: primaryID,
			}, "system")
			return err
		},
	}); err != nil {
		return err
	}

	if err := schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       ScheduleIDBlobReplicaSync,
		Queue:    jobs.QueueHeavy,
		Kind:     HandlerIDBlobReplicaSync,
		Interval: 10 * time.Minute,
	}); err != nil {
		return err
	}

	return schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       ScheduleIDBlobBitrotScrub,
		Queue:    jobs.QueueHeavy,
		Kind:     HandlerIDBlobBitrotScrub,
		Interval: 7 * 24 * time.Hour,
		IntervalProvider: func(ctx context.Context) time.Duration {
			if eng == nil {
				return 7 * 24 * time.Hour
			}
			days := eng.settings(ctx).Mobility.BitrotScrubIntervalDays
			if days <= 0 {
				days = 7
			}
			return time.Duration(days) * 24 * time.Hour
		},
	})
}
