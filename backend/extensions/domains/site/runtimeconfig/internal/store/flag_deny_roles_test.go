package store

import (
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/api"
)

func TestEvaluateFlagDenyRolesPrecedenceAndOverrides(t *testing.T) {
	base := api.FeatureFlag{
		Key:            "new_editor",
		Enabled:        true,
		RolloutPercent: 100,
		AllowUIDs:      []int64{42},
		DenyUIDs:       []int64{99},
		AllowRoles:     []string{"beta_tester", "staff"},
		DenyRoles:      []string{"restricted_group"},
		Variant:        "v2",
	}

	// 1. killSwitch beats everything.
	ks := base
	ks.KillSwitch = true
	res := EvaluateFlag(ks, runtimecfg.FlagSubject{UID: 42, Roles: []string{"beta_tester"}})
	if res.Enabled || !res.KillSwitched || res.Reason != "kill_switch" {
		t.Fatalf("expected kill_switch, got %+v", res)
	}

	// 2. !enabled beats everything except killSwitch.
	dis := base
	dis.Enabled = false
	res = EvaluateFlag(dis, runtimecfg.FlagSubject{UID: 42, Roles: []string{"beta_tester"}})
	if res.Enabled || res.Reason != "disabled" {
		t.Fatalf("expected disabled, got %+v", res)
	}

	// 3. denyUids beats denyRoles, allowUids, allowRoles.
	res = EvaluateFlag(base, runtimecfg.FlagSubject{UID: 99, Roles: []string{"restricted_group", "beta_tester"}})
	if res.Enabled || res.Reason != "deny_uid" {
		t.Fatalf("expected deny_uid, got %+v", res)
	}

	// 4. denyRoles overrides allowUids, allowRoles, and rolloutPercent=100!
	res = EvaluateFlag(base, runtimecfg.FlagSubject{UID: 42, Roles: []string{"beta_tester", "restricted_group"}})
	if res.Enabled || res.Reason != "deny_role" {
		t.Fatalf("negative control failed: expected deny_role to override allowUids/allowRoles/rollout, got %+v", res)
	}

	// 5. allowUids beats allowRoles and rolloutPercent=0.
	zeroRollout := base
	zeroRollout.RolloutPercent = 0
	res = EvaluateFlag(zeroRollout, runtimecfg.FlagSubject{UID: 42, Roles: []string{"beta_tester"}})
	if !res.Enabled || res.Reason != "allow_uid" || res.Variant != "v2" {
		t.Fatalf("expected allow_uid, got %+v", res)
	}

	// 6. allowRoles works with rolloutPercent=0 when not denied.
	res = EvaluateFlag(zeroRollout, runtimecfg.FlagSubject{UID: 7, Roles: []string{"staff"}})
	if !res.Enabled || res.Reason != "allow_role" || res.Variant != "v2" {
		t.Fatalf("expected allow_role, got %+v", res)
	}
}

func TestDatastoreBackendDenyRolesAndSearchFlags(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("config")
	backend := NewDatastoreBackend(memstore.NewRouter(st, nil).For(OwnerID))
	svc, err := NewService(Options{Backend: backend})
	if err != nil {
		t.Fatal(err)
	}

	created, err := svc.CreateFlag(ctx, api.CreateFlagInput{
		Key:            "ai_summary",
		Description:    "Automated document digest",
		Enabled:        true,
		RolloutPercent: 0,
		AllowRoles:     []string{"staff", "beta"},
		DenyRoles:      []string{"contractor", "contractor"},
		ActorAccountID: "admin-1",
	})
	if err != nil {
		t.Fatalf("CreateFlag: %v", err)
	}
	if len(created.DenyRoles) != 1 || created.DenyRoles[0] != "contractor" {
		t.Fatalf("expected normalized denyRoles=[contractor], got %v", created.DenyRoles)
	}

	if _, err := svc.CreateFlag(ctx, api.CreateFlagInput{
		Key:            "dark_mode",
		Description:    "Theme toggle",
		Enabled:        true,
		RolloutPercent: 100,
		ActorAccountID: "admin-1",
	}); err != nil {
		t.Fatalf("CreateFlag dark_mode: %v", err)
	}

	// Patch denyRoles and verify reload from datastore.
	nextDeny := []string{"intern", "contractor"}
	patched, err := svc.UpdateFlag(ctx, "ai_summary", api.PatchFlagInput{
		DenyRoles:      &nextDeny,
		ActorAccountID: "admin-1",
	})
	if err != nil {
		t.Fatalf("UpdateFlag: %v", err)
	}
	if len(patched.DenyRoles) != 2 || patched.DenyRoles[0] != "contractor" || patched.DenyRoles[1] != "intern" {
		t.Fatalf("unexpected patched denyRoles: %v", patched.DenyRoles)
	}

	// Search by key substring and by description substring.
	byKey, total, err := svc.SearchFlags(ctx, "DARK", 1, 10)
	if err != nil || total != 1 || len(byKey) != 1 || byKey[0].Key != "dark_mode" {
		t.Fatalf("SearchFlags by key: got=%+v total=%d err=%v", byKey, total, err)
	}
	byDesc, total, err := svc.SearchFlags(ctx, "digest", 1, 10)
	if err != nil || total != 1 || len(byDesc) != 1 || byDesc[0].Key != "ai_summary" {
		t.Fatalf("SearchFlags by description: got=%+v total=%d err=%v", byDesc, total, err)
	}
}
