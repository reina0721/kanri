package driver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/meilisearch/meilisearch-go"
	"github.com/reina0721/kanri/backend/contracts/infra/searchindex"
)

type meiliBackend struct {
	client     meilisearch.ServiceManager
	httpClient *http.Client
	endpoint   string
	apiKey     string
	indexName  string
	filterOnce sync.Once
}

type meiliDoc struct {
	ID              string   `json:"id"`
	SpaceID         string   `json:"spaceId"`
	NodeID          string   `json:"nodeId"`
	Kind            string   `json:"kind"`
	Name            string   `json:"name"`
	Path            string   `json:"path"`
	Tags            []string `json:"tags"`
	MIMEType        string   `json:"mimeType"`
	Content         string   `json:"content"`
	UpdatedBy       string   `json:"updatedBy"`
	OwnerAccountID  string   `json:"ownerAccountId,omitempty"`
	LifecycleStatus string   `json:"lifecycleStatus,omitempty"`
	NextReviewAt    int64    `json:"nextReviewAt,omitempty"`
	Properties      []string `json:"properties,omitempty"`
	SizeBytes       int64    `json:"sizeBytes"`
	UpdatedAt       int64    `json:"updatedAt"`
}

func newMeiliBackend(cfg searchindex.RuntimeSettings, hc *http.Client) (*meiliBackend, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, errors.New("meilisearch endpoint is required")
	}
	idxName := strings.TrimSpace(cfg.IndexName)
	if idxName == "" {
		idxName = "kanri_nodes"
	}
	opts := []meilisearch.Option{
		meilisearch.WithAPIKey(cfg.APIKey),
	}
	if hc != nil {
		opts = append(opts, meilisearch.WithCustomClient(hc))
	}
	client := meilisearch.New(cfg.Endpoint, opts...)
	return &meiliBackend{
		client:     client,
		httpClient: hc,
		endpoint:   strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/"),
		apiKey:     strings.TrimSpace(cfg.APIKey),
		indexName:  idxName,
	}, nil
}

func (m *meiliBackend) Close() error { return nil }

func (m *meiliBackend) ensureFilterable(ctx context.Context) {
	m.filterOnce.Do(func() {
		attrs := []interface{}{"spaceId", "kind", "tags", "mimeType", "updatedBy", "ownerAccountId", "lifecycleStatus", "nextReviewAt", "properties", "updatedAt", "sizeBytes"}
		// One-time best-effort filterable attribute setup on Meilisearch index creation/init.
		_, _ = m.client.Index(m.indexName).UpdateFilterableAttributes(ctx, &attrs)
	})
}

func (m *meiliBackend) Index(ctx context.Context, doc searchindex.Document) error {
	return m.IndexBatch(ctx, []searchindex.Document{doc})
}

func (m *meiliBackend) IndexBatch(ctx context.Context, docs []searchindex.Document) error {
	if len(docs) == 0 {
		return nil
	}
	m.ensureFilterable(ctx)
	items := make([]meiliDoc, 0, len(docs))
	for _, d := range docs {
		items = append(items, meiliDoc{
			ID:              d.ID,
			SpaceID:         d.SpaceID,
			NodeID:          d.NodeID,
			Kind:            d.Kind,
			Name:            d.Name,
			Path:            d.Path,
			Tags:            d.Tags,
			MIMEType:        d.MIMEType,
			Content:         d.Content,
			UpdatedBy:       d.UpdatedBy,
			OwnerAccountID:  d.OwnerAccountID,
			LifecycleStatus: d.LifecycleStatus,
			NextReviewAt:    d.NextReviewAt,
			Properties:      d.Properties,
			SizeBytes:       d.SizeBytes,
			UpdatedAt:       d.UpdatedAt,
		})
	}
	pk := "id"
	_, err := m.client.Index(m.indexName).AddDocuments(ctx, items, &meilisearch.DocumentOptions{PrimaryKey: &pk})
	return err
}

func (m *meiliBackend) Delete(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	_, err := m.client.Index(m.indexName).DeleteDocument(ctx, id, nil)
	return err
}

func (m *meiliBackend) DeleteBySpace(ctx context.Context, spaceID string) error {
	if strings.TrimSpace(spaceID) == "" {
		return nil
	}
	filter := fmt.Sprintf("spaceId = %q", spaceID)
	_, err := m.client.Index(m.indexName).DeleteDocumentsByFilter(ctx, filter, nil)
	return err
}

func (m *meiliBackend) Search(ctx context.Context, q searchindex.Query) (searchindex.SearchResult, error) {
	text := strings.TrimSpace(q.Text)
	if text == "" {
		return searchindex.SearchResult{}, nil
	}
	limit := int64(q.Limit)
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	offset := int64(q.Offset)
	if offset < 0 {
		offset = 0
	}
	filters := make([]string, 0, 2)
	if len(q.SpaceIDs) > 0 {
		quoted := make([]string, 0, len(q.SpaceIDs))
		for _, sid := range q.SpaceIDs {
			quoted = append(quoted, fmt.Sprintf("%q", sid))
		}
		filters = append(filters, "spaceId IN ["+strings.Join(quoted, ",")+"]")
	}
	if kind := strings.TrimSpace(q.Kind); kind != "" {
		filters = append(filters, fmt.Sprintf("kind = %q", kind))
	}
	for _, tag := range q.Tags {
		if trimmed := strings.TrimSpace(tag); trimmed != "" {
			filters = append(filters, fmt.Sprintf("tags = %q", trimmed))
		}
	}
	if mp := strings.TrimSpace(q.MIMEPrefix); mp != "" {
		filters = append(filters, fmt.Sprintf("mimeType STARTS WITH %q", mp))
	}
	if ub := strings.TrimSpace(q.UpdatedBy); ub != "" {
		filters = append(filters, fmt.Sprintf("updatedBy = %q", ub))
	}
	if own := strings.TrimSpace(q.OwnerAccountID); own != "" {
		filters = append(filters, fmt.Sprintf("ownerAccountId = %q", own))
	}
	if ls := strings.TrimSpace(q.LifecycleStatus); ls != "" {
		filters = append(filters, fmt.Sprintf("lifecycleStatus = %q", ls))
	}
	if q.ReviewDueBefore > 0 {
		filters = append(filters, fmt.Sprintf("nextReviewAt >= 1 AND nextReviewAt <= %d", q.ReviewDueBefore))
	}
	for _, prop := range q.Properties {
		if trimmed := strings.TrimSpace(prop); trimmed != "" {
			filters = append(filters, fmt.Sprintf("properties = %q", trimmed))
		}
	}
	if q.UpdatedAfter > 0 {
		filters = append(filters, fmt.Sprintf("updatedAt >= %d", q.UpdatedAfter))
	}
	if q.UpdatedBefore > 0 {
		filters = append(filters, fmt.Sprintf("updatedAt <= %d", q.UpdatedBefore))
	}
	if q.MinBytes > 0 {
		filters = append(filters, fmt.Sprintf("sizeBytes >= %d", q.MinBytes))
	}
	if q.MaxBytes > 0 {
		filters = append(filters, fmt.Sprintf("sizeBytes <= %d", q.MaxBytes))
	}
	req := &meilisearch.SearchRequest{
		Limit:                 limit,
		Offset:                offset,
		AttributesToCrop:      []string{"content"},
		CropLength:            40,
		AttributesToHighlight: []string{"content", "name"},
		ShowRankingScore:      true,
	}
	if len(filters) > 0 {
		req.Filter = strings.Join(filters, " AND ")
	}
	resp, err := m.client.Index(m.indexName).Search(ctx, text, req)
	if err != nil {
		return searchindex.SearchResult{}, err
	}
	hits := make([]searchindex.Hit, 0, len(resp.Hits))
	for _, rawHit := range resp.Hits {
		var parsed struct {
			ID           string  `json:"id"`
			SpaceID      string  `json:"spaceId"`
			NodeID       string  `json:"nodeId"`
			Content      string  `json:"content"`
			RankingScore float64 `json:"_rankingScore"`
			Formatted    struct {
				Content string `json:"content"`
				Name    string `json:"name"`
			} `json:"_formatted"`
		}
		b, mErr := json.Marshal(rawHit)
		if mErr != nil || json.Unmarshal(b, &parsed) != nil {
			continue
		}
		snippet := strings.TrimSpace(parsed.Formatted.Content)
		if snippet == "" {
			snippet = strings.TrimSpace(parsed.Formatted.Name)
		}
		if snippet == "" {
			snippet = truncateSnippet(parsed.Content, 200)
		}
		hits = append(hits, searchindex.Hit{
			ID:      parsed.ID,
			SpaceID: parsed.SpaceID,
			NodeID:  parsed.NodeID,
			Score:   parsed.RankingScore,
			Snippet: snippet,
		})
	}
	return searchindex.SearchResult{
		Hits:  hits,
		Total: resp.EstimatedTotalHits,
	}, nil
}

func (m *meiliBackend) probeHealth(ctx context.Context) (version string, latencyMs int64, err error) {
	start := time.Now()
	hc := m.httpClient
	if hc == nil {
		return "", 0, errors.New("outbound safe http client unavailable")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.endpoint+"/health", nil)
	if err != nil {
		return "", time.Since(start).Milliseconds(), err
	}
	if m.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+m.apiKey)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", time.Since(start).Milliseconds(), err
	}
	defer func() {
		// Release health check response body after status inspection.
		_ = resp.Body.Close()
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", time.Since(start).Milliseconds(), fmt.Errorf("meilisearch health returned status %d", resp.StatusCode)
	}
	var healthBody struct {
		Status string `json:"status"`
	}
	if decErr := json.NewDecoder(resp.Body).Decode(&healthBody); decErr == nil && healthBody.Status != "" && !strings.EqualFold(healthBody.Status, "available") {
		return "", time.Since(start).Milliseconds(), fmt.Errorf("meilisearch status: %s", healthBody.Status)
	}
	// Best-effort version probe (verifies API key validity when authentication is enabled).
	vReq, vErr := http.NewRequestWithContext(ctx, http.MethodGet, m.endpoint+"/version", nil)
	if vErr == nil {
		if m.apiKey != "" {
			vReq.Header.Set("Authorization", "Bearer "+m.apiKey)
		}
		if vResp, doErr := hc.Do(vReq); doErr == nil {
			defer func() {
				// Release version probe response body.
				_ = vResp.Body.Close()
			}()
			if vResp.StatusCode == http.StatusUnauthorized || vResp.StatusCode == http.StatusForbidden {
				return "", time.Since(start).Milliseconds(), fmt.Errorf("meilisearch authentication failed (status %d)", vResp.StatusCode)
			}
			if vResp.StatusCode >= 200 && vResp.StatusCode < 300 {
				var ver struct {
					PkgVersion string `json:"pkgVersion"`
				}
				if json.NewDecoder(vResp.Body).Decode(&ver) == nil {
					version = ver.PkgVersion
				}
			}
		}
	}
	return version, time.Since(start).Milliseconds(), nil
}

func (m *meiliBackend) Stats(ctx context.Context) (searchindex.Stats, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	version, latencyMs, err := m.probeHealth(ctx)
	if err != nil {
		return searchindex.Stats{
			Driver:        "meilisearch",
			Ready:         false,
			LatencyMs:     latencyMs,
			HealthMessage: err.Error(),
		}, err
	}
	st, idxErr := m.client.Index(m.indexName).GetStats(ctx, nil)
	if idxErr != nil {
		// A healthy freshly provisioned Meilisearch server may not have created the index yet.
		return searchindex.Stats{
			Driver:        "meilisearch",
			DocCount:      0,
			Ready:         true,
			IndexExists:   false,
			ServerVersion: version,
			LatencyMs:     latencyMs,
			HealthMessage: "connected (index not yet created)",
		}, nil
	}
	return searchindex.Stats{
		Driver:        "meilisearch",
		DocCount:      st.NumberOfDocuments,
		Ready:         true,
		IndexExists:   true,
		ServerVersion: version,
		LatencyMs:     latencyMs,
		HealthMessage: "ok",
	}, nil
}
