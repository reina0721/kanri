package repairrunner

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

type staticHandle struct{ ds datastore.Store }

func (h staticHandle) OwnerID() string                 { return OwnerID }
func (h staticHandle) StoreID() string                 { return h.ds.ID() }
func (h staticHandle) Store() (datastore.Store, error) { return h.ds, nil }
func (h staticHandle) OnSwitch(func()) func()          { return func() {} }

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time { return c.now }

func TestRunnerPlanApplyVerifyAndLeaseContention(t *testing.T) {
	ctx := t.Context()
	ds := memstore.New("maint-test")
	clk := &fakeClock{now: time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)}
	r := Runner{Handle: staticHandle{ds: ds}, Clock: clk}

	if d := Descriptor(); d.OwnerID != OwnerID || d.DefaultRole != storage.RoleConfig {
		t.Fatalf("unexpected descriptor: %+v", d)
	}

	def := strings.Repeat("a", 64)
	remaining := int64(2)
	makeRepair := func(id string) maintenance.Repair {
		rep, err := maintenance.NewRepair(
			id,
			1,
			def,
			func(maintenance.Checkpoint) bool { return true },
			func(_ context.Context, cp maintenance.Checkpoint, batch maintenance.Batch) (maintenance.Checkpoint, bool, error) {
				if batch.Apply {
					if remaining > 0 {
						remaining--
						cp.Checked++
						cp.Pending++
						cp.Changed++
					}
					cp.Cursor++
					return cp, remaining == 0, nil
				}
				cp.Checked += remaining
				cp.Pending += remaining
				cp.Cursor++
				return cp, true, nil
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}

	rep := makeRepair("sample.repair")

	planned, err := r.RunRepairs(ctx, "plan", []maintenance.Repair{rep})
	if err != nil || len(planned) != 1 || planned[0].State != "pending" {
		t.Fatalf("plan = (%+v, %v)", planned, err)
	}

	applied, err := r.RunRepairs(ctx, "apply", []maintenance.Repair{rep})
	if err != nil || len(applied) != 1 || applied[0].State != "applied" || applied[0].Changed != 2 {
		t.Fatalf("apply = (%+v, %v)", applied, err)
	}

	verified, err := r.RunRepairs(ctx, "verify", []maintenance.Repair{rep})
	if err != nil || len(verified) != 1 || verified[0].State != "clean" {
		t.Fatalf("verify = (%+v, %v)", verified, err)
	}

	// Simulate active lease owned by another worker -> ErrBusy.
	other := checkpoint{
		ID:         "busy.repair",
		Version:    1,
		Digest:     def,
		Fence:      1,
		Owner:      "other-worker",
		Status:     "running",
		LeaseUntil: clk.now.Add(30 * time.Second),
	}
	if err := ds.Collection(ledgerName).Insert(ctx, other); err != nil {
		t.Fatal(err)
	}
	busyRep := makeRepair("busy.repair")
	if _, err := r.RunRepairs(ctx, "apply", []maintenance.Repair{busyRep}); !errors.Is(err, ErrBusy) {
		t.Fatalf("expected ErrBusy on active lease, got %v", err)
	}

	// Advance clock past lease expiry -> takeover succeeds.
	clk.now = clk.now.Add(2 * time.Minute)
	if _, err := r.RunRepairs(ctx, "apply", []maintenance.Repair{busyRep}); err != nil {
		t.Fatalf("expected takeover after lease expiry, got %v", err)
	}
}
