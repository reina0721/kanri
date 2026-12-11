package search

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/searchindex"
	"github.com/reina0721/kanri/backend/extensions/domains/search/engine/internal/store"
)

type captureListenerSink struct {
	listeners []domainevents.Listener
}

func (s *captureListenerSink) AddListener(l domainevents.Listener) error {
	s.listeners = append(s.listeners, l)
	return nil
}

type captureHandlerSink struct {
	handlers map[string]jobs.HandlerSpec
}

func (s *captureHandlerSink) AddHandler(h jobs.HandlerSpec) error {
	if s.handlers == nil {
		s.handlers = map[string]jobs.HandlerSpec{}
	}
	s.handlers[h.Kind] = h
	return nil
}

type captureEnqueuer struct {
	requests []jobs.Request
}

func (e *captureEnqueuer) Enqueue(_ context.Context, req jobs.Request) (string, error) {
	e.requests = append(e.requests, req)
	return "job-1", nil
}
func (e *captureEnqueuer) CancelByDedupe(context.Context, string) error { return nil }
func (e *captureEnqueuer) GetStatus(context.Context, string) (jobs.Record, bool, error) {
	return jobs.Record{}, false, nil
}

type captureSearchClient struct {
	docs []searchindex.Document
}

func (c *captureSearchClient) Index(_ context.Context, doc searchindex.Document) error {
	c.docs = append(c.docs, doc)
	return nil
}
func (c *captureSearchClient) IndexBatch(context.Context, []searchindex.Document) error { return nil }
func (c *captureSearchClient) Delete(context.Context, string) error                     { return nil }
func (c *captureSearchClient) DeleteBySpace(context.Context, string) error              { return nil }
func (c *captureSearchClient) Search(context.Context, searchindex.Query) (searchindex.SearchResult, error) {
	return searchindex.SearchResult{}, nil
}
func (c *captureSearchClient) Stats(context.Context) (searchindex.Stats, error) {
	return searchindex.Stats{Driver: "stub", Ready: true}, nil
}

type testBlobStore struct {
	data map[string][]byte
}

func (b testBlobStore) ReadBounded(_ context.Context, sha256 string, _ int64) ([]byte, store.BlobInfo, error) {
	raw := b.data[sha256]
	return raw, store.BlobInfo{SHA256: sha256, SizeBytes: int64(len(raw))}, nil
}

type testMetadata struct {
	nodes map[string]store.NodeDetail
}

func (m testMetadata) GetNodeDetail(_ context.Context, spaceID, nodeID string) (store.NodeDetail, error) {
	return m.nodes[spaceID+":"+nodeID], nil
}
func (m testMetadata) ListSpaceFileNodes(context.Context, string, string, int) ([]store.NodeDetail, string, error) {
	return nil, "", nil
}
func (m testMetadata) ListActiveSpaceIDs(context.Context) ([]string, error) { return nil, nil }

type testOCREngine struct {
	ocrText string
}

func (testOCREngine) SupportsConvert(string, string) bool { return false }
func (testOCREngine) ConvertToPDF(context.Context, docpreview.ConvertRequest) (docpreview.ConvertResult, error) {
	return docpreview.ConvertResult{}, nil
}
func (testOCREngine) WatermarkPDF(context.Context, docpreview.WatermarkRequest) ([]byte, error) {
	return nil, nil
}
func (testOCREngine) GenerateThumbnail(context.Context, docpreview.ThumbnailRequest) (docpreview.ThumbnailResult, error) {
	return docpreview.ThumbnailResult{}, nil
}
func (testOCREngine) ExtractText(context.Context, []byte, string, string) (string, error) {
	return "", nil
}
func (testOCREngine) ExtractPagePDF(context.Context, []byte, int) ([]byte, error) { return nil, nil }
func (testOCREngine) PageCount(context.Context, []byte) (int, error)              { return 0, nil }
func (e testOCREngine) ExtractTextWithOCR(_ context.Context, _ []byte, mimeType, _ string) (docpreview.OCRResult, error) {
	if mimeType == "image/png" {
		return docpreview.OCRResult{Text: e.ocrText, Engine: "http", PagesProcessed: 1, UsedOCR: true}, nil
	}
	return docpreview.OCRResult{}, nil
}
func (testOCREngine) ProbeOCR(context.Context, docpreview.OCRRuntimeSettings) (docpreview.OCRProbeResult, error) {
	return docpreview.OCRProbeResult{Healthy: true}, nil
}

type staticCfgReader struct {
	raw []byte
}

func (r staticCfgReader) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	if ns != "search.engine" {
		return nil, 0, false, nil
	}
	return r.raw, 1, true, nil
}

func TestPreviewOCRCompletedEventEnqueuesAndIndexesImageOCRText(t *testing.T) {
	enq := &captureEnqueuer{}
	client := &captureSearchClient{}
	svc := store.New(store.Deps{
		Client:    client,
		Extractor: testOCREngine{ocrText: "Scanned Contract Clause 9.4"},
		Blobs:     testBlobStore{data: map[string][]byte{"sha-scan": []byte("\x89PNG\r\n\x1a\nraw-scan")}},
		Metadata: testMetadata{
			nodes: map[string]store.NodeDetail{
				"sp-ocr:node-img": {
					Exists: true, SpaceID: "sp-ocr", NodeID: "node-img", Kind: "file",
					Name: "contract.png", MIMEType: "image/png", BlobHash: "sha-scan", SizeBytes: 16,
				},
			},
		},
		Enqueuer: enq,
	})

	listeners := &captureListenerSink{}
	handlers := &captureHandlerSink{}
	if err := RegisterWorker(WorkerInputs{
		Service:   svc,
		Listeners: listeners,
		Handlers:  handlers,
	}); err != nil {
		t.Fatalf("RegisterWorker failed: %v", err)
	}
	if len(listeners.listeners) != 1 {
		t.Fatalf("expected 1 domain event listener, got %d", len(listeners.listeners))
	}
	syncListener := listeners.listeners[0]
	if !slices.Contains(syncListener.EventTypes, "preview.ocr_completed") {
		t.Fatalf("expected preview.ocr_completed in EventTypes, got %v", syncListener.EventTypes)
	}

	// Emit preview.ocr_completed with spaceId/nodeId in Payload.
	err := syncListener.Handle(t.Context(), domainevents.Event{
		Type: "preview.ocr_completed",
		Payload: map[string]any{
			"spaceId": "sp-ocr",
			"nodeId":  "node-img",
		},
	})
	if err != nil {
		t.Fatalf("listener Handle(preview.ocr_completed) failed: %v", err)
	}
	if len(enq.requests) != 1 || enq.requests[0].Kind != "search.index-node" {
		t.Fatalf("expected 1 search.index-node job enqueued, got %+v", enq.requests)
	}
	var payload struct {
		SpaceID string `json:"spaceId"`
		NodeID  string `json:"nodeId"`
	}
	if err := json.Unmarshal(enq.requests[0].Payload, &payload); err != nil {
		t.Fatalf("unmarshal job payload: %v", err)
	}
	if payload.SpaceID != "sp-ocr" || payload.NodeID != "node-img" {
		t.Fatalf("unexpected job payload: %+v", payload)
	}

	// Execute the registered search.index-node job handler and verify OCR image text enters the search index.
	indexHandler, ok := handlers.handlers["search.index-node"]
	if !ok {
		t.Fatal("missing search.index-node handler")
	}
	if err := indexHandler.Handle(t.Context(), jobs.JobContext{Payload: enq.requests[0].Payload}); err != nil {
		t.Fatalf("search.index-node handler failed: %v", err)
	}
	if len(client.docs) != 1 || client.docs[0].Content != "Scanned Contract Clause 9.4" || client.docs[0].NodeID != "node-img" {
		t.Fatalf("expected OCR image text in indexed document, got %+v", client.docs)
	}

	// Also support top-level SpaceID/NodeID fields on preview.ocr_completed.
	err = syncListener.Handle(t.Context(), domainevents.Event{
		Type:    "preview.ocr_completed",
		SpaceID: "sp-ocr",
		NodeID:  "node-img",
	})
	if err != nil {
		t.Fatalf("listener Handle(top-level fields) failed: %v", err)
	}
	if len(enq.requests) != 2 {
		t.Fatalf("expected 2 total enqueued jobs, got %d", len(enq.requests))
	}

	// Negative control: autoIndexOnChange=false suppresses enqueueing on preview.ocr_completed.
	disabledListeners := &captureListenerSink{}
	disabledEnq := &captureEnqueuer{}
	disabledSvc := store.New(store.Deps{Enqueuer: disabledEnq})
	if err := RegisterWorker(WorkerInputs{
		Service:    disabledSvc,
		RuntimeCfg: staticCfgReader{raw: []byte(`{"enabled":true,"autoIndexOnChange":false}`)},
		Listeners:  disabledListeners,
	}); err != nil {
		t.Fatalf("RegisterWorker(disabled) failed: %v", err)
	}
	if err := disabledListeners.listeners[0].Handle(t.Context(), domainevents.Event{
		Type:    "preview.ocr_completed",
		Payload: map[string]any{"spaceId": "sp-ocr", "nodeId": "node-img"},
	}); err != nil {
		t.Fatalf("disabled listener failed: %v", err)
	}
	if len(disabledEnq.requests) != 0 {
		t.Fatalf("expected 0 jobs when autoIndexOnChange=false, got %d", len(disabledEnq.requests))
	}
}
