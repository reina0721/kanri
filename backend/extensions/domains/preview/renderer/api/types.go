// Package api exposes the document preview artifact and rendering contracts.
package api

import (
	"context"
	"errors"
	"io"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

var (
	ErrNotFound          = errors.New("preview target not found")
	ErrForbidden         = errors.New("preview access denied")
	ErrInvalidInput      = errors.New("invalid preview request")
	ErrUnsupportedFormat = errors.New("format is not supported for preview conversion")
	ErrFormatDisabled    = errors.New("format is disabled by site preview policy")
	ErrPasswordProtected = errors.New("document is password protected")
	ErrFileTooLarge      = errors.New("document exceeds maximum preview size")
	ErrUnavailable       = errors.New("preview renderer unavailable")
)

const (
	StatusPending     = "pending"
	StatusReady       = "ready"
	StatusFailed      = "failed"
	StatusUnsupported = "unsupported"
)

// ArtifactStatus describes the cached conversion state for a source blob digest.
type ArtifactStatus struct {
	SourceSHA256      string
	Status            string
	PDFBlobHash       string
	ThumbBlobHash     string
	PageCount         int
	ConverterEngine   string
	EngineVersion     string
	RenderProfileHash string
	ErrorCode         string
	ErrorDetail       string
	SourceFilename    string
	SourceMIMEType    string
	DocMeta           *docpreview.DocumentMeta
	RasterEnforced    bool
	DeliveryMode      string // pdf_range | paged_pdf | paged_raster
	OCRStatus         string
	OCREngine         string
	OCRUpdatedAt      int64
	UpdatedAt         int64
}

// BlobPreviewStatus is an unnamed struct alias returned across leaves (such as spaces share preview)
// without introducing cross-leaf Go imports.
type BlobPreviewStatus = struct {
	SourceSHA256    string
	Status          string
	PageCount       int
	ConverterEngine string
	EngineVersion   string
	ErrorCode       string
	ErrorDetail     string
	UpdatedAt       int64
}

// WatermarkActor carries viewer identity attributes for dynamic watermark interpolation.
type WatermarkActor struct {
	AccountID string
	UID       int64
	Email     string
	UserName  string
	ClientIP  string
}

// PreviewPageOptions configures optional historical version and output format (auto/pdf/image).
type PreviewPageOptions struct {
	VersionNo int64
	Format    string
}

// PreviewPageResult holds a rendered single-page PDF or secure watermarked raster image.
type PreviewPageResult struct {
	Data        []byte
	MIMEType    string
	Watermarked bool
	Rasterized  bool
}

// PreviewDocumentStream holds a zero-buffering byte range stream of a cached PDF artifact
// (unnamed struct alias for structural cross-leaf compatibility).
type PreviewDocumentStream = struct {
	Body          io.ReadCloser
	BlobSHA256    string
	ContentType   string
	TotalSize     int64
	ContentRange  string
	ContentLength int64
	Partial       bool
	CacheControl  string
}

// DocumentRangeReader is an optional extension on Service for streaming cached linearized
// PDF artifacts directly via HTTP 206 Partial Content Range requests without per-page CPU work.
type DocumentRangeReader interface {
	OpenNodePreviewDocumentRange(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool, versionNo int64, rangeStart, rangeEnd *int64) (PreviewDocumentStream, error)
	OpenBlobPreviewDocumentRange(ctx context.Context, sha256, filename, mimeType string, allowPublicCache bool, rangeStart, rangeEnd *int64) (PreviewDocumentStream, error)
}

// AdminPreviewStatus reports runtime preview/OCR configuration summary, engine breakdowns,
// format matrix, and cached artifact metrics.
type AdminPreviewStatus struct {
	Enabled                bool
	ExternalConfigured     bool
	ExternalEnabled        bool
	ExternalURL            string
	ConversionStrategy     string
	LibreOfficeConfigured  bool
	LibreOfficeBinPath     string
	RasterizerDriver       string
	SecureRasterMode       string
	OfficeClientViewerMode string
	CJKFontConfigured      bool
	WatermarkEnabled       bool
	WatermarkDeliveryMode  string
	WatermarkTiled         bool
	WatermarkOpacity       float64
	WatermarkRotation      int
	WatermarkFontSize      int
	GotenbergImageMaxDPI   int
	GotenbergImageQuality  int
	CacheEnabled           bool
	LinearizerAvailable    bool
	SheetSnapshotCount     int64
	RasterPageCount        int64
	OCREnabled             bool
	OCRDriver              string
	ArtifactCount          int64
	ArtifactTotalBytes     int64
	FailedCount            int64
	ByEngine               map[string]int64
	ByStatus               map[string]int64
	FormatMatrix           []docpreview.FormatSupportEntry
}

// ProbeExternalInput carries optional candidate Gotenberg converter settings to test.
// Blank fields inherit from persisted preview.renderer runtime settings.
type ProbeExternalInput struct {
	ExternalServiceURL     string
	ExternalServiceToken   string
	ExternalTimeoutSeconds int
	AllowedInternalCIDRs   []string
}

// ProbeLibreOfficeInput carries an optional candidate LibreOffice binary path to test.
type ProbeLibreOfficeInput struct {
	LibreOfficeBinPath string
}

// ProbeRasterizerInput carries optional candidate PDF rasterizer settings to test.
type ProbeRasterizerInput struct {
	Driver               string
	BinPath              string
	Endpoint             string
	Token                string
	AllowedInternalCIDRs []string
}

// ProbeOCRInput carries optional candidate OCR engine settings to test.
// Blank fields inherit from persisted preview.ocr runtime settings.
type ProbeOCRInput struct {
	Driver               string
	Endpoint             string
	APIToken             string
	HTTPFormat           string
	AcceptsPDF           *bool
	TesseractBin         string
	Languages            string
	TimeoutSeconds       int
	AllowedInternalCIDRs []string
}

// WatermarkSampleInput carries optional candidate watermark parameters for visual preview.
// Omitted fields inherit from persisted preview.renderer runtime settings.
type WatermarkSampleInput struct {
	Text     string
	Opacity  *float64
	Rotation *int
	FontSize *int
	Tiled    *bool
}

// WatermarkSampleResult holds the generated watermarked PNG sample card and metadata.
type WatermarkSampleResult struct {
	MIMEType string
	PNGBytes []byte
	Width    int
	Height   int
	Text     string
}

// PurgeArtifactsInput selects which cached preview artifacts to invalidate.
type PurgeArtifactsInput struct {
	Scope string // builtin_only | failed_only | all
}

// PurgeArtifactsResult reports the count of purged preview artifact rows.
type PurgeArtifactsResult struct {
	DeletedCount int64
}

// RetryFailedInput configures batch re-queueing of failed preview conversions.
type RetryFailedInput struct {
	Limit int
}

// RetryFailedResult reports how many failed artifacts were re-queued/re-rendered.
type RetryFailedResult struct {
	RetriedCount int
}

// FailedArtifactsPage returns failed conversion records for admin diagnostics.
type FailedArtifactsPage struct {
	Items []ArtifactStatus
	Total int64
}

// SmokeTestInput requests a sample Office-to-PDF smoke conversion test.
type SmokeTestInput struct {
	Format   string
	Data     []byte
	Filename string
}

// Service is the domain service contract ("preview.service@1").
type Service interface {
	docpreview.Converter
	GetNodePreviewStatus(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool) (ArtifactStatus, error)
	GetNodePreviewStatusVersion(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool, versionNo int64) (ArtifactStatus, error)
	TriggerNodeRender(ctx context.Context, spaceID, nodeID, accountID string, superAdmin, force bool) (ArtifactStatus, error)
	TriggerNodeRenderVersion(ctx context.Context, spaceID, nodeID, accountID string, superAdmin, force bool, versionNo int64) (ArtifactStatus, error)
	GetNodeThumbnail(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool) (data []byte, mimeType string, err error)
	GetNodePreviewPage(ctx context.Context, spaceID, nodeID string, actor WatermarkActor, superAdmin bool, page int) (pdfBytes []byte, watermarked bool, err error)
	GetNodePreviewPageEx(ctx context.Context, spaceID, nodeID string, actor WatermarkActor, superAdmin bool, page int, opts PreviewPageOptions) (PreviewPageResult, error)
	GetNodePreviewMeta(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool, versionNo int64) (docpreview.DocumentMeta, error)
	GetNodeSpreadsheetMeta(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool, versionNo int64) (docpreview.SpreadsheetMeta, error)
	GetNodeSpreadsheetRows(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool, versionNo int64, sheetIndex, offset, limit int, query string, filterCol int) (docpreview.SpreadsheetRowsPage, error)
	GetNodeSlidesMeta(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool, versionNo int64) (docpreview.SlidesMeta, error)
	RenderBlob(ctx context.Context, sha256, filename, mimeType string, force bool) (ArtifactStatus, error)
	GetBlobPreviewStatus(ctx context.Context, sha256, filename, mimeType string) (BlobPreviewStatus, error)
	TriggerBlobRender(ctx context.Context, sha256, filename, mimeType string, force bool) (BlobPreviewStatus, error)
	GetBlobPreviewPage(ctx context.Context, sha256, filename, mimeType string, page int, watermarkText string, forceRaster bool, format string) (data []byte, contentType string, watermarked bool, err error)
	GetBlobSpreadsheetMeta(ctx context.Context, sha256, filename, mimeType string, hideHiddenSheets bool) (docpreview.SpreadsheetMeta, error)
	GetBlobSpreadsheetRows(ctx context.Context, sha256, filename, mimeType string, sheetIndex, offset, limit int, query string, filterCol int, hideHiddenSheets, hideFormulas bool) (docpreview.SpreadsheetRowsPage, error)
	GetBlobSlidesMeta(ctx context.Context, sha256, filename, mimeType string) (docpreview.SlidesMeta, error)
	ReferencedBlobHashes(ctx context.Context) (map[string]struct{}, error)
	GetAdminStatus(ctx context.Context) (AdminPreviewStatus, error)
	ListFailedArtifacts(ctx context.Context, limit int) (FailedArtifactsPage, error)
	PurgeArtifacts(ctx context.Context, in PurgeArtifactsInput) (PurgeArtifactsResult, error)
	RetryFailedArtifacts(ctx context.Context, in RetryFailedInput) (RetryFailedResult, error)
	RunSmokeTest(ctx context.Context, in SmokeTestInput) (docpreview.SmokeTestResult, error)
	ProbeExternal(ctx context.Context, in ProbeExternalInput) (docpreview.ProbeResult, error)
	ProbeLibreOffice(ctx context.Context, in ProbeLibreOfficeInput) (docpreview.ProbeResult, error)
	ProbeRasterizer(ctx context.Context, in ProbeRasterizerInput) (docpreview.ProbeResult, error)
	ProbeOCR(ctx context.Context, in ProbeOCRInput) (docpreview.OCRProbeResult, error)
	GenerateWatermarkSample(ctx context.Context, in WatermarkSampleInput) (WatermarkSampleResult, error)
}
