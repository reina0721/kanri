package store

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

type shareRenderConfig string

func (c shareRenderConfig) GetRaw(context.Context, string) ([]byte, int64, bool, error) {
	return []byte(c), 1, true, nil
}

type sharePDFEngine struct {
	docpreview.Engine
	marked []byte
	err    error
}

func (*sharePDFEngine) SupportsConvert(string, string) bool            { return true }
func (*sharePDFEngine) PageCount(context.Context, []byte) (int, error) { return 1, nil }
func (e *sharePDFEngine) WatermarkPDF(context.Context, docpreview.WatermarkRequest) ([]byte, error) {
	return e.marked, e.err
}
func (*sharePDFEngine) SupportsImageWatermark(string, string) bool { return true }
func (e *sharePDFEngine) WatermarkImage(context.Context, docpreview.ImageWatermarkRequest) (docpreview.ImageWatermarkResult, error) {
	if e.err != nil {
		return docpreview.ImageWatermarkResult{}, e.err
	}
	return docpreview.ImageWatermarkResult{Data: e.marked, MIMEType: "image/png"}, nil
}

func TestShareRenderEnforcesEffectiveWatermark(t *testing.T) {
	for _, tc := range []struct {
		name, config, text string
		engine             *sharePDFEngine
		original, denied   bool
	}{
		{"no space mark", "{}", "", nil, true, false},
		{"physical marks disabled", `{"watermarkEnabled":false}`, "recipient", nil, true, false},
		{"converter disabled", `{"enabled":false}`, "recipient", nil, false, true},
		{"marking error", "{}", "recipient", &sharePDFEngine{err: errors.New("render failed")}, false, true},
		{"missing marked PDF", "{}", "recipient", &sharePDFEngine{}, false, true},
		{"marked PDF", "{}", "recipient", &sharePDFEngine{marked: []byte("marked PDF")}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := New(Deps{Engine: tc.engine, Blobs: pageBlobs{}, RuntimeCfg: shareRenderConfig(tc.config)})
			out, err := svc.Render(t.Context(), docpreview.RenderInput{Filename: "guide.pdf", MIMEType: "application/pdf", WatermarkText: tc.text, EnforceWatermarkPolicy: true})
			if (err != nil) != tc.denied || out.UseOriginalPDF != tc.original || (out.Body == nil) != (tc.denied || tc.original) {
				t.Fatalf("err=%v original=%v body=%v", err, out.UseOriginalPDF, out.Body != nil)
			}
			if out.Body != nil {
				defer out.Body.Close()
				b, err := io.ReadAll(out.Body)
				if err != nil || !out.Watermarked || string(b) != "marked PDF" {
					t.Fatal("incorrect protected stream")
				}
			}
		})
	}
}

func TestImagePreviewAndDownloadWatermarkEnforcement(t *testing.T) {
	svc := New(Deps{
		Engine:     &sharePDFEngine{marked: []byte("marked-png-bytes")},
		Blobs:      pageBlobs{},
		RuntimeCfg: shareRenderConfig(`{"watermarkEnabled":true,"imageWatermarkEnabled":true,"watermarkTiled":true}`),
	})
	out, err := svc.Render(t.Context(), docpreview.RenderInput{
		Filename:               "arch.png",
		MIMEType:               "image/png",
		WatermarkText:          "alice@corp",
		EnforceWatermarkPolicy: true,
		ForDownload:            true,
	})
	if err != nil || !out.Watermarked || out.MIMEType != "image/png" || out.Body == nil {
		t.Fatalf("expected watermarked png output, out=%+v err=%v", out, err)
	}
	_ = out.Body.Close() // Test cleanup.

	// Image watermarking disabled by admin permits original stream explicitly.
	svcOff := New(Deps{
		Engine:     &sharePDFEngine{marked: []byte("marked-png-bytes")},
		Blobs:      pageBlobs{},
		RuntimeCfg: shareRenderConfig(`{"watermarkEnabled":true,"imageWatermarkEnabled":false}`),
	})
	outOff, err := svcOff.Render(t.Context(), docpreview.RenderInput{
		Filename:               "arch.png",
		MIMEType:               "image/png",
		WatermarkText:          "alice@corp",
		EnforceWatermarkPolicy: true,
	})
	if err != nil || !outOff.UseOriginalPDF || outOff.Body != nil {
		t.Fatalf("expected original passthrough when imageWatermarkEnabled=false, out=%+v err=%v", outOff, err)
	}

	// Failing image watermarker must fail closed.
	svcFail := New(Deps{
		Engine:     &sharePDFEngine{err: errors.New("cjk font missing")},
		Blobs:      pageBlobs{},
		RuntimeCfg: shareRenderConfig(`{"watermarkEnabled":true,"imageWatermarkEnabled":true,"failClosedOnWatermarkError":true}`),
	})
	if _, err := svcFail.Render(t.Context(), docpreview.RenderInput{
		Filename:               "arch.png",
		MIMEType:               "image/png",
		WatermarkText:          "机密",
		EnforceWatermarkPolicy: true,
	}); err == nil {
		t.Fatal("expected fail-closed error when image watermarking fails")
	}
}
