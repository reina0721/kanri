package httpapi

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/internal/locales"
)

type Guard interface {
	Optional(func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type Handlers struct {
	Store     api.Store
	Guard     Guard
	PermCheck PlatformPermCheck
	Responder transport.Responder
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable", Handle: h.Guard.RequireSession(h.getSnapshot)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables", Handle: h.Guard.RequireActiveSession(h.createTable)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}", Handle: h.Guard.RequireActiveSession(h.deleteTable)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/fields", Handle: h.Guard.RequireActiveSession(h.createField)},
		{Method: http.MethodPatch, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/fields/{fieldId}", Handle: h.Guard.RequireActiveSession(h.updateField)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/fields/{fieldId}", Handle: h.Guard.RequireActiveSession(h.deleteField)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/views", Handle: h.Guard.RequireActiveSession(h.createView)},
		{Method: http.MethodPatch, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/views/{viewId}", Handle: h.Guard.RequireActiveSession(h.updateView)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/views/{viewId}", Handle: h.Guard.RequireActiveSession(h.deleteView)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/records", Handle: h.Guard.RequireSession(h.listRecords)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/records/query", Handle: h.Guard.RequireSession(h.queryRecords)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/records/batch-patch", Handle: h.Guard.RequireActiveSession(h.batchPatchRecords)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/records", Handle: h.Guard.RequireActiveSession(h.createRecord)},
		{Method: http.MethodPatch, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/records/{recordId}", Handle: h.Guard.RequireActiveSession(h.patchRecord)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/records/{recordId}", Handle: h.Guard.RequireActiveSession(h.deleteRecord)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/records/{recordId}/doc", Handle: h.Guard.RequireSession(h.getRecordDoc)},
		{Method: http.MethodPut, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/records/{recordId}/doc", Handle: h.Guard.RequireActiveSession(h.saveRecordDoc)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/records/{recordId}/comments", Handle: h.Guard.RequireSession(h.listComments)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/records/{recordId}/comments", Handle: h.Guard.RequireActiveSession(h.addComment)},
		{Method: http.MethodGet, Path: "/api/v1/bitable/forms/{formToken}", Handle: h.Guard.Optional(h.getForm)},
		{Method: http.MethodPost, Path: "/api/v1/bitable/forms/{formToken}/submit", Handle: h.Guard.Optional(h.submitForm)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/automations", Handle: h.Guard.RequireSession(h.listAutomations)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/automations", Handle: h.Guard.RequireActiveSession(h.createAutomation)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/automations/{ruleId}", Handle: h.Guard.RequireActiveSession(h.deleteAutomation)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/automations/{ruleId}/runs", Handle: h.Guard.RequireSession(h.listAutomationRuns)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/import", Handle: h.Guard.RequireActiveSession(h.importSpreadsheet)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable/tables/{tableId}/export.xlsx", Handle: h.Guard.RequireSession(h.exportTableXLSX)},
		{Method: http.MethodGet, Path: "/api/v1/calendar/events", Handle: h.Guard.RequireSession(h.listCalendarEvents)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "bitable"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h Handlers) actor(ctx context.Context, p access.Principal) api.Actor {
	super := false
	if h.PermCheck != nil && p.AccountID != "" && !p.IsScopedToken() {
		if ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.spaces.override-acl"); err == nil && ok {
			super = true
		}
	}
	var scopes map[string]struct{}
	if p.IsScopedToken() {
		scopes = make(map[string]struct{})
		for _, s := range p.Scopes() {
			scopes[s] = struct{}{}
		}
	}
	var allowedSpace map[string]struct{}
	if ids := p.AllowedSpaceIDs(); len(ids) > 0 {
		allowedSpace = make(map[string]struct{}, len(ids))
		for _, id := range ids {
			allowedSpace[id] = struct{}{}
		}
	}
	return api.Actor{
		AccountID:    p.AccountID,
		SuperAdmin:   super,
		Scopes:       scopes,
		AllowedSpace: allowedSpace,
	}
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	var ce api.ConflictError
	if errors.As(err, &ce) {
		params := map[string]any{
			"expectedVersion": ce.ExpectedVersion,
			"currentVersion":  ce.CurrentVersion,
			"currentCells":    ce.CurrentCells,
		}
		if ce.UpdatedBy != "" {
			params["updatedBy"] = ce.UpdatedBy
		}
		if ce.UpdatedAt > 0 {
			params["updatedAt"] = fmtTime(ce.UpdatedAt)
		}
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusConflict, "bitable.conflict", params)
		return
	}
	status := http.StatusInternalServerError
	code := "bitable.internal_error"
	switch {
	case errors.Is(err, api.ErrNotFound):
		status = http.StatusNotFound
		code = "bitable.not_found"
	case errors.Is(err, api.ErrForbidden):
		status = http.StatusForbidden
		code = "bitable.forbidden"
	case errors.Is(err, api.ErrInvalidInput), errors.Is(err, api.ErrFormulaCycle):
		status = http.StatusUnprocessableEntity
		code = "bitable.invalid_input"
	case errors.Is(err, api.ErrConflict):
		status = http.StatusConflict
		code = "bitable.conflict"
	case errors.Is(err, api.ErrUnavailable):
		status = http.StatusServiceUnavailable
		code = "bitable.unavailable"
	}
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

type tableDTO struct {
	TableID     string `json:"tableId"`
	SpaceID     string `json:"spaceId"`
	NodeID      string `json:"nodeId"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	OrderIndex  int    `json:"orderIndex"`
	CreatedBy   string `json:"createdBy,omitempty"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type fieldDTO struct {
	FieldID    string         `json:"fieldId"`
	TableID    string         `json:"tableId"`
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	Primary    bool           `json:"primary,omitempty"`
	Width      int            `json:"width"`
	OrderIndex int            `json:"orderIndex"`
	Config     map[string]any `json:"config"`
	CreatedAt  string         `json:"createdAt"`
	UpdatedAt  string         `json:"updatedAt"`
}

type viewDTO struct {
	ViewID     string         `json:"viewId"`
	TableID    string         `json:"tableId"`
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	OrderIndex int            `json:"orderIndex"`
	FormToken  string         `json:"formToken,omitempty"`
	FormPublic bool           `json:"formPublic,omitempty"`
	Config     map[string]any `json:"config"`
	CreatedAt  string         `json:"createdAt"`
	UpdatedAt  string         `json:"updatedAt"`
}

type recordDTO struct {
	RecordID          string         `json:"recordId"`
	TableID           string         `json:"tableId"`
	PageNodeID        string         `json:"pageNodeId,omitempty"`
	DocRoomKey        string         `json:"docRoomKey,omitempty"`
	HasDocBody        bool           `json:"hasDocBody,omitempty"`
	DocPreviewSnippet string         `json:"docPreviewSnippet,omitempty"`
	DocUpdatedAt      string         `json:"docUpdatedAt,omitempty"`
	Cells             map[string]any `json:"cells"`
	Computed          map[string]any `json:"computed,omitempty"`
	SortRank          string         `json:"sortRank,omitempty"`
	Version           int64          `json:"version"`
	SubmittedByFormID string         `json:"submittedByFormId,omitempty"`
	CreatedBy         string         `json:"createdBy,omitempty"`
	UpdatedBy         string         `json:"updatedBy,omitempty"`
	CreatedAt         string         `json:"createdAt"`
	UpdatedAt         string         `json:"updatedAt"`
}

type commentDTO struct {
	CommentID       string `json:"commentId"`
	RecordID        string `json:"recordId"`
	AuthorAccountID string `json:"authorAccountId"`
	Body            string `json:"body"`
	CreatedAt       string `json:"createdAt"`
}

func toTableDTO(t api.BaseTable) tableDTO {
	return tableDTO{
		TableID:     t.TableID,
		SpaceID:     t.SpaceID,
		NodeID:      t.NodeID,
		Name:        t.Name,
		Description: t.Description,
		Icon:        t.Icon,
		OrderIndex:  t.OrderIndex,
		CreatedBy:   t.CreatedBy,
		CreatedAt:   fmtTime(t.CreatedAt),
		UpdatedAt:   fmtTime(t.UpdatedAt),
	}
}

func toFieldDTO(f api.BaseField) fieldDTO {
	return fieldDTO{
		FieldID:    f.FieldID,
		TableID:    f.TableID,
		Name:       f.Name,
		Type:       f.Type,
		Primary:    f.Primary,
		Width:      f.Width,
		OrderIndex: f.OrderIndex,
		Config:     f.Config,
		CreatedAt:  fmtTime(f.CreatedAt),
		UpdatedAt:  fmtTime(f.UpdatedAt),
	}
}

func toViewDTO(v api.BaseView) viewDTO {
	return viewDTO{
		ViewID:     v.ViewID,
		TableID:    v.TableID,
		Name:       v.Name,
		Type:       v.Type,
		OrderIndex: v.OrderIndex,
		FormToken:  v.FormToken,
		FormPublic: v.FormPublic,
		Config:     v.Config,
		CreatedAt:  fmtTime(v.CreatedAt),
		UpdatedAt:  fmtTime(v.UpdatedAt),
	}
}

func toRecordDTO(rec api.BaseRecord) recordDTO {
	return recordDTO{
		RecordID:          rec.RecordID,
		TableID:           rec.TableID,
		PageNodeID:        rec.PageNodeID,
		DocRoomKey:        rec.DocRoomKey,
		HasDocBody:        rec.HasDocBody,
		DocPreviewSnippet: rec.DocPreviewSnippet,
		DocUpdatedAt:      fmtTime(rec.DocUpdatedAt),
		Cells:             rec.Cells,
		Computed:          rec.Computed,
		SortRank:          rec.SortRank,
		Version:           rec.Version,
		SubmittedByFormID: rec.SubmittedByFormID,
		CreatedBy:         rec.CreatedBy,
		UpdatedBy:         rec.UpdatedBy,
		CreatedAt:         fmtTime(rec.CreatedAt),
		UpdatedAt:         fmtTime(rec.UpdatedAt),
	}
}

func (h Handlers) getSnapshot(w http.ResponseWriter, r *http.Request, p access.Principal) {
	snap, err := h.Store.GetBaseSnapshot(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	tables := make([]tableDTO, 0, len(snap.Tables))
	for _, t := range snap.Tables {
		tables = append(tables, toTableDTO(t))
	}
	fields := make([]fieldDTO, 0, len(snap.Fields))
	for _, f := range snap.Fields {
		fields = append(fields, toFieldDTO(f))
	}
	views := make([]viewDTO, 0, len(snap.Views))
	for _, v := range snap.Views {
		views = append(views, toViewDTO(v))
	}
	h.Responder.OK(w, r, map[string]any{
		"spaceId": snap.SpaceID,
		"nodeId":  snap.NodeID,
		"tables":  tables,
		"fields":  fields,
		"views":   views,
	})
}

func (h Handlers) createTable(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
		Icon        string `json:"icon,omitempty"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	tbl, err := h.Store.CreateTable(r.Context(), api.CreateTableInput{
		SpaceID:     r.PathValue("spaceId"),
		NodeID:      r.PathValue("nodeId"),
		Name:        body.Name,
		Description: body.Description,
		Icon:        body.Icon,
		Actor:       h.actor(r.Context(), p),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toTableDTO(tbl))
}

func (h Handlers) deleteTable(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if err := h.Store.DeleteTable(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), r.PathValue("tableId"), h.actor(r.Context(), p)); err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) createField(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body struct {
		Name       string         `json:"name"`
		Type       string         `json:"type"`
		Width      int            `json:"width,omitempty"`
		OrderIndex int            `json:"orderIndex,omitempty"`
		Config     map[string]any `json:"config,omitempty"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	f, err := h.Store.CreateField(r.Context(), api.CreateFieldInput{
		SpaceID:    r.PathValue("spaceId"),
		NodeID:     r.PathValue("nodeId"),
		TableID:    r.PathValue("tableId"),
		Name:       body.Name,
		Type:       body.Type,
		Width:      body.Width,
		OrderIndex: body.OrderIndex,
		Config:     body.Config,
		Actor:      h.actor(r.Context(), p),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toFieldDTO(f))
}

func (h Handlers) updateField(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body struct {
		Name       *string        `json:"name,omitempty"`
		Width      *int           `json:"width,omitempty"`
		OrderIndex *int           `json:"orderIndex,omitempty"`
		Config     map[string]any `json:"config,omitempty"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	f, err := h.Store.UpdateField(r.Context(), api.UpdateFieldInput{
		SpaceID:    r.PathValue("spaceId"),
		NodeID:     r.PathValue("nodeId"),
		FieldID:    r.PathValue("fieldId"),
		Name:       body.Name,
		Width:      body.Width,
		OrderIndex: body.OrderIndex,
		Config:     body.Config,
		HasConfig:  body.Config != nil,
		Actor:      h.actor(r.Context(), p),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toFieldDTO(f))
}

func (h Handlers) deleteField(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if err := h.Store.DeleteField(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), r.PathValue("fieldId"), h.actor(r.Context(), p)); err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) createView(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body struct {
		Name       string         `json:"name"`
		Type       string         `json:"type"`
		FormPublic bool           `json:"formPublic,omitempty"`
		Config     map[string]any `json:"config,omitempty"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	v, err := h.Store.CreateView(r.Context(), api.CreateViewInput{
		SpaceID:    r.PathValue("spaceId"),
		NodeID:     r.PathValue("nodeId"),
		TableID:    r.PathValue("tableId"),
		Name:       body.Name,
		Type:       body.Type,
		FormPublic: body.FormPublic,
		Config:     body.Config,
		Actor:      h.actor(r.Context(), p),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toViewDTO(v))
}

func (h Handlers) updateView(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body struct {
		Name       *string        `json:"name,omitempty"`
		FormPublic *bool          `json:"formPublic,omitempty"`
		Config     map[string]any `json:"config,omitempty"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	v, err := h.Store.UpdateView(r.Context(), api.UpdateViewInput{
		SpaceID:    r.PathValue("spaceId"),
		NodeID:     r.PathValue("nodeId"),
		ViewID:     r.PathValue("viewId"),
		Name:       body.Name,
		FormPublic: body.FormPublic,
		Config:     body.Config,
		HasConfig:  body.Config != nil,
		Actor:      h.actor(r.Context(), p),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toViewDTO(v))
}

func (h Handlers) deleteView(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if err := h.Store.DeleteView(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), r.PathValue("viewId"), h.actor(r.Context(), p)); err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) listRecords(w http.ResponseWriter, r *http.Request, p access.Principal) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	res, err := h.Store.ListRecords(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), r.PathValue("tableId"), h.actor(r.Context(), p), page, pageSize)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	items := make([]recordDTO, 0, len(res.Items))
	for _, rec := range res.Items {
		items = append(items, toRecordDTO(rec))
	}
	h.Responder.OK(w, r, map[string]any{
		"items":    items,
		"total":    res.Total,
		"page":     res.Page,
		"pageSize": res.PageSize,
	})
}

func (h Handlers) createRecord(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body struct {
		Cells      map[string]any `json:"cells"`
		PageNodeID string         `json:"pageNodeId,omitempty"`
		SortRank   string         `json:"sortRank,omitempty"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	rec, err := h.Store.CreateRecord(r.Context(), api.CreateRecordInput{
		SpaceID:    r.PathValue("spaceId"),
		NodeID:     r.PathValue("nodeId"),
		TableID:    r.PathValue("tableId"),
		PageNodeID: body.PageNodeID,
		Cells:      body.Cells,
		SortRank:   body.SortRank,
		Actor:      h.actor(r.Context(), p),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toRecordDTO(rec))
}

func (h Handlers) patchRecord(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body struct {
		Cells           map[string]any `json:"cells"`
		BaseCells       map[string]any `json:"baseCells,omitempty"`
		PageNodeID      *string        `json:"pageNodeId,omitempty"`
		SortRank        *string        `json:"sortRank,omitempty"`
		ExpectedVersion *int64         `json:"expectedVersion,omitempty"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	rec, err := h.Store.PatchRecordCells(r.Context(), api.PatchRecordCellsInput{
		SpaceID:         r.PathValue("spaceId"),
		NodeID:          r.PathValue("nodeId"),
		TableID:         r.PathValue("tableId"),
		RecordID:        r.PathValue("recordId"),
		PageNodeID:      body.PageNodeID,
		Cells:           body.Cells,
		BaseCells:       body.BaseCells,
		SortRank:        body.SortRank,
		ExpectedVersion: body.ExpectedVersion,
		Actor:           h.actor(r.Context(), p),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toRecordDTO(rec))
}

func (h Handlers) deleteRecord(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if err := h.Store.DeleteRecord(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), r.PathValue("tableId"), r.PathValue("recordId"), h.actor(r.Context(), p)); err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) listComments(w http.ResponseWriter, r *http.Request, p access.Principal) {
	items, err := h.Store.ListRecordComments(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), r.PathValue("tableId"), r.PathValue("recordId"), h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	out := make([]commentDTO, 0, len(items))
	for _, c := range items {
		out = append(out, commentDTO{
			CommentID:       c.CommentID,
			RecordID:        c.RecordID,
			AuthorAccountID: c.AuthorAccountID,
			Body:            c.Body,
			CreatedAt:       fmtTime(c.CreatedAt),
		})
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) addComment(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body struct {
		Body string `json:"body"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	c, err := h.Store.AddRecordComment(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), r.PathValue("tableId"), r.PathValue("recordId"), body.Body, h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, commentDTO{
		CommentID:       c.CommentID,
		RecordID:        c.RecordID,
		AuthorAccountID: c.AuthorAccountID,
		Body:            c.Body,
		CreatedAt:       fmtTime(c.CreatedAt),
	})
}

func (h Handlers) getForm(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	var actorPtr *api.Actor
	if p != nil && strings.TrimSpace(p.AccountID) != "" {
		a := h.actor(r.Context(), *p)
		actorPtr = &a
	}
	form, err := h.Store.GetFormByToken(r.Context(), r.PathValue("formToken"), actorPtr)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	fields := make([]fieldDTO, 0, len(form.Fields))
	for _, f := range form.Fields {
		fields = append(fields, toFieldDTO(f))
	}
	h.Responder.OK(w, r, map[string]any{
		"formToken":   form.FormToken,
		"viewId":      form.ViewID,
		"tableId":     form.TableID,
		"title":       form.Title,
		"description": form.Description,
		"fields":      fields,
		"config":      form.Config,
	})
}

func (h Handlers) submitForm(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	var body struct {
		Cells map[string]any `json:"cells"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	var actorPtr *api.Actor
	if p != nil && strings.TrimSpace(p.AccountID) != "" {
		a := h.actor(r.Context(), *p)
		actorPtr = &a
	}
	rec, err := h.Store.SubmitFormByToken(r.Context(), r.PathValue("formToken"), body.Cells, actorPtr)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, map[string]any{
		"recordId":  rec.RecordID,
		"createdAt": fmtTime(rec.CreatedAt),
	})
}

func (h Handlers) listAutomations(w http.ResponseWriter, r *http.Request, p access.Principal) {
	items, err := h.Store.ListAutomations(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), r.PathValue("tableId"), h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]any{
			"ruleId":        it.RuleID,
			"tableId":       it.TableID,
			"name":          it.Name,
			"enabled":       it.Enabled,
			"triggerType":   it.TriggerType,
			"triggerConfig": it.TriggerConfig,
			"actionType":    it.ActionType,
			"actionConfig":  it.ActionConfig,
			"runCount":      it.RunCount,
			"lastRunAt":     fmtTime(it.LastRunAt),
			"createdAt":     fmtTime(it.CreatedAt),
		})
	}
	h.Responder.OK(w, r, map[string]any{"items": out})
}

func (h Handlers) createAutomation(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body struct {
		Name          string         `json:"name"`
		Enabled       *bool          `json:"enabled,omitempty"`
		TriggerType   string         `json:"triggerType"`
		TriggerConfig map[string]any `json:"triggerConfig,omitempty"`
		ActionType    string         `json:"actionType"`
		ActionConfig  map[string]any `json:"actionConfig,omitempty"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	rule, err := h.Store.CreateAutomation(r.Context(), api.CreateAutomationInput{
		SpaceID:       r.PathValue("spaceId"),
		NodeID:        r.PathValue("nodeId"),
		TableID:       r.PathValue("tableId"),
		Name:          body.Name,
		Enabled:       enabled,
		TriggerType:   body.TriggerType,
		TriggerConfig: body.TriggerConfig,
		ActionType:    body.ActionType,
		ActionConfig:  body.ActionConfig,
		Actor:         h.actor(r.Context(), p),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, map[string]any{
		"ruleId":        rule.RuleID,
		"tableId":       rule.TableID,
		"name":          rule.Name,
		"enabled":       rule.Enabled,
		"triggerType":   rule.TriggerType,
		"triggerConfig": rule.TriggerConfig,
		"actionType":    rule.ActionType,
		"actionConfig":  rule.ActionConfig,
		"createdAt":     fmtTime(rule.CreatedAt),
	})
}

func (h Handlers) deleteAutomation(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if err := h.Store.DeleteAutomation(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), r.PathValue("ruleId"), h.actor(r.Context(), p)); err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) listAutomationRuns(w http.ResponseWriter, r *http.Request, p access.Principal) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	runs, err := h.Store.ListAutomationRuns(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), r.PathValue("ruleId"), h.actor(r.Context(), p), limit)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(runs))
	for _, run := range runs {
		out = append(out, map[string]any{
			"runId":     run.RunID,
			"ruleId":    run.RuleID,
			"tableId":   run.TableID,
			"recordId":  run.RecordID,
			"status":    run.Status,
			"depth":     run.Depth,
			"summary":   run.Summary,
			"createdAt": fmtTime(run.CreatedAt),
		})
	}
	h.Responder.OK(w, r, map[string]any{"items": out})
}

func (h Handlers) importSpreadsheet(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var raw []byte
	var tableName, fileName string
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			h.writeErr(w, r, api.ErrInvalidInput)
			return
		}
		tableName = r.FormValue("tableName")
		f, hdr, err := r.FormFile("file")
		if err != nil {
			h.writeErr(w, r, api.ErrInvalidInput)
			return
		}
		defer func() { _ = f.Close() }()
		fileName = hdr.Filename
		raw, err = io.ReadAll(io.LimitReader(f, 16<<20))
		if err != nil {
			h.writeErr(w, r, api.ErrInvalidInput)
			return
		}
	} else {
		var body struct {
			TableName     string `json:"tableName"`
			FileName      string `json:"fileName"`
			ContentBase64 string `json:"contentBase64"`
			CSVText       string `json:"csvText"`
		}
		if !h.Responder.Decode(w, r, &body) {
			return
		}
		tableName = body.TableName
		fileName = body.FileName
		if body.ContentBase64 != "" {
			decoded, err := base64.StdEncoding.DecodeString(body.ContentBase64)
			if err != nil {
				h.writeErr(w, r, api.ErrInvalidInput)
				return
			}
			raw = decoded
		} else {
			raw = []byte(body.CSVText)
			if fileName == "" {
				fileName = "import.csv"
			}
		}
	}
	res, err := h.Store.ImportSpreadsheet(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), tableName, fileName, raw, h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, map[string]any{
		"table":        toTableDTO(res.Table),
		"fieldCount":   res.FieldCount,
		"importedRows": res.ImportedRows,
	})
}

func (h Handlers) exportTableXLSX(w http.ResponseWriter, r *http.Request, p access.Principal) {
	data, filename, err := h.Store.ExportTableXLSX(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), r.PathValue("tableId"), h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h Handlers) listCalendarEvents(w http.ResponseWriter, r *http.Request, p access.Principal) {
	q := r.URL.Query()
	var spaceIDs []string
	if raw := strings.TrimSpace(q.Get("spaceIds")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if s := strings.TrimSpace(part); s != "" {
				spaceIDs = append(spaceIDs, s)
			}
		}
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	events, err := h.Store.ListCalendarEvents(r.Context(), h.actor(r.Context(), p), spaceIDs, strings.TrimSpace(q.Get("from")), strings.TrimSpace(q.Get("to")), limit)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(events))
	for _, ev := range events {
		out = append(out, map[string]any{
			"eventId":  ev.EventID,
			"source":   ev.Source,
			"spaceId":  ev.SpaceID,
			"nodeId":   ev.NodeID,
			"tableId":  ev.TableID,
			"recordId": ev.RecordID,
			"fieldId":  ev.FieldID,
			"title":    ev.Title,
			"startAt":  ev.StartAt,
			"endAt":    ev.EndAt,
			"status":   ev.Status,
			"color":    ev.Color,
		})
	}
	h.Responder.OK(w, r, map[string]any{"items": out})
}

func (h Handlers) queryRecords(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body struct {
		ViewID       string               `json:"viewId"`
		FilterGroup  *api.ViewFilterGroup `json:"filterGroup"`
		Sorts        []api.ViewSortRule   `json:"sorts"`
		GroupBy      []string             `json:"groupBy"`
		Aggregations map[string]string    `json:"aggregations"`
		Page         int                  `json:"page"`
		PageSize     int                  `json:"pageSize"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	res, err := h.Store.QueryRecords(r.Context(), api.QueryRecordsInput{
		SpaceID:      r.PathValue("spaceId"),
		NodeID:       r.PathValue("nodeId"),
		TableID:      r.PathValue("tableId"),
		ViewID:       body.ViewID,
		FilterGroup:  body.FilterGroup,
		Sorts:        body.Sorts,
		GroupBy:      body.GroupBy,
		Aggregations: body.Aggregations,
		Page:         body.Page,
		PageSize:     body.PageSize,
		Actor:        h.actor(r.Context(), p),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	items := make([]recordDTO, 0, len(res.Items))
	for _, rec := range res.Items {
		items = append(items, toRecordDTO(rec))
	}
	h.Responder.OK(w, r, map[string]any{
		"items":        items,
		"total":        res.Total,
		"page":         res.Page,
		"pageSize":     res.PageSize,
		"groups":       res.Groups,
		"aggregations": res.Aggregations,
	})
}

func (h Handlers) batchPatchRecords(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body struct {
		Patches []api.RecordCellPatch `json:"patches"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	recs, err := h.Store.BatchPatchRecords(r.Context(), api.BatchPatchRecordsInput{
		SpaceID: r.PathValue("spaceId"),
		NodeID:  r.PathValue("nodeId"),
		TableID: r.PathValue("tableId"),
		Patches: body.Patches,
		Actor:   h.actor(r.Context(), p),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	items := make([]recordDTO, 0, len(recs))
	for _, rec := range recs {
		items = append(items, toRecordDTO(rec))
	}
	h.Responder.OK(w, r, map[string]any{"items": items})
}

func (h Handlers) getRecordDoc(w http.ResponseWriter, r *http.Request, p access.Principal) {
	doc, err := h.Store.GetRecordDoc(
		r.Context(),
		r.PathValue("spaceId"),
		r.PathValue("nodeId"),
		r.PathValue("tableId"),
		r.PathValue("recordId"),
		h.actor(r.Context(), p),
	)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"recordId":  doc.RecordID,
		"tableId":   doc.TableID,
		"spaceId":   doc.SpaceID,
		"nodeId":    doc.NodeID,
		"roomKey":   doc.RoomKey,
		"docJson":   doc.DocJSON,
		"plainText": doc.PlainText,
		"updatedBy": doc.UpdatedBy,
		"updatedAt": fmtTime(doc.UpdatedAt),
	})
}

func (h Handlers) saveRecordDoc(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body struct {
		DocJSON   map[string]any `json:"docJson"`
		PlainText string         `json:"plainText"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	doc, err := h.Store.SaveRecordDoc(
		r.Context(),
		r.PathValue("spaceId"),
		r.PathValue("nodeId"),
		r.PathValue("tableId"),
		r.PathValue("recordId"),
		body.DocJSON,
		body.PlainText,
		h.actor(r.Context(), p),
	)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"recordId":  doc.RecordID,
		"tableId":   doc.TableID,
		"spaceId":   doc.SpaceID,
		"nodeId":    doc.NodeID,
		"roomKey":   doc.RoomKey,
		"docJson":   doc.DocJSON,
		"plainText": doc.PlainText,
		"updatedBy": doc.UpdatedBy,
		"updatedAt": fmtTime(doc.UpdatedAt),
	})
}
