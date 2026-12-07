package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestMissingAccountIsAProviderNeutralReasonAndRetainsTheNativeCause(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	native := mongoadapters.ForDatabase(db)
	repo := store.New(native.Connection(), native)
	err := native.Within(ctx, func(tx context.Context) error { return repo.SetRoles(tx, "missing-uuid", []string{"user"}, 1) })
	if !api.IsMissing(err) || !errors.Is(err, mongo.ErrNoDocuments) {
		t.Fatal("missing role target lost its reason")
	}
	if _, err = db.Collection("user-auths").InsertOne(ctx, bson.M{"uid": int64(42), "UUID": "real-owner"}); err != nil {
		t.Fatal(err)
	}
	if err := native.Within(ctx, func(tx context.Context) error { return repo.SetRoles(tx, "real-owner", []string{"admin"}, 2) }); err != nil {
		t.Fatal("valid SetRoles failed:", err)
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	_, err = repo.ByAccountID(canceled, "real-owner")
	if !errors.Is(err, context.Canceled) || api.IsMissing(err) {
		t.Fatal("canceled request became an absent account")
	}
}
