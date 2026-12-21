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
)

type encryptedBackupCreator interface {
	CreateBackupWithEncryption(ctx context.Context, opts maintenance.CreateBackupOptions, encryptionKeyRef string) (maintenance.BackupRecord, error)
}

var (
	auditBackupCreate  = audit.Define("maintenance.backup.create")
	auditRestoreVerify = audit.Define("maintenance.restore.verify")
)

func LoadBackupPolicy(ctx context.Context, reader runtimecfg.Reader) maintenance.BackupPolicy {
	def := maintenance.DefaultBackupPolicy()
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
	return loaded
}

// RegisterBackupWorker registers the periodic "backup.scheduled" heavy job handler and dynamic
// schedule driven by system.backup.backupIntervalHours (> 0).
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
			policy := LoadBackupPolicy(ctx, reader)
			if policy.BackupIntervalHours <= 0 {
				return nil
			}
			opts := maintenance.CreateBackupOptions{
				TargetBlobStoreID: strings.TrimSpace(policy.TargetBlobStoreID),
				IncludeBlobs:      policy.IncludeBlobs,
				RetentionCount:    policy.RetentionCount,
				ActorAccountID:    "system",
			}
			var (
				rec maintenance.BackupRecord
				err error
			)
			if enc, ok := backup.(encryptedBackupCreator); ok && strings.TrimSpace(policy.EncryptionKeyRef) != "" {
				rec, err = enc.CreateBackupWithEncryption(ctx, opts, policy.EncryptionKeyRef)
			} else {
				rec, err = backup.CreateBackup(ctx, opts)
			}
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

	return schedules.AddSchedule(jobs.ScheduleSpec{
		ID:       ScheduleIDScheduledBackup,
		Queue:    jobs.QueueHeavy,
		Kind:     HandlerIDScheduledBackup,
		Interval: 24 * time.Hour,
		IntervalProvider: func(ctx context.Context) time.Duration {
			policy := LoadBackupPolicy(ctx, reader)
			if policy.BackupIntervalHours <= 0 {
				return 0
			}
			return time.Duration(policy.BackupIntervalHours) * time.Hour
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
	policy := LoadBackupPolicy(r.Context(), h.RuntimeCfg)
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
	var (
		rec maintenance.BackupRecord
		err error
	)
	if enc, ok := h.Backup.(encryptedBackupCreator); ok && strings.TrimSpace(policy.EncryptionKeyRef) != "" {
		rec, err = enc.CreateBackupWithEncryption(r.Context(), opts, policy.EncryptionKeyRef)
	} else {
		rec, err = h.Backup.CreateBackup(r.Context(), opts)
	}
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
