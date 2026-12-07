package maintenance

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRepairCheckpointOwnerBoundsAndForwardProgress(t *testing.T) {
	start := Checkpoint{Owner: "example.rows", Version: 2, Token: []byte{1}}
	calls := 0
	r := Repair{ID: start.Owner, Version: start.Version, Definition: strings.Repeat("a", 64), checkPosition: func(p Checkpoint) bool { return p.Phase <= 1 }}
	r.page = func(_ context.Context, p Checkpoint, batch Batch) (Checkpoint, bool, error) {
		calls++
		p.Token[0]++
		return p, false, nil
	}
	for _, bad := range []Checkpoint{
		{Owner: "another.owner", Version: start.Version}, {Owner: start.Owner, Version: 1},
		{Owner: start.Owner, Version: 2, Phase: 2}, {Owner: start.Owner, Version: 2, Token: make([]byte, MaxRepairToken+1)},
		{Owner: start.Owner, Version: 2, Pending: 1}, {Owner: start.Owner, Version: 2, Cursor: -1},
	} {
		if _, _, err := r.Step(t.Context(), bad, Batch{Limit: 1}); !errors.Is(err, ErrRepairDefinition) {
			t.Fatalf("invalid checkpoint accepted: %v", err)
		}
	}
	for _, limit := range []int{0, -1, MaxRepairBatch + 1} {
		if _, _, err := r.Step(t.Context(), start, Batch{Limit: limit}); !errors.Is(err, ErrRepairDefinition) {
			t.Fatalf("invalid limit %d accepted", limit)
		}
	}
	if calls != 0 {
		t.Fatalf("%d rejected positions reached the owner", calls)
	}
	got, done, err := r.Step(t.Context(), start, Batch{Limit: 1})
	if err != nil || done || !bytes.Equal(got.Token, []byte{2}) || !bytes.Equal(start.Token, []byte{1}) {
		t.Fatalf("isolated token %v %+v %v", got, start, err)
	}
	r.page = func(_ context.Context, p Checkpoint, _ Batch) (Checkpoint, bool, error) { return p, false, nil }
	if _, _, err := r.Step(t.Context(), start, Batch{Limit: 1}); !errors.Is(err, ErrRepairDefinition) {
		t.Fatal("a stationary nonterminal result was accepted")
	}
	r.page = func(_ context.Context, p Checkpoint, _ Batch) (Checkpoint, bool, error) {
		p.Owner = "other.owner"
		return p, true, nil
	}
	if _, _, err := r.Step(t.Context(), start, Batch{Limit: 1}); !errors.Is(err, ErrRepairDefinition) {
		t.Fatal("changed owner was accepted")
	}
	r.page = func(_ context.Context, p Checkpoint, _ Batch) (Checkpoint, bool, error) {
		p.Checked++
		p.Pending++
		p.Changed++
		return p, true, nil
	}
	if _, _, err := r.Step(t.Context(), start, Batch{Limit: 1}); !errors.Is(err, ErrRepairDefinition) {
		t.Fatal("read-only step reported a write")
	}
}
