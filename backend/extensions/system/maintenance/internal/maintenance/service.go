package maintenance

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
)

type reportStore interface {
	ListCheckpoints(ctx context.Context) ([]port.CheckpointSummary, error)
	SaveReport(ctx context.Context, rec port.ReportRecord) error
	ListReports(ctx context.Context, filter port.ReportListFilter) ([]port.ReportRecord, int64, error)
	GetReport(ctx context.Context, reportID string) (port.ReportRecord, error)
	PruneReports(ctx context.Context, retentionDays, maxReports int) error
}

// Service implements contracts/infra/maintenance.Service for long-running HTTP hosts
// while sharing the exact same inspection, repair, retention, and report persistence logic as the CLI.
type Service struct {
	runner      RepairRunner
	reportsRepo reportStore
	inspections []port.Inspection
	repairs     []port.Repair
	retentions  []port.Retention
}

func NewService(runner RepairRunner, inspections *Inspections, repairs *Repairs, reports *Reports) (*Service, error) {
	if inspections == nil || repairs == nil || reports == nil {
		return nil, errors.New("missing maintenance dependency")
	}
	var rs reportStore
	if runner != nil {
		rs, _ = runner.(reportStore)
	}
	return &Service{
		runner:      runner,
		reportsRepo: rs,
		inspections: inspections.seal(),
		repairs:     repairs.seal(),
		retentions:  reports.seal(),
	}, nil
}

func (s *Service) ListTargets(ctx context.Context) (port.TargetsCatalog, error) {
	cat := port.TargetsCatalog{
		Inspections: make([]port.TargetDescriptor, 0, len(s.inspections)),
		Repairs:     make([]port.TargetDescriptor, 0, len(s.repairs)),
		Retentions:  make([]port.TargetDescriptor, 0, len(s.retentions)),
		Checkpoints: []port.CheckpointSummary{},
	}
	for _, item := range s.inspections {
		cat.Inspections = append(cat.Inspections, port.TargetDescriptor{ID: item.ID, Version: item.Version})
	}
	for _, item := range s.repairs {
		cat.Repairs = append(cat.Repairs, port.TargetDescriptor{ID: item.ID, Version: item.Version})
	}
	for _, item := range s.retentions {
		cat.Retentions = append(cat.Retentions, port.TargetDescriptor{ID: item.ID, Version: item.Version, Explicit: item.Explicit})
	}
	if s.reportsRepo != nil {
		cps, err := s.reportsRepo.ListCheckpoints(ctx)
		if err != nil {
			return port.TargetsCatalog{}, err
		}
		cat.Checkpoints = cps
	}
	return cat, nil
}

func (s *Service) Run(ctx context.Context, opts port.RunOptions) (port.ReportRecord, error) {
	mode := strings.TrimSpace(opts.Mode)
	switch mode {
	case "inspect", "plan", "apply", "verify", "retention":
	default:
		return port.ReportRecord{}, port.ErrInvalidMode
	}
	source := strings.TrimSpace(opts.Source)
	if source == "" {
		source = "console"
	}
	reportID, err := entropy.UUIDv7(nil)
	if err != nil {
		return port.ReportRecord{}, err
	}
	started := time.Now().UTC()
	rec := port.ReportRecord{
		ReportID:       reportID,
		Mode:           mode,
		Source:         source,
		ActorAccountID: strings.TrimSpace(opts.ActorAccountID),
		CreatedAt:      started,
	}

	var runErr error
	switch mode {
	case "inspect":
		found, err := inspect(ctx, s.inspections)
		runErr = err
		items := make([]port.InspectionItem, 0, len(found))
		for _, f := range found {
			items = append(items, port.InspectionItem{
				ID:    f.ID,
				Class: f.Class,
				Field: f.Field,
				Type:  f.Type,
				Count: f.Count,
			})
		}
		rec.Inspections = items
	case "retention":
		selected := slices.Clone(s.retentions)
		target := strings.TrimSpace(opts.Report)
		rec.Target = target
		if target != "" {
			selected = slices.DeleteFunc(selected, func(r port.Retention) bool { return r.ID != target })
			if len(selected) == 0 {
				return port.ReportRecord{}, port.ErrTargetNotFound
			}
		} else {
			selected = slices.DeleteFunc(selected, func(r port.Retention) bool { return r.Explicit })
		}
		for _, r := range selected {
			if r.Validate != nil {
				if err := r.Validate(); err != nil {
					return port.ReportRecord{}, err
				}
			}
		}
		asOf := time.Now().UTC()
		rec.AsOf = &asOf
		counts, err := retention(ctx, selected, asOf)
		runErr = err
		if err == nil {
			items := make([]port.RetentionItem, 0, len(counts))
			for _, c := range counts {
				items = append(items, port.RetentionItem{
					Owner: c.Owner,
					View:  c.View,
					Class: c.Class,
					Count: c.Count,
				})
			}
			rec.Retention = items
		}
	default:
		if s.runner == nil {
			return port.ReportRecord{}, errors.New("missing maintenance repair runner")
		}
		selected := slices.Clone(s.repairs)
		target := strings.TrimSpace(opts.Repair)
		rec.Target = target
		if target != "" {
			selected = slices.DeleteFunc(selected, func(r port.Repair) bool { return r.ID != target })
			if len(selected) == 0 {
				return port.ReportRecord{}, port.ErrTargetNotFound
			}
		}
		results, err := s.runner.RunRepairs(ctx, mode, selected)
		runErr = err
		rec.Repairs = results
	}

	rec.DurationMs = max(time.Since(started).Milliseconds(), 0)
	if runErr != nil {
		rec.Failure = classifyFailure(runErr)
	}
	if s.reportsRepo != nil {
		saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = s.reportsRepo.SaveReport(saveCtx, rec)
		cancel()
	}
	return rec, runErr
}

func (s *Service) ListReports(ctx context.Context, filter port.ReportListFilter) ([]port.ReportRecord, int64, error) {
	if s.reportsRepo == nil {
		return []port.ReportRecord{}, 0, nil
	}
	return s.reportsRepo.ListReports(ctx, filter)
}

func (s *Service) GetReport(ctx context.Context, reportID string) (port.ReportRecord, error) {
	if s.reportsRepo == nil {
		return port.ReportRecord{}, port.ErrReportNotFound
	}
	return s.reportsRepo.GetReport(ctx, reportID)
}

func (s *Service) PruneReports(ctx context.Context, retentionDays, maxReports int) error {
	if s.reportsRepo == nil {
		return nil
	}
	return s.reportsRepo.PruneReports(ctx, retentionDays, maxReports)
}

func classifyFailure(err error) string {
	switch {
	case errors.Is(err, port.ErrBusy):
		return "lease_busy"
	case errors.Is(err, port.ErrLost):
		return "lease_lost"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	default:
		return "database_or_definition"
	}
}
