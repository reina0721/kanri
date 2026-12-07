package statement

import (
	"context"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type Item = api.Receipt

func objectID(id string) (bson.ObjectID, error) {
	value, err := bson.ObjectIDFromHex(id)
	if err != nil || value.Hex() != id || value.IsZero() {
		return bson.NilObjectID, errInvalid
	}
	return value, nil
}

func validReceipt(i Item) bool {
	if i.Kind != "general" && i.Kind != "factor" || i.Revision < 1 || i.ReservedAt.IsZero() {
		return false
	}
	switch i.Outcome {
	case "reserved":
		return i.Restoration == "pending"
	case "accepted":
		return i.Restoration == "none"
	case "pre_send", "rejected", "unknown":
		return i.Restoration == "restored" || i.Restoration == "superseded" || i.Restoration == "failed"
	}
	return false
}

// Pending returns up to 32 reviewable receipts and one lookahead. A cursor
// refers to immutable ordering fields even after another operator reviews it.
func (l *Ledger) Pending(ctx context.Context, before time.Time, after string) ([]Item, error) {
	if before.IsZero() {
		return nil, errInvalid
	}
	db, err := l.database()
	if err != nil {
		return nil, err
	}
	c := db.Collection(Collection)
	where := bson.M{"open": true, "reservedAt": bson.M{"$lte": before.UTC()}}
	if after != "" {
		cursor, err := objectID(after)
		if err != nil {
			return nil, err
		}
		row, err := c.FindOne(ctx, bson.M{"_id": cursor}, options.FindOne().SetProjection(bson.M{"reservedAt": 1, "_id": 0})).Raw()
		if err != nil {
			return nil, err
		}
		millis, ok := row.Lookup("reservedAt").DateTimeOK()
		reserved := time.UnixMilli(millis).UTC()
		if !ok || reserved.IsZero() || reserved.After(before) {
			return nil, errInvalid
		}
		where["$or"] = bson.A{bson.M{"reservedAt": bson.M{"$gt": reserved}}, bson.M{"reservedAt": reserved, "_id": bson.M{"$gt": cursor}}}
	}
	order := bson.D{{Key: "reservedAt", Value: 1}, {Key: "_id", Value: 1}}
	fields := bson.M{"_id": 1, "kind": 1, "outcome": 1, "restoration": 1, "revision": 1, "reservedAt": 1}
	cur, err := c.Find(ctx, where, options.Find().SetSort(order).SetProjection(fields).SetLimit(33))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	items := make([]Item, 0, 33)
	for cur.Next(ctx) {
		var row struct {
			ID          bson.ObjectID `bson:"_id"`
			Kind        string        `bson:"kind"`
			Outcome     string        `bson:"outcome"`
			Restoration string        `bson:"restoration"`
			ReservedAt  time.Time     `bson:"reservedAt"`
			Revision    int64         `bson:"revision"`
		}
		if cur.Decode(&row) != nil || row.ID.IsZero() {
			return nil, errInvalid
		}
		item := Item{
			ID: row.ID.Hex(), Kind: row.Kind, Outcome: row.Outcome, Restoration: row.Restoration,
			ReservedAt: row.ReservedAt.UTC(), Revision: row.Revision,
		}
		if !validReceipt(item) {
			return nil, errInvalid
		}
		items = append(items, item)
	}
	return items, cur.Err()
}

// Acknowledge records which revision was reviewed. The original send outcome
// and restoration remain intact. A later proven result supersedes this view.
func (l *Ledger) Acknowledge(ctx context.Context, id string, before time.Time, revision int64) (bool, error) {
	oid, err := objectID(id)
	if err != nil || before.IsZero() || revision < 1 {
		return false, errInvalid
	}
	db, err := l.database()
	if err != nil {
		return false, err
	}
	match := bson.M{"_id": oid, "open": true, "revision": revision, "reservedAt": bson.M{"$lte": before.UTC()}}
	update := bson.M{"$set": bson.M{"open": false, "reviewedRevision": revision}, "$currentDate": bson.M{"reviewedAt": true}, "$inc": bson.M{"revision": int64(1)}}
	result, err := db.Collection(Collection).UpdateOne(ctx, match, update)
	if err != nil {
		return false, err
	}
	return result.MatchedCount == 1, nil
}
