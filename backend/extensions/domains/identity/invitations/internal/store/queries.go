package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

func (s *Store) Invitation(ctx context.Context, code string) (api.Invitation, error) {
	var invitation Invitation
	err := dbconn.Database(s.Database).Collection(invitations, options.Collection().SetReadPreference(readpref.Primary())).FindOne(ctx, bson.M{"invitationCode": code}).Decode(&invitation)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.Invitation{}, api.ErrNotFound
	}
	return api.Invitation(invitation), err
}

func (s *Store) MyInvitations(ctx context.Context, uid int64, page, pageSize int) (api.InvitationPage, error) {
	col := dbconn.Database(s.Database).Collection(invitations)
	filter := bson.M{"creatorUid": uid}
	total, err := col.CountDocuments(ctx, filter)
	if err != nil {
		return api.InvitationPage{}, err
	}
	if total == 0 {
		return api.InvitationPage{Items: []api.InvitationListItem{}, Total: 0}, nil
	}
	skip := int64(page-1) * int64(pageSize)
	opts := options.Find().
		SetSort(bson.D{{Key: "generationDateTime", Value: -1}, {Key: "invitationId", Value: -1}}).
		SetSkip(skip).
		SetLimit(int64(pageSize)).
		SetProjection(bson.M{
			"_id": 0, "invitationId": 1, "creatorUid": 1, "invitationCode": 1,
			"generationDateTime": 1, "disabled": 1, "assignee": 1, "assigneeUUID": 1, "usedDateTime": 1,
		})
	cursor, err := col.Find(ctx, filter, opts)
	if err != nil {
		return api.InvitationPage{}, err
	}
	var rows []Invitation
	if err := cursor.All(ctx, &rows); err != nil {
		return api.InvitationPage{}, err
	}
	items := make([]api.InvitationListItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, api.InvitationListItem{
			InvitationID: row.InvitationID,
			CreatorUID:   row.CreatorUID,
			Code:         row.Code,
			Generated:    row.Generated,
			Disabled:     row.Disabled,
			Assignee:     row.Assignee,
			AssigneeUUID: row.AssigneeUUID,
			Used:         row.Used,
		})
	}
	return api.InvitationPage{Items: items, Total: total}, nil
}

func (s *Store) DisableInvitation(ctx context.Context, code string, now int64) error {
	res, err := dbconn.Database(s.Database).Collection(invitations, options.Collection().SetReadPreference(readpref.Primary())).UpdateOne(
		ctx,
		bson.M{"invitationCode": code},
		bson.M{"$set": bson.M{"disabled": true, "editDateTime": now}},
	)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return api.ErrNotFound
	}
	return nil
}
