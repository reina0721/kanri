// Package store persists durable background jobs and recurring schedules across
// any structured datastore engine (SQLite, PostgreSQL, MongoDB).
package store

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const (
	OwnerID             = "system.jobs"
	JobsCollection      = "background-jobs"
	SchedulesCollection = "background-job-schedules"
)

// Schemas declares all collections and indexes owned by system.jobs.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: JobsCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "background_jobs_job_id_unique",
					Keys:   []datastore.IndexKey{{Field: "jobId"}},
					Unique: true,
				},
				{
					Name: "background_jobs_queue_status_run_priority",
					Keys: []datastore.IndexKey{
						{Field: "queue"},
						{Field: "status"},
						{Field: "runAt"},
						{Field: "priority", Desc: true},
					},
				},
				{
					Name:   "background_jobs_active_dedupe_unique",
					Keys:   []datastore.IndexKey{{Field: "dedupeKey"}},
					Unique: true,
					PartialFilter: datastore.And(
						datastore.IsType("dedupeKey", datastore.ValueString),
						datastore.In("status", string(jobs.StatePending), string(jobs.StateRunning)),
					),
				},
				{
					Name: "background_jobs_lease_expiry",
					Keys: []datastore.IndexKey{{Field: "status"}, {Field: "leaseUntil"}},
				},
			},
		},
		{
			Collection: SchedulesCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "background_job_schedules_id_unique",
					Keys:   []datastore.IndexKey{{Field: "scheduleId"}},
					Unique: true,
				},
			},
		},
	}
}

// Descriptor registers system.jobs on the dedicated jobs storage role (falling back to data).
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "system",
		DefaultRole: storage.RoleJobs,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{JobsCollection, SchedulesCollection},
		Order:       5,
		Prepare:     EnsureIndexes,
		Inspect: func(ctx context.Context, ds datastore.Store) ([]datastore.SchemaReport, error) {
			specs := Schemas()
			out := make([]datastore.SchemaReport, 0, len(specs))
			for _, spec := range specs {
				rep, err := ds.InspectSchema(ctx, spec)
				if err != nil {
					return nil, err
				}
				out = append(out, rep)
			}
			return out, nil
		},
	}
}

// EnsureIndexes idempotently creates all required schemas/indexes on ds.
func EnsureIndexes(ctx context.Context, ds datastore.Store) error {
	if ds == nil {
		return jobs.ErrUnavailable
	}
	for _, spec := range Schemas() {
		if err := ds.EnsureSchema(ctx, spec); err != nil {
			return err
		}
	}
	return nil
}
