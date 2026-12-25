package store

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/api"
)

type stubNodeLookup struct {
	nodes map[string]NodeMeta
}

func (s stubNodeLookup) LookupSpace(_ context.Context, _ string) (bool, error) { return true, nil }
func (s stubNodeLookup) LookupNode(_ context.Context, spaceID, nodeID string) (NodeMeta, error) {
	if m, ok := s.nodes[spaceID+":"+nodeID]; ok {
		return m, nil
	}
	return NodeMeta{}, nil
}

type stubACL struct {
	caps map[string][]string
}

func (s stubACL) Evaluate(_ context.Context, in EvaluateInput) (Decision, error) {
	return Decision{Capabilities: s.caps[in.AccountID]}, nil
}

func TestBitableLifecycleOptimisticLockAndFormIsolation(t *testing.T) {
	ms := memstore.New("data")
	router := memstore.NewRouter(ms, nil)
	st := New(Deps{
		Handle: router.For(OwnerID),
		NodeLookup: stubNodeLookup{
			nodes: map[string]NodeMeta{
				"spc_1:nod_1": {Exists: true, SpaceID: "spc_1", NodeID: "nod_1", Kind: "file"},
			},
		},
		ACL: stubACL{
			caps: map[string][]string{
				"acc_editor": {capPreview, capEdit},
				"acc_reader": {capPreview},
			},
		},
	})
	ctx := context.Background()
	editor := api.Actor{AccountID: "acc_editor"}
	reader := api.Actor{AccountID: "acc_reader"}
	stranger := api.Actor{AccountID: "acc_stranger"}

	// Negative control: stranger gets ErrNotFound on snapshot.
	if _, err := st.GetBaseSnapshot(ctx, "spc_1", "nod_1", stranger); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unauthorized user, got %v", err)
	}

	// Opening fresh base auto-bootstraps default table, fields, and views.
	snap, err := st.GetBaseSnapshot(ctx, "spc_1", "nod_1", editor)
	if err != nil {
		t.Fatalf("GetBaseSnapshot: %v", err)
	}
	if len(snap.Tables) != 1 || len(snap.Fields) < 4 || len(snap.Views) < 3 {
		t.Fatalf("expected bootstrapped table/fields/views, got %+v", snap)
	}
	tbl := snap.Tables[0]
	titleField := snap.Fields[0]

	// Negative control: reader cannot create records.
	if _, err := st.CreateRecord(ctx, api.CreateRecordInput{
		SpaceID: "spc_1", NodeID: "nod_1", TableID: tbl.TableID, Cells: map[string]any{titleField.FieldID: "Blocked"}, Actor: reader,
	}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for reader CreateRecord, got %v", err)
	}

	// Editor creates record with attachment blob reference.
	blobHash := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	rec, err := st.CreateRecord(ctx, api.CreateRecordInput{
		SpaceID: "spc_1",
		NodeID:  "nod_1",
		TableID: tbl.TableID,
		Cells: map[string]any{
			titleField.FieldID: "Launch Kanri Base",
			"att":              []any{map[string]any{"blobHash": blobHash, "name": "spec.pdf"}},
		},
		Actor: editor,
	})
	if err != nil || rec.Version != 1 {
		t.Fatalf("CreateRecord failed: rec=%+v err=%v", rec, err)
	}

	// Blob GC scanner reports referenced attachment hash.
	hashes, err := st.ReferencedBlobHashes(ctx)
	if err != nil {
		t.Fatalf("ReferencedBlobHashes: %v", err)
	}
	if _, ok := hashes[blobHash]; !ok {
		t.Fatalf("expected blob hash %s in ReferencedBlobHashes", blobHash)
	}

	// Optimistic concurrency patch succeeds on v1, rejects stale v1.
	v1 := int64(1)
	updated, err := st.PatchRecordCells(ctx, api.PatchRecordCellsInput{
		SpaceID: "spc_1", NodeID: "nod_1", TableID: tbl.TableID, RecordID: rec.RecordID,
		Cells:           map[string]any{titleField.FieldID: "Launch Kanri Base v2"},
		ExpectedVersion: &v1,
		Actor:           editor,
	})
	if err != nil || updated.Version != 2 {
		t.Fatalf("PatchRecordCells v1->v2 failed: %+v err=%v", updated, err)
	}
	if _, err := st.PatchRecordCells(ctx, api.PatchRecordCellsInput{
		SpaceID: "spc_1", NodeID: "nod_1", TableID: tbl.TableID, RecordID: rec.RecordID,
		Cells:           map[string]any{titleField.FieldID: "Stale write"},
		ExpectedVersion: &v1,
		Actor:           editor,
	}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("expected ErrConflict for stale version, got %v", err)
	}

	// Shareable Form View: private form rejects anonymous, public form allows submit without exposing rows.
	privForm, err := st.CreateView(ctx, api.CreateViewInput{
		SpaceID: "spc_1", NodeID: "nod_1", TableID: tbl.TableID, Name: "Internal Intake", Type: api.ViewForm, FormPublic: false, Actor: editor,
	})
	if err != nil || privForm.FormToken == "" {
		t.Fatalf("CreateView form failed: %+v err=%v", privForm, err)
	}
	if _, err := st.GetFormByToken(ctx, privForm.FormToken, nil); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for anonymous access to non-public form, got %v", err)
	}
	pub := true
	if _, err := st.UpdateView(ctx, api.UpdateViewInput{
		SpaceID: "spc_1", NodeID: "nod_1", ViewID: privForm.ViewID, FormPublic: &pub, Actor: editor,
	}); err != nil {
		t.Fatalf("UpdateView FormPublic: %v", err)
	}
	formMeta, err := st.GetFormByToken(ctx, privForm.FormToken, nil)
	if err != nil || len(formMeta.Fields) == 0 {
		t.Fatalf("GetFormByToken public failed: %+v err=%v", formMeta, err)
	}
	submitted, err := st.SubmitFormByToken(ctx, privForm.FormToken, map[string]any{titleField.FieldID: "External feedback"}, nil)
	if err != nil || submitted.SubmittedByFormID != privForm.ViewID {
		t.Fatalf("SubmitFormByToken failed: %+v err=%v", submitted, err)
	}
	page, err := st.ListRecords(ctx, "spc_1", "nod_1", tbl.TableID, reader, 1, 50)
	if err != nil || page.Total != 2 {
		t.Fatalf("expected 2 records after form submission, got total=%d err=%v", page.Total, err)
	}
}
