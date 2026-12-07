package store

import (
	"context"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (s *Store) LockIssuer(ctx context.Context, uid int64, token string) (string, int64, func() error, error) {
	if err := s.requireTransaction(ctx); err != nil {
		return "", 0, nil, normalizeMissing(err)
	}
	filter := bson.M{"uid": uid}
	if token != "" {
		filter["token"] = token
	}
	var issuer struct {
		UUID    string `bson:"UUID"`
		Created int64  `bson:"userCreateDateTime"`
		Edited  *int64 `bson:"editDateTime"`
	}
	err := s.accounts().FindOneAndUpdate(ctx, filter, bson.M{"$inc": bson.M{"editDateTime": 1}}, options.FindOneAndUpdate().SetProjection(bson.M{"UUID": 1, "userCreateDateTime": 1, "editDateTime": 1})).Decode(&issuer)
	if err != nil {
		return "", 0, nil, err
	}
	restore := func() error {
		update := bson.M{"$unset": bson.M{"editDateTime": ""}}
		if issuer.Edited != nil {
			update = bson.M{"$set": bson.M{"editDateTime": *issuer.Edited}}
		}
		_, err := s.accounts().UpdateOne(ctx, filter, update)
		return err
	}
	return issuer.UUID, issuer.Created, restore, nil
}
