package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/internal/formula"
)

const (
	OwnerID       = "domains.bitable"
	colTables     = "bitable_tables"
	colFields     = "bitable_fields"
	colViews      = "bitable_views"
	colRecords    = "bitable_records"
	colComments   = "bitable_record_comments"
	maxNameRunes  = 120
	maxBodyRunes  = 4000
	defaultWidth  = 180
	capPreview    = "preview"
	capBrowse     = "browse"
	capEdit       = "edit"
)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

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

type tableDoc struct {
	TableID     string `ds:"tableId"`
	SpaceID     string `ds:"spaceId"`
	NodeID      string `ds:"nodeId"`
	Name        string `ds:"name"`
	Description string `ds:"description,omitempty"`
	Icon        string `ds:"icon,omitempty"`
	OrderIndex  int    `ds:"orderIndex"`
	CreatedBy   string `ds:"createdBy"`
	CreatedAt   int64  `ds:"createdAt"`
	UpdatedAt   int64  `ds:"updatedAt"`
}

type fieldDoc struct {
	FieldID    string         `ds:"fieldId"`
	TableID    string         `ds:"tableId"`
	SpaceID    string         `ds:"spaceId"`
	NodeID     string         `ds:"nodeId"`
	Name       string         `ds:"name"`
	Type       string         `ds:"type"`
	Primary    bool           `ds:"primary,omitempty"`
	Width      int            `ds:"width"`
	OrderIndex int            `ds:"orderIndex"`
	Config     map[string]any `ds:"config,omitempty"`
	CreatedAt  int64          `ds:"createdAt"`
	UpdatedAt  int64          `ds:"updatedAt"`
}

type viewDoc struct {
	ViewID     string         `ds:"viewId"`
	TableID    string         `ds:"tableId"`
	SpaceID    string         `ds:"spaceId"`
	NodeID     string         `ds:"nodeId"`
	Name       string         `ds:"name"`
	Type       string         `ds:"type"`
	OrderIndex int            `ds:"orderIndex"`
	FormToken  string         `ds:"formToken,omitempty"`
	FormPublic bool           `ds:"formPublic,omitempty"`
	Config     map[string]any `ds:"config,omitempty"`
	CreatedAt  int64          `ds:"createdAt"`
	UpdatedAt  int64          `ds:"updatedAt"`
}

type recordDoc struct {
	RecordID          string         `ds:"recordId"`
	TableID           string         `ds:"tableId"`
	SpaceID           string         `ds:"spaceId"`
	NodeID            string         `ds:"nodeId"`
	PageNodeID        string         `ds:"pageNodeId,omitempty"`
	HasDocBody        bool           `ds:"hasDocBody,omitempty"`
	DocPreviewSnippet string         `ds:"docPreviewSnippet,omitempty"`
	DocUpdatedAt      int64          `ds:"docUpdatedAt,omitempty"`
	Cells             map[string]any `ds:"cells"`
	SortRank          string         `ds:"sortRank,omitempty"`
	Version           int64          `ds:"version"`
	SubmittedByFormID string         `ds:"submittedByFormId,omitempty"`
	CreatedBy         string         `ds:"createdBy,omitempty"`
	UpdatedBy         string         `ds:"updatedBy,omitempty"`
	CreatedAt         int64          `ds:"createdAt"`
	UpdatedAt         int64          `ds:"updatedAt"`
}

type recordCommentDoc struct {
	CommentID       string `ds:"commentId"`
	RecordID        string `ds:"recordId"`
	TableID         string `ds:"tableId"`
	SpaceID         string `ds:"spaceId"`
	NodeID          string `ds:"nodeId"`
	AuthorAccountID string `ds:"authorAccountId"`
	Body            string `ds:"body"`
	CreatedAt       int64  `ds:"createdAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "library",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colTables, colFields, colViews, colRecords, colRecordDocs, colComments, colBlobRefs, colRecordLinks, colAutomations, colAutomationRuns},
		Order:       48,
	}.WithSchemas(Schemas(), nil)
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colTables,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_bitable_table_id", Keys: []datastore.IndexKey{{Field: "tableId"}}, Unique: true},
				{Name: "idx_bitable_tables_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}, {Field: "orderIndex"}}},
			},
		},
		{
			Collection: colFields,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_bitable_field_id", Keys: []datastore.IndexKey{{Field: "fieldId"}}, Unique: true},
				{Name: "idx_bitable_fields_table", Keys: []datastore.IndexKey{{Field: "tableId"}, {Field: "orderIndex"}}},
				{Name: "idx_bitable_fields_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}},
			},
		},
		{
			Collection: colViews,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_bitable_view_id", Keys: []datastore.IndexKey{{Field: "viewId"}}, Unique: true},
				{Name: "idx_bitable_views_table", Keys: []datastore.IndexKey{{Field: "tableId"}, {Field: "orderIndex"}}},
				{Name: "idx_bitable_views_form_token", Keys: []datastore.IndexKey{{Field: "formToken"}}},
			},
		},
		{
			Collection: colRecords,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_bitable_record_id", Keys: []datastore.IndexKey{{Field: "recordId"}}, Unique: true},
				{Name: "idx_bitable_records_table_created", Keys: []datastore.IndexKey{{Field: "tableId"}, {Field: "createdAt"}}},
				{Name: "idx_bitable_records_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}},
			},
		},
		{
			Collection: colRecordDocs,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_bitable_record_doc_id", Keys: []datastore.IndexKey{{Field: "recordId"}}, Unique: true},
				{Name: "idx_bitable_record_docs_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}},
				{Name: "idx_bitable_record_docs_table", Keys: []datastore.IndexKey{{Field: "tableId"}}},
			},
		},
		{
			Collection: colComments,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_bitable_comment_id", Keys: []datastore.IndexKey{{Field: "commentId"}}, Unique: true},
				{Name: "idx_bitable_comments_record", Keys: []datastore.IndexKey{{Field: "recordId"}, {Field: "createdAt"}}},
			},
		},
		{
			Collection: colBlobRefs,
			Indexes: []datastore.IndexSpec{
				{Name: "idx_bitable_blob_refs_record", Keys: []datastore.IndexKey{{Field: "recordId"}}},
				{Name: "idx_bitable_blob_refs_hash", Keys: []datastore.IndexKey{{Field: "blobHash"}}},
			},
		},
		{
			Collection: colRecordLinks,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_bitable_link_id", Keys: []datastore.IndexKey{{Field: "linkId"}}, Unique: true},
				{Name: "idx_bitable_links_src", Keys: []datastore.IndexKey{{Field: "sourceRecordId"}, {Field: "sourceFieldId"}}},
				{Name: "idx_bitable_links_dst", Keys: []datastore.IndexKey{{Field: "targetRecordId"}}},
			},
		},
		{
			Collection: colAutomations,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_bitable_automation_id", Keys: []datastore.IndexKey{{Field: "ruleId"}}, Unique: true},
				{Name: "idx_bitable_automations_table", Keys: []datastore.IndexKey{{Field: "tableId"}, {Field: "enabled"}}},
			},
		},
		{
			Collection: colAutomationRuns,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_bitable_automation_run_id", Keys: []datastore.IndexKey{{Field: "runId"}}, Unique: true},
				{Name: "idx_bitable_automation_runs_rule", Keys: []datastore.IndexKey{{Field: "ruleId"}, {Field: "createdAt", Desc: true}}},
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

func newID(prefix string) string {
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		return prefix + "_" + hex.EncodeToString([]byte(time.Now().UTC().Format("20060102150405.000")))
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}

func newFormToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "frm_" + hex.EncodeToString([]byte(time.Now().UTC().Format("20060102150405.000000")))
	}
	return "frm_" + hex.EncodeToString(b[:])
}

func (s *Store) requireNodeCap(ctx context.Context, spaceID, nodeID string, actor api.Actor, requiredCap string) error {
	spaceID = strings.TrimSpace(spaceID)
	nodeID = strings.TrimSpace(nodeID)
	if spaceID == "" || nodeID == "" {
		return api.ErrInvalidInput
	}
	if !actor.SpaceAllowed(spaceID) {
		return api.ErrForbidden
	}
	if requiredCap == capEdit {
		if !actor.ScopeAllowed("bitable:write") && !actor.ScopeAllowed("files:write") {
			return api.ErrForbidden
		}
	} else {
		if !actor.ScopeAllowed("bitable:read") && !actor.ScopeAllowed("files:preview") {
			return api.ErrForbidden
		}
	}
	var anc []string
	if s.nodeLookup != nil {
		meta, err := s.nodeLookup.LookupNode(ctx, spaceID, nodeID)
		if err != nil {
			return err
		}
		if !meta.Exists {
			return api.ErrNotFound
		}
		anc = meta.AncestorIDs
	}
	if actor.SuperAdmin {
		return nil
	}
	if actor.AccountID == "" {
		return api.ErrForbidden
	}
	if s.acl == nil {
		return nil
	}
	dec, err := s.acl.Evaluate(ctx, EvaluateInput{
		SpaceID:     spaceID,
		NodeID:      nodeID,
		AncestorIDs: anc,
		AccountID:   actor.AccountID,
		SuperAdmin:  false,
	})
	if err != nil {
		return err
	}
	if requiredCap == capPreview {
		if slices.Contains(dec.Capabilities, capPreview) || slices.Contains(dec.Capabilities, capBrowse) {
			return nil
		}
		return api.ErrNotFound
	}
	if !slices.Contains(dec.Capabilities, requiredCap) {
		return api.ErrForbidden
	}
	return nil
}

func toTable(d tableDoc) api.BaseTable {
	return api.BaseTable{
		TableID:     d.TableID,
		SpaceID:     d.SpaceID,
		NodeID:      d.NodeID,
		Name:        d.Name,
		Description: d.Description,
		Icon:        d.Icon,
		OrderIndex:  d.OrderIndex,
		CreatedBy:   d.CreatedBy,
		CreatedAt:   d.CreatedAt,
		UpdatedAt:   d.UpdatedAt,
	}
}

func toField(d fieldDoc) api.BaseField {
	cfg := d.Config
	if cfg == nil {
		cfg = map[string]any{}
	}
	w := d.Width
	if w <= 0 {
		w = defaultWidth
	}
	return api.BaseField{
		FieldID:    d.FieldID,
		TableID:    d.TableID,
		SpaceID:    d.SpaceID,
		NodeID:     d.NodeID,
		Name:       d.Name,
		Type:       d.Type,
		Primary:    d.Primary,
		Width:      w,
		OrderIndex: d.OrderIndex,
		Config:     cfg,
		CreatedAt:  d.CreatedAt,
		UpdatedAt:  d.UpdatedAt,
	}
}

func toView(d viewDoc) api.BaseView {
	cfg := d.Config
	if cfg == nil {
		cfg = map[string]any{}
	}
	return api.BaseView{
		ViewID:     d.ViewID,
		TableID:    d.TableID,
		SpaceID:    d.SpaceID,
		NodeID:     d.NodeID,
		Name:       d.Name,
		Type:       d.Type,
		OrderIndex: d.OrderIndex,
		FormToken:  d.FormToken,
		FormPublic: d.FormPublic,
		Config:     cfg,
		CreatedAt:  d.CreatedAt,
		UpdatedAt:  d.UpdatedAt,
	}
}

func toRecord(d recordDoc) api.BaseRecord {
	cells := d.Cells
	if cells == nil {
		cells = map[string]any{}
	}
	return api.BaseRecord{
		RecordID:          d.RecordID,
		TableID:           d.TableID,
		SpaceID:           d.SpaceID,
		NodeID:            d.NodeID,
		PageNodeID:        d.PageNodeID,
		DocRoomKey:        recordDocRoomKey(d.NodeID, d.RecordID),
		HasDocBody:        d.HasDocBody,
		DocPreviewSnippet: d.DocPreviewSnippet,
		DocUpdatedAt:      d.DocUpdatedAt,
		Cells:             cells,
		SortRank:          d.SortRank,
		Version:           d.Version,
		SubmittedByFormID: d.SubmittedByFormID,
		CreatedBy:         d.CreatedBy,
		UpdatedBy:         d.UpdatedBy,
		CreatedAt:         d.CreatedAt,
		UpdatedAt:         d.UpdatedAt,
	}
}

func toComment(d recordCommentDoc) api.BaseRecordComment {
	return api.BaseRecordComment{
		CommentID:       d.CommentID,
		RecordID:        d.RecordID,
		TableID:         d.TableID,
		SpaceID:         d.SpaceID,
		NodeID:          d.NodeID,
		AuthorAccountID: d.AuthorAccountID,
		Body:            d.Body,
		CreatedAt:       d.CreatedAt,
	}
}

func (s *Store) bootstrapDefaultTable(ctx context.Context, st datastore.Store, spaceID, nodeID, actorID string) (tableDoc, []fieldDoc, []viewDoc, error) {
	now := s.nowMillis()
	tbl := tableDoc{
		TableID:    newID("tbl"),
		SpaceID:    spaceID,
		NodeID:     nodeID,
		Name:       "Tasks",
		Icon:       "table",
		OrderIndex: 0,
		CreatedBy:  actorID,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	statusFieldID := newID("fld")
	fields := []fieldDoc{
		{FieldID: newID("fld"), TableID: tbl.TableID, SpaceID: spaceID, NodeID: nodeID, Name: "Title", Type: api.FieldText, Primary: true, Width: 260, OrderIndex: 0, CreatedAt: now, UpdatedAt: now},
		{
			FieldID: statusFieldID, TableID: tbl.TableID, SpaceID: spaceID, NodeID: nodeID, Name: "Status", Type: api.FieldSingleSelect, Width: 150, OrderIndex: 1,
			Config: map[string]any{
				"options": []map[string]any{
					{"id": "todo", "label": "To Do", "color": "slate"},
					{"id": "in_progress", "label": "In Progress", "color": "blue"},
					{"id": "done", "label": "Done", "color": "emerald"},
				},
			},
			CreatedAt: now, UpdatedAt: now,
		},
		{
			FieldID: newID("fld"), TableID: tbl.TableID, SpaceID: spaceID, NodeID: nodeID, Name: "Priority", Type: api.FieldSingleSelect, Width: 130, OrderIndex: 2,
			Config: map[string]any{
				"options": []map[string]any{
					{"id": "p0", "label": "P0", "color": "rose"},
					{"id": "p1", "label": "P1", "color": "amber"},
					{"id": "p2", "label": "P2", "color": "blue"},
				},
			},
			CreatedAt: now, UpdatedAt: now,
		},
		{FieldID: newID("fld"), TableID: tbl.TableID, SpaceID: spaceID, NodeID: nodeID, Name: "Assignee", Type: api.FieldPerson, Width: 150, OrderIndex: 3, CreatedAt: now, UpdatedAt: now},
		{FieldID: newID("fld"), TableID: tbl.TableID, SpaceID: spaceID, NodeID: nodeID, Name: "Due Date", Type: api.FieldDate, Width: 150, OrderIndex: 4, CreatedAt: now, UpdatedAt: now},
	}
	views := []viewDoc{
		{ViewID: newID("viw"), TableID: tbl.TableID, SpaceID: spaceID, NodeID: nodeID, Name: "Grid View", Type: api.ViewGrid, OrderIndex: 0, Config: map[string]any{}, CreatedAt: now, UpdatedAt: now},
		{ViewID: newID("viw"), TableID: tbl.TableID, SpaceID: spaceID, NodeID: nodeID, Name: "Kanban Board", Type: api.ViewKanban, OrderIndex: 1, Config: map[string]any{"groupByFieldId": statusFieldID}, CreatedAt: now, UpdatedAt: now},
		{ViewID: newID("viw"), TableID: tbl.TableID, SpaceID: spaceID, NodeID: nodeID, Name: "Dashboard", Type: api.ViewDashboard, OrderIndex: 2, Config: map[string]any{"groupByFieldId": statusFieldID}, CreatedAt: now, UpdatedAt: now},
	}
	err := st.WithinTx(ctx, func(txCtx context.Context) error {
		if err := st.Collection(colTables).Insert(txCtx, tbl); err != nil {
			return err
		}
		fDocs := make([]any, 0, len(fields))
		for _, f := range fields {
			fDocs = append(fDocs, f)
		}
		if err := datastore.InsertBatch(txCtx, st, colFields, fDocs); err != nil {
			return err
		}
		vDocs := make([]any, 0, len(views))
		for _, v := range views {
			vDocs = append(vDocs, v)
		}
		return datastore.InsertBatch(txCtx, st, colViews, vDocs)
	})
	return tbl, fields, views, err
}

func (s *Store) GetBaseSnapshot(ctx context.Context, spaceID, nodeID string, actor api.Actor) (api.BaseSnapshot, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return api.BaseSnapshot{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.BaseSnapshot{}, err
	}
	nodeFilter := datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID))
	tables, err := datastore.FindAll[tableDoc](ctx, st.Collection(colTables), nodeFilter, datastore.WithSort(datastore.Asc("orderIndex"), datastore.Asc("createdAt")), datastore.WithPrimaryRead())
	if err != nil {
		return api.BaseSnapshot{}, err
	}
	var fields []fieldDoc
	var views []viewDoc
	if len(tables) == 0 {
		// Only auto-bootstrap when caller holds edit capability; read-only GET must never mutate storage.
		if s.requireNodeCap(ctx, spaceID, nodeID, actor, capEdit) == nil {
			tbl, flds, vws, bootErr := s.bootstrapDefaultTable(ctx, st, spaceID, nodeID, actor.AccountID)
			if bootErr != nil {
				return api.BaseSnapshot{}, bootErr
			}
			tables = []tableDoc{tbl}
			fields = flds
			views = vws
		}
	} else {
		fields, err = datastore.FindAll[fieldDoc](ctx, st.Collection(colFields), nodeFilter, datastore.WithSort(datastore.Asc("orderIndex"), datastore.Asc("createdAt")), datastore.WithPrimaryRead())
		if err != nil {
			return api.BaseSnapshot{}, err
		}
		views, err = datastore.FindAll[viewDoc](ctx, st.Collection(colViews), nodeFilter, datastore.WithSort(datastore.Asc("orderIndex"), datastore.Asc("createdAt")), datastore.WithPrimaryRead())
		if err != nil {
			return api.BaseSnapshot{}, err
		}
	}

	snap := api.BaseSnapshot{
		SpaceID: spaceID,
		NodeID:  nodeID,
		Tables:  make([]api.BaseTable, 0, len(tables)),
		Fields:  make([]api.BaseField, 0, len(fields)),
		Views:   make([]api.BaseView, 0, len(views)),
	}
	for _, t := range tables {
		snap.Tables = append(snap.Tables, toTable(t))
	}
	for _, f := range fields {
		snap.Fields = append(snap.Fields, toField(f))
	}
	for _, v := range views {
		snap.Views = append(snap.Views, toView(v))
	}
	return snap, nil
}

func (s *Store) CreateTable(ctx context.Context, in api.CreateTableInput) (api.BaseTable, error) {
	if err := s.requireNodeCap(ctx, in.SpaceID, in.NodeID, in.Actor, capEdit); err != nil {
		return api.BaseTable{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > maxNameRunes {
		return api.BaseTable{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.BaseTable{}, err
	}
	// Best-effort count for default table ordering; fallback 0 is harmless if count fails.
	cnt, _ := st.Collection(colTables).Count(ctx, datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", in.NodeID)))
	now := s.nowMillis()
	tbl := tableDoc{
		TableID:     newID("tbl"),
		SpaceID:     in.SpaceID,
		NodeID:      in.NodeID,
		Name:        name,
		Description: strings.TrimSpace(in.Description),
		Icon:        strings.TrimSpace(in.Icon),
		OrderIndex:  int(cnt),
		CreatedBy:   in.Actor.AccountID,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	primaryField := fieldDoc{
		FieldID:    newID("fld"),
		TableID:    tbl.TableID,
		SpaceID:    in.SpaceID,
		NodeID:     in.NodeID,
		Name:       "Name",
		Type:       api.FieldText,
		Primary:    true,
		Width:      240,
		OrderIndex: 0,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	defaultView := viewDoc{
		ViewID:     newID("viw"),
		TableID:    tbl.TableID,
		SpaceID:    in.SpaceID,
		NodeID:     in.NodeID,
		Name:       "Grid View",
		Type:       api.ViewGrid,
		OrderIndex: 0,
		Config:     map[string]any{},
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		if err := st.Collection(colTables).Insert(txCtx, tbl); err != nil {
			return err
		}
		if err := st.Collection(colFields).Insert(txCtx, primaryField); err != nil {
			return err
		}
		return st.Collection(colViews).Insert(txCtx, defaultView)
	})
	if err != nil {
		return api.BaseTable{}, err
	}
	s.publishRoom(ctx, in.SpaceID, in.NodeID, "bitable.schema.updated", map[string]any{"tableId": tbl.TableID})
	return toTable(tbl), nil
}

func (s *Store) DeleteTable(ctx context.Context, spaceID, nodeID, tableID string, actor api.Actor) error {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capEdit); err != nil {
		return err
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	f := datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("tableId", tableID))
	deleted, err := st.Collection(colTables).DeleteOne(ctx, f)
	if err != nil {
		return err
	}
	if deleted == 0 {
		return api.ErrNotFound
	}
	// Best-effort child cleanup for deleted table metadata and records.
	_, _ = st.Collection(colFields).DeleteMany(ctx, f)
	_, _ = st.Collection(colViews).DeleteMany(ctx, f)
	_, _ = st.Collection(colRecords).DeleteMany(ctx, f)
	_, _ = st.Collection(colComments).DeleteMany(ctx, f)
	_, _ = st.Collection(colBlobRefs).DeleteMany(ctx, f)
	_, _ = st.Collection(colRecordLinks).DeleteMany(ctx, datastore.Eq("sourceTableId", tableID))
	_, _ = st.Collection(colAutomations).DeleteMany(ctx, f)
	_, _ = st.Collection(colAutomationRuns).DeleteMany(ctx, f)
	s.publishRoom(ctx, spaceID, nodeID, "bitable.schema.updated", map[string]any{"tableId": tableID, "deleted": true})
	return nil
}

func (s *Store) CreateField(ctx context.Context, in api.CreateFieldInput) (api.BaseField, error) {
	if err := s.requireNodeCap(ctx, in.SpaceID, in.NodeID, in.Actor, capEdit); err != nil {
		return api.BaseField{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > maxNameRunes || !api.ValidFieldType(in.Type) || strings.TrimSpace(in.TableID) == "" {
		return api.BaseField{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.BaseField{}, err
	}
	if _, err := s.verifyTableBelongs(ctx, st, in.SpaceID, in.NodeID, in.TableID); err != nil {
		return api.BaseField{}, err
	}
	// Validate formula DAG before inserting a formula field.
	if in.Type == api.FieldFormula {
		existingFields, _ := datastore.FindAll[fieldDoc](ctx, st.Collection(colFields), datastore.Eq("tableId", in.TableID))
		candidate := make([]api.BaseField, 0, len(existingFields)+1)
		for _, ef := range existingFields {
			candidate = append(candidate, toField(ef))
		}
		candidate = append(candidate, api.BaseField{FieldID: "__new__", Name: name, Type: in.Type, Config: in.Config})
		if err := formula.ValidateFormulaDAG(candidate); err != nil {
			return api.BaseField{}, err
		}
	}
	// Best-effort count for default field ordering; fallback 0 is harmless if count fails.
	cnt, _ := st.Collection(colFields).Count(ctx, datastore.Eq("tableId", in.TableID))
	w := in.Width
	if w <= 0 {
		w = defaultWidth
	}
	ord := in.OrderIndex
	if ord <= 0 {
		ord = int(cnt)
	}
	now := s.nowMillis()
	doc := fieldDoc{
		FieldID:    newID("fld"),
		TableID:    in.TableID,
		SpaceID:    in.SpaceID,
		NodeID:     in.NodeID,
		Name:       name,
		Type:       in.Type,
		Width:      w,
		OrderIndex: ord,
		Config:     in.Config,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := st.Collection(colFields).Insert(ctx, doc); err != nil {
		return api.BaseField{}, err
	}
	s.publishRoom(ctx, in.SpaceID, in.NodeID, "bitable.schema.updated", map[string]any{"tableId": in.TableID, "fieldId": doc.FieldID})
	return toField(doc), nil
}

func (s *Store) UpdateField(ctx context.Context, in api.UpdateFieldInput) (api.BaseField, error) {
	if err := s.requireNodeCap(ctx, in.SpaceID, in.NodeID, in.Actor, capEdit); err != nil {
		return api.BaseField{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.BaseField{}, err
	}
	upd := datastore.NewUpdate().Set("updatedAt", s.nowMillis())
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || utf8.RuneCountInString(n) > maxNameRunes {
			return api.BaseField{}, api.ErrInvalidInput
		}
		upd = upd.Set("name", n)
	}
	if in.Width != nil && *in.Width > 40 {
		upd = upd.Set("width", *in.Width)
	}
	if in.OrderIndex != nil {
		upd = upd.Set("orderIndex", *in.OrderIndex)
	}
	if in.HasConfig {
		upd = upd.Set("config", in.Config)
	}
	var updated fieldDoc
	found, err := st.Collection(colFields).FindOneAndUpdate(
		ctx,
		datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", in.NodeID), datastore.Eq("fieldId", in.FieldID)),
		upd,
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.BaseField{}, err
	}
	if !found {
		return api.BaseField{}, api.ErrNotFound
	}
	s.publishRoom(ctx, in.SpaceID, in.NodeID, "bitable.schema.updated", map[string]any{"tableId": updated.TableID, "fieldId": updated.FieldID})
	return toField(updated), nil
}

func (s *Store) DeleteField(ctx context.Context, spaceID, nodeID, fieldID string, actor api.Actor) error {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capEdit); err != nil {
		return err
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	var existing fieldDoc
	found, err := st.Collection(colFields).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("fieldId", fieldID)),
		&existing,
	)
	if err != nil {
		return err
	}
	if !found {
		return api.ErrNotFound
	}
	if existing.Primary {
		return api.ErrInvalidInput
	}
	_, err = st.Collection(colFields).DeleteOne(ctx, datastore.Eq("fieldId", fieldID))
	if err == nil {
		s.publishRoom(ctx, spaceID, nodeID, "bitable.schema.updated", map[string]any{"tableId": existing.TableID, "fieldId": fieldID, "deleted": true})
	}
	return err
}

func (s *Store) CreateView(ctx context.Context, in api.CreateViewInput) (api.BaseView, error) {
	if err := s.requireNodeCap(ctx, in.SpaceID, in.NodeID, in.Actor, capEdit); err != nil {
		return api.BaseView{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > maxNameRunes || !api.ValidViewType(in.Type) || strings.TrimSpace(in.TableID) == "" {
		return api.BaseView{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.BaseView{}, err
	}
	if _, err := s.verifyTableBelongs(ctx, st, in.SpaceID, in.NodeID, in.TableID); err != nil {
		return api.BaseView{}, err
	}
	// Best-effort count for default view ordering; fallback 0 is harmless if count fails.
	cnt, _ := st.Collection(colViews).Count(ctx, datastore.Eq("tableId", in.TableID))
	now := s.nowMillis()
	formToken := ""
	if in.Type == api.ViewForm {
		formToken = newFormToken()
	}
	doc := viewDoc{
		ViewID:     newID("viw"),
		TableID:    in.TableID,
		SpaceID:    in.SpaceID,
		NodeID:     in.NodeID,
		Name:       name,
		Type:       in.Type,
		OrderIndex: int(cnt),
		FormToken:  formToken,
		FormPublic: in.FormPublic,
		Config:     in.Config,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := st.Collection(colViews).Insert(ctx, doc); err != nil {
		return api.BaseView{}, err
	}
	s.publishRoom(ctx, in.SpaceID, in.NodeID, "bitable.schema.updated", map[string]any{"tableId": in.TableID, "viewId": doc.ViewID})
	return toView(doc), nil
}

func (s *Store) UpdateView(ctx context.Context, in api.UpdateViewInput) (api.BaseView, error) {
	if err := s.requireNodeCap(ctx, in.SpaceID, in.NodeID, in.Actor, capEdit); err != nil {
		return api.BaseView{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.BaseView{}, err
	}
	filter := datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", in.NodeID), datastore.Eq("viewId", in.ViewID))
	upd := datastore.NewUpdate().Set("updatedAt", s.nowMillis())
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || utf8.RuneCountInString(n) > maxNameRunes {
			return api.BaseView{}, api.ErrInvalidInput
		}
		upd = upd.Set("name", n)
	}
	if in.FormPublic != nil {
		upd = upd.Set("formPublic", *in.FormPublic)
	}
	if in.HasConfig {
		var existing viewDoc
		found, fErr := st.Collection(colViews).FindOne(ctx, filter, &existing, datastore.WithOnePrimaryRead())
		if fErr != nil {
			return api.BaseView{}, fErr
		}
		if !found {
			return api.BaseView{}, api.ErrNotFound
		}
		mergedCfg := make(map[string]any, len(existing.Config)+len(in.Config))
		for k, v := range existing.Config {
			mergedCfg[k] = v
		}
		for k, v := range in.Config {
			mergedCfg[k] = v
		}
		upd = upd.Set("config", mergedCfg)
	}
	var updated viewDoc
	found, err := st.Collection(colViews).FindOneAndUpdate(
		ctx,
		filter,
		upd,
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.BaseView{}, err
	}
	if !found {
		return api.BaseView{}, api.ErrNotFound
	}
	return toView(updated), nil
}

func (s *Store) DeleteView(ctx context.Context, spaceID, nodeID, viewID string, actor api.Actor) error {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capEdit); err != nil {
		return err
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	deleted, err := st.Collection(colViews).DeleteOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("viewId", viewID)),
	)
	if err != nil {
		return err
	}
	if deleted == 0 {
		return api.ErrNotFound
	}
	return nil
}

func (s *Store) ListRecords(ctx context.Context, spaceID, nodeID, tableID string, actor api.Actor, page, pageSize int) (api.RecordsPage, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return api.RecordsPage{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.RecordsPage{}, err
	}
	if _, err := s.verifyTableBelongs(ctx, st, spaceID, nodeID, tableID); err != nil {
		return api.RecordsPage{}, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 100
	}
	if pageSize > 500 {
		pageSize = 500
	}
	filter := datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("tableId", tableID))
	total, err := st.Collection(colRecords).Count(ctx, filter)
	if err != nil {
		return api.RecordsPage{}, err
	}
	docs, err := datastore.FindAll[recordDoc](
		ctx,
		st.Collection(colRecords),
		filter,
		datastore.WithSort(datastore.Asc("createdAt"), datastore.Asc("recordId")),
		datastore.WithSkip(int64(page-1)*int64(pageSize)),
		datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.RecordsPage{}, err
	}
	items := make([]api.BaseRecord, 0, len(docs))
	for _, d := range docs {
		items = append(items, toRecord(d))
	}
	s.hydrateComputedAndRollups(ctx, st, spaceID, nodeID, tableID, actor, items)
	return api.RecordsPage{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (s *Store) CreateRecord(ctx context.Context, in api.CreateRecordInput) (api.BaseRecord, error) {
	if err := s.requireNodeCap(ctx, in.SpaceID, in.NodeID, in.Actor, capEdit); err != nil {
		return api.BaseRecord{}, err
	}
	if strings.TrimSpace(in.TableID) == "" {
		return api.BaseRecord{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.BaseRecord{}, err
	}
	if _, err := s.verifyTableBelongs(ctx, st, in.SpaceID, in.NodeID, in.TableID); err != nil {
		return api.BaseRecord{}, err
	}
	cells := in.Cells
	if cells == nil {
		cells = map[string]any{}
	}
	now := s.nowMillis()
	doc := recordDoc{
		RecordID:   newID("rec"),
		TableID:    in.TableID,
		SpaceID:    in.SpaceID,
		NodeID:     in.NodeID,
		PageNodeID: strings.TrimSpace(in.PageNodeID),
		Cells:      cells,
		SortRank:   in.SortRank,
		Version:    1,
		CreatedBy:  in.Actor.AccountID,
		UpdatedBy:  in.Actor.AccountID,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := st.Collection(colRecords).Insert(ctx, doc); err != nil {
		return api.BaseRecord{}, err
	}
	s.syncRecordBlobRefs(ctx, st, doc)
	if fDocs, fErr := datastore.FindAll[fieldDoc](ctx, st.Collection(colFields), datastore.Eq("tableId", in.TableID)); fErr == nil {
		s.syncRecordLinks(ctx, st, fDocs, doc)
	}
	s.runAutomations(ctx, st, "record.created", doc, 0)
	s.publishRoom(ctx, in.SpaceID, in.NodeID, "bitable.record.created", map[string]any{"tableId": in.TableID, "recordId": doc.RecordID})
	out := []api.BaseRecord{toRecord(doc)}
	s.hydrateComputedAndRollups(ctx, st, in.SpaceID, in.NodeID, in.TableID, in.Actor, out)
	return out[0], nil
}

func canAutoMergeCells(existingCells, baseCells, patchCells map[string]any) bool {
	if len(baseCells) == 0 {
		return false
	}
	for fid, nextVal := range patchCells {
		curVal := existingCells[fid]
		baseVal := baseCells[fid]
		if !reflect.DeepEqual(curVal, baseVal) && !reflect.DeepEqual(curVal, nextVal) {
			return false
		}
	}
	return true
}

func makeRecordConflictError(expectedVersion int64, cur recordDoc) api.ConflictError {
	cells := cur.Cells
	if cells == nil {
		cells = map[string]any{}
	}
	return api.ConflictError{
		ExpectedVersion: expectedVersion,
		CurrentVersion:  cur.Version,
		CurrentCells:    cells,
		UpdatedBy:       cur.UpdatedBy,
		UpdatedAt:       cur.UpdatedAt,
	}
}

func (s *Store) PatchRecordCells(ctx context.Context, in api.PatchRecordCellsInput) (api.BaseRecord, error) {
	if err := s.requireNodeCap(ctx, in.SpaceID, in.NodeID, in.Actor, capEdit); err != nil {
		return api.BaseRecord{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.BaseRecord{}, err
	}
	var existing recordDoc
	found, err := st.Collection(colRecords).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", in.SpaceID),
			datastore.Eq("nodeId", in.NodeID),
			datastore.Eq("tableId", in.TableID),
			datastore.Eq("recordId", in.RecordID),
		),
		&existing,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.BaseRecord{}, err
	}
	if !found {
		return api.BaseRecord{}, api.ErrNotFound
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion > 0 && *in.ExpectedVersion != existing.Version {
		if !canAutoMergeCells(existing.Cells, in.BaseCells, in.Cells) {
			return api.BaseRecord{}, makeRecordConflictError(*in.ExpectedVersion, existing)
		}
	}
	merged := make(map[string]any, len(existing.Cells)+len(in.Cells))
	for k, v := range existing.Cells {
		merged[k] = v
	}
	for k, v := range in.Cells {
		if v == nil {
			delete(merged, k)
		} else {
			merged[k] = v
		}
	}
	now := s.nowMillis()
	nextVersion := existing.Version + 1
	upd := datastore.NewUpdate().
		Set("cells", merged).
		Set("version", nextVersion).
		Set("updatedBy", in.Actor.AccountID).
		Set("updatedAt", now)
	if in.SortRank != nil {
		upd = upd.Set("sortRank", strings.TrimSpace(*in.SortRank))
	}
	if in.PageNodeID != nil {
		upd = upd.Set("pageNodeId", strings.TrimSpace(*in.PageNodeID))
	}
	var updated recordDoc
	matched, err := st.Collection(colRecords).FindOneAndUpdate(
		ctx,
		datastore.And(datastore.Eq("recordId", in.RecordID), datastore.Eq("version", existing.Version)),
		upd,
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.BaseRecord{}, err
	}
	if !matched {
		exp := existing.Version
		if in.ExpectedVersion != nil && *in.ExpectedVersion > 0 {
			exp = *in.ExpectedVersion
		}
		var cur recordDoc
		if curFound, qErr := st.Collection(colRecords).FindOne(
			ctx,
			datastore.Eq("recordId", in.RecordID),
			&cur,
			datastore.WithOnePrimaryRead(),
		); qErr == nil && curFound {
			return api.BaseRecord{}, makeRecordConflictError(exp, cur)
		}
		return api.BaseRecord{}, makeRecordConflictError(exp, existing)
	}
	s.syncRecordBlobRefs(ctx, st, updated)
	if fDocs, fErr := datastore.FindAll[fieldDoc](ctx, st.Collection(colFields), datastore.Eq("tableId", in.TableID)); fErr == nil {
		s.syncRecordLinks(ctx, st, fDocs, updated)
	}
	s.runAutomations(ctx, st, "record.updated", updated, 0)
	s.publishRoom(ctx, in.SpaceID, in.NodeID, "bitable.record.updated", map[string]any{"tableId": in.TableID, "recordId": updated.RecordID, "version": updated.Version})
	out := []api.BaseRecord{toRecord(updated)}
	s.hydrateComputedAndRollups(ctx, st, in.SpaceID, in.NodeID, in.TableID, in.Actor, out)
	return out[0], nil
}

func (s *Store) DeleteRecord(ctx context.Context, spaceID, nodeID, tableID, recordID string, actor api.Actor) error {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capEdit); err != nil {
		return err
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	deleted, err := st.Collection(colRecords).DeleteOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("tableId", tableID), datastore.Eq("recordId", recordID)),
	)
	if err != nil {
		return err
	}
	if deleted == 0 {
		return api.ErrNotFound
	}
	// Best-effort cleanup of record docs, comments, blob refs, and links after record deletion.
	_, _ = st.Collection(colRecordDocs).DeleteMany(ctx, datastore.Eq("recordId", recordID))
	_, _ = st.Collection(colComments).DeleteMany(ctx, datastore.Eq("recordId", recordID))
	_, _ = st.Collection(colBlobRefs).DeleteMany(ctx, datastore.Eq("recordId", recordID))
	_, _ = st.Collection(colRecordLinks).DeleteMany(ctx, datastore.Or(datastore.Eq("sourceRecordId", recordID), datastore.Eq("targetRecordId", recordID)))
	s.publishRoom(ctx, spaceID, nodeID, "bitable.record.deleted", map[string]any{"tableId": tableID, "recordId": recordID})
	return nil
}

func (s *Store) ListRecordComments(ctx context.Context, spaceID, nodeID, tableID, recordID string, actor api.Actor) ([]api.BaseRecordComment, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return nil, err
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	if _, err := s.verifyTableBelongs(ctx, st, spaceID, nodeID, tableID); err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[recordCommentDoc](
		ctx,
		st.Collection(colComments),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("tableId", tableID), datastore.Eq("recordId", recordID)),
		datastore.WithSort(datastore.Asc("createdAt")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.BaseRecordComment, 0, len(docs))
	for _, d := range docs {
		out = append(out, toComment(d))
	}
	return out, nil
}

func (s *Store) AddRecordComment(ctx context.Context, spaceID, nodeID, tableID, recordID, body string, actor api.Actor) (api.BaseRecordComment, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return api.BaseRecordComment{}, err
	}
	body = strings.TrimSpace(body)
	if body == "" || utf8.RuneCountInString(body) > maxBodyRunes {
		return api.BaseRecordComment{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.BaseRecordComment{}, err
	}
	if _, err := s.verifyTableBelongs(ctx, st, spaceID, nodeID, tableID); err != nil {
		return api.BaseRecordComment{}, err
	}
	doc := recordCommentDoc{
		CommentID:       newID("rcm"),
		RecordID:        recordID,
		TableID:         tableID,
		SpaceID:         spaceID,
		NodeID:          nodeID,
		AuthorAccountID: actor.AccountID,
		Body:            body,
		CreatedAt:       s.nowMillis(),
	}
	if err := st.Collection(colComments).Insert(ctx, doc); err != nil {
		return api.BaseRecordComment{}, err
	}
	return toComment(doc), nil
}

func (s *Store) resolveFormView(ctx context.Context, st datastore.Store, formToken string, actor *api.Actor) (viewDoc, error) {
	formToken = strings.TrimSpace(formToken)
	if formToken == "" {
		return viewDoc{}, api.ErrNotFound
	}
	var vw viewDoc
	found, err := st.Collection(colViews).FindOne(
		ctx,
		datastore.And(datastore.Eq("formToken", formToken), datastore.Eq("type", api.ViewForm)),
		&vw,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return viewDoc{}, err
	}
	if !found {
		return viewDoc{}, api.ErrNotFound
	}
	if !vw.FormPublic {
		if actor == nil || actor.AccountID == "" {
			return viewDoc{}, api.ErrForbidden
		}
	}
	return vw, nil
}

// GetFormByToken returns only the form schema (zero existing records!) to enforce Form RLS isolation.
func (s *Store) GetFormByToken(ctx context.Context, formToken string, actor *api.Actor) (api.FormPublicView, error) {
	st, err := s.ds()
	if err != nil {
		return api.FormPublicView{}, err
	}
	vw, err := s.resolveFormView(ctx, st, formToken, actor)
	if err != nil {
		return api.FormPublicView{}, err
	}
	fields, err := datastore.FindAll[fieldDoc](
		ctx,
		st.Collection(colFields),
		datastore.Eq("tableId", vw.TableID),
		datastore.WithSort(datastore.Asc("orderIndex")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.FormPublicView{}, err
	}
	outFields := make([]api.BaseField, 0, len(fields))
	for _, f := range fields {
		if f.Type == api.FieldFormula {
			continue
		}
		outFields = append(outFields, toField(f))
	}
	desc, _ := vw.Config["description"].(string)
	return api.FormPublicView{
		FormToken:   vw.FormToken,
		ViewID:      vw.ViewID,
		TableID:     vw.TableID,
		Title:       vw.Name,
		Description: desc,
		Fields:      outFields,
		Config:      vw.Config,
	}, nil
}

// SubmitFormByToken appends a single new record via a shareable Form View without exposing existing rows.
func (s *Store) SubmitFormByToken(ctx context.Context, formToken string, cells map[string]any, actor *api.Actor) (api.BaseRecord, error) {
	st, err := s.ds()
	if err != nil {
		return api.BaseRecord{}, err
	}
	vw, err := s.resolveFormView(ctx, st, formToken, actor)
	if err != nil {
		return api.BaseRecord{}, err
	}
	if cells == nil {
		cells = map[string]any{}
	}
	// Whitelist submitted keys strictly against non-computed fields of this form's table
	// and bound cell payload size so anonymous callers cannot stuff arbitrary data.
	fields, err := datastore.FindAll[fieldDoc](ctx, st.Collection(colFields), datastore.Eq("tableId", vw.TableID))
	if err != nil {
		return api.BaseRecord{}, err
	}
	allowedFields := make(map[string]bool, len(fields))
	for _, f := range fields {
		if !api.IsComputedFieldType(f.Type) {
			allowedFields[f.FieldID] = true
		}
	}
	sanitized := make(map[string]any, len(cells))
	for k, v := range cells {
		if !allowedFields[k] {
			continue
		}
		if raw, mErr := json.Marshal(v); mErr != nil || len(raw) > maxFormCellBytes {
			return api.BaseRecord{}, api.ErrInvalidInput
		}
		sanitized[k] = v
	}
	now := s.nowMillis()
	submitter := ""
	if actor != nil {
		submitter = actor.AccountID
	}
	doc := recordDoc{
		RecordID:          newID("rec"),
		TableID:           vw.TableID,
		SpaceID:           vw.SpaceID,
		NodeID:            vw.NodeID,
		Cells:             sanitized,
		Version:           1,
		SubmittedByFormID: vw.ViewID,
		CreatedBy:         submitter,
		UpdatedBy:         submitter,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := st.Collection(colRecords).Insert(ctx, doc); err != nil {
		return api.BaseRecord{}, err
	}
	s.syncRecordBlobRefs(ctx, st, doc)
	s.runAutomations(ctx, st, "record.created", doc, 0)
	s.publishRoom(ctx, vw.SpaceID, vw.NodeID, "bitable.record.created", map[string]any{"tableId": vw.TableID, "recordId": doc.RecordID, "viaForm": true})
	return toRecord(doc), nil
}

// ReferencedBlobHashes scans bitable_blob_refs in bounded 500-row _id keyset batches
// so blob GC never OOMs on large bases and never deletes live bitable attachments.
func (s *Store) ReferencedBlobHashes(ctx context.Context) (map[string]struct{}, error) {
	out := make(map[string]struct{})
	st, err := s.ds()
	if err != nil {
		return out, nil
	}
	const batchSize = 500
	var lastID string
	for {
		filter := datastore.All()
		if lastID != "" {
			filter = datastore.Gt("_id", lastID)
		}
		rows, qErr := datastore.FindAll[blobRefDoc](
			ctx,
			st.Collection(colBlobRefs),
			filter,
			datastore.WithSort(datastore.Asc("_id")),
			datastore.WithLimit(batchSize),
		)
		if qErr != nil {
			return nil, qErr
		}
		if len(rows) == 0 {
			break
		}
		for _, row := range rows {
			if len(row.BlobHash) == 64 {
				out[strings.ToLower(row.BlobHash)] = struct{}{}
			}
			lastID = row.ID
		}
		if len(rows) < batchSize {
			break
		}
	}
	return out, nil
}

func (s *Store) publishRoom(ctx context.Context, spaceID, nodeID, event string, data map[string]any) {
	if s.realtime == nil || spaceID == "" || nodeID == "" {
		return
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	// Best-effort realtime room fanout: clients can also refresh via HTTP snapshot/records endpoints.
	_ = realtime.PublishRoom(ctx, s.realtime, "doc:"+spaceID+":"+nodeID, event, raw)
}
