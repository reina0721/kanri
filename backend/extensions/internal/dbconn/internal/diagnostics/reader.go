package diagnostics

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

type Handle interface{ Database() *mongo.Database }
type Reader struct{ Handle Handle }

func (r Reader) primary() (*mongo.Database, error) {
	if r.Handle == nil {
		return nil, errors.New("maintenance database unavailable")
	}
	active := r.Handle.Database()
	if active == nil {
		return nil, errors.New("maintenance database unavailable")
	}
	return active.Client().Database(active.Name(), options.Database().SetReadPreference(readpref.Primary())), nil
}
func (r Reader) CountMongoView(ctx context.Context, view string, expressions bson.M) ([]maintenance.Tally, error) {
	if len(view) > 110 || !viewName.MatchString(view) {
		return nil, errReport
	}
	db, err := r.primary()
	if err != nil {
		return nil, err
	}
	return countView(ctx, db, view, expressions)
}
