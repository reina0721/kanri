package sequence

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"testing"
)

type dormant struct{}

func (dormant) Database() *mongo.Database { return nil }
func TestRepairValidatesSourcesAndRequiresAPublishedConnection(t *testing.T) {
	b := SequenceBuilder{Handle: dormant{}}
	p := SequencePlan{ID: "events.id", Namespace: "events", Version: 1, Maximum: 100, Sources: []Source{{Collection: "events", Value: "id"}}, Counter: func(context.Context, int64) string { return "events" }}
	r, err := b.SequenceRepair(p)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := maintenance.Checkpoint{Owner: p.ID, Version: 1}
	if !r.Accepts(checkpoint) {
		t.Fatal("initial checkpoint was rejected")
	}
	_, done, err := r.Step(t.Context(), checkpoint, maintenance.Batch{Limit: 1})
	if done || !errors.Is(err, errRun) {
		t.Fatal("unpublished store reported a completed page", err)
	}
	p.Sources = append(p.Sources, p.Sources[0])
	if _, err = b.SequenceRepair(p); !errors.Is(err, maintenance.ErrRepairDefinition) {
		t.Fatal("duplicate physical source accepted", err)
	}
}
