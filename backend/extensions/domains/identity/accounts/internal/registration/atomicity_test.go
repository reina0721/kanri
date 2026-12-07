package registration_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/registration"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/testdata/memds"
)

type datastoreClaims struct {
	registration.Invitations
	ds datastore.Store
}

func (p datastoreClaims) Available(ctx context.Context, code string) (bool, error) {
	var row map[string]any
	return p.ds.Collection("user-invitation-codes").FindOne(ctx,
		datastore.And(datastore.Eq("invitationCode", code), datastore.Eq("assignee", nil), datastore.Eq("disabled", false)),
		&row,
	)
}

func (p datastoreClaims) Claim(ctx context.Context, code string, uid int64, uuid string, now int64) (bool, error) {
	matched, err := p.ds.Collection("user-invitation-codes").UpdateOne(ctx,
		datastore.And(datastore.Eq("invitationCode", code), datastore.Eq("assignee", nil)),
		datastore.NewUpdate().Set("assignee", uid).Set("assigneeUUID", uuid).Set("usedDateTime", now),
	)
	return err == nil && matched == 1, err
}

func (p datastoreClaims) Release(ctx context.Context, code, assigneeUUID string) error {
	_, err := p.ds.Collection("user-invitation-codes").UpdateOne(ctx,
		datastore.And(datastore.Eq("invitationCode", code), datastore.Eq("assigneeUUID", assigneeUUID)),
		datastore.NewUpdate().Unset("assignee").Unset("assigneeUUID").Unset("usedDateTime"),
	)
	return err
}

type datastoreProfiles struct {
	registration.Profiles
	ds datastore.Store
}

func (p datastoreProfiles) NormalizeUsername(name string) string { return strings.TrimSpace(name) }

func (p datastoreProfiles) Seed(ctx context.Context, uuid string, uid int64, name string, _ *string, _ int64) error {
	return p.ds.WithinTx(ctx, func(tx context.Context) error {
		if err := p.ds.Collection("user-infos").Insert(tx, map[string]any{
			"UUID":              uuid,
			"uid":               uid,
			"username":          name,
			"usernameLowerCase": strings.ToLower(name),
		}); err != nil {
			return err
		}
		return p.ds.Collection("user-settings").Insert(tx, map[string]any{"UUID": uuid, "uid": uid})
	})
}

func preparePartnerSchemas(t *testing.T, ds *memds.Store) {
	t.Helper()
	ctx := context.Background()
	if err := ds.EnsureSchema(ctx, datastore.SchemaSpec{
		Collection: "user-infos",
		Indexes: []datastore.IndexSpec{
			{Name: "UUID_1", Keys: []datastore.IndexKey{{Field: "UUID"}}, Unique: true},
			{Name: "uid_1", Keys: []datastore.IndexKey{{Field: "uid"}}, Unique: true},
			{Name: "username_1", Keys: []datastore.IndexKey{{Field: "username"}}, Unique: true},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := ds.EnsureSchema(ctx, datastore.SchemaSpec{
		Collection: "user-settings",
		Indexes: []datastore.IndexSpec{
			{Name: "UUID_1", Keys: []datastore.IndexKey{{Field: "UUID"}}, Unique: true},
			{Name: "uid_1", Keys: []datastore.IndexKey{{Field: "uid"}}, Unique: true},
		},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAccountRegistrationCoLocatedAtomic(t *testing.T) {
	ctx := context.Background()
	ds := memds.NewStore("shared")
	if err := store.Ensure(ctx, ds); err != nil {
		t.Fatal(err)
	}
	preparePartnerSchemas(t, ds)
	router := memds.NewRouter(ds)

	acctStore := store.New(router.For(store.OwnerID))
	claims := datastoreClaims{ds: ds}
	profiles := datastoreProfiles{ds: ds}
	reg := registration.Accounts{Router: router, Store: acctStore, Invitations: claims, Profiles: profiles}

	const invitations = "user-invitation-codes"
	const code = "KIRA-C001-D002"
	if err := ds.Collection(invitations).Insert(ctx, map[string]any{"invitationCode": code, "disabled": false}); err != nil {
		t.Fatal(err)
	}
	if err := ds.Collection("user-infos").Insert(ctx, map[string]any{"username": "taken", "uid": int64(100), "UUID": "prior"}); err != nil {
		t.Fatal(err)
	}
	account := func(name string) api.Credentials {
		return api.Credentials{UUID: name, Email: name + "@example.test", EmailLower: name + "@example.test", Token: name + "-token", Roles: []string{"user"}, Factor: "none"}
	}
	if _, _, err := reg.Persist(ctx, account("rolledback"), "taken", nil, code, "", 1000); !errors.Is(err, datastore.ErrDuplicateKey) {
		t.Fatalf("expected duplicate profile error, got %v", err)
	}
	checkCount := func(name string, filter datastore.Filter, want int64) {
		t.Helper()
		got, err := ds.Collection(name).Count(ctx, filter)
		if err != nil || got != want {
			t.Fatalf("%s count %d, want %d; error %v", name, got, want, err)
		}
	}
	checkCount("user-auths", datastore.All(), 0)
	checkCount("sequence-values", datastore.Eq("_id", "user"), 0)
	checkCount(invitations, datastore.And(datastore.Eq("invitationCode", code), datastore.Eq("assignee", nil)), 1)
	checkCount("user-infos", datastore.Eq("username", "taken"), 1)
	checkCount("user-settings", datastore.All(), 0)

	// A conflict on the last write must undo profile, account, invitation claim, and sequence.
	if err := ds.Collection("user-settings").Insert(ctx, map[string]any{"uid": int64(99), "UUID": "reserved-settings"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := reg.Persist(ctx, account("reserved-settings"), "new-profile", nil, code, "", 1000); !errors.Is(err, datastore.ErrDuplicateKey) {
		t.Fatalf("expected settings conflict on final write, got %v", err)
	}
	checkCount("user-auths", datastore.All(), 0)
	checkCount("user-infos", datastore.Eq("username", "new-profile"), 0)
	checkCount("user-settings", datastore.And(datastore.Eq("uid", int64(99)), datastore.Eq("UUID", "reserved-settings")), 1)
	checkCount("sequence-values", datastore.Eq("_id", "user"), 0)
	checkCount(invitations, datastore.And(datastore.Eq("invitationCode", code), datastore.Eq("assignee", nil)), 1)

	if err := ds.Collection("sequence-values").Insert(ctx, map[string]any{"_id": "user", "sequenceValue": int64(100)}); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	errorsOut := make(chan error, 2)
	for _, name := range []string{"member-a", "member-b"} {
		group.Add(1)
		go func(n string) {
			defer group.Done()
			_, _, err := reg.Persist(ctx, account(n), n, nil, code, "", 1000)
			errorsOut <- err
		}(name)
	}
	group.Wait()
	close(errorsOut)
	success := 0
	for err := range errorsOut {
		if err == nil {
			success++
		} else if !errors.Is(err, registration.ErrInvitationUnavailable) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatalf("registered %d accounts with one invitation", success)
	}
	checkCount("user-auths", datastore.Eq("uid", int64(101)), 1)
	checkCount("user-infos", datastore.Eq("uid", int64(101)), 1)
	checkCount("user-settings", datastore.Eq("uid", int64(101)), 1)
	checkCount(invitations, datastore.And(datastore.Eq("invitationCode", code), datastore.Eq("assignee", int64(101))), 1)
	checkCount("sequence-values", datastore.And(datastore.Eq("_id", "user"), datastore.Eq("sequenceValue", int64(101))), 1)
}

func TestAccountRegistrationSplitStoreSagaCompensation(t *testing.T) {
	ctx := context.Background()
	accountsDS := memds.NewStore("accounts-db")
	invitesDS := memds.NewStore("invites-db")
	profilesDS := memds.NewStore("profiles-db")
	if err := store.Ensure(ctx, accountsDS); err != nil {
		t.Fatal(err)
	}
	preparePartnerSchemas(t, profilesDS)

	router := memds.NewRouter(accountsDS)
	router.ByOwner["domains.accounts"] = accountsDS
	router.ByOwner["domains.invitations"] = invitesDS
	router.ByOwner["domains.profiles"] = profilesDS

	if router.SameStore("domains.accounts", "domains.invitations", "domains.profiles") {
		t.Fatal("expected split stores")
	}

	acctStore := store.New(router.For(store.OwnerID))
	claims := datastoreClaims{ds: invitesDS}
	profiles := datastoreProfiles{ds: profilesDS}
	reg := registration.Accounts{Router: router, Store: acctStore, Invitations: claims, Profiles: profiles}

	const code = "SPLIT-0001-0002"
	if err := invitesDS.Collection("user-invitation-codes").Insert(ctx, map[string]any{"invitationCode": code, "disabled": false}); err != nil {
		t.Fatal(err)
	}
	if err := profilesDS.Collection("user-infos").Insert(ctx, map[string]any{"username": "taken", "uid": int64(500), "UUID": "prior"}); err != nil {
		t.Fatal(err)
	}

	// Step 3 (profile seed) fails with duplicate username -> Saga must compensate by
	// deleting the unfinalized account + session AND releasing the invitation claim!
	_, _, err := reg.Persist(ctx, api.Credentials{
		UUID: "saga-fail-1", Email: "fail@example.test", EmailLower: "fail@example.test",
		Token: "tok-1", Roles: []string{"user"}, Factor: "none",
	}, "taken", nil, code, "ua", 1000)
	if !errors.Is(err, datastore.ErrDuplicateKey) {
		t.Fatalf("expected duplicate profile error in split-store saga, got %v", err)
	}
	if n, _ := accountsDS.Collection(store.ColUserAuths).Count(ctx, datastore.All()); n != 0 {
		t.Fatalf("saga failed to compensate unfinalized account: count=%d", n)
	}
	if n, _ := accountsDS.Collection(store.ColUserSessions).Count(ctx, datastore.All()); n != 0 {
		t.Fatalf("saga failed to compensate unfinalized session: count=%d", n)
	}
	if n, _ := invitesDS.Collection("user-invitation-codes").Count(ctx, datastore.And(datastore.Eq("invitationCode", code), datastore.Eq("assignee", nil))); n != 1 {
		t.Fatalf("saga failed to release invitation claim: count=%d", n)
	}

	// Now retry with an available username -> Saga commits cleanly across all 3 physical stores!
	uid, sid, err := reg.Persist(ctx, api.Credentials{
		UUID: "saga-ok-1", Email: "ok@example.test", EmailLower: "ok@example.test",
		Token: "tok-2", Roles: []string{"user"}, Factor: "none",
	}, "fresh_user", nil, code, "ua", 2000)
	if err != nil || uid <= 0 || sid == "" {
		t.Fatalf("split-store saga success path failed: uid=%d sid=%q err=%v", uid, sid, err)
	}
	if n, _ := accountsDS.Collection(store.ColUserAuths).Count(ctx, datastore.Eq("UUID", "saga-ok-1")); n != 1 {
		t.Fatalf("missing account in accounts store: %d", n)
	}
	if n, _ := profilesDS.Collection("user-infos").Count(ctx, datastore.Eq("UUID", "saga-ok-1")); n != 1 {
		t.Fatalf("missing profile in profiles store: %d", n)
	}
	if n, _ := invitesDS.Collection("user-invitation-codes").Count(ctx, datastore.And(datastore.Eq("invitationCode", code), datastore.Eq("assigneeUUID", "saga-ok-1"))); n != 1 {
		t.Fatalf("missing invitation claim in invitations store: %d", n)
	}
}
