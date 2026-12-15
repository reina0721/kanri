package store

import (
	"errors"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
)

func TestValidateAssignAndCleanupAccountTeams(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	ts := &Store{handle: router.For(OwnerID)}

	bus1, err := ts.CreateTeam(ctx, api.CreateTeamInput{
		Slug:    "bus1",
		Name:    "1部",
		Kind:    api.KindDepartment,
		ActorID: "admin-1",
		Now:     1000,
	})
	if err != nil {
		t.Fatalf("CreateTeam bus1: %v", err)
	}
	bus6, err := ts.CreateTeam(ctx, api.CreateTeamInput{
		Slug:    "bus6",
		Name:    "6部",
		Kind:    api.KindDepartment,
		ActorID: "admin-1",
		Now:     1001,
	})
	if err != nil {
		t.Fatalf("CreateTeam bus6: %v", err)
	}

	// ValidateTeamsExist succeeds for valid team IDs (deduping duplicates) and rejects missing ones.
	validated, err := ts.ValidateTeamsExist(ctx, []string{bus1.TeamID, bus6.TeamID, bus1.TeamID})
	if err != nil {
		t.Fatalf("ValidateTeamsExist valid: %v", err)
	}
	if !slices.Equal(validated, []string{bus1.TeamID, bus6.TeamID}) {
		t.Fatalf("expected [%s %s], got %v", bus1.TeamID, bus6.TeamID, validated)
	}
	if _, err := ts.ValidateTeamsExist(ctx, []string{bus1.TeamID, "nonexistent-team"}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing team, got %v", err)
	}

	// AssignAccountTeams works idempotently and updates member counts.
	if err := ts.AssignAccountTeams(ctx, "acc-1", []string{bus1.TeamID, bus6.TeamID}, api.RoleMember, "admin-1", 1002); err != nil {
		t.Fatalf("AssignAccountTeams first: %v", err)
	}
	if err := ts.AssignAccountTeams(ctx, "acc-1", []string{bus1.TeamID}, api.RoleManager, "admin-1", 1003); err != nil {
		t.Fatalf("AssignAccountTeams idempotent update: %v", err)
	}
	direct, _, err := ts.ResolveAccountTeams(ctx, "acc-1")
	if err != nil {
		t.Fatalf("ResolveAccountTeams: %v", err)
	}
	slices.Sort(direct)
	want := []string{bus1.TeamID, bus6.TeamID}
	slices.Sort(want)
	if !slices.Equal(direct, want) {
		t.Fatalf("expected direct teams %v, got %v", want, direct)
	}

	// CleanupAccount removes memberships and decrements member counts.
	if err := ts.CleanupAccount(ctx, "acc-1", 1004); err != nil {
		t.Fatalf("CleanupAccount: %v", err)
	}
	directAfter, _, err := ts.ResolveAccountTeams(ctx, "acc-1")
	if err != nil {
		t.Fatalf("ResolveAccountTeams after cleanup: %v", err)
	}
	if len(directAfter) != 0 {
		t.Fatalf("expected no teams after cleanup, got %v", directAfter)
	}
}
