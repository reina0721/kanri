package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/searchindex"
	"github.com/reina0721/kanri/backend/extensions/domains/search/engine/api"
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

type stubRuntimeCfg struct {
	raw []byte
}

func (r stubRuntimeCfg) GetRaw(_ context.Context, namespace string) ([]byte, int64, bool, error) {
	if namespace != cfgpkg.Namespace || len(r.raw) == 0 {
		return nil, 0, false, nil
	}
	return r.raw, 1, true, nil
}

type stubProbingClient struct {
	stubClient
	statsRes  searchindex.Stats
	statsErr  error
	probeFn   func(ctx context.Context, cfg searchindex.RuntimeSettings) (searchindex.ProbeResult, error)
	indexed   []searchindex.Document
	lastProbe searchindex.RuntimeSettings
}

func (c *stubProbingClient) Index(_ context.Context, doc searchindex.Document) error {
	c.indexed = append(c.indexed, doc)
	return nil
}

func (c *stubProbingClient) Stats(context.Context) (searchindex.Stats, error) {
	if c.statsErr != nil || c.statsRes.Driver != "" || c.statsRes.HealthMessage != "" || c.statsRes.ServerVersion != "" || c.statsRes.IndexExists {
		return c.statsRes, c.statsErr
	}
	return c.stubClient.Stats(context.Background())
}

func (c *stubProbingClient) Probe(ctx context.Context, cfg searchindex.RuntimeSettings) (searchindex.ProbeResult, error) {
	c.lastProbe = cfg
	if c.probeFn != nil {
		return c.probeFn(ctx, cfg)
	}
	return searchindex.ProbeResult{Driver: cfg.Driver, Healthy: true, Message: "ok"}, nil
}

func TestStatusSurfacesRichHealthDiagnosticsAndStatsError(t *testing.T) {
	client := &stubProbingClient{
		statsRes: searchindex.Stats{
			Driver:        "meilisearch",
			DocCount:      42,
			Ready:         true,
			IndexExists:   true,
			ServerVersion: "1.12.0",
			LatencyMs:     11,
			HealthMessage: "ok",
		},
	}
	svc := New(Deps{Client: client})
	st, err := svc.Status(t.Context())
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if !st.Ready || !st.IndexExists || st.DocCount != 42 || st.Driver != "meilisearch" || st.ServerVersion != "1.12.0" || st.LatencyMs != 11 || st.HealthMessage != "ok" {
		t.Fatalf("unexpected healthy status: %+v", st)
	}

	// Negative control: Stats error must not be swallowed; Ready=false and HealthMessage carries error.
	client.statsRes = searchindex.Stats{
		Driver:    "meilisearch",
		Ready:     true, // ensure Service.Status forces Ready=false on error
		LatencyMs: 27,
	}
	client.statsErr = errors.New("meilisearch authentication failed (status 401)")
	stErr, err := svc.Status(t.Context())
	if err != nil {
		t.Fatalf("Status returned unexpected error: %v", err)
	}
	if stErr.Ready || stErr.IndexExists {
		t.Fatalf("expected Ready=false and IndexExists=false on Stats error, got %+v", stErr)
	}
	if stErr.HealthMessage != "meilisearch authentication failed (status 401)" || stErr.LatencyMs != 27 || stErr.Driver != "meilisearch" {
		t.Fatalf("expected healthMessage/latencyMs/driver from failed Stats, got %+v", stErr)
	}
}

func TestProbeSuccessAuthFailureSSRFAndSecretInheritance(t *testing.T) {
	savedJSON, err := json.Marshal(map[string]any{
		"enabled":              true,
		"driver":               "meilisearch",
		"endpoint":             "http://meili.internal:7700",
		"apiKey":               "saved-meili-secret",
		"username":             "saved-user",
		"password":             "saved-pass",
		"indexName":            "kanri_prod",
		"allowedInternalCidrs": "10.0.0.0/8",
	})
	if err != nil {
		t.Fatal(err)
	}

	client := &stubProbingClient{}
	svc := New(Deps{
		Client:     client,
		RuntimeCfg: stubRuntimeCfg{raw: savedJSON},
	})

	// 1. Candidate omits apiKey while driver & endpoint match (even with trailing slash) -> inherits saved secrets.
	client.probeFn = func(_ context.Context, cfg searchindex.RuntimeSettings) (searchindex.ProbeResult, error) {
		if cfg.APIKey != "saved-meili-secret" || cfg.Password != "saved-pass" {
			return searchindex.ProbeResult{Driver: cfg.Driver, Healthy: false, Message: "unauthorized"}, errors.New("unauthorized")
		}
		return searchindex.ProbeResult{
			Driver:        "meilisearch",
			Healthy:       true,
			IndexExists:   false,
			DocCount:      0,
			ServerVersion: "1.12.0",
			LatencyMs:     15,
			Message:       "connected (index not yet created)",
		}, nil
	}
	res, err := svc.Probe(t.Context(), api.ProbeInput{
		Driver:   "meilisearch",
		Endpoint: "http://meili.internal:7700/",
	})
	if err != nil {
		t.Fatalf("Probe unexpected error: %v", err)
	}
	if !res.Healthy || res.IndexExists || res.ServerVersion != "1.12.0" || res.LatencyMs != 15 || res.Diagnostic != "connected (index not yet created)" {
		t.Fatalf("unexpected probe result: %+v", res)
	}
	if client.lastProbe.APIKey != "saved-meili-secret" || client.lastProbe.IndexName != "kanri_prod" {
		t.Fatalf("expected inherited apiKey and indexName, got %+v", client.lastProbe)
	}

	// 2. Candidate changes endpoint and omits apiKey -> MUST NOT inherit saved secret (prevents exfiltration).
	client.probeFn = func(_ context.Context, cfg searchindex.RuntimeSettings) (searchindex.ProbeResult, error) {
		if cfg.APIKey != "" || cfg.Password != "" {
			t.Errorf("secret leaked to changed endpoint: apiKey=%q password=%q", cfg.APIKey, cfg.Password)
		}
		return searchindex.ProbeResult{
			Driver:    cfg.Driver,
			Healthy:   false,
			LatencyMs: 8,
			Message:   "meilisearch authentication failed (status 401)",
		}, errors.New("meilisearch authentication failed (status 401)")
	}
	authFail, err := svc.Probe(t.Context(), api.ProbeInput{
		Driver:   "meilisearch",
		Endpoint: "http://other-host:7700",
	})
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 probe error, got %v", err)
	}
	if authFail.Healthy || !strings.Contains(authFail.Diagnostic, "401") {
		t.Fatalf("expected unhealthy auth failure result, got %+v", authFail)
	}

	// 3. Candidate switches driver and omits secrets -> MUST NOT inherit saved secrets; SSRF failure surfaced cleanly.
	client.probeFn = func(_ context.Context, cfg searchindex.RuntimeSettings) (searchindex.ProbeResult, error) {
		if cfg.APIKey != "" || cfg.Password != "" {
			t.Errorf("secret leaked across driver switch: apiKey=%q password=%q", cfg.APIKey, cfg.Password)
		}
		return searchindex.ProbeResult{
			Driver:    cfg.Driver,
			Healthy:   false,
			LatencyMs: 2,
		}, errors.New("outbound request blocked by SSRF policy: 169.254.169.254")
	}
	ssrfFail, err := svc.Probe(t.Context(), api.ProbeInput{
		Driver:               "opensearch",
		Endpoint:             "http://169.254.169.254:9200",
		AllowedInternalCIDRs: []string{"127.0.0.1/32, 10.0.0.0/8"},
	})
	if err == nil || !strings.Contains(err.Error(), "SSRF") {
		t.Fatalf("expected SSRF probe error, got %v", err)
	}
	if ssrfFail.Healthy || ssrfFail.Driver != "opensearch" {
		t.Fatalf("expected unhealthy SSRF result, got %+v", ssrfFail)
	}
	if len(client.lastProbe.AllowedInternalCIDRs) != 2 || client.lastProbe.AllowedInternalCIDRs[0] != "127.0.0.1/32" || client.lastProbe.AllowedInternalCIDRs[1] != "10.0.0.0/8" {
		t.Fatalf("expected normalized CIDRs, got %+v", client.lastProbe.AllowedInternalCIDRs)
	}

	// 4. Negative control: client without searchindex.Prober returns api.ErrUnavailable.
	nonProberSvc := New(Deps{Client: &stubClient{}})
	if _, err := nonProberSvc.Probe(t.Context(), api.ProbeInput{}); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("expected api.ErrUnavailable for non-prober client, got %v", err)
	}
}

type stubBlobStore struct {
	blobs map[string][]byte
}

func (b stubBlobStore) ReadBounded(_ context.Context, sha256 string, maxBytes int64) ([]byte, BlobInfo, error) {
	raw, ok := b.blobs[sha256]
	if !ok {
		return nil, BlobInfo{}, errors.New("blob not found")
	}
	if maxBytes > 0 && int64(len(raw)) > maxBytes {
		raw = raw[:maxBytes]
	}
	return raw, BlobInfo{SHA256: sha256, SizeBytes: int64(len(raw))}, nil
}

type stubBaseExtractor struct {
	extractFn func(ctx context.Context, data []byte, mimeType, filename string) (string, error)
}

func (e stubBaseExtractor) SupportsConvert(string, string) bool { return false }
func (e stubBaseExtractor) ConvertToPDF(context.Context, docpreview.ConvertRequest) (docpreview.ConvertResult, error) {
	return docpreview.ConvertResult{}, nil
}
func (e stubBaseExtractor) WatermarkPDF(context.Context, docpreview.WatermarkRequest) ([]byte, error) {
	return nil, nil
}
func (e stubBaseExtractor) GenerateThumbnail(context.Context, docpreview.ThumbnailRequest) (docpreview.ThumbnailResult, error) {
	return docpreview.ThumbnailResult{}, nil
}
func (e stubBaseExtractor) ExtractText(ctx context.Context, data []byte, mimeType, filename string) (string, error) {
	if e.extractFn != nil {
		return e.extractFn(ctx, data, mimeType, filename)
	}
	return "", nil
}
func (e stubBaseExtractor) ExtractPagePDF(context.Context, []byte, int) ([]byte, error) {
	return nil, nil
}
func (e stubBaseExtractor) PageCount(context.Context, []byte) (int, error) { return 0, nil }

type stubOCRExtractor struct {
	stubBaseExtractor
	ocrFn    func(ctx context.Context, data []byte, mimeType, filename string) (docpreview.OCRResult, error)
	ocrCalls atomic.Int32
}

func (e *stubOCRExtractor) ExtractTextWithOCR(ctx context.Context, data []byte, mimeType, filename string) (docpreview.OCRResult, error) {
	e.ocrCalls.Add(1)
	if e.ocrFn != nil {
		return e.ocrFn(ctx, data, mimeType, filename)
	}
	return docpreview.OCRResult{}, nil
}

func (e *stubOCRExtractor) ProbeOCR(context.Context, docpreview.OCRRuntimeSettings) (docpreview.OCRProbeResult, error) {
	return docpreview.OCRProbeResult{Healthy: true}, nil
}

func TestIndexNodeUsesOCRCapabilityForImagesAndFallsBackCleanly(t *testing.T) {
	client := &stubProbingClient{}
	blobs := stubBlobStore{
		blobs: map[string][]byte{
			"sha-img": []byte("\x89PNG\r\n\x1a\nfake-image-bytes"),
			"sha-pdf": []byte("%PDF-1.4 scanned content"),
		},
	}
	ocrExt := &stubOCRExtractor{
		stubBaseExtractor: stubBaseExtractor{
			extractFn: func(_ context.Context, _ []byte, mimeType, _ string) (string, error) {
				if mimeType == "application/pdf" {
					return "fallback native pdf text", nil
				}
				return "", nil
			},
		},
		ocrFn: func(_ context.Context, _ []byte, mimeType, filename string) (docpreview.OCRResult, error) {
			if mimeType == "image/png" && filename == "invoice.png" {
				return docpreview.OCRResult{Text: "Invoice Total 2048 USD", Engine: "http", PagesProcessed: 1, UsedOCR: true}, nil
			}
			return docpreview.OCRResult{}, errors.New("ocr backend timeout")
		},
	}
	meta := &stubMetadata{
		nodes: map[string]NodeDetail{
			"sp1:img-1": {
				Exists: true, SpaceID: "sp1", NodeID: "img-1", Kind: "file",
				Name: "invoice.png", MIMEType: "image/png", BlobHash: "sha-img", SizeBytes: 24,
			},
			"sp1:pdf-1": {
				Exists: true, SpaceID: "sp1", NodeID: "pdf-1", Kind: "file",
				Name: "scanned.pdf", MIMEType: "application/pdf", BlobHash: "sha-pdf", SizeBytes: 24,
			},
		},
	}

	svc := New(Deps{
		Client:    client,
		Extractor: ocrExt,
		Blobs:     blobs,
		Metadata:  meta,
	})

	// 1. Image node must reach ExtractTextWithOCR and index OCR text into search backend.
	if err := svc.IndexNode(t.Context(), "sp1", "img-1"); err != nil {
		t.Fatalf("IndexNode(image) failed: %v", err)
	}
	if ocrExt.ocrCalls.Load() != 1 {
		t.Fatalf("expected 1 ExtractTextWithOCR call for image, got %d", ocrExt.ocrCalls.Load())
	}
	if len(client.indexed) != 1 || client.indexed[0].Content != "Invoice Total 2048 USD" || client.indexed[0].MIMEType != "image/png" {
		t.Fatalf("expected OCR image text indexed, got %+v", client.indexed)
	}

	// 2. When ExtractTextWithOCR fails, buildDocument falls back to ExtractText.
	if err := svc.IndexNode(t.Context(), "sp1", "pdf-1"); err != nil {
		t.Fatalf("IndexNode(pdf) failed: %v", err)
	}
	if len(client.indexed) != 2 || client.indexed[1].Content != "fallback native pdf text" {
		t.Fatalf("expected fallback ExtractText content when OCR errors, got %+v", client.indexed[1])
	}

	// 3. Non-OCRCapability extractor falls back directly to ExtractText.
	plainClient := &stubProbingClient{}
	plainSvc := New(Deps{
		Client: plainClient,
		Extractor: stubBaseExtractor{
			extractFn: func(_ context.Context, _ []byte, _, _ string) (string, error) {
				return "plain extracted", nil
			},
		},
		Blobs:    blobs,
		Metadata: meta,
	})
	if err := plainSvc.IndexNode(t.Context(), "sp1", "img-1"); err != nil {
		t.Fatalf("IndexNode(plain extractor) failed: %v", err)
	}
	if len(plainClient.indexed) != 1 || plainClient.indexed[0].Content != "plain extracted" {
		t.Fatalf("expected ExtractText content for base extractor, got %+v", plainClient.indexed)
	}
}
