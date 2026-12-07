package mongodriver

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/conformance"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

func TestMongoFilterAndUpdateTranslation(t *testing.T) {
	f := datastore.And(
		datastore.Eq("spaceId", "sp1"),
		datastore.ContainsFold("name", "a+b"),
		datastore.ArrayContains("tags", "arch"),
	)
	mf, err := translateMongoFilter(f)
	if err != nil {
		t.Fatalf("translateMongoFilter: %v", err)
	}
	if len(mf) == 0 {
		t.Fatalf("expected non-empty bson filter")
	}
	mu, err := translateMongoUpdate(datastore.NewUpdate().Set("a", 1).Inc("c", int64(2)).Unset("old"))
	if err != nil {
		t.Fatalf("translateMongoUpdate: %v", err)
	}
	if len(mu) != 3 {
		t.Fatalf("expected 3 update sections ($set,$unset,$inc), got %d", len(mu))
	}
}

func TestMongoConformanceSuite(t *testing.T) {
	uri := strings.TrimSpace(os.Getenv("KANRI_TEST_MONGO_URI"))
	if uri == "" {
		t.Skip("set KANRI_TEST_MONGO_URI to run live MongoDB conformance tests")
	}
	ctx := context.Background()
	dbName := fmt.Sprintf("kanri_test_%d", time.Now().UnixNano())
	st, err := Open(ctx, "mongo-test", storage.StoreSpec{
		Kind:   storage.KindDatastore,
		Driver: DriverName,
		Config: map[string]any{"uri": uri, "database": dbName},
	})
	if err != nil {
		t.Fatalf("Open mongo: %v", err)
	}
	t.Cleanup(func() {
		_ = st.db.Drop(context.Background())
		_ = st.Close(context.Background())
	})
	conformance.RunSuite(t, st)
}
