package store

import (
	"errors"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestCredentialChangesRequireTheOriginalSessionAndLoginState(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	s := New(mongoadapters.ForDatabase(db).Connection(), nil)
	uid := int64(0)
	previous := api.Credentials{UUID: "actor", UID: &uid, Email: "Member@example.test", EmailLower: "member@example.test", Password: "old-hash", Token: "old-token", Hint: "old-hint", Factor: "email"}
	if _, err := s.accounts().InsertOne(ctx, document(previous)); err != nil {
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
			if !errors.Is(err, mongo.ErrNoDocuments) {
				t.Fatalf("credential compare-and-swap accepted stale %s: %v", tc.name, err)
			}
		})
	}
	if err := s.SetEmail(ctx, previous, "Next@example.test", 2); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPassword(ctx, previous, "new-hash", "new-token", "new-hint", 3); !errors.Is(err, mongo.ErrNoDocuments) {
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
	if _, err = s.accounts().UpdateOne(ctx, bson.M{"UUID": previous.UUID}, bson.M{"$unset": bson.M{"authenticatorType": ""}}); err != nil {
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
	ctx, db := mongotest.MongoDatabase(t, 0)
	store := New(mongoadapters.ForDatabase(db).Connection(), nil)
	uid := int64(7)
	original := api.Credentials{
		UUID: "actor", UID: &uid, Email: "Actor@example.test", EmailLower: "actor@example.test",
		Password: "old-hash", Token: "old-session", Hint: "old-hint", Factor: "email", PasswordUpdated: 10, Edited: 10,
	}
	if _, err := store.accounts().InsertOne(ctx, document(original)); err != nil {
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
	case emailErr == nil && errors.Is(passwordErr, mongo.ErrNoDocuments):
		want.Email, want.EmailLower, want.Edited = "Changed@example.test", "changed@example.test", 20
	case passwordErr == nil && errors.Is(emailErr, mongo.ErrNoDocuments):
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
