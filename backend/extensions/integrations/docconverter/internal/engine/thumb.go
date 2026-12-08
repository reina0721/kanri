package engine

import (
	"archive/zip"
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"path"
	"strings"

	"github.com/disintegration/imaging"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

// GenerateThumbnail creates a bounded PNG thumbnail for raster images, embedded OOXML
// thumbnails, or a crisp minimal placeholder card for non-raster document types.
func GenerateThumbnail(req docpreview.ThumbnailRequest) (docpreview.ThumbnailResult, error) {
	maxW := req.MaxWidth
	if maxW <= 0 || maxW > 2048 {
		maxW = 320
	}
	maxH := req.MaxHeight
	if maxH <= 0 || maxH > 2048 {
		maxH = 320
	}
	ext := strings.ToLower(path.Ext(req.Filename))
	mt := strings.ToLower(strings.TrimSpace(req.MIMEType))

	var srcImg image.Image
	if strings.HasPrefix(mt, "image/") && !strings.Contains(mt, "svg") && len(req.Data) > 0 {
		if img, err := imaging.Decode(bytes.NewReader(req.Data), imaging.AutoOrientation(true)); err == nil {
			srcImg = img
		}
	}
	// OOXML files (.docx/.xlsx/.pptx) frequently include docProps/thumbnail.jpeg|png.
	if srcImg == nil && (ext == ".docx" || ext == ".xlsx" || ext == ".pptx") && len(req.Data) > 0 {
		if emb := extractOOXMLThumbnail(req.Data); len(emb) > 0 {
			if img, err := imaging.Decode(bytes.NewReader(emb)); err == nil {
				srcImg = img
			}
		}
	}
	if srcImg == nil {
		srcImg = renderDocumentCard(ext, maxW, maxH)
	}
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

func extractOOXMLThumbnail(data []byte) []byte {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil
	}
	for _, f := range zr.File {
		lower := strings.ToLower(f.Name)
		if strings.HasPrefix(lower, "docprops/thumbnail.") {
			rc, err := f.Open()
			if err != nil {
				return nil
			}
			raw, rErr := io.ReadAll(io.LimitReader(rc, 4<<20))
			// Release zip entry reader immediately after bounded thumbnail read.
			_ = rc.Close()
			if rErr == nil && len(raw) > 0 {
				return raw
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
	accent := color.RGBA{R: 79, G: 112, B: 229, A: 255}
	switch ext {
	case ".pdf":
		accent = color.RGBA{R: 220, G: 53, B: 69, A: 255}
	case ".xlsx", ".xls", ".csv":
		accent = color.RGBA{R: 25, G: 135, B: 84, A: 255}
	case ".pptx", ".ppt":
		accent = color.RGBA{R: 214, G: 90, B: 49, A: 255}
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
