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
	return port.Inspection{ID: "accounts", Version: 1, Inspect: func(ctx context.Context) ([]port.Finding, error) {
		return reader.InspectMongo(ctx, []dbconn.IndexPlan{
			{ID: "accounts.uuid", Collection: "user-auths", Keys: bson.D{{Key: "UUID", Value: 0}}, Unique: true},
			{ID: "accounts.uid", Collection: "user-auths", Keys: bson.D{{Key: "uid", Value: 0}}, Unique: true},
			{ID: "accounts.email", Collection: "user-auths", Keys: bson.D{{Key: "email", Value: 0}}, Unique: true},
			{ID: "accounts.email-lower", Collection: "user-auths", Keys: bson.D{{Key: "emailLowerCase", Value: 0}}, Unique: true},
			{ID: "accounts.restriction-state", Collection: "user-auths", Keys: bson.D{{Key: "restrictionState", Value: 1}, {Key: "restrictedAt", Value: -1}, {Key: "uid", Value: 1}}},
			{ID: "accounts.lifecycle-scheduled-deletion", Collection: "user-auths", Keys: bson.D{{Key: "lifecycleState", Value: 1}, {Key: "scheduledDeletionAt", Value: 1}}},
			{ID: "accounts.sessions.id", Collection: "user_sessions", Keys: bson.D{{Key: "sessionId", Value: 0}}, Unique: true},
			{ID: "accounts.sessions.token-hash", Collection: "user_sessions", Keys: bson.D{{Key: "tokenHash", Value: 0}}, Unique: true},
			{ID: "accounts.sessions.account-active", Collection: "user_sessions", Keys: bson.D{{Key: "accountId", Value: 1}, {Key: "revokedAt", Value: 1}}},
			{ID: "accounts.sessions.expires-ttl", Collection: "user_sessions", Keys: bson.D{{Key: "expiresAtDate", Value: 1}}},
			{ID: "accounts.quiz-bank.question-id", Collection: "entrance-quiz-bank", Keys: bson.D{{Key: "questionId", Value: 0}}, Unique: true},
			{ID: "accounts.quiz-bank.active-order", Collection: "entrance-quiz-bank", Keys: bson.D{{Key: "active", Value: 1}, {Key: "order", Value: 1}}},
			{ID: "accounts.quiz-passes.token-hash", Collection: "entrance-quiz-passes", Keys: bson.D{{Key: "tokenHash", Value: 0}}, Unique: true},
			{ID: "accounts.quiz-passes.expires-ttl", Collection: "entrance-quiz-passes", Keys: bson.D{{Key: "expiresAtDate", Value: 1}}},
		})
	}}
}
