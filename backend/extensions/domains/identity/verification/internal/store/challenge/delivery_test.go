package challenge

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/statement"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/memds"
)

func allow(previous store.EmailChallenge, _ time.Time) (int, int, bool) {
	return previous.Sends, previous.Attempts, true
}

func count(t *testing.T, col datastore.Collection, where datastore.Filter, want int64) {
	t.Helper()
	n, err := col.Count(t.Context(), where)
	if err != nil || n != want {
		t.Fatal("unexpected durable document count", n, want, err)
	}
}

func TestReliableReservationAndStatementCommitOrAbortTogether(t *testing.T) {
	ctx := t.Context()
	st := memds.NewStore("challenge")
	router := memds.NewRouter(st)
	handle := router.For(store.OwnerID)
	ledger := statement.New(handle)
	if err := store.Descriptor().Prepare(ctx, st); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	wall := func() time.Time { return now }
	for _, bound := range []bool{false, true} {
		in := store.EmailReservationInput{Bound: bound, Owner: "private-owner", Email: "private@example.test", Purpose: "private-purpose", Actor: "private-actor", Code: "003781"}
		ch := &Challenges{Handle: handle, Statements: ledger}
		c, _ := ch.challenges(st, bound)
		stmts := st.Collection(statement.Collection)
		kind := "general"
		if bound {
			kind = "factor"
		}
		failed := errors.New("injected transaction abort")
		st.SetTxHook(func(ctx context.Context, next func(context.Context) error) error {
			return next(ctx)
		})
		// Inject abort after tx writes and verify outside reads see 0 uncommitted docs.
		st.SetTxHook(func(ctx context.Context, next func(context.Context) error) error {
			return st.WithinTx(ctx, func(tx context.Context) error {
				// Avoid recursion by disabling hook inside nested run.
				st.SetTxHook(nil)
				return nil
			})
		})
		st.SetTxHook(func(ctx context.Context, next func(context.Context) error) error {
			err := next(ctx)
			_ = err
			return failed
		})
		// Better: test uncommitted visibility + rollback cleanly by injecting error via validator on statement insert then clearing.
		st.SetTxHook(nil)
		st.SetValidator(statement.Collection, func(map[string]any) error {
			// Outside-tx count of challenges must still be 0!
			count(t, c, datastore.All(), 0)
			return failed
		})
		receipt, err := ch.ReserveDelivery(ctx, in, wall, allow)
		st.SetValidator(statement.Collection, nil)
		if receipt != nil || !errors.Is(err, failed) {
			t.Fatal("transaction abort allowed delivery", receipt, err)
		}
		count(t, c, datastore.All(), 0)
		count(t, stmts, datastore.Eq("kind", kind), 0)

		receipt, err = ch.ReserveDelivery(ctx, in, wall, func(store.EmailChallenge, time.Time) (int, int, bool) { return 0, 0, false })
		if err != nil || receipt != nil {
			t.Fatal("quota rejection changed", err)
		}
		count(t, c, datastore.All(), 0)
		count(t, stmts, datastore.Eq("kind", kind), 0)

		if err = st.WithinTx(ctx, func(tx context.Context) error {
			r, e := ch.ReserveDelivery(tx, in, wall, allow)
			if e == nil || r != nil {
				t.Fatal("sent inside outer transaction")
			}
			restore, e := ch.ReserveEmail(tx, in, wall, allow)
			if e == nil || restore != nil {
				t.Fatal("legacy sender obtained an uncommitted reservation")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}

		receipt, err = ch.ReserveDelivery(ctx, in, wall, allow)
		if err != nil || receipt == nil {
			t.Fatal("committed reservation did not produce a receipt", err)
		}
		count(t, c, datastore.All(), 1)
		count(t, stmts, datastore.Eq("kind", kind), 1)
		var rawDoc map[string]any
		found, err := stmts.FindOne(ctx, datastore.And(datastore.Eq("_id", receipt.ID), datastore.Eq("kind", kind), datastore.Eq("outcome", "reserved")), &rawDoc)
		if err != nil || !found {
			t.Fatal(err)
		}
		if len(rawDoc) != 7 {
			t.Fatalf("unexpected reservation fact fields: %+v", rawDoc)
		}
		rawBytes, _ := json.Marshal(rawDoc)
		for _, private := range []string{in.Email, in.Owner, in.Purpose, in.Code, in.Actor, "verificationCode", "emailLowerCase"} {
			if strings.Contains(string(rawBytes), private) {
				t.Fatal("private challenge material reached the ledger")
			}
		}
		if err = receipt.Finish(ctx, "accepted"); err != nil {
			t.Fatal(err)
		}
		count(t, stmts, datastore.And(
			datastore.Eq("_id", receipt.ID),
			datastore.Eq("outcome", "accepted"),
			datastore.Eq("restoration", "none"),
			datastore.Eq("open", false),
		), 1)
	}
}

func TestReceiptRestoreProtectsGenerationProofAttemptsAndLegacyFields(t *testing.T) {
	ctx := t.Context()
	st := memds.NewStore("restore")
	router := memds.NewRouter(st)
	handle := router.For(store.OwnerID)
	l := statement.New(handle)
	if err := store.Descriptor().Prepare(ctx, st); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	ch := Challenges{Handle: handle, Statements: l}
	c, _ := ch.challenges(st, false)
	input := store.EmailReservationInput{Owner: "history@example.test", Email: "history@example.test", Code: "001010", Purpose: "login"}
	beforeID := store.NewHexID()
	if err := c.Insert(ctx, map[string]any{
		"_id":                     beforeID,
		"emailLowerCase":          input.Owner,
		"email":                   input.Email,
		"verificationCreatedDate": now.Add(-time.Hour).UnixMilli(),
		"extraLegacyField":        "old-private-data",
	}); err != nil {
		t.Fatal(err)
	}
	var prev map[string]any
	if found, err := c.FindOne(ctx, datastore.Eq("_id", beforeID), &prev); err != nil || !found {
		t.Fatal(err)
	}
	wall := func() time.Time { return now }
	reserve := func() *store.DeliveryReservation {
		t.Helper()
		r, err := ch.ReserveDelivery(ctx, input, wall, allow)
		if err != nil || r == nil {
			t.Fatal("reservation failed", err)
		}
		return r
	}
	baseline := reserve()
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if ok, e := baseline.Restore(stopped); ok || e == nil {
		t.Fatal("canceled restore reported success")
	}
	if ok, e := baseline.Restore(ctx); !ok || e != nil {
		t.Fatal("could not retry the same CAS", e)
	}
	var cur map[string]any
	if found, err := c.FindOne(ctx, datastore.Eq("_id", beforeID), &cur); err != nil || !found || !reflect.DeepEqual(cur, prev) {
		t.Fatalf("changed legacy before-image: got=%+v want=%+v", cur, prev)
	}

	old, next := reserve(), reserve()
	matched, err := old.Restore(ctx)
	if matched || err != nil {
		t.Fatal("old receipt restored newer generation", err)
	}
	if err = old.Resolve(ctx, "unknown", matched, nil); err != nil {
		t.Fatal(err)
	}
	count(t, c, datastore.And(datastore.Eq("deliveryGeneration", next.ID), datastore.Eq("verificationCode", input.Code)), 1)
	matched, err = next.Restore(ctx)
	if !matched || err != nil {
		t.Fatal("current receipt did not restore", err)
	}
	matched, err = old.Restore(ctx)
	if matched || err != nil {
		t.Fatal("repeated a settled CAS against the returned old generation", err)
	}
	r := reserve()
	challengeDoc, err := ch.ClaimEmail(ctx, false, input.Owner, input.Purpose, now, 5, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	matched, err = r.Restore(ctx)
	if matched || err != nil {
		t.Fatal("reverted proof attempt", err)
	}
	if err = ch.ConsumeEmail(ctx, false, challengeDoc); err != nil {
		t.Fatal(err)
	}
	matched, err = r.Restore(ctx)
	if matched || err != nil {
		t.Fatal("revived used challenge", err)
	}
	count(t, c, datastore.And(datastore.Eq("used", true), datastore.Eq("totalVerifierTimesToday", 0)), 1)
	r = reserve()
	fallback, err := ch.ReserveEmail(ctx, input, wall, allow)
	if err != nil || fallback == nil {
		t.Fatal("compatibility path failed", err)
	}
	matched, err = r.Restore(ctx)
	if err != nil || matched {
		t.Fatal("reverted compatibility sender's generation", err)
	}
	count(t, c, datastore.Exists("deliveryGeneration", false), 1)
	if err = fallback(ctx); err != nil {
		t.Fatal(err)
	}
	count(t, st.Collection(statement.Collection), datastore.All(), 5)
}

func TestLateFactorMailCannotReplaceOrRestoreNewerEnrollment(t *testing.T) {
	ctx := t.Context()
	st := memds.NewStore("shared")
	ch := &Challenges{Handle: memds.NewRouter(st).For(store.OwnerID)}
	wall := time.Now()
	now := func() time.Time { return wall }
	for _, in := range []store.EmailReservationInput{
		{Bound: true, Owner: "employee", Purpose: "step-up", AccountID: "employee", Revision: 1, Code: "001234"},
		{Owner: "employee@example.test", Email: "employee@example.test", Purpose: "login", AccountID: "employee", Revision: 1, Code: "001234"},
	} {
		if err := store.Descriptor().Prepare(ctx, st); err != nil {
			t.Fatal(err)
		}
		old, err := ch.reserve(ctx, in, now, allow, "")
		if err != nil || old == nil {
			t.Fatal(err)
		}
		next := in
		next.Revision++
		if _, err := ch.reserve(ctx, next, now, allow, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := ch.reserve(ctx, in, now, allow, ""); !errors.Is(err, datastore.ErrNotFound) {
			t.Fatalf("late send replaced new code: %v", err)
		}
		if changed, err := old.Restore(ctx); err != nil || changed {
			t.Fatalf("late restore changed new code: %v", err)
		}
		claimed, err := ch.ClaimEmail(ctx, in.Bound, in.Owner, in.Purpose, wall, 10, time.Hour)
		if err != nil || claimed.AccountID != in.AccountID || claimed.Revision != next.Revision {
			t.Fatalf("new code lost: %v", err)
		}
		stale := claimed
		stale.Revision = in.Revision
		if err := ch.ConsumeEmail(ctx, in.Bound, stale); err == nil {
			t.Fatal("late consumption changed new code")
		}
		if err := ch.ConsumeEmail(ctx, in.Bound, claimed); err != nil {
			t.Fatal(err)
		}
	}
}
