package store

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/interactions/api"
)

type stubNodeLookup struct {
	nodes map[string]NodeMeta
}

func (s stubNodeLookup) LookupSpace(_ context.Context, _ string) (bool, error) { return true, nil }
func (s stubNodeLookup) LookupNode(_ context.Context, spaceID, nodeID string) (NodeMeta, error) {
	if m, ok := s.nodes[spaceID+":"+nodeID]; ok {
		return m, nil
	}
	return NodeMeta{}, nil
}

type stubACL struct {
	caps map[string][]string
}

func (s stubACL) Evaluate(_ context.Context, in EvaluateInput) (Decision, error) {
	return Decision{Capabilities: s.caps[in.AccountID]}, nil
}

func TestInteractionsReactionsSuggestionsAndPolls(t *testing.T) {
	ms := memstore.New("data")
	router := memstore.NewRouter(ms, nil)
	st := New(Deps{
		Handle: router.For(OwnerID),
		NodeLookup: stubNodeLookup{
			nodes: map[string]NodeMeta{
				"spc_1:nod_1": {Exists: true, SpaceID: "spc_1", NodeID: "nod_1", Kind: "file"},
			},
		},
		ACL: stubACL{
			caps: map[string][]string{
				"acc_editor": {capPreview, capEdit},
				"acc_reader": {capPreview},
			},
		},
	})
	ctx := context.Background()
	editor := api.Actor{AccountID: "acc_editor"}
	reader := api.Actor{AccountID: "acc_reader"}
	stranger := api.Actor{AccountID: "acc_stranger"}

	// Negative control: unauthorized user gets ErrNotFound.
	if _, err := st.ToggleReaction(ctx, "spc_1", "nod_1", "👍", stranger); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for stranger, got %v", err)
	}

	// Reactions toggle on and off.
	groups, err := st.ToggleReaction(ctx, "spc_1", "nod_1", "👍", reader)
	if err != nil || len(groups) != 1 || groups[0].Count != 1 || !groups[0].MeReacted {
		t.Fatalf("ToggleReaction on failed: %+v err=%v", groups, err)
	}
	groups, err = st.ToggleReaction(ctx, "spc_1", "nod_1", "👍", reader)
	if err != nil || len(groups) != 0 {
		t.Fatalf("ToggleReaction off failed: %+v err=%v", groups, err)
	}

	// Track Changes suggestions: reader can propose, cannot accept; editor can accept.
	sug, err := st.CreateSuggestion(ctx, "spc_1", "nod_1", "old text", "new text", `{"exact":"old text"}`, reader)
	if err != nil || sug.Status != "open" {
		t.Fatalf("CreateSuggestion failed: %+v err=%v", sug, err)
	}
	if _, err := st.DecideSuggestion(ctx, "spc_1", "nod_1", sug.SuggestionID, "accepted", reader); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden when reader tries to accept suggestion, got %v", err)
	}
	accepted, err := st.DecideSuggestion(ctx, "spc_1", "nod_1", sug.SuggestionID, "accepted", editor)
	if err != nil || accepted.Status != "accepted" || accepted.ReviewedBy != "acc_editor" {
		t.Fatalf("DecideSuggestion accept failed: %+v err=%v", accepted, err)
	}

	// Poll voting & vote change.
	poll, err := st.VotePoll(ctx, "spc_1", "nod_1", "poll-1", "optA", reader)
	if err != nil || poll.TotalVotes != 1 || poll.Counts["optA"] != 1 || poll.MyOption != "optA" {
		t.Fatalf("VotePoll initial failed: %+v err=%v", poll, err)
	}
	poll, err = st.VotePoll(ctx, "spc_1", "nod_1", "poll-1", "optB", reader)
	if err != nil || poll.TotalVotes != 1 || poll.Counts["optB"] != 1 || poll.MyOption != "optB" {
		t.Fatalf("VotePoll change failed: %+v err=%v", poll, err)
	}
}
