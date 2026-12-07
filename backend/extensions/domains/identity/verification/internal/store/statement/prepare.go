package statement

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func reviewIndex() bson.D {
	return bson.D{{Key: "open", Value: 1}, {Key: "reservedAt", Value: 1}, {Key: "_id", Value: 1}}
}

func matchesReviewIndex(raw bson.Raw) bool {
	key, ok := raw.Lookup("key").DocumentOK()
	if !ok {
		return false
	}
	fields, err := key.Elements()
	expected := reviewIndex()
	if err != nil || len(fields) != len(expected) {
		return false
	}
	for i, field := range fields {
		direction, ok := field.Value().AsInt64OK()
		if !ok || direction != 1 || field.Key() != expected[i].Key {
			return false
		}
	}
	hidden, _ := raw.Lookup("hidden").BooleanOK()
	sparse, _ := raw.Lookup("sparse").BooleanOK()
	return !hidden && !sparse && raw.Lookup("partialFilterExpression").Type == 0 && raw.Lookup("collation").Type == 0
}

// Prepare runs only on the sending release, after MongoDB is initialized.
// A deployment can create this ordinary, non-expiring collection and index
// separately and grant the serving identity only catalog inspection and CRUD.
func (l *Ledger) Prepare(ctx context.Context) error {
	db, err := l.database()
	if err != nil {
		return err
	}
	filter := bson.M{"name": Collection}
	specs, err := db.ListCollectionSpecifications(ctx, filter)
	if err != nil {
		return err
	}
	if len(specs) == 0 {
		if err = db.CreateCollection(ctx, Collection); err != nil {
			var e mongo.ServerError
			if !errors.As(err, &e) || !e.HasErrorCode(48) {
				return err
			}
		}
		specs, err = db.ListCollectionSpecifications(ctx, filter)
		if err != nil {
			return err
		}
	}
	if len(specs) != 1 {
		return errUnavailable
	}
	info := specs[0]
	capped, _ := info.Options.Lookup("capped").BooleanOK()
	if info.Type != "collection" || info.ReadOnly || capped || info.Options.Lookup("timeseries").Type != 0 || info.Options.Lookup("expireAfterSeconds").Type != 0 || info.Options.Lookup("collation").Type != 0 {
		return errors.New("verification delivery statements require an ordinary durable collection with simple collation")
	}
	c := db.Collection(Collection)
	cur, err := c.Indexes().List(ctx)
	if err != nil {
		return err
	}
	defer cur.Close(ctx)
	available := false
	for cur.Next(ctx) {
		if cur.Current.Lookup("expireAfterSeconds").Type != 0 {
			return errors.New("verification delivery statements cannot expire")
		}
		if matchesReviewIndex(cur.Current) {
			available = true
		}
	}
	if err = cur.Err(); err != nil || available {
		return err
	}
	_, err = c.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: reviewIndex()})
	return err
}
