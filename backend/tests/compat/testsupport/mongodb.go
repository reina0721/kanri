package testsupport

import (
	"context"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// VideoDatabase gives each video compatibility test its own replica-set database.
func VideoDatabase(t *testing.T) (context.Context, *mongo.Database) {
	t.Helper()
	return mongotest.MongoDatabase(t, 45*time.Second)
}
