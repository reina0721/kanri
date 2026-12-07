package statement

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestRestartReviewAndLateSMTPFactsAreFenced(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	adapter := mongoadapters.ForDatabase(db)
	l := New(adapter.Connection())
	if err := l.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	expected := time.Now().UTC().Truncate(time.Millisecond)
	id := bson.NewObjectID()
	if err := l.Reserve(ctx, db, id, false, expected); err == nil {
		t.Fatal("wrote outside reservation transaction")
	}
	if err := adapter.Within(ctx, func(tx context.Context) error { return l.Reserve(tx, db, id, false, expected) }); err != nil {
		t.Fatal(err)
	}
	restarted := New(adapter.Connection())
	get := func(want int) []Item {
		t.Helper()
		items, err := restarted.Pending(ctx, expected, "")
		if err != nil || len(items) != want {
			t.Fatal("wrong review count", len(items), err)
		}
		return items
	}
	stale := get(1)[0]
	if stale.ID != id.Hex() || stale.Restoration != "pending" || stale.Outcome != "reserved" {
		t.Fatal("crash window lost")
	}
	var acknowledges atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := restarted.Acknowledge(ctx, stale.ID, expected, stale.Revision)
			if err != nil {
				t.Error(err)
			}
			if ok {
				acknowledges.Add(1)
			}
		}()
	}
	wg.Wait()
	if acknowledges.Load() != 1 {
		t.Fatal("review CAS admitted more than one operator")
	}
	get(0)
	// An unacknowledged provider response after the manual review remains
	// uncertain, even when the live challenge CAS did succeed.
	if err := l.Rejected(ctx, id, "unknown", true, nil); err != nil {
		t.Fatal(err)
	}
	late := get(1)[0]
	if late.Outcome != "unknown" || late.Restoration != "restored" || late.Revision <= stale.Revision {
		t.Fatal("late evidence lost")
	}
	if ok, err := l.Acknowledge(ctx, late.ID, expected, stale.Revision); err != nil || ok {
		t.Fatal("stale review hid new evidence", err)
	}
	if ok, err := l.Acknowledge(ctx, late.ID, expected.Add(-time.Millisecond), late.Revision); err != nil || ok {
		t.Fatal("review ignored age", err)
	}
	if ok, err := l.Acknowledge(ctx, late.ID, expected, late.Revision); err != nil || !ok {
		t.Fatal("review not saved", err)
	}
	if err := l.Rejected(ctx, id, "unknown", true, nil); err != nil {
		t.Fatal("duplicate reporting failed", err)
	}
	get(0)
	if err := l.Accepted(ctx, id, "accepted"); err == nil {
		t.Fatal("conflicting callback replaced actual outcome")
	}
	var receipt struct {
		Outcome          string
		Restoration      string
		ReviewedRevision int64 `bson:"reviewedRevision"`
	}
	if err := db.Collection(Collection).FindOne(ctx, bson.M{"_id": id}).Decode(&receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Outcome != "unknown" || receipt.Restoration != "restored" || receipt.ReviewedRevision != late.Revision {
		t.Fatal("review fabricated delivery facts")
	}

	id = bson.NewObjectID()
	if err := adapter.Within(ctx, func(tx context.Context) error { return l.Reserve(tx, db, id, true, expected) }); err != nil {
		t.Fatal(err)
	}
	if err := l.Rejected(ctx, id, "rejected", false, errors.New("private SMTP credentials sentinel")); err != nil {
		t.Fatal(err)
	}
	failed := get(1)[0]
	if failed.Kind != "factor" || failed.Restoration != "failed" {
		t.Fatal("lost failed repair")
	}
	if err := l.Rejected(ctx, id, "rejected", false, nil); err != nil {
		t.Fatal(err)
	}
	get(0)
}

func TestReviewPagesHaveStableOrderAndOnlyFixedFields(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	l := New(mongoadapters.ForDatabase(db).Connection())
	if err := l.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	col := db.Collection(Collection)
	now := time.Now().UTC().Truncate(time.Millisecond)
	rows := make([]any, 0, 46)
	for i := 0; i < 46; i++ {
		at := now.Add(-time.Duration(i%2) * time.Hour)
		if i == 45 {
			at = now.Add(time.Hour)
		}
		rows = append(rows, bson.M{"_id": bson.NewObjectID(), "kind": "general", "reservedAt": at, "revision": int64(1), "outcome": "reserved", "restoration": "pending", "open": true, "unrelatedPrivateField": "private-fake-secret"})
	}
	if _, err := col.InsertMany(ctx, rows); err != nil {
		t.Fatal(err)
	}
	one, err := l.Pending(ctx, now, "")
	if err != nil || len(one) != 33 {
		t.Fatal("page one did not reserve a lookahead", err)
	}
	last := one[31]
	if ok, err := l.Acknowledge(ctx, last.ID, now, last.Revision); !ok || err != nil {
		t.Fatal("acknowledging cursor failed", err)
	}
	two, err := l.Pending(ctx, now, last.ID)
	if err != nil || len(two) != 13 || two[0].ID != one[32].ID {
		t.Fatal("cursor lost items", len(two), err)
	}
	seen := map[string]bool{}
	result := append(one[:32:32], two...)
	for i, item := range result {
		if seen[item.ID] || item.ReservedAt.After(now) {
			t.Fatal("invalid page identity or age")
		}
		seen[item.ID] = true
		if i > 0 {
			prev := result[i-1]
			if item.ReservedAt.Before(prev.ReservedAt) || item.ReservedAt.Equal(prev.ReservedAt) && item.ID <= prev.ID {
				t.Fatal("unstable pagination order")
			}
		}
	}
	if _, err = l.Pending(ctx, now, "private-fake-cursor"); !errors.Is(err, errInvalid) {
		t.Fatal("raw cursor accepted")
	}
	first, _ := objectID(one[0].ID)
	for _, field := range []string{"kind", "outcome", "restoration"} {
		orig := map[string]string{"kind": "general", "outcome": "reserved", "restoration": "pending"}
		if _, err = col.UpdateOne(ctx, bson.M{"_id": first}, bson.M{"$set": bson.M{field: "private-fake-secret"}}); err != nil {
			t.Fatal(err)
		}
		if got, err := l.Pending(ctx, now, ""); len(got) != 0 || !errors.Is(err, errInvalid) || strings.Contains(err.Error(), "private-fake-secret") {
			t.Fatal("unchecked stored enum reached review output")
		}
		if _, err = col.UpdateOne(ctx, bson.M{"_id": first}, bson.M{"$set": bson.M{field: orig[field]}}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPreparePreservesExistingScanIndexAndRejectsUnapprovedExpiry(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	col := db.Collection(Collection)
	_, err := col.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: reviewIndex(), Options: options.Index().SetName("deployment_review")})
	if err != nil {
		t.Fatal(err)
	}
	l := New(mongoadapters.ForDatabase(db).Connection())
	if err = l.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	indexes, err := col.Indexes().ListSpecifications(ctx)
	if err != nil || len(indexes) != 2 {
		t.Fatal("replaced existing index", err)
	}
	_, err = col.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "unusedFixtureDate", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(30)})
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Prepare(ctx); err == nil {
		t.Fatal("silently accepted expiry for unresolved receipts")
	}
}
