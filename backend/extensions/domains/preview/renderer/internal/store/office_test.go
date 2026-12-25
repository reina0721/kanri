package store

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
)

type officeMetaStub struct {
	node     NodeDetail
	versions map[int64]NodeVersionDetail
	labels   []string
	wmOn     bool
}

func (m officeMetaStub) GetNodeDetail(context.Context, string, string) (NodeDetail, error) {
	return m.node, nil
}
func (m officeMetaStub) GetSpaceBrief(context.Context, string) (SpaceBrief, error) {
	return SpaceBrief{Exists: true, Name: "Corp", WatermarkEnabled: m.wmOn, WatermarkTemplate: "{{account}}"}, nil
}
func (m officeMetaStub) GetNodeVersionDetail(_ context.Context, _, _ string, versionNo int64) (NodeVersionDetail, error) {
	v, ok := m.versions[versionNo]
	if !ok {
		return NodeVersionDetail{}, nil
	}
	return v, nil
}
func (m officeMetaStub) GetNodeSensitivityLabelIDs(context.Context, string, string) ([]string, error) {
	return m.labels, nil
}

type aclStub struct {
	caps []string
}

func (a aclStub) Evaluate(context.Context, ACLEvaluateInput) (ACLDecision, error) {
	return ACLDecision{Capabilities: a.caps}, nil
}

type sensitivityStub struct {
	forceWatermark bool
	disableDL      bool
	forceRaster    bool
}

func (s sensitivityStub) ResolveEffectivePolicy(context.Context, []string) (SensitivityPolicy, error) {
	return SensitivityPolicy{
		ForceWatermark:  s.forceWatermark,
		DisableDownload: s.disableDL,
	}, nil
}

func (s sensitivityStub) RequiresRasterPreview(context.Context, []string) (bool, error) {
	return s.forceRaster, nil
}

type officeMemBlobs map[string][]byte

func (m officeMemBlobs) PutBytes(_ context.Context, data []byte, mimeType, _ string, now int64) (BlobInfo, error) {
	key := "blob-" + string(rune('a'+len(m)))
	m[key] = append([]byte(nil), data...)
	return BlobInfo{SHA256: key, SizeBytes: int64(len(data)), MIMEType: mimeType, CreatedAt: now}, nil
}

func (m officeMemBlobs) ReadBounded(_ context.Context, sha256 string, _ int64) ([]byte, BlobInfo, error) {
	b, ok := m[sha256]
	if !ok {
		return nil, BlobInfo{}, api.ErrNotFound
	}
	return b, BlobInfo{SHA256: sha256, SizeBytes: int64(len(b))}, nil
}

type officeEngineStub struct {
	docpreview.Engine
	rasterAvailable bool
	convertCalls    int
	convertEngine   string
}

func (e *officeEngineStub) SupportsConvert(_, filename string) bool {
	return filename != "unsupported.bin"
}
func (e *officeEngineStub) ConvertToPDF(_ context.Context, req docpreview.ConvertRequest) (docpreview.ConvertResult, error) {
	e.convertCalls++
	engName := e.convertEngine
	if engName == "" {
		engName = docpreview.EngineBuiltin
	}
	return docpreview.ConvertResult{
		PDF:       []byte("%PDF-1.4\n" + req.Filename),
		PageCount: 2,
		Engine:    engName,
	}, nil
}
func (e *officeEngineStub) ExtractPagePDF(_ context.Context, pdfBytes []byte, _ int) ([]byte, error) {
	return pdfBytes, nil
}
func (e *officeEngineStub) WatermarkPDF(_ context.Context, req docpreview.WatermarkRequest) ([]byte, error) {
	return append([]byte("WM:"), req.PDF...), nil
}
func (e *officeEngineStub) GenerateThumbnail(context.Context, docpreview.ThumbnailRequest) (docpreview.ThumbnailResult, error) {
	return docpreview.ThumbnailResult{Data: []byte("PNG"), MIMEType: "image/png"}, nil
}
func (e *officeEngineStub) SupportsImageWatermark(string, string) bool { return true }
func (e *officeEngineStub) WatermarkImage(_ context.Context, req docpreview.ImageWatermarkRequest) (docpreview.ImageWatermarkResult, error) {
	return docpreview.ImageWatermarkResult{Data: append([]byte("WMIMG:"), req.Data...), MIMEType: "image/png"}, nil
}
func (e *officeEngineStub) RasterizerAvailable(context.Context) bool { return e.rasterAvailable }
func (e *officeEngineStub) RasterizePDFPage(context.Context, docpreview.RasterPageRequest) (docpreview.RasterPageResult, error) {
	if !e.rasterAvailable {
		return docpreview.RasterPageResult{}, docpreview.ErrConverterUnavailable
	}
	return docpreview.RasterPageResult{Data: []byte("RASTERPNG"), MIMEType: "image/png", Width: 800, Height: 600}, nil
}
func (e *officeEngineStub) ProbeRasterizer(context.Context, docpreview.RuntimeSettings) (docpreview.ProbeResult, error) {
	return docpreview.ProbeResult{Configured: e.rasterAvailable, Healthy: e.rasterAvailable}, nil
}

type noopWatermarks struct{}

func (noopWatermarks) RenderViewerWatermark(_ context.Context, _, _, _, accountID string, _ int64, _ string, _ time.Time) string {
	return "WM-" + accountID
}

func TestVersionPreviewRequiresHistoryViewAndResolvesHistoricalBlob(t *testing.T) {
	db := memstore.New("preview-ver")
	blobs := officeMemBlobs{
		"sha-v2": []byte("v2-doc"),
		"sha-v1": []byte("v1-doc"),
	}
	meta := officeMetaStub{
		node: NodeDetail{Exists: true, Kind: "file", Name: "plan.docx", CurrentVersionNo: 2, BlobHash: "sha-v2"},
		versions: map[int64]NodeVersionDetail{
			1: {Exists: true, VersionNo: 1, BlobHash: "sha-v1", Name: "plan-v1.docx"},
		},
	}

	// Negative control: preview without history_view cannot inspect versionNo=1.
	svcDenied := New(Deps{
		Handle:   memstore.NewRouter(db, nil).For(OwnerID),
		Engine:   &officeEngineStub{},
		Blobs:    blobs,
		Metadata: meta,
		ACL:      aclStub{caps: []string{"preview"}},
	})
	if _, err := svcDenied.GetNodePreviewStatusVersion(t.Context(), "s1", "n1", "u1", false, 1); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden without history_view, got %v", err)
	}

	// Viewer with history_view gets historical version's blob status when server conversion is enabled.
	svcAllowed := New(Deps{
		Handle:     memstore.NewRouter(db, nil).For(OwnerID),
		Engine:     &officeEngineStub{},
		Blobs:      blobs,
		Metadata:   meta,
		ACL:        aclStub{caps: []string{"preview", "history_view"}},
		RuntimeCfg: shareRenderConfig(`{"conversionStrategy":"external_preferred"}`),
	})
	st, err := svcAllowed.TriggerNodeRenderVersion(t.Context(), "s1", "n1", "u1", false, false, 1)
	if err != nil || st.SourceSHA256 != "sha-v1" || st.Status != api.StatusReady {
		t.Fatalf("historical version render failed: st=%+v err=%v", st, err)
	}
}

func TestSecureRasterPreviewSensitivityAndFailClosedPolicy(t *testing.T) {
	db := memstore.New("preview-raster")
	blobs := officeMemBlobs{"sha-doc": []byte("doc")}
	meta := officeMetaStub{
		node:   NodeDetail{Exists: true, Kind: "file", Name: "secret.docx", CurrentVersionNo: 1, BlobHash: "sha-doc"},
		labels: []string{"lbl-top-secret"},
	}

	// 1. sensitivity_driven + rasterizer available => serves watermarked PNG image.
	engOK := &officeEngineStub{rasterAvailable: true}
	svcOK := New(Deps{
		Handle:      memstore.NewRouter(db, nil).For(OwnerID),
		Engine:      engOK,
		Blobs:       blobs,
		Metadata:    meta,
		Watermarks:  noopWatermarks{},
		ACL:         aclStub{caps: []string{"preview", "download"}},
		Sensitivity: sensitivityStub{forceWatermark: true, forceRaster: true},
		RuntimeCfg:  shareRenderConfig(`{"conversionStrategy":"external_preferred","secureRasterMode":"sensitivity_driven","secureRasterFallbackPolicy":"fail_closed"}`),
	})
	pageRes, err := svcOK.GetNodePreviewPageEx(t.Context(), "s1", "n1", api.WatermarkActor{AccountID: "alice"}, false, 1, api.PreviewPageOptions{Format: "auto"})
	if err != nil || !pageRes.Rasterized || !pageRes.Watermarked || pageRes.MIMEType != "image/png" || string(pageRes.Data) != "WMIMG:RASTERPNG" {
		t.Fatalf("expected watermarked raster PNG, got res=%+v err=%v", pageRes, err)
	}

	// 2. Negative control: sensitivity_driven + fail_closed + NO rasterizer => ErrUnavailable.
	engNoRaster := &officeEngineStub{rasterAvailable: false}
	svcClosed := New(Deps{
		Handle:      memstore.NewRouter(db, nil).For(OwnerID),
		Engine:      engNoRaster,
		Blobs:       blobs,
		Metadata:    meta,
		Watermarks:  noopWatermarks{},
		ACL:         aclStub{caps: []string{"preview", "download"}},
		Sensitivity: sensitivityStub{forceWatermark: true, forceRaster: true},
		RuntimeCfg:  shareRenderConfig(`{"conversionStrategy":"external_preferred","secureRasterMode":"sensitivity_driven","secureRasterFallbackPolicy":"fail_closed"}`),
	})
	if _, err := svcClosed.GetNodePreviewPageEx(t.Context(), "s1", "n1", api.WatermarkActor{AccountID: "alice"}, false, 1, api.PreviewPageOptions{Format: "auto"}); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable when secureRasterFallbackPolicy=fail_closed and rasterizer unavailable, got %v", err)
	}

	// 3. fallback_watermarked_pdf falls back to watermarked PDF.
	svcFallback := New(Deps{
		Handle:      memstore.NewRouter(db, nil).For(OwnerID),
		Engine:      engNoRaster,
		Blobs:       blobs,
		Metadata:    meta,
		Watermarks:  noopWatermarks{},
		ACL:         aclStub{caps: []string{"preview", "download"}},
		Sensitivity: sensitivityStub{forceWatermark: true, forceRaster: true},
		RuntimeCfg:  shareRenderConfig(`{"conversionStrategy":"external_preferred","secureRasterMode":"sensitivity_driven","secureRasterFallbackPolicy":"fallback_watermarked_pdf"}`),
	})
	fbRes, err := svcFallback.GetNodePreviewPageEx(t.Context(), "s1", "n1", api.WatermarkActor{AccountID: "alice"}, false, 1, api.PreviewPageOptions{Format: "auto"})
	if err != nil || fbRes.Rasterized || !fbRes.Watermarked || fbRes.MIMEType != "application/pdf" {
		t.Fatalf("expected fallback watermarked PDF, got res=%+v err=%v", fbRes, err)
	}
}

func TestRenderExportPDFAndFormatDisabledAndAdminPurge(t *testing.T) {
	db := memstore.New("preview-export")
	blobs := officeMemBlobs{"sha-docx": []byte("docx")}
	eng := &officeEngineStub{}
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	svc := New(Deps{
		Handle:     memstore.NewRouter(db, nil).For(OwnerID),
		Engine:     eng,
		Blobs:      blobs,
		Clock:      clock.Source(fixedClock{t: now}),
		RuntimeCfg: shareRenderConfig(`{"conversionStrategy":"external_preferred","disabledFormats":"wps"}`),
	})

	// Controlled ExportPDF converts Office to watermarked PDF.
	out, err := svc.Render(t.Context(), docpreview.RenderInput{
		SHA256:        "sha-docx",
		Filename:      "report.docx",
		MIMEType:      "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		ForDownload:   true,
		ExportPDF:     true,
		WatermarkText: "Confidential",
	})
	if err != nil || !out.Watermarked || out.MIMEType != "application/pdf" {
		t.Fatalf("ExportPDF failed: out=%+v err=%v", out, err)
	}
	raw, _ := io.ReadAll(out.Body)
	_ = out.Body.Close()
	if string(raw[:3]) != "WM:" {
		t.Fatalf("expected watermarked PDF bytes, got %q", string(raw))
	}

	// Disabled format rejected.
	if _, err := svc.RenderBlob(t.Context(), "sha-docx", "legacy.wps", "application/kswps", false); !errors.Is(err, api.ErrFormatDisabled) {
		t.Fatalf("expected ErrFormatDisabled for .wps, got %v", err)
	}

	// Admin status & purge builtin_only.
	_ = svc.upsertArtifact(t.Context(), artifactDoc{
		SourceSHA256:    "sha-gotenberg",
		Status:          api.StatusReady,
		ConverterEngine: docpreview.EngineGotenberg,
		UpdatedAt:       now.UnixMilli(),
	})
	_ = svc.upsertArtifact(t.Context(), artifactDoc{
		SourceSHA256:    "sha-fail",
		Status:          api.StatusFailed,
		ErrorCode:       docpreview.ErrorCodePasswordProtected,
		ConverterEngine: docpreview.EngineBuiltin,
		UpdatedAt:       now.UnixMilli(),
	})

	adm, err := svc.GetAdminStatus(t.Context())
	if err != nil || adm.FailedCount != 1 || adm.ByEngine[docpreview.EngineGotenberg] != 1 {
		t.Fatalf("unexpected admin status: %+v err=%v", adm, err)
	}
	failed, err := svc.ListFailedArtifacts(t.Context(), 10)
	if err != nil || failed.Total != 1 || failed.Items[0].ErrorCode != docpreview.ErrorCodePasswordProtected {
		t.Fatalf("unexpected failed artifacts: %+v err=%v", failed, err)
	}
	purged, err := svc.PurgeArtifacts(t.Context(), api.PurgeArtifactsInput{Scope: "builtin_only"})
	if err != nil || purged.DeletedCount != 2 {
		t.Fatalf("expected 2 builtin artifacts purged, got %+v err=%v", purged, err)
	}
	admAfter, _ := svc.GetAdminStatus(t.Context())
	if admAfter.ArtifactCount != 1 {
		t.Fatalf("expected 1 gotenberg artifact remaining, got %d", admAfter.ArtifactCount)
	}
}

type dupJobEnqueuer struct {
	jobs.Enqueuer
	calls atomic.Int32
}

func (e *dupJobEnqueuer) Enqueue(context.Context, jobs.Request) (string, error) {
	e.calls.Add(1)
	return "", jobs.ErrDuplicateJob
}

func (e *dupJobEnqueuer) EnqueueAt(context.Context, jobs.Request, time.Time) (string, error) {
	e.calls.Add(1)
	return "", jobs.ErrDuplicateJob
}

func (e *dupJobEnqueuer) CancelByDedupe(context.Context, string) error {
	return nil
}

func TestEnqueueDuplicateJobDoesNotFallBackToSyncRender(t *testing.T) {
	db := memstore.New("preview-dup")
	blobs := officeMemBlobs{"sha-doc": []byte("docx-bytes")}
	meta := officeMetaStub{
		node: NodeDetail{Exists: true, Kind: "file", Name: "report.docx", CurrentVersionNo: 1, BlobHash: "sha-doc", MIMEType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
	}
	eng := &officeEngineStub{}
	enq := &dupJobEnqueuer{}
	svc := New(Deps{
		Handle:     memstore.NewRouter(db, nil).For(OwnerID),
		Engine:     eng,
		Blobs:      blobs,
		Metadata:   meta,
		ACL:        aclStub{caps: []string{"preview", "download"}},
		Enqueuer:   enq,
		RuntimeCfg: shareRenderConfig(`{"conversionStrategy":"external_preferred"}`),
	})

	st, err := svc.TriggerNodeRenderVersion(t.Context(), "sp1", "n1", "u1", false, false, 0)
	if err != nil {
		t.Fatalf("TriggerNodeRenderVersion returned error on ErrDuplicateJob: %v", err)
	}
	if st.Status != api.StatusPending {
		t.Fatalf("expected status=pending when job is already queued, got %q", st.Status)
	}
	if eng.convertCalls != 0 {
		t.Fatalf("expected 0 synchronous ConvertToPDF calls when job is already queued, got %d", eng.convertCalls)
	}
	if enq.calls.Load() != 1 {
		t.Fatalf("expected 1 Enqueue attempt, got %d", enq.calls.Load())
	}
}

type countingSnapshotEngine struct {
	officeEngineStub
	convAtomic   atomic.Int32
	snapAtomic   atomic.Int32
	rasterAtomic atomic.Int32
	convDelay    time.Duration
}

func (e *countingSnapshotEngine) ConvertToPDF(ctx context.Context, req docpreview.ConvertRequest) (docpreview.ConvertResult, error) {
	if e.convDelay > 0 {
		time.Sleep(e.convDelay)
	}
	e.convAtomic.Add(1)
	return e.officeEngineStub.ConvertToPDF(ctx, req)
}

func (e *countingSnapshotEngine) SupportsSpreadsheet(string, string) bool { return true }
func (e *countingSnapshotEngine) InspectSpreadsheetMeta(context.Context, docpreview.SpreadsheetMetaRequest) (docpreview.SpreadsheetMeta, error) {
	return docpreview.SpreadsheetMeta{}, errors.New("should use snapshotter")
}
func (e *countingSnapshotEngine) ReadSpreadsheetRows(context.Context, docpreview.SpreadsheetRowsRequest) (docpreview.SpreadsheetRowsPage, error) {
	return docpreview.SpreadsheetRowsPage{}, errors.New("should use snapshotter")
}
func (e *countingSnapshotEngine) BuildSpreadsheetSnapshot(context.Context, docpreview.SpreadsheetMetaRequest) (*docpreview.SpreadsheetSnapshot, error) {
	e.snapAtomic.Add(1)
	return &docpreview.SpreadsheetSnapshot{
		Version:         1,
		Format:          "xlsx",
		TotalSheets:     1,
		MaxRowsPerSheet: 10000,
		MaxCols:         200,
		Sheets: []docpreview.SpreadsheetSheetSnapshot{
			{
				Info: docpreview.SheetInfo{Index: 0, Name: "Sheet1", RowCount: 2, ColCount: 2},
				Rows: []docpreview.SpreadsheetRow{
					{RowNumber: 1, Cells: []docpreview.SpreadsheetCell{{Col: 0, Value: "Alpha"}, {Col: 1, Value: "100", Formula: "=50+50"}}},
					{RowNumber: 2, Cells: []docpreview.SpreadsheetCell{{Col: 0, Value: "Beta"}, {Col: 1, Value: "200"}}},
				},
			},
		},
	}, nil
}

func (e *countingSnapshotEngine) RasterizePDFPage(ctx context.Context, req docpreview.RasterPageRequest) (docpreview.RasterPageResult, error) {
	e.rasterAtomic.Add(1)
	return e.officeEngineStub.RasterizePDFPage(ctx, req)
}

type syncSafeMemBlobs struct {
	mu   sync.RWMutex
	data map[string][]byte
}

func (m *syncSafeMemBlobs) PutBytes(_ context.Context, data []byte, mimeType, _ string, now int64) (BlobInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := "blob-" + shortHashString(string(data)+mimeType)
	m.data[key] = append([]byte(nil), data...)
	return BlobInfo{SHA256: key, SizeBytes: int64(len(data)), MIMEType: mimeType, CreatedAt: now}, nil
}

func (m *syncSafeMemBlobs) ReadBounded(_ context.Context, sha256 string, _ int64) ([]byte, BlobInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.data[sha256]
	if !ok {
		return nil, BlobInfo{}, api.ErrNotFound
	}
	return append([]byte(nil), b...), BlobInfo{SHA256: sha256, SizeBytes: int64(len(b))}, nil
}

type testHotCacheCall struct {
	done chan struct{}
	val  any
	err  error
}

type testHotCacheNS struct {
	spec     hotcache.Spec
	mu       sync.Mutex
	entries  map[string]any
	inflight map[string]*testHotCacheCall
}

func (n *testHotCacheNS) Get(_ context.Context, key string) (any, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	v, ok := n.entries[key]
	return v, ok
}

func (n *testHotCacheNS) Set(_ context.Context, key string, entry hotcache.Entry) {
	if entry.TTL < 0 || (entry.TTL == 0 && n.spec.DefaultTTL <= 0) {
		return
	}
	n.mu.Lock()
	n.entries[key] = entry.Value
	n.mu.Unlock()
}

func (n *testHotCacheNS) Delete(key string) {
	n.mu.Lock()
	delete(n.entries, key)
	n.mu.Unlock()
}

func (n *testHotCacheNS) Purge() {
	n.mu.Lock()
	clear(n.entries)
	n.mu.Unlock()
}

func (n *testHotCacheNS) GetOrLoad(ctx context.Context, key string, load func(context.Context) (hotcache.Entry, error)) (any, error) {
	n.mu.Lock()
	if v, ok := n.entries[key]; ok {
		n.mu.Unlock()
		return v, nil
	}
	if call, ok := n.inflight[key]; ok {
		n.mu.Unlock()
		<-call.done
		return call.val, call.err
	}
	call := &testHotCacheCall{done: make(chan struct{})}
	n.inflight[key] = call
	n.mu.Unlock()

	entry, err := load(ctx)
	n.mu.Lock()
	call.val = entry.Value
	call.err = err
	if err == nil && (entry.TTL > 0 || (entry.TTL == 0 && n.spec.DefaultTTL > 0)) {
		n.entries[key] = entry.Value
	}
	delete(n.inflight, key)
	close(call.done)
	n.mu.Unlock()
	return entry.Value, err
}

type testHotCacheFactory struct{}

func (testHotCacheFactory) Namespace(spec hotcache.Spec) (hotcache.Namespace, error) {
	return &testHotCacheNS{
		spec:     spec,
		entries:  make(map[string]any),
		inflight: make(map[string]*testHotCacheCall),
	}, nil
}

func TestSingleflightCoalescesConcurrentRenderSpreadsheetAndBaseRaster(t *testing.T) {
	db := memstore.New("preview-sf")
	blobs := &syncSafeMemBlobs{data: map[string][]byte{
		"sha-doc":  []byte("docx-bytes"),
		"sha-xlsx": []byte("xlsx-bytes"),
	}}
	eng := &countingSnapshotEngine{
		officeEngineStub: officeEngineStub{rasterAvailable: true},
		convDelay:        15 * time.Millisecond,
	}
	svc := New(Deps{
		Handle:     memstore.NewRouter(db, nil).For(OwnerID),
		Engine:     eng,
		Blobs:      blobs,
		Cache:      testHotCacheFactory{},
		RuntimeCfg: shareRenderConfig(`{"conversionStrategy":"external_preferred"}`),
	})

	// 1. 8 concurrent RenderBlob calls coalesce into 1 conversion via singleflight.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.RenderBlob(t.Context(), "sha-doc", "deck.docx", "", false); err != nil {
				t.Errorf("concurrent RenderBlob failed: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := eng.convAtomic.Load(); got != 1 {
		t.Fatalf("expected singleflight to coalesce 8 concurrent renders into 1 conversion, got %d", got)
	}

	// 2. Repeated spreadsheet meta + rows + search reuse L2 CAS snapshot (BuildSpreadsheetSnapshot called ONCE).
	if _, err := svc.GetBlobSpreadsheetMeta(t.Context(), "sha-xlsx", "budget.xlsx", "", false); err != nil {
		t.Fatalf("GetBlobSpreadsheetMeta: %v", err)
	}
	page, err := svc.GetBlobSpreadsheetRows(t.Context(), "sha-xlsx", "budget.xlsx", "", 0, 0, 50, "alpha", 0, true, true)
	if err != nil || page.MatchedRows != 1 || page.Rows[0].Cells[1].Formula != "" {
		t.Fatalf("unexpected cached spreadsheet query: err=%v page=%+v", err, page)
	}
	if _, err := svc.GetBlobSpreadsheetRows(t.Context(), "sha-xlsx", "budget.xlsx", "", 0, 0, 50, "beta", -1, false, false); err != nil {
		t.Fatalf("second spreadsheet query: %v", err)
	}
	if got := eng.snapAtomic.Load(); got != 1 {
		t.Fatalf("expected 1 BuildSpreadsheetSnapshot call across meta + 2 queries, got %d", got)
	}

	// 3. Base raster page PNG cached in CAS so 2 users with different watermark text invoke RasterizePDFPage only ONCE.
	p1, _, wm1, err := svc.GetBlobPreviewPage(t.Context(), "sha-doc", "deck.docx", "", 1, "UserA", true, "image")
	if err != nil || !wm1 || len(p1) == 0 {
		t.Fatalf("first raster page failed: err=%v wm=%v len=%d", err, wm1, len(p1))
	}
	p2, _, wm2, err := svc.GetBlobPreviewPage(t.Context(), "sha-doc", "deck.docx", "", 1, "UserB", true, "image")
	if err != nil || !wm2 || len(p2) == 0 {
		t.Fatalf("second raster page failed: err=%v wm=%v len=%d", err, wm2, len(p2))
	}
	if got := eng.rasterAtomic.Load(); got != 1 {
		t.Fatalf("expected cached base raster PNG to invoke RasterizePDFPage once across 2 users, got %d", got)
	}
}

func TestTieredDeliveryModeAndRangeDocumentFailClosedNegativeControl(t *testing.T) {
	db := memstore.New("preview-tiered")
	blobs := &syncSafeMemBlobs{data: map[string][]byte{"sha-doc": []byte("docx-bytes")}}
	meta := officeMetaStub{
		node: NodeDetail{Exists: true, Kind: "file", Name: "guide.docx", CurrentVersionNo: 1, BlobHash: "sha-doc"},
		wmOn: true,
	}
	eng := &officeEngineStub{}

	// Case A: tiered mode + CanDownload=true -> deliveryMode=pdf_range & HTTP 206 byte-range read succeeds.
	svcTiered := New(Deps{
		Handle:     memstore.NewRouter(db, nil).For(OwnerID),
		Engine:     eng,
		Blobs:      blobs,
		Metadata:   meta,
		Watermarks: noopWatermarks{},
		ACL:        aclStub{caps: []string{"preview", "download"}},
		RuntimeCfg: shareRenderConfig(`{"conversionStrategy":"external_preferred","watermarkDeliveryMode":"tiered"}`),
	})
	st, err := svcTiered.GetNodePreviewStatusVersion(t.Context(), "sp1", "n1", "u1", false, 0)
	if err != nil || st.DeliveryMode != docpreview.DeliveryModePDFRange {
		t.Fatalf("expected pdf_range in tiered mode for downloadable user, got st=%+v err=%v", st, err)
	}
	s0, s5 := int64(0), int64(4)
	stream, err := svcTiered.OpenNodePreviewDocumentRange(t.Context(), "sp1", "n1", "u1", false, 0, &s0, &s5)
	if err != nil {
		t.Fatalf("OpenNodePreviewDocumentRange failed: %v", err)
	}
	part, _ := io.ReadAll(stream.Body)
	_ = stream.Body.Close()
	if !stream.Partial || string(part) != "%PDF-" {
		t.Fatalf("expected partial range bytes %%PDF-, got partial=%v body=%q range=%q", stream.Partial, string(part), stream.ContentRange)
	}

	// Case B (Negative control): preview_only (no download cap) -> paged_pdf & preview/document fails closed with ErrForbidden.
	svcPreviewOnly := New(Deps{
		Handle:     memstore.NewRouter(db, nil).For(OwnerID),
		Engine:     eng,
		Blobs:      blobs,
		Metadata:   meta,
		Watermarks: noopWatermarks{},
		ACL:        aclStub{caps: []string{"preview"}},
		RuntimeCfg: shareRenderConfig(`{"conversionStrategy":"external_preferred","watermarkDeliveryMode":"tiered"}`),
	})
	stPO, err := svcPreviewOnly.GetNodePreviewStatusVersion(t.Context(), "sp1", "n1", "u2", false, 0)
	if err != nil || stPO.DeliveryMode != docpreview.DeliveryModePagedPDF {
		t.Fatalf("expected paged_pdf for preview_only user, got st=%+v err=%v", stPO, err)
	}
	if _, err := svcPreviewOnly.OpenNodePreviewDocumentRange(t.Context(), "sp1", "n1", "u2", false, 0, nil, nil); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden on preview/document for preview_only user, got %v", err)
	}

	// Case C (Negative control): server_always mode -> paged_pdf & preview/document fails closed with ErrForbidden.
	svcStrict := New(Deps{
		Handle:     memstore.NewRouter(db, nil).For(OwnerID),
		Engine:     eng,
		Blobs:      blobs,
		Metadata:   meta,
		Watermarks: noopWatermarks{},
		ACL:        aclStub{caps: []string{"preview", "download"}},
		RuntimeCfg: shareRenderConfig(`{"watermarkDeliveryMode":"server_always"}`),
	})
	stStrict, err := svcStrict.GetNodePreviewStatusVersion(t.Context(), "sp1", "n1", "u1", false, 0)
	if err != nil || stStrict.DeliveryMode != docpreview.DeliveryModePagedPDF {
		t.Fatalf("expected paged_pdf in server_always mode, got st=%+v err=%v", stStrict, err)
	}
	if _, err := svcStrict.OpenNodePreviewDocumentRange(t.Context(), "sp1", "n1", "u1", false, 0, nil, nil); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden on preview/document in server_always mode, got %v", err)
	}
}
