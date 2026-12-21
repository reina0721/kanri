package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/maintenanceadmin/internal/locales"
)

const (
	BackupPolicyNamespace     = "system.backup"
	HandlerIDScheduledBackup  = "backup.scheduled"
	ScheduleIDScheduledBackup = "backup.scheduled-schedule"
	HandlerIDVerifyDrill      = "backup.verify-drill"
	ScheduleIDVerifyDrill     = "backup.verify-drill-schedule"
)

type extendedBackupPolicy struct {
	maintenance.BackupPolicy
	TargetBlobStoreIDs       []string `json:"targetBlobStoreIds"`
	AutoVerifyAfterBackup    bool     `json:"autoVerifyAfterBackup"`
	VerifyDrillIntervalHours int      `json:"verifyDrillIntervalHours"`
	UseWriteFenceOnBackup    bool     `json:"useWriteFenceOnBackup"`
}

type encryptedBackupCreator interface {
	CreateBackupWithEncryption(ctx context.Context, opts maintenance.CreateBackupOptions, encryptionKeyRef string) (maintenance.BackupRecord, error)
}

type multiTargetBackupCreator interface {
	CreateBackupWithOptions(ctx context.Context, opts maintenance.CreateBackupOptions, targetBlobStoreIDs []string, encryptionKeyRef string, autoVerifyAfterBackup, useWriteFenceOnBackup bool) (maintenance.BackupRecord, error)
}

var (
	auditBackupCreate  = audit.Define("maintenance.backup.create")
	auditRestoreVerify = audit.Define("maintenance.restore.verify")
)

func loadExtendedBackupPolicy(ctx context.Context, reader runtimecfg.Reader) extendedBackupPolicy {
	def := extendedBackupPolicy{
		BackupPolicy: maintenance.DefaultBackupPolicy(),
	}
	if reader == nil {
		return def
	}
	loaded, _, err := runtimecfg.Load(ctx, reader, BackupPolicyNamespace, def)
	if err != nil {
		return def
	}
	if loaded.BackupIntervalHours < 0 {
		loaded.BackupIntervalHours = def.BackupIntervalHours
	}
	if loaded.RetentionCount <= 0 {
		loaded.RetentionCount = def.RetentionCount
	}
	if loaded.VerifyDrillIntervalHours < 0 {
		loaded.VerifyDrillIntervalHours = 0
	}
	return loaded
}

func LoadBackupPolicy(ctx context.Context, reader runtimecfg.Reader) maintenance.BackupPolicy {
	return loadExtendedBackupPolicy(ctx, reader).BackupPolicy
}

func runBackupWithPolicy(ctx context.Context, svc maintenance.BackupService, base maintenance.CreateBackupOptions, pol extendedBackupPolicy) (maintenance.BackupRecord, error) {
	if ext, ok := svc.(multiTargetBackupCreator); ok {
		return ext.CreateBackupWithOptions(ctx, base, pol.TargetBlobStoreIDs, pol.EncryptionKeyRef, pol.AutoVerifyAfterBackup, pol.UseWriteFenceOnBackup)
	}
	if enc, ok := svc.(encryptedBackupCreator); ok && strings.TrimSpace(pol.EncryptionKeyRef) != "" {
		return enc.CreateBackupWithEncryption(ctx, base, pol.EncryptionKeyRef)
	}
	return svc.CreateBackup(ctx, base)
}

// RegisterBackupWorker registers the periodic "backup.scheduled" and "backup.verify-drill" heavy job
// handlers and dynamic schedules driven by system.backup runtimecfg.
func RegisterBackupWorker(handlers jobs.HandlerSink, schedules jobs.ScheduleSink, backup maintenance.BackupService, reader runtimecfg.Reader) error {
	if handlers == nil || schedules == nil {
		return errors.New("maintenanceadmin backup worker requires handler and schedule sinks")
	}
	if err := handlers.AddHandler(jobs.HandlerSpec{
		ID:    HandlerIDScheduledBackup,
		Queue: jobs.QueueHeavy,
		Kind:  HandlerIDScheduledBackup,
		Lease: 30 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			if backup == nil {
				return nil
			}
			policy := loadExtendedBackupPolicy(ctx, reader)
			if policy.BackupIntervalHours <= 0 {
				return nil
			}
			opts := maintenance.CreateBackupOptions{
				TargetBlobStoreID: strings.TrimSpace(policy.TargetBlobStoreID),
				IncludeBlobs:      policy.IncludeBlobs,
				RetentionCount:    policy.RetentionCount,
				ActorAccountID:    "system",
			}
			rec, err := runBackupWithPolicy(ctx, backup, opts, policy)
			if err != nil {
				return err
			}
			if job.SetResult != nil {
				_ = job.SetResult(ctx, map[string]any{
					"backupId":   rec.BackupID,
					"status":     rec.Status,
					"totalBytes": rec.TotalBytes,
					"artifacts":  len(rec.Artifacts),
				})
			}
			return nil
		},
	}); err != nil {
		return err
	}

	if err := schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       ScheduleIDScheduledBackup,
		Queue:    jobs.QueueHeavy,
		Kind:     HandlerIDScheduledBackup,
		Interval: 24 * time.Hour,
		IntervalProvider: func(ctx context.Context) time.Duration {
			policy := loadExtendedBackupPolicy(ctx, reader)
			if policy.BackupIntervalHours <= 0 {
				return 0
			}
			return time.Duration(policy.BackupIntervalHours) * time.Hour
		},
	}); err != nil {
		return err
	}

	if err := handlers.AddHandler(jobs.HandlerSpec{
		ID:    HandlerIDVerifyDrill,
		Queue: jobs.QueueHeavy,
		Kind:  HandlerIDVerifyDrill,
		Lease: 30 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			if backup == nil {
				return nil
			}
			policy := loadExtendedBackupPolicy(ctx, reader)
			if policy.VerifyDrillIntervalHours <= 0 {
				return nil
			}
			items, _, err := backup.ListBackups(ctx, 1, 1)
			if err != nil || len(items) == 0 {
				return err
			}
			res, err := backup.VerifyRestore(ctx, items[0].BackupID)
			if err != nil {
				return err
			}
			if job.SetResult != nil {
				_ = job.SetResult(ctx, map[string]any{
					"backupId":           res.BackupID,
					"valid":              res.Valid,
					"verifiedArtifacts":  res.VerifiedArtifacts,
					"missingArtifacts":   len(res.MissingArtifacts),
					"corruptedArtifacts": len(res.CorruptedArtifacts),
				})
			}
			return nil
		},
	}); err != nil {
		return err
	}

	return schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       ScheduleIDVerifyDrill,
		Queue:    jobs.QueueHeavy,
		Kind:     HandlerIDVerifyDrill,
		Interval: 24 * time.Hour,
		IntervalProvider: func(ctx context.Context) time.Duration {
			policy := loadExtendedBackupPolicy(ctx, reader)
			if policy.VerifyDrillIntervalHours <= 0 {
				return 0
			}
			return time.Duration(policy.VerifyDrillIntervalHours) * time.Hour
		},
	})
}

type createBackupRequest struct {
	TargetBlobStoreID string `json:"targetBlobStoreId,omitempty"`
	IncludeBlobs      *bool  `json:"includeBlobs,omitempty"`
}

func (h Handlers) createBackup(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	// Extend write deadline so large multi-store backups never time out at the default 20s request budget.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(10 * time.Minute))
	if h.Backup == nil {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "maintenanceadmin.unavailable", nil)
		return
	}
	var req createBackupRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	policy := loadExtendedBackupPolicy(r.Context(), h.RuntimeCfg)
	targetID := strings.TrimSpace(req.TargetBlobStoreID)
	if targetID == "" {
		targetID = strings.TrimSpace(policy.TargetBlobStoreID)
	}
	includeBlobs := policy.IncludeBlobs
	if req.IncludeBlobs != nil {
		includeBlobs = *req.IncludeBlobs
	}

	ev := audit.Event{
		Action:  auditBackupCreate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("maintenance_backup", "create"),
		Outcome: audit.Denied,
	}
	defer func() { audit.Emit(r.Context(), h.Audit, ev) }()

	opts := maintenance.CreateBackupOptions{
		TargetBlobStoreID: targetID,
		IncludeBlobs:      includeBlobs,
		RetentionCount:    policy.RetentionCount,
		ActorAccountID:    p.AccountID,
	}
	rec, err := runBackupWithPolicy(r.Context(), h.Backup, opts, policy)
	if err != nil {
		ev.Outcome = audit.WriteFailure(err)
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "maintenanceadmin.backup_failed", nil)
		return
	}
	ev.Outcome = audit.Succeeded
	ev.Object = audit.Ref("maintenance_backup", rec.BackupID)
	h.Responder.Created(w, r, rec)
}

func (h Handlers) listBackups(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if h.Backup == nil {
		h.Responder.OK(w, r, map[string]any{"items": []maintenance.BackupRecord{}, "total": 0})
		return
	}
	pg, errs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, nil, "", "")
	if len(errs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "maintenanceadmin.invalid_input", nil, errs...)
		return
	}
	items, total, err := h.Backup.ListBackups(r.Context(), pg.Page, pg.PageSize)
	if err != nil {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "maintenanceadmin.unavailable", nil)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"items":    items,
		"total":    total,
		"page":     pg.Page,
		"pageSize": pg.PageSize,
	})
}

type verifyRestoreRequest struct {
	BackupID string `json:"backupId"`
}

func (h Handlers) verifyRestore(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(10 * time.Minute))
	if h.Backup == nil {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "maintenanceadmin.unavailable", nil)
		return
	}
	var req verifyRestoreRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	backupID := strings.TrimSpace(req.BackupID)
	if backupID == "" {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "maintenanceadmin.invalid_input", nil)
		return
	}
	ev := audit.Event{
		Action:  auditRestoreVerify,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("maintenance_backup", backupID),
		Outcome: audit.Denied,
	}
	defer func() { audit.Emit(r.Context(), h.Audit, ev) }()

	res, err := h.Backup.VerifyRestore(r.Context(), backupID)
	if err != nil {
		ev.Outcome = audit.WriteFailure(err)
		if errors.Is(err, maintenance.ErrBackupNotFound) {
			transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusNotFound, "maintenanceadmin.backup_not_found", nil)
			return
		}
		if errors.Is(err, io.EOF) {
			transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "maintenanceadmin.invalid_input", nil)
			return
		}
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "maintenanceadmin.unavailable", nil)
		return
	}
	ev.Outcome = audit.Succeeded
	h.Responder.OK(w, r, res)
}
