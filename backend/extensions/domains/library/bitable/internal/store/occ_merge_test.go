package store

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/api"
)

func TestBitableThreeWayAutoMergeAndIncrementalViewPatch(t *testing.T) {
	ms := memstore.New("bitable")
	router := memstore.NewRouter(ms, nil)
	st := New(Deps{Handle: router.For(OwnerID)})
	ctx := context.Background()
	alice := api.Actor{AccountID: "acc_alice", SuperAdmin: true}
	bob := api.Actor{AccountID: "acc_bob", SuperAdmin: true}

	snap, err := st.GetBaseSnapshot(ctx, "sp1", "n_occ", alice)
	if err != nil || len(snap.Tables) == 0 || len(snap.Views) == 0 {
		t.Fatalf("GetBaseSnapshot: %+v, %v", snap, err)
	}
	tblID := snap.Tables[0].TableID
	fTitle := snap.Fields[0].FieldID
	fStatus := snap.Fields[1].FieldID
	view := snap.Views[0]

	rec, err := st.CreateRecord(ctx, api.CreateRecordInput{
		SpaceID: "sp1", NodeID: "n_occ", TableID: tblID,
		Cells: map[string]any{fTitle: "Initial", fStatus: "todo"},
		Actor: alice,
	})
	if err != nil || rec.Version != 1 {
		t.Fatalf("CreateRecord: %+v, %v", rec, err)
	}

	// Alice updates Title (v1 -> v2).
	v1 := int64(1)
	recV2, err := st.PatchRecordCells(ctx, api.PatchRecordCellsInput{
		SpaceID: "sp1", NodeID: "n_occ", TableID: tblID, RecordID: rec.RecordID,
		Cells:           map[string]any{fTitle: "Alice Title"},
		BaseCells:       map[string]any{fTitle: "Initial"},
		ExpectedVersion: &v1,
		Actor:           alice,
	})
	if err != nil || recV2.Version != 2 {
		t.Fatalf("Alice patch v1->v2: %+v, %v", recV2, err)
	}

	// Bob concurrently updates Status with stale ExpectedVersion=1 and BaseCells={fStatus: "todo"}.
	// Disjoint column -> 3-way auto-merge succeeds and commits v3!
	recV3, err := st.PatchRecordCells(ctx, api.PatchRecordCellsInput{
		SpaceID: "sp1", NodeID: "n_occ", TableID: tblID, RecordID: rec.RecordID,
		Cells:           map[string]any{fStatus: "in_progress"},
		BaseCells:       map[string]any{fStatus: "todo"},
		ExpectedVersion: &v1,
		Actor:           bob,
	})
	if err != nil || recV3.Version != 3 {
		t.Fatalf("expected disjoint 3-way auto-merge to succeed at v3, got rec=%+v err=%v", recV3, err)
	}
	if recV3.Cells[fTitle] != "Alice Title" || recV3.Cells[fStatus] != "in_progress" {
		t.Fatalf("expected merged cells to keep both edits, got %+v", recV3.Cells)
	}

	// Bob now tries to update Title with stale ExpectedVersion=1 and BaseCells={fTitle: "Initial"}.
	// Same column was modified by Alice -> must return enriched ConflictError (409)!
	_, err = st.PatchRecordCells(ctx, api.PatchRecordCellsInput{
		SpaceID: "sp1", NodeID: "n_occ", TableID: tblID, RecordID: rec.RecordID,
		Cells:           map[string]any{fTitle: "Bob Conflicting Title"},
		BaseCells:       map[string]any{fTitle: "Initial"},
		ExpectedVersion: &v1,
		Actor:           bob,
	})
	var ce api.ConflictError
	if !errors.As(err, &ce) || !errors.Is(err, api.ErrConflict) {
		t.Fatalf("expected ConflictError on same-column conflict, got %v", err)
	}
	if ce.ExpectedVersion != 1 || ce.CurrentVersion != 3 || ce.CurrentCells[fTitle] != "Alice Title" {
		t.Fatalf("unexpected ConflictError payload: %+v", ce)
	}

	// BatchPatchRecords also supports disjoint 3-way auto-merge.
	v2 := int64(2)
	batchRes, err := st.BatchPatchRecords(ctx, api.BatchPatchRecordsInput{
		SpaceID: "sp1", NodeID: "n_occ", TableID: tblID,
		Patches: []api.RecordCellPatch{{
			RecordID:        rec.RecordID,
			Cells:           map[string]any{fTitle: "Alice Title Updated"},
			BaseCells:       map[string]any{fTitle: "Alice Title"},
			ExpectedVersion: &v2,
		}},
		Actor: alice,
	})
	if err != nil || len(batchRes) != 1 || batchRes[0].Version != 4 || batchRes[0].Cells[fStatus] != "in_progress" {
		t.Fatalf("BatchPatchRecords disjoint auto-merge failed: res=%+v err=%v", batchRes, err)
	}

	// UpdateView merges top-level config keys without wiping omitted keys.
	updatedView, err := st.UpdateView(ctx, api.UpdateViewInput{
		SpaceID: "sp1", NodeID: "n_occ", ViewID: view.ViewID,
		Config:    map[string]any{"density": "compact", "hiddenFields": []string{fStatus}},
		HasConfig: true,
		Actor:     alice,
	})
	if err != nil {
		t.Fatalf("UpdateView initial config: %v", err)
	}
	updatedView2, err := st.UpdateView(ctx, api.UpdateViewInput{
		SpaceID: "sp1", NodeID: "n_occ", ViewID: updatedView.ViewID,
		Config:    map[string]any{"frozenCols": 2},
		HasConfig: true,
		Actor:     bob,
	})
	if err != nil {
		t.Fatalf("UpdateView incremental config: %v", err)
	}
	if updatedView2.Config["density"] != "compact" || updatedView2.Config["frozenCols"] != int64(2) {
		t.Fatalf("expected incremental UpdateView to preserve density and set frozenCols, got %#v", updatedView2.Config)
	}
}
