package store

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/searchindex"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/search/engine/internal/config"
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

type batchStubMetadata struct {
	stubMetadata
	batchCalls  atomic.Int32
	singleCalls atomic.Int32
}

func (m *batchStubMetadata) GetNodeDetail(ctx context.Context, spaceID, nodeID string) (NodeDetail, error) {
	m.singleCalls.Add(1)
	return m.stubMetadata.GetNodeDetail(ctx, spaceID, nodeID)
}

func (m *batchStubMetadata) BatchNodeDetails(_ context.Context, spaceID string, nodeIDs []string) (map[string]NodeDetail, error) {
	m.batchCalls.Add(1)
	out := make(map[string]NodeDetail, len(nodeIDs))
	for _, id := range nodeIDs {
		if n, ok := m.nodes[spaceID+":"+id]; ok {
			out[id] = n
		}
	}
	return out, nil
}

type paginatedStubClient struct {
	hits []searchindex.Hit
}

func (c *paginatedStubClient) Index(context.Context, searchindex.Document) error        { return nil }
func (c *paginatedStubClient) IndexBatch(context.Context, []searchindex.Document) error { return nil }
func (c *paginatedStubClient) Delete(context.Context, string) error                     { return nil }
func (c *paginatedStubClient) DeleteBySpace(context.Context, string) error              { return nil }
func (c *paginatedStubClient) Stats(context.Context) (searchindex.Stats, error) {
	return searchindex.Stats{Driver: "stub", DocCount: int64(len(c.hits)), Ready: true}, nil
}
func (c *paginatedStubClient) Search(_ context.Context, q searchindex.Query) (searchindex.SearchResult, error) {
	if q.Offset >= len(c.hits) {
		return searchindex.SearchResult{Total: int64(len(c.hits))}, nil
	}
	end := q.Offset + q.Limit
	if end > len(c.hits) {
		end = len(c.hits)
	}
	return searchindex.SearchResult{Hits: c.hits[q.Offset:end], Total: int64(len(c.hits))}, nil
}

func TestSearchUsesBatchLookupAndExpandsACLWindows(t *testing.T) {
	// 120 hits: first 105 denied, last 15 allowed -> requires expanding beyond 1st 100-item window.
	hits := make([]searchindex.Hit, 0, 120)
	nodes := make(map[string]NodeDetail, 120)
	caps := make(map[string][]string, 15)
	for i := 0; i < 120; i++ {
		id := "n-" + string(rune('a'+i/26)) + string(rune('a'+i%26))
		hits = append(hits, searchindex.Hit{ID: "sp1:" + id, SpaceID: "sp1", NodeID: id, Score: float64(200 - i), Snippet: "match"})
		nodes["sp1:"+id] = NodeDetail{Exists: true, SpaceID: "sp1", NodeID: id, Kind: "file"}
		if i >= 105 {
			caps["u1:sp1:"+id] = []string{"browse", "preview"}
		}
	}
	meta := &batchStubMetadata{stubMetadata: stubMetadata{nodes: nodes}}
	svc := New(Deps{
		Client:   &paginatedStubClient{hits: hits},
		Metadata: meta,
		ACL:      &stubACL{caps: caps},
	})
	res, err := svc.Search(t.Context(), "match", []string{"sp1"}, "", "u1", false, 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) != 10 {
		t.Fatalf("expected 10 hits after ACL window expansion, got %d", len(res.Hits))
	}
	if meta.singleCalls.Load() != 0 {
		t.Fatalf("expected 0 sequential GetNodeDetail calls, got %d", meta.singleCalls.Load())
	}
	if meta.batchCalls.Load() != 2 {
		t.Fatalf("expected 2 batched BatchNodeDetails calls across 2 windows, got %d", meta.batchCalls.Load())
	}
}

func TestTruncateUTF8BytesNeverSplitsRune(t *testing.T) {
	// 3-byte Chinese rune repeated; cutting at byte 10 splits inside a 3-byte rune.
	s := strings.Repeat("中", 10) // 30 bytes
	got := truncateUTF8Bytes(s, 10)
	if !utf8.ValidString(got) || len(got) != 9 || got != "中中中" {
		t.Fatalf("truncateUTF8Bytes = %q (len=%d valid=%v); want 9-byte valid UTF-8", got, len(got), utf8.ValidString(got))
	}
	// Verify buildDocument populates Path and SizeBytes cleanly.
	svc := New(Deps{})
	doc := svc.buildDocument(t.Context(), cfgpkg.Defaults(), NodeDetail{
		SpaceID: "sp1", NodeID: "f1", Kind: "folder", Name: "架构", SizeBytes: 123,
	}, "/知识库/架构", "alice", NodeStructuredMeta{
		OwnerAccountID:  "acct-1",
		LifecycleStatus: "published",
		Properties:      []string{"department=eng"},
	})
	if doc.Path != "/知识库/架构" || doc.UpdatedBy != "alice" || doc.SizeBytes != 123 || doc.OwnerAccountID != "acct-1" || doc.LifecycleStatus != "published" || len(doc.Properties) != 1 || doc.Properties[0] != "department=eng" {
		t.Fatalf("buildDocument = %+v", doc)
	}
}
