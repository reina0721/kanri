package dbconn

import (
	"errors"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn/internal/diagnostics"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn/internal/sequence"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// Native inspectors and sequence builders are constructed by the store that owns
// the definitions. Both resolve the same publication on each execution.
type handle struct{ conn Connection }

func (h handle) Database() *mongo.Database { return Database(h.conn) }

func NewReader(conn Connection) diagnostics.Reader { return diagnostics.Reader{Handle: handle{conn}} }
func NewSequenceBuilder(conn Connection) sequence.SequenceBuilder {
	if conn == nil {
		return sequence.SequenceBuilder{}
	}
	return sequence.SequenceBuilder{Handle: handle{conn}}
}

func SequenceRace(err error) bool { return errors.Is(err, sequence.ErrRace) }

// Physical definitions used only by the owning private maintenance actions.
type IndexPlan = diagnostics.Plan
type SequencePlan = sequence.SequencePlan
type SequenceSource = sequence.Source
