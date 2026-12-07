package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type summaryDoc struct {
	UUID    string   `bson:"UUID"`
	UID     int64    `bson:"uid"`
	Email   string   `bson:"email"`
	Roles   []string `bson:"roles"`
	Created int64    `bson:"userCreateDateTime"`
}

func (d summaryDoc) toSummary() api.AccountSummary {
	return api.AccountSummary{
		AccountID: d.UUID,
		UID:       d.UID,
		Email:     d.Email,
		Roles:     d.Roles,
		CreatedAt: d.Created,
	}
}

func summaryProjection() bson.M {
	return bson.M{"_id": 0, "UUID": 1, "uid": 1, "email": 1, "roles": 1, "userCreateDateTime": 1}
}

func (s *Store) ByAccountID(ctx context.Context, accountID string) (api.Credentials, error) {
	if accountID == "" {
		return api.Credentials{}, absentAccount{mongo.ErrNoDocuments}
	}
	var account document
	err := s.accounts().FindOne(ctx, bson.M{"UUID": accountID}).Decode(&account)
	return api.Credentials(account), normalizeMissing(err)
}

type directoryView struct{ store *Store }

func (s *Store) Directory() api.Directory { return directoryView{store: s} }

func (d directoryView) ByAccountID(ctx context.Context, accountID string) (api.AccountSummary, bool, error) {
	if accountID == "" {
		return api.AccountSummary{}, false, nil
	}
	var row summaryDoc
	err := d.store.accounts().FindOne(ctx, bson.M{"UUID": accountID}, options.FindOne().SetProjection(summaryProjection())).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.AccountSummary{}, false, nil
	}
	if err != nil {
		return api.AccountSummary{}, false, err
	}
	return row.toSummary(), true, nil
}

func (d directoryView) ByUID(ctx context.Context, uid int64) (api.AccountSummary, bool, error) {
	if uid <= 0 {
		return api.AccountSummary{}, false, nil
	}
	var row summaryDoc
	err := d.store.accounts().FindOne(ctx, bson.M{"uid": uid}, options.FindOne().SetProjection(summaryProjection())).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.AccountSummary{}, false, nil
	}
	if err != nil {
		return api.AccountSummary{}, false, err
	}
	return row.toSummary(), true, nil
}

func (d directoryView) BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]api.AccountSummary, error) {
	out := make(map[string]api.AccountSummary, len(accountIDs))
	if len(accountIDs) == 0 {
		return out, nil
	}
	cur, err := d.store.accounts().Find(ctx, bson.M{"UUID": bson.M{"$in": accountIDs}}, options.Find().SetProjection(summaryProjection()))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var row summaryDoc
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		out[row.UUID] = row.toSummary()
	}
	return out, cur.Err()
}

func (d directoryView) BatchByUIDs(ctx context.Context, uids []int64) (map[int64]api.AccountSummary, error) {
	out := make(map[int64]api.AccountSummary, len(uids))
	if len(uids) == 0 {
		return out, nil
	}
	cur, err := d.store.accounts().Find(ctx, bson.M{"uid": bson.M{"$in": uids}}, options.Find().SetProjection(summaryProjection()))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var row summaryDoc
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		out[row.UID] = row.toSummary()
	}
	return out, cur.Err()
}
