package engine

import (
	"bytes"
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

func TestConvertWatermarkAndThumbnail(t *testing.T) {
	eng := New(nil, "", "", nil)
	res, err := eng.ConvertToPDF(context.Background(), docpreview.ConvertRequest{
		Data:     []byte("Kanri architecture overview\nLine two content for preview."),
		Filename: "design.md",
		MIMEType: "text/markdown",
	})
	if err != nil {
		t.Fatalf("ConvertToPDF failed: %v", err)
	}
	if !bytes.HasPrefix(res.PDF, []byte("%PDF-")) || res.PageCount < 1 {
		t.Fatalf("expected valid PDF output, got len=%d pages=%d", len(res.PDF), res.PageCount)
	}
	wmPDF, err := eng.WatermarkPDF(context.Background(), docpreview.WatermarkRequest{
		PDF:      res.PDF,
		Text:     "Alice (UID:42) 2026-12-08",
		Opacity:  0.3,
		Rotation: -35,
		FontSize: 24,
	})
	if err != nil {
		t.Fatalf("WatermarkPDF failed: %v", err)
	}
	if !bytes.HasPrefix(wmPDF, []byte("%PDF-")) || bytes.Equal(wmPDF, res.PDF) {
		t.Fatalf("expected distinct watermarked PDF bytes")
	}
	page1, err := eng.ExtractPagePDF(context.Background(), wmPDF, 1)
	if err != nil || !bytes.HasPrefix(page1, []byte("%PDF-")) {
		t.Fatalf("ExtractPagePDF failed: err=%v len=%d", err, len(page1))
	}
	thumb, err := eng.GenerateThumbnail(context.Background(), docpreview.ThumbnailRequest{
		Data:      res.PDF,
		Filename:  "design.pdf",
		MIMEType:  "application/pdf",
		MaxWidth:  240,
		MaxHeight: 240,
	})
	if err != nil {
		t.Fatalf("GenerateThumbnail failed: %v", err)
	}
	if err := ValidatePNG(thumb.Data); err != nil {
		t.Fatalf("invalid PNG thumbnail: %v", err)
	}
}

func TestCJKPreviewConversionAndWatermark(t *testing.T) {
	eng := New(nil, "", "", nil)
	cjkBody := "架构演进方案：中文文档纯 Go 预览测试\n日本語ドキュメント\n한국어 문서 테스트"
	res, err := eng.ConvertToPDF(context.Background(), docpreview.ConvertRequest{
		Data:     []byte(cjkBody),
		Filename: "架构文档.md",
		MIMEType: "text/markdown",
	})
	if err != nil {
		t.Fatalf("CJK ConvertToPDF failed: %v", err)
	}
	if !bytes.HasPrefix(res.PDF, []byte("%PDF-")) || res.PageCount < 1 {
		t.Fatalf("invalid CJK PDF: len=%d pages=%d", len(res.PDF), res.PageCount)
	}
	// On hosts with a system CJK TTF font, verify a Unicode Type0/CIDFontType2 subset was embedded.
	if ttf, fontPath := resolveCJKFont(""); len(ttf) > 0 {
		if !bytes.Contains(res.PDF, []byte("/Encoding /Identity-H")) || !bytes.Contains(res.PDF, []byte("/Subtype /CIDFontType2")) {
			t.Fatalf("expected embedded Unicode CIDFontType2 CJK font (from %s) in generated PDF", fontPath)
		}
	}
	wmPDF, err := eng.WatermarkPDF(context.Background(), docpreview.WatermarkRequest{
		PDF:      res.PDF,
		Text:     "机密文档 · 张三 · 2026-12-11",
		Opacity:  0.25,
		Rotation: -35,
		FontSize: 24,
	})
	if err != nil {
		t.Fatalf("CJK WatermarkPDF failed: %v", err)
	}
	if !bytes.HasPrefix(wmPDF, []byte("%PDF-")) || bytes.Equal(wmPDF, res.PDF) {
		t.Fatalf("expected distinct CJK watermarked PDF bytes")
	}
}
