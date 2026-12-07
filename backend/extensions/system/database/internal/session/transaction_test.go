package session

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"os"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestWithinReusesExactTransactionAndRejectsOtherClient(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping MongoDB-backed test in -short (L1) mode")
	}
	uri := os.Getenv("KANRI_TEST_MONGODB_URI")
	if uri == "" {
		t.Fatal("dedicated test replica set is required")
	}
	connect := func() *mongo.Client {
		t.Helper()
		client, err := mongo.Connect(options.Client().ApplyURI(uri))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := client.Disconnect(context.Background()); err != nil {
				t.Error(err)
			}
		})
		return client
	}
	one, two := connect(), connect()
	db := one.Database("kanri_test_" + bson.NewObjectID().Hex())
	foreign := two.Database(db.Name())
	t.Cleanup(func() {
		if err := db.Drop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	coll := db.Collection("values")
	if _, err := coll.InsertOne(t.Context(), bson.M{"_id": 0}); err != nil {
		t.Fatal(err)
	}
	injected := errors.New("rollback test")
	called := 0
	err := Within(t.Context(), db, func(tx context.Context) error {
		active := mongo.SessionFromContext(tx)
		if active == nil || !active.TransactionRunning() || active.Client() != one {
			t.Error("wrong transaction origin")
		}
		if err := Within(tx, foreign, func(context.Context) error { t.Error("used foreign session"); return nil }); !errors.Is(err, mongo.ErrWrongClient) {
			return errors.New("missing client mismatch")
		}
		return Within(tx, db, func(child context.Context) error {
			if tx != child || mongo.SessionFromContext(child) != active {
				t.Error("nested call replaced transaction context")
			}
			called++
			if _, err := coll.InsertOne(child, bson.M{"_id": 1}); err != nil {
				return err
			}
			return injected
		})
	})
	if !errors.Is(err, injected) || called != 1 {
		t.Fatal(err, called)
	}
	if n, err := coll.CountDocuments(t.Context(), bson.M{}); err != nil || n != 1 {
		t.Fatal("unexpected committed data", n, err)
	}
	err = Within(t.Context(), db, func(tx context.Context) error { _, err := coll.InsertOne(tx, bson.M{"_id": 2}); return err })
	if err != nil {
		t.Fatal(err)
	}
	if n, err := coll.CountDocuments(t.Context(), bson.M{}); err != nil || n != 2 {
		t.Fatal("commit missing", n, err)
	}
}

func TestCommitResultPreservesDriverCauseAndUncertainty(t *testing.T) {
	transient := mongo.CommandError{Code: 112, Labels: []string{"TransientTransactionError"}}
	unknown := &mongo.CommandError{Code: 91, Message: "private message", Labels: []string{"UnknownTransactionCommitResult"}}
	for _, cause := range []error{unknown, errors.Join(transient, unknown)} {
		err := commitResult(cause)
		if !errors.Is(err, transaction.ErrCommitUnconfirmed) || !errors.Is(err, unknown) || err.Error() != transaction.ErrCommitUnconfirmed.Error() {
			t.Fatal("lost commit uncertainty, cause, or privacy")
		}
	}
	if commitResult(nil) != nil || errors.Is(commitResult(transient), transaction.ErrCommitUnconfirmed) {
		t.Fatal("misclassified completed transaction")
	}
}
