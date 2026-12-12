package store

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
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

	// Viewer with history_view gets historical version's blob status.
	svcAllowed := New(Deps{
		Handle:   memstore.NewRouter(db, nil).For(OwnerID),
		Engine:   &officeEngineStub{},
		Blobs:    blobs,
		Metadata: meta,
		ACL:      aclStub{caps: []string{"preview", "history_view"}},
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
		RuntimeCfg:  shareRenderConfig(`{"secureRasterMode":"sensitivity_driven","secureRasterFallbackPolicy":"fail_closed"}`),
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
		RuntimeCfg:  shareRenderConfig(`{"secureRasterMode":"sensitivity_driven","secureRasterFallbackPolicy":"fail_closed"}`),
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
		RuntimeCfg:  shareRenderConfig(`{"secureRasterMode":"sensitivity_driven","secureRasterFallbackPolicy":"fallback_watermarked_pdf"}`),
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
		RuntimeCfg: shareRenderConfig(`{"disabledFormats":"wps"}`),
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
