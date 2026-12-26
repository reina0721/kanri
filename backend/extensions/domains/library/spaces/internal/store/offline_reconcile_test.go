package store

import (
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

func TestOfflineMutationsReconcileAndRecoveryVault(t *testing.T) {
	st, _, _, acl, _, _, clk := newWave3Fixture(t)
	ctx := t.Context()
	actor := testActor("u_offline", true)
	now := clk.Now().UnixMilli()
	_ = now

	sp, err := st.CreateSpace(ctx, api.CreateSpaceInput{
		Slug:  "offline-space",
		Name:  "Offline Space",
		Actor: actor,
		Now:   1000,
	})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}

	// 1. Reconcile two linked offline UUIDv7 docs in topological order (folder -> child doc).
	bodyA := "Links to 01950000-0000-7000-8000-000000000002"
	res, err := st.ReconcileOfflineMutations(ctx, api.OfflineReconcileInput{
		SpaceID: sp.SpaceID,
		Mutations: []api.OfflineMutationOp{
			{
				ClientNodeID: "01950000-0000-7000-8000-000000000001",
				Kind:         api.NodeKindFolder,
				Name:         "Offline Notes",
			},
			{
				ClientNodeID: "01950000-0000-7000-8000-000000000002",
				ParentID:     "01950000-0000-7000-8000-000000000001",
				Kind:         api.NodeKindFile,
				Name:         "DocA.kdoc",
				InlineText:   &bodyA,
			},
		},
		Actor: actor,
		Now:   2000,
	})
	if err != nil {
		t.Fatalf("ReconcileOfflineMutations: %v", err)
	}
	if len(res.Outcomes) != 2 || res.Outcomes[0].Status != "reconciled" || res.Outcomes[1].Status != "reconciled" {
		t.Fatalf("unexpected reconcile outcomes: %+v", res.Outcomes)
	}
	if res.Outcomes[1].NodeID != "01950000-0000-7000-8000-000000000002" {
		t.Fatalf("expected clientNodeId preserved verbatim, got %q", res.Outcomes[1].NodeID)
	}

	// 2. Replaying the same clientNodeId is idempotent (already_exists).
	replay, err := st.ReconcileOfflineMutations(ctx, api.OfflineReconcileInput{
		SpaceID: sp.SpaceID,
		Mutations: []api.OfflineMutationOp{
			{ClientNodeID: "01950000-0000-7000-8000-000000000002", ParentID: "01950000-0000-7000-8000-000000000001", Kind: api.NodeKindFile, Name: "DocA.kdoc", InlineText: &bodyA},
		},
		Actor: actor,
		Now:   2001,
	})
	if err != nil || len(replay.Outcomes) != 1 || replay.Outcomes[0].Status != "already_exists" {
		t.Fatalf("expected already_exists on idempotent replay, got %+v, %v", replay.Outcomes, err)
	}

	// 3. When target parent was deleted while offline, rescue node to personal Offline Recovery Vault with zero data loss!
	bodyOrphan := "Critical offline draft created under deleted folder"
	rescued, err := st.ReconcileOfflineMutations(ctx, api.OfflineReconcileInput{
		SpaceID: sp.SpaceID,
		Mutations: []api.OfflineMutationOp{
			{
				ClientNodeID: "01950000-0000-7000-8000-000000000099",
				ParentID:     "nonexistent_deleted_parent",
				Kind:         api.NodeKindFile,
				Name:         "OrphanDraft.kdoc",
				InlineText:   &bodyOrphan,
			},
		},
		Actor: actor,
		Now:   3000,
	})
	if err != nil || len(rescued.Outcomes) != 1 {
		t.Fatalf("ReconcileOfflineMutations(orphan): %+v, %v", rescued, err)
	}
	out := rescued.Outcomes[0]
	if out.Status != "rescued_to_recovery_vault" || out.Reason != "parent_deleted" || out.RescuedSpaceID == "" || out.RescuedParentID == "" {
		t.Fatalf("expected rescued_to_recovery_vault outcome, got %+v", out)
	}
	if out.NodeID != "01950000-0000-7000-8000-000000000099" {
		t.Fatalf("expected rescued node to retain clientNodeId, got %q", out.NodeID)
	}

	// 4. Negative control: unauthorized user cannot probe existing clientNodeId or write into another user's space;
	// offline reconcile rescues into the caller's own personal Offline Recovery Vault with reason permission_revoked.
	outsider := testActor("u_outsider", false)
	acl.nodeCaps["u_outsider|01950000-0000-7000-8000-000000000001"] = []string{}
	acl.nodeCaps["u_outsider|01950000-0000-7000-8000-000000000002"] = []string{}
	probeRes, err := st.ReconcileOfflineMutations(ctx, api.OfflineReconcileInput{
		SpaceID: sp.SpaceID,
		Mutations: []api.OfflineMutationOp{
			{
				ClientNodeID: "01950000-0000-7000-8000-000000000002",
				ParentID:     "01950000-0000-7000-8000-000000000001",
				Kind:         api.NodeKindFile,
				Name:         "Probed.kdoc",
				InlineText:   &bodyA,
			},
		},
		Actor: outsider,
		Now:   4000,
	})
	if err != nil || len(probeRes.Outcomes) != 1 {
		t.Fatalf("ReconcileOfflineMutations(outsider): %+v, %v", probeRes, err)
	}
	if probeRes.Outcomes[0].Status == "already_exists" {
		t.Fatalf("anti-enumeration breach: outsider learned existing clientNodeId: %+v", probeRes.Outcomes[0])
	}
	if probeRes.Outcomes[0].Status != "rescued_to_recovery_vault" {
		t.Fatalf("expected permission_revoked rescue into outsider recovery vault, got %+v", probeRes.Outcomes[0])
	}
}
