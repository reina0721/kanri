package store

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestUIDAllocatorsShareOneCounterInTheirTransactions(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	source := mongoadapters.ForDatabase(db)
	stores := []*Store{New(source.Connection(), source), New(source.Connection(), source)}
	rollback := errors.New("undo")
	if _, err := db.Collection("user-auths").InsertOne(ctx, bson.M{"uid": int64(900)}); err != nil {
		t.Fatal(err)
	}
	for i, s := range stores {
		if _, err := s.NextUID(ctx); err == nil {
			t.Fatal("UID allocation escaped transaction")
		}
		if err := source.Within(ctx, func(tx context.Context) error {
			n, err := s.NextUID(tx)
			if err != nil {
				return err
			}
			if n != int64(i+1) {
				t.Fatalf("UID %d, want %d", n, i+1)
			}
			return rollback
		}); !errors.Is(err, rollback) {
			t.Fatal(err)
		}
		if err := source.Within(ctx, func(tx context.Context) error {
			n, err := s.NextUID(tx)
			if err == nil && n != int64(i+1) {
				t.Fatalf("rolled-back number not reused: %d", n)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	// The v1 UID sequence is int64. The video's lower browser ceiling belongs
	// to the video owner and must not be applied to UID allocation.
	const last int64 = 1<<53 - 1
	if _, err := db.Collection("sequence-values").UpdateOne(ctx, bson.M{"_id": "user"}, bson.M{"$set": bson.M{"sequenceValue": last}}); err != nil {
		t.Fatal(err)
	}
	if err := source.Within(ctx, func(tx context.Context) error {
		canceled, stop := context.WithCancel(tx)
		stop()
		_, err := stores[0].NextUID(canceled)
		return err
	}); !errors.Is(err, context.Canceled) {
		t.Fatal("allocation lost the caller's cancellation", err)
	}
	if err := source.Within(ctx, func(tx context.Context) error {
		n, err := stores[1].NextUID(tx)
		if err == nil && n != last+1 {
			t.Fatalf("large UID = %d", n)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
