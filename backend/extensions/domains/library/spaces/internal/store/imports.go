package store

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/importer"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
)

const JobKindKBImport = "spaces.kb-import"

type importJobReportDoc struct {
	TotalFiles     int      `ds:"totalFiles" json:"totalFiles"`
	CreatedFolders int      `ds:"createdFolders" json:"createdFolders"`
	CreatedDocs    int      `ds:"createdDocs" json:"createdDocs"`
	CreatedAssets  int      `ds:"createdAssets" json:"createdAssets"`
	RewrittenLinks int      `ds:"rewrittenLinks" json:"rewrittenLinks"`
	SkippedItems   int      `ds:"skippedItems" json:"skippedItems"`
	Warnings       []string `ds:"warnings,omitempty" json:"warnings,omitempty"`
	Errors         []string `ds:"errors,omitempty" json:"errors,omitempty"`
	DurationMs     int64    `ds:"durationMs" json:"durationMs"`
}

type importJobDoc struct {
	ImportID       string             `ds:"importId"`
	SpaceID        string             `ds:"spaceId"`
	ParentID       string             `ds:"parentId,omitempty"`
	Format         string             `ds:"format"`
	SourceBlobHash string             `ds:"sourceBlobHash"`
	SourceFilename string             `ds:"sourceFilename"`
	ConflictPolicy string             `ds:"conflictPolicy"`
	ActorAccountID string             `ds:"actorAccountId"`
	Status         string             `ds:"status"`
	Stage          string             `ds:"stage,omitempty"`
	ProgressPct    int                `ds:"progressPct"`
	JobID          string             `ds:"jobId,omitempty"`
	Report         importJobReportDoc `ds:"report"`
	CreatedAt      int64              `ds:"createdAt"`
	UpdatedAt      int64              `ds:"updatedAt"`
	CompletedAt    *int64             `ds:"completedAt,omitempty"`
}

type kbImportJobPayload struct {
	ImportID string `json:"importId"`
}

func toImportJob(d importJobDoc) api.ImportJob {
	warnings := d.Report.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	errs := d.Report.Errors
	if errs == nil {
		errs = []string{}
	}
	return api.ImportJob{
		ImportID:       d.ImportID,
		SpaceID:        d.SpaceID,
		ParentID:       d.ParentID,
		Format:         d.Format,
		SourceBlobHash: d.SourceBlobHash,
		SourceFilename: d.SourceFilename,
		ConflictPolicy: d.ConflictPolicy,
		ActorAccountID: d.ActorAccountID,
		Status:         d.Status,
		Stage:          d.Stage,
		ProgressPct:    d.ProgressPct,
		JobID:          d.JobID,
		Report: api.ImportJobReport{
			TotalFiles:     d.Report.TotalFiles,
			CreatedFolders: d.Report.CreatedFolders,
			CreatedDocs:    d.Report.CreatedDocs,
			CreatedAssets:  d.Report.CreatedAssets,
			RewrittenLinks: d.Report.RewrittenLinks,
			SkippedItems:   d.Report.SkippedItems,
			Warnings:       warnings,
			Errors:         errs,
			DurationMs:     d.Report.DurationMs,
		},
		CreatedAt:   d.CreatedAt,
		UpdatedAt:   d.UpdatedAt,
		CompletedAt: d.CompletedAt,
	}
}

func validImportFormat(f string) bool {
	switch f {
	case api.ImportFormatMarkdownZip, api.ImportFormatConfluence, api.ImportFormatNotion:
		return true
	default:
		return false
	}
}

func validConflictPolicy(p string) bool {
	switch p {
	case api.ImportConflictRename, api.ImportConflictSkip, api.ImportConflictOverwrite:
		return true
	default:
		return false
	}
}

func (s *Store) CreateImportJob(ctx context.Context, in api.CreateImportJobInput) (api.ImportJob, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.ImportJob{}, api.ErrForbidden
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.ImportEnabled {
		return api.ImportJob{}, api.ErrImportDisabled
	}
	format := strings.ToLower(strings.TrimSpace(in.Format))
	if !validImportFormat(format) {
		return api.ImportJob{}, api.ErrInvalidInput
	}
	conflictPolicy := strings.ToLower(strings.TrimSpace(in.ConflictPolicy))
	if conflictPolicy == "" {
		conflictPolicy = api.ImportConflictRename
	}
	if !validConflictPolicy(conflictPolicy) {
		return api.ImportJob{}, api.ErrInvalidInput
	}
	blobHash := strings.TrimSpace(in.BlobHash)
	filename := strings.TrimSpace(in.Filename)
	if blobHash == "" || filename == "" || len(filename) > 255 {
		return api.ImportJob{}, api.ErrInvalidInput
	}
	sp, err := s.loadActiveSpace(ctx, in.SpaceID)
	if err != nil {
		return api.ImportJob{}, err
	}
	if sp.ArchivedAt != nil {
		return api.ImportJob{}, api.ErrNotFound
	}
	parentID := strings.TrimSpace(in.ParentID)
	var parentAncestors []string
	if parentID != "" {
		parent, pErr := s.loadActiveNode(ctx, in.SpaceID, parentID)
		if pErr != nil {
			return api.ImportJob{}, pErr
		}
		if parent.Kind != api.NodeKindFolder {
			return api.ImportJob{}, api.ErrNotAFolder
		}
		parentAncestors = parent.AncestorIDs
	}
	// Strictly require BOTH upload/create AND edit capabilities on the target directory!
	dec, err := s.requireVisibleAndCap(ctx, in.SpaceID, parentID, parentAncestors, in.Actor, capCreate)
	if err != nil {
		return api.ImportJob{}, err
	}
	if !hasCap(dec, capEdit) {
		return api.ImportJob{}, api.ErrForbidden
	}
	if s.blobs == nil {
		return api.ImportJob{}, datastore.ErrUnavailable
	}
	blobInfo, found, err := s.blobs.GetBlob(ctx, blobHash)
	if err != nil {
		return api.ImportJob{}, api.ErrInvalidInput
	}
	if !found {
		return api.ImportJob{}, api.ErrBlobMissing
	}
	maxBytes := int64(cfg.ImportMaxArchiveMB) << 20
	if blobInfo.SizeBytes > maxBytes {
		return api.ImportJob{}, api.ErrContentTooLarge
	}
	importID, err := spaces.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.ImportJob{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.ImportJob{}, err
	}
	doc := importJobDoc{
		ImportID:       importID,
		SpaceID:        in.SpaceID,
		ParentID:       parentID,
		Format:         format,
		SourceBlobHash: blobHash,
		SourceFilename: filename,
		ConflictPolicy: conflictPolicy,
		ActorAccountID: in.Actor.AccountID,
		Status:         api.ImportStatusQueued,
		Stage:          "queued",
		ProgressPct:    0,
		CreatedAt:      in.Now,
		UpdatedAt:      in.Now,
	}
	if err := st.Collection(colImportJobs).Insert(ctx, doc); err != nil {
		return api.ImportJob{}, err
	}
	if s.enqueuer != nil {
		rawPayload, mErr := json.Marshal(kbImportJobPayload{ImportID: importID})
		if mErr != nil {
			return api.ImportJob{}, mErr
		}
		jobID, enqErr := s.enqueuer.Enqueue(ctx, jobs.Request{
			Queue:       jobs.QueueHeavy,
			Kind:        JobKindKBImport,
			DedupeKey:   "spaces-import:" + importID,
			Payload:     rawPayload,
			MaxAttempts: 1,
		})
		if enqErr != nil {
			// Best-effort mark persisted import job failed when queue enqueue fails.
			_, _ = st.Collection(colImportJobs).UpdateOne(
				ctx,
				datastore.Eq("importId", importID),
				datastore.NewUpdate().
					Set("status", api.ImportStatusFailed).
					Set("stage", "failed").
					Set("report.errors", []string{enqErr.Error()}).
					Set("completedAt", in.Now).
					Set("updatedAt", in.Now),
			)
			return api.ImportJob{}, enqErr
		}
		doc.JobID = jobID
		// Best-effort store linked system job ID on import job metadata.
		_, _ = st.Collection(colImportJobs).UpdateOne(
			ctx,
			datastore.Eq("importId", importID),
			datastore.NewUpdate().Set("jobId", jobID).Set("updatedAt", in.Now),
		)
	}
	return toImportJob(doc), nil
}

func (s *Store) ListImportJobs(ctx context.Context, spaceID string, actor api.Actor, page, pageSize int) ([]api.ImportJob, int64, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return nil, 0, api.ErrForbidden
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	if _, err := s.loadActiveSpace(ctx, spaceID); err != nil {
		return nil, 0, err
	}
	if !actor.SuperAdmin {
		dec, err := s.evalNode(ctx, spaceID, "", nil, actor)
		if err != nil {
			return nil, 0, err
		}
		if !hasCap(dec, capBrowse) {
			ids, accErr := s.acl.AccessibleSpaceIDs(ctx, actor.AccountID)
			if accErr != nil || !slices.Contains(ids, spaceID) {
				return nil, 0, api.ErrNotFound
			}
		}
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	filter := datastore.Eq("spaceId", spaceID)
	var total int64
	var docs []importJobDoc
	if err := datastore.ExecuteReadBatch(ctx, st, []datastore.ReadOp{
		datastore.CountOp(colImportJobs, filter, &total),
		datastore.FindAllOp(colImportJobs, filter, &docs,
			datastore.WithSort(datastore.Desc("createdAt"), datastore.Desc("importId")),
			datastore.WithSkip(int64((page-1)*pageSize)),
			datastore.WithLimit(int64(pageSize)),
			datastore.WithPrimaryRead(),
		),
	}); err != nil {
		return nil, 0, err
	}
	out := make([]api.ImportJob, 0, len(docs))
	for _, d := range docs {
		out = append(out, toImportJob(d))
	}
	return out, total, nil
}

func (s *Store) GetImportJob(ctx context.Context, spaceID, importID string, actor api.Actor) (api.ImportJob, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return api.ImportJob{}, api.ErrForbidden
	}
	if _, err := s.loadActiveSpace(ctx, spaceID); err != nil {
		return api.ImportJob{}, err
	}
	if !actor.SuperAdmin {
		dec, err := s.evalNode(ctx, spaceID, "", nil, actor)
		if err != nil {
			return api.ImportJob{}, err
		}
		if !hasCap(dec, capBrowse) {
			ids, accErr := s.acl.AccessibleSpaceIDs(ctx, actor.AccountID)
			if accErr != nil || !slices.Contains(ids, spaceID) {
				return api.ImportJob{}, api.ErrNotFound
			}
		}
	}
	st, err := s.store()
	if err != nil {
		return api.ImportJob{}, err
	}
	var d importJobDoc
	found, err := st.Collection(colImportJobs).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("importId", strings.TrimSpace(importID))),
		&d,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.ImportJob{}, err
	}
	if !found {
		return api.ImportJob{}, api.ErrNotFound
	}
	return toImportJob(d), nil
}

func (s *Store) CancelImportJob(ctx context.Context, spaceID, importID string, actor api.Actor, now int64) (api.ImportJob, error) {
	if _, err := s.loadActiveSpace(ctx, spaceID); err != nil {
		return api.ImportJob{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.ImportJob{}, err
	}
	col := st.Collection(colImportJobs)
	var d importJobDoc
	found, err := col.FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("importId", strings.TrimSpace(importID))),
		&d,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.ImportJob{}, err
	}
	if !found {
		return api.ImportJob{}, api.ErrNotFound
	}
	if d.ActorAccountID != actor.AccountID && !actor.SuperAdmin {
		if _, err := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capManageACL); err != nil {
			return api.ImportJob{}, err
		}
	}
	switch d.Status {
	case api.ImportStatusCanceled:
		return toImportJob(d), nil
	case api.ImportStatusSucceeded, api.ImportStatusFailed:
		return api.ImportJob{}, api.ErrConflict
	}
	var updated importJobDoc
	ok, err := col.FindOneAndUpdate(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("importId", d.ImportID),
			datastore.In("status", api.ImportStatusQueued, api.ImportStatusRunning),
		),
		datastore.NewUpdate().
			Set("status", api.ImportStatusCanceled).
			Set("stage", "canceled").
			Set("completedAt", now).
			Set("updatedAt", now),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.ImportJob{}, err
	}
	if !ok {
		return api.ImportJob{}, api.ErrConflict
	}
	if s.enqueuer != nil {
		// Best-effort job queue cancellation; persisted kb_import_jobs status already enforces cooperative cancel.
		_ = s.enqueuer.CancelByDedupe(ctx, "spaces-import:"+d.ImportID)
	}
	return toImportJob(updated), nil
}

// --- Async Worker Execution (shared by Store and maintenanceOps for serverfull + asyncworker) ---

type importRunnerDeps struct {
	handle     datastore.Handle
	blobs      BlobStore
	runtimeCfg runtimecfg.Reader
	events     domainevents.Dispatcher
	broker     realtime.Broker
	clock      clock.Source
}

func (s *Store) RunImportJob(ctx context.Context, importID string, heartbeat func(context.Context, int, string) error) (api.ImportJobReport, error) {
	rep, err := runKBImport(ctx, importRunnerDeps{
		handle:     s.handle,
		blobs:      s.blobs,
		runtimeCfg: s.runtimeCfg,
		events:     s.events,
		broker:     s.broker,
		clock:      s.clock,
	}, importID, heartbeat)
	if err == nil {
		s.invalidateSpaceMeta("")
	}
	return rep, err
}

func (m *maintenanceOps) RunImportJob(ctx context.Context, payload []byte, heartbeat func(context.Context, int, string) error) (api.ImportJobReport, error) {
	var msg kbImportJobPayload
	if err := json.Unmarshal(payload, &msg); err != nil || strings.TrimSpace(msg.ImportID) == "" {
		return api.ImportJobReport{}, api.ErrInvalidInput
	}
	rep, err := runKBImport(ctx, importRunnerDeps{
		handle:     m.handle,
		blobs:      m.blobs,
		runtimeCfg: m.runtimeCfg,
		events:     m.events,
		broker:     m.broker,
		clock:      m.clock,
	}, msg.ImportID, heartbeat)
	if err == nil {
		m.broadcastMetaPurge()
	}
	return rep, err
}

func checkSpaceQuotaRaw(ctx context.Context, st datastore.Store, runtimeCfg runtimecfg.Reader, sp spaceDoc, addedBytes int64) error {
	if addedBytes <= 0 {
		return nil
	}
	cfg := loadSpaceQuotaPolicy(ctx, runtimeCfg)
	effSpaceQuota, _ := effectiveSpaceQuota(sp, cfg)
	if effSpaceQuota > 0 && (max(sp.LogicalUsedBytes, 0)+max(sp.TrashUsedBytes, 0)+addedBytes) > effSpaceQuota {
		return api.ErrQuotaExceeded
	}
	if cfg.globalLimit > 0 {
		buckets, err := datastore.GroupCount(ctx, st, datastore.GroupCountSpec{
			Collection: colSpaces,
			Filter:     datastore.All(),
			SumFields:  []string{"logicalUsedBytes", "trashUsedBytes"},
		})
		if err != nil {
			return err
		}
		var totalUsed int64
		for _, b := range buckets {
			totalUsed += max(b.Sums["logicalUsedBytes"], 0) + max(b.Sums["trashUsedBytes"], 0)
		}
		if totalUsed+addedBytes > cfg.globalLimit {
			return api.ErrQuotaExceeded
		}
	}
	return nil
}

func runKBImport(ctx context.Context, deps importRunnerDeps, importID string, heartbeat func(context.Context, int, string) error) (api.ImportJobReport, error) {
	if deps.handle == nil || deps.blobs == nil {
		return api.ImportJobReport{}, datastore.ErrUnavailable
	}
	st, err := deps.handle.Store()
	if err != nil {
		return api.ImportJobReport{}, err
	}
	startTime := clock.Now(deps.clock)
	colJobs := st.Collection(colImportJobs)

	var job importJobDoc
	found, err := colJobs.FindOne(ctx, datastore.Eq("importId", strings.TrimSpace(importID)), &job, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.ImportJobReport{}, err
	}
	if !found {
		return api.ImportJobReport{}, api.ErrNotFound
	}
	if job.Status == api.ImportStatusCanceled {
		return toImportJob(job).Report, nil
	}

	report := importJobReportDoc{Warnings: []string{}, Errors: []string{}}
	finishFail := func(cause error) (api.ImportJobReport, error) {
		nowMs := clock.Now(deps.clock).UnixMilli()
		report.DurationMs = max(clock.Now(deps.clock).Sub(startTime).Milliseconds(), 0)
		report.Errors = append(report.Errors, cause.Error())
		// Best-effort persist failed import job report.
		_, _ = colJobs.UpdateOne(ctx, datastore.Eq("importId", job.ImportID), datastore.NewUpdate().
			Set("status", api.ImportStatusFailed).
			Set("stage", "failed").
			Set("report", report).
			Set("completedAt", nowMs).
			Set("updatedAt", nowMs))
		return toImportJob(importJobDoc{Report: report}).Report, cause
	}
	finishCancel := func() (api.ImportJobReport, error) {
		nowMs := clock.Now(deps.clock).UnixMilli()
		report.DurationMs = max(clock.Now(deps.clock).Sub(startTime).Milliseconds(), 0)
		// Best-effort persist canceled import job progress report.
		_, _ = colJobs.UpdateOne(ctx, datastore.Eq("importId", job.ImportID), datastore.NewUpdate().
			Set("status", api.ImportStatusCanceled).
			Set("stage", "canceled").
			Set("report", report).
			Set("completedAt", nowMs).
			Set("updatedAt", nowMs))
		return toImportJob(importJobDoc{Report: report}).Report, nil
	}
	isCanceled := func() bool {
		if ctx.Err() != nil {
			return true
		}
		var cur struct {
			Status string `json:"status"`
		}
		if ok, qErr := colJobs.FindOne(ctx, datastore.Eq("importId", job.ImportID), &cur, datastore.WithOneProjection("status"), datastore.WithOnePrimaryRead()); qErr == nil && ok {
			return cur.Status == api.ImportStatusCanceled
		}
		return false
	}
	reportProgress := func(pct int, stage string) {
		nowMs := clock.Now(deps.clock).UnixMilli()
		// Best-effort import job progress update.
		_, _ = colJobs.UpdateOne(ctx, datastore.Eq("importId", job.ImportID), datastore.NewUpdate().
			Set("status", api.ImportStatusRunning).
			Set("stage", stage).
			Set("progressPct", pct).
			Set("report", report).
			Set("updatedAt", nowMs))
		if heartbeat != nil {
			// Best-effort worker lease heartbeat.
			_ = heartbeat(ctx, pct, stage)
		}
	}

	reportProgress(5, "extract")

	var sp spaceDoc
	spFound, err := st.Collection(colSpaces).FindOne(ctx, datastore.Eq("spaceId", job.SpaceID), &sp, datastore.WithOnePrimaryRead())
	if err != nil {
		return finishFail(err)
	}
	if !spFound || sp.ArchivedAt != nil {
		return finishFail(api.ErrNotFound)
	}
	rootParentID := strings.TrimSpace(job.ParentID)
	rootAncestors := []string{}
	rootPath := ""
	if rootParentID != "" {
		var pDoc nodeDoc
		pFound, pErr := st.Collection(colNodes).FindOne(ctx,
			datastore.And(datastore.Eq("spaceId", job.SpaceID), datastore.Eq("nodeId", rootParentID), datastore.Exists("deletedAt", false)),
			&pDoc,
			datastore.WithOnePrimaryRead(),
		)
		if pErr != nil {
			return finishFail(pErr)
		}
		if !pFound {
			return finishFail(api.ErrNotFound)
		}
		if pDoc.Kind != api.NodeKindFolder {
			return finishFail(api.ErrNotAFolder)
		}
		rootAncestors = append(slices.Clone(pDoc.AncestorIDs), pDoc.NodeID)
		rootPath = pDoc.Name
	}

	cfg := cfgpkg.Load(ctx, deps.runtimeCfg)
	maxBytes := int64(cfg.ImportMaxArchiveMB) << 20
	archiveBytes, err := readBlobBoundedForImport(ctx, deps.blobs, job.SourceBlobHash, maxBytes)
	if err != nil {
		return finishFail(err)
	}
	if isCanceled() {
		return finishCancel()
	}

	plan, err := importer.ParseArchive(archiveBytes, importer.Options{
		Format:          job.Format,
		MaxArchiveBytes: maxBytes,
		MaxFiles:        cfg.ImportMaxFiles,
		MaxDepth:        cfg.ImportMaxDepth,
	})
	if err != nil {
		return finishFail(err)
	}
	report.TotalFiles = len(plan.Assets) + len(plan.Docs)
	report.Warnings = append(report.Warnings, plan.Warnings...)

	// Load existing active nodes under the space to handle conflicts without per-item lookup loops.
	existingDocs, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(datastore.Eq("spaceId", job.SpaceID), datastore.Eq("active", true), datastore.Exists("deletedAt", false)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return finishFail(err)
	}
	siblingMap := make(map[string]nodeDoc, len(existingDocs)+len(plan.Folders)+len(plan.Assets)+len(plan.Docs))
	siblingKey := func(parentID, normName string) string {
		return parentID + "\x00" + normName
	}
	for _, ed := range existingDocs {
		siblingMap[siblingKey(ed.ParentID, ed.NormalizedName)] = ed
	}

	pickUniqueName := func(parentID, baseName string) (string, string) {
		disp, norm, ok := spaces.ValidateNodeName(baseName)
		if !ok {
			disp = importer.SanitizeNodeName(baseName)
			_, norm, _ = spaces.ValidateNodeName(disp)
		}
		if _, taken := siblingMap[siblingKey(parentID, norm)]; !taken {
			return disp, norm
		}
		ext := path.Ext(disp)
		stem := strings.TrimSuffix(disp, ext)
		for n := 2; n <= 10000; n++ {
			cand := fmt.Sprintf("%s (%d)%s", stem, n, ext)
			d, nm, valid := spaces.ValidateNodeName(cand)
			if !valid {
				d = importer.SanitizeNodeName(cand)
				_, nm, _ = spaces.ValidateNodeName(d)
			}
			if _, taken := siblingMap[siblingKey(parentID, nm)]; !taken {
				return d, nm
			}
		}
		return disp, norm
	}

	// Reserve next space revision upfront for version entries and revision log.
	nowMs := clock.Now(deps.clock).UnixMilli()
	nextRev := sp.HeadRevision + 1

	// --- Stage 2: Folders ---
	reportProgress(20, "folders")
	if isCanceled() {
		return finishCancel()
	}

	type folderState struct {
		nodeID    string
		ancestors []string
		relPath   string
	}
	folderMap := map[string]folderState{
		"": {nodeID: rootParentID, ancestors: rootAncestors, relPath: rootPath},
	}
	sortedFolders := slices.Clone(plan.Folders)
	slices.SortFunc(sortedFolders, func(a, b importer.PlanFolder) int {
		if a.Depth != b.Depth {
			if a.Depth < b.Depth {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Key, b.Key)
	})

	nodesCol := st.Collection(colNodes)
	versionsCol := st.Collection(colVersions)
	var changes []revisionChangeDoc
	var addedLogicalBytes, addedHistoryBytes int64
	type emittedNodeEvent struct {
		evtType   string
		nodeID    string
		name      string
		kind      string
		blobHash  string
		sizeBytes int64
		versionNo int64
	}
	var eventsToEmit []emittedNodeEvent

	// rtt-guard:bounded background async import folder creation bounded by cfg.ImportMaxFiles
	for _, f := range sortedFolders {
		parent, ok := folderMap[f.ParentKey]
		if !ok {
			parent = folderMap[""]
		}
		disp, norm, valid := spaces.ValidateNodeName(f.Name)
		if !valid {
			disp = importer.SanitizeNodeName(f.Name)
			_, norm, _ = spaces.ValidateNodeName(disp)
		}
		if existing, taken := siblingMap[siblingKey(parent.nodeID, norm)]; taken {
			if existing.Kind == api.NodeKindFolder && job.ConflictPolicy != api.ImportConflictRename {
				folderMap[f.Key] = folderState{
					nodeID:    existing.NodeID,
					ancestors: append(slices.Clone(existing.AncestorIDs), existing.NodeID),
					relPath:   joinPath(parent.relPath, existing.Name),
				}
				continue
			}
			disp, norm = pickUniqueName(parent.nodeID, disp)
		}
		nid, idErr := spaces.NewID(time.UnixMilli(nowMs))
		if idErr != nil {
			return finishFail(idErr)
		}
		nd := nodeDoc{
			NodeID:           nid,
			SpaceID:          job.SpaceID,
			ParentID:         parent.nodeID,
			AncestorIDs:      slices.Clone(parent.ancestors),
			Name:             disp,
			NormalizedName:   norm,
			Kind:             api.NodeKindFolder,
			Active:           true,
			CurrentVersionNo: 0,
			CreatedBy:        job.ActorAccountID,
			CreatedAt:        nowMs,
			UpdatedBy:        job.ActorAccountID,
			UpdatedAt:        nowMs,
		}
		if insErr := nodesCol.Insert(ctx, nd); insErr != nil {
			return finishFail(insErr)
		}
		siblingMap[siblingKey(parent.nodeID, norm)] = nd
		relPath := joinPath(parent.relPath, disp)
		folderMap[f.Key] = folderState{
			nodeID:    nid,
			ancestors: append(slices.Clone(parent.ancestors), nid),
			relPath:   relPath,
		}
		report.CreatedFolders++
		changes = append(changes, revisionChangeDoc{
			Op:       "mkdir",
			NodeID:   nid,
			Kind:     api.NodeKindFolder,
			Path:     relPath,
			ParentID: parent.nodeID,
		})
	}

	// --- Stage 3: Assets ---
	reportProgress(35, "assets")
	if isCanceled() {
		return finishCancel()
	}

	targetIndex := make(map[string]string, len(plan.Assets)*2+len(plan.Docs)*3)
	registerTarget := func(nodeID string, keys ...string) {
		for _, k := range keys {
			nk := importer.NormalizeLookupKey(k)
			if nk != "" {
				if _, exists := targetIndex[nk]; !exists {
					targetIndex[nk] = nodeID
				}
			}
			// Preserve raw notion-uuid:<hex> keys verbatim.
			if strings.HasPrefix(k, "notion-uuid:") {
				targetIndex[k] = nodeID
			}
		}
	}

	// rtt-guard:bounded background async import asset ingestion bounded by cfg.ImportMaxFiles
	for i, a := range plan.Assets {
		if i > 0 && i%25 == 0 {
			if isCanceled() {
				return finishCancel()
			}
			pct := 35 + (25 * i / max(len(plan.Assets), 1))
			reportProgress(pct, "assets")
		}
		if sp.MaxFileSizeBytes > 0 && int64(len(a.Data)) > sp.MaxFileSizeBytes {
			report.SkippedItems++
			report.Warnings = append(report.Warnings, fmt.Sprintf("skipped asset %s: exceeds space maxFileSizeBytes", a.Name))
			continue
		}
		if err := checkSpaceQuotaRaw(ctx, st, deps.runtimeCfg, sp, addedLogicalBytes+int64(len(a.Data))); err != nil {
			return finishFail(err)
		}
		parent, ok := folderMap[a.ParentKey]
		if !ok {
			parent = folderMap[""]
		}
		disp, norm, valid := spaces.ValidateNodeName(a.Name)
		if !valid {
			disp = importer.SanitizeNodeName(a.Name)
			_, norm, _ = spaces.ValidateNodeName(disp)
		}
		existing, taken := siblingMap[siblingKey(parent.nodeID, norm)]
		if taken && job.ConflictPolicy == api.ImportConflictSkip {
			report.SkippedItems++
			registerTarget(existing.NodeID, append([]string{a.Key}, a.LookupKeys...)...)
			continue
		}
		blobInfo, pErr := deps.blobs.PutBytes(ctx, a.Data, a.MIMEType, job.ActorAccountID, nowMs)
		if pErr != nil {
			return finishFail(pErr)
		}
		verID, idErr := spaces.NewID(time.UnixMilli(nowMs))
		if idErr != nil {
			return finishFail(idErr)
		}
		if taken && existing.Kind == api.NodeKindFile && job.ConflictPolicy == api.ImportConflictOverwrite {
			nextVer := existing.CurrentVersionNo + 1
			if _, uErr := nodesCol.UpdateOne(ctx,
				datastore.And(datastore.Eq("spaceId", job.SpaceID), datastore.Eq("nodeId", existing.NodeID)),
				datastore.NewUpdate().
					Set("currentVersionNo", nextVer).
					Set("blobHash", blobInfo.SHA256).
					Set("sizeBytes", blobInfo.SizeBytes).
					Set("mimeType", a.MIMEType).
					Set("previewKind", spaces.ClassifyPreviewKind(existing.Name, a.MIMEType)).
					Set("etag", blobInfo.SHA256).
					Set("updatedBy", job.ActorAccountID).
					Set("updatedAt", nowMs),
			); uErr != nil {
				return finishFail(uErr)
			}
			if vErr := versionsCol.Insert(ctx, versionDoc{
				VersionID:      verID,
				SpaceID:        job.SpaceID,
				NodeID:         existing.NodeID,
				VersionNo:      nextVer,
				RevisionNo:     nextRev,
				BlobHash:       blobInfo.SHA256,
				SizeBytes:      blobInfo.SizeBytes,
				MIMEType:       a.MIMEType,
				ActorAccountID: job.ActorAccountID,
				Source:         api.SourceAPI,
				ChangeNote:     "KB import overwrite (" + job.Format + ")",
				CreatedAt:      nowMs,
			}); vErr != nil {
				return finishFail(vErr)
			}
			addedLogicalBytes += blobInfo.SizeBytes - existing.SizeBytes
			addedHistoryBytes += existing.SizeBytes
			existing.CurrentVersionNo = nextVer
			existing.BlobHash = blobInfo.SHA256
			existing.SizeBytes = blobInfo.SizeBytes
			siblingMap[siblingKey(parent.nodeID, norm)] = existing
			registerTarget(existing.NodeID, append([]string{a.Key}, a.LookupKeys...)...)
			report.CreatedAssets++
			eventsToEmit = append(eventsToEmit, emittedNodeEvent{
				evtType: "node.updated", nodeID: existing.NodeID, name: existing.Name, kind: api.NodeKindFile,
				blobHash: blobInfo.SHA256, sizeBytes: blobInfo.SizeBytes, versionNo: nextVer,
			})
			continue
		}
		if taken {
			disp, norm = pickUniqueName(parent.nodeID, disp)
		}
		nid, idErr := spaces.NewID(time.UnixMilli(nowMs))
		if idErr != nil {
			return finishFail(idErr)
		}
		nd := nodeDoc{
			NodeID:           nid,
			SpaceID:          job.SpaceID,
			ParentID:         parent.nodeID,
			AncestorIDs:      slices.Clone(parent.ancestors),
			Name:             disp,
			NormalizedName:   norm,
			Kind:             api.NodeKindFile,
			Active:           true,
			CurrentVersionNo: 1,
			BlobHash:         blobInfo.SHA256,
			SizeBytes:        blobInfo.SizeBytes,
			MIMEType:         a.MIMEType,
			PreviewKind:      spaces.ClassifyPreviewKind(disp, a.MIMEType),
			ETag:             blobInfo.SHA256,
			OwnerAccountID:   job.ActorAccountID,
			CreatedBy:        job.ActorAccountID,
			CreatedAt:        nowMs,
			UpdatedBy:        job.ActorAccountID,
			UpdatedAt:        nowMs,
		}
		if insErr := nodesCol.Insert(ctx, nd); insErr != nil {
			return finishFail(insErr)
		}
		if vErr := versionsCol.Insert(ctx, versionDoc{
			VersionID:      verID,
			SpaceID:        job.SpaceID,
			NodeID:         nid,
			VersionNo:      1,
			RevisionNo:     nextRev,
			BlobHash:       blobInfo.SHA256,
			SizeBytes:      blobInfo.SizeBytes,
			MIMEType:       a.MIMEType,
			ActorAccountID: job.ActorAccountID,
			Source:         api.SourceAPI,
			ChangeNote:     "KB import (" + job.Format + ")",
			CreatedAt:      nowMs,
		}); vErr != nil {
			return finishFail(vErr)
		}
		siblingMap[siblingKey(parent.nodeID, norm)] = nd
		addedLogicalBytes += blobInfo.SizeBytes
		registerTarget(nid, append([]string{a.Key}, a.LookupKeys...)...)
		report.CreatedAssets++
		changes = append(changes, revisionChangeDoc{
			Op:          "add",
			NodeID:      nid,
			Kind:        api.NodeKindFile,
			Path:        joinPath(parent.relPath, disp),
			ParentID:    parent.nodeID,
			VersionNo:   1,
			NewBlobHash: blobInfo.SHA256,
			SizeBytes:   blobInfo.SizeBytes,
		})
		eventsToEmit = append(eventsToEmit, emittedNodeEvent{
			evtType: "node.created", nodeID: nid, name: disp, kind: api.NodeKindFile,
			blobHash: blobInfo.SHA256, sizeBytes: blobInfo.SizeBytes, versionNo: 1,
		})
	}

	// --- Stage 4: Pre-allocate Document NodeIDs & Rewrite Links ---
	reportProgress(60, "documents")
	if isCanceled() {
		return finishCancel()
	}

	type preparedDoc struct {
		doc         importer.PlanDoc
		parent      folderState
		nodeID      string
		dispName    string
		normName    string
		overwriteOf *nodeDoc
		skipped     bool
	}
	prepared := make([]preparedDoc, 0, len(plan.Docs))
	for _, d := range plan.Docs {
		parent, ok := folderMap[d.ParentKey]
		if !ok {
			parent = folderMap[""]
		}
		disp, norm, valid := spaces.ValidateNodeName(d.Name)
		if !valid {
			disp = importer.SanitizeNodeName(d.Name)
			_, norm, _ = spaces.ValidateNodeName(disp)
		}
		existing, taken := siblingMap[siblingKey(parent.nodeID, norm)]
		if taken && job.ConflictPolicy == api.ImportConflictSkip {
			report.SkippedItems++
			registerTarget(existing.NodeID, append([]string{d.Key}, d.LookupKeys...)...)
			prepared = append(prepared, preparedDoc{doc: d, skipped: true})
			continue
		}
		if taken && existing.Kind == api.NodeKindFile && job.ConflictPolicy == api.ImportConflictOverwrite {
			exCopy := existing
			registerTarget(existing.NodeID, append([]string{d.Key}, d.LookupKeys...)...)
			prepared = append(prepared, preparedDoc{
				doc:         d,
				parent:      parent,
				nodeID:      existing.NodeID,
				dispName:    existing.Name,
				normName:    existing.NormalizedName,
				overwriteOf: &exCopy,
			})
			continue
		}
		if taken {
			disp, norm = pickUniqueName(parent.nodeID, disp)
		}
		nid, idErr := spaces.NewID(time.UnixMilli(nowMs))
		if idErr != nil {
			return finishFail(idErr)
		}
		// Reserve sibling name immediately so two imported docs with colliding sanitized names get distinct names.
		siblingMap[siblingKey(parent.nodeID, norm)] = nodeDoc{
			NodeID: nid, SpaceID: job.SpaceID, ParentID: parent.nodeID, Name: disp, NormalizedName: norm, Kind: api.NodeKindFile,
		}
		registerTarget(nid, append([]string{d.Key}, d.LookupKeys...)...)
		prepared = append(prepared, preparedDoc{
			doc:      d,
			parent:   parent,
			nodeID:   nid,
			dispName: disp,
			normName: norm,
		})
	}

	type committedDoc struct {
		nodeID   string
		name     string
		mimeType string
		blobHash string
		markdown string
	}
	committedDocs := make([]committedDoc, 0, len(prepared))

	// rtt-guard:bounded background async import document ingestion bounded by cfg.ImportMaxFiles
	for i, pd := range prepared {
		if pd.skipped {
			continue
		}
		if i > 0 && i%25 == 0 {
			if isCanceled() {
				return finishCancel()
			}
			pct := 60 + (25 * i / max(len(prepared), 1))
			reportProgress(pct, "documents")
		}
		rewrittenMD, rwCount := importer.RewriteMarkdownLinks(pd.doc.Markdown, pd.doc.SourceDir, targetIndex)
		report.RewrittenLinks += rwCount

		rawBytes := []byte(rewrittenMD)
		if sp.MaxFileSizeBytes > 0 && int64(len(rawBytes)) > sp.MaxFileSizeBytes {
			report.SkippedItems++
			report.Warnings = append(report.Warnings, fmt.Sprintf("skipped document %s: exceeds space maxFileSizeBytes", pd.dispName))
			continue
		}
		if err := checkSpaceQuotaRaw(ctx, st, deps.runtimeCfg, sp, addedLogicalBytes+int64(len(rawBytes))); err != nil {
			return finishFail(err)
		}
		mimeType := "text/markdown; charset=utf-8"
		blobInfo, pErr := deps.blobs.PutBytes(ctx, rawBytes, mimeType, job.ActorAccountID, nowMs)
		if pErr != nil {
			return finishFail(pErr)
		}
		verID, idErr := spaces.NewID(time.UnixMilli(nowMs))
		if idErr != nil {
			return finishFail(idErr)
		}

		if pd.overwriteOf != nil {
			ex := *pd.overwriteOf
			nextVer := ex.CurrentVersionNo + 1
			if _, uErr := nodesCol.UpdateOne(ctx,
				datastore.And(datastore.Eq("spaceId", job.SpaceID), datastore.Eq("nodeId", ex.NodeID)),
				datastore.NewUpdate().
					Set("currentVersionNo", nextVer).
					Set("blobHash", blobInfo.SHA256).
					Set("sizeBytes", blobInfo.SizeBytes).
					Set("mimeType", mimeType).
					Set("previewKind", "markdown").
					Set("etag", blobInfo.SHA256).
					Set("updatedBy", job.ActorAccountID).
					Set("updatedAt", nowMs),
			); uErr != nil {
				return finishFail(uErr)
			}
			if vErr := versionsCol.Insert(ctx, versionDoc{
				VersionID:      verID,
				SpaceID:        job.SpaceID,
				NodeID:         ex.NodeID,
				VersionNo:      nextVer,
				RevisionNo:     nextRev,
				BlobHash:       blobInfo.SHA256,
				SizeBytes:      blobInfo.SizeBytes,
				MIMEType:       mimeType,
				ActorAccountID: job.ActorAccountID,
				Source:         api.SourceAPI,
				ChangeNote:     "KB import overwrite (" + job.Format + ")",
				CreatedAt:      nowMs,
			}); vErr != nil {
				return finishFail(vErr)
			}
			addedLogicalBytes += blobInfo.SizeBytes - ex.SizeBytes
			addedHistoryBytes += ex.SizeBytes
			report.CreatedDocs++
			committedDocs = append(committedDocs, committedDoc{
				nodeID: ex.NodeID, name: ex.Name, mimeType: mimeType, blobHash: blobInfo.SHA256, markdown: rewrittenMD,
			})
			eventsToEmit = append(eventsToEmit, emittedNodeEvent{
				evtType: "node.updated", nodeID: ex.NodeID, name: ex.Name, kind: api.NodeKindFile,
				blobHash: blobInfo.SHA256, sizeBytes: blobInfo.SizeBytes, versionNo: nextVer,
			})
			continue
		}

		nd := nodeDoc{
			NodeID:           pd.nodeID,
			SpaceID:          job.SpaceID,
			ParentID:         pd.parent.nodeID,
			AncestorIDs:      slices.Clone(pd.parent.ancestors),
			Name:             pd.dispName,
			NormalizedName:   pd.normName,
			Kind:             api.NodeKindFile,
			Active:           true,
			CurrentVersionNo: 1,
			BlobHash:         blobInfo.SHA256,
			SizeBytes:        blobInfo.SizeBytes,
			MIMEType:         mimeType,
			PreviewKind:      "markdown",
			ETag:             blobInfo.SHA256,
			Tags:             spaces.NormalizeTags(pd.doc.Tags),
			OwnerAccountID:   job.ActorAccountID,
			CreatedBy:        job.ActorAccountID,
			CreatedAt:        nowMs,
			UpdatedBy:        job.ActorAccountID,
			UpdatedAt:        nowMs,
		}
		if insErr := nodesCol.Insert(ctx, nd); insErr != nil {
			return finishFail(insErr)
		}
		if vErr := versionsCol.Insert(ctx, versionDoc{
			VersionID:      verID,
			SpaceID:        job.SpaceID,
			NodeID:         pd.nodeID,
			VersionNo:      1,
			RevisionNo:     nextRev,
			BlobHash:       blobInfo.SHA256,
			SizeBytes:      blobInfo.SizeBytes,
			MIMEType:       mimeType,
			ActorAccountID: job.ActorAccountID,
			Source:         api.SourceAPI,
			ChangeNote:     "KB import (" + job.Format + ")",
			CreatedAt:      nowMs,
		}); vErr != nil {
			return finishFail(vErr)
		}
		addedLogicalBytes += blobInfo.SizeBytes
		report.CreatedDocs++
		changes = append(changes, revisionChangeDoc{
			Op:          "add",
			NodeID:      pd.nodeID,
			Kind:        api.NodeKindFile,
			Path:        joinPath(pd.parent.relPath, pd.dispName),
			ParentID:    pd.parent.nodeID,
			VersionNo:   1,
			NewBlobHash: blobInfo.SHA256,
			SizeBytes:   blobInfo.SizeBytes,
		})
		committedDocs = append(committedDocs, committedDoc{
			nodeID: pd.nodeID, name: pd.dispName, mimeType: mimeType, blobHash: blobInfo.SHA256, markdown: rewrittenMD,
		})
		eventsToEmit = append(eventsToEmit, emittedNodeEvent{
			evtType: "node.created", nodeID: pd.nodeID, name: pd.dispName, kind: api.NodeKindFile,
			blobHash: blobInfo.SHA256, sizeBytes: blobInfo.SizeBytes, versionNo: 1,
		})
	}

	// --- Stage 5: Links, Space Revision, Search Events ---
	reportProgress(85, "links")
	for _, cd := range committedDocs {
		mdText := cd.markdown
		syncNodeLinksRaw(ctx, st, deps.runtimeCfg, deps.blobs, job.SpaceID, cd.nodeID, cd.name, cd.mimeType, cd.blobHash, &mdText, nowMs)
	}

	if report.CreatedFolders > 0 || report.CreatedDocs > 0 || report.CreatedAssets > 0 {
		upd := datastore.NewUpdate().Inc("headRevision", int64(1)).Set("updatedAt", nowMs)
		if addedLogicalBytes != 0 {
			upd = upd.Inc("logicalUsedBytes", addedLogicalBytes)
		}
		if addedHistoryBytes != 0 {
			upd = upd.Inc("historyUsedBytes", addedHistoryBytes)
		}
		var updatedSpace spaceDoc
		if foundSp, uErr := st.Collection(colSpaces).FindOneAndUpdate(
			ctx,
			datastore.Eq("spaceId", job.SpaceID),
			upd,
			&updatedSpace,
			datastore.WithReturnAfter(true),
		); uErr == nil && foundSp {
			if len(changes) > 50 {
				changes = changes[:50]
			}
			// Best-effort revision summary for the batch import.
			_ = st.Collection(colRevisions).Insert(ctx, revisionDoc{
				SpaceID:        job.SpaceID,
				RevisionNo:     updatedSpace.HeadRevision,
				ActorAccountID: job.ActorAccountID,
				Source:         api.SourceAPI,
				Summary:        fmt.Sprintf("Import (%s): %d folders, %d docs, %d assets", job.Format, report.CreatedFolders, report.CreatedDocs, report.CreatedAssets),
				Changes:        changes,
				CreatedAt:      nowMs,
			})
		}
	}

	if deps.events != nil {
		for _, ev := range eventsToEmit {
			// Best-effort domain event dispatch for search indexing and webhooks.
			_ = domainevents.Publish(ctx, deps.events, domainevents.Event{
				Type:           ev.evtType,
				SpaceID:        job.SpaceID,
				NodeID:         ev.nodeID,
				ActorAccountID: job.ActorAccountID,
				OccurredAt:     nowMs,
				Payload: map[string]any{
					"name": ev.name, "kind": ev.kind, "blobHash": ev.blobHash, "sizeBytes": ev.sizeBytes,
					"versionNo": ev.versionNo, "source": "kb_import", "format": job.Format,
				},
			})
		}
	}

	completedAt := clock.Now(deps.clock).UnixMilli()
	report.DurationMs = max(clock.Now(deps.clock).Sub(startTime).Milliseconds(), 0)
	if _, err := colJobs.UpdateOne(ctx, datastore.Eq("importId", job.ImportID), datastore.NewUpdate().
		Set("status", api.ImportStatusSucceeded).
		Set("stage", "completed").
		Set("progressPct", 100).
		Set("report", report).
		Set("completedAt", completedAt).
		Set("updatedAt", completedAt),
	); err != nil {
		return toImportJob(importJobDoc{Report: report}).Report, err
	}
	if heartbeat != nil {
		// Best-effort final completion heartbeat.
		_ = heartbeat(ctx, 100, "completed")
	}
	return toImportJob(importJobDoc{Report: report}).Report, nil
}

func readBlobBoundedForImport(ctx context.Context, blobs BlobStore, sha256 string, maxBytes int64) ([]byte, error) {
	if opener, ok := blobs.(blobOpener); ok {
		rc, info, err := opener.OpenBlob(ctx, sha256)
		if err != nil {
			return nil, err
		}
		if info.SizeBytes > maxBytes {
			_ = rc.Close() // Release stream immediately when blob metadata exceeds archive limit.
			return nil, importer.ErrArchiveTooLarge
		}
		data, rErr := io.ReadAll(io.LimitReader(rc, maxBytes+1))
		_ = rc.Close() // Close archive blob reader after bounded read.
		if rErr != nil {
			return nil, rErr
		}
		if int64(len(data)) > maxBytes {
			return nil, importer.ErrArchiveTooLarge
		}
		return data, nil
	}
	data, _, err := blobs.ReadBounded(ctx, sha256, maxBytes)
	if err != nil {
		return nil, err
	}
	return data, nil
}
