package store

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/searchindex"
)

type stubClient struct {
	hits []searchindex.Hit
}

func (c *stubClient) Index(context.Context, searchindex.Document) error        { return nil }
func (c *stubClient) IndexBatch(context.Context, []searchindex.Document) error { return nil }
func (c *stubClient) Delete(context.Context, string) error                     { return nil }
func (c *stubClient) DeleteBySpace(context.Context, string) error              { return nil }
func (c *stubClient) Stats(context.Context) (searchindex.Stats, error) {
	return searchindex.Stats{Driver: "stub", DocCount: int64(len(c.hits)), Ready: true}, nil
}
func (c *stubClient) Search(context.Context, searchindex.Query) (searchindex.SearchResult, error) {
	return searchindex.SearchResult{Hits: c.hits, Total: int64(len(c.hits))}, nil
}

type stubMetadata struct {
	nodes map[string]NodeDetail
}

func (m *stubMetadata) GetNodeDetail(_ context.Context, spaceID, nodeID string) (NodeDetail, error) {
	if n, ok := m.nodes[spaceID+":"+nodeID]; ok {
		return n, nil
	}
	return NodeDetail{Exists: false}, nil
}
func (m *stubMetadata) ListSpaceFileNodes(context.Context, string, string, int) ([]NodeDetail, string, error) {
	return nil, "", nil
}
func (m *stubMetadata) ListActiveSpaceIDs(context.Context) ([]string, error) { return nil, nil }

type stubACL struct {
	caps map[string][]string
}

func (a *stubACL) EvaluateBatch(_ context.Context, spaceID, accountID string, _ bool, targets []ACLNodeTarget) (map[string]ACLDecision, error) {
	out := make(map[string]ACLDecision, len(targets))
	for _, t := range targets {
		if c, ok := a.caps[accountID+":"+spaceID+":"+t.NodeID]; ok {
			out[t.NodeID] = ACLDecision{Capabilities: c}
		}
	}
	return out, nil
}

func TestSearchEnforcesLiveACLAndStripsSnippetWithoutPreview(t *testing.T) {
	svc := New(Deps{
		Client: &stubClient{
			hits: []searchindex.Hit{
				{ID: "sp1:n_full", SpaceID: "sp1", NodeID: "n_full", Score: 10, Snippet: "secret architecture snippet"},
				{ID: "sp1:n_browse", SpaceID: "sp1", NodeID: "n_browse", Score: 8, Snippet: "browse-only hidden content"},
				{ID: "sp1:n_denied", SpaceID: "sp1", NodeID: "n_denied", Score: 9, Snippet: "top secret"},
			},
		},
		Metadata: &stubMetadata{
			nodes: map[string]NodeDetail{
				"sp1:n_full":   {Exists: true, SpaceID: "sp1", NodeID: "n_full", Kind: "file"},
				"sp1:n_browse": {Exists: true, SpaceID: "sp1", NodeID: "n_browse", Kind: "file"},
				"sp1:n_denied": {Exists: true, SpaceID: "sp1", NodeID: "n_denied", Kind: "file"},
			},
		},
		ACL: &stubACL{
			caps: map[string][]string{
				"u1:sp1:n_full":   {"browse", "preview"},
				"u1:sp1:n_browse": {"browse"},
			},
		},
	})

	res, err := svc.Search(context.Background(), "secret", []string{"sp1"}, "", "u1", false, 1, 20)
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(res.Hits) != 2 {
		t.Fatalf("expected 2 authorized hits (denied node excluded), got %+v", res.Hits)
	}
	if res.Hits[0].NodeID != "n_full" || res.Hits[0].Snippet == "" {
		t.Fatalf("expected n_full with snippet, got %+v", res.Hits[0])
	}
	if res.Hits[1].NodeID != "n_browse" || res.Hits[1].Snippet != "" {
		t.Fatalf("expected n_browse with stripped snippet (no preview cap), got %+v", res.Hits[1])
	}

	// Negative control: user with zero grants receives zero hits.
	res2, err := svc.Search(context.Background(), "secret", []string{"sp1"}, "", "u_outsider", false, 1, 20)
	if err != nil {
		t.Fatalf("Search outsider failed: %v", err)
	}
	if len(res2.Hits) != 0 {
		t.Fatalf("expected 0 hits for unauthorized user, got %+v", res2.Hits)
	}
}
