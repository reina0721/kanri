package mobility

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const (
	defaultChangeLogFlushBatchSize = 500
	defaultWriteFenceTimeoutMs     = 5000
)

type EngineDeps struct {
	Handle     datastore.Handle
	Manager    storage.TopologyManager
	Inventory  BlobInventory
	Enqueuer   jobs.Enqueuer
	Clock      clock.Source
	RuntimeCfg runtimecfg.Reader
}

type Engine struct {
	handle       datastore.Handle
	manager      storage.TopologyManager
	coord        storage.MobilityCoordinator
	captureCoord storage.DatastoreCaptureCoordinator
	blobGroups   storage.BlobGroupManager
	inv          BlobInventory
	enqueuer     jobs.Enqueuer
	clk          clock.Source
	runtimeCfg   runtimecfg.Reader

	capMu    sync.Mutex
	captures map[string]storage.DatastoreCaptureSession

	backoffMu  sync.Mutex
	lastTelAt  map[string]time.Time
	lastTelHot map[string]bool
}

func NewEngine(deps EngineDeps) *Engine {
	e := &Engine{
		handle:     deps.Handle,
		manager:    deps.Manager,
		inv:        deps.Inventory,
		enqueuer:   deps.Enqueuer,
		clk:        deps.Clock,
		runtimeCfg: deps.RuntimeCfg,
		captures:   make(map[string]storage.DatastoreCaptureSession),
		lastTelAt:  make(map[string]time.Time),
		lastTelHot: make(map[string]bool),
	}
	if deps.Manager != nil {
		if c, ok := deps.Manager.(storage.MobilityCoordinator); ok {
			e.coord = c
		}
		if cc, ok := deps.Manager.(storage.DatastoreCaptureCoordinator); ok {
			e.captureCoord = cc
		}
		if bg, ok := deps.Manager.(storage.BlobGroupManager); ok {
			e.blobGroups = bg
		}
	}
	return e
}

func (e *Engine) storeCapture(jobID string, sess storage.DatastoreCaptureSession) {
	if sess == nil {
		return
	}
	e.capMu.Lock()
	if prev, ok := e.captures[jobID]; ok && prev != nil && prev != sess {
		prev.Close()
	}
	e.captures[jobID] = sess
	e.capMu.Unlock()
}

func (e *Engine) takeCapture(jobID string) storage.DatastoreCaptureSession {
	e.capMu.Lock()
	sess := e.captures[jobID]
	delete(e.captures, jobID)
	e.capMu.Unlock()
	return sess
}

func (e *Engine) closeCapture(jobID string) {
	if sess := e.takeCapture(jobID); sess != nil {
		sess.Close()
	}
}

func (e *Engine) mobilityExtraSettings(ctx context.Context) (flushBatchSize int, writeFenceTimeout time.Duration) {
	flushBatchSize = defaultChangeLogFlushBatchSize
	fenceMs := defaultWriteFenceTimeoutMs
	if e.runtimeCfg != nil {
		var wire struct {
			ChangeLogFlushBatchSize int `json:"changeLogFlushBatchSize"`
			WriteFenceTimeoutMs     int `json:"writeFenceTimeoutMs"`
		}
		wire.ChangeLogFlushBatchSize = flushBatchSize
		wire.WriteFenceTimeoutMs = fenceMs
		if loaded, _, err := runtimecfg.Load(ctx, e.runtimeCfg, "storage.mobility", wire); err == nil {
			if loaded.ChangeLogFlushBatchSize >= 50 && loaded.ChangeLogFlushBatchSize <= 5000 {
				flushBatchSize = loaded.ChangeLogFlushBatchSize
			}
			if loaded.WriteFenceTimeoutMs >= 500 && loaded.WriteFenceTimeoutMs <= 30000 {
				fenceMs = loaded.WriteFenceTimeoutMs
			}
		}
	}
	return flushBatchSize, time.Duration(fenceMs) * time.Millisecond
}

func (e *Engine) nowMs() int64 {
	return clock.Now(e.clk).UTC().UnixMilli()
}

func (e *Engine) store() (datastore.Store, error) {
	if e == nil || e.handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return e.handle.Store()
}

func (e *Engine) settings(ctx context.Context) storage.RuntimeSettings {
	if e.coord != nil {
		return e.coord.CurrentRuntimeSettings(ctx)
	}
	return storage.DefaultRuntimeSettings()
}

func (e *Engine) effectiveLimits(ctx context.Context, opts JobOptions) (byteLimiter *rate.Limiter, iopsLimiter *rate.Limiter, concurrency int, rttBackoffMs int) {
	cfg := e.settings(ctx).Mobility
	mbps := opts.MaxMBps
	if mbps <= 0 {
		mbps = cfg.DefaultMaxMBps
	}
	if mbps <= 0 {
		mbps = 20
	}
	iops := opts.MaxIOPS
	if iops <= 0 {
		iops = cfg.DefaultMaxIOPS
	}
	if iops <= 0 {
		iops = 200
	}
	conc := opts.Concurrency
	if conc <= 0 {
		conc = cfg.DefaultConcurrency
	}
	if conc <= 0 {
		conc = 4
	}
	bytesPerSec := float64(mbps) * 1024 * 1024
	burstBytes := max(int(bytesPerSec), 4<<20)
	byteLimiter = rate.NewLimiter(rate.Limit(bytesPerSec), burstBytes)
	iopsLimiter = rate.NewLimiter(rate.Limit(iops), max(iops, 10))
	return byteLimiter, iopsLimiter, conc, cfg.SourceDBRTTBackoffMs
}

// Preview dry-runs a mobility operation, validating store kinds, connectivity, TxPartners
// safety boundaries, and estimating object/row counts before launching any background work.
func (e *Engine) Preview(ctx context.Context, in CreateJobInput) (PreviewResult, error) {
	res := PreviewResult{Allowed: true}
	if !in.Kind.Valid() {
		res.Allowed = false
		res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("unsupported mobility job kind %q", in.Kind))
		return res, nil
	}
	if e.coord == nil {
		res.Allowed = false
		res.BlockedReasons = append(res.BlockedReasons, "storage mobility coordinator unavailable")
		return res, nil
	}
	doc := e.coord.TopologyDocumentCopy()
	expectedKind := in.Kind.ExpectedStoreKind()

	srcID := strings.TrimSpace(in.SourceStoreID)
	dstID := strings.TrimSpace(in.TargetStoreID)

	if in.Kind == KindBlobReplicaSync {
		gid := strings.TrimSpace(in.Options.GroupID)
		grp, ok := doc.ResolveBlobGroup(gid)
		if !ok {
			res.Allowed = false
			res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("blob group %q not found", gid))
			return res, nil
		}
		srcID = grp.PrimaryStoreID
		if len(grp.ReplicaStoreIDs) == 0 {
			res.Allowed = false
			res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("blob group %q has no replica stores configured", gid))
			return res, nil
		}
	}

	if in.Kind == KindDatastoreStandbySync && strings.TrimSpace(in.Options.GroupID) != "" {
		gid := strings.TrimSpace(in.Options.GroupID)
		grp, ok := doc.ResolveDatastoreGroup(gid)
		if !ok {
			res.Allowed = false
			res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("datastore group %q not found", gid))
			return res, nil
		}
		if srcID == "" {
			srcID = grp.PrimaryStoreID
		}
		if dstID == "" {
			dstID = grp.StandbyStoreID
		}
		if dstID == "" {
			res.Allowed = false
			res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("datastore group %q has no standby store configured", gid))
			return res, nil
		}
	}

	srcSpec, ok := doc.Stores[srcID]
	if !ok {
		res.Allowed = false
		res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("source store %q not found", srcID))
		return res, nil
	}
	if srcSpec.Kind != expectedKind {
		res.Allowed = false
		res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("source store %q kind %q does not match %q", srcID, srcSpec.Kind, expectedKind))
	}

	needsTarget := in.Kind != KindBlobBitrotScrub && in.Kind != KindBlobReplicaSync
	if needsTarget {
		dstSpec, ok := doc.Stores[dstID]
		if !ok {
			res.Allowed = false
			res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("target store %q not found", dstID))
			return res, nil
		}
		if dstSpec.Kind != expectedKind {
			res.Allowed = false
			res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("target store %q kind %q does not match %q", dstID, dstSpec.Kind, expectedKind))
		}
		if srcID == dstID {
			res.Allowed = false
			res.BlockedReasons = append(res.BlockedReasons, "source and target store must be different")
		}
		if pr := e.manager.ProbeStore(ctx, dstID, dstSpec); !pr.OK {
			res.Allowed = false
			res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("target store %q probe failed: %s", dstID, pr.Message))
		}
	}

	switch expectedKind {
	case storage.KindDatastore:
		descs, cols, txWarns := e.resolveDatastoreScope(doc, srcID, in.Options.Owners)
		res.Collections = cols
		res.TxPartnerWarnings = txWarns
		if len(txWarns) > 0 && !in.Options.AllowSplitTxPartners {
			res.Allowed = false
			res.BlockedReasons = append(res.BlockedReasons, "selected domains split transactional partners; include partners or set allowSplitTxPartners=true")
		}
		if len(cols) == 0 && len(descs) == 0 {
			res.Warnings = append(res.Warnings, "no registered domain collections are currently bound to source store")
		}
		if in.Options.RedactPII && in.Kind == KindDatastoreOnlineMigrate {
			res.Allowed = false
			res.BlockedReasons = append(res.BlockedReasons, "redactPii is only permitted for snapshot clones, never live online migrations")
		}
		if opened, release, err := e.coord.OpenStoreTransient(ctx, srcID); err == nil && opened.Datastore != nil {
			defer release()
			if len(cols) > 0 {
				if stats, sErr := opened.Datastore.CollectionStats(ctx, cols); sErr == nil {
					for _, st := range stats {
						res.EstimatedItems += st.EstimatedCount
					}
				}
			}
			if es, ok := datastore.AsEngineStatser(opened.Datastore); ok {
				if engStats, eErr := es.EngineStats(ctx); eErr == nil && engStats.Supported {
					res.EstimatedBytes = engStats.TotalBytes
				}
			}
		}
		if in.Kind == KindDatastoreSnapshotClone || in.Kind == KindDatastoreOnlineMigrate {
			if len(cols) > 0 {
				if dstOpened, relDst, dErr := e.coord.OpenStoreTransient(ctx, dstID); dErr == nil && dstOpened.Datastore != nil {
					if tStats, tsErr := dstOpened.Datastore.CollectionStats(ctx, cols); tsErr == nil {
						for _, st := range tStats {
							if st.EstimatedCount > 0 {
								res.TargetHasData = true
								res.TargetDocCount += st.EstimatedCount
								res.TargetCollections = append(res.TargetCollections, st)
							}
						}
					}
					relDst()
				}
			}
			if res.TargetHasData && !in.Options.OverwriteTarget {
				res.Warnings = append(res.Warnings, fmt.Sprintf("target datastore %q already contains %d document(s); set overwriteTarget=true to truncate before migrating", dstID, res.TargetDocCount))
			}
		}
		switch in.Kind {
		case KindDatastoreSnapshotClone:
			res.RecommendedMode = "quiesced_snapshot"
		case KindDatastoreStandbySync:
			res.RecommendedMode = "standby_incremental_sync"
		default:
			res.RecommendedMode = "online_change_key"
		}

	case storage.KindBlob:
		if e.inv != nil {
			if snap, _, found, err := e.inv.GetStoreInventorySnapshot(ctx, srcID); err == nil && found {
				res.EstimatedItems = snap.CASCount + snap.AvatarCount + snap.PreviewCount
				res.EstimatedBytes = snap.CASBytes + snap.AvatarBytes + snap.PreviewBytes
			}
		}
		if in.Options.DeleteSourceAfter {
			res.Warnings = append(res.Warnings, "deleteSourceAfter is enabled: source copies will be removed only after target verification passes")
		}
		if in.Kind == KindBlobOnlineMigrate {
			res.RecommendedMode = "read_fallback_cutover"
		} else {
			res.RecommendedMode = "cas_delta_stream"
		}

	case storage.KindCache:
		res.RecommendedMode = "dual_read_drain_baton"
		res.Warnings = append(res.Warnings, fmt.Sprintf("old cache will drain for %ds with dual-read fallback", e.settings(ctx).Mobility.CacheDrainGraceSeconds))

	case storage.KindPubSub:
		res.RecommendedMode = "dual_publish_dedup_bridge"
		res.Warnings = append(res.Warnings, fmt.Sprintf("old broker will stay bridged for %ds with SHA-256 deduplication", e.settings(ctx).Mobility.PubSubBridgeSeconds))
	}

	return res, nil
}

func (e *Engine) resolveDatastoreScope(doc storage.TopologyDocument, sourceStoreID string, requestedOwners []string) ([]storage.DomainDescriptor, []string, []string) {
	allDescs := e.coord.Descriptors()
	boundToSource := make(map[string]storage.DomainDescriptor)
	for _, d := range allDescs {
		if !slices.Contains(d.Needs, storage.KindDatastore) {
			continue
		}
		sid, _, _ := doc.ResolveStoreID(d.OwnerID, d.DefaultRole, storage.KindDatastore)
		if sid == sourceStoreID {
			boundToSource[d.OwnerID] = d
		}
	}

	var selected []storage.DomainDescriptor
	selectedSet := map[string]bool{}
	if len(requestedOwners) == 0 {
		for _, d := range allDescs {
			if _, ok := boundToSource[d.OwnerID]; ok {
				selected = append(selected, d)
				selectedSet[d.OwnerID] = true
			}
		}
	} else {
		for _, owner := range requestedOwners {
			owner = strings.TrimSpace(owner)
			if d, ok := boundToSource[owner]; ok && !selectedSet[owner] {
				selected = append(selected, d)
				selectedSet[owner] = true
			}
		}
	}

	// Enforce TxPartners awareness when slicing a subset of domains off sourceStoreID.
	var txWarns []string
	if len(requestedOwners) > 0 {
		for _, d := range selected {
			for _, partner := range d.TxPartners {
				if _, partnerOnSource := boundToSource[partner]; partnerOnSource && !selectedSet[partner] {
					txWarns = append(txWarns, fmt.Sprintf("%s shares native ACID transactions with %s on %s", d.OwnerID, partner, sourceStoreID))
				}
			}
		}
	}

	colSeen := map[string]bool{}
	var cols []string
	for _, d := range selected {
		for _, c := range d.Collections {
			if c != "" && c != JobsCollection && !colSeen[c] {
				colSeen[c] = true
				cols = append(cols, c)
			}
		}
	}
	return selected, cols, txWarns
}

// CreateJob validates, persists, and enqueues a new background Data Mobility job.
func (e *Engine) CreateJob(ctx context.Context, in CreateJobInput, actorAccountID string) (JobRecord, error) {
	preview, err := e.Preview(ctx, in)
	if err != nil {
		return JobRecord{}, err
	}
	if !preview.Allowed {
		return JobRecord{}, fmt.Errorf("%w: %s", ErrInvalidJob, strings.Join(preview.BlockedReasons, "; "))
	}
	if (in.Kind == KindDatastoreSnapshotClone || in.Kind == KindDatastoreOnlineMigrate) && preview.TargetHasData && !in.Options.OverwriteTarget {
		return JobRecord{}, fmt.Errorf("%w: target store %q already contains %d document(s)", ErrTargetNotEmpty, strings.TrimSpace(in.TargetStoreID), preview.TargetDocCount)
	}
	st, err := e.store()
	if err != nil {
		return JobRecord{}, err
	}
	maxConc := e.settings(ctx).Mobility.MaxConcurrentJobs
	if maxConc <= 0 {
		maxConc = 2
	}
	activeCount, err := st.Collection(JobsCollection).Count(ctx, datastore.In("status",
		string(StatusQueued), string(StatusPlanning), string(StatusCopying),
		string(StatusCatchingUp), string(StatusVerifying), string(StatusCuttingOver), string(StatusDraining),
	))
	if err != nil {
		return JobRecord{}, err
	}
	if activeCount >= int64(maxConc) {
		return JobRecord{}, fmt.Errorf("%w (limit=%d)", ErrConcurrencyLimit, maxConc)
	}

	jobID, err := entropy.UUIDv7(nil)
	if err != nil {
		return JobRecord{}, err
	}
	now := e.nowMs()
	srcID := strings.TrimSpace(in.SourceStoreID)
	dstID := strings.TrimSpace(in.TargetStoreID)
	if in.Kind == KindBlobReplicaSync && srcID == "" && e.coord != nil {
		if grp, ok := e.coord.TopologyDocumentCopy().ResolveBlobGroup(in.Options.GroupID); ok {
			srcID = grp.PrimaryStoreID
		}
	}
	if in.Kind == KindDatastoreStandbySync && e.coord != nil && strings.TrimSpace(in.Options.GroupID) != "" {
		if grp, ok := e.coord.TopologyDocumentCopy().ResolveDatastoreGroup(in.Options.GroupID); ok {
			if srcID == "" {
				srcID = grp.PrimaryStoreID
			}
			if dstID == "" {
				dstID = grp.StandbyStoreID
			}
		}
	}
	rec := JobRecord{
		JobID:          jobID,
		Kind:           in.Kind,
		Status:         StatusQueued,
		SourceStoreID:  srcID,
		TargetStoreID:  dstID,
		Options:        in.Options,
		Progress:       JobProgress{TotalItems: preview.EstimatedItems, TotalBytes: preview.EstimatedBytes, CurrentPhase: "queued"},
		ActorAccountID: strings.TrimSpace(actorAccountID),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := st.Collection(JobsCollection).Insert(ctx, rec.asDoc()); err != nil {
		return JobRecord{}, err
	}
	if e.enqueuer != nil {
		payload, _ := json.Marshal(map[string]any{"jobId": jobID})
		if _, err := e.enqueuer.Enqueue(ctx, jobs.Request{
			Queue:   jobs.QueueHeavy,
			Kind:    HandlerIDMobilityRun,
			Payload: payload,
		}); err != nil {
			// Persist failure status if enqueueing failed so operator sees actionable state.
			_, _ = st.Collection(JobsCollection).UpdateOne(ctx, datastore.Eq("jobId", jobID), datastore.NewUpdate().Set("status", string(StatusFailed)).Set("errorMessage", err.Error()).Set("updatedAt", e.nowMs()))
			return JobRecord{}, err
		}
	}
	return rec, nil
}

func (e *Engine) ListJobs(ctx context.Context, status, kind string, page, pageSize int) ([]JobRecord, int64, error) {
	st, err := e.store()
	if err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	filters := make([]datastore.Filter, 0, 2)
	if s := strings.TrimSpace(status); s != "" {
		filters = append(filters, datastore.Eq("status", s))
	}
	if k := strings.TrimSpace(kind); k != "" {
		filters = append(filters, datastore.Eq("kind", k))
	}
	filter := datastore.All()
	if len(filters) == 1 {
		filter = filters[0]
	} else if len(filters) > 1 {
		filter = datastore.And(filters...)
	}
	col := st.Collection(JobsCollection)
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	docs, err := datastore.FindAll[jobDoc](
		ctx,
		col,
		filter,
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithSkip(int64((page-1)*pageSize)),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	items := make([]JobRecord, 0, len(docs))
	for _, d := range docs {
		items = append(items, fromJobDoc(d))
	}
	return items, total, nil
}

func (e *Engine) GetJob(ctx context.Context, jobID string) (JobRecord, bool, error) {
	st, err := e.store()
	if err != nil {
		return JobRecord{}, false, err
	}
	var doc jobDoc
	found, err := st.Collection(JobsCollection).FindOne(ctx, datastore.Eq("jobId", strings.TrimSpace(jobID)), &doc, datastore.WithOnePrimaryRead())
	if err != nil || !found {
		return JobRecord{}, found, err
	}
	return fromJobDoc(doc), true, nil
}

func (e *Engine) saveJob(ctx context.Context, rec *JobRecord) error {
	st, err := e.store()
	if err != nil {
		return err
	}
	rec.UpdatedAt = e.nowMs()
	_, err = st.Collection(JobsCollection).Replace(ctx, datastore.Eq("jobId", rec.JobID), rec.asDoc(), datastore.WithUpsert(true))
	return err
}

func (e *Engine) checkControlSignal(ctx context.Context, jobID string) (JobStatus, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	rec, found, err := e.GetJob(ctx, jobID)
	if err != nil || !found {
		return "", err
	}
	if rec.Status == StatusPaused || rec.Status == StatusCancelled {
		return rec.Status, nil
	}
	return "", nil
}

func (e *Engine) PauseJob(ctx context.Context, jobID string) (JobRecord, error) {
	rec, found, err := e.GetJob(ctx, jobID)
	if err != nil {
		return JobRecord{}, err
	}
	if !found {
		return JobRecord{}, ErrJobNotFound
	}
	if rec.Status.IsTerminal() || rec.Status == StatusPaused {
		return JobRecord{}, fmt.Errorf("%w: cannot pause job in state %q", ErrInvalidTransition, rec.Status)
	}
	rec.Status = StatusPaused
	rec.Progress.CurrentPhase = "paused"
	if err := e.saveJob(ctx, &rec); err != nil {
		return JobRecord{}, err
	}
	return rec, nil
}

func (e *Engine) ResumeJob(ctx context.Context, jobID string) (JobRecord, error) {
	rec, found, err := e.GetJob(ctx, jobID)
	if err != nil {
		return JobRecord{}, err
	}
	if !found {
		return JobRecord{}, ErrJobNotFound
	}
	if rec.Status != StatusPaused && rec.Status != StatusFailed {
		return JobRecord{}, fmt.Errorf("%w: can only resume paused or failed jobs", ErrInvalidTransition)
	}
	if preview, pErr := e.Preview(ctx, CreateJobInput{
		Kind:          rec.Kind,
		SourceStoreID: rec.SourceStoreID,
		TargetStoreID: rec.TargetStoreID,
		Options:       rec.Options,
	}); pErr == nil && preview.EstimatedItems > 0 {
		rec.Progress.TotalItems = preview.EstimatedItems
		if preview.EstimatedBytes > 0 {
			rec.Progress.TotalBytes = preview.EstimatedBytes
		}
	}
	rec.Status = StatusQueued
	rec.ErrorMessage = ""
	rec.Progress.CurrentPhase = "queued"
	if err := e.saveJob(ctx, &rec); err != nil {
		return JobRecord{}, err
	}
	if e.enqueuer != nil {
		payload, _ := json.Marshal(map[string]any{"jobId": rec.JobID})
		if _, err := e.enqueuer.Enqueue(ctx, jobs.Request{
			Queue:   jobs.QueueHeavy,
			Kind:    HandlerIDMobilityRun,
			Payload: payload,
		}); err != nil {
			return JobRecord{}, err
		}
	}
	return rec, nil
}

func (e *Engine) CancelJob(ctx context.Context, jobID string) (JobRecord, error) {
	rec, found, err := e.GetJob(ctx, jobID)
	if err != nil {
		return JobRecord{}, err
	}
	if !found {
		return JobRecord{}, ErrJobNotFound
	}
	if rec.Status.IsTerminal() {
		return JobRecord{}, fmt.Errorf("%w: job is already %q", ErrInvalidTransition, rec.Status)
	}
	now := e.nowMs()
	rec.Status = StatusCancelled
	rec.CompletedAt = &now
	rec.Progress.CurrentPhase = "cancelled"
	if err := e.saveJob(ctx, &rec); err != nil {
		return JobRecord{}, err
	}
	e.closeCapture(rec.JobID)
	if e.coord != nil {
		e.coord.SetStoreLifecycle(rec.SourceStoreID, "")
		e.coord.SetStoreLifecycle(rec.TargetStoreID, "")
	}
	return rec, nil
}

// CutoverJob applies the target binding switch for an online migration job whose verification passed.
func (e *Engine) CutoverJob(ctx context.Context, jobID string) (JobRecord, error) {
	rec, found, err := e.GetJob(ctx, jobID)
	if err != nil {
		return JobRecord{}, err
	}
	if !found {
		return JobRecord{}, ErrJobNotFound
	}
	if rec.Status != StatusVerifying && rec.Status != StatusPaused && rec.Status != StatusCuttingOver {
		return JobRecord{}, fmt.Errorf("%w: job must be in verifying/paused/cutting_over state to cutover (got %q)", ErrInvalidTransition, rec.Status)
	}
	switch rec.Kind {
	case KindDatastoreOnlineMigrate:
		err = e.cutoverDatastoreOnlineMigrate(ctx, &rec)
	case KindBlobOnlineMigrate:
		err = e.finalizeBlobOnlineMigrateCutover(ctx, &rec)
	default:
		err = e.performBindingCutover(ctx, &rec)
	}
	if err != nil {
		return JobRecord{}, err
	}
	now := e.nowMs()
	rec.Status = StatusCompleted
	rec.CompletedAt = &now
	rec.Progress.CurrentPhase = "completed"
	if err := e.saveJob(ctx, &rec); err != nil {
		return JobRecord{}, err
	}
	return rec, nil
}

// RollbackJob restores the prior roles & bindings snapshot saved before cutover.
func (e *Engine) RollbackJob(ctx context.Context, jobID string) (JobRecord, error) {
	rec, found, err := e.GetJob(ctx, jobID)
	if err != nil {
		return JobRecord{}, err
	}
	if !found {
		return JobRecord{}, ErrJobNotFound
	}
	if rec.RollbackRoles == nil {
		return JobRecord{}, fmt.Errorf("%w: job has no saved rollback binding snapshot", ErrInvalidTransition)
	}
	if _, err := e.manager.ApplyBindings(ctx, *rec.RollbackRoles, rec.RollbackBindings); err != nil {
		return JobRecord{}, err
	}
	now := e.nowMs()
	rec.Status = StatusRolledBack
	rec.CompletedAt = &now
	rec.Progress.CurrentPhase = "rolled_back"
	if err := e.saveJob(ctx, &rec); err != nil {
		return JobRecord{}, err
	}
	return rec, nil
}

// ExecuteJob runs one mobility job to completion, checkpointing progress and honoring
// pause/cancel signals, rate budgets, and adaptive source DB RTT backoff.
func (e *Engine) ExecuteJob(ctx context.Context, jobID string, jobCtx jobs.JobContext) error {
	rec, found, err := e.GetJob(ctx, jobID)
	if err != nil {
		return err
	}
	if !found {
		return ErrJobNotFound
	}
	if rec.Status.IsTerminal() || rec.Status == StatusPaused {
		return nil
	}
	now := e.nowMs()
	if rec.StartedAt == nil {
		rec.StartedAt = &now
	}
	rec.Status = StatusPlanning
	rec.Progress.CurrentPhase = "planning"
	if err := e.saveJob(ctx, &rec); err != nil {
		return err
	}

	if e.coord != nil {
		lc := storage.LifecycleSyncing
		if rec.Kind == KindBlobOnlineMigrate || rec.Kind == KindDatastoreOnlineMigrate {
			lc = storage.LifecycleMigrating
		}
		if rec.TargetStoreID != "" {
			e.coord.SetStoreLifecycle(rec.TargetStoreID, lc)
		}
		defer func() {
			if rec.SourceStoreID != "" {
				e.coord.SetStoreLifecycle(rec.SourceStoreID, "")
			}
			if rec.TargetStoreID != "" {
				e.coord.SetStoreLifecycle(rec.TargetStoreID, "")
			}
		}()
	}

	var execErr error
	switch rec.Kind {
	case KindBlobDeltaClone:
		execErr = e.execBlobDeltaClone(ctx, &rec, jobCtx)
	case KindBlobOnlineMigrate:
		execErr = e.execBlobOnlineMigrate(ctx, &rec, jobCtx)
	case KindBlobReplicaSync:
		execErr = e.execBlobReplicaSync(ctx, &rec, jobCtx)
	case KindBlobBitrotScrub:
		execErr = e.execBlobBitrotScrub(ctx, &rec, jobCtx)
	case KindBlobTierRebalance:
		execErr = e.execBlobTierRebalance(ctx, &rec, jobCtx)
	case KindDatastoreSnapshotClone:
		execErr = e.execDatastoreSnapshotClone(ctx, &rec, jobCtx)
	case KindDatastoreOnlineMigrate:
		execErr = e.execDatastoreOnlineMigrate(ctx, &rec, jobCtx)
	case KindDatastoreStandbySync:
		execErr = e.execDatastoreStandbySync(ctx, &rec, jobCtx)
	case KindCacheSwitch:
		execErr = e.execEphemeralSwitch(ctx, &rec, storage.KindCache)
	case KindPubSubSwitch:
		execErr = e.execEphemeralSwitch(ctx, &rec, storage.KindPubSub)
	default:
		execErr = fmt.Errorf("%w: unsupported kind %q", ErrInvalidJob, rec.Kind)
	}

	// 1. Re-check if job was explicitly paused or cancelled by the operator in DB.
	if sig, _ := e.checkControlSignal(context.Background(), rec.JobID); sig == StatusPaused || sig == StatusCancelled {
		if sig == StatusCancelled {
			e.closeCapture(rec.JobID)
		}
		return nil
	}

	// 2. Worker shutdown / lease expiry: NEVER mark a half-copied job completed or failed.
	// Persist the latest checkpoint and return ctx error so system.jobs requeues/resumes cleanly.
	if ctx.Err() != nil || errors.Is(execErr, context.Canceled) || errors.Is(execErr, context.DeadlineExceeded) {
		e.closeCapture(rec.JobID)
		saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = e.checkpoint(saveCtx, &rec, jobCtx)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return execErr
	}

	if execErr != nil {
		e.closeCapture(rec.JobID)
		rec.Status = StatusFailed
		rec.ErrorMessage = execErr.Error()
		rec.Progress.CurrentPhase = "failed"
		done := e.nowMs()
		rec.CompletedAt = &done
		_ = e.saveJob(context.Background(), &rec)
		return execErr
	}

	awaitingCutover := rec.Status == StatusVerifying && rec.Progress.CurrentPhase == "awaiting_cutover"
	if !awaitingCutover {
		e.closeCapture(rec.JobID)
	}
	if rec.Status != StatusCompleted && rec.Status != StatusPaused && !awaitingCutover {
		done := e.nowMs()
		rec.Status = StatusCompleted
		rec.CompletedAt = &done
		if rec.Kind != KindCacheSwitch && rec.Kind != KindPubSubSwitch {
			rec.Progress.CurrentPhase = "completed"
		}
	}
	if err := e.saveJob(context.Background(), &rec); err != nil {
		return err
	}
	if jobCtx.SetResult != nil {
		// Best-effort summary write onto heavy job record.
		_ = jobCtx.SetResult(ctx, map[string]any{
			"jobId":          rec.JobID,
			"kind":           rec.Kind,
			"status":         rec.Status,
			"processedItems": rec.Progress.ProcessedItems,
			"processedBytes": rec.Progress.ProcessedBytes,
			"skippedItems":   rec.Progress.SkippedItems,
			"verifiedItems":  rec.Progress.VerifiedItems,
		})
	}
	return nil
}

func (e *Engine) checkpoint(ctx context.Context, rec *JobRecord, jobCtx jobs.JobContext) error {
	if err := e.saveJob(ctx, rec); err != nil {
		return err
	}
	if jobCtx.SaveCheckpoint != nil {
		raw, _ := json.Marshal(map[string]any{
			"cursor":         rec.Progress.LastCursor,
			"processedItems": rec.Progress.ProcessedItems,
			"processedBytes": rec.Progress.ProcessedBytes,
			"phase":          rec.Progress.CurrentPhase,
		})
		// Best-effort mirroring onto system.jobs checkpoint field.
		_ = jobCtx.SaveCheckpoint(ctx, raw)
	}
	return nil
}

// adaptiveBackoffIfHot checks source store EWMA latency at most once every 2 seconds per storeID
// and pauses briefly when hot, returning true when a backoff occurred so callers can increment
// Progress.BackoffEvents under their own mutex without data races.
func (e *Engine) adaptiveBackoffIfHot(ctx context.Context, storeID string, thresholdMs int) bool {
	if e.coord == nil || storeID == "" || thresholdMs <= 0 {
		return false
	}
	const throttle = 2 * time.Second
	now := time.Now()
	e.backoffMu.Lock()
	if e.lastTelAt == nil {
		e.lastTelAt = make(map[string]time.Time)
	}
	if e.lastTelHot == nil {
		e.lastTelHot = make(map[string]bool)
	}
	lastAt, seen := e.lastTelAt[storeID]
	hot := e.lastTelHot[storeID]
	e.backoffMu.Unlock()

	if !seen || now.Sub(lastAt) >= throttle {
		tel, err := e.coord.InspectStoreTelemetry(ctx, storeID)
		if err != nil {
			return false
		}
		hot = tel.Traffic.EWMALatencyMs > int64(thresholdMs)
		e.backoffMu.Lock()
		e.lastTelAt[storeID] = now
		e.lastTelHot[storeID] = hot
		e.backoffMu.Unlock()
	}
	if !hot {
		return false
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(150 * time.Millisecond):
		return true
	}
}
