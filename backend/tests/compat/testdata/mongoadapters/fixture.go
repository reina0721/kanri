package mongoadapters

import (
	"context"
	"github.com/reina0721/kanri/backend/extensions/system/database/testdata/binding"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type Database struct {
	DB *mongo.Database
	binding.Adapters
}

func ForDatabase(db *mongo.Database) Database { return Database{DB: db} }

func (d Database) Database() *mongo.Database { return d.DB }
func (d Database) Within(ctx context.Context, fn func(context.Context) error) error {
	return binding.Within(ctx, d.DB, fn)
}
func Adapters() binding.Adapters { return binding.Adapters{} }

func (d Database) Connection() binding.Connection { return binding.ForDatabase(d.DB) }
