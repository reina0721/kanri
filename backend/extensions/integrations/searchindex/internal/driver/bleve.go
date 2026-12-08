package driver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/blevesearch/bleve/v2"
	"github.com/blevesearch/bleve/v2/analysis/analyzer/keyword"
	"github.com/blevesearch/bleve/v2/analysis/lang/cjk"
	"github.com/blevesearch/bleve/v2/search/query"
	"github.com/reina0721/kanri/backend/contracts/infra/searchindex"
)

type bleveDoc struct {
	SpaceID   string   `json:"spaceId"`
	NodeID    string   `json:"nodeId"`
	Kind      string   `json:"kind"`
	Name      string   `json:"name"`
	Path      string   `json:"path"`
	Tags      []string `json:"tags"`
	MIMEType  string   `json:"mimeType"`
	Content   string   `json:"content"`
	UpdatedAt int64    `json:"updatedAt"`
}

type bleveBackend struct {
	idx bleve.Index
}

func openBleve(dataDir, indexName string) (*bleveBackend, error) {
	mapping := bleve.NewIndexMapping()
	docMapping := bleve.NewDocumentMapping()

	kwField := bleve.NewTextFieldMapping()
	kwField.Analyzer = keyword.Name
	docMapping.AddFieldMappingsAt("spaceId", kwField)
	docMapping.AddFieldMappingsAt("nodeId", kwField)
	docMapping.AddFieldMappingsAt("kind", kwField)
	docMapping.AddFieldMappingsAt("mimeType", kwField)

	cjkField := bleve.NewTextFieldMapping()
	cjkField.Analyzer = cjk.AnalyzerName
	cjkField.Store = true
	docMapping.AddFieldMappingsAt("name", cjkField)
	docMapping.AddFieldMappingsAt("path", cjkField)
	docMapping.AddFieldMappingsAt("tags", cjkField)
	docMapping.AddFieldMappingsAt("content", cjkField)

	mapping.DefaultMapping = docMapping
	mapping.DefaultAnalyzer = cjk.AnalyzerName

	var idx bleve.Index
	var err error
	dir := strings.TrimSpace(dataDir)
	if dir == "" || dir == ":memory:" {
		idx, err = bleve.NewMemOnly(mapping)
	} else {
		if indexName == "" {
			indexName = "kanri_nodes"
		}
		target := filepath.Join(dir, indexName+".bleve")
		if mkErr := os.MkdirAll(dir, 0o750); mkErr != nil {
			return nil, mkErr
		}
		if _, statErr := os.Stat(target); statErr == nil {
			idx, err = bleve.Open(target)
		} else {
			idx, err = bleve.New(target, mapping)
		}
	}
	if err != nil {
		return nil, err
	}
	return &bleveBackend{idx: idx}, nil
}

func (b *bleveBackend) Close() error {
	if b == nil || b.idx == nil {
		return nil
	}
	return b.idx.Close()
}

func (b *bleveBackend) Index(_ context.Context, doc searchindex.Document) error {
	if strings.TrimSpace(doc.ID) == "" {
		return errors.New("search document id required")
	}
	return b.idx.Index(doc.ID, toBleveDoc(doc))
}

func (b *bleveBackend) IndexBatch(_ context.Context, docs []searchindex.Document) error {
	if len(docs) == 0 {
		return nil
	}
	batch := b.idx.NewBatch()
	for _, doc := range docs {
		if strings.TrimSpace(doc.ID) == "" {
			continue
		}
		if err := batch.Index(doc.ID, toBleveDoc(doc)); err != nil {
			return err
		}
	}
	return b.idx.Batch(batch)
}

func (b *bleveBackend) Delete(_ context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	return b.idx.Delete(id)
}

func (b *bleveBackend) DeleteBySpace(_ context.Context, spaceID string) error {
	if strings.TrimSpace(spaceID) == "" {
		return nil
	}
	q := bleve.NewTermQuery(spaceID)
	q.SetField("spaceId")
	req := bleve.NewSearchRequestOptions(q, 5000, 0, false)
	res, err := b.idx.Search(req)
	if err != nil {
		return err
	}
	if len(res.Hits) == 0 {
		return nil
	}
	batch := b.idx.NewBatch()
	for _, h := range res.Hits {
		batch.Delete(h.ID)
	}
	return b.idx.Batch(batch)
}

func (b *bleveBackend) Search(ctx context.Context, q searchindex.Query) (searchindex.SearchResult, error) {
	text := strings.TrimSpace(q.Text)
	if text == "" {
		return searchindex.SearchResult{}, nil
	}
	must := make([]query.Query, 0, 3)

	nameQ := bleve.NewMatchQuery(text)
	nameQ.SetField("name")
	nameQ.SetBoost(3.0)

	contentQ := bleve.NewMatchQuery(text)
	contentQ.SetField("content")
	contentQ.SetBoost(1.5)

	tagsQ := bleve.NewMatchQuery(text)
	tagsQ.SetField("tags")
	tagsQ.SetBoost(2.0)

	pathQ := bleve.NewMatchQuery(text)
	pathQ.SetField("path")
	pathQ.SetBoost(1.0)

	textDisj := bleve.NewDisjunctionQuery(nameQ, contentQ, tagsQ, pathQ)
	must = append(must, textDisj)

	if len(q.SpaceIDs) > 0 {
		spaceQs := make([]query.Query, 0, len(q.SpaceIDs))
		for _, sid := range q.SpaceIDs {
			tq := bleve.NewTermQuery(sid)
			tq.SetField("spaceId")
			spaceQs = append(spaceQs, tq)
		}
		must = append(must, bleve.NewDisjunctionQuery(spaceQs...))
	}
	if kind := strings.TrimSpace(q.Kind); kind != "" {
		kq := bleve.NewTermQuery(kind)
		kq.SetField("kind")
		must = append(must, kq)
	}

	conj := bleve.NewConjunctionQuery(must...)
	limit := q.Limit
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	req := bleve.NewSearchRequestOptions(conj, limit, offset, false)
	req.Fields = []string{"spaceId", "nodeId", "name", "content"}
	req.Highlight = bleve.NewHighlightWithStyle("html")
	req.Highlight.AddField("content")
	req.Highlight.AddField("name")

	res, err := b.idx.SearchInContext(ctx, req)
	if err != nil {
		return searchindex.SearchResult{}, err
	}
	hits := make([]searchindex.Hit, 0, len(res.Hits))
	for _, h := range res.Hits {
		sid, _ := h.Fields["spaceId"].(string)
		nid, _ := h.Fields["nodeId"].(string)
		snippet := ""
		if frags := h.Fragments["content"]; len(frags) > 0 {
			snippet = strings.Join(frags, " ... ")
		} else if frags := h.Fragments["name"]; len(frags) > 0 {
			snippet = strings.Join(frags, " ... ")
		} else if rawContent, _ := h.Fields["content"].(string); rawContent != "" {
			snippet = truncateSnippet(rawContent, 200)
		}
		hits = append(hits, searchindex.Hit{
			ID:      h.ID,
			SpaceID: sid,
			NodeID:  nid,
			Score:   h.Score,
			Snippet: snippet,
		})
	}
	return searchindex.SearchResult{
		Hits:  hits,
		Total: int64(res.Total),
	}, nil
}

func (b *bleveBackend) Stats(_ context.Context) (searchindex.Stats, error) {
	cnt, err := b.idx.DocCount()
	if err != nil {
		return searchindex.Stats{Driver: "embedded", Ready: false}, err
	}
	return searchindex.Stats{
		Driver:   "embedded",
		DocCount: int64(cnt),
		Ready:    true,
	}, nil
}

func toBleveDoc(doc searchindex.Document) bleveDoc {
	return bleveDoc{
		SpaceID:   doc.SpaceID,
		NodeID:    doc.NodeID,
		Kind:      doc.Kind,
		Name:      doc.Name,
		Path:      doc.Path,
		Tags:      doc.Tags,
		MIMEType:  doc.MIMEType,
		Content:   doc.Content,
		UpdatedAt: doc.UpdatedAt,
	}
}

func truncateSnippet(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "..."
}
