package store

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/testdata/memds"
)

func TestVerifiedSessionChecksCurrentCredentialsAndLegacyDefaults(t *testing.T) {
	uid := int64(8)
	verified := api.Credentials{UUID: "account", UID: &uid, Password: "verified", FactorRevision: 3}
	for _, tc := range []struct {
		name    string
		fields  map[string]any
		allowed bool
	}{
		{"legacy without factor fields", nil, true},
		{"pending reset", map[string]any{"factorResetPending": true}, false},
		{"completed reset", map[string]any{"factorResetKey": "new"}, false},
		{"rotated password", map[string]any{"passwordHashHash": "changed"}, false},
		{"current factor", map[string]any{"authenticatorType": "email", "factorRevision": 3}, true},
		{"reenrolled factor", map[string]any{"authenticatorType": "totp", "factorRevision": 4}, false},
		{"consumed recovery code", map[string]any{"authenticatorType": "none", "factorRevision": 4}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ds := memds.NewStore("data")
			s := New(memds.NewRouter(ds).For(OwnerID))
			row := map[string]any{"UUID": verified.UUID, "uid": uid, "passwordHashHash": verified.Password}
			for k, value := range tc.fields {
				row[k] = value
			}
			if err := ds.Collection(ColUserAuths).Insert(t.Context(), row); err != nil {
				t.Fatal(err)
			}
			id, err := s.CreateVerifiedSession(t.Context(), verified, "token", api.SessionMeta{}, 1, 1000)
			if tc.allowed {
				if err != nil || id == "" {
					t.Fatalf("expected a session, got %q %v", id, err)
				}
			} else if id != "" || !errors.As(err, new(staleFactor)) {
				t.Fatalf("expected stale credentials, got %q %v", id, err)
			}
		})
	}
}

func TestCredentialChangesRequireTheOriginalSessionAndLoginState(t *testing.T) {
	ctx := context.Background()
	ds := memds.NewStore("main")
	router := memds.NewRouter(ds)
	s := New(router.For(OwnerID))
	uid := int64(0)
	previous := api.Credentials{UUID: "actor", UID: &uid, Email: "Member@example.test", EmailLower: "member@example.test", Password: "old-hash", Token: "old-token", Hint: "old-hint", Factor: "email"}
	if err := ds.Collection(ColUserAuths).Insert(ctx, document(previous)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		update func(*api.Credentials)
	}{
		{"UUID", func(r *api.Credentials) { r.UUID = "another" }},
		{"emailLowerCase", func(r *api.Credentials) { r.EmailLower = "prior@example.test" }},
		{"passwordHashHash", func(r *api.Credentials) { r.Password = "prior" }},
		{"authenticatorType", func(r *api.Credentials) { r.Factor = "totp" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stale := previous
			tc.update(&stale)
			err := s.SetEmail(ctx, stale, "wrong@example.test", 1)
			if !errors.Is(err, datastore.ErrNotFound) {
				t.Fatalf("credential compare-and-swap accepted stale %s: %v", tc.name, err)
			}
		})
	}
	if err := s.SetEmail(ctx, previous, "Next@example.test", 2); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPassword(ctx, previous, "new-hash", "new-token", "new-hint", 3); !errors.Is(err, datastore.ErrNotFound) {
		t.Fatal("password write used outdated email", err)
	}
	current, err := s.ByEmail(ctx, "NEXT@example.test")
	if err != nil || current.Email != "Next@example.test" || current.Token != previous.Token {
		t.Fatal("new email not found", err)
	}
	if err = s.SetPassword(ctx, current, "new-hash", "new-token", "new-hint", 3); err != nil {
		t.Fatal(err)
	}
	if err = s.Logout(ctx, previous.UUID, previous.Token, "unexpected", "unexpected", 4); err != nil {
		t.Fatal(err)
	}
	got, err := s.BySession(ctx, previous.UUID, "new-token")
	if err != nil || got.Password != "new-hash" || got.PasswordUpdated != 3 || got.Edited != 3 {
		t.Fatal("idempotent old logout affected rotated credentials", err)
	}
	if _, err = ds.Collection(ColUserAuths).UpdateOne(ctx, datastore.Eq("UUID", previous.UUID), datastore.NewUpdate().Unset("authenticatorType")); err != nil {
		t.Fatal(err)
	}
	legacy, err := s.ByEmail(ctx, "Next@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetEmail(ctx, legacy, "historical@example.test", 5); err != nil {
		t.Fatal("historical account without an authenticator type", err)
	}
}

func TestConcurrentEmailAndPasswordChangesCommitOneCredentialSnapshot(t *testing.T) {
	ctx := context.Background()
	ds := memds.NewStore("main")
	router := memds.NewRouter(ds)
	store := New(router.For(OwnerID))
	uid := int64(7)
	original := api.Credentials{
		UUID: "actor", UID: &uid, Email: "Actor@example.test", EmailLower: "actor@example.test",
		Password: "old-hash", Token: "old-session", Hint: "old-hint", Factor: "email", PasswordUpdated: 10, Edited: 10,
	}
	if err := ds.Collection(ColUserAuths).Insert(ctx, document(original)); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	var group sync.WaitGroup
	var emailErr, passwordErr error
	group.Go(func() {
		<-start
		emailErr = store.SetEmail(ctx, original, "Changed@example.test", 20)
	})
	group.Go(func() {
		<-start
		passwordErr = store.SetPassword(ctx, original, "new-hash", "new-session", "new-hint", 30)
	})
	close(start)
	group.Wait()

	want := original
	switch {
	case emailErr == nil && errors.Is(passwordErr, datastore.ErrNotFound):
		want.Email, want.EmailLower, want.Edited = "Changed@example.test", "changed@example.test", 20
	case passwordErr == nil && errors.Is(emailErr, datastore.ErrNotFound):
		want.Password, want.Token, want.Hint = "new-hash", "new-session", "new-hint"
		want.PasswordUpdated, want.Edited = 30, 30
	default:
		t.Fatal("expected one winner and one rejected stale snapshot", emailErr, passwordErr)
	}
	got, err := store.BySession(ctx, original.UUID, want.Token)
	if err != nil {
		t.Fatal(err)
	}
	if got.Email != want.Email || got.EmailLower != want.EmailLower || got.Password != want.Password ||
		got.Token != want.Token || got.PasswordUpdated != want.PasswordUpdated ||
		got.Edited != want.Edited || got.Factor != original.Factor || got.UID == nil || *got.UID != uid {
		t.Fatal("credential state mixed the two competing changes")
	}
}

func TestForcedEnrollmentAndResetFence(t *testing.T) {
	ctx := t.Context()
	ds := memds.NewStore("enrollment")
	s := New(memds.NewRouter(ds).For(OwnerID))
	uid := int64(42)
	now := s.nowMillis()
	account := api.Credentials{UID: &uid, UUID: "employee", EmailLower: "e@example.test", Password: "test-hash", Factor: "none"}
	if err := ds.Collection(ColUserAuths).Insert(ctx, document(account)); err != nil {
		t.Fatal(err)
	}
	token := "enr_employee.opaque-proof"
	if err := s.IssueEnrollment(ctx, account, token, now+60000); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.ResolveSessionDirect(ctx, token); err != nil || ok {
		t.Fatalf("enrollment token became a session %v %v", ok, err)
	}
	if _, _, _, _, _, _, err := s.FactorSession(ctx, account.UUID, token); err != nil {
		t.Fatal(err)
	}
	if err := s.EnrollEmail(ctx, account.UUID, token, "wrong@example.test", account.Password, 0, now); err == nil {
		t.Fatal("wrong mailbox accepted")
	}
	oldAccount := account
	if _, err := s.CreateVerifiedSession(ctx, oldAccount, "old-session", api.SessionMeta{}, now, now+60000); err != nil {
		t.Fatal(err)
	}
	id, rev, pending, err := s.BeginFactorReset(ctx, uid, "admin/request-1", now)
	if err != nil || !pending || rev != 1 {
		t.Fatal(id, rev, pending, err)
	}
	_, joined, pending, err := s.BeginFactorReset(ctx, uid, "admin/request-1", now)
	if err != nil || rev != joined || !pending {
		t.Fatal("duplicate reset advanced revision", joined, pending, err)
	}
	if _, aliasRev, aliasPending, err := s.BeginFactorReset(ctx, uid, "admin/joins-request-1", now); err != nil || aliasRev != rev || !aliasPending {
		t.Fatal("second recovery did not join", aliasRev, err)
	}
	if err := s.IssueEnrollment(ctx, account, token, now+60000); err == nil {
		t.Fatal("ticket issued across reset fence")
	}
	if err := s.FinishFactorReset(ctx, id, rev, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateVerifiedSession(ctx, oldAccount, "racing-session", api.SessionMeta{}, now, now+60000); err == nil {
		t.Fatal("login verified before reset issued a session after reset")
	}
	if _, ok, err := s.ResolveSessionDirect(ctx, "old-session"); err != nil || ok {
		t.Fatal("session survived reset")
	}
	if err := s.EnrollTOTP(ctx, id, "", 0, now); err == nil {
		t.Fatal("pre-reset TOTP proof accepted")
	}
	if err := s.EnrollEmail(ctx, id, "", account.EmailLower, account.Password, 0, now); err == nil {
		t.Fatal("pre-reset email proof accepted")
	}
	if _, _, _, _, _, _, err := s.FactorSession(ctx, id, token); err == nil {
		t.Fatal("pre-reset enrollment credential accepted")
	}
	account, err = s.ByAccountID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.IssueEnrollment(ctx, account, token, now-1); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, _, _, err = s.FactorSession(ctx, id, token); err == nil {
		t.Fatal("expired enrollment credential accepted")
	}
	if err = s.IssueEnrollment(ctx, account, token, now+60000); err != nil {
		t.Fatal(err)
	}
	if err = s.EnrollEmail(ctx, id, token, account.EmailLower, account.Password, rev, now); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateVerifiedSession(ctx, account, "pre-enrollment-session", api.SessionMeta{}, now, now+60000); err == nil {
		t.Fatal("issued session from password proof predating email enrollment")
	}
	if _, _, _, _, _, _, err = s.FactorSession(ctx, id, token); err == nil {
		t.Fatal("completed ticket accepted twice")
	}
	_, _, pending, err = s.BeginFactorReset(ctx, uid, "admin/request-1", now)
	if err != nil || pending {
		t.Fatal("completed reset invalidated later enrollment")
	}
	if current, err := s.ByAccountID(ctx, id); err != nil || current.Factor != "email" {
		t.Fatal(current.Factor, err)
	}
	_, newRev, pending, err := s.BeginFactorReset(ctx, uid, "admin/request-2", now)
	if err != nil || !pending {
		t.Fatal("second reset did not start", err)
	}
	if err = s.FinishFactorReset(ctx, id, newRev, now); err != nil {
		t.Fatal(err)
	}
	if err = s.EnrollEmail(ctx, id, "", account.EmailLower, account.Password, newRev, now); err != nil {
		t.Fatal(err)
	}
	for _, oldKey := range []string{"admin/request-1", "admin/joins-request-1", "admin/request-2"} {
		if _, _, active, err := s.BeginFactorReset(ctx, uid, oldKey, now); err != nil || active {
			t.Fatal("late request reset newer enrollment", oldKey, active, err)
		}
	}
}

func TestResetRevokesSessionsAcrossWarmResolvers(t *testing.T) {
	ctx := t.Context()
	ds := memds.NewStore("shared")
	handle := memds.NewRouter(ds).For(OwnerID)
	nodes := make([]*Store, 2)
	for i := range nodes {
		var err error
		nodes[i], err = NewWithCache(handle, fakeCacheFactory{ns: newFakeCacheNamespace()}, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	uid := int64(42)
	account := api.Credentials{UID: &uid, UUID: "employee", Factor: "email", Password: "hash"}
	if err := ds.Collection(ColUserAuths).Insert(ctx, document(account)); err != nil {
		t.Fatal(err)
	}
	now := nodes[0].nowMillis()
	expires := now + 60_000
	parentID, err := nodes[0].CreateVerifiedSession(ctx, account, "parent", api.SessionMeta{}, now, expires)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nodes[1].CreateElevatedSession(ctx, account, parentID, "elevated", api.SessionMeta{}, now, expires); err != nil {
		t.Fatal(err)
	}
	for _, node := range nodes {
		for _, token := range []string{"parent", "elevated"} {
			if _, ok, err := node.ResolveSession(ctx, token); err != nil || !ok {
				t.Fatalf("could not warm resolver: %v", err)
			}
		}
	}
	uuid, rev, pending, err := nodes[0].BeginFactorReset(ctx, uid, "reset", now)
	if err != nil || !pending {
		t.Fatal(err)
	}
	if err := nodes[0].FinishFactorReset(ctx, uuid, rev, now); err != nil {
		t.Fatal(err)
	}
	for i, node := range nodes {
		for _, token := range []string{"parent", "elevated"} {
			if _, ok, err := node.ResolveSession(ctx, token); err != nil || ok {
				t.Errorf("node %d accepted revoked %s session or failed lookup: %v", i, token, err)
			}
		}
	}
	// The parent guard may have completed before the reset, followed by an up-to-date
	// account read after it. The old parent must still be rejected at issuance.
	account, err = nodes[1].ByAccountID(ctx, uuid)
	if err != nil {
		t.Fatal(err)
	}
	if id, err := nodes[1].CreateElevatedSession(ctx, account, parentID, "late", api.SessionMeta{}, now, expires); !api.IsMissing(err) || id != "" {
		t.Fatalf("revoked parent minted session %q: %v", id, err)
	}
	if _, ok, err := nodes[0].ResolveSessionDirect(ctx, "late"); err != nil || ok {
		t.Fatalf("unexpected child after reset: %v", err)
	}
	if err := nodes[0].EnrollTOTP(ctx, uuid, "", rev, now); err != nil {
		t.Fatal(err)
	}
	account, err = nodes[1].ByAccountID(ctx, uuid)
	if err != nil {
		t.Fatal(err)
	}
	if err := nodes[1].FinishTOTPLogin(ctx, uuid, "", true, rev, now); !api.IsMissing(err) {
		t.Fatalf("pre-enrollment proof rotated the current TOTP: %v", err)
	}
	if err := nodes[1].DisableFactor(ctx, uuid, "", account.Password, "totp", rev, now); !api.IsMissing(err) {
		t.Fatalf("pre-enrollment proof disabled the current factor: %v", err)
	}
	fresh, err := nodes[1].CreateVerifiedSession(ctx, account, "fresh", api.SessionMeta{}, now, expires)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nodes[1].CreateElevatedSession(ctx, account, fresh, "fresh-child", api.SessionMeta{}, now, expires); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := nodes[0].ResolveSession(ctx, "fresh-child"); err != nil || !ok {
		t.Fatalf("new session after enrollment failed: %v", err)
	}
}

type testBroker struct {
	mu   sync.RWMutex
	subs map[string][]func(context.Context, []byte)
}

func newTestBroker() *testBroker {
	return &testBroker{subs: map[string][]func(context.Context, []byte){}}
}

func (b *testBroker) Publish(ctx context.Context, channel string, payload []byte) error {
	b.mu.RLock()
	handlers := append([]func(context.Context, []byte){}, b.subs[channel]...)
	b.mu.RUnlock()
	for _, h := range handlers {
		h(ctx, append([]byte(nil), payload...))
	}
	return nil
}

func (b *testBroker) Subscribe(_ context.Context, channel string, handler func(context.Context, []byte)) (func(), error) {
	b.mu.Lock()
	b.subs[channel] = append(b.subs[channel], handler)
	b.mu.Unlock()
	return func() {}, nil
}

var _ realtime.Broker = (*testBroker)(nil)

type countingDS struct {
	*memds.Store
	reads atomic.Int64
}

func (c *countingDS) Collection(name string) datastore.Collection {
	return &countingCol{Collection: c.Store.Collection(name), reads: &c.reads}
}

type countingCol struct {
	datastore.Collection
	reads *atomic.Int64
}

func (c *countingCol) Find(ctx context.Context, f datastore.Filter, opts ...datastore.FindOption) (datastore.Cursor, error) {
	c.reads.Add(1)
	return c.Collection.Find(ctx, f, opts...)
}
func (c *countingCol) FindOne(ctx context.Context, f datastore.Filter, out any, opts ...datastore.FindOneOption) (bool, error) {
	c.reads.Add(1)
	return c.Collection.FindOne(ctx, f, out, opts...)
}

type isolatedCacheFactory struct{}

func (isolatedCacheFactory) Namespace(hotcache.Spec) (hotcache.Namespace, error) {
	return newFakeCacheNamespace(), nil
}

type countingHandle struct{ ds datastore.Store }

func (h countingHandle) OwnerID() string                 { return OwnerID }
func (h countingHandle) StoreID() string                 { return h.ds.ID() }
func (h countingHandle) Store() (datastore.Store, error) { return h.ds, nil }
func (h countingHandle) OnSwitch(func()) func()          { return func() {} }

func TestCoherentSessionRevocationAcrossNodesWithBroker(t *testing.T) {
	ctx := t.Context()
	rawDS := memds.NewStore("shared-coherent")
	ds := &countingDS{Store: rawDS}
	handle := countingHandle{ds: ds}
	broker := newTestBroker()

	nodes := make([]*Store, 2)
	for i := range nodes {
		var err error
		nodes[i], err = NewWithOptions(handle, isolatedCacheFactory{}, nil, broker, ValidationModeCoherent)
		if err != nil {
			t.Fatal(err)
		}
		_, err = broker.Subscribe(ctx, sessionRevokedChannel, func(_ context.Context, payload []byte) {
			nodes[i].applySessionInvalidation(payload)
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	uid := int64(99)
	acct := api.Credentials{UID: &uid, UUID: "coherent-user", Factor: "email", Password: "hash"}
	if err := rawDS.Collection(ColUserAuths).Insert(ctx, document(acct)); err != nil {
		t.Fatal(err)
	}
	now := nodes[0].nowMillis()
	expires := now + 60_000
	if _, err := nodes[0].CreateVerifiedSession(ctx, acct, "tok-1", api.SessionMeta{}, now, expires); err != nil {
		t.Fatal(err)
	}

	// Warm both nodes' L1 caches.
	for i, n := range nodes {
		if _, ok, err := n.ResolveSession(ctx, "tok-1"); err != nil || !ok {
			t.Fatalf("node %d warm resolve failed: ok=%v err=%v", i, ok, err)
		}
	}

	// Subsequent warm ResolveSession MUST hit L1 with 0 DB reads.
	before := ds.reads.Load()
	if _, ok, err := nodes[1].ResolveSession(ctx, "tok-1"); err != nil || !ok {
		t.Fatalf("warm coherent resolve failed: ok=%v err=%v", ok, err)
	}
	if delta := ds.reads.Load() - before; delta != 0 {
		t.Fatalf("expected 0 DB reads on warm coherent session hit, got %d", delta)
	}

	// RequireBearerOnly (ResolveSessionDirect) MUST still hit primary storage.
	beforeDirect := ds.reads.Load()
	if _, ok, err := nodes[1].ResolveSessionDirect(ctx, "tok-1"); err != nil || !ok {
		t.Fatalf("direct resolve failed: ok=%v err=%v", ok, err)
	}
	if delta := ds.reads.Load() - beforeDirect; delta == 0 {
		t.Fatal("expected ResolveSessionDirect to bypass L1 cache and query primary storage")
	}

	// Revoking on node[0] MUST immediately invalidate node[1] via pub/sub.
	if err := nodes[0].RevokeAllSessions(ctx, acct.UUID, "", now+1); err != nil {
		t.Fatal(err)
	}
	for i, n := range nodes {
		if _, ok, err := n.ResolveSession(ctx, "tok-1"); err != nil || ok {
			t.Fatalf("node %d still accepted revoked session in coherent mode: ok=%v err=%v", i, ok, err)
		}
	}
}
