package store

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/testdata/memds"
)

func TestAccountsStrictPrimaryZeroCacheAndSetRolesDirectoryInvalidation(t *testing.T) {
	ctx := t.Context()
	rawDS := memds.NewStore("accounts-regression")
	ds := &countingDS{Store: rawDS}
	handle := countingHandle{ds: ds}
	broker := newTestBroker()

	// 1. strict_primary mode must NEVER populate or serve L1 sessionCache (P0-9).
	strictStore, err := NewWithOptions(handle, isolatedCacheFactory{}, nil, broker, ValidationModeStrictPrimary)
	if err != nil {
		t.Fatal(err)
	}
	uid := int64(101)
	acct := api.Credentials{
		UID:      &uid,
		UUID:     "acc-strict",
		Email:    "strict@example.test",
		Roles:    []string{"super_admin"},
		Factor:   "email",
		Password: "hash",
	}
	if err := rawDS.Collection(ColUserAuths).Insert(ctx, document(acct)); err != nil {
		t.Fatal(err)
	}
	now := strictStore.nowMillis()
	if _, err := strictStore.CreateVerifiedSession(ctx, acct, "tok-strict", api.SessionMeta{}, now, now+60_000); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := strictStore.ResolveSession(ctx, "tok-strict"); err != nil || !ok {
		t.Fatalf("first strict ResolveSession failed: ok=%v err=%v", ok, err)
	}
	before := ds.reads.Load()
	if _, ok, err := strictStore.ResolveSession(ctx, "tok-strict"); err != nil || !ok {
		t.Fatalf("second strict ResolveSession failed: ok=%v err=%v", ok, err)
	}
	if ds.reads.Load() == before {
		t.Fatalf("P0-9 regression: strict_primary mode must bypass L1 sessionCache and query datastore")
	}

	// 2. SetRoles demotion inside a transaction must defer directoryCache invalidation via AfterCommit
	// and expose the updated roles immediately once committed (P0-10 & P0-11).
	cohStore, err := NewWithOptions(handle, isolatedCacheFactory{}, nil, broker, ValidationModeCoherent)
	if err != nil {
		t.Fatal(err)
	}
	dir := cohStore.Directory()
	sum, found, err := dir.ByAccountID(ctx, "acc-strict")
	if err != nil || !found || len(sum.Roles) != 1 || sum.Roles[0] != "super_admin" {
		t.Fatalf("unexpected initial summary: %+v found=%v err=%v", sum, found, err)
	}
	if err := rawDS.WithinTx(ctx, func(txCtx context.Context) error {
		return cohStore.SetRoles(txCtx, "acc-strict", []string{"member"}, now+10)
	}); err != nil {
		t.Fatal(err)
	}
	after, found, err := dir.ByAccountID(ctx, "acc-strict")
	if err != nil || !found {
		t.Fatalf("ByAccountID after SetRoles: found=%v err=%v", found, err)
	}
	if len(after.Roles) != 1 || after.Roles[0] != "member" {
		t.Fatalf("P0-10 regression: expected directoryCache invalidated with demoted roles [member], got %v", after.Roles)
	}
}
