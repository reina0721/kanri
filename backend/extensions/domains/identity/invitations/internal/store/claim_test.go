package store

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestClaimUsesCallerTransactionAndRefusesDisallowedRows(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	s := Store{Database: mongoadapters.ForDatabase(db).Connection()}
	for _, record := range []bson.M{{"invitationCode": "KIRA-0000-0001", "disabled": true}, {"invitationCode": "KIRA-0000-0002", "disabled": false, "assignee": int64(5)}} {
		if _, err := db.Collection(invitations).InsertOne(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := s.Claim(ctx, "KIRA-0000-0001", 3, "actor", 1); err == nil || ok {
		t.Fatal("accepted detached invitation mutation")
	}
	session, err := db.Client().StartSession()
	if err != nil {
		t.Fatal(err)
	}
	defer session.EndSession(ctx)
	_, err = session.WithTransaction(ctx, func(tx context.Context) (any, error) {
		for _, code := range []string{"KIRA-0000-0001", "KIRA-0000-0002", "KIRA-0000-9999"} {
			ok, err := s.Claim(tx, code, 3, "actor", 1)
			if err != nil {
				return nil, err
			}
			if ok {
				t.Fatal("claimed disabled, already assigned, or missing invitation")
			}
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
