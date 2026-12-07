package store

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

type magicLinkDoc struct {
	TokenHash      string     `bson:"tokenHash"`
	AccountID      string     `bson:"accountId,omitempty"`
	EmailLowerCase string     `bson:"emailLowerCase"`
	CreatedAt      time.Time  `bson:"createdAt"`
	ExpiresAt      time.Time  `bson:"expiresAt"`
	UsedAt         *time.Time `bson:"usedAt,omitempty"`
}

type MagicLinkStore struct {
	db dbconn.Connection
}

func NewMagicLinkStore(db dbconn.Connection) *MagicLinkStore {
	return &MagicLinkStore{db: db}
}

func (s *MagicLinkStore) collection() *mongo.Collection {
	return dbconn.Database(s.db).Collection("magic-login-tokens", options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *MagicLinkStore) InsertMagicLink(ctx context.Context, record api.MagicLinkTokenRecord) error {
	doc := magicLinkDoc{
		TokenHash:      record.TokenHash,
		AccountID:      record.AccountID,
		EmailLowerCase: record.EmailLowerCase,
		CreatedAt:      record.CreatedAt,
		ExpiresAt:      record.ExpiresAt,
	}
	_, err := s.collection().InsertOne(ctx, doc)
	return err
}

func (s *MagicLinkStore) DeleteUnusedMagicLink(ctx context.Context, tokenHash string) error {
	_, err := s.collection().DeleteOne(ctx, bson.M{"tokenHash": tokenHash, "usedAt": nil})
	return err
}

func (s *MagicLinkStore) ConsumeMagicLink(ctx context.Context, tokenHash string, now time.Time) (api.MagicLinkResult, bool, error) {
	var doc magicLinkDoc
	err := s.collection().FindOneAndUpdate(ctx,
		bson.M{
			"tokenHash": tokenHash,
			"usedAt":    nil,
			"expiresAt": bson.M{"$gt": now},
		},
		bson.M{"$set": bson.M{"usedAt": now}},
		options.FindOneAndUpdate().SetReturnDocument(options.Before),
	).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.MagicLinkResult{}, false, nil
	}
	if err != nil {
		return api.MagicLinkResult{}, false, err
	}
	return api.MagicLinkResult{
		AccountID:      doc.AccountID,
		EmailLowerCase: doc.EmailLowerCase,
	}, true, nil
}
