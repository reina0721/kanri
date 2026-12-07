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
	return port.Inspection{ID: "system-update", Version: 1, Inspect: func(ctx context.Context) ([]port.Finding, error) {
		return reader.InspectMongo(ctx, []dbconn.IndexPlan{
			{ID: "system-update.config-key", Collection: "system-update-config", Keys: bson.D{{Key: "configKey", Value: 0}}, Unique: true},
			{ID: "system-update.operation-id", Collection: "system-update-operations", Keys: bson.D{{Key: "operationId", Value: 0}}, Unique: true},
			{ID: "system-update.operations-timeline", Collection: "system-update-operations", Keys: bson.D{{Key: "createdAt", Value: -1}, {Key: "operationId", Value: -1}}},
		})
	}}
}
