package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/locales"
)

func toShareLinkViewDTO(v api.ShareLinkView) map[string]any {
	attIDs := v.AttachmentNodeIDs
	if attIDs == nil {
		attIDs = []string{}
	}
	dto := map[string]any{
		"shareId":           v.ShareID,
		"spaceId":           v.SpaceID,
		"spaceName":         v.SpaceName,
		"nodeId":            v.NodeID,
		"nodeName":          v.NodeName,
		"nodeKind":          v.NodeKind,
		"mode":              v.Mode,
		"accessScope":       v.AccessScope,
		"hasPassword":       v.HasPassword,
		"active":            v.Active,
		"attachmentNodeIds": attIDs,
		"revision":          v.Revision,
		"expiresAt":         fmtOptTime(v.ExpiresAt),
		"maxViews":          v.MaxViews,
		"viewCount":         v.ViewCount,
		"createdBy":         v.CreatedBy,
		"createdAt":         fmtTime(v.CreatedAt),
		"revokedAt":         fmtOptTime(v.RevokedAt),
	}
	if v.Token != "" {
		dto["token"] = v.Token
	}
	return dto
}

func toImportJobDTO(j api.ImportJob) map[string]any {
	warnings := j.Report.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	errs := j.Report.Errors
	if errs == nil {
		errs = []string{}
	}
	return map[string]any{
		"importId":       j.ImportID,
		"spaceId":        j.SpaceID,
		"parentId":       j.ParentID,
		"format":         j.Format,
		"sourceBlobHash": j.SourceBlobHash,
		"sourceFilename": j.SourceFilename,
		"conflictPolicy": j.ConflictPolicy,
		"actorAccountId": j.ActorAccountID,
		"status":         j.Status,
		"stage":          j.Stage,
		"progressPct":    j.ProgressPct,
		"jobId":          j.JobID,
		"report": map[string]any{
			"totalFiles":     j.Report.TotalFiles,
			"createdFolders": j.Report.CreatedFolders,
			"createdDocs":    j.Report.CreatedDocs,
			"createdAssets":  j.Report.CreatedAssets,
			"rewrittenLinks": j.Report.RewrittenLinks,
			"skippedItems":   j.Report.SkippedItems,
			"warnings":       warnings,
			"errors":         errs,
			"durationMs":     j.Report.DurationMs,
		},
		"createdAt":   fmtTime(j.CreatedAt),
		"updatedAt":   fmtTime(j.UpdatedAt),
		"completedAt": fmtOptTime(j.CompletedAt),
	}
}

func writeAccepted(w http.ResponseWriter, r *http.Request, data any) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "no-store")
	}
	w.WriteHeader(http.StatusAccepted)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(transport.Envelope[any]{Data: data}); err != nil {
		transport.ReportResult(r.Context(), transport.ResponseWriteFailure)
	}
}

// --- Cross-Space Admin Share Governance ---

func (h Handlers) adminListShares(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	q := r.URL.Query()
	pq, fieldErrs := transport.ParseOffsetPage(q, 50, 100, []string{"createdAt"}, "createdAt", "desc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "spaces.invalid_input", nil, fieldErrs...)
		return
	}
	filter := api.AdminShareFilter{
		SpaceID:     strings.TrimSpace(q.Get("spaceId")),
		CreatedBy:   strings.TrimSpace(q.Get("createdBy")),
		AccessScope: strings.TrimSpace(q.Get("accessScope")),
		Status:      strings.TrimSpace(q.Get("status")),
		Query:       strings.TrimSpace(q.Get("q")),
	}
	if rawHasPW := strings.TrimSpace(q.Get("hasPassword")); rawHasPW != "" {
		switch strings.ToLower(rawHasPW) {
		case "true":
			v := true
			filter.HasPassword = &v
		case "false":
			v := false
			filter.HasPassword = &v
		default:
			h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
			return
		}
	}
	if rawExp := strings.TrimSpace(q.Get("expiresBefore")); rawExp != "" {
		ms, valid := parseOptionalTimestampMS(rawExp)
		if !valid {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
			return
		}
		filter.ExpiresBefore = ms
	}
	if rawMinViews := strings.TrimSpace(q.Get("minViews")); rawMinViews != "" {
		mv, err := strconv.ParseInt(rawMinViews, 10, 64)
		if err != nil || mv < 0 {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
			return
		}
		filter.MinViews = mv
	}
	items, total, err := adv.AdminListShares(r.Context(), filter, pq.Page, pq.PageSize)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, toShareLinkViewDTO(it))
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) adminRevokeShare(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	shareID := strings.TrimSpace(r.PathValue("shareId"))
	if err := adv.AdminRevokeShare(r.Context(), shareID, clock.Now(h.Clock).UnixMilli()); err != nil {
		h.mapErr(w, r, err)
		return
	}
	// Best-effort audit record after confirmed emergency admin share revocation.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditAdminShareRevoke, Actor: audit.UUID(p.AccountID), Object: audit.Ref("share", shareID), Outcome: audit.Succeeded})
	h.Responder.NoContent(w, r)
}

func (h Handlers) adminRevokeSharesBulk(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	var req struct {
		ShareIDs []string `json:"shareIds"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	res, err := adv.AdminRevokeSharesBulk(r.Context(), req.ShareIDs, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	failed := res.FailedIDs
	if failed == nil {
		failed = []string{}
	}
	// Best-effort audit record after confirmed bulk admin share revocation.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditAdminShareRevokeBulk, Actor: audit.UUID(p.AccountID), Object: audit.Ref("share", strconv.Itoa(res.RevokedCount)), Outcome: audit.Succeeded})
	h.Responder.OK(w, r, map[string]any{
		"revokedCount": res.RevokedCount,
		"failedIds":    failed,
	})
}

// --- Personal Views & Tag Aggregation ---

func (h Handlers) listMyShares(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	q := r.URL.Query()
	pq, fieldErrs := transport.ParseOffsetPage(q, 50, 100, []string{"createdAt"}, "createdAt", "desc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "spaces.invalid_input", nil, fieldErrs...)
		return
	}
	items, total, err := adv.ListMyShares(r.Context(), h.actorFor(r.Context(), p), strings.TrimSpace(q.Get("status")), pq.Page, pq.PageSize)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, toShareLinkViewDTO(it))
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) listSharedWithMe(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 50, 100, []string{"lastAccessedAt"}, "lastAccessedAt", "desc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "spaces.invalid_input", nil, fieldErrs...)
		return
	}
	items, total, err := adv.ListSharedWithMe(r.Context(), h.actorFor(r.Context(), p), pq.Page, pq.PageSize)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]any{
			"shareId":        it.ShareID,
			"spaceId":        it.SpaceID,
			"spaceName":      it.SpaceName,
			"nodeId":         it.NodeID,
			"nodeName":       it.NodeName,
			"nodeKind":       it.NodeKind,
			"mode":           it.Mode,
			"accessScope":    it.AccessScope,
			"createdBy":      it.CreatedBy,
			"expiresAt":      fmtOptTime(it.ExpiresAt),
			"lastAccessedAt": fmtTime(it.LastAccessedAt),
		})
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) listSpaceTags(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.listTagsImpl(w, r, p, strings.TrimSpace(r.PathValue("spaceId")))
}

func (h Handlers) listAllTags(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.listTagsImpl(w, r, p, "")
}

func (h Handlers) listTagsImpl(w http.ResponseWriter, r *http.Request, p access.Principal, spaceID string) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	q := r.URL.Query()
	limit := 200
	if rawLim := strings.TrimSpace(q.Get("limit")); rawLim != "" {
		parsed, err := strconv.Atoi(rawLim)
		if err != nil || parsed < 1 || parsed > 500 {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
			return
		}
		limit = parsed
	}
	items, err := adv.ListTags(r.Context(), spaceID, strings.TrimSpace(q.Get("q")), h.actorFor(r.Context(), p), limit)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]any{
			"tag":   it.Tag,
			"count": it.Count,
		})
	}
	h.Responder.OK(w, r, map[string]any{"items": out})
}

func (h Handlers) listMyRecent(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	q := r.URL.Query()
	limit := 50
	if rawLim := strings.TrimSpace(q.Get("limit")); rawLim != "" {
		parsed, err := strconv.Atoi(rawLim)
		if err != nil || parsed < 1 || parsed > 500 {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
			return
		}
		limit = parsed
	}
	items, err := adv.ListUserRecentNodes(r.Context(), h.actorFor(r.Context(), p), strings.TrimSpace(q.Get("action")), limit)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]any{
			"spaceId":    it.SpaceID,
			"spaceName":  it.SpaceName,
			"nodeId":     it.NodeID,
			"nodeName":   it.NodeName,
			"nodeKind":   it.NodeKind,
			"mimeType":   it.MIMEType,
			"path":       it.Path,
			"action":     it.Action,
			"accessedAt": fmtTime(it.AccessedAt),
			"updatedAt":  fmtTime(it.UpdatedAt),
		})
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) recordMyRecent(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	var req struct {
		SpaceID string `json:"spaceId"`
		NodeID  string `json:"nodeId"`
		Action  string `json:"action,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	item, err := adv.RecordUserRecentNode(r.Context(), req.SpaceID, req.NodeID, req.Action, h.actorFor(r.Context(), p), clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"spaceId":    item.SpaceID,
		"spaceName":  item.SpaceName,
		"nodeId":     item.NodeID,
		"nodeName":   item.NodeName,
		"nodeKind":   item.NodeKind,
		"mimeType":   item.MIMEType,
		"path":       item.Path,
		"action":     item.Action,
		"accessedAt": fmtTime(item.AccessedAt),
		"updatedAt":  fmtTime(item.UpdatedAt),
	})
}

// --- External Knowledge Base Async Imports ---

func (h Handlers) createSpaceImport(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	var req struct {
		Format         string `json:"format"`
		ParentID       string `json:"parentId,omitempty"`
		BlobHash       string `json:"blobHash"`
		Filename       string `json:"filename"`
		ConflictPolicy string `json:"conflictPolicy,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	job, err := adv.CreateImportJob(r.Context(), api.CreateImportJobInput{
		SpaceID:        spaceID,
		ParentID:       req.ParentID,
		Format:         req.Format,
		BlobHash:       req.BlobHash,
		Filename:       req.Filename,
		ConflictPolicy: req.ConflictPolicy,
		Actor:          h.actorForReq(r.Context(), r, p),
		Now:            clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	// Best-effort audit record after confirmed KB import job creation.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditImportCreate, Actor: audit.UUID(p.AccountID), Object: audit.Ref("import", job.ImportID), Outcome: audit.Succeeded})
	writeAccepted(w, r, toImportJobDTO(job))
}

func (h Handlers) listSpaceImports(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, []string{"createdAt"}, "createdAt", "desc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "spaces.invalid_input", nil, fieldErrs...)
		return
	}
	items, total, err := adv.ListImportJobs(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), h.actorFor(r.Context(), p), pq.Page, pq.PageSize)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, toImportJobDTO(it))
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) getSpaceImport(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	job, err := adv.GetImportJob(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("importId")), h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toImportJobDTO(job))
}

func (h Handlers) cancelSpaceImport(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	importID := strings.TrimSpace(r.PathValue("importId"))
	job, err := adv.CancelImportJob(r.Context(), spaceID, importID, h.actorForReq(r.Context(), r, p), clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	// Best-effort audit record after confirmed KB import cancellation.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditImportCancel, Actor: audit.UUID(p.AccountID), Object: audit.Ref("import", job.ImportID), Outcome: audit.Succeeded})
	h.Responder.OK(w, r, toImportJobDTO(job))
}
