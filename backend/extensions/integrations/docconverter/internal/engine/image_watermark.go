package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // Register GIF decoder for image.Decode.
	"image/jpeg"
	"image/png"
	"math"
	"path"
	"strings"
	"sync"

	"github.com/disintegration/imaging"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	_ "golang.org/x/image/bmp" // Register BMP decoder for image.Decode.
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/tiff" // Register TIFF decoder for image.Decode.
	_ "golang.org/x/image/webp" // Register WebP decoder for image.Decode.
)

const (
	maxImageWatermarkDim    = 16384
	maxImageWatermarkPixels = 100_000_000
	maxCachedWatermarkTiles = 128
)

type watermarkTileCache struct {
	mu      sync.Mutex
	entries map[string]*image.NRGBA
	order   []string
}

func newWatermarkTileCache() *watermarkTileCache {
	return &watermarkTileCache{
		entries: make(map[string]*image.NRGBA),
	}
}

func (c *watermarkTileCache) getOrRender(text, cjkFontPath string, size float64, angle int) (*image.NRGBA, error) {
	parsed, fontHash := resolveParsedCJKFont(cjkFontPath)
	roundedSize := int(math.Round(size))
	cacheKey := fmt.Sprintf("%s|%s|%d|%d", fontHash, text, roundedSize, angle)

	if c != nil {
		c.mu.Lock()
		if cached, ok := c.entries[cacheKey]; ok {
			c.mu.Unlock()
			return cached, nil
		}
		c.mu.Unlock()
	}

	face, closer, err := loadWatermarkFaceFromParsed(parsed, text, float64(roundedSize))
	if err != nil {
		return nil, err
	}
	if closer != nil {
		defer closer()
	}
	tile := renderTextTile(text, face)
	rotated := imaging.Rotate(tile, -float64(angle), color.NRGBA{0, 0, 0, 0})

	if c != nil {
		c.mu.Lock()
		if _, exists := c.entries[cacheKey]; !exists {
			if len(c.order) >= maxCachedWatermarkTiles {
				evict := c.order[0]
				c.order = c.order[1:]
				delete(c.entries, evict)
			}
			c.entries[cacheKey] = rotated
			c.order = append(c.order, cacheKey)
		}
		c.mu.Unlock()
	}
	return rotated, nil
}

// ErrCJKFontUnavailable is returned when non-ASCII watermark text cannot be rendered because
// no TrueType CJK font is available on the host or configured via cjkFontPath.
var ErrCJKFontUnavailable = fmt.Errorf("cjk trueType font unavailable for non-ascii watermark: %w", docpreview.ErrFontUnavailable)

// SupportsImageWatermark reports whether mimeType/filename refers to a raster image format
// supported for dynamic server-side watermarking or browser transcoding (PNG, JPEG, WebP, GIF, BMP, TIFF).
func SupportsImageWatermark(mimeType, filename string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	switch mt {
	case "image/png", "image/jpeg", "image/jpg", "image/webp", "image/gif", "image/bmp", "image/x-ms-bmp", "image/tiff":
		return true
	}
	switch strings.ToLower(path.Ext(strings.TrimSpace(filename))) {
	case ".png", ".jpg", ".jpeg", ".jfif", ".webp", ".gif", ".bmp", ".tif", ".tiff":
		return true
	}
	return false
}

func isTIFFImage(mimeType, filename string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	if mt == "image/tiff" {
		return true
	}
	ext := strings.ToLower(path.Ext(strings.TrimSpace(filename)))
	return ext == ".tif" || ext == ".tiff"
}

// WatermarkImageWithFont renders a diagonal single or tiled semi-transparent watermark onto a
// PNG, JPEG, or WebP image using pure-Go opentype + disintegration/imaging.
// Fails closed if text contains non-ASCII runes and no TrueType CJK font is available.
func WatermarkImageWithFont(ctx context.Context, req docpreview.ImageWatermarkRequest, cjkFontPath string) (res docpreview.ImageWatermarkResult, retErr error) {
	return watermarkImageWithFont(ctx, req, cjkFontPath, nil)
}

func watermarkImageWithFont(ctx context.Context, req docpreview.ImageWatermarkRequest, cjkFontPath string, tileCache *watermarkTileCache) (res docpreview.ImageWatermarkResult, retErr error) {
	defer recoverEnginePanic("WatermarkImageWithFont", &retErr)

	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return docpreview.ImageWatermarkResult{}, err
	}
	if len(req.Data) == 0 {
		return docpreview.ImageWatermarkResult{}, errors.New("empty image input")
	}
	text := strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(req.Text))
	transcodeOnly := text == "" && isTIFFImage(req.MIMEType, req.Filename)
	if text == "" && !transcodeOnly {
		return docpreview.ImageWatermarkResult{Data: req.Data, MIMEType: normalizeImageMIME(req.MIMEType, req.Filename)}, nil
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(req.Data))
	if err != nil {
		return docpreview.ImageWatermarkResult{}, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImageWatermarkDim || cfg.Height > maxImageWatermarkDim || int64(cfg.Width)*int64(cfg.Height) > maxImageWatermarkPixels {
		return docpreview.ImageWatermarkResult{}, errors.New("image dimensions out of safe watermarking bounds")
	}
	src, _, err := image.Decode(bytes.NewReader(req.Data))
	if err != nil {
		return docpreview.ImageWatermarkResult{}, err
	}
	if transcodeOnly {
		var buf bytes.Buffer
		if err := png.Encode(&buf, src); err != nil {
			return docpreview.ImageWatermarkResult{}, err
		}
		return docpreview.ImageWatermarkResult{Data: buf.Bytes(), MIMEType: "image/png"}, nil
	}

	opacity := req.Opacity
	if opacity <= 0 || opacity > 1 {
		opacity = 0.25
	}
	angle := req.Rotation
	if angle == 0 {
		angle = -30
	}
	fontSize := req.FontSize
	if fontSize < 8 || fontSize > 96 {
		fontSize = 24
	}
	// Adapt font size proportionally for high-resolution images while keeping small images legible.
	scaledSize := float64(fontSize)
	minSide := float64(min(cfg.Width, cfg.Height))
	if minSide > 1200 {
		scaledSize = math.Min(96, scaledSize*(minSide/1000.0))
	} else if minSide < 360 {
		scaledSize = math.Max(12, scaledSize*(minSide/480.0))
	}

	rotated, err := tileCache.getOrRender(text, cjkFontPath, scaledSize, angle)
	if err != nil {
		return docpreview.ImageWatermarkResult{}, err
	}

	dst := imaging.Clone(src)
	rb := rotated.Bounds()
	rw, rh := rb.Dx(), rb.Dy()
	if rw <= 0 || rh <= 0 {
		return docpreview.ImageWatermarkResult{}, errors.New("empty watermark tile")
	}

	if req.Tiled {
		stepX := max(rw+max(48, rw/3), cfg.Width/4)
		stepY := max(rh+max(48, rh/2), cfg.Height/4)
		row := 0
		for y := -rh / 2; y < cfg.Height+rh/2; y += stepY {
			xOffset := 0
			if row%2 == 1 {
				xOffset = stepX / 2
			}
			for x := -rw/2 - xOffset; x < cfg.Width+rw/2; x += stepX {
				dst = imaging.Overlay(dst, rotated, image.Pt(x, y), opacity)
			}
			row++
		}
	} else {
		cx := (cfg.Width - rw) / 2
		cy := (cfg.Height - rh) / 2
		dst = imaging.Overlay(dst, rotated, image.Pt(cx, cy), opacity)
	}

	var buf bytes.Buffer
	outMIME := "image/png"
	if format == "jpeg" || strings.EqualFold(strings.TrimSpace(req.MIMEType), "image/jpeg") || strings.EqualFold(strings.TrimSpace(req.MIMEType), "image/jpg") {
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 90}); err != nil {
			return docpreview.ImageWatermarkResult{}, err
		}
		outMIME = "image/jpeg"
	} else {
		if err := png.Encode(&buf, dst); err != nil {
			return docpreview.ImageWatermarkResult{}, err
		}
		outMIME = "image/png"
	}
	return docpreview.ImageWatermarkResult{
		Data:     buf.Bytes(),
		MIMEType: outMIME,
	}, nil
}

func loadWatermarkFaceFromParsed(parsed *opentype.Font, text string, size float64) (font.Face, func(), error) {
	if parsed != nil {
		face, fErr := opentype.NewFace(parsed, &opentype.FaceOptions{
			Size:    size,
			DPI:     96,
			Hinting: font.HintingFull,
		})
		if fErr == nil {
			return face, func() {
				// Release opentype face resources after tile rasterization.
				_ = face.Close()
			}, nil
		}
	}
	if containsNonASCII(text) {
		return nil, nil, ErrCJKFontUnavailable
	}
	return basicfont.Face7x13, nil, nil
}

func renderTextTile(text string, face font.Face) *image.NRGBA {
	d := &font.Drawer{Face: face}
	adv := d.MeasureString(text).Ceil()
	metrics := face.Metrics()
	ascent := metrics.Ascent.Ceil()
	descent := metrics.Descent.Ceil()
	if adv < 16 {
		adv = 16
	}
	if ascent < 12 {
		ascent = 12
	}
	pad := 12
	w := adv + pad*2
	h := ascent + descent + pad*2
	tile := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(tile, tile.Bounds(), image.Transparent, image.Point{}, draw.Src)

	// Draw subtle light outline/shadow behind dark-gray ink so text stays readable on both
	// light paper scans and dark UI screenshots.
	shadow := &font.Drawer{
		Dst:  tile,
		Src:  image.NewUniform(color.NRGBA{255, 255, 255, 210}),
		Face: face,
		Dot:  fixed.P(pad+1, pad+ascent+1),
	}
	shadow.DrawString(text)

	ink := &font.Drawer{
		Dst:  tile,
		Src:  image.NewUniform(color.NRGBA{48, 52, 60, 255}),
		Face: face,
		Dot:  fixed.P(pad, pad+ascent),
	}
	ink.DrawString(text)

	// Scale up tiny bitmap fallback when using basicfont on larger canvases.
	if face == basicfont.Face7x13 {
		return imaging.Resize(tile, w*2, h*2, imaging.Linear)
	}
	return tile
}

func normalizeImageMIME(mimeType, filename string) string {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	if mt != "" {
		return mt
	}
	switch strings.ToLower(path.Ext(strings.TrimSpace(filename))) {
	case ".jpg", ".jpeg", ".jfif":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	case ".tif", ".tiff":
		return "image/tiff"
	default:
		return "image/png"
	}
}
