package store

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/tasks/api"
)

func TestTasksLifecyclePrivacyAndDocCheckboxSync(t *testing.T) {
	ms := memstore.New("data")
	router := memstore.NewRouter(ms, nil)
	st := New(Deps{Handle: router.For(OwnerID)})
	ctx := context.Background()

	alice := api.Actor{AccountID: "acc_alice"}
	bob := api.Actor{AccountID: "acc_bob"}
	stranger := api.Actor{AccountID: "acc_stranger"}

	// Create task assigned to bob.
	tsk, err := st.CreateTask(ctx, api.CreateTaskInput{
		Title:       "Review Q4 roadmap",
		Priority:    "p1",
		AssigneeIDs: []string{"acc_bob"},
		Actor:       alice,
	})
	if err != nil || tsk.Status != api.StatusOpen {
		t.Fatalf("CreateTask failed: %+v err=%v", tsk, err)
	}

	// Negative control: stranger cannot list or mutate Alice/Bob's task.
	strangerList, err := st.ListMyTasks(ctx, "all", "all", stranger)
	if err != nil || len(strangerList) != 0 {
		t.Fatalf("expected 0 tasks for stranger, got %+v err=%v", strangerList, err)
	}
	done := api.StatusDone
	if _, err := st.UpdateTask(ctx, api.UpdateTaskInput{TaskID: tsk.TaskID, Status: &done, Actor: stranger}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for stranger UpdateTask, got %v", err)
	}

	// Bob completes the task.
	completed, err := st.UpdateTask(ctx, api.UpdateTaskInput{TaskID: tsk.TaskID, Status: &done, Actor: bob})
	if err != nil || completed.Status != api.StatusDone || completed.CompletedAt == nil {
		t.Fatalf("Bob UpdateTask failed: %+v err=%v", completed, err)
	}

	// Bidirectional Cloud Doc checkbox sync (idempotent by sourceBlockRef).
	synced, err := st.SyncDocTasks(ctx, "spc_1", "nod_1", []api.DocCheckboxItem{
		{BlockRef: "line:4", Title: "Ship Kanri Base", Checked: false},
		{BlockRef: "line:5", Title: "Verify Linux build", Checked: true},
	}, alice)
	if err != nil || len(synced) != 2 {
		t.Fatalf("SyncDocTasks initial failed: %+v err=%v", synced, err)
	}
	// Re-sync updating line:4 to checked updates existing task instead of duplicating.
	resynced, err := st.SyncDocTasks(ctx, "spc_1", "nod_1", []api.DocCheckboxItem{
		{BlockRef: "line:4", Title: "Ship Kanri Base", Checked: true},
	}, alice)
	if err != nil || len(resynced) != 1 || resynced[0].TaskID != synced[0].TaskID || resynced[0].Status != api.StatusDone {
		t.Fatalf("SyncDocTasks update failed: %+v err=%v", resynced, err)
	}
}
