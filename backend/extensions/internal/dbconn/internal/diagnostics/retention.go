package diagnostics

import (
	"context"
	"errors"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"maps"
	"regexp"
	"slices"
)

var viewName = regexp.MustCompile("^[a-z][a-z0-9-]*$")
var className = regexp.MustCompile(`^[a-z][A-Za-z0-9]{0,63}$`)
var errReport = errors.New("retention report view unavailable")

func countView(ctx context.Context, db *mongo.Database, view string, exprs bson.M) ([]port.Tally, error) {
	// With nameOnly+authorizedCollections a find-only view identity can verify
	// the installed namespace without learning the underlying catalog.
	cur, err := db.ListCollections(ctx, bson.M{"name": view}, options.ListCollections().SetNameOnly(true).SetAuthorizedCollections(true))
	if err != nil {
		return nil, err
	}
	var names []struct{ Type string }
	if err = cur.All(ctx, &names); err != nil {
		return nil, err
	}
	if len(names) != 1 || names[0].Type != "view" {
		return nil, errReport
	}

	if len(exprs) == 0 || len(exprs) > 32 {
		return nil, errReport
	}
	classes := slices.Sorted(maps.Keys(exprs))
	group := bson.D{{Key: "_id", Value: nil}}
	for _, name := range classes {
		if !className.MatchString(name) {
			return nil, errReport
		}
		group = append(group, bson.E{Key: name, Value: bson.M{"$sum": bson.M{"$cond": bson.A{exprs[name], int64(1), int64(0)}}}})
	}
	cursor, err := db.Collection(view).Aggregate(ctx, bson.A{bson.M{"$group": group}}, options.Aggregate().SetAllowDiskUse(false))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	var row bson.Raw
	if cursor.Next(ctx) {
		row = cursor.Current
	}
	result := make([]port.Tally, 0, len(classes))
	for _, name := range classes {
		var n int64
		if row != nil {
			value, ok := row.Lookup(name).AsInt64OK()
			if !ok || value < 0 {
				return nil, errReport
			}
			n = value
		}
		result = append(result, port.Tally{Group: view, Class: name, Count: n})
	}
	return result, cursor.Err()
}
