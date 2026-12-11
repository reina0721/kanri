package driver

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/searchindex"
)

func TestBleveEmbeddedIndexSearchAndDelete(t *testing.T) {
	ctx := context.Background()
	r := NewRouter(searchindex.RuntimeSettings{
		Driver:    "embedded",
		DataDir:   ":memory:",
		IndexName: "test_idx",
	}, nil, nil)
	defer func() {
		// Release in-memory Bleve index at end of test.
		_ = r.Close()
	}()

	err := r.IndexBatch(ctx, []searchindex.Document{
		{
			ID:      "sp1:n1",
			SpaceID: "sp1",
			NodeID:  "n1",
			Kind:    "file",
			Name:    "架构设计文档.md",
			Content: "Kanri 企业知识库全文检索与权限过滤方案",
			Tags:    []string{"architecture", "search"},
		},
		{
			ID:      "sp2:n2",
			SpaceID: "sp2",
			NodeID:  "n2",
			Kind:    "file",
			Name:    "secret-plan.txt",
			Content: "Confidential roadmap for quarterly release",
		},
	})
	if err != nil {
		t.Fatalf("IndexBatch failed: %v", err)
	}

	res, err := r.Search(ctx, searchindex.Query{
		Text:     "全文检索",
		SpaceIDs: []string{"sp1"},
		Limit:    10,
	})
	if err != nil {
		t.Fatalf("Search CJK failed: %v", err)
	}
	if len(res.Hits) != 1 || res.Hits[0].NodeID != "n1" {
		t.Fatalf("expected hit n1, got %+v", res.Hits)
	}

	res2, err := r.Search(ctx, searchindex.Query{
		Text:     "quarterly",
		SpaceIDs: []string{"sp1"},
		Limit:    10,
	})
	if err != nil {
		t.Fatalf("Search scoped failed: %v", err)
	}
	if len(res2.Hits) != 0 {
		t.Fatalf("expected 0 hits outside allowed space, got %+v", res2.Hits)
	}

	if err := r.DeleteBySpace(ctx, "sp1"); err != nil {
		t.Fatalf("DeleteBySpace failed: %v", err)
	}
	st, err := r.Stats(ctx)
	if err != nil || !st.Ready || st.DocCount != 1 {
		t.Fatalf("expected 1 remaining doc after DeleteBySpace, got %+v err=%v", st, err)
	}
}

func TestBleveGSESingleCJKAndMultiFacetFilters(t *testing.T) {
	ctx := context.Background()
	r := NewRouter(searchindex.RuntimeSettings{
		Driver:    "embedded",
		DataDir:   ":memory:",
		IndexName: "test_gse_facets",
		Analyzer:  "gse",
	}, nil, nil)
	defer func() {
		// Release in-memory Bleve index at end of test.
		_ = r.Close()
	}()

	err := r.IndexBatch(ctx, []searchindex.Document{
		{
			ID:        "sp1:lock-doc",
			SpaceID:   "sp1",
			NodeID:    "lock-doc",
			Kind:      "file",
			Name:      "排他锁设计.md",
			Path:      "/架构/排他锁设计.md",
			Content:   "分布式文档排他锁与协同编辑压缩机制",
			Tags:      []string{"locks", "core"},
			MIMEType:  "text/markdown",
			UpdatedBy: "alice",
			SizeBytes: 2048,
			UpdatedAt: 1_700_000_200_000,
		},
		{
			ID:        "sp1:pdf-doc",
			SpaceID:   "sp1",
			NodeID:    "pdf-doc",
			Kind:      "file",
			Name:      "排他锁规范.pdf",
			Path:      "/合规/排他锁规范.pdf",
			Content:   "排他锁合规审批规范",
			Tags:      []string{"compliance"},
			MIMEType:  "application/pdf",
			UpdatedBy: "bob",
			SizeBytes: 8192,
			UpdatedAt: 1_700_000_500_000,
		},
	})
	if err != nil {
		t.Fatalf("IndexBatch failed: %v", err)
	}

	// Single-character CJK search ("锁") matches via gse analyzer (impossible under bigram cjk).
	singleRes, err := r.Search(ctx, searchindex.Query{Text: "锁", SpaceIDs: []string{"sp1"}, Limit: 10})
	if err != nil || len(singleRes.Hits) != 2 {
		t.Fatalf("single CJK char search = %+v, err=%v; want 2 hits", singleRes.Hits, err)
	}

	// Multi-facet filter: mimePrefix + updatedBy + size range + time range.
	facetRes, err := r.Search(ctx, searchindex.Query{
		Text:          "排他锁",
		SpaceIDs:      []string{"sp1"},
		MIMEPrefix:    "application/pdf",
		UpdatedBy:     "bob",
		MinBytes:      4096,
		MaxBytes:      16384,
		UpdatedAfter:  1_700_000_400_000,
		UpdatedBefore: 1_700_000_600_000,
		Limit:         10,
	})
	if err != nil || len(facetRes.Hits) != 1 || facetRes.Hits[0].NodeID != "pdf-doc" {
		t.Fatalf("multi-facet search = %+v, err=%v; want only pdf-doc", facetRes.Hits, err)
	}
}
