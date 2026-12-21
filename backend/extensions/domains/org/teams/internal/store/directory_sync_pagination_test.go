package store

import (
	"fmt"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
)

var (
	_ api.DirectorySync      = (*Store)(nil)
	_ api.ExternalTeamLister = (*Store)(nil)
)

func TestSyncExternalMembersPaginatesBeyond500AndListsExternalTeams(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	ts := &Store{handle: router.For(OwnerID)}

	teamID, err := ts.UpsertExternalTeam(ctx, api.ExternalTeamInput{
		ExternalID: "scim:large-dept",
		Source:     "scim",
		Name:       "Large Engineering",
		Kind:       api.KindDepartment,
		ActorID:    "scim:tok-1",
		Now:        1000,
	})
	if err != nil {
		t.Fatalf("UpsertExternalTeam: %v", err)
	}

	// Seed 520 members (> 500 single page cap).
	initial := make([]string, 520)
	for i := range initial {
		initial[i] = fmt.Sprintf("acc-%04d", i)
	}
	if err := ts.SyncExternalMembers(ctx, teamID, initial, "scim:tok-1", 1001); err != nil {
		t.Fatalf("SyncExternalMembers initial: %v", err)
	}

	// Now reconcile down to only 5 members; all 515 stale members across BOTH pages must be removed!
	keep := initial[:5]
	if err := ts.SyncExternalMembers(ctx, teamID, keep, "scim:tok-1", 1002); err != nil {
		t.Fatalf("SyncExternalMembers reconcile: %v", err)
	}
	remaining, total, err := ts.ListMembers(ctx, teamID, 1, 50)
	if err != nil {
		t.Fatalf("ListMembers: %v", err)
	}
	if total != 5 || len(remaining) != 5 {
		t.Fatalf("expected exactly 5 remaining members after multi-page reconcile, got total=%d len=%d", total, len(remaining))
	}

	// Verify ListExternalTeams returns the synced group with pagination metadata.
	groups, gTotal, err := ts.ListExternalTeams(ctx, "scim", 1, 10)
	if err != nil || gTotal != 1 || len(groups) != 1 || groups[0].TeamID != teamID {
		t.Fatalf("unexpected ListExternalTeams result: total=%d groups=%+v err=%v", gTotal, groups, err)
	}
}
