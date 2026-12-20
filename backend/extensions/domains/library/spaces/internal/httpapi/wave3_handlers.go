package httpapi

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

func (h Handlers) adv() (api.AdvancedStore, bool) {
	adv, ok := h.Store.(api.AdvancedStore)
	return adv, ok && adv != nil
}

func formatZipDisposition(filename string) string {
	clean := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "", `"`, "").Replace(filename))
	if clean == "" {
		clean = "archive.zip"
	}
	return "attachment; filename*=UTF-8''" + url.PathEscape(clean)
}

func toBatchResultDTO(res api.BatchOpResult) map[string]any {
	nodeIDs := res.NodeIDs
	if nodeIDs == nil {
		nodeIDs = []string{}
	}
	failures := make([]map[string]any, 0, len(res.Failures))
	for _, f := range res.Failures {
		failures = append(failures, map[string]any{
			"nodeId": f.NodeID,
			"code":   f.Code,
			"reason": f.Reason,
		})
	}
	return map[string]any{
		"spaceId":    res.SpaceID,
		"revisionNo": res.RevisionNo,
		"processed":  res.Processed,
		"nodeIds":    nodeIDs,
		"failures":   failures,
	}
}

// --- Batch Operations ---

func (h Handlers) batchMoveNodes(w http.ResponseWriter, r *http.Request, p access.Principal) {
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
		NodeIDs        []string `json:"nodeIds"`
		TargetParentID string   `json:"targetParentId,omitempty"`
		MoveToRoot     bool     `json:"moveToRoot,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	res, err := adv.BatchMoveNodes(r.Context(), api.BatchMoveInput{
		SpaceID:        strings.TrimSpace(r.PathValue("spaceId")),
		NodeIDs:        req.NodeIDs,
		TargetParentID: req.TargetParentID,
		MoveToRoot:     req.MoveToRoot,
		Actor:          h.actorForReq(r.Context(), r, p),
		Now:            clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toBatchResultDTO(res))
}

func (h Handlers) batchCopyNodes(w http.ResponseWriter, r *http.Request, p access.Principal) {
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
		NodeIDs        []string `json:"nodeIds"`
		TargetParentID string   `json:"targetParentId,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	res, err := adv.BatchCopyNodes(r.Context(), api.BatchCopyInput{
		SpaceID:        strings.TrimSpace(r.PathValue("spaceId")),
		NodeIDs:        req.NodeIDs,
		TargetParentID: req.TargetParentID,
		Actor:          h.actorForReq(r.Context(), r, p),
		Now:            clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toBatchResultDTO(res))
}

func (h Handlers) batchDeleteNodes(w http.ResponseWriter, r *http.Request, p access.Principal) {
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
		NodeIDs []string `json:"nodeIds"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	res, err := adv.BatchDeleteNodes(r.Context(), api.BatchNodeIDsInput{
		SpaceID: spaceID,
		NodeIDs: req.NodeIDs,
		Actor:   h.actorForReq(r.Context(), r, p),
		Now:     clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditNodeDelete, Actor: audit.UUID(p.AccountID), Object: audit.Ref("space", spaceID), Outcome: audit.Succeeded}) // Best-effort batch delete audit record.
	h.Responder.OK(w, r, toBatchResultDTO(res))
}

func (h Handlers) batchUpdateTags(w http.ResponseWriter, r *http.Request, p access.Principal) {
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
		NodeIDs []string `json:"nodeIds"`
		AddTags []string `json:"addTags,omitempty"`
		DelTags []string `json:"removeTags,omitempty"`
		SetTags []string `json:"tags,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	res, err := adv.BatchUpdateTags(r.Context(), api.BatchTagsInput{
		SpaceID: strings.TrimSpace(r.PathValue("spaceId")),
		NodeIDs: req.NodeIDs,
		AddTags: req.AddTags,
		DelTags: req.DelTags,
		SetTags: req.SetTags,
		HasSet:  req.SetTags != nil,
		Actor:   h.actorForReq(r.Context(), r, p),
		Now:     clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toBatchResultDTO(res))
}

func (h Handlers) batchRestoreTrash(w http.ResponseWriter, r *http.Request, p access.Principal) {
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
		NodeIDs []string `json:"nodeIds"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	res, err := adv.BatchRestoreTrash(r.Context(), api.BatchNodeIDsInput{
		SpaceID: strings.TrimSpace(r.PathValue("spaceId")),
		NodeIDs: req.NodeIDs,
		Actor:   h.actorForReq(r.Context(), r, p),
		Now:     clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toBatchResultDTO(res))
}

func (h Handlers) batchPurgeTrash(w http.ResponseWriter, r *http.Request, p access.Principal) {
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
		NodeIDs []string `json:"nodeIds"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	res, err := adv.BatchPurgeTrash(r.Context(), api.BatchNodeIDsInput{
		SpaceID: spaceID,
		NodeIDs: req.NodeIDs,
		Actor:   h.actorForReq(r.Context(), r, p),
		Now:     clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditNodePurge, Actor: audit.UUID(p.AccountID), Object: audit.Ref("space", spaceID), Outcome: audit.Succeeded}) // Best-effort batch purge audit record.
	h.Responder.OK(w, r, toBatchResultDTO(res))
}

// --- Streaming ZIP Archives ---

func (h Handlers) createZipArchiveSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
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
		NodeIDs     []string `json:"nodeIds"`
		ArchiveName string   `json:"archiveName,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	sess, err := adv.CreateZipArchiveSession(r.Context(), api.CreateZipSessionInput{
		SpaceID:     strings.TrimSpace(r.PathValue("spaceId")),
		NodeIDs:     req.NodeIDs,
		ArchiveName: req.ArchiveName,
		Actor:       h.actorForWatermarkReq(r.Context(), r, p),
		Now:         clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"spaceId":        sess.SpaceID,
		"downloadUrl":    sess.DownloadURL,
		"archiveName":    sess.ArchiveName,
		"estimatedFiles": sess.EstimatedFiles,
		"estimatedBytes": sess.EstimatedBytes,
		"skippedCount":   sess.SkippedCount,
		"expiresAt":      fmtTime(sess.ExpiresAt),
	})
}

func (h Handlers) streamZipArchive(w http.ResponseWriter, r *http.Request) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	token := strings.TrimSpace(r.PathValue("token"))
	headersSent := false
	err := adv.StreamZipArchive(r.Context(), spaceID, token, h.clientIP(r), w, func(filename string, skipped int) {
		headersSent = true
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", formatZipDisposition(filename))
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Kanri-Archive-Skipped", strconv.Itoa(skipped))
		w.WriteHeader(http.StatusOK)
	})
	if err != nil && !headersSent {
		h.mapErr(w, r, err)
	}
}

func (h Handlers) streamShareZipArchive(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	token := strings.TrimSpace(r.PathValue("token"))
	password := strings.TrimSpace(r.URL.Query().Get("password"))
	if password == "" {
		password = strings.TrimSpace(r.Header.Get("X-Kanri-Share-Password"))
	}
	viewToken := strings.TrimSpace(r.URL.Query().Get("viewToken"))
	actor, err := h.viewer(w, r, p, viewToken, "", true, true)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	headersSent := false
	err = adv.StreamShareZipArchive(r.Context(), token, password, h.clientIP(r), actor, w, func(filename string, skipped int) {
		headersSent = true
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", formatZipDisposition(filename))
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Kanri-Archive-Skipped", strconv.Itoa(skipped))
		w.WriteHeader(http.StatusOK)
	})
	if err != nil && !headersSent {
		h.mapErr(w, r, err)
	}
}

// --- Bidirectional Links & Backlinks ---

func toNodeLinkDTO(l api.NodeLink) map[string]any {
	return map[string]any{
		"linkId":         l.LinkID,
		"spaceId":        l.SpaceID,
		"sourceNodeId":   l.SourceNodeID,
		"sourceNodeName": l.SourceNodeName,
		"sourcePath":     l.SourcePath,
		"targetSpaceId":  l.TargetSpaceID,
		"targetNodeId":   l.TargetNodeID,
		"targetNodeName": l.TargetNodeName,
		"linkKind":       l.LinkKind,
		"rawTarget":      l.RawTarget,
		"anchor":         l.Anchor,
		"displayText":    l.DisplayText,
		"broken":         l.Broken,
		"updatedAt":      fmtTime(l.UpdatedAt),
	}
}

func (h Handlers) listNodeBacklinks(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	items, err := adv.ListBacklinks(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("nodeId")), h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, toNodeLinkDTO(item))
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) listNodeLinks(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	items, err := adv.ListOutgoingLinks(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("nodeId")), h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, toNodeLinkDTO(item))
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) suggestLinks(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(strings.TrimSpace(q.Get("limit"))) // Fallback to default limit on absent/invalid query.
	items, err := adv.SuggestLinkTargets(r.Context(), q.Get("q"), q.Get("spaceId"), h.actorFor(r.Context(), p), limit)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]any{
			"spaceId":   it.SpaceID,
			"spaceName": it.SpaceName,
			"nodeId":    it.NodeID,
			"name":      it.Name,
			"path":      it.Path,
			"kind":      it.Kind,
			"mimeType":  it.MIMEType,
		})
	}
	h.Responder.OK(w, r, out)
}

// --- Document Templates ---

func toTemplateDTO(t api.DocTemplate) map[string]any {
	return map[string]any{
		"templateId":              t.TemplateID,
		"scope":                   t.Scope,
		"spaceId":                 t.SpaceID,
		"name":                    t.Name,
		"description":             t.Description,
		"category":                t.Category,
		"defaultFilename":         t.DefaultFilename,
		"content":                 t.Content,
		"defaultTags":             t.DefaultTags,
		"defaultLifecycleStatus":  t.DefaultLifecycleStatus,
		"defaultCustomProperties": t.DefaultCustomProperties,
		"createdBy":               t.CreatedBy,
		"createdAt":               fmtTime(t.CreatedAt),
		"updatedAt":               fmtTime(t.UpdatedAt),
	}
}

func (h Handlers) listGlobalTemplates(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	items, err := adv.ListTemplates(r.Context(), api.TemplateScopeGlobal, "", h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, toTemplateDTO(it))
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) createGlobalTemplate(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.createTemplateImpl(w, r, p, api.TemplateScopeGlobal, "")
}

func (h Handlers) updateGlobalTemplate(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.updateTemplateImpl(w, r, p, "")
}

func (h Handlers) deleteGlobalTemplate(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.deleteTemplateImpl(w, r, p, "")
}

func (h Handlers) listSpaceTemplates(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	items, err := adv.ListTemplates(r.Context(), scope, spaceID, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, toTemplateDTO(it))
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) createSpaceTemplate(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.createTemplateImpl(w, r, p, api.TemplateScopeSpace, strings.TrimSpace(r.PathValue("spaceId")))
}

func (h Handlers) updateSpaceTemplate(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.updateTemplateImpl(w, r, p, strings.TrimSpace(r.PathValue("spaceId")))
}

func (h Handlers) deleteSpaceTemplate(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.deleteTemplateImpl(w, r, p, strings.TrimSpace(r.PathValue("spaceId")))
}

func (h Handlers) createTemplateImpl(w http.ResponseWriter, r *http.Request, p access.Principal, scope, spaceID string) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	var req struct {
		Name                    string         `json:"name"`
		Description             string         `json:"description,omitempty"`
		Category                string         `json:"category,omitempty"`
		DefaultFilename         string         `json:"defaultFilename,omitempty"`
		Content                 string         `json:"content"`
		DefaultTags             []string       `json:"defaultTags,omitempty"`
		DefaultLifecycleStatus  string         `json:"defaultLifecycleStatus,omitempty"`
		DefaultCustomProperties map[string]any `json:"defaultCustomProperties,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	tpl, err := adv.CreateTemplate(r.Context(), api.CreateTemplateInput{
		Scope:                   scope,
		SpaceID:                 spaceID,
		Name:                    req.Name,
		Description:             req.Description,
		Category:                req.Category,
		DefaultFilename:         req.DefaultFilename,
		Content:                 req.Content,
		DefaultTags:             req.DefaultTags,
		DefaultLifecycleStatus:  req.DefaultLifecycleStatus,
		DefaultCustomProperties: req.DefaultCustomProperties,
		Actor:                   h.actorFor(r.Context(), p),
		Now:                     clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toTemplateDTO(tpl))
}

func (h Handlers) updateTemplateImpl(w http.ResponseWriter, r *http.Request, p access.Principal, spaceID string) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	var req struct {
		Name                    *string        `json:"name,omitempty"`
		Description             *string        `json:"description,omitempty"`
		Category                *string        `json:"category,omitempty"`
		DefaultFilename         *string        `json:"defaultFilename,omitempty"`
		Content                 *string        `json:"content,omitempty"`
		DefaultTags             []string       `json:"defaultTags,omitempty"`
		DefaultLifecycleStatus  *string        `json:"defaultLifecycleStatus,omitempty"`
		DefaultCustomProperties map[string]any `json:"defaultCustomProperties,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	tpl, err := adv.UpdateTemplate(r.Context(), api.UpdateTemplateInput{
		TemplateID:              strings.TrimSpace(r.PathValue("templateId")),
		SpaceID:                 spaceID,
		Name:                    req.Name,
		Description:             req.Description,
		Category:                req.Category,
		DefaultFilename:         req.DefaultFilename,
		Content:                 req.Content,
		DefaultTags:             req.DefaultTags,
		HasDefaultTags:          req.DefaultTags != nil,
		DefaultLifecycleStatus:  req.DefaultLifecycleStatus,
		DefaultCustomProperties: req.DefaultCustomProperties,
		HasCustomProperties:     req.DefaultCustomProperties != nil,
		Actor:                   h.actorFor(r.Context(), p),
		Now:                     clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toTemplateDTO(tpl))
}

func (h Handlers) deleteTemplateImpl(w http.ResponseWriter, r *http.Request, p access.Principal, spaceID string) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	if err := adv.DeleteTemplate(r.Context(), spaceID, strings.TrimSpace(r.PathValue("templateId")), h.actorFor(r.Context(), p)); err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) createNodeFromTemplate(w http.ResponseWriter, r *http.Request, p access.Principal) {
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
		TemplateID string            `json:"templateId"`
		ParentID   string            `json:"parentId,omitempty"`
		Title      string            `json:"title,omitempty"`
		Filename   string            `json:"filename,omitempty"`
		Variables  map[string]string `json:"variables,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	n, err := adv.CreateNodeFromTemplate(r.Context(), api.CreateFromTemplateInput{
		SpaceID:    strings.TrimSpace(r.PathValue("spaceId")),
		TemplateID: req.TemplateID,
		ParentID:   req.ParentID,
		Title:      req.Title,
		Filename:   req.Filename,
		Variables:  req.Variables,
		Actor:      h.actorForWatermarkReq(r.Context(), r, p),
		Now:        clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toNodeDTO(n))
}

// --- Space Blueprints ---

func toBlueprintDTO(bp api.SpaceBlueprint) map[string]any {
	return map[string]any{
		"blueprintId":                bp.BlueprintID,
		"name":                       bp.Name,
		"description":                bp.Description,
		"icon":                       bp.Icon,
		"defaultTrashRetentionDays":  bp.DefaultTrashRetentionDays,
		"defaultQuotaBytes":          bp.DefaultQuotaBytes,
		"defaultWatermarkEnabled":    bp.DefaultWatermarkEnabled,
		"defaultWatermarkOnDownload": bp.DefaultWatermarkOnDownload,
		"defaultWatermarkTemplate":   bp.DefaultWatermarkTemplate,
		"folders":                    bp.Folders,
		"seedDocs":                   bp.SeedDocs,
		"propertyFields":             bp.PropertyFields,
		"createdBy":                  bp.CreatedBy,
		"createdAt":                  fmtTime(bp.CreatedAt),
		"updatedAt":                  fmtTime(bp.UpdatedAt),
	}
}

func (h Handlers) listBlueprints(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	items, err := adv.ListBlueprints(r.Context())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, bp := range items {
		out = append(out, toBlueprintDTO(bp))
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) createBlueprint(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	var req struct {
		Name                       string                 `json:"name"`
		Description                string                 `json:"description,omitempty"`
		Icon                       string                 `json:"icon,omitempty"`
		DefaultTrashRetentionDays  int                    `json:"defaultTrashRetentionDays,omitempty"`
		DefaultQuotaBytes          int64                  `json:"defaultQuotaBytes,omitempty"`
		DefaultWatermarkEnabled    bool                   `json:"defaultWatermarkEnabled,omitempty"`
		DefaultWatermarkOnDownload bool                   `json:"defaultWatermarkOnDownload,omitempty"`
		DefaultWatermarkTemplate   string                 `json:"defaultWatermarkTemplate,omitempty"`
		Folders                    []string               `json:"folders,omitempty"`
		SeedDocs                   []api.BlueprintSeedDoc `json:"seedDocs,omitempty"`
		PropertyFields             []api.PropertyFieldDef `json:"propertyFields,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	bp, err := adv.CreateBlueprint(r.Context(), api.CreateBlueprintInput{
		Name:                       req.Name,
		Description:                req.Description,
		Icon:                       req.Icon,
		DefaultTrashRetentionDays:  req.DefaultTrashRetentionDays,
		DefaultQuotaBytes:          req.DefaultQuotaBytes,
		DefaultWatermarkEnabled:    req.DefaultWatermarkEnabled,
		DefaultWatermarkOnDownload: req.DefaultWatermarkOnDownload,
		DefaultWatermarkTemplate:   req.DefaultWatermarkTemplate,
		Folders:                    req.Folders,
		SeedDocs:                   req.SeedDocs,
		PropertyFields:             req.PropertyFields,
		Actor:                      h.actorFor(r.Context(), p),
		Now:                        clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toBlueprintDTO(bp))
}

func (h Handlers) updateBlueprint(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	var req struct {
		Name                       *string                `json:"name,omitempty"`
		Description                *string                `json:"description,omitempty"`
		Icon                       *string                `json:"icon,omitempty"`
		DefaultTrashRetentionDays  *int                   `json:"defaultTrashRetentionDays,omitempty"`
		DefaultQuotaBytes          *int64                 `json:"defaultQuotaBytes,omitempty"`
		DefaultWatermarkEnabled    *bool                  `json:"defaultWatermarkEnabled,omitempty"`
		DefaultWatermarkOnDownload *bool                  `json:"defaultWatermarkOnDownload,omitempty"`
		DefaultWatermarkTemplate   *string                `json:"defaultWatermarkTemplate,omitempty"`
		Folders                    []string               `json:"folders,omitempty"`
		SeedDocs                   []api.BlueprintSeedDoc `json:"seedDocs,omitempty"`
		PropertyFields             []api.PropertyFieldDef `json:"propertyFields,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	bp, err := adv.UpdateBlueprint(r.Context(), api.UpdateBlueprintInput{
		BlueprintID:                strings.TrimSpace(r.PathValue("blueprintId")),
		Name:                       req.Name,
		Description:                req.Description,
		Icon:                       req.Icon,
		DefaultTrashRetentionDays:  req.DefaultTrashRetentionDays,
		DefaultQuotaBytes:          req.DefaultQuotaBytes,
		DefaultWatermarkEnabled:    req.DefaultWatermarkEnabled,
		DefaultWatermarkOnDownload: req.DefaultWatermarkOnDownload,
		DefaultWatermarkTemplate:   req.DefaultWatermarkTemplate,
		Folders:                    req.Folders,
		HasFolders:                 req.Folders != nil,
		SeedDocs:                   req.SeedDocs,
		HasSeedDocs:                req.SeedDocs != nil,
		PropertyFields:             req.PropertyFields,
		HasPropertyFields:          req.PropertyFields != nil,
		Actor:                      h.actorFor(r.Context(), p),
		Now:                        clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toBlueprintDTO(bp))
}

func (h Handlers) deleteBlueprint(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	if err := adv.DeleteBlueprint(r.Context(), strings.TrimSpace(r.PathValue("blueprintId"))); err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

// --- Structured Metadata & Reviews ---

func (h Handlers) getPropertySchema(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	sc, err := adv.GetPropertySchema(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"spaceId":   sc.SpaceID,
		"fields":    sc.Fields,
		"updatedBy": sc.UpdatedBy,
		"updatedAt": fmtTime(sc.UpdatedAt),
	})
}

func (h Handlers) putPropertySchema(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	var req struct {
		Fields []api.PropertyFieldDef `json:"fields"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	sc, err := adv.PutPropertySchema(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), req.Fields, h.actorFor(r.Context(), p), clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"spaceId":   sc.SpaceID,
		"fields":    sc.Fields,
		"updatedBy": sc.UpdatedBy,
		"updatedAt": fmtTime(sc.UpdatedAt),
	})
}

func (h Handlers) markNodeReviewed(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	n, err := adv.MarkNodeReviewed(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("nodeId")), h.actorFor(r.Context(), p), clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toNodeDTO(n))
}

func (h Handlers) listMyDueReviews(w http.ResponseWriter, r *http.Request, p access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	days, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("days"))) // Use runtime default when unset.
	items, err := adv.ListDueReviews(r.Context(), h.actorFor(r.Context(), p), days)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]any{
			"spaceId":         it.SpaceID,
			"spaceName":       it.SpaceName,
			"nodeId":          it.NodeID,
			"name":            it.Name,
			"path":            it.Path,
			"ownerAccountId":  it.OwnerAccountID,
			"lifecycleStatus": it.LifecycleStatus,
			"reviewCycleDays": it.ReviewCycleDays,
			"nextReviewAt":    fmtTime(it.NextReviewAt),
			"lastReviewedAt":  fmtOptTime(it.LastReviewedAt),
			"overdue":         it.Overdue,
		})
	}
	h.Responder.OK(w, r, out)
}

// --- Capacity History & Hot Space/Doc Analytics ---

func (h Handlers) adminStorageUsageHistory(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	days, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("days"))) // Default to 30 days on absent/invalid query.
	items, err := adv.ListCapacityHistory(r.Context(), days)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, snap := range items {
		out = append(out, map[string]any{
			"date":                snap.Date,
			"totalSpaces":         snap.TotalSpaces,
			"logicalUsedBytes":    snap.LogicalUsedBytes,
			"trashUsedBytes":      snap.TrashUsedBytes,
			"historyUsedBytes":    snap.HistoryUsedBytes,
			"uniquePhysicalBytes": snap.UniquePhysicalBytes,
			"blobCount":           snap.BlobCount,
			"recordedAt":          fmtTime(snap.RecordedAt),
		})
	}
	h.Responder.OK(w, r, map[string]any{"items": out})
}

func (h Handlers) adminTopSpaceAnalytics(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	adv, ok := h.adv()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	q := r.URL.Query()
	days, _ := strconv.Atoi(strings.TrimSpace(q.Get("days")))   // Default to 30 days.
	limit, _ := strconv.Atoi(strings.TrimSpace(q.Get("limit"))) // Default to top 10.
	res, err := adv.GetTopAnalytics(r.Context(), days, limit)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	spacesOut := make([]map[string]any, 0, len(res.Spaces))
	for _, sp := range res.Spaces {
		spacesOut = append(spacesOut, map[string]any{
			"spaceId":   sp.SpaceID,
			"spaceName": sp.SpaceName,
			"views":     sp.Views,
			"downloads": sp.Downloads,
			"edits":     sp.Edits,
			"totalHits": sp.TotalHits,
		})
	}
	nodesOut := make([]map[string]any, 0, len(res.Nodes))
	for _, nd := range res.Nodes {
		nodesOut = append(nodesOut, map[string]any{
			"spaceId":   nd.SpaceID,
			"spaceName": nd.SpaceName,
			"nodeId":    nd.NodeID,
			"nodeName":  nd.NodeName,
			"views":     nd.Views,
			"downloads": nd.Downloads,
			"edits":     nd.Edits,
			"totalHits": nd.TotalHits,
		})
	}
	h.Responder.OK(w, r, map[string]any{
		"days":   res.Days,
		"spaces": spacesOut,
		"nodes":  nodesOut,
	})
}
