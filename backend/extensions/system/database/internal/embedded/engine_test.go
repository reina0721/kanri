package embedded_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/system/database/internal/embedded"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readconcern"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
)

func openTestClient(t *testing.T, dbPath string) (*embedded.Engine, *mongo.Client) {
	t.Helper()
	eng, err := embedded.Open(dbPath)
	if err != nil {
		t.Fatalf("open embedded engine: %v", err)
	}
	opts := options.Client().
		ApplyURI(embedded.VirtualURI).
		SetDialer(eng.Dialer()).
		SetTimeout(5 * time.Second).
		SetServerSelectionTimeout(5 * time.Second)
	client, err := mongo.Connect(opts)
	if err != nil {
		_ = eng.Close(context.Background())
		t.Fatalf("connect mongo client: %v", err)
	}
	if err := client.Ping(t.Context(), readpref.Primary()); err != nil {
		_ = client.Disconnect(context.Background())
		_ = eng.Close(context.Background())
		t.Fatalf("ping embedded engine: %v", err)
	}
	return eng, client
}

func TestEmbeddedCRUDIndexesTransactionsAndPersistence(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "kanri.embedded.db")
	eng, client := openTestClient(t, dbPath)

	ctx := t.Context()
	db := client.Database("kanri")
	users := db.Collection("users")

	// 1. Create unique partial index and verify duplicate key detection (11000).
	_, err := users.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "email", Value: 1}},
		Options: options.Index().
			SetName("email_active_unique").
			SetUnique(true).
			SetPartialFilterExpression(bson.D{{Key: "deleted", Value: false}}),
	})
	if err != nil {
		t.Fatalf("create unique partial index: %v", err)
	}

	if _, err := users.InsertOne(ctx, bson.D{
		{Key: "email", Value: "alice@example.com"},
		{Key: "deleted", Value: false},
		{Key: "tags", Value: bson.A{"admin", "owner"}},
		{Key: "score", Value: int64(10)},
	}); err != nil {
		t.Fatalf("insert alice: %v", err)
	}

	// Duplicate active email must fail with mongo.IsDuplicateKeyError.
	_, dupErr := users.InsertOne(ctx, bson.D{
		{Key: "email", Value: "alice@example.com"},
		{Key: "deleted", Value: false},
	})
	if !mongo.IsDuplicateKeyError(dupErr) {
		t.Fatalf("expected duplicate key error, got: %v", dupErr)
	}

	// Soft-deleted email does NOT match partial filter, so insert succeeds.
	if _, err := users.InsertOne(ctx, bson.D{
		{Key: "email", Value: "alice@example.com"},
		{Key: "deleted", Value: true},
	}); err != nil {
		t.Fatalf("insert soft-deleted duplicate should succeed: %v", err)
	}

	// 2. Regex search, array membership, $inc, $addToSet, $pull.
	var found bson.M
	err = users.FindOne(ctx, bson.M{
		"email":   bson.Regex{Pattern: "^ALICE@", Options: "i"},
		"deleted": false,
		"tags":    "admin",
	}).Decode(&found)
	if err != nil {
		t.Fatalf("findOne regex + array: %v", err)
	}

	res, err := users.UpdateOne(ctx,
		bson.M{"email": "alice@example.com", "deleted": false},
		bson.M{
			"$inc":      bson.M{"score": int64(5)},
			"$addToSet": bson.M{"tags": "editor"},
			"$pull":     bson.M{"tags": "owner"},
		},
	)
	if err != nil || res.MatchedCount != 1 || res.ModifiedCount != 1 {
		t.Fatalf("updateOne failed: res=%+v err=%v", res, err)
	}

	// 3. Pipeline FindOneAndUpdate with $$NOW, $expr, $switch, $cond, $add (like system/jobs).
	jobs := db.Collection("jobs")
	past := time.Now().UTC().Add(-time.Minute)
	if _, err := jobs.InsertOne(ctx, bson.D{
		{Key: "jobId", Value: "j1"},
		{Key: "kind", Value: "sync"},
		{Key: "status", Value: "pending"},
		{Key: "attempts", Value: int32(0)},
		{Key: "maxAttempts", Value: int32(3)},
		{Key: "runAt", Value: past},
	}); err != nil {
		t.Fatalf("insert job: %v", err)
	}

	var claimed bson.M
	err = jobs.FindOneAndUpdate(ctx,
		bson.M{
			"status": "pending",
			"runAt":  bson.M{"$type": "date"},
			"$expr":  bson.M{"$lte": bson.A{"$runAt", "$$NOW"}},
		},
		bson.A{
			bson.M{"$set": bson.M{
				"status": "running",
				"attempts": bson.M{"$add": bson.A{"$attempts", 1}},
				"leaseUntil": bson.M{"$add": bson.A{
					"$$NOW",
					bson.M{"$switch": bson.M{
						"branches": bson.A{bson.M{"case": bson.M{"$eq": bson.A{"$kind", "sync"}}, "then": int64(30000)}},
						"default":  int64(10000),
					}},
				}},
			}},
		},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&claimed)
	if err != nil {
		t.Fatalf("pipeline findOneAndUpdate: %v", err)
	}
	if claimed["status"] != "running" {
		t.Fatalf("expected claimed status=running, got %v", claimed["status"])
	}
	if _, ok := claimed["leaseUntil"].(bson.DateTime); !ok {
		t.Fatalf("expected leaseUntil bson.DateTime, got %T", claimed["leaseUntil"])
	}

	// 4. Aggregation with $lookup across array foreignField (like rbac.ListPermissions).
	paths := db.Collection("rbac_paths")
	roles := db.Collection("rbac_roles")
	_, _ = paths.InsertOne(ctx, bson.M{"apiPath": "GET /api/v1/spaces", "createDateTime": int64(100), "apiPathUuid": "p1"})
	_, _ = paths.InsertOne(ctx, bson.M{"apiPath": "POST /api/v1/spaces", "createDateTime": int64(200), "apiPathUuid": "p2"})
	_, _ = roles.InsertOne(ctx, bson.M{"roleName": "reader", "apiPathPermissions": bson.A{"GET /api/v1/spaces"}})

	cur, err := paths.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$sort", Value: bson.D{{Key: "createDateTime", Value: -1}}}},
		{{Key: "$lookup", Value: bson.M{"from": "rbac_roles", "localField": "apiPath", "foreignField": "apiPathPermissions", "as": "assigned"}}},
		{{Key: "$set", Value: bson.M{"isAssignedOnce": bson.M{"$gt": bson.A{bson.M{"$size": "$assigned"}, 0}}}}},
		{{Key: "$unset", Value: "assigned"}},
	})
	if err != nil {
		t.Fatalf("aggregate lookup: %v", err)
	}
	var aggRows []bson.M
	if err := cur.All(ctx, &aggRows); err != nil {
		t.Fatalf("decode aggregate: %v", err)
	}
	if len(aggRows) != 2 || aggRows[0]["isAssignedOnce"] != false || aggRows[1]["isAssignedOnce"] != true {
		t.Fatalf("unexpected aggregate rows: %+v", aggRows)
	}

	// 5. Real ACID multi-document transaction: rollback AND commit.
	txOpts := options.Transaction().
		SetReadConcern(readconcern.Snapshot()).
		SetReadPreference(readpref.Primary()).
		SetWriteConcern(writeconcern.Majority())

	sentinel := errors.New("abort me")
	err = client.UseSession(ctx, func(sc context.Context) error {
		_, txErr := mongo.SessionFromContext(sc).WithTransaction(sc, func(txCtx context.Context) (any, error) {
			if _, e := db.Collection("ledger").InsertOne(txCtx, bson.M{"_id": "rolled-back", "v": 1}); e != nil {
				return nil, e
			}
			return nil, sentinel
		}, txOpts)
		return txErr
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel rollback error, got %v", err)
	}
	cnt, err := db.Collection("ledger").CountDocuments(ctx, bson.M{"_id": "rolled-back"})
	if err != nil || cnt != 0 {
		t.Fatalf("rolled-back doc should not exist: cnt=%d err=%v", cnt, err)
	}

	err = client.UseSession(ctx, func(sc context.Context) error {
		_, txErr := mongo.SessionFromContext(sc).WithTransaction(sc, func(txCtx context.Context) (any, error) {
			if _, e := db.Collection("ledger").InsertOne(txCtx, bson.M{"_id": "committed-1", "v": 42}); e != nil {
				return nil, e
			}
			if _, e := db.Collection("ledger").InsertOne(txCtx, bson.M{"_id": "committed-2", "v": 99}); e != nil {
				return nil, e
			}
			return nil, nil
		}, txOpts)
		return txErr
	})
	if err != nil {
		t.Fatalf("commit transaction: %v", err)
	}

	// 6. TTL index sweep.
	sessions := db.Collection("sessions")
	_, err = sessions.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "expiresAt", Value: 1}},
		Options: options.Index().SetName("ttl").SetExpireAfterSeconds(0),
	})
	if err != nil {
		t.Fatalf("create ttl index: %v", err)
	}
	_, _ = sessions.InsertOne(ctx, bson.M{"_id": "expired", "expiresAt": time.Now().UTC().Add(-time.Hour)})
	_, _ = sessions.InsertOne(ctx, bson.M{"_id": "fresh", "expiresAt": time.Now().UTC().Add(time.Hour)})
	eng.SweepTTL(time.Now().UTC())
	if n, err := sessions.CountDocuments(ctx, bson.M{}); err != nil || n != 1 {
		t.Fatalf("expected 1 session after TTL sweep, got %d err=%v", n, err)
	}

	// 7. Close and reopen: verify full single-file persistence across restart.
	if err := client.Disconnect(ctx); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	if err := eng.Close(ctx); err != nil {
		t.Fatalf("close engine: %v", err)
	}

	eng2, client2 := openTestClient(t, dbPath)
	defer func() {
		_ = client2.Disconnect(context.Background())
		_ = eng2.Close(context.Background())
	}()

	var persisted bson.M
	if err := client2.Database("kanri").Collection("ledger").FindOne(ctx, bson.M{"_id": "committed-1"}).Decode(&persisted); err != nil {
		t.Fatalf("persisted doc missing after reopen: %v", err)
	}
	if persisted["v"] != int32(42) {
		t.Fatalf("unexpected persisted value: %#v", persisted["v"])
	}
}
