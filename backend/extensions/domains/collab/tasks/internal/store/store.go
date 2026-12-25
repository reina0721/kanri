package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/tasks/api"
)

const (
	OwnerID    = "domains.tasks"
	colTasks   = "collab_tasks"
	capPreview = "preview"
	capEdit    = "edit"
)

type NodeMeta = struct {
	Exists      bool
	SpaceID     string
	NodeID      string
	Kind        string
	AncestorIDs []string
}

type NodeLookup interface {
	LookupSpace(ctx context.Context, spaceID string) (exists bool, err error)
	LookupNode(ctx context.Context, spaceID, nodeID string) (NodeMeta, error)
}

type EvaluateInput = struct {
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	AccountID   string
	SuperAdmin  bool
}

type Decision = struct {
	Capabilities []string
	TraverseOnly bool
}

type ACLEvaluator interface {
	Evaluate(ctx context.Context, in EvaluateInput) (Decision, error)
}

type taskDoc struct {
	TaskID           string   `ds:"taskId"`
	Title            string   `ds:"title"`
	Description      string   `ds:"description,omitempty"`
	Status           string   `ds:"status"`
	Priority         string   `ds:"priority"`
	CreatorAccountID string   `ds:"creatorAccountId"`
	AssigneeIDs      []string `ds:"assigneeIds"`
	DueAt            *int64   `ds:"dueAt,omitempty"`
	CompletedAt      *int64   `ds:"completedAt,omitempty"`
	SourceSpaceID    string   `ds:"sourceSpaceId,omitempty"`
	SourceNodeID     string   `ds:"sourceNodeId,omitempty"`
	SourceBlockRef   string   `ds:"sourceBlockRef,omitempty"`
	CreatedAt        int64    `ds:"createdAt"`
	UpdatedAt        int64    `ds:"updatedAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "collab",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colTasks},
		Order:       55,
	}.WithSchemas(Schemas(), nil)
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colTasks,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_collab_task_id", Keys: []datastore.IndexKey{{Field: "taskId"}}, Unique: true},
				{Name: "idx_collab_tasks_creator", Keys: []datastore.IndexKey{{Field: "creatorAccountId"}, {Field: "createdAt"}}},
				{Name: "idx_collab_tasks_source_doc", Keys: []datastore.IndexKey{{Field: "sourceSpaceId"}, {Field: "sourceNodeId"}}},
			},
		},
	}
}

type Deps struct {
	Handle     datastore.Handle
	NodeLookup NodeLookup
	ACL        ACLEvaluator
	Realtime   realtime.Publisher
	Clock      clock.Source
}

type Store struct {
	handle     datastore.Handle
	nodeLookup NodeLookup
	acl        ACLEvaluator
	realtime   realtime.Publisher
	clock      clock.Source
}

func New(d Deps) *Store {
	return &Store{
		handle:     d.Handle,
		nodeLookup: d.NodeLookup,
		acl:        d.ACL,
		realtime:   d.Realtime,
		clock:      d.Clock,
	}
}

func (s *Store) ds() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func (s *Store) nowMillis() int64 {
	return clock.Now(s.clock).UTC().UnixMilli()
}

func newTaskID() string {
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "tsk_" + hex.EncodeToString([]byte(time.Now().UTC().Format("20060102150405.000")))
	}
	return "tsk_" + hex.EncodeToString(b[:])
}

func normalizePriority(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "p0", "p1", "p2":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "normal"
	}
}

func cleanAssignees(ids []string, fallback string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" && !slices.Contains(out, trimmed) {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 && strings.TrimSpace(fallback) != "" {
		out = append(out, strings.TrimSpace(fallback))
	}
	return out
}

func toTask(d taskDoc) api.Task {
	ass := d.AssigneeIDs
	if ass == nil {
		ass = []string{}
	}
	return api.Task{
		TaskID:           d.TaskID,
		Title:            d.Title,
		Description:      d.Description,
		Status:           d.Status,
		Priority:         d.Priority,
		CreatorAccountID: d.CreatorAccountID,
		AssigneeIDs:      ass,
		DueAt:            d.DueAt,
		CompletedAt:      d.CompletedAt,
		SourceSpaceID:    d.SourceSpaceID,
		SourceNodeID:     d.SourceNodeID,
		SourceBlockRef:   d.SourceBlockRef,
		CreatedAt:        d.CreatedAt,
		UpdatedAt:        d.UpdatedAt,
	}
}

func canAccessTask(d taskDoc, actor api.Actor) bool {
	if actor.SuperAdmin {
		return true
	}
	if d.CreatorAccountID == actor.AccountID {
		return true
	}
	return slices.Contains(d.AssigneeIDs, actor.AccountID)
}

func (s *Store) ListMyTasks(ctx context.Context, scope, status string, actor api.Actor) ([]api.Task, error) {
	if actor.AccountID == "" {
		return nil, api.ErrForbidden
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	var scopeFilter datastore.Filter
	switch scope {
	case "assigned":
		scopeFilter = datastore.ArrayContains("assigneeIds", actor.AccountID)
	case "created":
		scopeFilter = datastore.Eq("creatorAccountId", actor.AccountID)
	default:
		scopeFilter = datastore.Or(
			datastore.Eq("creatorAccountId", actor.AccountID),
			datastore.ArrayContains("assigneeIds", actor.AccountID),
		)
	}
	filter := scopeFilter
	if status == api.StatusOpen || status == api.StatusDone {
		filter = datastore.And(scopeFilter, datastore.Eq("status", status))
	}
	docs, err := datastore.FindAll[taskDoc](
		ctx,
		st.Collection(colTasks),
		filter,
		datastore.WithSort(datastore.Desc("updatedAt")),
		datastore.WithLimit(500),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.Task, 0, len(docs))
	for _, d := range docs {
		out = append(out, toTask(d))
	}
	return out, nil
}

func (s *Store) CreateTask(ctx context.Context, in api.CreateTaskInput) (api.Task, error) {
	if in.Actor.AccountID == "" {
		return api.Task{}, api.ErrForbidden
	}
	title := strings.TrimSpace(in.Title)
	if title == "" || utf8.RuneCountInString(title) > 240 {
		return api.Task{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.Task{}, err
	}
	now := s.nowMillis()
	doc := taskDoc{
		TaskID:           newTaskID(),
		Title:            title,
		Description:      strings.TrimSpace(in.Description),
		Status:           api.StatusOpen,
		Priority:         normalizePriority(in.Priority),
		CreatorAccountID: in.Actor.AccountID,
		AssigneeIDs:      cleanAssignees(in.AssigneeIDs, in.Actor.AccountID),
		DueAt:            in.DueAt,
		SourceSpaceID:    strings.TrimSpace(in.SourceSpaceID),
		SourceNodeID:     strings.TrimSpace(in.SourceNodeID),
		SourceBlockRef:   strings.TrimSpace(in.SourceBlockRef),
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := st.Collection(colTasks).Insert(ctx, doc); err != nil {
		return api.Task{}, err
	}
	return toTask(doc), nil
}

func (s *Store) UpdateTask(ctx context.Context, in api.UpdateTaskInput) (api.Task, error) {
	if in.Actor.AccountID == "" {
		return api.Task{}, api.ErrForbidden
	}
	st, err := s.ds()
	if err != nil {
		return api.Task{}, err
	}
	var existing taskDoc
	found, err := st.Collection(colTasks).FindOne(ctx, datastore.Eq("taskId", in.TaskID), &existing, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.Task{}, err
	}
	if !found {
		return api.Task{}, api.ErrNotFound
	}
	if !canAccessTask(existing, in.Actor) {
		return api.Task{}, api.ErrForbidden
	}
	now := s.nowMillis()
	upd := datastore.NewUpdate().Set("updatedAt", now)
	if in.Title != nil {
		t := strings.TrimSpace(*in.Title)
		if t == "" || utf8.RuneCountInString(t) > 240 {
			return api.Task{}, api.ErrInvalidInput
		}
		upd = upd.Set("title", t)
	}
	if in.Description != nil {
		upd = upd.Set("description", strings.TrimSpace(*in.Description))
	}
	if in.Priority != nil {
		upd = upd.Set("priority", normalizePriority(*in.Priority))
	}
	if in.Status != nil {
		stVal := strings.TrimSpace(*in.Status)
		if stVal != api.StatusOpen && stVal != api.StatusDone {
			return api.Task{}, api.ErrInvalidInput
		}
		upd = upd.Set("status", stVal)
		if stVal == api.StatusDone {
			upd = upd.Set("completedAt", now)
		} else {
			upd = upd.Unset("completedAt")
		}
	}
	if in.HasAssignees {
		upd = upd.Set("assigneeIds", cleanAssignees(in.AssigneeIDs, existing.CreatorAccountID))
	}
	if in.HasDueAt {
		if in.DueAt != nil {
			upd = upd.Set("dueAt", *in.DueAt)
		} else {
			upd = upd.Unset("dueAt")
		}
	}
	var updated taskDoc
	ok, err := st.Collection(colTasks).FindOneAndUpdate(ctx, datastore.Eq("taskId", in.TaskID), upd, &updated, datastore.WithReturnAfter(true))
	if err != nil {
		return api.Task{}, err
	}
	if !ok {
		return api.Task{}, api.ErrNotFound
	}
	// Bidirectional sync: if this task is linked to a Cloud Doc checkbox and its status changed,
	// broadcast doc.task.toggled to the live collaborative document room.
	if in.Status != nil && updated.SourceSpaceID != "" && updated.SourceNodeID != "" && updated.SourceBlockRef != "" && s.realtime != nil {
		if raw, mErr := json.Marshal(map[string]any{
			"taskId":   updated.TaskID,
			"blockRef": updated.SourceBlockRef,
			"checked":  updated.Status == api.StatusDone,
			"title":    updated.Title,
		}); mErr == nil {
			_ = realtime.PublishRoom(ctx, s.realtime, "doc:"+updated.SourceSpaceID+":"+updated.SourceNodeID, "doc.task.toggled", raw)
		}
	}
	return toTask(updated), nil
}

func (s *Store) DeleteTask(ctx context.Context, taskID string, actor api.Actor) error {
	if actor.AccountID == "" {
		return api.ErrForbidden
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	var existing taskDoc
	found, err := st.Collection(colTasks).FindOne(ctx, datastore.Eq("taskId", taskID), &existing, datastore.WithOnePrimaryRead())
	if err != nil {
		return err
	}
	if !found {
		return api.ErrNotFound
	}
	if !canAccessTask(existing, actor) {
		return api.ErrForbidden
	}
	_, err = st.Collection(colTasks).DeleteOne(ctx, datastore.Eq("taskId", taskID))
	return err
}

func (s *Store) SyncDocTasks(ctx context.Context, spaceID, nodeID string, items []api.DocCheckboxItem, actor api.Actor) ([]api.Task, error) {
	if actor.AccountID == "" {
		return nil, api.ErrForbidden
	}
	if s.nodeLookup != nil {
		meta, err := s.nodeLookup.LookupNode(ctx, spaceID, nodeID)
		if err != nil {
			return nil, err
		}
		if !meta.Exists {
			return nil, api.ErrNotFound
		}
		if !actor.SuperAdmin && s.acl != nil {
			dec, err := s.acl.Evaluate(ctx, EvaluateInput{
				SpaceID: spaceID, NodeID: nodeID, AncestorIDs: meta.AncestorIDs, AccountID: actor.AccountID,
			})
			if err != nil {
				return nil, err
			}
			if !slices.Contains(dec.Capabilities, capEdit) {
				return nil, api.ErrForbidden
			}
		}
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	existing, err := datastore.FindAll[taskDoc](
		ctx,
		st.Collection(colTasks),
		datastore.And(datastore.Eq("sourceSpaceId", spaceID), datastore.Eq("sourceNodeId", nodeID)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	byRef := make(map[string]taskDoc, len(existing))
	for _, e := range existing {
		if e.SourceBlockRef != "" {
			byRef[e.SourceBlockRef] = e
		}
	}
	now := s.nowMillis()
	out := make([]api.Task, 0, len(items))
	for _, it := range items {
		ref := strings.TrimSpace(it.BlockRef)
		title := strings.TrimSpace(it.Title)
		if ref == "" || title == "" {
			continue
		}
		status := api.StatusOpen
		var comp *int64
		if it.Checked {
			status = api.StatusDone
			comp = &now
		}
		if prev, ok := byRef[ref]; ok {
			upd := datastore.NewUpdate().Set("title", title).Set("status", status).Set("updatedAt", now)
			if comp != nil {
				upd = upd.Set("completedAt", *comp)
			} else {
				upd = upd.Unset("completedAt")
			}
			var updated taskDoc
			matched, err := st.Collection(colTasks).FindOneAndUpdate(ctx, datastore.Eq("taskId", prev.TaskID), upd, &updated, datastore.WithReturnAfter(true))
			if err == nil && matched {
				out = append(out, toTask(updated))
			}
			continue
		}
		doc := taskDoc{
			TaskID:           newTaskID(),
			Title:            title,
			Status:           status,
			Priority:         "normal",
			CreatorAccountID: actor.AccountID,
			AssigneeIDs:      cleanAssignees(it.AssigneeIDs, actor.AccountID),
			CompletedAt:      comp,
			SourceSpaceID:    spaceID,
			SourceNodeID:     nodeID,
			SourceBlockRef:   ref,
			CreatedAt:        now,
			UpdatedAt:        now,
		}
		if err := st.Collection(colTasks).Insert(ctx, doc); err == nil {
			out = append(out, toTask(doc))
		}
	}
	return out, nil
}
