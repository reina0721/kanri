package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"

	"github.com/reina0721/kanri/backend/kernel/host"
)

type Settings struct {
	Mode, Repair, Report string
}

func Load(ctx context.Context, s config.Section) (Settings, error) {
	const modeKey = "MAINTENANCE_MODE"
	mode, set := s.Lookup(modeKey)
	if !set {
		mode = "inspect"
	}
	switch mode {
	case "inspect", "plan", "apply", "verify", "retention":
	default:
		return Settings{}, &config.FieldError{Field: modeKey}
	}
	repair, _ := s.Lookup("MAINTENANCE_REPAIR")
	if repair != "" && (mode == "inspect" || mode == "retention") {
		return Settings{}, &config.FieldError{Field: "MAINTENANCE_REPAIR"}
	}
	selection, _ := s.Lookup("MAINTENANCE_REPORT")
	if selection != "" && mode != "retention" {
		return Settings{}, &config.FieldError{Field: "MAINTENANCE_REPORT"}
	}
	return Settings{Mode: mode, Repair: repair, Report: selection}, ctx.Err()
}

type RepairRunner interface {
	RunRepairs(context.Context, string, []port.Repair) ([]port.RepairResult, error)
}

type report struct {
	Failure     string               `json:"failure,omitempty"`
	Mode        string               `json:"mode"`
	Inspections *[]finding           `json:"inspections,omitempty"`
	AsOf        *time.Time           `json:"asOf,omitempty"`
	Retention   *[]count             `json:"retention,omitempty"`
	Repairs     *[]port.RepairResult `json:"repairs,omitempty"`
}

func Job(cfg Settings, runner RepairRunner, inspections *Inspections, repairs *Repairs, reports *Reports, out io.Writer) (host.Unit, error) {
	if inspections == nil || repairs == nil || reports == nil || out == nil {
		return host.Unit{}, errors.New("missing maintenance dependency")
	}
	indexList, repairList := inspections.seal(), repairs.seal()
	reportList := reports.seal()
	if cfg.Report != "" {
		reportList = slices.DeleteFunc(reportList, func(r port.Retention) bool { return r.ID != cfg.Report })
		if len(reportList) == 0 {
			return host.Unit{}, &config.FieldError{Field: "MAINTENANCE_REPORT"}
		}
	} else {
		reportList = slices.DeleteFunc(reportList, func(r port.Retention) bool { return r.Explicit })
	}
	if cfg.Mode == "retention" {
		for _, r := range reportList {
			if r.Validate != nil {
				if err := r.Validate(); err != nil {
					return host.Unit{}, err
				}
			}
		}
	}
	if cfg.Repair != "" {
		repairList = slices.DeleteFunc(repairList, func(r port.Repair) bool { return r.ID != cfg.Repair })
		if len(repairList) == 0 {
			return host.Unit{}, &config.FieldError{Field: "MAINTENANCE_REPAIR"}
		}
	}
	if cfg.Mode != "inspect" && cfg.Mode != "retention" && runner == nil {
		return host.Unit{}, errors.New("missing maintenance repair runner")
	}
	if cfg.Mode == "inspect" && len(indexList) == 0 || cfg.Mode == "retention" && len(reportList) == 0 || cfg.Mode != "inspect" && cfg.Mode != "retention" && len(repairList) == 0 {
		return host.Unit{}, errors.New("maintenance release has no selected checks")
	}
	run := func(ctx context.Context, _ host.ResourceScope, _ host.TaskScope) error {
		started := time.Now().UTC()
		r := report{Mode: cfg.Mode}
		var err error
		if cfg.Mode == "inspect" {
			var found []finding
			found, err = inspect(ctx, indexList)
			r.Inspections = &found
		} else if cfg.Mode == "retention" {
			asOf := time.Now()
			var counts []count
			counts, err = retention(ctx, reportList, asOf)
			r.AsOf = &asOf
			if err == nil {
				r.Retention = &counts
			}
		} else {
			var results []port.RepairResult
			results, err = runner.RunRepairs(ctx, cfg.Mode, repairList)
			r.Repairs = &results
		}
		if err != nil {
			r.Failure = classifyFailure(err)
		}
		if rs, ok := runner.(reportStore); ok {
			if reportID, idErr := entropy.UUIDv7(nil); idErr == nil {
				rec := port.ReportRecord{
					ReportID:   reportID,
					Mode:       cfg.Mode,
					Source:     "cli",
					Target:     cfg.Repair + cfg.Report,
					Failure:    r.Failure,
					DurationMs: max(time.Since(started).Milliseconds(), 0),
					AsOf:       r.AsOf,
					CreatedAt:  started,
				}
				if r.Inspections != nil {
					items := make([]port.InspectionItem, 0, len(*r.Inspections))
					for _, f := range *r.Inspections {
						items = append(items, port.InspectionItem{ID: f.ID, Class: f.Class, Field: f.Field, Type: f.Type, Count: f.Count})
					}
					rec.Inspections = items
				}
				if r.Retention != nil {
					items := make([]port.RetentionItem, 0, len(*r.Retention))
					for _, c := range *r.Retention {
						items = append(items, port.RetentionItem{Owner: c.Owner, View: c.View, Class: c.Class, Count: c.Count})
					}
					rec.Retention = items
				}
				if r.Repairs != nil {
					rec.Repairs = *r.Repairs
				}
				saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_ = rs.SaveReport(saveCtx, rec)
				cancel()
			}
		}
		if writeErr := json.NewEncoder(out).Encode(r); writeErr != nil {
			return writeErr
		}
		if err != nil {
			if cfg.Mode == "retention" {
				return errors.New("retention report unavailable")
			}
			return err
		}
		if r.Repairs != nil {
			for _, result := range *r.Repairs {
				if cfg.Mode == "verify" && result.State != "clean" || cfg.Mode == "apply" && (result.State == "pending" || result.State == "invalid") {
					return errors.New("maintenance requires operator review")
				}
			}
		}
		return nil
	}
	return host.Unit{ID: "system.maintenance.run", Start: run}, nil
}
