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

// Service is the domain service contract ("preview.service@1").
type Service interface {
	docpreview.Converter
	GetNodePreviewStatus(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool) (ArtifactStatus, error)
	TriggerNodeRender(ctx context.Context, spaceID, nodeID, accountID string, superAdmin, force bool) (ArtifactStatus, error)
	GetNodeThumbnail(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool) (data []byte, mimeType string, err error)
	GetNodePreviewPage(ctx context.Context, spaceID, nodeID string, actor WatermarkActor, superAdmin bool, page int) (pdfBytes []byte, watermarked bool, err error)
	RenderBlob(ctx context.Context, sha256, filename, mimeType string, force bool) (ArtifactStatus, error)
	ReferencedBlobHashes(ctx context.Context) (map[string]struct{}, error)
}
