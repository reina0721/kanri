// Package httpapi implements data maintenance console orchestration and report browsing routes.
package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/maintenanceadmin/internal/locales"
)

const (
	PermMaintenanceRead  = "admin.maintenance.read"
	PermMaintenanceWrite = "admin.maintenance.write"
	PolicyNamespace      = "system.maintenance"
)

var (
	auditInspect   = audit.Define("maintenance.inspect")
	auditPlan      = audit.Define("maintenance.plan")
	auditApply     = audit.Define("maintenance.apply")
	auditVerify    = audit.Define("maintenance.verify")
	auditRetention = audit.Define("maintenance.retention")
)

type Policy struct {
	RepairBatchLimit    int `json:"repairBatchLimit"`
	ReportRetentionDays int `json:"reportRetentionDays"`
	MaxStoredReports    int `json:"maxStoredReports"`
}

func DefaultPolicy() Policy {
	return Policy{
		RepairBatchLimit:    64,
		ReportRetentionDays: 90,
		MaxStoredReports:    500,
	}
}

func LoadPolicy(ctx context.Context, reader runtimecfg.Reader) Policy {
	def := DefaultPolicy()
	if reader == nil {
		return def
	}
	loaded, _, err := runtimecfg.Load(ctx, reader, PolicyNamespace, def)
	if err != nil {
		return def
	}
	if loaded.RepairBatchLimit < 1 || loaded.RepairBatchLimit > maintenance.MaxRepairBatch {
		loaded.RepairBatchLimit = def.RepairBatchLimit
	}
	if loaded.ReportRetentionDays < 7 || loaded.ReportRetentionDays > 3650 {
		loaded.ReportRetentionDays = def.ReportRetentionDays
	}
	if loaded.MaxStoredReports < 50 || loaded.MaxStoredReports > 5000 {
		loaded.MaxStoredReports = def.MaxStoredReports
	}
	return loaded
}

func SchemaSpec() runtimecfg.SchemaSpec {
	def := DefaultPolicy()
	minBatch, maxBatch := 1.0, float64(maintenance.MaxRepairBatch)
	minRet, maxRet := 7.0, 3650.0
	minReports, maxReports := 50.0, 5000.0
	return runtimecfg.SchemaSpec{
		Namespace: PolicyNamespace,
		Owner:     "domains.maintenanceadmin",
		Fields: []runtimecfg.FieldSpec{
			{
				Key:            "repairBatchLimit",
				Type:           runtimecfg.TypeInt,
				Default:        def.RepairBatchLimit,
				Min:            &minBatch,
				Max:            &maxBatch,
				HotReload:      true,
				DescriptionKey: "system.maintenance.repair_batch_limit",
			},
			{
				Key:            "reportRetentionDays",
				Type:           runtimecfg.TypeInt,
				Default:        def.ReportRetentionDays,
				Min:            &minRet,
				Max:            &maxRet,
				HotReload:      true,
				DescriptionKey: "system.maintenance.report_retention_days",
			},
			{
				Key:            "maxStoredReports",
				Type:           runtimecfg.TypeInt,
				Default:        def.MaxStoredReports,
				Min:            &minReports,
				Max:            &maxReports,
				HotReload:      true,
				DescriptionKey: "system.maintenance.max_stored_reports",
			},
		},
	}
}

type Guard interface {
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireBearerOnly(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type Handlers struct {
	Service    maintenance.Service
	Backup     maintenance.BackupService
	Guard      Guard
	Responder  transport.Responder
	Audit      audit.Recorder
	Admission  admission.Policy
	RuntimeCfg runtimecfg.Reader
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{
			ID:             "GET /api/v1/admin/maintenance/targets",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/maintenance/targets",
			OperationOwner: "maintenanceadmin",
			OperationName:  "GET /api/v1/admin/maintenance/targets",
			Permission:     PermMaintenanceRead,
			Handle:         h.Guard.RequirePermission(PermMaintenanceRead, h.listTargets),
		},
		{
			ID:             "GET /api/v1/admin/maintenance/reports",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/maintenance/reports",
			OperationOwner: "maintenanceadmin",
			OperationName:  "GET /api/v1/admin/maintenance/reports",
			Permission:     PermMaintenanceRead,
			Handle:         h.Guard.RequirePermission(PermMaintenanceRead, h.listReports),
		},
		{
			ID:             "GET /api/v1/admin/maintenance/reports/{reportId}",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/maintenance/reports/{reportId}",
			OperationOwner: "maintenanceadmin",
			OperationName:  "GET /api/v1/admin/maintenance/reports/{reportId}",
			Permission:     PermMaintenanceRead,
			Handle:         h.Guard.RequirePermission(PermMaintenanceRead, h.getReport),
		},
		{
			ID:             "POST /api/v1/admin/maintenance/inspect",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/maintenance/inspect",
			OperationOwner: "maintenanceadmin",
			OperationName:  "POST /api/v1/admin/maintenance/inspect",
			Permission:     PermMaintenanceRead,
			Handle:         h.Guard.RequirePermission(PermMaintenanceRead, h.runMode("inspect", auditInspect)),
		},
		{
			ID:             "POST /api/v1/admin/maintenance/plan",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/maintenance/plan",
			OperationOwner: "maintenanceadmin",
			OperationName:  "POST /api/v1/admin/maintenance/plan",
			Permission:     PermMaintenanceRead,
			Handle:         h.Guard.RequirePermission(PermMaintenanceRead, h.runMode("plan", auditPlan)),
		},
		{
			ID:             "POST /api/v1/admin/maintenance/apply",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/maintenance/apply",
			OperationOwner: "maintenanceadmin",
			OperationName:  "POST /api/v1/admin/maintenance/apply",
			Permission:     PermMaintenanceWrite,
			Handle:         h.Guard.RequireBearerOnly(PermMaintenanceWrite, h.runMode("apply", auditApply)),
		},
		{
			ID:             "POST /api/v1/admin/maintenance/verify",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/maintenance/verify",
			OperationOwner: "maintenanceadmin",
			OperationName:  "POST /api/v1/admin/maintenance/verify",
			Permission:     PermMaintenanceRead,
			Handle:         h.Guard.RequirePermission(PermMaintenanceRead, h.runMode("verify", auditVerify)),
		},
		{
			ID:             "POST /api/v1/admin/maintenance/retention",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/maintenance/retention",
			OperationOwner: "maintenanceadmin",
			OperationName:  "POST /api/v1/admin/maintenance/retention",
			Permission:     PermMaintenanceRead,
			Handle:         h.Guard.RequirePermission(PermMaintenanceRead, h.runMode("retention", auditRetention)),
		},
		{
			ID:             "POST /api/v1/admin/maintenance/backup",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/maintenance/backup",
			OperationOwner: "maintenanceadmin",
			OperationName:  "POST /api/v1/admin/maintenance/backup",
			Permission:     PermMaintenanceWrite,
			Streaming:      true,
			Handle:         h.Guard.RequireBearerOnly(PermMaintenanceWrite, h.createBackup),
		},
		{
			ID:             "GET /api/v1/admin/maintenance/backups",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/maintenance/backups",
			OperationOwner: "maintenanceadmin",
			OperationName:  "GET /api/v1/admin/maintenance/backups",
			Permission:     PermMaintenanceRead,
			Handle:         h.Guard.RequirePermission(PermMaintenanceRead, h.listBackups),
		},
		{
			ID:             "POST /api/v1/admin/maintenance/restore/verify",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/maintenance/restore/verify",
			OperationOwner: "maintenanceadmin",
			OperationName:  "POST /api/v1/admin/maintenance/restore/verify",
			Permission:     PermMaintenanceWrite,
			Streaming:      true,
			Handle:         h.Guard.RequireBearerOnly(PermMaintenanceWrite, h.verifyRestore),
		},
	} {
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

type runRequest struct {
	Repair string `json:"repair,omitempty"`
	Report string `json:"report,omitempty"`
}

func (h Handlers) listTargets(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	cat, err := h.Service.ListTargets(r.Context())
	if err != nil {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "maintenanceadmin.unavailable", nil)
		return
	}
	h.Responder.OK(w, r, cat)
}

func (h Handlers) listReports(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	pg, errs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, nil, "", "")
	if len(errs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "maintenanceadmin.invalid_input", nil, errs...)
		return
	}
	mode := strings.TrimSpace(r.URL.Query().Get("mode"))
	if mode != "" {
		switch mode {
		case "inspect", "plan", "apply", "verify", "retention":
		default:
			transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "maintenanceadmin.invalid_input", nil)
			return
		}
	}
	source := strings.TrimSpace(r.URL.Query().Get("source"))
	if source != "" && source != "cli" && source != "console" {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "maintenanceadmin.invalid_input", nil)
		return
	}
	rows, total, err := h.Service.ListReports(r.Context(), maintenance.ReportListFilter{
		Mode:     mode,
		Source:   source,
		Page:     pg.Page,
		PageSize: pg.PageSize,
	})
	if err != nil {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "maintenanceadmin.unavailable", nil)
		return
	}
	h.Responder.OK(w, r, rows, &transport.Meta{
		Page: &transport.PageMeta{
			Page:     pg.Page,
			PageSize: pg.PageSize,
			Total:    total,
			HasMore:  int64(pg.Page*pg.PageSize) < total,
		},
	})
}

func (h Handlers) getReport(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	reportID := strings.TrimSpace(r.PathValue("reportId"))
	if reportID == "" {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "maintenanceadmin.invalid_input", nil)
		return
	}
	rec, err := h.Service.GetReport(r.Context(), reportID)
	if err != nil {
		if errors.Is(err, maintenance.ErrReportNotFound) {
			transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusNotFound, "maintenanceadmin.report_not_found", nil)
			return
		}
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "maintenanceadmin.unavailable", nil)
		return
	}
	h.Responder.OK(w, r, rec)
}

func (h Handlers) runMode(mode string, action audit.Action) func(http.ResponseWriter, *http.Request, access.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Guarded, admission.VerifiedUUID(p.AccountID))
		if !allowed {
			transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "maintenanceadmin.rate_limited", nil)
			return
		}
		defer release()

		var req runRequest
		if r.Body != nil && r.ContentLength != 0 {
			if !h.Responder.Decode(w, r, &req) {
				return
			}
		} else if r.Body != nil {
			_, _ = io.Copy(io.Discard, r.Body)
		}

		policy := LoadPolicy(r.Context(), h.RuntimeCfg)
		target := strings.TrimSpace(req.Repair)
		if mode == "retention" {
			target = strings.TrimSpace(req.Report)
		}
		rec, err := h.Service.Run(r.Context(), maintenance.RunOptions{
			Mode:           mode,
			Repair:         strings.TrimSpace(req.Repair),
			Report:         strings.TrimSpace(req.Report),
			Source:         "console",
			ActorAccountID: p.AccountID,
			BatchLimit:     policy.RepairBatchLimit,
		})

		objKey := mode
		if target != "" {
			objKey = mode + ":" + target
		}
		event := audit.Event{
			Action:  action,
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("maintenance", objKey),
			Outcome: audit.Succeeded,
		}
		if err != nil {
			switch {
			case errors.Is(err, maintenance.ErrTargetNotFound):
				event.Outcome = audit.Denied
				_ = audit.Emit(r.Context(), h.Audit, event)
				transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusNotFound, "maintenanceadmin.target_not_found", nil)
				return
			case errors.Is(err, maintenance.ErrBusy):
				event.Outcome = audit.Denied
				_ = audit.Emit(r.Context(), h.Audit, event)
				transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusConflict, "maintenanceadmin.lease_busy", nil)
				return
			case errors.Is(err, maintenance.ErrInvalidMode):
				event.Outcome = audit.Denied
				_ = audit.Emit(r.Context(), h.Audit, event)
				transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "maintenanceadmin.invalid_input", nil)
				return
			default:
				event.Outcome = audit.WriteFailure(err)
				_ = audit.Emit(r.Context(), h.Audit, event)
				if rec.ReportID != "" {
					// Return structured diagnostic report with failure classification for operator visibility.
					h.Responder.OK(w, r, rec)
					return
				}
				transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "maintenanceadmin.unavailable", nil)
				return
			}
		}

		_ = audit.Emit(r.Context(), h.Audit, event)
		_ = h.Service.PruneReports(r.Context(), policy.ReportRetentionDays, policy.MaxStoredReports)
		h.Responder.OK(w, r, rec)
	}
}
