package challenge

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/statement"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type transactionFunc func(context.Context, func(context.Context) error) error

func (f transactionFunc) Within(ctx context.Context, run func(context.Context) error) error {
	return f(ctx, run)
}

func allow(previous store.EmailChallenge, _ time.Time) (int, int, bool) {
	return previous.Sends, previous.Attempts, true
}

func count(t *testing.T, col *mongo.Collection, where bson.M, want int64) {
	t.Helper()
	n, err := col.CountDocuments(t.Context(), where)
	if err != nil || n != want {
		t.Fatal("unexpected durable document count", n, want, err)
	}
}

func TestReliableReservationAndStatementCommitOrAbortTogether(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	adapter := mongoadapters.ForDatabase(db)
	ledger := statement.New(adapter.Connection())
	if err := ledger.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureUserFactorIndexes(ctx, db, adapter); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	wall := func() time.Time { return now }
	for _, bound := range []bool{false, true} {
		in := store.EmailReservationInput{Bound: bound, Owner: "private-owner", Email: "private@example.test", Purpose: "private-purpose", Actor: "private-actor", Code: "003781"}
		ch := &Challenges{DB: adapter.Connection(), Tx: adapter, Statements: ledger}
		c, _ := ch.challenges(bound)
		stmts := db.Collection(statement.Collection)
		kind := "general"
		if bound {
			kind = "factor"
		}
		failed := errors.New("injected transaction abort")
		ch.Tx = transactionFunc(func(ctx context.Context, run func(context.Context) error) error {
			return adapter.Within(ctx, func(tx context.Context) error {
				if err := run(tx); err != nil {
					return err
				}
				// Independent reads cannot see an uncommitted code or receipt.
				count(t, c, bson.M{}, 0)
				count(t, stmts, bson.M{"kind": kind}, 0)
				return failed
			})
		})
		receipt, err := ch.ReserveDelivery(ctx, in, wall, allow)
		if receipt != nil || !errors.Is(err, failed) {
			t.Fatal("transaction abort allowed delivery")
		}
		count(t, c, bson.M{}, 0)
		count(t, stmts, bson.M{"kind": kind}, 0)
		ch.Tx = adapter
		receipt, err = ch.ReserveDelivery(ctx, in, wall, func(store.EmailChallenge, time.Time) (int, int, bool) { return 0, 0, false })
		if err != nil || receipt != nil {
			t.Fatal("quota rejection changed", err)
		}
		count(t, c, bson.M{}, 0)
		count(t, stmts, bson.M{"kind": kind}, 0)
		if err = adapter.Within(ctx, func(tx context.Context) error {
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
		ch.Tx = transactionFunc(func(ctx context.Context, run func(context.Context) error) error {
			if err := adapter.Within(ctx, func(tx context.Context) error {
				if err := run(tx); err != nil {
					return err
				}
				return failed
			}); !errors.Is(err, failed) {
				return errors.New("first attempt did not abort")
			}
			return adapter.Within(ctx, run)
		})
		receipt, err = ch.ReserveDelivery(ctx, in, wall, allow)
		if err != nil || receipt == nil {
			t.Fatal("committed retry did not produce a receipt", err)
		}
		count(t, c, bson.M{}, 1)
		count(t, stmts, bson.M{"kind": kind}, 1)
		oid, _ := bson.ObjectIDFromHex(receipt.ID)
		raw, err := stmts.FindOne(ctx, bson.M{"_id": oid, "kind": kind, "outcome": "reserved"}).Raw()
		if err != nil {
			t.Fatal(err)
		}
		fields, err := raw.Elements()
		if err != nil || len(fields) != 7 {
			t.Fatal("unexpected reservation fact fields")
		}
		for _, private := range []string{in.Email, in.Owner, in.Purpose, in.Code, in.Actor, "verificationCode", "emailLowerCase"} {
			if bytes.Contains(raw, []byte(private)) {
				t.Fatal("private challenge material reached the ledger")
			}
		}
		if err = receipt.Finish(ctx, "accepted"); err != nil {
			t.Fatal(err)
		}
		count(t, stmts, bson.M{"_id": oid, "outcome": "accepted", "restoration": "none", "open": false}, 1)
	}
}

func TestReceiptRestoreProtectsGenerationProofAttemptsAndLegacyBSON(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	adapter := mongoadapters.ForDatabase(db)
	l := statement.New(adapter.Connection())
	if err := l.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureUserFactorIndexes(ctx, db, adapter); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	ch := Challenges{DB: adapter.Connection(), Tx: adapter, Statements: l}
	c, _ := ch.challenges(false)
	input := store.EmailReservationInput{Owner: "history@example.test", Email: "history@example.test", Code: "001010", Purpose: "login"}
	before, err := c.InsertOne(ctx, bson.D{{Key: "emailLowerCase", Value: input.Owner}, {Key: "email", Value: input.Email}, {Key: "verificationCreatedDate", Value: now.Add(-time.Hour).UnixMilli()}, {Key: "extraLegacyField", Value: "old-private-data"}})
	if err != nil {
		t.Fatal(err)
	}
	prev, err := c.FindOne(ctx, bson.M{"_id": before.InsertedID}).Raw()
	if err != nil {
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
	// A transient write error permits the live request to retry the same CAS.
	baseline := reserve()
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if ok, e := baseline.Restore(stopped); ok || e == nil {
		t.Fatal("canceled restore reported success")
	}
	if ok, e := baseline.Restore(ctx); !ok || e != nil {
		t.Fatal("could not retry the same CAS", e)
	}
	raw, err := c.FindOne(ctx, bson.M{"_id": before.InsertedID}).Raw()
	if err != nil || !bytes.Equal(raw, prev) {
		t.Fatal("changed legacy BSON before-image")
	}
	// Same clock, same generated code and same attempt counter:
	// only the receipt generation distinguishes the two reliable reservations.
	old, next := reserve(), reserve()
	matched, err := old.Restore(ctx)
	if matched || err != nil {
		t.Fatal("old receipt restored newer generation", err)
	}
	if err = old.Resolve(ctx, "unknown", matched, nil); err != nil {
		t.Fatal(err)
	}
	oid, _ := bson.ObjectIDFromHex(next.ID)
	count(t, c, bson.M{"deliveryGeneration": oid, "verificationCode": input.Code}, 1)
	matched, err = next.Restore(ctx)
	if !matched || err != nil {
		t.Fatal("current receipt did not restore", err)
	}
	matched, err = old.Restore(ctx)
	if matched || err != nil {
		t.Fatal("repeated a settled CAS against the returned old generation", err)
	}
	r := reserve()
	challenge, err := ch.ClaimEmail(ctx, false, input.Owner, input.Purpose, now, 5, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	matched, err = r.Restore(ctx)
	if matched || err != nil {
		t.Fatal("reverted proof attempt", err)
	}
	if err = ch.ConsumeEmail(ctx, false, challenge); err != nil {
		t.Fatal(err)
	}
	matched, err = r.Restore(ctx)
	if matched || err != nil {
		t.Fatal("revived used challenge", err)
	}
	count(t, c, bson.M{"used": true, "totalVerifierTimesToday": 0}, 1)
	r = reserve()
	fallback, err := ch.ReserveEmail(ctx, input, wall, allow)
	if err != nil || fallback == nil {
		t.Fatal("compatibility path failed", err)
	}
	matched, err = r.Restore(ctx)
	if err != nil || matched {
		t.Fatal("reverted compatibility sender's generation", err)
	}
	count(t, c, bson.M{"deliveryGeneration": bson.M{"$exists": false}}, 1)
	if err = fallback(ctx); err != nil {
		t.Fatal(err)
	}
	count(t, db.Collection(statement.Collection), bson.M{}, 5)
}
