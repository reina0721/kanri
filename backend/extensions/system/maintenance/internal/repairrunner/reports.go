package repairrunner

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
)

type reportDoc struct {
	ReportID       string                       `json:"reportId"`
	Mode           string                       `json:"mode"`
	Source         string                       `json:"source"`
	Target         string                       `json:"target,omitempty"`
	ActorAccountID string                       `json:"actorAccountId,omitempty"`
	Failure        string                       `json:"failure,omitempty"`
	DurationMs     int64                        `json:"durationMs"`
	Inspections    []maintenance.InspectionItem `json:"inspections,omitempty"`
	AsOf           *time.Time                   `json:"asOf,omitempty"`
	Retention      []maintenance.RetentionItem  `json:"retention,omitempty"`
	Repairs        []maintenance.RepairResult   `json:"repairs,omitempty"`
	CreatedAt      time.Time                    `json:"createdAt"`
}

func (r Runner) ListCheckpoints(ctx context.Context) ([]maintenance.CheckpointSummary, error) {
	if r.Handle == nil {
		return []maintenance.CheckpointSummary{}, nil
	}
	ds, err := r.Handle.Store()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[checkpoint](
		ctx,
		ds.Collection(ledgerName),
		datastore.All(),
		datastore.WithSort(datastore.Asc("_id")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]maintenance.CheckpointSummary, 0, len(docs))
	for _, d := range docs {
		var lease *time.Time
		if !d.LeaseUntil.IsZero() {
			t := d.LeaseUntil.UTC()
			lease = &t
		}
		out = append(out, maintenance.CheckpointSummary{
			ID:         d.ID,
			Version:    d.Version,
			Status:     d.Status,
			Checked:    d.Checked,
			Pending:    d.Pending,
			Changed:    d.Changed,
			Invalid:    d.Invalid,
			LeaseUntil: lease,
		})
	}
	return out, nil
}

func (r Runner) SaveReport(ctx context.Context, rec maintenance.ReportRecord) error {
	if r.Handle == nil {
		return errors.New("maintenance datastore handle unavailable")
	}
	ds, err := r.Handle.Store()
	if err != nil {
		return err
	}
	doc := reportDoc{
		ReportID:       rec.ReportID,
		Mode:           rec.Mode,
		Source:         rec.Source,
		Target:         rec.Target,
		ActorAccountID: rec.ActorAccountID,
		Failure:        rec.Failure,
		DurationMs:     rec.DurationMs,
		Inspections:    rec.Inspections,
		AsOf:           rec.AsOf,
		Retention:      rec.Retention,
		Repairs:        rec.Repairs,
		CreatedAt:      rec.CreatedAt.UTC(),
	}
	return ds.Collection(reportsCollection).Insert(ctx, doc)
}

func (r Runner) ListReports(ctx context.Context, filter maintenance.ReportListFilter) ([]maintenance.ReportRecord, int64, error) {
	if r.Handle == nil {
		return nil, 0, errors.New("maintenance datastore handle unavailable")
	}
	ds, err := r.Handle.Store()
	if err != nil {
		return nil, 0, err
	}
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	var conds []datastore.Filter
	if m := strings.TrimSpace(filter.Mode); m != "" {
		conds = append(conds, datastore.Eq("mode", m))
	}
	if s := strings.TrimSpace(filter.Source); s != "" {
		conds = append(conds, datastore.Eq("source", s))
	}
	f := datastore.And(conds...)
	col := ds.Collection(reportsCollection)
	total, err := col.Count(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	docs, err := datastore.FindAll[reportDoc](
		ctx,
		col,
		f,
		datastore.WithSort(datastore.Desc("createdAt"), datastore.Desc("reportId")),
		datastore.WithSkip(int64((page-1)*pageSize)),
		datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]maintenance.ReportRecord, 0, len(docs))
	for _, d := range docs {
		out = append(out, toReportRecord(d))
	}
	return out, total, nil
}

func (r Runner) GetReport(ctx context.Context, reportID string) (maintenance.ReportRecord, error) {
	if r.Handle == nil {
		return maintenance.ReportRecord{}, errors.New("maintenance datastore handle unavailable")
	}
	ds, err := r.Handle.Store()
	if err != nil {
		return maintenance.ReportRecord{}, err
	}
	var doc reportDoc
	found, err := ds.Collection(reportsCollection).FindOne(ctx, datastore.Eq("reportId", strings.TrimSpace(reportID)), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return maintenance.ReportRecord{}, err
	}
	if !found {
		return maintenance.ReportRecord{}, maintenance.ErrReportNotFound
	}
	return toReportRecord(doc), nil
}

func (r Runner) PruneReports(ctx context.Context, retentionDays, maxReports int) error {
	if r.Handle == nil {
		return nil
	}
	ds, err := r.Handle.Store()
	if err != nil {
		return err
	}
	col := ds.Collection(reportsCollection)
	if retentionDays > 0 {
		cutoff := r.now().Add(-time.Duration(retentionDays) * 24 * time.Hour)
		if _, err := col.DeleteMany(ctx, datastore.Lt("createdAt", cutoff)); err != nil {
			return err
		}
	}
	if maxReports > 0 {
		total, err := col.Count(ctx, datastore.All())
		if err != nil || total <= int64(maxReports) {
			return err
		}
		excess := total - int64(maxReports)
		oldDocs, err := datastore.FindAll[struct {
			ReportID string `json:"reportId"`
		}](
			ctx,
			col,
			datastore.All(),
			datastore.WithSort(datastore.Asc("createdAt"), datastore.Asc("reportId")),
			datastore.WithLimit(excess),
			datastore.WithProjection("reportId"),
		)
		if err != nil || len(oldDocs) == 0 {
			return err
		}
		ids := make([]string, 0, len(oldDocs))
		for _, d := range oldDocs {
			ids = append(ids, d.ReportID)
		}
		_, err = col.DeleteMany(ctx, datastore.In("reportId", ids...))
		return err
	}
	return nil
}

func toReportRecord(d reportDoc) maintenance.ReportRecord {
	var asOf *time.Time
	if d.AsOf != nil {
		t := d.AsOf.UTC()
		asOf = &t
	}
	return maintenance.ReportRecord{
		ReportID:       d.ReportID,
		Mode:           d.Mode,
		Source:         d.Source,
		Target:         d.Target,
		ActorAccountID: d.ActorAccountID,
		Failure:        d.Failure,
		DurationMs:     d.DurationMs,
		Inspections:    d.Inspections,
		AsOf:           asOf,
		Retention:      d.Retention,
		Repairs:        d.Repairs,
		CreatedAt:      d.CreatedAt.UTC(),
	}
}
