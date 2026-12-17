package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
)

type pageMetadata struct{ on bool }

func (m pageMetadata) GetNodeDetail(context.Context, string, string) (NodeDetail, error) {
	return NodeDetail{Exists: true, Kind: "file", Name: "guide.pdf", MIMEType: "application/pdf", BlobHash: "hash"}, nil
}
func (m pageMetadata) GetSpaceBrief(context.Context, string) (SpaceBrief, error) {
	return SpaceBrief{Exists: true, Name: "Docs", WatermarkEnabled: m.on, WatermarkTemplate: "{{ip}}"}, nil
}

type pageBlobs struct{ BlobStore }

func (pageBlobs) ReadBounded(context.Context, string, int64) ([]byte, BlobInfo, error) {
	return []byte("source"), BlobInfo{}, nil
}

type pageEngine struct {
	docpreview.Engine
	text string
}

func (e *pageEngine) ExtractPagePDF(context.Context, []byte, int) ([]byte, error) {
	return []byte("page"), nil
}
func (e *pageEngine) WatermarkPDF(_ context.Context, r docpreview.WatermarkRequest) ([]byte, error) {
	e.text = r.Text
	return []byte("marked"), nil
}

type pageWatermarks struct{ t *testing.T }

func (r pageWatermarks) RenderViewerWatermark(_ context.Context, template, space, file, id string, uid int64, ip string, now time.Time) string {
	if template != "{{ip}}" || space != "Docs" || file != "guide.pdf" || id != "employee" || uid != 7 || ip != "192.0.2.3" || now.IsZero() {
		r.t.Fatalf("watermark input = %q %q %q %q %d %q %v", template, space, file, id, uid, ip, now)
	}
	return "owner-rendered label"
}
func TestPreviewPageUsesSpaceWatermarkProjection(t *testing.T) {
	actor := api.WatermarkActor{AccountID: "employee", UID: 7, ClientIP: "192.0.2.3"}
	for _, enabled := range []bool{false, true} {
		e := &pageEngine{}
		svc := New(Deps{Engine: e, Metadata: pageMetadata{enabled}, Blobs: pageBlobs{}, Watermarks: pageWatermarks{t}})
		got, on, err := svc.GetNodePreviewPage(t.Context(), "space", "file", actor, true, 1)
		if err != nil || on != enabled {
			t.Fatalf("on=%v err=%v", on, err)
		}
		if enabled && (string(got) != "marked" || e.text != "owner-rendered label") {
			t.Fatal(string(got), e.text)
		}
		if !enabled && (string(got) != "page" || e.text != "") {
			t.Fatal(string(got), e.text)
		}
	}
}

type fixedClock struct{ t time.Time }

func (f fixedClock) Now() time.Time { return f.t }

func TestPreviewArtifactEvictionAndPurgeCleanup(t *testing.T) {
	db := memstore.New("preview-evict")
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	svc := New(Deps{
		Handle:     memstore.NewRouter(db, nil).For(OwnerID),
		Clock:      clock.Source(fixedClock{t: now}),
		RuntimeCfg: shareRenderConfig(`{"artifactRetentionDays":30,"artifactMaxBytes":150}`),
	})
	ctx := t.Context()

	oldMS := now.Add(-40 * 24 * time.Hour).UnixMilli()
	midMS := now.Add(-5 * 24 * time.Hour).UnixMilli()
	newMS := now.Add(-1 * time.Hour).UnixMilli()

	for _, doc := range []artifactDoc{
		{SourceSHA256: "expired", Status: api.StatusReady, PDFBlobHash: "p1", ArtifactSizeBytes: 50, LastAccessedAt: oldMS, UpdatedAt: oldMS},
		{SourceSHA256: "older-lru", Status: api.StatusReady, PDFBlobHash: "p2", ArtifactSizeBytes: 100, LastAccessedAt: midMS, UpdatedAt: midMS},
		{SourceSHA256: "fresh", Status: api.StatusReady, PDFBlobHash: "p3", ArtifactSizeBytes: 100, LastAccessedAt: newMS, UpdatedAt: newMS},
	} {
		if err := svc.upsertArtifact(ctx, doc); err != nil {
			t.Fatal(err)
		}
	}

	evicted, err := svc.EvictStaleArtifacts(ctx)
	if err != nil || evicted != 2 {
		t.Fatalf("EvictStaleArtifacts = %d, %v; want 2 (expired + older-lru)", evicted, err)
	}
	refs, err := svc.ReferencedBlobHashes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := refs["p3"]; !ok || len(refs) != 1 {
		t.Fatalf("remaining refs = %v; want only p3", refs)
	}
	if err := svc.PurgeBySourceSHA(ctx, "fresh"); err != nil {
		t.Fatal(err)
	}
	refs2, err := svc.ReferencedBlobHashes(ctx)
	if err != nil || len(refs2) != 0 {
		t.Fatalf("refs after purge = %v, %v; want empty", refs2, err)
	}
}

func TestPreviewFailClosedOnWatermarkError(t *testing.T) {
	failEngine := &sharePDFEngine{err: errors.New("pdfcpu failed")}
	// Default (failClosedOnWatermarkError=true) rejects non-shared preview when watermark fails.
	svcClosed := New(Deps{Engine: failEngine, Blobs: pageBlobs{}, RuntimeCfg: shareRenderConfig(`{}`)})
	if _, err := svcClosed.Render(t.Context(), docpreview.RenderInput{
		Filename: "doc.pdf", MIMEType: "application/pdf", WatermarkText: "Alice", EnforceWatermarkPolicy: false,
	}); err == nil {
		t.Fatal("expected fail-closed error when failClosedOnWatermarkError is true")
	}
	// Explicit opt-out (failClosedOnWatermarkError=false) permits fallback for non-shared previews.
	svcOpen := New(Deps{Engine: failEngine, Blobs: pageBlobs{}, RuntimeCfg: shareRenderConfig(`{"failClosedOnWatermarkError":false}`)})
	out, err := svcOpen.Render(t.Context(), docpreview.RenderInput{
		Filename: "doc.pdf", MIMEType: "application/pdf", WatermarkText: "Alice", EnforceWatermarkPolicy: false,
	})
	if err != nil || out.Watermarked || !out.UseOriginalPDF {
		t.Fatalf("open fallback = %+v, %v; want UseOriginalPDF=true Watermarked=false", out, err)
	}
	if out.Body != nil {
		_ = out.Body.Close()
	}
}

func TestRenderImageWatermarkDisabledUsesOriginal(t *testing.T) {
	// Even when global watermarkEnabled=true and WatermarkText is set,
	// if imageWatermarkEnabled=false a PNG image must stream original bytes (UseOriginalPDF=true)
	// instead of returning 503 ErrUnsupported.
	svc := New(Deps{
		Engine:     &sharePDFEngine{},
		Blobs:      pageBlobs{},
		RuntimeCfg: shareRenderConfig(`{"watermarkEnabled":true,"imageWatermarkEnabled":false}`),
	})
	out, err := svc.Render(t.Context(), docpreview.RenderInput{
		Filename:      "screenshot.png",
		MIMEType:      "image/png",
		WatermarkText: "Alice · 127.0.0.1",
	})
	if err != nil {
		t.Fatalf("Render(image with imageWatermarkEnabled=false) returned error: %v", err)
	}
	if !out.UseOriginalPDF || out.Watermarked {
		t.Fatalf("got %+v; want UseOriginalPDF=true, Watermarked=false", out)
	}
	if out.Body != nil {
		_ = out.Body.Close()
	}
}
