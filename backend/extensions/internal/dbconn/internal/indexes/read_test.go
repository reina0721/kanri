package indexes

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/internal/dbconn/testdata/fixture"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestOptionalReadIndexesPreserveConflictingNamesAndLegacyArrays(t *testing.T) {
	db := fixture.Database(t)
	ctx := t.Context()
	for _, tc := range []struct {
		name string
		code int32
	}{
		{"conflicting_name", 86}, {"parallel_arrays", 171},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := db.Collection(tc.name)
			if tc.name == "parallel_arrays" {
				if _, err := c.InsertOne(ctx, bson.M{"owner": bson.A{1, 2}, "date": bson.A{3, 4}}); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, err := c.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "legacy", Value: 1}}, Options: options.Index().SetName("owner_1_date_1")}); err != nil {
					t.Fatal(err)
				}
			}
			before := definitions(t, ctx, c)
			strict := EnsureIndexes(ctx, c, false, []string{"owner", "date"})
			var code mongo.CommandError
			if !errors.As(strict, &code) || code.Code != tc.code {
				t.Fatalf("strict setup returned %v", strict)
			}
			if err := EnsureReadIndex(ctx, c, "owner", "date"); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, definitions(t, ctx, c)) {
				t.Fatal("legacy definitions changed")
			}
			canceled, stop := context.WithCancel(ctx)
			stop()
			if err := EnsureReadIndex(canceled, c, "owner", "date"); !errors.Is(err, context.Canceled) {
				t.Fatal("cancellation was suppressed")
			}
		})
	}
}
