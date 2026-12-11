package driver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/opensearch-project/opensearch-go/v4"
	"github.com/opensearch-project/opensearch-go/v4/opensearchapi"
	"github.com/reina0721/kanri/backend/contracts/infra/searchindex"
)

type opensearchBackend struct {
	client      *opensearchapi.Client
	httpClient  *http.Client
	endpoint    string
	username    string
	password    string
	apiKey      string
	indexName   string
	mappingOnce sync.Once
}

func newOpenSearchBackend(cfg searchindex.RuntimeSettings, rt http.RoundTripper) (*opensearchBackend, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, errors.New("opensearch endpoint is required")
	}
	idxName := strings.TrimSpace(cfg.IndexName)
	if idxName == "" {
		idxName = "kanri_nodes"
	}
	osCfg := opensearchapi.Config{
		Client: opensearch.Config{
			Addresses: []string{cfg.Endpoint},
			Username:  cfg.Username,
			Password:  cfg.Password,
			Transport: rt,
		},
	}
	if cfg.APIKey != "" && cfg.Username == "" {
		osCfg.Client.Header = http.Header{
			"Authorization": []string{"ApiKey " + cfg.APIKey},
		}
	}
	client, err := opensearchapi.NewClient(osCfg)
	if err != nil {
		return nil, err
	}
	return &opensearchBackend{
		client:     client,
		httpClient: &http.Client{Transport: rt, Timeout: 10 * time.Second},
		endpoint:   strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/"),
		username:   cfg.Username,
		password:   cfg.Password,
		apiKey:     cfg.APIKey,
		indexName:  idxName,
	}, nil
}

func (o *opensearchBackend) Close() error { return nil }

func (o *opensearchBackend) ensureIndex(ctx context.Context) {
	o.mappingOnce.Do(func() {
		body, _ := json.Marshal(map[string]any{
			"mappings": map[string]any{
				"properties": map[string]any{
					"spaceId":   map[string]any{"type": "keyword"},
					"nodeId":    map[string]any{"type": "keyword"},
					"kind":      map[string]any{"type": "keyword"},
					"mimeType":        map[string]any{"type": "keyword"},
					"updatedBy":       map[string]any{"type": "keyword"},
					"ownerAccountId":  map[string]any{"type": "keyword"},
					"lifecycleStatus": map[string]any{"type": "keyword"},
					"properties":      map[string]any{"type": "keyword"},
					"tags":            map[string]any{"type": "text", "fields": map[string]any{"keyword": map[string]any{"type": "keyword"}}},
					"name":            map[string]any{"type": "text"},
					"path":            map[string]any{"type": "text"},
					"content":         map[string]any{"type": "text"},
					"sizeBytes":       map[string]any{"type": "long"},
					"updatedAt":       map[string]any{"type": "long"},
					"nextReviewAt":    map[string]any{"type": "long"},
				},
			},
		})
		// Best-effort idempotent index creation; already-existing index returns 400 resource_already_exists_exception.
		_, _ = o.client.Indices.Create(ctx, opensearchapi.IndicesCreateReq{
			Index: o.indexName,
			Body:  bytes.NewReader(body),
		})
	})
}

func (o *opensearchBackend) Index(ctx context.Context, doc searchindex.Document) error {
	if strings.TrimSpace(doc.ID) == "" {
		return errors.New("search document id required")
	}
	o.ensureIndex(ctx)
	raw, err := json.Marshal(toBleveDoc(doc))
	if err != nil {
		return err
	}
	_, err = o.client.Index(ctx, opensearchapi.IndexReq{
		Index:      o.indexName,
		DocumentID: doc.ID,
		Body:       bytes.NewReader(raw),
	})
	return err
}

func (o *opensearchBackend) IndexBatch(ctx context.Context, docs []searchindex.Document) error {
	if len(docs) == 0 {
		return nil
	}
	o.ensureIndex(ctx)
	var buf bytes.Buffer
	for _, doc := range docs {
		if strings.TrimSpace(doc.ID) == "" {
			continue
		}
		meta, _ := json.Marshal(map[string]any{
			"index": map[string]any{"_index": o.indexName, "_id": doc.ID},
		})
		body, _ := json.Marshal(toBleveDoc(doc))
		buf.Write(meta)
		buf.WriteByte('\n')
		buf.Write(body)
		buf.WriteByte('\n')
	}
	if buf.Len() == 0 {
		return nil
	}
	_, err := o.client.Bulk(ctx, opensearchapi.BulkReq{
		Index: o.indexName,
		Body:  &buf,
	})
	return err
}

func (o *opensearchBackend) Delete(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	_, err := o.client.Document.Delete(ctx, opensearchapi.DocumentDeleteReq{
		Index:      o.indexName,
		DocumentID: id,
	})
	return err
}

func (o *opensearchBackend) DeleteBySpace(ctx context.Context, spaceID string) error {
	if strings.TrimSpace(spaceID) == "" {
		return nil
	}
	body, _ := json.Marshal(map[string]any{
		"query": map[string]any{
			"term": map[string]any{"spaceId": spaceID},
		},
	})
	_, err := o.client.Document.DeleteByQuery(ctx, opensearchapi.DocumentDeleteByQueryReq{
		Indices: []string{o.indexName},
		Body:    bytes.NewReader(body),
	})
	return err
}

func (o *opensearchBackend) Search(ctx context.Context, q searchindex.Query) (searchindex.SearchResult, error) {
	text := strings.TrimSpace(q.Text)
	if text == "" {
		return searchindex.SearchResult{}, nil
	}
	filters := make([]map[string]any, 0, 6)
	if len(q.SpaceIDs) > 0 {
		filters = append(filters, map[string]any{
			"terms": map[string]any{"spaceId": q.SpaceIDs},
		})
	}
	if kind := strings.TrimSpace(q.Kind); kind != "" {
		filters = append(filters, map[string]any{
			"term": map[string]any{"kind": kind},
		})
	}
	for _, tag := range q.Tags {
		if trimmed := strings.TrimSpace(tag); trimmed != "" {
			filters = append(filters, map[string]any{
				"term": map[string]any{"tags.keyword": trimmed},
			})
		}
	}
	if mp := strings.TrimSpace(q.MIMEPrefix); mp != "" {
		filters = append(filters, map[string]any{
			"prefix": map[string]any{"mimeType": mp},
		})
	}
	if ub := strings.TrimSpace(q.UpdatedBy); ub != "" {
		filters = append(filters, map[string]any{
			"term": map[string]any{"updatedBy": ub},
		})
	}
	if own := strings.TrimSpace(q.OwnerAccountID); own != "" {
		filters = append(filters, map[string]any{
			"term": map[string]any{"ownerAccountId": own},
		})
	}
	if ls := strings.TrimSpace(q.LifecycleStatus); ls != "" {
		filters = append(filters, map[string]any{
			"term": map[string]any{"lifecycleStatus": ls},
		})
	}
	if q.ReviewDueBefore > 0 {
		filters = append(filters, map[string]any{
			"range": map[string]any{"nextReviewAt": map[string]any{"gte": int64(1), "lte": q.ReviewDueBefore}},
		})
	}
	for _, prop := range q.Properties {
		if trimmed := strings.TrimSpace(prop); trimmed != "" {
			filters = append(filters, map[string]any{
				"term": map[string]any{"properties": trimmed},
			})
		}
	}
	if q.UpdatedAfter > 0 || q.UpdatedBefore > 0 {
		rng := map[string]any{}
		if q.UpdatedAfter > 0 {
			rng["gte"] = q.UpdatedAfter
		}
		if q.UpdatedBefore > 0 {
			rng["lte"] = q.UpdatedBefore
		}
		filters = append(filters, map[string]any{"range": map[string]any{"updatedAt": rng}})
	}
	if q.MinBytes > 0 || q.MaxBytes > 0 {
		rng := map[string]any{}
		if q.MinBytes > 0 {
			rng["gte"] = q.MinBytes
		}
		if q.MaxBytes > 0 {
			rng["lte"] = q.MaxBytes
		}
		filters = append(filters, map[string]any{"range": map[string]any{"sizeBytes": rng}})
	}
	limit := q.Limit
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	queryObj := map[string]any{
		"from": offset,
		"size": limit,
		"query": map[string]any{
			"bool": map[string]any{
				"must": []any{
					map[string]any{
						"multi_match": map[string]any{
							"query":  text,
							"fields": []string{"name^3", "tags^2", "content^1.5", "path"},
						},
					},
				},
				"filter": filters,
			},
		},
		"highlight": map[string]any{
			"fields": map[string]any{
				"content": map[string]any{"fragment_size": 160, "number_of_fragments": 2},
				"name":    map[string]any{},
			},
		},
	}
	raw, _ := json.Marshal(queryObj)
	resp, err := o.client.Search(ctx, &opensearchapi.SearchReq{
		Indices: []string{o.indexName},
		Body:    bytes.NewReader(raw),
	})
	if err != nil {
		return searchindex.SearchResult{}, err
	}
	hits := make([]searchindex.Hit, 0, len(resp.Hits.Hits))
	for _, h := range resp.Hits.Hits {
		var src bleveDoc
		if len(h.Source) > 0 {
			_ = json.Unmarshal(h.Source, &src)
		}
		snippet := ""
		if frags := h.Highlight["content"]; len(frags) > 0 {
			snippet = strings.Join(frags, " ... ")
		} else if frags := h.Highlight["name"]; len(frags) > 0 {
			snippet = strings.Join(frags, " ... ")
		} else if src.Content != "" {
			snippet = truncateSnippet(src.Content, 200)
		}
		hits = append(hits, searchindex.Hit{
			ID:      h.ID,
			SpaceID: src.SpaceID,
			NodeID:  src.NodeID,
			Score:   float64(h.Score),
			Snippet: snippet,
		})
	}
	return searchindex.SearchResult{
		Hits:  hits,
		Total: int64(resp.Hits.Total.Value),
	}, nil
}

func (o *opensearchBackend) probeCluster(ctx context.Context) (version string, latencyMs int64, err error) {
	start := time.Now()
	if o.httpClient == nil {
		return "", 0, errors.New("outbound safe http client unavailable")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.endpoint+"/", nil)
	if err != nil {
		return "", time.Since(start).Milliseconds(), err
	}
	if o.username != "" {
		req.SetBasicAuth(o.username, o.password)
	} else if o.apiKey != "" {
		req.Header.Set("Authorization", "ApiKey "+o.apiKey)
	}
	resp, err := o.httpClient.Do(req)
	if err != nil {
		return "", time.Since(start).Milliseconds(), err
	}
	defer func() {
		// Release OpenSearch root probe response body.
		_ = resp.Body.Close()
	}()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", time.Since(start).Milliseconds(), fmt.Errorf("opensearch authentication failed (status %d)", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", time.Since(start).Milliseconds(), fmt.Errorf("opensearch returned status %d", resp.StatusCode)
	}
	var info struct {
		Version struct {
			Distribution string `json:"distribution"`
			Number       string `json:"number"`
		} `json:"version"`
	}
	if json.NewDecoder(resp.Body).Decode(&info) == nil {
		version = info.Version.Number
		if info.Version.Distribution != "" && version != "" {
			version = info.Version.Distribution + " " + version
		}
	}
	return version, time.Since(start).Milliseconds(), nil
}

func (o *opensearchBackend) Stats(ctx context.Context) (searchindex.Stats, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	version, latencyMs, err := o.probeCluster(ctx)
	if err != nil {
		return searchindex.Stats{
			Driver:        "opensearch",
			Ready:         false,
			LatencyMs:     latencyMs,
			HealthMessage: err.Error(),
		}, err
	}
	req := &opensearchapi.IndicesCountReq{
		Indices: []string{o.indexName},
	}
	resp, idxErr := o.client.Indices.Count(ctx, req)
	if idxErr != nil {
		// A healthy freshly provisioned OpenSearch cluster may not have created the index yet.
		return searchindex.Stats{
			Driver:        "opensearch",
			DocCount:      0,
			Ready:         true,
			IndexExists:   false,
			ServerVersion: version,
			LatencyMs:     latencyMs,
			HealthMessage: "connected (index not yet created)",
		}, nil
	}
	return searchindex.Stats{
		Driver:        "opensearch",
		DocCount:      int64(resp.Count),
		Ready:         true,
		IndexExists:   true,
		ServerVersion: version,
		LatencyMs:     latencyMs,
		HealthMessage: "ok",
	}, nil
}

// Keep io import referenced if needed by response consumers.
var _ = io.Discard
