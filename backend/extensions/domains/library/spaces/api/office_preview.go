package api

import (
	"context"
	"io"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

// SharePreviewStatus summarizes asynchronous Office conversion state for a shared file.
type SharePreviewStatus struct {
	SourceSHA256    string
	Status          string
	PageCount       int
	ConverterEngine string
	EngineVersion   string
	ErrorCode       string
	ErrorDetail     string
	DeliveryMode    string
	UpdatedAt       int64
}

// SharePreviewDocumentStream holds a zero-buffering byte range stream of a cached PDF for shares.
type SharePreviewDocumentStream = struct {
	Body          io.ReadCloser
	BlobSHA256    string
	ContentType   string
	TotalSize     int64
	ContentRange  string
	ContentLength int64
	Partial       bool
	CacheControl  string
}

// SharePreviewPageResult holds one rendered page (PDF or watermarked raster PNG) for a shared file.
type SharePreviewPageResult struct {
	Data        []byte
	ContentType string
	Watermarked bool
	Rasterized  bool
}

// OfficePreviewStore is an optional extension on spaces.Store providing controlled Office-to-PDF
// export sessions and asynchronous share-link Office/Spreadsheet/Presentation preview delegation.
type OfficePreviewStore interface {
	CreatePDFExportSession(ctx context.Context, spaceID, nodeID string, versionNo *int64, actor Actor) (DownloadSession, error)
	GetSharePreviewStatus(ctx context.Context, rawToken, password, nodeID string, actor Actor, now int64) (SharePreviewStatus, error)
	TriggerSharePreviewRender(ctx context.Context, rawToken, password, nodeID string, force bool, actor Actor, now int64) (SharePreviewStatus, error)
	GetSharePreviewPage(ctx context.Context, rawToken, password, nodeID string, page int, format string, actor Actor, now int64) (SharePreviewPageResult, error)
	GetShareSpreadsheetMeta(ctx context.Context, rawToken, password, nodeID string, actor Actor, now int64) (docpreview.SpreadsheetMeta, error)
	GetShareSpreadsheetRows(ctx context.Context, rawToken, password, nodeID string, sheetIndex, offset, limit int, query string, filterCol int, actor Actor, now int64) (docpreview.SpreadsheetRowsPage, error)
	GetShareSlidesMeta(ctx context.Context, rawToken, password, nodeID string, actor Actor, now int64) (docpreview.SlidesMeta, error)
}

// SharePreviewDocumentReader is an optional extension on OfficePreviewStore supporting
// HTTP 206 Range PDF streaming when share policy permits unwatermarked Range delivery.
type SharePreviewDocumentReader interface {
	OpenSharePreviewDocumentRange(ctx context.Context, rawToken, password, nodeID string, rangeStart, rangeEnd *int64, actor Actor, now int64) (SharePreviewDocumentStream, error)
}
