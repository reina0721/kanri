//go:build recoverydrill

package recoverydrill

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
)

func seed(t testing.TB, db *mongo.Database, token string) {
	t.Helper()
	reservation := bson.NewObjectID()
	stamp := time.Now().Add(-48 * time.Hour).UTC().Truncate(time.Millisecond)
	secret := rand.Text()
	sets := map[string][]any{
		"general-email-verification-codes":     {bson.M{"email": "used@example.test", "emailLowerCase": "used@example.test", "used": true, "verificationCode": "004321", "verificationCreatedDate": stamp.UnixMilli(), "totalCreateTimesToday": 0, "totalVerifierTimesToday": 0}},
		"general-2fa-email-verification-codes": {bson.M{"uuid": "drill-factors", "used": false, "verificationCode": "004322", "verificationCreatedDate": stamp.UnixMilli(), "totalCreateTimesToday": 1, "totalVerifierTimesToday": 1, "deliveryGeneration": reservation}},
		"user-totp-authenticators":             {bson.M{"UUID": "drill-factors", "enabled": true, "secret": secret, "otpAuth": "otpauth://totp/drill?secret=" + secret}},
		"verification-delivery-statements":     {bson.M{"_id": reservation, "kind": "factor", "outcome": "reserved", "restoration": "pending", "open": true, "revision": int64(1), "reservedAt": stamp}},
		"user-auths":                           {bson.M{"UUID": "drill-viewer", "uid": int64(7), "token": token, "roles": bson.A{"drill-reviewer"}}},
		"user-infos":                           {bson.M{"UUID": "drill-viewer", "uid": int64(7), "username": "Restored Viewer"}},
		"rbac-roles":                           {bson.M{"roleUuid": "drill-role", "roleName": "drill-reviewer", "apiPathPermissions": bson.A{"/rbac/getRbacApiPath", "/video/pending/approved"}}},
		"rbac-api-lists":                       {bson.M{"apiPath": "/fixture/drill", "creatorUUID": "drill-viewer", "isAssignedOnce": false}},
		"browsing-histories":                   {bson.M{"_id": bson.NewObjectID(), "UUID": "drill-viewer", "uid": int32(7), "id": "4", "category": "video", "anchor": nil, "lastUpdateDateTime": int64(8)}},
		"videos":                               {bson.M{"videoId": int64(4), "pendingReview": false, "uploaderUUID": "drill-viewer", "uploaderId": int64(7), "title": "drill", "uploadDate": int64(100)}, bson.M{"videoId": int64(5), "pendingReview": true, "uploaderUUID": "drill-viewer", "uploaderId": int64(7), "title": "drill", "uploadDate": int64(121)}},
		"removed-videos":                       {bson.M{"videoId": int64(88), "title": "archived", "_operatorUid_": int32(0), "_operatorUUID_": "drill-viewer"}},
		"video-comments":                       {bson.M{"videoId": float64(4), "commentIndex": int64(1), "commentRoute": "4.1", "text": "legacy"}},
		"removed-video-comments":               {bson.M{"videoId": float64(4), "commentIndex": int32(11), "commentRoute": "4.11", "_operatorUUID_": "drill-viewer"}},
	}
	for name, rows := range sets {
		_, err := db.Collection(name).InsertMany(t.Context(), rows)
		require(t, err, "seed "+name)
	}
	_, err := db.Collection("browsing-histories").Indexes().CreateOne(t.Context(), mongo.IndexModel{Keys: bson.D{{Key: "uid", Value: 1}, {Key: "id", Value: -1}}, Options: options.Index().SetName("legacy_history_order")})
	require(t, err, "seed historical index")
}

// No fixture writers run between this majority+j acknowledgement and dump
// completion. The server timestamps the durable high-water mark in the data.
func mark(t testing.TB, ctx context.Context, db *mongo.Database, generation int) time.Time {
	t.Helper()
	journal := true
	c := db.Collection("drill-watermarks", options.Collection().SetWriteConcern(&writeconcern.WriteConcern{W: "majority", Journal: &journal}))
	var row struct{ At time.Time }
	err := c.FindOneAndUpdate(ctx, bson.M{"_id": generation}, bson.M{"$currentDate": bson.M{"at": true}}, options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)).Decode(&row)
	require(t, err, "acknowledge journaled water mark")
	return row.At
}

type contents struct {
	Rows, Indexes       int
	Digest, IndexDigest string
}

func inventory(t testing.TB, db *mongo.Database) map[string]contents {
	t.Helper()
	ctx := t.Context()
	names, err := db.ListCollectionNames(ctx, bson.M{})
	require(t, err, "inventory namespaces")
	result := make(map[string]contents, len(names))
	for _, name := range names {
		c := db.Collection(name)
		var got contents
		cur, err := c.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
		require(t, err, "inventory BSON rows")
		h := sha256.New()
		for cur.Next(ctx) {
			h.Write(cur.Current)
			got.Rows++
		}
		require(t, cur.Err(), "inventory BSON cursor")
		require(t, cur.Close(ctx), "close rows")
		got.Digest = hex.EncodeToString(h.Sum(nil))
		h.Reset()
		ix, err := c.Indexes().List(ctx)
		require(t, err, "inventory index specifications")
		var specs []string
		for ix.Next(ctx) {
			// index field ordering is semantic; preserve the original raw subdocument.
			parts := bson.D{}
			for _, field := range []string{"name", "key", "v", "unique", "sparse", "hidden", "partialFilterExpression", "collation", "expireAfterSeconds"} {
				if value := ix.Current.Lookup(field); value.Type != 0 {
					parts = append(parts, bson.E{Key: field, Value: value})
				}
			}
			data, err := bson.Marshal(parts)
			require(t, err, "canonical index metadata")
			specs = append(specs, string(data))
		}
		require(t, ix.Err(), "inventory index cursor")
		require(t, ix.Close(ctx), "close index cursor")
		slices.Sort(specs)
		for _, spec := range specs {
			h.Write([]byte(spec))
		}
		got.Indexes = len(specs)
		got.IndexDigest = hex.EncodeToString(h.Sum(nil))
		result[name] = got
	}
	return result
}

func counter(t testing.TB, db *mongo.Database, id string) int64 {
	t.Helper()
	var row struct {
		Value int64 `bson:"sequenceValue"`
	}
	require(t, db.Collection("sequence-values").FindOne(t.Context(), bson.M{"_id": id}).Decode(&row), "counter "+id)
	return row.Value
}
