package challenge

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func restoreGeneration(col *mongo.Collection, match bson.M, raw bson.Raw) func(context.Context) (bool, error) {
	return func(repair context.Context) (bool, error) {
		if raw == nil {
			r, err := col.DeleteOne(repair, match)
			return err == nil && r.DeletedCount == 1, err
		}
		r, err := col.ReplaceOne(repair, match, raw)
		return err == nil && r.MatchedCount == 1, err
	}
}

// A live reliable sender may retry an unconfirmed write. Once its CAS has a
// known result, it must never run again, even if a newer sender later restores
// this same old generation. Discard the in-memory before-image at that point.
func settleOnce(restore func(context.Context) (bool, error)) func(context.Context) (bool, error) {
	permit := make(chan struct{}, 1)
	var matched bool
	return func(ctx context.Context) (bool, error) {
		select {
		case permit <- struct{}{}:
		case <-ctx.Done():
			return false, ctx.Err()
		}
		defer func() { <-permit }()
		if restore == nil {
			return matched, nil
		}
		m, err := restore(ctx)
		if err == nil {
			matched, restore = m, nil
		}
		return m, err
	}
}
