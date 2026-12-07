package invitations

import (
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"testing"
)

type receiver struct{ item dbconn.Preparation }

func (s *receiver) AddSetup(item dbconn.Preparation) error { s.item = item; return nil }

func TestInvitationContributesOnlyItsUniqueKeyInLegacyGroup(t *testing.T) {
	var out receiver
	if err := RegisterSetups(SetupInputs{Setups: &out}); err != nil {
		t.Fatal(err)
	}
	if out.item.ID != "invitations" || out.item.Order != 20 || out.item.Suborder != 2 {
		t.Fatal(out.item)
	}
	ctx, db := mongotest.MongoDatabase(t, 0)
	if err := out.item.Ensure(ctx, dbconn.New(func() *mongo.Database { return db })); err != nil {
		t.Fatal(err)
	}
	coll := db.Collection("user-invitation-codes")
	rows, err := coll.Indexes().ListSpecifications(ctx)
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		seen[row.Name] = true
		switch row.Name {
		case "_id_":
		case "invitationCode_1":
			if row.Unique == nil || !*row.Unique {
				t.Fatal(row)
			}
		case "invitations_creator_generated":
			if row.Unique != nil && *row.Unique {
				t.Fatal(row)
			}
		default:
			t.Fatal(row)
		}
	}
	for _, want := range []string{"_id_", "invitationCode_1", "invitations_creator_generated"} {
		if !seen[want] {
			t.Fatalf("missing index %s", want)
		}
	}
}

var _ func(HTTPInputs) error = BindSources
