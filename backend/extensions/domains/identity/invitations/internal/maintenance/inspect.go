// Package maintenance contains this owner's native read-only maintenance plans.
package maintenance

import (
	"context"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type inspector interface {
	InspectMongo(context.Context, []dbconn.IndexPlan) ([]port.Finding, error)
}

func Inspection(conn dbconn.Connection) port.Inspection {
	return inspection(dbconn.NewReader(conn))
}

func inspection(reader inspector) port.Inspection {
	return port.Inspection{ID: "invitations", Version: 1, Inspect: func(ctx context.Context) ([]port.Finding, error) {
		return reader.InspectMongo(ctx, []dbconn.IndexPlan{
			{ID: "invitations.code", Collection: "user-invitation-codes", Keys: bson.D{{Key: "invitationCode", Value: 0}}, Unique: true},
			{ID: "invitations.creator-generated", Collection: "user-invitation-codes", Keys: bson.D{{Key: "creatorUid", Value: 1}, {Key: "generationDateTime", Value: -1}}},
		})
	}}
}
