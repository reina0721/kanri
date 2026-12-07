package migrations

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestOwnerPageHonorsLimitAndHistoricalDefinition(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 30*time.Second)
	r := boundRepair(t, db, singletonPlan())
	if r.Definition != "5f85dce5a87b3c163ea7729495209cb14f0fbcc2c16b8af6c191ce060b5fba3b" || boundRepair(t, db, floorPlan()).Definition != "573eb7188767075fae912f5a2247776c4cffd1ca43418938f75dd50a67c55331" {
		t.Fatal("historical owner fingerprint changed")
	}
	seed(t, ctx, db, "user-auths", bson.M{"_id": 1, "uid": 1}, bson.M{"_id": 2, "uid": 2}, bson.M{"_id": 3, "uid": 3})
	p := port.Checkpoint{Owner: r.ID, Version: r.Version}
	p, done, err := r.Step(ctx, p, port.Batch{Limit: 2})
	if err != nil || done || p.Phase != 0 || bson.Raw(p.Token).Lookup("_id").Int32() != 2 {
		t.Fatalf("first bounded page %+v %v", p, err)
	}
	p, done, err = r.Step(ctx, p, port.Batch{Limit: 2})
	if err != nil || done || p.Phase != 1 || len(p.Token) != 0 {
		t.Fatalf("second bounded page %+v %v", p, err)
	}
	for _, value := range []bson.D{{{Key: "$match", Value: "not a continuation"}}, {{Key: "_id", Value: 2}, {Key: "predicate", Value: true}}} {
		token, e := bson.Marshal(value)
		if e != nil {
			t.Fatal(e)
		}
		if r.Accepts(port.Checkpoint{Owner: r.ID, Version: r.Version, Token: token}) {
			t.Fatal("accepted a query document as a continuation")
		}
	}
}

func TestOwnerStepSharesCheckpointTransaction(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 30*time.Second)
	adapter := mongoadapters.ForDatabase(db)
	bind := func(page func(context.Context, port.Checkpoint, port.Batch) (port.Checkpoint, bool, error)) port.Repair {
		r, err := port.NewRepair("fixture.rows", 1, strings.Repeat("a", 64), func(p port.Checkpoint) bool { return p.Phase <= 1 }, page)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := bind(func(ctx context.Context, p port.Checkpoint, batch port.Batch) (port.Checkpoint, bool, error) {
		if mongo.SessionFromContext(ctx) == nil || !batch.Apply || batch.Limit != port.MaxRepairBatch {
			t.Fatal("step lost its batch or transaction context")
		}
		if _, err := db.Collection("example-items").InsertOne(ctx, bson.M{"_id": 1}); err != nil {
			return p, false, err
		}
		p.Phase = 2
		return p, true, nil
	})
	if _, err := Run(ctx, db, adapter, "apply", []port.Repair{r}); !errors.Is(err, port.ErrRepairDefinition) {
		t.Fatalf("malformed projection: %v", err)
	}
	n, err := db.Collection("example-items").CountDocuments(ctx, bson.D{})
	if n != 0 || err != nil {
		t.Fatalf("rejected owner result committed %d writes: %v", n, err)
	}
	r = bind(func(ctx context.Context, p port.Checkpoint, batch port.Batch) (port.Checkpoint, bool, error) {
		if _, err := db.Collection("example-items").InsertOne(ctx, bson.M{"_id": 1}); err != nil {
			return p, false, err
		}
		p.Phase, p.Checked, p.Pending, p.Changed = 1, 1, 1, 1
		return p, true, nil
	})
	results, err := Run(ctx, db, adapter, "apply", []port.Repair{r})
	if err != nil || len(results) != 1 || results[0].State != "applied" {
		t.Fatalf("resumed result %v: %v", results, err)
	}
	c, err := current(ctx, db, r)
	if err != nil || c == nil || c.Status != "complete" || c.Progress.Changed != 1 || c.Fence != 2 {
		t.Fatalf("final fenced receipt %+v: %v", c, err)
	}
}
