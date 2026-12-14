// Package docpreview defines an optional, vendor-neutral contract for converting
// complex binary document formats (such as Office suites or archives) into
// controlled inline preview streams, structured read-only views, or rasterized pages.
package docpreview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

var (
	ErrUnsupportedFormat    = errors.New("document preview format unsupported")
	ErrUnavailable          = errors.New("document preview converter unavailable")
	ErrPasswordProtected    = errors.New("document is password protected")
	ErrFileTooLarge         = errors.New("document exceeds maximum preview size")
	ErrCorruptedArchive     = errors.New("document archive or structure is corrupted")
	ErrConversionTimeout    = errors.New("document conversion timed out")
	ErrConverterUnavailable = errors.New("external document converter unavailable")
	ErrFontUnavailable      = errors.New("required CJK font unavailable for rendering")
)

const (
	ErrorCodePasswordProtected    = "password_protected"
	ErrorCodeFileTooLarge         = "file_too_large"
	ErrorCodeCorruptedArchive     = "corrupted_archive"
	ErrorCodeTimeout              = "timeout"
	ErrorCodeConverterUnavailable = "converter_unavailable"
	ErrorCodeUnsupportedFormat    = "unsupported_format"
	ErrorCodeFontUnavailable      = "font_unavailable"
	ErrorCodeConversionFailed     = "conversion_failed"

	EngineBuiltin        = "builtin"
	EngineGotenberg      = "gotenberg"
	EngineLibreOfficeCLI = "libreoffice_cli"

	StrategyExternalPreferred = "external_preferred"
	StrategyExternalRequired  = "external_required"
	StrategyLibreOfficeCLI    = "libreoffice_cli"
	StrategyBuiltinOnly       = "builtin_only"

	RasterDriverDisabled    = "disabled"
	RasterDriverPDFToPPMCLI = "pdftoppm_cli"
	RasterDriverMuToolCLI   = "mutool_cli"
	RasterDriverHTTP        = "http"

	SecureRasterOff               = "off"
	SecureRasterSensitivityDriven = "sensitivity_driven"
	SecureRasterPreviewOnly       = "preview_only"
	SecureRasterAlways            = "always"

	SecureRasterFallbackPDF        = "fallback_watermarked_pdf"
	SecureRasterFallbackFailClosed = "fail_closed"

	ClientViewerDisabled            = "disabled"
	ClientViewerDownloadAllowedOnly = "download_allowed_only"
	ClientViewerAlwaysWithOverlay   = "always_with_overlay"
)

// ClassifyErrorCode maps a conversion error to a stable machine-readable diagnostic code.
func ClassifyErrorCode(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, ErrPasswordProtected):
		return ErrorCodePasswordProtected
	case errors.Is(err, ErrFileTooLarge):
		return ErrorCodeFileTooLarge
	case errors.Is(err, ErrCorruptedArchive):
		return ErrorCodeCorruptedArchive
	case errors.Is(err, ErrConversionTimeout), errors.Is(err, context.DeadlineExceeded):
		return ErrorCodeTimeout
	case errors.Is(err, ErrConverterUnavailable), errors.Is(err, ErrUnavailable):
		return ErrorCodeConverterUnavailable
	case errors.Is(err, ErrUnsupportedFormat):
		return ErrorCodeUnsupportedFormat
	case errors.Is(err, ErrFontUnavailable):
		return ErrorCodeFontUnavailable
	default:
		return ErrorCodeConversionFailed
	}
}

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
	// ForDownload requests watermarking of native PDF/image streams or controlled PDF export.
	ForDownload bool
	// ExportPDF requests converting an Office document to PDF for controlled download.
	ExportPDF bool
	// ForceRaster requests server-side watermarked raster rendering when applicable.
	ForceRaster bool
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

// OutlineItem represents a bookmark or heading entry inside a document outline.
type OutlineItem struct {
	Title string `json:"title"`
	Level int    `json:"level"`
	Page  int    `json:"page,omitempty"`
}

// DocumentMeta summarizes read-only structural metadata extracted from an Office or PDF document.
type DocumentMeta struct {
	Title             string        `json:"title,omitempty"`
	Author            string        `json:"author,omitempty"`
	Subject           string        `json:"subject,omitempty"`
	FormatGroup       string        `json:"formatGroup,omitempty"`
	PageCount         int           `json:"pageCount,omitempty"`
	SheetCount        int           `json:"sheetCount,omitempty"`
	SlideCount        int           `json:"slideCount,omitempty"`
	SheetNames        []string      `json:"sheetNames,omitempty"`
	Outline           []OutlineItem `json:"outline,omitempty"`
	PasswordProtected bool          `json:"passwordProtected,omitempty"`
}

// ConvertRequest passes raw document bytes to a backend document conversion engine.
type ConvertRequest struct {
	Data           []byte
	Filename       string
	MIMEType       string
	MaxPages       int
	MaxSourceBytes int64
}

// ConvertResult returns a converted PDF artifact, page count, extracted plain text,
// engine provenance, and extracted document metadata.
type ConvertResult struct {
	PDF               []byte
	PageCount         int
	ExtractedText     string
	Engine            string
	EngineVersion     string
	RenderProfileHash string
	Metadata          DocumentMeta
	ErrorCode         string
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
	// RenderedPDF optionally passes an already-converted PDF so rasterizers can render page 1.
	RenderedPDF []byte
}

// ThumbnailResult holds encoded thumbnail bytes and dimensions.
type ThumbnailResult struct {
	Data     []byte
	MIMEType string
	Width    int
	Height   int
}

// SpreadsheetMetaRequest requests workbook sheet structure and layout metadata.
type SpreadsheetMetaRequest struct {
	Data             []byte
	Filename         string
	MIMEType         string
	HideHiddenSheets bool
	MaxRowsPerSheet  int
	MaxCols          int
}

// MergedRange represents a merged cell region using 0-based row and column indices.
type MergedRange struct {
	StartRow int `json:"startRow"`
	StartCol int `json:"startCol"`
	EndRow   int `json:"endRow"`
	EndCol   int `json:"endCol"`
}

// FrozenPane describes frozen header rows/columns in a worksheet.
type FrozenPane struct {
	Rows int `json:"rows"`
	Cols int `json:"cols"`
}

// SheetInfo summarizes one worksheet inside a spreadsheet workbook.
type SheetInfo struct {
	Index        int           `json:"index"`
	Name         string        `json:"name"`
	Hidden       bool          `json:"hidden,omitempty"`
	RowCount     int           `json:"rowCount"`
	ColCount     int           `json:"colCount"`
	Truncated    bool          `json:"truncated,omitempty"`
	Frozen       FrozenPane    `json:"frozen"`
	MergedRanges []MergedRange `json:"mergedRanges,omitempty"`
	ColWidths    []float64     `json:"colWidths,omitempty"`
}

// SpreadsheetMeta holds workbook-level metadata for read-only spreadsheet browsing.
type SpreadsheetMeta struct {
	Format           string      `json:"format"`
	TotalSheets      int         `json:"totalSheets"`
	HiddenSheetCount int         `json:"hiddenSheetCount,omitempty"`
	Sheets           []SheetInfo `json:"sheets"`
}

// SpreadsheetRowsRequest fetches a paginated window of rows from one worksheet.
type SpreadsheetRowsRequest struct {
	Data             []byte
	Filename         string
	MIMEType         string
	SheetIndex       int
	Offset           int
	Limit            int
	Query            string
	FilterCol        int // -1 means search across all columns
	HideHiddenSheets bool
	HideFormulas     bool
	MaxRowsPerSheet  int
	MaxCols          int
}

// SpreadsheetCell represents one formatted read-only spreadsheet cell.
type SpreadsheetCell struct {
	Col     int    `json:"col"`
	Value   string `json:"value"`
	Formula string `json:"formula,omitempty"`
	Align   string `json:"align,omitempty"`
	Bold    bool   `json:"bold,omitempty"`
	BgColor string `json:"bgColor,omitempty"`
	FgColor string `json:"fgColor,omitempty"`
	Type    string `json:"type,omitempty"`
}

// SpreadsheetRow represents one 1-based worksheet row.
type SpreadsheetRow struct {
	RowNumber int               `json:"rowNumber"`
	Cells     []SpreadsheetCell `json:"cells"`
}

// SpreadsheetRowsPage returns a bounded slice of rows for virtualized read-only rendering.
type SpreadsheetRowsPage struct {
	SheetIndex  int              `json:"sheetIndex"`
	SheetName   string           `json:"sheetName"`
	Offset      int              `json:"offset"`
	Limit       int              `json:"limit"`
	TotalRows   int              `json:"totalRows"`
	MatchedRows int              `json:"matchedRows"`
	ColCount    int              `json:"colCount"`
	HasMore     bool             `json:"hasMore"`
	Truncated   bool             `json:"truncated,omitempty"`
	Rows        []SpreadsheetRow `json:"rows"`
}

// SpreadsheetInspector is an optional capability on Engine for server-side paginated spreadsheet viewing.
type SpreadsheetInspector interface {
	SupportsSpreadsheet(mimeType, filename string) bool
	InspectSpreadsheetMeta(ctx context.Context, req SpreadsheetMetaRequest) (SpreadsheetMeta, error)
	ReadSpreadsheetRows(ctx context.Context, req SpreadsheetRowsRequest) (SpreadsheetRowsPage, error)
}

// SlidesMetaRequest requests presentation slide outline and speaker notes metadata.
type SlidesMetaRequest struct {
	Data     []byte
	Filename string
	MIMEType string
}

// SlideMeta summarizes a single slide's title and speaker notes.
type SlideMeta struct {
	Index int    `json:"index"`
	Title string `json:"title,omitempty"`
	Notes string `json:"notes,omitempty"`
}

// SlidesMeta holds presentation aspect ratio and slide metadata.
type SlidesMeta struct {
	Format      string      `json:"format"`
	SlideCount  int         `json:"slideCount"`
	AspectRatio string      `json:"aspectRatio"`
	WidthPt     float64     `json:"widthPt,omitempty"`
	HeightPt    float64     `json:"heightPt,omitempty"`
	Slides      []SlideMeta `json:"slides"`
}

// SlideInspector is an optional capability on Engine for presentation outline and speaker notes extraction.
type SlideInspector interface {
	SupportsSlides(mimeType, filename string) bool
	InspectSlidesMeta(ctx context.Context, req SlidesMetaRequest) (SlidesMeta, error)
}

// RasterPageRequest renders a single 1-based PDF page into a raster PNG/WebP image.
type RasterPageRequest struct {
	PDF  []byte
	Page int
	DPI  int
}

// RasterPageResult holds rasterized page image bytes and dimensions.
type RasterPageResult struct {
	Data     []byte
	MIMEType string
	Width    int
	Height   int
}

// PageRasterizer is an optional capability on Engine for secure raster page streaming and PDF thumbnails.
type PageRasterizer interface {
	RasterizerAvailable(ctx context.Context) bool
	RasterizePDFPage(ctx context.Context, req RasterPageRequest) (RasterPageResult, error)
	ProbeRasterizer(ctx context.Context, cfg RuntimeSettings) (ProbeResult, error)
}

// LibreOfficeProber is an optional capability on Engine for probing local headless LibreOffice CLI health.
type LibreOfficeProber interface {
	ProbeLibreOffice(ctx context.Context, cfg RuntimeSettings) (ProbeResult, error)
}

// DocumentMetadataInspector is an optional capability on Engine for inspecting Office/PDF metadata.
type DocumentMetadataInspector interface {
	InspectDocumentMeta(ctx context.Context, data []byte, mimeType, filename string) (DocumentMeta, error)
}

// SmokeTestRequest runs an end-to-end sample document conversion diagnostic.
type SmokeTestRequest struct {
	Format   string // docx | xlsx | pptx
	Data     []byte // optional custom sample bytes; when empty a built-in CJK+table sample is generated
	Filename string
}

// SmokeTestResult reports end-to-end conversion timing, engine provenance, and optional preview image.
type SmokeTestResult struct {
	Format               string   `json:"format"`
	Filename             string   `json:"filename"`
	Healthy              bool     `json:"healthy"`
	Engine               string   `json:"engine"`
	EngineVersion        string   `json:"engineVersion,omitempty"`
	LatencyMs            int64    `json:"latencyMs"`
	PageCount            int      `json:"pageCount"`
	PDFSizeBytes         int64    `json:"pdfSizeBytes"`
	ExtractedTextSnippet string   `json:"extractedTextSnippet,omitempty"`
	PreviewPNG           []byte   `json:"-"`
	ErrorCode            string   `json:"errorCode,omitempty"`
	Message              string   `json:"message,omitempty"`
	Warnings             []string `json:"warnings,omitempty"`
}

// SmokeTester is an optional capability on Engine for running admin diagnostic smoke conversions.
type SmokeTester interface {
	RunSmokeTest(ctx context.Context, req SmokeTestRequest) (SmokeTestResult, error)
}

// FormatSupportEntry describes server-side and client-side viewing support for one extension group.
type FormatSupportEntry struct {
	Extension        string   `json:"extension"`
	Group            string   `json:"group"`
	Enabled          bool     `json:"enabled"`
	ExtractText      bool     `json:"extractText"`
	BuiltinPDF       bool     `json:"builtinPdf"`
	ExternalPDF      bool     `json:"externalPdf"`
	StructuredViewer bool     `json:"structuredViewer"`
	ClientNative     bool     `json:"clientNative"`
	Engines          []string `json:"engines,omitempty"`
}

// FormatSupportReporter is an optional capability on Engine for exposing its runtime format matrix.
type FormatSupportReporter interface {
	FormatSupportMatrix(ctx context.Context) []FormatSupportEntry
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
	ExternalServiceURL             string
	ExternalServiceToken           string
	ExternalTimeoutSeconds         int
	AllowedInternalCIDRs           []string
	EnableExternalFallback         bool
	CJKFontPath                    string
	ConversionStrategy             string
	FailoverToBuiltin              bool
	MaxSourceSizeMB                int
	MaxConcurrentConversions       int
	LibreOfficeBinPath             string
	GotenbergAPIVersion            string
	GotenbergLandscapeSpreadsheets bool
	GotenbergSinglePageSheets      bool
	GotenbergNativeBookmarks       bool
	GotenbergPDFA                  string
	RasterizerDriver               string
	RasterizerBinPath              string
	RasterizerEndpoint             string
	RasterizerToken                string
	RasterizerDPI                  int
	EnabledFormats                 []string
	DisabledFormats                []string
}

// RenderProfileHash returns a deterministic short hash of all settings that materially
// affect rendered PDF layout/fidelity so stale low-fidelity artifacts can be detected.
func (r RuntimeSettings) RenderProfileHash() string {
	strategy := strings.TrimSpace(r.ConversionStrategy)
	if strategy == "" {
		if r.EnableExternalFallback && strings.TrimSpace(r.ExternalServiceURL) != "" {
			strategy = StrategyExternalPreferred
		} else {
			strategy = StrategyBuiltinOnly
		}
	}
	payload := fmt.Sprintf(
		"v2|strat=%s|ext=%t|extUrl=%s|lo=%s|gv=%s|land=%t|sps=%t|bm=%t|pdfa=%s|cjk=%s",
		strategy,
		r.EnableExternalFallback,
		strings.TrimRight(strings.TrimSpace(r.ExternalServiceURL), "/"),
		strings.TrimSpace(r.LibreOfficeBinPath),
		strings.TrimSpace(r.GotenbergAPIVersion),
		r.GotenbergLandscapeSpreadsheets,
		r.GotenbergSinglePageSheets,
		r.GotenbergNativeBookmarks,
		strings.TrimSpace(r.GotenbergPDFA),
		strings.TrimSpace(r.CJKFontPath),
	)
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:8])
}

// ProbeResult reports the health and latency of an external or CLI document conversion service.
type ProbeResult struct {
	Configured bool              `json:"configured"`
	Healthy    bool              `json:"healthy"`
	StatusCode int               `json:"statusCode,omitempty"`
	LatencyMs  int64             `json:"latencyMs"`
	Engine     string            `json:"engine,omitempty"`
	Version    string            `json:"version,omitempty"`
	Message    string            `json:"message,omitempty"`
	Submodules map[string]string `json:"submodules,omitempty"`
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
