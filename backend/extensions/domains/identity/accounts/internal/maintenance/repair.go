package maintenance

import (
	"context"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"math"
)

func Repair(conn dbconn.Connection) (port.Repair, error) {
	return dbconn.NewSequenceBuilder(conn).SequenceRepair(dbconn.SequencePlan{
		ID: "accounts.uid", Version: 1, Namespace: "user", Maximum: math.MaxInt64, SeedEmpty: false,
		Sources: []dbconn.SequenceSource{{Collection: "user-auths", Value: "uid", Group: ""}},
		Counter: func(_ context.Context, group int64) string { return "user" },
	})
}
