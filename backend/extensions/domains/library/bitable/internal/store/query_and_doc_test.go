package store

import (
	"context"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/api"
)

func TestBitableQueryBatchPatchAndRecordRichDocLifecycle(t *testing.T) {
	ms := memstore.New("bitable")
	router := memstore.NewRouter(ms, nil)
	h := router.For(OwnerID)
	st := New(Deps{Handle: h})
	ctx := context.Background()
	admin := api.Actor{AccountID: "u_admin", SuperAdmin: true}

	snap, err := st.GetBaseSnapshot(ctx, "sp1", "n_base1", admin)
	if err != nil || len(snap.Tables) == 0 {
		t.Fatalf("GetBaseSnapshot: %+v, %v", snap, err)
	}
	tblID := snap.Tables[0].TableID
	fScore, err := st.CreateField(ctx, api.CreateFieldInput{
		SpaceID: "sp1", NodeID: "n_base1", TableID: tblID,
		Name: "Score", Type: api.FieldNumber, Actor: admin,
	})
	if err != nil {
		t.Fatalf("CreateField(Score): %v", err)
	}
	fStatus, err := st.CreateField(ctx, api.CreateFieldInput{
		SpaceID: "sp1", NodeID: "n_base1", TableID: tblID,
		Name: "Status", Type: api.FieldSingleSelect, Actor: admin,
	})
	if err != nil {
		t.Fatalf("CreateField(Status): %v", err)
	}

	r1, err := st.CreateRecord(ctx, api.CreateRecordInput{
		SpaceID: "sp1", NodeID: "n_base1", TableID: tblID,
		Cells: map[string]any{fScore.FieldID: 80, fStatus.FieldID: "open"},
		Actor: admin,
	})
	if err != nil {
		t.Fatalf("CreateRecord r1: %v", err)
	}
	r2, err := st.CreateRecord(ctx, api.CreateRecordInput{
		SpaceID: "sp1", NodeID: "n_base1", TableID: tblID,
		Cells: map[string]any{fScore.FieldID: 40, fStatus.FieldID: "done"},
		Actor: admin,
	})
	if err != nil {
		t.Fatalf("CreateRecord r2: %v", err)
	}

	// 1. BatchPatchRecords atomically updates multiple rows.
	patched, err := st.BatchPatchRecords(ctx, api.BatchPatchRecordsInput{
		SpaceID: "sp1", NodeID: "n_base1", TableID: tblID,
		Patches: []api.RecordCellPatch{
			{RecordID: r1.RecordID, Cells: map[string]any{fScore.FieldID: 95}},
			{RecordID: r2.RecordID, Cells: map[string]any{fScore.FieldID: 65}},
		},
		Actor: admin,
	})
	if err != nil || len(patched) != 2 {
		t.Fatalf("BatchPatchRecords: %+v, %v", patched, err)
	}

	// 2. QueryRecords filters, sorts, groups, and aggregates identically across engines.
	qRes, err := st.QueryRecords(ctx, api.QueryRecordsInput{
		SpaceID: "sp1", NodeID: "n_base1", TableID: tblID,
		FilterGroup: &api.ViewFilterGroup{
			Conjunction: "and",
			Conditions:  []api.ViewFilterCondition{{FieldID: fScore.FieldID, Operator: "gte", Value: 60}},
		},
		Sorts:        []api.ViewSortRule{{FieldID: fScore.FieldID, Desc: true}},
		GroupBy:      []string{fStatus.FieldID},
		Aggregations: map[string]string{fScore.FieldID: "sum"},
		Actor:        admin,
	})
	if err != nil || qRes.Total != 2 || len(qRes.Groups) != 2 {
		t.Fatalf("QueryRecords: %+v, %v", qRes, err)
	}
	if sum, ok := qRes.Aggregations[fScore.FieldID].(float64); !ok || sum != 160 {
		t.Fatalf("expected sum=160, got %#v", qRes.Aggregations[fScore.FieldID])
	}

	// 3. Record Rich Document Body (Notion-style record page) + search text extraction + deep clone.
	savedDoc, err := st.SaveRecordDoc(
		ctx, "sp1", "n_base1", tblID, r1.RecordID,
		map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "blockId": "blk_orig_1", "text": "Launch checklist"}}},
		"Launch checklist for Q4 release",
		admin,
	)
	if err != nil || savedDoc.RoomKey != "bitable-record:n_base1:"+r1.RecordID {
		t.Fatalf("SaveRecordDoc: %+v, %v", savedDoc, err)
	}
	hook := NewNodeLifecycleHook(h)
	txt, err := hook.ExtractIndexableText(ctx, "sp1", "n_base1")
	if err != nil || !strings.Contains(txt, "Launch checklist for Q4 release") {
		t.Fatalf("ExtractIndexableText missing record doc body: %q, %v", txt, err)
	}
	if err := hook.CloneNodeData(ctx, "sp1", "n_base1", "sp1", "n_base2", "u_admin", 2000); err != nil {
		t.Fatalf("CloneNodeData: %v", err)
	}
	clonedTxt, err := hook.ExtractIndexableText(ctx, "sp1", "n_base2")
	if err != nil || !strings.Contains(clonedTxt, "Launch checklist for Q4 release") {
		t.Fatalf("cloned base missing deep-copied record doc body: %q, %v", clonedTxt, err)
	}
}
