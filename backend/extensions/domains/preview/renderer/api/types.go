// Package api exposes the document preview artifact and rendering contracts.
package api

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

var (
	ErrNotFound          = errors.New("preview target not found")
	ErrForbidden         = errors.New("preview access denied")
	ErrInvalidInput      = errors.New("invalid preview request")
	ErrUnsupportedFormat = errors.New("format is not supported for preview conversion")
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
	SourceSHA256  string
	Status        string
	PDFBlobHash   string
	ThumbBlobHash string
	PageCount     int
	ErrorCode     string
	OCRStatus     string
	OCREngine     string
	OCRUpdatedAt  int64
	UpdatedAt     int64
}

// WatermarkActor carries viewer identity attributes for dynamic watermark interpolation.
type WatermarkActor struct {
	AccountID string
	UID       int64
	Email     string
	UserName  string
	ClientIP  string
}

// AdminPreviewStatus reports runtime preview/OCR configuration summary and cached artifact metrics.
type AdminPreviewStatus struct {
	Enabled            bool
	ExternalConfigured bool
	ExternalEnabled    bool
	ExternalURL        string
	CJKFontConfigured  bool
	WatermarkEnabled   bool
	WatermarkTiled     bool
	WatermarkOpacity   float64
	WatermarkRotation  int
	WatermarkFontSize  int
	OCREnabled         bool
	OCRDriver          string
	ArtifactCount      int64
	ArtifactTotalBytes int64
}

// ProbeExternalInput carries optional candidate Gotenberg converter settings to test.
// Blank fields inherit from persisted preview.renderer runtime settings.
type ProbeExternalInput struct {
	ExternalServiceURL     string
	ExternalServiceToken   string
	ExternalTimeoutSeconds int
	AllowedInternalCIDRs   []string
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

// Service is the domain service contract ("preview.service@1").
type Service interface {
	docpreview.Converter
	GetNodePreviewStatus(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool) (ArtifactStatus, error)
	TriggerNodeRender(ctx context.Context, spaceID, nodeID, accountID string, superAdmin, force bool) (ArtifactStatus, error)
	GetNodeThumbnail(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool) (data []byte, mimeType string, err error)
	GetNodePreviewPage(ctx context.Context, spaceID, nodeID string, actor WatermarkActor, superAdmin bool, page int) (pdfBytes []byte, watermarked bool, err error)
	RenderBlob(ctx context.Context, sha256, filename, mimeType string, force bool) (ArtifactStatus, error)
	ReferencedBlobHashes(ctx context.Context) (map[string]struct{}, error)
	GetAdminStatus(ctx context.Context) (AdminPreviewStatus, error)
	ProbeExternal(ctx context.Context, in ProbeExternalInput) (docpreview.ProbeResult, error)
	ProbeOCR(ctx context.Context, in ProbeOCRInput) (docpreview.OCRProbeResult, error)
	GenerateWatermarkSample(ctx context.Context, in WatermarkSampleInput) (WatermarkSampleResult, error)
}
