package readplan

import (
	"go.mongodb.org/mongo-driver/v2/bson"
	"slices"
	"testing"
)

func TestIndexInventoryTraversesWinningBranchesOnly(t *testing.T) {
	plan := bson.M{"queryPlan": bson.M{"inputStages": bson.A{bson.M{"outerStage": bson.M{"indexName": "author"}}, bson.M{"inputStage": bson.M{"indexName": "created"}}}}, "rejectedPlans": bson.A{bson.M{"indexName": "other"}}}
	raw, err := bson.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	collectIndexes(raw, &names)
	if !slices.Equal(names, []string{"author", "created"}) {
		t.Fatalf("winning indexes %v", names)
	}
}
