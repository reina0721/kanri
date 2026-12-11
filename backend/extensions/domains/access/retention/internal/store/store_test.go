package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/access/retention/api"
)

type fixedClock struct{ t time.Time }

func (f fixedClock) Now() time.Time { return f.t }

type staticHandle struct {
	st  datastore.Store
	err error
}

func (h staticHandle) Store() (datastore.Store, error) {
	if h.err != nil {
		return nil, h.err
	}
	return h.st, nil
}
func (staticHandle) OnSwitch(func()) func() { return func() {} }
func (staticHandle) OwnerID() string        { return OwnerID }
func (staticHandle) StoreID() string        { return "test" }

func newTestStore(t *testing.T, clk fixedClock) (*Checker, *Store) {
	t.Helper()
	st := memstore.New("retention")
	for _, sc := range Schemas() {
		if err := st.EnsureSchema(context.Background(), sc); err != nil {
			t.Fatal(err)
		}
	}
	h := memstore.NewRouter(st, nil).For(OwnerID)
	chk := NewChecker(h, clk, nil)
	return chk, NewStore(h, chk, clk, nil)
}

func TestLegalHoldAndWORMSemanticsAndFailClosed(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	clk := fixedClock{t: now}
	chk, svc := newTestStore(t, clk)
	ctx := context.Background()

	// 1. Create folder-scoped Legal Hold.
	hold, err := svc.CreateLegalHold(ctx, api.CreateLegalHoldInput{
		CaseNumber:     "CASE-2026-001",
		Name:           "Litigation Preservation",
		Reason:         "SEC subpoena",
		ScopeType:      api.ScopeFolder,
		SpaceID:        "sp1",
		TargetID:       "dir1",
		ActorAccountID: "admin-1",
	})
	if err != nil {
		t.Fatalf("CreateLegalHold: %v", err)
	}

	// Child file delete/purge is BLOCKED, while overwrite (creating new immutable version) is ALLOWED.
	resDel, err := chk.CheckAllowed(ctx, api.CheckInput{
		SpaceID: "sp1", NodeID: "doc1", AncestorIDs: []string{"dir1"}, Operation: api.OpDelete,
	})
	if err != nil || resDel.Allowed || resDel.BlockedBy != "legal_hold" || resDel.CaseNumber != "CASE-2026-001" {
		t.Fatalf("expected legal_hold delete block, got res=%+v err=%v", resDel, err)
	}
	resEdit, err := chk.CheckAllowed(ctx, api.CheckInput{
		SpaceID: "sp1", NodeID: "doc1", AncestorIDs: []string{"dir1"}, Operation: api.OpOverwrite,
	})
	if err != nil || !resEdit.Allowed {
		t.Fatalf("expected legal_hold to allow versioned overwrite, got res=%+v err=%v", resEdit, err)
	}

	// Pin blob hash under hold and verify GC scanner returns it.
	hash := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := chk.PinBlob(ctx, hash, "hold", hold.HoldID, "sp1", "doc1", 0); err != nil {
		t.Fatalf("PinBlob: %v", err)
	}
	pinned, err := svc.PinnedBlobHashes(ctx)
	if err != nil || len(pinned) != 1 {
		t.Fatalf("expected 1 pinned blob hash, got %v err=%v", pinned, err)
	}

	// Release hold -> deletes allowed and explicit hold pin released.
	if _, err := svc.ReleaseLegalHold(ctx, hold.HoldID, "case closed", "admin-1"); err != nil {
		t.Fatalf("ReleaseLegalHold: %v", err)
	}
	resAfter, err := chk.CheckAllowed(ctx, api.CheckInput{
		SpaceID: "sp1", NodeID: "doc1", AncestorIDs: []string{"dir1"}, Operation: api.OpDelete,
	})
	if err != nil || !resAfter.Allowed {
		t.Fatalf("expected delete allowed after release, got res=%+v err=%v", resAfter, err)
	}
	pinnedAfter, _ := svc.PinnedBlobHashes(ctx) // Verify pins removed after release.
	if len(pinnedAfter) != 0 {
		t.Fatalf("expected 0 pinned blobs after hold release, got %d", len(pinnedAfter))
	}

	// 2. Create compliance-mode WORM policy with immutableEdits=true.
	worm, err := svc.CreateWORMPolicy(ctx, api.CreateWORMPolicyInput{
		Name:           "Financial 7Y WORM",
		Description:    "SOX 7-year lock",
		ScopeType:      api.ScopeSpace,
		SpaceID:        "sp2",
		TargetID:       "sp2",
		RetentionDays:  365,
		Mode:           api.WORMModeCompliance,
		ImmutableEdits: true,
		ActorAccountID: "admin-1",
	})
	if err != nil {
		t.Fatalf("CreateWORMPolicy: %v", err)
	}
	resWORM, err := chk.CheckAllowed(ctx, api.CheckInput{
		SpaceID: "sp2", NodeID: "doc2", NodeCreatedAt: now.Add(-24 * time.Hour).UnixMilli(), Operation: api.OpOverwrite,
	})
	if err != nil || resWORM.Allowed || resWORM.BlockedBy != "worm" {
		t.Fatalf("expected WORM overwrite block, got res=%+v err=%v", resWORM, err)
	}

	// Compliance-mode WORM rejects shortening, disabling, and deletion.
	shorter := 30
	if _, err := svc.UpdateWORMPolicy(ctx, api.UpdateWORMPolicyInput{PolicyID: worm.PolicyID, RetentionDays: &shorter}); !errors.Is(err, api.ErrComplianceProtected) {
		t.Fatalf("expected ErrComplianceProtected on shortening, got %v", err)
	}
	disabled := false
	if _, err := svc.UpdateWORMPolicy(ctx, api.UpdateWORMPolicyInput{PolicyID: worm.PolicyID, Enabled: &disabled}); !errors.Is(err, api.ErrComplianceProtected) {
		t.Fatalf("expected ErrComplianceProtected on disabling, got %v", err)
	}
	if err := svc.DeleteWORMPolicy(ctx, worm.PolicyID, "admin-1"); !errors.Is(err, api.ErrComplianceProtected) {
		t.Fatalf("expected ErrComplianceProtected on delete, got %v", err)
	}

	// Extending compliance retention period is allowed.
	longer := 730
	updated, err := svc.UpdateWORMPolicy(ctx, api.UpdateWORMPolicyInput{PolicyID: worm.PolicyID, RetentionDays: &longer})
	if err != nil || updated.RetentionDays != 730 {
		t.Fatalf("expected extension to 730 days to succeed, got %+v err=%v", updated, err)
	}

	// 3. Negative control: datastore failure MUST fail closed.
	brokenChk := NewChecker(staticHandle{err: errors.New("db down")}, clk, nil)
	resBroken, err := brokenChk.CheckAllowed(ctx, api.CheckInput{SpaceID: "sp1", NodeID: "doc1", Operation: api.OpDelete})
	if err == nil || resBroken.Allowed {
		t.Fatalf("expected fail-closed on datastore failure, got res=%+v err=%v", resBroken, err)
	}
}
