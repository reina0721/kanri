package engine

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{240, 245, 250, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{220, 230, 240, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestWatermarkImageTiledPNGAndJPEG(t *testing.T) {
	pngIn := makeTestPNG(t, 480, 320)
	res, err := WatermarkImageWithFont(context.Background(), docpreview.ImageWatermarkRequest{
		Data:     pngIn,
		MIMEType: "image/png",
		Filename: "diagram.png",
		Text:     "CONFIDENTIAL alice@example.com",
		Opacity:  0.30,
		Rotation: -30,
		FontSize: 22,
		Tiled:    true,
	}, "")
	if err != nil {
		t.Fatalf("png tiled watermark failed: %v", err)
	}
	if res.MIMEType != "image/png" || len(res.Data) == 0 || bytes.Equal(res.Data, pngIn) {
		t.Fatalf("expected modified png watermark output, mime=%s len=%d", res.MIMEType, len(res.Data))
	}
	decoded, err := png.Decode(bytes.NewReader(res.Data))
	if err != nil || decoded.Bounds().Dx() != 480 || decoded.Bounds().Dy() != 320 {
		t.Fatalf("unexpected decoded png bounds=%v err=%v", decoded.Bounds(), err)
	}

	jpgIn := makeTestJPEG(t, 400, 300)
	jpgRes, err := WatermarkImageWithFont(context.Background(), docpreview.ImageWatermarkRequest{
		Data:     jpgIn,
		MIMEType: "image/jpeg",
		Filename: "photo.jpg",
		Text:     "INTERNAL ONLY",
		Opacity:  0.25,
		Rotation: -35,
		FontSize: 24,
		Tiled:    false,
	}, "")
	if err != nil {
		t.Fatalf("jpeg watermark failed: %v", err)
	}
	if jpgRes.MIMEType != "image/jpeg" || len(jpgRes.Data) == 0 {
		t.Fatalf("expected jpeg output, mime=%s len=%d", jpgRes.MIMEType, len(jpgRes.Data))
	}
}

func TestWatermarkImageCJKAndTiledPDF(t *testing.T) {
	// On hosts with a system CJK TTF font (e.g. Windows simhei/Deng or Linux Noto), CJK image watermark must succeed.
	// On minimal hosts without any CJK font, it must fail closed with ErrCJKFontUnavailable.
	ttfBytes, _ := resolveCJKFont("")
	pngIn := makeTestPNG(t, 520, 360)
	res, err := WatermarkImageWithFont(context.Background(), docpreview.ImageWatermarkRequest{
		Data:     pngIn,
		MIMEType: "image/png",
		Filename: "zh.png",
		Text:     "机密文档 张三 2026",
		Opacity:  0.28,
		Rotation: -30,
		FontSize: 24,
		Tiled:    true,
	}, "")
	if len(ttfBytes) > 0 {
		if err != nil || bytes.Equal(res.Data, pngIn) {
			t.Fatalf("expected CJK image watermark to succeed when TTF exists, err=%v", err)
		}
	} else {
		if !errors.Is(err, ErrCJKFontUnavailable) {
			t.Fatalf("expected ErrCJKFontUnavailable when no CJK font exists, got %v", err)
		}
	}

	// Verify tiled PDF watermarking succeeds cleanly with valid PDF bytes.
	pdfBytes, err := renderTextToPDF("sample.txt", "Kanri tiled PDF watermark verification", 1, "")
	if err != nil {
		t.Fatalf("renderTextToPDF: %v", err)
	}
	marked, err := WatermarkPDFWithFont(context.Background(), docpreview.WatermarkRequest{
		PDF:      pdfBytes,
		Text:     "CONFIDENTIAL TILED",
		Opacity:  0.22,
		Rotation: -30,
		FontSize: 24,
		Tiled:    true,
	}, "")
	if err != nil || len(marked) == 0 {
		t.Fatalf("tiled PDF watermark failed: %v", err)
	}
	if pages, pErr := PageCount(context.Background(), marked); pErr != nil || pages != 1 {
		t.Fatalf("tiled watermarked PDF invalid: pages=%d err=%v", pages, pErr)
	}
}
