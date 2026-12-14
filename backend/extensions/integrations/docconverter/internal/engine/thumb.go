package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"path"
	"strings"

	"github.com/disintegration/imaging"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

func (e *Engine) generateThumbnailWithRasterizer(ctx context.Context, req docpreview.ThumbnailRequest) (docpreview.ThumbnailResult, error) {
	maxW, maxH := clampThumbDims(req.MaxWidth, req.MaxHeight)
	ext := cleanExt(req.Filename)
	mt := cleanMIME(req.MIMEType)

	var srcImg image.Image

	// 1. Direct raster images.
	if strings.HasPrefix(mt, "image/") && !strings.Contains(mt, "svg") && len(req.Data) > 0 {
		if img, err := imaging.Decode(bytes.NewReader(req.Data), imaging.AutoOrientation(true)); err == nil {
			srcImg = img
		}
	}

	// 2. Real first-page PDF thumbnail when a PDF rasterizer is configured and PDF bytes are available.
	if srcImg == nil && e != nil && e.RasterizerAvailable(ctx) {
		pdfBytes := req.RenderedPDF
		if len(pdfBytes) == 0 && (ext == ".pdf" || mt == "application/pdf") && bytes.HasPrefix(req.Data, []byte("%PDF-")) {
			pdfBytes = req.Data
		}
		if len(pdfBytes) > 0 {
			if raster, err := e.RasterizePDFPage(ctx, docpreview.RasterPageRequest{PDF: pdfBytes, Page: 1, DPI: 96}); err == nil && len(raster.Data) > 0 {
				if img, dErr := imaging.Decode(bytes.NewReader(raster.Data)); dErr == nil {
					srcImg = img
				}
			}
		}
	}

	// 3. Embedded Office / ODF thumbnail (docProps/thumbnail.* or Thumbnails/thumbnail.png).
	if srcImg == nil && len(req.Data) > 0 && (isOOXMLExt(ext) || isODFExt(ext) || ext == ".epub") {
		if emb := extractEmbeddedArchiveThumbnail(req.Data); len(emb) > 0 {
			if img, err := imaging.Decode(bytes.NewReader(emb)); err == nil {
				srcImg = img
			}
		}
	}

	// 4. Fallback to styled format-branded document card.
	if srcImg == nil {
		srcImg = renderDocumentCard(ext, maxW, maxH)
	}
	return encodeThumbnail(srcImg, maxW, maxH)
}

// GenerateThumbnail creates a bounded PNG thumbnail for raster images, embedded OOXML/ODF
// thumbnails, or a crisp minimal placeholder card for non-raster document types.
func GenerateThumbnail(req docpreview.ThumbnailRequest) (docpreview.ThumbnailResult, error) {
	maxW, maxH := clampThumbDims(req.MaxWidth, req.MaxHeight)
	ext := cleanExt(req.Filename)
	mt := cleanMIME(req.MIMEType)

	var srcImg image.Image
	if strings.HasPrefix(mt, "image/") && !strings.Contains(mt, "svg") && len(req.Data) > 0 {
		if img, err := imaging.Decode(bytes.NewReader(req.Data), imaging.AutoOrientation(true)); err == nil {
			srcImg = img
		}
	}
	if srcImg == nil && len(req.Data) > 0 && (isOOXMLExt(ext) || isODFExt(ext) || ext == ".epub") {
		if emb := extractEmbeddedArchiveThumbnail(req.Data); len(emb) > 0 {
			if img, err := imaging.Decode(bytes.NewReader(emb)); err == nil {
				srcImg = img
			}
		}
	}
	if srcImg == nil {
		srcImg = renderDocumentCard(ext, maxW, maxH)
	}
	return encodeThumbnail(srcImg, maxW, maxH)
}

func clampThumbDims(w, h int) (int, int) {
	if w <= 0 || w > 2048 {
		w = 320
	}
	if h <= 0 || h > 2048 {
		h = 320
	}
	return w, h
}

func encodeThumbnail(srcImg image.Image, maxW, maxH int) (docpreview.ThumbnailResult, error) {
	fitted := imaging.Fit(srcImg, maxW, maxH, imaging.Lanczos)
	var buf bytes.Buffer
	if err := imaging.Encode(&buf, fitted, imaging.PNG); err != nil {
		return docpreview.ThumbnailResult{}, err
	}
	b := fitted.Bounds()
	return docpreview.ThumbnailResult{
		Data:     buf.Bytes(),
		MIMEType: "image/png",
		Width:    b.Dx(),
		Height:   b.Dy(),
	}, nil
}

func extractEmbeddedArchiveThumbnail(data []byte) []byte {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil
	}
	// First pass: explicit thumbnail files (OOXML docProps/thumbnail.* or ODF Thumbnails/thumbnail.png).
	for _, f := range zr.File {
		lower := strings.ToLower(f.Name)
		if strings.HasPrefix(lower, "docprops/thumbnail.") ||
			lower == "thumbnails/thumbnail.png" ||
			strings.Contains(lower, "cover.jpg") ||
			strings.Contains(lower, "cover.jpeg") ||
			strings.Contains(lower, "cover.png") {
			if raw := readBoundedZipFile(f, 4<<20); len(raw) > 0 {
				return raw
			}
		}
	}
	// Second pass: first embedded raster image inside OOXML media folders.
	for _, f := range zr.File {
		lower := strings.ToLower(f.Name)
		if strings.HasPrefix(lower, "word/media/") || strings.HasPrefix(lower, "ppt/media/") || strings.HasPrefix(lower, "xl/media/") {
			ext := strings.ToLower(path.Ext(lower))
			if ext == ".png" || ext == ".jpg" || ext == ".jpeg" {
				if raw := readBoundedZipFile(f, 4<<20); len(raw) > 0 {
					return raw
				}
			}
		}
	}
	return nil
}

func renderDocumentCard(ext string, w, h int) image.Image {
	if w < 64 {
		w = 64
	}
	if h < 64 {
		h = 64
	}
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{R: 245, G: 247, B: 250, A: 255}
	accent := color.RGBA{R: 37, G: 99, B: 235, A: 255} // Word blue default
	switch ext {
	case ".pdf":
		accent = color.RGBA{R: 220, G: 53, B: 69, A: 255}
	case ".xlsx", ".xlsm", ".xltx", ".xls", ".ods", ".et", ".csv":
		accent = color.RGBA{R: 22, G: 163, B: 74, A: 255}
	case ".pptx", ".pptm", ".ppsx", ".potx", ".ppt", ".odp", ".dps":
		accent = color.RGBA{R: 234, G: 88, B: 12, A: 255}
	case ".eml", ".msg":
		accent = color.RGBA{R: 124, G: 58, B: 237, A: 255}
	case ".epub":
		accent = color.RGBA{R: 13, G: 148, B: 136, A: 255}
	case ".svg", ".avif", ".heic", ".heif", ".ico", ".psd":
		accent = color.RGBA{R: 219, G: 39, B: 119, A: 255}
	case ".zip", ".tar", ".gz", ".tgz", ".7z", ".rar":
		accent = color.RGBA{R: 202, G: 138, B: 4, A: 255}
	case ".mp4", ".webm", ".mov", ".mkv", ".m4v", ".ogv":
		accent = color.RGBA{R: 79, G: 70, B: 229, A: 255}
	case ".mp3", ".wav", ".ogg", ".opus", ".flac", ".m4a", ".aac":
		accent = color.RGBA{R: 8, G: 145, B: 178, A: 255}
	}
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)
	barH := max(h/6, 12)
	draw.Draw(canvas, image.Rect(0, 0, w, barH), &image.Uniform{C: accent}, image.Point{}, draw.Src)
	lineColor := color.RGBA{R: 205, G: 213, B: 224, A: 255}
	padX := w / 8
	for row := 0; row < 5; row++ {
		y := barH + (row+1)*((h-barH)/7)
		lineW := w - 2*padX
		if row == 4 {
			lineW = lineW * 2 / 3
		}
		if y+6 < h && lineW > 0 {
			draw.Draw(canvas, image.Rect(padX, y, padX+lineW, y+6), &image.Uniform{C: lineColor}, image.Point{}, draw.Src)
		}
	}
	return canvas
}

// ValidatePNG is a small helper ensuring encoded thumbnails decode cleanly.
func ValidatePNG(data []byte) error {
	if len(data) == 0 {
		return errors.New("empty png")
	}
	_, err := png.DecodeConfig(bytes.NewReader(data))
	return err
}
