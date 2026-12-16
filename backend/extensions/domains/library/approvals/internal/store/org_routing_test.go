package store

import (
	"context"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/library/approvals/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/approvals/internal/approvals"
)

type fakeOrgTeams struct {
	orgCtx map[string]AccountOrgContext
	owners map[string][]TeamOwnerRef
}

func (f *fakeOrgTeams) ResolveAccountTeams(context.Context, string) ([]string, []string, error) {
	return nil, nil, nil
}
func (f *fakeOrgTeams) BatchTeamSummaries(context.Context, []string) (map[string]TeamSummary, error) {
	return nil, nil
}
func (f *fakeOrgTeams) MembershipEpoch(context.Context) (int64, error) { return 1, nil }
func (f *fakeOrgTeams) ResolveAccountOrgContext(_ context.Context, accountID string) (AccountOrgContext, error) {
	return f.orgCtx[accountID], nil
}
func (f *fakeOrgTeams) ResolveTeamOwners(_ context.Context, teamID string, _ bool) ([]TeamOwnerRef, error) {
	return f.owners[teamID], nil
}

func TestOrgAwareApprovalStageRoutingAndSuperiorEscalation(t *testing.T) {
	teams := &fakeOrgTeams{
		orgCtx: map[string]AccountOrgContext{
			"acc-dev": {
				ManagerAccountID: "acc-lead",
				AncestorManagers: []string{"acc-lead", "acc-vp"},
				PrimaryTeamID:    "team-fe",
			},
			"acc-lead": {
				ManagerAccountID: "acc-vp",
				AncestorManagers: []string{"acc-vp"},
				PrimaryTeamID:    "team-fe",
			},
		},
		owners: map[string][]TeamOwnerRef{
			"team-fe": {
				{TeamID: "team-fe", TeamName: "Frontend", LeadAccountID: "acc-lead", OwnerAccountIDs: []string{"acc-lead"}},
				{TeamID: "team-eng", TeamName: "Engineering", LeadAccountID: "acc-vp", OwnerAccountIDs: []string{"acc-vp"}},
			},
		},
	}
	s := &Store{teams: teams}
	cfg := cfgpkg.LoadSettings(t.Context(), nil)
	now := int64(1_700_000_000_000)

	// 1. Direct manager + department owner routing for acc-dev.
	stages, err := s.buildSubmitStagesForActor(t.Context(), api.SubmitInput{
		Actor: api.Actor{AccountID: "acc-dev"},
		Now:   now,
		Stages: []api.StageSpec{
			{Name: "Manager Review", ApproverMode: api.ApproverModeDirectManager, EscalateToSuperior: true},
			{Name: "Dept Owner Review", ApproverMode: api.ApproverModeDepartmentOwner},
		},
	}, cfg)
	if err != nil {
		t.Fatalf("buildSubmitStagesForActor: %v", err)
	}
	if len(stages) != 2 || !slices.Equal(stages[0].ReviewerAccountIDs, []string{"acc-lead"}) {
		t.Fatalf("expected stage 0 reviewer acc-lead, got %+v", stages[0])
	}
	if !slices.Equal(stages[1].ReviewerAccountIDs, []string{"acc-lead"}) {
		t.Fatalf("expected stage 1 dept owner acc-lead, got %+v", stages[1])
	}

	// 2. Self-approval guard: when acc-lead submits department_owner stage, walks up to ancestor owner acc-vp!
	leadStages, err := s.buildSubmitStagesForActor(t.Context(), api.SubmitInput{
		Actor: api.Actor{AccountID: "acc-lead"},
		Now:   now,
		Stages: []api.StageSpec{
			{Name: "Dept Owner Review", ApproverMode: api.ApproverModeDepartmentOwner},
		},
	}, cfg)
	if err != nil {
		t.Fatalf("lead buildSubmitStagesForActor: %v", err)
	}
	if !slices.Equal(leadStages[0].ReviewerAccountIDs, []string{"acc-vp"}) {
		t.Fatalf("expected ancestor owner acc-vp when submitter is primary team lead, got %+v", leadStages[0].ReviewerAccountIDs)
	}

	// 3. EscalateToSuperior escalates from acc-lead to acc-vp!
	targets := s.resolveEscalationTargets(t.Context(), requestDoc{SubmitterAccountID: "acc-dev"}, stages[0], cfg)
	if !slices.Equal(targets, []string{"acc-vp"}) {
		t.Fatalf("expected superior escalation target [acc-vp], got %v", targets)
	}
}
