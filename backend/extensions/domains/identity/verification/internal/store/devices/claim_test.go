package devices

import (
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestClaimRequiresUniquePendingDeviceAndOnlyChargesChosenTicket(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	s := Devices{DB: mongoadapters.ForDatabase(db).Connection()}
	now := time.UnixMilli(1000000000000)
	for _, id := range []string{"uri-one", "uri-one", "uri-two"} {
		if err := s.SavePendingTOTP(ctx, "owner", "fixture-secret", id, now.UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ClaimTOTP(ctx, "owner", "uri-one", now, 5, time.Hour); !errors.Is(err, mongo.ErrNoDocuments) {
		t.Fatal("ambiguous proof matched", err)
	}
	if _, err := s.ClaimTOTP(ctx, "owner", "uri-two", now, 5, time.Hour); err != nil {
		t.Fatal(err)
	}
	untouched, err := s.collection().CountDocuments(ctx, bson.M{"otpAuth": "uri-one", "attempts": 0})
	if err != nil || untouched != 2 {
		t.Fatal("ambiguous records were charged", untouched, err)
	}
	charged, err := s.collection().CountDocuments(ctx, bson.M{"otpAuth": "uri-two", "attempts": 1})
	if err != nil || charged != 1 {
		t.Fatal("unique device charge missing", charged, err)
	}
}
