package store

import (
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
)

func TestTeamACLCleanupAndSummary(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	if err := Descriptor().Prepare(ctx, st); err != nil {
		t.Fatal(err)
	}
	aclStore, err := New(router.For(OwnerID), nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := int64(1_700_000_000_000)

	if _, err := aclStore.CreateRules(ctx, []api.CreateRuleInput{
		{
			SpaceID: "sp-1", TargetKind: api.TargetSpace, TargetID: "sp-1",
			PrincipalKind: api.PrincipalTeam, PrincipalID: "team-eng",
			Effect: api.EffectAllow, Capabilities: []string{api.CapBrowse, api.CapPreview},
			InheritToChildren: true, ActorID: "acc-admin", Now: now,
		},
	}); err != nil {
		t.Fatalf("CreateRules sp-1: %v", err)
	}
	if _, err := aclStore.CreateRules(ctx, []api.CreateRuleInput{
		{
			SpaceID: "sp-2", TargetKind: api.TargetSpace, TargetID: "sp-2",
			PrincipalKind: api.PrincipalTeam, PrincipalID: "team-eng",
			Effect: api.EffectAllow, Capabilities: []string{api.CapBrowse},
			InheritToChildren: true, ActorID: "acc-admin", Now: now,
		},
	}); err != nil {
		t.Fatalf("CreateRules sp-2: %v", err)
	}

	cnt, err := aclStore.CountRulesForTeam(ctx, "team-eng")
	if err != nil || cnt != 2 {
		t.Fatalf("expected CountRulesForTeam=2, got %d err=%v", cnt, err)
	}
	direct, _, err := aclStore.ListRulesForTeam(ctx, "team-eng")
	if err != nil || len(direct) != 2 {
		t.Fatalf("expected 2 direct rules, got %d err=%v", len(direct), err)
	}

	epBefore, err := aclStore.SpaceACLEpoch(ctx, "sp-1")
	if err != nil {
		t.Fatal(err)
	}
	purged, err := aclStore.PurgeRulesForTeam(ctx, "team-eng", now+1000)
	if err != nil || purged != 2 {
		t.Fatalf("expected PurgeRulesForTeam=2, got %d err=%v", purged, err)
	}
	cntAfter, _ := aclStore.CountRulesForTeam(ctx, "team-eng")
	if cntAfter != 0 {
		t.Fatalf("expected 0 rules after purge, got %d", cntAfter)
	}
	epAfter, err := aclStore.SpaceACLEpoch(ctx, "sp-1")
	if err != nil || epAfter <= epBefore {
		t.Fatalf("expected space epoch bump after team ACL purge: before=%d after=%d err=%v", epBefore, epAfter, err)
	}
}
