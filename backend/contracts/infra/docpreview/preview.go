// Package docpreview defines an optional, vendor-neutral contract for converting
// complex binary document formats (such as Office suites or CAD drawings) into
// controlled inline preview streams (e.g., PDF or rasterized pages).
package docpreview

import (
	"context"
	"errors"
	"io"
)

var (
	ErrUnsupportedFormat = errors.New("document preview format unsupported")
	ErrUnavailable       = errors.New("document preview converter unavailable")
)

// RenderInput describes a source document blob to render for inline online viewing
// or controlled watermarked download streaming.
type RenderInput struct {
	SHA256        string
	Filename      string
	MIMEType      string
	SizeBytes     int64
	WatermarkText string
	// EnforceWatermarkPolicy requires successful marking when configured for the document.
	EnforceWatermarkPolicy bool
	// ForDownload requests watermarking of native PDF/image streams without Office-to-PDF conversion.
	ForDownload bool
}

// RenderOutput holds the rendered inline preview stream and its content metadata.
type RenderOutput struct {
	Body        io.ReadCloser
	MIMEType    string
	SizeBytes   int64
	PageCount   int
	Watermarked bool
	// UseOriginalPDF permits serving the native PDF/media when its watermark policy requires no transformation.
	UseOriginalPDF bool
}

// Converter transforms a document blob into an inline-viewable preview asset.
type Converter interface {
	Supports(mimeType, filename string) bool
	Render(ctx context.Context, in RenderInput) (RenderOutput, error)
}

// ConvertRequest passes raw document bytes to a backend document conversion engine.
type ConvertRequest struct {
	Data     []byte
	Filename string
	MIMEType string
	MaxPages int
}

// ConvertResult returns a converted PDF artifact, page count, and extracted plain text.
type ConvertResult struct {
	PDF           []byte
	PageCount     int
	ExtractedText string
}

// WatermarkRequest applies a server-side diagonal tiled watermark onto a PDF stream.
type WatermarkRequest struct {
	PDF      []byte
	Text     string
	Opacity  float64
	Rotation int
	FontSize int
	Tiled    bool
}

// ImageWatermarkRequest applies a server-side diagonal tiled watermark onto a raster image stream.
type ImageWatermarkRequest struct {
	Data     []byte
	MIMEType string
	Filename string
	Text     string
	Opacity  float64
	Rotation int
	FontSize int
	Tiled    bool
}

// ImageWatermarkResult holds the watermarked image bytes and resulting MIME type.
type ImageWatermarkResult struct {
	Data     []byte
	MIMEType string
}

// ImageWatermarker is an optional capability on Engine for raster image watermarking (PNG/JPEG/WebP).
type ImageWatermarker interface {
	SupportsImageWatermark(mimeType, filename string) bool
	WatermarkImage(ctx context.Context, req ImageWatermarkRequest) (ImageWatermarkResult, error)
}

// ThumbnailRequest generates a bounded raster preview thumbnail for an image or document.
type ThumbnailRequest struct {
	Data      []byte
	Filename  string
	MIMEType  string
	MaxWidth  int
	MaxHeight int
}

// ThumbnailResult holds encoded thumbnail bytes and dimensions.
type ThumbnailResult struct {
	Data     []byte
	MIMEType string
	Width    int
	Height   int
}

// Engine is the low-level pure-Go / external conversion capability ("docconverter.engine@1")
// implemented by extensions/integrations/docconverter.
type Engine interface {
	SupportsConvert(mimeType, filename string) bool
	ConvertToPDF(ctx context.Context, req ConvertRequest) (ConvertResult, error)
	WatermarkPDF(ctx context.Context, req WatermarkRequest) ([]byte, error)
	GenerateThumbnail(ctx context.Context, req ThumbnailRequest) (ThumbnailResult, error)
	ExtractText(ctx context.Context, data []byte, mimeType, filename string) (string, error)
	ExtractPagePDF(ctx context.Context, pdfBytes []byte, page int) ([]byte, error)
	PageCount(ctx context.Context, pdfBytes []byte) (int, error)
}

// RuntimeSettings holds console-editable dynamic settings for the conversion engine.
type RuntimeSettings struct {
	ExternalServiceURL     string
	ExternalServiceToken   string
	ExternalTimeoutSeconds int
	AllowedInternalCIDRs   []string
	EnableExternalFallback bool
	CJKFontPath            string
}

// ProbeResult reports the health and latency of an external document conversion service.
type ProbeResult struct {
	Configured bool
	Healthy    bool
	StatusCode int
	LatencyMs  int64
	Version    string
	Message    string
}

// ExternalProber is an optional capability on docconverter.engine@1 for testing
// connectivity to an external conversion service (such as Gotenberg) before saving config.
type ExternalProber interface {
	ProbeExternal(ctx context.Context, cfg RuntimeSettings) (ProbeResult, error)
}

// SettingsProvider is contributed passively by domains/preview/renderer to slot
// "docconverter.settings-provider@1" to hot-configure conversion settings.
type SettingsProvider struct {
	ID   string
	Load func(ctx context.Context) (RuntimeSettings, bool, error)
}

// SettingsProviderSink collects passive settings providers during assembly.
type SettingsProviderSink interface {
	AddSettingsProvider(SettingsProvider) error
}
