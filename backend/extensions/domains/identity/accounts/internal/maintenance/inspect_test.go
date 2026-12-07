package maintenance

import (
	"context"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/testdata/memds"
)

func TestInspectionOwnsItsIndexPlan(t *testing.T) {
	ctx := context.Background()
	ds := memds.NewStore("main")
	router := memds.NewRouter(ds)
	insp := Inspection(router.For(store.OwnerID))
	if insp.ID != "accounts" || insp.Version != 1 {
		t.Fatalf("unexpected inspection metadata: %+v", insp)
	}
	// Before schema preparation, missing indexes must be reported.
	findings, err := insp.Inspect(ctx)
	if err != nil {
		t.Fatalf("inspect before prepare: %v", err)
	}
	if len(findings) == 0 {
		t.Fatal("expected findings before EnsureSchema")
	}
	// After Prepare via Descriptor, zero findings.
	if err := store.Descriptor().Prepare(ctx, ds); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	findings, err = insp.Inspect(ctx)
	if err != nil {
		t.Fatalf("inspect after prepare: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("expected 0 findings after prepare, got %+v", findings)
	}
}

func TestRetentionCountsAccountsAuthDirectly(t *testing.T) {
	ctx := context.Background()
	ds := memds.NewStore("main")
	router := memds.NewRouter(ds)
	col := ds.Collection(store.ColUserAuths)
	if err := col.Insert(ctx, map[string]any{
		"UUID":                  "u1",
		"uid":                   int64(1),
		"token":                 "tok-1",
		"passwordHashHash":      "hash-1",
		"userDataBootstrapHint": "hint-1",
		"passwordHint":          "pw-hint",
		"authenticatorType":     "totp",
	}); err != nil {
		t.Fatal(err)
	}
	if err := col.Insert(ctx, map[string]any{
		"UUID":              "u2",
		"uid":               int64(2),
		"authenticatorType": "none",
	}); err != nil {
		t.Fatal(err)
	}

	tallies, err := Retention(router.For(store.OwnerID)).Count(ctx, time.Now())
	if err != nil {
		t.Fatalf("retention count: %v", err)
	}
	got := map[string]int64{}
	for _, row := range tallies {
		if row.Group != "retention-accounts-auth" {
			t.Fatalf("unexpected group %q", row.Group)
		}
		got[row.Class] = row.Count
	}
	want := map[string]int64{
		"records":               2,
		"tokenPresent":          1,
		"passwordDigestPresent": 1,
		"bootstrapHintPresent":  1,
		"passwordHintPresent":   1,
		"factorConfigured":      1,
	}
	for k, w := range want {
		if got[k] != w {
			t.Fatalf("tally %s = %d, want %d (all=%+v)", k, got[k], w, got)
		}
	}
}

func TestRepairAdvancesUserUIDSequence(t *testing.T) {
	ctx := context.Background()
	ds := memds.NewStore("main")
	router := memds.NewRouter(ds)
	for _, uid := range []int64{5, 12, 42} {
		if err := ds.Collection(store.ColUserAuths).Insert(ctx, map[string]any{"UUID": "u", "uid": uid}); err != nil {
			t.Fatal(err)
		}
	}
	if err := ds.Collection(store.ColSequenceValues).Insert(ctx, map[string]any{"_id": "user", "sequenceValue": int64(10)}); err != nil {
		t.Fatal(err)
	}

	repair, err := Repair(router.For(store.OwnerID))
	if err != nil {
		t.Fatalf("Repair: %v", err)
	}
	// Dry-run across multiple pages (limit=2) detects pending=1, changed=0.
	cp := port.Checkpoint{Owner: repair.ID, Version: repair.Version}
	for {
		var done bool
		cp, done, err = repair.Step(ctx, cp, port.Batch{Limit: 2, Apply: false})
		if err != nil {
			t.Fatalf("dry-run step: %v", err)
		}
		if done {
			break
		}
	}
	if cp.Checked != 1 || cp.Pending != 1 || cp.Changed != 0 {
		t.Fatalf("unexpected dry-run checkpoint: %+v", cp)
	}
	// Apply advances sequence-values to 42.
	cp = port.Checkpoint{Owner: repair.ID, Version: repair.Version}
	for {
		var done bool
		cp, done, err = repair.Step(ctx, cp, port.Batch{Limit: 2, Apply: true})
		if err != nil {
			t.Fatalf("apply step: %v", err)
		}
		if done {
			break
		}
	}
	if cp.Checked != 1 || cp.Pending != 1 || cp.Changed != 1 {
		t.Fatalf("unexpected apply checkpoint: %+v", cp)
	}
	var seq struct {
		SequenceValue int64 `json:"sequenceValue"`
	}
	found, err := ds.Collection(store.ColSequenceValues).FindOne(ctx, datastore.Eq("_id", "user"), &seq)
	if err != nil || !found || seq.SequenceValue != 42 {
		t.Fatalf("sequence not repaired: found=%v seq=%+v err=%v", found, seq, err)
	}
}
