package challenge

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/event"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestProofResponseNeverReadsUsedExpiredOrUnrelatedFields(t *testing.T) {
	const private = "not-a-proof-field-private-sentinel"
	var mu sync.Mutex
	var calls, returned int
	var leaked bool
	monitor := &event.CommandMonitor{Succeeded: func(_ context.Context, e *event.CommandSucceededEvent) {
		if e.CommandName != "findAndModify" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		calls++
		if row, ok := e.Reply.Lookup("value").DocumentOK(); ok {
			returned++
			leaked = leaked || bytes.Contains(row, []byte(private)) || row.Lookup("email").Type != 0 || row.Lookup("deliveryGeneration").Type != 0
		}
	}}
	ctx, db := mongotest.MongoDatabaseWithMonitor(t, 0, monitor)
	s := Challenges{DB: mongoadapters.ForDatabase(db).Connection()}
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, bound := range []bool{false, true} {
		col, key := s.challenges(bound)
		for _, k := range []string{"used", "expired", "active"} {
			stamp := now.Add(-time.Minute)
			if k == "expired" {
				stamp = now.Add(-2 * time.Minute)
			}
			code := "000123"
			if k != "active" {
				code = private
			}
			_, err := col.InsertOne(ctx, bson.M{key: k, "exclusive": "fixture", "email": private, "used": k == "used", "verificationCode": code, "createdBy": private, "verificationCreatedDate": stamp.UnixMilli(), "deliveryGeneration": bson.NewObjectID(), "oldExtraField": private, "totalCreateTimesToday": 1, "totalVerifierTimesToday": 0})
			if err != nil {
				t.Fatal(err)
			}
			proof, err := s.ClaimEmail(ctx, bound, k, "fixture", now, 5, time.Minute)
			if k == "active" {
				if err != nil || proof.Code != code || proof.Created != stamp.UnixMilli() || proof.Attempts != 1 || proof.Sends != 1 {
					t.Fatal("active exact-TTL boundary or proof DTO changed", err)
				}
			} else if !errors.Is(err, mongo.ErrNoDocuments) {
				t.Fatal("received inactive challenge", err)
			}
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 6 || returned != 2 || leaked {
		t.Fatal("proof data exposure changed", calls, returned, leaked)
	}
}
