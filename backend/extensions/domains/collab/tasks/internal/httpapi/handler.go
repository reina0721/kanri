package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/tasks/api"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/tasks/internal/locales"
)

type Guard interface {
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
		{Method: http.MethodGet, Path: "/api/v1/me/tasks", Handle: h.Guard.RequireSession(h.listMyTasks)},
		{Method: http.MethodPost, Path: "/api/v1/tasks", Handle: h.Guard.RequireActiveSession(h.createTask)},
		{Method: http.MethodPatch, Path: "/api/v1/tasks/{taskId}", Handle: h.Guard.RequireActiveSession(h.updateTask)},
		{Method: http.MethodDelete, Path: "/api/v1/tasks/{taskId}", Handle: h.Guard.RequireActiveSession(h.deleteTask)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/doc-tasks/sync", Handle: h.Guard.RequireActiveSession(h.syncDocTasks)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "tasks"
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
	return api.Actor{AccountID: p.AccountID, SuperAdmin: super}
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	code := "tasks.internal_error"
	switch {
	case errors.Is(err, api.ErrNotFound):
		status = http.StatusNotFound
		code = "tasks.not_found"
	case errors.Is(err, api.ErrForbidden):
		status = http.StatusForbidden
		code = "tasks.forbidden"
	case errors.Is(err, api.ErrInvalidInput):
		status = http.StatusUnprocessableEntity
		code = "tasks.invalid_input"
	case errors.Is(err, api.ErrUnavailable):
		status = http.StatusServiceUnavailable
		code = "tasks.unavailable"
	}
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func parseTimePtr(raw *string) (*int64, bool) {
	if raw == nil {
		return nil, false
	}
	if *raw == "" {
		return nil, true
	}
	t, err := time.Parse(time.RFC3339, *raw)
	if err != nil {
		t, err = time.Parse("2006-01-02", *raw)
		if err != nil {
			return nil, false
		}
	}
	ms := t.UTC().UnixMilli()
	return &ms, true
}

type taskDTO struct {
	TaskID           string   `json:"taskId"`
	Title            string   `json:"title"`
	Description      string   `json:"description,omitempty"`
	Status           string   `json:"status"`
	Priority         string   `json:"priority"`
	CreatorAccountID string   `json:"creatorAccountId"`
	AssigneeIDs      []string `json:"assigneeIds"`
	DueAt            string   `json:"dueAt,omitempty"`
	CompletedAt      string   `json:"completedAt,omitempty"`
	SourceSpaceID    string   `json:"sourceSpaceId,omitempty"`
	SourceNodeID     string   `json:"sourceNodeId,omitempty"`
	SourceBlockRef   string   `json:"sourceBlockRef,omitempty"`
	CreatedAt        string   `json:"createdAt"`
	UpdatedAt        string   `json:"updatedAt"`
}

func toTaskDTO(t api.Task) taskDTO {
	var due, comp string
	if t.DueAt != nil {
		due = fmtTime(*t.DueAt)
	}
	if t.CompletedAt != nil {
		comp = fmtTime(*t.CompletedAt)
	}
	return taskDTO{
		TaskID:           t.TaskID,
		Title:            t.Title,
		Description:      t.Description,
		Status:           t.Status,
		Priority:         t.Priority,
		CreatorAccountID: t.CreatorAccountID,
		AssigneeIDs:      t.AssigneeIDs,
		DueAt:            due,
		CompletedAt:      comp,
		SourceSpaceID:    t.SourceSpaceID,
		SourceNodeID:     t.SourceNodeID,
		SourceBlockRef:   t.SourceBlockRef,
		CreatedAt:        fmtTime(t.CreatedAt),
		UpdatedAt:        fmtTime(t.UpdatedAt),
	}
}

func (h Handlers) enforcePAT(w http.ResponseWriter, r *http.Request, p access.Principal, spaceID string, write bool) bool {
	if !p.IsScopedToken() {
		return true
	}
	if spaceID != "" && !p.SpaceAllowed(spaceID) {
		h.writeErr(w, r, api.ErrForbidden)
		return false
	}
	if write {
		if !p.HasScope("tasks:write") && !p.HasScope("nodes:write") {
			h.writeErr(w, r, api.ErrForbidden)
			return false
		}
		return true
	}
	if !p.HasScope("tasks:read") && !p.HasScope("tasks:write") && !p.HasScope("nodes:read") && !p.HasScope("nodes:write") {
		h.writeErr(w, r, api.ErrForbidden)
		return false
	}
	return true
}

func (h Handlers) listMyTasks(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.enforcePAT(w, r, p, "", false) {
		return
	}
	items, err := h.Store.ListMyTasks(r.Context(), r.URL.Query().Get("scope"), r.URL.Query().Get("status"), h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	out := make([]taskDTO, 0, len(items))
	for _, it := range items {
		out = append(out, toTaskDTO(it))
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) createTask(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body struct {
		Title          string   `json:"title"`
		Description    string   `json:"description,omitempty"`
		Priority       string   `json:"priority,omitempty"`
		AssigneeIDs    []string `json:"assigneeIds,omitempty"`
		DueAt          *string  `json:"dueAt,omitempty"`
		SourceSpaceID  string   `json:"sourceSpaceId,omitempty"`
		SourceNodeID   string   `json:"sourceNodeId,omitempty"`
		SourceBlockRef string   `json:"sourceBlockRef,omitempty"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	if !h.enforcePAT(w, r, p, body.SourceSpaceID, true) {
		return
	}
	dueMs, _ := parseTimePtr(body.DueAt)
	created, err := h.Store.CreateTask(r.Context(), api.CreateTaskInput{
		Title:          body.Title,
		Description:    body.Description,
		Priority:       body.Priority,
		AssigneeIDs:    body.AssigneeIDs,
		DueAt:          dueMs,
		SourceSpaceID:  body.SourceSpaceID,
		SourceNodeID:   body.SourceNodeID,
		SourceBlockRef: body.SourceBlockRef,
		Actor:          h.actor(r.Context(), p),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toTaskDTO(created))
}

func (h Handlers) updateTask(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.enforcePAT(w, r, p, "", true) {
		return
	}
	var body struct {
		Title       *string  `json:"title,omitempty"`
		Description *string  `json:"description,omitempty"`
		Status      *string  `json:"status,omitempty"`
		Priority    *string  `json:"priority,omitempty"`
		AssigneeIDs []string `json:"assigneeIds,omitempty"`
		DueAt       *string  `json:"dueAt,omitempty"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	dueMs, hasDue := parseTimePtr(body.DueAt)
	updated, err := h.Store.UpdateTask(r.Context(), api.UpdateTaskInput{
		TaskID:       r.PathValue("taskId"),
		Title:        body.Title,
		Description:  body.Description,
		Status:       body.Status,
		Priority:     body.Priority,
		AssigneeIDs:  body.AssigneeIDs,
		HasAssignees: body.AssigneeIDs != nil,
		DueAt:        dueMs,
		HasDueAt:     hasDue,
		Actor:        h.actor(r.Context(), p),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toTaskDTO(updated))
}

func (h Handlers) deleteTask(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.enforcePAT(w, r, p, "", true) {
		return
	}
	if err := h.Store.DeleteTask(r.Context(), r.PathValue("taskId"), h.actor(r.Context(), p)); err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) syncDocTasks(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := r.PathValue("spaceId")
	if !h.enforcePAT(w, r, p, spaceID, true) {
		return
	}
	var body struct {
		Items []struct {
			BlockRef    string   `json:"blockRef"`
			Title       string   `json:"title"`
			Checked     bool     `json:"checked"`
			AssigneeIDs []string `json:"assigneeIds,omitempty"`
		} `json:"items"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	inItems := make([]api.DocCheckboxItem, 0, len(body.Items))
	for _, it := range body.Items {
		inItems = append(inItems, api.DocCheckboxItem{
			BlockRef:    it.BlockRef,
			Title:       it.Title,
			Checked:     it.Checked,
			AssigneeIDs: it.AssigneeIDs,
		})
	}
	items, err := h.Store.SyncDocTasks(r.Context(), r.PathValue("spaceId"), r.PathValue("nodeId"), inItems, h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	out := make([]taskDTO, 0, len(items))
	for _, it := range items {
		out = append(out, toTaskDTO(it))
	}
	h.Responder.OK(w, r, out)
}
