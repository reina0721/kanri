package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/testdata/memds"
)

func TestMissingAccountIsAProviderNeutralReasonAndRetainsTheNativeCause(t *testing.T) {
	ctx := context.Background()
	ds := memds.NewStore("main")
	router := memds.NewRouter(ds)
	repo := store.New(router.For(store.OwnerID))

	err := ds.WithinTx(ctx, func(tx context.Context) error {
		return repo.SetRoles(tx, "missing-uuid", []string{"user"}, 1)
	})
	if !api.IsMissing(err) || !errors.Is(err, datastore.ErrNotFound) {
		t.Fatalf("missing role target lost its reason: %v", err)
	}
	if err := ds.Collection(store.ColUserAuths).Insert(ctx, map[string]any{"uid": int64(42), "UUID": "real-owner"}); err != nil {
		t.Fatal(err)
	}
	if err := ds.WithinTx(ctx, func(tx context.Context) error {
		return repo.SetRoles(tx, "real-owner", []string{"admin"}, 2)
	}); err != nil {
		t.Fatal("valid SetRoles failed:", err)
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	_, err = repo.ByAccountID(canceled, "real-owner")
	if !errors.Is(err, context.Canceled) || api.IsMissing(err) {
		t.Fatalf("canceled request became an absent account: %v", err)
	}
}
