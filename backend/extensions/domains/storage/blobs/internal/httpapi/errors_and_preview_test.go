package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
)

type noopGuard struct{}

func (noopGuard) Optional(fn func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fn(w, r, nil) }
}
func (noopGuard) RequireActiveSession(fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fn(w, r, access.Principal{AccountID: "acct-1"}) }
}
func (noopGuard) RequirePermission(_ string, fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fn(w, r, access.Principal{AccountID: "acct-1"}) }
}

type captureRoutes struct {
	routes map[string]transport.Route
}

func (c *captureRoutes) AddRoute(r transport.Route) error {
	if c.routes == nil {
		c.routes = map[string]transport.Route{}
	}
	c.routes[r.ID] = r
	return nil
}

func TestCompleteUploadRouteRegisteredAsStreaming(t *testing.T) {
	cr := &captureRoutes{}
	h := Handlers{Guard: noopGuard{}}
	if err := h.Register(cr); err != nil {
		t.Fatalf("Register: %v", err)
	}
	rt, ok := cr.routes["POST /api/v1/storage/uploads/{uploadId}/complete"]
	if !ok {
		t.Fatal("complete upload route missing")
	}
	if !rt.Streaming {
		t.Fatal("POST /api/v1/storage/uploads/{uploadId}/complete MUST be registered with Streaming: true to bypass 20s request timeout")
	}
}

type capturingResponder struct {
	relayTestResponder
}

func (capturingResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code":    spec.Code,
			"message": spec.Message,
			"params":  spec.Params,
		},
	})
}

func TestMapErrSurfacesStoragePolicyErrorsAndLogsDiagnostics(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	h := Handlers{
		Responder: capturingResponder{},
		Logger:    logger,
	}

	cases := []struct {
		name         string
		err          error
		wantStatus   int
		wantCode     string
		wantUpstream string
	}{
		{
			name: "s3 entity too large",
			err: &objectstore.StorageError{
				Sentinel:        objectstore.ErrEntityTooLarge,
				Driver:          "s3",
				Operation:       "UploadPart",
				HTTPStatus:      http.StatusBadRequest,
				UpstreamCode:    "EntityTooLarge",
				UpstreamMessage: "Exceeds bucket single-object policy limit",
			},
			wantStatus:   http.StatusRequestEntityTooLarge,
			wantCode:     "blobs.storage_policy_size_limit",
			wantUpstream: "EntityTooLarge",
		},
		{
			name: "s3 access denied",
			err: &objectstore.StorageError{
				Sentinel:        objectstore.ErrAccessDenied,
				Driver:          "s3",
				Operation:       "PutObject",
				HTTPStatus:      http.StatusForbidden,
				UpstreamCode:    "AccessDenied",
				UpstreamMessage: "Bucket policy forbids upload",
			},
			wantStatus:   http.StatusForbidden,
			wantCode:     "blobs.storage_access_denied",
			wantUpstream: "AccessDenied",
		},
		{
			name: "local disk full",
			err: &objectstore.StorageError{
				Sentinel:        objectstore.ErrStorageFull,
				Driver:          "local",
				Operation:       "PutObject",
				UpstreamCode:    "ENOSPC",
				UpstreamMessage: "no space left on device",
			},
			wantStatus:   http.StatusInsufficientStorage,
			wantCode:     "blobs.storage_full",
			wantUpstream: "ENOSPC",
		},
		{
			name: "storage timeout",
			err: &objectstore.StorageError{
				Sentinel:        objectstore.ErrTimeout,
				Driver:          "s3",
				Operation:       "CompleteMultipart",
				UpstreamCode:    "RequestTimeout",
				UpstreamMessage: "timeout awaiting response headers",
			},
			wantStatus:   http.StatusGatewayTimeout,
			wantCode:     "blobs.storage_timeout",
			wantUpstream: "RequestTimeout",
		},
		{
			name:       "missing cjk font",
			err:        docpreview.ErrFontUnavailable,
			wantStatus: http.StatusServiceUnavailable,
			wantCode:   "blobs.watermark_font_unavailable",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logBuf.Reset()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/storage/uploads/up-1/complete", nil)
			req.Header.Set("Accept-Language", "zh-Hans")
			rec := httptest.NewRecorder()
			h.mapErr(rec, req, tc.err)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			var body struct {
				Error struct {
					Code    string         `json:"code"`
					Message string         `json:"message"`
					Params  map[string]any `json:"params"`
				} `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode error JSON: %v", err)
			}
			if body.Error.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q", body.Error.Code, tc.wantCode)
			}
			if body.Error.Message == "" {
				t.Fatal("expected non-empty localized error message")
			}
			if tc.wantUpstream != "" {
				if body.Error.Params["upstreamCode"] != tc.wantUpstream {
					t.Fatalf("params.upstreamCode = %v, want %q", body.Error.Params["upstreamCode"], tc.wantUpstream)
				}
				if !strings.Contains(logBuf.String(), tc.wantUpstream) {
					t.Fatalf("expected structured slog output to contain %q, got: %s", tc.wantUpstream, logBuf.String())
				}
			}
		})
	}
}

type stubPreviewConverter struct {
	renderFn func(ctx context.Context, in docpreview.RenderInput) (docpreview.RenderOutput, error)
}

func (s stubPreviewConverter) Supports(string, string) bool { return false }
func (s stubPreviewConverter) Render(ctx context.Context, in docpreview.RenderInput) (docpreview.RenderOutput, error) {
	return s.renderFn(ctx, in)
}

func TestServePreviewRepairsOctetStreamMIMEAddsSVGCSPTranscodesTIFFAndReportsFontError(t *testing.T) {
	pool := newFakeS3Pool("pool-a", "http://s3.local")
	webpBytes := []byte("RIFF\x00\x00\x00\x00WEBPVP8 ")
	webpHash := blobs.DigestBytes(webpBytes)
	pool.objects[blobs.ObjectKeyForHash(webpHash)] = webpBytes

	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>`)
	svgHash := blobs.DigestBytes(svgBytes)
	pool.objects[blobs.ObjectKeyForHash(svgHash)] = svgBytes

	tiffBytes := []byte("II*\x00fake-tiff")
	tiffHash := blobs.DigestBytes(tiffBytes)
	pool.objects[blobs.ObjectKeyForHash(tiffHash)] = tiffBytes

	router := &multiPoolTestRouter{primary: "pool-a", stores: map[string]*fakeS3Pool{"pool-a": pool}}
	var logBuf bytes.Buffer
	h := Handlers{
		BlobRouter: router,
		Responder:  relayTestResponder{},
		Logger:     slog.New(slog.NewJSONHandler(&logBuf, nil)),
		PreviewConverter: stubPreviewConverter{
			renderFn: func(_ context.Context, in docpreview.RenderInput) (docpreview.RenderOutput, error) {
				if strings.HasSuffix(in.Filename, ".tiff") {
					return docpreview.RenderOutput{
						Body:      io.NopCloser(bytes.NewReader([]byte("\x89PNG\r\n\x1a\nconverted"))),
						MIMEType:  "image/png",
						SizeBytes: 17,
					}, nil
				}
				return docpreview.RenderOutput{}, docpreview.ErrFontUnavailable
			},
		},
	}

	// 1. Legacy application/octet-stream .webp repaired to image/webp
	recWebp := httptest.NewRecorder()
	h.servePreview(recWebp, httptest.NewRequest(http.MethodGet, "/api/v1/storage/preview/tok", nil), api.StreamClaims{
		Action:    api.StreamActionPreview,
		SHA256:    webpHash,
		Filename:  "banner.webp",
		MIMEType:  "application/octet-stream",
		ExpiresAt: time.Now().Add(time.Minute).UnixMilli(),
	}, "pool-a", false, false)
	if recWebp.Code != http.StatusOK || recWebp.Header().Get("Content-Type") != "image/webp" {
		t.Fatalf("webp repair failed: status=%d ct=%q", recWebp.Code, recWebp.Header().Get("Content-Type"))
	}

	// 2. Inline SVG gets sandbox CSP header
	recSvg := httptest.NewRecorder()
	h.servePreview(recSvg, httptest.NewRequest(http.MethodGet, "/api/v1/storage/preview/tok", nil), api.StreamClaims{
		Action:    api.StreamActionPreview,
		SHA256:    svgHash,
		Filename:  "diagram.svg",
		MIMEType:  "application/octet-stream",
		ExpiresAt: time.Now().Add(time.Minute).UnixMilli(),
	}, "pool-a", false, false)
	if recSvg.Code != http.StatusOK || recSvg.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(recSvg.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("svg sandbox failed: status=%d ct=%q csp=%q", recSvg.Code, recSvg.Header().Get("Content-Type"), recSvg.Header().Get("Content-Security-Policy"))
	}

	// 3. TIFF auto-transcodes to image/png even without watermark
	recTiff := httptest.NewRecorder()
	h.servePreview(recTiff, httptest.NewRequest(http.MethodGet, "/api/v1/storage/preview/tok", nil), api.StreamClaims{
		Action:    api.StreamActionPreview,
		SHA256:    tiffHash,
		Filename:  "scan.tiff",
		MIMEType:  "application/octet-stream",
		ExpiresAt: time.Now().Add(time.Minute).UnixMilli(),
	}, "pool-a", false, false)
	if recTiff.Code != http.StatusOK || recTiff.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("tiff transcode failed: status=%d ct=%q body=%s", recTiff.Code, recTiff.Header().Get("Content-Type"), recTiff.Body.String())
	}

	// 4. Watermark missing CJK font surfaces dedicated blobs.watermark_font_unavailable
	recFont := httptest.NewRecorder()
	h.servePreview(recFont, httptest.NewRequest(http.MethodGet, "/api/v1/storage/preview/tok", nil), api.StreamClaims{
		Action:        api.StreamActionPreview,
		SHA256:        webpHash,
		Filename:      "photo.png",
		MIMEType:      "image/png",
		WatermarkText: "测试水印",
		ExpiresAt:     time.Now().Add(time.Minute).UnixMilli(),
	}, "pool-a", false, false)
	if recFont.Code != http.StatusServiceUnavailable || !strings.Contains(recFont.Body.String(), "blobs.watermark_font_unavailable") {
		t.Fatalf("font error mapping failed: status=%d body=%s", recFont.Code, recFont.Body.String())
	}
}

func TestRawSourcePreviewBypassesPDFConversionAndStreamsRange(t *testing.T) {
	pool := &fakeS3Pool{objects: map[string][]byte{}}
	docxBytes := []byte("PK\x03\x04fake-docx-archive-payload")
	docxHash := blobs.DigestBytes(docxBytes)
	pool.objects[blobs.ObjectKeyForHash(docxHash)] = docxBytes
	router := &multiPoolTestRouter{primary: "pool-a", stores: map[string]*fakeS3Pool{"pool-a": pool}}

	converterCalled := false
	h := Handlers{
		BlobRouter: router,
		Responder:  relayTestResponder{},
		PreviewConverter: stubPreviewConverter{
			renderFn: func(_ context.Context, _ docpreview.RenderInput) (docpreview.RenderOutput, error) {
				converterCalled = true
				return docpreview.RenderOutput{
					Body:      io.NopCloser(bytes.NewReader([]byte("%PDF-1.7"))),
					MIMEType:  "application/pdf",
					SizeBytes: 8,
				}, nil
			},
		},
	}

	claims := api.StreamClaims{
		Action:    api.StreamActionPreview,
		SHA256:    docxHash,
		Filename:  "FB账户登录及比特设置.docx",
		MIMEType:  "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		ExpiresAt: time.Now().Add(time.Minute).UnixMilli(),
	}

	// 1. Raw-source preview token streams raw DOCX bytes directly with ETag + Accept-Ranges and never invokes PDF converter.
	rec := httptest.NewRecorder()
	h.servePreviewWithOptions(rec, httptest.NewRequest(http.MethodGet, "/api/v1/storage/preview/raw-tok", nil), claims, "pool-a", false, false, true, true)
	if converterCalled {
		t.Fatal("raw-source preview must NOT invoke PreviewConverter")
	}
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), docxBytes) {
		t.Fatalf("expected raw docx bytes, got status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Accept-Ranges") != "bytes" || rec.Header().Get("ETag") != `"`+docxHash+`"` {
		t.Fatalf("expected Accept-Ranges and ETag headers, got %+v", rec.Header())
	}

	// 2. Conditional If-None-Match returns 304 Not Modified with zero payload transfer.
	req304 := httptest.NewRequest(http.MethodGet, "/api/v1/storage/preview/raw-tok", nil)
	req304.Header.Set("If-None-Match", `"`+docxHash+`"`)
	rec304 := httptest.NewRecorder()
	h.servePreviewWithOptions(rec304, req304, claims, "pool-a", false, false, true, true)
	if rec304.Code != http.StatusNotModified || rec304.Body.Len() != 0 {
		t.Fatalf("expected 304 Not Modified, got status=%d len=%d", rec304.Code, rec304.Body.Len())
	}
}
