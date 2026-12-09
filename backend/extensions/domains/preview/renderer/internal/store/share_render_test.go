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
