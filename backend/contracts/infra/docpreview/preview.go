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

// RenderInput describes a source document blob to render for inline online viewing.
type RenderInput struct {
	SHA256        string
	Filename      string
	MIMEType      string
	SizeBytes     int64
	WatermarkText string
}

// RenderOutput holds the rendered inline preview stream and its content metadata.
type RenderOutput struct {
	Body        io.ReadCloser
	MIMEType    string
	SizeBytes   int64
	PageCount   int
	Watermarked bool
}

// Converter transforms a document blob into an inline-viewable preview asset.
type Converter interface {
	Supports(mimeType, filename string) bool
	Render(ctx context.Context, in RenderInput) (RenderOutput, error)
}
