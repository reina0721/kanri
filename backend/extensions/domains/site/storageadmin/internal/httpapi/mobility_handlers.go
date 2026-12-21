package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/storageadmin/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/site/storageadmin/internal/mobility"
)

func (h *Handler) GetStoreTelemetry() http.HandlerFunc {
	return h.deps.Guard.RequirePermission(PermStorageRead, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		storeID := strings.TrimSpace(r.PathValue("storeId"))
		if !storage.ValidStoreID(storeID) {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "storageadmin.invalid_store_id", nil)
			return
		}
		coord, ok := h.deps.Manager.(storage.MobilityCoordinator)
		if !ok {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		tel, err := coord.InspectStoreTelemetry(r.Context(), storeID)
		if err != nil {
			status, code := classifyStoreError(err)
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), status, code, nil)
			return
		}
		if tel.Kind == storage.KindBlob && h.deps.Inventory != nil {
			if comp, scannedAt, found, sErr := h.deps.Inventory.GetStoreInventorySnapshot(r.Context(), storeID); sErr == nil && found {
				c := comp
				tel.Composition = &c
				if scannedAt > 0 {
					tel.LastScannedAt = time.UnixMilli(scannedAt).UTC().Format(time.RFC3339)
				}
				logicalUsed := comp.CASBytes + comp.StagingBytes + comp.AvatarBytes + comp.PreviewBytes + comp.OrphanBytes
				if tel.UsedBytes <= 0 && logicalUsed > 0 {
					tel.UsedBytes = logicalUsed
					if tel.BudgetBytes > 0 {
						tel.UtilizationPct = min((float64(logicalUsed)*100.0)/float64(tel.BudgetBytes), 100.0)
					}
				}
			}
		}
		h.deps.Responder.OK(w, r, tel)
	})
}

func (h *Handler) TriggerInventoryScan() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		storeID := strings.TrimSpace(r.PathValue("storeId"))
		if !storage.ValidStoreID(storeID) {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "storageadmin.invalid_store_id", nil)
			return
		}
		ev := audit.Event{
			Action:  audit.Define("storage.inventory.scan"),
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("storage_store", storeID),
			Outcome: audit.Denied,
		}
		defer func() { audit.Emit(r.Context(), h.deps.Audit, ev) }()

		coord, ok := h.deps.Manager.(storage.MobilityCoordinator)
		if !ok || h.deps.Inventory == nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		doc := coord.TopologyDocumentCopy()
		spec, exists := doc.Stores[storeID]
		if !exists {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusNotFound, "storageadmin.store_not_found", nil)
			return
		}
		if spec.Kind != storage.KindBlob {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "storageadmin.invalid_job", nil)
			return
		}

		// Queue asynchronously onto QueueHeavy by default; allow ?sync=true for immediate single-node scan.
		if r.URL.Query().Get("sync") != "true" && h.deps.Enqueuer != nil {
			payload, _ := json.Marshal(map[string]any{"storeId": storeID})
			jobID, err := h.deps.Enqueuer.Enqueue(r.Context(), jobs.Request{
				Queue:   jobs.QueueHeavy,
				Kind:    "blobs.inventory-scan",
				Payload: payload,
			})
			if err != nil {
				ev.Outcome = audit.WriteFailure(err)
				transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusInternalServerError, "storageadmin.apply_failed", nil)
				return
			}
			ev.Outcome = audit.Succeeded
			h.deps.Responder.OK(w, r, map[string]any{"queued": true, "jobId": jobID, "storeId": storeID})
			return
		}

		opened, release, err := coord.OpenStoreTransient(r.Context(), storeID)
		if err != nil || opened.Blob == nil {
			ev.Outcome = audit.WriteFailure(err)
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		defer release()
		comp, err := h.deps.Inventory.ScanStoreInventory(r.Context(), storeID, opened.Blob, clock.Now(h.deps.Clock).UTC().UnixMilli())
		if err != nil {
			ev.Outcome = audit.WriteFailure(err)
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusInternalServerError, "storageadmin.apply_failed", nil)
			return
		}
		ev.Outcome = audit.Succeeded
		h.deps.Responder.OK(w, r, map[string]any{"queued": false, "storeId": storeID, "composition": comp})
	})
}

func (h *Handler) CleanupStoreOrphans() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		storeID := strings.TrimSpace(r.PathValue("storeId"))
		if !storage.ValidStoreID(storeID) {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "storageadmin.invalid_store_id", nil)
			return
		}
		ev := audit.Event{
			Action:  audit.Define("storage.orphans.cleanup"),
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("storage_store", storeID),
			Outcome: audit.Denied,
		}
		defer func() { audit.Emit(r.Context(), h.deps.Audit, ev) }()

		coord, ok := h.deps.Manager.(storage.MobilityCoordinator)
		if !ok || h.deps.Inventory == nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		opened, release, err := coord.OpenStoreTransient(r.Context(), storeID)
		if err != nil || opened.Blob == nil {
			status, code := classifyStoreError(err)
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), status, code, nil)
			return
		}
		defer release()
		graceHours := coord.CurrentRuntimeSettings(r.Context()).Telemetry.OrphanGraceHours
		if graceHours <= 0 {
			graceHours = 24
		}
		res, err := h.deps.Inventory.CleanupStoreOrphans(r.Context(), storeID, opened.Blob, time.Duration(graceHours)*time.Hour, clock.Now(h.deps.Clock).UTC().UnixMilli())
		if err != nil {
			ev.Outcome = audit.WriteFailure(err)
			status := http.StatusInternalServerError
			code := "storageadmin.apply_failed"
			if strings.Contains(err.Error(), "mobility lease") {
				status = http.StatusConflict
				code = "storageadmin.store_leased"
			}
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), status, code, nil)
			return
		}
		ev.Outcome = audit.Succeeded
		h.deps.Responder.OK(w, r, map[string]any{
			"storeId":           storeID,
			"deletedObjects":    res.DeletedObjects,
			"reclaimedBytes":    res.ReclaimedBytes,
			"abortedMultiparts": res.AbortedMultiparts,
		})
	})
}

func (h *Handler) ListBlobGroups() http.HandlerFunc {
	return h.deps.Guard.RequirePermission(PermStorageRead, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		snap, err := h.deps.Manager.Snapshot(r.Context())
		if err != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		groups := snap.BlobGroups
		if groups == nil {
			groups = map[string]storage.BlobGroupSpec{}
		}
		h.deps.Responder.OK(w, r, map[string]any{"items": groups})
	})
}

func (h *Handler) UpsertBlobGroup() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		groupID := strings.TrimSpace(r.PathValue("groupId"))
		if !storage.ValidStoreID(groupID) {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "storageadmin.invalid_store_id", nil)
			return
		}
		var spec storage.BlobGroupSpec
		if !h.deps.Responder.Decode(w, r, &spec) {
			return
		}
		ev := audit.Event{
			Action:  audit.Define("storage.blob_group.upsert"),
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("storage_blob_group", groupID),
			Outcome: audit.Denied,
		}
		defer func() { audit.Emit(r.Context(), h.deps.Audit, ev) }()

		bgm, ok := h.deps.Manager.(storage.BlobGroupManager)
		if !ok {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		snap, err := bgm.UpsertBlobGroup(r.Context(), groupID, spec)
		if err != nil {
			ev.Outcome = audit.WriteFailure(err)
			status, code := classifyStoreError(err)
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), status, code, nil)
			return
		}
		ev.Outcome = audit.Succeeded
		h.deps.Responder.OK(w, r, snap)
	})
}

func (h *Handler) DeleteBlobGroup() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		groupID := strings.TrimSpace(r.PathValue("groupId"))
		if !storage.ValidStoreID(groupID) {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "storageadmin.invalid_store_id", nil)
			return
		}
		ev := audit.Event{
			Action:  audit.Define("storage.blob_group.delete"),
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("storage_blob_group", groupID),
			Outcome: audit.Denied,
		}
		defer func() { audit.Emit(r.Context(), h.deps.Audit, ev) }()

		bgm, ok := h.deps.Manager.(storage.BlobGroupManager)
		if !ok {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		snap, err := bgm.DeleteBlobGroup(r.Context(), groupID)
		if err != nil {
			ev.Outcome = audit.WriteFailure(err)
			status, code := classifyStoreError(err)
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), status, code, nil)
			return
		}
		ev.Outcome = audit.Succeeded
		h.deps.Responder.OK(w, r, snap)
	})
}

func (h *Handler) ListDatastoreGroups() http.HandlerFunc {
	return h.deps.Guard.RequirePermission(PermStorageRead, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		snap, err := h.deps.Manager.Snapshot(r.Context())
		if err != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		groups := snap.DatastoreGroups
		if groups == nil {
			groups = map[string]storage.DatastoreGroupSpec{}
		}
		h.deps.Responder.OK(w, r, map[string]any{"items": groups})
	})
}

func (h *Handler) UpsertDatastoreGroup() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		groupID := strings.TrimSpace(r.PathValue("groupId"))
		if !storage.ValidStoreID(groupID) {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "storageadmin.invalid_store_id", nil)
			return
		}
		var spec storage.DatastoreGroupSpec
		if !h.deps.Responder.Decode(w, r, &spec) {
			return
		}
		ev := audit.Event{
			Action:  audit.Define("storage.datastore_group.upsert"),
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("storage_datastore_group", groupID),
			Outcome: audit.Denied,
		}
		defer func() { audit.Emit(r.Context(), h.deps.Audit, ev) }()

		dgm, ok := h.deps.Manager.(storage.DatastoreGroupManager)
		if !ok {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		snap, err := dgm.UpsertDatastoreGroup(r.Context(), groupID, spec)
		if err != nil {
			ev.Outcome = audit.WriteFailure(err)
			status, code := classifyStoreError(err)
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), status, code, nil)
			return
		}
		ev.Outcome = audit.Succeeded
		h.deps.Responder.OK(w, r, snap)
	})
}

func (h *Handler) DeleteDatastoreGroup() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		groupID := strings.TrimSpace(r.PathValue("groupId"))
		if !storage.ValidStoreID(groupID) {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "storageadmin.invalid_store_id", nil)
			return
		}
		ev := audit.Event{
			Action:  audit.Define("storage.datastore_group.delete"),
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("storage_datastore_group", groupID),
			Outcome: audit.Denied,
		}
		defer func() { audit.Emit(r.Context(), h.deps.Audit, ev) }()

		dgm, ok := h.deps.Manager.(storage.DatastoreGroupManager)
		if !ok {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		snap, err := dgm.DeleteDatastoreGroup(r.Context(), groupID)
		if err != nil {
			ev.Outcome = audit.WriteFailure(err)
			status, code := classifyStoreError(err)
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), status, code, nil)
			return
		}
		ev.Outcome = audit.Succeeded
		h.deps.Responder.OK(w, r, snap)
	})
}

func (h *Handler) PromoteDatastoreStandby() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		groupID := strings.TrimSpace(r.PathValue("groupId"))
		if !storage.ValidStoreID(groupID) {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "storageadmin.invalid_store_id", nil)
			return
		}
		ev := audit.Event{
			Action:  audit.Define("storage.datastore_group.promote_standby"),
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("storage_datastore_group", groupID),
			Outcome: audit.Denied,
		}
		defer func() { audit.Emit(r.Context(), h.deps.Audit, ev) }()

		dgm, ok := h.deps.Manager.(storage.DatastoreGroupManager)
		if !ok {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		snap, err := dgm.PromoteDatastoreStandby(r.Context(), groupID)
		if err != nil {
			ev.Outcome = audit.WriteFailure(err)
			status, code := classifyStoreError(err)
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), status, code, nil)
			return
		}
		ev.Outcome = audit.Succeeded
		h.deps.Responder.OK(w, r, snap)
	})
}

var (
	auditMobilityCreate   = audit.Define("storage.mobility.create")
	auditMobilityPause    = audit.Define("storage.mobility.pause")
	auditMobilityResume   = audit.Define("storage.mobility.resume")
	auditMobilityCancel   = audit.Define("storage.mobility.cancel")
	auditMobilityCutover  = audit.Define("storage.mobility.cutover")
	auditMobilityRollback = audit.Define("storage.mobility.rollback")
)

type mobilityJobOptionsDTO struct {
	Owners               []string     `json:"owners,omitempty"`
	BindRole             storage.Role `json:"bindRole,omitempty"`
	GroupID              string       `json:"groupId,omitempty"`
	RedactPII            bool         `json:"redactPii,omitempty"`
	DeleteSourceAfter    bool         `json:"deleteSourceAfter,omitempty"`
	AllowSplitTxPartners bool         `json:"allowSplitTxPartners,omitempty"`
	MaxMBps              int          `json:"maxMBps,omitempty"`
	MaxIOPS              int          `json:"maxIOPS,omitempty"`
	Concurrency          int          `json:"concurrency,omitempty"`
	ColdThresholdDays    int          `json:"coldThresholdDays,omitempty"`
	AutoCutover          bool         `json:"autoCutover,omitempty"`
	OverwriteTarget      bool         `json:"overwriteTarget,omitempty"`
}

type createMobilityJobRequest struct {
	Kind          mobility.JobKind      `json:"kind"`
	SourceStoreID string                `json:"sourceStoreId"`
	TargetStoreID string                `json:"targetStoreId,omitempty"`
	Options       mobilityJobOptionsDTO `json:"options,omitempty"`
}

func (r createMobilityJobRequest) toInput() mobility.CreateJobInput {
	return mobility.CreateJobInput{
		Kind:          r.Kind,
		SourceStoreID: r.SourceStoreID,
		TargetStoreID: r.TargetStoreID,
		Options:       mobility.JobOptions(r.Options),
	}
}

type mobilityProgressDTO struct {
	TotalItems     int64             `json:"totalItems"`
	ProcessedItems int64             `json:"processedItems"`
	SkippedItems   int64             `json:"skippedItems"`
	FailedItems    int64             `json:"failedItems"`
	TotalBytes     int64             `json:"totalBytes"`
	ProcessedBytes int64             `json:"processedBytes"`
	VerifiedItems  int64             `json:"verifiedItems"`
	HealedItems    int64             `json:"healedItems,omitempty"`
	CurrentPhase   string            `json:"currentPhase,omitempty"`
	CurrentItem    string            `json:"currentItem,omitempty"`
	LastCursor     string            `json:"lastCursor,omitempty"`
	SourceHashes   map[string]string `json:"sourceHashes,omitempty"`
	TargetHashes   map[string]string `json:"targetHashes,omitempty"`
	CorruptKeys    []string          `json:"corruptKeys,omitempty"`
	BackoffEvents  int64             `json:"backoffEvents,omitempty"`
}

type mobilityJobDTO struct {
	JobID            string                           `json:"jobId"`
	Kind             mobility.JobKind                 `json:"kind"`
	Status           mobility.JobStatus               `json:"status"`
	SourceStoreID    string                           `json:"sourceStoreId"`
	TargetStoreID    string                           `json:"targetStoreId,omitempty"`
	Options          mobilityJobOptionsDTO            `json:"options"`
	Progress         mobilityProgressDTO              `json:"progress"`
	ActorAccountID   string                           `json:"actorAccountId,omitempty"`
	ErrorMessage     string                           `json:"errorMessage,omitempty"`
	RollbackRoles    *storage.RoleBindings            `json:"rollbackRoles,omitempty"`
	RollbackBindings map[string]storage.DomainBinding `json:"rollbackBindings,omitempty"`
	CanPause         bool                             `json:"canPause"`
	CanResume        bool                             `json:"canResume"`
	CanCancel        bool                             `json:"canCancel"`
	CanCutover       bool                             `json:"canCutover"`
	CanRollback      bool                             `json:"canRollback"`
	CreatedAt        int64                            `json:"createdAt"`
	StartedAt        *int64                           `json:"startedAt,omitempty"`
	UpdatedAt        int64                            `json:"updatedAt"`
	CompletedAt      *int64                           `json:"completedAt,omitempty"`
}

func toMobilityJobDTO(r mobility.JobRecord) mobilityJobDTO {
	caps := r.Capabilities()
	return mobilityJobDTO{
		JobID:            r.JobID,
		Kind:             r.Kind,
		Status:           r.Status,
		SourceStoreID:    r.SourceStoreID,
		TargetStoreID:    r.TargetStoreID,
		Options:          mobilityJobOptionsDTO(r.Options),
		Progress:         mobilityProgressDTO(r.Progress),
		ActorAccountID:   r.ActorAccountID,
		ErrorMessage:     r.ErrorMessage,
		RollbackRoles:    r.RollbackRoles,
		RollbackBindings: r.RollbackBindings,
		CanPause:         caps.CanPause,
		CanResume:        caps.CanResume,
		CanCancel:        caps.CanCancel,
		CanCutover:       caps.CanCutover,
		CanRollback:      caps.CanRollback,
		CreatedAt:        r.CreatedAt,
		StartedAt:        r.StartedAt,
		UpdatedAt:        r.UpdatedAt,
		CompletedAt:      r.CompletedAt,
	}
}

type mobilityPreviewDTO struct {
	Allowed           bool                       `json:"allowed"`
	BlockedReasons    []string                   `json:"blockedReasons,omitempty"`
	Warnings          []string                   `json:"warnings,omitempty"`
	TxPartnerWarnings []string                   `json:"txPartnerWarnings,omitempty"`
	Collections       []string                   `json:"collections,omitempty"`
	EstimatedItems    int64                      `json:"estimatedItems"`
	EstimatedBytes    int64                      `json:"estimatedBytes"`
	RecommendedMode   string                     `json:"recommendedMode,omitempty"`
	TargetHasData     bool                       `json:"targetHasData,omitempty"`
	TargetDocCount    int64                      `json:"targetDocCount,omitempty"`
	TargetCollections []datastore.CollectionStat `json:"targetCollections,omitempty"`
}

func (h *Handler) PreviewMobility() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		if h.deps.Mobility == nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		var in createMobilityJobRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		res, err := h.deps.Mobility.Preview(r.Context(), in.toInput())
		if err != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusInternalServerError, "storageadmin.apply_failed", nil)
			return
		}
		h.deps.Responder.OK(w, r, mobilityPreviewDTO(res))
	})
}

func (h *Handler) CreateMobilityJob() http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		if h.deps.Mobility == nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		var in createMobilityJobRequest
		if !h.deps.Responder.Decode(w, r, &in) {
			return
		}
		ev := audit.Event{
			Action:  auditMobilityCreate,
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("storage_mobility", string(in.Kind)),
			Outcome: audit.Denied,
		}
		defer func() { audit.Emit(r.Context(), h.deps.Audit, ev) }()

		rec, err := h.deps.Mobility.CreateJob(r.Context(), in.toInput(), p.AccountID)
		if err != nil {
			ev.Outcome = audit.WriteFailure(err)
			status, code := classifyMobilityError(err)
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), status, code, nil)
			return
		}
		ev.Outcome = audit.Succeeded
		ev.Object = audit.Ref("storage_mobility_job", rec.JobID)
		h.deps.Responder.Created(w, r, toMobilityJobDTO(rec))
	})
}

func (h *Handler) ListMobilityJobs() http.HandlerFunc {
	return h.deps.Guard.RequirePermission(PermStorageRead, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		if h.deps.Mobility == nil {
			h.deps.Responder.OK(w, r, map[string]any{"items": []mobilityJobDTO{}, "total": 0})
			return
		}
		pg, errs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, nil, "", "")
		if len(errs) > 0 {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "storageadmin.invalid_job", nil, errs...)
			return
		}
		status := strings.TrimSpace(r.URL.Query().Get("status"))
		kind := strings.TrimSpace(r.URL.Query().Get("kind"))
		items, total, err := h.deps.Mobility.ListJobs(r.Context(), status, kind, pg.Page, pg.PageSize)
		if err != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		dtos := make([]mobilityJobDTO, 0, len(items))
		for _, it := range items {
			dtos = append(dtos, toMobilityJobDTO(it))
		}
		h.deps.Responder.OK(w, r, map[string]any{
			"items":    dtos,
			"total":    total,
			"page":     pg.Page,
			"pageSize": pg.PageSize,
		})
	})
}

func (h *Handler) GetMobilityJob() http.HandlerFunc {
	return h.deps.Guard.RequirePermission(PermStorageRead, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		if h.deps.Mobility == nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		jobID := strings.TrimSpace(r.PathValue("jobId"))
		rec, found, err := h.deps.Mobility.GetJob(r.Context(), jobID)
		if err != nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		if !found {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusNotFound, "storageadmin.job_not_found", nil)
			return
		}
		h.deps.Responder.OK(w, r, toMobilityJobDTO(rec))
	})
}

func (h *Handler) mobilityJobAction(action audit.Action, fn func(r *http.Request, jobID string) (mobility.JobRecord, error)) http.HandlerFunc {
	return h.deps.Guard.RequireBearerOnly(PermStorageWrite, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		if h.deps.Mobility == nil {
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "storageadmin.unavailable", nil)
			return
		}
		jobID := strings.TrimSpace(r.PathValue("jobId"))
		ev := audit.Event{
			Action:  action,
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("storage_mobility_job", jobID),
			Outcome: audit.Denied,
		}
		defer func() { audit.Emit(r.Context(), h.deps.Audit, ev) }()

		rec, err := fn(r, jobID)
		if err != nil {
			ev.Outcome = audit.WriteFailure(err)
			status, code := classifyMobilityError(err)
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), status, code, nil)
			return
		}
		ev.Outcome = audit.Succeeded
		h.deps.Responder.OK(w, r, toMobilityJobDTO(rec))
	})
}

func (h *Handler) PauseMobilityJob() http.HandlerFunc {
	return h.mobilityJobAction(auditMobilityPause, func(r *http.Request, id string) (mobility.JobRecord, error) {
		return h.deps.Mobility.PauseJob(r.Context(), id)
	})
}

func (h *Handler) ResumeMobilityJob() http.HandlerFunc {
	return h.mobilityJobAction(auditMobilityResume, func(r *http.Request, id string) (mobility.JobRecord, error) {
		return h.deps.Mobility.ResumeJob(r.Context(), id)
	})
}

func (h *Handler) CancelMobilityJob() http.HandlerFunc {
	return h.mobilityJobAction(auditMobilityCancel, func(r *http.Request, id string) (mobility.JobRecord, error) {
		return h.deps.Mobility.CancelJob(r.Context(), id)
	})
}

func (h *Handler) CutoverMobilityJob() http.HandlerFunc {
	return h.mobilityJobAction(auditMobilityCutover, func(r *http.Request, id string) (mobility.JobRecord, error) {
		return h.deps.Mobility.CutoverJob(r.Context(), id)
	})
}

func (h *Handler) RollbackMobilityJob() http.HandlerFunc {
	return h.mobilityJobAction(auditMobilityRollback, func(r *http.Request, id string) (mobility.JobRecord, error) {
		return h.deps.Mobility.RollbackJob(r.Context(), id)
	})
}

func classifyMobilityError(err error) (int, string) {
	switch {
	case errors.Is(err, mobility.ErrJobNotFound):
		return http.StatusNotFound, "storageadmin.job_not_found"
	case errors.Is(err, mobility.ErrInvalidJob), errors.Is(err, mobility.ErrTxPartnerSplit):
		return http.StatusUnprocessableEntity, "storageadmin.invalid_job"
	case errors.Is(err, mobility.ErrInvalidTransition):
		return http.StatusConflict, "storageadmin.invalid_transition"
	case errors.Is(err, mobility.ErrTargetNotEmpty):
		return http.StatusConflict, "storageadmin.target_not_empty"
	case errors.Is(err, mobility.ErrConcurrencyLimit):
		return http.StatusTooManyRequests, "storageadmin.concurrency_limit"
	default:
		return classifyStoreError(err)
	}
}
