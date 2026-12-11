package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/internal/config"
)

type multiNSConfig map[string]string

func (m multiNSConfig) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	v, ok := m[ns]
	if !ok {
		return nil, 0, false, nil
	}
	return []byte(v), 1, true, nil
}

type capturingDispatcher struct {
	events []domainevents.Event
}

func (d *capturingDispatcher) Publish(_ context.Context, evt domainevents.Event) error {
	d.events = append(d.events, evt.Clone())
	return nil
}

type fullFakeEngine struct {
	docpreview.Engine
	lastWM        docpreview.WatermarkRequest
	lastImgWM     docpreview.ImageWatermarkRequest
	lastExtProbe  docpreview.RuntimeSettings
	lastOCRProbe  docpreview.OCRRuntimeSettings
	extProbeRes   docpreview.ProbeResult
	extProbeErr   error
	ocrProbeRes   docpreview.OCRProbeResult
	ocrProbeErr   error
	ocrCalls      int
	ocrRes        docpreview.OCRResult
	ocrErr        error
	imgWMErr      error
	thumbData     []byte
}

func (e *fullFakeEngine) SupportsConvert(mimeType, filename string) bool {
	return isPDF(mimeType, filename)
}
func (e *fullFakeEngine) PageCount(context.Context, []byte) (int, error) { return 2, nil }
func (e *fullFakeEngine) ExtractPagePDF(context.Context, []byte, int) ([]byte, error) {
	return []byte("page-1"), nil
}
func (e *fullFakeEngine) WatermarkPDF(_ context.Context, req docpreview.WatermarkRequest) ([]byte, error) {
	e.lastWM = req
	return []byte("watermarked-page"), nil
}
func (e *fullFakeEngine) GenerateThumbnail(context.Context, docpreview.ThumbnailRequest) (docpreview.ThumbnailResult, error) {
	if len(e.thumbData) > 0 {
		return docpreview.ThumbnailResult{Data: e.thumbData, MIMEType: "image/png", Width: 64, Height: 64}, nil
	}
	return docpreview.ThumbnailResult{Data: []byte("thumb-png"), MIMEType: "image/png", Width: 64, Height: 64}, nil
}
func (e *fullFakeEngine) ProbeExternal(_ context.Context, cfg docpreview.RuntimeSettings) (docpreview.ProbeResult, error) {
	e.lastExtProbe = cfg
	return e.extProbeRes, e.extProbeErr
}
func (e *fullFakeEngine) ExtractTextWithOCR(_ context.Context, _ []byte, _, _ string) (docpreview.OCRResult, error) {
	e.ocrCalls++
	return e.ocrRes, e.ocrErr
}
func (e *fullFakeEngine) ProbeOCR(_ context.Context, cfg docpreview.OCRRuntimeSettings) (docpreview.OCRProbeResult, error) {
	e.lastOCRProbe = cfg
	return e.ocrProbeRes, e.ocrProbeErr
}
func (e *fullFakeEngine) SupportsImageWatermark(string, string) bool { return true }
func (e *fullFakeEngine) WatermarkImage(_ context.Context, req docpreview.ImageWatermarkRequest) (docpreview.ImageWatermarkResult, error) {
	e.lastImgWM = req
	if e.imgWMErr != nil {
		return docpreview.ImageWatermarkResult{}, e.imgWMErr
	}
	return docpreview.ImageWatermarkResult{Data: req.Data, MIMEType: "image/png"}, nil
}

type memBlobs struct {
	data map[string][]byte
	seq  int
}

func (b *memBlobs) PutBytes(_ context.Context, data []byte, mimeType, _ string, now int64) (BlobInfo, error) {
	if b.data == nil {
		b.data = make(map[string][]byte)
	}
	b.seq++
	sha := "blob-" + string(rune('a'+b.seq))
	b.data[sha] = append([]byte(nil), data...)
	return BlobInfo{SHA256: sha, SizeBytes: int64(len(data)), MIMEType: mimeType, CreatedAt: now}, nil
}

func (b *memBlobs) ReadBounded(_ context.Context, sha256 string, _ int64) ([]byte, BlobInfo, error) {
	raw, ok := b.data[sha256]
	if !ok {
		return []byte("source-bytes"), BlobInfo{SHA256: sha256, SizeBytes: 12, MIMEType: "application/pdf"}, nil
	}
	return raw, BlobInfo{SHA256: sha256, SizeBytes: int64(len(raw))}, nil
}

type nodeMetaStub struct {
	node NodeDetail
}

func (m nodeMetaStub) GetNodeDetail(context.Context, string, string) (NodeDetail, error) {
	return m.node, nil
}
func (m nodeMetaStub) GetSpaceBrief(context.Context, string) (SpaceBrief, error) {
	return SpaceBrief{Exists: true, Name: "Docs", WatermarkEnabled: true, WatermarkTemplate: "{{ip}}"}, nil
}

func TestGetNodePreviewPagePassesWatermarkTiledFlag(t *testing.T) {
	actor := api.WatermarkActor{AccountID: "employee", UID: 7, ClientIP: "192.0.2.3"}
	for _, tiled := range []bool{true, false} {
		eng := &fullFakeEngine{}
		cfgJSON := `{"watermarkEnabled":true,"watermarkTiled":false}`
		if tiled {
			cfgJSON = `{"watermarkEnabled":true,"watermarkTiled":true}`
		}
		svc := New(Deps{
			Engine:     eng,
			Metadata:   pageMetadata{on: true},
			Blobs:      pageBlobs{},
			Watermarks: pageWatermarks{t},
			RuntimeCfg: multiNSConfig{cfgpkg.Namespace: cfgJSON},
		})
		_, wm, err := svc.GetNodePreviewPage(t.Context(), "sp1", "nd1", actor, true, 1)
		if err != nil || !wm {
			t.Fatalf("tiled=%v: err=%v wm=%v", tiled, err, wm)
		}
		if eng.lastWM.Tiled != tiled {
			t.Fatalf("WatermarkRequest.Tiled = %v; want %v", eng.lastWM.Tiled, tiled)
		}
	}
}

func TestOCRArtifactCachingAndEventEmission(t *testing.T) {
	db := memstore.New("preview-ocr-cache")
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	eng := &fullFakeEngine{
		ocrRes: docpreview.OCRResult{
			Text:           "发票编号 INV-42",
			Engine:         "http",
			PagesProcessed: 1,
			UsedOCR:        true,
		},
	}
	disp := &capturingDispatcher{}
	blobs := &memBlobs{data: map[string][]byte{"sha-img": []byte("fake-png")}}
	meta := nodeMetaStub{
		node: NodeDetail{
			Exists:   true,
			SpaceID:  "sp-finance",
			NodeID:   "nd-invoice",
			Kind:     "file",
			Name:     "invoice.png",
			MIMEType: "image/png",
			BlobHash: "sha-img",
		},
	}
	svc := New(Deps{
		Handle:   memstore.NewRouter(db, nil).For(OwnerID),
		Engine:   eng,
		Blobs:    blobs,
		Metadata: meta,
		Events:   disp,
		Clock:    clock.Source(fixedClock{t: now}),
		RuntimeCfg: multiNSConfig{
			cfgpkg.Namespace:    `{"enabled":true}`,
			cfgpkg.OCRNamespace: `{"enabled":true,"driver":"http","endpoint":"http://ocr.internal/ocr","autoIndexImages":true}`,
		},
	})

	// 1. TriggerNodeRender executes OCR, persists fields on preview_artifacts, and emits preview.ocr_completed.
	st, err := svc.TriggerNodeRender(t.Context(), "sp-finance", "nd-invoice", "u1", true, false)
	if err != nil {
		t.Fatalf("TriggerNodeRender err: %v", err)
	}
	if st.Status != api.StatusReady || st.OCRStatus != "done" || st.OCREngine != "http" || st.OCRUpdatedAt != now.UnixMilli() {
		t.Fatalf("unexpected artifact status: %+v", st)
	}
	if eng.ocrCalls != 1 {
		t.Fatalf("expected 1 OCR call, got %d", eng.ocrCalls)
	}

	art, found, err := svc.getArtifact(t.Context(), "sha-img")
	if err != nil || !found {
		t.Fatalf("artifact not persisted: found=%v err=%v", found, err)
	}
	if art.OCRText != "发票编号 INV-42" || art.OCRStatus != "done" || art.OCREngine != "http" || art.OCRUpdatedAt != now.UnixMilli() {
		t.Fatalf("unexpected persisted artifact OCR fields: %+v", art)
	}
	if len(disp.events) != 1 {
		t.Fatalf("expected 1 domain event, got %d", len(disp.events))
	}
	ev := disp.events[0]
	if ev.Type != "preview.ocr_completed" || ev.SpaceID != "sp-finance" || ev.NodeID != "nd-invoice" {
		t.Fatalf("unexpected event header: %+v", ev)
	}
	if ev.Payload["spaceId"] != "sp-finance" || ev.Payload["nodeId"] != "nd-invoice" ||
		ev.Payload["sourceSha256"] != "sha-img" || ev.Payload["engine"] != "http" || ev.Payload["chars"] != 11 {
		t.Fatalf("unexpected event payload: %+v", ev.Payload)
	}

	// 2. Subsequent render without force skips duplicate OCR and duplicate event.
	st2, err := svc.TriggerNodeRender(t.Context(), "sp-finance", "nd-invoice", "u1", true, false)
	if err != nil || st2.OCRStatus != "done" {
		t.Fatalf("second TriggerNodeRender failed: st=%+v err=%v", st2, err)
	}
	if eng.ocrCalls != 1 || len(disp.events) != 1 {
		t.Fatalf("expected cached OCR without re-execution: ocrCalls=%d events=%d", eng.ocrCalls, len(disp.events))
	}

	// 3. Background preview.render job carries spaceId/nodeId into preview.ocr_completed event.
	blobs.data["sha-pdf"] = []byte("%PDF-1.4")
	payload, err := json.Marshal(renderJobPayload{
		SHA256:   "sha-pdf",
		Filename: "scan.pdf",
		MIMEType: "application/pdf",
		SpaceID:  "sp-legal",
		NodeID:   "nd-contract",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.HandleRenderJob(t.Context(), payload); err != nil {
		t.Fatalf("HandleRenderJob err: %v", err)
	}
	if len(disp.events) != 2 {
		t.Fatalf("expected 2nd event after background job, got %d", len(disp.events))
	}
	ev2 := disp.events[1]
	if ev2.Type != "preview.ocr_completed" || ev2.Payload["spaceId"] != "sp-legal" || ev2.Payload["nodeId"] != "nd-contract" || ev2.Payload["sourceSha256"] != "sha-pdf" {
		t.Fatalf("unexpected background OCR event: %+v", ev2)
	}

	// 4. Already-ready artifact without prior OCR gets backfilled when OCR is enabled.
	blobs.data["sha-backfill"] = []byte("fake-scan-png")
	if err := svc.upsertArtifact(t.Context(), artifactDoc{
		SourceSHA256:  "sha-backfill",
		Status:        api.StatusReady,
		ThumbBlobHash: "thumb-old",
		UpdatedAt:     now.Add(-time.Hour).UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}
	stBackfill, err := svc.RenderBlob(t.Context(), "sha-backfill", "old-scan.png", "image/png", false)
	if err != nil {
		t.Fatalf("backfill RenderBlob err: %v", err)
	}
	if stBackfill.OCRStatus != "done" || stBackfill.ThumbBlobHash != "thumb-old" {
		t.Fatalf("expected OCR backfill preserving existing thumbnail, got %+v", stBackfill)
	}
	if len(disp.events) != 3 {
		t.Fatalf("expected 3rd event after OCR backfill, got %d", len(disp.events))
	}

	// 5. OCR failure persists ocrStatus="failed" without failing preview rendering or emitting completion event.
	eng.ocrErr = errors.New("ocr backend timeout")
	blobs.data["sha-fail"] = []byte("%PDF-1.4")
	stFail, err := svc.RenderBlob(t.Context(), "sha-fail", "broken.pdf", "application/pdf", false)
	if err != nil {
		t.Fatalf("OCR failure must not fail preview render: %v", err)
	}
	if stFail.Status != api.StatusReady || stFail.OCRStatus != "failed" {
		t.Fatalf("expected ready preview with failed ocrStatus, got %+v", stFail)
	}
	if len(disp.events) != 3 {
		t.Fatalf("failed OCR must not emit preview.ocr_completed, got %d events", len(disp.events))
	}
}

func TestAdminStatusAndProbesAndWatermarkSample(t *testing.T) {
	db := memstore.New("preview-admin")
	eng := &fullFakeEngine{
		extProbeRes: docpreview.ProbeResult{Configured: true, Healthy: true, StatusCode: 200, LatencyMs: 14, Version: "8.12", Message: "up"},
		ocrProbeRes: docpreview.OCRProbeResult{Driver: "http", Healthy: true, LatencyMs: 22, SampleOut: "OK", Message: "ok"},
	}
	svc := New(Deps{
		Handle: memstore.NewRouter(db, nil).For(OwnerID),
		Engine: eng,
		RuntimeCfg: multiNSConfig{
			cfgpkg.Namespace: `{
				"enabled": true,
				"externalServiceUrl": "http://gotenberg:3000/",
				"externalServiceToken": "saved-gotenberg-secret",
				"enableExternalFallback": true,
				"cjkFontPath": "/usr/share/fonts/noto.ttf",
				"watermarkEnabled": true,
				"watermarkTiled": false,
				"watermarkOpacity": 0.35,
				"watermarkRotation": -25,
				"watermarkFontSize": 28
			}`,
			cfgpkg.OCRNamespace: `{
				"enabled": true,
				"driver": "http",
				"endpoint": "http://ocr:8080/recognize",
				"apiToken": "saved-ocr-secret",
				"acceptsPdf": true,
				"languages": "chi_sim+eng"
			}`,
		},
	})
	ctx := t.Context()
	if err := svc.upsertArtifact(ctx, artifactDoc{SourceSHA256: "a1", Status: api.StatusReady, ArtifactSizeBytes: 1200, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := svc.upsertArtifact(ctx, artifactDoc{SourceSHA256: "a2", Status: api.StatusReady, ArtifactSizeBytes: 800, UpdatedAt: 2}); err != nil {
		t.Fatal(err)
	}

	// 1. Admin status.
	status, err := svc.GetAdminStatus(ctx)
	if err != nil {
		t.Fatalf("GetAdminStatus err: %v", err)
	}
	if !status.Enabled || !status.ExternalConfigured || !status.ExternalEnabled || status.ExternalURL != "http://gotenberg:3000" ||
		!status.CJKFontConfigured || !status.WatermarkEnabled || status.WatermarkTiled || status.WatermarkOpacity != 0.35 ||
		status.WatermarkRotation != -25 || status.WatermarkFontSize != 28 || !status.OCREnabled || status.OCRDriver != "http" ||
		status.ArtifactCount != 2 || status.ArtifactTotalBytes != 2000 {
		t.Fatalf("unexpected AdminPreviewStatus: %+v", status)
	}

	// 2. External probe inherits saved token when candidate token is blank.
	extRes, err := svc.ProbeExternal(ctx, api.ProbeExternalInput{
		ExternalServiceURL:   "http://gotenberg-candidate:3000/",
		AllowedInternalCIDRs: []string{"10.0.0.0/8"},
	})
	if err != nil || !extRes.Healthy || extRes.Version != "8.12" {
		t.Fatalf("ProbeExternal = %+v, %v", extRes, err)
	}
	if eng.lastExtProbe.ExternalServiceURL != "http://gotenberg-candidate:3000" || eng.lastExtProbe.ExternalServiceToken != "saved-gotenberg-secret" {
		t.Fatalf("expected inherited saved token, got %+v", eng.lastExtProbe)
	}

	// 3. OCR probe inherits saved apiToken when blank and supports explicit acceptsPdf override.
	acceptsFalse := false
	ocrRes, err := svc.ProbeOCR(ctx, api.ProbeOCRInput{
		Endpoint:   "http://ocr-candidate:8080/v2",
		AcceptsPDF: &acceptsFalse,
	})
	if err != nil || !ocrRes.Healthy || ocrRes.SampleOut != "OK" {
		t.Fatalf("ProbeOCR = %+v, %v", ocrRes, err)
	}
	if eng.lastOCRProbe.Endpoint != "http://ocr-candidate:8080/v2" || eng.lastOCRProbe.APIToken != "saved-ocr-secret" || eng.lastOCRProbe.AcceptsPDF {
		t.Fatalf("expected inherited OCR apiToken and acceptsPdf=false override, got %+v", eng.lastOCRProbe)
	}

	// 4. Watermark sample falls back to saved settings when omitted.
	sample1, err := svc.GenerateWatermarkSample(ctx, api.WatermarkSampleInput{})
	if err != nil {
		t.Fatalf("GenerateWatermarkSample default err: %v", err)
	}
	if sample1.MIMEType != "image/png" || sample1.Width != 640 || sample1.Height != 360 || sample1.Text != watermarkSampleDefaultText {
		t.Fatalf("unexpected sample1 metadata: %+v", sample1)
	}
	decoded, err := png.Decode(bytes.NewReader(sample1.PNGBytes))
	if err != nil {
		t.Fatalf("sample1 is not a valid PNG: %v", err)
	}
	if decoded.Bounds() != image.Rect(0, 0, 640, 360) {
		t.Fatalf("unexpected sample PNG bounds: %v", decoded.Bounds())
	}
	if eng.lastImgWM.Opacity != 0.35 || eng.lastImgWM.Rotation != -25 || eng.lastImgWM.FontSize != 28 || eng.lastImgWM.Tiled {
		t.Fatalf("expected saved watermark settings fallback, got %+v", eng.lastImgWM)
	}

	// 5. Watermark sample applies candidate overrides and rejects invalid bounds.
	op := 0.5
	rot := -45
	fs := 32
	tiled := true
	sample2, err := svc.GenerateWatermarkSample(ctx, api.WatermarkSampleInput{
		Text:     "Alice | 10.0.0.5",
		Opacity:  &op,
		Rotation: &rot,
		FontSize: &fs,
		Tiled:    &tiled,
	})
	if err != nil || sample2.Text != "Alice | 10.0.0.5" {
		t.Fatalf("sample2 failed: %+v, %v", sample2, err)
	}
	if eng.lastImgWM.Opacity != 0.5 || eng.lastImgWM.Rotation != -45 || eng.lastImgWM.FontSize != 32 || !eng.lastImgWM.Tiled {
		t.Fatalf("candidate watermark overrides not applied: %+v", eng.lastImgWM)
	}

	badOpacity := 1.5
	if _, err := svc.GenerateWatermarkSample(ctx, api.WatermarkSampleInput{Opacity: &badOpacity}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bad opacity, got %v", err)
	}
}
