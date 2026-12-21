package mobility

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
)

// RegisterWorker registers heavy background job handlers and dynamic schedules for the
// Data Mobility Engine (job execution, periodic active_standby blob replica sync, periodic bit-rot scrub,
// and periodic warm standby datastore sync).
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
				if strings.EqualFold(grp.ReplicationMode, "sync") {
					continue
				}
				rec, err := eng.CreateJob(ctx, CreateJobInput{
					Kind:          KindBlobReplicaSync,
					SourceStoreID: grp.PrimaryStoreID,
					Options:       JobOptions{GroupID: gid},
				}, "system")
				if err != nil {
					slog.Warn("storageadmin: failed to enqueue blob replica sync", "groupId", gid, "err", err)
					continue
				}
				if rec.JobID != "" {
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
			seen := make(map[string]bool)
			var targets []string
			if primaryID := doc.ResolvePrimaryBlobStoreID(doc.Roles.Blob); primaryID != "" {
				seen[primaryID] = true
				targets = append(targets, primaryID)
			}
			for _, grp := range doc.BlobGroups {
				if grp.Mode != "active_standby" {
					continue
				}
				for _, rid := range grp.ReplicaStoreIDs {
					if rid != "" && !seen[rid] {
						seen[rid] = true
						targets = append(targets, rid)
					}
				}
			}
			var firstErr error
			enqueued := 0
			for _, sid := range targets {
				rec, err := eng.CreateJob(ctx, CreateJobInput{
					Kind:          KindBlobBitrotScrub,
					SourceStoreID: sid,
				}, "system")
				if err != nil {
					slog.Warn("storageadmin: failed to enqueue blob bitrot scrub", "storeId", sid, "err", err)
					if firstErr == nil {
						firstErr = err
					}
					continue
				}
				if rec.JobID != "" {
					enqueued++
				}
			}
			if job.SetResult != nil {
				_ = job.SetResult(ctx, map[string]any{"enqueuedStores": enqueued})
			}
			if enqueued == 0 {
				return firstErr
			}
			return nil
		},
	}); err != nil {
		return err
	}

	if err := handlers.AddHandler(jobs.HandlerSpec{
		ID:    HandlerIDDatastoreStandbySync,
		Queue: jobs.QueueHeavy,
		Kind:  HandlerIDDatastoreStandbySync,
		Lease: 30 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			if eng == nil || eng.coord == nil {
				return nil
			}
			doc := eng.coord.TopologyDocumentCopy()
			enqueued := 0
			for gid, grp := range doc.DatastoreGroups {
				if grp.StandbySyncIntervalMins <= 0 || strings.TrimSpace(grp.StandbyStoreID) == "" || strings.TrimSpace(grp.PrimaryStoreID) == "" {
					continue
				}
				rec, err := eng.CreateJob(ctx, CreateJobInput{
					Kind:          KindDatastoreStandbySync,
					SourceStoreID: grp.PrimaryStoreID,
					TargetStoreID: grp.StandbyStoreID,
					Options:       JobOptions{GroupID: gid},
				}, "system")
				if err != nil {
					slog.Warn("storageadmin: failed to enqueue datastore standby sync", "groupId", gid, "err", err)
					continue
				}
				if rec.JobID != "" {
					enqueued++
				}
			}
			if job.SetResult != nil {
				_ = job.SetResult(ctx, map[string]any{"enqueuedGroups": enqueued})
			}
			return nil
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

	if err := schedules.AddSchedule(jobs.ScheduleSpec{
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
	}); err != nil {
		return err
	}

	return schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       ScheduleIDDatastoreStandbySync,
		Queue:    jobs.QueueHeavy,
		Kind:     HandlerIDDatastoreStandbySync,
		Interval: 15 * time.Minute,
		IntervalProvider: func(ctx context.Context) time.Duration {
			if eng == nil || eng.coord == nil {
				return 15 * time.Minute
			}
			doc := eng.coord.TopologyDocumentCopy()
			minMins := 0
			for _, grp := range doc.DatastoreGroups {
				if grp.StandbySyncIntervalMins > 0 && strings.TrimSpace(grp.StandbyStoreID) != "" {
					if minMins == 0 || grp.StandbySyncIntervalMins < minMins {
						minMins = grp.StandbySyncIntervalMins
					}
				}
			}
			if minMins <= 0 {
				return 15 * time.Minute
			}
			return time.Duration(minMins) * time.Minute
		},
	})
}
