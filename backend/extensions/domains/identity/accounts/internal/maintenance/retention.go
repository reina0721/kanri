package maintenance

import (
	"context"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"time"
)

func Retention(conn dbconn.Connection) port.Retention {
	reader := dbconn.NewReader(conn)
	return port.Retention{ID: "accounts", Version: 1, Count: func(ctx context.Context, asOf time.Time) ([]port.Tally, error) {
		return reader.CountMongoView(ctx, "retention-accounts-auth", bson.M{"records": true, "tokenPresent": "$tokenPresent", "passwordDigestPresent": "$passwordDigestPresent", "bootstrapHintPresent": "$bootstrapHintPresent", "passwordHintPresent": "$passwordHintPresent", "factorConfigured": "$factorConfigured"})
	}}
}
